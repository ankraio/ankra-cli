package cmd

// Tests for `ankra cluster node-group autoscaling why`: the request it sends,
// the human answer, -o json carrying the platform's whole document, and the
// exit codes of a group the cluster does not autoscale and of a platform that
// does not serve the route.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

// scaleDownAnswer is the platform's answer for a cluster whose autoscaler
// runs: one group at target 3 of minimum 2, a node a PodDisruptionBudget
// keeps and a node no checkable rule keeps.
const scaleDownAnswer = `{
  "cluster_id": "0b7c4d0e-5f6a-4b8c-9d0e-1f2a3b4c5d6e",
  "evaluated_at": "2026-12-28T19:03:00Z",
  "autoscaler": {"state": "running", "namespace": "ankra", "deployment": "cluster-autoscaler", "version": "1.37.0",
    "rules_version": "1.36", "settings_source": "deployment", "settings": {"scale_down_utilization_threshold": 0.5},
    "defaulted_settings": ["scale-down-delay-after-delete"], "report": null, "last_scale_up_at": null},
  "cluster_copy": {"state": "fresh", "observed_at": "2026-12-28T19:02:30Z", "age_seconds": 30},
  "groups": [{"name": "workers", "source": "node_group_settings", "node_count": 3, "min_count": 2, "max_count": 6,
    "autoscaler_target_size": 3, "autoscaler_min_size": 2, "removable_count": 1, "scale_down_hold": null}],
  "nodes": [
    {"name": "workers-1", "group": "workers", "ready": true, "verdict": "kept",
     "summary": "Kept: Pod shop/web-1 is covered by PodDisruptionBudget shop/web, which allows no disruption now.",
     "reasons": [{"code": "pod_disruption_budget_exhausted",
       "message": "Pod shop/web-1 is covered by PodDisruptionBudget shop/web, which allows no disruption now.",
       "pod": {"namespace": "shop", "name": "web-1"}, "disruption_budget": "web"}],
     "reasons_not_listed": 0, "utilization": {"resource": "cpu", "value": 0.2, "threshold": 0.5, "cpu": 0.2, "memory": 0.1},
     "marked_unneeded_at": null, "unknowns": []},
    {"name": "workers-2", "group": "workers", "ready": true, "verdict": "none_found",
     "summary": "No rule Ankra can check keeps this node.", "reasons": [], "reasons_not_listed": 0,
     "utilization": null, "marked_unneeded_at": null, "unknowns": []}
  ],
  "nodes_not_listed": 0,
  "limits": [{"code": "pod_placement_not_simulated", "message": "Whether the pods fit elsewhere is not simulated."}]
}`

type scaleDownMock struct {
	answer   string
	failure  error
	calls    int
	clusters []string
	groups   []string
	nodes    []string
}

func (m *scaleDownMock) GetAutoscalerScaleDown(ctx context.Context, clusterID string, groupName string, nodeName string) (*client.AutoscalerScaleDown, error) {
	m.calls++
	m.clusters = append(m.clusters, clusterID)
	m.groups = append(m.groups, groupName)
	m.nodes = append(m.nodes, nodeName)
	if m.failure != nil {
		return nil, m.failure
	}
	var explanation client.AutoscalerScaleDown
	if decodeError := json.Unmarshal([]byte(m.answer), &explanation); decodeError != nil {
		return nil, decodeError
	}
	explanation.RawDocument = client.NewRawDocument([]byte(m.answer))
	return &explanation, nil
}

func TestNodeGroupAutoscalingWhyPrintsEveryNodeAndWhatCannotBeKnown(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetCommandFlags(t, clusterNodeGroupAutoscalingWhyCmd)
	t.Cleanup(func() { resetCommandFlags(t, clusterNodeGroupAutoscalingWhyCmd) })
	mock := &scaleDownMock{answer: scaleDownAnswer}
	setMockClient(t, mock)

	output, runError := executeCommand("cluster", "node-group", "autoscaling", "why", testClusterID, "--group", "workers")
	if runError != nil {
		t.Fatalf("why: %v\n%s", runError, output)
	}
	if mock.calls != 1 || mock.clusters[0] != testClusterID || mock.groups[0] != "workers" || mock.nodes[0] != "" {
		t.Fatalf("request = %+v", mock)
	}
	for _, want := range []string{
		"Cluster '" + testClusterID + "': the Cluster Autoscaler runs (ankra/cluster-autoscaler, release 1.37.0, " +
			"judged with its own flags and release 1.36 rules)\n",
		"Ankra's copy of the cluster: current (30s old)\n",
		"workers-1 (workers): kept\n",
		"  - Pod shop/web-1 is covered by PodDisruptionBudget shop/web, which allows no disruption now.\n",
		"workers-2 (workers): none found\n",
		"What Ankra cannot tell:\n  - Whether the pods fit elsewhere is not simulated.\n",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("missing %q in:\n%s", want, output)
		}
	}
	if count := strings.Count(output, "which allows no disruption now."); count != 1 {
		t.Errorf("the reason is printed %d times in:\n%s", count, output)
	}
}

