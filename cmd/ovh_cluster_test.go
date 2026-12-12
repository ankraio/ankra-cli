package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type ovhStopMock struct {
	gotClusterID string
}

func (m *ovhStopMock) StopOvhCluster(clusterID string, options client.StopClusterOptions) (*client.StopOvhClusterResponse, error) {
	m.gotClusterID = clusterID
	return &client.StopOvhClusterResponse{Success: true, ClusterID: clusterID}, nil
}

func TestOvhStopCommand(t *testing.T) {
	mock := &ovhStopMock{}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "ovh", "stop", testClusterID)
	})

	if mock.gotClusterID != testClusterID {
		t.Errorf("cluster id = %q, want %q", mock.gotClusterID, testClusterID)
	}
	if !strings.Contains(output, "stop initiated") {
		t.Errorf("expected 'stop initiated', got: %s", output)
	}
	if !strings.Contains(output, testClusterID) {
		t.Errorf("expected cluster id in output, got: %s", output)
	}
}

type ovhStartMock struct {
	gotClusterID string
	gotScope     string
}

func (m *ovhStartMock) StartOvhCluster(clusterID string, options client.StartClusterOptions) (*client.StartOvhClusterResult, error) {
	m.gotClusterID = clusterID
	m.gotScope = options.Scope
	return &client.StartOvhClusterResult{MarkedToStartAt: "2026-01-01T00:00:00Z", Scope: options.Scope, CreatedOperations: 1}, nil
}

func TestOvhStartCommandWithScope(t *testing.T) {
	mock := &ovhStartMock{}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "ovh", "start", testClusterID, "--scope", "control_plane")
	})

	if mock.gotScope != "control_plane" {
		t.Errorf("scope = %q, want control_plane", mock.gotScope)
	}
	if !strings.Contains(output, "start initiated") {
		t.Errorf("expected 'start initiated', got: %s", output)
	}
	if !strings.Contains(output, "control_plane") {
		t.Errorf("expected scope in output, got: %s", output)
	}
}

type ovhAccessInfoMock struct {
}

func (m *ovhAccessInfoMock) GetOvhAccessInfo(clusterID string) (*client.ClusterAccessInfo, error) {
	bastion := "203.0.113.10"
	controlPlane := "10.0.1.10"
	name := "ovh-test"
	return &client.ClusterAccessInfo{
		BastionIP:       &bastion,
		ControlPlaneIP:  &controlPlane,
		ControlPlaneIPs: []string{"10.0.1.10"},
		ClusterName:     &name,
	}, nil
}

func TestOvhAccessInfoCommand(t *testing.T) {
	setMockClient(t, &ovhAccessInfoMock{})

	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "ovh", "access-info", testClusterID)
	})

	if !strings.Contains(output, "203.0.113.10") {
		t.Errorf("expected gateway IP in output, got: %s", output)
	}
	if !strings.Contains(output, "ssh -J ubuntu@203.0.113.10 ubuntu@10.0.1.10") {
		t.Errorf("expected SSH jump command in output, got: %s", output)
	}
	if !strings.Contains(output, "ssh -L 6443:10.0.1.10:6443") {
		t.Errorf("expected port-forward command in output, got: %s", output)
	}
}

type ovhSSHKeysMock struct {
	gotSetIDs []string
}

func (m *ovhSSHKeysMock) GetOvhClusterSSHKeys(clusterID string) (*client.ClusterSSHKeysResult, error) {
	return &client.ClusterSSHKeysResult{
		SSHKeyCredentialIDs: []string{"ssh-1"},
		AvailableSSHKeys:    []client.ClusterSSHKeyEntry{{CredentialID: "ssh-1", Name: "primary"}},
	}, nil
}

func (m *ovhSSHKeysMock) UpdateOvhClusterSSHKeys(clusterID string, sshKeyCredentialIDs []string) (*client.UpdateClusterSSHKeysResult, error) {
	m.gotSetIDs = sshKeyCredentialIDs
	return &client.UpdateClusterSSHKeysResult{SSHKeyCredentialIDs: sshKeyCredentialIDs}, nil
}

