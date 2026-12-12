package cmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

type ovhFlavorsMock struct {
	gotCredentialID string
	gotRegion       string
}

func (m *ovhFlavorsMock) ListOvhFlavors(_ context.Context, credentialID string, region string) (*client.OvhFlavorList, error) {
	m.gotCredentialID, m.gotRegion = credentialID, region
	return &client.OvhFlavorList{Flavors: []client.OvhFlavor{
		{Name: "b3-16", Region: region, Vcpus: 4, RAMMB: 16384, DiskGB: 100, Available: true, PriceMonthly: floatPointer(61.2)},
		{Name: "t2-45", Region: region, Vcpus: 15, RAMMB: 46080, DiskGB: 400, Available: false},
	}}, nil
}

// The table carries what the platform sends: memory in GiB, OVH's stock flag
// and the monthly price, with "-" for a flavor the catalogue does not price.
func TestOvhFlavorsTableShowsStockAndPrice(t *testing.T) {
	resetOvhCommandFlags(t, ovhFlavorsCmd)
	mock := &ovhFlavorsMock{}
	setMockClient(t, mock)

	output, err := executeCommand("cluster", "ovh", "flavors", "--credential-id", "cred-1", "--region", "GRA11")
	if err != nil {
		t.Fatalf("listing flavors: %v\n%s", err, output)
	}
	if mock.gotCredentialID != "cred-1" || mock.gotRegion != "GRA11" {
		t.Fatalf("sent credential %q region %q", mock.gotCredentialID, mock.gotRegion)
	}
	for _, wanted := range []string{"b3-16", "61.20", "t2-45", "45", "IN STOCK", "EUR/MONTH"} {
		if !strings.Contains(output, wanted) {
			t.Errorf("expected %q in the listing, got:\n%s", wanted, output)
		}
	}
	t2Row := ""
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "t2-45") {
			t2Row = line
		}
	}
	if !strings.Contains(t2Row, " no ") || !strings.Contains(t2Row, " - ") {
		t.Errorf("an out-of-stock, unpriced flavor must say no and -, got %q", t2Row)
	}
}

// --available-only filters the structured output too, so a script sees the
// same rows a person does, and stdout stays one JSON document.
func TestOvhFlavorsAvailableOnlyFiltersJSON(t *testing.T) {
	resetOvhCommandFlags(t, ovhFlavorsCmd)
	setMockClient(t, &ovhFlavorsMock{})

	output, err := executeCommand("cluster", "ovh", "flavors", "--credential-id", "cred-1", "--region", "GRA11",
		"--available-only", "-o", "json")
	if err != nil {
		t.Fatalf("listing flavors: %v\n%s", err, output)
	}
	var decoded client.OvhFlavorList
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", decodeError, output)
	}
	if len(decoded.Flavors) != 1 || decoded.Flavors[0].Name != "b3-16" || decoded.Flavors[0].RAMMB != 16384 {
		t.Fatalf("flavors = %+v", decoded.Flavors)
	}
}

// Without a region nothing is sent: the route needs one.
func TestOvhFlavorsRequiresARegion(t *testing.T) {
	resetOvhCommandFlags(t, ovhFlavorsCmd)
	mock := &ovhFlavorsMock{}
	setMockClient(t, mock)

	_, err := executeCommand("cluster", "ovh", "flavors", "--credential-id", "cred-1")
	if err == nil || exitCodeFor(err) != exitUsage {
		t.Fatalf("err = %v (exit %d), want a usage error", err, exitCodeFor(err))
	}
	if mock.gotRegion != "" {
		t.Fatal("no request may be sent without a region")
	}
}

func TestFormatOvhFlavorRAM(t *testing.T) {
	for mebibytes, want := range map[int]string{16384: "16", 512: "0.5", 7168: "7", 1536: "1.5", 0: "0"} {
		if got := formatOvhFlavorRAM(mebibytes); got != want {
			t.Errorf("formatOvhFlavorRAM(%d) = %q, want %q", mebibytes, got, want)
		}
	}
}

type upcloudPlansMock struct {
	gotCredentialID string
	gotZone         string
	gotClusterID    string
}

func upcloudPlansFixture() []client.UpcloudPlan {
	return []client.UpcloudPlan{
		{Name: "2xCPU-4GB", Family: "general_purpose", Vcpus: 2, MemoryGB: 4, StorageGB: 80, CurrentOffering: true, PriceMonthly: floatPointer(22)},
		{Name: "GPU-8xCPU-64GB-1xL40S", Family: "gpu", Vcpus: 8, MemoryGB: 64, CurrentOffering: true, IsGPU: true, GPUCount: 1, GPUModel: "L40S"},
	}
}

func (m *upcloudPlansMock) ListUpcloudPlans(_ context.Context, credentialID string, zone string) ([]client.UpcloudPlan, error) {
	m.gotCredentialID, m.gotZone = credentialID, zone
	return upcloudPlansFixture(), nil
}

func (m *upcloudPlansMock) ListUpcloudClusterPlans(_ context.Context, clusterID string) ([]client.UpcloudPlan, error) {
	m.gotClusterID = clusterID
	return upcloudPlansFixture(), nil
}

