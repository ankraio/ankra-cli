package cmd

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

type ankraCloudClusterMock struct {
	createRequests    []client.CreateAnkraCloudClusterRequest
	preflightRequests []client.CreateAnkraCloudClusterRequest
	preflightResult   client.AnkraCloudPreflightResult
	catalogCalls      []string
	catalogResult     client.AnkraCloudCatalogResult
	stopClusterID     string
	startScope        string
	deprovisionedID   string
	deprovisionForce  bool
}

func (mock *ankraCloudClusterMock) CreateAnkraCloudCluster(request client.CreateAnkraCloudClusterRequest) (*client.CreateAnkraCloudClusterResponse, error) {
	mock.createRequests = append(mock.createRequests, request)
	return &client.CreateAnkraCloudClusterResponse{ClusterID: testClusterID, Name: request.Name}, nil
}

func (mock *ankraCloudClusterMock) PreflightAnkraCloudCluster(request client.CreateAnkraCloudClusterRequest) (*client.AnkraCloudPreflightResult, error) {
	mock.preflightRequests = append(mock.preflightRequests, request)
	return &mock.preflightResult, nil
}

func (mock *ankraCloudClusterMock) StopAnkraCloudCluster(clusterID string, options client.StopClusterOptions) (*client.ProviderStopClusterResponse, error) {
	mock.stopClusterID = clusterID
	return &client.ProviderStopClusterResponse{Success: true, ClusterID: clusterID}, nil
}

func (mock *ankraCloudClusterMock) StartAnkraCloudCluster(clusterID string, options client.StartClusterOptions) (*client.ProviderStartClusterResult, error) {
	mock.startScope = options.Scope
	return &client.ProviderStartClusterResult{Scope: options.Scope, CreatedOperations: 3}, nil
}

func (mock *ankraCloudClusterMock) DeprovisionAnkraCloudCluster(clusterID string, options client.DeprovisionOptions) (*client.ProviderDeprovisionClusterResponse, error) {
	mock.deprovisionedID = clusterID
	mock.deprovisionForce = options.Force
	return &client.ProviderDeprovisionClusterResponse{ClusterID: clusterID}, nil
}

func (mock *ankraCloudClusterMock) GetAnkraCloudWorkerCount(clusterID string) (*client.WorkerCountResult, error) {
	return &client.WorkerCountResult{WorkerCount: 3, Min: 0, Max: 100}, nil
}

func (mock *ankraCloudClusterMock) GetAnkraCloudK8sVersion(clusterID string) (*client.K8sVersionInfo, error) {
	version := "1.33.1"
	return &client.K8sVersionInfo{CurrentVersion: &version, Distribution: "k3s"}, nil
}

func (mock *ankraCloudClusterMock) recordCatalog(name string) (*client.AnkraCloudCatalogResult, error) {
	mock.catalogCalls = append(mock.catalogCalls, name)
	return &mock.catalogResult, nil
}

func (mock *ankraCloudClusterMock) ListAnkraCloudZones(credentialID string) (*client.AnkraCloudCatalogResult, error) {
	return mock.recordCatalog("zones:" + credentialID)
}

func (mock *ankraCloudClusterMock) ListAnkraCloudPlans(credentialID, zone string) (*client.AnkraCloudCatalogResult, error) {
	if zone != "" {
		return mock.recordCatalog("plans:" + credentialID + ":" + zone)
	}
	return mock.recordCatalog("plans:" + credentialID)
}

func (mock *ankraCloudClusterMock) ListAnkraCloudClusterPlans(clusterID string) (*client.AnkraCloudCatalogResult, error) {
	return mock.recordCatalog("cluster-plans:" + clusterID)
}

func (mock *ankraCloudClusterMock) ListAnkraCloudCPUPools(credentialID, zone string) (*client.AnkraCloudCatalogResult, error) {
	return mock.recordCatalog("cpu-pools:" + credentialID + ":" + zone)
}

func (mock *ankraCloudClusterMock) ListAnkraCloudClusterCPUPools(clusterID string) (*client.AnkraCloudCatalogResult, error) {
	return mock.recordCatalog("cluster-cpu-pools:" + clusterID)
}

func (mock *ankraCloudClusterMock) ListAnkraCloudTemplates(credentialID string) (*client.AnkraCloudCatalogResult, error) {
	return mock.recordCatalog("templates:" + credentialID)
}

func (mock *ankraCloudClusterMock) ListAnkraCloudNetworks(credentialID, zone string) (*client.AnkraCloudCatalogResult, error) {
	return mock.recordCatalog("networks:" + credentialID + ":" + zone)
}

func (mock *ankraCloudClusterMock) ListAnkraCloudPricing(credentialID string) (*client.AnkraCloudCatalogResult, error) {
	return mock.recordCatalog("pricing:" + credentialID)
}

