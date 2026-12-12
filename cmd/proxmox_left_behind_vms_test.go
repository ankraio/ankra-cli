package cmd

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

const leftBehindClusterID = "7c1e3f52-1d0a-4c55-9a43-5b0c8d3e2f10"

// leftBehindVMsMock answers the left-behind read for one cluster, as the
// platform does after the deprovision removed the cluster record: there is no
// cluster to look up by name, only the id.
type leftBehindVMsMock struct {
	result    *client.ProxmoxLeftBehindVMs
	readError error
	readID    string
}

func (m *leftBehindVMsMock) ListProxmoxLeftBehindVMs(clusterID string) (*client.ProxmoxLeftBehindVMs, error) {
	m.readID = clusterID
	if m.readError != nil {
		return nil, m.readError
	}
	return m.result, nil
}

func twoLeftBehindVMs() *client.ProxmoxLeftBehindVMs {
	recorded := time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC)
	return &client.ProxmoxLeftBehindVMs{
		ClusterID: leftBehindClusterID,
		VMs: []client.ProxmoxLeftBehindVM{
			{ProxmoxVMID: "105", Node: "pve1", Reason: "Proxmox VE host unreachable", RecordedAt: recorded},
			{ProxmoxVMID: "106", Node: "pve2", Reason: "jumphost unreachable", RecordedAt: recorded},
		},
		CleanupHint: "Once the host is reachable, delete it in Proxmox VE (qm destroy <vmid> --purge on its node).",
	}
}