func TestOvhSSHKeysGetCommand(t *testing.T) {
	setMockClient(t, &ovhSSHKeysMock{})

	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "ovh", "ssh-keys", "get", testClusterID)
	})

	if !strings.Contains(output, "ssh-1") {
		t.Errorf("expected ssh-1 in output, got: %s", output)
	}
	if !strings.Contains(output, "primary") {
		t.Errorf("expected available key name in output, got: %s", output)
	}
}

func TestOvhSSHKeysSetCommand(t *testing.T) {
	mock := &ovhSSHKeysMock{}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "ovh", "ssh-keys", "set", testClusterID, "--ssh-key-credential-ids", "ssh-1,ssh-2")
	})

	if len(mock.gotSetIDs) != 2 || mock.gotSetIDs[0] != "ssh-1" || mock.gotSetIDs[1] != "ssh-2" {
		t.Errorf("set ids = %v, want [ssh-1 ssh-2]", mock.gotSetIDs)
	}
	if !strings.Contains(output, "SSH keys updated") {
		t.Errorf("expected confirmation in output, got: %s", output)
	}
}

type ovhNodeGroupAddMock struct {
	gotRequest client.AddNodeGroupRequest
}

func (m *ovhNodeGroupAddMock) AddOvhNodeGroup(ctx context.Context, clusterID string, req client.AddNodeGroupRequest, wait bool) (*client.AddNodeGroupResult, bool, error) {
	m.gotRequest = req
	return &client.AddNodeGroupResult{GroupName: req.Name, Count: req.Count}, false, nil
}

func TestOvhNodeGroupAddWithLabelsAndTaints(t *testing.T) {
	mock := &ovhNodeGroupAddMock{}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		_, _ = executeCommand(
			"cluster", "ovh", "node-group", "add", testClusterID,
			"--name", "gpu", "--instance-type", "b2-30", "--count", "2",
			"--labels", "tier=gold,team=ml",
			"--taints", "dedicated=gpu:NoSchedule",
			"--wait",
		)
	})

	if mock.gotRequest.Name != "gpu" {
		t.Errorf("name = %q, want gpu", mock.gotRequest.Name)
	}
	if mock.gotRequest.Labels["tier"] != "gold" || mock.gotRequest.Labels["team"] != "ml" {
		t.Errorf("labels = %v, want tier=gold team=ml", mock.gotRequest.Labels)
	}
	if len(mock.gotRequest.Taints) != 1 {
		t.Fatalf("taints len = %d, want 1", len(mock.gotRequest.Taints))
	}
	taint := mock.gotRequest.Taints[0]
	if taint.Key != "dedicated" || taint.Value != "gpu" || taint.Effect != "NoSchedule" {
		t.Errorf("taint = %+v, want dedicated=gpu:NoSchedule", taint)
	}
	if !strings.Contains(output, "gpu") {
		t.Errorf("expected group name in output, got: %s", output)
	}
}

// setStdin points the root command's input at the given text for one test and
// restores it afterwards so confirmation prompts read a deterministic answer.
func setStdin(t *testing.T, input string) {
	t.Helper()
	rootCmd.SetIn(strings.NewReader(input))
	t.Cleanup(func() { rootCmd.SetIn(nil) })
}

// resetOvhNodeGroupFlags clears flag state (notably Changed) that cobra retains
// between Execute calls on the same command instance, so each test observes a
// fresh invocation.
// resetOvhCommandFlags clears flag state that cobra keeps on the command
// between invocations; without it a slice flag set by one test is still set
// for the next one.
func resetOvhCommandFlags(t *testing.T, commands ...*cobra.Command) {
	t.Helper()
	for _, command := range commands {
		command.Flags().VisitAll(func(flag *pflag.Flag) {
			_ = flag.Value.Set(flag.DefValue)
			if sliceValue, isSlice := flag.Value.(pflag.SliceValue); isSlice {
				_ = sliceValue.Replace(nil)
			}
			flag.Changed = false
		})
	}
}

