package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
)

// Lane parity: each method hits the exact bearer route, method and status
// the platform serves, and decodes the contract's shapes.
func TestRegistryStorageLaneParity(t *testing.T) {
	type call struct {
		method string
		path   string
		body   string
	}
	var calls []call
	client := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		bodyBytes, _ := io.ReadAll(request.Body)
		calls = append(calls, call{request.Method, request.URL.Path, string(bodyBytes)})
		if request.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("missing bearer token on %s %s", request.Method, request.URL.Path)
		}
		retention := map[string]any{
			"organisation_id": "org-1", "default": map[string]any{"keep_days": 30, "keep_latest": 3},
			"platform_default": map[string]any{"keep_days": 30, "keep_latest": 3}, "source": "default",
			"updated_by": nil, "updated_at": nil,
			"rules": []any{map[string]any{"id": "r1", "repository_pattern": "ankra-ci/**", "application_id": nil,
				"keep_days": 7, "keep_latest": 2, "updated_by": "a@b.c", "updated_at": "2026-10-01T00:00:00Z"}},
			"recently_pulled_days": 0, "runs_daily_at": "14:37 UTC", "space_freed_at": "when the cleanup finishes",
		}
		switch {
		case request.Method == http.MethodGet && request.URL.Path == "/api/v1/org/registry-storage":
			jsonResponse(t, writer, http.StatusOK, map[string]any{
				"organisation_id": "org-1", "limit_bytes": 53687091200, "default_limit_bytes": 53687091200,
				"source": "default", "reason": nil, "updated_by": nil, "updated_at": nil,
				"used_bytes": nil, "usage_status": "unknown",
				"projects": []any{map[string]any{"name": "default", "project": "org-1", "limit_bytes": 53687091200,
					"used_bytes": nil, "status": "unknown"}},
			})
		case request.Method == http.MethodGet && request.URL.Path == "/api/v1/org/registry-storage/repositories":
			jsonResponse(t, writer, http.StatusOK, map[string]any{
				"status": "complete", "sizes_are_approximate": true,
				"repositories": []any{map[string]any{"name": "ankra-ci/api", "project": "default", "artifact_count": 42,
					"size_bytes": 123, "last_pushed_at": "", "truncated": true, "unreadable": false, "retention_rule_id": "r1"},
					map[string]any{"name": "web/site", "project": "default", "artifact_count": 3, "size_bytes": 0,
						"last_pushed_at": "", "truncated": false, "unreadable": true, "retention_rule_id": nil}},
			})
		case request.Method == http.MethodGet && request.URL.Path == "/api/v1/org/registry-storage/retention":
			jsonResponse(t, writer, http.StatusOK, retention)
		case request.Method == http.MethodPut && request.URL.Path == "/api/v1/org/registry-storage/retention":
			jsonResponse(t, writer, http.StatusOK, map[string]any{"retention": retention, "harbor_applied": false,
				"harbor_apply_error": "registry unreachable"})
		case request.Method == http.MethodPost && request.URL.Path == "/api/v1/org/registry-storage/retention/run":
			jsonResponse(t, writer, http.StatusAccepted, map[string]any{
				"projects":       []any{map[string]any{"project": "org-1", "started": true, "reason": nil, "run_id": "2141"}},
				"space_freed_at": "when the cleanup finishes",
			})
		case request.Method == http.MethodGet && request.URL.Path == "/api/v1/org/registry-storage/retention/run":
			jsonResponse(t, writer, http.StatusOK, map[string]any{"projects": []any{
				map[string]any{"project": "org-1", "state": "finished", "run_id": "2141", "trigger": "manual",
					"started_at": "2026-12-31T00:50:00Z", "finished_at": "2026-12-31T00:52:00Z",
					"images_removed": 0, "images_kept": 12, "repositories_failed": 0, "reason": nil},
				map[string]any{"project": "org-1-staging", "state": "unknown", "run_id": nil, "trigger": nil,
					"started_at": nil, "finished_at": nil, "images_removed": nil, "images_kept": nil,
					"repositories_failed": nil, "reason": "The latest retention run could not be read."},
			}})
		default:
			t.Errorf("unexpected %s %s", request.Method, request.URL.Path)
			writer.WriteHeader(http.StatusTeapot)
		}
	})
	ctx := context.Background()

	storage, getError := client.GetRegistryStorage(ctx)
	if getError != nil {
		t.Fatalf("get storage: %v", getError)
	}
	if storage.UsedBytes != nil || storage.UsageStatus != RegistryStorageUsageUnknown || storage.LimitBytes != 50*1073741824 ||
		len(storage.Projects) != 1 || storage.Projects[0].UsedBytes != nil {
		t.Fatalf("an unknown usage must decode as nil, never 0: %+v", storage)
	}

	repositories, listError := client.ListRegistryStorageRepositories(ctx)
	if listError != nil || len(repositories.Repositories) != 2 || !repositories.Repositories[0].Truncated ||
		repositories.Repositories[0].Unreadable || !repositories.Repositories[1].Unreadable ||
		repositories.Repositories[0].RetentionRuleID == nil || *repositories.Repositories[0].RetentionRuleID != "r1" ||
		!repositories.SizesAreApproximate {
		t.Fatalf("repositories: %+v %v", repositories, listError)
	}

	retention, retentionError := client.GetRegistryRetention(ctx)
	if retentionError != nil || retention.Default.KeepDays != 30 || len(retention.Rules) != 1 ||
		retention.Rules[0].RepositoryPattern != "ankra-ci/**" || retention.RunsDailyAt != "14:37 UTC" {
		t.Fatalf("retention: %+v %v", retention, retentionError)
	}

	result, updateError := client.UpdateRegistryRetention(ctx, RegistryRetentionUpdate{DefaultSet: true})
	if updateError != nil || result.HarborApplied || result.HarborApplyError == nil || result.Retention.Default.KeepLatest != 3 {
		t.Fatalf("update: %+v %v", result, updateError)
	}

	run, runError := client.RunRegistryRetention(ctx)
	if runError != nil || len(run.Projects) != 1 || !run.Projects[0].Started || run.SpaceFreedAt == "" {
		t.Fatalf("run: %+v %v", run, runError)
	}

	if run.Projects[0].RunID == nil || *run.Projects[0].RunID != "2141" {
		t.Fatalf("a started run names its id: %+v", run.Projects[0])
	}

	outcomes, outcomesError := client.GetRegistryRetentionRun(ctx)
	if outcomesError != nil || len(outcomes.Projects) != 2 {
		t.Fatalf("outcomes: %+v %v", outcomes, outcomesError)
	}
	finished, unknown := outcomes.Projects[0], outcomes.Projects[1]
	if finished.State != RegistryRetentionRunFinished || finished.ImagesRemoved == nil || *finished.ImagesRemoved != 0 ||
		finished.ImagesKept == nil || *finished.ImagesKept != 12 || finished.RunID == nil || *finished.RunID != "2141" {
		t.Fatalf("finished outcome: %+v", finished)
	}
	if unknown.State != RegistryRetentionRunUnknown || unknown.ImagesRemoved != nil || unknown.Reason == nil {
		t.Fatalf("an unread outcome must keep its counts nil, never 0: %+v", unknown)
	}

	if len(calls) != 6 {
		t.Fatalf("calls = %+v", calls)
	}
	if calls[3].body != `{"default":null}` {
		t.Fatalf("a reset sends default null and nothing else, got %s", calls[3].body)
	}
}