func ankraCloudCatalogFixture() client.AnkraCloudCatalogResult {
	publicIPv4Cents := 300
	levelThree := 3
	hasAVX2 := true
	return client.AnkraCloudCatalogResult{
		CPUPools: []client.AnkraCloudCPUPool{
			{Name: "intel-f6-0123456789", Vendor: "GenuineIntel", Model: "Xeon Gold 6230", X86_64Level: &levelThree, HasAVX2: &hasAVX2, Nodes: 2},
			{Name: "intel-f6-abcdefabcd", Vendor: "GenuineIntel", Model: "Xeon E5-2667 v2", Nodes: 1},
		},
		Zones:                  []client.AnkraCloudZone{{Name: "fi-hel1", Region: "fi", DisplayName: "Helsinki", Country: "FI"}},
		Plans:                  []client.AnkraCloudPlan{{Name: "s-2", Family: "standard", Cores: 2, MemoryMebibytes: 4096, StorageGibibytes: 80, PriceMonthlyCents: 900, Available: true}, {Name: "s-64", Available: false}},
		Templates:              []client.AnkraCloudTemplate{{ID: "debian-13", DisplayName: "Debian 13", OperatingSystem: "debian", Version: "13"}},
		Networks:               []client.AnkraCloudNetwork{{ID: "network-1", Name: "shared", Zone: "fi-hel1", CIDR: "10.0.0.0/16"}},
		StoragePrices:          []client.AnkraCloudStoragePrice{{Tier: "ssd", GBMonthCents: 10}},
		PublicIPv4MonthlyCents: &publicIPv4Cents,
		PricingComplete:        false,
		IncompleteReasons:      []string{"hourly prices"},
	}
}

var ankraCloudRequiredCreateArguments = []string{
	"--name", "prod", "--credential-id", "credential-1", "--ssh-key-credential-id", "ssh-key-1",
	"--zone", "fi-hel1", "--bastion-plan", "s-1", "--control-plane-plan", "s-4", "--worker-plan", "s-8",
}

func runAnkraCloudCommand(t *testing.T, mock any, arguments ...string) (string, error) {
	t.Helper()
	var runError error
	var cobraOutput string
	standardOutput := captureStdout(t, func() {
		cobraOutput, runError = runConfirmCommand(t, mock, "", []*cobra.Command{
			ankraCloudCmd, ankraCloudCreateCmd, ankraCloudPreflightCmd, ankraCloudDeprovisionCmd,
			ankraCloudStopCmd, ankraCloudStartCmd, ankraCloudWorkersCmd, ankraCloudK8sVersionCmd,
			ankraCloudZonesCmd, ankraCloudPlansCmd, ankraCloudCPUPoolsCmd, ankraCloudTemplatesCmd, ankraCloudNetworksCmd, ankraCloudPricingCmd,
			ankraCloudQuotaCmd, ankraCloudQuotaRequestCmd, ankraCloudQuotaRequestsCmd, ankraCloudQuotaRequestWithdrawCmd,
		}, append([]string{"cluster", "ankracloud"}, arguments...)...)
	})
	return standardOutput + cobraOutput, runError
}

func TestAnkraCloudCreateDefaultsToKubeadm(t *testing.T) {
	mock := &ankraCloudClusterMock{}
	output, runError := runAnkraCloudCommand(t, mock, append([]string{"create"}, ankraCloudRequiredCreateArguments...)...)
	if runError != nil {
		t.Fatalf("create: %v\n%s", runError, output)
	}
	if len(mock.createRequests) != 1 {
		t.Fatalf("create calls = %d, want 1", len(mock.createRequests))
	}
	request := mock.createRequests[0]
	if request.Distribution != client.AnkraCloudDistributionKubeadm {
		t.Errorf("distribution = %q, want kubeadm", request.Distribution)
	}
	if request.Name != "prod" || request.Zone != "fi-hel1" || request.BastionPlan != "s-1" || request.ControlPlanePlan != "s-4" || request.WorkerPlan != "s-8" {
		t.Errorf("request = %+v, want the flag values", request)
	}
	if request.WorkerCount != nil || request.IncludeDNS != nil || request.GitopsBranch != nil {
		t.Errorf("request carries unset optional members: %+v", request)
	}
	if request.NetworkMode != "" {
		t.Errorf("network mode = %q, want it empty so the server default applies", request.NetworkMode)
	}
	if !strings.Contains(output, "created successfully") || !strings.Contains(output, testClusterID) {
		t.Errorf("output = %q, want the created cluster", output)
	}
}

func TestAnkraCloudCreateSendsK3sAndOptionalMembers(t *testing.T) {
	mock := &ankraCloudClusterMock{}
	arguments := append([]string{"create"}, ankraCloudRequiredCreateArguments...)
	arguments = append(arguments,
		"--distribution", "K3S", "--worker-count", "0", "--network-ip-range", "10.20.0.0/20",
		"--description", "edge", "--runtime-credential-id", "credential-2", "--kubernetes-version", "1.33.1",
		"--bastion-allowed-ips", "203.0.113.0/24", "--include-dns=false", "--include-networking=false",
		"--gitops-credential-name", "github", "--gitops-repository", "https://github.com/acme/gitops", "--gitops-branch", "main")
	if _, runError := runAnkraCloudCommand(t, mock, arguments...); runError != nil {
		t.Fatalf("create: %v", runError)
	}
	request := mock.createRequests[0]
	if request.Distribution != client.AnkraCloudDistributionK3s {
		t.Errorf("distribution = %q, want k3s", request.Distribution)
	}
	if request.WorkerCount == nil || *request.WorkerCount != 0 {
		t.Errorf("worker count = %v, want an explicit 0", request.WorkerCount)
	}
	if request.NetworkIPRange == nil || *request.NetworkIPRange != "10.20.0.0/20" {
		t.Errorf("network ip range = %v, want 10.20.0.0/20", request.NetworkIPRange)
	}
	if request.IncludeDNS == nil || *request.IncludeDNS || request.IncludeNetworking == nil || *request.IncludeNetworking {
		t.Errorf("include flags = %v/%v, want explicit false", request.IncludeDNS, request.IncludeNetworking)
	}
	if request.GitopsBranch == nil || *request.GitopsBranch != "main" || request.GitopsRepository == nil || request.GitopsCredentialName == nil {
		t.Errorf("gitops members = %+v, want repository, credential and branch", request)
	}
	if request.Description == nil || request.RuntimeCredentialID == nil || request.KubernetesVersion == nil {
		t.Errorf("optional members missing: %+v", request)
	}
	if len(request.BastionAllowedIPs) != 1 || request.BastionAllowedIPs[0] != "203.0.113.0/24" {
		t.Errorf("bastion allowed ips = %v, want [203.0.113.0/24]", request.BastionAllowedIPs)
	}
}

