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
func lastStackDeploy(reading client.StackReading, stopped bool) string {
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
	if stopped && (outcome == "In progress" || outcome == "Stopping") {
		outcome = "Stopped reporting"
	}
	return deploy.Created.UTC().Format("2006-01-02 15:04 UTC") + " · " + outcome
}

type stackStatus struct {
	deploy, attention               string
	manifests, addons, applications []stackPartStatus
}

type stackPartStatus struct {
	job, health string
}

type stackJob struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Superseded bool   `json:"superseded"`
}

func (job stackJob) removal() bool {
	switch job.Name {
	case "uninstall_addon", "delete_kubernetes_manifest", "delete_kubernetes_application":
		return true
	}
	return false
}

func (job stackJob) label(stopped bool) string {
	removal := job.removal()
	switch job.Status {
	case "failed":
		if removal {
			return "Removal failed"
		}
		return "Failed"
	case "timeout":
		if removal {
			return "Removal timed out"
		}
		return "Timed out"
	case "pending", "blocked":
		if stopped && removal {
			return "Removal not started"
		}
		if removal {
			return "Removing"
		}
		return "Waiting"
	case "running", "cancelling":
		if stopped && removal {
			return "Removal stopped reporting"
		}
		if stopped {
			return "Stopped reporting"
		}
		if removal {
			return "Removing"
		}
		return "Deploying"
	case "success":
		if removal {
			return "Removal completed"
		}
		return "Completed"
	case "cancelled":
		if removal {
			return "Removal cancelled"
		}
		return "Cancelled"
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
func stackHealth(report client.StackPartReport, state string, stopped bool) string {
	if report.Draft {
		return "Not reported (Open draft)"
	}
	if reason := report.HealthUnknownReason; !reason.IsZero() && string(reason.RawMessage) != "null" {
		var code string
		if json.Unmarshal(reason.RawMessage, &code) == nil && stackHealthReasons[code] != "" {
			return "Not reported (" + stackHealthReasons[code] + ")"
		}
		return stackNotReported
	}
	if stopped || state != "up" || report.Health.IsZero() {
		return stackNotReported
	}
	if !report.HealthReadAt.IsZero() || !report.HealthUnknownReason.IsZero() {
		var at time.Time
		if json.Unmarshal(report.HealthReadAt.RawMessage, &at) != nil || at.IsZero() {
			return stackNotReported
		}
	}
	var health string
	if json.Unmarshal(report.Health.RawMessage, &health) != nil {
		var legacy struct {
			Status string `json:"status"`
		}
		if json.Unmarshal(report.Health.RawMessage, &legacy) != nil {
			return stackNotReported
		}
		health = legacy.Status
	}
	switch strings.ToLower(health) {
	case "healthy":
		return "Running"
	case "progressing":
		return "Deploying"
	case "degraded":
		return "Unhealthy"
	case "missing":
		return "Missing"
	case "suspended":
		return "Paused"
	}
	return stackNotReported
}

// Match the Stacks page's lock when the listing rolls a group of stopping
// members up as "up". A description is itself an up row. A deployed stack's
// draft can mask its own lock, so only its members' observations speak.
func stackHeld(stack *client.ClusterStackListItem) bool {
	if stack.DraftID != "" || stack.Lifecycle == "deployed_dirty" {
		return false
	}
	if stack.Uninstalled || stack.DeletePermanently {
		return true
	}
	known, leaving := 0, false
	allLeaving := true
	observe := func(state string, deleting bool) {
		switch state {
		case "stopping":
			leaving = leaving || !deleting
		case "up", "updating", "creating":
			allLeaving = false
		case "down":
		default:
			return
		}
		known++
	}
	if stack.Description != "" {
		observe("up", false)
	}
	for _, part := range stack.Manifests {
		observe(part.State, part.DeletePermanently)
	}
	for _, part := range stack.Addons {
		observe(part.State, part.DeletePermanently)
	}
	for _, part := range stack.Applications {
		observe(part.State, part.DeletePermanently)
	}
	if known < 2 {
		return stack.State == "down" || stack.State == "stopping" && leaving
	}
	return allLeaving && leaving
}

// Every add-on on the page gets a health decision from that read's
// cluster availability. Limit this evidence to the stack being displayed:
// a cluster may change state between listing pages.
func stackReportsStopped(stack *client.ClusterStackListItem) bool {
	reported := false
	for _, addon := range stack.Addons {
		if addon.Draft {
			continue
		}
		if string(addon.HealthUnknownReason.RawMessage) != `"cluster_stopped"` {
			return false
		}
		reported = true
	}
	return reported
}

func readStackStatus(stack *client.ClusterStackListItem, clusterState string) stackStatus {
	stopped := clusterState == clusterStateStopped || (clusterState == "" && stackReportsStopped(stack))
	starting := clusterState == "starting"

	view := stackStatus{deploy: lastStackDeploy(stack.LastDeploy, stopped)}
	draft := stack.IsDraftOnly || stack.Lifecycle == "draft_only" || stack.State == "draft"
	held := stackHeld(stack)
	needs := 0
	incomplete := stack.Manifests == nil && stack.Addons == nil && stack.Applications == nil
	read := func(report client.StackPartReport, state string, addon, deleting bool) stackPartStatus {
		if draft {
			return stackPartStatus{job: "Not deployed", health: "Not reported (Draft only)"}
		}
		var job stackJob
		if !report.Job.IsZero() && json.Unmarshal(report.Job.RawMessage, &job) != nil {
			job = stackJob{}
		}
		label := job.label(stopped)
		if job.Superseded && label != stackNotReported {
			label += " (superseded)"
		}
		part := stackPartStatus{job: label, health: stackHealth(report, state, stopped || starting || held)}
		failed := !job.Superseded && (job.Status == "failed" || job.Status == "timeout")
		moving := !job.Superseded && (job.Status == "running" || job.Status == "pending" || job.Status == "blocked" || job.Status == "cancelling")
		// A lock or uninstall speaks only for a removal that failed to
		// take a stopping part off the cluster. A deletion pauses on stop.
		switch {
		case held:
			if state == "stopping" && failed && job.removal() && !((stopped || starting) && deleting) {
				needs++
			}
			if state == "stopping" && label == stackNotReported {
				incomplete = true
			}
		case stopped || starting:
			// A stopped or starting cluster speaks for every part.
		case failed:
			needs++
		case moving:
			// An active job takes precedence over a past health report.
		case part.health == "Unhealthy" || part.health == "Missing":
			needs++
		case label == stackNotReported || report.Draft:
			incomplete = true
		case state == "up":
			if addon && strings.HasPrefix(part.health, stackNotReported) {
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
	case draft:
		view.attention = "Not deployed"
	case starting && !held:
		view.attention = "Cluster starting"
	case stopped && !held:
		view.attention = "Cluster stopped"
	case incomplete && needs == 0:
		view.attention = stackNotReported
	case incomplete:
		view.attention = fmt.Sprintf("At least %d", needs)
	default:
		view.attention = strconv.Itoa(needs)
	}
	return view
}
