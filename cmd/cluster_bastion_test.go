package cmd

// Tests for `ankra cluster <provider> bastion`. `resize` follows the async
// accept/wait contract (submit-and-return by default, block with --wait),
// mirroring node-group instance-type upgrades. `status` reads the verdict the
// platform's bastion health loop recorded, and `diagnose` dispatches the
// read-only SSH job and blocks for its report - the endpoint has no
// submit-and-return half, so it carries --timeout without a --wait twin.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"ankra/internal/client"
)

type bastionResizeMock struct {
	resizeCalls []string
	result      *client.UpdateBastionInstanceTypeResult
	submitted   bool
	resizeError error
}

func (m *bastionResizeMock) UpdateHetznerBastionInstanceType(ctx context.Context, clusterID, instanceType string, wait bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	m.resizeCalls = append(m.resizeCalls, fmt.Sprintf("%s:%s:%v", clusterID, instanceType, wait))
	if m.resizeError != nil {
		return nil, false, m.resizeError
	}
	return m.result, m.submitted, nil
}

func TestClusterBastionResizeCommandWithWait(t *testing.T) {
	writeSelectedClusterJSON(t)
	operationID := "op-77"
	mock := &bastionResizeMock{
		result: &client.UpdateBastionInstanceTypeResult{NodeID: "node-9", Kind: "hetzner_bastion", Name: "bastion", InstanceType: "cx31", OperationID: &operationID},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "hetzner", "bastion", "resize", testClusterID, "cx31", "--wait")
	})

	if len(mock.resizeCalls) != 1 || mock.resizeCalls[0] != testClusterID+":cx31:true" {
		t.Fatalf("expected one resize call with wait=true, got %v", mock.resizeCalls)
	}
	if !strings.Contains(stdoutOutput, "instance type set to 'cx31' (operation op-77)") {
		t.Errorf("expected the write confirmation to name the operation, got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "ankra cluster operations list op-77") {
		t.Errorf("expected the operations-list hint, got: %s", stdoutOutput)
	}
	if strings.Contains(stdoutOutput, "resized to") {
		t.Errorf("the cloud resize has not happened yet, so it must not be reported as done: %s", stdoutOutput)
	}
}

// A platform that scheduled no cloud work (stopped cluster, resize already in
// flight) - and any platform older than the release that added the field -
// answers without an operation_id. The write is still confirmed, but nothing
// is claimed about a resize and no unpollable id is printed.
func TestClusterBastionResizeCommandWithoutOperationID(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &bastionResizeMock{
		result: &client.UpdateBastionInstanceTypeResult{NodeID: "node-9", Kind: "hetzner_bastion", Name: "bastion", InstanceType: "cx31"},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "hetzner", "bastion", "resize", testClusterID, "cx31", "--wait")
	})

	if !strings.Contains(stdoutOutput, "instance type set to 'cx31'") {
		t.Errorf("expected the write confirmation, got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "no operation to track") {
		t.Errorf("expected the missing-operation explanation, got: %s", stdoutOutput)
	}
	if strings.Contains(stdoutOutput, "(operation ") {
		t.Errorf("expected no operation id, got: %s", stdoutOutput)
	}
}

func TestClusterBastionResizeCommandSubmittedWithoutWait(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &bastionResizeMock{submitted: true}
	setMockClient(t, mock)

	// Pass --wait=false explicitly: the resize command is a package-level
	// singleton reused by every test in the binary, and pflag does not
	// reapply a bool flag's default between Execute() calls, so relying on
	// the default would leak the previous test's --wait=true.
	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "hetzner", "bastion", "resize", testClusterID, "cx31", "--wait=false")
	})

	if len(mock.resizeCalls) != 1 || mock.resizeCalls[0] != testClusterID+":cx31:false" {
		t.Fatalf("expected one resize call with wait=false, got %v", mock.resizeCalls)
	}
	if !strings.Contains(stdoutOutput, "submitted") {
		t.Errorf("expected async-submitted messaging, got: %s", stdoutOutput)
	}
}

