package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

// The agent CI settings lane parity table. A path or method typo here fails
// as a 404 against a real platform and passes every command-wiring test that
// only checks the flag plumbing, so both routes are pinned on the request
// itself the way the bearer-lane application operations are.
func TestAgentCISettingsLaneParity(t *testing.T) {
	workerCount := 2
	storageClass := "proxmox-csi"

	lanes := []struct {
		name       string
		wantMethod string
		wantBody   map[string]any
		call       func(testClient *Client) error
	}{
		{
			name:       "get reads the cluster's settings",
			wantMethod: http.MethodGet,
			call: func(testClient *Client) error {
				_, getError := testClient.GetAgentCISettings(context.Background(), "cluster-1")
				return getError
			},
		},
		{
			name:       "set sends both members when both are named",
			wantMethod: http.MethodPut,
			wantBody:   map[string]any{"ci_worker_count": float64(2), "ci_storage_class": "proxmox-csi"},
			call: func(testClient *Client) error {
				_, updateError := testClient.UpdateAgentCISettings(context.Background(), "cluster-1",
					AgentCISettingsUpdate{CIWorkerCount: &workerCount, CIStorageClass: &storageClass})
				return updateError
			},
		},
		{
			// The whole point of the tri-state: a worker-count change must
			// not carry a storage class the caller never named, or it
			// resets one someone set earlier.
			name:       "set omits the storage class the caller did not name",
			wantMethod: http.MethodPut,
			wantBody:   map[string]any{"ci_worker_count": float64(2)},
			call: func(testClient *Client) error {
				_, updateError := testClient.UpdateAgentCISettings(context.Background(), "cluster-1",
					AgentCISettingsUpdate{CIWorkerCount: &workerCount})
				return updateError
			},
		},
	}

	runReservation := AgentCIRunReservationOn
	lanes = append(lanes, struct {
		name       string
		wantMethod string
		wantBody   map[string]any
		call       func(testClient *Client) error
	}{
		name:       "set sends only the run reservation when it alone is named",
		wantMethod: http.MethodPut,
		wantBody:   map[string]any{"ci_run_reservation": "on"},
		call: func(testClient *Client) error {
			_, updateError := testClient.UpdateAgentCISettings(context.Background(), "cluster-1",
				AgentCISettingsUpdate{CIRunReservation: &runReservation})
			return updateError
		},
	})

	stepWorkspaces := AgentCIStepWorkspacesShadow
	lanes = append(lanes, struct {
		name       string
		wantMethod string
		wantBody   map[string]any
		call       func(testClient *Client) error
	}{
		name:       "set sends only the step workspaces when they alone are named",
		wantMethod: http.MethodPut,
		wantBody:   map[string]any{"ci_step_workspaces": "shadow"},
		call: func(testClient *Client) error {
			_, updateError := testClient.UpdateAgentCISettings(context.Background(), "cluster-1",
				AgentCISettingsUpdate{CIStepWorkspaces: &stepWorkspaces})
			return updateError
		},
	})

	nodeLocalCache, inPlaceCPUResize := AgentCINodeLocalCacheOn, AgentCIInPlaceCPUResizeOff
	stepPacking, stepScratch := AgentCIStepPackingOn, AgentCIStepScratchStorageClass
	lanes = append(lanes, struct {
		name       string
		wantMethod string
		wantBody   map[string]any
		call       func(testClient *Client) error
	}{
		name:       "set sends the node-local cache and in-place CPU resize when they alone are named",
		wantMethod: http.MethodPut,
		wantBody:   map[string]any{"ci_node_local_cache": "on", "ci_in_place_cpu_resize": "off"},
		call: func(testClient *Client) error {
			_, updateError := testClient.UpdateAgentCISettings(context.Background(), "cluster-1",
				AgentCISettingsUpdate{CINodeLocalCache: &nodeLocalCache, CIInPlaceCPUResize: &inPlaceCPUResize})
			return updateError
		},
	}, struct {
		name       string
		wantMethod string
		wantBody   map[string]any
		call       func(testClient *Client) error
	}{
		name:       "set sends step packing when it alone is named",
		wantMethod: http.MethodPut,
		wantBody:   map[string]any{"ci_step_packing": "on"},
		call: func(testClient *Client) error {
			_, updateError := testClient.UpdateAgentCISettings(context.Background(), "cluster-1",
				AgentCISettingsUpdate{CIStepPacking: &stepPacking})
			return updateError
		},
	}, struct {
		name       string
		wantMethod string
		wantBody   map[string]any
		call       func(testClient *Client) error
	}{
		name:       "set sends step scratch when it alone is named",
		wantMethod: http.MethodPut,
		wantBody:   map[string]any{"ci_step_scratch": "storage_class"},
		call: func(testClient *Client) error {
			_, updateError := testClient.UpdateAgentCISettings(context.Background(), "cluster-1",
				AgentCISettingsUpdate{CIStepScratch: &stepScratch})
			return updateError
		},
	})

	// 0 turns warm pods off, so a pointer to 0 must reach the body.
	warmPodsOff, automaticSizing := 0, AgentCIAutomaticSizingShadow
	lanes = append(lanes, struct {
		name       string
		wantMethod string
		wantBody   map[string]any
		call       func(testClient *Client) error
	}{
		name:       "set sends the warm pods, 0 included, and automatic sizing when they alone are named",
		wantMethod: http.MethodPut,
		wantBody:   map[string]any{"ci_warm_pods": float64(0), "ci_automatic_sizing": "shadow"},
		call: func(testClient *Client) error {
			_, updateError := testClient.UpdateAgentCISettings(context.Background(), "cluster-1",
				AgentCISettingsUpdate{CIWarmPods: &warmPodsOff, CIAutomaticSizing: &automaticSizing})
			return updateError
		},
	})

	for _, lane := range lanes {
		t.Run(lane.name, func(t *testing.T) {
			var seenMethod, seenPath string
			var seenBody map[string]any
			testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
				seenMethod, seenPath = request.Method, request.URL.Path
				if request.Method != http.MethodGet {
					if decodeError := json.NewDecoder(request.Body).Decode(&seenBody); decodeError != nil {
						t.Fatalf("decode request body: %v", decodeError)
					}
				}
				jsonResponse(t, writer, http.StatusOK, AgentCISettings{ApplyState: AgentCIApplyStateApplied})
			})

			if callError := lane.call(testClient); callError != nil {
				t.Fatalf("call error = %v", callError)
			}
			if seenMethod != lane.wantMethod {
				t.Errorf("method = %s, want %s", seenMethod, lane.wantMethod)
			}
			if seenPath != "/api/v1/org/clusters/cluster-1/agent/ci-settings" {
				t.Errorf("path = %s", seenPath)
			}
			if lane.wantBody == nil {
				return
			}
			if len(seenBody) != len(lane.wantBody) {
				t.Fatalf("body = %v, want exactly %v", seenBody, lane.wantBody)
			}
			for key, want := range lane.wantBody {
				if seenBody[key] != want {
					t.Errorf("body[%q] = %v, want %v", key, seenBody[key], want)
				}
			}
		})
	}
}

