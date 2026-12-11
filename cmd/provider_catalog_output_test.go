package cmd

// -o json|yaml on the provider catalogs and stop/start (ankra-ujbj6s.10):
// stdout is the platform's answer and nothing else, so an agent reads the
// stop operation id or a storage's shared flag without scraping a table.

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

const providerCatalogOperationID = "5f0c3d6e-2a1b-4c7d-8e9f-0a1b2c3d4e5f"

type providerCatalogOutputMock struct {
	emptyCatalogs bool
}

func providerCatalogCIDR(value string) *string { return &value }

func (mock *providerCatalogOutputMock) ListHetznerLocations(credentialID string) ([]client.HetznerLocation, error) {
	if mock.emptyCatalogs {
		return nil, nil
	}
	return []client.HetznerLocation{{Name: "fsn1", City: "Falkenstein", Country: "DE", NetworkZone: "eu-central"}}, nil
}

func (mock *providerCatalogOutputMock) ListHetznerServerTypes(credentialID, location string) ([]client.HetznerServerType, error) {
	return []client.HetznerServerType{{Name: "cx32", Cores: 4, Available: true}, {Name: "cx52", Cores: 16, Available: false}}, nil
}

func (mock *providerCatalogOutputMock) ListDigitaloceanRegions(credentialID string) ([]client.DigitaloceanRegion, error) {
	return []client.DigitaloceanRegion{{Slug: "ams3", Name: "Amsterdam 3", Available: true}}, nil
}

func (mock *providerCatalogOutputMock) ListDigitaloceanSizes(credentialID, region string) ([]client.DigitaloceanSize, error) {
	return []client.DigitaloceanSize{{Slug: "s-2vcpu-4gb", Vcpus: 2, Available: true}, {Slug: "s-8vcpu-16gb", Vcpus: 8, Available: false}}, nil
}

func (mock *providerCatalogOutputMock) ListProxmoxNodes(credentialID string) ([]client.ProxmoxNode, error) {
	return []client.ProxmoxNode{{Node: "pve1", Status: "online", CPUCount: 32}}, nil
}

func (mock *providerCatalogOutputMock) ListProxmoxStorages(credentialID, node string) ([]client.ProxmoxStorage, error) {
	return []client.ProxmoxStorage{
		{Storage: "ceph-pool", Type: "rbd", Content: []string{"images"}, Active: true, Shared: true},
		{Storage: "local-lvm", Type: "lvmthin", Content: []string{"images", "rootdir"}, Active: true},
	}, nil
}

func (mock *providerCatalogOutputMock) ListProxmoxBridges(credentialID, node string) ([]client.ProxmoxBridge, error) {
	return []client.ProxmoxBridge{
		{Name: "vmbr0", Active: true, CIDR: providerCatalogCIDR("10.0.0.0/24"), Source: client.ProxmoxBridgeSourceHost},
		{Name: "ankranet", Active: true, Source: client.ProxmoxBridgeSourceSDN},
	}, nil
}

func (mock *providerCatalogOutputMock) ListProxmoxTemplates(credentialID, node string) ([]client.ProxmoxTemplate, error) {
	return []client.ProxmoxTemplate{{VMID: 9000, Name: "ankra-ubuntu-24-04", Node: "pve1"}}, nil
}

func (mock *providerCatalogOutputMock) ListProxmoxSizes() ([]client.ProxmoxSize, error) {
	return []client.ProxmoxSize{{Slug: "px-small", VCPUs: 2, MemoryMB: 4096, DiskGB: 40, Available: true}}, nil
}

func (mock *providerCatalogOutputMock) ListMorpheusGroups(credentialID string) ([]client.MorpheusGroup, error) {
	return []client.MorpheusGroup{{ID: 1, Name: "production"}}, nil
}

func (mock *providerCatalogOutputMock) ListMorpheusClouds(credentialID string) ([]client.MorpheusCloud, error) {
	return []client.MorpheusCloud{{ID: 2, Name: "vmware"}}, nil
}

func (mock *providerCatalogOutputMock) ListMorpheusPlans(credentialID string) ([]client.MorpheusPlan, error) {
	return []client.MorpheusPlan{{ID: 3, Name: "4 CPU, 8GB"}}, nil
}

