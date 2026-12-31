package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestListClusters(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		wantErr bool
	}{
		{
			name: "200 with pagination",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/clusters" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				jsonResponse(t, w, http.StatusOK, ClusterListResponse{
					Result: []ClusterListItem{
						{ID: "id1", Name: "cluster1", State: "online"},
					},
					Pagination: Pagination{TotalCount: 1, Page: 1, PageSize: 25, TotalPages: 1},
				})
			},
			wantErr: false,
		},
		{
			name: "401 error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testClient := newTestClient(t, tt.handler)
			got, err := testClient.ListClusters(1, 25)
			if (err != nil) != tt.wantErr {
				t.Errorf("ListClusters() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && (got == nil || len(got.Result) != 1 || got.Result[0].Name != "cluster1") {
				t.Errorf("ListClusters() got = %v", got)
			}
		})
	}
}

func TestGetCluster(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		wantErr bool
	}{
		{
			name: "found",
			handler: func(w http.ResponseWriter, r *http.Request) {
				// The server reads `name` (cluster_name never existed
				// server-side) and the page must be explicit, or the
				// default 25-row first page hides everything sorted
				// past it (ankra-99r3d).
				if !strings.Contains(r.URL.RawQuery, "name=my-cluster") ||
					strings.Contains(r.URL.RawQuery, "cluster_name=") ||
					!strings.Contains(r.URL.RawQuery, "page_size=100") {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				jsonResponse(t, w, http.StatusOK, ClusterListResponse{
					Result: []ClusterListItem{
						{ID: "id1", Name: "my-cluster", State: "online"},
					},
					Pagination: Pagination{TotalCount: 1, Page: 1, PageSize: 25, TotalPages: 1},
				})
			},
			wantErr: false,
		},
		{
			name: "not found",
			handler: func(w http.ResponseWriter, r *http.Request) {
				jsonResponse(t, w, http.StatusOK, ClusterListResponse{
					Result:     []ClusterListItem{},
					Pagination: Pagination{TotalCount: 0, Page: 1, PageSize: 25, TotalPages: 0},
				})
			},
			wantErr: true,
		},
		{
			name: "prefix match is rejected",
			handler: func(w http.ResponseWriter, r *http.Request) {
				jsonResponse(t, w, http.StatusOK, ClusterListResponse{
					Result: []ClusterListItem{
						{ID: "id2", Name: "my-cluster-staging", State: "online"},
					},
					Pagination: Pagination{TotalCount: 1, Page: 1, PageSize: 25, TotalPages: 1},
				})
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testClient := newTestClient(t, tt.handler)
			got, err := testClient.GetCluster("my-cluster")
			if (err != nil) != tt.wantErr {
				t.Errorf("GetCluster() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && got.Name != "my-cluster" {
				t.Errorf("GetCluster() got.Name = %v, want my-cluster", got.Name)
			}
		})
	}
}

// The server's name filter is a substring match, so the exact name can sit
// past the first page; reading only page 1 reported such a cluster as
// absent, which `ankra delete cluster` turns into "does not exist" (exit 3).
func TestGetClusterReadsEveryPageBeforeCallingANameAbsent(t *testing.T) {
	var pages []string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		pages = append(pages, page)
		result := []ClusterListItem{{ID: "id-" + page, Name: "my-cluster-" + page}}
		if page == "2" {
			result = append(result, ClusterListItem{ID: "id-exact", Name: "my-cluster"})
		}
		jsonResponse(t, w, http.StatusOK, ClusterListResponse{
			Result: result, Pagination: Pagination{TotalCount: 300, Page: 1, PageSize: 100, TotalPages: 3},
		})
	})
	got, err := testClient.GetCluster("my-cluster")
	if err != nil || got.ID != "id-exact" {
		t.Fatalf("GetCluster() = %+v, %v; want the exact match on page 2", got, err)
	}
	if strings.Join(pages, ",") != "1,2" {
		t.Fatalf("pages read = %v, want 1,2", pages)
	}
}

