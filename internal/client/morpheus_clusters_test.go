package client

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestCreateMorpheusCluster_Success(t *testing.T) {
	expectedResponse := CreateMorpheusClusterResponse{ClusterID: "morpheus-cluster-123", Name: "morpheus-test"}
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/clusters/morpheus" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		jsonResponse(t, w, http.StatusCreated, expectedResponse)
	})
	request := CreateMorpheusClusterRequest{
		Name: "morpheus-test", CredentialID: "cred-1", SSHKeyCredentialID: "ssh-1",
		GroupID: 1, CloudID: 2, NetworkID: 3, LayoutID: 4, BastionPlanID: 5,
		ControlPlaneCount: 1, ControlPlanePlanID: 6, WorkerCount: 2, WorkerPlanID: 7,
		Distribution: "k3s", IncludeNetworking: true,
	}
	result, createError := testClient.CreateMorpheusCluster(request)
	if createError != nil {
		t.Fatalf("CreateMorpheusCluster: %v", createError)
	}
	if result.ClusterID != expectedResponse.ClusterID {
		t.Errorf("ClusterID = %s, want %s", result.ClusterID, expectedResponse.ClusterID)
	}
}

func TestCreateMorpheusCluster_SendsNumericIDsAndOmitsOptionals(t *testing.T) {
	var receivedBody map[string]any
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if decodeError := json.NewDecoder(r.Body).Decode(&receivedBody); decodeError != nil {
			t.Fatalf("decode request body: %v", decodeError)
		}
		jsonResponse(t, w, http.StatusCreated, CreateMorpheusClusterResponse{ClusterID: "morpheus-cluster-123", Name: "morpheus-test"})
	})
	request := CreateMorpheusClusterRequest{
		Name: "morpheus-test", CredentialID: "cred-1", SSHKeyCredentialID: "ssh-1",
		GroupID: 1, CloudID: 2, NetworkID: 3, LayoutID: 4, BastionPlanID: 5,
		ControlPlaneCount: 1, ControlPlanePlanID: 6, WorkerCount: 2, WorkerPlanID: 7,
		Distribution: "k3s", IncludeNetworking: true,
	}
	if _, createError := testClient.CreateMorpheusCluster(request); createError != nil {
		t.Fatalf("CreateMorpheusCluster: %v", createError)
	}
	for fieldName, want := range map[string]float64{
		"group_id": 1, "cloud_id": 2, "network_id": 3, "layout_id": 4,
		"bastion_plan_id": 5, "control_plane_plan_id": 6, "worker_plan_id": 7,
	} {
		if got, _ := receivedBody[fieldName].(float64); got != want {
			t.Errorf("%s = %v, want %v", fieldName, receivedBody[fieldName], want)
		}
	}
	if got, ok := receivedBody["include_networking"].(bool); !ok || !got {
		t.Errorf("include_networking = %v, want true", receivedBody["include_networking"])
	}
	if _, present := receivedBody["external_cloud_provider"]; present {
		t.Error("external_cloud_provider must never be sent for morpheus (the backend refuses it)")
	}
	for _, omitted := range []string{"virtual_image_id", "etcd_plan_id", "kubernetes_version", "description", "cni"} {
		if _, present := receivedBody[omitted]; present {
			t.Errorf("%s should be omitted when unset", omitted)
		}
	}
}

func TestCreateMorpheusCluster_Error(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(t, w, http.StatusBadRequest, map[string]string{"error": "invalid"})
	})
	_, createError := testClient.CreateMorpheusCluster(CreateMorpheusClusterRequest{Name: "morpheus-test"})
	if createError == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestDeprovisionMorpheusCluster_Success(t *testing.T) {
	expectedResponse := ProviderDeprovisionClusterResponse{Success: true, ClusterID: "morpheus-cluster-123"}
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/api/v1/clusters/morpheus/morpheus-cluster-123" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		jsonResponse(t, w, http.StatusOK, expectedResponse)
	})
	result, deprovisionError := testClient.DeprovisionMorpheusCluster("morpheus-cluster-123", DeprovisionOptions{})
	if deprovisionError != nil {
		t.Fatalf("DeprovisionMorpheusCluster: %v", deprovisionError)
	}
	if !result.Success {
		t.Error("Success = false, want true")
	}
}

