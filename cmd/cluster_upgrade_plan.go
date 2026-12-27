package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	upgradePlanDefaultLimit = 10
	upgradePlanMaximumLimit = 50
	// upgradePlanRequestTimeout covers a request the platform answers only
	// after it ran the upgrade preflight.
	upgradePlanRequestTimeout = 3 * time.Minute
)

// upgradePlanWaitingReasons are why a plan pauses without a step having
// failed. A step that was held back is checked again before it starts.
var upgradePlanWaitingReasons = []string{
	"requested", "between_hops", "preflight_blocked", "version_guard", "window_too_short", "actor_lost_permission",
}

func newClusterUpgradePlanCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "plan",
		Short: "Upgrade Kubernetes over several minor versions, now or in the upgrade window",
		Long: `Upgrade a cluster's Kubernetes to a version one or more minors away. Kubernetes
moves one minor at a time, so the plan has one step per minor. Each step drains
and upgrades the nodes one at a time, control plane first, and the cluster is
checked before and after every step.

A plan can be paused, resumed and cancelled. It never downgrades: Kubernetes
cannot go back to an earlier version.

A 404 "Not Found" means the platform does not offer upgrade plans to your
organisation.`,
		Example: `  ankra cluster upgrade plan preview prod v1.36.5
  ankra cluster upgrade plan create prod v1.36.5 --in-window
  ankra cluster upgrade plan list prod`,
	}
	command.AddCommand(
		newClusterUpgradePlanPreviewCommand(),
		newClusterUpgradePlanCreateCommand(),
		newClusterUpgradePlanListCommand(),
		newClusterUpgradePlanGetCommand(),
		newClusterUpgradePlanPauseCommand(),
		newClusterUpgradePlanResumeCommand(),
		newClusterUpgradePlanCancelCommand(),
	)
	return command
}

// resolveUpgradableCluster resolves a cluster argument with its kind, which
// names the provider segment of the upgrade routes.
func resolveUpgradableCluster(argument string, operation string) (client.ClusterListItem, error) {
	clusterID, resolveError := resolveClusterArg(argument)
	if resolveError != nil {
		return client.ClusterListItem{}, resolveError
	}
	cluster, lookupError := apiClient.GetClusterByID(clusterID)
	if lookupError != nil {
		return client.ClusterListItem{}, fmt.Errorf("looking up cluster %q: %w", clusterID, lookupError)
	}
	if _, isSupported := upgradeFunctionForKind(cluster.Kind); !isSupported {
		return client.ClusterListItem{}, unsupportedClusterKindError(argument, cluster.Kind, operation)
	}
	return cluster, nil
}

func upgradePlanContext(command *cobra.Command) (context.Context, context.CancelFunc) {
	parent := command.Context()
	if parent == nil {
		parent = context.Background()
	}
	return context.WithTimeout(parent, upgradePlanRequestTimeout)
}

// upgradePlanError prints the preflight a refusal carries and gives a refused
// change its exit code. The router's 404 also stands for a feature that is
// off for the organisation.
func upgradePlanError(errorOutput io.Writer, operation string, cluster client.ClusterListItem, apiError error) error {
	var refused *client.UpgradePlanRefusedError
	if errors.As(apiError, &refused) {
		if refused.Preflight != nil {
			printUpgradePreflight(errorOutput, refused.Preflight)
		}
		return withExitCode(exitBlocked, fmt.Errorf("%s for cluster '%s' was refused and nothing changed: %w", operation, cluster.Name, apiError))
	}
	var unexpected *client.UnexpectedResponseError
	if errors.As(apiError, &unexpected) && unexpected.StatusCode == http.StatusNotFound && unexpected.Detail == routeAbsentDetail {
		return withExitCode(exitError, fmt.Errorf(
			"%s for cluster '%s': this Ankra platform does not offer upgrade plans to your organisation (it answered 404)", operation, cluster.Name))
	}
	return fmt.Errorf("%s for cluster '%s': %w", operation, cluster.Name, apiError)
}

