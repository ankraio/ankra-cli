package cmd

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type managedClusterMock struct {
	createProvider client.ManagedK8sProvider
	createRequests []client.CreateManagedClusterRequest
	createError    error

	addPoolProvider client.ManagedK8sProvider
	addPoolRequests []client.AddManagedNodePoolRequest

	updatePoolProvider client.ManagedK8sProvider
	updatePoolCluster  string
	updatePoolName     string
	updatePoolRequests []client.UpdateManagedNodePoolRequest
	updatePoolError    error

	stopCalls []string
	stopError error

	startCalls []string
	startError error

	upgradeVersions []string
	upgradeResponse *client.UpgradeManagedK8sVersionResponse
}

func (m *managedClusterMock) CreateManagedCluster(provider client.ManagedK8sProvider, request client.CreateManagedClusterRequest) (*client.CreateManagedClusterResponse, error) {
	m.createProvider = provider
	m.createRequests = append(m.createRequests, request)
	if m.createError != nil {
		return nil, m.createError
	}
	return &client.CreateManagedClusterResponse{ClusterID: testClusterID, Name: request.Name}, nil
}

func (m *managedClusterMock) AddManagedNodePool(provider client.ManagedK8sProvider, clusterID string, request client.AddManagedNodePoolRequest) (*client.AddManagedNodePoolResponse, error) {
	m.addPoolProvider = provider
	m.addPoolRequests = append(m.addPoolRequests, request)
	return &client.AddManagedNodePoolResponse{ClusterID: clusterID, NodePoolName: request.Name, Count: request.Count}, nil
}

func (m *managedClusterMock) UpdateManagedNodePool(provider client.ManagedK8sProvider, clusterID, nodePoolName string, request client.UpdateManagedNodePoolRequest) (*client.UpdateManagedNodePoolResponse, error) {
	m.updatePoolProvider = provider
	m.updatePoolCluster = clusterID
	m.updatePoolName = nodePoolName
	m.updatePoolRequests = append(m.updatePoolRequests, request)
	if m.updatePoolError != nil {
		return nil, m.updatePoolError
	}
	response := &client.UpdateManagedNodePoolResponse{ClusterID: clusterID, NodePoolName: nodePoolName}
	response.Count = request.Count
	response.AutoscalingEnabled = request.AutoscalingEnabled
	response.AutoscalingMin = request.AutoscalingMin
	response.AutoscalingMax = request.AutoscalingMax
	return response, nil
}

func (m *managedClusterMock) StopManagedCluster(provider client.ManagedK8sProvider, clusterID string) (*client.ManagedClusterLifecycleResponse, error) {
	m.stopCalls = append(m.stopCalls, clusterID)
	if m.stopError != nil {
		return nil, m.stopError
	}
	return &client.ManagedClusterLifecycleResponse{ClusterID: clusterID, Status: "stopping"}, nil
}

func (m *managedClusterMock) StartManagedCluster(provider client.ManagedK8sProvider, clusterID string) (*client.ManagedClusterLifecycleResponse, error) {
	m.startCalls = append(m.startCalls, clusterID)
	if m.startError != nil {
		return nil, m.startError
	}
	return &client.ManagedClusterLifecycleResponse{ClusterID: clusterID, Status: "starting"}, nil
}

