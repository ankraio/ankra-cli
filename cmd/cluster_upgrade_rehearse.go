package cmd

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// The platform's own refusal sentences the rehearsal commands key on.
const (
	// upgradeRehearsalReportNotReadyDetail is a report asked for before the
	// rehearsal wrote one: not a failure, the rehearsal is still running.
	upgradeRehearsalReportNotReadyDetail = "The upgrade rehearsal has no report yet"
)

// errUpgradeRehearsalsNotEnabled is the routes' answer while upgrade
// rehearsals are off for the organisation, or on a platform without them.
var errUpgradeRehearsalsNotEnabled = errors.New(
	"upgrade rehearsals are not enabled for this organisation, or the platform does not offer them yet")

var clusterUpgradeRehearseCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "rehearse <cluster_id|name> <target_version>",
	Short: "Rehearse a Kubernetes upgrade on a throwaway copy of a cluster, without touching the cluster",
	Long: `Rehearse a Kubernetes upgrade of a cluster on a twin Ankra builds from it.

The twin runs in Ankra's own rehearsal account, never in your organisation, and the
organisation is not charged for it. It is built at the cluster's current version, seeded
from the cluster's last state capture, quarantined (no egress, no load balancers, no
GitOps, no sync back), then upgraded one minor at a time to <target_version>, verified
after every hop, reported on and torn down. The cluster itself is never changed.

The command first shows the estimate: the version path from the release the control
planes were observed to run, the twin's servers, the expected hours, what it costs Ankra
and when the twin is torn down at the latest. It then asks before starting; --yes answers
for you, and without a terminal --yes is required. --reason is recorded as the
organisation's consent to copy the cluster's state into the rehearsal account, and is
required to start one.

Starting a rehearsal needs clusters.operate on the cluster and a member of the
organisation: an API token of a service account cannot consent to one. Follow it with
'ankra cluster upgrade rehearsals get <cluster_id|name> <rehearsal_id>'.

Exit codes: 0 started (or estimated, with --estimate-only), 2 a missing --reason or no
terminal to confirm on, 3 the cluster is not found or rehearsals are not enabled for the
organisation, 4 the start was declined, 7 a missing permission, 8 the platform refused to
rehearse this cluster or target (nothing was started).

Examples:
  ankra cluster upgrade rehearse my-cluster v1.34 --estimate-only
  ankra cluster upgrade rehearse my-cluster v1.34.2 --reason "rehearse before the Friday window"
  ankra cluster upgrade rehearse my-cluster v1.34.2 --reason "nightly check" --yes -o json`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		format, formatError := structuredFormatFromFlags(cmd)
		if formatError != nil {
			return formatError
		}
		estimateOnly, _ := cmd.Flags().GetBool("estimate-only")
		consentReason, _ := cmd.Flags().GetString("reason")
		consentReason = strings.TrimSpace(consentReason)
		if !estimateOnly && consentReason == "" {
			return withExitCode(exitUsage, errors.New(
				"--reason is required to start a rehearsal: it is recorded as the organisation's consent "+
					"to copy the cluster's state into Ankra's rehearsal account (or pass --estimate-only)"))
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		estimate, estimateError := apiClient.EstimateUpgradeRehearsal(clusterID, args[1])
		if estimateError != nil {
			return upgradeRehearsalError("estimating the upgrade rehearsal", estimateError, exitBlocked)
		}
		if estimateOnly {
			written, renderError := renderStructured(cmd, estimate)
			if renderError != nil || written {
				return renderError
			}
			printUpgradeRehearsalEstimate(cmd.OutOrStdout(), estimate.Estimate)
			return nil
		}
		errOut := cmd.ErrOrStderr()
		printUpgradeRehearsalEstimate(errOut, estimate.Estimate)
		yes, _ := cmd.Flags().GetBool("yes")
		if !yes {
			if !promptIsInteractive(cmd.InOrStdin()) {
				return withExitCode(exitUsage, errors.New(
					"starting an upgrade rehearsal copies the cluster's state into Ankra's rehearsal account and needs "+
						"confirmation, but there is no terminal to ask on; re-run with --yes to confirm"))
			}
			if promptError := confirmPrompt(cmd.InOrStdin(), errOut, "\nStart the rehearsal? [y/N]: ", false); promptError != nil {
				if errors.Is(promptError, errCancelled) {
					return promptError
				}
				return fmt.Errorf("reading the confirmation: %w", promptError)
			}
		}
		started, startError := apiClient.StartUpgradeRehearsal(clusterID, args[1], consentReason)
		if startError != nil {
			return upgradeRehearsalError("starting the upgrade rehearsal", startError, exitBlocked)
		}
		if format != outputDefault {
			_, renderError := renderStructured(cmd, started)
			return renderError
		}
		out := cmd.OutOrStdout()
		_, _ = fmt.Fprintf(out, "Upgrade rehearsal %s started (%s).\n", started.Rehearsal.ID, started.Rehearsal.Status)
		_, _ = fmt.Fprintf(out, "Follow it with 'ankra cluster upgrade rehearsals get %s %s'.\n", args[0], started.Rehearsal.ID)
		return nil
	},
})

var clusterUpgradeRehearsalsCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "rehearsals <cluster_id|name>",
	Short: "List a cluster's upgrade rehearsals",
	Long: `List the upgrade rehearsals of a cluster, newest first.

A rehearsal is live while it is queued, running, kept or tearing down, and ends
finished, failed or cancelled. 'rehearsals get' shows one, 'rehearsals report' reads
its report and 'rehearsals cancel' stops it. None of these show the twin cluster: it
runs in Ankra's rehearsal account.

Exit codes: 0 success, 3 the cluster is not found or rehearsals are not enabled for the
organisation, 7 a missing permission (clusters.read).

Examples:
  ankra cluster upgrade rehearsals my-cluster
  ankra cluster upgrade rehearsals my-cluster -o json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		listed, listError := apiClient.ListUpgradeRehearsals(clusterID)
		if listError != nil {
			return upgradeRehearsalError("listing upgrade rehearsals", listError, exitError)
		}
		written, renderError := renderStructured(cmd, listed)
		if renderError != nil || written {
			return renderError
		}
		printUpgradeRehearsalList(cmd.OutOrStdout(), listed)
		return nil
	},
})

var clusterUpgradeRehearsalGetCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "get <cluster_id|name> <rehearsal_id>",
	Short: "Show one upgrade rehearsal of a cluster",
	Long: `Show one upgrade rehearsal of a cluster: its status and phase, the versions it steps
through, its verdict once it has a report, its estimated and actual cost to Ankra, who
started it and why, and when its twin is torn down at the latest.

Exit codes: 0 success, 3 the cluster or rehearsal is not found or rehearsals are not
enabled for the organisation, 7 a missing permission (clusters.read).

Examples:
  ankra cluster upgrade rehearsals get my-cluster 0b7c4d52-5f6a-4b8c-9d0e-1f2a3b4c5d6e
  ankra cluster upgrade rehearsals get my-cluster 0b7c4d52-5f6a-4b8c-9d0e-1f2a3b4c5d6e -o json`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		rehearsal, getError := apiClient.GetUpgradeRehearsal(clusterID, args[1])
		if getError != nil {
			return upgradeRehearsalError("reading the upgrade rehearsal", getError, exitError)
		}
		written, renderError := renderStructured(cmd, rehearsal)
		if renderError != nil || written {
			return renderError
		}
		printUpgradeRehearsal(cmd.OutOrStdout(), rehearsal.Rehearsal)
		return nil
	},
})

var clusterUpgradeRehearsalReportCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "report <cluster_id|name> <rehearsal_id>",
	Short: "Show an upgrade rehearsal's report",
	Long: `Show the report of an upgrade rehearsal: the verdict, every hop and phase, what was
not checked, the twin's isolation and the proof that it was torn down.

Without -o it prints the page the platform renders from the report; -o json or -o yaml
print the report itself.