func TestNodeGroupAutoscalingWhyDoesNotCallAnUnreadClusterEmpty(t *testing.T) {
	unread := client.AutoscalerScaleDown{Groups: []client.ScaleDownGroup{{Name: "workers", MinCount: 1, MaxCount: 4}},
		Limits: []client.ScaleDownNote{{Code: "cluster_copy_not_synced", Message: "Ankra has no copy of this cluster yet."}}}
	unread.ClusterCopy.State = "not_synced"
	partly := unread
	partly.ClusterCopy.State = "stale"
	notServed := client.AutoscalerScaleDown{Limits: []client.ScaleDownNote{{Code: "autoscaled_groups_unknown", Message: "Not known."}}}
	notServed.ClusterCopy.State = "fresh"
	zero := 0
	empty := client.AutoscalerScaleDown{Groups: []client.ScaleDownGroup{{Name: "workers", NodeCount: &zero, RemovableCount: &zero}}}
	empty.ClusterCopy.State = "fresh"
	for _, testCase := range []struct {
		name    string
		answer  client.AutoscalerScaleDown
		isEmpty bool
	}{
		{"never read", unread, false},
		{"nodes never read", partly, false},
		{"groups not known", notServed, false},
		{"no node in the group", empty, true},
	} {
		var output strings.Builder
		printAutoscalerScaleDown(&output, "prod", &testCase.answer)
		if strings.Contains(output.String(), "No autoscaled node to explain.") != testCase.isEmpty {
			t.Errorf("%s:\n%s", testCase.name, output.String())
		}
		if testCase.name == "never read" && (!strings.Contains(output.String(), "Ankra's copy of the cluster: not read yet\n") ||
			strings.Contains(output.String(), " 0 ")) {
			t.Errorf("%s:\n%s", testCase.name, output.String())
		}
	}
}

func TestNodeGroupAutoscalingWhySaysEachThingOnce(t *testing.T) {
	reasons := []client.ScaleDownReason{{Message: "Pod a stays."}, {Message: "The group is at its minimum."}}
	for _, testCase := range []struct {
		name string
		node client.ScaleDownNode
		want string
	}{
		{"kept by two", client.ScaleDownNode{Name: "n", Group: "g", Verdict: "kept", Reasons: reasons,
			Summary: "Kept: Pod a stays. 1 more reason keeps it too."},
			"\nn (g): kept\n  - Pod a stays.\n  - The group is at its minimum.\n"},
		{"kept, with what the autoscaler did", client.ScaleDownNode{Name: "n", Group: "g", Verdict: "kept",
			Reasons: reasons, Summary: "Kept: Pod a stays. 1 more reason keeps it too. The autoscaler tainted it and has not removed it."},
			"\nn (g): kept\n  The autoscaler tainted it and has not removed it.\n  - Pod a stays.\n  - The group is at its minimum.\n"},
		{"unknown for a reason of its own", client.ScaleDownNode{Name: "n", Group: "g", Verdict: "unknown",
			Summary:  "Ankra cannot judge this node: Its pods are not known.",
			Unknowns: []client.ScaleDownNote{{Message: "Its pods are not known."}}},
			"\nn (g): unknown\n  ? Its pods are not known.\n"},
		{"unknown for the whole cluster", client.ScaleDownNode{Name: "n", Verdict: "unknown", Reasons: reasons[:1],
			Summary: "Ankra cannot judge this node: The copy is out of date."},
			"\nn: unknown\n  Ankra cannot judge this node: The copy is out of date.\n  - Pod a stays.\n"},
	} {
		var output strings.Builder
		printScaleDownNode(&output, testCase.node)
		if output.String() != testCase.want {
			t.Errorf("%s:\n%q\nwant\n%q", testCase.name, output.String(), testCase.want)
		}
	}
}

func TestNodeGroupAutoscalingWhyJSONIsThePlatformsWholeAnswer(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetCommandFlags(t, clusterNodeGroupAutoscalingWhyCmd)
	t.Cleanup(func() { resetCommandFlags(t, clusterNodeGroupAutoscalingWhyCmd) })
	mock := &scaleDownMock{answer: scaleDownAnswer}
	setMockClient(t, mock)

	output, runError := executeCommand("cluster", "node-group", "autoscaling", "why", testClusterID, "--node",
		"workers-1", "-o", "json")
	if runError != nil {
		t.Fatalf("why -o json: %v\n%s", runError, output)
	}
	if mock.nodes[0] != "workers-1" || mock.groups[0] != "" {
		t.Fatalf("request = %+v", mock)
	}
	var document map[string]any
	if decodeError := json.Unmarshal([]byte(output), &document); decodeError != nil {
		t.Fatalf("-o json is not JSON: %v\n%s", decodeError, output)
	}
	reason := document["nodes"].([]any)[0].(map[string]any)["reasons"].([]any)[0].(map[string]any)
	if reason["disruption_budget"] != "web" {
		t.Fatalf("a field the client struct does not name was dropped: %+v", reason)
	}
}