func TestParseManagedProviderFlag_AcceptsAllProviders(t *testing.T) {
	cases := []struct {
		input string
		want  client.ManagedK8sProvider
	}{
		{input: "doks", want: client.ManagedK8sProviderDoks},
		{input: "uks", want: client.ManagedK8sProviderUks},
		{input: "gke", want: client.ManagedK8sProviderGke},
		{input: "ovh_mks", want: client.ManagedK8sProviderOvhMks},
		{input: "ovh-mks", want: client.ManagedK8sProviderOvhMks},
		{input: "mks", want: client.ManagedK8sProviderOvhMks},
		{input: "aks", want: client.ManagedK8sProviderAks},
		{input: "eks", want: client.ManagedK8sProviderEks},
		{input: "kapsule", want: client.ManagedK8sProviderKapsule},
		{input: "KAPSULE", want: client.ManagedK8sProviderKapsule},
		{input: "ankracloud_k8s", want: client.ManagedK8sProviderAnkraCloudK8s},
		{input: "ankra-cloud-k8s", want: client.ManagedK8sProviderAnkraCloudK8s},
		{input: "transip", want: client.ManagedK8sProviderTransIP},
		{input: "TransIP", want: client.ManagedK8sProviderTransIP},
	}
	for _, testCase := range cases {
		t.Run(testCase.input, func(t *testing.T) {
			resetConfirmFlag(t, managedStopCmd)
			if err := managedStopCmd.Flags().Set("provider", testCase.input); err != nil {
				t.Fatalf("set provider: %v", err)
			}
			got, err := parseManagedProviderFlag(managedStopCmd)
			if err != nil {
				t.Fatalf("parseManagedProviderFlag(%q): %v", testCase.input, err)
			}
			if got != testCase.want {
				t.Errorf("provider = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestParseManagedProviderFlag_RejectsUnknownProvider(t *testing.T) {
	resetConfirmFlag(t, managedStopCmd)
	if err := managedStopCmd.Flags().Set("provider", "openshift"); err != nil {
		t.Fatalf("set provider: %v", err)
	}
	_, err := parseManagedProviderFlag(managedStopCmd)
	if err == nil {
		t.Fatal("expected error for unknown provider")
	}
	if !strings.Contains(err.Error(), "kapsule") {
		t.Errorf("error should list kapsule as a valid provider, got: %v", err)
	}
}

func managedCreateArgs(extra ...string) []string {
	args := []string{
		"cluster", "managed", "create",
		"--name", "demo",
		"--credential-id", "cred-1",
		"--location", "fr-par",
		"--node-pool-size", "DEV1-M",
	}
	return append(args, extra...)
}

func TestManagedCreate_KapsuleSendsPrivateNetwork(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedCreateCmd)
	out, err := runWithInput(t, mock, "",
		managedCreateArgs("--provider", "kapsule", "--private-network-id", "pn-123")...)
	if err != nil {
		t.Fatalf("execute failed: %v\noutput: %s", err, out)
	}
	if len(mock.createRequests) != 1 {
		t.Fatalf("create calls = %d, want 1", len(mock.createRequests))
	}
	if mock.createProvider != client.ManagedK8sProviderKapsule {
		t.Errorf("provider = %q, want kapsule", mock.createProvider)
	}
	request := mock.createRequests[0]
	if request.Kapsule == nil || request.Kapsule.PrivateNetworkID != "pn-123" {
		t.Errorf("kapsule options = %+v, want private network pn-123", request.Kapsule)
	}
}

func TestManagedCreate_KapsuleRequiresPrivateNetworkID(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedCreateCmd)
	_, err := runWithInput(t, mock, "", managedCreateArgs("--provider", "kapsule")...)
	if err == nil {
		t.Fatal("expected usage error without --private-network-id")
	}
	if exitCodeFor(err) != exitUsage {
		t.Errorf("exit code = %d, want %d (usage)", exitCodeFor(err), exitUsage)
	}
	if !strings.Contains(err.Error(), "--private-network-id") {
		t.Errorf("error should mention --private-network-id, got: %v", err)
	}
	if len(mock.createRequests) != 0 {
		t.Errorf("expected no API call, got %d", len(mock.createRequests))
	}
}

func TestManagedCreate_PrivateNetworkIDRejectedForOtherProviders(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedCreateCmd)
	_, err := runWithInput(t, mock, "",
		managedCreateArgs("--provider", "doks", "--private-network-id", "pn-123")...)
	if err == nil {
		t.Fatal("expected usage error for --private-network-id with doks")
	}
	if exitCodeFor(err) != exitUsage {
		t.Errorf("exit code = %d, want %d (usage)", exitCodeFor(err), exitUsage)
	}
	if len(mock.createRequests) != 0 {
		t.Errorf("expected no API call, got %d", len(mock.createRequests))
	}
}

func TestManagedCreate_AutoscalingFlagsBuildPoolSpec(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedCreateCmd)
	out, err := runWithInput(t, mock, "",
		managedCreateArgs("--provider", "doks", "--node-pool-count", "2",
			"--autoscaling", "--autoscaling-min", "1", "--autoscaling-max", "5")...)
	if err != nil {
		t.Fatalf("execute failed: %v\noutput: %s", err, out)
	}
	if len(mock.createRequests) != 1 {
		t.Fatalf("create calls = %d, want 1", len(mock.createRequests))
	}
	autoscaling := mock.createRequests[0].NodePools[0].Autoscaling
	if autoscaling == nil {
		t.Fatal("expected autoscaling on the pool spec")
	}
	if !autoscaling.Enabled || autoscaling.MinCount != 1 || autoscaling.MaxCount != 5 {
		t.Errorf("autoscaling = %+v, want enabled with min 1 max 5", autoscaling)
	}
}

func TestManagedCreate_AutoscalingUsageErrors(t *testing.T) {
	cases := []struct {
		name  string
		extra []string
	}{
		{name: "bounds without autoscaling", extra: []string{"--autoscaling-min", "1"}},
		{name: "autoscaling without bounds", extra: []string{"--autoscaling"}},
		{name: "autoscaling with only min", extra: []string{"--autoscaling", "--autoscaling-min", "1"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := &managedClusterMock{}
			resetConfirmFlag(t, managedCreateCmd)
			_, err := runWithInput(t, mock, "",
				managedCreateArgs(append([]string{"--provider", "doks"}, testCase.extra...)...)...)
			if err == nil {
				t.Fatal("expected usage error")
			}
			if exitCodeFor(err) != exitUsage {
				t.Errorf("exit code = %d, want %d (usage)", exitCodeFor(err), exitUsage)
			}
			if len(mock.createRequests) != 0 {
				t.Errorf("expected no API call, got %d", len(mock.createRequests))
			}
		})
	}
}

func TestManagedCreate_APIErrorPassesThrough(t *testing.T) {
	mock := &managedClusterMock{
		createError: client.NewUnexpectedResponseError(400, "uks does not support autoscaling"),
	}
	resetConfirmFlag(t, managedCreateCmd)
	_, err := runWithInput(t, mock, "",
		managedCreateArgs("--provider", "uks",
			"--autoscaling", "--autoscaling-min", "1", "--autoscaling-max", "3")...)
	if err == nil {
		t.Fatal("expected API error to surface")
	}
	if !strings.Contains(err.Error(), "uks does not support autoscaling") {
		t.Errorf("expected backend detail in error, got: %v", err)
	}
	if exitCodeFor(err) != exitError {
		t.Errorf("exit code = %d, want %d", exitCodeFor(err), exitError)
	}
}

func TestManagedNodePoolAdd_SendsAutoscaling(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedNodePoolAddCmd)
	out, err := runWithInput(t, mock, "",
		"cluster", "managed", "node-pool", "add", testClusterID,
		"--provider", "gke", "--name", "workers", "--size", "e2-medium", "--count", "3",
		"--autoscaling", "--autoscaling-min", "2", "--autoscaling-max", "6")
	if err != nil {
		t.Fatalf("execute failed: %v\noutput: %s", err, out)
	}
	if len(mock.addPoolRequests) != 1 {
		t.Fatalf("add pool calls = %d, want 1", len(mock.addPoolRequests))
	}
	request := mock.addPoolRequests[0]
	if request.Autoscaling == nil || !request.Autoscaling.Enabled ||
		request.Autoscaling.MinCount != 2 || request.Autoscaling.MaxCount != 6 {
		t.Errorf("autoscaling = %+v, want enabled with min 2 max 6", request.Autoscaling)
	}
}

