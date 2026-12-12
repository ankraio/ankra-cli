package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ankra/internal/client"
)

const proxmoxLoadBalancerCredentialID = "0b7c4d20-5f6a-4b8c-9d0e-1f2a3b4c5d6e"

type proxmoxLoadBalancerMock struct {
	state       *client.ProxmoxLoadBalancerState
	credentials []client.Credential
	readIDs     []string
	updates     []*client.ProxmoxLoadBalancer
	updateIDs   []string
	setupIDs    []string
}

func (mock *proxmoxLoadBalancerMock) GetProxmoxCredentialLoadBalancer(credentialID string) (*client.ProxmoxLoadBalancerState, error) {
	mock.readIDs = append(mock.readIDs, credentialID)
	return mock.state, nil
}

func (mock *proxmoxLoadBalancerMock) UpdateProxmoxCredentialLoadBalancer(credentialID string, settings *client.ProxmoxLoadBalancer) error {
	mock.updateIDs = append(mock.updateIDs, credentialID)
	mock.updates = append(mock.updates, settings)
	return nil
}

func (mock *proxmoxLoadBalancerMock) EnsureProxmoxCredentialInfrastructure(ctx context.Context, credentialID string) error {
	mock.setupIDs = append(mock.setupIDs, credentialID)
	return nil
}

func (mock *proxmoxLoadBalancerMock) ListCredentials(provider *string) ([]client.Credential, error) {
	return mock.credentials, nil
}

func configuredProxmoxLoadBalancerState() *client.ProxmoxLoadBalancerState {
	isEnabled := true
	poolIP, attachMode := "203.0.113.20", "host"
	return &client.ProxmoxLoadBalancerState{
		Configured: true, Enabled: &isEnabled,
		Hosts: []client.ProxmoxLoadBalancerHost{{Node: "pve1", PublicIP: "203.0.113.10"}},
		IPPool: []client.ProxmoxLoadBalancerPoolEntry{{IP: "203.0.113.20", Prefix: 32, Attach: "host", Node: "pve1",
			VirtualMAC: "02:00:00:aa:bb:cc"}},
		Status: map[string]any{"updated_at": "2026-12-11 10:00:00+00", "last_error": nil},
		Allocations: []client.ProxmoxLoadBalancerAllocation{{ClusterID: "c1", ClusterName: "edge",
			PoolIP: &poolIP, AttachMode: &attachMode, State: "ready"}},
	}
}

// TestProxmoxLoadBalancerGetShowsTheSettingsAndEveryClustersAddress pins the
// read of ankra-ujbj6s.25, with the credential named by name.
func TestProxmoxLoadBalancerGetShowsTheSettingsAndEveryClustersAddress(t *testing.T) {
	mock := &proxmoxLoadBalancerMock{state: configuredProxmoxLoadBalancerState(), credentials: []client.Credential{
		{ID: proxmoxLoadBalancerCredentialID, Name: "my-lab", Provider: "proxmox"}}}
	output, runError := runQuotaCommand(t, mock, "credentials", "proxmox", "load-balancer", "get", "my-lab")
	if runError != nil {
		t.Fatalf("get: %v\n%s", runError, output)
	}
	if len(mock.readIDs) != 1 || mock.readIDs[0] != proxmoxLoadBalancerCredentialID {
		t.Fatalf("read %q, want the credential named my-lab", mock.readIDs)
	}
	for _, fragment := range []string{"Load balancer: enabled", "pve1", "203.0.113.10", "203.0.113.20/32",
		"Last reconciler pass: 2026-12-11 10:00:00+00, no error", "edge", "ready", "02:00:00:aa:bb:cc"} {
		if !strings.Contains(output, fragment) {
			t.Fatalf("get must show %q, got:\n%s", fragment, output)
		}
	}
}

