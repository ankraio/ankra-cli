package cmd

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"ankra/internal/client"
)

// transIPManagedMock records the day-2 managed calls a TransIP cluster
// takes, with the provider each one named.
type transIPManagedMock struct {
	calls         []string
	discoverError error
	importError   error
}

func (m *transIPManagedMock) ScaleManagedNodePool(provider client.ManagedK8sProvider, clusterID, nodePoolName string, count int) (*client.ScaleManagedNodePoolResponse, error) {
	m.calls = append(m.calls, fmt.Sprintf("scale %s %s %s %d", provider, clusterID, nodePoolName, count))
	return &client.ScaleManagedNodePoolResponse{ClusterID: clusterID, NodePoolName: nodePoolName, Count: count}, nil
}

func (m *transIPManagedMock) UpgradeManagedK8sVersion(provider client.ManagedK8sProvider, clusterID, version string) (*client.UpgradeManagedK8sVersionResponse, error) {
	m.calls = append(m.calls, fmt.Sprintf("upgrade %s %s %s", provider, clusterID, version))
	return &client.UpgradeManagedK8sVersionResponse{ClusterID: clusterID, Version: version, OperationID: "operation-1"}, nil
}

func (m *transIPManagedMock) DeprovisionManagedCluster(provider client.ManagedK8sProvider, clusterID string, force bool) (*client.DeprovisionManagedClusterResponse, error) {
	m.calls = append(m.calls, fmt.Sprintf("delete %s %s force=%t", provider, clusterID, force))
	return &client.DeprovisionManagedClusterResponse{Success: true, ClusterID: clusterID}, nil
}

func (m *transIPManagedMock) DisconnectManagedCluster(provider client.ManagedK8sProvider, clusterID string, force bool) (*client.DeprovisionManagedClusterResponse, error) {
	m.calls = append(m.calls, fmt.Sprintf("disconnect %s %s force=%t", provider, clusterID, force))
	return &client.DeprovisionManagedClusterResponse{Success: true, ClusterID: clusterID}, nil
}

func (m *transIPManagedMock) DiscoverManagedClusters(provider client.ManagedK8sProvider, credentialID string) (*client.DiscoverManagedClustersResponse, error) {
	m.calls = append(m.calls, fmt.Sprintf("discover %s %s", provider, credentialID))
	if m.discoverError != nil {
		return nil, m.discoverError
	}
	return &client.DiscoverManagedClustersResponse{Clusters: []client.DiscoveredManagedCluster{
		{ProviderClusterID: "k8s-ams0-1", Name: "k8s-ams0-1", Location: "ams0", Status: "running", NodeCount: 2},
	}}, nil
}

func (m *transIPManagedMock) ImportManagedCluster(provider client.ManagedK8sProvider, request client.ImportManagedClusterRequest) (*client.ImportManagedClusterResponse, error) {
	m.calls = append(m.calls, fmt.Sprintf("import %s %s %s", provider, request.CredentialID, request.ProviderClusterID))
	if m.importError != nil {
		return nil, m.importError
	}
	return &client.ImportManagedClusterResponse{}, nil
}

func transIPCreateArgs(extra ...string) []string {
	return managedCreateArgs(append([]string{"--provider", "transip", "--location", "ams0", "--node-pool-size", "node-k2"}, extra...)...)
}

