package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

type scalewayLifecycleMock struct {
	startClusterID string
	startScope     string
	stopClusterID  string
}

func (mock *scalewayLifecycleMock) StopScalewayCluster(clusterID string, options client.StopClusterOptions) (*client.ProviderStopClusterResponse, error) {
	mock.stopClusterID = clusterID
	return &client.ProviderStopClusterResponse{Success: true, ClusterID: clusterID}, nil
}

func (mock *scalewayLifecycleMock) StartScalewayCluster(clusterID string, options client.StartClusterOptions) (*client.ProviderStartClusterResult, error) {
	mock.startClusterID = clusterID
	mock.startScope = options.Scope
	return &client.ProviderStartClusterResult{Scope: options.Scope, CreatedOperations: 2}, nil
}

func TestScalewayStopCommand(t *testing.T) {
	mock := &scalewayLifecycleMock{}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "scaleway", "stop", testClusterID)
	})

	if mock.stopClusterID != testClusterID {
		t.Fatalf("cluster id = %q, want %q", mock.stopClusterID, testClusterID)
	}
	if !strings.Contains(output, "Scaleway cluster stop initiated") {
		t.Fatalf("unexpected output: %s", output)
	}
}

func TestScalewayStartCommandWithScope(t *testing.T) {
	mock := &scalewayLifecycleMock{}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "scaleway", "start", testClusterID, "--scope", "control_plane")
	})

	if mock.startClusterID != testClusterID {
		t.Fatalf("cluster id = %q, want %q", mock.startClusterID, testClusterID)
	}
	if mock.startScope != "control_plane" {
		t.Fatalf("scope = %q, want control_plane", mock.startScope)
	}
	if !strings.Contains(output, "Scaleway cluster start initiated") {
		t.Fatalf("unexpected output: %s", output)
	}
}

type scalewayDeprovisionForceMock struct {
	force bool
	calls int
}

func (m *scalewayDeprovisionForceMock) DeprovisionScalewayCluster(_ string, options client.DeprovisionOptions) (*client.ProviderDeprovisionClusterResponse, error) {
	m.calls++
	m.force = options.Force
	return &client.ProviderDeprovisionClusterResponse{ClusterID: testClusterID}, nil
}

// The platform honours force on a Scaleway teardown, but this subcommand had
// no --force to send it with (ankra-v3qdto.6).
func TestScalewayDeprovisionSendsForce(t *testing.T) {
	for _, forced := range []bool{true, false} {
		mock := &scalewayDeprovisionForceMock{}
		forceArgument := "--force=false"
		if forced {
			forceArgument = "--force=true"
		}
		if output, runError := runConfirmCommand(t, mock, "", []*cobra.Command{scalewayDeprovisionCmd},
			"cluster", "scaleway", "deprovision", testClusterID, "--yes", forceArgument); runError != nil {
			t.Fatalf("deprovision %s: %v\n%s", forceArgument, runError, output)
		}
		if mock.calls != 1 || mock.force != forced {
			t.Fatalf("deprovision %s: calls %d, force %v", forceArgument, mock.calls, mock.force)
		}
	}
}

type scalewayCatalogMock struct {
	zones []string
}

func (mock *scalewayCatalogMock) ListScalewayInstanceTypes(credentialID, region, zone string) (*client.ScalewayCatalogResult, error) {
	mock.zones = append(mock.zones, zone)
	return &client.ScalewayCatalogResult{
		InstanceTypes: []client.ScalewayInstanceType{
			{Name: "BASIC2-A2C-4G", VCPUs: 2, MemoryBytes: 4 << 30, Arch: "x86_64", HourlyEUR: 0.0378, MonthlyEUR: 27.59, Available: true, Stock: "available"},
			{Name: "STARDUST1-S", VCPUs: 1, MemoryBytes: 1 << 30, Arch: "x86_64", HourlyEUR: 0.0025, MonthlyEUR: 1.83, Available: false, Stock: "available", UnavailableReason: "end_of_service"},
		},
		PricingComplete: true,
	}, nil
}

func (mock *scalewayCatalogMock) ListScalewayGatewayTypes(credentialID, region, zone string) (*client.ScalewayCatalogResult, error) {
	mock.zones = append(mock.zones, zone)
	return &client.ScalewayCatalogResult{
		GatewayTypes: []client.ScalewayGatewayType{
			{Name: "VPC-GW-S", Bandwidth: 100_000_000, Zone: "fr-par-1"},
			{Name: "VPC-GW-M", Bandwidth: 1_000_000_000, Zone: "fr-par-1"},
		},
		IncompleteReason: []string{"public gateway and flexible IP pricing is not exposed by the gateway API"},
	}, nil
}

