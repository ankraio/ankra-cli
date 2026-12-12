package client

import (
	"errors"
	"net/http"
	"testing"
)

// TestListProxmoxLeftBehindVMsReadsTheRecordByClusterID pins the read of
// ankra-ujbj6s.24 to its bearer route and its answer's shape.
func TestListProxmoxLeftBehindVMsReadsTheRecordByClusterID(t *testing.T) {
	const clusterID = "7c1e3f52-1d0a-4c55-9a43-5b0c8d3e2f10"
	var requested string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requested = r.Method + " " + r.URL.Path
		jsonResponse(t, w, http.StatusOK, map[string]any{
			"cluster_id": clusterID,
			"vms": []any{map[string]any{"proxmox_vmid": "105", "node": "pve1",
				"reason": "Proxmox VE host unreachable", "recorded_at": "2026-12-11T09:30:00Z"}},
			"truncated":    true,
			"cleanup_hint": "delete it in Proxmox VE",
		})
	})

	result, readError := testClient.ListProxmoxLeftBehindVMs(clusterID)
	if readError != nil {
		t.Fatalf("ListProxmoxLeftBehindVMs: %v", readError)
	}
	if requested != "GET /api/v1/clusters/proxmox/"+clusterID+"/left-behind-vms" {
		t.Fatalf("requested %q", requested)
	}
	if len(result.VMs) != 1 || result.VMs[0].ProxmoxVMID != "105" || result.VMs[0].Node != "pve1" ||
		result.VMs[0].RecordedAt.IsZero() || !result.Truncated || result.CleanupHint == "" {
		t.Fatalf("answer not decoded: %+v", result)
	}
}

// TestListProxmoxLeftBehindVMsCarriesTheNotFound keeps the platform's 404
// on the error, so the command exits not-found rather than failing.
func TestListProxmoxLeftBehindVMsCarriesTheNotFound(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(t, w, http.StatusNotFound, map[string]any{"detail": "Cluster not found"})
	})
	_, readError := testClient.ListProxmoxLeftBehindVMs("7c1e3f52-1d0a-4c55-9a43-5b0c8d3e2f10")
	var unexpected *UnexpectedResponseError
	if !errors.As(readError, &unexpected) || unexpected.StatusCode != http.StatusNotFound {
		t.Fatalf("a 404 answered %v", readError)
	}
}
