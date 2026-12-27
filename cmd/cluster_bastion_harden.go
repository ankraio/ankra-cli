package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// bastionHardenDefaultTimeout sits above the 220 seconds the platform holds
// the call for the job's report.
const bastionHardenDefaultTimeout = 5 * time.Minute

const (
	bastionActionDisablePasswordLogin = "disable_password_auth"
	bastionActionRevert               = "revert_hardening"
	bastionActionRepairPrivateRoute   = "repair_private_default_route"

	bastionPrivateRouteHealthy       = "healthy"
	bastionPrivateRouteConverged     = "converged"
	bastionPrivateRouteAppliesAtBoot = "applies_at_boot"
	bastionPrivateRouteNotConverged  = "not_converged"
	bastionPrivateRouteRefused       = "refused"
)

var bastionHardenActions = []string{
	bastionActionDisablePasswordLogin, "disable_x11_forwarding", "restrict_root_login",
	"tighten_auth_limits", bastionActionRevert, bastionActionRepairPrivateRoute,
}

// withBastionHarden adds the harden command to a provider's bastion group.
// kind is the provider segment of the route. Only providers whose bastion the
// platform can harden get it.
func withBastionHarden(bastionCommand *cobra.Command, kind string) *cobra.Command {
	hardenCommand := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:   "harden <cluster_id|name>",
		Short: "Tighten the SSH settings of the bastion, or take that back",
		Long: `Tighten the SSH settings of the cluster's bastion. Without --action it applies the
whole set. The actions are:

  disable_password_auth         accept SSH keys only
  disable_x11_forwarding        turn X11 forwarding off
  restrict_root_login           let root sign in with a key only
  tighten_auth_limits           allow fewer and shorter sign-in attempts
  revert_hardening              remove the settings Ankra added (on its own only)
  repair_private_default_route  repair the bastion's private default route (on its
                                own only)

Ankra checks the new SSH configuration before it takes effect, goes back when the
check fails, and opens a new connection afterwards. It refuses to turn password
login off while the bastion shows password logins in the last 7 days, unless
--acknowledge-password-lockout says those people have a working key.

The command waits for the result. Exit 8 means Ankra refused
and changed nothing; exit 5 means it is still running.`,
		Example: fmt.Sprintf(`  ankra cluster %[1]s bastion harden prod
  ankra cluster %[1]s bastion harden prod --action disable_x11_forwarding,tighten_auth_limits
  ankra cluster %[1]s bastion harden prod --action revert_hardening --yes`, kind),
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runBastionHarden(command, kind, arguments[0])
		},
	})
	hardenCommand.Flags().StringSlice("action", nil, "Only this action (repeat or comma-separate; default: the whole set)")
	hardenCommand.Flags().Bool("acknowledge-password-lockout", false, "Turn password login off although people signed in with a password in the last 7 days")
	hardenCommand.Flags().Duration("timeout", bastionHardenDefaultTimeout, "Maximum time to wait for the result")
	hardenCommand.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(hardenCommand)
	bastionCommand.AddCommand(hardenCommand)
	return bastionCommand
}

func bastionHardenRequestFromFlags(command *cobra.Command) (client.BastionHardenRequest, error) {
	request := client.BastionHardenRequest{}
	request.AcknowledgePasswordLockout, _ = command.Flags().GetBool("acknowledge-password-lockout")
	given, _ := command.Flags().GetStringSlice("action")
	for _, action := range given {
		action = strings.TrimSpace(action)
		if !slices.Contains(bastionHardenActions, action) {
			return request, withExitCode(exitUsage, fmt.Errorf("--action %q is not one of: %s", action, strings.Join(bastionHardenActions, ", ")))
		}
		if !slices.Contains(request.Actions, action) {
			request.Actions = append(request.Actions, action)
		}
	}
	for _, alone := range []string{bastionActionRevert, bastionActionRepairPrivateRoute} {
		if len(request.Actions) > 1 && slices.Contains(request.Actions, alone) {
			return request, withExitCode(exitUsage, fmt.Errorf("%s cannot be combined with other actions", alone))
		}
	}
	return request, nil
}

func bastionHardenConsequence(clusterArgument string, request client.BastionHardenRequest) string {
	switch {
	case slices.Equal(request.Actions, []string{bastionActionRevert}):
		return fmt.Sprintf("This removes the SSH hardening Ankra added to the bastion of cluster '%s'.", clusterArgument)
	case slices.Equal(request.Actions, []string{bastionActionRepairPrivateRoute}):
		return fmt.Sprintf("This repairs the private default route of the bastion of cluster '%s', which its nodes can depend on.", clusterArgument)
	}
	consequence := fmt.Sprintf("This changes how people sign in over SSH to the bastion of cluster '%s'.", clusterArgument)
	if len(request.Actions) == 0 || slices.Contains(request.Actions, bastionActionDisablePasswordLogin) {
		consequence += " Password login is turned off: anyone without a working key is locked out."
	}
	return consequence
}

