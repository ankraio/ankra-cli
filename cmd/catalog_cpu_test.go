package cmd

// What each provider documents about the CPU behind an instance type, in
// the catalog and node tables (ankra-ujbj6s.13).

import (
	"context"
	"strings"
	"testing"

	"ankra/internal/client"
)

func floatPtrCmd(value float64) *float64 { return &value }

type hetznerServerTypesCPUMock struct{}

func (hetznerServerTypesCPUMock) ListHetznerServerTypes(credentialID, location string) ([]client.HetznerServerType, error) {
	return []client.HetznerServerType{
		{Name: "cx22", Cores: 2, Memory: 4, Disk: 40, Architecture: "x86", CPUType: "shared", Available: true,
			CPUVendor: strPtrCmd("Intel"), CPUModel: strPtrCmd("Intel Xeon (generation not stated)")},
		{Name: "ccx23", Cores: 4, Memory: 16, Disk: 160, Architecture: "x86", CPUType: "dedicated", Available: true,
			PriceMonthly: floatPtrCmd(31.49), CPUVendor: strPtrCmd("AMD"), X86_64Level: intPtrCmd(3)},
	}, nil
}

// Hetzner's server types hid cpu_type and printed 0.00 for a type the
// platform has no price for, as if it were free.
func TestHetznerServerTypesShowTheCPUAndAnUnknownPriceAsADash(t *testing.T) {
	setMockClient(t, hetznerServerTypesCPUMock{})
	t.Cleanup(func() { resetTreeFlags(t, hetznerServerTypesCmd) })
	var runError error
	output := captureStdout(t, func() {
		_, runError = executeCommand("cluster", "hetzner", "server-types", "--credential-id", "cred-1")
	})
	if runError != nil {
		t.Fatalf("server-types: %v", runError)
	}
	for _, header := range []string{"CPU TYPE", "CPU", "X86", "PRICE/MO"} {
		if !strings.Contains(output, header) {
			t.Errorf("header %q missing:\n%s", header, output)
		}
	}
	unpriced := strings.Fields(awsTableRow(output, "cx22"))
	// Fields: name, cores, memory, "GB", disk, "GB", arch, cpu type, cpu,
	// x86 level, price, available.
	if len(unpriced) != 12 || unpriced[7] != "shared" || unpriced[8] != "Intel" || unpriced[9] != "-" || unpriced[10] != "-" {
		t.Errorf("cx22 row = %v, want shared, Intel, no level and a '-' price", unpriced)
	}
	if strings.Contains(awsTableRow(output, "cx22"), "0.00") {
		t.Errorf("an unknown price printed as 0.00: %s", awsTableRow(output, "cx22"))
	}
	dedicated := awsTableRow(output, "ccx23")
	for _, cell := range []string{"dedicated", "AMD", "v3", "31.49"} {
		if !strings.Contains(dedicated, cell) {
			t.Errorf("ccx23 row lacks %q: %s", cell, dedicated)
		}
	}
}

type digitaloceanSizesCPUMock struct{}

func (digitaloceanSizesCPUMock) ListDigitaloceanSizes(credentialID, region string) ([]client.DigitaloceanSize, error) {
	return []client.DigitaloceanSize{
		{Slug: "s-2vcpu-4gb-amd", Description: "Basic AMD", Vcpus: 2, Memory: 4096, Disk: 80, PriceMonthly: 28, Available: true,
			CPUVendor: strPtrCmd("AMD"), CPUModel: strPtrCmd("AMD EPYC 2nd or 3rd Gen"), X86_64Level: intPtrCmd(3), CPUType: strPtrCmd("shared")},
		{Slug: "gpu-h100x1-80gb", Description: "GPU", Vcpus: 20, Memory: 245760, Disk: 720, PriceMonthly: 2500, Available: true},
	}, nil
}

func TestDigitaloceanSizesShowTheDocumentedCPU(t *testing.T) {
	setMockClient(t, digitaloceanSizesCPUMock{})
	t.Cleanup(func() { resetTreeFlags(t, digitaloceanSizesCmd) })
	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "digitalocean", "sizes", "--credential-id", "cred-1")
	})
	if amd := awsTableRow(output, "s-2vcpu-4gb-amd"); !strings.Contains(amd, "CPU: AMD EPYC 2nd or 3rd Gen, x86-64-v3, shared vCPU") {
		t.Errorf("AMD size line = %q", amd)
	}
	if gpu := awsTableRow(output, "gpu-h100x1-80gb"); !strings.Contains(gpu, "CPU not documented") {
		t.Errorf("an undocumented CPU must say so, not guess: %q", gpu)
	}
}