// upgradePlanWriteError is upgradePlanError for a request that changes
// something, whose outcome can be unknown. check is the command that shows it.
func upgradePlanWriteError(errorOutput io.Writer, operation string, check string, cluster client.ClusterListItem, apiError error) error {
	var refused *client.UpgradePlanRefusedError
	if !errors.As(apiError, &refused) {
		if unconfirmed := unconfirmedWrite(fmt.Sprintf("%s for cluster '%s'", operation, cluster.Name), check, apiError); unconfirmed != nil {
			return unconfirmed
		}
	}
	return upgradePlanError(errorOutput, operation, cluster, apiError)
}

func registerUpgradePlanStartFlags(command *cobra.Command) {
	command.Flags().String("at", "", "Start at this time, such as 2027-01-15T02:00:00Z (default: now)")
	command.Flags().Bool("in-window", false, "Run each step only inside the cluster's upgrade window")
}

func upgradePlanStartFromFlags(command *cobra.Command) (client.UpgradePlanStart, error) {
	startAt, _ := command.Flags().GetString("at")
	isInWindow, _ := command.Flags().GetBool("in-window")
	switch {
	case startAt != "" && isInWindow:
		return client.UpgradePlanStart{}, withExitCode(exitUsage, errors.New("start at a time (--at) or in the upgrade window (--in-window), not both"))
	case isInWindow:
		return client.UpgradePlanStart{Mode: client.UpgradePlanStartWindow}, nil
	case startAt != "":
		if _, parseError := time.Parse(time.RFC3339, startAt); parseError != nil {
			return client.UpgradePlanStart{}, withExitCode(exitUsage, fmt.Errorf("--at %q is not a time with a time zone, such as 2027-01-15T02:00:00Z", startAt))
		}
		return client.UpgradePlanStart{Mode: client.UpgradePlanStartAt, At: &startAt}, nil
	default:
		return client.UpgradePlanStart{Mode: client.UpgradePlanStartNow}, nil
	}
}

func newClusterUpgradePlanPreviewCommand() *cobra.Command {
	command := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:   "preview <cluster_id|name> <target_version>",
		Short: "Show the steps of an upgrade plan without creating it",
		Long: `Show the steps an upgrade plan would take, when they would run, the preflight of
the first step and whether the platform would refuse the plan. Nothing changes.

Later steps are checked when each one starts, against the cluster as it is then.
Exit 8 means the plan would be refused now.`,
		Example: `  ankra cluster upgrade plan preview prod v1.36.5
  ankra cluster upgrade plan preview prod v1.36.5 --in-window -o json`,
		Args: cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			start, startError := upgradePlanStartFromFlags(command)
			if startError != nil {
				return startError
			}
			cluster, resolveError := resolveUpgradableCluster(arguments[0], "Kubernetes upgrade plans")
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := upgradePlanContext(command)
			defer cancel()
			preview, previewError := apiClient.PreviewUpgradePlan(ctx, cluster.Kind, cluster.ID, arguments[1], start)
			if previewError != nil {
				return upgradePlanError(command.ErrOrStderr(), "previewing the upgrade plan", cluster, previewError)
			}
			if format != outputDefault {
				if encodeError := encodeStructured(command.OutOrStdout(), format, preview); encodeError != nil {
					return encodeError
				}
			} else {
				printUpgradePlanPreview(command.OutOrStdout(), cluster, preview)
			}
			if preview.Refusal != nil {
				return withExitCode(exitBlocked, fmt.Errorf("the platform would refuse this plan: %s", preview.Refusal.Detail))
			}
			return nil
		},
	})
	registerUpgradePlanStartFlags(command)
	registerStructuredOutputFlags(command)
	return command
}

