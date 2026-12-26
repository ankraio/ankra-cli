package cmd

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const upgradePolicyDefaultValue = "default"

func newClusterUpgradePolicyCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "policy",
		Short: "Show or set when a cluster's Kubernetes may be upgraded",
		Long: `Show or set a cluster's Kubernetes upgrade policy: the weekly window upgrades may
run in, and whether Ankra installs new patch releases of the Kubernetes minor
the cluster runs on its own, in that window.`,
		Example: `  ankra cluster upgrade policy get prod
  ankra cluster upgrade policy set prod --window-days sat,sun --window-start 1 --window-hours 4`,
	}
	command.AddCommand(newClusterUpgradePolicyGetCommand(), newClusterUpgradePolicySetCommand())
	return command
}

func newClusterUpgradePolicyGetCommand() *cobra.Command {
	command := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:     "get <cluster_id|name>",
		Short:   "Show a cluster's Kubernetes upgrade policy",
		Example: `  ankra cluster upgrade policy get prod -o json`,
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			cluster, resolveError := resolveUpgradableCluster(arguments[0], "a Kubernetes upgrade policy")
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			policy, getError := apiClient.GetKubernetesUpgradePolicy(ctx, cluster.Kind, cluster.ID)
			if getError != nil {
				return upgradePlanError(command.ErrOrStderr(), "reading the upgrade policy", cluster, getError)
			}
			return writeUpgradePolicy(command, format, cluster, policy)
		},
	})
	registerStructuredOutputFlags(command)
	return command
}

func newClusterUpgradePolicySetCommand() *cobra.Command {
	command := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:   "set <cluster_id|name>",
		Short: "Set the upgrade window, or turn automatic patch upgrades on or off",
		Long: `Set the upgrade window of a cluster, or turn automatic patch upgrades on or off.
What you leave out stays as it is. A window is saved as a whole, so a change
somebody else makes to it at the same moment is overwritten.

The window repeats every week: it opens on each of the days at a full hour in UTC
and stays open for a number of hours. --default-window goes back to Monday to
Thursday, 02:00 to 06:00 UTC.

With --automatic-patches on, Ankra installs new patch releases of the Kubernetes
minor the cluster runs, in the window, without asking. Each one drains the nodes
one at a time. Turning it on therefore asks first; --yes skips the question.`,
		Example: `  ankra cluster upgrade policy set prod --window-days sat,sun --window-start 1 --window-hours 4
  ankra cluster upgrade policy set prod --automatic-patches on
  ankra cluster upgrade policy set prod --default-window`,
		Args: cobra.ExactArgs(1),
		RunE: runClusterUpgradePolicySet,
	})
	command.Flags().StringSlice("window-days", nil, "Days the window opens on: mon, tue, wed, thu, fri, sat, sun")
	command.Flags().Int("window-start", 0, "Hour the window opens, 0 to 23, in UTC")
	command.Flags().Int("window-hours", 0, "Hours the window stays open")
	command.Flags().Bool("default-window", false, "Go back to the default window")
	command.Flags().String("automatic-patches", "", "Install patch releases in the window: on, off or default")
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

