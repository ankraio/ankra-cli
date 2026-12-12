package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// TestProxmoxLoadBalancerRoutesUseTheBearerTwins pins the CLI to the /api/v1
// routes of ankra-ujbj6s.25: the read, the write that sets and clears, and
// the setup re-run.
func TestProxmoxLoadBalancerRoutesUseTheBearerTwins(t *testing.T) {
	const credentialID = "0b7c4d20-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	var requests []string
	var bodies []map[string]any
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		if r.Method != http.MethodGet {
			rawBody, _ := io.ReadAll(r.Body)
			body := map[string]any{}
			if decodeError := json.Unmarshal(rawBody, &body); decodeError != nil {
				t.Fatalf("decode request body: %v", decodeError)
			}
			bodies = append(bodies, body)
			jsonResponse(t, w, http.StatusOK, map[string]any{"success": true})
			return
		}
		jsonResponse(t, w, http.StatusOK, map[string]any{
			"configured": true, "enabled": true,
			"hosts":       []any{map[string]any{"node": "pve1", "public_ip": "203.0.113.10"}},
			"ip_pool":     []any{map[string]any{"ip": "203.0.113.20", "prefix": 32, "attach": "host", "node": "pve1", "gateway": "", "virtual_mac": ""}},
			"status":      map[string]any{},
			"allocations": []any{map[string]any{"cluster_id": "c1", "cluster_name": "edge", "pool_ip": "203.0.113.20", "attach_mode": "host", "dns_targets": []any{}, "state": "ready", "last_error": nil}},
		})
	})

	state, readError := testClient.GetProxmoxCredentialLoadBalancer(credentialID)
	if readError != nil {
		t.Fatalf("GetProxmoxCredentialLoadBalancer: %v", readError)
	}
	if !state.Configured || state.Enabled == nil || !*state.Enabled || len(state.Hosts) != 1 ||
		len(state.IPPool) != 1 || len(state.Allocations) != 1 || *state.Allocations[0].PoolIP != "203.0.113.20" {
		t.Fatalf("state not decoded: %+v", state)
	}
	settings := &ProxmoxLoadBalancer{Enabled: true, Hosts: state.Hosts, IPPool: state.IPPool}
	if updateError := testClient.UpdateProxmoxCredentialLoadBalancer(credentialID, settings); updateError != nil {
		t.Fatalf("UpdateProxmoxCredentialLoadBalancer: %v", updateError)
	}
	if clearError := testClient.UpdateProxmoxCredentialLoadBalancer(credentialID, nil); clearError != nil {
		t.Fatalf("clearing: %v", clearError)
	}
	if setupError := testClient.EnsureProxmoxCredentialInfrastructure(context.Background(), credentialID); setupError != nil {
		t.Fatalf("EnsureProxmoxCredentialInfrastructure: %v", setupError)
	}

	base := "/api/v1/credentials/proxmox/" + credentialID
	want := []string{"GET " + base + "/load-balancer", "PUT " + base + "/load-balancer", "PUT " + base + "/load-balancer",
		"POST " + base + "/ensure-infrastructure"}
	if strings.Join(requests, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests = %q, want %q", requests, want)
	}
	stored, isObject := bodies[0]["load_balancer"].(map[string]any)
	if !isObject || stored["enabled"] != true {
		t.Fatalf("a set must send the settings object, got %v", bodies[0])
	}
	pool := stored["ip_pool"].([]any)[0].(map[string]any)
	if _, hasGateway := pool["gateway"]; hasGateway {
		t.Fatalf("an empty gateway must be left out, not sent as \"\": %v", pool)
	}
	if cleared, present := bodies[1]["load_balancer"]; !present || cleared != nil {
		t.Fatalf("a clear must send load_balancer null, got %v", bodies[1])
	}
}

// TestProxmoxLoadBalancerWriteCarriesThePlatformsReason pins that a refused
// write reads as the platform's own sentence.
func TestProxmoxLoadBalancerWriteCarriesThePlatformsReason(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(t, w, http.StatusConflict, map[string]any{"detail": "Cluster edge still holds 203.0.113.20"})
	})
	updateError := testClient.UpdateProxmoxCredentialLoadBalancer("cred", nil)
	if updateError == nil || !strings.Contains(updateError.Error(), "Cluster edge still holds 203.0.113.20") {
		t.Fatalf("want the platform's reason, got %v", updateError)
	}
}
