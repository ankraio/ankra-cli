package cmd

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ankra/internal/client"
)

const stackNotReported = "Not reported"

// The stack's own jobs and a member's job can both belong to different
// deploys. Only last_deploy identifies the latest group and its start time.
func lastStackDeploy(reading client.StackReading, clusterState string) string {
	if reading.IsZero() {
		return stackNotReported
	}
	if string(reading.RawMessage) == "null" {
		return "No deploy recorded"
	}
	var deploy struct {
		Status  string    `json:"operation_status"`
		Created time.Time `json:"created_at"`
	}
	if json.Unmarshal(reading.RawMessage, &deploy) != nil || deploy.Created.IsZero() || deploy.Status == "" {
		return "Could not read the last deploy"
	}
	outcome := stackNotReported
	switch strings.ToLower(deploy.Status) {
	case "running", "cleanup":
		outcome = "In progress"
	case "stopping", "cancelling":
		outcome = "Stopping"
	case "success", "succeeded", "completed":
		outcome = "Completed"
	case "failed", "critical", "timeout":
		outcome = "Failed"
	case "cancelled":
		outcome = "Cancelled"
	}
	if outcome == "In progress" || outcome == "Stopping" {
		if clusterState == clusterStateStopped {
			outcome = "Stopped reporting"
		} else if !clusterOnline(clusterState) {
			outcome = "Last reported " + strings.ToLower(outcome)
		}
	}
	return deploy.Created.UTC().Format("2006-01-02 15:04 UTC") + " · " + outcome
}

type stackStatus struct {
	state, deploy, attention        string
	draft, partlyUninstalled        bool
	manifests, addons, applications []stackPartStatus
}

type stackPartStatus struct {
	state, job, health string
}

type stackJob struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Superseded bool   `json:"superseded"`
}

func stackPartDraft(report client.StackPartReport) bool {
	return report.Draft || string(report.HealthUnknownReason.RawMessage) == `"draft"`
}

func readStackJob(reading client.StackReading) stackJob {
	var job stackJob
	if !reading.IsZero() && json.Unmarshal(reading.RawMessage, &job) != nil {
		return stackJob{}
	}
	return job
}

func (job stackJob) failed() bool {
	return !job.Superseded && (job.Status == "failed" || job.Status == "timeout")
}

func (job stackJob) removal() bool {
	switch job.Name {
	case "uninstall_addon", "delete_kubernetes_manifest", "delete_kubernetes_application":
		return true
	}
	return false
}

var stackJobEndings = map[string]string{
	"failed": "Failed", "timeout": "Timed out", "success": "Completed", "cancelled": "Cancelled",
}

// A configuration step can outlive a successful uninstall. Only the
// three member removals above establish that a part left the cluster.
func (job stackJob) label(clusterState string, removalFailed bool) string {
	removal := job.removal()
	cleanup := job.Name == "delete_addon_configuration"
	prefix := ""
	switch {
	case cleanup:
		prefix = "Configuration removal "
	case removal:
		prefix = "Removal "
	}
	if ending := stackJobEndings[job.Status]; ending != "" {
		if cleanup && job.Status == "success" {
			return "Configuration removed"
		}
		if prefix == "" {
			return ending
		}
		return prefix + strings.ToLower(ending)
	}
	switch job.Status {
	case "pending", "blocked":
		if removal && clusterState == clusterStateStopped {
			return "Removal not started"
		}
		if prefix != "" {
			return prefix + "waiting"
		}
		return "Waiting"
	case "running", "cancelling":
		if clusterState == clusterStateStopped {
			if prefix != "" {
				return prefix + "stopped reporting"
			}
			return "Stopped reporting"
		}
		if !clusterOnline(clusterState) || (removal && removalFailed) {
			if prefix != "" {
				return prefix + "last reported " + job.Status
			}
			return "Last reported " + job.Status
		}
		if cleanup {
			return "Removing configuration"
		}
		if removal {
			return "Removing"
		}
		if job.Name == "" {
			return "In progress"
		}
		return "Deploying"
	}
	return stackNotReported
}

var stackHealthReasons = map[string]string{
	"stale":                 "Health report out of date",
	"unavailable":           "Health unavailable",
	"cluster_stopped":       "Cluster was stopped",
	"cluster_not_reporting": "Cluster not reporting",
	"not_reported":          "No health report",
	"draft":                 "Open draft",
}

