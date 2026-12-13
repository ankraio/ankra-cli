package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// The CI pool lane parity table: each call's method, path and body, pinned on
// the request itself, because a typo here fails only against a real platform.
func TestOrganisationCIPoolLaneParity(t *testing.T) {
	weight, priority := 150, 10
	isOpportunistic, isOrdinary := true, false
	lanes := []struct {
		name       string
		wantMethod string
		wantPath   string
		wantBody   string
		status     int
		call       func(testClient *Client) error
	}{
		{
			name: "list reads the pool", wantMethod: http.MethodGet, wantPath: "/api/v1/org/ci-settings/pool",
			status: http.StatusOK,
			call: func(testClient *Client) error {
				_, getError := testClient.GetOrganisationCIPool(context.Background())
				return getError
			},
		},
		{
			name: "add with a weight sends it, and a 201 is success", wantMethod: http.MethodPut,
			wantPath: "/api/v1/org/ci-settings/pool/cluster-1", wantBody: `{"weight":150}`, status: http.StatusCreated,
			call: func(testClient *Client) error {
				_, setError := testClient.SetOrganisationCIPoolMember(context.Background(), "cluster-1", &weight, nil, nil)
				return setError
			},
		},
		{
			name: "add with a priority sends it alone", wantMethod: http.MethodPut,
			wantPath: "/api/v1/org/ci-settings/pool/cluster-1", wantBody: `{"priority":10}`, status: http.StatusOK,
			call: func(testClient *Client) error {
				_, setError := testClient.SetOrganisationCIPoolMember(context.Background(), "cluster-1", nil, &priority, nil)
				return setError
			},
		},
		{
			name: "add with both sends both", wantMethod: http.MethodPut,
			wantPath: "/api/v1/org/ci-settings/pool/cluster-1", wantBody: `{"priority":10,"weight":150}`,
			status: http.StatusOK,
			call: func(testClient *Client) error {
				_, setError := testClient.SetOrganisationCIPoolMember(context.Background(), "cluster-1", &weight,
					&priority, nil)
				return setError
			},
		},
		{
			name: "add marking the member opportunistic sends the flag alone", wantMethod: http.MethodPut,
			wantPath: "/api/v1/org/ci-settings/pool/cluster-1", wantBody: `{"opportunistic":true}`,
			status: http.StatusOK,
			call: func(testClient *Client) error {
				_, setError := testClient.SetOrganisationCIPoolMember(context.Background(), "cluster-1", nil, nil,
					&isOpportunistic)
				return setError
			},
		},
		{
			name: "add clearing the mark sends an explicit false", wantMethod: http.MethodPut,
			wantPath: "/api/v1/org/ci-settings/pool/cluster-1", wantBody: `{"opportunistic":false}`,
			status: http.StatusOK,
			call: func(testClient *Client) error {
				_, setError := testClient.SetOrganisationCIPoolMember(context.Background(), "cluster-1", nil, nil,
					&isOrdinary)
				return setError
			},
		},
		{
			name: "add with all three sends all three", wantMethod: http.MethodPut,
			wantPath: "/api/v1/org/ci-settings/pool/cluster-1",
			wantBody: `{"opportunistic":true,"priority":10,"weight":150}`, status: http.StatusOK,
			call: func(testClient *Client) error {
				_, setError := testClient.SetOrganisationCIPoolMember(context.Background(), "cluster-1", &weight,
					&priority, &isOpportunistic)
				return setError
			},
		},
		{
			name: "add without a weight sends no body", wantMethod: http.MethodPut,
			wantPath: "/api/v1/org/ci-settings/pool/cluster-1", status: http.StatusOK,
			call: func(testClient *Client) error {
				_, setError := testClient.SetOrganisationCIPoolMember(context.Background(), "cluster-1", nil, nil, nil)
				return setError
			},
		},
		{
			name: "remove deletes the member", wantMethod: http.MethodDelete,
			wantPath: "/api/v1/org/ci-settings/pool/cluster-1", status: http.StatusOK,
			call: func(testClient *Client) error {
				_, removeError := testClient.RemoveOrganisationCIPoolMember(context.Background(), "cluster-1")
				return removeError
			},
		},
	}
	for _, lane := range lanes {
		t.Run(lane.name, func(t *testing.T) {
			var seenMethod, seenPath, seenBody string
			testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
				seenMethod, seenPath = request.Method, request.URL.Path
				body, _ := io.ReadAll(request.Body)
				seenBody = string(body)
				jsonResponse(t, writer, lane.status, OrganisationCIPool{IsPooled: true,
					Members: []OrganisationCIPoolMember{{ClusterID: "cluster-1", Weight: 150, Priority: &priority,
						Opportunistic: &isOpportunistic}}})
			})
			if callError := lane.call(testClient); callError != nil {
				t.Fatalf("call error = %v", callError)
			}
			if seenMethod != lane.wantMethod || seenPath != lane.wantPath {
				t.Errorf("request = %s %s, want %s %s", seenMethod, seenPath, lane.wantMethod, lane.wantPath)
			}
			if seenBody != lane.wantBody {
				t.Errorf("body = %q, want %q", seenBody, lane.wantBody)
			}
		})
	}
}