// Zero is a real value on both members - 0 workers disables the scheduler
// and an empty storage class means the cluster default - so a pointer to a
// zero value has to survive marshalling rather than being dropped as empty.
func TestUpdateAgentCISettingsSendsExplicitZeroValues(t *testing.T) {
	workerCount := 0
	storageClass := ""
	var seenBody map[string]any
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		if decodeError := json.NewDecoder(request.Body).Decode(&seenBody); decodeError != nil {
			t.Fatalf("decode request body: %v", decodeError)
		}
		jsonResponse(t, writer, http.StatusOK, AgentCISettings{})
	})

	if _, updateError := testClient.UpdateAgentCISettings(context.Background(), "cluster-1",
		AgentCISettingsUpdate{CIWorkerCount: &workerCount, CIStorageClass: &storageClass}); updateError != nil {
		t.Fatalf("UpdateAgentCISettings error = %v", updateError)
	}
	if _, present := seenBody["ci_worker_count"]; !present {
		t.Errorf("ci_worker_count 0 was dropped from the body: %v", seenBody)
	}
	if _, present := seenBody["ci_storage_class"]; !present {
		t.Errorf("ci_storage_class \"\" was dropped from the body: %v", seenBody)
	}
}

// An empty value returns the workspaces to inheriting, so a pointer to "" has to
// reach the platform, and a write that does not name the class must not send it:
// a member sent by accident would undo the class an operator pinned.
func TestUpdateAgentCISettingsSendsTheAnkraWorkspaceClassOnlyWhenNamed(t *testing.T) {
	var seenBody map[string]any
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		seenBody = nil
		if decodeError := json.NewDecoder(request.Body).Decode(&seenBody); decodeError != nil {
			t.Fatalf("decode request body: %v", decodeError)
		}
		jsonResponse(t, writer, http.StatusOK, AgentCISettings{})
	})

	workspaceClass := ""
	if _, updateError := testClient.UpdateAgentCISettings(context.Background(), "cluster-1",
		AgentCISettingsUpdate{AnkraWorkspaceStorageClass: &workspaceClass}); updateError != nil {
		t.Fatalf("UpdateAgentCISettings error = %v", updateError)
	}
	if value, present := seenBody["ankra_workspace_storage_class"]; !present || value != "" {
		t.Errorf("an explicit empty workspace class was not sent: %v", seenBody)
	}

	workerCount := 2
	if _, updateError := testClient.UpdateAgentCISettings(context.Background(), "cluster-1",
		AgentCISettingsUpdate{CIWorkerCount: &workerCount}); updateError != nil {
		t.Fatalf("UpdateAgentCISettings error = %v", updateError)
	}
	if _, present := seenBody["ankra_workspace_storage_class"]; present {
		t.Errorf("a write that does not name the workspace class sent it: %v", seenBody)
	}
}