func TestClusterBastionResizeCommandSurfacesError(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &bastionResizeMock{resizeError: fmt.Errorf("No bastion or gateway node found for this cluster")}
	setMockClient(t, mock)

	_, commandError := executeCommand("cluster", "hetzner", "bastion", "resize", testClusterID, "cx31", "--wait")
	if commandError == nil || !strings.Contains(commandError.Error(), "No bastion or gateway node found") {
		t.Fatalf("expected the not-found error, got %v", commandError)
	}
}

type bastionHealthMock struct {
	healthCalls   []string
	health        *client.BastionHealthResult
	healthError   error
	diagnoseCalls []string
	diagnosis     *client.BastionDiagnoseResult
	diagnoseError error
}

func (m *bastionHealthMock) GetHetznerBastionHealth(clusterID string) (*client.BastionHealthResult, error) {
	m.healthCalls = append(m.healthCalls, clusterID)
	if m.healthError != nil {
		return nil, m.healthError
	}
	return m.health, nil
}

func (m *bastionHealthMock) DiagnoseHetznerBastion(ctx context.Context, clusterID string) (*client.BastionDiagnoseResult, error) {
	m.diagnoseCalls = append(m.diagnoseCalls, clusterID)
	if m.diagnoseError != nil {
		return nil, m.diagnoseError
	}
	return m.diagnosis, nil
}

func TestClusterBastionStatusCommandRendersTheVerdict(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &bastionHealthMock{health: &client.BastionHealthResult{
		ResourceID:          "res-1",
		Kind:                "hetzner_bastion",
		Provider:            "hetzner",
		State:               "offline",
		Hop:                 "bastion",
		Detail:              "ssh dial timed out",
		ConsecutiveFailures: 3,
		VMStatus:            "running",
		CheckedAt:           "2026-08-17T10:00:00",
		DiagnoseSupported:   true,
	}}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "hetzner", "bastion", "status", testClusterID)
	})

	if len(mock.healthCalls) != 1 || mock.healthCalls[0] != testClusterID {
		t.Fatalf("expected one health read for cluster-1, got %v", mock.healthCalls)
	}
	for _, expected := range []string{
		"offline", "bastion", "ssh dial timed out", "3 probe(s) in a row", "running", "2026-08-17T10:00:00",
	} {
		if !strings.Contains(stdoutOutput, expected) {
			t.Errorf("expected %q in the verdict, got: %s", expected, stdoutOutput)
		}
	}
	if !strings.Contains(stdoutOutput, "bastion diagnose "+testClusterID) {
		t.Errorf("a diagnosable bastion should point at the diagnose command, got: %s", stdoutOutput)
	}
}

// A provider with no bastion diagnose job lane still carries a verdict; the
// command must say the diagnosis is unavailable rather than offering a
// command that would only refuse.
func TestClusterBastionStatusCommandSaysDiagnosisIsUnavailable(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &bastionHealthMock{health: &client.BastionHealthResult{
		ResourceID:        "res-1",
		Kind:              "scaleway_gateway",
		Provider:          "scaleway",
		State:             "healthy",
		DiagnoseSupported: false,
	}}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "hetzner", "bastion", "status", testClusterID)
	})

	if !strings.Contains(stdoutOutput, "Diagnosis is not available for this provider.") {
		t.Errorf("expected the unavailable-diagnosis line, got: %s", stdoutOutput)
	}
	if strings.Contains(stdoutOutput, "bastion diagnose") {
		t.Errorf("must not offer the diagnose command, got: %s", stdoutOutput)
	}
}

// The loop stamps nothing until its first pass, so an unprobed bastion has to
// say so instead of printing an empty state.
func TestClusterBastionStatusCommandReportsAnUnprobedBastion(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &bastionHealthMock{health: &client.BastionHealthResult{
		ResourceID: "res-1", Kind: "hetzner_bastion", Provider: "hetzner", DiagnoseSupported: true,
	}}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "hetzner", "bastion", "status", testClusterID)
	})

	if !strings.Contains(stdoutOutput, "not probed yet") {
		t.Errorf("expected the unprobed wording, got: %s", stdoutOutput)
	}
}

