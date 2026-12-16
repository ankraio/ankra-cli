package cmd

// The stop/start state flags shared by every self-managed provider's
// stop and start commands (epic ankra-u3jsj): on the providers whose stop
// terminates the VMs, the backend first captures the cluster's state - an
// encrypted etcd snapshot - and the next start restores it, so Secrets,
// ConfigMaps, custom resources and persistent volume claims survive a stop.

import (
	"fmt"
	"strings"

	"ankra/internal/client"
	"github.com/google/uuid"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

const preserveStateFlagUsage = "Cluster state across the stop: omit to let Ankra capture an encrypted etcd " +
	"snapshot whenever the provider and distribution support it (the VMs are terminated only once it is stored, " +
	"and the next start restores it); 'true' to require the capture (a stop whose state cannot be captured is " +
	"refused); 'false' to tear down without it (everything stored in the cluster itself is lost; cloud block " +
	"volumes are kept). --force never captures."

const restoreStateFlagUsage = "Cluster state on start: omit to restore the newest state snapshot captured at " +
	"stop when there is one; 'true' to require one (refused otherwise); 'false' to start a fresh cluster."

const stopModeFlagUsage = "How the stop leaves the VMs: 'delete_resources' (the default) terminates them (capturing " +
	"the cluster state first where supported); 'pause' powers the servers off and keeps them with their disks, so " +
	"etcd, local data and node identities survive and start powers them back on. Pause is available for k3s " +
	"clusters on Hetzner, UpCloud and DigitalOcean, which keep billing a powered-off server's compute and storage, " +
	"cannot be combined with --force, and takes no --preserve-state. A stop on AWS and Scaleway always powers the " +
	"servers off and keeps them, whatever --mode says: compute stops billing there, while disks, IP addresses and " +
	"gateways keep billing. On Ankra Cloud a stop keeps the servers unless --mode delete_resources or --force asks " +
	"to delete them."

// stopModeFlag reads --mode, normalised; anything but delete_resources or
// pause is refused here so a typo never reaches the API as a teardown.
func stopModeFlag(cmd *cobra.Command) (string, error) {
	raw, _ := cmd.Flags().GetString("mode")
	mode := strings.ToLower(strings.TrimSpace(raw))
	switch mode {
	case "", "delete_resources", "pause":
		return mode, nil
	}
	return "", withExitCode(exitUsage, fmt.Errorf("invalid --mode %q: must be delete_resources or pause", raw))
}

// preserveStateFlag reads --preserve-state as the three-state choice the API
// takes: unset is nil (backend default), "true"/"false" the two answers.
func preserveStateFlag(cmd *cobra.Command) *bool {
	return threeStateFlag(cmd, "preserve-state")
}

// restoreStateFlag reads --restore-state the same way.
func restoreStateFlag(cmd *cobra.Command) *bool {
	return threeStateFlag(cmd, "restore-state")
}

const restoreSnapshotIDFlagUsage = "State snapshot to restore on start, by id: for a cluster the start will not " +
	"restore on its own (no snapshot was captured after its last start while older ones exist, for example a " +
	"cluster whose control plane was lost); the refusal of a plain start names the newest. Implies --restore-state=true."

const restoreOverKeptEtcdFlagUsage = "With --restore-snapshot-id: confirm that the cluster's control-plane machines, " +
	"and the etcd its stop kept on them, are lost, so the named snapshot may reset it (a provider that keeps its " +
	"servers across a stop, such as Ankra Cloud, after a host failure). The install still refuses to restore over an " +
	"etcd it finds alive."

// registerRestoreFlags declares a start command's --restore-state, --restore-snapshot-id and
// --restore-over-kept-etcd, and refuses the combinations that contradict each other before any
// request is made.
func registerRestoreFlags(cmd *cobra.Command) {
	registerThreeStateFlag(cmd, "restore-state", restoreStateFlagUsage)
	cmd.Flags().Var(&snapshotIdentifierValue{}, "restore-snapshot-id", restoreSnapshotIDFlagUsage)
	cmd.Flags().Bool("restore-over-kept-etcd", false, restoreOverKeptEtcdFlagUsage)
	existingPreRun := cmd.PreRunE
	cmd.PreRunE = func(command *cobra.Command, arguments []string) error {
		if validationError := validateRestoreFlags(command); validationError != nil {
			return validationError
		}
		if existingPreRun != nil {
			return existingPreRun(command, arguments)
		}
		return nil
	}
}

// validateRestoreFlags refuses a snapshot id with --restore-state=false, which asks to restore
// and not to restore at once, and --restore-over-kept-etcd without the snapshot it applies to.
func validateRestoreFlags(cmd *cobra.Command) error {
	snapshotID := restoreSnapshotIDFlag(cmd)
	restoreState := restoreStateFlag(cmd)
	if snapshotID != "" && restoreState != nil && !*restoreState {
		return withExitCode(exitUsage, fmt.Errorf("--restore-snapshot-id restores a snapshot and cannot be combined with --restore-state=false"))
	}
	if restoreOverKeptEtcdFlag(cmd) && snapshotID == "" {
		return withExitCode(exitUsage, fmt.Errorf("--restore-over-kept-etcd needs --restore-snapshot-id: it confirms the named snapshot may reset the kept etcd"))
	}
	return nil
}

// restoreOverKeptEtcdFlag reads --restore-over-kept-etcd; false when the command does not declare it.
func restoreOverKeptEtcdFlag(cmd *cobra.Command) bool {
	isConfirmed, flagError := cmd.Flags().GetBool("restore-over-kept-etcd")
	return flagError == nil && isConfirmed
}

// restoreSnapshotIDFlag reads --restore-snapshot-id; "" when it is not given.
func restoreSnapshotIDFlag(cmd *cobra.Command) string {
	flag := cmd.Flags().Lookup("restore-snapshot-id")
	if flag == nil {
		return ""
	}
	return flag.Value.String()
}

// snapshotIdentifierValue refuses anything but a UUID, so a mistyped id is a usage error (exit 2) before any
// request is made rather than a start the backend refuses after deciding nothing.
type snapshotIdentifierValue struct {
	identifier string
}

func (value *snapshotIdentifierValue) String() string {
	if value == nil {
		return ""
	}
	return value.identifier
}

func (value *snapshotIdentifierValue) Set(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		value.identifier = ""
		return nil
	}
	parsed, parseError := uuid.Parse(trimmed)
	if parseError != nil {
		return fmt.Errorf("must be a state snapshot id (a UUID), got %q", raw)
	}
	value.identifier = parsed.String()
	return nil
}

