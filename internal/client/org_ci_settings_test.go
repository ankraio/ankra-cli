package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// The organisation CI settings lane parity table. A path or method typo here
// fails as a 404 against a real platform and passes every command-wiring test
// that only checks the flag plumbing, so both routes are pinned on the request
// itself, the way the agent CI settings lane is.
func TestOrganisationCISettingsLaneParity(t *testing.T) {
	lanes := []struct {
		name       string
		wantMethod string
		wantBody   map[string]any
		call       func(testClient *Client) error
	}{
		{
			name:       "get reads the organisation's settings",
			wantMethod: http.MethodGet,
			call: func(testClient *Client) error {
				_, getError := testClient.GetOrganisationCISettings(context.Background())
				return getError
			},
		},
		{
			// The endpoint reads presence, so the body must carry exactly
			// the keys the caller named and nothing it did not.
			name:       "set sends only the named setting",
			wantMethod: http.MethodPut,
			wantBody:   map[string]any{"ci_build_fallback": "none"},
			call: func(testClient *Client) error {
				_, updateError := testClient.UpdateOrganisationCISettings(context.Background(),
					map[string]any{"ci_build_fallback": "none"})
				return updateError
			},
		},
		{
			// Clearing the pipeline cluster is a present key with a null
			// value; an absent key would leave the cluster untouched.
			name:       "set clears the cluster with an explicit null",
			wantMethod: http.MethodPut,
			wantBody:   map[string]any{"ci_cluster_id": nil},
			call: func(testClient *Client) error {
				_, updateError := testClient.UpdateOrganisationCISettings(context.Background(),
					map[string]any{"ci_cluster_id": nil})
				return updateError
			},
		},
	}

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
				jsonResponse(t, writer, http.StatusOK, OrganisationCISettings{
					BuildFallback: CIBuildFallbackPlatformBuilders})
			})

			if callError := lane.call(testClient); callError != nil {
				t.Fatalf("call error = %v", callError)
			}
			if seenMethod != lane.wantMethod {
				t.Errorf("method = %s, want %s", seenMethod, lane.wantMethod)
			}
			if seenPath != "/api/v1/org/ci-settings" {
				t.Errorf("path = %s", seenPath)
			}
			if lane.wantBody == nil {
				return
			}
			if len(seenBody) != len(lane.wantBody) {
				t.Fatalf("body = %v, want exactly %v", seenBody, lane.wantBody)
			}
			for key, want := range lane.wantBody {
				got, isPresent := seenBody[key]
				if !isPresent {
					t.Errorf("body is missing %q: %v", key, seenBody)
					continue
				}
				if got != want {
					t.Errorf("body[%q] = %v, want %v", key, got, want)
				}
			}
		})
	}
}