func TestManagedNodePoolAdd_WithoutAutoscalingOmitsIt(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedNodePoolAddCmd)
	_, err := runWithInput(t, mock, "",
		"cluster", "managed", "node-pool", "add", testClusterID,
		"--provider", "gke", "--name", "workers", "--size", "e2-medium")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if mock.addPoolRequests[0].Autoscaling != nil {
		t.Errorf("autoscaling = %+v, want nil", mock.addPoolRequests[0].Autoscaling)
	}
}

func TestManagedNodePoolUpdate_SendsChangedFlagsOnly(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedNodePoolUpdateCmd)
	out := captureStdout(t, func() {
		_, err := runWithInput(t, mock, "",
			"cluster", "managed", "node-pool", "update", testClusterID, "workers",
			"--provider", "kapsule", "--count", "4")
		if err != nil {
			t.Fatalf("execute failed: %v", err)
		}
	})
	if len(mock.updatePoolRequests) != 1 {
		t.Fatalf("update calls = %d, want 1", len(mock.updatePoolRequests))
	}
	request := mock.updatePoolRequests[0]
	if request.Count == nil || *request.Count != 4 {
		t.Errorf("count = %v, want 4", request.Count)
	}
	if request.AutoscalingEnabled != nil || request.AutoscalingMin != nil || request.AutoscalingMax != nil {
		t.Errorf("autoscaling fields should be unset, got %+v", request)
	}
	if mock.updatePoolCluster != testClusterID || mock.updatePoolName != "workers" {
		t.Errorf("target = %s/%s, want %s/workers", mock.updatePoolCluster, mock.updatePoolName, testClusterID)
	}
	if !strings.Contains(out, `Node pool "workers" updated on cluster `+testClusterID) {
		t.Errorf("unexpected output:\n%s", out)
	}
}

func TestManagedNodePoolUpdate_SendsAutoscalingBounds(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedNodePoolUpdateCmd)
	_, err := runWithInput(t, mock, "",
		"cluster", "managed", "node-pool", "update", testClusterID, "workers",
		"--provider", "kapsule", "--autoscaling", "--autoscaling-min", "1", "--autoscaling-max", "9")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	request := mock.updatePoolRequests[0]
	if request.AutoscalingEnabled == nil || !*request.AutoscalingEnabled {
		t.Errorf("autoscaling_enabled = %v, want true", request.AutoscalingEnabled)
	}
	if request.AutoscalingMin == nil || *request.AutoscalingMin != 1 {
		t.Errorf("autoscaling_min = %v, want 1", request.AutoscalingMin)
	}
	if request.AutoscalingMax == nil || *request.AutoscalingMax != 9 {
		t.Errorf("autoscaling_max = %v, want 9", request.AutoscalingMax)
	}
	if request.Count != nil {
		t.Errorf("count should be unset, got %v", request.Count)
	}
}