func TestAnkraCloudCreateRefusesUnknownDistribution(t *testing.T) {
	mock := &ankraCloudClusterMock{}
	_, runError := runAnkraCloudCommand(t, mock, append([]string{"create", "--distribution", "rke2"}, ankraCloudRequiredCreateArguments...)...)
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "kubeadm, k3s") {
		t.Fatalf("error = %v, want a usage error naming kubeadm, k3s", runError)
	}
	if len(mock.createRequests) != 0 {
		t.Errorf("create calls = %d, want 0", len(mock.createRequests))
	}
}

// A zone without public IPv4 (the preflight answers "create the cluster with
// network_mode ipv6_only") needs the mode passed through on both create and
// preflight; the value is normalised so IPV6_ONLY is not refused.
func TestAnkraCloudCreateAndPreflightSendNetworkMode(t *testing.T) {
	for _, testCase := range []struct {
		flagValue string
		want      string
	}{
		{flagValue: "ipv6_only", want: client.AnkraCloudNetworkModeIPv6Only},
		{flagValue: " IPv4_NAT ", want: client.AnkraCloudNetworkModeIPv4NAT},
	} {
		mock := &ankraCloudClusterMock{preflightResult: client.AnkraCloudPreflightResult{CanProceed: true}}
		createArguments := append([]string{"create", "--network-mode", testCase.flagValue}, ankraCloudRequiredCreateArguments...)
		if _, runError := runAnkraCloudCommand(t, mock, createArguments...); runError != nil {
			t.Fatalf("create --network-mode %q: %v", testCase.flagValue, runError)
		}
		preflightArguments := append([]string{"preflight", "--network-mode", testCase.flagValue}, ankraCloudRequiredCreateArguments...)
		if _, runError := runAnkraCloudCommand(t, mock, preflightArguments...); runError != nil {
			t.Fatalf("preflight --network-mode %q: %v", testCase.flagValue, runError)
		}
		if len(mock.createRequests) != 1 || mock.createRequests[0].NetworkMode != testCase.want {
			t.Errorf("create requests = %+v, want one with network mode %q", mock.createRequests, testCase.want)
		}
		if len(mock.preflightRequests) != 1 || mock.preflightRequests[0].NetworkMode != testCase.want {
			t.Errorf("preflight requests = %+v, want one with network mode %q", mock.preflightRequests, testCase.want)
		}
	}
}

func TestAnkraCloudCreateAndPreflightRefuseUnknownNetworkMode(t *testing.T) {
	mock := &ankraCloudClusterMock{}
	for _, verb := range []string{"create", "preflight"} {
		_, runError := runAnkraCloudCommand(t, mock, append([]string{verb, "--network-mode", "dual_stack"}, ankraCloudRequiredCreateArguments...)...)
		if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), `--network-mode "dual_stack"`) || !strings.Contains(runError.Error(), "ipv4_nat, ipv6_only") {
			t.Fatalf("%s: error = %v, want a usage error naming the value and ipv4_nat, ipv6_only", verb, runError)
		}
	}
	if len(mock.createRequests) != 0 || len(mock.preflightRequests) != 0 {
		t.Errorf("requests sent with an invalid network mode: create %d, preflight %d", len(mock.createRequests), len(mock.preflightRequests))
	}
}

func TestAnkraCloudCreateRefusesNetworkAndRangeTogether(t *testing.T) {
	mock := &ankraCloudClusterMock{}
	arguments := append([]string{"create", "--private-network-id", "network-1", "--network-ip-range", "10.20.0.0/20"}, ankraCloudRequiredCreateArguments...)
	if _, runError := runAnkraCloudCommand(t, mock, arguments...); exitCodeFor(runError) != exitUsage {
		t.Fatalf("error = %v, want a usage error", runError)
	}
	if len(mock.createRequests) != 0 {
		t.Errorf("create calls = %d, want 0", len(mock.createRequests))
	}
}

func TestAnkraCloudCreateStructuredOutput(t *testing.T) {
	mock := &ankraCloudClusterMock{}
	output, runError := runAnkraCloudCommand(t, mock, append([]string{"create", "-o", "json"}, ankraCloudRequiredCreateArguments...)...)
	if runError != nil {
		t.Fatalf("create: %v", runError)
	}
	var decoded client.CreateAnkraCloudClusterResponse
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil || decoded.ClusterID != testClusterID {
		t.Fatalf("output %q is not the JSON response: %v", output, decodeError)
	}
}

// A bad -o used to be rejected after the create or deprovision had already
// gone out, so the error read as a failed write while the write happened.
func TestAnkraCloudRefusesABadOutputFormatBeforeWriting(t *testing.T) {
	mock := &ankraCloudClusterMock{}
	_, createError := runAnkraCloudCommand(t, mock, append([]string{"create", "-o", "jsno"}, ankraCloudRequiredCreateArguments...)...)
	if exitCodeFor(createError) != exitUsage {
		t.Errorf("create -o jsno: error = %v, want a usage error", createError)
	}
	if len(mock.createRequests) != 0 {
		t.Errorf("create calls = %d, want 0: the format must be refused before the create", len(mock.createRequests))
	}
	_, deprovisionError := runAnkraCloudCommand(t, mock, "deprovision", testClusterID, "--yes", "-o", "jsno")
	if exitCodeFor(deprovisionError) != exitUsage {
		t.Errorf("deprovision -o jsno: error = %v, want a usage error", deprovisionError)
	}
	if mock.deprovisionedID != "" {
		t.Errorf("deprovisioned %q: the format must be refused before anything is deleted", mock.deprovisionedID)
	}
}