// TestProxmoxLoadBalancerGetSaysWhenNothingIsConfigured pins the empty read.
func TestProxmoxLoadBalancerGetSaysWhenNothingIsConfigured(t *testing.T) {
	mock := &proxmoxLoadBalancerMock{state: &client.ProxmoxLoadBalancerState{Status: map[string]any{}}}
	output, runError := runQuotaCommand(t, mock, "credentials", "proxmox", "load-balancer", "get", proxmoxLoadBalancerCredentialID)
	if runError != nil {
		t.Fatalf("get: %v\n%s", runError, output)
	}
	for _, fragment := range []string{"not configured", "Last reconciler pass: none yet", "No cluster holds an address."} {
		if !strings.Contains(output, fragment) {
			t.Fatalf("get must show %q, got:\n%s", fragment, output)
		}
	}
}

// TestProxmoxLoadBalancerSetTakesTheGetOutputBack pins the round trip: the
// JSON 'get -o json' prints is accepted by 'set --file', its read-only
// members ignored, and the settings are sent as given.
func TestProxmoxLoadBalancerSetTakesTheGetOutputBack(t *testing.T) {
	printed, marshalError := json.Marshal(configuredProxmoxLoadBalancerState())
	if marshalError != nil {
		t.Fatal(marshalError)
	}
	path := filepath.Join(t.TempDir(), "lb.json")
	if writeError := os.WriteFile(path, printed, 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	mock := &proxmoxLoadBalancerMock{}
	output, runError := runQuotaCommand(t, mock, "credentials", "proxmox", "load-balancer", "set",
		proxmoxLoadBalancerCredentialID, "--file", path)
	if runError != nil {
		t.Fatalf("set: %v\n%s", runError, output)
	}
	if len(mock.updates) != 1 || mock.updates[0] == nil || !mock.updates[0].Enabled ||
		len(mock.updates[0].Hosts) != 1 || mock.updates[0].IPPool[0].Node != "pve1" {
		t.Fatalf("set sent %+v", mock.updates)
	}
	if !strings.Contains(output, "1 host(s), 1 pool address(es), enabled") {
		t.Fatalf("set must say what it stored, got:\n%s", output)
	}
}

// TestProxmoxLoadBalancerSetReadsYAMLAndRefusesAnUnknownKey pins that a
// misspelt key is refused before anything is sent.
func TestProxmoxLoadBalancerSetReadsYAMLAndRefusesAnUnknownKey(t *testing.T) {
	directory := t.TempDir()
	goodPath := filepath.Join(directory, "good.yaml")
	badPath := filepath.Join(directory, "bad.yaml")
	good := "enabled: true\nhosts:\n  - node: pve1\n    public_ip: 203.0.113.10\nip_pool:\n  - ip: 203.0.113.21\n    attach: bastion\n    gateway: 203.0.113.1\n"
	bad := "enabled: true\nhosts:\n  - node: pve1\n    publicip: 203.0.113.10\n"
	for path, content := range map[string]string{goodPath: good, badPath: bad} {
		if writeError := os.WriteFile(path, []byte(content), 0o600); writeError != nil {
			t.Fatal(writeError)
		}
	}
	mock := &proxmoxLoadBalancerMock{}
	if output, runError := runQuotaCommand(t, mock, "credentials", "proxmox", "load-balancer", "set",
		proxmoxLoadBalancerCredentialID, "--file", goodPath); runError != nil {
		t.Fatalf("set: %v\n%s", runError, output)
	}
	if len(mock.updates) != 1 || mock.updates[0].IPPool[0].Gateway != "203.0.113.1" || mock.updates[0].IPPool[0].Attach != "bastion" {
		t.Fatalf("set sent %+v", mock.updates)
	}
	_, runError := runQuotaCommand(t, mock, "credentials", "proxmox", "load-balancer", "set",
		proxmoxLoadBalancerCredentialID, "--file", badPath)
	if runError == nil || exitCodeFor(runError) != exitUsage || len(mock.updates) != 1 {
		t.Fatalf("an unknown key must exit 2 with nothing sent: %v, %d sends", runError, len(mock.updates))
	}
}

// TestProxmoxLoadBalancerSetRefusesSettingsThatLeaveOutEnabled pins that a
// file without enabled is refused rather than read as switching the load
// balancer off.
func TestProxmoxLoadBalancerSetRefusesSettingsThatLeaveOutEnabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lb.yaml")
	content := "hosts:\n  - node: pve1\n    public_ip: 203.0.113.10\n"
	if writeError := os.WriteFile(path, []byte(content), 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	mock := &proxmoxLoadBalancerMock{}
	_, runError := runQuotaCommand(t, mock, "credentials", "proxmox", "load-balancer", "set",
		proxmoxLoadBalancerCredentialID, "--file", path)
	if runError == nil || exitCodeFor(runError) != exitUsage || len(mock.updates) != 0 ||
		!strings.Contains(runError.Error(), "enabled: true or enabled: false") {
		t.Fatalf("settings without enabled must exit 2 with nothing sent: %v, %d sends", runError, len(mock.updates))
	}
}

// TestProxmoxLoadBalancerSetSaysAnUnconfiguredGetHasNothingToStore pins that
// the get output of a credential with no load balancer is refused for what it
// is, with nothing sent.
func TestProxmoxLoadBalancerSetSaysAnUnconfiguredGetHasNothingToStore(t *testing.T) {
	printed, marshalError := json.Marshal(&client.ProxmoxLoadBalancerState{Status: map[string]any{},
		Allocations: []client.ProxmoxLoadBalancerAllocation{}})
	if marshalError != nil {
		t.Fatal(marshalError)
	}
	path := filepath.Join(t.TempDir(), "lb.json")
	if writeError := os.WriteFile(path, printed, 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	mock := &proxmoxLoadBalancerMock{}
	_, runError := runQuotaCommand(t, mock, "credentials", "proxmox", "load-balancer", "set",
		proxmoxLoadBalancerCredentialID, "--file", path)
	if runError == nil || exitCodeFor(runError) != exitUsage || len(mock.updates) != 0 ||
		!strings.Contains(runError.Error(), "holds no settings") {
		t.Fatalf("an unconfigured get output must exit 2 saying it holds no settings: %v, %d sends", runError, len(mock.updates))
	}
}

// TestProxmoxLoadBalancerClearAsksFirst pins the confirmation: no terminal
// and no --yes changes nothing; --yes sends the clear.
func TestProxmoxLoadBalancerClearAsksFirst(t *testing.T) {
	mock := &proxmoxLoadBalancerMock{}
	_, runError := runQuotaCommand(t, mock, "credentials", "proxmox", "load-balancer", "clear", proxmoxLoadBalancerCredentialID)
	if runError == nil || exitCodeFor(runError) != exitUsage || len(mock.updates) != 0 {
		t.Fatalf("clear without a terminal or --yes must exit 2 and send nothing: %v, %d sends", runError, len(mock.updates))
	}
	if output, clearError := runQuotaCommand(t, mock, "credentials", "proxmox", "load-balancer", "clear",
		proxmoxLoadBalancerCredentialID, "--yes"); clearError != nil {
		t.Fatalf("clear --yes: %v\n%s", clearError, output)
	}
	if len(mock.updates) != 1 || mock.updates[0] != nil {
		t.Fatalf("clear must send no settings, got %+v", mock.updates)
	}
}

// TestProxmoxEnsureInfrastructureRerunsTheSetup pins the setup re-run.
func TestProxmoxEnsureInfrastructureRerunsTheSetup(t *testing.T) {
	mock := &proxmoxLoadBalancerMock{}
	output, runError := runQuotaCommand(t, mock, "credentials", "proxmox", "ensure-infrastructure", proxmoxLoadBalancerCredentialID)
	if runError != nil {
		t.Fatalf("ensure-infrastructure: %v\n%s", runError, output)
	}
	if len(mock.setupIDs) != 1 || mock.setupIDs[0] != proxmoxLoadBalancerCredentialID ||
		!strings.Contains(output, "Proxmox VE setup finished") {
		t.Fatalf("setup ran for %q, output:\n%s", mock.setupIDs, output)
	}
}