// The instance-types table shows what the platform sends: vCPU, memory,
// arch, the hourly and monthly EUR price and whether the type is still sold
// (ankra-ujbj6s.3: every row read 0 vCPU, 0 GB, 0.00).
func TestScalewayInstanceTypesShowsThePlatformsColumns(t *testing.T) {
	mock := &scalewayCatalogMock{}
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, scalewayInstanceTypesCmd) })
	var runError error
	output := captureStdout(t, func() {
		_, runError = executeCommand("cluster", "scaleway", "instance-types", "--credential-id", "cred-1", "--zone", "fr-par-1")
	})
	if runError != nil {
		t.Fatalf("instance-types: %v", runError)
	}
	for _, header := range []string{"VCPU", "MEMORY", "ARCH", "HOURLY (EUR)", "MONTHLY (EUR)", "AVAILABLE"} {
		if !strings.Contains(output, header) {
			t.Errorf("header %q missing:\n%s", header, output)
		}
	}
	basic := awsTableRow(output, "BASIC2-A2C-4G")
	for _, cell := range []string{" 2 ", "4 GiB", "x86_64", "0.0378", "27.59", "yes"} {
		if !strings.Contains(basic, cell) {
			t.Errorf("BASIC2-A2C-4G row lacks %q: %s", cell, basic)
		}
	}
	if stardust := awsTableRow(output, "STARDUST1-S"); !strings.Contains(stardust, "1 GiB") || !strings.Contains(stardust, "no (end of service)") {
		t.Errorf("STARDUST1-S row = %s, want 1 GiB and available no (end of service)", stardust)
	}
	if strings.Contains(output, "Pricing is incomplete") {
		t.Errorf("a complete price list must not warn:\n%s", output)
	}
}

// scalewayStockMock answers the instance-types catalog with Scaleway's
// stock: one type short in the zone, one scarce, and, when unread is set,
// the stock unknown with the platform's reason (ankra-ujbj6s.19).
type scalewayStockMock struct {
	scalewayCatalogMock
	unread bool
}

func (mock *scalewayStockMock) ListScalewayInstanceTypes(credentialID, region, zone string) (*client.ScalewayCatalogResult, error) {
	if mock.unread {
		return &client.ScalewayCatalogResult{
			InstanceTypes: []client.ScalewayInstanceType{
				{Name: "PRO2-S", VCPUs: 8, MemoryBytes: 32 << 30, Arch: "x86_64", HourlyEUR: 0.219, MonthlyEUR: 159.87, Available: true, Stock: "unknown"},
			},
			PricingComplete:    true,
			StockUnknownReason: "Scaleway's stock read for fr-par-2 failed: 503 Service Unavailable",
		}, nil
	}
	return &client.ScalewayCatalogResult{
		InstanceTypes: []client.ScalewayInstanceType{
			{Name: "PRO2-S", VCPUs: 8, MemoryBytes: 32 << 30, Arch: "x86_64", HourlyEUR: 0.219, MonthlyEUR: 159.87, Available: false, Stock: "shortage", UnavailableReason: "shortage"},
			{Name: "PRO2-M", VCPUs: 16, MemoryBytes: 64 << 30, Arch: "x86_64", HourlyEUR: 0.438, MonthlyEUR: 319.74, Available: true, Stock: "scarce"},
		},
		PricingComplete: true,
	}, nil
}

// The table shows Scaleway's stock of each type in the zone, and a type
// Scaleway is short of reads as not available, with the reason.
func TestScalewayInstanceTypesShowTheZonesStock(t *testing.T) {
	setMockClient(t, &scalewayStockMock{})
	t.Cleanup(func() { resetTreeFlags(t, scalewayInstanceTypesCmd) })
	var runError error
	output := captureStdout(t, func() {
		_, runError = executeCommand("cluster", "scaleway", "instance-types", "--credential-id", "cred-1", "--zone", "fr-par-2")
	})
	if runError != nil {
		t.Fatalf("instance-types: %v", runError)
	}
	if !strings.Contains(output, "STOCK") {
		t.Errorf("STOCK header missing:\n%s", output)
	}
	if short := awsTableRow(output, "PRO2-S"); !strings.Contains(short, "no (shortage)") || !strings.Contains(short, " shortage ") {
		t.Errorf("PRO2-S row = %s, want available no (shortage) and stock shortage", short)
	}
	if scarce := awsTableRow(output, "PRO2-M"); !strings.Contains(scarce, " yes ") || !strings.Contains(scarce, " scarce ") {
		t.Errorf("PRO2-M row = %s, want available yes and stock scarce", scarce)
	}
}

