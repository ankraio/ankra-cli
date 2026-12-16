package cmd

// The organisation's Ankra Pipelines settings, over GET/PUT
// /api/v1/org/ci-settings. The endpoint has existed since the pipelines lane
// shipped; nothing in the CLI read it, so the two settings that decide whether
// a pipeline run can start at all - the pipeline cluster and the build
// fallback - were discoverable only by asking Ankra (PLA-825).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

var orgCISettingsCmd = &cobra.Command{
	Use:     "ci-settings",
	Aliases: []string{"ci"},
	Short:   "Show or change the organisation's Ankra Pipelines settings",
	Long: `Show or change the settings every pipeline in this organisation runs under.

  ankra org ci-settings get
  ankra org ci-settings set --cluster build-cluster
  ankra org ci-settings set --build-fallback platform_builders

'get' also shows the pipeline cluster's capacity: how many of its CI slots
are in use, and how many of this organisation's runs and steps are waiting. It
also lists the GPUs each CI cluster offers, which a stage that sets
resources.gpu needs.

The two that decide whether a run can start at all:

  --cluster           The cluster pipeline steps execute on. Without one,
                      steps have nowhere to run and conclude with a named
                      reason rather than guessing a cluster.
  --build-fallback    Whether a 'build' step may fall back to the
                      Ankra-operated build cluster when the pipeline cluster
                      cannot build it. Two things put a build there: the
                      cluster's agent does not run pipeline steps at all, or
                      it does but the node runtime confines the rootless
                      image builder (AppArmor or seccomp, as on k3s and
                      Ubuntu nodes), so the build cannot run in-cluster.
                        platform_builders  keep the fallback available (default)
                        none               refuse the build instead, for
                                           organisations whose source may not
                                           leave their own infrastructure

Reading requires organisation membership; changing requires organisation admin.
Both act on the selected organisation; pass the global --org flag to read or
change another organisation you administer.`,
}

var orgCISettingsGetCmd = &cobra.Command{
	Use:   "get",
	Short: "Show the organisation's pipeline settings and capacity",
	Long: `Show the organisation's pipeline settings and the pipeline cluster's
capacity.

The "Platform builds enabled" line reports Ankra's grant of the platform
builders to this organisation. It is not a setting, so no 'set' flag changes
it, and it is on for every organisation unless Ankra has switched it off for
yours. If it reads no, open a support ticket naming the organisation and the
pipeline cluster. A platform that predates the grant leaves the line out.
See https://docs.ankra.ai/guides/ankra-pipelines#ankra-platform-builders`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
		defer cancel()

		settings, requestError := apiClient.GetOrganisationCISettings(ctx)
		if requestError != nil {
			return fmt.Errorf("get organisation CI settings: %w", requestError)
		}
		capacity := readOrganisationCICapacity(ctx, cmd)
		gpus, gpusReadError := readOrganisationCIGPUs(ctx, cmd)
		view := organisationCISettingsView{OrganisationCISettings: *settings, Capacity: capacity, GPUs: gpus,
			GPUsError: gpusReadError}
		if rendered, renderError := renderStructured(cmd, view); rendered || renderError != nil {
			return renderError
		}
		renderOrganisationCISettings(cmd, settings)
		renderOrganisationCICapacity(cmd, capacity)
		renderOrganisationCIGPUs(cmd.OutOrStdout(), gpus)
		return nil
	},
}

// organisationCISettingsView is what `get` prints under -o json|yaml: every
// settings field at the top level, exactly as before the capacity read
// existed, and the capacity under its own key. The key is left out when the
// platform does not report capacity, so a script reads "absent" rather than a
// block of zeros that would say the cluster is idle.
type organisationCISettingsView struct {
	client.OrganisationCISettings `yaml:",inline"`
	Capacity                      *client.OrganisationCICapacity    `json:"capacity,omitempty" yaml:"capacity,omitempty"`
	GPUs                          []client.OrganisationCIMemberGPUs `json:"gpus,omitempty" yaml:"gpus,omitempty"`
	GPUsError                     string                            `json:"gpus_error,omitempty" yaml:"gpus_error,omitempty"`
}

// readOrganisationCICapacity reads the capacity block for `get`. The settings
// are the command's answer and the capacity is context for them, so a
// capacity read that fails costs the block, not the command: a platform that
// predates the endpoint leaves it out silently, and any other failure says so
// on stderr - where -o json stays parseable - rather than printing nothing,
// which would read as "nothing is queued".
func readOrganisationCICapacity(ctx context.Context, cmd *cobra.Command) *client.OrganisationCICapacity {
	capacity, capacityError := apiClient.GetOrganisationCICapacity(ctx)
	if capacityError == nil {
		return capacity
	}
	if !errors.Is(capacityError, client.ErrCICapacityUnavailable) {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Pipeline capacity could not be read: %v\n", capacityError)
	}
	return nil
}

// readOrganisationCIGPUs reads the GPUs of each CI cluster for `get`, on the
// same terms as the capacity: context for the settings, so a read that fails
// costs the block and says so on stderr, and a platform that predates it
// leaves the block out silently. A read that failed also returns its message,
// which -o json and -o yaml carry as gpus_error, so a script can tell a failed
// read from a platform that reports no GPU data.
func readOrganisationCIGPUs(ctx context.Context, cmd *cobra.Command) ([]client.OrganisationCIMemberGPUs, string) {
	gpus, gpusError := apiClient.GetOrganisationCIGPUs(ctx)
	if gpusError == nil {
		return gpus, ""
	}
	if errors.Is(gpusError, client.ErrCIGPUsUnavailable) {
		return nil, ""
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "CI GPU capacity could not be read: %v\n", gpusError)
	return nil, gpusError.Error()
}

// renderOrganisationCIGPUs prints the GPUs each CI cluster offers. A stage that
// sets resources.gpu is only ever run on a cluster that has some, so an
// administrator whose GPU stage is refused reads here which clusters have none.
func renderOrganisationCIGPUs(out io.Writer, members []client.OrganisationCIMemberGPUs) {
	if len(members) == 0 {
		return
	}
	_, _ = fmt.Fprintln(out, "\nGPUs (for stages that set resources.gpu):")
	for _, member := range members {
		_, _ = fmt.Fprintf(out, "  %-22s %s\n", member.ClusterName, describeCIMemberGPUs(member))
	}
}

// describeCIMemberGPUs says what one cluster offers in one line.
func describeCIMemberGPUs(member client.OrganisationCIMemberGPUs) string {
	if member.State != "known" || member.Allocatable == nil || member.Nodes == nil {
		return "unknown (its nodes could not be read)"
	}
	pending := ""
	if member.PendingNodes != nil && *member.PendingNodes > 0 {
		pending = fmt.Sprintf("; %d GPU node(s) waiting for their device plugin", *member.PendingNodes)
	}
	if *member.Allocatable == 0 {
		return "none" + pending + " (a GPU stage cannot run here)"
	}
	models := ""
	if len(member.Types) > 0 {
		models = ", " + strings.Join(member.Types, ", ")
	}
	return fmt.Sprintf("%d across %d node(s)%s%s", *member.Allocatable, *member.Nodes, models, pending)
}