func TestManagedNodePoolUpdate_DisableAutoscaling(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedNodePoolUpdateCmd)
	_, err := runWithInput(t, mock, "",
		"cluster", "managed", "node-pool", "update", testClusterID, "workers",
		"--provider", "kapsule", "--autoscaling=false")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	request := mock.updatePoolRequests[0]
	if request.AutoscalingEnabled == nil || *request.AutoscalingEnabled {
		t.Errorf("autoscaling_enabled = %v, want false", request.AutoscalingEnabled)
	}
}

func TestManagedNodePoolUpdate_RequiresAtLeastOneFlag(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedNodePoolUpdateCmd)
	_, err := runWithInput(t, mock, "",
		"cluster", "managed", "node-pool", "update", testClusterID, "workers",
		"--provider", "kapsule")
	if err == nil {
		t.Fatal("expected usage error without update flags")
	}
	if exitCodeFor(err) != exitUsage {
		t.Errorf("exit code = %d, want %d (usage)", exitCodeFor(err), exitUsage)
	}
	if len(mock.updatePoolRequests) != 0 {
		t.Errorf("expected no API call, got %d", len(mock.updatePoolRequests))
	}
}

func TestManagedNodePoolUpdate_APIErrorPassesThrough(t *testing.T) {
	mock := &managedClusterMock{
		updatePoolError: client.NewUnexpectedResponseError(409, "node pool is not in an updatable state"),
	}
	resetConfirmFlag(t, managedNodePoolUpdateCmd)
	_, err := runWithInput(t, mock, "",
		"cluster", "managed", "node-pool", "update", testClusterID, "workers",
		"--provider", "kapsule", "--count", "2")
	if err == nil {
		t.Fatal("expected API error to surface")
	}
	if !strings.Contains(err.Error(), "updating node pool") {
		t.Errorf("expected wrapped error, got: %v", err)
	}
}

func (m *managedClusterMock) UpgradeManagedK8sVersion(provider client.ManagedK8sProvider, clusterID, version string) (*client.UpgradeManagedK8sVersionResponse, error) {
	m.upgradeVersions = append(m.upgradeVersions, version)
	return m.upgradeResponse, nil
}

// A managed upgrade's answer names the operation that runs it, the way the
// other day-2 writes do: the platform starts a managed_k8s_upgrade operation
// with no cluster id, so a cluster-filtered operations listing never shows it
// and the answer is the only place to read it from (ankra-fe12p0). The answer
// says the upgrade started, not that it is done: the provider runs it after
// the platform answers.
func TestManagedUpgrade_PrintsTheOperationItStarted(t *testing.T) {
	const operationID = "0d7e7c1e-5d55-4c39-8f43-2a9b7c4f1e20"
	mock := &managedClusterMock{upgradeResponse: &client.UpgradeManagedK8sVersionResponse{
		ClusterID: testClusterID, Version: "1.33.1-do.0", OperationID: operationID,
	}}
	resetConfirmFlag(t, managedUpgradeCmd)
	out := captureStdout(t, func() {
		_, err := runWithInput(t, mock, "",
			"cluster", "managed", "upgrade", testClusterID, "--provider", "doks", "--version", "1.33.1-do.0", "--yes")
		if err != nil {
			t.Fatalf("execute failed: %v", err)
		}
	})
	if len(mock.upgradeVersions) != 1 || mock.upgradeVersions[0] != "1.33.1-do.0" {
		t.Fatalf("upgrade calls = %v, want [1.33.1-do.0]", mock.upgradeVersions)
	}
	for _, want := range []string{
		"Managed cluster " + testClusterID + " upgrade to Kubernetes 1.33.1-do.0 started.",
		"Operation: " + operationID + " (follow it with 'ankra cluster operations list " + operationID + "')",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "upgraded to") {
		t.Errorf("the answer claims the upgrade is done before the provider ran it:\n%s", out)
	}
}

// An answer without an operation (a platform older than the field) says so
// rather than leaving the operator looking for something to follow.
func TestManagedUpgrade_SaysWhenTheAnswerNamesNoOperation(t *testing.T) {
	mock := &managedClusterMock{upgradeResponse: &client.UpgradeManagedK8sVersionResponse{
		ClusterID: testClusterID, Version: "1.33.1-do.0",
	}}
	resetConfirmFlag(t, managedUpgradeCmd)
	out := captureStdout(t, func() {
		_, err := runWithInput(t, mock, "",
			"cluster", "managed", "upgrade", testClusterID, "--provider", "doks", "--version", "1.33.1-do.0", "--yes")
		if err != nil {
			t.Fatalf("execute failed: %v", err)
		}
	})
	if !strings.Contains(out, "The platform's answer named no operation to follow.") {
		t.Errorf("output does not say the answer named no operation:\n%s", out)
	}
	if strings.Contains(out, "Operation:") {
		t.Errorf("output prints an operation line without an operation:\n%s", out)
	}
}