func printUpgradePlanPreview(out io.Writer, cluster client.ClusterListItem, preview *client.UpgradePlanPreview) {
	_, _ = fmt.Fprintf(out, "Upgrade of cluster '%s' from %s to %s\n", cluster.Name, optionalText(preview.FromVersion), preview.TargetVersion)
	if preview.Message != "" {
		_, _ = fmt.Fprintln(out, preview.Message)
	}
	rows := make([]table.Row, 0, len(preview.Hops))
	for _, hop := range preview.Hops {
		checks := "run when the step starts"
		if hop.Preflight != nil {
			checks = fmt.Sprintf("%s, %d blocking, %d warnings", hop.Preflight.Verdict, hop.Preflight.Blocks, hop.Preflight.Warnings)
		}
		rows = append(rows, table.Row{hop.Index, hop.Version, optionalText(hop.StartsAt), optionalText(hop.FinishesAt), checks})
	}
	if len(rows) > 0 {
		renderRoundedTable(out, table.Row{"Step", "Version", "Starts", "Done by", "Checks"}, rows)
	}
	if preview.Estimate != nil && preview.Estimate.Description != "" {
		_, _ = fmt.Fprintf(out, "Time per step: %s\n", preview.Estimate.Description)
	}
	if preview.Window != nil {
		_, _ = fmt.Fprintf(out, "Upgrade window: %s\n", preview.Window.Description)
	}
	if preview.StartNote != "" {
		_, _ = fmt.Fprintln(out, preview.StartNote)
	}
	if preview.RemovedAPIs != nil {
		_, _ = fmt.Fprintf(out, "Removed APIs (%s): %s\n", preview.RemovedAPIs.Status, preview.RemovedAPIs.Message)
	}
	for _, hop := range preview.Hops {
		if hop.Preflight != nil {
			printUpgradePreflight(out, hop.Preflight)
		}
	}
}

func newClusterUpgradePlanCreateCommand() *cobra.Command {
	command := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:   "create <cluster_id|name> <target_version>",
		Short: "Create an upgrade plan and start it",
		Long: `Create an upgrade plan. The command shows the plan first and asks before it
creates it. Without --at or --in-window the first step starts at once.

--pause-between-steps stops after each step until you resume the plan.
--force-drain drains nodes past PodDisruptionBudgets, so an application can lose
more copies than it allows.

Exit 8 means a check refused the plan, and nothing was created.`,
		Example: `  ankra cluster upgrade plan create prod v1.36.5
  ankra cluster upgrade plan create prod v1.36.5 --in-window --pause-between-steps
  ankra cluster upgrade plan create prod v1.36.5 --at 2027-01-15T02:00:00Z --yes -o json`,
		Args: cobra.ExactArgs(2),
		RunE: runClusterUpgradePlanCreate,
	})
	registerUpgradePlanStartFlags(command)
	command.Flags().Bool("pause-between-steps", false, "Stop after each step until the plan is resumed")
	command.Flags().Bool("force-drain", false, "Drain nodes past PodDisruptionBudgets")
	command.Flags().BoolP("yes", "y", false, "Create the plan without showing it first and asking")
	registerStructuredOutputFlags(command)
	return command
}

func runClusterUpgradePlanCreate(command *cobra.Command, arguments []string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	start, startError := upgradePlanStartFromFlags(command)
	if startError != nil {
		return startError
	}
	request := client.CreateUpgradePlanRequest{TargetVersion: arguments[1], Start: start}
	request.PauseBetweenHops, _ = command.Flags().GetBool("pause-between-steps")
	request.ForceDrain, _ = command.Flags().GetBool("force-drain")
	isConfirmed, _ := command.Flags().GetBool("yes")
	cluster, resolveError := resolveUpgradableCluster(arguments[0], "Kubernetes upgrade plans")
	if resolveError != nil {
		return resolveError
	}
	ctx, cancel := upgradePlanContext(command)
	defer cancel()
	consequence := fmt.Sprintf("This upgrades Kubernetes on cluster '%s' to %s. Nodes are drained and upgraded one at a time, and Kubernetes cannot be downgraded.",
		cluster.Name, request.TargetVersion)
	if request.ForceDrain {
		consequence += " --force-drain ignores PodDisruptionBudgets."
	}
	if !isConfirmed && promptIsInteractive(command.InOrStdin()) {
		preview, previewError := apiClient.PreviewUpgradePlan(ctx, cluster.Kind, cluster.ID, request.TargetVersion, start)
		if previewError != nil {
			return upgradePlanError(command.ErrOrStderr(), "previewing the upgrade plan", cluster, previewError)
		}
		printUpgradePlanPreview(command.ErrOrStderr(), cluster, preview)
		if upgradePlanRefusalHolds(preview.Refusal, request.ForceDrain) {
			return withExitCode(exitBlocked, fmt.Errorf("the platform refuses this plan, so nothing was created: %s", preview.Refusal.Detail))
		}
	}
	if confirmError := confirmOrganisationChange(command, consequence); confirmError != nil {
		return confirmError
	}
	createContext, cancelCreate := upgradePlanContext(command)
	defer cancelCreate()
	plan, createError := apiClient.CreateUpgradePlan(createContext, cluster.Kind, cluster.ID, request)
	if createError != nil {
		return upgradePlanWriteError(command.ErrOrStderr(), "creating the upgrade plan", "ankra cluster upgrade plan list "+cluster.Name, cluster, createError)
	}
	return writeUpgradePlan(command, format, cluster, plan)
}