func TestAnkraCloudPreflightPassesAndFails(t *testing.T) {
	passing := &ankraCloudClusterMock{preflightResult: client.AnkraCloudPreflightResult{
		CanProceed: true,
		Items:      []client.AnkraCloudPreflightItem{{Check: "zone", Status: "pass", Message: "fi-hel1"}},
	}}
	output, runError := runAnkraCloudCommand(t, passing, append([]string{"preflight"}, ankraCloudRequiredCreateArguments...)...)
	if runError != nil {
		t.Fatalf("passing preflight: %v", runError)
	}
	if !strings.Contains(output, "Preflight passed") || len(passing.preflightRequests) != 1 {
		t.Errorf("output = %q, want the passing verdict", output)
	}

	failing := &ankraCloudClusterMock{preflightResult: client.AnkraCloudPreflightResult{
		Items: []client.AnkraCloudPreflightItem{{Check: "plan", Status: "fail", Message: "s-4 unavailable"}},
	}}
	output, runError = runAnkraCloudCommand(t, failing, append([]string{"preflight"}, ankraCloudRequiredCreateArguments...)...)
	if runError == nil || !strings.Contains(output, "s-4 unavailable") {
		t.Fatalf("failing preflight: error %v, output %q; want an error and the failing check", runError, output)
	}
	if len(failing.createRequests) != 0 {
		t.Errorf("preflight created a cluster")
	}

	noRoom := &ankraCloudClusterMock{preflightResult: client.AnkraCloudPreflightResult{
		Items: []client.AnkraCloudPreflightItem{
			{Check: "plan", Status: "pass", Message: "premium-16c-64g is sold"},
			{Check: "capacity", Status: "fail", Message: "Ankra Cloud cannot place a new premium-16c-64g server in zone se-sto1 now (control plane)"},
		},
	}}
	output, runError = runAnkraCloudCommand(t, noRoom, append([]string{"preflight"}, ankraCloudRequiredCreateArguments...)...)
	if runError == nil || !strings.Contains(output, "capacity") || !strings.Contains(output, "cannot place a new premium-16c-64g") {
		t.Fatalf("no-room preflight: error %v, output %q; want an error and the capacity check", runError, output)
	}
}

func TestAnkraCloudLifecycleCommands(t *testing.T) {
	mock := &ankraCloudClusterMock{}
	output, runError := runAnkraCloudCommand(t, mock, "stop", testClusterID)
	if runError != nil || mock.stopClusterID != testClusterID || !strings.Contains(output, "Ankra Cloud cluster stop initiated") {
		t.Fatalf("stop: error %v, cluster %q, output %q", runError, mock.stopClusterID, output)
	}

	output, runError = runAnkraCloudCommand(t, mock, "start", testClusterID, "--scope", "control_plane")
	if runError != nil || mock.startScope != "control_plane" || !strings.Contains(output, "Ankra Cloud cluster start initiated") {
		t.Fatalf("start: error %v, scope %q, output %q", runError, mock.startScope, output)
	}

	if _, runError = runAnkraCloudCommand(t, mock, "start", testClusterID, "--scope", "workers"); exitCodeFor(runError) != exitUsage {
		t.Fatalf("start with a bad scope: error %v, want a usage error", runError)
	}

	output, runError = runAnkraCloudCommand(t, mock, "deprovision", testClusterID, "--yes")
	if runError != nil || mock.deprovisionedID != testClusterID || !strings.Contains(output, "deprovision initiated") {
		t.Fatalf("deprovision: error %v, cluster %q, output %q", runError, mock.deprovisionedID, output)
	}

	output, runError = runAnkraCloudCommand(t, mock, "workers", testClusterID)
	if runError != nil || !strings.Contains(output, "Worker Count: 3") {
		t.Fatalf("workers: error %v, output %q", runError, output)
	}

	output, runError = runAnkraCloudCommand(t, mock, "k8s-version", testClusterID)
	if runError != nil || !strings.Contains(output, "1.33.1") || !strings.Contains(output, "k3s") {
		t.Fatalf("k8s-version: error %v, output %q", runError, output)
	}
}

func TestAnkraCloudCatalogCommands(t *testing.T) {
	testCases := []struct {
		arguments        []string
		expectedCall     string
		expectedFragment string
	}{
		{[]string{"zones", "--credential-id", "credential-1"}, "zones:credential-1", "Helsinki"},
		{[]string{"plans", "--credential-id", "credential-1"}, "plans:credential-1", "9.00 EUR"},
		{[]string{"plans", "--cluster", testClusterID}, "cluster-plans:" + testClusterID, "s-64"},
		{[]string{"cpu-pools", "--credential-id", "credential-1", "--zone", "se-sto1"}, "cpu-pools:credential-1:se-sto1", "Xeon Gold 6230"},
		{[]string{"cpu-pools", "--cluster", testClusterID}, "cluster-cpu-pools:" + testClusterID, "intel-f6-abcdefabcd"},
		{[]string{"templates", "--credential-id", "credential-1"}, "templates:credential-1", "Debian 13"},
		{[]string{"networks", "--credential-id", "credential-1", "--zone", "fi-hel1"}, "networks:credential-1:fi-hel1", "10.0.0.0/16"},
		{[]string{"pricing", "--credential-id", "credential-1"}, "pricing:credential-1", "3.00 EUR"},
	}
	for _, testCase := range testCases {
		t.Run(strings.Join(testCase.arguments[:2], " "), func(t *testing.T) {
			mock := &ankraCloudClusterMock{catalogResult: ankraCloudCatalogFixture()}
			output, runError := runAnkraCloudCommand(t, mock, testCase.arguments...)
			if runError != nil {
				t.Fatalf("%v: %v", testCase.arguments, runError)
			}
			if len(mock.catalogCalls) != 1 || mock.catalogCalls[0] != testCase.expectedCall {
				t.Errorf("catalog calls = %v, want [%s]", mock.catalogCalls, testCase.expectedCall)
			}
			if !strings.Contains(output, testCase.expectedFragment) {
				t.Errorf("output = %q, want it to contain %q", output, testCase.expectedFragment)
			}
		})
	}
}