func TestManagedCreate_TransIPSendsTheZonesAndNoProviderBlock(t *testing.T) {
	resetManagedFlags(t)
	t.Cleanup(func() { resetManagedFlags(t) })
	mock := &managedClusterMock{}
	output, runError := runWithInput(t, mock, "", transIPCreateArgs(
		"--node-pool-count", "3", "--zone", "rtm0", "--kubernetes-version", "1.37.2",
		"--autoscaling", "--autoscaling-min", "2", "--autoscaling-max", "6")...)
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, output)
	}
	if mock.createProvider != client.ManagedK8sProviderTransIP {
		t.Errorf("provider = %q, want transip", mock.createProvider)
	}
	request := mock.createRequests[0]
	if request.CredentialID != "cred-1" || request.Location != "ams0" ||
		request.KubernetesVersion == nil || *request.KubernetesVersion != "1.37.2" {
		t.Errorf("request = %+v, want credential cred-1, location ams0 and version 1.37.2", request)
	}
	pool := request.NodePools[0]
	if pool.Name != "workers" || pool.Size != "node-k2" || pool.Count != 3 {
		t.Errorf("pool = %+v, want workers of 3 node-k2", pool)
	}
	if pool.Zone == nil || *pool.Zone != "rtm0" {
		t.Errorf("pool zone = %v, want rtm0", pool.Zone)
	}
	if pool.Autoscaling == nil || !pool.Autoscaling.Enabled || pool.Autoscaling.MinCount != 2 || pool.Autoscaling.MaxCount != 6 {
		t.Errorf("autoscaling = %+v, want 2 to 6", pool.Autoscaling)
	}
	if pool.RootVolumeType != nil || pool.RootVolumeSizeGB != nil || pool.Spot != nil {
		t.Errorf("pool placement = %+v, want the zone alone", pool.ManagedNodePoolPlacement)
	}
	encoded, _ := json.Marshal(request)
	for _, absent := range []string{`"kapsule"`, `"ankracloud_k8s"`, `"aks"`, `"cni"`, `"uks"`} {
		if strings.Contains(string(encoded), absent) {
			t.Errorf("the TransIP create carries %s: %s", absent, encoded)
		}
	}
}

func TestManagedCreate_TransIPPoolWithoutZoneTakesTheLocation(t *testing.T) {
	resetManagedFlags(t)
	t.Cleanup(func() { resetManagedFlags(t) })
	mock := &managedClusterMock{}
	if _, runError := runWithInput(t, mock, "", transIPCreateArgs()...); runError != nil {
		t.Fatalf("execute failed: %v", runError)
	}
	if zone := mock.createRequests[0].NodePools[0].Zone; zone != nil {
		t.Errorf("pool zone = %q, want it omitted so the pool takes --location", *zone)
	}
}

func TestManagedCreate_TransIPRefusesWhatTransIPDoesNotTake(t *testing.T) {
	testCases := []struct {
		name        string
		extra       []string
		wantMessage string
	}{
		{name: "two zones", extra: []string{"--zone", "ams0,rtm0"}, wantMessage: "one availability zone"},
		{name: "blank zone", extra: []string{"--zone", " "}, wantMessage: "one availability zone"},
		{name: "disk type", extra: []string{"--os-disk-type", "Managed"}, wantMessage: "--os-disk-type is only supported with --provider aks"},
		{name: "disk size", extra: []string{"--os-disk-size-gb", "64"}, wantMessage: "--os-disk-size-gb is only supported with --provider aks"},
		{name: "aks option", extra: []string{"--sku-tier", "Standard"}, wantMessage: "--sku-tier is only supported with --provider aks"},
		{name: "private network", extra: []string{"--private-network-id", "pn-1"}, wantMessage: "--private-network-id is only supported"},
		{name: "dev cluster", extra: []string{"--dev-cluster"}, wantMessage: "--dev-cluster is only supported with --provider ankracloud_k8s"},
		{name: "control plane", extra: []string{"--control-plane", "development"}, wantMessage: "--control-plane is only supported with --provider ankracloud_k8s"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			resetManagedFlags(t)
			t.Cleanup(func() { resetManagedFlags(t) })
			mock := &managedClusterMock{}
			_, runError := runWithInput(t, mock, "", transIPCreateArgs(testCase.extra...)...)
			if exitCodeFor(runError) != exitUsage {
				t.Fatalf("error = %v, want a usage error", runError)
			}
			if !strings.Contains(runError.Error(), testCase.wantMessage) {
				t.Errorf("error = %q, want it to say %q", runError.Error(), testCase.wantMessage)
			}
			if len(mock.createRequests) != 0 {
				t.Errorf("create calls = %d, want 0", len(mock.createRequests))
			}
		})
	}
}

func TestManagedCreate_TransIPNeedsACredential(t *testing.T) {
	resetManagedFlags(t)
	t.Cleanup(func() { resetManagedFlags(t) })
	mock := &managedClusterMock{}
	_, runError := runWithInput(t, mock, "", transIPCreateArgs("--credential-id", "")...)
	if runError == nil || !strings.Contains(runError.Error(), "--credential-id is required with --provider transip") {
		t.Fatalf("error = %v, want the credential to be required", runError)
	}
	if len(mock.createRequests) != 0 {
		t.Fatal("a create without a credential reached the API")
	}
}