func resetOvhNodeGroupFlags(t *testing.T) {
	t.Helper()
	for _, command := range []*cobra.Command{
		ovhDeprovisionCmd, ovhNodeGroupLabelsCmd, ovhNodeGroupTaintsCmd, ovhNodeGroupDeleteCmd,
	} {
		command.Flags().VisitAll(func(flag *pflag.Flag) {
			_ = flag.Value.Set(flag.DefValue)
			flag.Changed = false
		})
	}
}

type ovhNodeGroupLabelsMock struct {
	called    bool
	gotLabels map[string]string
}

func (m *ovhNodeGroupLabelsMock) UpdateOvhNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	m.called = true
	m.gotLabels = labels
	return &client.UpdateNodeGroupResult{GroupName: groupName, Updated: 1}, false, nil
}

func TestOvhNodeGroupLabels_BareInvocationIsUsageError(t *testing.T) {
	resetOvhNodeGroupFlags(t)
	mock := &ovhNodeGroupLabelsMock{}
	setMockClient(t, mock)

	_, err := executeCommand("cluster", "ovh", "node-group", "labels", testClusterID, "gpu")
	if err == nil {
		t.Fatal("expected usage error when neither --labels nor --clear is given")
	}
	if exitCodeFor(err) != exitUsage {
		t.Errorf("exit code = %d, want %d (usage)", exitCodeFor(err), exitUsage)
	}
	if mock.called {
		t.Error("API must not be called on a bare labels invocation")
	}
}

func TestOvhNodeGroupLabels_ClearAndLabelsTogetherIsUsageError(t *testing.T) {
	resetOvhNodeGroupFlags(t)
	mock := &ovhNodeGroupLabelsMock{}
	setMockClient(t, mock)

	_, err := executeCommand("cluster", "ovh", "node-group", "labels", testClusterID, "gpu", "--labels", "a=b", "--clear")
	if err == nil {
		t.Fatal("expected usage error when both --labels and --clear are given")
	}
	if exitCodeFor(err) != exitUsage {
		t.Errorf("exit code = %d, want %d (usage)", exitCodeFor(err), exitUsage)
	}
	if mock.called {
		t.Error("API must not be called when flags conflict")
	}
}

func TestOvhNodeGroupLabels_ClearSendsEmptyMap(t *testing.T) {
	resetOvhNodeGroupFlags(t)
	mock := &ovhNodeGroupLabelsMock{}
	setMockClient(t, mock)

	_, _ = executeCommand("cluster", "ovh", "node-group", "labels", testClusterID, "gpu", "--clear")

	if !mock.called {
		t.Fatal("expected API to be called with --clear")
	}
	if len(mock.gotLabels) != 0 {
		t.Errorf("labels = %v, want empty map", mock.gotLabels)
	}
}

func TestOvhNodeGroupLabels_SetLabels(t *testing.T) {
	resetOvhNodeGroupFlags(t)
	mock := &ovhNodeGroupLabelsMock{}
	setMockClient(t, mock)

	_, _ = executeCommand("cluster", "ovh", "node-group", "labels", testClusterID, "gpu", "--labels", "tier=gold")

	if !mock.called {
		t.Fatal("expected API to be called with --labels")
	}
	if mock.gotLabels["tier"] != "gold" {
		t.Errorf("labels = %v, want tier=gold", mock.gotLabels)
	}
}

type ovhNodeGroupTaintsMock struct {
	called    bool
	gotTaints []client.NodeTaint
}

func (m *ovhNodeGroupTaintsMock) UpdateOvhNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []client.NodeTaint, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	m.called = true
	m.gotTaints = taints
	return &client.UpdateNodeGroupResult{GroupName: groupName, Updated: 1}, false, nil
}

func TestOvhNodeGroupTaints_BareInvocationIsUsageError(t *testing.T) {
	resetOvhNodeGroupFlags(t)
	mock := &ovhNodeGroupTaintsMock{}
	setMockClient(t, mock)

	_, err := executeCommand("cluster", "ovh", "node-group", "taints", testClusterID, "gpu")
	if err == nil {
		t.Fatal("expected usage error when neither --taints nor --clear is given")
	}
	if exitCodeFor(err) != exitUsage {
		t.Errorf("exit code = %d, want %d (usage)", exitCodeFor(err), exitUsage)
	}
	if mock.called {
		t.Error("API must not be called on a bare taints invocation")
	}
}

