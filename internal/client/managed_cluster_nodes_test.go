package client

import (
	"net/http"
	"strings"
	"testing"
)

func TestListManagedClusterNodes_ReadsTheNodeListing(t *testing.T) {
	handler := func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/clusters/managed/ankracloud_k8s/cluster-1/nodes" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
		}
		isReady := true
		jsonResponse(t, writer, http.StatusOK, ManagedClusterNodesResponse{ClusterID: "cluster-1", Nodes: []ManagedClusterNode{
			{NodeName: "datum-dev", ServerID: "s-1", NodePool: "dev", State: "running", IsReady: &isReady},
		}})
	}
	testClient := newTestClient(t, handler)
	result, listError := testClient.ListManagedClusterNodes(ManagedK8sProviderAnkraCloudK8s, "cluster-1")
	if listError != nil {
		t.Fatalf("ListManagedClusterNodes: %v", listError)
	}
	if len(result.Nodes) != 1 || result.Nodes[0].NodeName != "datum-dev" || result.Nodes[0].IsReady == nil || !*result.Nodes[0].IsReady {
		t.Fatalf("result = %+v", result)
	}
}

func TestRestartManagedClusterNode_PostsTheRestartRoute(t *testing.T) {
	handler := func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/v1/clusters/managed/ankracloud_k8s/cluster-1/nodes/datum-dev/restart" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
		}
		jsonResponse(t, writer, http.StatusOK, ManagedClusterNodeRestartResponse{
			ClusterID: "cluster-1", NodeName: "datum-dev", ServerID: "s-1", ProviderOperationID: "op-1", Status: "restarting"})
	}
	testClient := newTestClient(t, handler)
	result, restartError := testClient.RestartManagedClusterNode(ManagedK8sProviderAnkraCloudK8s, "cluster-1", "datum-dev")
	if restartError != nil {
		t.Fatalf("RestartManagedClusterNode: %v", restartError)
	}
	if result.Status != "restarting" || result.ProviderOperationID != "op-1" {
		t.Fatalf("result = %+v", result)
	}
}

func TestRestartManagedClusterNode_RefusalSurfacesDetail(t *testing.T) {
	handler := func(writer http.ResponseWriter, request *http.Request) {
		jsonResponse(t, writer, http.StatusNotFound, map[string]string{"detail": "No node of this cluster has that name"})
	}
	testClient := newTestClient(t, handler)
	_, restartError := testClient.RestartManagedClusterNode(ManagedK8sProviderAnkraCloudK8s, "cluster-1", "nope")
	if restartError == nil || !strings.Contains(restartError.Error(), "No node of this cluster has that name") {
		t.Fatalf("expected the refusal detail, got %v", restartError)
	}
}

func TestGetManagedClusterNodeConsole_ReadsTheConsoleTail(t *testing.T) {
	handler := func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/clusters/managed/ankracloud_k8s/cluster-1/nodes/datum-dev/console" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
		}
		jsonResponse(t, writer, http.StatusOK, ManagedClusterNodeConsoleResponse{
			ClusterID: "cluster-1", NodeName: "datum-dev", Console: "k3s: sandbox DeadlineExceeded\n"})
	}
	testClient := newTestClient(t, handler)
	result, consoleError := testClient.GetManagedClusterNodeConsole(ManagedK8sProviderAnkraCloudK8s, "cluster-1", "datum-dev")
	if consoleError != nil {
		t.Fatalf("GetManagedClusterNodeConsole: %v", consoleError)
	}
	if result.Console != "k3s: sandbox DeadlineExceeded\n" {
		t.Fatalf("console = %q", result.Console)
	}
}