func TestAnkraCloudCatalogsReportEmptyResults(t *testing.T) {
	for _, catalog := range []string{"zones", "plans", "templates", "networks"} {
		t.Run(catalog, func(t *testing.T) {
			mock := &ankraCloudClusterMock{}
			output, runError := runAnkraCloudCommand(t, mock, catalog, "--credential-id", "credential-1")
			if runError != nil {
				t.Fatalf("%s: %v", catalog, runError)
			}
			if !strings.Contains(output, "No ") {
				t.Errorf("output = %q, want the empty-catalog message", output)
			}
		})
	}
}

func TestAnkraCloudCatalogStructuredOutput(t *testing.T) {
	mock := &ankraCloudClusterMock{catalogResult: ankraCloudCatalogFixture()}
	output, runError := runAnkraCloudCommand(t, mock, "zones", "--credential-id", "credential-1", "-o", "json")
	if runError != nil {
		t.Fatalf("zones: %v", runError)
	}
	var decoded client.AnkraCloudCatalogResult
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil || len(decoded.Zones) != 1 {
		t.Fatalf("output %q is not the JSON catalog: %v", output, decodeError)
	}
}

// Both sources, or a zone's room for a cluster's plans, is a usage error
// before anything is read.
func TestAnkraCloudPlansRefusesBothSources(t *testing.T) {
	for _, arguments := range [][]string{
		{"plans", "--credential-id", "credential-1", "--cluster", testClusterID},
		{"plans", "--cluster", testClusterID, "--zone", "se-sto1"},
	} {
		mock := &ankraCloudClusterMock{}
		if _, runError := runAnkraCloudCommand(t, mock, arguments...); exitCodeFor(runError) != exitUsage {
			t.Errorf("%v: error %v, want a usage error", arguments, runError)
		}
		if len(mock.catalogCalls) != 0 {
			t.Errorf("%v: catalog calls = %v, want none", arguments, mock.catalogCalls)
		}
	}
}

// Without --credential-id every catalog reads under the organisation's
// built-in Ankra Cloud credential, as create does: the request names no
// credential and the platform picks the built-in one (ankra-ujbj6s.22).
func TestAnkraCloudCatalogsDefaultToTheBuiltInCredential(t *testing.T) {
	testCases := []struct {
		arguments    []string
		expectedCall string
	}{
		{[]string{"zones"}, "zones:"},
		{[]string{"plans"}, "plans:"},
		{[]string{"plans", "--zone", "se-sto1"}, "plans::se-sto1"},
		{[]string{"cpu-pools", "--zone", "se-sto1"}, "cpu-pools::se-sto1"},
		{[]string{"templates"}, "templates:"},
		{[]string{"networks"}, "networks::"},
		{[]string{"pricing"}, "pricing:"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.arguments[0], func(t *testing.T) {
			mock := &ankraCloudClusterMock{catalogResult: ankraCloudCatalogFixture()}
			output, runError := runAnkraCloudCommand(t, mock, testCase.arguments...)
			if runError != nil {
				t.Fatalf("%v: %v\n%s", testCase.arguments, runError, output)
			}
			if len(mock.catalogCalls) != 1 || mock.catalogCalls[0] != testCase.expectedCall {
				t.Errorf("catalog calls = %v, want [%s]", mock.catalogCalls, testCase.expectedCall)
			}
		})
	}
}

type ankraCloudNoBuiltInCredentialMock struct{}

func (mock *ankraCloudNoBuiltInCredentialMock) ListAnkraCloudZones(credentialID string) (*client.AnkraCloudCatalogResult, error) {
	return nil, client.NewUnexpectedResponseError(422, "Field required")
}

// A platform without a built-in Ankra Cloud credential answers 422 for the
// credential_id a catalog read left out; that is said in words, with the flag.
func TestAnkraCloudCatalogExplainsAPlatformWithoutABuiltInCredential(t *testing.T) {
	_, runError := runAnkraCloudCommand(t, &ankraCloudNoBuiltInCredentialMock{}, "zones")
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "no built-in Ankra Cloud credential") ||
		!strings.Contains(runError.Error(), "--credential-id") {
		t.Fatalf("error = %v, want a usage error naming --credential-id", runError)
	}
	_, runError = runAnkraCloudCommand(t, &ankraCloudNoBuiltInCredentialMock{}, "zones", "--credential-id", "credential-1")
	if runError == nil || strings.Contains(runError.Error(), "no built-in") {
		t.Fatalf("error = %v, want the platform's own answer when a credential was named", runError)
	}
}

