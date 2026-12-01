package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"ankra/internal/client"
)

// managedTierMock serves the control plane tier change, the managed status
// and options reads, and a create that answers with warnings.
type managedTierMock struct {
	controlPlaneRequests []client.ChangeManagedControlPlaneRequest
	controlPlaneResponse *client.ChangeManagedControlPlaneResponse

	statusResponse *client.ManagedClusterStatusResponse

	optionsCredentialIDs []string
	optionsResponse      *client.ManagedOptionsResponse

	createWarnings []client.ManagedClusterCreateWarning
}

func (m *managedTierMock) ChangeManagedControlPlane(provider client.ManagedK8sProvider, clusterID string, request client.ChangeManagedControlPlaneRequest) (*client.ChangeManagedControlPlaneResponse, error) {
	m.controlPlaneRequests = append(m.controlPlaneRequests, request)
	return m.controlPlaneResponse, nil
}

func (m *managedTierMock) GetManagedClusterStatus(provider client.ManagedK8sProvider, clusterID string) (*client.ManagedClusterStatusResponse, error) {
	return m.statusResponse, nil
}

func (m *managedTierMock) GetManagedOptions(provider client.ManagedK8sProvider, credentialID, region string) (*client.ManagedOptionsResponse, error) {
	m.optionsCredentialIDs = append(m.optionsCredentialIDs, credentialID)
	return m.optionsResponse, nil
}

func (m *managedTierMock) CreateManagedCluster(provider client.ManagedK8sProvider, request client.CreateManagedClusterRequest) (*client.CreateManagedClusterResponse, error) {
	return &client.CreateManagedClusterResponse{ClusterID: testClusterID, Name: request.Name, Warnings: m.createWarnings}, nil
}

const tierChangeOperationID = "6a1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"