// upgradePlanRefusalHolds reports whether a previewed refusal also refuses the
// create. The preview does not know about --force-drain, which goes past a
// PodDisruptionBudget block and nothing else.
func upgradePlanRefusalHolds(refusal *client.UpgradePlanRefusal, isForced bool) bool {
	if refusal == nil {
		return false
	}
	return !isForced || refusal.Preflight == nil || upgradePreflightHolds(refusal.Preflight, true)
}

func writeUpgradePlan(command *cobra.Command, format outputFormat, cluster client.ClusterListItem, plan *client.UpgradePlan) error {
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, plan)
	}
	out := command.OutOrStdout()
	_, _ = fmt.Fprintf(out, "Upgrade plan %s of cluster '%s': %s\n", plan.ID, cluster.Name, plan.Status)
	_, _ = fmt.Fprintf(out, "From %s to %s, created by %s at %s\n", plan.FromVersion, plan.TargetVersion, plan.CreatedBy.Name, plan.CreatedAt)
	if plan.Message != "" {
		_, _ = fmt.Fprintln(out, plan.Message)
	}
	if plan.StatusDetail != nil && *plan.StatusDetail != "" {
		_, _ = fmt.Fprintln(out, *plan.StatusDetail)
	}
	rows := make([]table.Row, 0, len(plan.Hops))
	for _, hop := range plan.Hops {
		version := hop.PlannedVersion
		if hop.Version != nil && *hop.Version != "" {
			version = *hop.Version
		}
		rows = append(rows, table.Row{hop.Index, version, strings.ReplaceAll(hop.Status, "_", " "), optionalText(hop.ExecutionID), optionalText(hop.OutcomeDetail)})
	}
	renderRoundedTable(out, table.Row{"Step", "Version", "Status", "Operation", "Outcome"}, rows)
	return nil
}

func newClusterUpgradePlanListCommand() *cobra.Command {
	command := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:     "list <cluster_id|name>",
		Short:   "List a cluster's upgrade plans, newest first",
		Example: `  ankra cluster upgrade plan list prod`,
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			limit, _ := command.Flags().GetInt("limit")
			if limit < 1 || limit > upgradePlanMaximumLimit {
				return withExitCode(exitUsage, fmt.Errorf("--limit is 1 to %d", upgradePlanMaximumLimit))
			}
			cluster, resolveError := resolveUpgradableCluster(arguments[0], "Kubernetes upgrade plans")
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := upgradePlanContext(command)
			defer cancel()
			plans, listError := apiClient.ListUpgradePlans(ctx, cluster.Kind, cluster.ID, limit)
			if listError != nil {
				return upgradePlanError(command.ErrOrStderr(), "listing the upgrade plans", cluster, listError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, plans)
			}
			out := command.OutOrStdout()
			if len(plans.Plans) == 0 {
				_, _ = fmt.Fprintf(out, "Cluster '%s' has no upgrade plans.\n", cluster.Name)
				return nil
			}
			rows := make([]table.Row, 0, len(plans.Plans))
			for _, plan := range plans.Plans {
				rows = append(rows, table.Row{plan.ID, plan.Status, plan.FromVersion, plan.TargetVersion, plan.HopCount, plan.CreatedBy.Name, plan.CreatedAt})
			}
			renderRoundedTable(out, table.Row{"ID", "Status", "From", "To", "Steps", "Created by", "Created"}, rows)
			if plans.Truncated {
				_, _ = fmt.Fprintf(out, "There are more plans; raise --limit (up to %d).\n", upgradePlanMaximumLimit)
			}
			return nil
		},
	})
	command.Flags().Int("limit", upgradePlanDefaultLimit, fmt.Sprintf("Plans to list, 1 to %d", upgradePlanMaximumLimit))
	registerStructuredOutputFlags(command)
	return command
}