func TestManagedStop_Success(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedStopCmd)
	out := captureStdout(t, func() {
		_, err := runWithInput(t, mock, "",
			"cluster", "managed", "stop", testClusterID, "--provider", "aks")
		if err != nil {
			t.Fatalf("execute failed: %v", err)
		}
	})
	if len(mock.stopCalls) != 1 || mock.stopCalls[0] != testClusterID {
		t.Fatalf("stop calls = %v, want [cluster-1]", mock.stopCalls)
	}
	if !strings.Contains(out, "Managed cluster stop initiated.") {
		t.Errorf("unexpected output:\n%s", out)
	}
	if !strings.Contains(out, "Status: stopping") {
		t.Errorf("expected status in output, got:\n%s", out)
	}
}

func TestManagedStart_Success(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedStartCmd)
	out := captureStdout(t, func() {
		_, err := runWithInput(t, mock, "",
			"cluster", "managed", "start", testClusterID, "--provider", "aks")
		if err != nil {
			t.Fatalf("execute failed: %v", err)
		}
	})
	if len(mock.startCalls) != 1 || mock.startCalls[0] != testClusterID {
		t.Fatalf("start calls = %v, want [cluster-1]", mock.startCalls)
	}
	if !strings.Contains(out, "Managed cluster start initiated.") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

func TestManagedStop_UnsupportedProviderMentionsAKS(t *testing.T) {
	mock := &managedClusterMock{
		stopError: client.NewUnexpectedResponseError(400, "provider gke does not support cluster stop"),
	}
	resetConfirmFlag(t, managedStopCmd)
	_, err := runWithInput(t, mock, "",
		"cluster", "managed", "stop", testClusterID, "--provider", "gke")
	if err == nil {
		t.Fatal("expected refusal to surface as an error")
	}
	if !strings.Contains(err.Error(), "only AKS currently supports managed cluster stop/start") {
		t.Errorf("expected AKS hint, got: %v", err)
	}
}

func TestManagedStart_UnsupportedProviderMentionsAKS(t *testing.T) {
	mock := &managedClusterMock{
		startError: client.NewUnexpectedResponseError(400, "provider doks does not support cluster start"),
	}
	resetConfirmFlag(t, managedStartCmd)
	_, err := runWithInput(t, mock, "",
		"cluster", "managed", "start", testClusterID, "--provider", "doks")
	if err == nil {
		t.Fatal("expected refusal to surface as an error")
	}
	if !strings.Contains(err.Error(), "only AKS currently supports managed cluster stop/start") {
		t.Errorf("expected AKS hint, got: %v", err)
	}
}

func TestManagedStop_UnrelatedErrorHasNoAKSHint(t *testing.T) {
	mock := &managedClusterMock{
		stopError: errors.New("connection refused"),
	}
	resetConfirmFlag(t, managedStopCmd)
	_, err := runWithInput(t, mock, "",
		"cluster", "managed", "stop", testClusterID, "--provider", "aks")
	if err == nil {
		t.Fatal("expected error to surface")
	}
	if strings.Contains(err.Error(), "only AKS") {
		t.Errorf("AKS hint should only appear on provider refusals, got: %v", err)
	}
}

// resetManagedFlags clears the package-level cobra flag state the managed
// commands keep between invocations: a flag one test passes would otherwise
// still read as Changed in the next test of the same process.
func resetManagedFlags(t *testing.T) {
	t.Helper()
	for _, command := range []*cobra.Command{managedCreateCmd, managedNodePoolAddCmd, managedNodePoolUpdateCmd} {
		command.Flags().VisitAll(func(flag *pflag.Flag) {
			if flag.Changed {
				_ = flag.Value.Set(flag.DefValue)
				flag.Changed = false
			}
		})
	}
}

func TestManagedCreate_AksSendsOptionsAndPlacement(t *testing.T) {
	resetManagedFlags(t)
	t.Cleanup(func() { resetManagedFlags(t) })
	mock := &managedClusterMock{}
	_, err := runWithInput(t, mock, "", managedCreateArgs(
		"--provider", "aks", "--location", "westeurope", "--node-pool-size", "Standard_D2s_v5",
		"--resource-group", "platform-rg", "--network-plugin", "kubenet", "--sku-tier", "Standard",
		"--private-cluster", "--vnet-subnet-id", "/subscriptions/s/resourceGroups/net/providers/Microsoft.Network/virtualNetworks/v/subnets/aks",
		"--maintenance-window", "Saturday:22:4",
		"--zone", "1,2", "--os-disk-type", "Ephemeral", "--os-disk-size-gb", "128")...)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(mock.createRequests) != 1 {
		t.Fatalf("expected one create request, got %d", len(mock.createRequests))
	}
	request := mock.createRequests[0]
	aks := request.Aks
	if aks == nil {
		t.Fatal("expected the aks options block")
	}
	if aks.ResourceGroup == nil || *aks.ResourceGroup != "platform-rg" || aks.NetworkPlugin != "kubenet" ||
		aks.SkuTier == nil || *aks.SkuTier != "Standard" || !aks.PrivateCluster ||
		aks.VnetSubnetID == nil || !strings.HasSuffix(*aks.VnetSubnetID, "/subnets/aks") {
		t.Fatalf("aks options drifted: %+v", aks)
	}
	if aks.MaintenanceWindow == nil || aks.MaintenanceWindow.Day != "Saturday" || aks.MaintenanceWindow.StartHour != 22 || aks.MaintenanceWindow.DurationHours != 4 {
		t.Fatalf("maintenance window drifted: %+v", aks.MaintenanceWindow)
	}
	pool := request.NodePools[0]
	if pool.Zone == nil || *pool.Zone != "1,2" || pool.RootVolumeType == nil || *pool.RootVolumeType != "Ephemeral" ||
		pool.RootVolumeSizeGB == nil || *pool.RootVolumeSizeGB != 128 {
		t.Fatalf("pool placement drifted: %+v", pool.ManagedNodePoolPlacement)
	}
	if pool.Spot != nil {
		t.Fatal("the initial pool never carries spot (it is the AKS System pool)")
	}
}