// The wire record as production serves it today, every field included. A
// struct that dropped a field would still decode cleanly, so the only test
// that catches the omission is one that asserts the whole record.
func TestGetOrganisationCISettingsDecodesEveryField(t *testing.T) {
	const productionShape = `{
		"ci_cluster_id": "0b7c4d27-5f6a-4b8c-9d0e-1f2a3b4c5d6e",
		"ci_cluster_name": "launch-week-2026",
		"ci_build_fallback": "platform_builders",
		"ci_max_parallel_runs": 4,
		"ci_max_parallel_steps": 8,
		"ci_max_parallel_steps_auto": true,
		"ci_max_parallel_steps_reason": "12 slots over 3 runs",
		"ci_allowed_image_prefixes": ["ghcr.io/ankraio"],
		"ci_artifact_retention_days": 30,
		"ci_cache_retention_days": 14,
		"ci_run_retention_days": 90,
		"ci_image_gate": "app",
		"ci_ignore_unfixed": true,
		"ci_egress_allowed_cidrs": ["10.0.0.0/8"],
		"is_default": false,
		"updated_at": "2026-09-06T19:45:53.034986Z"
	}`
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte(productionShape))
	})

	settings, getError := testClient.GetOrganisationCISettings(context.Background())
	if getError != nil {
		t.Fatalf("GetOrganisationCISettings error = %v", getError)
	}
	if settings.ClusterID == nil || *settings.ClusterID != "0b7c4d27-5f6a-4b8c-9d0e-1f2a3b4c5d6e" {
		t.Errorf("ClusterID = %v", settings.ClusterID)
	}
	if settings.ClusterName == nil || *settings.ClusterName != "launch-week-2026" {
		t.Errorf("ClusterName = %v", settings.ClusterName)
	}
	if settings.BuildFallback != CIBuildFallbackPlatformBuilders {
		t.Errorf("BuildFallback = %q", settings.BuildFallback)
	}
	if settings.MaxParallelRuns != 4 || settings.MaxParallelSteps != 8 {
		t.Errorf("parallelism = %d/%d", settings.MaxParallelRuns, settings.MaxParallelSteps)
	}
	if settings.MaxParallelStepsAuto == nil || !*settings.MaxParallelStepsAuto {
		t.Errorf("MaxParallelStepsAuto = %v", settings.MaxParallelStepsAuto)
	}
	if settings.MaxParallelStepsReason == nil || *settings.MaxParallelStepsReason != "12 slots over 3 runs" {
		t.Errorf("MaxParallelStepsReason = %v", settings.MaxParallelStepsReason)
	}
	if len(settings.AllowedImagePrefixes) != 1 || settings.AllowedImagePrefixes[0] != "ghcr.io/ankraio" {
		t.Errorf("AllowedImagePrefixes = %v", settings.AllowedImagePrefixes)
	}
	if len(settings.EgressAllowedCIDRs) != 1 || settings.EgressAllowedCIDRs[0] != "10.0.0.0/8" {
		t.Errorf("EgressAllowedCIDRs = %v", settings.EgressAllowedCIDRs)
	}
	if settings.ArtifactRetentionDays != 30 || settings.CacheRetentionDays != 14 || settings.RunRetentionDays != 90 {
		t.Errorf("retention = %d/%d/%d", settings.ArtifactRetentionDays,
			settings.CacheRetentionDays, settings.RunRetentionDays)
	}
	if settings.ImageGate != CIImageGateApplicationDependencies {
		t.Errorf("ImageGate = %q", settings.ImageGate)
	}
	if !settings.IgnoreUnfixed {
		t.Errorf("IgnoreUnfixed = false, want true")
	}
	if settings.IsDefault {
		t.Errorf("IsDefault = true, want false")
	}
	if settings.UpdatedAt == nil {
		t.Errorf("UpdatedAt was dropped")
	}
}

