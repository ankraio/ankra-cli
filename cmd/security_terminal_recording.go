package cmd

// `ankra security terminal-recording get|set` (ankra-ap7b1z, support ticket
// 1397): the organisation's terminal recording mode, which decides whether
// the platform keeps what was typed and printed in a pod-terminal session
// and in a kubectl exec or attach through the Ankra kube gateway, or only
// the facts of the session. A cluster can override it with `ankra cluster
// terminal-recording set`.

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// terminalRecordingModesHelp says what each mode keeps; every command of the
// family quotes it, so the organisation and cluster help cannot drift.
const terminalRecordingModesHelp = `  full           the default. Every pod-terminal session and every kubectl
                 exec or attach through the Ankra kube gateway is recorded:
                 what was typed and everything printed, up to 4 MiB per
                 session, kept for 90 days.
  metadata_only  no transcript is kept: nothing typed and nothing printed.
                 The session itself is still recorded, with its
                 open_pod_terminal audit row: who opened it, when, and the
                 cluster, namespace, pod, container, shell and command.

Port-forwards are never recorded, under either mode.`

// terminalRecordingPermissionHelp is the shared sentence on who may change a
// mode and what a change leaves behind.
const terminalRecordingPermissionHelp = `Reading the mode needs security.read. Changing it needs the organisation
manage permission (organisation admins and owners), and every change is
recorded in the organisation audit log with who made it.`

// terminalRecordingModes are the values `security terminal-recording set`
// takes.
var terminalRecordingModes = []string{client.TerminalRecordingModeFull, client.TerminalRecordingModeMetadataOnly}

// parseTerminalRecordingValue checks a mode argument against the values the
// command takes, before anything is sent.
func parseTerminalRecordingValue(argument string, allowed []string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(argument))
	for _, candidate := range allowed {
		if value == candidate {
			return value, nil
		}
	}
	return "", withExitCode(exitUsage, fmt.Errorf("%q is not a terminal recording mode: use %s", argument, strings.Join(allowed, ", ")))
}

// terminalRecordingRouteError names the operation on a refusal from the
// organisation route. The router's own 404 is a platform that predates the
// setting, which exits 1, not the not-found code a script would read as
// "nothing to do"; every other answer keeps the exit code its status maps
// to (403 exits 7).
func terminalRecordingRouteError(operation string, apiError error) error {
	if isRouteAbsent(apiError) {
		return withExitCode(exitError, fmt.Errorf(
			"%s: this Ankra platform does not serve the terminal recording setting yet (it answered 404)", operation))
	}
	return fmt.Errorf("%s: %w", operation, apiError)
}

// terminalRecordingModeSentence is one line on what a mode keeps.
func terminalRecordingModeSentence(mode string) string {
	switch mode {
	case client.TerminalRecordingModeFull:
		return "sessions are recorded in full: what was typed and what was printed (up to 4 MiB per session, kept 90 days)"
	case client.TerminalRecordingModeMetadataOnly:
		return "no transcript is kept: only who opened which session, when, and where"
	default:
		return "a mode this version of the CLI does not know"
	}
}

var securityTerminalRecordingCmd = &cobra.Command{
	Use:   "terminal-recording",
	Short: "Whether pod-terminal and kubectl exec sessions are recorded in full or as metadata only",
	Long: `The organisation's terminal recording mode decides what the platform keeps of a
pod-terminal session opened through Ankra, and of a kubectl exec or attach
through the Ankra kube gateway:

` + terminalRecordingModesHelp + `

A cluster can override the organisation's mode with 'ankra cluster
terminal-recording set'; 'get' here lists every cluster that does. The mode
is the organisation's whatever the project you act in.

` + terminalRecordingPermissionHelp,
}

var securityTerminalRecordingGetCmd = &cobra.Command{
	Use:   "get",
	Short: "Show the organisation's terminal recording mode and the clusters that override it",
	Long: `Show the organisation's terminal recording mode, whether it is still the
platform's default, and every cluster with a mode of its own.

` + terminalRecordingModesHelp + `

Needs security.read. -o json prints the platform's answer as it is.`,
	Example: `  ankra security terminal-recording get
  ankra security terminal-recording get -o json`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		settings, readError := apiClient.GetTerminalRecordingSettings()
		if readError != nil {
			return terminalRecordingRouteError("reading the terminal recording setting", readError)
		}
		if rendered, renderError := renderStructured(cmd, settings); rendered || renderError != nil {
			return renderError
		}
		renderTerminalRecordingSettings(cmd.OutOrStdout(), settings)
		return nil
	},
}