func TestClusterBastionStatusCommandSurfacesTheNoBastionRefusal(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &bastionHealthMock{healthError: fmt.Errorf("This cluster has no bastion resource.")}
	setMockClient(t, mock)

	_, commandError := executeCommand("cluster", "hetzner", "bastion", "status", testClusterID)
	if commandError == nil || !strings.Contains(commandError.Error(), "no bastion resource") {
		t.Fatalf("expected the no-bastion refusal, got %v", commandError)
	}
}

func TestClusterBastionDiagnoseCommandRendersTheReport(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &bastionHealthMock{diagnosis: &client.BastionDiagnoseResult{
		OperationID: "op-1",
		StepID:      "step-1",
		ResourceID:  "res-1",
		JobName:     "hetzner_bastion_diagnose",
		Status:      "completed",
		Completed:   true,
		Report:      map[string]any{"failed_units": []any{"chrony.service"}},
		Health:      map[string]any{"state": "healthy"},
	}}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "hetzner", "bastion", "diagnose", testClusterID)
	})

	if len(mock.diagnoseCalls) != 1 || mock.diagnoseCalls[0] != testClusterID {
		t.Fatalf("expected one diagnose call for cluster-1, got %v", mock.diagnoseCalls)
	}
	for _, expected := range []string{"hetzner_bastion_diagnose", "op-1", "Report:", "chrony.service"} {
		if !strings.Contains(stdoutOutput, expected) {
			t.Errorf("expected %q in the diagnosis, got: %s", expected, stdoutOutput)
		}
	}
}

// The platform hands back the operation handle when its own wait budget
// elapses first; the command has to say where the report will show up rather
// than implying the diagnosis produced nothing.
func TestClusterBastionDiagnoseCommandPrintsThePollHintWhenStillRunning(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &bastionHealthMock{diagnosis: &client.BastionDiagnoseResult{
		OperationID: "op-2",
		JobName:     "hetzner_bastion_diagnose",
		Status:      "running",
		Completed:   false,
		Health:      map[string]any{"state": "offline"},
	}}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "hetzner", "bastion", "diagnose", testClusterID)
	})

	if !strings.Contains(stdoutOutput, "still running") ||
		!strings.Contains(stdoutOutput, "ankra cluster operations list op-2") {
		t.Errorf("expected the poll hint, got: %s", stdoutOutput)
	}
}

// A client budget that expires leaves the job running on the platform, so the
// failure is a wait expiry (exit 5) and not a rejected request.
func TestClusterBastionDiagnoseCommandTagsTheWaitExpiry(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &bastionHealthMock{diagnoseError: fmt.Errorf("request failed: %w", context.DeadlineExceeded)}
	setMockClient(t, mock)

	_, commandError := executeCommand("cluster", "hetzner", "bastion", "diagnose", testClusterID)
	if commandError == nil {
		t.Fatal("expected an error, got nil")
	}
	if code := exitCodeFor(commandError); code != exitWaitTimeout {
		t.Errorf("exit code = %d, want %d", code, exitWaitTimeout)
	}
}