// The CI playground settings decode as the platform sends them, a false and a
// zero included: "off" and "tear it down at once" are real answers, and a
// field that decoded them as absent would hide a setting that can cost money.
// A platform that predates them leaves both nil, and they stay out of the
// re-encoded record instead of reading as false and zero.
func TestGetOrganisationCISettingsDecodesTheCIPlaygroundSettings(t *testing.T) {
	for name, testCase := range map[string]struct {
		body        string
		wantAuto    *bool
		wantMinutes *int
	}{
		"current platform, playgrounds off": {
			body:        `{"ci_build_fallback": "none", "ci_auto_playground": false, "ci_playground_idle_minutes": 0}`,
			wantAuto:    new(bool),
			wantMinutes: new(int),
		},
		"older platform": {
			body: `{"ci_build_fallback": "none"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				writer.WriteHeader(http.StatusOK)
				_, _ = writer.Write([]byte(testCase.body))
			})
			settings, getError := testClient.GetOrganisationCISettings(context.Background())
			if getError != nil {
				t.Fatalf("GetOrganisationCISettings error = %v", getError)
			}
			if !reflect.DeepEqual(settings.AutoPlayground, testCase.wantAuto) {
				t.Errorf("AutoPlayground = %v, want %v", settings.AutoPlayground, testCase.wantAuto)
			}
			if !reflect.DeepEqual(settings.PlaygroundIdleMinutes, testCase.wantMinutes) {
				t.Errorf("PlaygroundIdleMinutes = %v, want %v", settings.PlaygroundIdleMinutes, testCase.wantMinutes)
			}

			encoded, encodeError := json.Marshal(settings)
			if encodeError != nil {
				t.Fatalf("encode: %v", encodeError)
			}
			var reencoded map[string]any
			if decodeError := json.Unmarshal(encoded, &reencoded); decodeError != nil {
				t.Fatalf("decode: %v", decodeError)
			}
			for _, key := range []string{"ci_auto_playground", "ci_playground_idle_minutes"} {
				_, isPresent := reencoded[key]
				if wantPresent := testCase.wantAuto != nil; isPresent != wantPresent {
					t.Errorf("%s present = %v, want %v: %s", key, isPresent, wantPresent, encoded)
				}
			}
		})
	}
}

// The pull request ageing and the run budget start decode as the platform
// sends them, a zero and a false included: "ageing off" and "count from
// creation" are real answers. A platform that predates them leaves both nil,
// and they stay out of the re-encoded record instead of reading as off.
func TestGetOrganisationCISettingsDecodesTheAgeingAndTheRunBudgetStart(t *testing.T) {
	zeroMinutes, twoHours := 0, 120
	isFalse, isTrue := false, true
	for name, testCase := range map[string]struct {
		body        string
		wantMinutes *int
		wantBudget  *bool
	}{
		"current platform, both off": {
			body:        `{"ci_build_fallback": "none", "ci_pull_request_ageing_minutes": 0, "ci_run_budget_from_first_dispatch": false}`,
			wantMinutes: &zeroMinutes,
			wantBudget:  &isFalse,
		},
		"current platform, both on": {
			body:        `{"ci_build_fallback": "none", "ci_pull_request_ageing_minutes": 120, "ci_run_budget_from_first_dispatch": true}`,
			wantMinutes: &twoHours,
			wantBudget:  &isTrue,
		},
		"older platform": {
			body: `{"ci_build_fallback": "none"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				writer.WriteHeader(http.StatusOK)
				_, _ = writer.Write([]byte(testCase.body))
			})
			settings, getError := testClient.GetOrganisationCISettings(context.Background())
			if getError != nil {
				t.Fatalf("GetOrganisationCISettings error = %v", getError)
			}
			if !reflect.DeepEqual(settings.PullRequestAgeingMinutes, testCase.wantMinutes) {
				t.Errorf("PullRequestAgeingMinutes = %v, want %v", settings.PullRequestAgeingMinutes, testCase.wantMinutes)
			}
			if !reflect.DeepEqual(settings.RunBudgetFromFirstDispatch, testCase.wantBudget) {
				t.Errorf("RunBudgetFromFirstDispatch = %v, want %v",
					settings.RunBudgetFromFirstDispatch, testCase.wantBudget)
			}

			encoded, encodeError := json.Marshal(settings)
			if encodeError != nil {
				t.Fatalf("encode: %v", encodeError)
			}
			var reencoded map[string]any
			if decodeError := json.Unmarshal(encoded, &reencoded); decodeError != nil {
				t.Fatalf("decode: %v", decodeError)
			}
			for _, key := range []string{"ci_pull_request_ageing_minutes", "ci_run_budget_from_first_dispatch"} {
				_, isPresent := reencoded[key]
				if wantPresent := testCase.wantMinutes != nil; isPresent != wantPresent {
					t.Errorf("%s present = %v, want %v: %s", key, isPresent, wantPresent, encoded)
				}
			}
		})
	}
}

// A member changing the settings is refused by the admin gate. That is an RBAC
// refusal - the caller's identity is fine, their role is not - so it must be
// the exit-7 PermissionDeniedError, not the exit-6 "re-login" a bare 403
// earns, and the platform's own sentence must survive the trip.
func TestUpdateOrganisationCISettingsAdminGateIsAPermissionDenial(t *testing.T) {
	const gateSentence = "Changing the organisation's CI settings requires the admin role."
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		jsonResponse(t, writer, http.StatusForbidden, map[string]string{"detail": gateSentence})
	})

	_, updateError := testClient.UpdateOrganisationCISettings(context.Background(),
		map[string]any{"ci_build_fallback": "none"})
	var denied *PermissionDeniedError
	if !errors.As(updateError, &denied) {
		t.Fatalf("error = %T %v, want *PermissionDeniedError", updateError, updateError)
	}
	if !strings.Contains(updateError.Error(), gateSentence) {
		t.Errorf("the gate's own sentence must be relayed, got %q", updateError.Error())
	}
}