// The PUT body is tri-state per part: absent leaves it unchanged, null
// resets the default, an object sets it; rules absent are unchanged and
// [] removes every rule.
func TestRegistryRetentionUpdateBodyIsTriState(t *testing.T) {
	applicationID := "app-1"
	cases := []struct {
		name   string
		update RegistryRetentionUpdate
		want   string
	}{
		{"default only", RegistryRetentionUpdate{DefaultSet: true, Default: &RegistryRetentionPolicy{KeepDays: 14, KeepLatest: 2}},
			`{"default":{"keep_days":14,"keep_latest":2}}`},
		{"default reset", RegistryRetentionUpdate{DefaultSet: true}, `{"default":null}`},
		{"rules emptied", RegistryRetentionUpdate{RulesSet: true}, `{"rules":[]}`},
		{"rules emptied by an empty slice", RegistryRetentionUpdate{RulesSet: true, Rules: []RegistryRetentionRuleInput{}}, `{"rules":[]}`},
		{"rules only", RegistryRetentionUpdate{RulesSet: true, Rules: []RegistryRetentionRuleInput{
			{RepositoryPattern: "ankra-ci/**", KeepDays: 7, KeepLatest: 2},
			{RepositoryPattern: "web/*", ApplicationID: &applicationID, KeepDays: 0, KeepLatest: 5},
		}}, `{"rules":[{"repository_pattern":"ankra-ci/**","keep_days":7,"keep_latest":2},` +
			`{"repository_pattern":"web/*","application_id":"app-1","keep_days":0,"keep_latest":5}]}`},
		{"nothing set", RegistryRetentionUpdate{}, `{}`},
	}
	for _, testCase := range cases {
		encoded, marshalError := json.Marshal(testCase.update)
		if marshalError != nil {
			t.Fatalf("%s: %v", testCase.name, marshalError)
		}
		if string(encoded) != testCase.want {
			t.Errorf("%s: body = %s, want %s", testCase.name, encoded, testCase.want)
		}
	}
}