func (mock *providerCatalogOutputMock) ListMorpheusLayouts(credentialID string) ([]client.MorpheusLayout, error) {
	return []client.MorpheusLayout{{ID: 4, Name: "Ubuntu 24.04", InstanceTypeName: "ubuntu"}}, nil
}

func (mock *providerCatalogOutputMock) ListMorpheusNetworks(credentialID string) ([]client.MorpheusNetwork, error) {
	return []client.MorpheusNetwork{{ID: 5, Name: "vlan-100"}}, nil
}

func providerCatalogStopResponse(clusterID string) *client.ProviderStopClusterResponse {
	operationID := providerCatalogOperationID
	return &client.ProviderStopClusterResponse{Success: true, ClusterID: clusterID, OperationID: &operationID}
}

func providerCatalogStartResult(options client.StartClusterOptions) *client.ProviderStartClusterResult {
	return &client.ProviderStartClusterResult{Scope: options.Scope, CreatedOperations: 4}
}

func (mock *providerCatalogOutputMock) StopDigitaloceanCluster(clusterID string, options client.StopClusterOptions) (*client.StopDigitaloceanClusterResponse, error) {
	operationID := providerCatalogOperationID
	return &client.StopDigitaloceanClusterResponse{Success: true, ClusterID: clusterID, OperationID: &operationID}, nil
}

func (mock *providerCatalogOutputMock) StartDigitaloceanCluster(clusterID string, options client.StartClusterOptions) (*client.StartDigitaloceanClusterResult, error) {
	return &client.StartDigitaloceanClusterResult{Scope: options.Scope, CreatedOperations: 4}, nil
}

func (mock *providerCatalogOutputMock) StopUpcloudCluster(clusterID string, options client.StopClusterOptions) (*client.StopUpcloudClusterResponse, error) {
	operationID := providerCatalogOperationID
	return &client.StopUpcloudClusterResponse{Success: true, ClusterID: clusterID, OperationID: &operationID}, nil
}

func (mock *providerCatalogOutputMock) StartUpcloudCluster(clusterID string, options client.StartClusterOptions) (*client.StartUpcloudClusterResult, error) {
	return &client.StartUpcloudClusterResult{Scope: options.Scope, CreatedOperations: 4}, nil
}

func (mock *providerCatalogOutputMock) StopScalewayCluster(clusterID string, options client.StopClusterOptions) (*client.ProviderStopClusterResponse, error) {
	return providerCatalogStopResponse(clusterID), nil
}

func (mock *providerCatalogOutputMock) StartScalewayCluster(clusterID string, options client.StartClusterOptions) (*client.ProviderStartClusterResult, error) {
	return providerCatalogStartResult(options), nil
}

func (mock *providerCatalogOutputMock) StopProxmoxCluster(clusterID string, options client.StopClusterOptions) (*client.ProviderStopClusterResponse, error) {
	return providerCatalogStopResponse(clusterID), nil
}

func (mock *providerCatalogOutputMock) StartProxmoxCluster(clusterID string, options client.StartClusterOptions) (*client.ProviderStartClusterResult, error) {
	return providerCatalogStartResult(options), nil
}

func (mock *providerCatalogOutputMock) StopMorpheusCluster(clusterID string, options client.StopClusterOptions) (*client.ProviderStopClusterResponse, error) {
	return providerCatalogStopResponse(clusterID), nil
}

func (mock *providerCatalogOutputMock) StartMorpheusCluster(clusterID string, options client.StartClusterOptions) (*client.ProviderStartClusterResult, error) {
	return providerCatalogStartResult(options), nil
}

// runProviderCatalogCommand runs `ankra cluster <arguments>` against mock and
// answers stdout and the command's own output separately, so a test can
// hold stdout to being the document alone.
func runProviderCatalogCommand(t *testing.T, mock any, arguments ...string) (string, string, error) {
	t.Helper()
	var runError error
	var cobraOutput string
	standardOutput := captureStdout(t, func() {
		cobraOutput, runError = runConfirmCommand(t, mock, "", []*cobra.Command{
			hetznerLocationsCmd, hetznerServerTypesCmd,
			digitaloceanRegionsCmd, digitaloceanSizesCmd, digitaloceanStopCmd, digitaloceanStartCmd,
			scalewayStopCmd, scalewayStartCmd, upcloudStopCmd, upcloudStartCmd,
			proxmoxHostsCmd, proxmoxStoragesCmd, proxmoxBridgesCmd, proxmoxTemplatesCmd, proxmoxSizesCmd,
			proxmoxStopCmd, proxmoxStartCmd,
			morpheusGroupsCmd, morpheusCloudsCmd, morpheusPlansCmd, morpheusLayoutsCmd, morpheusNetworksCmd,
			morpheusStopCmd, morpheusStartCmd,
		}, append([]string{"cluster"}, arguments...)...)
	})
	// Structured output goes to the command's writer and the tables to the
	// process's stdout; outside tests both are stdout, so the first value
	// joins them. The command's writer also takes its errors, which a
	// successful run has none of.
	return standardOutput + cobraOutput, cobraOutput, runError
}