func TestOvhNodeGroupTaints_ClearAndTaintsTogetherIsUsageError(t *testing.T) {
	resetOvhNodeGroupFlags(t)
	mock := &ovhNodeGroupTaintsMock{}
	setMockClient(t, mock)

	_, err := executeCommand("cluster", "ovh", "node-group", "taints", testClusterID, "gpu", "--taints", "a=b:NoSchedule", "--clear")
	if err == nil {
		t.Fatal("expected usage error when both --taints and --clear are given")
	}
	if exitCodeFor(err) != exitUsage {
		t.Errorf("exit code = %d, want %d (usage)", exitCodeFor(err), exitUsage)
	}
	if mock.called {
		t.Error("API must not be called when flags conflict")
	}
}

func TestOvhNodeGroupTaints_ClearSendsEmptySlice(t *testing.T) {
	resetOvhNodeGroupFlags(t)
	mock := &ovhNodeGroupTaintsMock{}
	setMockClient(t, mock)

	_, _ = executeCommand("cluster", "ovh", "node-group", "taints", testClusterID, "gpu", "--clear")

	if !mock.called {
		t.Fatal("expected API to be called with --clear")
	}
	if len(mock.gotTaints) != 0 {
		t.Errorf("taints = %v, want empty slice", mock.gotTaints)
	}
}

func TestOvhNodeGroupTaints_SetTaints(t *testing.T) {
	resetOvhNodeGroupFlags(t)
	mock := &ovhNodeGroupTaintsMock{}
	setMockClient(t, mock)

	_, _ = executeCommand("cluster", "ovh", "node-group", "taints", testClusterID, "gpu", "--taints", "dedicated=gpu:NoSchedule")

	if !mock.called {
		t.Fatal("expected API to be called with --taints")
	}
	if len(mock.gotTaints) != 1 || mock.gotTaints[0].Key != "dedicated" {
		t.Errorf("taints = %v, want one dedicated taint", mock.gotTaints)
	}
}

type ovhDeprovisionMock struct {
	called bool
}

func (m *ovhDeprovisionMock) DeprovisionOvhCluster(clusterID string, _ client.DeprovisionOptions) (*client.DeprovisionOvhClusterResponse, error) {
	m.called = true
	return &client.DeprovisionOvhClusterResponse{Success: true, ClusterID: clusterID}, nil
}

func TestOvhDeprovision_DeclinedPromptCancels(t *testing.T) {
	resetOvhNodeGroupFlags(t)
	mock := &ovhDeprovisionMock{}
	setMockClient(t, mock)
	setStdin(t, "n\n")

	_, err := executeCommand("cluster", "ovh", "deprovision", testClusterID)
	if !errors.Is(err, errCancelled) {
		t.Fatalf("expected errCancelled, got %v", err)
	}
	if mock.called {
		t.Error("API must not be called when the prompt is declined")
	}
}

func TestOvhDeprovision_YesSkipsPrompt(t *testing.T) {
	resetOvhNodeGroupFlags(t)
	mock := &ovhDeprovisionMock{}
	setMockClient(t, mock)
	setStdin(t, "") // empty input would block/decline if prompted

	_, err := executeCommand("cluster", "ovh", "deprovision", testClusterID, "--yes")
	if err != nil {
		t.Fatalf("expected success with --yes, got %v", err)
	}
	if !mock.called {
		t.Error("API must be called when --yes skips the prompt")
	}
}

type ovhNodeGroupDeleteMock struct {
	called bool
}

func (m *ovhNodeGroupDeleteMock) DeleteOvhNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions client.DrainOptions, wait bool) (*client.DeleteNodeGroupResult, bool, error) {
	m.called = true
	return &client.DeleteNodeGroupResult{GroupName: groupName, Deleted: 1}, false, nil
}

