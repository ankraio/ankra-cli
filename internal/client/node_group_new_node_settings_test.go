package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The new-node settings go to the group's host-config route with only the
// settings given, an empty value included, so the platform keeps the others
// (ankra-ujbj6s.20).
func TestUpdateNodeGroupNewNodeSettingsSendsOnlyTheSettingsGiven(t *testing.T) {
	var methods, paths, bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		methods = append(methods, request.Method)
		paths = append(paths, request.URL.Path)
		bodies = append(bodies, string(body))
		_, _ = responseWriter.Write([]byte(`{"group_name":"ci workspaces","cpu_pool":"amd-f25-2222222222",` +
			`"disk_gibibytes":200,"swap_gibibytes":0,"existing_workers":3,"message":"New nodes ..."}`))
	}))
	defer server.Close()
	apiClient := New("test-token", server.URL)
	pool, cleared, size := "amd-f25-2222222222", "", 200

	result, sendError := apiClient.UpdateNodeGroupNewNodeSettings(context.Background(), "ankracloud", "cluster-1",
		"ci workspaces", NodeGroupNewNodeSettingsRequest{CPUPool: &pool, DiskGibibytes: &size})
	if sendError != nil {
		t.Fatalf("update failed: %v", sendError)
	}
	if result.CPUPool != pool || result.DiskGibibytes != 200 || result.ExistingWorkers != 3 {
		t.Errorf("result = %+v", result)
	}
	_, _ = apiClient.UpdateNodeGroupNewNodeSettings(context.Background(), "ankracloud", "cluster-1",
		"ci workspaces", NodeGroupNewNodeSettingsRequest{DiskTier: &cleared})

	wantBodies := []string{`{"cpu_pool":"amd-f25-2222222222","disk_gibibytes":200}`, `{"disk_tier":""}`}
	if len(bodies) != len(wantBodies) {
		t.Fatalf("requests = %d, want %d", len(bodies), len(wantBodies))
	}
	for index, body := range bodies {
		if methods[index] != http.MethodPut ||
			paths[index] != "/api/v1/clusters/ankracloud/cluster-1/node-groups/ci workspaces/host-config" {
			t.Errorf("request %d = %s %s", index, methods[index], paths[index])
		}
		if body != wantBodies[index] {
			t.Errorf("request %d body = %s, want %s", index, body, wantBodies[index])
		}
	}
}