func TestAnkraCloudStopAndStartStructuredOutput(t *testing.T) {
	mock := &ankraCloudClusterMock{}
	output, runError := runAnkraCloudCommand(t, mock, "stop", testClusterID, "-o", "json")
	if runError != nil {
		t.Fatalf("stop -o json: %v\n%s", runError, output)
	}
	var stopped client.ProviderStopClusterResponse
	if decodeError := json.Unmarshal([]byte(output), &stopped); decodeError != nil || stopped.ClusterID != testClusterID {
		t.Fatalf("stop stdout must be the JSON response: %v\n%s", decodeError, output)
	}
	output, runError = runAnkraCloudCommand(t, mock, "start", testClusterID, "-o", "json")
	if runError != nil {
		t.Fatalf("start -o json: %v\n%s", runError, output)
	}
	var started client.ProviderStartClusterResult
	if decodeError := json.Unmarshal([]byte(output), &started); decodeError != nil || started.CreatedOperations != 3 {
		t.Fatalf("start stdout must be the JSON response: %v\n%s", decodeError, output)
	}
}

func TestAnkraCloudPlansInAZoneShowTheRoomAndWhyNot(t *testing.T) {
	fixture := client.AnkraCloudCatalogResult{
		AvailabilityZone: "se-sto1",
		PricingComplete:  true,
		Plans: []client.AnkraCloudPlan{
			{Name: "starter-2c-4g", Available: true, AvailabilityStatus: "available"},
			{Name: "premium-16c-64g", Available: false, AvailabilityStatus: "unavailable", UnavailableReason: "no_capacity",
				AvailabilityDetail: "No host in the zone has room for this plan now."},
			{Name: "premium-2c-4g", Available: false, AvailabilityStatus: "unavailable", UnavailableReason: "withdrawn"},
			{Name: "cloud-native-8c-32g", Available: true, AvailabilityStatus: "unknown",
				AvailabilityDetail: "Ankra Cloud did not say whether zone se-sto1 has room for plan cloud-native-8c-32g"},
		},
	}
	mock := &ankraCloudClusterMock{catalogResult: fixture}
	stderr := captureStderr(t, func() {
		output, runError := runAnkraCloudCommand(t, mock, "plans", "--credential-id", "credential-1", "--zone", "se-sto1")
		if runError != nil {
			t.Fatalf("plans --zone: %v", runError)
		}
		if len(mock.catalogCalls) != 1 || mock.catalogCalls[0] != "plans:credential-1:se-sto1" {
			t.Errorf("catalog calls = %v, want the plans read for se-sto1", mock.catalogCalls)
		}
		expectedCells := map[string]string{
			"starter-2c-4g":       "yes",
			"premium-16c-64g":     "no (no room)",
			"premium-2c-4g":       "no (withdrawn)",
			"cloud-native-8c-32g": "unknown",
		}
		for _, line := range strings.Split(output, "\n") {
			for plan, cell := range expectedCells {
				if strings.Contains(line, " "+plan+" ") && !strings.Contains(line, cell) {
					t.Errorf("%s line = %q, want %q", plan, line, cell)
				}
			}
		}
	})
	if !strings.Contains(stderr, "room in se-sto1") || !strings.Contains(stderr, "did not say whether zone se-sto1") {
		t.Errorf("stderr = %q, want the zone the room was read for and why one was unknown", stderr)
	}
}

func TestAnkraCloudCPUPoolsShowsTheLevelAndAnUnknownOne(t *testing.T) {
	mock := &ankraCloudClusterMock{catalogResult: ankraCloudCatalogFixture()}
	output, runError := runAnkraCloudCommand(t, mock, "cpu-pools", "--cluster", testClusterID)
	if runError != nil {
		t.Fatalf("cpu-pools: %v", runError)
	}
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "intel-f6-0123456789") && (!strings.Contains(line, "v3") || !strings.Contains(line, "yes")) {
			t.Errorf("level-3 pool line = %q, want v3 and AVX2 yes", line)
		}
		if strings.Contains(line, "intel-f6-abcdefabcd") && !strings.Contains(line, "unknown") {
			t.Errorf("unreported pool line = %q, want unknown rather than a low level", line)
		}
	}
}

func TestAnkraCloudCPUPoolsRefusesAmbiguousSources(t *testing.T) {
	for _, arguments := range [][]string{
		{"cpu-pools"},
		{"cpu-pools", "--credential-id", "credential-1"},
		{"cpu-pools", "--credential-id", "credential-1", "--cluster", testClusterID},
		{"cpu-pools", "--cluster", testClusterID, "--zone", "se-sto1"},
	} {
		mock := &ankraCloudClusterMock{}
		if _, runError := runAnkraCloudCommand(t, mock, arguments...); exitCodeFor(runError) != exitUsage {
			t.Errorf("%v: error %v, want a usage error", arguments, runError)
		}
		if len(mock.catalogCalls) != 0 {
			t.Errorf("%v: catalog calls = %v, want none", arguments, mock.catalogCalls)
		}
	}
}

type ankraCloudFailingMock struct {
}

func (mock *ankraCloudFailingMock) CreateAnkraCloudCluster(request client.CreateAnkraCloudClusterRequest) (*client.CreateAnkraCloudClusterResponse, error) {
	return nil, errors.New("zone fi-hel9 does not exist")
}

func (mock *ankraCloudFailingMock) ListAnkraCloudZones(credentialID string) (*client.AnkraCloudCatalogResult, error) {
	return nil, errors.New("Ankra Cloud is temporarily unavailable")
}

