package cmd

// `ankra cluster agent ci set --step-scratch` and what `get` says about the
// setting: where the scratch of a cluster's pipeline steps lives, the disk of
// the node each step runs on or a volume of the cluster's CI storage class.

import (
	"fmt"
	"io"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// The values of --step-scratch. storage-class is spelled as the
// --storage-class flag it goes with; the platform's own spelling is accepted
// too, since that is what -o json shows.
const (
	agentCIStepScratchFlagNode         = "node"
	agentCIStepScratchFlagStorageClass = "storage-class"
)

// agentCIStepScratchFromFlag reads --step-scratch as the platform's value, nil
// when it is not named. A misspelling is refused here before anything is sent;
// the platform validates it again.
func agentCIStepScratchFromFlag(command *cobra.Command) (*string, error) {
	if !command.Flags().Changed("step-scratch") {
		return nil, nil
	}
	mode := client.AgentCIStepScratchNode
	switch strings.ToLower(strings.TrimSpace(mustFlagString(command, "step-scratch"))) {
	case agentCIStepScratchFlagNode:
	case agentCIStepScratchFlagStorageClass, client.AgentCIStepScratchStorageClass:
		mode = client.AgentCIStepScratchStorageClass
	default:
		return nil, withExitCode(exitUsage, fmt.Errorf("--step-scratch must be %s, %s, got %q",
			agentCIStepScratchFlagNode, agentCIStepScratchFlagStorageClass, mustFlagString(command, "step-scratch")))
	}
	return &mode, nil
}

// agentCIStepScratchNotStored is the error for a write that named where step
// scratch lives and got an answer without the setting's status: the platform
// predates the setting, so whatever else the write named is stored and this is
// not. The status is read rather than the mode, because the platform leaves
// the mode out for a cluster that never chose.
func agentCIStepScratchNotStored(update client.AgentCISettingsUpdate, settings *client.AgentCISettings) error {
	if update.CIStepScratch == nil || settings.CIStepScratchStatus != nil {
		return nil
	}
	return fmt.Errorf("the platform did not store --step-scratch %s: it predates the step scratch setting; the "+
		"other settings shown were stored", agentCIStepScratchFlagValue(*update.CIStepScratch))
}

// agentCIStepScratchFlagValue is a stored mode as --step-scratch spells it. A
// mode this version does not know is shown as the platform sent it.
func agentCIStepScratchFlagValue(mode string) string {
	if mode == client.AgentCIStepScratchStorageClass {
		return agentCIStepScratchFlagStorageClass
	}
	return mode
}

// printAgentCIStepScratch renders where step scratch lives and whether the
// agent can put it on the storage class. A platform that predates the setting
// sends no status, and the lines are left out.
func printAgentCIStepScratch(out io.Writer, settings *client.AgentCISettings) {
	if settings.CIStepScratchStatus == nil {
		return
	}
	mode := client.AgentCIStepScratchNode
	if settings.CIStepScratch != nil {
		mode = *settings.CIStepScratch
	}
	_, _ = fmt.Fprintf(out, "  Step scratch:          %s\n", agentCIStepScratchFlagValue(mode))
	if settings.SupportsStepScratch != nil {
		_, _ = fmt.Fprintf(out, "  Scratch support:       %s\n", agentCICapabilityLabel(*settings.SupportsStepScratch))
	}
}

// agentCIStepScratchNote says what happens to steps when scratch was put on the
// storage class and is not going there: an older agent keeps it on the node,
// and a storage class the agent cannot use stops every step, which an operator
// has to read here rather than from the next failed run.
func agentCIStepScratchNote(settings *client.AgentCISettings) string {
	if settings.CIStepScratchStatus == nil {
		return ""
	}
	reason := ""
	switch *settings.CIStepScratchStatus {
	case client.AgentCIStepScratchStatusAgentUnsupported:
		return "Step scratch is set to storage-class, but this cluster's agent does not advertise it: scratch " +
			"stays on the node's disk, as under node, until the agent is upgraded."
	case client.AgentCIStepScratchStatusNoStorageClass:
		reason = "the cluster has no CI storage class"
	case client.AgentCIStepScratchStatusNodeLocalStorageClass:
		reason = fmt.Sprintf("storage class %s keeps its volumes on the node's own disk", settings.CIStorageClass)
	case client.AgentCIStepScratchStatusNoProvisionerStorageClass:
		reason = fmt.Sprintf("storage class %s creates no volumes", settings.CIStorageClass)
	case client.AgentCIStepScratchStatusRetainStorageClass:
		reason = fmt.Sprintf("storage class %s keeps each volume after its claim is deleted (reclaimPolicy Retain)",
			settings.CIStorageClass)
	default:
		return ""
	}
	return fmt.Sprintf("Step scratch is set to storage-class, but %s, so the agent refuses every step. Set "+
		"--storage-class to one that creates network volumes and deletes them with their claim, or pass "+
		"--step-scratch node.", reason)
}
