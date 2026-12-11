package cmd

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"ankra/internal/client"
)

// nodeGroupAddAutoscalingMock answers the cluster as kind and records the add
// bodies it is sent, for every kind with node groups.
type nodeGroupAddAutoscalingMock struct {
	kind   string
	bodies []map[string]any
}

func (mock *nodeGroupAddAutoscalingMock) GetClusterByID(clusterID string) (client.ClusterListItem, error) {
	return client.ClusterListItem{ID: clusterID, Kind: mock.kind}, nil
}

func (mock *nodeGroupAddAutoscalingMock) add(request client.AddNodeGroupRequest) (*client.AddNodeGroupResult, bool, error) {
	encoded, _ := json.Marshal(request)
	body := map[string]any{}
	_ = json.Unmarshal(encoded, &body)
	mock.bodies = append(mock.bodies, body)
	return &client.AddNodeGroupResult{GroupName: request.Name, Count: request.Count}, false, nil
}

func (mock *nodeGroupAddAutoscalingMock) AddHetznerNodeGroup(_ context.Context, _ string, request client.AddNodeGroupRequest, _ bool) (*client.AddNodeGroupResult, bool, error) {
	return mock.add(request)
}

func (mock *nodeGroupAddAutoscalingMock) AddAwsNodeGroup(_ context.Context, _ string, request client.AddNodeGroupRequest, _ bool) (*client.AddNodeGroupResult, bool, error) {
	return mock.add(request)
}

func (mock *nodeGroupAddAutoscalingMock) AddProxmoxNodeGroup(_ context.Context, _ string, request client.AddNodeGroupRequest, _ bool) (*client.AddNodeGroupResult, bool, error) {
	return mock.add(request)
}

func (mock *nodeGroupAddAutoscalingMock) AddMorpheusNodeGroup(_ context.Context, _ string, request client.AddNodeGroupRequest, _ bool) (*client.AddNodeGroupResult, bool, error) {
	return mock.add(request)
}

func runNodeGroupAdd(t *testing.T, mock *nodeGroupAddAutoscalingMock, arguments ...string) (string, error) {
	t.Helper()
	writeSelectedClusterJSON(t)
	setMockClient(t, mock)
	resetTreeFlags(t, clusterNodeGroupAddCmd)
	t.Cleanup(func() { resetTreeFlags(t, clusterNodeGroupAddCmd) })
	var runError error
	output := captureStdout(t, func() {
		_, runError = executeCommand(append([]string{"cluster", "node-group", "add", testClusterID,
			"--name", "batch", "--instance-type", "type-a", "--wait"}, arguments...)...)
	})
	return output, runError
}

// --autoscaling puts the bounds in the add request itself, so the group never
// runs unbounded between the add and a second call.
func TestClusterNodeGroupAddSendsAutoscaling(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		arguments []string
		count     float64
		want      map[string]any
	}{
		{"given bounds", []string{"--autoscaling", "--min", "2", "--max", "6", "--count", "3"}, 3,
			map[string]any{"enabled": true, "min_count": float64(2), "max_count": float64(6)}},
		{"the default bounds", []string{"--autoscaling"}, 1,
			map[string]any{"enabled": true, "min_count": float64(1), "max_count": float64(5)}},
		{"a count that starts at min", []string{"--autoscaling", "--min", "3", "--max", "8"}, 3,
			map[string]any{"enabled": true, "min_count": float64(3), "max_count": float64(8)}},
		{"a scale-to-zero floor", []string{"--autoscaling", "--min", "0", "--max", "4"}, 1,
			map[string]any{"enabled": true, "min_count": float64(0), "max_count": float64(4)}},
	} {
		t.Run(testCase.name, func(subtest *testing.T) {
			mock := &nodeGroupAddAutoscalingMock{kind: "aws"}
			// The AWS type check is not what this test is about.
			output, runError := runNodeGroupAdd(subtest, mock, append(testCase.arguments, "--"+skipTypeCheckFlag)...)
			if runError != nil {
				subtest.Fatalf("add: %v", runError)
			}
			if len(mock.bodies) != 1 {
				subtest.Fatalf("sent %d adds, want 1", len(mock.bodies))
			}
			body := mock.bodies[0]
			if body["count"] != testCase.count || !reflect.DeepEqual(body["autoscaling"], testCase.want) {
				subtest.Errorf("body = %v, want count %v and autoscaling %v", body, testCase.count, testCase.want)
			}
			if !strings.Contains(output, "Autoscaling is on for the group") {
				subtest.Errorf("output does not say autoscaling is on:\n%s", output)
			}
		})
	}

	plain := &nodeGroupAddAutoscalingMock{kind: "hetzner"}
	if _, runError := runNodeGroupAdd(t, plain, "--count", "2"); runError != nil {
		t.Fatalf("add: %v", runError)
	}
	if autoscaling, present := plain.bodies[0]["autoscaling"]; present {
		t.Errorf("autoscaling = %v, want it left out without --autoscaling", autoscaling)
	}
}