func TestOvhNodeGroupDelete_DeclinedPromptCancels(t *testing.T) {
	resetOvhNodeGroupFlags(t)
	mock := &ovhNodeGroupDeleteMock{}
	setMockClient(t, mock)
	setStdin(t, "n\n")

	_, err := executeCommand("cluster", "ovh", "node-group", "delete", testClusterID, "gpu")
	if !errors.Is(err, errCancelled) {
		t.Fatalf("expected errCancelled, got %v", err)
	}
	if mock.called {
		t.Error("API must not be called when the prompt is declined")
	}
}

func TestOvhNodeGroupDelete_YesSkipsPrompt(t *testing.T) {
	resetOvhNodeGroupFlags(t)
	mock := &ovhNodeGroupDeleteMock{}
	setMockClient(t, mock)
	setStdin(t, "")

	_, err := executeCommand("cluster", "ovh", "node-group", "delete", testClusterID, "gpu", "--yes")
	if err != nil {
		t.Fatalf("expected success with --yes, got %v", err)
	}
	if !mock.called {
		t.Error("API must be called when --yes skips the prompt")
	}
}

type ovhCreateZonesMock struct {
	gotRequest client.CreateOvhClusterRequest
}

func (m *ovhCreateZonesMock) CreateOvhCluster(req client.CreateOvhClusterRequest) (*client.CreateOvhClusterResponse, error) {
	m.gotRequest = req
	return &client.CreateOvhClusterResponse{ClusterID: testClusterID, Name: req.Name}, nil
}

// Without the flag reaching the request the cluster is created single-zone and
// nothing downstream can tell, which is the failure this whole lane exists to
// prevent.
func TestOvhCreateSendsTheRequestedAvailabilityZones(t *testing.T) {
	resetOvhCommandFlags(t, ovhCreateCmd)
	mock := &ovhCreateZonesMock{}
	setMockClient(t, mock)

	_, err := executeCommand("cluster", "ovh", "create",
		"--name", "prod-multi-az",
		"--credential-id", "credential-1",
		"--ssh-key-credential-id", "ssh-1",
		"--region", "EU-WEST-PAR",
		"--control-plane-count", "3",
		"--availability-zones", "eu-west-par-a,eu-west-par-b,eu-west-par-c")
	if err != nil {
		t.Fatalf("creating the cluster: %v", err)
	}

	want := []string{"eu-west-par-a", "eu-west-par-b", "eu-west-par-c"}
	if len(mock.gotRequest.AvailabilityZones) != len(want) {
		t.Fatalf("availability zones = %v, want %v", mock.gotRequest.AvailabilityZones, want)
	}
	for index, zone := range want {
		if mock.gotRequest.AvailabilityZones[index] != zone {
			t.Fatalf("availability zones = %v, want %v in order (order decides where the first control plane lands)",
				mock.gotRequest.AvailabilityZones, want)
		}
	}
}

// An unzoned create must keep sending no zones at all: an empty list would
// change the stored definition shape of every single-zone cluster.
func TestOvhCreateOmitsAvailabilityZonesWhenNotAsked(t *testing.T) {
	resetOvhCommandFlags(t, ovhCreateCmd)
	mock := &ovhCreateZonesMock{}
	setMockClient(t, mock)

	_, err := executeCommand("cluster", "ovh", "create",
		"--name", "single-zone",
		"--credential-id", "credential-1",
		"--ssh-key-credential-id", "ssh-1",
		"--region", "GRA")
	if err != nil {
		t.Fatalf("creating the cluster: %v", err)
	}
	if len(mock.gotRequest.AvailabilityZones) != 0 {
		t.Fatalf("availability zones = %v, want none", mock.gotRequest.AvailabilityZones)
	}
}

