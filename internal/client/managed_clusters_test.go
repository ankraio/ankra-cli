package client

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func intPtr(value int) *int    { return &value }
func boolPtr(value bool) *bool { return &value }

func TestCreateManagedCluster_SendsKapsuleAndAutoscaling(t *testing.T) {
	var receivedBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/api/v1/clusters/managed/kapsule" {
			t.Errorf("path = %s, want /api/v1/clusters/managed/kapsule", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&receivedBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		jsonResponse(t, w, http.StatusOK, CreateManagedClusterResponse{ClusterID: "cluster-1", Name: "demo"})
	}
	testClient := newTestClient(t, handler)

	request := CreateManagedClusterRequest{
		Name:         "demo",
		CredentialID: "cred-1",
		Location:     "fr-par",
		NodePools: []ManagedClusterNodePoolRequest{
			{
				Name:        "workers",
				Size:        "DEV1-M",
				Count:       2,
				Autoscaling: &ManagedNodePoolAutoscaling{Enabled: true, MinCount: 1, MaxCount: 5},
			},
		},
		Kapsule: &KapsuleClusterOptions{PrivateNetworkID: "pn-123"},
	}
	result, err := testClient.CreateManagedCluster(ManagedK8sProviderKapsule, request)
	if err != nil {
		t.Fatalf("CreateManagedCluster: %v", err)
	}
	if result.ClusterID != "cluster-1" {
		t.Errorf("ClusterID = %s, want cluster-1", result.ClusterID)
	}

	kapsule, _ := receivedBody["kapsule"].(map[string]any)
	if kapsule == nil || kapsule["private_network_id"] != "pn-123" {
		t.Errorf("kapsule body = %v, want private_network_id pn-123", receivedBody["kapsule"])
	}
	pools, _ := receivedBody["node_pools"].([]any)
	if len(pools) != 1 {
		t.Fatalf("node_pools = %v, want one pool", receivedBody["node_pools"])
	}
	pool, _ := pools[0].(map[string]any)
	autoscaling, _ := pool["autoscaling"].(map[string]any)
	if autoscaling == nil {
		t.Fatalf("pool body = %v, want autoscaling member", pool)
	}
	if enabled, _ := autoscaling["enabled"].(bool); !enabled {
		t.Errorf("autoscaling.enabled = %v, want true", autoscaling["enabled"])
	}
	if minCount, _ := autoscaling["min_count"].(float64); minCount != 1 {
		t.Errorf("autoscaling.min_count = %v, want 1", autoscaling["min_count"])
	}
	if maxCount, _ := autoscaling["max_count"].(float64); maxCount != 5 {
		t.Errorf("autoscaling.max_count = %v, want 5", autoscaling["max_count"])
	}
}

func TestAddManagedNodePool_OmitsAutoscalingWhenUnset(t *testing.T) {
	var receivedBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&receivedBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		jsonResponse(t, w, http.StatusOK, AddManagedNodePoolResponse{ClusterID: "cluster-1", NodePoolName: "workers", Count: 2})
	}
	testClient := newTestClient(t, handler)

	if _, err := testClient.AddManagedNodePool(ManagedK8sProviderGke, "cluster-1",
		AddManagedNodePoolRequest{Name: "workers", Size: "e2-medium", Count: 2}); err != nil {
		t.Fatalf("AddManagedNodePool: %v", err)
	}
	if _, present := receivedBody["autoscaling"]; present {
		t.Errorf("autoscaling should be omitted when unset, body = %v", receivedBody)
	}
}

func TestUpdateManagedNodePool_SendsPatchWithChangedFieldsOnly(t *testing.T) {
	var receivedBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("method = %s, want PATCH", r.Method)
		}
		wantPath := "/api/v1/clusters/managed/kapsule/cluster-1/node-pools/workers"
		if r.URL.Path != wantPath {
			t.Errorf("path = %s, want %s", r.URL.Path, wantPath)
		}
		if contentType := r.Header.Get("Content-Type"); contentType != "application/json" {
			t.Errorf("content type = %s, want application/json", contentType)
		}
		if err := json.NewDecoder(r.Body).Decode(&receivedBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		jsonResponse(t, w, http.StatusOK, UpdateManagedNodePoolResponse{
			ClusterID:    "cluster-1",
			NodePoolName: "workers",
			Count:        intPtr(4),
		})
	}
	testClient := newTestClient(t, handler)

	result, err := testClient.UpdateManagedNodePool(ManagedK8sProviderKapsule, "cluster-1", "workers",
		UpdateManagedNodePoolRequest{Count: intPtr(4)})
	if err != nil {
		t.Fatalf("UpdateManagedNodePool: %v", err)
	}
	if result.NodePoolName != "workers" || result.Count == nil || *result.Count != 4 {
		t.Errorf("result = %+v, want workers with count 4", result)
	}
	if count, _ := receivedBody["count"].(float64); count != 4 {
		t.Errorf("count = %v, want 4", receivedBody["count"])
	}
	for _, field := range []string{"autoscaling_enabled", "autoscaling_min", "autoscaling_max"} {
		if _, present := receivedBody[field]; present {
			t.Errorf("%s should be omitted when unset, body = %v", field, receivedBody)
		}
	}
}