// renderOrganisationCICapacity prints how full the pipeline cluster is and how
// much of this organisation's work waits behind it. A slot is one pipeline
// step the cluster's agent watches at a time, not a node, so the block says
// so: an administrator whose steps wait on slots raises the agent's workers,
// and one whose steps sit Pending on the cluster adds nodes.
func renderOrganisationCICapacity(cmd *cobra.Command, capacity *client.OrganisationCICapacity) {
	if capacity == nil {
		return
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintln(out, "\nCapacity:")
	clusterName := ""
	if capacity.ClusterName != nil {
		clusterName = *capacity.ClusterName
	}
	if capacity.ClusterID == nil || clusterName == "" {
		_, _ = fmt.Fprintln(out, "  CI slots:                (no pipeline cluster - nothing to run steps on)")
	} else {
		_, _ = fmt.Fprintf(out, "  CI slots:                %d of %d in use on %s\n",
			capacity.StepsInFlightOnCluster, capacity.CIWorkerCount, clusterName)
		_, _ = fmt.Fprintf(out, "  Live resize:             %s\n", liveResizeLabel(capacity.IsLiveResizeSupported))
	}
	if capacity.IsPooled {
		renderOrganisationCIPoolCapacity(out, capacity.PoolMembers)
	}
	renderOrganisationCIScaleUpBlockers(out, capacity.PoolMembers)
	_, _ = fmt.Fprintf(out, "  Runs in flight:          %d of %d\n",
		capacity.OrganisationRunsInFlight, capacity.MaxParallelRuns)
	_, _ = fmt.Fprintf(out, "  Runs queued:             %d\n", capacity.OrganisationRunsQueued)
	_, _ = fmt.Fprintf(out, "  Steps pending:           %d\n", capacity.OrganisationStepsPending)
	_, _ = fmt.Fprintf(out, "  Steps waiting on a slot: %d\n", capacity.OrganisationStepsWaitingOnSlots)
	_, _ = fmt.Fprintln(out,
		"\nA CI slot is one pipeline step the cluster's agent watches at a time, not a node;\n"+
			"nodes come from the cluster's node group autoscaler.")
	renderOrganisationCICapacityHints(out, capacity, clusterName)
}

// renderOrganisationCIPoolCapacity prints one line per CI pool member: how
// many of its slots are in use, and why it takes no runs when it cannot.
func renderOrganisationCIPoolCapacity(out io.Writer, members []client.OrganisationCICapacityMember) {
	placement := "runs go to the least loaded"
	if hasTieredCapacityMembers(members) {
		placement = "runs go to the least loaded of the highest priority with a free worker"
	}
	_, _ = fmt.Fprintf(out, "  CI pool:                 %d clusters, %s\n", len(members), placement)
	for _, member := range members {
		state := ""
		switch {
		case !member.CanRunSteps:
			state = " (takes no runs: its agent is offline, cannot reach its Kubernetes API, or does not run pipeline steps)"
		case member.IsFull:
			state = " (full)"
		}
		role := ""
		if member.IsPrimary {
			role = ", primary"
		}
		priority := ""
		if member.Priority != nil {
			priority = fmt.Sprintf(", priority %d", *member.Priority)
		}
		_, _ = fmt.Fprintf(out, "    %-22s %d of %d in use, weight %d%s%s%s\n", member.ClusterName,
			member.StepsInFlight, member.CIWorkerCount, member.Weight, priority, role, state)
	}
}

// hasTieredCapacityMembers says the members differ in priority, so the pool
// fills the highest priority first rather than choosing among them all.
func hasTieredCapacityMembers(members []client.OrganisationCICapacityMember) bool {
	var first *int
	for _, member := range members {
		if member.Priority == nil {
			continue
		}
		if first != nil && *first != *member.Priority {
			return true
		}
		first = member.Priority
	}
	return false
}

// scaleUpBlockersUnreadable is said for a cluster with waiting steps whose
// blockers the platform could not read and gave no sentence for: silence
// there would read as "nothing is stopping it".
const scaleUpBlockersUnreadable = "Ankra could not read whether anything is stopping this cluster from adding nodes."

// renderOrganisationCIScaleUpBlockers prints what is stopping each CI
// cluster from running the organisation's waiting steps, with the next step
// the platform gives for each (ankra-q573dh.15). A cluster whose events could
// not be read says so when steps are waiting on it, because silence there
// would read as "nothing is wrong". A platform that predates blockers prints
// nothing here.
func renderOrganisationCIScaleUpBlockers(out io.Writer, members []client.OrganisationCICapacityMember) {
	isHeaderPrinted := false
	header := func() {
		if !isHeaderPrinted {
			_, _ = fmt.Fprintln(out, "  Blocked:")
			isHeaderPrinted = true
		}
	}
	for _, member := range members {
		for _, blocker := range member.ScaleUpBlockers {
			header()
			_, _ = fmt.Fprintf(out, "    %s: %s [%s]\n", member.ClusterName, blocker.Title, blocker.Code)
			if blocker.WaitingSteps > 0 {
				_, _ = fmt.Fprintf(out, "      Holds %d waiting step(s).\n", blocker.WaitingSteps)
			}
			_, _ = fmt.Fprintf(out, "      %s\n", blocker.NextStep)
			if blocker.Detail != nil && *blocker.Detail != "" {
				_, _ = fmt.Fprintf(out, "      Reported: %s\n", *blocker.Detail)
			}
		}
		isWaiting := member.WaitingSteps != nil && *member.WaitingSteps > 0
		if member.ScaleUpBlockersState == "unknown" && isWaiting {
			header()
			sentence := scaleUpBlockersUnreadable
			if member.ScaleUpBlockersUnavailable != nil && *member.ScaleUpBlockersUnavailable != "" {
				sentence = *member.ScaleUpBlockersUnavailable
			}
			_, _ = fmt.Fprintf(out, "    %s: %s\n", member.ClusterName, sentence)
		}
	}
}

// liveResizeLabel says whether a worker-count change reaches the agent
// without restarting it.
func liveResizeLabel(isLiveResizeSupported bool) string {
	if isLiveResizeSupported {
		return "supported (a new worker count applies without an agent restart)"
	}
	return "not supported (a new worker count re-renders the agent's release)"
}

var orgCISettingsSetCmd = &cobra.Command{
	Use:   "set",
	Short: "Change the organisation's pipeline settings",
	Long: `Change the settings every pipeline in this organisation runs under.

Only the flags you pass are written; every other setting keeps its stored
value, so raising one number can never clear the image policy. Clear the
pipeline cluster with an empty value:

  ankra org ci-settings set --cluster build-cluster
  ankra org ci-settings set --cluster ""
  ankra org ci-settings set --build-fallback none
  ankra org ci-settings set --allowed-image-prefix ghcr.io/ankraio --allowed-image-prefix docker.io/library
  ankra org ci-settings set --allowed-image-prefix ""
  ankra org ci-settings set --egress-allowed-cidr 10.0.0.0/8 --egress-allowed-cidr 192.168.10.0/24
  ankra org ci-settings set --run-retention-days 180
  ankra org ci-settings set --max-parallel-steps auto
  ankra org ci-settings set --max-parallel-steps 12
  ankra org ci-settings set --ignore-unfixed=false
  ankra org ci-settings set --always-run-stage security-scan --always-run-stage lint
  ankra org ci-settings set --full-run-on-default-branch --skip-markers never
  ankra org ci-settings set --auto-playground=false
  ankra org ci-settings set --playground-idle-minutes 30
  ankra org ci-settings set --run-admission capacity
  ankra org ci-settings set --run-admission resources
  ankra org ci-settings set --pull-request-ageing-minutes 120
  ankra org ci-settings set --run-budget-from-first-dispatch
  ankra org ci-settings set --step-placement shadow
  ankra org ci-settings set --automatic-memory-requests shadow

--always-run-stage, --full-run-on-default-branch and --skip-markers are the
safety net around path filters. An always-run stage (and every stage it
needs) runs whatever its path filters say; a full run on the default branch
sets the filters aside for every push there; --skip-markers decides where a
[skip ci] marker in a pushed commit skips the run: everywhere,
except_default_branch (Ankra's default) or never. A merge train car and a tag
push never honour a marker.

--max-parallel-steps is how many steps one run may have in flight at once.
auto lets Ankra work each run's cap out on every pass: its share of the CI
pool's slots among the runs in flight and queued, with default-branch pushes
and merge train cars served first. A run keeps every step it holds when its
share falls. A number from 1 to 256 holds every run to that number and
switches auto off; auto keeps the stored number for when it is switched off
again. 'get' prints the cap in force now with "(auto: <reason>)" while it is
auto, and -o json carries ci_max_parallel_steps_auto and
ci_max_parallel_steps_reason.

--run-admission decides when a queued run starts. fixed (Ankra's default)
starts it whenever the organisation is under --max-parallel-runs. capacity
keeps that number as a ceiling and also holds a queued run while the
organisation's CI clusters have no step capacity left beside the runs already
started, so started runs finish before new ones start. A push to a
repository's default branch and a merge train car are never held by it.
shadow starts runs as fixed does and counts what capacity would have decided,
so you can see how often it would hold a run before you turn it on.
resources is capacity counted in what the CI nodes can hold rather than in
step slots: a CI cluster's room is the steps that still fit the CPU and memory
its nodes have free beside the steps already running, and a step is sent to a
CI cluster only when one of its nodes has the step's CPU and memory requests
free. Until one has, the step waits on Ankra with the reason recorded, rather
than as a Pending pod on the cluster that counts as running; smaller steps go
past a large one that waits, until it has waited a few minutes. A cluster
whose nodes Ankra cannot measure is counted by its step slots, as under
capacity. shadow counts capacity's decision, not resources': it measures no
node's CPU or memory, so it cannot tell you what resources would hold.

--pull-request-ageing-minutes decides how long any other run waits behind
default-branch work. A push to a repository's default branch and a merge
train car go first in run admission, in the step claim and in the agent's job
priority; a run that has waited this many minutes since it was queued goes
first with them, the oldest ahead. 0 (Ankra's default) never ages a run; the
most is 1440. It only reorders: under capacity an aged run still waits for
room like any other.

--run-budget-from-first-dispatch starts the clock of a run's overall time
budget, after which a step still pending is concluded step_stranded, at the
run's first dispatched step instead of at its creation, so time spent queued
spends none of it. A run nothing ever started still ends 24 hours after it
was created. It is off by default; =false counts from creation again.

--step-placement decides where a later step of a run with per-step
workspaces goes when the CI pool member the run is on has no room for it.
off (Ankra's default) keeps every step on the run's own member, where it waits
for room. on sends it to another member of the CI pool that has room. shadow
places as off does and records the member on would have sent the step to, so
you can see how often it would move a step before you turn it on.

--automatic-memory-requests decides how much memory a step holds on its node.
off (Ankra's default) requests what the step declares, so a step that declares
32Gi and uses 6Gi keeps 26Gi from every other step. on requests what the
step's recent runs used, with room on top, and leaves its memory limit as
declared, so it can still grow to it. It only ever lowers a request, needs a
few finished runs of the step first, and keeps the declared request for a step
that recently ran out of memory. shadow requests as off does and records what
on would have requested.

--allowed-image-prefix and --egress-allowed-cidr replace their whole list
rather than adding to it, because a list you can only grow is one you cannot
correct. Passing either once with an empty value clears it: no image
restriction, or no private egress beyond the public internet.

--ignore-unfixed is the floor under every pipeline's image gate. It is true by
default, letting a gate stage leave findings with no available fix out of its
verdict; set it to false and every unfixed finding blocks, whatever any
pipeline asks for.

--auto-playground is true by default: a run whose largest step no node of the
pipeline cluster can hold moves to a short-lived CI playground on Ankra Cloud
instead of failing. A CI playground on a paid plan is billed for the time it
exists and is torn down once it has been idle for --playground-idle-minutes
(5 by default, 0 to 1440). Set --auto-playground=false to keep every run on
the pipeline cluster.

One thing 'get' shows has no flag here and never will:
platform_builds_enabled, printed as "Platform builds enabled". It is Ankra's
grant of the platform-builders capability to this organisation, not a setting
of it - a read-only report of a decision only Ankra can take. The endpoint
refuses a body that names it with HTTP 422 ("platform_builds_enabled is
Ankra's grant, not a setting of this organisation"), so writing back a 'get'
payload wholesale is refused rather than half-applied. The grant is on for
every organisation unless Ankra has switched it off for yours; 'get --help'
says what to do when it reads no.

Requires organisation admin. A member's attempt is refused with exit code 7.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		changes, changesError := organisationCISettingsChanges(cmd)
		if changesError != nil {
			return changesError
		}
		if len(changes) == 0 {
			return withExitCode(exitUsage, errors.New(
				"pass at least one setting to change: --cluster, --build-fallback, "+
					"--max-parallel-runs, --max-parallel-steps, --allowed-image-prefix, "+
					"--egress-allowed-cidr, --artifact-retention-days, --cache-retention-days, "+
					"--run-retention-days, --image-gate, --ignore-unfixed, --always-run-stage, "+
					"--full-run-on-default-branch, --skip-markers, --auto-playground, "+
					"--playground-idle-minutes, --run-admission, --pull-request-ageing-minutes, "+
					"--run-budget-from-first-dispatch, --step-placement or --automatic-memory-requests"))
		}

		ctx, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
		defer cancel()

		settings, requestError := apiClient.UpdateOrganisationCISettings(ctx, changes)
		if requestError != nil {
			return fmt.Errorf("set organisation CI settings: %w", requestError)
		}
		// A platform that predates a setting ignores its member when another
		// setting is named, stores the rest and answers without it. Exiting 0
		// would say a rule is in force that the platform never stored.
		unstoredError := organisationCISettingsNotStored(changes, settings)
		ineligibleMembers := stepPlacementWriteIneligibleMembers(changes, settings)
		if rendered, renderError := renderStructured(cmd, settings); rendered || renderError != nil {
			renderStepPlacementWriteWarning(cmd.ErrOrStderr(), ineligibleMembers)
			return errors.Join(renderError, unstoredError)
		}
		humanSettings := *settings
		if ineligibleMembers != nil {
			humanSettings.StepPlacementIneligibleMembers = nil
		}
		renderOrganisationCISettings(cmd, &humanSettings)
		renderStepPlacementWriteWarning(cmd.ErrOrStderr(), ineligibleMembers)
		return unstoredError
	},
}

// organisationCISettingsNotStored is the error for a write that named a
// setting the platform's answer does not carry: the platform predates that
// setting, so whatever else the write named is stored and it is not. Only the
// settings newer than the endpoint itself can be missing from an answer.
func organisationCISettingsNotStored(changes map[string]any, settings *client.OrganisationCISettings) error {
	checks := []struct {
		field     string
		flagName  string
		setting   string
		isCarried bool
	}{
		{"ci_run_admission", "run-admission", "run admission", settings.RunAdmission != ""},
		{"ci_pull_request_ageing_minutes", "pull-request-ageing-minutes", "pull request ageing",
			settings.PullRequestAgeingMinutes != nil},
		{"ci_run_budget_from_first_dispatch", "run-budget-from-first-dispatch", "run budget",
			settings.RunBudgetFromFirstDispatch != nil},
		{"ci_step_placement", "step-placement", "step placement", settings.StepPlacement != ""},
		{"ci_automatic_memory_requests", "automatic-memory-requests", "automatic memory requests",
			settings.AutomaticMemoryRequests != ""},
	}
	var unstored []error
	for _, check := range checks {
		value, isNamed := changes[check.field]
		if !isNamed || check.isCarried {
			continue
		}
		unstored = append(unstored, fmt.Errorf("the platform did not store --%s %v: it predates the %s "+
			"setting; the other settings shown were stored", check.flagName, value, check.setting))
	}
	return errors.Join(unstored...)
}

// organisationCISettingsChanges turns the flags the caller actually passed
// into the endpoint's tri-state body. A flag left alone is absent from the map
// and its stored value is untouched; --cluster with an empty value is the
// explicit null that clears the organisation's pipeline cluster.
func organisationCISettingsChanges(cmd *cobra.Command) (map[string]any, error) {
	changes := map[string]any{}

	if cmd.Flags().Changed("cluster") {
		nameOrID, _ := cmd.Flags().GetString("cluster")
		if strings.TrimSpace(nameOrID) == "" {
			changes["ci_cluster_id"] = nil
		} else {
			// Resolved here rather than sent as typed: the endpoint takes a
			// uuid, and a command whose sibling flags all accept a cluster
			// name would otherwise be the one place a name silently fails.
			clusterID, resolveError := resolveClusterID(strings.TrimSpace(nameOrID))
			if resolveError != nil {
				return nil, resolveError
			}
			changes["ci_cluster_id"] = clusterID
		}
	}

	if cmd.Flags().Changed("build-fallback") {
		fallback, _ := cmd.Flags().GetString("build-fallback")
		fallback = strings.TrimSpace(fallback)
		// Checked here as well as on the platform because the value is the
		// answer to "what may this be set to", and a round trip that comes
		// back naming the field but not the vocabulary leaves the caller
		// exactly where they started.
		if fallback != client.CIBuildFallbackPlatformBuilders && fallback != client.CIBuildFallbackNone {
			return nil, withExitCode(exitUsage, fmt.Errorf("--build-fallback must be %s or %s",
				client.CIBuildFallbackPlatformBuilders, client.CIBuildFallbackNone))
		}
		changes["ci_build_fallback"] = fallback
	}

	if cmd.Flags().Changed("image-gate") {
		gate, _ := cmd.Flags().GetString("image-gate")
		gate = strings.TrimSpace(gate)
		switch gate {
		case client.CIImageGateApplicationDependencies, client.CIImageGateAllFindings, client.CIImageGateNothing:
			changes["ci_image_gate"] = gate
		default:
			return nil, withExitCode(exitUsage, fmt.Errorf("--image-gate must be %s, %s or %s",
				client.CIImageGateApplicationDependencies, client.CIImageGateAllFindings,
				client.CIImageGateNothing))
		}
	}

	if cmd.Flags().Changed("max-parallel-steps") {
		rawMaxParallelSteps, _ := cmd.Flags().GetString("max-parallel-steps")
		maxParallelSteps, parseError := organisationCIMaxParallelSteps(rawMaxParallelSteps)
		if parseError != nil {
			return nil, parseError
		}
		changes["ci_max_parallel_steps"] = maxParallelSteps
	}

	for flagName, field := range organisationCISettingsIntFields {
		if !cmd.Flags().Changed(flagName) {
			continue
		}
		value, _ := cmd.Flags().GetInt(flagName)
		// The bounds are the platform's, and it refuses with a sentence
		// naming them, so nothing is duplicated here.
		changes[field] = value
	}

	if cmd.Flags().Changed("allowed-image-prefix") {
		raw, _ := cmd.Flags().GetStringArray("allowed-image-prefix")
		prefixes := make([]string, 0, len(raw))
		for _, prefix := range raw {
			if trimmed := strings.TrimSpace(prefix); trimmed != "" {
				prefixes = append(prefixes, trimmed)
			}
		}
		// An empty list is a real value here, not an omission: it is how the
		// organisation says "no restriction". Sent as [] rather than dropped.
		changes["ci_allowed_image_prefixes"] = prefixes
	}

	if cmd.Flags().Changed("egress-allowed-cidr") {
		raw, _ := cmd.Flags().GetStringArray("egress-allowed-cidr")
		cidrs := make([]string, 0, len(raw))
		for _, cidr := range raw {
			if trimmed := strings.TrimSpace(cidr); trimmed != "" {
				cidrs = append(cidrs, trimmed)
			}
		}
		// Same contract as the image policy: [] is "no private egress", not
		// "leave it alone". The platform owns the CIDR rules (network
		// address, private range, at most 32) and refuses with a sentence
		// naming them, so nothing is re-validated here.
		changes["ci_egress_allowed_cidrs"] = cidrs
	}

	if cmd.Flags().Changed("ignore-unfixed") {
		// A bool flag has no absent state of its own, so presence is read
		// from Changed rather than from the value: --ignore-unfixed=false is
		// a write, an untouched flag is not.
		ignoreUnfixed, _ := cmd.Flags().GetBool("ignore-unfixed")
		changes["ci_ignore_unfixed"] = ignoreUnfixed
	}

	if cmd.Flags().Changed("always-run-stage") {
		raw, _ := cmd.Flags().GetStringArray("always-run-stage")
		stages := make([]string, 0, len(raw))
		for _, stage := range raw {
			if trimmed := strings.TrimSpace(stage); trimmed != "" {
				stages = append(stages, trimmed)
			}
		}
		// [] keeps every path filter as the definitions wrote them; the
		// platform owns the stage-name rules and the bound on the list.
		changes["ci_always_run_stages"] = stages
	}

	if cmd.Flags().Changed("full-run-on-default-branch") {
		fullRunOnDefaultBranch, _ := cmd.Flags().GetBool("full-run-on-default-branch")
		changes["ci_full_run_on_default_branch"] = fullRunOnDefaultBranch
	}

	if cmd.Flags().Changed("skip-markers") {
		skipMarkers, _ := cmd.Flags().GetString("skip-markers")
		skipMarkers = strings.TrimSpace(skipMarkers)
		switch skipMarkers {
		case client.CISkipMarkersEverywhere, client.CISkipMarkersExceptDefaultBranch, client.CISkipMarkersNever:
			changes["ci_skip_markers"] = skipMarkers
		default:
			return nil, withExitCode(exitUsage, fmt.Errorf("--skip-markers must be %s, %s or %s",
				client.CISkipMarkersEverywhere, client.CISkipMarkersExceptDefaultBranch,
				client.CISkipMarkersNever))
		}
	}

	if cmd.Flags().Changed("run-admission") {
		runAdmission, _ := cmd.Flags().GetString("run-admission")
		runAdmission = strings.TrimSpace(runAdmission)
		if !slices.Contains(client.CIRunAdmissionModes, runAdmission) {
			modes := client.CIRunAdmissionModes
			return nil, withExitCode(exitUsage, fmt.Errorf("--run-admission must be %s or %s",
				strings.Join(modes[:len(modes)-1], ", "), modes[len(modes)-1]))
		}
		changes["ci_run_admission"] = runAdmission
	}

	if cmd.Flags().Changed("pull-request-ageing-minutes") {
		ageingMinutes, _ := cmd.Flags().GetInt("pull-request-ageing-minutes")
		// Checked here as well as on the platform, as for
		// --playground-idle-minutes. Zero is a real value (ageing off), so it
		// is sent, not dropped.
		if ageingMinutes < client.CIPullRequestAgeingMinutesMin || ageingMinutes > client.CIPullRequestAgeingMinutesMax {
			return nil, withExitCode(exitUsage, fmt.Errorf(
				"--pull-request-ageing-minutes must be between %d (off) and %d",
				client.CIPullRequestAgeingMinutesMin, client.CIPullRequestAgeingMinutesMax))
		}
		changes["ci_pull_request_ageing_minutes"] = ageingMinutes
	}

	if cmd.Flags().Changed("run-budget-from-first-dispatch") {
		// Presence from Changed, as for --ignore-unfixed: =false is a write.
		runBudgetFromFirstDispatch, _ := cmd.Flags().GetBool("run-budget-from-first-dispatch")
		changes["ci_run_budget_from_first_dispatch"] = runBudgetFromFirstDispatch
	}

	if cmd.Flags().Changed("step-placement") {
		stepPlacement, _ := cmd.Flags().GetString("step-placement")
		stepPlacement = strings.TrimSpace(stepPlacement)
		if !slices.Contains(client.CIStepPlacementModes, stepPlacement) {
			modes := client.CIStepPlacementModes
			return nil, withExitCode(exitUsage, fmt.Errorf("--step-placement must be %s or %s",
				strings.Join(modes[:len(modes)-1], ", "), modes[len(modes)-1]))
		}
		changes["ci_step_placement"] = stepPlacement
	}

	if cmd.Flags().Changed("automatic-memory-requests") {
		memoryRequests, _ := cmd.Flags().GetString("automatic-memory-requests")
		memoryRequests = strings.TrimSpace(memoryRequests)
		if !slices.Contains(client.CIAutomaticMemoryRequestsModes, memoryRequests) {
			modes := client.CIAutomaticMemoryRequestsModes
			return nil, withExitCode(exitUsage, fmt.Errorf("--automatic-memory-requests must be %s or %s",
				strings.Join(modes[:len(modes)-1], ", "), modes[len(modes)-1]))
		}
		changes["ci_automatic_memory_requests"] = memoryRequests
	}

	if cmd.Flags().Changed("auto-playground") {
		// Presence from Changed, as for --ignore-unfixed: =false is a write.
		autoPlayground, _ := cmd.Flags().GetBool("auto-playground")
		changes["ci_auto_playground"] = autoPlayground
	}

	if cmd.Flags().Changed("playground-idle-minutes") {
		idleMinutes, _ := cmd.Flags().GetInt("playground-idle-minutes")
		// Checked here as well as on the platform so an out-of-range value is
		// a usage error that names the bounds before anything is sent. Zero
		// is a real value (tear the playground down as soon as it is idle),
		// so it is sent, not dropped.
		if idleMinutes < client.CIPlaygroundIdleMinutesMin || idleMinutes > client.CIPlaygroundIdleMinutesMax {
			return nil, withExitCode(exitUsage, fmt.Errorf("--playground-idle-minutes must be between %d and %d",
				client.CIPlaygroundIdleMinutesMin, client.CIPlaygroundIdleMinutesMax))
		}
		changes["ci_playground_idle_minutes"] = idleMinutes
	}

	return changes, nil
}

// organisationCISettingsIntFields maps each numeric flag to the wire field it
// writes. Registration and parsing both walk it, so a renamed flag cannot
// become a no-op that cobra accepts and the change loop never matches.
var organisationCISettingsIntFields = map[string]string{
	"max-parallel-runs":       "ci_max_parallel_runs",
	"artifact-retention-days": "ci_artifact_retention_days",
	"cache-retention-days":    "ci_cache_retention_days",
	"run-retention-days":      "ci_run_retention_days",
}

// organisationCISettingsIntUsage is the help string for each field in
// organisationCISettingsIntFields, kept beside it so init can catch a field
// added without one rather than registering no flag at all.
var organisationCISettingsIntUsage = map[string]string{
	"max-parallel-runs":       "How many of this organisation's pipeline runs may be in flight at once",
	"artifact-retention-days": "How long a run's artifacts survive",
	"cache-retention-days":    "How long a run's caches survive",
	"run-retention-days":      "How long a repository's concluded run history survives (7-365)",
}

// organisationCIMaxParallelSteps reads --max-parallel-steps into the value
// the endpoint takes: the word auto, or a number between the platform's
// bounds, which switches auto off.
func organisationCIMaxParallelSteps(rawValue string) (any, error) {
	value := strings.ToLower(strings.TrimSpace(rawValue))
	if value == client.CIMaxParallelStepsAuto {
		return client.CIMaxParallelStepsAuto, nil
	}
	number, parseError := strconv.Atoi(value)
	if parseError != nil || number < client.CIMaxParallelStepsMin || number > client.CIMaxParallelStepsMax {
		return nil, withExitCode(exitUsage, fmt.Errorf("--max-parallel-steps must be between %d and %d or %s, got %q",
			client.CIMaxParallelStepsMin, client.CIMaxParallelStepsMax, client.CIMaxParallelStepsAuto, rawValue))
	}
	return number, nil
}

// maxParallelStepsAutoSuffix is " (auto: <reason>)" beside a step cap the
// platform works out itself, " (auto)" when it gave no reason, and empty for
// a number or a platform that predates auto.
func maxParallelStepsAutoSuffix(settings *client.OrganisationCISettings) string {
	if settings.MaxParallelStepsAuto == nil || !*settings.MaxParallelStepsAuto {
		return ""
	}
	if settings.MaxParallelStepsReason == nil {
		return " (auto)"
	}
	reason := strings.TrimSuffix(strings.TrimSpace(*settings.MaxParallelStepsReason), ".")
	if reason == "" {
		return " (auto)"
	}
	return fmt.Sprintf(" (auto: %s)", reason)
}

func renderOrganisationCISettings(cmd *cobra.Command, settings *client.OrganisationCISettings) {
	out := cmd.OutOrStdout()

	switch {
	case settings.ClusterID == nil:
		_, _ = fmt.Fprintln(out,
			"Pipeline cluster:        (none - pipeline steps have nowhere to run)")
	case settings.ClusterName == nil || *settings.ClusterName == "":
		// The id without a name is the deleted-cluster case, and it is worth
		// saying out loud: the settings still point somewhere, and the run
		// that fails for it gives no hint that the target stopped existing.
		_, _ = fmt.Fprintf(out,
			"Pipeline cluster:        %s (no such cluster - it has been deleted)\n", *settings.ClusterID)
	default:
		_, _ = fmt.Fprintf(out, "Pipeline cluster:        %s\n", *settings.ClusterName)
	}

	_, _ = fmt.Fprintf(out, "Build fallback:          %s\n", settings.BuildFallback)
	// Absent from a platform that predates CI playgrounds, which then prints
	// no line rather than a "no" it never said.
	if settings.AutoPlayground != nil {
		_, _ = fmt.Fprintf(out, "CI playground:           %s\n", yesNo(*settings.AutoPlayground))
	}
	if settings.PlaygroundIdleMinutes != nil {
		_, _ = fmt.Fprintf(out, "Playground idle time:    %d minutes\n", *settings.PlaygroundIdleMinutes)
	}
	_, _ = fmt.Fprintf(out, "Max parallel runs:       %d\n", settings.MaxParallelRuns)
	_, _ = fmt.Fprintf(out, "Max parallel steps:      %d%s\n", settings.MaxParallelSteps,
		maxParallelStepsAutoSuffix(settings))
	// Absent from a platform that predates the setting, which then prints no
	// line rather than an empty value.
	if settings.RunAdmission != "" {
		_, _ = fmt.Fprintf(out, "Run admission:           %s\n", runAdmissionLabel(settings.RunAdmission))
	}
	// Both absent from a platform that predates them, which then prints no
	// line rather than an "off" it never said.
	if settings.PullRequestAgeingMinutes != nil {
		_, _ = fmt.Fprintf(out, "Pull request ageing:     %s\n",
			pullRequestAgeingLabel(*settings.PullRequestAgeingMinutes))
	}
	if settings.RunBudgetFromFirstDispatch != nil {
		_, _ = fmt.Fprintf(out, "Run budget counts from:  %s\n",
			runBudgetStartLabel(*settings.RunBudgetFromFirstDispatch))
	}
	// Absent from a platform that predates the setting, which then prints no
	// line rather than an empty value.
	if settings.StepPlacement != "" {
		_, _ = fmt.Fprintf(out, "Step placement:          %s\n", stepPlacementLabel(settings.StepPlacement))
		renderStepPlacementIneligibleMembers(out, settings)
	}
	if settings.AutomaticMemoryRequests != "" {
		_, _ = fmt.Fprintf(out, "Memory requests:         %s\n",
			automaticMemoryRequestsLabel(settings.AutomaticMemoryRequests))
	}
	if len(settings.AllowedImagePrefixes) == 0 {
		_, _ = fmt.Fprintln(out, "Allowed image prefixes:  (any)")
	} else {
		_, _ = fmt.Fprintf(out, "Allowed image prefixes:  %s\n",
			strings.Join(settings.AllowedImagePrefixes, ", "))
	}
	if len(settings.EgressAllowedCIDRs) == 0 {
		_, _ = fmt.Fprintln(out, "Egress allowed CIDRs:    (none - steps reach the public internet only)")
	} else {
		_, _ = fmt.Fprintf(out, "Egress allowed CIDRs:    %s\n",
			strings.Join(settings.EgressAllowedCIDRs, ", "))
	}
	_, _ = fmt.Fprintf(out, "Artifact retention:      %d days\n", settings.ArtifactRetentionDays)
	_, _ = fmt.Fprintf(out, "Cache retention:         %d days\n", settings.CacheRetentionDays)
	_, _ = fmt.Fprintf(out, "Run retention:           %d days\n", settings.RunRetentionDays)
	_, _ = fmt.Fprintf(out, "Image gate:              %s\n", settings.ImageGate)
	_, _ = fmt.Fprintf(out, "Ignore unfixed findings: %s\n", yesNo(settings.IgnoreUnfixed))
	if len(settings.AlwaysRunStages) > 0 {
		_, _ = fmt.Fprintf(out, "Always-run stages:       %s\n", strings.Join(settings.AlwaysRunStages, ", "))
	} else if settings.FullRunOnDefaultBranch != nil {
		_, _ = fmt.Fprintln(out, "Always-run stages:       (none - path filters apply as written)")
	}
	if settings.FullRunOnDefaultBranch != nil {
		_, _ = fmt.Fprintf(out, "Full run on default:     %s\n", yesNo(*settings.FullRunOnDefaultBranch))
	}
	if settings.SkipMarkers != "" {
		_, _ = fmt.Fprintf(out, "Skip markers honoured:   %s\n", settings.SkipMarkers)
	}
	if settings.PlatformBuildsEnabled != nil {
		_, _ = fmt.Fprintf(out, "Platform builds enabled: %s\n", yesNo(*settings.PlatformBuildsEnabled))
	}

	if settings.IsDefault {
		_, _ = fmt.Fprintln(out,
			"\nEvery value above is Ankra's default; nothing has been set on this organisation.")
	}

	renderPlatformBuildsNote(cmd, settings)
	if settings.WorkspaceSandboxWarning != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n", settings.WorkspaceSandboxWarning)
	}
}

// runAdmissionLabel says beside a run-admission value what it does to a
// queued run. A value this build does not know is printed as the platform
// sent it.
func runAdmissionLabel(runAdmission string) string {
	switch runAdmission {
	case client.CIRunAdmissionFixed:
		return "fixed (a queued run starts under max parallel runs)"
	case client.CIRunAdmissionShadow:
		return "shadow (as fixed; what capacity would decide is counted)"
	case client.CIRunAdmissionCapacity:
		return "capacity (max parallel runs is a ceiling; a queued run also waits for free CI step capacity)"
	case client.CIRunAdmissionResources:
		return "resources (capacity counted in free node CPU and memory; a step is sent only when a node has its requests free)"
	default:
		return runAdmission
	}
}

// pullRequestAgeingLabel says what the ageing threshold does to a run that is
// not default-branch work.
func pullRequestAgeingLabel(minutes int) string {
	if minutes == 0 {
		return "off (default-branch pushes and merge train cars always go first)"
	}
	return fmt.Sprintf("%d minutes (a run queued this long goes first with default-branch work)", minutes)
}

// runBudgetStartLabel says when a run's overall time budget starts counting,
// and so whether time spent queued spends it.
func runBudgetStartLabel(isFromFirstDispatch bool) string {
	if isFromFirstDispatch {
		return "first dispatched step (time queued before it spends none of the budget)"
	}
	return "run creation (time queued spends the budget)"
}

// automaticMemoryRequestsLabel says beside a value how much memory a step
// requests under it. A value this build does not know is printed as the
// platform sent it.
func automaticMemoryRequestsLabel(memoryRequests string) string {
	switch memoryRequests {
	case client.CIAutomaticMemoryRequestsOff:
		return "off (a step requests the memory it declares)"
	case client.CIAutomaticMemoryRequestsShadow:
		return "shadow (as off; the request on would make is recorded)"
	case client.CIAutomaticMemoryRequestsOn:
		return "on (a step requests what its recent runs used, with its limit as declared)"
	default:
		return memoryRequests
	}
}

// renderStepPlacementIneligibleMembers prints one line per CI pool member
// that takes no part in step placement, with why and, where one command fixes
// it, that command. A platform that predates the field prints nothing: it
// has said nothing about the members, which is not the same as every member
// taking part.
func renderStepPlacementIneligibleMembers(out io.Writer, settings *client.OrganisationCISettings) {
	if settings.StepPlacementIneligibleMembers == nil {
		return
	}
	for _, member := range *settings.StepPlacementIneligibleMembers {
		_, _ = fmt.Fprintf(out, "  %s\n", stepPlacementIneligibleMemberLine(member))
	}
}

// stepPlacementWriteIneligibleMembers answers the members a write that set
// step placement to on or shadow warns about, after the write, on stderr: nil
// when the write did not name --step-placement on or shadow, or when the
// platform's answer does not carry the field.
func stepPlacementWriteIneligibleMembers(changes map[string]any,
	settings *client.OrganisationCISettings) []client.CIStepPlacementIneligibleMember {
	placement, isNamed := changes["ci_step_placement"].(string)
	if !isNamed || (placement != client.CIStepPlacementOn && placement != client.CIStepPlacementShadow) {
		return nil
	}
	if settings.StepPlacementIneligibleMembers == nil {
		return nil
	}
	return *settings.StepPlacementIneligibleMembers
}

// renderStepPlacementWriteWarning prints the members a step placement write
// leaves out, one line each, and nothing when there are none.
func renderStepPlacementWriteWarning(out io.Writer, members []client.CIStepPlacementIneligibleMember) {
	if len(members) == 0 {
		return
	}
	_, _ = fmt.Fprintln(out, "\nStep placement cannot use every CI pool member:")
	for _, member := range members {
		_, _ = fmt.Fprintf(out, "  %s\n", stepPlacementIneligibleMemberLine(member))
	}
}

// stepPlacementIneligibleMemberLine says why one CI pool member takes no part
// in step placement. A reason this build does not know is printed as the
// platform sent it.
func stepPlacementIneligibleMemberLine(member client.CIStepPlacementIneligibleMember) string {
	name := member.ClusterName
	if name == "" {
		name = member.ClusterID
	}
	const consequence = "runs that start there keep every step there, and no step moves to it"
	switch member.Reason {
	case client.CIStepPlacementIneligibleStepWorkspacesOff:
		return fmt.Sprintf("%s: not used by step placement, its step workspaces are off, so %s. "+
			"Fix: ankra cluster agent ci set --step-workspaces on --cluster %s", name, consequence, name)
	case client.CIStepPlacementIneligibleAgentWithoutStepWorkspaces:
		return fmt.Sprintf("%s: not used by step placement, its agent does not run per-step workspaces, so %s. "+
			"Upgrade the agent first", name, consequence)
	case client.CIStepPlacementIneligibleNoAgent:
		return fmt.Sprintf("%s: not used by step placement, it has no agent", name)
	case client.CIStepPlacementIneligibleUnknown:
		return fmt.Sprintf("%s: not known to be used by step placement, its step workspaces could not be read", name)
	default:
		return fmt.Sprintf("%s: not used by step placement (%s)", name, member.Reason)
	}
}

// stepPlacementLabel says beside a step-placement value where a later step
// goes when its run's CI pool member has no room for it. A value this build
// does not know is printed as the platform sent it.
func stepPlacementLabel(stepPlacement string) string {
	switch stepPlacement {
	case client.CIStepPlacementOff:
		return "off (a later step waits for room on its run's CI pool member)"
	case client.CIStepPlacementShadow:
		return "shadow (as off; the member on would choose is recorded)"
	case client.CIStepPlacementOn:
		return "on (a later step with no room on its run's member goes to another CI pool member)"
	default:
		return stepPlacement
	}
}

// renderPlatformBuildsNote says what platform_builders cannot promise on its
// own. Opting into the fallback is necessary but not sufficient: the
// Ankra-operated build lane is additionally gated on a capability Ankra grants
// per organisation. When it is off, a build step concludes with a sentence
// about the fallback, and an administrator who reads it as being about the
// setting goes and changes a setting that was already correct (PLA-825,
// PLA-850).
//
// The sentence this note quotes is the one the platform emits today, and it
// is quoted so a reader can match it against the step in front of them. It
// used to be "the organisation's build fallback is 'none'", which named the
// setting for a failure that was never about the setting; cluster-scheduler's
// pipeline_step_dispatch now says "Ankra's platform-operated build fallback is
// not enabled for this organisation yet" for the dark grant, and keeps the
// 'none' sentence for an organisation whose setting really is none - which
// this note never prints for, since there is no contradiction to warn about
// then. Quoting the retired sentence sent a reader looking for text no step
// carries any more (PLA-868).
//
// A platform that reports the grant settles it, so only a denial needs a
// sentence. A platform that predates the field leaves the grant unknown, and
// the caveat stays, with the one read that does reveal it.
func renderPlatformBuildsNote(cmd *cobra.Command, settings *client.OrganisationCISettings) {
	if settings.BuildFallback != client.CIBuildFallbackPlatformBuilders {
		return
	}
	out := cmd.OutOrStdout()
	switch {
	case settings.PlatformBuildsEnabled == nil:
		_, _ = fmt.Fprintln(out,
			"\nNote: platform_builders also needs the platform-builders capability, which these\n"+
				"settings do not show. A build step that fails with \"Ankra's platform-operated\n"+
				"build fallback is not enabled for this organisation yet\" while this reads\n"+
				"platform_builders is missing the capability, not the setting.\n"+
				"`ankra application build list <application-id>` answering 404 means it is off.")
	case !*settings.PlatformBuildsEnabled:
		_, _ = fmt.Fprintln(out,
			"\nNote: Ankra has not granted this organisation the platform-builders capability, so\n"+
				"no build falls back to Ankra's builders even though this reads platform_builders.\n"+
				"A build step that fails with \"Ankra's platform-operated build fallback is not\n"+
				"enabled for this organisation yet\" is missing that grant, not the setting, and\n"+
				"only Ankra can enable it.")
	}
}

func init() {
	registerStructuredOutputFlags(orgCISettingsGetCmd, orgCISettingsSetCmd)

	orgCISettingsSetCmd.Flags().String("cluster", "",
		"Cluster name or id that pipeline steps run on; empty clears it")
	orgCISettingsSetCmd.Flags().String("build-fallback", "",
		"Whether a build may fall back to Ankra's build cluster when the pipeline cluster's agent "+
			"does not run pipeline steps, or its node runtime confines the rootless builder: "+
			"platform_builders or none")
	orgCISettingsSetCmd.Flags().StringArray("allowed-image-prefix", nil,
		"Image prefix a step may name (repeatable); replaces the list, empty clears it")
	orgCISettingsSetCmd.Flags().String("image-gate", "",
		"Which image findings block a publish: app, all or off")
	orgCISettingsSetCmd.Flags().StringArray("egress-allowed-cidr", nil,
		"Private CIDR pipeline steps may reach (repeatable); replaces the list, empty clears it")
	orgCISettingsSetCmd.Flags().Bool("ignore-unfixed", true,
		"Let a gate stage leave findings with no available fix out of its verdict; =false makes every unfixed finding block")
	orgCISettingsSetCmd.Flags().StringArray("always-run-stage", nil,
		"Stage that runs whatever its path filters say, with every stage it needs (repeatable); replaces the list, empty clears it")
	orgCISettingsSetCmd.Flags().Bool("full-run-on-default-branch", false,
		"Run every stage on a push to a repository's default branch, setting path filters aside; =false applies them")
	orgCISettingsSetCmd.Flags().String("skip-markers", "",
		"Where a [skip ci] marker in a pushed commit skips the run: everywhere, except_default_branch (default) or never")
	orgCISettingsSetCmd.Flags().String("run-admission", "",
		"When a queued run starts: fixed (default; whenever the organisation is under max parallel runs), "+
			"shadow (as fixed; what capacity would decide is counted), capacity (max parallel runs is a "+
			"ceiling; a queued run also waits for free CI step capacity) or resources (capacity counted in the "+
			"CPU and memory the CI nodes have free; a step is sent only when a node has its requests free)")
	// Ankra's defaults again (off for both), sent only when the flag is passed.
	orgCISettingsSetCmd.Flags().Int("pull-request-ageing-minutes", 0,
		"Minutes a run that is not default-branch work waits, counted from when it was queued, before it goes "+
			"first with default-branch pushes and merge train cars (0-1440; 0 never ages a run)")
	orgCISettingsSetCmd.Flags().Bool("run-budget-from-first-dispatch", false,
		"Count a run's overall time budget from its first dispatched step instead of its creation, so time "+
			"queued spends none of it; =false counts from creation")
	orgCISettingsSetCmd.Flags().String("step-placement", "",
		"Where a later step of a run with per-step workspaces goes when the run's CI pool member has no room "+
			"for it: off (default; it waits there), shadow (as off; the member on would choose is recorded) "+
			"or on (another CI pool member with room)")
	orgCISettingsSetCmd.Flags().String("automatic-memory-requests", "",
		"How much memory a step requests on its node: off (default; what it declares), shadow (as off; what on "+
			"would request is recorded) or on (what its recent runs used, never more than it declares, with its "+
			"limit unchanged)")
	// The defaults shown are Ankra's own, as for --ignore-unfixed; neither is
	// sent unless the flag is passed.
	orgCISettingsSetCmd.Flags().Bool("auto-playground", true,
		"Move a run whose largest step no node of the pipeline cluster can hold to a short-lived CI playground "+
			"on Ankra Cloud, which can be billed for the time it exists; =false keeps every run on the pipeline cluster")
	orgCISettingsSetCmd.Flags().Int("playground-idle-minutes", client.CIPlaygroundIdleMinutesDefault,
		"How many minutes an idle CI playground on a paid plan is kept before it is torn down (0-1440); "+
			"it is billed for as long as it is kept")
	orgCISettingsSetCmd.Flags().String("max-parallel-steps", "",
		"How many steps of one run may be in flight at once: auto (each run's share of the CI pool, "+
			"worked out on every pass) or a number from 1 to 256, which switches auto off")
	// Both directions of drift are fatal: walking the field map catches a
	// field with no usage string, the count check catches a usage string
	// naming a flag that writes nothing.
	if len(organisationCISettingsIntUsage) != len(organisationCISettingsIntFields) {
		panic("CI settings int flag usage and wire-field maps disagree")
	}
	for flagName := range organisationCISettingsIntFields {
		usage, hasUsage := organisationCISettingsIntUsage[flagName]
		if !hasUsage {
			panic("CI setting flag " + flagName + " has no usage string")
		}
		orgCISettingsSetCmd.Flags().Int(flagName, 0, usage)
	}

	orgCISettingsCmd.AddCommand(orgCISettingsGetCmd)
	orgCISettingsCmd.AddCommand(orgCISettingsSetCmd)
	orgCmd.AddCommand(orgCISettingsCmd)
}
