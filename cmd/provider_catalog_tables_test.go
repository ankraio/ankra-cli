package cmd

// Catalog and node tables across providers (ankra-ujbj6s.29) and the stop
// help on the providers whose stop powers the servers off (ankra-ujbj6s.14).

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

// Scaleway and AWS power the servers off on a stop and keep them, so the
// help must not say the stop terminates them or that start re-provisions,
// and it names what keeps billing.
func TestScalewayAndAwsStopHelpSaysTheServersArePoweredOffAndWhatKeepsBilling(t *testing.T) {
	for _, testCase := range []struct {
		name, stop, start string
		billing           []string
	}{
		{"scaleway", scalewayStopCmd.Long, scalewayStartCmd.Long, []string{"root storage", "Public Gateway", "flexible IP"}},
		{"aws", awsStopCmd.Long, awsStartCmd.Long, []string{"EBS volumes", "Elastic IPs", "NAT gateways"}},
	} {
		if strings.Contains(testCase.stop, "by terminating") || !strings.Contains(testCase.stop, "keeps them") {
			t.Errorf("%s stop help must say the servers are kept: %s", testCase.name, testCase.stop)
		}
		for _, billed := range testCase.billing {
			if !strings.Contains(testCase.stop, billed) {
				t.Errorf("%s stop help must name %q as still billing: %s", testCase.name, billed, testCase.stop)
			}
		}
		if strings.Contains(testCase.start, "Re-provision") {
			t.Errorf("%s start help must not say re-provision: %s", testCase.name, testCase.start)
		}
	}
	if strings.Contains(stopModeFlagUsage, "always pauses") || !strings.Contains(stopModeFlagUsage, "compute stops billing") {
		t.Errorf("--mode help must say an AWS or Scaleway stop stops billing compute: %s", stopModeFlagUsage)
	}
}

type digitaloceanSizesMock struct{}

func digitaloceanHourly(price float64) *float64 { return &price }

func (digitaloceanSizesMock) ListDigitaloceanSizes(credentialID, region string) ([]client.DigitaloceanSize, error) {
	return []client.DigitaloceanSize{
		{Slug: "s-1vcpu-512mb-10gb", Description: "Basic", Vcpus: 1, Memory: 512, Disk: 10, PriceMonthly: 4,
			PriceHourly: digitaloceanHourly(0.00893), Regions: []string{"ams3", "fra1", "nyc1"}, Available: true},
		{Slug: "g-2vcpu-8gb", Description: "General Purpose", Vcpus: 2, Memory: 8192, Disk: 25, PriceMonthly: 63,
			Regions: []string{"nyc1"}, Available: true},
		{Slug: "c-2", Description: "CPU-Optimized", Vcpus: 2, Memory: 4096, Disk: 25, PriceMonthly: 42, Available: true},
	}, nil
}

// A 512 MiB size printed as 0 GB, and the size's family was not shown.
func TestDigitaloceanSizesShowsTheFamilyAndMemoryBelowOneGiB(t *testing.T) {
	setMockClient(t, digitaloceanSizesMock{})
	t.Cleanup(func() { resetTreeFlags(t, digitaloceanSizesCmd) })
	var runError error
	output := captureStdout(t, func() {
		_, runError = executeCommand("cluster", "digitalocean", "sizes", "--credential-id", "cred-1")
	})
	if runError != nil {
		t.Fatalf("sizes: %v", runError)
	}
	small := awsTableRow(output, "s-1vcpu-512mb-10gb")
	if !strings.Contains(small, "512 MiB RAM") || !strings.Contains(small, "Basic") || strings.Contains(small, "0 GB RAM") {
		t.Errorf("512 MiB size line = %q", small)
	}
	if general := awsTableRow(output, "g-2vcpu-8gb"); !strings.Contains(general, "8 GiB RAM") || !strings.Contains(general, "General Purpose") {
		t.Errorf("8 GiB size line = %q", general)
	}
}

// The platform sends DigitalOcean's hourly price and the regions a size is
// offered in (ankra-ujbj6s.38): the table shows the hourly price and the
// region count, and says "-" for either when the platform sent none rather
// than printing a free size or one offered nowhere.
func TestDigitaloceanSizesShowsTheHourlyPriceAndTheRegionCount(t *testing.T) {
	setMockClient(t, digitaloceanSizesMock{})
	t.Cleanup(func() { resetTreeFlags(t, digitaloceanSizesCmd) })
	var runError error
	output := captureStdout(t, func() {
		_, runError = executeCommand("cluster", "digitalocean", "sizes", "--credential-id", "cred-1")
	})
	if runError != nil {
		t.Fatalf("sizes: %v", runError)
	}
	if small := awsTableRow(output, "s-1vcpu-512mb-10gb"); !strings.Contains(small, "$4.00/mo, $0.0089/h, 3 regions") {
		t.Errorf("priced size line = %q", small)
	}
	if general := awsTableRow(output, "g-2vcpu-8gb"); !strings.Contains(general, "$-/h, 1 region,") {
		t.Errorf("a size with no hourly price says so: %q", general)
	}
	if optimized := awsTableRow(output, "c-2"); !strings.Contains(optimized, "$-/h, regions: -") {
		t.Errorf("a size the platform sent no regions for says so: %q", optimized)
	}
}