// The credential lane prices the list for a zone and says, under the table,
// that UpCloud publishes no per-zone stock.
func TestUpcloudPlansByCredentialSaysAvailabilityIsKnownAtCreate(t *testing.T) {
	resetOvhCommandFlags(t, upcloudPlansCmd)
	mock := &upcloudPlansMock{}
	setMockClient(t, mock)

	output, err := executeCommand("cluster", "upcloud", "plans", "--credential-id", "cred-1", "--zone", "fi-hel2")
	if err != nil {
		t.Fatalf("listing plans: %v\n%s", err, output)
	}
	if mock.gotCredentialID != "cred-1" || mock.gotZone != "fi-hel2" || mock.gotClusterID != "" {
		t.Fatalf("mock = %+v", mock)
	}
	for _, wanted := range []string{"2xCPU-4GB", "general_purpose", "22.00", "1x L40S", "fi-hel2", "no per-zone stock", "STILL SOLD"} {
		if !strings.Contains(output, wanted) {
			t.Errorf("expected %q in the listing, got:\n%s", wanted, output)
		}
	}
}

// The cluster lane reads the per-cluster route, and -o json carries the
// plans, the cluster and the availability caveat in one document.
func TestUpcloudPlansByClusterJSON(t *testing.T) {
	resetOvhCommandFlags(t, upcloudPlansCmd)
	mock := &upcloudPlansMock{}
	setMockClient(t, mock)

	output, err := executeCommand("cluster", "upcloud", "plans", "--cluster", testClusterID, "-o", "json")
	if err != nil {
		t.Fatalf("listing plans: %v\n%s", err, output)
	}
	if mock.gotClusterID != testClusterID || mock.gotCredentialID != "" {
		t.Fatalf("mock = %+v", mock)
	}
	var decoded upcloudPlansOutput
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", decodeError, output)
	}
	if decoded.ClusterID != testClusterID || len(decoded.Plans) != 2 || !decoded.Plans[1].IsGPU ||
		!strings.Contains(decoded.Availability, "no per-zone stock") {
		t.Fatalf("decoded = %+v", decoded)
	}
}

// The two lanes are exclusive, and the credential lane needs its zone.
func TestUpcloudPlansFlagRules(t *testing.T) {
	for name, arguments := range map[string][]string{
		"neither":          {},
		"both":             {"--credential-id", "cred-1", "--zone", "fi-hel2", "--cluster", testClusterID},
		"credential only":  {"--credential-id", "cred-1"},
		"cluster and zone": {"--cluster", testClusterID, "--zone", "fi-hel2"},
	} {
		t.Run(name, func(t *testing.T) {
			resetOvhCommandFlags(t, upcloudPlansCmd)
			mock := &upcloudPlansMock{}
			setMockClient(t, mock)
			_, err := executeCommand(append([]string{"cluster", "upcloud", "plans"}, arguments...)...)
			if err == nil || exitCodeFor(err) != exitUsage {
				t.Fatalf("err = %v (exit %d), want a usage error", err, exitCodeFor(err))
			}
			if mock.gotCredentialID != "" || mock.gotClusterID != "" {
				t.Fatal("no request may be sent on a usage error")
			}
		})
	}
}

// The help of the commands that take an OVH flavor or an UpCloud plan names
// the listing, where it used to say OVH and UpCloud had none.
func TestInstanceTypeHelpNamesTheOvhAndUpcloudCatalogs(t *testing.T) {
	for _, path := range [][]string{
		{"ovh", "control-plane", "set-instance-type"},
		{"ovh", "bastion", "resize"},
		{"ovh", "create"},
		{"node-group", "add"},
		{"node-group", "upgrade"},
	} {
		command, _, findError := clusterCmd.Find(path)
		if findError != nil {
			t.Fatalf("finding %v: %v", path, findError)
		}
		if !strings.Contains(command.Long, "ankra cluster ovh flavors") {
			t.Errorf("%v help does not name 'ankra cluster ovh flavors':\n%s", path, command.Long)
		}
	}
	for _, path := range [][]string{
		{"upcloud", "control-plane", "set-instance-type"},
		{"upcloud", "bastion", "resize"},
		{"upcloud", "create"},
		{"node-group", "add"},
		{"node-group", "upgrade"},
	} {
		command, _, findError := clusterCmd.Find(path)
		if findError != nil {
			t.Fatalf("finding %v: %v", path, findError)
		}
		if !strings.Contains(command.Long, "ankra cluster upcloud plans") {
			t.Errorf("%v help does not name 'ankra cluster upcloud plans':\n%s", path, command.Long)
		}
	}
}

// Memory derived from megabytes reads as the plan's size, not a float artefact.
func TestFormatUpcloudPlanMemory(t *testing.T) {
	for gigabytes, want := range map[float64]string{4.000000001: "4", 0.5: "0.5", 48: "48", 2.3333333: "2.33"} {
		if got := formatUpcloudPlanMemory(gigabytes); got != want {
			t.Errorf("formatUpcloudPlanMemory(%v) = %q, want %q", gigabytes, got, want)
		}
	}
}

// A GPU plan never shows a count of zero: UpCloud may send the model without a
// count, or neither.
func TestFormatUpcloudPlanGPU(t *testing.T) {
	cases := []struct {
		plan client.UpcloudPlan
		want string
	}{
		{client.UpcloudPlan{}, "-"},
		{client.UpcloudPlan{IsGPU: true, GPUCount: 2, GPUModel: "L40S"}, "2x L40S"},
		{client.UpcloudPlan{IsGPU: true, GPUCount: 1}, "1x"},
		{client.UpcloudPlan{IsGPU: true, GPUModel: "L40S"}, "L40S"},
		{client.UpcloudPlan{IsGPU: true}, "yes"},
	}
	for _, testCase := range cases {
		if got := formatUpcloudPlanGPU(testCase.plan); got != testCase.want {
			t.Errorf("formatUpcloudPlanGPU(%+v) = %q, want %q", testCase.plan, got, testCase.want)
		}
	}
}