func runBastionHarden(command *cobra.Command, kind string, clusterArgument string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	request, requestError := bastionHardenRequestFromFlags(command)
	if requestError != nil {
		return requestError
	}
	clusterID, resolveError := resolveClusterArg(clusterArgument)
	if resolveError != nil {
		return resolveError
	}
	if confirmError := confirmOrganisationChange(command, bastionHardenConsequence(clusterArgument, request)); confirmError != nil {
		return confirmError
	}
	timeout, _ := command.Flags().GetDuration("timeout")
	parent := command.Context()
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	result, hardenError := apiClient.HardenBastion(ctx, kind, clusterID, request)
	if hardenError != nil {
		if errors.Is(hardenError, context.DeadlineExceeded) {
			return withExitCode(exitWaitTimeout, fmt.Errorf(
				"no result for the bastion of cluster '%s' within %s; the change may still be running, see 'ankra cluster operations list --cluster %s': %w",
				clusterArgument, timeout, clusterArgument, hardenError))
		}
		action := fmt.Sprintf("hardening the bastion of cluster '%s'", clusterArgument)
		if unconfirmed := unconfirmedWrite(action, "ankra cluster operations list --cluster "+clusterArgument, hardenError); unconfirmed != nil {
			return unconfirmed
		}
		return fmt.Errorf("%s: %w", action, hardenError)
	}
	if format != outputDefault {
		if encodeError := encodeStructured(command.OutOrStdout(), format, result); encodeError != nil {
			return encodeError
		}
		return bastionHardenOutcome(io.Discard, clusterArgument, request, result)
	}
	return bastionHardenOutcome(command.OutOrStdout(), clusterArgument, request, result)
}

// bastionHardenOutcome prints what the run did and turns everything but a
// change that is live and proven into an error, so a script never reads a
// refused or unfinished run as a hardened bastion.
func bastionHardenOutcome(out io.Writer, clusterArgument string, request client.BastionHardenRequest, result *client.BastionHardenResult) error {
	if !result.Completed {
		return withExitCode(exitWaitTimeout, fmt.Errorf(
			"the change is still running as operation %s; follow it with 'ankra cluster operations list %s --cluster %s'",
			result.OperationID, result.OperationID, clusterArgument))
	}
	if result.ErrorExcerpt != "" {
		return withExitCode(exitError, fmt.Errorf("the change failed: %s", result.ErrorExcerpt))
	}
	report := result.Report
	switch {
	case report == nil:
		return withExitCode(exitError, fmt.Errorf("the run ended without a report, so whether anything changed is not known; see operation %s", result.OperationID))
	case report.Refused:
		return withExitCode(exitBlocked, fmt.Errorf("the platform refused and nothing changed: %s", report.RefusalReason))
	case slices.Contains(request.Actions, bastionActionRepairPrivateRoute):
		return bastionPrivateRouteOutcome(out, clusterArgument, report)
	case !report.Applied:
		reason := report.Detail
		if reason == "" && report.Validation != nil && !report.Validation.Passed {
			reason = "the new SSH configuration did not pass its check: " + report.Validation.Detail
		}
		if reason == "" {
			reason = "the platform gave no reason"
		}
		return withExitCode(exitError, fmt.Errorf("the change did not take effect: %s", reason))
	}
	_, _ = fmt.Fprintf(out, "Changed the bastion of cluster '%s'.\n", clusterArgument)
	if report.Detail != "" {
		_, _ = fmt.Fprintln(out, report.Detail)
	}
	switch {
	case report.FreshConnectionCheck == nil:
		return withExitCode(exitError, errors.New("the change is live, but the platform did not say whether a new SSH connection works; check that you can still sign in"))
	case !report.FreshConnectionCheck.Passed:
		return withExitCode(exitError, fmt.Errorf("the change is live, but a new SSH connection failed: %s", report.FreshConnectionCheck.Detail))
	case report.FullyEffective == nil:
		return withExitCode(exitError, errors.New("the change is live, but the platform did not say whether all of it is in effect"))
	case !*report.FullyEffective:
		return withExitCode(exitError, errors.New("the change is only partly in effect; the bastion's own SSH configuration overrides some of it"))
	}
	return nil
}

// bastionPrivateRouteOutcome reads the repair of the private default route,
// which has a verdict of its own: written is not the same as in effect.
func bastionPrivateRouteOutcome(out io.Writer, clusterArgument string, report *client.BastionHardenReport) error {
	outcome := ""
	if report.PrivateRoute != nil {
		outcome = report.PrivateRoute.Outcome
	}
	switch outcome {
	case bastionPrivateRouteHealthy:
		_, _ = fmt.Fprintf(out, "The private default route of the bastion of cluster '%s' needs no repair.\n", clusterArgument)
		return nil
	case bastionPrivateRouteConverged:
		_, _ = fmt.Fprintf(out, "Repaired the private default route of the bastion of cluster '%s'.\n", clusterArgument)
		return nil
	case bastionPrivateRouteAppliesAtBoot:
		return withExitCode(exitError, fmt.Errorf("the repair is in place but not in effect until the bastion restarts: %s", report.Detail))
	case bastionPrivateRouteNotConverged, bastionPrivateRouteRefused:
		return withExitCode(exitError, fmt.Errorf("the private default route is not repaired: %s", report.Detail))
	default:
		return withExitCode(exitError, fmt.Errorf(
			"whether the private default route is repaired is not known: the run gave no verdict this CLI can read (%s). %s", orDash(outcome), report.Detail))
	}
}