// A response without a page count ends only on a short page: a full first
// page with the count missing must not read as "no such cluster".
func TestGetClusterWithoutAPageCountReadsOnUntilAShortPage(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var result []ClusterListItem
		if r.URL.Query().Get("page") == "1" {
			for index := range 100 {
				result = append(result, ClusterListItem{ID: fmt.Sprintf("id-%d", index), Name: fmt.Sprintf("my-cluster-%d", index)})
			}
		} else {
			result = []ClusterListItem{{ID: "id-exact", Name: "my-cluster"}}
		}
		jsonResponse(t, w, http.StatusOK, ClusterListResponse{Result: result})
	})
	got, err := testClient.GetCluster("my-cluster")
	if err != nil || got.ID != "id-exact" {
		t.Fatalf("GetCluster() = %+v, %v; want the exact match on page 2", got, err)
	}
}

func TestGetClusterCappedListingIsNotAnAbsence(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(t, w, http.StatusOK, ClusterListResponse{
			Result:     []ClusterListItem{{ID: "id", Name: "my-cluster-other"}},
			Pagination: Pagination{TotalCount: 100000, Page: 1, PageSize: 100, TotalPages: 1000},
		})
	})
	_, err := testClient.GetCluster("my-cluster")
	if err == nil || errors.Is(err, ErrClusterNotFound) {
		t.Fatalf("a listing cut short by the page cap must not read as not found, got %v", err)
	}
}

func TestDeleteCluster(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		wantErr bool
	}{
		{
			name: "200",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodDelete || !strings.HasSuffix(r.URL.Path, "/clusters/my-cluster") {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				w.WriteHeader(http.StatusOK)
			},
			wantErr: false,
		},
		{
			name: "non-200",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("server error"))
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testClient := newTestClient(t, tt.handler)
			err := testClient.DeleteCluster(context.Background(), "my-cluster")
			if (err != nil) != tt.wantErr {
				t.Errorf("DeleteCluster() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestTriggerReconcile(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		wantErr bool
	}{
		{
			name: "200",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				jsonResponse(t, w, http.StatusOK, TriggerReconcileResult{CreatedOperations: 2})
			},
			wantErr: false,
		},
		{
			name: "error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("reconcile failed"))
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testClient := newTestClient(t, tt.handler)
			got, err := testClient.TriggerReconcile(context.Background(), "cluster-id")
			if (err != nil) != tt.wantErr {
				t.Errorf("TriggerReconcile() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && got.CreatedOperations != 2 {
				t.Errorf("TriggerReconcile() got.CreatedOperations = %d, want 2 - the wire field is created_operations", got.CreatedOperations)
			}
		})
	}
}

func TestProvisionCluster(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		wantErr bool
	}{
		{
			name: "success",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || !strings.Contains(r.URL.Path, "/provision") {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				jsonResponse(t, w, http.StatusOK, ProvisionClusterResult{MarkedToStartAt: "2025-06-01T00:00:00Z"})
			},
			wantErr: false,
		},
		{
			name: "error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("provision failed"))
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testClient := newTestClient(t, tt.handler)
			got, err := testClient.ProvisionCluster(context.Background(), "cluster-id")
			if (err != nil) != tt.wantErr {
				t.Errorf("ProvisionCluster() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && got.MarkedToStartAt == "" {
				t.Errorf("ProvisionCluster() got empty MarkedToStartAt")
			}
		})
	}
}

func TestDeprovisionCluster(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		wantErr bool
	}{
		{
			name: "success",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || !strings.Contains(r.URL.Path, "/deprovision") {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				// The historical auto_delete/force parameters were parsed and
				// discarded server-side, so the client no longer sends them.
				if r.URL.RawQuery != "" {
					t.Errorf("expected no query parameters, got %s", r.URL.RawQuery)
				}
				jsonResponse(t, w, http.StatusOK, DeprovisionClusterResult{MarkedForDeprovisionAt: "2025-06-01T00:00:00Z"})
			},
			wantErr: false,
		},
		{
			name: "error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("deprovision failed"))
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testClient := newTestClient(t, tt.handler)
			got, err := testClient.DeprovisionCluster(context.Background(), "cluster-id")
			if (err != nil) != tt.wantErr {
				t.Errorf("DeprovisionCluster() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && got.MarkedForDeprovisionAt == "" {
				t.Errorf("DeprovisionCluster() got empty MarkedForDeprovisionAt")
			}
		})
	}
}