// A platform older than the setting does not send the member, which has to read
// as not reported rather than as an empty class.
func TestAgentCISettingsTellsAnAbsentWorkspaceClassFromAnEmptyOne(t *testing.T) {
	var absent AgentCISettings
	if decodeError := json.Unmarshal([]byte(`{"ci_worker_count": 1}`), &absent); decodeError != nil {
		t.Fatal(decodeError)
	}
	if absent.AnkraWorkspaceStorageClass != nil {
		t.Errorf("an absent member decoded as %q", *absent.AnkraWorkspaceStorageClass)
	}
	var empty AgentCISettings
	if decodeError := json.Unmarshal([]byte(`{"ankra_workspace_storage_class": ""}`), &empty); decodeError != nil {
		t.Fatal(decodeError)
	}
	if empty.AnkraWorkspaceStorageClass == nil || *empty.AnkraWorkspaceStorageClass != "" {
		t.Errorf("an empty member decoded as %v", empty.AnkraWorkspaceStorageClass)
	}
}

func TestGetAgentCISettingsDecodesTheResponse(t *testing.T) {
	updatedAt := "2026-09-06T10:00:00Z"
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		jsonResponse(t, writer, http.StatusOK, AgentCISettings{
			CIWorkerCount:         4,
			CIStorageClass:        "proxmox-csi",
			AgentVersion:          "2.1.1107",
			SupportsPipelineSteps: true,
			ApplyState:            AgentCIApplyStateApplied,
			UpdatedAt:             &updatedAt,
		})
	})

	settings, getError := testClient.GetAgentCISettings(context.Background(), "cluster-1")
	if getError != nil {
		t.Fatalf("GetAgentCISettings error = %v", getError)
	}
	if settings.CIWorkerCount != 4 || settings.CIStorageClass != "proxmox-csi" {
		t.Errorf("settings = %+v", settings)
	}
	if !settings.SupportsPipelineSteps || settings.ApplyState != AgentCIApplyStateApplied {
		t.Errorf("capability/apply state = %+v", settings)
	}
	if settings.UpdatedAt == nil || *settings.UpdatedAt != updatedAt {
		t.Errorf("updated_at = %v", settings.UpdatedAt)
	}
}