func newClusterUpgradePlanGetCommand() *cobra.Command {
	command := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:     "get <cluster_id|name> <plan_id>",
		Short:   "Show an upgrade plan and where its steps are",
		Example: `  ankra cluster upgrade plan get prod 0b7c4d31-5f6a-4b8c-9d0e-1f2a3b4c5d6e`,
		Args:    cobra.ExactArgs(2),
		RunE: upgradePlanRunner("reading the upgrade plan", false, func(ctx context.Context, _ *cobra.Command, cluster client.ClusterListItem, planID string) (*client.UpgradePlan, error) {
			return apiClient.GetUpgradePlan(ctx, cluster.Kind, cluster.ID, planID)
		}, nil),
	})
	registerStructuredOutputFlags(command)
	return command
}

// upgradePlanRunner is the body of a command on one plan. consequence, when
// given, is confirmed first; an empty one asks nothing. isChange says that the
// command changes the plan, so its outcome can be unknown.
func upgradePlanRunner(operation string, isChange bool,
	run func(ctx context.Context, command *cobra.Command, cluster client.ClusterListItem, planID string) (*client.UpgradePlan, error),
	consequence func(ctx context.Context, command *cobra.Command, cluster client.ClusterListItem, planID string) (string, error),
) func(command *cobra.Command, arguments []string) error {
	return func(command *cobra.Command, arguments []string) error {
		format, formatError := structuredFormatFromFlags(command)
		if formatError != nil {
			return formatError
		}
		if !looksLikeUUID(arguments[1]) {
			return withExitCode(exitUsage, fmt.Errorf("%q is not a plan id; 'ankra cluster upgrade plan list %s' shows them", arguments[1], arguments[0]))
		}
		cluster, resolveError := resolveUpgradableCluster(arguments[0], "Kubernetes upgrade plans")
		if resolveError != nil {
			return resolveError
		}
		if isConfirmed, _ := command.Flags().GetBool("yes"); consequence != nil && !isConfirmed {
			readContext, cancelRead := hostedLogsContext(command)
			question, readError := consequence(readContext, command, cluster, arguments[1])
			cancelRead()
			if readError != nil {
				return upgradePlanError(command.ErrOrStderr(), operation, cluster, readError)
			}
			if question != "" {
				if confirmError := confirmOrganisationChange(command, question); confirmError != nil {
					return confirmError
				}
			}
		}
		ctx, cancel := upgradePlanContext(command)
		defer cancel()
		plan, planError := run(ctx, command, cluster, arguments[1])
		if planError != nil {
			if isChange {
				return upgradePlanWriteError(command.ErrOrStderr(), operation,
					fmt.Sprintf("ankra cluster upgrade plan get %s %s", cluster.Name, arguments[1]), cluster, planError)
			}
			return upgradePlanError(command.ErrOrStderr(), operation, cluster, planError)
		}
		return writeUpgradePlan(command, format, cluster, plan)
	}
}

func newClusterUpgradePlanPauseCommand() *cobra.Command {
	command := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:   "pause <cluster_id|name> <plan_id>",
		Short: "Stop an upgrade plan before its next step",
		Long: `Stop an upgrade plan before its next step. A step that is running finishes.
'ankra cluster upgrade plan resume' lets it go on.`,
		Example: `  ankra cluster upgrade plan pause prod 0b7c4d31-5f6a-4b8c-9d0e-1f2a3b4c5d6e`,
		Args:    cobra.ExactArgs(2),
		RunE: upgradePlanRunner("pausing the upgrade plan", true, func(ctx context.Context, _ *cobra.Command, cluster client.ClusterListItem, planID string) (*client.UpgradePlan, error) {
			return apiClient.PauseUpgradePlan(ctx, cluster.Kind, cluster.ID, planID)
		}, nil),
	})
	registerStructuredOutputFlags(command)
	return command
}

func resumeUpgradePlanRequest(command *cobra.Command) client.ResumeUpgradePlanRequest {
	request := client.ResumeUpgradePlanRequest{}
	request.AcceptFailedCheck, _ = command.Flags().GetBool("accept-failed-check")
	request.ForceDrain, _ = command.Flags().GetBool("force-drain")
	return request
}