func TestProviderCatalogsPrintJSONLists(t *testing.T) {
	credential := []string{"--credential-id", "credential-1"}
	onNode := []string{"--credential-id", "credential-1", "--node", "pve1"}
	testCases := []struct {
		arguments []string
		// firstKey and firstValue are a field of the first item and its value.
		firstKey   string
		firstValue any
		count      int
	}{
		{append([]string{"hetzner", "locations"}, credential...), "network_zone", "eu-central", 1},
		{append([]string{"hetzner", "server-types"}, credential...), "name", "cx32", 2},
		{append([]string{"digitalocean", "regions"}, credential...), "slug", "ams3", 1},
		{append([]string{"digitalocean", "sizes"}, credential...), "slug", "s-2vcpu-4gb", 2},
		{append([]string{"proxmox", "hosts"}, credential...), "node", "pve1", 1},
		{append([]string{"proxmox", "storages"}, onNode...), "shared", true, 2},
		{append([]string{"proxmox", "bridges"}, onNode...), "source", "bridge", 2},
		{append([]string{"proxmox", "templates"}, onNode...), "vmid", float64(9000), 1},
		{[]string{"proxmox", "sizes"}, "slug", "px-small", 1},
		{append([]string{"morpheus", "groups"}, credential...), "name", "production", 1},
		{append([]string{"morpheus", "clouds"}, credential...), "name", "vmware", 1},
		{append([]string{"morpheus", "plans"}, credential...), "id", float64(3), 1},
		{append([]string{"morpheus", "layouts"}, credential...), "instance_type_name", "ubuntu", 1},
		{append([]string{"morpheus", "networks"}, credential...), "name", "vlan-100", 1},
	}
	for _, testCase := range testCases {
		t.Run(strings.Join(testCase.arguments[:2], " "), func(t *testing.T) {
			stdout, _, runError := runProviderCatalogCommand(t, &providerCatalogOutputMock{},
				append(testCase.arguments, "-o", "json")...)
			if runError != nil {
				t.Fatalf("%v: %v", testCase.arguments, runError)
			}
			var items []map[string]any
			if decodeError := json.Unmarshal([]byte(stdout), &items); decodeError != nil {
				t.Fatalf("stdout must be a JSON list and nothing else: %v\n%s", decodeError, stdout)
			}
			if len(items) != testCase.count || items[0][testCase.firstKey] != testCase.firstValue {
				t.Fatalf("items = %v, want %d with %s=%v first", items, testCase.count, testCase.firstKey, testCase.firstValue)
			}
		})
	}
}

// An empty catalog is an empty list, not null and not the table's sentence.
func TestProviderCatalogEmptyJSONIsAnEmptyList(t *testing.T) {
	stdout, _, runError := runProviderCatalogCommand(t, &providerCatalogOutputMock{emptyCatalogs: true},
		"hetzner", "locations", "--credential-id", "credential-1", "-o", "json")
	if runError != nil {
		t.Fatalf("locations: %v", runError)
	}
	if strings.TrimSpace(stdout) != "[]" {
		t.Fatalf("stdout = %q, want []", stdout)
	}
}

// --available-only filters the structured list exactly as it filters the table.
func TestProviderCatalogAvailableOnlyFiltersStructuredOutput(t *testing.T) {
	for _, arguments := range [][]string{
		{"hetzner", "server-types", "--credential-id", "credential-1", "--available-only", "-o", "json"},
		{"digitalocean", "sizes", "--credential-id", "credential-1", "--available-only", "-o", "json"},
	} {
		stdout, _, runError := runProviderCatalogCommand(t, &providerCatalogOutputMock{}, arguments...)
		if runError != nil {
			t.Fatalf("%v: %v", arguments, runError)
		}
		var items []map[string]any
		if decodeError := json.Unmarshal([]byte(stdout), &items); decodeError != nil || len(items) != 1 || items[0]["available"] != true {
			t.Fatalf("%v: items = %v (%v), want only the available one", arguments, items, decodeError)
		}
	}
}