// The platform mounts the bastion routes for all seven providers that carry
// the node-group subrouter, so every one of them has a bastion group. What
// differs is which subcommands it carries: resize only where internal/client
// has an Update<Provider>BastionInstanceType method, diagnose only where the
// platform has a <provider>_bastion_diagnose job lane.
func TestClusterBastionGroupIsMountedForEveryProvider(t *testing.T) {
	for _, testCase := range []struct {
		provider     string
		subcommands  []string
		absentGroups []string
	}{
		{provider: "hetzner", subcommands: []string{"status", "resize", "diagnose"}},
		{provider: "ovh", subcommands: []string{"status", "resize", "diagnose"}},
		{provider: "upcloud", subcommands: []string{"status", "resize", "diagnose"}},
		{provider: "digitalocean", subcommands: []string{"status", "resize", "diagnose"}},
		{provider: "proxmox", subcommands: []string{"status", "resize", "diagnose"}},
		{provider: "morpheus", subcommands: []string{"status", "resize", "diagnose"}},
		// Scaleway's managed Public Gateway resizes by gateway type, and its
		// diagnosis reads the gateway from Scaleway's API and tests the relay.
		{provider: "scaleway", subcommands: []string{"status", "resize", "diagnose"}},
		// AWS carries a real EC2 bastion with the SSH job lane behind it.
		{provider: "aws", subcommands: []string{"status", "resize", "diagnose"}},
	} {
		t.Run(testCase.provider, func(t *testing.T) {
			for _, subcommand := range testCase.subcommands {
				found, _, findError := rootCmd.Find([]string{"cluster", testCase.provider, "bastion", subcommand})
				if findError != nil || found.Name() != subcommand {
					t.Errorf("cluster %s bastion %s is missing (%v)", testCase.provider, subcommand, findError)
				}
			}
			for _, subcommand := range testCase.absentGroups {
				found, _, _ := rootCmd.Find([]string{"cluster", testCase.provider, "bastion", subcommand})
				if found.Name() == subcommand {
					t.Errorf("cluster %s bastion %s must not exist - the CLI has no call behind it",
						testCase.provider, subcommand)
				}
			}
		})
	}
}

type proxmoxBastionMock struct {
	healthCalls   []string
	health        *client.BastionHealthResult
	diagnoseCalls []string
	diagnosis     *client.BastionDiagnoseResult
}

func (m *proxmoxBastionMock) GetProxmoxBastionHealth(clusterID string) (*client.BastionHealthResult, error) {
	m.healthCalls = append(m.healthCalls, clusterID)
	return m.health, nil
}

func (m *proxmoxBastionMock) DiagnoseProxmoxBastion(ctx context.Context, clusterID string) (*client.BastionDiagnoseResult, error) {
	m.diagnoseCalls = append(m.diagnoseCalls, clusterID)
	return m.diagnosis, nil
}

// Each provider's group has to reach that provider's own client calls; a
// mis-wired ops constructor would otherwise read another provider's bastion.
func TestClusterBastionProxmoxUsesTheProxmoxCalls(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &proxmoxBastionMock{
		health: &client.BastionHealthResult{
			ResourceID: "res-px", Kind: "proxmox_bastion", Provider: "proxmox",
			State: "healthy", DiagnoseSupported: true,
		},
		diagnosis: &client.BastionDiagnoseResult{
			OperationID: "op-px", JobName: "proxmox_bastion_diagnose", Status: "completed", Completed: true,
			Report: map[string]any{"failed_units": []any{}},
		},
	}
	setMockClient(t, mock)

	statusOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "proxmox", "bastion", "status", testClusterID)
	})
	if len(mock.healthCalls) != 1 || mock.healthCalls[0] != testClusterID {
		t.Fatalf("expected one proxmox health read for %s, got %v", testClusterID, mock.healthCalls)
	}
	if !strings.Contains(statusOutput, "ankra cluster proxmox bastion diagnose "+testClusterID) {
		t.Errorf("expected the proxmox diagnose hint, got: %s", statusOutput)
	}

	diagnoseOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "proxmox", "bastion", "diagnose", testClusterID)
	})
	if len(mock.diagnoseCalls) != 1 || mock.diagnoseCalls[0] != testClusterID {
		t.Fatalf("expected one proxmox diagnose call for cluster-1, got %v", mock.diagnoseCalls)
	}
	if !strings.Contains(diagnoseOutput, "proxmox_bastion_diagnose") {
		t.Errorf("expected the proxmox job name, got: %s", diagnoseOutput)
	}
}