func TestRollToClusterResourceVersion(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		wantErr bool
	}{
		{
			name: "success",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/clusters/resources/roll-to" {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				jsonResponse(t, w, http.StatusOK, RollToClusterResourceVersionResult{Ok: true})
			},
			wantErr: false,
		},
		{
			name: "error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("roll-to failed"))
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testClient := newTestClient(t, tt.handler)
			got, err := testClient.RollToClusterResourceVersion(context.Background(), "cluster-id", "version-1")
			if (err != nil) != tt.wantErr {
				t.Errorf("RollToClusterResourceVersion() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && !got.Ok {
				t.Errorf("RollToClusterResourceVersion() got.Ok = false, want true")
			}
		})
	}
}

func TestApplyCluster(t *testing.T) {
	validRequest := CreateImportClusterRequest{
		Name:        "test-cluster",
		Description: "test",
		Spec: CreateResourceSpec{
			Stacks: []Stack{{Name: "stack1", Description: "desc"}},
		},
	}
	tests := []struct {
		name    string
		handler http.HandlerFunc
		wantErr bool
	}{
		{
			name: "success with ImportResponse",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				if got := r.URL.Query().Get("wait"); got != "true" {
					t.Errorf("wait query = %q, want true", got)
				}
				jsonResponse(t, w, http.StatusOK, ImportResponse{
					Name:          "test-cluster",
					ClusterId:     "cluster-123",
					ImportCommand: "ankra cluster import ...",
				})
			},
			wantErr: false,
		},
		{
			name: "accepted without wait",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if got := r.URL.Query().Get("wait"); got != "false" {
					t.Errorf("wait query = %q, want false", got)
				}
				jsonResponse(t, w, http.StatusAccepted, AsyncWriteAcceptedResponse{Status: "accepted"})
			},
			wantErr: false,
		},
		{
			name: "server error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("internal server error"))
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testClient := newTestClient(t, tt.handler)
			waitForResult := tt.name != "accepted without wait"
			got, submitted, err := testClient.ApplyCluster(context.Background(), validRequest, waitForResult)
			if (err != nil) != tt.wantErr {
				t.Errorf("ApplyCluster() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if tt.name == "accepted without wait" {
				if !submitted || got != nil {
					t.Errorf("ApplyCluster() submitted=%v got=%v, want submitted=true got=nil", submitted, got)
				}
				return
			}
			if !tt.wantErr && (got == nil || got.ClusterId != "cluster-123") {
				t.Errorf("ApplyCluster() got = %v", got)
			}
		})
	}
}

// A git-push-deferral 422 on apply is a designed refusal — the cluster write
// is committed and live — so it must come back as success carrying the
// deferral, with the payload fields empty (the platform sends none); a
// GIT_PUSH_FAILED or codeless 422 keeps today's error (ankra-qezdv).
func TestApplyCluster_GitPushBoundary(t *testing.T) {
	request := CreateImportClusterRequest{
		Name: "test-cluster",
		Spec: CreateResourceSpec{Stacks: []Stack{}},
	}

	t.Run("deferred is success", func(t *testing.T) {
		testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(deferredBody))
		})
		got, submitted, err := testClient.ApplyCluster(context.Background(), request, true)
		if err != nil {
			t.Fatalf("deferred git push must be success, got error: %v", err)
		}
		if submitted {
			t.Error("submitted = true, want false")
		}
		if got == nil || !got.GitPushDeferred {
			t.Fatalf("got = %+v, want GitPushDeferred=true", got)
		}
		if got.GitPushMessage != deferralDetail {
			t.Errorf("GitPushMessage = %q, want the platform detail verbatim", got.GitPushMessage)
		}
		if got.ClusterId != "" || got.Name != "" {
			t.Errorf("payload fields must stay empty on a deferral, got name=%q id=%q", got.Name, got.ClusterId)
		}
	})

	for name, body := range map[string]string{
		"failed":   failedBody,
		"codeless": `{"detail":"` + deferralDetail + `"}`,
	} {
		t.Run(name+" stays an error", func(t *testing.T) {
			testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(body))
			})
			_, _, err := testClient.ApplyCluster(context.Background(), request, true)
			if err == nil {
				t.Fatal("expected error, got success")
			}
		})
	}
}