func TestManagedControlPlane_DevelopmentAsksAndSendsTheConfirmation(t *testing.T) {
	mock := &managedTierMock{controlPlaneResponse: &client.ChangeManagedControlPlaneResponse{
		ClusterID: testClusterID, Tier: "development", OperationID: tierChangeOperationID,
	}}
	resetConfirmFlag(t, managedControlPlaneCmd)
	var promptOutput string
	out := captureStdout(t, func() {
		var err error
		promptOutput, err = runWithInput(t, mock, "y\n",
			"cluster", "managed", "control-plane", testClusterID, "--tier", "development")
		if err != nil {
			t.Fatalf("execute failed: %v", err)
		}
	})
	if !strings.Contains(promptOutput, "one replica") {
		t.Errorf("the prompt does not say what going to development loses:\n%s", promptOutput)
	}
	if len(mock.controlPlaneRequests) != 1 {
		t.Fatalf("control plane calls = %d, want 1", len(mock.controlPlaneRequests))
	}
	request := mock.controlPlaneRequests[0]
	if request.Tier != "development" || !request.ConfirmAvailabilityReduction {
		t.Errorf("request = %+v, want development with confirm_availability_reduction", request)
	}
	for _, want := range []string{
		"move to the development control plane started.",
		"Operation: " + tierChangeOperationID,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestManagedControlPlane_DeclineSendsNothing(t *testing.T) {
	mock := &managedTierMock{}
	resetConfirmFlag(t, managedControlPlaneCmd)
	_, err := runWithInput(t, mock, "n\n",
		"cluster", "managed", "control-plane", testClusterID, "--tier", "development")
	if !errors.Is(err, errCancelled) {
		t.Fatalf("expected errCancelled on decline, got %v", err)
	}
	if exitCodeFor(err) != exitCancelled {
		t.Errorf("exit code = %d, want %d", exitCodeFor(err), exitCancelled)
	}
	if len(mock.controlPlaneRequests) != 0 {
		t.Errorf("control plane calls = %d, want none after a decline", len(mock.controlPlaneRequests))
	}
}

func TestManagedControlPlane_ProductionDoesNotConfirmAReduction(t *testing.T) {
	mock := &managedTierMock{controlPlaneResponse: &client.ChangeManagedControlPlaneResponse{ClusterID: testClusterID}}
	resetConfirmFlag(t, managedControlPlaneCmd)
	out := captureStdout(t, func() {
		_, err := runWithInput(t, mock, "",
			"cluster", "managed", "control-plane", testClusterID, "--tier", "production", "--yes")
		if err != nil {
			t.Fatalf("execute failed: %v", err)
		}
	})
	if len(mock.controlPlaneRequests) != 1 || mock.controlPlaneRequests[0].ConfirmAvailabilityReduction {
		t.Errorf("requests = %+v, want one production request without the reduction confirmation", mock.controlPlaneRequests)
	}
	if !strings.Contains(out, "The platform's answer named no operation to follow.") {
		t.Errorf("output does not say the answer named no operation:\n%s", out)
	}
}

func TestManagedControlPlane_RefusesAnUnknownTierAndOtherProviders(t *testing.T) {
	cases := [][]string{
		{"--tier", "premium", "--yes"},
		{"--tier", "production", "--provider", "doks", "--yes"},
	}
	for _, flags := range cases {
		mock := &managedTierMock{}
		resetConfirmFlag(t, managedControlPlaneCmd)
		arguments := append([]string{"cluster", "managed", "control-plane", testClusterID}, flags...)
		_, err := runWithInput(t, mock, "", arguments...)
		if exitCodeFor(err) != exitUsage {
			t.Errorf("%v: exit code = %d (%v), want %d", flags, exitCodeFor(err), err, exitUsage)
		}
		if len(mock.controlPlaneRequests) != 0 {
			t.Errorf("%v: control plane calls = %d, want none", flags, len(mock.controlPlaneRequests))
		}
	}
}

func TestManagedStatus_ShowsPlacementWhenPresent(t *testing.T) {
	since := "2026-11-30T08:00:00Z"
	billingNote := "Billed as development until the replicas are spread."
	version := "1.33.2"
	mock := &managedTierMock{statusResponse: &client.ManagedClusterStatusResponse{
		ClusterID: testClusterID, ProviderClusterID: "k-1", Status: "running", Version: &version,
		NodePools: []client.ManagedClusterNodePoolSummary{{Name: "workers", Size: "c2-m4", Count: 2}},
		Placement: &client.ManagedClusterPlacement{
			State: "pending_spread", Reasons: []string{"one host has room"}, Since: &since, BillingNote: &billingNote,
		},
	}}
	resetConfirmFlag(t, managedStatusCmd)
	out := captureStdout(t, func() {
		_, err := runWithInput(t, mock, "",
			"cluster", "managed", "status", testClusterID, "--provider", "ankracloud_k8s")
		if err != nil {
			t.Fatalf("execute failed: %v", err)
		}
	})
	for _, want := range []string{
		"Placement:",
		"State: waiting for room to spread the control plane replicas",
		"Since: " + since,
		"Why: one host has room",
		"Billing: " + billingNote,
		"workers  size c2-m4  count 2",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestManagedStatus_OmitsPlacementFromAnOlderPlatform(t *testing.T) {
	mock := &managedTierMock{statusResponse: &client.ManagedClusterStatusResponse{
		ClusterID: testClusterID, ProviderClusterID: "k-1", Status: "running",
	}}
	resetConfirmFlag(t, managedStatusCmd)
	out := captureStdout(t, func() {
		_, err := runWithInput(t, mock, "",
			"cluster", "managed", "status", testClusterID, "--provider", "doks")
		if err != nil {
			t.Fatalf("execute failed: %v", err)
		}
	})
	if strings.Contains(out, "Placement") || strings.Contains(out, "Billing") {
		t.Errorf("output shows a placement the platform did not send:\n%s", out)
	}
	if !strings.Contains(out, "Version: -") {
		t.Errorf("output does not show the missing version as a dash:\n%s", out)
	}
}

func TestManagedOptions_MarksEarlyAccessTiers(t *testing.T) {
	mock := &managedTierMock{optionsResponse: &client.ManagedOptionsResponse{
		Locations:      []client.ManagedLocationOption{{Slug: "se-sto1", Name: "se-sto1"}},
		VersionOptions: []client.ManagedVersionOption{{Version: "1.33.2", IsDefault: true}},
		ControlPlanes: []client.ManagedControlPlaneOption{
			{ControlPlane: "development", Replicas: 1, FeeMonthly: 0},
			{ControlPlane: "production", Replicas: 3, FeeMonthly: 29, IsDefault: true, ProductionRecommended: true, EarlyAccess: true},
		},
	}}
	resetConfirmFlag(t, managedOptionsCmd)
	out := captureStdout(t, func() {
		_, err := runWithInput(t, mock, "",
			"cluster", "managed", "options", "--provider", "ankracloud_k8s")
		if err != nil {
			t.Fatalf("execute failed: %v", err)
		}
	})
	if len(mock.optionsCredentialIDs) != 1 || mock.optionsCredentialIDs[0] != "" {
		t.Errorf("credential ids = %v, want one call without a credential", mock.optionsCredentialIDs)
	}
	for _, want := range []string{
		"Locations: se-sto1",
		"Kubernetes versions: 1.33.2 (default)",
		"early access; default; for production",
		"not for production",
		"29.00",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	developmentLine := ""
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "development") {
			developmentLine = line
		}
	}
	if strings.Contains(developmentLine, "early access") {
		t.Errorf("the development tier is marked early access: %q", developmentLine)
	}
}

func TestManagedOptions_RequiresACredentialOutsideAnkraCloud(t *testing.T) {
	mock := &managedTierMock{}
	resetConfirmFlag(t, managedOptionsCmd)
	_, err := runWithInput(t, mock, "", "cluster", "managed", "options", "--provider", "doks")
	if exitCodeFor(err) != exitUsage {
		t.Errorf("exit code = %d (%v), want %d", exitCodeFor(err), err, exitUsage)
	}
	if len(mock.optionsCredentialIDs) != 0 {
		t.Errorf("options calls = %d, want none", len(mock.optionsCredentialIDs))
	}
}

func TestManagedOptions_StructuredOutputKeepsEarlyAccess(t *testing.T) {
	mock := &managedTierMock{optionsResponse: &client.ManagedOptionsResponse{
		ControlPlanes: []client.ManagedControlPlaneOption{{ControlPlane: "production", Replicas: 3, EarlyAccess: true}},
	}}
	resetConfirmFlag(t, managedOptionsCmd)
	setMockClient(t, mock)
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetIn(strings.NewReader(""))
	rootCmd.SetArgs([]string{"cluster", "managed", "options", "--provider", "ankracloud_k8s", "-o", "json"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	var decoded client.ManagedOptionsResponse
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout.String())
	}
	if len(decoded.ControlPlanes) != 1 || !decoded.ControlPlanes[0].EarlyAccess {
		t.Errorf("decoded = %+v, want the early access tier", decoded.ControlPlanes)
	}
}

func TestManagedCreate_PrintsTheWarningsItWasAnswered(t *testing.T) {
	mock := &managedTierMock{createWarnings: []client.ManagedClusterCreateWarning{
		{Code: "credit_runway_short", Message: "Your credit runs out in 3 days."},
	}}
	resetConfirmFlag(t, managedCreateCmd)
	out := captureStdout(t, func() {
		_, err := runWithInput(t, mock, "",
			"cluster", "managed", "create", "--provider", "ankracloud_k8s", "--name", "demo",
			"--location", "se-sto1", "--node-pool-size", "c2-m4")
		if err != nil {
			t.Fatalf("execute failed: %v", err)
		}
	})
	if !strings.Contains(out, "Warnings:") || !strings.Contains(out, "Your credit runs out in 3 days.") {
		t.Errorf("output does not carry the create warning:\n%s", out)
	}
}

func TestManagedCreate_NoWarningsPrintsNoWarningSection(t *testing.T) {
	mock := &managedTierMock{}
	resetConfirmFlag(t, managedCreateCmd)
	out := captureStdout(t, func() {
		_, err := runWithInput(t, mock, "",
			"cluster", "managed", "create", "--provider", "ankracloud_k8s", "--name", "demo",
			"--location", "se-sto1", "--node-pool-size", "c2-m4")
		if err != nil {
			t.Fatalf("execute failed: %v", err)
		}
	})
	if strings.Contains(out, "Warnings:") {
		t.Errorf("output prints a warning section without warnings:\n%s", out)
	}
}