func (value *snapshotIdentifierValue) Type() string { return "snapshot-id" }

// threeStateValue is the pflag.Value behind every tri-state flag. Parsing
// refuses anything but the spellings of true and false: the first shape of
// these flags read them as plain strings and treated a typo as "not given",
// so `stop --preserve-state=1` became a best-effort capture instead of a
// required one and `start --restore-state=0` restored the snapshot the
// person meant to skip. A refused value is a usage error (exit 2) before any
// request is made, the way --mode already behaved.
type threeStateValue struct {
	value *bool
}

func (flag *threeStateValue) String() string {
	if flag == nil || flag.value == nil {
		return ""
	}
	if *flag.value {
		return "true"
	}
	return "false"
}

func (flag *threeStateValue) Set(raw string) error {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "yes", "on":
		value := true
		flag.value = &value
	case "false", "no", "off":
		value := false
		flag.value = &value
	case "":
		flag.value = nil
	default:
		return fmt.Errorf("must be true or false, got %q", raw)
	}
	return nil
}

func (flag *threeStateValue) Type() string { return "true|false" }

// registerThreeStateFlag declares a tri-state flag that is nil when omitted.
func registerThreeStateFlag(cmd *cobra.Command, name string, usage string) {
	cmd.Flags().Var(&threeStateValue{}, name, usage)
}

func threeStateFlag(cmd *cobra.Command, name string) *bool {
	flag := cmd.Flags().Lookup(name)
	if flag == nil {
		return nil
	}
	if value, ok := flag.Value.(*threeStateValue); ok {
		return value.value
	}
	// A flag registered as a plain string (tests, or a caller that did not
	// use registerThreeStateFlag) is read leniently as before.
	switch strings.ToLower(strings.TrimSpace(flag.Value.String())) {
	case "true", "yes", "on":
		value := true
		return &value
	case "false", "no", "off":
		value := false
		return &value
	default:
		return nil
	}
}

// printStopStateOutcome tells the operator what happened to the cluster's
// state, after the stop's cluster and operation lines.
func printStopStateOutcome(statePreserved bool, snapshot *client.StateSnapshotRef, message string, stopMode string) {
	if stopMode == "pause" {
		fmt.Println(text.FgGreen.Sprint("  Stop mode: pause - the servers are powered off and kept with their disks; start powers them back on. Compute and storage keep billing while paused."))
	}
	if statePreserved {
		fmt.Println(text.FgGreen.Sprint("  Cluster state: preserved - an encrypted etcd snapshot is captured first; the VMs are terminated once it is stored, and the next start restores it."))
		if snapshot != nil {
			fmt.Printf("  State snapshot: %s (execution %s)\n", snapshot.ID, snapshot.ExecutionID)
		}
	} else if message != "" {
		fmt.Println(text.FgYellow.Sprint("  Cluster state: " + message))
	}
}

// printStartStateOutcome mirrors it for a start. The platform's own sentence
// (state_restore_message) is printed when it sends one: only the platform
// knows whether "nothing restored" means an empty etcd or a control plane
// kept with its state, and a start that brings workers back to a restored
// control plane must not read as data loss. Older backends send none, and
// the fallback lines then say only what the CLI knows: nothing is restored.
func printStartStateOutcome(stateRestore string, snapshotID *string, message string) {
	if message != "" {
		line := "  Cluster state: " + message
		if stateRestore == "requested" {
			line = text.FgGreen.Sprint(line)
		}
		fmt.Println(line)
		return
	}
	switch stateRestore {
	case "requested":
		line := "  Cluster state: the first control plane restores the snapshot captured at stop"
		if snapshotID != nil {
			line += " (" + *snapshotID + ")"
		}
		fmt.Println(text.FgGreen.Sprint(line + "."))
	case "skipped":
		fmt.Println("  Cluster state: no state snapshot is restored (restore_state=false).")
	case "none":
		fmt.Println("  Cluster state: no state snapshot is restored.")
	}
}