// A platform that predates priorities stores the rest of a write and ignores
// the priority, answering a pool without one: that is reported, not read as a
// member at priority 0. A write that names no priority is unaffected.
func TestSetOrganisationCIPoolMemberReportsAPlatformWithoutPriorities(t *testing.T) {
	older := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write([]byte(`{"is_pooled":true,"members":[{"cluster_id":"cluster-1",` +
			`"cluster_name":"ci-office","weight":100,"is_primary":false,"is_listed":true,"created_at":null}]}`))
	})
	priority := 10
	if _, setError := older.SetOrganisationCIPoolMember(context.Background(), "cluster-1", nil,
		&priority, nil); !errors.Is(setError, ErrCIPoolPriorityUnsupported) {
		t.Errorf("a priority the platform did not store is reported, got %v", setError)
	}
	pool, setError := older.SetOrganisationCIPoolMember(context.Background(), "cluster-1", nil, nil, nil)
	if setError != nil || pool.Members[0].Priority != nil {
		t.Errorf("a write without a priority succeeds and reads none, got %+v, %v", pool, setError)
	}
}

// A platform that predates opportunistic members stores the rest of a write
// and ignores the flag, answering a pool without it: that is reported, not
// read as a member that was marked. A write that names no flag is unaffected,
// and the pool it reads carries none rather than a false.
func TestSetOrganisationCIPoolMemberReportsAPlatformWithoutOpportunisticMembers(t *testing.T) {
	older := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write([]byte(`{"is_pooled":true,"members":[{"cluster_id":"cluster-1",` +
			`"cluster_name":"ci-laptop","weight":100,"priority":0,"is_primary":false,"is_listed":true,` +
			`"created_at":null}]}`))
	})
	for _, isOpportunistic := range []bool{true, false} {
		if _, setError := older.SetOrganisationCIPoolMember(context.Background(), "cluster-1", nil, nil,
			&isOpportunistic); !errors.Is(setError, ErrCIPoolOpportunisticUnsupported) {
			t.Errorf("a flag (%t) the platform did not store is reported, got %v", isOpportunistic, setError)
		}
	}
	weight := 150
	pool, setError := older.SetOrganisationCIPoolMember(context.Background(), "cluster-1", &weight, nil, nil)
	if setError != nil || pool.Members[0].Opportunistic != nil {
		t.Fatalf("a write without the flag succeeds and reads none, got %+v, %v", pool, setError)
	}
	encoded, _ := json.Marshal(pool)
	if strings.Contains(string(encoded), "opportunistic") {
		t.Errorf("an older platform's pool must not grow an opportunistic key: %s", encoded)
	}
}

// A platform that stores the flag answers it on every member, false included,
// and the pool carries it as sent.
func TestGetOrganisationCIPoolDecodesTheOpportunisticFlag(t *testing.T) {
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write([]byte(`{"is_pooled":true,"members":[` +
			`{"cluster_id":"c-1","cluster_name":"ci-hel1","weight":100,"priority":0,"weight_auto":true,` +
			`"opportunistic":false,"is_primary":true,"is_listed":false,"created_at":null},` +
			`{"cluster_id":"c-2","cluster_name":"ci-laptop","weight":100,"priority":0,"weight_auto":true,` +
			`"opportunistic":true,"is_primary":false,"is_listed":true,"created_at":"2026-12-13T09:00:00Z"}]}`))
	})
	pool, getError := testClient.GetOrganisationCIPool(context.Background())
	if getError != nil {
		t.Fatalf("get error = %v", getError)
	}
	primary, laptop := pool.Members[0], pool.Members[1]
	if primary.Opportunistic == nil || *primary.Opportunistic || laptop.Opportunistic == nil ||
		!*laptop.Opportunistic {
		t.Errorf("opportunistic = %v and %v, want false and true", primary.Opportunistic, laptop.Opportunistic)
	}
	encoded, _ := json.Marshal(pool)
	if !strings.Contains(string(encoded), `"opportunistic":false`) ||
		!strings.Contains(string(encoded), `"opportunistic":true`) {
		t.Errorf("the pool carries each member's flag, false included: %s", encoded)
	}
}

