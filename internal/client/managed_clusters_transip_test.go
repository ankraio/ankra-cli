package client

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

// TestCreateManagedCluster_TransIPSendsTheZones pins the TransIP create body
// to what the platform reads: the cluster's zone in location, each pool's
// own zone when it names one, and no provider options block (TransIP has
// none, and refuses a cni).
func TestCreateManagedCluster_TransIPSendsTheZones(t *testing.T) {
	var receivedBody map[string]any
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/v1/clusters/managed/transip" {
			t.Errorf("request = %s %s, want POST /api/v1/clusters/managed/transip", request.Method, request.URL.Path)
		}
		receivedBody = decodeAnkraCloudBody(t, request)
		jsonResponse(t, responseWriter, http.StatusOK, CreateManagedClusterResponse{ClusterID: "cluster-1", Name: "demo"})
	})

	zone := "rtm0"
	if _, createError := testClient.CreateManagedCluster(ManagedK8sProviderTransIP, CreateManagedClusterRequest{
		Name:         "demo",
		CredentialID: "credential-1",
		Location:     "ams0",
		NodePools: []ManagedClusterNodePoolRequest{
			{Name: "workers", Size: "node-k2", Count: 3, ManagedNodePoolPlacement: ManagedNodePoolPlacement{Zone: &zone}},
			{Name: "burst", Size: "node-p4", Count: 1},
		},
	}); createError != nil {
		t.Fatalf("CreateManagedCluster: %v", createError)
	}
	if receivedBody["location"] != "ams0" || receivedBody["credential_id"] != "credential-1" {
		t.Errorf("location/credential_id = %v/%v, want ams0/credential-1", receivedBody["location"], receivedBody["credential_id"])
	}
	for _, absent := range []string{"kapsule", "ankracloud_k8s", "aks", "cni"} {
		if _, present := receivedBody[absent]; present {
			t.Errorf("the TransIP create carries %q: %v", absent, receivedBody[absent])
		}
	}
	pools, _ := receivedBody["node_pools"].([]any)
	if len(pools) != 2 {
		t.Fatalf("node_pools = %v, want two pools", receivedBody["node_pools"])
	}
	first, _ := pools[0].(map[string]any)
	if first["name"] != "workers" || first["size"] != "node-k2" || first["count"] != float64(3) || first["zone"] != "rtm0" {
		t.Errorf("first pool = %v, want workers of 3 node-k2 in rtm0", first)
	}
	second, _ := pools[1].(map[string]any)
	if _, present := second["zone"]; present {
		t.Errorf("a pool that names no zone sends one: %v", second)
	}
}

// TestTransIPDayTwoRoutes pins the path and body of every day-2 call a
// TransIP cluster takes to the platform's generic managed routes.
func TestTransIPDayTwoRoutes(t *testing.T) {
	type received struct {
		method, path string
		body         map[string]any
	}
	var calls []received
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		call := received{method: request.Method, path: request.URL.Path}
		if raw, _ := io.ReadAll(request.Body); len(raw) > 0 {
			if decodeError := json.Unmarshal(raw, &call.body); decodeError != nil {
				t.Errorf("decode %s %s body: %v", request.Method, request.URL.Path, decodeError)
			}
		}
		calls = append(calls, call)
		jsonResponse(t, responseWriter, http.StatusOK, map[string]any{"cluster_id": "cluster-1"})
	})

	zone := "rtm0"
	if _, callError := testClient.AddManagedNodePool(ManagedK8sProviderTransIP, "cluster-1", AddManagedNodePoolRequest{
		Name: "burst", Size: "node-p4", Count: 2, ManagedNodePoolPlacement: ManagedNodePoolPlacement{Zone: &zone},
	}); callError != nil {
		t.Fatalf("AddManagedNodePool: %v", callError)
	}
	if _, callError := testClient.ScaleManagedNodePool(ManagedK8sProviderTransIP, "cluster-1", "burst", 4); callError != nil {
		t.Fatalf("ScaleManagedNodePool: %v", callError)
	}
	if _, callError := testClient.UpgradeManagedK8sVersion(ManagedK8sProviderTransIP, "cluster-1", "1.37.2"); callError != nil {
		t.Fatalf("UpgradeManagedK8sVersion: %v", callError)
	}
	if _, callError := testClient.DeleteManagedNodePool(ManagedK8sProviderTransIP, "cluster-1", "burst"); callError != nil {
		t.Fatalf("DeleteManagedNodePool: %v", callError)
	}

	want := []struct{ method, path string }{
		{http.MethodPost, "/api/v1/clusters/managed/transip/cluster-1/node-pools"},
		{http.MethodPost, "/api/v1/clusters/managed/transip/cluster-1/node-pools/burst/scale"},
		{http.MethodPost, "/api/v1/clusters/managed/transip/cluster-1/upgrade"},
		{http.MethodDelete, "/api/v1/clusters/managed/transip/cluster-1/node-pools/burst"},
	}
	if len(calls) != len(want) {
		t.Fatalf("calls = %+v, want %d", calls, len(want))
	}
	for index, expected := range want {
		if calls[index].method != expected.method || calls[index].path != expected.path {
			t.Errorf("call %d = %s %s, want %s %s", index, calls[index].method, calls[index].path, expected.method, expected.path)
		}
	}
	if add := calls[0].body; add["name"] != "burst" || add["size"] != "node-p4" || add["count"] != float64(2) || add["zone"] != "rtm0" {
		t.Errorf("add body = %v, want burst of 2 node-p4 in rtm0", add)
	}
	if scale := calls[1].body; len(scale) != 1 || scale["count"] != float64(4) {
		t.Errorf("scale body = %v, want {count: 4}", scale)
	}
	if upgrade := calls[2].body; upgrade["version"] != "1.37.2" {
		t.Errorf("upgrade body = %v, want version 1.37.2", upgrade)
	}
}