type scalewayBastionMock struct {
	healthCalls   []string
	health        *client.BastionHealthResult
	diagnoseCalls []string
	diagnosis     *client.BastionDiagnoseResult
}

func (m *scalewayBastionMock) GetScalewayBastionHealth(clusterID string) (*client.BastionHealthResult, error) {
	m.healthCalls = append(m.healthCalls, clusterID)
	return m.health, nil
}

func (m *scalewayBastionMock) DiagnoseScalewayBastion(ctx context.Context, clusterID string) (*client.BastionDiagnoseResult, error) {
	m.diagnoseCalls = append(m.diagnoseCalls, clusterID)
	return m.diagnosis, nil
}

// Scaleway's gateway has no shell, so its status points at a diagnosis that
// reads the gateway and tests the relay, not at an SSH session into it, and
// the diagnosis reaches Scaleway's own call and prints its report.
func TestClusterBastionScalewayDiagnosesTheManagedGateway(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &scalewayBastionMock{
		health: &client.BastionHealthResult{
			ResourceID: "res-gw", Kind: "scaleway_public_gateway", Provider: "scaleway",
			State: "healthy", DiagnoseSupported: true,
		},
		diagnosis: &client.BastionDiagnoseResult{
			OperationID: "op-gw", JobName: "scaleway_bastion_diagnose", Status: "completed", Completed: true,
			Report: map[string]any{"kind": "managed_public_gateway", "findings": []any{}},
		},
	}
	setMockClient(t, mock)

	statusOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "scaleway", "bastion", "status", testClusterID)
	})
	if len(mock.healthCalls) != 1 || mock.healthCalls[0] != testClusterID {
		t.Fatalf("expected one scaleway health read for cluster-1, got %v", mock.healthCalls)
	}
	if !strings.Contains(statusOutput, "ankra cluster scaleway bastion diagnose "+testClusterID) ||
		!strings.Contains(statusOutput, "test its SSH relay") {
		t.Errorf("expected the gateway diagnose hint, got: %s", statusOutput)
	}
	if strings.Contains(statusOutput, "SSH in") {
		t.Errorf("must not offer an SSH session into the gateway, got: %s", statusOutput)
	}

	diagnoseOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "scaleway", "bastion", "diagnose", testClusterID)
	})
	if len(mock.diagnoseCalls) != 1 || mock.diagnoseCalls[0] != testClusterID {
		t.Fatalf("expected one scaleway diagnose call for cluster-1, got %v", mock.diagnoseCalls)
	}
	if !strings.Contains(diagnoseOutput, "scaleway_bastion_diagnose") ||
		!strings.Contains(diagnoseOutput, "managed_public_gateway") {
		t.Errorf("expected the job name and the report, got: %s", diagnoseOutput)
	}
}

// The help text is chosen from the display label ("Scaleway") and the status
// hint from the path segment ("scaleway"); both must take the gateway wording
// on Scaleway and the SSH wording elsewhere, so a casing change on either side
// cannot fall back to offering an SSH session into a gateway with no shell.
func TestClusterBastionHelpDescribesTheManagedGatewayOnlyOnScaleway(t *testing.T) {
	for _, provider := range []string{"scaleway", "Scaleway"} {
		if !bastionIsManagedGateway(provider) {
			t.Errorf("%q must read as the managed gateway", provider)
		}
	}
	for _, provider := range []string{"hetzner", "Hetzner", "AWS", "Ankra Cloud"} {
		if bastionIsManagedGateway(provider) {
			t.Errorf("%q must not read as the managed gateway", provider)
		}
	}

	helpOf := func(path ...string) (string, string) {
		t.Helper()
		found, _, findError := rootCmd.Find(path)
		if findError != nil || found.Name() != path[len(path)-1] {
			t.Fatalf("%v is not registered: %v", path, findError)
		}
		return found.Short, found.Long
	}
	scalewayShort, scalewayLong := helpOf("cluster", "scaleway", "bastion", "diagnose")
	if !strings.Contains(scalewayShort, "managed Public Gateway") || strings.Contains(scalewayLong, "sshd configuration") {
		t.Errorf("scaleway diagnose help must describe the gateway diagnosis, got %q / %q", scalewayShort, scalewayLong)
	}
	_, scalewayStatusLong := helpOf("cluster", "scaleway", "bastion", "status")
	if !strings.Contains(scalewayStatusLong, "test its SSH relay") {
		t.Errorf("scaleway status help must point at the gateway diagnosis, got %q", scalewayStatusLong)
	}
	hetznerShort, hetznerLong := helpOf("cluster", "hetzner", "bastion", "diagnose")
	if strings.Contains(hetznerShort, "Public Gateway") || !strings.Contains(hetznerLong, "sshd configuration") {
		t.Errorf("hetzner diagnose help must describe the SSH diagnosis, got %q / %q", hetznerShort, hetznerLong)
	}
}

