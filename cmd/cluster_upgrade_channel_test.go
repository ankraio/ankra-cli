package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

// updateChannelMock answers the channel write and the recommendation, and
// records the channel it was asked to set.
type updateChannelMock struct {
	clusterUpgradeMock
	recommendation  *client.UpgradeRecommendation
	setChannelCalls []string
}

func (m *updateChannelMock) SetUpdateChannel(kind, clusterID, channel string) (*client.UpdateChannelResult, error) {
	m.setChannelCalls = append(m.setChannelCalls, kind+"/"+clusterID+"/"+channel)
	return &client.UpdateChannelResult{ClusterID: clusterID, Channel: channel}, nil
}

func (m *updateChannelMock) GetUpgradeRecommendation(kind, clusterID string) (*client.UpgradeRecommendation, error) {
	return m.recommendation, nil
}

func newUpdateChannelMock(recommendation *client.UpgradeRecommendation) *updateChannelMock {
	return &updateChannelMock{
		clusterUpgradeMock: clusterUpgradeMock{
			cluster: client.ClusterListItem{ID: upgradePreflightClusterID, Name: "demo", Kind: "hetzner"}},
		recommendation: recommendation,
	}
}

func recommendationWithPreflight(preflight *client.UpgradePreflightReport) *client.UpgradeRecommendation {
	recommended := "v1.35.9+k3s1"
	return &client.UpgradeRecommendation{
		ClusterID: upgradePreflightClusterID, Channel: client.UpdateChannelStable, Distribution: "k3s",
		CurrentVersion: "v1.34.6+k3s1", IsCurrentMinorSupported: true, DefaultMinor: "v1.35",
		RecommendedVersion: &recommended, Reason: "v1.35.9+k3s1 is the newest version the stable channel recommends.",
		Versions: []client.UpgradeRecommendationVersion{
			{Version: "v1.36.1+k3s1", Minor: "v1.36", Reason: "Its minor is newer than the catalogue's default minor v1.35."},
			{Version: "v1.35.9+k3s1", Minor: "v1.35", IsEligible: true, Reason: "Eligible on the stable channel.", FleetSucceeded: 4},
		},
		Path: &client.UpgradePath{FromVersion: "v1.34.6+k3s1", TargetVersion: "v1.35.9+k3s1",
			Hops: []client.UpgradePathHop{{Index: 1, Version: "v1.35.9+k3s1", Preflight: preflight}}},
		FleetLookbackDays: 180,
	}
}

func resetUpdateChannelFlags(t *testing.T) {
	t.Cleanup(func() {
		_ = clusterUpgradeChannelCmd.Flags().Set("output", "")
		_ = clusterUpgradeRecommendCmd.Flags().Set("output", "")
	})
}

func TestClusterUpgradeChannelSetsTheChannelAndStartsNothing(t *testing.T) {
	mock := newUpdateChannelMock(nil)
	setMockClient(t, mock)
	resetUpdateChannelFlags(t)

	output, runError := executeCommand("cluster", "upgrade", "channel", upgradePreflightClusterID, "Fast")
	if runError != nil {
		t.Fatalf("setting a channel: %v", runError)
	}
	if len(mock.setChannelCalls) != 1 || mock.setChannelCalls[0] != "hetzner/"+upgradePreflightClusterID+"/fast" {
		t.Fatalf("the channel write: %v", mock.setChannelCalls)
	}
	if !strings.Contains(output, "is now fast. No upgrade was started.") {
		t.Fatalf("output:\n%s", output)
	}
}

func TestClusterUpgradeChannelRefusesAnUnknownChannelBeforeSendingAnything(t *testing.T) {
	mock := newUpdateChannelMock(nil)
	setMockClient(t, mock)
	resetUpdateChannelFlags(t)

	_, runError := executeCommand("cluster", "upgrade", "channel", upgradePreflightClusterID, "nightly")
	if exitCodeFor(runError) != exitUsage {
		t.Fatalf("an unknown channel exits %d, got %d (%v)", exitUsage, exitCodeFor(runError), runError)
	}
	if len(mock.setChannelCalls) != 0 {
		t.Fatalf("nothing may be sent: %v", mock.setChannelCalls)
	}
}

func TestClusterUpgradeRecommendPrintsTheVersionsAndThePath(t *testing.T) {
	setMockClient(t, newUpdateChannelMock(recommendationWithPreflight(readyPreflightReport())))
	resetUpdateChannelFlags(t)

	output, runError := executeCommand("cluster", "upgrade", "recommend", upgradePreflightClusterID)
	if runError != nil {
		t.Fatalf("a recommendation with a ready preflight exits 0: %v", runError)
	}
	output = stripANSICodes(output)
	for _, want := range []string{"Channel: stable", "Recommended: v1.35.9+k3s1", "v1.36.1+k3s1",
		"4/0", "Path: v1.34.6+k3s1 -> v1.35.9+k3s1", "READY", "ankra cluster upgrade <cluster> v1.35.9+k3s1"} {
		if !strings.Contains(output, want) {
			t.Fatalf("the recommendation must carry %q:\n%s", want, output)
		}
	}
}

func TestClusterUpgradeRecommendExitsBlockedWhenTheFirstHopBlocks(t *testing.T) {
	setMockClient(t, newUpdateChannelMock(recommendationWithPreflight(blockedPreflightReport(false))))
	resetUpdateChannelFlags(t)

	_, runError := executeCommand("cluster", "upgrade", "recommend", upgradePreflightClusterID)
	if exitCodeFor(runError) != exitBlocked {
		t.Fatalf("a blocked first hop exits %d, got %d (%v)", exitBlocked, exitCodeFor(runError), runError)
	}
}

func TestClusterUpgradeRecommendPrintsThePlatformAnswerAsJSON(t *testing.T) {
	setMockClient(t, newUpdateChannelMock(recommendationWithPreflight(readyPreflightReport())))
	resetUpdateChannelFlags(t)

	output, runError := executeCommand("cluster", "upgrade", "recommend", upgradePreflightClusterID, "-o", "json")
	if runError != nil {
		t.Fatalf("json output: %v", runError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("stdout must be JSON: %v\n%s", decodeError, output)
	}
	if decoded["recommended_version"] != "v1.35.9+k3s1" {
		t.Fatalf("recommended_version: %v", decoded["recommended_version"])
	}
}