func TestUpdateManagedNodePool_SendsExternallyManagedAlone(t *testing.T) {
	var receivedBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&receivedBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		isExternallyManaged := true
		jsonResponse(t, w, http.StatusOK, UpdateManagedNodePoolResponse{
			ClusterID:         "cluster-1",
			NodePoolName:      "autoscaled",
			Count:             intPtr(3),
			ExternallyManaged: &isExternallyManaged,
		})
	}
	testClient := newTestClient(t, handler)

	isExternallyManaged := true
	result, err := testClient.UpdateManagedNodePool(ManagedK8sProviderUks, "cluster-1", "autoscaled",
		UpdateManagedNodePoolRequest{ExternallyManaged: &isExternallyManaged})
	if err != nil {
		t.Fatalf("UpdateManagedNodePool: %v", err)
	}
	if result.ExternallyManaged == nil || !*result.ExternallyManaged {
		t.Errorf("result = %+v, want externally managed", result)
	}
	if flag, _ := receivedBody["externally_managed"].(bool); !flag {
		t.Errorf("externally_managed = %v, want true", receivedBody["externally_managed"])
	}
	for _, field := range []string{"count", "autoscaling_enabled", "autoscaling_min", "autoscaling_max"} {
		if _, present := receivedBody[field]; present {
			t.Errorf("%s should be omitted when only the flag is set, body = %v", field, receivedBody)
		}
	}
}

func TestUpdateManagedNodePool_SendsAutoscalingFields(t *testing.T) {
	var receivedBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&receivedBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		jsonResponse(t, w, http.StatusOK, UpdateManagedNodePoolResponse{
			ClusterID:          "cluster-1",
			NodePoolName:       "workers",
			AutoscalingEnabled: boolPtr(true),
			AutoscalingMin:     intPtr(1),
			AutoscalingMax:     intPtr(9),
		})
	}
	testClient := newTestClient(t, handler)

	result, err := testClient.UpdateManagedNodePool(ManagedK8sProviderAks, "cluster-1", "workers",
		UpdateManagedNodePoolRequest{
			AutoscalingEnabled: boolPtr(true),
			AutoscalingMin:     intPtr(1),
			AutoscalingMax:     intPtr(9),
		})
	if err != nil {
		t.Fatalf("UpdateManagedNodePool: %v", err)
	}
	if enabled, _ := receivedBody["autoscaling_enabled"].(bool); !enabled {
		t.Errorf("autoscaling_enabled = %v, want true", receivedBody["autoscaling_enabled"])
	}
	if minCount, _ := receivedBody["autoscaling_min"].(float64); minCount != 1 {
		t.Errorf("autoscaling_min = %v, want 1", receivedBody["autoscaling_min"])
	}
	if maxCount, _ := receivedBody["autoscaling_max"].(float64); maxCount != 9 {
		t.Errorf("autoscaling_max = %v, want 9", receivedBody["autoscaling_max"])
	}
	if _, present := receivedBody["count"]; present {
		t.Errorf("count should be omitted when unset, body = %v", receivedBody)
	}
	if result.AutoscalingMax == nil || *result.AutoscalingMax != 9 {
		t.Errorf("result = %+v, want autoscaling max 9", result)
	}
}

func TestUpdateManagedNodePool_ErrorSurfacesDetail(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(t, w, http.StatusBadRequest, map[string]string{"detail": "at least one field is required"})
	}
	testClient := newTestClient(t, handler)

	_, err := testClient.UpdateManagedNodePool(ManagedK8sProviderDoks, "cluster-1", "workers",
		UpdateManagedNodePoolRequest{})
	if err == nil {
		t.Fatal("expected error for 400 response")
	}
	if !strings.Contains(err.Error(), "at least one field is required") {
		t.Errorf("expected backend detail in error, got: %v", err)
	}
}