func runClusterUpgradePolicySet(command *cobra.Command, arguments []string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	change := client.KubernetesUpgradePolicyChange{}
	automaticPatches, _ := command.Flags().GetString("automatic-patches")
	switch automaticPatches {
	case "on", "off":
		change["automatic_patch_upgrades"] = automaticPatches == "on"
	case upgradePolicyDefaultValue:
		change["automatic_patch_upgrades"] = nil
	default:
		if command.Flags().Changed("automatic-patches") {
			return withExitCode(exitUsage, fmt.Errorf("--automatic-patches is on, off or default, got %q", automaticPatches))
		}
	}
	isDefaultWindow, _ := command.Flags().GetBool("default-window")
	hasWindowFlag := command.Flags().Changed("window-days") || command.Flags().Changed("window-start") || command.Flags().Changed("window-hours")
	switch {
	case isDefaultWindow && hasWindowFlag:
		return withExitCode(exitUsage, errors.New("--default-window goes back to the default; leave the other window flags out"))
	case isDefaultWindow:
		change["window"] = nil
	case !hasWindowFlag && len(change) == 0:
		return withExitCode(exitUsage, errors.New("say what to change: the window flags, --default-window or --automatic-patches"))
	}
	cluster, resolveError := resolveUpgradableCluster(arguments[0], "a Kubernetes upgrade policy")
	if resolveError != nil {
		return resolveError
	}
	if automaticPatches == "on" {
		if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
			"From now on Ankra installs new Kubernetes patch releases on cluster '%s' by itself in the upgrade window, and drains its nodes one at a time each time.",
			cluster.Name)); confirmError != nil {
			return confirmError
		}
	}
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	if hasWindowFlag {
		current, getError := apiClient.GetKubernetesUpgradePolicy(ctx, cluster.Kind, cluster.ID)
		if getError != nil {
			return upgradePlanError(command.ErrOrStderr(), "reading the upgrade policy", cluster, getError)
		}
		change["window"] = upgradeWindowFromFlags(command, current.Window)
	}
	policy, updateError := apiClient.UpdateKubernetesUpgradePolicy(ctx, cluster.Kind, cluster.ID, change)
	if updateError != nil {
		return upgradePlanWriteError(command.ErrOrStderr(), "setting the upgrade policy", "ankra cluster upgrade policy get "+cluster.Name, cluster, updateError)
	}
	return writeUpgradePolicy(command, format, cluster, policy)
}

// upgradeWindowFromFlags is the current window with the given flags in place
// of its parts: the platform takes a window as a whole.
func upgradeWindowFromFlags(command *cobra.Command, window client.KubernetesUpgradeWindow) client.KubernetesUpgradeWindow {
	if command.Flags().Changed("window-days") {
		days, _ := command.Flags().GetStringSlice("window-days")
		window.Days = make([]string, 0, len(days))
		for _, day := range days {
			window.Days = append(window.Days, strings.ToLower(strings.TrimSpace(day)))
		}
	}
	if command.Flags().Changed("window-start") {
		window.StartHourUTC, _ = command.Flags().GetInt("window-start")
	}
	if command.Flags().Changed("window-hours") {
		window.DurationHours, _ = command.Flags().GetInt("window-hours")
	}
	return window
}

func writeUpgradePolicy(command *cobra.Command, format outputFormat, cluster client.ClusterListItem, policy *client.KubernetesUpgradePolicy) error {
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, policy)
	}
	printUpgradePolicy(command.OutOrStdout(), cluster, policy)
	return nil
}

func printUpgradePolicy(out io.Writer, cluster client.ClusterListItem, policy *client.KubernetesUpgradePolicy) {
	_, _ = fmt.Fprintf(out, "Kubernetes upgrade policy of cluster '%s':\n", cluster.Name)
	window := policy.WindowDescription
	if policy.WindowSource == upgradePolicyDefaultValue {
		window += " (default)"
	}
	_, _ = fmt.Fprintf(out, "  Upgrade window:           %s\n", window)
	switch {
	case policy.WindowOpenNow:
		_, _ = fmt.Fprintln(out, "  Open now:                 yes")
	case policy.NextWindowOpensUTC != nil:
		_, _ = fmt.Fprintf(out, "  Opens next:               %s\n", *policy.NextWindowOpensUTC)
	}
	_, _ = fmt.Fprintf(out, "  Automatic patch upgrades: %s\n", map[bool]string{true: "on", false: "off"}[policy.AutomaticPatchUpgrades])
	if last := policy.LastAutomaticPatch; last.Status != nil && *last.Status != "" {
		_, _ = fmt.Fprintf(out, "  Last automatic patch:     %s at %s\n", *last.Status, optionalText(last.At))
		if last.Detail != nil && *last.Detail != "" {
			_, _ = fmt.Fprintf(out, "                            %s\n", *last.Detail)
		}
	}
	if policy.Message != "" {
		_, _ = fmt.Fprintln(out, policy.Message)
	}
}

func init() {
	clusterUpgradeCmd.AddCommand(newClusterUpgradePolicyCommand())
}