// --include-dns is independent of the cloud-provider/networking pair: opting
// out of the delegated ankra.cc subzone must not quietly drop the ingress
// stack that the other two flags govern.
func TestOvhCreateSendsIncludeDNS(t *testing.T) {
	tests := []struct {
		name           string
		args           []string
		wantDNS        bool
		wantNetworking bool
	}{
		{name: "default", wantDNS: true, wantNetworking: true},
		{name: "dns off", args: []string{"--include-dns=false"}, wantNetworking: true},
		{name: "networking off keeps dns", args: []string{"--include-networking=false"}, wantDNS: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetOvhCommandFlags(t, ovhCreateCmd)
			mock := &ovhCreateZonesMock{}
			setMockClient(t, mock)

			args := append([]string{"cluster", "ovh", "create",
				"--name", "dns-test",
				"--credential-id", "credential-1",
				"--ssh-key-credential-id", "ssh-1",
				"--region", "GRA"}, tt.args...)
			if _, err := executeCommand(args...); err != nil {
				t.Fatalf("creating the cluster: %v", err)
			}
			if mock.gotRequest.IncludeDNS != tt.wantDNS {
				t.Errorf("include_dns = %v, want %v", mock.gotRequest.IncludeDNS, tt.wantDNS)
			}
			if mock.gotRequest.IncludeNetworking != tt.wantNetworking {
				t.Errorf("include_networking = %v, want %v", mock.gotRequest.IncludeNetworking, tt.wantNetworking)
			}
		})
	}
}

type ovhNodeGroupZoneMock struct {
	gotRequest client.AddNodeGroupRequest
}

func (m *ovhNodeGroupZoneMock) AddOvhNodeGroup(_ context.Context, _ string, req client.AddNodeGroupRequest, _ bool) (*client.AddNodeGroupResult, bool, error) {
	m.gotRequest = req
	return &client.AddNodeGroupResult{GroupName: req.Name, Count: req.Count}, false, nil
}

// Pinning is what a zonal-storage workload needs: an OVH volume cannot attach
// from another zone, so the group has to stay where its volumes are.
func TestOvhNodeGroupAddSendsTheAvailabilityZone(t *testing.T) {
	resetOvhNodeGroupFlags(t)
	mock := &ovhNodeGroupZoneMock{}
	setMockClient(t, mock)

	_, err := executeCommand("cluster", "ovh", "node-group", "add", testClusterID,
		"--name", "database", "--instance-type", "r3-128", "--count", "1",
		"--availability-zone", "eu-west-par-c")
	if err != nil {
		t.Fatalf("adding the node group: %v", err)
	}
	if mock.gotRequest.AvailabilityZone != "eu-west-par-c" {
		t.Fatalf("availability zone = %q, want eu-west-par-c", mock.gotRequest.AvailabilityZone)
	}
}

type ovhRegionsZonesMock struct {
	gotWithDetails bool
}

func (m *ovhRegionsZonesMock) ListOvhRegions(_ string, withDetails bool) (*client.OvhRegionListResult, error) {
	m.gotWithDetails = withDetails
	return &client.OvhRegionListResult{
		Regions: []string{"EU-WEST-PAR", "GRA"},
		RegionDetails: []client.OvhRegionDetail{
			{Name: "EU-WEST-PAR", Type: "region-3-az", AvailabilityZones: []string{"eu-west-par-a", "eu-west-par-b", "eu-west-par-c"}},
			{Name: "GRA", Type: "region"},
		},
	}, nil
}

// The zone names are region-scoped, so this listing is the only place a
// caller can discover how to spell an --availability-zone.
func TestOvhRegionsWithZonesListsTheZoneNames(t *testing.T) {
	resetOvhCommandFlags(t, ovhRegionsCmd)
	mock := &ovhRegionsZonesMock{}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "ovh", "regions", "--credential-id", "credential-1", "--with-zones")
	})

	if !mock.gotWithDetails {
		t.Error("--with-zones must ask the API for region details")
	}
	for _, wanted := range []string{"EU-WEST-PAR", "region-3-az", "eu-west-par-a", "eu-west-par-c", "GRA"} {
		if !strings.Contains(output, wanted) {
			t.Errorf("expected %q in the listing, got: %s", wanted, output)
		}
	}
}

type ovhRegionsComputeMock struct{}