func TestNodeGroupAutoscalingWhyExitsNotFoundForAGroupNotAutoscaled(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetCommandFlags(t, clusterNodeGroupAutoscalingWhyCmd)
	mock := &scaleDownMock{failure: &client.UnexpectedResponseError{StatusCode: 404,
		Detail: "Node group not found among the cluster's autoscaled node groups"}}
	setMockClient(t, mock)

	_, runError := executeCommand("cluster", "node-group", "autoscaling", "why", testClusterID, "--group", "batch")
	if runError == nil || exitCodeFor(runError) != exitNotFound {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}

	resetCommandFlags(t, clusterNodeGroupAutoscalingWhyCmd)
	mock.failure = &client.UnexpectedResponseError{StatusCode: 404, Detail: routeAbsentDetail}
	_, runError = executeCommand("cluster", "node-group", "autoscaling", "why", testClusterID)
	if runError == nil || !strings.Contains(runError.Error(), "does not serve this route yet") {
		t.Fatalf("an older platform = %v", runError)
	}
}

func TestNodeGroupAutoscalingWhyRefusesBadArgumentsBeforeSending(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetCommandFlags(t, clusterNodeGroupAutoscalingWhyCmd)
	t.Cleanup(func() { resetCommandFlags(t, clusterNodeGroupAutoscalingWhyCmd) })
	mock := &scaleDownMock{answer: scaleDownAnswer}
	setMockClient(t, mock)

	for _, arguments := range [][]string{
		{"cluster", "node-group", "autoscaling", "why", testClusterID, "workers"},
		{"cluster", "node-group", "autoscaling", "why", testClusterID, "-o", "xml"},
	} {
		_, runError := executeCommand(arguments...)
		if runError == nil || exitCodeFor(runError) != exitUsage {
			t.Errorf("%v: error = %v (exit %d)", arguments, runError, exitCodeFor(runError))
		}
		resetCommandFlags(t, clusterNodeGroupAutoscalingWhyCmd)
	}
	if mock.calls != 0 {
		t.Fatalf("a refused invocation sent %d requests", mock.calls)
	}
}

func TestNodeGroupAutoscalingWhyDescribesEveryAutoscalerAndCopyState(t *testing.T) {
	for _, testCase := range []struct {
		state, source, want string
	}{
		{"not_running", "deployment", "has no ready replica, so it removes no node"},
		{"not_found", "upstream_defaults", "no Cluster Autoscaler runs on it"},
		{"unknown", "upstream_defaults", "whether the Cluster Autoscaler runs is not known"},
		{"running", "upstream_defaults", "judged with upstream's default flags and release 1.34.3 rules"},
	} {
		explanation := &client.AutoscalerScaleDown{}
		explanation.Autoscaler.State = testCase.state
		explanation.Autoscaler.SettingsSource = testCase.source
		explanation.Autoscaler.Version = "1.34.3"
		explanation.Autoscaler.RulesVersion = "1.34.3"
		if got := describeScaleDownAutoscaler(explanation); !strings.Contains(got, testCase.want) {
			t.Errorf("%s: %q", testCase.state, got)
		}
	}
	unread := &client.AutoscalerScaleDown{}
	unread.Autoscaler.State = "running"
	if got := describeScaleDownAutoscaler(unread); !strings.Contains(got, "release not known") ||
		!strings.Contains(got, "the rules every release shares") {
		t.Errorf("an unreadable release: %q", got)
	}
	hour := int64(7200)
	for _, testCase := range []struct {
		state string
		age   *int64
		want  string
	}{
		{"stale", &hour, "out of date (2h old)"},
		{"reconcile_pending", nil, "not yet checked against a full listing"},
		{"not_synced", nil, "not read yet"},
	} {
		explanation := &client.AutoscalerScaleDown{}
		explanation.ClusterCopy.State = testCase.state
		explanation.ClusterCopy.AgeSeconds = testCase.age
		if got := describeScaleDownCopy(explanation); !strings.Contains(got, testCase.want) {
			t.Errorf("%s: %q", testCase.state, got)
		}
	}
	if formatAgeSeconds(150) != "2m" || optionalCount(nil) != "-" {
		t.Fatal("formatting")
	}
}
