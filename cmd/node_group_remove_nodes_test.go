package cmd

// --remove-nodes names the nodes a node-group scale-down removes instead of
// the ones the platform picks (ankra-ujbj6s.21). These tests pin that the
// scale and the autoscaling write send the names given, send none when the
// flag is not given, and refuse a blank or repeated name before anything is
// sent.

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestNodeGroupScaleSendsTheNodesItIsToRemove(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		extra     []string
		wantNodes []string
	}{
		{"unset", nil, nil},
		{"named", []string{"--remove-nodes", "workers-3, workers-4"}, []string{"workers-3", "workers-4"}},
		{"repeated flag", []string{"--remove-nodes", "workers-3", "--remove-nodes", "workers-4"},
			[]string{"workers-3", "workers-4"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			mock := newForceDrainNodeGroupMock()
			arguments := append([]string{"cluster", "node-group", "scale", testClusterID, "workers", "1"}, testCase.extra...)
			var runError error
			captureStdout(t, func() {
				_, runError = runConfirmCommand(t, mock, "", []*cobra.Command{clusterNodeGroupScaleCmd}, arguments...)
			})
			if runError != nil {
				t.Fatalf("execute failed: %v", runError)
			}
			if len(mock.scaleDrains) != 1 {
				t.Fatalf("scale calls = %d, want 1", len(mock.scaleDrains))
			}
			if !slices.Equal(mock.scaleDrains[0].RemoveNodes, testCase.wantNodes) {
				t.Errorf("RemoveNodes = %q, want %q", mock.scaleDrains[0].RemoveNodes, testCase.wantNodes)
			}
		})
	}
}

func TestNodeGroupAutoscalingSetSendsTheNodesItIsToRemove(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &autoscalingMock{clusterKind: "hetzner"}
	var runError error
	captureStdout(t, func() {
		_, runError = runConfirmCommand(t, mock, "", []*cobra.Command{clusterNodeGroupAutoscalingSetCmd},
			"cluster", "node-group", "autoscaling", "set", testClusterID, "ci-large",
			"--enabled", "--min", "1", "--max", "2", "--remove-nodes", "ci-large-3,ci-large-4")
	})
	if runError != nil {
		t.Fatalf("execute failed: %v", runError)
	}
	if len(mock.setCalls) != 1 {
		t.Fatalf("autoscaling calls = %d, want 1", len(mock.setCalls))
	}
	sent := mock.setCalls[0]
	if !sent.Enabled || sent.MinCount != 1 || sent.MaxCount != 2 ||
		!slices.Equal(sent.RemoveNodes, []string{"ci-large-3", "ci-large-4"}) {
		t.Fatalf("request drifted: %+v", sent)
	}
}

func TestRemoveNodesRefusesABlankOrRepeatedNameBeforeSending(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		value     string
		wantError string
	}{
		{"blank among names", "workers-3,,workers-4", "blank node name"},
		{"only spaces", " ", "blank node name"},
		{"repeated", "workers-3,workers-3", "names node 'workers-3' twice"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			mock := newForceDrainNodeGroupMock()
			var runError error
			captureStdout(t, func() {
				_, runError = runConfirmCommand(t, mock, "", []*cobra.Command{clusterNodeGroupScaleCmd},
					"cluster", "node-group", "scale", testClusterID, "workers", "1", "--remove-nodes", testCase.value)
			})
			if runError == nil || !strings.Contains(runError.Error(), testCase.wantError) {
				t.Fatalf("error = %v, want one naming %q", runError, testCase.wantError)
			}
			if code := exitCodeFor(runError); code != exitUsage {
				t.Errorf("exit code = %d, want %d", code, exitUsage)
			}
			if len(mock.scaleDrains) != 0 {
				t.Errorf("a refused name sent %d scale call(s)", len(mock.scaleDrains))
			}
		})
	}
}

func TestRemoveNodesIsOnTheScaleDownWritesOnly(t *testing.T) {
	for _, command := range []*cobra.Command{clusterNodeGroupScaleCmd, clusterNodeGroupAutoscalingSetCmd} {
		if command.Flags().Lookup(removeNodesFlag) == nil {
			t.Errorf("%s has no --%s", command.CommandPath(), removeNodesFlag)
		}
	}
	for _, command := range []*cobra.Command{clusterNodeGroupUpgradeCmd, clusterNodeGroupDeleteCmd} {
		if command.Flags().Lookup(removeNodesFlag) != nil {
			t.Errorf("%s takes --%s, which only a scale-down reads", command.CommandPath(), removeNodesFlag)
		}
	}
}