func TestProxmoxLeftBehindVMsNamesEveryVMItsNodeAndTheCleanUp(t *testing.T) {
	mock := &leftBehindVMsMock{result: twoLeftBehindVMs()}
	output, runError := runConfirmCommand(t, mock, "", []*cobra.Command{proxmoxLeftBehindVMsCmd},
		"cluster", "proxmox", "left-behind-vms", leftBehindClusterID)
	if runError != nil {
		t.Fatalf("left-behind-vms: %v\n%s", runError, output)
	}
	if mock.readID != leftBehindClusterID {
		t.Fatalf("read cluster %q, want the id as given %q", mock.readID, leftBehindClusterID)
	}
	for _, want := range []string{"105", "pve1", "Proxmox VE host unreachable", "106", "pve2",
		"jumphost unreachable", "2026-12-11 09:30 UTC", "qm destroy <vmid> --purge"} {
		if !strings.Contains(output, want) {
			t.Errorf("output does not name %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "most recent") {
		t.Errorf("a complete list was called truncated:\n%s", output)
	}
}

func TestProxmoxLeftBehindVMsSaysWhenTheListIsNotTheWholeOfIt(t *testing.T) {
	result := twoLeftBehindVMs()
	result.Truncated = true
	output, runError := runConfirmCommand(t, &leftBehindVMsMock{result: result}, "",
		[]*cobra.Command{proxmoxLeftBehindVMsCmd}, "cluster", "proxmox", "left-behind-vms", leftBehindClusterID)
	if runError != nil {
		t.Fatalf("left-behind-vms: %v", runError)
	}
	if !strings.Contains(output, "these are the 2 most recent") {
		t.Fatalf("a truncated list reads as the whole of it:\n%s", output)
	}
}

func TestProxmoxLeftBehindVMsSaysNothingWasLeftBehind(t *testing.T) {
	mock := &leftBehindVMsMock{result: &client.ProxmoxLeftBehindVMs{ClusterID: leftBehindClusterID,
		VMs: []client.ProxmoxLeftBehindVM{}}}
	output, runError := runConfirmCommand(t, mock, "", []*cobra.Command{proxmoxLeftBehindVMsCmd},
		"cluster", "proxmox", "left-behind-vms", leftBehindClusterID)
	if runError != nil {
		t.Fatalf("left-behind-vms: %v", runError)
	}
	if !strings.Contains(output, "No VMs were left behind") {
		t.Fatalf("an empty list does not say so:\n%s", output)
	}
}

func TestProxmoxLeftBehindVMsJSONCarriesTheVMsAndTheHint(t *testing.T) {
	output, runError := runConfirmCommand(t, &leftBehindVMsMock{result: twoLeftBehindVMs()}, "",
		[]*cobra.Command{proxmoxLeftBehindVMsCmd},
		"cluster", "proxmox", "left-behind-vms", leftBehindClusterID, "-o", "json")
	if runError != nil {
		t.Fatalf("left-behind-vms -o json: %v", runError)
	}
	var decoded client.ProxmoxLeftBehindVMs
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("-o json is not JSON: %v\n%s", decodeError, output)
	}
	if len(decoded.VMs) != 2 || decoded.VMs[0].ProxmoxVMID != "105" || decoded.VMs[1].Node != "pve2" {
		t.Fatalf("-o json lost the VMs: %+v", decoded.VMs)
	}
	if decoded.CleanupHint == "" {
		t.Fatal("-o json lost the clean-up hint")
	}
}

func TestProxmoxLeftBehindVMsOfAnUnknownClusterExitsNotFound(t *testing.T) {
	mock := &leftBehindVMsMock{readError: client.NewUnexpectedResponseError(404, "Cluster not found")}
	_, runError := runConfirmCommand(t, mock, "", []*cobra.Command{proxmoxLeftBehindVMsCmd},
		"cluster", "proxmox", "left-behind-vms", leftBehindClusterID)
	if runError == nil {
		t.Fatal("an unknown cluster listed")
	}
	if code := exitCodeFor(runError); code != exitNotFound {
		t.Fatalf("exit %d for an unknown cluster, want %d: %v", code, exitNotFound, runError)
	}
}

// The teardown runs after the deprovision returns, so the VMs a forced one
// leaves behind are known only later: the deprovision says where to read
// them, and only when it was forced.
func TestForcedProxmoxDeprovisionNamesTheLeftBehindRead(t *testing.T) {
	for _, forced := range []bool{true, false} {
		mock := &cloudDeprovisionDispatchMock{
			cluster: client.ClusterListItem{ID: "c-1", Name: "demo", Kind: string(cloudClusterKindProxmox)},
		}
		forceArgument := "--force=false"
		if forced {
			forceArgument = "--force=true"
		}
		var runError error
		output := captureStdout(t, func() {
			_, runError = runConfirmCommand(t, mock, "", []*cobra.Command{clusterDeprovisionCmd},
				"cluster", "deprovision", "demo", "--yes", forceArgument)
		})
		if runError != nil {
			t.Fatalf("deprovision %s: %v", forceArgument, runError)
		}
		named := strings.Contains(output, "ankra cluster proxmox left-behind-vms c-1")
		if named != forced {
			t.Fatalf("deprovision %s named the left-behind read: %v, want %v\n%s", forceArgument, named, forced, output)
		}
	}
}

// With -o json the hint goes to stderr, so stdout stays the platform's answer
// and nothing else.
func TestForcedProxmoxDeprovisionKeepsJSONClean(t *testing.T) {
	withTempHome(t)
	setMockClient(t, &cloudDeprovisionDispatchMock{
		cluster: client.ClusterListItem{ID: "c-1", Name: "demo", Kind: string(cloudClusterKindProxmox)},
	})
	standardOutput, standardError := new(bytes.Buffer), new(bytes.Buffer)
	rootCmd.SetOut(standardOutput)
	rootCmd.SetErr(standardError)
	rootCmd.SetIn(strings.NewReader(""))
	rootCmd.SetArgs([]string{"cluster", "deprovision", "demo", "--yes", "--force=true", "-o", "json"})
	t.Cleanup(func() {
		resetTreeFlags(t, clusterDeprovisionCmd)
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
	})
	if runError := rootCmd.Execute(); runError != nil {
		t.Fatalf("deprovision -o json: %v\n%s", runError, standardError.String())
	}
	var decoded client.ProviderDeprovisionClusterResponse
	if decodeError := json.Unmarshal(standardOutput.Bytes(), &decoded); decodeError != nil {
		t.Fatalf("stdout is not the JSON answer: %v\n%s", decodeError, standardOutput.String())
	}
	if !strings.Contains(standardError.String(), "ankra cluster proxmox left-behind-vms c-1") {
		t.Fatalf("stderr does not name the left-behind read:\n%s", standardError.String())
	}
}