// A reason, even one this CLI does not know, withholds the reading. On
// older platforms health could be a string or an object with a status,
// without either the reason or the timestamp field.
func stackHealth(report client.StackPartReport, state string, stopped bool) (label string, reported bool) {
	if report.Draft {
		return "Not reported (Open draft)", false
	}
	if reason := report.HealthUnknownReason; !reason.IsZero() && string(reason.RawMessage) != "null" {
		var code string
		if json.Unmarshal(reason.RawMessage, &code) == nil && stackHealthReasons[code] != "" {
			return "Not reported (" + stackHealthReasons[code] + ")", false
		}
		return stackNotReported, false
	}
	if stopped || state != "up" || report.Health.IsZero() {
		return stackNotReported, false
	}
	if !report.HealthReadAt.IsZero() || !report.HealthUnknownReason.IsZero() {
		var at time.Time
		if json.Unmarshal(report.HealthReadAt.RawMessage, &at) != nil || at.IsZero() {
			return stackNotReported, false
		}
	}
	var health string
	if json.Unmarshal(report.Health.RawMessage, &health) != nil {
		var legacy struct {
			Status string `json:"status"`
		}
		if json.Unmarshal(report.Health.RawMessage, &legacy) != nil {
			return stackNotReported, false
		}
		health = legacy.Status
	}
	switch strings.ToLower(health) {
	case "healthy":
		return "Running", true
	case "progressing":
		return "Deploying", true
	case "degraded":
		return "Unhealthy", true
	case "missing":
		return "Missing", true
	case "suspended":
		return "Paused", true
	}
	return stackNotReported, false
}

func clusterOnline(state string) bool { return state == "online" || state == "running" }

func clusterUnavailable(state string) bool {
	return state != "" && state != "unknown" && !clusterOnline(state)
}

// Match the Stacks page's lock when the listing rolls a group of stopping
// members up as "up". A description is itself an up row. A deployed stack's
// draft can mask its own lock, so only its members' observations speak.
func stackHolds(stack *client.ClusterStackListItem, clusterHold bool) (held, removalFailed bool) {
	known, leaving := 0, false
	allLeaving := true
	observe := func(state string, deleting bool, report client.StackPartReport) {
		switch state {
		case "stopping":
			leaving = leaving || !deleting
			// A failed child can hold a parent of any kind. The listing
			// omits some edges, so check the whole stack before rendering
			// any sibling's removal as active.
			if !removalFailed && !stackPartDraft(report) {
				job := readStackJob(report.Job)
				removalFailed = job.removal() && job.failed()
			}
		case "up", "updating", "creating":
			allLeaving = false
		case "down":
		default:
			return
		}
		known++
	}
	if stack.Description != "" {
		observe("up", false, client.StackPartReport{})
	}
	for _, part := range stack.Manifests {
		observe(part.State, part.DeletePermanently, part.StackPartReport)
	}
	for _, part := range stack.Addons {
		observe(part.State, part.DeletePermanently, part.StackPartReport)
	}
	for _, part := range stack.Applications {
		observe(part.State, part.DeletePermanently, part.StackPartReport)
	}
	if stack.Uninstalled || stack.DeletePermanently {
		return true, removalFailed
	}
	if known < 2 {
		// The cluster hold takes precedence over a down-only stack lock.
		return (stack.State == "down" && !clusterHold) || (stack.State == "stopping" && leaving), removalFailed
	}
	return allLeaving && leaving, removalFailed
}

// The API decides every add-on's health on a page from one cluster
// reading. A later page may see a different state. Use the actual response
// boundaries, including short pages, before selecting a stack by name.
func stackPageStates(stacks []client.ClusterStackListItem, lookup string) map[int]string {
	states := make(map[int]string)
	start := 0
	for i := range stacks {
		page := stacks[i].ResponsePage
		if i+1 == len(stacks) || stacks[i+1].ResponsePage != page {
			states[page] = stackClusterState(stacks[start:i+1], lookup)
			start = i + 1
		}
	}
	return states
}

func stackDraftOnly(stack *client.ClusterStackListItem) bool {
	return stack.IsDraftOnly || stack.Lifecycle == "draft_only" || stack.State == "draft"
}

func stackHealthProblem(health string) bool {
	return health == "Unhealthy" || health == "Missing"
}

func stackClusterState(page []client.ClusterStackListItem, lookup string) string {
	if clusterUnavailable(lookup) && lookup != "offline" {
		return lookup
	}
	var inferred string
	for i := range page {
		if stackDraftOnly(&page[i]) {
			continue
		}
		for _, addon := range page[i].Addons {
			if stackPartDraft(addon.StackPartReport) {
				continue
			}
			if lookup == "offline" {
				// An offline cluster withholds all health. A newer report
				// contradicts the lookup without proving jobs are still active.
				if !addon.HealthReadAt.IsZero() {
					if _, reported := stackHealth(addon.StackPartReport, addon.State, false); reported {
						return "unknown"
					}
				}
				continue
			}
			var observed string
			switch string(addon.HealthUnknownReason.RawMessage) {
			case `"cluster_stopped"`:
				observed = clusterStateStopped
			case `"cluster_not_reporting"`:
				observed = "offline"
			default:
				observed = "unknown"
			}
			if observed != "unknown" && clusterOnline(lookup) {
				// The lookup and listing disagree about current activity.
				return "unknown"
			}
			if inferred != "" && observed != inferred {
				return lookup
			}
			inferred = observed
		}
	}
	if inferred == "" || inferred == "unknown" {
		return lookup
	}
	return inferred
}