var securityTerminalRecordingSetCmd = &cobra.Command{
	Use:       "set <full|metadata_only>",
	Short:     "Set the organisation's terminal recording mode (needs organisation manage)",
	ValidArgs: terminalRecordingModes,
	Long: `Set the organisation's terminal recording mode. Clusters with a mode of their
own keep it; 'ankra cluster terminal-recording set inherit' puts one back on
the organisation's mode.

` + terminalRecordingModesHelp + `

` + terminalRecordingPermissionHelp,
	Example: `  ankra security terminal-recording set metadata_only
  ankra security terminal-recording set full -o json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		mode, parseError := parseTerminalRecordingValue(args[0], terminalRecordingModes)
		if parseError != nil {
			return parseError
		}
		saved, updateError := apiClient.UpdateTerminalRecordingSettings(client.TerminalRecordingSettingsUpdate{RecordingMode: mode})
		if updateError != nil {
			return terminalRecordingRouteError("changing the terminal recording setting", updateError)
		}
		var disagreement error
		if saved.RecordingMode != mode {
			disagreement = withExitCode(exitError, fmt.Errorf(
				"the platform stored the organisation's terminal recording mode as %q, not %q as requested; "+
					"run 'ankra security terminal-recording get' to check it", saved.RecordingMode, mode))
		}
		if rendered, renderError := renderStructured(cmd, saved); rendered || renderError != nil {
			return errors.Join(renderError, disagreement)
		}
		out := cmd.OutOrStdout()
		_, _ = fmt.Fprintf(out, "Terminal recording set to %s for the organisation.\n", saved.RecordingMode)
		renderTerminalRecordingSettings(out, saved)
		return disagreement
	},
}

func renderTerminalRecordingSettings(out io.Writer, settings *client.TerminalRecordingSettings) {
	_, _ = fmt.Fprintf(out, "Terminal recording: %s\n", settings.RecordingMode)
	_, _ = fmt.Fprintf(out, "  %s\n", terminalRecordingModeSentence(settings.RecordingMode))
	switch {
	case settings.IsDefault:
		_, _ = fmt.Fprintln(out, "This is the platform's default: nobody in the organisation has set it. Change it with 'ankra security terminal-recording set'.")
	case settings.UpdatedAt != nil && *settings.UpdatedAt != "":
		_, _ = fmt.Fprintf(out, "Set by the organisation, last changed %s.\n", formatTimeAgo(*settings.UpdatedAt))
	default:
		_, _ = fmt.Fprintln(out, "Set by the organisation.")
	}
	_, _ = fmt.Fprintln(out, "Port-forwards are never recorded.")
	if len(settings.ClusterOverrides) == 0 {
		_, _ = fmt.Fprintln(out, "\nNo cluster overrides it: every cluster follows the organisation's mode.")
		return
	}
	_, _ = fmt.Fprintf(out, "\n%d %s:\n", len(settings.ClusterOverrides),
		pluralise(len(settings.ClusterOverrides), "cluster has a mode of its own", "clusters have a mode of their own"))
	writer := newSecurityTable(out)
	writer.AppendHeader(table.Row{"Cluster", "Mode", "Changed", "Cluster ID"})
	for _, override := range settings.ClusterOverrides {
		changed := "-"
		if override.UpdatedAt != "" {
			changed = formatTimeAgo(override.UpdatedAt)
		}
		writer.AppendRow(table.Row{override.ClusterName, override.RecordingMode, changed, override.ClusterID})
	}
	writer.Render()
}

func init() {
	securityCmd.AddCommand(securityTerminalRecordingCmd)
	securityTerminalRecordingCmd.AddCommand(securityTerminalRecordingGetCmd, securityTerminalRecordingSetCmd)
	registerStructuredOutputFlags(securityTerminalRecordingGetCmd, securityTerminalRecordingSetCmd)
}
