package cmd

// `ankra cluster terminal-recording get|set` (ankra-ap7b1z): one cluster's
// override of the organisation's terminal recording mode (`ankra security
// terminal-recording`). It resolves the cluster like `ankra cluster
// worker-heal`, through the shared --cluster override or the selected
// cluster, and prints the cluster's name on every answer so a write on the
// selection is never silent about where it went.

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// clusterTerminalRecordingOverrides are the values `cluster
// terminal-recording set` takes.
var clusterTerminalRecordingOverrides = []string{
	client.TerminalRecordingOverrideInherit,
	client.TerminalRecordingModeFull,
	client.TerminalRecordingModeMetadataOnly,
}

func newClusterTerminalRecordingCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "terminal-recording",
		Short: "Show or override, for one cluster, whether terminal sessions are recorded in full or as metadata only",
		Long: `A cluster follows the organisation's terminal recording mode ('ankra security
terminal-recording') unless it has a mode of its own. The mode decides what
the platform keeps of a pod-terminal session on the cluster, and of a kubectl
exec or attach through the Ankra kube gateway:

` + terminalRecordingModesHelp + `

The cluster is --cluster, or the one 'ankra cluster select' saved.

` + terminalRecordingPermissionHelp,
		Example: `  ankra cluster terminal-recording get --cluster prod
  ankra cluster terminal-recording set metadata_only --cluster prod
  ankra cluster terminal-recording set inherit --cluster prod`,
	}
	command.AddCommand(newClusterTerminalRecordingGetCommand(), newClusterTerminalRecordingSetCommand())
	return command
}

func newClusterTerminalRecordingGetCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "get",
		Short: "Show the cluster's override, the organisation's mode and the mode its sessions get",
		Long: `Show the cluster's terminal recording override (inherit when it has none),
the organisation's mode, the mode the cluster's sessions get, and where that
mode comes from: the platform's default, the organisation, or the cluster.

` + terminalRecordingModesHelp + `

Needs security.read. -o json prints the platform's answer as it is.`,
		Example: `  ankra cluster terminal-recording get
  ankra cluster terminal-recording get --cluster prod -o json`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterTerminalRecordingGet(command)
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newClusterTerminalRecordingSetCommand() *cobra.Command {
	command := &cobra.Command{
		Use:       "set <inherit|full|metadata_only>",
		Short:     "Give the cluster a terminal recording mode of its own, or inherit the organisation's (needs organisation manage)",
		ValidArgs: clusterTerminalRecordingOverrides,
		Long: `Give the cluster a terminal recording mode of its own, whatever the
organisation's, or put it back on the organisation's mode with inherit.

` + terminalRecordingModesHelp + `
  inherit        remove the cluster's own mode: it follows the
                 organisation's again.

` + terminalRecordingPermissionHelp,
		Example: `  ankra cluster terminal-recording set metadata_only --cluster prod
  ankra cluster terminal-recording set inherit --cluster prod`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterTerminalRecordingSet(command, arguments[0])
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func runClusterTerminalRecordingGet(command *cobra.Command) error {
	if _, formatError := structuredFormatFromFlags(command); formatError != nil {
		return formatError
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}
	recording, readError := apiClient.GetClusterTerminalRecording(cluster.ID)
	if readError != nil {
		return clusterSettingRouteError("reading terminal recording", cluster, readError)
	}
	if rendered, renderError := renderStructured(command, recording); rendered || renderError != nil {
		return renderError
	}
	out := command.OutOrStdout()
	_, _ = fmt.Fprintf(out, "Terminal recording for cluster '%s':\n\n", cluster.Name)
	printClusterTerminalRecording(out, recording)
	return nil
}

func runClusterTerminalRecordingSet(command *cobra.Command, argument string) error {
	if _, formatError := structuredFormatFromFlags(command); formatError != nil {
		return formatError
	}
	override, parseError := parseTerminalRecordingValue(argument, clusterTerminalRecordingOverrides)
	if parseError != nil {
		return parseError
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}
	saved, updateError := apiClient.UpdateClusterTerminalRecording(cluster.ID, client.ClusterTerminalRecordingUpdate{Override: override})
	if updateError != nil {
		return clusterSettingRouteError("changing terminal recording", cluster, updateError)
	}
	var disagreement error
	if saved.Override != override {
		disagreement = withExitCode(exitError, fmt.Errorf(
			"the platform stored the terminal recording override of cluster '%s' as %q, not %q as requested; "+
				"run 'ankra cluster terminal-recording get' to check it", cluster.Name, saved.Override, override))
	}
	if rendered, renderError := renderStructured(command, saved); rendered || renderError != nil {
		return errors.Join(renderError, disagreement)
	}
	out := command.OutOrStdout()
	if saved.Override == client.TerminalRecordingOverrideInherit {
		_, _ = fmt.Fprintf(out, "Cluster '%s' now follows the organisation's terminal recording mode.\n\n", cluster.Name)
	} else {
		_, _ = fmt.Fprintf(out, "Terminal recording set to %s for cluster '%s'.\n\n", saved.Override, cluster.Name)
	}
	printClusterTerminalRecording(out, saved)
	return disagreement
}

// terminalRecordingSourceSentence says where a cluster's effective mode
// comes from.
func terminalRecordingSourceSentence(source string) string {
	switch source {
	case "default":
		return "the platform's default (neither the organisation nor the cluster has set a mode)"
	case "organisation":
		return "the organisation's mode"
	case "cluster":
		return "the cluster's own mode"
	default:
		return source
	}
}

func printClusterTerminalRecording(out io.Writer, recording *client.ClusterTerminalRecording) {
	_, _ = fmt.Fprintf(out, "  Sessions get:       %s (%s)\n", recording.EffectiveRecordingMode,
		terminalRecordingModeSentence(recording.EffectiveRecordingMode))
	_, _ = fmt.Fprintf(out, "  Comes from:         %s\n", terminalRecordingSourceSentence(recording.Source))
	clusterOverride := recording.Override
	if clusterOverride == client.TerminalRecordingOverrideInherit {
		clusterOverride = "inherit (no mode of its own)"
	}
	_, _ = fmt.Fprintf(out, "  Cluster override:   %s\n", clusterOverride)
	_, _ = fmt.Fprintf(out, "  Organisation mode:  %s\n", recording.OrganisationRecordingMode)
	if recording.UpdatedAt != nil && *recording.UpdatedAt != "" {
		_, _ = fmt.Fprintf(out, "  Override changed:   %s\n", formatTimeAgo(*recording.UpdatedAt))
	}
	_, _ = fmt.Fprintln(out, "\nPort-forwards are never recorded.")
}

func init() {
	clusterCmd.AddCommand(newClusterTerminalRecordingCommand())
}