func TestStopManagedCluster_PostsEmptyBody(t *testing.T) {
	var receivedBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		wantPath := "/api/v1/clusters/managed/aks/cluster-1/stop"
		if r.URL.Path != wantPath {
			t.Errorf("path = %s, want %s", r.URL.Path, wantPath)
		}
		if err := json.NewDecoder(r.Body).Decode(&receivedBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		jsonResponse(t, w, http.StatusOK, ManagedClusterLifecycleResponse{ClusterID: "cluster-1", Status: "stopping"})
	}
	testClient := newTestClient(t, handler)

	result, err := testClient.StopManagedCluster(ManagedK8sProviderAks, "cluster-1")
	if err != nil {
		t.Fatalf("StopManagedCluster: %v", err)
	}
	if result.ClusterID != "cluster-1" || result.Status != "stopping" {
		t.Errorf("result = %+v, want cluster-1 stopping", result)
	}
	if len(receivedBody) != 0 {
		t.Errorf("expected empty JSON body, got %v", receivedBody)
	}
}

func TestStartManagedCluster_Success(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		wantPath := "/api/v1/clusters/managed/aks/cluster-1/start"
		if r.URL.Path != wantPath {
			t.Errorf("path = %s, want %s", r.URL.Path, wantPath)
		}
		jsonResponse(t, w, http.StatusOK, ManagedClusterLifecycleResponse{ClusterID: "cluster-1", Status: "starting"})
	}
	testClient := newTestClient(t, handler)

	result, err := testClient.StartManagedCluster(ManagedK8sProviderAks, "cluster-1")
	if err != nil {
		t.Fatalf("StartManagedCluster: %v", err)
	}
	if result.Status != "starting" {
		t.Errorf("status = %s, want starting", result.Status)
	}
}

func TestStopManagedCluster_RefusalSurfacesDetail(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(t, w, http.StatusBadRequest, map[string]string{"detail": "provider gke does not support cluster stop"})
	}
	testClient := newTestClient(t, handler)

	_, err := testClient.StopManagedCluster(ManagedK8sProviderGke, "cluster-1")
	if err == nil {
		t.Fatal("expected error for refusal response")
	}
	if !strings.Contains(err.Error(), "does not support cluster stop") {
		t.Errorf("expected refusal detail in error, got: %v", err)
	}
}

func TestDiscoverManagedClusters_SendsCredentialAndDecodesImportedFlag(t *testing.T) {
	version := "1.35"
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/api/v1/clusters/managed/uks/discover" {
			t.Errorf("path = %s, want /api/v1/clusters/managed/uks/discover", r.URL.Path)
		}
		if got := r.URL.Query().Get("credential_id"); got != "cred-1" {
			t.Errorf("credential_id = %s, want cred-1", got)
		}
		jsonResponse(t, w, http.StatusOK, DiscoverManagedClustersResponse{
			Clusters: []DiscoveredManagedCluster{
				{ProviderClusterID: "uks-1", Name: "dev-md", Location: "fi-hel2",
					Version: &version, Status: "running", NodeCount: 3, AlreadyImported: true},
			},
		})
	}
	testClient := newTestClient(t, handler)

	result, err := testClient.DiscoverManagedClusters(ManagedK8sProviderUks, "cred-1")
	if err != nil {
		t.Fatalf("DiscoverManagedClusters: %v", err)
	}
	if len(result.Clusters) != 1 {
		t.Fatalf("clusters = %d, want 1", len(result.Clusters))
	}
	if !result.Clusters[0].AlreadyImported {
		t.Error("expected already_imported to decode true")
	}
	if result.Clusters[0].ProviderClusterID != "uks-1" {
		t.Errorf("provider cluster id = %s, want uks-1", result.Clusters[0].ProviderClusterID)
	}
}

func TestImportManagedCluster_SendsBodyAndDecodesResponse(t *testing.T) {
	var receivedBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/api/v1/clusters/managed/uks/import" {
			t.Errorf("path = %s, want /api/v1/clusters/managed/uks/import", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&receivedBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		jsonResponse(t, w, http.StatusOK, ImportManagedClusterResponse{
			ClusterID: "cluster-9", Name: "my-uks", ProviderClusterID: "uks-1"})
	}
	testClient := newTestClient(t, handler)

	name := "my-uks"
	result, err := testClient.ImportManagedCluster(ManagedK8sProviderUks, ImportManagedClusterRequest{
		ProviderClusterID: "uks-1", CredentialID: "cred-1", Name: &name})
	if err != nil {
		t.Fatalf("ImportManagedCluster: %v", err)
	}
	if result.ClusterID != "cluster-9" {
		t.Errorf("cluster id = %s, want cluster-9", result.ClusterID)
	}
	if receivedBody["provider_cluster_id"] != "uks-1" || receivedBody["credential_id"] != "cred-1" {
		t.Errorf("body = %v, want provider_cluster_id uks-1 and credential_id cred-1", receivedBody)
	}
	if receivedBody["name"] != "my-uks" {
		t.Errorf("name = %v, want my-uks", receivedBody["name"])
	}
	if _, present := receivedBody["description"]; present {
		t.Error("empty description must be omitted from the body")
	}
}