func TestManagedCreate_AksFlagsRefusedForOtherProviders(t *testing.T) {
	resetManagedFlags(t)
	t.Cleanup(func() { resetManagedFlags(t) })
	mock := &managedClusterMock{}
	_, err := runWithInput(t, mock, "", managedCreateArgs("--provider", "doks", "--sku-tier", "Standard")...)
	if err == nil || !strings.Contains(err.Error(), "--sku-tier") || !strings.Contains(err.Error(), "aks") {
		t.Fatalf("expected a usage error naming --sku-tier and aks, got %v", err)
	}
	if len(mock.createRequests) != 0 {
		t.Fatal("no request may be sent when a flag is refused")
	}
	resetManagedFlags(t)
	_, err = runWithInput(t, mock, "", managedCreateArgs("--provider", "doks", "--zone", "1")...)
	if err == nil || !strings.Contains(err.Error(), "--zone") {
		t.Fatalf("expected a usage error naming --zone, got %v", err)
	}
}

func TestManagedCreate_AksMaintenanceWindowValidation(t *testing.T) {
	resetManagedFlags(t)
	t.Cleanup(func() { resetManagedFlags(t) })
	mock := &managedClusterMock{}
	_, err := runWithInput(t, mock, "", managedCreateArgs("--provider", "aks", "--maintenance-window", "Saturday:22")...)
	if err == nil || !strings.Contains(err.Error(), "<Weekday>:<start-hour>:<hours>") {
		t.Fatalf("expected the format error, got %v", err)
	}
	resetManagedFlags(t)
	_, err = runWithInput(t, mock, "", managedCreateArgs("--provider", "aks", "--maintenance-window", "Saturday:22:2")...)
	if err == nil || !strings.Contains(err.Error(), "4-24") {
		t.Fatalf("expected the duration error, got %v", err)
	}
}

func TestManagedNodePoolAdd_AksSpot(t *testing.T) {
	resetManagedFlags(t)
	t.Cleanup(func() { resetManagedFlags(t) })
	mock := &managedClusterMock{}
	_, err := runWithInput(t, mock, "",
		"cluster", "managed", "node-pool", "add", testClusterID,
		"--provider", "aks", "--name", "batch", "--size", "Standard_E4s_v5", "--count", "3",
		"--spot", "--spot-max-price", "0.05", "--zone", "3")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(mock.addPoolRequests) != 1 {
		t.Fatalf("expected one add request, got %d", len(mock.addPoolRequests))
	}
	request := mock.addPoolRequests[0]
	if request.Spot == nil || !request.Spot.Enabled || request.Spot.MaxPrice == nil || *request.Spot.MaxPrice != 0.05 {
		t.Fatalf("spot drifted: %+v", request.Spot)
	}
	if request.Zone == nil || *request.Zone != "3" {
		t.Fatalf("zone drifted: %+v", request.Zone)
	}

	resetManagedFlags(t)
	_, err = runWithInput(t, mock, "",
		"cluster", "managed", "node-pool", "add", testClusterID,
		"--provider", "aks", "--name", "batch", "--size", "Standard_E4s_v5", "--spot-max-price", "0.05")
	if err == nil || !strings.Contains(err.Error(), "requires --spot") {
		t.Fatalf("expected --spot-max-price to require --spot, got %v", err)
	}
}

func TestManagedCreate_AnkraCloudK8sSendsNetworkOptions(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedCreateCmd)
	output, runError := runWithInput(t, mock, "",
		managedCreateArgs("--provider", "ankracloud_k8s", "--network-cidr", "10.50.0.0/24", "--public-ipv4=false")...)
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, output)
	}
	if mock.createProvider != client.ManagedK8sProviderAnkraCloudK8s {
		t.Errorf("provider = %q, want ankracloud_k8s", mock.createProvider)
	}
	options := mock.createRequests[0].AnkraCloudK8s
	if options == nil || options.NetworkCIDR == nil || *options.NetworkCIDR != "10.50.0.0/24" {
		t.Fatalf("ankracloud_k8s options = %+v, want network_cidr 10.50.0.0/24", options)
	}
	if options.PublicIPv4 == nil || *options.PublicIPv4 {
		t.Errorf("public_ipv4 = %v, want an explicit false", options.PublicIPv4)
	}
	if options.PrivateNetworkID != nil {
		t.Errorf("private_network_id = %v, want nil", *options.PrivateNetworkID)
	}
}