func TestAnkraCloudPlansShowTheCPUPoolAPlanPinsTo(t *testing.T) {
	mock := &ankraCloudClusterMock{catalogResult: client.AnkraCloudCatalogResult{
		Plans: []client.AnkraCloudPlan{
			{Name: "premium-2c-4g", Family: "premium", Cores: 2, MemoryMebibytes: 4096, PriceMonthlyCents: 2399, Available: true,
				CPUPool: strPtrCmd("amd-f25-3fa9c21b07")},
			{Name: "starter-1c-1g", Family: "starter", Cores: 1, MemoryMebibytes: 1024, PriceMonthlyCents: 399, Available: true,
				PreferredCPUPool: strPtrCmd("intel-f6-0123456789")},
			{Name: "cloud-native-1c-2g", Family: "cloud_native", Cores: 1, MemoryMebibytes: 2048, PriceMonthlyCents: 699, Available: true},
		},
		PricingComplete: true,
	}}
	output, runError := runAnkraCloudCommand(t, mock, "plans", "--credential-id", "credential-1")
	if runError != nil {
		t.Fatalf("plans: %v", runError)
	}
	if !strings.Contains(output, "CPU POOL") {
		t.Fatalf("no CPU POOL column:\n%s", output)
	}
	if row := awsTableRow(output, "premium-2c-4g"); !strings.Contains(row, "amd-f25-3fa9c21b07") {
		t.Errorf("pinned plan row = %s", row)
	}
	if row := awsTableRow(output, "starter-1c-1g"); !strings.Contains(row, "intel-f6-0123456789 (preferred)") {
		t.Errorf("preferred-pool plan row = %s", row)
	}
	if row := awsTableRow(output, "cloud-native-1c-2g"); strings.Contains(row, "amd-") || strings.Contains(row, "intel-") {
		t.Errorf("a plan pinning no pool named one: %s", row)
	}
}

// Only Ankra Cloud records the pool a server was placed in, so the column
// shows only when a node carries one.
func TestClusterNodesListShowsTheCPUPoolOnlyWhenRecorded(t *testing.T) {
	writeSelectedClusterJSON(t)
	setMockClient(t, &scalewayNodesMock{listResult: &client.NodeListResult{Nodes: []client.NodeSummary{
		{ID: "node-1", Name: "worker-1", State: "up"},
	}}})
	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "scaleway", "nodes", "list", testClusterID)
	})
	if strings.Contains(output, "CPU_POOL") {
		t.Errorf("no node carries a CPU pool, so the column must not show:\n%s", output)
	}

	setMockClient(t, &scalewayNodesMock{listResult: &client.NodeListResult{Nodes: []client.NodeSummary{
		{ID: "node-1", Name: "worker-1", State: "up", CPUPool: strPtrCmd("amd-f25-3fa9c21b07")},
		{ID: "node-2", Name: "worker-2", State: "up"},
	}}})
	output = captureStdout(t, func() {
		_, _ = executeCommand("cluster", "scaleway", "nodes", "list", testClusterID)
	})
	lines := strings.Split(output, "\n")
	poolColumn := strings.Index(lines[0], "CPU_POOL")
	if poolColumn < 0 {
		t.Fatalf("a recorded CPU pool must show its column:\n%s", output)
	}
	if cell := strings.Fields(rowOf(t, lines, "worker-1")[poolColumn:])[0]; cell != "amd-f25-3fa9c21b07" {
		t.Errorf("worker-1 CPU_POOL = %q", cell)
	}
	if cell := strings.Fields(rowOf(t, lines, "worker-2")[poolColumn:])[0]; cell != "-" {
		t.Errorf("worker-2 CPU_POOL = %q, want -", cell)
	}
}

type ovhFlavorsCPUMock struct{}

func (ovhFlavorsCPUMock) ListOvhFlavors(_ context.Context, _ string, region string) (*client.OvhFlavorList, error) {
	return &client.OvhFlavorList{Flavors: []client.OvhFlavor{
		{Name: "bm-s1", Region: region, Vcpus: 8, RAMMB: 32768, DiskGB: 4000, Available: true,
			CPUVendor: strPtrCmd("Intel"), CPUModel: strPtrCmd("Intel Xeon-E 2274G"), X86_64Level: intPtrCmd(3),
			CPUType: strPtrCmd("dedicated")},
		{Name: "b3-16", Region: region, Vcpus: 4, RAMMB: 16384, DiskGB: 100, Available: true, CPUType: strPtrCmd("dedicated")},
		{Name: "a1-fat", Region: region, Vcpus: 2, RAMMB: 4096, DiskGB: 50, Available: true},
	}}, nil
}

// OVH's flavors show the CPU OVH documents for a family (the bare-metal
// flavors name theirs), whether the vCPUs are shared or dedicated, and "-"
// for whatever OVH does not document.
func TestOvhFlavorsShowTheDocumentedCPU(t *testing.T) {
	resetOvhCommandFlags(t, ovhFlavorsCmd)
	setMockClient(t, ovhFlavorsCPUMock{})
	output, err := executeCommand("cluster", "ovh", "flavors", "--credential-id", "cred-1", "--region", "GRA11")
	if err != nil {
		t.Fatalf("listing flavors: %v\n%s", err, output)
	}
	for _, header := range []string{"CPU TYPE", "CPU", "X86"} {
		if !strings.Contains(output, header) {
			t.Errorf("header %q missing:\n%s", header, output)
		}
	}
	rows := map[string]string{}
	for _, line := range strings.Split(output, "\n") {
		for _, name := range []string{"bm-s1", "b3-16", "a1-fat"} {
			if strings.Contains(line, " "+name+" ") {
				rows[name] = line
			}
		}
	}
	if row := rows["bm-s1"]; !strings.Contains(row, "Intel Xeon-E 2274G") || !strings.Contains(row, " v3 ") || !strings.Contains(row, "dedicated") {
		t.Errorf("bm-s1 must name its CPU, level and dedicated vCPUs, got %q", row)
	}
	if row := rows["b3-16"]; !strings.Contains(row, "dedicated") || strings.Contains(row, " v") {
		t.Errorf("b3-16 is dedicated with no documented CPU or level, got %q", row)
	}
	if row := rows["a1-fat"]; strings.Count(row, " - ") < 3 {
		t.Errorf("a1-fat documents nothing and must say - for CPU type, CPU and level, got %q", row)
	}
}