// TestApplyClusterSendsGroupLabels pins the wire half of ankra-o0k2f: the
// organizational 'group' label reaches the import body for the manifests and
// addons that carry one, and is omitted entirely for the ones that do not, so
// an ungrouped resource sends the same bytes it always did.
func TestApplyClusterSendsGroupLabels(t *testing.T) {
	request := CreateImportClusterRequest{
		Name: "grouped-cluster",
		Spec: CreateResourceSpec{
			Stacks: []Stack{{
				Name:      "platform",
				Manifests: []Manifest{{Name: "namespaces", Group: "bootstrap"}},
				Addons: []Addon{
					{Name: "cert-manager", ChartName: "cert-manager", ChartVersion: "1.14.5", Group: "platform services"},
					{Name: "nginx", ChartName: "nginx", ChartVersion: "1.0.0"},
				},
			}},
		},
	}

	var body map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decoding request body: %v", err)
		}
		jsonResponse(t, w, http.StatusOK, ImportResponse{Name: "grouped-cluster", ClusterId: "cluster-123"})
	}

	testClient := newTestClient(t, handler)
	if _, _, err := testClient.ApplyCluster(context.Background(), request, true); err != nil {
		t.Fatalf("ApplyCluster() error = %v", err)
	}

	stack := body["spec"].(map[string]any)["stacks"].([]any)[0].(map[string]any)
	manifest := stack["manifests"].([]any)[0].(map[string]any)
	if manifest["group"] != "bootstrap" {
		t.Errorf("manifest group = %v, want %q", manifest["group"], "bootstrap")
	}
	addons := stack["addons"].([]any)
	if grouped := addons[0].(map[string]any); grouped["group"] != "platform services" {
		t.Errorf("addon group = %v, want %q", grouped["group"], "platform services")
	}
	if ungrouped := addons[1].(map[string]any); ungrouped["group"] != nil {
		t.Errorf("ungrouped addon must omit the key, got %v", ungrouped["group"])
	}
}

func TestValidateCluster(t *testing.T) {
	spec := CreateResourceSpec{Stacks: []Stack{{Name: "stack1"}}}

	t.Run("returns errors and warnings", func(t *testing.T) {
		handler := func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/api/v1/clusters/validate" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			jsonResponse(t, w, http.StatusOK, ValidateClusterResponse{
				Errors: []ImportResponseResourceError{
					{Name: "nginx", Kind: "addon", Errors: []ImportResponseErrorItem{{Key: "chart_name", Message: "not found"}}},
				},
				Warnings: []ValidationWarning{
					{Kind: "manifest", Name: "db-secret", Key: "encrypted_paths", Message: "plaintext", Category: "secrets_plaintext"},
				},
			})
		}
		got, err := newTestClient(t, handler).ValidateCluster(context.Background(), spec, false, "")
		if err != nil {
			t.Fatalf("ValidateCluster() unexpected error: %v", err)
		}
		if len(got.Errors) != 1 || got.Errors[0].Name != "nginx" {
			t.Errorf("ValidateCluster() errors = %+v", got.Errors)
		}
		if len(got.Warnings) != 1 || got.Warnings[0].Category != "secrets_plaintext" {
			t.Errorf("ValidateCluster() warnings = %+v", got.Warnings)
		}
	})

	t.Run("forwards cluster_id query and strict_secrets body", func(t *testing.T) {
		handler := func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("cluster_id") != "cluster-9" {
				t.Errorf("cluster_id = %q, want cluster-9", r.URL.Query().Get("cluster_id"))
			}
			var body ValidateClusterRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if !body.StrictSecrets {
				t.Errorf("strict_secrets = false, want true")
			}
			jsonResponse(t, w, http.StatusOK, ValidateClusterResponse{})
		}
		if _, err := newTestClient(t, handler).ValidateCluster(context.Background(), spec, true, "cluster-9"); err != nil {
			t.Fatalf("ValidateCluster() unexpected error: %v", err)
		}
	})

	t.Run("server error", func(t *testing.T) {
		handler := func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
		}
		if _, err := newTestClient(t, handler).ValidateCluster(context.Background(), spec, false, ""); err == nil {
			t.Error("ValidateCluster() expected error, got nil")
		}
	})
}