// -o json must stay parseable: the human verdict lines would otherwise land
// in the same stream a script is decoding.
func TestClusterBastionStatusCommandStructuredOutputIsClean(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &bastionHealthMock{health: &client.BastionHealthResult{
		ResourceID: "res-1", Kind: "hetzner_bastion", Provider: "hetzner",
		State: "healthy", DiagnoseSupported: true,
	}}
	setMockClient(t, mock)
	// -o is a persistent flag value on a package-level command singleton, so
	// leaving it set would silently turn every later status test into JSON.
	statusCmd, _, findError := rootCmd.Find([]string{"cluster", "hetzner", "bastion", "status"})
	if findError != nil {
		t.Fatalf("locating the status command: %v", findError)
	}
	t.Cleanup(func() { resetTreeFlags(t, statusCmd) })

	commandOutput, commandError := executeCommand("cluster", "hetzner", "bastion", "status", testClusterID, "-o", "json")
	if commandError != nil {
		t.Fatalf("status -o json: %v", commandError)
	}

	var decoded client.BastionHealthResult
	if err := json.Unmarshal([]byte(commandOutput), &decoded); err != nil {
		t.Fatalf("output is not parseable JSON (%v): %s", err, commandOutput)
	}
	if decoded.State != "healthy" || !decoded.DiagnoseSupported {
		t.Errorf("decoded = %+v", decoded)
	}
}

// bastionResizeByProviderMock records which provider's resize call a command
// reached, so a mis-wired ops constructor cannot resize another provider's
// bastion.
type bastionResizeByProviderMock struct {
	calls []string
}

func (m *bastionResizeByProviderMock) record(provider, clusterID, instanceType string, wait bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	m.calls = append(m.calls, fmt.Sprintf("%s:%s:%s:%v", provider, clusterID, instanceType, wait))
	return &client.UpdateBastionInstanceTypeResult{Name: "bastion", InstanceType: instanceType}, false, nil
}

func (m *bastionResizeByProviderMock) UpdateScalewayBastionInstanceType(_ context.Context, clusterID, instanceType string, wait bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	return m.record("scaleway", clusterID, instanceType, wait)
}

func (m *bastionResizeByProviderMock) UpdateAwsBastionInstanceType(_ context.Context, clusterID, instanceType string, wait bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	return m.record("aws", clusterID, instanceType, wait)
}

func (m *bastionResizeByProviderMock) UpdateProxmoxBastionInstanceType(_ context.Context, clusterID, instanceType string, wait bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	return m.record("proxmox", clusterID, instanceType, wait)
}

func (m *bastionResizeByProviderMock) UpdateMorpheusBastionInstanceType(_ context.Context, clusterID, instanceType string, wait bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	return m.record("morpheus", clusterID, instanceType, wait)
}