// ci_run_reservation and supports_run_reservation decode when the platform
// sends them, and stay nil when it predates them: "not reported" is never
// read as "off" or "not supported".
func TestGetAgentCISettingsDecodesTheRunReservation(t *testing.T) {
	for name, testCase := range map[string]struct {
		body          string
		wantMode      *string
		wantSupported *bool
	}{
		"current platform": {
			body:          `{"ci_worker_count":2,"ci_run_reservation":"shadow","supports_run_reservation":true}`,
			wantMode:      strPtr(AgentCIRunReservationShadow),
			wantSupported: boolPtr(true),
		},
		"older platform": {body: `{"ci_worker_count":2}`},
	} {
		t.Run(name, func(t *testing.T) {
			testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				_, _ = writer.Write([]byte(testCase.body))
			})
			settings, getError := testClient.GetAgentCISettings(context.Background(), "cluster-1")
			if getError != nil {
				t.Fatalf("GetAgentCISettings error = %v", getError)
			}
			if (settings.CIRunReservation == nil) != (testCase.wantMode == nil) ||
				(settings.CIRunReservation != nil && *settings.CIRunReservation != *testCase.wantMode) {
				t.Errorf("ci_run_reservation = %v, want %v", settings.CIRunReservation, testCase.wantMode)
			}
			if (settings.SupportsRunReservation == nil) != (testCase.wantSupported == nil) ||
				(settings.SupportsRunReservation != nil && *settings.SupportsRunReservation != *testCase.wantSupported) {
				t.Errorf("supports_run_reservation = %v, want %v", settings.SupportsRunReservation, testCase.wantSupported)
			}
		})
	}
}

// ci_step_workspaces and supports_step_workspaces decode when the platform
// sends them, and stay nil when it predates them: "not reported" is never read
// as "off" or "not supported".
func TestGetAgentCISettingsDecodesTheStepWorkspaces(t *testing.T) {
	for name, testCase := range map[string]struct {
		body          string
		wantMode      *string
		wantSupported *bool
	}{
		"current platform": {
			body:          `{"ci_worker_count":2,"ci_step_workspaces":"shadow","supports_step_workspaces":true}`,
			wantMode:      strPtr(AgentCIStepWorkspacesShadow),
			wantSupported: boolPtr(true),
		},
		"older platform": {body: `{"ci_worker_count":2}`},
	} {
		t.Run(name, func(t *testing.T) {
			testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				_, _ = writer.Write([]byte(testCase.body))
			})
			settings, getError := testClient.GetAgentCISettings(context.Background(), "cluster-1")
			if getError != nil {
				t.Fatalf("GetAgentCISettings error = %v", getError)
			}
			if (settings.CIStepWorkspaces == nil) != (testCase.wantMode == nil) ||
				(settings.CIStepWorkspaces != nil && *settings.CIStepWorkspaces != *testCase.wantMode) {
				t.Errorf("ci_step_workspaces = %v, want %v", settings.CIStepWorkspaces, testCase.wantMode)
			}
			if (settings.SupportsStepWorkspaces == nil) != (testCase.wantSupported == nil) ||
				(settings.SupportsStepWorkspaces != nil && *settings.SupportsStepWorkspaces != *testCase.wantSupported) {
				t.Errorf("supports_step_workspaces = %v, want %v", settings.SupportsStepWorkspaces, testCase.wantSupported)
			}
		})
	}
}