// resumeUpgradePlanConsequence says what a resume goes on in spite of. It is
// empty for a plan that is only waiting, such as one a person paused. A reason
// this CLI does not know is asked about, not taken for waiting.
func resumeUpgradePlanConsequence(ctx context.Context, command *cobra.Command, cluster client.ClusterListItem, planID string) (string, error) {
	request := resumeUpgradePlanRequest(command)
	plan, planError := apiClient.GetUpgradePlan(ctx, cluster.Kind, cluster.ID, planID)
	if planError != nil {
		return "", planError
	}
	risks := []string{}
	switch reason := trimmedOptional(plan.StatusReason); {
	case request.AcceptFailedCheck:
		risks = append(risks, "counts the step whose check failed as done and goes on to the next one")
	case reason == "hop_failed":
		risks = append(risks, "runs the step that failed again")
	case reason == "verify_failed":
		risks = append(risks, "runs the step whose check failed again")
	case reason == "hop_rolled_back":
		risks = append(risks, "starts the step that was rolled back again")
	case reason == "rollback_failed":
		risks = append(risks, "starts the step whose rollback failed again")
	case reason != "" && !slices.Contains(upgradePlanWaitingReasons, reason):
		risks = append(risks, fmt.Sprintf("goes on although the plan paused for a reason this CLI does not know (%s)", reason))
	}
	if request.ForceDrain {
		risks = append(risks, "drains nodes past PodDisruptionBudgets")
	}
	if len(risks) == 0 {
		return "", nil
	}
	question := fmt.Sprintf("This goes on with the Kubernetes upgrade of cluster '%s'. It %s.", cluster.Name, strings.Join(risks, " and it "))
	if detail := trimmedOptional(plan.StatusDetail); detail != "" {
		question += " Why it paused: " + detail
	}
	return question, nil
}

func newClusterUpgradePlanResumeCommand() *cobra.Command {
	command := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:   "resume <cluster_id|name> <plan_id>",
		Short: "Let a paused upgrade plan go on",
		Long: `Let a paused upgrade plan go on. A step that failed is tried again, and a step
that never started is checked again first.

--accept-failed-check goes on after a check that failed when a step was done.
--force-drain tries a failed step again and drains nodes past
PodDisruptionBudgets.

It asks first with either flag, and when the plan paused on a step that failed or
was rolled back. A plan that is only waiting, such as one you paused, goes on
without a question.`,
		Example: `  ankra cluster upgrade plan resume prod 0b7c4d31-5f6a-4b8c-9d0e-1f2a3b4c5d6e
  ankra cluster upgrade plan resume prod 0b7c4d31-5f6a-4b8c-9d0e-1f2a3b4c5d6e --accept-failed-check`,
		Args: cobra.ExactArgs(2),
		RunE: upgradePlanRunner("resuming the upgrade plan", true, func(ctx context.Context, command *cobra.Command, cluster client.ClusterListItem, planID string) (*client.UpgradePlan, error) {
			return apiClient.ResumeUpgradePlan(ctx, cluster.Kind, cluster.ID, planID, resumeUpgradePlanRequest(command))
		}, resumeUpgradePlanConsequence),
	})
	command.Flags().Bool("accept-failed-check", false, "Go on although the check after the last step failed")
	command.Flags().Bool("force-drain", false, "Drain nodes past PodDisruptionBudgets when the failed step is tried again")
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

func newClusterUpgradePlanCancelCommand() *cobra.Command {
	command := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:   "cancel <cluster_id|name> <plan_id>",
		Short: "End an upgrade plan",
		Long: `End an upgrade plan. No further step starts, a step that is running finishes, and
nothing is rolled back: the cluster stays on the version it has reached.`,
		Example: `  ankra cluster upgrade plan cancel prod 0b7c4d31-5f6a-4b8c-9d0e-1f2a3b4c5d6e`,
		Args:    cobra.ExactArgs(2),
		RunE: upgradePlanRunner("cancelling the upgrade plan", true, func(ctx context.Context, _ *cobra.Command, cluster client.ClusterListItem, planID string) (*client.UpgradePlan, error) {
			return apiClient.CancelUpgradePlan(ctx, cluster.Kind, cluster.ID, planID)
		}, func(_ context.Context, _ *cobra.Command, cluster client.ClusterListItem, _ string) (string, error) {
			return fmt.Sprintf("This ends the upgrade plan of cluster '%s'. A running step finishes, nothing is rolled back, and the plan cannot be resumed.", cluster.Name), nil
		}),
	})
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

func init() {
	clusterUpgradeCmd.AddCommand(newClusterUpgradePlanCommand())
}