func TestManagedCreate_TransIPNotFoundSaysTheClosedBeta(t *testing.T) {
	resetManagedFlags(t)
	t.Cleanup(func() { resetManagedFlags(t) })
	mock := &managedClusterMock{createError: client.NewUnexpectedResponseError(404, "Not Found")}
	_, runError := runWithInput(t, mock, "", transIPCreateArgs()...)
	if runError == nil || !strings.Contains(runError.Error(), "closed beta") || !strings.Contains(runError.Error(), "transip_provider") {
		t.Fatalf("error = %v, want the closed-beta reason", runError)
	}
	if exitCodeFor(runError) != exitNotFound {
		t.Errorf("exit = %d, want %d", exitCodeFor(runError), exitNotFound)
	}

	resetManagedFlags(t)
	other := &managedClusterMock{createError: client.NewUnexpectedResponseError(404, "Not Found")}
	_, runError = runWithInput(t, other, "", managedCreateArgs("--provider", "doks")...)
	if runError == nil || strings.Contains(runError.Error(), "closed beta") {
		t.Fatalf("a DigitalOcean 404 = %v, want no TransIP hint", runError)
	}
}

func TestManagedNodePoolAdd_TransIPTakesOneZone(t *testing.T) {
	resetManagedFlags(t)
	t.Cleanup(func() { resetManagedFlags(t) })
	mock := &managedClusterMock{}
	_, runError := runWithInput(t, mock, "",
		"cluster", "managed", "node-pool", "add", testClusterID,
		"--provider", "transip", "--name", "burst", "--size", "node-p4", "--count", "2", "--zone", "rtm0")
	if runError != nil {
		t.Fatalf("execute failed: %v", runError)
	}
	if mock.addPoolProvider != client.ManagedK8sProviderTransIP {
		t.Errorf("provider = %q, want transip", mock.addPoolProvider)
	}
	request := mock.addPoolRequests[0]
	if request.Name != "burst" || request.Size != "node-p4" || request.Count != 2 || request.Zone == nil || *request.Zone != "rtm0" {
		t.Errorf("request = %+v, want burst of 2 node-p4 in rtm0", request)
	}

	resetManagedFlags(t)
	_, runError = runWithInput(t, mock, "",
		"cluster", "managed", "node-pool", "add", testClusterID,
		"--provider", "transip", "--name", "burst", "--size", "node-p4", "--spot")
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--spot is only supported with --provider aks") {
		t.Fatalf("--spot on TransIP = %v, want a usage error", runError)
	}
	if len(mock.addPoolRequests) != 1 {
		t.Errorf("add calls = %d, want the refused one not sent", len(mock.addPoolRequests))
	}
}

// TestManagedNodePoolAdd_TransIPRefusesEveryAKSPlacementFlagButZone walks
// aksPlacementFlags, so a placement flag added for AKS is refused for
// TransIP, not sent and ignored, until TransIP is taught to take it.
func TestManagedNodePoolAdd_TransIPRefusesEveryAKSPlacementFlagButZone(t *testing.T) {
	flagArguments := map[string][]string{
		"os-disk-type":    {"--os-disk-type", "Managed"},
		"os-disk-size-gb": {"--os-disk-size-gb", "64"},
		"spot":            {"--spot"},
		"spot-max-price":  {"--spot-max-price", "0.05"},
	}
	for _, flagName := range aksPlacementFlags {
		if flagName == transIPPlacementFlag {
			continue
		}
		t.Run(flagName, func(t *testing.T) {
			arguments, isKnown := flagArguments[flagName]
			if !isKnown {
				t.Fatalf("no test value for the AKS placement flag --%s: add one here, and refuse it for TransIP or teach TransIP to take it", flagName)
			}
			resetManagedFlags(t)
			t.Cleanup(func() { resetManagedFlags(t) })
			mock := &managedClusterMock{}
			_, runError := runWithInput(t, mock, "", append([]string{
				"cluster", "managed", "node-pool", "add", testClusterID,
				"--provider", "transip", "--name", "burst", "--size", "node-p4",
			}, arguments...)...)
			if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--"+flagName+" is only supported with --provider aks") {
				t.Fatalf("--%s on TransIP = %v, want a usage error naming it", flagName, runError)
			}
			if len(mock.addPoolRequests) != 0 {
				t.Errorf("add calls = %d, want the refused one not sent", len(mock.addPoolRequests))
			}
		})
	}
}