// A platform without the pool routes answers a bare 404, which is "not
// supported here", while the routes' own not-found carries a sentence that
// must reach the user verbatim.
func TestOrganisationCIPoolNotFoundShapes(t *testing.T) {
	bare := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusNotFound)
		_, _ = writer.Write([]byte("404 page not found"))
	})
	if _, getError := bare.GetOrganisationCIPool(context.Background()); !errors.Is(getError, ErrCIPoolUnavailable) {
		t.Errorf("a bare 404 is an older platform, got %v", getError)
	}
	detailed := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		jsonResponse(t, writer, http.StatusNotFound,
			map[string]string{"detail": "This cluster is not listed in the organisation's CI pool."})
	})
	_, removeError := detailed.RemoveOrganisationCIPoolMember(context.Background(), "cluster-1")
	var unexpected *UnexpectedResponseError
	if !errors.As(removeError, &unexpected) || unexpected.StatusCode != http.StatusNotFound ||
		unexpected.Error() != "This cluster is not listed in the organisation's CI pool." {
		t.Errorf("the route's own not-found is relayed verbatim, got %v", removeError)
	}
}

// Clearing a repository's CI cluster is a present key with a null value.
func TestSetPipelineRepositoryClusterSendsTheClusterOrAnExplicitNull(t *testing.T) {
	for _, testCase := range []struct {
		clusterID string
		wantBody  map[string]any
	}{
		{clusterID: "cluster-1", wantBody: map[string]any{"cluster_id": "cluster-1"}},
		{clusterID: "", wantBody: map[string]any{"cluster_id": nil}},
	} {
		var seenMethod, seenPath string
		var seenBody map[string]any
		testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
			seenMethod, seenPath = request.Method, request.URL.Path
			_ = json.NewDecoder(request.Body).Decode(&seenBody)
			jsonResponse(t, writer, http.StatusOK, PipelineRepository{ID: "repo-1"})
		})
		if _, setError := testClient.SetPipelineRepositoryCluster(context.Background(), "repo-1",
			testCase.clusterID); setError != nil {
			t.Fatalf("set error = %v", setError)
		}
		if seenMethod != http.MethodPatch || seenPath != "/api/v1/org/pipelines/repositories/repo-1" {
			t.Errorf("request = %s %s", seenMethod, seenPath)
		}
		got, isPresent := seenBody["cluster_id"]
		if !isPresent || got != testCase.wantBody["cluster_id"] {
			t.Errorf("body = %v, want %v", seenBody, testCase.wantBody)
		}
	}
}

// The capacity read carries the pool's members from a platform that has
// pools, and leaves them out entirely from one that predates them.
func TestGetOrganisationCICapacityDecodesThePoolMembers(t *testing.T) {
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write([]byte(`{"cluster_id":null,"cluster_name":null,"ci_worker_count":0,` +
			`"is_pooled":true,"pool_members":[{"cluster_id":"c-1","cluster_name":"ci-b","weight":200,` +
			`"is_primary":false,"is_listed":true,"ci_worker_count":8,"steps_in_flight":3,` +
			`"can_run_steps":true,"is_full":false}]}`))
	})
	capacity, getError := testClient.GetOrganisationCICapacity(context.Background())
	if getError != nil {
		t.Fatalf("get error = %v", getError)
	}
	if !capacity.IsPooled || len(capacity.PoolMembers) != 1 || capacity.PoolMembers[0].Weight != 200 ||
		capacity.PoolMembers[0].StepsInFlight != 3 || !capacity.PoolMembers[0].CanRunSteps ||
		capacity.PoolMembers[0].Priority != nil {
		t.Errorf("capacity = %+v", capacity)
	}
	encoded, _ := json.Marshal(OrganisationCICapacity{})
	if strings.Contains(string(encoded), "pool_members") || strings.Contains(string(encoded), "is_pooled") {
		t.Errorf("an older platform's capacity must not grow pool keys: %s", encoded)
	}
}

