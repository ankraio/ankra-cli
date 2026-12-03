package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// A scale of an autoscaling node group outside its autoscaling bounds is
// refused before anything is sent, naming the bound and the command that
// moves it (ankra-ojcig.27.2): the platform used to hold the count to the
// bound and answer "nothing to change" with exit 0.

// scaleBoundsMock is a Hetzner cluster whose "workers" group reads the
// autoscaling settings it holds, and records every scale it is sent.
type scaleBoundsMock struct {
	cluster       client.ClusterListItem
	settings      *client.NodeGroupAutoscalingResult
	settingsError error
	scaledCounts  []int
}

func (m *scaleBoundsMock) GetClusterByID(clusterID string) (client.ClusterListItem, error) {
	if m.cluster.ID == clusterID {
		return m.cluster, nil
	}
	return client.ClusterListItem{}, errors.New("not found")
}

func (m *scaleBoundsMock) GetHetznerNodeGroupAutoscaling(clusterID, groupName string) (*client.NodeGroupAutoscalingResult, error) {
	return m.settings, m.settingsError
}

func (m *scaleBoundsMock) ScaleHetznerNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions client.DrainOptions, wait bool) (*client.ScaleNodeGroupResult, bool, error) {
	m.scaledCounts = append(m.scaledCounts, count)
	return &client.ScaleNodeGroupResult{GroupName: groupName, PreviousCount: 6, NewCount: count}, false, nil
}

func TestNodeGroupScaleOutsideAutoscalingBounds(t *testing.T) {
	enabled := &client.NodeGroupAutoscalingResult{GroupName: "workers", Enabled: true, MinCount: 4, MaxCount: 6}
	cases := []struct {
		name          string
		settings      *client.NodeGroupAutoscalingResult
		settingsError error
		count         string
		wantSent      bool
		wantWarning   bool
		wantParts     []string
	}{
		{name: "above the max is refused", settings: enabled, count: "10", wantParts: []string{
			"its autoscaling max is 6",
			"'ankra cluster node-group autoscaling set " + testClusterID + " workers --enabled --max 10'",
			"Nothing was changed",
		}},
		{name: "below the min is refused", settings: enabled, count: "2", wantParts: []string{
			"its autoscaling min is 4",
			"'ankra cluster node-group autoscaling set " + testClusterID + " workers --enabled --min 2'",
		}},
		{name: "inside the bounds is sent", settings: enabled, count: "5", wantSent: true},
		{name: "autoscaling off is sent", count: "10", wantSent: true,
			settings: &client.NodeGroupAutoscalingResult{GroupName: "workers", Enabled: false, MinCount: 4, MaxCount: 6}},
		{name: "an unreadable bounds read leaves it to the platform, with a warning", count: "10", wantSent: true,
			wantWarning: true, settingsError: errors.New("cluster is stopped")},
		{name: "no settings answered leaves it to the platform, with a warning", count: "10", wantSent: true,
			wantWarning: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := &scaleBoundsMock{cluster: client.ClusterListItem{ID: testClusterID, Name: "demo", Kind: "hetzner"},
				settings: testCase.settings, settingsError: testCase.settingsError}
			var runError error
			var output string
			captureStdout(t, func() {
				output, runError = runConfirmCommand(t, mock, "", []*cobra.Command{clusterNodeGroupScaleCmd},
					"cluster", "node-group", "scale", testClusterID, "workers", testCase.count)
			})
			const warning = "Warning: could not read the autoscaling bounds of node group 'workers'"
			if hasWarning := strings.Contains(output, warning); hasWarning != testCase.wantWarning {
				t.Errorf("warning printed = %v, want %v; output %q", hasWarning, testCase.wantWarning, output)
			}
			if testCase.wantSent {
				if runError != nil || len(mock.scaledCounts) != 1 {
					t.Fatalf("expected the scale to be sent: error=%v sent=%v", runError, mock.scaledCounts)
				}
				return
			}
			if runError == nil {
				t.Fatal("expected a refusal, got none")
			}
			if len(mock.scaledCounts) != 0 {
				t.Fatalf("a refused scale was sent: %v", mock.scaledCounts)
			}
			if code := exitCodeFor(runError); code != exitBlocked {
				t.Errorf("exit code = %d, want %d", code, exitBlocked)
			}
			for _, part := range testCase.wantParts {
				if !strings.Contains(runError.Error(), part) {
					t.Errorf("refusal %q does not contain %q", runError.Error(), part)
				}
			}
		})
	}
}