// The warm pods and automatic sizing decode when the platform sends them, a
// warm pod count of 0 included, and stay nil when it predates them: "not
// reported" is never read as 0 or "off".
func TestGetAgentCISettingsDecodesTheWarmPodsAndAutomaticSizing(t *testing.T) {
	zero := 0
	for name, testCase := range map[string]struct {
		body          string
		wantWarmPods  *int
		wantSupported *bool
		wantSizing    *string
	}{
		"current platform": {
			body:          `{"ci_warm_pods":0,"supports_warm_pods":false,"ci_automatic_sizing":"on"}`,
			wantWarmPods:  &zero,
			wantSupported: boolPtr(false),
			wantSizing:    strPtr(AgentCIAutomaticSizingOn),
		},
		"older platform": {body: `{"ci_worker_count":2}`},
	} {
		t.Run(name, func(t *testing.T) {
			testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				_, _ = writer.Write([]byte(testCase.body))
			})
			settings, getError := testClient.GetAgentCISettings(context.Background(), "cluster-1")
			if getError != nil {
				t.Fatalf("GetAgentCISettings error = %v", getError)
			}
			if (settings.CIWarmPods == nil) != (testCase.wantWarmPods == nil) ||
				(settings.CIWarmPods != nil && *settings.CIWarmPods != *testCase.wantWarmPods) {
				t.Errorf("ci_warm_pods = %v, want %v", settings.CIWarmPods, testCase.wantWarmPods)
			}
			if (settings.SupportsWarmPods == nil) != (testCase.wantSupported == nil) ||
				(settings.SupportsWarmPods != nil && *settings.SupportsWarmPods != *testCase.wantSupported) {
				t.Errorf("supports_warm_pods = %v, want %v", settings.SupportsWarmPods, testCase.wantSupported)
			}
			if (settings.CIAutomaticSizing == nil) != (testCase.wantSizing == nil) ||
				(settings.CIAutomaticSizing != nil && *settings.CIAutomaticSizing != *testCase.wantSizing) {
				t.Errorf("ci_automatic_sizing = %v, want %v", settings.CIAutomaticSizing, testCase.wantSizing)
			}
		})
	}
}

// The three refusals the routes can answer with reach the caller as
// themselves: the RBAC 403 as a typed permission denial naming
// agents.manage, and the 404 and 422 carrying the server's own wording so
// the CLI never has to guess at a rule the platform owns.
func TestAgentCISettingsRefusalsSurfaceVerbatim(t *testing.T) {
	t.Run("403 names the permission", func(t *testing.T) {
		testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
			jsonResponse(t, writer, http.StatusForbidden,
				map[string]any{"detail": "permission_denied", "permission": "agents.manage"})
		})

		_, updateError := testClient.UpdateAgentCISettings(context.Background(), "cluster-1",
			AgentCISettingsUpdate{})
		var denied *PermissionDeniedError
		if !errors.As(updateError, &denied) {
			t.Fatalf("error = %v, want *PermissionDeniedError", updateError)
		}
		if denied.Permission != "agents.manage" {
			t.Errorf("permission = %q, want agents.manage", denied.Permission)
		}
	})

	t.Run("404 keeps the server's wording and status", func(t *testing.T) {
		testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
			jsonResponse(t, writer, http.StatusNotFound,
				map[string]any{"detail": "cluster not found in this organisation"})
		})

		_, getError := testClient.GetAgentCISettings(context.Background(), "cluster-1")
		var unexpected *UnexpectedResponseError
		if !errors.As(getError, &unexpected) {
			t.Fatalf("error = %v, want *UnexpectedResponseError", getError)
		}
		if unexpected.StatusCode != http.StatusNotFound {
			t.Errorf("status = %d, want 404", unexpected.StatusCode)
		}
		if unexpected.Error() != "cluster not found in this organisation" {
			t.Errorf("message = %q, want the server's detail verbatim", unexpected.Error())
		}
	})

	t.Run("422 keeps the server's validation wording", func(t *testing.T) {
		testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
			jsonResponse(t, writer, http.StatusUnprocessableEntity,
				map[string]any{"detail": "ci_worker_count must be between 0 and 32"})
		})

		_, updateError := testClient.UpdateAgentCISettings(context.Background(), "cluster-1",
			AgentCISettingsUpdate{})
		if updateError == nil || updateError.Error() != "ci_worker_count must be between 0 and 32" {
			t.Fatalf("error = %v, want the server's detail verbatim", updateError)
		}
	})
}

// A cluster id reaches the client straight from --cluster resolution, so it
// is escaped rather than concatenated into the path.
func TestAgentCISettingsEscapesTheClusterID(t *testing.T) {
	var seenPath string
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		seenPath = request.URL.EscapedPath()
		jsonResponse(t, writer, http.StatusOK, AgentCISettings{})
	})

	if _, getError := testClient.GetAgentCISettings(context.Background(), "a/../b"); getError != nil {
		t.Fatalf("GetAgentCISettings error = %v", getError)
	}
	if seenPath != "/api/v1/org/clusters/a%2F..%2Fb/agent/ci-settings" {
		t.Errorf("path = %s, want the id escaped into one segment", seenPath)
	}
}