// Scaleway, AWS, Proxmox and Morpheus carry the platform's bastion
// instance-type route like the other providers, but the CLI had no resize
// for them (ankra-v3qdto.6). Each must reach its own provider's call.
func TestClusterBastionResizeReachesEachNewProvider(t *testing.T) {
	for _, testCase := range []struct {
		provider     string
		instanceType string
	}{
		{provider: "scaleway", instanceType: "VPC-GW-M"},
		{provider: "aws", instanceType: "t3.medium"},
		{provider: "proxmox", instanceType: "px-medium"},
		{provider: "morpheus", instanceType: "42"},
	} {
		t.Run(testCase.provider, func(t *testing.T) {
			writeSelectedClusterJSON(t)
			mock := &bastionResizeByProviderMock{}
			setMockClient(t, mock)
			captureStdout(t, func() {
				if _, runError := executeCommand("cluster", testCase.provider, "bastion", "resize",
					testClusterID, testCase.instanceType, "--wait=true"); runError != nil {
					t.Fatalf("resize: %v", runError)
				}
			})
			want := fmt.Sprintf("%s:%s:%s:true", testCase.provider, testClusterID, testCase.instanceType)
			if len(mock.calls) != 1 || mock.calls[0] != want {
				t.Fatalf("resize calls = %v, want [%s]", mock.calls, want)
			}
		})
	}
}

// The platform reads a Morpheus bastion's instance_type as a numeric plan id
// and fails a name with a server error, so the CLI refuses it as a usage
// error before any write.
func TestClusterBastionResizeRefusesANonNumericMorpheusPlan(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &bastionResizeByProviderMock{}
	setMockClient(t, mock)
	_, runError := executeCommand("cluster", "morpheus", "bastion", "resize", testClusterID, "small-plan", "--wait=true")
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "morpheus plans") {
		t.Fatalf("error = %v, want a usage error pointing at 'morpheus plans'", runError)
	}
	if len(mock.calls) != 0 {
		t.Fatalf("resize calls = %v, want none", mock.calls)
	}
}

// Only digits name a Morpheus plan: a sign passed ParseInt, so "-5" and
// "+5" reached the platform as plan ids. Other providers take any name.
func TestValidateBastionInstanceTypeTakesOnlyDigitsForMorpheus(t *testing.T) {
	for _, refused := range []string{"-5", "+5", "", "4.2", "0x2a", "small-plan"} {
		if validationError := validateBastionInstanceType("morpheus", refused); exitCodeFor(validationError) != exitUsage {
			t.Errorf("morpheus plan %q: error = %v, want a usage error", refused, validationError)
		}
	}
	for _, accepted := range []string{"42", "0042"} {
		if validationError := validateBastionInstanceType("morpheus", accepted); validationError != nil {
			t.Errorf("morpheus plan %q refused: %v", accepted, validationError)
		}
	}
	if validationError := validateBastionInstanceType("aws", "-5"); validationError != nil {
		t.Errorf("aws instance types are not checked here, got %v", validationError)
	}
}

// A blank instance type is refused before anything is sent, on every
// provider: the argument is trimmed, and the platform would answer an empty
// instance_type with a 422 the user saw as exit 1.
func TestBastionResizeRefusesABlankInstanceTypeOnEveryProvider(t *testing.T) {
	for _, provider := range []string{"hetzner", "ovh", "upcloud", "digitalocean", "ankracloud", "scaleway", "aws", "proxmox", "morpheus"} {
		validationError := validateBastionInstanceType(provider, "")
		if exitCodeFor(validationError) != exitUsage || !strings.Contains(validationError.Error(), "blank") {
			t.Errorf("%s: blank instance type: error = %v, want a usage error saying it is blank", provider, validationError)
		}
	}
	writeSelectedClusterJSON(t)
	mock := &bastionResizeByProviderMock{}
	setMockClient(t, mock)
	_, runError := executeCommand("cluster", "scaleway", "bastion", "resize", testClusterID, "   ", "--wait=true")
	if exitCodeFor(runError) != exitUsage {
		t.Fatalf("a blank argument must exit 2, got %v (exit %d)", runError, exitCodeFor(runError))
	}
	if len(mock.calls) != 0 {
		t.Fatalf("resize calls = %v, want none", mock.calls)
	}
}