func TestGetOrganisationCICapacityDecodesTheScaleUpBlockers(t *testing.T) {
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write([]byte(`{"cluster_id":"c-1","cluster_name":"ankra-ci","ci_worker_count":4,` +
			`"is_pooled":false,"pool_members":[{"cluster_id":"c-1","cluster_name":"ankra-ci","weight":100,` +
			`"is_primary":true,"is_listed":false,"ci_worker_count":4,"steps_in_flight":4,"can_run_steps":true,` +
			`"is_full":true,"waiting_steps":6,"scale_up_blockers":[{"code":"provider_quota_exceeded",` +
			`"category":"waiting","title":"The cloud provider refused a new node: a quota is reached",` +
			`"next_step":"Raise it.","detail":"Hetzner API 403","source":"platform",` +
			`"observed_at":"2026-10-08T10:29:00Z","waiting_steps":6}],"scale_up_blockers_state":"blocked",` +
			`"scale_up_blockers_unavailable":null}]}`))
	})
	capacity, getError := testClient.GetOrganisationCICapacity(context.Background())
	if getError != nil {
		t.Fatalf("get error = %v", getError)
	}
	member := capacity.PoolMembers[0]
	if member.WaitingSteps == nil || *member.WaitingSteps != 6 || member.ScaleUpBlockersState != "blocked" ||
		len(member.ScaleUpBlockers) != 1 || member.ScaleUpBlockers[0].Code != "provider_quota_exceeded" ||
		member.ScaleUpBlockers[0].Detail == nil || member.ScaleUpBlockers[0].WaitingSteps != 6 {
		t.Errorf("member = %+v", member)
	}
	encoded, _ := json.Marshal(OrganisationCICapacityMember{ClusterID: "c-1"})
	if strings.Contains(string(encoded), "scale_up_blockers") || strings.Contains(string(encoded), "waiting_steps") {
		t.Errorf("an older platform's member must not grow blocker keys: %s", encoded)
	}
}

// Changing the Workspaces-only mode names only workspaces_only, so the CI
// cluster override is left alone.
func TestSetPipelineRepositoryWorkspacesOnlySendsOnlyTheMode(t *testing.T) {
	for _, isWorkspacesOnly := range []bool{true, false} {
		var seenMethod, seenPath string
		var seenBody map[string]any
		testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
			seenMethod, seenPath = request.Method, request.URL.Path
			_ = json.NewDecoder(request.Body).Decode(&seenBody)
			_, _ = writer.Write([]byte(`{"id":"repo-1","workspaces_only":` + map[bool]string{true: "true", false: "false"}[isWorkspacesOnly] + `}`))
		})
		repository, setError := testClient.SetPipelineRepositoryWorkspacesOnly(context.Background(), "repo-1", isWorkspacesOnly)
		if setError != nil {
			t.Fatalf("set error = %v", setError)
		}
		if seenMethod != http.MethodPatch || seenPath != "/api/v1/org/pipelines/repositories/repo-1" {
			t.Errorf("request = %s %s", seenMethod, seenPath)
		}
		if len(seenBody) != 1 || seenBody["workspaces_only"] != isWorkspacesOnly {
			t.Errorf("body = %v, want only workspaces_only=%v", seenBody, isWorkspacesOnly)
		}
		if repository.WorkspacesOnly == nil || *repository.WorkspacesOnly != isWorkspacesOnly {
			t.Errorf("decoded workspaces_only = %v", repository.WorkspacesOnly)
		}
	}
}

// Changing the automatic infrastructure re-run names only
// automatic_infrastructure_rerun, so the CI cluster override and the mode are
// left alone.
func TestSetPipelineRepositoryAutomaticInfrastructureRerunSendsOnlyTheSetting(t *testing.T) {
	for _, isOn := range []bool{true, false} {
		var seenMethod, seenPath string
		var seenBody map[string]any
		testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
			seenMethod, seenPath = request.Method, request.URL.Path
			_ = json.NewDecoder(request.Body).Decode(&seenBody)
			_, _ = writer.Write([]byte(`{"id":"repo-1","automatic_infrastructure_rerun":` +
				map[bool]string{true: "true", false: "false"}[isOn] + `}`))
		})
		repository, setError := testClient.SetPipelineRepositoryAutomaticInfrastructureRerun(context.Background(),
			"repo-1", isOn)
		if setError != nil {
			t.Fatalf("set error = %v", setError)
		}
		if seenMethod != http.MethodPatch || seenPath != "/api/v1/org/pipelines/repositories/repo-1" {
			t.Errorf("request = %s %s", seenMethod, seenPath)
		}
		if len(seenBody) != 1 || seenBody["automatic_infrastructure_rerun"] != isOn {
			t.Errorf("body = %v, want only automatic_infrastructure_rerun=%v", seenBody, isOn)
		}
		if repository.AutomaticInfrastructureRerun == nil || *repository.AutomaticInfrastructureRerun != isOn {
			t.Errorf("decoded automatic_infrastructure_rerun = %v", repository.AutomaticInfrastructureRerun)
		}
	}
}