// The platform's RBAC shape for a 403 keeps its existing handling: the
// permission it names is what the caller reads.
func TestUpdateOrganisationCISettingsKeepsTheRBACPermissionName(t *testing.T) {
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		jsonResponse(t, writer, http.StatusForbidden, map[string]string{
			"detail": "permission_denied", "permission": "organisation.settings.write"})
	})

	_, updateError := testClient.UpdateOrganisationCISettings(context.Background(),
		map[string]any{"ci_build_fallback": "none"})
	var denied *PermissionDeniedError
	if !errors.As(updateError, &denied) {
		t.Fatalf("error = %T %v, want *PermissionDeniedError", updateError, updateError)
	}
	if denied.Permission != "organisation.settings.write" {
		t.Errorf("Permission = %q", denied.Permission)
	}
}

// The endpoint writes two refusal shapes - a single sentence for the frozen
// refusals and a per-member list for validation - and the whole point of
// relaying them is that they name the setting and its bounds. Both shapes
// must reach the caller as words, not as a status code.
func TestOrganisationCISettingsRelaysBothRefusalShapes(t *testing.T) {
	shapes := []struct {
		name   string
		status int
		body   any
		want   string
	}{
		{
			name:   "single sentence",
			status: http.StatusUnprocessableEntity,
			body:   map[string]string{"detail": "Run retention must be between 7 and 365 days."},
			want:   "between 7 and 365 days",
		},
		{
			name:   "per-member list",
			status: http.StatusUnprocessableEntity,
			body: map[string]any{"detail": []map[string]string{
				{"msg": "Each allowed egress CIDR must sit inside private address space"},
				{"msg": "Run retention must be between 7 and 365 days."},
			}},
			want: "private address space; Run retention",
		},
	}
	for _, shape := range shapes {
		t.Run(shape.name, func(t *testing.T) {
			testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
				jsonResponse(t, writer, shape.status, shape.body)
			})
			_, updateError := testClient.UpdateOrganisationCISettings(context.Background(),
				map[string]any{"ci_run_retention_days": 1})
			if updateError == nil {
				t.Fatal("a refused write must return an error")
			}
			var unexpected *UnexpectedResponseError
			if !errors.As(updateError, &unexpected) || unexpected.StatusCode != shape.status {
				t.Fatalf("error = %T %v, want *UnexpectedResponseError with status %d",
					updateError, updateError, shape.status)
			}
			if !strings.Contains(updateError.Error(), shape.want) {
				t.Errorf("refusal vocabulary must be relayed, got %q", updateError.Error())
			}
		})
	}
}