// The Morpheus deprovision used to send no options at all, so a --force the
// platform honours never reached it (ankra-v3qdto.6).
func TestDeprovisionMorpheusClusterSendsTheOptions(t *testing.T) {
	var gotQuery string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		jsonResponse(t, w, http.StatusOK, ProviderDeprovisionClusterResponse{Success: true, ClusterID: "c-1"})
	})
	if _, deprovisionError := testClient.DeprovisionMorpheusCluster("c-1",
		DeprovisionOptions{Force: true, AcceptVolumeDataLoss: true}); deprovisionError != nil {
		t.Fatalf("DeprovisionMorpheusCluster: %v", deprovisionError)
	}
	if gotQuery != "accept_volume_data_loss=true&force=true" {
		t.Errorf("query = %q, want force and the volume consent", gotQuery)
	}
}

// A deprovision that was not forced sends no force parameter at all, with or
// without the volume consent: the platform's shared DELETE handler honours
// force on every cloud kind, so a stray one would skip the agent uninstall
// and carry on past unreachable infrastructure unasked.
func TestDeprovisionMorpheusClusterSendsNoForceUnlessAsked(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		options   DeprovisionOptions
		wantQuery string
	}{
		{name: "no options", options: DeprovisionOptions{}, wantQuery: ""},
		{name: "volume consent only", options: DeprovisionOptions{AcceptVolumeDataLoss: true}, wantQuery: "accept_volume_data_loss=true"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			var gotQuery string
			var forceSent bool
			testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				gotQuery = r.URL.RawQuery
				forceSent = r.URL.Query().Has("force")
				jsonResponse(t, w, http.StatusOK, ProviderDeprovisionClusterResponse{Success: true, ClusterID: "c-1"})
			})
			if _, deprovisionError := testClient.DeprovisionMorpheusCluster("c-1", testCase.options); deprovisionError != nil {
				t.Fatalf("DeprovisionMorpheusCluster: %v", deprovisionError)
			}
			if forceSent || gotQuery != testCase.wantQuery {
				t.Errorf("query = %q, want %q with no force", gotQuery, testCase.wantQuery)
			}
		})
	}
}

func TestScaleMorpheusWorkers_Success(t *testing.T) {
	expectedResponse := ScaleWorkersResult{PreviousCount: 2, NewCount: 4}
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/clusters/morpheus/cluster-123/scale-workers" {
			t.Errorf("path = %s", r.URL.Path)
		}
		jsonResponse(t, w, http.StatusOK, expectedResponse)
	})
	result, scaleError := testClient.ScaleMorpheusWorkers("cluster-123", 4, DrainOptions{})
	if scaleError != nil {
		t.Fatalf("ScaleMorpheusWorkers: %v", scaleError)
	}
	if result.NewCount != 4 {
		t.Errorf("NewCount = %d, want 4", result.NewCount)
	}
}

func TestListMorpheusGroups_Success(t *testing.T) {
	location := "eu-west"
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/clusters/morpheus/groups" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("credential_id"); got != "cred-1" {
			t.Errorf("credential_id = %q, want cred-1", got)
		}
		jsonResponse(t, w, http.StatusOK, []MorpheusGroup{{ID: 1, Name: "default", Location: &location}})
	})
	result, listError := testClient.ListMorpheusGroups("cred-1")
	if listError != nil {
		t.Fatalf("ListMorpheusGroups: %v", listError)
	}
	if len(result) != 1 || result[0].ID != 1 || result[0].Name != "default" {
		t.Errorf("unexpected result: %+v", result)
	}
}

func TestListMorpheusPlans_Success(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/clusters/morpheus/plans" {
			t.Errorf("path = %s", r.URL.Path)
		}
		jsonResponse(t, w, http.StatusOK, []MorpheusPlan{{ID: 5, Name: "small"}})
	})
	result, listError := testClient.ListMorpheusPlans("cred-1")
	if listError != nil {
		t.Fatalf("ListMorpheusPlans: %v", listError)
	}
	if len(result) != 1 || result[0].ID != 5 {
		t.Errorf("unexpected result: %+v", result)
	}
}