func TestManagedZoneRefusalNamesBothProvidersThatTakeIt(t *testing.T) {
	resetManagedFlags(t)
	t.Cleanup(func() { resetManagedFlags(t) })
	_, runError := runWithInput(t, &managedClusterMock{}, "", managedCreateArgs("--provider", "doks", "--zone", "fra1")...)
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--zone is only supported with --provider aks or transip") {
		t.Fatalf("error = %v, want the zone refusal naming aks and transip", runError)
	}
}

func TestManagedTransIPDayTwoCommandsNameTheProvider(t *testing.T) {
	resetConfirmFlag(t, managedNodePoolScaleCmd, managedUpgradeCmd, managedDeleteCmd, managedDisconnectCmd, managedDiscoverCmd)
	mock := &transIPManagedMock{}
	for _, arguments := range [][]string{
		{"cluster", "managed", "node-pool", "scale", testClusterID, "workers", "--provider", "transip", "--count", "4"},
		{"cluster", "managed", "upgrade", testClusterID, "--provider", "transip", "--version", "1.37.2", "--yes"},
		{"cluster", "managed", "delete", testClusterID, "--provider", "transip", "--yes"},
		{"cluster", "managed", "delete", testClusterID, "--provider", "transip", "--yes", "--force"},
		{"cluster", "managed", "disconnect", testClusterID, "--provider", "transip", "--yes"},
		{"cluster", "managed", "disconnect", testClusterID, "--provider", "transip", "--yes", "--force"},
		{"cluster", "managed", "discover", "--provider", "transip", "--credential-id", "cred-1"},
	} {
		var runError error
		output := captureStdout(t, func() {
			_, runError = runWithInput(t, mock, "", arguments...)
		})
		if runError != nil {
			t.Fatalf("%v: %v\noutput: %s", arguments, runError, output)
		}
	}
	want := []string{
		"scale transip " + testClusterID + " workers 4",
		"upgrade transip " + testClusterID + " 1.37.2",
		"delete transip " + testClusterID + " force=false",
		"delete transip " + testClusterID + " force=true",
		"disconnect transip " + testClusterID + " force=false",
		"disconnect transip " + testClusterID + " force=true",
		"discover transip cred-1",
	}
	if strings.Join(mock.calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls =\n%s\nwant\n%s", strings.Join(mock.calls, "\n"), strings.Join(want, "\n"))
	}
}

func TestManagedDiscover_TransIPNotFoundSaysTheClosedBeta(t *testing.T) {
	resetConfirmFlag(t, managedDiscoverCmd)
	mock := &transIPManagedMock{discoverError: client.NewUnexpectedResponseError(404, "Not Found")}
	_, runError := runWithInput(t, mock, "", "cluster", "managed", "discover", "--provider", "transip", "--credential-id", "cred-1")
	if runError == nil || !strings.Contains(runError.Error(), "closed beta") || exitCodeFor(runError) != exitNotFound {
		t.Fatalf("error = %v (exit %d), want the closed-beta reason with exit %d", runError, exitCodeFor(runError), exitNotFound)
	}
}

func TestManagedImport_TransIPNotFoundSaysTheClosedBeta(t *testing.T) {
	for _, provider := range []string{"transip", "doks"} {
		resetConfirmFlag(t, managedImportCmd)
		mock := &transIPManagedMock{importError: client.NewUnexpectedResponseError(404, "Not Found")}
		_, runError := runWithInput(t, mock, "", "cluster", "managed", "import", "--provider", provider,
			"--credential-id", "cred-1", "--provider-cluster-id", "k8s-ams0-1")
		isHint := runError != nil && strings.Contains(runError.Error(), "closed beta")
		if isHint != (provider == "transip") || exitCodeFor(runError) != exitNotFound {
			t.Fatalf("%s: error = %v (exit %d), want the closed-beta reason only for transip, with exit %d",
				provider, runError, exitCodeFor(runError), exitNotFound)
		}
	}
}