// An update that sets nothing is refused before any request: the platform
// would answer 422, and nothing must be sent by mistake.
func TestRegistryRetentionUpdateRefusesAnEmptyWrite(t *testing.T) {
	client := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		t.Errorf("no request expected, got %s %s", request.Method, request.URL.Path)
	})
	if _, updateError := client.UpdateRegistryRetention(context.Background(), RegistryRetentionUpdate{}); updateError == nil {
		t.Fatal("an empty update must be refused")
	}
}

// The platform's refusal sentence rides verbatim on a 422.
func TestRegistryRetentionUpdateRelaysTheRefusal(t *testing.T) {
	client := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		jsonResponse(t, writer, http.StatusUnprocessableEntity, map[string]any{"detail": "Duplicate repository pattern: web/*"})
	})
	_, updateError := client.UpdateRegistryRetention(context.Background(), RegistryRetentionUpdate{RulesSet: true})
	var unexpected *UnexpectedResponseError
	if !errors.As(updateError, &unexpected) || unexpected.StatusCode != http.StatusUnprocessableEntity ||
		updateError.Error() != "Duplicate repository pattern: web/*" {
		t.Fatalf("error = %v", updateError)
	}
}

// A storage request rides the limit-request lane with kind
// registry_storage and the size in GiB.
func TestSubmitLimitRequestRegistryStorage(t *testing.T) {
	var body map[string]any
	client := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/v1/org/billing/limit-request" {
			t.Errorf("unexpected %s %s", request.Method, request.URL.Path)
		}
		_ = json.NewDecoder(request.Body).Decode(&body)
		jsonResponse(t, writer, http.StatusOK, map[string]any{"id": "lr-1", "limit_kind": "registry_storage",
			"requested_value": 100, "justification": "more images", "status": "pending"})
	})
	request, submitError := client.SubmitLimitRequest(RegistryStorageLimitKind, 100, "more images")
	if submitError != nil || request.Status != "pending" || request.LimitKind != RegistryStorageLimitKind {
		t.Fatalf("submit: %+v %v", request, submitError)
	}
	if body["limit_kind"] != "registry_storage" || body["requested_value"] != float64(100) || body["justification"] != "more images" {
		t.Fatalf("body = %v", body)
	}
}

// An empty success body is an error: decoded, it would be a zero value
// (no usage status, a policy keeping nothing) that reads like an answer.
func TestRegistryStorageEmptyBodyIsAnError(t *testing.T) {
	client := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusOK)
	})
	if storage, getError := client.GetRegistryStorage(context.Background()); getError == nil {
		t.Fatalf("an empty body must be an error, got %+v", storage)
	}
	if retention, getError := client.GetRegistryRetention(context.Background()); getError == nil {
		t.Fatalf("an empty body must be an error, got %+v", retention)
	}
}

// The retention version is read as an opaque string and sent back only as
// expected_version; an empty one sends no check.
func TestRegistryRetentionVersionRoundTrip(t *testing.T) {
	var putBody map[string]any
	client := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		switch request.Method {
		case http.MethodGet:
			jsonResponse(t, writer, http.StatusOK, map[string]any{"default": map[string]any{"keep_days": 30, "keep_latest": 3},
				"rules": []any{}, "version": "opaque:7f3a"})
		case http.MethodPut:
			_ = json.NewDecoder(request.Body).Decode(&putBody)
			jsonResponse(t, writer, http.StatusConflict, map[string]any{
				"detail": "Retention changed since you read it. Reload it and make your change again."})
		}
	})
	retention, getError := client.GetRegistryRetention(context.Background())
	if getError != nil || retention.Version != "opaque:7f3a" {
		t.Fatalf("get: %+v %v", retention, getError)
	}
	_, updateError := client.UpdateRegistryRetention(context.Background(),
		RegistryRetentionUpdate{RulesSet: true, ExpectedVersion: retention.Version})
	if putBody["expected_version"] != "opaque:7f3a" {
		t.Fatalf("body = %v", putBody)
	}
	if !IsRegistryRetentionChanged(updateError) ||
		updateError.Error() != "Retention changed since you read it. Reload it and make your change again." {
		t.Fatalf("a 409 must be recognised and carry the platform's text: %v", updateError)
	}
	if IsRegistryRetentionChanged(errors.New("other")) || IsRegistryRetentionChanged(nil) {
		t.Fatal("only a 409 answer is a retention change")
	}

	withVersion, _ := json.Marshal(RegistryRetentionUpdate{DefaultSet: true, ExpectedVersion: "v9"})
	withoutVersion, _ := json.Marshal(RegistryRetentionUpdate{DefaultSet: true})
	if string(withVersion) != `{"default":null,"expected_version":"v9"}` || string(withoutVersion) != `{"default":null}` {
		t.Fatalf("bodies = %s / %s", withVersion, withoutVersion)
	}
}