// Bounds the platform would refuse, and autoscaling on a Proxmox VE or HPE
// Morpheus cluster, are refused with exit 2 before the group is added.
func TestClusterNodeGroupAddRefusesBadAutoscaling(t *testing.T) {
	for name, testCase := range map[string]struct {
		kind      string
		arguments []string
		want      string
	}{
		"--min without --autoscaling": {"aws", []string{"--min", "1"}, "pass --autoscaling with them"},
		"--max without --autoscaling": {"aws", []string{"--max", "3"}, "pass --autoscaling with them"},
		"a negative --min":            {"aws", []string{"--autoscaling", "--min", "-1"}, "--min cannot be negative"},
		"--max below --min":           {"aws", []string{"--autoscaling", "--min", "4", "--max", "3"}, "--max 3 is below --min 4"},
		"--max above 100":             {"aws", []string{"--autoscaling", "--max", "101"}, "above 100"},
		"a count above --max":         {"aws", []string{"--autoscaling", "--count", "7"}, "--count 7 is outside the autoscaling bounds --min 1 and --max 5"},
		"a count below --min":         {"aws", []string{"--autoscaling", "--min", "3", "--max", "6", "--count", "2"}, "--count 2 is outside"},
		"autoscaling on Proxmox VE":   {"proxmox", []string{"--autoscaling"}, "runs on Proxmox VE, whose node groups cannot autoscale"},
		"autoscaling on HPE Morpheus": {"morpheus", []string{"--autoscaling", "--min", "1", "--max", "3"}, "runs on HPE Morpheus, whose node groups cannot autoscale"},
	} {
		t.Run(name, func(subtest *testing.T) {
			mock := &nodeGroupAddAutoscalingMock{kind: testCase.kind}
			_, runError := runNodeGroupAdd(subtest, mock, testCase.arguments...)
			if runError == nil || !strings.Contains(runError.Error(), testCase.want) {
				subtest.Fatalf("error = %v, want it to say %q", runError, testCase.want)
			}
			if code := exitCodeFor(runError); code != exitUsage {
				subtest.Errorf("exit code = %d, want %d", code, exitUsage)
			}
			if len(mock.bodies) != 0 {
				subtest.Errorf("a refused add was sent: %v", mock.bodies)
			}
		})
	}

	// Without --autoscaling, a Proxmox VE or HPE Morpheus group is added as before.
	for _, kind := range []string{"proxmox", "morpheus"} {
		mock := &nodeGroupAddAutoscalingMock{kind: kind}
		// HPE Morpheus sizes by plan ID; the plan check is not what this test is about.
		if _, runError := runNodeGroupAdd(t, mock, "--count", "2", "--instance-type", "42", "--"+skipTypeCheckFlag); runError != nil || len(mock.bodies) != 1 {
			t.Errorf("%s add without --autoscaling: %v, %d adds", kind, runError, len(mock.bodies))
		}
	}
}

// The add help says what --autoscaling does and where it is refused.
func TestClusterNodeGroupAddAutoscalingHelp(t *testing.T) {
	for name, want := range map[string]string{
		"autoscaling": "never runs without its bounds (not on Proxmox VE or HPE Morpheus clusters)",
		"min":         "with --autoscaling",
		"max":         "at most 100",
	} {
		flag := clusterNodeGroupAddCmd.Flags().Lookup(name)
		if flag == nil || !strings.Contains(flag.Usage, want) {
			t.Errorf("--%s help = %v, want it to say %q", name, flag, want)
		}
	}
	if !strings.Contains(clusterNodeGroupAddCmd.Long, "--autoscaling --min 1 --max 6") {
		t.Errorf("node-group add help has no autoscaling example:\n%s", clusterNodeGroupAddCmd.Long)
	}
}