func TestCreateManagedCluster_SendsAnkraCloudK8sOptions(t *testing.T) {
	var receivedBody map[string]any
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/v1/clusters/managed/ankracloud_k8s" {
			t.Errorf("path = %s, want /api/v1/clusters/managed/ankracloud_k8s", request.URL.Path)
		}
		receivedBody = decodeAnkraCloudBody(t, request)
		jsonResponse(t, responseWriter, http.StatusOK, CreateManagedClusterResponse{ClusterID: "cluster-1", Name: "demo"})
	})

	networkCIDR := "10.50.0.0/24"
	if _, createError := testClient.CreateManagedCluster(ManagedK8sProviderAnkraCloudK8s, CreateManagedClusterRequest{
		Name:          "demo",
		CredentialID:  "credential-1",
		Location:      "fi-hel1",
		AnkraCloudK8s: &AnkraCloudK8sClusterOptions{NetworkCIDR: &networkCIDR, PublicIPv4: boolPtr(false)},
	}); createError != nil {
		t.Fatalf("CreateManagedCluster: %v", createError)
	}
	options, _ := receivedBody["ankracloud_k8s"].(map[string]any)
	if options == nil || options["network_cidr"] != "10.50.0.0/24" || options["public_ipv4"] != false {
		t.Errorf("ankracloud_k8s body = %v, want network_cidr and public_ipv4 false", receivedBody["ankracloud_k8s"])
	}
	if _, present := options["private_network_id"]; present {
		t.Errorf("ankracloud_k8s carries private_network_id, want it omitted")
	}
}

func TestDisconnectManagedCluster_LeavesTheProviderClusterForEveryProvider(t *testing.T) {
	for _, provider := range []ManagedK8sProvider{ManagedK8sProviderAnkraCloudK8s, ManagedK8sProviderKapsule, ManagedK8sProviderEks, ManagedK8sProviderTransIP} {
		for _, isForced := range []bool{false, true} {
			var receivedRequest string
			testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
				receivedRequest = request.Method + " " + request.URL.RequestURI()
				jsonResponse(t, responseWriter, http.StatusOK, DeprovisionManagedClusterResponse{Success: true, ClusterID: "cluster-1"})
			})
			response, disconnectError := testClient.DisconnectManagedCluster(provider, "cluster-1", isForced)
			if disconnectError != nil {
				t.Fatalf("DisconnectManagedCluster(%s): %v", provider, disconnectError)
			}
			wantRequest := "POST /api/v1/clusters/managed/" + string(provider) + "/cluster-1/disconnect"
			if isForced {
				wantRequest += "?force=true"
			}
			if receivedRequest != wantRequest {
				t.Errorf("request = %s, want %s", receivedRequest, wantRequest)
			}
			if !response.Success || response.ClusterID != "cluster-1" {
				t.Errorf("response = %+v, want the decoded success for cluster-1", response)
			}
		}
	}
}

func TestDeprovisionManagedCluster_DeletesProviderClusterExplicitly(t *testing.T) {
	testCases := []struct {
		provider       ManagedK8sProvider
		expectedMethod string
		expectedPath   string
	}{
		{ManagedK8sProviderAnkraCloudK8s, http.MethodPost, "/api/v1/clusters/managed/ankracloud_k8s/cluster-1/delete-provider-cluster"},
		{ManagedK8sProviderKapsule, http.MethodPost, "/api/v1/clusters/managed/kapsule/cluster-1/delete-provider-cluster"},
		{ManagedK8sProviderDoks, http.MethodDelete, "/api/v1/clusters/managed/doks/cluster-1"},
		{ManagedK8sProviderTransIP, http.MethodDelete, "/api/v1/clusters/managed/transip/cluster-1"},
	}
	for _, testCase := range testCases {
		t.Run(string(testCase.provider), func(t *testing.T) {
			var receivedMethod, receivedPath, receivedQuery string
			testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
				receivedMethod, receivedPath, receivedQuery = request.Method, request.URL.Path, request.URL.RawQuery
				jsonResponse(t, responseWriter, http.StatusOK, DeprovisionManagedClusterResponse{})
			})
			if _, deprovisionError := testClient.DeprovisionManagedCluster(testCase.provider, "cluster-1", true); deprovisionError != nil {
				t.Fatalf("DeprovisionManagedCluster: %v", deprovisionError)
			}
			if receivedMethod != testCase.expectedMethod || receivedPath != testCase.expectedPath {
				t.Errorf("request = %s %s, want %s %s", receivedMethod, receivedPath, testCase.expectedMethod, testCase.expectedPath)
			}
			if receivedQuery != "force=true" {
				t.Errorf("query = %q, want force=true", receivedQuery)
			}
		})
	}
}