func TestAnkraCloudCommandsWrapAPIErrors(t *testing.T) {
	mock := &ankraCloudFailingMock{}
	if _, runError := runAnkraCloudCommand(t, mock, append([]string{"create"}, ankraCloudRequiredCreateArguments...)...); runError == nil ||
		!strings.Contains(runError.Error(), "creating Ankra Cloud cluster") {
		t.Errorf("create error = %v, want it wrapped", runError)
	}
	if _, runError := runAnkraCloudCommand(t, mock, "zones", "--credential-id", "credential-1"); runError == nil ||
		!strings.Contains(runError.Error(), "listing Ankra Cloud zones") {
		t.Errorf("zones error = %v, want it wrapped", runError)
	}
}

func TestAnkraCloudIsWiredIntoTheSharedProviderSwitches(t *testing.T) {
	setMockClient(t, &ankraCloudClusterMock{})
	if nodeGroupCallsFor("ankracloud").list == nil {
		t.Error("node groups do not dispatch ankracloud")
	}
	if sshKeysGetForKind("ankracloud") == nil {
		t.Error("ssh keys do not dispatch ankracloud")
	}
	if _, isSupported := scaleFunctionForKind("ankracloud"); !isSupported {
		t.Error("worker scaling does not dispatch ankracloud")
	}
	if _, isSupported := upgradeFunctionForKind("ankracloud"); !isSupported {
		t.Error("Kubernetes upgrades do not dispatch ankracloud")
	}
	if !volumeDeletingKinds[cloudClusterKindAnkraCloud] {
		t.Error("ankracloud deprovision does not name its volumes first")
	}
	for _, subcommand := range []string{"nodes", "bastion", "control-plane"} {
		if found, _, findError := ankraCloudCmd.Find([]string{subcommand}); findError != nil || found == ankraCloudCmd {
			t.Errorf("ankra cluster ankracloud %s is not registered", subcommand)
		}
	}
}

// The platform treats the credential (when it has a built-in Ankra Cloud
// credential) and the SSH key (it generates one) as optional, but the CLI
// required both flags (ankra-v3qdto.6). Left out, neither member is sent,
// and neither is network_mode, so the platform's ipv6_only default applies.
func TestAnkraCloudCreateWithoutCredentialOrSSHKeySendsNeither(t *testing.T) {
	mock := &ankraCloudClusterMock{}
	if output, runError := runAnkraCloudCommand(t, mock, "create", "--name", "prod", "--zone", "fi-hel1",
		"--bastion-plan", "s-1", "--control-plane-plan", "s-4", "--worker-plan", "s-8"); runError != nil {
		t.Fatalf("create: %v\n%s", runError, output)
	}
	if len(mock.createRequests) != 1 {
		t.Fatalf("create calls = %d, want 1", len(mock.createRequests))
	}
	body, marshalError := json.Marshal(mock.createRequests[0])
	if marshalError != nil {
		t.Fatalf("marshal: %v", marshalError)
	}
	for _, member := range []string{`"credential_id"`, `"ssh_key_credential_id"`, `"network_mode"`} {
		if strings.Contains(string(body), member) {
			t.Errorf("body sends %s although the flag was not given: %s", member, body)
		}
	}
}

// --force reached neither the Scaleway nor the Ankra Cloud deprovision
// subcommand: they had no such flag.
func TestAnkraCloudDeprovisionSendsForce(t *testing.T) {
	mock := &ankraCloudClusterMock{}
	if output, runError := runAnkraCloudCommand(t, mock, "deprovision", testClusterID, "--yes", "--force"); runError != nil {
		t.Fatalf("deprovision --force: %v\n%s", runError, output)
	}
	if !mock.deprovisionForce {
		t.Fatal("--force did not reach the Ankra Cloud deprovision")
	}
}