func TestProviderCatalogYAMLOutput(t *testing.T) {
	stdout, _, runError := runProviderCatalogCommand(t, &providerCatalogOutputMock{},
		"proxmox", "storages", "--credential-id", "credential-1", "--node", "pve1", "-o", "yaml")
	if runError != nil {
		t.Fatalf("storages: %v", runError)
	}
	var items []map[string]any
	if decodeError := yaml.Unmarshal([]byte(stdout), &items); decodeError != nil || len(items) != 2 || items[0]["shared"] != true {
		t.Fatalf("stdout must be the YAML list: %v\n%s", decodeError, stdout)
	}
}

// Stop prints the operation id in JSON; start prints the operations it created.
func TestProviderStopAndStartPrintJSON(t *testing.T) {
	for _, provider := range []string{"digitalocean", "scaleway", "upcloud", "proxmox", "morpheus"} {
		t.Run(provider, func(t *testing.T) {
			stdout, _, runError := runProviderCatalogCommand(t, &providerCatalogOutputMock{}, provider, "stop", testClusterID, "-o", "json")
			if runError != nil {
				t.Fatalf("stop: %v", runError)
			}
			var stopped map[string]any
			if decodeError := json.Unmarshal([]byte(stdout), &stopped); decodeError != nil ||
				stopped["operation_id"] != providerCatalogOperationID || stopped["cluster_id"] != testClusterID {
				t.Fatalf("stop stdout must be the JSON response with the operation id: %v\n%s", decodeError, stdout)
			}
			stdout, _, runError = runProviderCatalogCommand(t, &providerCatalogOutputMock{}, provider, "start", testClusterID,
				"--scope", "control_plane", "-o", "json")
			if runError != nil {
				t.Fatalf("start: %v", runError)
			}
			var started map[string]any
			if decodeError := json.Unmarshal([]byte(stdout), &started); decodeError != nil ||
				started["created_operations"] != float64(4) || started["scope"] != "control_plane" {
				t.Fatalf("start stdout must be the JSON result: %v\n%s", decodeError, stdout)
			}
		})
	}
}

// A refused -o value is a usage error before anything is stopped.
func TestProviderStopRefusesAnUnknownOutputFormat(t *testing.T) {
	_, _, runError := runProviderCatalogCommand(t, &providerCatalogOutputMock{}, "proxmox", "stop", testClusterID, "-o", "jsn")
	if exitCodeFor(runError) != exitUsage {
		t.Fatalf("error = %v, want a usage error", runError)
	}
}

// The table says whether a storage is shared and where a bridge comes from:
// a host-spread cluster needs both on every placement node.
func TestProxmoxCatalogTablesShowSharedStorageAndBridgeSource(t *testing.T) {
	stdout, _, runError := runProviderCatalogCommand(t, &providerCatalogOutputMock{},
		"proxmox", "storages", "--credential-id", "credential-1", "--node", "pve1")
	if runError != nil {
		t.Fatalf("storages: %v", runError)
	}
	for _, line := range strings.Split(stdout, "\n") {
		if strings.Contains(line, "ceph-pool") && !strings.Contains(line, "shared") {
			t.Errorf("shared storage line = %q, want shared", line)
		}
		if strings.Contains(line, "local-lvm") && !strings.Contains(line, "node-local") {
			t.Errorf("local storage line = %q, want node-local", line)
		}
	}
	stdout, _, runError = runProviderCatalogCommand(t, &providerCatalogOutputMock{},
		"proxmox", "bridges", "--credential-id", "credential-1", "--node", "pve1")
	if runError != nil {
		t.Fatalf("bridges: %v", runError)
	}
	for _, line := range strings.Split(stdout, "\n") {
		if strings.Contains(line, "vmbr0") && !strings.Contains(line, "host bridge") {
			t.Errorf("host bridge line = %q, want host bridge", line)
		}
		if strings.Contains(line, "ankranet") && !strings.Contains(line, "SDN vnet") {
			t.Errorf("vnet line = %q, want SDN vnet", line)
		}
	}
}