func (ovhRegionsComputeMock) ListOvhRegions(_ string, _ bool) (*client.OvhRegionListResult, error) {
	return &client.OvhRegionListResult{
		Regions: []string{"DE1", "EU-WEST-PAR", "SBG5"},
		RegionDetails: []client.OvhRegionDetail{
			{Name: "DE", Type: "region", Status: "UP", Compute: client.OvhRegionComputeNone, ComputeRegions: []string{"DE1"},
				Services: []client.OvhRegionService{{Name: "storage-s3-standard", Status: "UP"}}},
			{Name: "DE1", Type: "region", Status: "UP", Compute: client.OvhRegionComputeAvailable,
				Services: []client.OvhRegionService{{Name: "instance", Status: "UP"}}},
			{Name: "EU-WEST-PAR", Type: "region-3-az", Status: "UP", Compute: client.OvhRegionComputeAvailable,
				AvailabilityZones: []string{"eu-west-par-a", "eu-west-par-b", "eu-west-par-c"}},
			{Name: "RBX-ARCHIVE", Type: "region", Status: "UP", Compute: client.OvhRegionComputeNone},
			{Name: "SBG5", Compute: client.OvhRegionComputeUnknown},
			{Name: "UK1", Type: "region", Status: "MAINTENANCE", Compute: client.OvhRegionComputeUnavailable,
				Services: []client.OvhRegionService{{Name: "instance", Status: "UP"}}},
		},
	}, nil
}

// OVH lists its Object Storage regions beside the compute ones (DE beside
// DE1). The listing puts the regions a cluster can be created in first and
// every other one apart, with why and where to go instead (ankra-ujbj6s.12).
func TestOvhRegionsListsRegionsWithoutServersApart(t *testing.T) {
	resetOvhCommandFlags(t, ovhRegionsCmd)
	setMockClient(t, ovhRegionsComputeMock{})

	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "ovh", "regions", "--credential-id", "credential-1")
	})

	hosting, notHosting, found := strings.Cut(output, "Not for servers:")
	if !found {
		t.Fatalf("no 'Not for servers' section in: %s", output)
	}
	for _, wanted := range []string{"DE1", "EU-WEST-PAR", "SBG5", "compute unknown"} {
		if !strings.Contains(hosting, wanted) {
			t.Errorf("expected %q among the regions a cluster can use, got: %s", wanted, hosting)
		}
	}
	for _, unwanted := range []string{"RBX-ARCHIVE", "UK1", "  DE  "} {
		if strings.Contains(hosting, unwanted) {
			t.Errorf("%q listed as a place for a cluster: %s", unwanted, hosting)
		}
	}
	for _, wanted := range []string{"RBX-ARCHIVE", "servers here: DE1", "compute down: instance service UP, region MAINTENANCE"} {
		if !strings.Contains(notHosting, wanted) {
			t.Errorf("expected %q among the regions without servers, got: %s", wanted, notHosting)
		}
	}
}

// --with-zones keeps the zone column on the compute-marked listing.
func TestOvhRegionsWithZonesKeepsZonesOnTheComputeListing(t *testing.T) {
	resetOvhCommandFlags(t, ovhRegionsCmd)
	setMockClient(t, ovhRegionsComputeMock{})

	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "ovh", "regions", "--credential-id", "credential-1", "--with-zones")
	})
	for _, wanted := range []string{"region-3-az", "eu-west-par-c", "Not for servers:"} {
		if !strings.Contains(output, wanted) {
			t.Errorf("expected %q in the listing, got: %s", wanted, output)
		}
	}
}

type ovhRegionsNoDetailsMock struct {
}

func (m *ovhRegionsNoDetailsMock) ListOvhRegions(_ string, _ bool) (*client.OvhRegionListResult, error) {
	return &client.OvhRegionListResult{Regions: []string{"EU-WEST-PAR", "GRA"}}, nil
}

// A CLI newer than the Ankra API it is talking to asks for details and gets
// the bare list back. Printing the regions without zones beats printing a
// header with nothing under it.
func TestOvhRegionsWithZonesFallsBackOnAnOlderAPI(t *testing.T) {
	resetOvhCommandFlags(t, ovhRegionsCmd)
	mock := &ovhRegionsNoDetailsMock{}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "ovh", "regions", "--credential-id", "credential-1", "--with-zones")
	})

	for _, wanted := range []string{"EU-WEST-PAR", "GRA", "does not report region details"} {
		if !strings.Contains(output, wanted) {
			t.Errorf("expected %q in the listing, got: %s", wanted, output)
		}
	}
}