// --sandbox-nodes puts a labelled group beside the workers, never instead of
// them (ankra-oznf7k.2).
func TestApplyAnkraCloudSandboxNodes(t *testing.T) {
	newCommand := func(test testing.TB, arguments map[string]string) *cobra.Command {
		command := &cobra.Command{}
		command.Flags().Int("sandbox-nodes", 0, "")
		command.Flags().String("sandbox-node-plan", "", "")
		for name, value := range arguments {
			if setError := command.Flags().Set(name, value); setError != nil {
				test.Fatalf("setting %s: %v", name, setError)
			}
		}
		return command
	}
	two := 2
	zero := 0

	request := client.CreateAnkraCloudClusterRequest{WorkerPlan: "cx4", WorkerCount: &two}
	if applyError := applyAnkraCloudSandboxNodes(newCommand(t, map[string]string{"sandbox-nodes": "1"}), &request); applyError != nil {
		t.Fatalf("unexpected error: %v", applyError)
	}
	if len(request.NodeGroups) != 2 || request.WorkerCount != nil || request.WorkerPlan != "" {
		t.Fatalf("request = %+v", request)
	}
	workers, sandbox := request.NodeGroups[0], request.NodeGroups[1]
	if workers.Count != 2 || workers.InstanceType != "cx4" || len(workers.Labels) != 0 {
		t.Fatalf("workers = %+v", workers)
	}
	if sandbox.Name != "sandbox" || sandbox.Count != 1 || sandbox.InstanceType != "cx4" ||
		sandbox.Labels["ankra.cloud/sandbox-runtime"] != "gvisor" {
		t.Fatalf("sandbox = %+v", sandbox)
	}

	namedPlan := client.CreateAnkraCloudClusterRequest{WorkerPlan: "cx4"}
	if applyError := applyAnkraCloudSandboxNodes(newCommand(t, map[string]string{"sandbox-nodes": "1", "sandbox-node-plan": "cx8"}), &namedPlan); applyError != nil {
		t.Fatalf("unexpected error: %v", applyError)
	}
	if namedPlan.NodeGroups[0].Count != ankraCloudDefaultWorkers || namedPlan.NodeGroups[1].InstanceType != "cx8" {
		t.Fatalf("groups = %+v", namedPlan.NodeGroups)
	}

	untouched := client.CreateAnkraCloudClusterRequest{WorkerPlan: "cx4", WorkerCount: &two}
	if applyError := applyAnkraCloudSandboxNodes(newCommand(t, nil), &untouched); applyError != nil || untouched.NodeGroups != nil ||
		untouched.WorkerPlan != "cx4" {
		t.Fatalf("no sandbox asked for must leave the request alone: %+v, %v", untouched, applyError)
	}

	for name, testCase := range map[string]struct {
		arguments map[string]string
		request   client.CreateAnkraCloudClusterRequest
		want      string
	}{
		"only sandbox nodes": {map[string]string{"sandbox-nodes": "1"},
			client.CreateAnkraCloudClusterRequest{WorkerPlan: "cx4", WorkerCount: &zero}, "workers beside it"},
		"no worker plan": {map[string]string{"sandbox-nodes": "1"}, client.CreateAnkraCloudClusterRequest{}, "--worker-plan"},
		"a plan alone":   {map[string]string{"sandbox-node-plan": "cx8"}, client.CreateAnkraCloudClusterRequest{}, "needs --sandbox-nodes"},
		"a negative":     {map[string]string{"sandbox-nodes": "-1"}, client.CreateAnkraCloudClusterRequest{}, "negative"},
		"on k3s": {map[string]string{"sandbox-nodes": "1"},
			client.CreateAnkraCloudClusterRequest{WorkerPlan: "cx4", Distribution: client.AnkraCloudDistributionK3s}, "kubeadm"},
	} {
		t.Run(name, func(subtest *testing.T) {
			applyError := applyAnkraCloudSandboxNodes(newCommand(subtest, testCase.arguments), &testCase.request)
			if applyError == nil || !strings.Contains(applyError.Error(), testCase.want) {
				subtest.Fatalf("error = %v, want it to say %q", applyError, testCase.want)
			}
		})
	}
}

// An unread room reads unknown even when the plan is not marked available:
// absent is never negative.
func TestAnkraCloudPlanAvailabilityNeverReadsAnUnknownRoomAsNo(t *testing.T) {
	cases := []struct {
		plan client.AnkraCloudPlan
		want string
	}{
		{client.AnkraCloudPlan{Available: true}, "yes"},
		{client.AnkraCloudPlan{Available: true, AvailabilityStatus: "available"}, "yes"},
		{client.AnkraCloudPlan{Available: true, AvailabilityStatus: "unknown"}, "unknown"},
		{client.AnkraCloudPlan{Available: false, AvailabilityStatus: "unknown"}, "unknown"},
		{client.AnkraCloudPlan{Available: false, AvailabilityStatus: "unavailable", UnavailableReason: "no_capacity"}, "no (no room)"},
		{client.AnkraCloudPlan{Available: false, AvailabilityStatus: "unavailable", UnavailableReason: "sold_out"}, "no (sold out)"},
		{client.AnkraCloudPlan{Available: false, UnavailableReason: "withdrawn"}, "no (withdrawn)"},
		{client.AnkraCloudPlan{Available: false}, "no"},
	}
	for _, tc := range cases {
		if got := ankraCloudPlanAvailability(tc.plan); got != tc.want {
			t.Errorf("ankraCloudPlanAvailability(%+v) = %q, want %q", tc.plan, got, tc.want)
		}
	}
}

// The room note lists each distinct reason for an unknown room once, and
// caps the list: the table already marks every plan.
func TestAnkraCloudRoomNoteListsEachUnknownReasonOnce(t *testing.T) {
	result := &client.AnkraCloudCatalogResult{AvailabilityZone: "se-sto1", Plans: []client.AnkraCloudPlan{
		{Name: "a", Available: true, AvailabilityStatus: "unknown", AvailabilityDetail: "Ankra Cloud did not say whether zone se-sto1 has room for plan a"},
		{Name: "b", Available: true, AvailabilityStatus: "unknown", AvailabilityDetail: "Ankra Cloud did not say whether zone se-sto1 has room for plan b"},
		{Name: "b2", Available: true, AvailabilityStatus: "unknown", AvailabilityDetail: "Ankra Cloud did not say whether zone se-sto1 has room for plan b"},
		{Name: "c", Available: true, AvailabilityStatus: "available"},
	}}
	stderr := captureStderr(t, func() { printAnkraCloudRoomNote(result) })
	for _, plan := range []string{"plan a", "plan b"} {
		if strings.Count(stderr, "has room for "+plan) != 1 {
			t.Errorf("note should name %s once:\n%s", plan, stderr)
		}
	}
	for _, name := range []string{"d", "e", "f"} {
		result.Plans = append(result.Plans, client.AnkraCloudPlan{Name: name, Available: true, AvailabilityStatus: "unknown",
			AvailabilityDetail: "Ankra Cloud did not say whether zone se-sto1 has room for plan " + name})
	}
	stderr = captureStderr(t, func() { printAnkraCloudRoomNote(result) })
	if strings.Count(stderr, "Room unknown: ") != ankraCloudRoomNoteReasons || !strings.Contains(stderr, "and 2 more reasons") {
		t.Errorf("note should list %d reasons and count the rest:\n%s", ankraCloudRoomNoteReasons, stderr)
	}
}