// rule_slots decodes when the platform reports it and stays nil when not.
func TestRegistryRetentionRuleSlotsDecode(t *testing.T) {
	withSlots := true
	client := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		body := map[string]any{"default": map[string]any{"keep_days": 30, "keep_latest": 3}, "rules": []any{}}
		if withSlots {
			body["rule_slots"] = map[string]any{"used": 7, "limit": 15}
		}
		jsonResponse(t, writer, http.StatusOK, body)
	})
	retention, getError := client.GetRegistryRetention(context.Background())
	if getError != nil || retention.RuleSlots == nil || retention.RuleSlots.Used != 7 || retention.RuleSlots.Limit != 15 {
		t.Fatalf("with slots: %+v %v", retention, getError)
	}
	withSlots = false
	retention, getError = client.GetRegistryRetention(context.Background())
	if getError != nil || retention.RuleSlots != nil {
		t.Fatalf("without slots: %+v %v", retention, getError)
	}
}

// The paid storage lane: GET and PUT on the add-on route, the expected
// version sent only when known, and the platform's refusal sentences
// relayed verbatim (402 included).
func TestRegistryStorageAddonLane(t *testing.T) {
	var bodies []string
	client := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/v1/org/registry-storage/addon" {
			t.Errorf("unexpected path %s", request.URL.Path)
		}
		addon := map[string]any{"available": true, "unavailable_reason": nil, "block_gib": 50,
			"price_cents_per_block_month": 500, "currency": "eur", "max_blocks": 20, "blocks": 2,
			"base_limit_bytes": 53687091200, "effective_limit_bytes": 161061273600, "monthly_cents": 1000,
			"billing_ready": true, "billing_blocker": nil, "updated_by": nil, "updated_at": nil, "version": "a7"}
		switch request.Method {
		case http.MethodGet:
			jsonResponse(t, writer, http.StatusOK, addon)
		case http.MethodPut:
			raw, _ := io.ReadAll(request.Body)
			bodies = append(bodies, string(raw))
			if len(bodies) == 3 {
				jsonResponse(t, writer, http.StatusPaymentRequired, map[string]any{"detail": "Billing is not set up for this organisation."})
				return
			}
			jsonResponse(t, writer, http.StatusOK, map[string]any{"addon": addon, "storage": map[string]any{"limit_bytes": 161061273600,
				"addon_blocks": 2, "base_limit_bytes": 53687091200}, "harbor_applied": false, "harbor_apply_error": "registry unreachable"})
		}
	})
	addon, getError := client.GetRegistryStorageAddon(context.Background())
	if getError != nil || addon.Blocks != 2 || addon.MonthlyCents != 1000 || addon.Version != "a7" || addon.EffectiveLimitBytes != 150*1073741824 {
		t.Fatalf("get: %+v %v", addon, getError)
	}
	result, updateError := client.UpdateRegistryStorageAddon(context.Background(), 2, "a7")
	if updateError != nil || result.HarborApplied || result.Storage.AddonBlocks == nil || *result.Storage.AddonBlocks != 2 ||
		result.Storage.BaseLimitBytes == nil || *result.Storage.BaseLimitBytes != 50*1073741824 {
		t.Fatalf("update: %+v %v", result, updateError)
	}
	if _, updateError := client.UpdateRegistryStorageAddon(context.Background(), 0, ""); updateError != nil {
		t.Fatalf("update without a version: %v", updateError)
	}
	_, updateError = client.UpdateRegistryStorageAddon(context.Background(), 3, "a7")
	var unexpected *UnexpectedResponseError
	if !errors.As(updateError, &unexpected) || unexpected.StatusCode != http.StatusPaymentRequired ||
		updateError.Error() != "Billing is not set up for this organisation." {
		t.Fatalf("a 402 carries the platform's sentence: %v", updateError)
	}
	if bodies[0] != `{"blocks":2,"expected_version":"a7"}` || bodies[1] != `{"blocks":0}` {
		t.Fatalf("bodies = %v", bodies)
	}
}