func readStackStatus(stack *client.ClusterStackListItem, clusterState string) stackStatus {
	powerHold := clusterState == clusterStateStopped || clusterState == "starting"
	unavailable := clusterUnavailable(clusterState)
	draftOnly := stackDraftOnly(stack)
	view := stackStatus{
		deploy: lastStackDeploy(stack.LastDeploy, clusterState),
		state:  valueOrDashString(stack.State),
		draft:  draftOnly || stack.DraftID != "" || stack.Lifecycle == "deployed_dirty",
	}
	if draftOnly {
		view.state = "Draft only"
	} else if view.draft {
		view.state = "Open draft"
	}
	held, removalFailed := stackHolds(stack, powerHold)
	held = held && !view.draft
	paused := !view.draft && stack.DeletePermanently && unavailable
	needs := 0
	incomplete := stack.Manifests == nil && stack.Addons == nil && stack.Applications == nil
	read := func(report client.StackPartReport, state string, addon, deleting bool) stackPartStatus {
		if draftOnly {
			return stackPartStatus{state: "Draft only", job: "Not deployed", health: "Not reported (Draft only)"}
		}
		job := readStackJob(report.Job)
		label := job.label(clusterState, removalFailed)
		if job.Superseded && label != stackNotReported {
			label += " (superseded)"
		}
		// Draft rows carry placeholder state, but their job belongs to
		// the deployed member. A successful removal proves it is down.
		if stackPartDraft(report) {
			report.Draft = true
			state = "Not reported (Open draft)"
			if job.removal() && job.Status == "success" && !job.Superseded {
				state = "down"
			}
		}
		// An uninstall can leave a deployed part up. Its health still
		// matters even though only failed removals count on a held stack.
		if stack.Uninstalled && !view.draft && state == "up" {
			view.partlyUninstalled = true
		}
		health, reported := stackHealth(report, state, unavailable)
		part := stackPartStatus{state: state, job: label, health: health}
		failed := job.failed()
		moving := !job.Superseded && (job.Status == "running" || job.Status == "pending" || job.Status == "blocked" || job.Status == "cancelling")
		switch {
		case unavailable && deleting && !report.Draft && (state == "stopping" || state == "down") && (held || job.removal()):
			// A permanent deletion pauses while offline. An uninstall failure
			// remains actionable even then.
			paused = true
		case held:
			// A held stack needs attention only when a member removal
			// failed while stopping. A missing state or job identity
			// cannot establish that the member is already off the cluster.
			switch state {
			case "stopping":
				if failed && job.removal() {
					needs++
				} else if label == stackNotReported || (failed && strings.TrimSpace(job.Name) == "") {
					incomplete = true
				}
			case "down", "up", "creating", "updating":
			default:
				incomplete = true
			}
		case powerHold:
			// A stopped or starting cluster speaks for every part.
		case failed:
			needs++
		case moving:
			// An active job takes precedence over a past health report.
		case stackHealthProblem(part.health):
			needs++
		case label == stackNotReported:
			incomplete = true
		case state == "up":
			if addon && !reported {
				incomplete = true
			}
		case state == "down" || state == "creating" || state == "updating" || state == "stopping":
			// These states don't carry a live health reading.
		default:
			incomplete = true
		}
		return part
	}
	for _, part := range stack.Manifests {
		view.manifests = append(view.manifests, read(part.StackPartReport, part.State, false, part.DeletePermanently))
	}
	for _, part := range stack.Addons {
		view.addons = append(view.addons, read(part.StackPartReport, part.State, true, part.DeletePermanently))
	}
	for _, part := range stack.Applications {
		view.applications = append(view.applications, read(part.StackPartReport, part.State, false, part.DeletePermanently))
	}
	switch {
	case draftOnly:
		view.attention = "Not deployed"
	case paused && needs == 0 && !incomplete:
		view.attention = "Deletion paused"
	case powerHold && !held:
		view.attention = "Cluster " + clusterState
	case incomplete && needs == 0:
		view.attention = stackNotReported
	case incomplete:
		view.attention = fmt.Sprintf("At least %d", needs)
	default:
		view.attention = strconv.Itoa(needs)
	}
	if paused && (needs > 0 || incomplete) {
		view.attention += " · Deletion paused"
	}
	return view
}
