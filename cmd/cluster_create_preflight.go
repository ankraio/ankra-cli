package cmd

import (
	"fmt"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

// createPreflightAnnotation marks a provider's `preflight` command. Its RunE
// is the provider's create RunE, which builds the request exactly as a
// create does and, seeing this annotation, sends it to the preflight route
// instead of the create route.
const createPreflightAnnotation = "ankra/create-preflight"

// createPreflightStatusWarn is the status of a check the platform could not
// make; the create goes ahead without it.
const createPreflightStatusWarn = "warn"

// newCreatePreflightCommand returns `ankra cluster <provider> preflight` for
// createCommand. The command runs createCommand's own RunE over the same
// flags (attachCreatePreflight copies them), so the request it checks is the
// one `create` would send with the same arguments.
func newCreatePreflightCommand(createCommand *cobra.Command, providerLabel string, checks string) *cobra.Command {
	return &cobra.Command{
		Use:   "preflight",
		Short: fmt.Sprintf("Check a %s cluster create request without creating anything", providerLabel),
		Long: fmt.Sprintf(`Run the checks a %s create makes, without creating anything: %s.

Each check passes, fails (the create would be refused with that message) or
warns (the platform could not make the check, and a create goes ahead
without it). Exits 8 when a check fails.

Takes the same flags as 'create'.`, providerLabel, checks),
		Annotations: map[string]string{createPreflightAnnotation: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return createCommand.RunE(cmd, args)
		},
	}
}

// attachCreatePreflight gives preflightCommand every flag of createCommand
// and adds it under providerCommand. Call it at the end of the provider's
// init, once the create flags are declared.
//
// The two commands share the very same *pflag.Flag values on purpose, not
// copies: preflight runs the create's RunE, whose request builder reads the
// variables the create's flags are bound to, so a copied flag would parse
// into a variable the builder never reads and preflight would send the
// create's defaults. A process runs one command line, so the sharing is safe;
// tests that run both reset the flags between runs (resetTreeFlags).
func attachCreatePreflight(providerCommand *cobra.Command, createCommand *cobra.Command, preflightCommand *cobra.Command) {
	preflightCommand.Flags().AddFlagSet(createCommand.Flags())
	providerCommand.AddCommand(preflightCommand)
}

// isCreatePreflight reports whether a create RunE runs for the provider's
// `preflight` command rather than for `create`.
func isCreatePreflight(cmd *cobra.Command) bool {
	return cmd.Annotations[createPreflightAnnotation] == "true"
}

// runCreatePreflight sends a create request to the provider's preflight
// route and renders the checks: -o json|yaml prints the answer as it came,
// otherwise a Check/Status/Message table and a verdict line. A check that
// would refuse the create exits 8 (exitBlocked) in every output mode.
func runCreatePreflight(cmd *cobra.Command, providerLabel string, preflight func() (*client.CreatePreflightResult, error)) error {
	result, preflightError := preflight()
	if preflightError != nil {
		return fmt.Errorf("running %s preflight: %w", providerLabel, preflightError)
	}

	uncheckedChecks := 0
	for _, item := range result.Items {
		if item.Status == createPreflightStatusWarn {
			uncheckedChecks++
		}
	}

	handled, renderError := renderStructured(cmd, result)
	if renderError != nil {
		return renderError
	}
	if !handled {
		out := cmd.OutOrStdout()
		checksTable := table.NewWriter()
		checksTable.SetOutputMirror(out)
		checksTable.SetStyle(table.StyleRounded)
		checksTable.AppendHeader(table.Row{"Check", "Status", "Message"})
		for _, item := range result.Items {
			checksTable.AppendRow(table.Row{item.Check, item.Status, item.Message})
		}
		checksTable.Render()
		switch {
		case !result.CanProceed:
		case uncheckedChecks > 0:
			_, _ = fmt.Fprintln(out, text.FgYellow.Sprintf(
				"\nPreflight passed, but %d %s could not be made: a create goes ahead without %s.",
				uncheckedChecks, pluralise(uncheckedChecks, "check", "checks"), pluralise(uncheckedChecks, "it", "them")))
		default:
			_, _ = fmt.Fprintln(out, text.FgGreen.Sprint("\nPreflight passed: the cluster can be created."))
		}
	}
	if result.CanProceed {
		return nil
	}
	return withExitCode(exitBlocked, fmt.Errorf(
		"preflight failed: the %s create would be refused; resolve the failed checks before creating the cluster", providerLabel))
}