// The platform answers a managed upgrade with the managed_k8s_upgrade
// operation it started. That operation carries no cluster id, so a
// cluster-filtered operations listing never shows it and the id in this
// answer is the only way to follow it (ankra-fe12p0): it must survive the
// decode and stay in the -o json rendering.
func TestUpgradeManagedK8sVersion_DecodesOperationID(t *testing.T) {
	const operationID = "0d7e7c1e-5d55-4c39-8f43-2a9b7c4f1e20"
	var receivedBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		wantPath := "/api/v1/clusters/managed/doks/cluster-1/upgrade"
		if r.URL.Path != wantPath {
			t.Errorf("path = %s, want %s", r.URL.Path, wantPath)
		}
		if err := json.NewDecoder(r.Body).Decode(&receivedBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"cluster_id":"cluster-1","version":"1.33.1-do.0","operation_id":"` + operationID + `"}`))
	}
	testClient := newTestClient(t, handler)

	result, err := testClient.UpgradeManagedK8sVersion(ManagedK8sProviderDoks, "cluster-1", "1.33.1-do.0")
	if err != nil {
		t.Fatalf("UpgradeManagedK8sVersion: %v", err)
	}
	if receivedBody["version"] != "1.33.1-do.0" {
		t.Errorf("request body = %v, want version 1.33.1-do.0", receivedBody)
	}
	if result.OperationID != operationID {
		t.Fatalf("OperationID = %q, want %q", result.OperationID, operationID)
	}
	rendered, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rendered), `"operation_id":"`+operationID+`"`) {
		t.Errorf("the JSON rendering lost the operation: %s", rendered)
	}
}

func TestChangeManagedControlPlane_SendsTierAndConfirmation(t *testing.T) {
	const operationID = "6a1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	var receivedBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		wantPath := "/api/v1/clusters/managed/ankracloud_k8s/cluster-1/control-plane"
		if r.URL.Path != wantPath {
			t.Errorf("path = %s, want %s", r.URL.Path, wantPath)
		}
		if err := json.NewDecoder(r.Body).Decode(&receivedBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"cluster_id":"cluster-1","tier":"development","operation_id":"` + operationID + `"}`))
	}
	testClient := newTestClient(t, handler)

	result, err := testClient.ChangeManagedControlPlane(ManagedK8sProviderAnkraCloudK8s, "cluster-1", ChangeManagedControlPlaneRequest{
		Tier:                         ManagedControlPlaneTierDevelopment,
		ConfirmAvailabilityReduction: true,
	})
	if err != nil {
		t.Fatalf("ChangeManagedControlPlane: %v", err)
	}
	if receivedBody["tier"] != "development" || receivedBody["confirm_availability_reduction"] != true {
		t.Errorf("request body = %v, want tier development with confirm_availability_reduction true", receivedBody)
	}
	if result.OperationID != operationID || result.Tier != "development" {
		t.Errorf("result = %+v, want tier development and operation %s", result, operationID)
	}
}

func TestChangeManagedControlPlane_AlwaysSendsConfirmation(t *testing.T) {
	var receivedBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&receivedBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		jsonResponse(t, w, http.StatusOK, ChangeManagedControlPlaneResponse{ClusterID: "cluster-1"})
	}
	testClient := newTestClient(t, handler)

	if _, err := testClient.ChangeManagedControlPlane(ManagedK8sProviderAnkraCloudK8s, "cluster-1", ChangeManagedControlPlaneRequest{
		Tier: ManagedControlPlaneTierProduction,
	}); err != nil {
		t.Fatalf("ChangeManagedControlPlane: %v", err)
	}
	confirmation, present := receivedBody["confirm_availability_reduction"]
	if !present || confirmation != false {
		t.Errorf("request body = %v, want confirm_availability_reduction false sent explicitly", receivedBody)
	}
}