func TestDigitaloceanSizesJSONCarriesTheHourlyPriceAndTheRegions(t *testing.T) {
	output, _, runError := runProviderCatalogCommand(t, digitaloceanSizesMock{},
		"digitalocean", "sizes", "--credential-id", "cred-1", "-o", "json")
	if runError != nil {
		t.Fatalf("sizes -o json: %v", runError)
	}
	var sizes []map[string]any
	if decodeError := json.Unmarshal([]byte(output), &sizes); decodeError != nil {
		t.Fatalf("stdout is not a JSON list: %v\n%s", decodeError, output)
	}
	if len(sizes) != 3 {
		t.Fatalf("sizes = %v", sizes)
	}
	if sizes[0]["price_hourly"] != 0.00893 || len(sizes[0]["regions"].([]any)) != 3 {
		t.Errorf("priced size = %v", sizes[0])
	}
	if hourly, present := sizes[1]["price_hourly"]; !present || hourly != nil {
		t.Errorf("an unpriced size keeps price_hourly null, got %v", sizes[1])
	}
}

// The whole-host plan has no size or price of its own: it read 0 vCPU,
// 0 MiB and "-", as if it were empty and free.
func TestAnkraCloudPlansSayWholeHostAndShowTheHourlyPrice(t *testing.T) {
	mock := &ankraCloudClusterMock{catalogResult: client.AnkraCloudCatalogResult{
		Plans: []client.AnkraCloudPlan{
			{Name: "premium-1c-4g", Family: "premium", Cores: 1, MemoryMebibytes: 4096, StorageGibibytes: 75,
				PriceMonthlyCents: 1299, PriceHourlyMillicents: 1780, Available: true},
			{Name: "whole-host", Family: "premium", StorageGibibytes: 75, Available: true, FillsHost: true},
		},
		PricingComplete: true,
	}}
	output, runError := runAnkraCloudCommand(t, mock, "plans", "--credential-id", "credential-1")
	if runError != nil {
		t.Fatalf("plans: %v", runError)
	}
	for _, header := range []string{"HOURLY", "MONTHLY", "MEMORY"} {
		if !strings.Contains(output, header) {
			t.Errorf("header %q missing:\n%s", header, output)
		}
	}
	priced := awsTableRow(output, "premium-1c-4g")
	for _, cell := range []string{"4 GiB", "0.0178 EUR", "12.99 EUR"} {
		if !strings.Contains(priced, cell) {
			t.Errorf("premium-1c-4g row lacks %q: %s", cell, priced)
		}
	}
	wholeHost := awsTableRow(output, "whole-host")
	if strings.Count(wholeHost, "whole host") != 2 || strings.Count(wholeHost, "host fee") != 2 {
		t.Errorf("whole-host row = %s, want its size and price as whole host and host fee", wholeHost)
	}
	if !strings.Contains(output, "A whole-host plan takes a whole host of the account's own") {
		t.Errorf("the whole-host plan must be explained:\n%s", output)
	}
}

// Generated node names share a long prefix and differ only at the end, so
// the table prints them whole; PROVIDER_STATUS appears only when a node
// carries one.
func TestClusterNodesListPrintsWholeNamesAndProviderStatusOnlyWhenRecorded(t *testing.T) {
	writeSelectedClusterJSON(t)
	longNames := []string{"ankra-ci-sto2b-580176ab-default-worker-1", "ankra-ci-sto2b-580176ab-default-worker-2"}
	setMockClient(t, &scalewayNodesMock{listResult: &client.NodeListResult{Nodes: []client.NodeSummary{
		{ID: "node-1", Name: longNames[0], State: "up"},
		{ID: "node-2", Name: longNames[1], State: "up"},
	}}})
	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "scaleway", "nodes", "list", testClusterID)
	})
	for _, name := range longNames {
		if !strings.Contains(output, " "+name+" ") {
			t.Errorf("node name %q must print whole:\n%s", name, output)
		}
	}
	if strings.Contains(output, "PROVIDER_STATUS") {
		t.Errorf("no node carries a provider status, so the column must not show:\n%s", output)
	}

	setMockClient(t, &scalewayNodesMock{listResult: &client.NodeListResult{Nodes: []client.NodeSummary{
		{ID: "node-1", Name: "worker-1", State: "up", ProviderStatus: strPtrCmd("ACTIVE"), ProviderPowerState: strPtrCmd("running")},
		{ID: "node-2", Name: "worker-2", State: "up"},
	}}})
	output = captureStdout(t, func() {
		_, _ = executeCommand("cluster", "scaleway", "nodes", "list", testClusterID)
	})
	lines := strings.Split(output, "\n")
	statusColumn := strings.Index(lines[0], "PROVIDER_STATUS")
	if statusColumn < 0 {
		t.Fatalf("a recorded provider status must show its column:\n%s", output)
	}
	if cell := strings.Fields(rowOf(t, lines, "worker-1")[statusColumn:])[0]; cell != "ACTIVE/running" {
		t.Errorf("worker-1 PROVIDER_STATUS = %q, want ACTIVE/running", cell)
	}
	if cell := strings.Fields(rowOf(t, lines, "worker-2")[statusColumn:])[0]; cell != "-" {
		t.Errorf("worker-2 PROVIDER_STATUS = %q, want -", cell)
	}
}