func TestManagedCreate_AnkraCloudK8sAdoptsPrivateNetwork(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedCreateCmd)
	output, runError := runWithInput(t, mock, "",
		managedCreateArgs("--provider", "ankracloud_k8s", "--private-network-id", "network-1")...)
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, output)
	}
	options := mock.createRequests[0].AnkraCloudK8s
	if options == nil || options.PrivateNetworkID == nil || *options.PrivateNetworkID != "network-1" {
		t.Fatalf("ankracloud_k8s options = %+v, want private network network-1", options)
	}
	if options.PublicIPv4 != nil {
		t.Errorf("public_ipv4 = %v, want it omitted so the server default applies", *options.PublicIPv4)
	}
}

func TestManagedCreate_AnkraCloudK8sWithoutOptionsSendsNoBlock(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedCreateCmd)
	if _, runError := runWithInput(t, mock, "", managedCreateArgs("--provider", "ankracloud_k8s")...); runError != nil {
		t.Fatalf("execute failed: %v", runError)
	}
	if mock.createRequests[0].AnkraCloudK8s != nil {
		t.Errorf("ankracloud_k8s options = %+v, want nil", mock.createRequests[0].AnkraCloudK8s)
	}
}

func TestManagedCreate_AnkraCloudK8sRefusesNetworkAndCIDRTogether(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedCreateCmd)
	_, runError := runWithInput(t, mock, "",
		managedCreateArgs("--provider", "ankracloud_k8s", "--private-network-id", "network-1", "--network-cidr", "10.50.0.0/24")...)
	if exitCodeFor(runError) != exitUsage {
		t.Fatalf("error = %v, want a usage error", runError)
	}
	if len(mock.createRequests) != 0 {
		t.Errorf("expected no API call, got %d", len(mock.createRequests))
	}
}

func TestManagedCreate_AnkraCloudK8sFlagsRejectedForOtherProviders(t *testing.T) {
	for _, flagArguments := range [][]string{{"--network-cidr", "10.50.0.0/24"}, {"--public-ipv4=false"}} {
		t.Run(flagArguments[0], func(t *testing.T) {
			mock := &managedClusterMock{}
			resetConfirmFlag(t, managedCreateCmd)
			_, runError := runWithInput(t, mock, "",
				managedCreateArgs(append([]string{"--provider", "doks"}, flagArguments...)...)...)
			if exitCodeFor(runError) != exitUsage {
				t.Fatalf("error = %v, want a usage error", runError)
			}
			if !strings.Contains(runError.Error(), "ankracloud_k8s") {
				t.Errorf("error should name ankracloud_k8s, got: %v", runError)
			}
			if len(mock.createRequests) != 0 {
				t.Errorf("expected no API call, got %d", len(mock.createRequests))
			}
		})
	}
}

func TestManagedCreate_AnkraCloudK8sDevClusterSendsOneNodeOfOnePool(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedCreateCmd)
	output, runError := runWithInput(t, mock, "",
		managedCreateArgs("--provider", "ankracloud_k8s", "--dev-cluster")...)
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, output)
	}
	request := mock.createRequests[0]
	if request.AnkraCloudK8s == nil || !request.AnkraCloudK8s.DevCluster {
		t.Fatalf("ankracloud_k8s options = %+v, want dev_cluster true", request.AnkraCloudK8s)
	}
	if len(request.NodePools) != 1 || request.NodePools[0].Count != 1 || request.NodePools[0].Name != "dev" {
		t.Fatalf("node pools = %+v, want one pool named dev with one node", request.NodePools)
	}
}

func TestManagedCreate_DevClusterRefusesWhatOneServerCannotBe(t *testing.T) {
	for name, extra := range map[string][]string{
		"three nodes":   {"--node-pool-count", "3"},
		"a range":       {"--network-cidr", "10.50.0.0/24"},
		"a network":     {"--private-network-id", "01a10994-0000-7000-8000-000000000000"},
		"autoscaling":   {"--autoscaling", "--autoscaling-min", "1", "--autoscaling-max", "2"},
		"another cloud": nil,
	} {
		mock := &managedClusterMock{}
		resetConfirmFlag(t, managedCreateCmd)
		provider := "ankracloud_k8s"
		if name == "another cloud" {
			provider = "doks"
		}
		arguments := append([]string{"--provider", provider, "--dev-cluster"}, extra...)
		if _, runError := runWithInput(t, mock, "", managedCreateArgs(arguments...)...); runError == nil {
			t.Errorf("%s: --dev-cluster was accepted", name)
		}
		if len(mock.createRequests) != 0 {
			t.Errorf("%s: a refused dev cluster reached the API", name)
		}
	}
}