// The capacity record as the platform serves it, every field included, read
// from its own path: a struct that dropped a field would still decode, so the
// whole record is asserted.
func TestGetOrganisationCICapacityDecodesEveryField(t *testing.T) {
	const platformShape = `{
		"cluster_id": "0b7c4d27-5f6a-4b8c-9d0e-1f2a3b4c5d6e",
		"cluster_name": "build-01",
		"ci_worker_count": 32,
		"is_live_resize_supported": true,
		"steps_in_flight_on_cluster": 27,
		"organisation_runs_queued": 3,
		"organisation_runs_in_flight": 9,
		"organisation_steps_pending": 12,
		"organisation_steps_waiting_on_slots": 4,
		"max_parallel_runs": 16,
		"max_parallel_steps": 6
	}`
	var seenMethod, seenPath string
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		seenMethod, seenPath = request.Method, request.URL.Path
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte(platformShape))
	})

	capacity, getError := testClient.GetOrganisationCICapacity(context.Background())
	if getError != nil {
		t.Fatalf("GetOrganisationCICapacity error = %v", getError)
	}
	if seenMethod != http.MethodGet || seenPath != "/api/v1/org/ci-settings/capacity" {
		t.Errorf("request = %s %s", seenMethod, seenPath)
	}
	clusterID := "0b7c4d27-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	clusterName := "build-01"
	expected := OrganisationCICapacity{
		ClusterID:                       &clusterID,
		ClusterName:                     &clusterName,
		CIWorkerCount:                   32,
		IsLiveResizeSupported:           true,
		StepsInFlightOnCluster:          27,
		OrganisationRunsQueued:          3,
		OrganisationRunsInFlight:        9,
		OrganisationStepsPending:        12,
		OrganisationStepsWaitingOnSlots: 4,
		MaxParallelRuns:                 16,
		MaxParallelSteps:                6,
	}
	if capacity.ClusterID == nil || *capacity.ClusterID != clusterID ||
		capacity.ClusterName == nil || *capacity.ClusterName != clusterName {
		t.Errorf("cluster = %v %v", capacity.ClusterID, capacity.ClusterName)
	}
	capacity.ClusterID, capacity.ClusterName = expected.ClusterID, expected.ClusterName
	if !reflect.DeepEqual(*capacity, expected) {
		t.Errorf("capacity = %+v, want %+v", *capacity, expected)
	}
}

// A platform that predates the capacity read answers the router's 404. That is
// "nothing to show", which the caller must be able to tell apart from a read
// that failed.
func TestGetOrganisationCICapacityOnAnOlderPlatformIsUnavailableNotAFailure(t *testing.T) {
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		http.NotFound(writer, request)
	})
	if _, getError := testClient.GetOrganisationCICapacity(context.Background()); !errors.Is(getError,
		ErrCICapacityUnavailable) {
		t.Fatalf("error = %v, want ErrCICapacityUnavailable", getError)
	}

	failing := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		jsonResponse(t, writer, http.StatusInternalServerError, map[string]string{"detail": "Internal Server Error"})
	})
	_, failure := failing.GetOrganisationCICapacity(context.Background())
	if failure == nil || errors.Is(failure, ErrCICapacityUnavailable) {
		t.Fatalf("a failed read is a failure, not an older platform: %v", failure)
	}
}