func TestCreateStackDrafts(t *testing.T) {
	stacks := []Stack{{Name: "web"}, {Name: "db"}}

	t.Run("posts the whole file once and reads one answer per stack", func(t *testing.T) {
		requests := 0
		var requestBody map[string]any
		handler := func(w http.ResponseWriter, r *http.Request) {
			requests++
			if r.Method != http.MethodPost || r.URL.Path != "/api/v1/clusters/cluster-1/stacks/drafts" {
				w.WriteHeader(http.StatusTeapot)
				return
			}
			if decodeError := json.NewDecoder(r.Body).Decode(&requestBody); decodeError != nil {
				t.Errorf("request body: %v", decodeError)
			}
			jsonResponse(t, w, http.StatusOK, map[string]any{"stacks": []map[string]any{
				{"stack_name": "web", "draft_id": "draft-web", "version": 1, "no_change": false, "replaced_draft_id": "old-web"},
				{"stack_name": "db", "draft_id": nil, "version": nil, "no_change": true, "replaced_draft_id": nil},
			}})
		}
		got, err := newTestClient(t, handler).CreateStackDrafts(context.Background(), "cluster-1", stacks, true)
		if err != nil {
			t.Fatalf("CreateStackDrafts() unexpected error: %v", err)
		}
		if requests != 1 {
			t.Errorf("requests = %d, want one for the whole file", requests)
		}
		if requestBody["replace"] != true {
			t.Errorf("replace = %v, want true", requestBody["replace"])
		}
		sentStacks, _ := requestBody["spec"].(map[string]any)["stacks"].([]any)
		if len(sentStacks) != 2 {
			t.Fatalf("spec.stacks = %v, want both stacks", requestBody["spec"])
		}
		want := []StagedStackDraft{
			{StackName: "web", DraftID: "draft-web", ReplacedDraftID: "old-web"},
			{StackName: "db", NoChange: true},
		}
		if !reflect.DeepEqual(got.Stacks, want) || len(got.Errors) != 0 {
			t.Errorf("CreateStackDrafts() = %+v, want %+v", got, want)
		}
	})

	t.Run("an explicit replace of false is sent", func(t *testing.T) {
		var requestBody map[string]any
		handler := func(w http.ResponseWriter, r *http.Request) {
			if decodeError := json.NewDecoder(r.Body).Decode(&requestBody); decodeError != nil {
				t.Errorf("request body: %v", decodeError)
			}
			jsonResponse(t, w, http.StatusOK, map[string]any{"stacks": []map[string]any{
				{"stack_name": "web", "draft_id": "draft-web"},
				{"stack_name": "db", "draft_id": "draft-db"},
			}})
		}
		if _, err := newTestClient(t, handler).CreateStackDrafts(context.Background(), "cluster-1", stacks, false); err != nil {
			t.Fatalf("CreateStackDrafts() unexpected error: %v", err)
		}
		if requestBody["replace"] != false {
			t.Errorf("replace = %v, want false", requestBody["replace"])
		}
	})

	// This route says "no change" per stack on a 200, so a 404 can only mean that
	// nothing was staged. It used to be read as "no change", which reported a success.
	t.Run("a 404 is a failure with its status, never no change", func(t *testing.T) {
		handler := func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"detail":"Not Found"}`))
		}
		got, err := newTestClient(t, handler).CreateStackDrafts(context.Background(), "cluster-1", stacks, false)
		if err == nil {
			t.Fatalf("CreateStackDrafts() = %+v, want an error", got)
		}
		var unexpected *UnexpectedResponseError
		if !errors.As(err, &unexpected) || unexpected.StatusCode != http.StatusNotFound {
			t.Errorf("CreateStackDrafts() error = %#v, want an UnexpectedResponseError with status 404", err)
		}
		if !strings.Contains(err.Error(), "nothing was staged") {
			t.Errorf("CreateStackDrafts() error = %q, want it to say nothing was staged", err)
		}
	})

	t.Run("validation errors are returned as the refusal of the file", func(t *testing.T) {
		handler := func(w http.ResponseWriter, r *http.Request) {
			jsonResponse(t, w, http.StatusUnprocessableEntity, map[string]any{
				"detail": []map[string]any{
					{"name": "grafana", "kind": "addon", "errors": []map[string]string{{"key": "chart_name", "message": "not found"}}},
				},
			})
		}
		got, err := newTestClient(t, handler).CreateStackDrafts(context.Background(), "cluster-1", stacks, false)
		if err != nil {
			t.Fatalf("CreateStackDrafts() unexpected error: %v", err)
		}
		if len(got.Errors) != 1 || got.Errors[0].Name != "grafana" || len(got.Stacks) != 0 {
			t.Errorf("CreateStackDrafts() = %+v", got)
		}
	})

	t.Run("a conflict is a refusal of the file and names no stack it did not name", func(t *testing.T) {
		handler := func(w http.ResponseWriter, r *http.Request) {
			jsonResponse(t, w, http.StatusConflict, map[string]any{"detail": "This stack is managed by a service."})
		}
		got, err := newTestClient(t, handler).CreateStackDrafts(context.Background(), "cluster-1", stacks, true)
		if err != nil {
			t.Fatalf("CreateStackDrafts() unexpected error: %v", err)
		}
		want := []ImportResponseResourceError{{Errors: []ImportResponseErrorItem{{Message: "This stack is managed by a service."}}}}
		if !reflect.DeepEqual(got.Errors, want) {
			t.Errorf("CreateStackDrafts() errors = %+v, want %+v", got.Errors, want)
		}
	})

	t.Run("an answer that leaves a stack out is an error", func(t *testing.T) {
		handler := func(w http.ResponseWriter, r *http.Request) {
			jsonResponse(t, w, http.StatusOK, map[string]any{"stacks": []map[string]any{
				{"stack_name": "web", "draft_id": "draft-web"},
			}})
		}
		got, err := newTestClient(t, handler).CreateStackDrafts(context.Background(), "cluster-1", stacks, false)
		if err == nil {
			t.Fatalf("CreateStackDrafts() = %+v, want an error for a short answer", got)
		}
	})

	t.Run("a stack with neither a draft nor no change is an error", func(t *testing.T) {
		handler := func(w http.ResponseWriter, r *http.Request) {
			jsonResponse(t, w, http.StatusOK, map[string]any{"stacks": []map[string]any{
				{"stack_name": "web", "draft_id": "draft-web"},
				{"stack_name": "db", "draft_id": nil, "no_change": false},
			}})
		}
		got, err := newTestClient(t, handler).CreateStackDrafts(context.Background(), "cluster-1", stacks, false)
		if err == nil {
			t.Fatalf("CreateStackDrafts() = %+v, want an error", got)
		}
	})

	t.Run("server error", func(t *testing.T) {
		handler := func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
		}
		if _, err := newTestClient(t, handler).CreateStackDrafts(context.Background(), "cluster-1", stacks, false); err == nil {
			t.Error("CreateStackDrafts() expected error, got nil")
		}
	})
}

func TestRollToReportsRefusalWithoutPrintingIDs(t *testing.T) {
	why := strings.Repeat("manifest 'config', ", 40) + "choose another version. Nothing was changed."
	ids := RollbackDetails{Version: "hidden-version", ResourceIDs: []string{"hidden-id"}}
	for _, test := range []struct {
		status int
		code   string
	}{
		{409, "ROLLBACK_NAME_TAKEN"}, {409, "ROLLBACK_PARKED_REMOVAL_REFUSED"}, {409, "ROLLBACK_ADDON_RELEASE_REFUSED"},
		{422, "ROLLBACK_BACKUP_ARCHIVER_NOT_KEPT"}, {422, "ROLLBACK_GRAPH_UNRECORDED"}, {422, "ROLLBACK_INFRASTRUCTURE_REFUSED"},
	} {
		t.Run(test.code, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				body := map[string]any{"error_code": test.code}
				if test.status == http.StatusConflict {
					body["detail"], body["details"] = why, ids
				} else {
					body["detail"] = map[string]any{"message": why, "code": test.code, "details": ids}
				}
				jsonResponse(t, w, test.status, body)
			})
			_, err := c.RollToClusterResourceVersion(t.Context(), "cluster", ids.Version)
			var refusal *UnexpectedResponseError
			if !errors.As(err, &refusal) || refusal.StatusCode != test.status || refusal.ErrorCode != test.code ||
				refusal.Error() != why || !reflect.DeepEqual(refusal.Rollback, &ids) {
				t.Fatalf("unexpected restore error: %#v", err)
			}
			if printed := fmt.Sprintf("%+v", fmt.Errorf("rolling to version: %w", err)); printed != "rolling to version: "+why {
				t.Fatalf("wrapped error included extra details: %s", printed)
			}
		})
	}
}

func TestRollToRefusalHandlesLegacyAndUnexpectedResponses(t *testing.T) {
	const code = "ROLLBACK_NAME_TAKEN"
	legacy := rollbackRefusal(409, []byte(`{"error_code":"ROLLBACK_NAME_TAKEN","detail":"\u001b[31mbusy\u001b[0m\n\u009b1mwait\u009b0m"}`))
	if legacy == nil || legacy.ErrorCode != code || legacy.Error() != "busy wait" || legacy.Rollback != nil {
		t.Fatalf("legacy conflict = %#v", legacy)
	}
	for _, body := range []string{
		`{"error_code":"ROLLBACK_NAME_TAKEN","detail":" "}`,
		`{"error_code":"ROLLBACK_NAME_TAKEN","detail":true}`,
		`{"error_code":"OTHER","detail":"unknown"}`,
		`{"error_code":"ROLLBACK_BACKUP_ARCHIVER_NOT_KEPT","detail":{"code":"OTHER","message":"unknown"}}`,
		`<html>bad gateway</html>`,
	} {
		if rollbackRefusal(409, []byte(body)) != nil || rollbackRefusal(422, []byte(body)) != nil {
			t.Errorf("accepted unexpected body %s", body)
		}
	}
}

func TestRollToBoundsLongResourceListsAndPreservesTheRemedy(t *testing.T) {
	body, err := json.Marshal(map[string]string{
		"error_code": "ROLLBACK_NAME_TAKEN",
		"detail":     "Restoring " + strings.Repeat("集", 8000) + ". Choose another version.",
		"token":      "hidden-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	refusal := rollbackRefusal(409, body)
	if refusal == nil || len([]rune(refusal.Error())) != 4096 || !strings.HasPrefix(refusal.Error(), "Restoring ") ||
		!strings.HasSuffix(refusal.Error(), "Choose another version.") || strings.Contains(refusal.Error(), "�") {
		t.Fatalf("unexpected bounded refusal: %v", refusal)
	}
}