// A stock read that failed shows unknown, never "available", and the note
// on stderr says why; stdout stays the table.
func TestScalewayInstanceTypesSayWhyTheStockIsUnknown(t *testing.T) {
	setMockClient(t, &scalewayStockMock{unread: true})
	t.Cleanup(func() { resetTreeFlags(t, scalewayInstanceTypesCmd) })
	var runError error
	var output string
	stderr := captureStderr(t, func() {
		output = captureStdout(t, func() {
			_, runError = executeCommand("cluster", "scaleway", "instance-types", "--credential-id", "cred-1", "--zone", "fr-par-2")
		})
	})
	if runError != nil {
		t.Fatalf("instance-types: %v", runError)
	}
	if row := awsTableRow(output, "PRO2-S"); !strings.Contains(row, " unknown ") {
		t.Errorf("PRO2-S row = %s, want stock unknown", row)
	}
	if !strings.Contains(stderr, "Stock unknown: Scaleway's stock read for fr-par-2 failed") {
		t.Errorf("stderr lacks the stock note:\n%s", stderr)
	}
	if strings.Contains(output, "Stock unknown") {
		t.Errorf("the stock note belongs on stderr, not stdout:\n%s", output)
	}
}

// -o json carries the platform's fields, so a script reads the same
// numbers the table shows.
func TestScalewayInstanceTypesJSONCarriesThePlatformsFields(t *testing.T) {
	setMockClient(t, &scalewayCatalogMock{})
	t.Cleanup(func() { resetTreeFlags(t, scalewayInstanceTypesCmd) })
	output, runError := executeCommand("cluster", "scaleway", "instance-types", "--credential-id", "cred-1", "--zone", "fr-par-1", "-o", "json")
	if runError != nil {
		t.Fatalf("instance-types -o json: %v", runError)
	}
	var document struct {
		InstanceTypes []map[string]any `json:"instance_types"`
	}
	if decodeError := json.Unmarshal([]byte(output), &document); decodeError != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", decodeError, output)
	}
	if len(document.InstanceTypes) != 2 {
		t.Fatalf("instance_types = %v", document.InstanceTypes)
	}
	first := document.InstanceTypes[0]
	if first["vcpus"] != float64(2) || first["memory_bytes"] != float64(4<<30) || first["arch"] != "x86_64" ||
		first["hourly_eur"] != 0.0378 || first["monthly_eur"] != 27.59 || first["available"] != true || first["stock"] != "available" {
		t.Errorf("first instance type = %v", first)
	}
	if second := document.InstanceTypes[1]; second["unavailable_reason"] != "end_of_service" {
		t.Errorf("second instance type = %v, want unavailable_reason end_of_service", second)
	}
}

// Scaleway's gateway API publishes no price, so the table shows each
// size's bandwidth and says why there is no price column.
func TestScalewayGatewayTypesShowsBandwidthNotAPrice(t *testing.T) {
	setMockClient(t, &scalewayCatalogMock{})
	t.Cleanup(func() { resetTreeFlags(t, scalewayGatewayTypesCmd) })
	var runError error
	output := captureStdout(t, func() {
		_, runError = executeCommand("cluster", "scaleway", "gateway-types", "--credential-id", "cred-1", "--zone", "fr-par-1")
	})
	if runError != nil {
		t.Fatalf("gateway-types: %v", runError)
	}
	if row := awsTableRow(output, "VPC-GW-S"); !strings.Contains(row, "100 Mbps") || !strings.Contains(row, "fr-par-1") {
		t.Errorf("VPC-GW-S row = %s, want 100 Mbps in fr-par-1", row)
	}
	if row := awsTableRow(output, "VPC-GW-M"); !strings.Contains(row, "1 Gbps") {
		t.Errorf("VPC-GW-M row = %s, want 1 Gbps", row)
	}
	if strings.Contains(output, "0.00") || strings.Contains(strings.ToUpper(output), "MONTHLY") {
		t.Errorf("gateway types must not show a price the platform never sent:\n%s", output)
	}
	if !strings.Contains(output, "public gateway and flexible IP pricing is not exposed by the gateway API") {
		t.Errorf("the platform's pricing gap must be named:\n%s", output)
	}
}
