package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

type agentCINodesMock struct {
	list          *client.AgentCINodeList
	result        *client.AgentCINodeUndegradeResult
	failure       error
	listCalls     int
	undegradeCall int
	lastClusterID string
	lastNode      string
	lastHoldOff   *int
}

func (mock *agentCINodesMock) ListAgentCINodes(_ context.Context, clusterID string) (*client.AgentCINodeList, error) {
	mock.listCalls++
	mock.lastClusterID = clusterID
	return mock.list, mock.failure
}

func (mock *agentCINodesMock) UndegradeAgentCINode(_ context.Context, clusterID string, nodeName string,
	holdOffMinutes *int) (*client.AgentCINodeUndegradeResult, error) {
	mock.undegradeCall++
	mock.lastClusterID, mock.lastNode, mock.lastHoldOff = clusterID, nodeName, holdOffMinutes
	return mock.result, mock.failure
}

func agentCINodeCommands(t *testing.T) []*cobra.Command {
	t.Helper()
	for _, candidate := range clusterAgentCmd.Commands() {
		if candidate.Name() != "ci" {
			continue
		}
		commands := []*cobra.Command{candidate}
		for _, child := range candidate.Commands() {
			commands = append(commands, child)
			commands = append(commands, child.Commands()...)
		}
		return commands
	}
	t.Fatalf("the 'cluster agent ci' command is not registered")
	return nil
}

func runAgentCINodesCommand(t *testing.T, mock any, arguments ...string) (string, error) {
	t.Helper()
	writeSelectedClusterJSON(t)
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, agentCINodeCommands(t)...) })
	return executeCommand(append([]string{"cluster", "agent", "ci"}, arguments...)...)
}

func ciNodeTestString(value string) *string { return &value }

func newAgentCINodeList() *client.AgentCINodeList {
	return &client.AgentCINodeList{Nodes: []client.AgentCINode{
		{Name: "ci-large-16c-0", IsDegraded: true, Reason: ciNodeTestString("cpu-steal"), MarkedBy: ciNodeTestString("loop"),
			MarkedAt: ciNodeTestString("2026-12-07T09:00:00Z"), Evidence: ciNodeTestString("CPU steal 43% of the node's CPU")},
		{Name: "ci-large-16c-1", IsDegraded: true, Reason: ciNodeTestString("maintenance"), MarkedBy: ciNodeTestString("operator")},
		{Name: "ci-large-16c-2", HoldOffUntil: ciNodeTestString("2026-12-07T14:00:00Z")},
	}}
}

func TestClusterAgentCINodesListsTheMarks(t *testing.T) {
	mock := &agentCINodesMock{list: newAgentCINodeList()}
	output, runError := runAgentCINodesCommand(t, mock, "nodes")
	if runError != nil {
		t.Fatalf("expected success, got %v", runError)
	}
	if mock.listCalls != 1 || mock.lastClusterID != testClusterID {
		t.Fatalf("read %d times for %q, want one read of the selected cluster", mock.listCalls, mock.lastClusterID)
	}
	for _, want := range []string{
		"CI nodes of cluster 'test-cluster':",
		"ci-large-16c-0  degraded  cpu-steal",
		"platform",
		"ci-large-16c-1  degraded  maintenance  operator",
		"ci-large-16c-2  ok",
		"2026-12-07T14:00:00Z",
		"ci-large-16c-0: CPU steal 43% of the node's CPU",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q:\n%s", want, output)
		}
	}
}

func TestClusterAgentCINodesSaysWhenThereIsNoPool(t *testing.T) {
	output, runError := runAgentCINodesCommand(t, &agentCINodesMock{list: &client.AgentCINodeList{}}, "nodes")
	if runError != nil || !strings.Contains(output, "Cluster 'test-cluster' has no CI pool nodes.") {
		t.Fatalf("output = %q, error = %v", output, runError)
	}
}

func TestClusterAgentCINodesStructuredOutputStaysParseable(t *testing.T) {
	mock := &agentCINodesMock{list: newAgentCINodeList(), result: &client.AgentCINodeUndegradeResult{
		Node: "ci-large-16c-0", PreviousReason: "cpu-steal", PreviousMarkedBy: "loop", HoldOffMinutes: 120,
		HoldOffUntil: ciNodeTestString("2026-12-07T14:00:00Z")}}
	output, runError := runAgentCINodesCommand(t, mock, "nodes", "-o", "json")
	var list client.AgentCINodeList
	if runError != nil || json.Unmarshal([]byte(output), &list) != nil || len(list.Nodes) != 3 {
		t.Fatalf("nodes -o json = %q, %v", output, runError)
	}
	output, runError = runAgentCINodesCommand(t, mock, "node", "undegrade", "ci-large-16c-0", "-o", "json")
	var result client.AgentCINodeUndegradeResult
	if runError != nil || json.Unmarshal([]byte(output), &result) != nil || result.Node != "ci-large-16c-0" ||
		result.HoldOffMinutes != 120 {
		t.Fatalf("undegrade -o json = %q, %v", output, runError)
	}
}