func TestManagedCreate_AnkraCloudK8sSendsControlPlane(t *testing.T) {
	for _, controlPlane := range []string{"development", "production"} {
		t.Run(controlPlane, func(t *testing.T) {
			mock := &managedClusterMock{}
			resetConfirmFlag(t, managedCreateCmd)
			resetManagedFlags(t)
			t.Cleanup(func() { resetManagedFlags(t) })
			output, runError := runWithInput(t, mock, "",
				managedCreateArgs("--provider", "ankracloud_k8s", "--control-plane", controlPlane)...)
			if runError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", runError, output)
			}
			options := mock.createRequests[0].AnkraCloudK8s
			if options == nil || options.ControlPlane != controlPlane {
				t.Fatalf("ankracloud_k8s options = %+v, want control_plane %s", options, controlPlane)
			}
			encoded, _ := json.Marshal(mock.createRequests[0])
			if !strings.Contains(string(encoded), `"ankracloud_k8s":{"control_plane":"`+controlPlane+`"}`) {
				t.Fatalf("body = %s, want only control_plane in the ankracloud_k8s block", encoded)
			}
		})
	}
}

func TestManagedCreate_AnkraCloudK8sWithoutControlPlaneOmitsIt(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedCreateCmd)
	resetManagedFlags(t)
	t.Cleanup(func() { resetManagedFlags(t) })
	output, runError := runWithInput(t, mock, "",
		managedCreateArgs("--provider", "ankracloud_k8s", "--network-cidr", "10.50.0.0/24")...)
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, output)
	}
	encoded, _ := json.Marshal(mock.createRequests[0])
	if !strings.Contains(string(encoded), `"network_cidr":"10.50.0.0/24"`) {
		t.Fatalf("body = %s, want the ankracloud_k8s block", encoded)
	}
	if strings.Contains(string(encoded), "control_plane") {
		t.Fatalf("body = %s, want no control_plane so the platform default applies", encoded)
	}
}

func TestManagedCreate_ControlPlaneRefusals(t *testing.T) {
	for name, testCase := range map[string]struct {
		arguments []string
		wantText  []string
	}{
		"an unknown tier":    {[]string{"--provider", "ankracloud_k8s", "--control-plane", "staging"}, []string{"staging", "development", "production"}},
		"an empty tier":      {[]string{"--provider", "ankracloud_k8s", "--control-plane", ""}, []string{"development", "production"}},
		"with a dev cluster": {[]string{"--provider", "ankracloud_k8s", "--dev-cluster", "--control-plane", "development"}, []string{"--dev-cluster", "--control-plane"}},
		"another provider":   {[]string{"--provider", "doks", "--control-plane", "production"}, []string{"--control-plane", "ankracloud_k8s"}},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &managedClusterMock{}
			resetConfirmFlag(t, managedCreateCmd)
			resetManagedFlags(t)
			t.Cleanup(func() { resetManagedFlags(t) })
			_, runError := runWithInput(t, mock, "", managedCreateArgs(testCase.arguments...)...)
			if exitCodeFor(runError) != exitUsage {
				t.Fatalf("error = %v, want a usage error", runError)
			}
			for _, text := range testCase.wantText {
				if !strings.Contains(runError.Error(), text) {
					t.Errorf("error should name %q, got: %v", text, runError)
				}
			}
			if len(mock.createRequests) != 0 {
				t.Errorf("expected no API call, got %d", len(mock.createRequests))
			}
		})
	}
}

func TestManagedCreate_CredentialIsOptionalOnlyForAnkraCloud(t *testing.T) {
	withoutCredential := func(arguments []string) []string {
		kept := []string{}
		for index := 0; index < len(arguments); index++ {
			if arguments[index] == "--credential-id" {
				index++
				continue
			}
			kept = append(kept, arguments[index])
		}
		return kept
	}
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedCreateCmd)
	output, runError := runWithInput(t, mock, "", withoutCredential(managedCreateArgs("--provider", "ankracloud_k8s", "--dev-cluster"))...)
	if runError != nil {
		t.Fatalf("Ankra Cloud without a credential failed: %v\noutput: %s", runError, output)
	}
	if mock.createRequests[0].CredentialID != "" {
		t.Fatalf("credential = %q, want it omitted so the built-in credential applies", mock.createRequests[0].CredentialID)
	}
	encoded, _ := json.Marshal(mock.createRequests[0])
	if strings.Contains(string(encoded), "credential_id") {
		t.Fatalf("an empty credential_id was sent: %s", encoded)
	}

	other := &managedClusterMock{}
	resetConfirmFlag(t, managedCreateCmd)
	if _, runError := runWithInput(t, other, "", withoutCredential(managedCreateArgs("--provider", "doks"))...); runError == nil ||
		!strings.Contains(runError.Error(), "--credential-id is required") {
		t.Fatalf("DigitalOcean without a credential = %v", runError)
	}
	if len(other.createRequests) != 0 {
		t.Fatal("a create without a credential reached the API")
	}
}