func TestStopMorpheusCluster_Success(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/clusters/morpheus/cluster-123/stop" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("force") != "" {
			t.Errorf("plain stop must not send force, got %q", r.URL.Query().Get("force"))
		}
		jsonResponse(t, w, http.StatusOK, ProviderStopClusterResponse{Success: true, ClusterID: "cluster-123"})
	})
	result, stopError := testClient.StopMorpheusCluster("cluster-123", StopClusterOptions{Force: false})
	if stopError != nil {
		t.Fatalf("StopMorpheusCluster: %v", stopError)
	}
	if !result.Success {
		t.Error("Success = false, want true")
	}
}

func TestStopMorpheusCluster_ForceOnTheWire(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("force"); got != "true" {
			t.Errorf("force = %q, want true", got)
		}
		jsonResponse(t, w, http.StatusOK, ProviderStopClusterResponse{Success: true, ClusterID: "cluster-123"})
	})
	if _, stopError := testClient.StopMorpheusCluster("cluster-123", StopClusterOptions{Force: true}); stopError != nil {
		t.Fatalf("StopMorpheusCluster: %v", stopError)
	}
}

func TestStartMorpheusCluster_SendsScope(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/clusters/morpheus/cluster-123/start" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if got := r.URL.Query().Get("scope"); got != "all" {
			t.Errorf("scope = %q, want all", got)
		}
		jsonResponse(t, w, http.StatusOK, ProviderStartClusterResult{Scope: "all", CreatedOperations: 3})
	})
	result, startError := testClient.StartMorpheusCluster("cluster-123", StartClusterOptions{Scope: "all"})
	if startError != nil {
		t.Fatalf("StartMorpheusCluster: %v", startError)
	}
	if result.CreatedOperations != 3 {
		t.Errorf("CreatedOperations = %d, want 3", result.CreatedOperations)
	}
}

// A token cannot name a Morpheus cluster's credential, so the day-2 plan
// check reads the catalog through the cluster.
func TestListMorpheusClusterPlansReadsTheClustersRoute(t *testing.T) {
	testClient, recorded := recordingClient(t, []MorpheusPlan{{ID: 12, Name: "Medium"}})
	plans, listError := testClient.ListMorpheusClusterPlans("c1")
	if listError != nil {
		t.Fatalf("ListMorpheusClusterPlans: %v", listError)
	}
	if recorded.method != "GET" || recorded.path != "/api/v1/clusters/morpheus/c1/plans" {
		t.Fatalf("request = %s %s", recorded.method, recorded.path)
	}
	if len(plans) != 1 || plans[0].ID != 12 || plans[0].Name != "Medium" {
		t.Fatalf("plans = %+v", plans)
	}
}

func TestListMorpheusClusterPlansReadsTheConsoleRouteWhenTheClusterRouteIsNotServed(t *testing.T) {
	var paths []string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/api/v1/org/clusters/morpheus/c1/plans" {
			jsonResponse(t, w, http.StatusOK, []MorpheusPlan{{ID: 7, Name: "Small"}})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	plans, listError := testClient.ListMorpheusClusterPlans("c1")
	if listError != nil {
		t.Fatalf("ListMorpheusClusterPlans: %v", listError)
	}
	if len(paths) != 2 || paths[0] != "GET /api/v1/clusters/morpheus/c1/plans" || paths[1] != "GET /api/v1/org/clusters/morpheus/c1/plans" {
		t.Fatalf("requests = %v", paths)
	}
	if len(plans) != 1 || plans[0].ID != 7 {
		t.Fatalf("plans = %+v", plans)
	}
}

func TestListMorpheusClusterPlansKeepsAnErrorThatIsNotNotFound(t *testing.T) {
	var calls int
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadGateway)
	})
	if _, listError := testClient.ListMorpheusClusterPlans("c1"); listError == nil {
		t.Fatal("a 502 read no error")
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want only the cluster route", calls)
	}
}