func TestClusterAgentCINodeUndegradeTakesThePlatformDefaultWithoutAFlag(t *testing.T) {
	mock := &agentCINodesMock{result: &client.AgentCINodeUndegradeResult{
		Node: "ci-large-16c-0", PreviousReason: "cpu-steal", PreviousMarkedBy: "loop", HoldOffMinutes: 120,
		HoldOffUntil: ciNodeTestString("2026-12-07T14:00:00Z")}}
	output, runError := runAgentCINodesCommand(t, mock, "node", "undegrade", "ci-large-16c-0")
	if runError != nil {
		t.Fatalf("expected success, got %v", runError)
	}
	if mock.undegradeCall != 1 || mock.lastNode != "ci-large-16c-0" || mock.lastClusterID != testClusterID ||
		mock.lastHoldOff != nil {
		t.Fatalf("sent %+v, want the node on the selected cluster with no hold-off named", mock)
	}
	for _, want := range []string{
		"Lifted the 'cpu-steal' mark (set by the platform) from node 'ci-large-16c-0' of cluster 'test-cluster'",
		"will not mark it again until 2026-12-07T14:00:00Z",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q:\n%s", want, output)
		}
	}
}

func TestClusterAgentCINodeUndegradeSendsTheHoldOffInMinutes(t *testing.T) {
	for flag, want := range map[string]int{"6h": 360, "90m": 90, "0": 0, "24h": 1440} {
		mock := &agentCINodesMock{result: &client.AgentCINodeUndegradeResult{Node: "n", PreviousReason: "cpu-steal",
			PreviousMarkedBy: "operator"}}
		output, runError := runAgentCINodesCommand(t, mock, "node", "undegrade", "n", "--hold-off", flag)
		if runError != nil || mock.lastHoldOff == nil || *mock.lastHoldOff != want {
			t.Fatalf("--hold-off %s: sent %v, error %v, want %d minutes", flag, mock.lastHoldOff, runError, want)
		}
		if want == 0 && !strings.Contains(output, "No hold-off was left") {
			t.Errorf("--hold-off 0 output = %q", output)
		}
	}
}

func TestClusterAgentCINodeUndegradeRefusesBeforeSending(t *testing.T) {
	for name, arguments := range map[string][]string{
		"over a day":     {"node", "undegrade", "n", "--hold-off", "25h"},
		"negative":       {"node", "undegrade", "n", "--hold-off", "-1h"},
		"not whole":      {"node", "undegrade", "n", "--hold-off", "90s"},
		"not a duration": {"node", "undegrade", "n", "--hold-off", "soon"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &agentCINodesMock{}
			_, runError := runAgentCINodesCommand(t, mock, arguments...)
			if runError == nil || exitCodeFor(runError) != exitUsage || mock.undegradeCall != 0 {
				t.Fatalf("error = %v (exit %d), calls = %d, want a usage error and nothing sent", runError,
					exitCodeFor(runError), mock.undegradeCall)
			}
		})
	}
}

func TestClusterAgentCINodeUndegradeGivesTheRefusalsTheirExitCodes(t *testing.T) {
	for name, scenario := range map[string]struct {
		status   int
		wantExit int
	}{
		"not marked or changed": {http.StatusConflict, exitBlocked},
		"outside the pool":      {http.StatusBadRequest, exitUsage},
		"unknown node":          {http.StatusNotFound, exitNotFound},
		"not an administrator":  {http.StatusForbidden, exitForbidden},
		"signed out":            {http.StatusUnauthorized, exitAuth},
		"agent away":            {http.StatusServiceUnavailable, exitError},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &agentCINodesMock{failure: &client.UnexpectedResponseError{StatusCode: scenario.status,
				Detail: "the platform's sentence"}}
			_, runError := runAgentCINodesCommand(t, mock, "node", "undegrade", "n")
			if runError == nil || exitCodeFor(runError) != scenario.wantExit {
				t.Fatalf("error = %v, exit = %d, want %d", runError, exitCodeFor(runError), scenario.wantExit)
			}
		})
	}
}