func TestGetManagedClusterStatus_DecodesPlacement(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		wantPath := "/api/v1/clusters/managed/ankracloud_k8s/cluster-1/status"
		if r.URL.Path != wantPath {
			t.Errorf("path = %s, want %s", r.URL.Path, wantPath)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"cluster_id":"cluster-1","provider_cluster_id":"k-1","status":"running","version":"1.33.2","endpoint":null,"cni":"cilium","node_pools":[{"name":"workers","size":"c2-m4","count":2}],"ownership":{},"placement":{"state":"pending_spread","reasons":["one host free"],"since":"2026-11-30T08:00:00Z","billing_note":"Billed as development until spread."}}`))
	}
	testClient := newTestClient(t, handler)

	result, err := testClient.GetManagedClusterStatus(ManagedK8sProviderAnkraCloudK8s, "cluster-1")
	if err != nil {
		t.Fatalf("GetManagedClusterStatus: %v", err)
	}
	if result.Placement == nil || result.Placement.State != "pending_spread" {
		t.Fatalf("Placement = %+v, want state pending_spread", result.Placement)
	}
	if result.Placement.BillingNote == nil || *result.Placement.BillingNote != "Billed as development until spread." {
		t.Errorf("BillingNote = %v", result.Placement.BillingNote)
	}
	if len(result.Placement.Reasons) != 1 || len(result.NodePools) != 1 {
		t.Errorf("result = %+v, want one reason and one node pool", result)
	}
}

func TestGetManagedClusterStatus_OlderPlatformHasNoPlacement(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"cluster_id":"cluster-1","provider_cluster_id":"k-1","status":"running","version":null,"endpoint":null,"cni":null,"node_pools":[]}`))
	}
	testClient := newTestClient(t, handler)

	result, err := testClient.GetManagedClusterStatus(ManagedK8sProviderDoks, "cluster-1")
	if err != nil {
		t.Fatalf("GetManagedClusterStatus: %v", err)
	}
	if result.Placement != nil {
		t.Errorf("Placement = %+v, want nil from a platform that sends none", result.Placement)
	}
	rendered, _ := json.Marshal(result)
	if strings.Contains(string(rendered), "placement") {
		t.Errorf("the JSON rendering invented a placement: %s", rendered)
	}
}

func TestGetManagedOptions_SendsQueryAndDecodesEarlyAccess(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/clusters/managed/ankracloud_k8s/options" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Has("credential_id") {
			t.Errorf("credential_id sent although none was given: %s", r.URL.RawQuery)
		}
		if r.URL.Query().Get("region") != "se-sto1" {
			t.Errorf("region = %q, want se-sto1", r.URL.Query().Get("region"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"locations":[{"slug":"se-sto1","name":"se-sto1"}],"version_options":[{"version":"1.33.2","is_default":true,"available_cnis":[]}],"sizes":[],"control_planes":[{"control_plane":"development","replicas":1,"high_availability":false,"fee_monthly":0,"is_default":false,"production_recommended":false,"description":"One replica"},{"control_plane":"production","replicas":3,"high_availability":true,"fee_monthly":29,"is_default":true,"production_recommended":true,"description":"Three replicas","early_access":true}],"pricing_unavailable":false,"incomplete":false,"incomplete_regions":[]}`))
	}
	testClient := newTestClient(t, handler)

	result, err := testClient.GetManagedOptions(ManagedK8sProviderAnkraCloudK8s, "", "se-sto1")
	if err != nil {
		t.Fatalf("GetManagedOptions: %v", err)
	}
	if len(result.ControlPlanes) != 2 {
		t.Fatalf("ControlPlanes = %+v, want two tiers", result.ControlPlanes)
	}
	if result.ControlPlanes[0].EarlyAccess || !result.ControlPlanes[1].EarlyAccess {
		t.Errorf("EarlyAccess = %v/%v, want false/true", result.ControlPlanes[0].EarlyAccess, result.ControlPlanes[1].EarlyAccess)
	}
	if !strings.Contains(string(result.RawJSON()), `"available_cnis"`) {
		t.Errorf("the platform's whole answer was not kept for -o json: %s", result.RawJSON())
	}
}

func TestCreateManagedCluster_DecodesWarnings(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"cluster_id":"cluster-1","name":"demo","provenance":{},"warnings":[{"code":"credit_runway_short","message":"Your credit runs out in 3 days."}]}`))
	}
	testClient := newTestClient(t, handler)

	result, err := testClient.CreateManagedCluster(ManagedK8sProviderAnkraCloudK8s, CreateManagedClusterRequest{Name: "demo"})
	if err != nil {
		t.Fatalf("CreateManagedCluster: %v", err)
	}
	if len(result.Warnings) != 1 || result.Warnings[0].Code != "credit_runway_short" {
		t.Errorf("Warnings = %+v, want the credit_runway_short warning", result.Warnings)
	}
}