Exit codes: 0 success, 3 the cluster or rehearsal is not found or rehearsals are not
enabled, 7 a missing permission (clusters.read), 9 the rehearsal has not written its
report yet (it is still running; try again later).

Examples:
  ankra cluster upgrade rehearsals report my-cluster 0b7c4d52-5f6a-4b8c-9d0e-1f2a3b4c5d6e
  ankra cluster upgrade rehearsals report my-cluster 0b7c4d52-5f6a-4b8c-9d0e-1f2a3b4c5d6e -o json`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		format, formatError := structuredFormatFromFlags(cmd)
		if formatError != nil {
			return formatError
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		if format == outputDefault {
			page, reportError := apiClient.GetUpgradeRehearsalReportMarkdown(cmd.Context(), clusterID, args[1])
			if reportError != nil {
				return upgradeRehearsalError("reading the upgrade rehearsal report", reportError, exitError)
			}
			if page != "" && !strings.HasSuffix(page, "\n") {
				page += "\n"
			}
			_, _ = io.WriteString(cmd.OutOrStdout(), page)
			return nil
		}
		report, reportError := apiClient.GetUpgradeRehearsalReport(clusterID, args[1])
		if reportError != nil {
			return upgradeRehearsalError("reading the upgrade rehearsal report", reportError, exitError)
		}
		_, renderError := renderStructured(cmd, report)
		return renderError
	},
})

var clusterUpgradeRehearsalCancelCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "cancel <cluster_id|name> <rehearsal_id>",
	Short: "Stop an upgrade rehearsal and tear its twin down",
	Long: `Stop an upgrade rehearsal. The twin is torn down on the platform's next pass and the
rehearsal ends cancelled, without a verdict. Asks first; --yes answers for you.

Exit codes: 0 the cancel was recorded, 1 the rehearsal already ended, 3 the cluster or
rehearsal is not found or rehearsals are not enabled, 4 declined, 7 a missing permission
(clusters.operate).