type scalewayCatalogScopeMock struct{ calls []string }

func (mock *scalewayCatalogScopeMock) ListScalewayInstanceTypes(credentialID, region, zone string) (*client.ScalewayCatalogResult, error) {
	mock.calls = append(mock.calls, "instance-types:"+region+":"+zone)
	return &client.ScalewayCatalogResult{PricingComplete: true}, nil
}

func (mock *scalewayCatalogScopeMock) ListScalewayGatewayTypes(credentialID, region, zone string) (*client.ScalewayCatalogResult, error) {
	mock.calls = append(mock.calls, "gateway-types:"+region+":"+zone)
	return &client.ScalewayCatalogResult{}, nil
}

func (mock *scalewayCatalogScopeMock) ListScalewayNetworks(credentialID, region, zone string) (*client.ScalewayCatalogResult, error) {
	mock.calls = append(mock.calls, "networks:"+region+":"+zone)
	return &client.ScalewayCatalogResult{}, nil
}

// The type catalogs read a zone and the network catalog a region; a
// missing one is a usage error before anything is sent, where it used to
// reach the platform and come back as a bare 422.
func TestScalewayCatalogsRequireTheLocationTheirRouteReads(t *testing.T) {
	commands := []string{"instance-types", "gateway-types", "networks"}
	t.Cleanup(func() { resetTreeFlags(t, scalewayInstanceTypesCmd, scalewayGatewayTypesCmd, scalewayNetworksCmd) })
	for _, testCase := range []struct {
		command, missing string
	}{
		{"instance-types", "zone"},
		{"gateway-types", "zone"},
		{"networks", "region"},
	} {
		mock := &scalewayCatalogScopeMock{}
		setMockClient(t, mock)
		resetTreeFlags(t, scalewayInstanceTypesCmd, scalewayGatewayTypesCmd, scalewayNetworksCmd)
		_, runError := executeCommand("cluster", "scaleway", testCase.command, "--credential-id", "cred-1")
		if runError == nil || !strings.Contains(runError.Error(), testCase.missing) || exitCodeFor(runError) != exitUsage {
			t.Errorf("%s without --%s: error = %v (exit %d), want a usage error naming it", testCase.command, testCase.missing, runError, exitCodeFor(runError))
		}
		if len(mock.calls) != 0 {
			t.Errorf("%s without --%s must send nothing, sent %v", testCase.command, testCase.missing, mock.calls)
		}
	}

	// The location flag a route does not read stays accepted, hidden, so a
	// script that passes it still runs.
	mock := &scalewayCatalogScopeMock{}
	setMockClient(t, mock)
	resetTreeFlags(t, scalewayInstanceTypesCmd, scalewayGatewayTypesCmd, scalewayNetworksCmd)
	captureStdout(t, func() {
		if _, runError := executeCommand("cluster", "scaleway", "instance-types", "--credential-id", "cred-1",
			"--region", "fr-par", "--zone", "fr-par-1"); runError != nil {
			t.Errorf("instance-types with --region and --zone: %v", runError)
		}
	})
	if len(mock.calls) != 1 || mock.calls[0] != "instance-types:fr-par:fr-par-1" {
		t.Errorf("calls = %v", mock.calls)
	}
	for _, command := range commands {
		found, _, findError := rootCmd.Find([]string{"cluster", "scaleway", command})
		if findError != nil {
			t.Fatalf("%s: %v", command, findError)
		}
		if strings.Contains(found.Long, "available to a credential") {
			t.Errorf("%s help: %s", command, found.Long)
		}
	}
	if !strings.Contains(scalewayLocationsCmd.Long, "fixed list") {
		t.Errorf("locations help must say the list is fixed: %s", scalewayLocationsCmd.Long)
	}
}