func TestSetManagedAPIFirewall_PutsTheWholeSettingAndDecodesTheAnswer(t *testing.T) {
	var receivedBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("method = %s, want PUT", r.Method)
		}
		wantPath := "/api/v1/clusters/managed/ankracloud_k8s/cluster-1/api-firewall"
		if r.URL.Path != wantPath {
			t.Errorf("path = %s, want %s", r.URL.Path, wantPath)
		}
		if r.Header.Get(csrfHeaderName) == "" {
			t.Error("the change carries no CSRF header")
		}
		if err := json.NewDecoder(r.Body).Decode(&receivedBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"cluster_id":"cluster-1","api_firewall":{"enabled":true,"allowed_networks":["203.0.113.0/24","2001:db8::/48"]},"applied_at":"2026-12-18T10:00:00Z"}`))
	}
	testClient := newTestClient(t, handler)

	result, err := testClient.SetManagedAPIFirewall(ManagedK8sProviderAnkraCloudK8s, "cluster-1", ManagedAPIFirewall{
		Enabled:         true,
		AllowedNetworks: []string{"203.0.113.9/24", "2001:db8::/48"},
	})
	if err != nil {
		t.Fatalf("SetManagedAPIFirewall: %v", err)
	}
	networks, _ := receivedBody["allowed_networks"].([]any)
	if receivedBody["enabled"] != true || len(networks) != 2 || networks[0] != "203.0.113.9/24" || networks[1] != "2001:db8::/48" {
		t.Errorf("request body = %v, want enabled with the two networks as given", receivedBody)
	}
	if len(receivedBody) != 2 {
		t.Errorf("request body = %v, want only enabled and allowed_networks", receivedBody)
	}
	if result.ClusterID != "cluster-1" || result.APIFirewall == nil || !result.APIFirewall.Enabled {
		t.Fatalf("result = %+v, want cluster-1 with the firewall on", result)
	}
	if len(result.APIFirewall.AllowedNetworks) != 2 || result.APIFirewall.AllowedNetworks[0] != "203.0.113.0/24" {
		t.Errorf("allowed networks = %v, want the platform's canonical form", result.APIFirewall.AllowedNetworks)
	}
	if !strings.Contains(string(result.RawJSON()), "applied_at") {
		t.Errorf("the platform's answer was not kept for -o json: %s", result.RawJSON())
	}
}

func TestSetManagedAPIFirewall_SendsAnEmptyListNotNull(t *testing.T) {
	for name, firewall := range map[string]ManagedAPIFirewall{
		"off":                 {Enabled: false},
		"on with no networks": {Enabled: true},
	} {
		t.Run(name, func(t *testing.T) {
			var rawBody string
			handler := func(w http.ResponseWriter, r *http.Request) {
				var decoded json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&decoded); err != nil {
					t.Fatalf("decode request body: %v", err)
				}
				rawBody = string(decoded)
				jsonResponse(t, w, http.StatusOK, ManagedAPIFirewallResponse{ClusterID: "cluster-1", APIFirewall: &firewall})
			}
			testClient := newTestClient(t, handler)

			if _, err := testClient.SetManagedAPIFirewall(ManagedK8sProviderAnkraCloudK8s, "cluster-1", firewall); err != nil {
				t.Fatalf("SetManagedAPIFirewall: %v", err)
			}
			if !strings.Contains(rawBody, `"allowed_networks":[]`) {
				t.Errorf("request body = %s, want allowed_networks sent as an empty list", rawBody)
			}
			if firewall.Enabled != strings.Contains(rawBody, `"enabled":true`) {
				t.Errorf("request body = %s, want enabled %v", rawBody, firewall.Enabled)
			}
		})
	}
}

func TestSetManagedAPIFirewall_AnAnswerWithoutTheSettingIsNotReadAsOff(t *testing.T) {
	for name, body := range map[string]string{
		"absent":        `{"cluster_id":"cluster-1"}`,
		"null":          `{"cluster_id":"cluster-1","api_firewall":null}`,
		"an empty body": ``,
	} {
		t.Run(name, func(t *testing.T) {
			handler := func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			}
			testClient := newTestClient(t, handler)

			result, err := testClient.SetManagedAPIFirewall(ManagedK8sProviderAnkraCloudK8s, "cluster-1", ManagedAPIFirewall{
				Enabled: true, AllowedNetworks: []string{"203.0.113.0/24"},
			})
			if err != nil {
				t.Fatalf("SetManagedAPIFirewall: %v", err)
			}
			if result.APIFirewall != nil {
				t.Errorf("APIFirewall = %+v, want nil when the answer carries no setting", result.APIFirewall)
			}
		})
	}
}

func TestSetManagedAPIFirewall_CarriesThePlatformsReason(t *testing.T) {
	for name, testCase := range map[string]struct {
		statusCode int
		detail     string
	}{
		"a private range":       {http.StatusBadRequest, "10.0.0.0/8 is a private range and cannot be allowed"},
		"an unknown cluster":    {http.StatusNotFound, "Cluster not found"},
		"a cluster in a change": {http.StatusConflict, "The cluster cannot be changed right now"},
	} {
		t.Run(name, func(t *testing.T) {
			handler := func(w http.ResponseWriter, r *http.Request) {
				jsonResponse(t, w, testCase.statusCode, map[string]string{"detail": testCase.detail})
			}
			testClient := newTestClient(t, handler)

			result, err := testClient.SetManagedAPIFirewall(ManagedK8sProviderAnkraCloudK8s, "cluster-1", ManagedAPIFirewall{
				Enabled: true, AllowedNetworks: []string{"10.0.0.0/8"},
			})
			if err == nil || result != nil {
				t.Fatalf("result = %+v, err = %v, want the refusal as an error", result, err)
			}
			if !strings.Contains(err.Error(), testCase.detail) {
				t.Errorf("error = %v, want it to carry %q", err, testCase.detail)
			}
		})
	}
}

func TestCreateManagedCluster_SendsTheAPIFirewallInTheAnkraCloudBlock(t *testing.T) {
	var rawBody string
	handler := func(w http.ResponseWriter, r *http.Request) {
		var decoded json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&decoded); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		rawBody = string(decoded)
		jsonResponse(t, w, http.StatusOK, CreateManagedClusterResponse{ClusterID: "cluster-1", Name: "demo"})
	}
	testClient := newTestClient(t, handler)

	request := CreateManagedClusterRequest{
		Name:      "demo",
		Location:  "se-sto1",
		NodePools: []ManagedClusterNodePoolRequest{{Name: "workers", Size: "c2-m4", Count: 2}},
		AnkraCloudK8s: &AnkraCloudK8sClusterOptions{
			APIFirewall: &ManagedAPIFirewall{Enabled: true, AllowedNetworks: []string{"203.0.113.0/24"}},
		},
	}
	if _, err := testClient.CreateManagedCluster(ManagedK8sProviderAnkraCloudK8s, request); err != nil {
		t.Fatalf("CreateManagedCluster: %v", err)
	}
	want := `"ankracloud_k8s":{"api_firewall":{"enabled":true,"allowed_networks":["203.0.113.0/24"]}}`
	if !strings.Contains(rawBody, want) {
		t.Errorf("request body = %s, want %s", rawBody, want)
	}

	request.AnkraCloudK8s = &AnkraCloudK8sClusterOptions{ControlPlane: ManagedControlPlaneTierProduction}
	if _, err := testClient.CreateManagedCluster(ManagedK8sProviderAnkraCloudK8s, request); err != nil {
		t.Fatalf("CreateManagedCluster: %v", err)
	}
	if strings.Contains(rawBody, "api_firewall") {
		t.Errorf("request body = %s, want no api_firewall when none was asked for", rawBody)
	}
}

func TestGetManagedClusterStatus_DecodesTheAPIFirewall(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"cluster_id":"cluster-1","provider_cluster_id":"k-1","status":"running","version":"1.33.2","endpoint":null,"cni":"cilium","node_pools":[],"api_firewall":{"enabled":true,"allowed_networks":["203.0.113.0/24"]}}`))
	}
	testClient := newTestClient(t, handler)

	result, err := testClient.GetManagedClusterStatus(ManagedK8sProviderAnkraCloudK8s, "cluster-1")
	if err != nil {
		t.Fatalf("GetManagedClusterStatus: %v", err)
	}
	if result.APIFirewall == nil || !result.APIFirewall.Enabled {
		t.Fatalf("APIFirewall = %+v, want it on", result.APIFirewall)
	}
	if len(result.APIFirewall.AllowedNetworks) != 1 || result.APIFirewall.AllowedNetworks[0] != "203.0.113.0/24" {
		t.Errorf("allowed networks = %v, want 203.0.113.0/24", result.APIFirewall.AllowedNetworks)
	}
}

func TestGetManagedClusterStatus_APIFirewallNotKnown(t *testing.T) {
	for name, body := range map[string]string{
		"absent": `{"cluster_id":"cluster-1","provider_cluster_id":"k-1","status":"running","version":null,"endpoint":null,"cni":null,"node_pools":[]}`,
		"null":   `{"cluster_id":"cluster-1","provider_cluster_id":"k-1","status":"running","version":null,"endpoint":null,"cni":null,"node_pools":[],"api_firewall":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			handler := func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			}
			testClient := newTestClient(t, handler)

			result, err := testClient.GetManagedClusterStatus(ManagedK8sProviderAnkraCloudK8s, "cluster-1")
			if err != nil {
				t.Fatalf("GetManagedClusterStatus: %v", err)
			}
			if result.APIFirewall != nil {
				t.Errorf("APIFirewall = %+v, want nil when the platform reports none", result.APIFirewall)
			}
			rendered, _ := json.Marshal(result)
			if strings.Contains(string(rendered), "api_firewall") {
				t.Errorf("the JSON rendering invented an API firewall: %s", rendered)
			}
		})
	}
}