Examples:
  ankra cluster upgrade rehearsals cancel my-cluster 0b7c4d52-5f6a-4b8c-9d0e-1f2a3b4c5d6e --yes`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		format, formatError := structuredFormatFromFlags(cmd)
		if formatError != nil {
			return formatError
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		yes, _ := cmd.Flags().GetBool("yes")
		if !yes {
			if !promptIsInteractive(cmd.InOrStdin()) {
				return withExitCode(exitUsage, errors.New(
					"cancelling an upgrade rehearsal needs confirmation, but there is no terminal to ask on; re-run with --yes"))
			}
			message := fmt.Sprintf("Cancel upgrade rehearsal %s and tear its twin down? [y/N]: ", args[1])
			if promptError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(), message, false); promptError != nil {
				if errors.Is(promptError, errCancelled) {
					return promptError
				}
				return fmt.Errorf("reading the confirmation: %w", promptError)
			}
		}
		cancelled, cancelError := apiClient.CancelUpgradeRehearsal(clusterID, args[1])
		if cancelError != nil {
			return upgradeRehearsalError("cancelling the upgrade rehearsal", cancelError, exitError)
		}
		if format != outputDefault {
			_, renderError := renderStructured(cmd, cancelled)
			return renderError
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Cancel of upgrade rehearsal %s recorded; its twin is torn down on the next pass.\n",
			cancelled.Rehearsal.ID)
		return nil
	},
})

// upgradeRehearsalError maps a refusal from the rehearsal routes onto what
// the user can act on. The routes' bare "Not Found" is rehearsals being off
// for the organisation (or a platform without them), exit 3 like a cluster
// or rehearsal the platform names as not found. A 403 is a missing
// permission, or a caller who cannot consent to a rehearsal, exit 7. The
// report a rehearsal has not written yet exits 9: nothing failed. Any other
// 409 is the platform refusing the request with its reason, and exits
// conflictCode: 8 for an estimate or a start (nothing was started), 1 for a
// cancel of a rehearsal that already ended. Anything else, such as a 503 from
// a platform whose rehearsals are not available, exits 1 (exitError) with
// the platform's words.
func upgradeRehearsalError(operation string, apiError error, conflictCode int) error {
	var denied *client.PermissionDeniedError
	if errors.As(apiError, &denied) {
		return withExitCode(exitForbidden, fmt.Errorf("%s: %w", operation, apiError))
	}
	var unexpected *client.UnexpectedResponseError
	if !errors.As(apiError, &unexpected) {
		return fmt.Errorf("%s: %w", operation, apiError)
	}
	switch {
	case unexpected.StatusCode == http.StatusNotFound && (unexpected.Detail == "" || unexpected.Detail == routeAbsentDetail):
		return withExitCode(exitNotFound, fmt.Errorf("%s: %w", operation, errUpgradeRehearsalsNotEnabled))
	case unexpected.StatusCode == http.StatusNotFound:
		return withExitCode(exitNotFound, fmt.Errorf("%s: %w", operation, apiError))
	case unexpected.StatusCode == http.StatusForbidden:
		return withExitCode(exitForbidden, fmt.Errorf("%s: %w", operation, apiError))
	case unexpected.StatusCode == http.StatusConflict && unexpected.Detail == upgradeRehearsalReportNotReadyDetail:
		return withExitCode(exitWaiting, fmt.Errorf("%s: %w; the rehearsal is still running", operation, apiError))
	case unexpected.StatusCode == http.StatusConflict:
		return withExitCode(conflictCode, fmt.Errorf("%s: %w", operation, apiError))
	}
	return withExitCode(exitError, fmt.Errorf("%s: %w", operation, apiError))
}

// upgradeRehearsalCost renders a cost in cents, saying so when it is unknown
// rather than showing zero.
func upgradeRehearsalCost(cents *int64, currency string) string {
	if cents == nil {
		return "unknown (a plan the twin needs has no price)"
	}
	return fmt.Sprintf("%s %d.%02d", currency, *cents/100, *cents%100)
}

// printUpgradeRehearsalEstimate renders an estimate.
func printUpgradeRehearsalEstimate(out io.Writer, estimate client.UpgradeRehearsalEstimate) {
	_, _ = fmt.Fprintf(out, "Upgrade rehearsal to %s\n", estimate.TargetVersion)
	_, _ = fmt.Fprintf(out, "  From:             %s (the control planes' observed release)\n", estimate.SourceVersion)
	_, _ = fmt.Fprintf(out, "  Hops:             %s\n", strings.Join(estimate.VersionPath, " -> "))
	_, _ = fmt.Fprintf(out, "  Twin servers:     %d, in Ankra's rehearsal account\n", estimate.Servers)
	_, _ = fmt.Fprintf(out, "  Expected:         %.1f hours\n", estimate.EstimatedHours)
	_, _ = fmt.Fprintf(out, "  Torn down after:  %.1f hours at the latest\n", estimate.TeardownAfterHours)
	_, _ = fmt.Fprintf(out, "  Cost to Ankra:    %s (your organisation is not charged)\n",
		upgradeRehearsalCost(estimate.EstimateCents, estimate.Currency))
}

// printUpgradeRehearsal renders one rehearsal.
func printUpgradeRehearsal(out io.Writer, rehearsal client.UpgradeRehearsal) {
	_, _ = fmt.Fprintf(out, "Upgrade rehearsal %s\n", rehearsal.ID)
	_, _ = fmt.Fprintf(out, "  Status:           %s (%s)\n", rehearsal.Status, rehearsal.Phase)
	_, _ = fmt.Fprintf(out, "  Hops:             %s -> %s\n", rehearsal.SourceVersion, strings.Join(rehearsal.VersionPath, " -> "))
	verdict := rehearsal.Verdict
	if !rehearsal.HasReport {
		verdict = "no report yet"
	}
	_, _ = fmt.Fprintf(out, "  Verdict:          %s\n", verdict)
	if rehearsal.FailureReason != "" {
		_, _ = fmt.Fprintf(out, "  Failure:          %s\n", rehearsal.FailureReason)
	}
	_, _ = fmt.Fprintf(out, "  Estimated cost:   %s\n", upgradeRehearsalCost(rehearsal.EstimateCents, rehearsal.Currency))
	if rehearsal.ActualCents != nil {
		_, _ = fmt.Fprintf(out, "  Actual cost:      %s\n", upgradeRehearsalCost(rehearsal.ActualCents, rehearsal.Currency))
	}
	_, _ = fmt.Fprintf(out, "  Started:          %s by %s\n", rehearsal.CreatedAt, rehearsal.RequestedBy)
	_, _ = fmt.Fprintf(out, "  Reason:           %s\n", rehearsal.ConsentReason)
	_, _ = fmt.Fprintf(out, "  Torn down by:     %s\n", rehearsal.DeadlineAt)
	if rehearsal.CancelRequestedAt != nil {
		_, _ = fmt.Fprintf(out, "  Cancel asked:     %s\n", *rehearsal.CancelRequestedAt)
	}
	if rehearsal.FinishedAt != nil {
		_, _ = fmt.Fprintf(out, "  Finished:         %s\n", *rehearsal.FinishedAt)
	}
}

// printUpgradeRehearsalList renders a cluster's rehearsals as a table, and
// says when the platform left older ones out.
func printUpgradeRehearsalList(out io.Writer, listed *client.UpgradeRehearsalListResponse) {
	if len(listed.Rehearsals) == 0 {
		_, _ = fmt.Fprintln(out, "No upgrade rehearsals for this cluster.")
		return
	}
	rehearsalsTable := table.NewWriter()
	rehearsalsTable.SetOutputMirror(out)
	rehearsalsTable.SetStyle(table.StyleRounded)
	rehearsalsTable.AppendHeader(table.Row{"ID", "Status", "Phase", "From", "To", "Verdict", "Started"})
	for _, rehearsal := range listed.Rehearsals {
		target := ""
		if len(rehearsal.VersionPath) > 0 {
			target = rehearsal.VersionPath[len(rehearsal.VersionPath)-1]
		}
		verdict := rehearsal.Verdict
		if !rehearsal.HasReport {
			verdict = "-"
		}
		rehearsalsTable.AppendRow(table.Row{rehearsal.ID, rehearsal.Status, rehearsal.Phase, rehearsal.SourceVersion,
			target, verdict, rehearsal.CreatedAt})
	}
	rehearsalsTable.Render()
	if listed.Truncated {
		_, _ = fmt.Fprintf(out, "Showing the newest %d; older rehearsals were left out.\n", len(listed.Rehearsals))
	}
}

func init() {
	clusterUpgradeRehearseCmd.Flags().String("reason", "",
		"why the rehearsal is run; recorded as the organisation's consent (required unless --estimate-only)")
	clusterUpgradeRehearseCmd.Flags().Bool("estimate-only", false, "show the estimate and start nothing")
	clusterUpgradeRehearseCmd.Flags().BoolP("yes", "y", false, "start without asking")
	registerStructuredOutputFlags(clusterUpgradeRehearseCmd)
	clusterUpgradeCmd.AddCommand(clusterUpgradeRehearseCmd)

	registerStructuredOutputFlags(clusterUpgradeRehearsalsCmd)
	registerStructuredOutputFlags(clusterUpgradeRehearsalGetCmd)
	registerStructuredOutputFlags(clusterUpgradeRehearsalReportCmd)
	clusterUpgradeRehearsalCancelCmd.Flags().BoolP("yes", "y", false, "cancel without asking")
	registerStructuredOutputFlags(clusterUpgradeRehearsalCancelCmd)
	clusterUpgradeRehearsalsCmd.AddCommand(clusterUpgradeRehearsalGetCmd, clusterUpgradeRehearsalReportCmd,
		clusterUpgradeRehearsalCancelCmd)
	clusterUpgradeCmd.AddCommand(clusterUpgradeRehearsalsCmd)
}