func TestGetOrganisationCIGPUsReportsAMemberWithoutGPUStateAsUnknown(t *testing.T) {
	const body = `{"members": [
		{"cluster_id": "a", "cluster_name": "ci-gpu", "resources": {"gpu_state": "known", "gpu_nodes": 1,
			"gpu_allocatable": 2, "gpu_capacity": 2, "gpu_pending_nodes": 0}},
		{"cluster_id": "b", "cluster_name": "ci-old", "resources": {}}
	]}`
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(body))
	})
	members, getError := testClient.GetOrganisationCIGPUs(context.Background())
	if getError != nil {
		t.Fatalf("one member without GPU figures must not discard the read: %v", getError)
	}
	if len(members) != 2 || members[0].State != "known" || *members[0].Allocatable != 2 ||
		members[1].State != "unknown" || members[1].Allocatable != nil {
		t.Errorf("members = %+v, want the known answer kept and the other member unknown", members)
	}

	unobserved := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"members": [{"cluster_id": "b", "cluster_name": "ci-old", "resources": {}}]}`))
	})
	all, allError := unobserved.GetOrganisationCIGPUs(context.Background())
	if allError != nil || len(all) != 1 || all[0].State != "unknown" {
		t.Errorf("members = %+v, error = %v, want every unobserved member reported as unknown, not as an older platform",
			all, allError)
	}
	notFound := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		http.NotFound(writer, request)
	})
	if _, olderError := notFound.GetOrganisationCIGPUs(context.Background()); !errors.Is(olderError,
		ErrCIGPUsUnavailable) {
		t.Errorf("error = %v, want ErrCIGPUsUnavailable for a platform without the read", olderError)
	}
}

// The step placement decodes as the platform sends it, off included. A
// platform that predates it leaves it empty, and it stays out of the
// re-encoded record instead of reading as an empty value.
func TestGetOrganisationCISettingsDecodesTheStepPlacement(t *testing.T) {
	for name, testCase := range map[string]struct {
		body string
		want string
	}{
		"current platform, off":    {body: `{"ci_build_fallback": "none", "ci_step_placement": "off"}`, want: CIStepPlacementOff},
		"current platform, shadow": {body: `{"ci_build_fallback": "none", "ci_step_placement": "shadow"}`, want: CIStepPlacementShadow},
		"current platform, on":     {body: `{"ci_build_fallback": "none", "ci_step_placement": "on"}`, want: CIStepPlacementOn},
		"older platform":           {body: `{"ci_build_fallback": "none"}`},
	} {
		t.Run(name, func(t *testing.T) {
			testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				writer.WriteHeader(http.StatusOK)
				_, _ = writer.Write([]byte(testCase.body))
			})
			settings, getError := testClient.GetOrganisationCISettings(context.Background())
			if getError != nil {
				t.Fatalf("GetOrganisationCISettings error = %v", getError)
			}
			if settings.StepPlacement != testCase.want {
				t.Errorf("StepPlacement = %q, want %q", settings.StepPlacement, testCase.want)
			}

			encoded, encodeError := json.Marshal(settings)
			if encodeError != nil {
				t.Fatalf("encode: %v", encodeError)
			}
			var reencoded map[string]any
			if decodeError := json.Unmarshal(encoded, &reencoded); decodeError != nil {
				t.Fatalf("decode: %v", decodeError)
			}
			if _, isPresent := reencoded["ci_step_placement"]; isPresent != (testCase.want != "") {
				t.Errorf("ci_step_placement present = %v, want %v: %s", isPresent, testCase.want != "", encoded)
			}
		})
	}
}

// The members step placement cannot use keep three states through a decode and
// a re-encode: reported (each member with its reason), reported empty, and not
// reported by an older platform, which must not come out as an empty list.
func TestGetOrganisationCISettingsDecodesTheStepPlacementIneligibleMembers(t *testing.T) {
	for name, testCase := range map[string]struct {
		body        string
		wantMembers *[]CIStepPlacementIneligibleMember
	}{
		"members reported": {
			body: `{"ci_step_placement": "on", "ci_step_placement_ineligible_members": ` +
				`[{"cluster_id": "c1", "cluster_name": "ci-hetzner-fsn1", "reason": "step_workspaces_off"}]}`,
			wantMembers: &[]CIStepPlacementIneligibleMember{{ClusterID: "c1", ClusterName: "ci-hetzner-fsn1",
				Reason: CIStepPlacementIneligibleStepWorkspacesOff}},
		},
		"none reported": {
			body:        `{"ci_step_placement": "on", "ci_step_placement_ineligible_members": []}`,
			wantMembers: &[]CIStepPlacementIneligibleMember{},
		},
		"older platform": {body: `{"ci_step_placement": "on"}`},
	} {
		t.Run(name, func(t *testing.T) {
			testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				writer.WriteHeader(http.StatusOK)
				_, _ = writer.Write([]byte(testCase.body))
			})
			settings, getError := testClient.GetOrganisationCISettings(context.Background())
			if getError != nil {
				t.Fatalf("GetOrganisationCISettings error = %v", getError)
			}
			if !reflect.DeepEqual(settings.StepPlacementIneligibleMembers, testCase.wantMembers) {
				t.Fatalf("members = %#v, want %#v", settings.StepPlacementIneligibleMembers, testCase.wantMembers)
			}
			encoded, encodeError := json.Marshal(settings)
			if encodeError != nil {
				t.Fatalf("encode: %v", encodeError)
			}
			var reencoded map[string]any
			if decodeError := json.Unmarshal(encoded, &reencoded); decodeError != nil {
				t.Fatalf("decode: %v", decodeError)
			}
			if _, isPresent := reencoded["ci_step_placement_ineligible_members"]; isPresent !=
				(testCase.wantMembers != nil) {
				t.Errorf("members present = %v, want %v: %s", isPresent, testCase.wantMembers != nil, encoded)
			}
		})
	}
}