// A platform that predates the setting answers without the member, which
// decodes as nil (unknown), not as off.
func TestPipelineRepositoryWithoutAutomaticRerunDecodesAsUnknown(t *testing.T) {
	var repository PipelineRepository
	if decodeError := json.Unmarshal([]byte(`{"id":"repo-1"}`), &repository); decodeError != nil {
		t.Fatalf("decode error = %v", decodeError)
	}
	if repository.AutomaticInfrastructureRerun != nil {
		t.Errorf("automatic_infrastructure_rerun = %v, want nil", *repository.AutomaticInfrastructureRerun)
	}
	encoded, _ := json.Marshal(repository)
	if strings.Contains(string(encoded), "automatic_infrastructure_rerun") {
		t.Errorf("an older platform's repository must not grow the member: %s", encoded)
	}
}

// The capacity read carries each member's opportunistic flag and the state
// the pool reads for it. A null state stays nil, and so does a state or a
// flag the platform never sent: neither becomes "in placement" or false, and
// neither is written back into structured output.
func TestGetOrganisationCICapacityDecodesTheMemberState(t *testing.T) {
	member := `{"cluster_id":"%s","cluster_name":"%s","weight":100,"priority":0,"is_primary":false,` +
		`"is_listed":true,"ci_worker_count":8,"steps_in_flight":0,"can_run_steps":true,"is_full":false%s}`
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write([]byte(`{"cluster_id":null,"cluster_name":null,"ci_worker_count":0,` +
			`"is_pooled":true,"pool_members":[` +
			fmt.Sprintf(member, "c-1", "ci-laptop", `,"opportunistic":true,"member_state":{"state":"away",`+
				`"reason":"agent_silent","since":"2026-12-13T10:02:00Z","share_percent":0,"rescued_steps":3,`+
				`"next":"It takes work again once its agent checks in.","is_enforced":true}`) + "," +
			fmt.Sprintf(member, "c-2", "ci-hel1", `,"opportunistic":false,"member_state":null`) + "," +
			fmt.Sprintf(member, "c-3", "ci-older", "") + `]}`))
	})
	capacity, getError := testClient.GetOrganisationCICapacity(context.Background())
	if getError != nil {
		t.Fatalf("get error = %v", getError)
	}
	away, unread, older := capacity.PoolMembers[0], capacity.PoolMembers[1], capacity.PoolMembers[2]
	if away.Opportunistic == nil || !*away.Opportunistic || away.MemberState == nil {
		t.Fatalf("away member = %+v", away)
	}
	wantState := OrganisationCICapacityMemberState{State: CIMemberStateAway, Reason: away.MemberState.Reason,
		Since: away.MemberState.Since, SharePercent: 0, RescuedSteps: 3, Next: away.MemberState.Next,
		IsEnforced: true}
	if *away.MemberState != wantState || away.MemberState.Reason == nil ||
		*away.MemberState.Reason != CIMemberAwayReasonAgentSilent || away.MemberState.Since == nil ||
		*away.MemberState.Since != "2026-12-13T10:02:00Z" || away.MemberState.Next == nil ||
		*away.MemberState.Next != "It takes work again once its agent checks in." {
		t.Errorf("member state = %+v", *away.MemberState)
	}
	if unread.Opportunistic == nil || *unread.Opportunistic || unread.MemberState != nil {
		t.Errorf("a null state stays nil beside an explicit false flag, got %+v", unread)
	}
	if older.Opportunistic != nil || older.MemberState != nil {
		t.Errorf("a member sent without either carries neither, got %+v", older)
	}
	encoded, _ := json.Marshal(older)
	if strings.Contains(string(encoded), "opportunistic") || strings.Contains(string(encoded), "member_state") {
		t.Errorf("an older platform's member must not grow the keys: %s", encoded)
	}
	encodedAway, _ := json.Marshal(away)
	for _, fragment := range []string{`"opportunistic":true`, `"state":"away"`, `"reason":"agent_silent"`,
		`"since":"2026-12-13T10:02:00Z"`, `"share_percent":0`, `"rescued_steps":3`, `"is_enforced":true`} {
		if !strings.Contains(string(encodedAway), fragment) {
			t.Errorf("structured output passes %s through, got %s", fragment, encodedAway)
		}
	}
}
