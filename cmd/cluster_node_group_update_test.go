package cmd

// `ankra cluster node-group update` changes the CPU pool and root disk an
// Ankra Cloud node group's new servers are built with (ankra-ujbj6s.20).
// These tests pin that only the settings given are sent, that an empty
// value clears one, and that a bad value, nothing given or a cluster of
// another kind exits 2 before anything is sent.

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

type nodeGroupUpdateMock struct {
	cluster  client.ClusterListItem
	requests []client.NodeGroupNewNodeSettingsRequest
	kinds    []string
	answer   *client.NodeGroupNewNodeSettingsResult
}

func newNodeGroupUpdateMock(kind string) *nodeGroupUpdateMock {
	return &nodeGroupUpdateMock{
		cluster: client.ClusterListItem{ID: testClusterID, Name: "ankra-ci", Kind: kind},
		answer: &client.NodeGroupNewNodeSettingsResult{GroupName: "workspaces", CPUPool: "amd-f25-2222222222",
			DiskGibibytes: 200, DiskTier: "local-nvme", ExistingWorkers: 3,
			Message: "New nodes of node group 'workspaces' get CPU pool amd-f25-2222222222. Existing nodes were not changed."},
	}
}

func (m *nodeGroupUpdateMock) GetClusterByID(clusterID string) (client.ClusterListItem, error) {
	if m.cluster.ID == clusterID {
		return m.cluster, nil
	}
	return client.ClusterListItem{}, errors.New("not found")
}

func (m *nodeGroupUpdateMock) UpdateNodeGroupNewNodeSettings(ctx context.Context, kind, clusterID, groupName string,
	request client.NodeGroupNewNodeSettingsRequest) (*client.NodeGroupNewNodeSettingsResult, error) {
	m.kinds = append(m.kinds, kind)
	m.requests = append(m.requests, request)
	return m.answer, nil
}

func runNodeGroupUpdate(t *testing.T, mock *nodeGroupUpdateMock, flags ...string) (string, error) {
	t.Helper()
	arguments := append([]string{"cluster", "node-group", "update", testClusterID, "workspaces"}, flags...)
	var commandOutput string
	var runError error
	stdout := captureStdout(t, func() {
		commandOutput, runError = runConfirmCommand(t, mock, "", []*cobra.Command{clusterNodeGroupUpdateCmd}, arguments...)
	})
	return stdout + commandOutput, runError
}

func TestNodeGroupUpdateSendsOnlyTheSettingsGiven(t *testing.T) {
	text := func(value string) *string { return &value }
	number := func(value int) *int { return &value }
	for _, testCase := range []struct {
		name  string
		flags []string
		want  client.NodeGroupNewNodeSettingsRequest
	}{
		{"pool", []string{"--cpu-pool", " amd-f25-2222222222 "},
			client.NodeGroupNewNodeSettingsRequest{CPUPool: text("amd-f25-2222222222")}},
		{"disk", []string{"--disk-gib", "200", "--disk-tier", "Local-NVMe"},
			client.NodeGroupNewNodeSettingsRequest{DiskGibibytes: number(200), DiskTier: text("local-nvme")}},
		{"cleared", []string{"--cpu-pool", "", "--disk-gib", "0", "--disk-tier", ""},
			client.NodeGroupNewNodeSettingsRequest{CPUPool: text(""), DiskGibibytes: number(0), DiskTier: text("")}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			mock := newNodeGroupUpdateMock("ankracloud")
			stdout, runError := runNodeGroupUpdate(t, mock, testCase.flags...)
			if runError != nil {
				t.Fatalf("execute failed: %v", runError)
			}
			if len(mock.requests) != 1 || mock.kinds[0] != "ankracloud" {
				t.Fatalf("calls = %d kinds = %q, want one Ankra Cloud call", len(mock.requests), mock.kinds)
			}
			if got := mock.requests[0]; !sameNewNodeSettings(got, testCase.want) {
				t.Errorf("request = %s, want %s", describeNewNodeSettings(got), describeNewNodeSettings(testCase.want))
			}
			for _, want := range []string{"New servers of node group 'workspaces'", "CPU pool:  amd-f25-2222222222",
				"Root disk: 200 GiB", "Disk tier: local-nvme", "Existing nodes were not changed"} {
				if !strings.Contains(stdout, want) {
					t.Errorf("output lacks %q:\n%s", want, stdout)
				}
			}
		})
	}
}

func TestNodeGroupUpdateRefusesBeforeSending(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		kind      string
		flags     []string
		wantError string
	}{
		{"nothing given", "ankracloud", nil, "nothing to change"},
		{"disk too large", "ankracloud", []string{"--disk-gib", "5000"}, "invalid --disk-gib 5000"},
		{"negative disk", "ankracloud", []string{"--disk-gib", "-1"}, "invalid --disk-gib -1"},
		{"unknown tier", "ankracloud", []string{"--disk-tier", "gold"}, "invalid --disk-tier \"gold\""},
		{"another kind", "hetzner", []string{"--cpu-pool", "amd-f25-2222222222"}, "only on Ankra Cloud clusters"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			mock := newNodeGroupUpdateMock(testCase.kind)
			_, runError := runNodeGroupUpdate(t, mock, testCase.flags...)
			if runError == nil || !strings.Contains(runError.Error(), testCase.wantError) {
				t.Fatalf("error = %v, want one naming %q", runError, testCase.wantError)
			}
			if code := exitCodeFor(runError); code != exitUsage {
				t.Errorf("exit code = %d, want %d", code, exitUsage)
			}
			if len(mock.requests) != 0 {
				t.Errorf("a refused update sent %d request(s)", len(mock.requests))
			}
		})
	}
}

func TestNodeGroupUpdateStructuredOutputIsThePlatformsAnswer(t *testing.T) {
	mock := newNodeGroupUpdateMock("ankracloud")
	stdout, runError := runNodeGroupUpdate(t, mock, "--cpu-pool", "amd-f25-2222222222", "-o", "json")
	if runError != nil {
		t.Fatalf("execute failed: %v", runError)
	}
	for _, want := range []string{`"group_name": "workspaces"`, `"cpu_pool": "amd-f25-2222222222"`,
		`"existing_workers": 3`} {
		if !strings.Contains(stdout, want) {
			t.Errorf("json lacks %s:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "New servers of node group") {
		t.Errorf("json output carries the human summary:\n%s", stdout)
	}
}

// sameNewNodeSettings compares two requests by the values their pointers
// hold, nil included.
func sameNewNodeSettings(left, right client.NodeGroupNewNodeSettingsRequest) bool {
	return describeNewNodeSettings(left) == describeNewNodeSettings(right)
}

// describeNewNodeSettings renders a request with nil members spelled out.
func describeNewNodeSettings(request client.NodeGroupNewNodeSettingsRequest) string {
	text := func(value *string) string {
		if value == nil {
			return "<nil>"
		}
		return "\"" + *value + "\""
	}
	number := "<nil>"
	if request.DiskGibibytes != nil {
		number = strconv.Itoa(*request.DiskGibibytes)
	}
	return "cpu_pool=" + text(request.CPUPool) + " disk_gibibytes=" + number + " disk_tier=" + text(request.DiskTier)
}
