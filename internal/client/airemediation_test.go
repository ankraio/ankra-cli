package client

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestGetAIRemediationPolicy_ReadsTheSavedPolicy(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/api/v1/org/ai-remediation/policy" {
			t.Errorf("path = %s, want /api/v1/org/ai-remediation/policy", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+testToken {
			t.Errorf("authorization = %q", got)
		}
		jsonResponse(t, w, http.StatusOK, map[string]any{
			"enabled":                  true,
			"autonomy_level":           "auto",
			"tier_overrides":           map[string]string{"apply_stack_changes": "auto"},
			"slack_webhook_id":         "0b4f1b9e-0000-4000-8000-000000000001",
			"approver_user_ids":        []string{"0b7c4d0c-0000-4000-8000-000000000001"},
			"max_actions_per_incident": 7,
			"cooldown_minutes":         15,
			"cluster_allow_list":       []string{"22222222-0000-4000-8000-000000000002"},
			"updated_at":               "2026-09-01T10:30:00Z",
		})
	}
	testClient := newTestClient(t, handler)

	policy, readError := testClient.GetAIRemediationPolicy()
	if readError != nil {
		t.Fatalf("GetAIRemediationPolicy: %v", readError)
	}
	if !policy.IsConfigured() {
		t.Fatal("a policy carrying updated_at is configured")
	}
	if !policy.Enabled || policy.AutonomyLevel != "auto" ||
		policy.TierOverrides["apply_stack_changes"] != "auto" ||
		policy.MaxActionsPerIncident != 7 || policy.CooldownMinutes != 15 ||
		len(policy.ClusterAllowList) != 1 || len(policy.ApproverUserIDs) != 1 ||
		policy.SlackWebhookID == nil {
		t.Fatalf("policy = %+v", policy)
	}
}

// The platform answers a default DOCUMENT with HTTP 200 for an organisation
// that never saved a policy, so the absence has to survive decoding as a null
// updated_at rather than as a status code.
func TestGetAIRemediationPolicy_KeepsTheNoRowDefaultDistinguishable(t *testing.T) {
	handler := func(w http.ResponseWriter, _ *http.Request) {
		jsonResponse(t, w, http.StatusOK, map[string]any{
			"enabled":                  false,
			"autonomy_level":           "propose",
			"tier_overrides":           map[string]string{},
			"slack_webhook_id":         nil,
			"approver_user_ids":        []string{},
			"max_actions_per_incident": 5,
			"cooldown_minutes":         30,
			"cluster_allow_list":       nil,
			"updated_at":               nil,
		})
	}
	testClient := newTestClient(t, handler)

	policy, readError := testClient.GetAIRemediationPolicy()
	if readError != nil {
		t.Fatalf("GetAIRemediationPolicy: %v", readError)
	}
	if policy.IsConfigured() {
		t.Fatal("a null updated_at is the platform default, not a saved policy")
	}
	if policy.ClusterAllowList != nil {
		t.Fatalf("an absent allow list stays nil, got %#v", policy.ClusterAllowList)
	}
}

// null and [] are different scopes on the platform side, so the decode must
// not fold one into the other.
func TestGetAIRemediationPolicy_KeepsAnEmptyAllowListApartFromNoAllowList(t *testing.T) {
	handler := func(w http.ResponseWriter, _ *http.Request) {
		jsonResponse(t, w, http.StatusOK, map[string]any{
			"enabled": true, "autonomy_level": "propose",
			"cluster_allow_list": []string{},
			"updated_at":         "2026-09-01T10:30:00Z",
		})
	}
	testClient := newTestClient(t, handler)

	policy, readError := testClient.GetAIRemediationPolicy()
	if readError != nil {
		t.Fatalf("GetAIRemediationPolicy: %v", readError)
	}
	if policy.ClusterAllowList == nil {
		t.Fatal("an empty allow list is not the same as no allow list")
	}
	if len(policy.ClusterAllowList) != 0 {
		t.Fatalf("allow list = %#v", policy.ClusterAllowList)
	}
}

func TestGetAIRemediationPolicy_SurfacesTheStatusCode(t *testing.T) {
	handler := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}
	testClient := newTestClient(t, handler)

	_, readError := testClient.GetAIRemediationPolicy()
	if readError == nil {
		t.Fatal("a 404 is an error")
	}
	var unexpected *UnexpectedResponseError
	if !errors.As(readError, &unexpected) || unexpected.StatusCode != http.StatusNotFound {
		t.Fatalf("error = %v", readError)
	}
}

// aiRemediationChannelRequest is what one PUT to the approval channel route
// carried, decoded twice: as raw members, so a missing key and an explicit
// null stay apart, and as values.
type aiRemediationChannelRequest struct {
	method  string
	path    string
	auth    string
	members map[string]json.RawMessage
}

func recordAIRemediationChannelRequest(t *testing.T, r *http.Request) aiRemediationChannelRequest {
	t.Helper()
	body, readError := io.ReadAll(r.Body)
	if readError != nil {
		t.Fatalf("reading the request body: %v", readError)
	}
	members := map[string]json.RawMessage{}
	if unmarshalError := json.Unmarshal(body, &members); unmarshalError != nil {
		t.Fatalf("the request body is not a JSON object: %v\n%s", unmarshalError, body)
	}
	return aiRemediationChannelRequest{
		method:  r.Method,
		path:    r.URL.Path,
		auth:    r.Header.Get("Authorization"),
		members: members,
	}
}

func savedPolicyDocument(slackWebhookID any) map[string]any {
	return map[string]any{
		"enabled":                  true,
		"autonomy_level":           "propose",
		"tier_overrides":           map[string]string{},
		"slack_webhook_id":         slackWebhookID,
		"approver_user_ids":        []string{},
		"max_actions_per_incident": 5,
		"cooldown_minutes":         30,
		"cluster_allow_list":       nil,
		"updated_at":               "2026-12-11T09:00:00Z",
	}
}

func TestSetAIRemediationSlackWebhook_SendsTheIDAndReasonAndNoSurface(t *testing.T) {
	const webhookID = "0b4f1b9e-0000-4000-8000-000000000001"
	var seen aiRemediationChannelRequest
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		seen = recordAIRemediationChannelRequest(t, r)
		jsonResponse(t, w, http.StatusOK, savedPolicyDocument(webhookID))
	})

	id := webhookID
	policy, setError := testClient.SetAIRemediationSlackWebhook(&id, "move approvals to #platform-oncall")
	if setError != nil {
		t.Fatalf("SetAIRemediationSlackWebhook: %v", setError)
	}
	if seen.method != http.MethodPut {
		t.Errorf("method = %s, want PUT", seen.method)
	}
	if seen.path != "/api/v1/org/ai-remediation/policy/slack-webhook" {
		t.Errorf("path = %s", seen.path)
	}
	if seen.auth != "Bearer "+testToken {
		t.Errorf("authorization = %q", seen.auth)
	}
	if got := string(seen.members["slack_webhook_id"]); got != `"`+webhookID+`"` {
		t.Errorf("slack_webhook_id = %s", got)
	}
	if got := string(seen.members["reason"]); got != `"move approvals to #platform-oncall"` {
		t.Errorf("reason = %s", got)
	}
	// The platform refuses a transport (api, mcp, cli) as a requested surface
	// with a 422 and records the transport itself, so none is sent.
	if raw, present := seen.members["surface"]; present {
		t.Errorf("surface is sent (%s); the platform refuses it", raw)
	}
	if policy.SlackWebhookID == nil || *policy.SlackWebhookID != webhookID || !policy.IsConfigured() {
		t.Fatalf("policy = %+v", policy)
	}
}

// null is the request that clears the channel, so the key has to be on the
// wire with a null value. Leaving it out would be a different request.
func TestSetAIRemediationSlackWebhook_ClearsWithAnExplicitNull(t *testing.T) {
	var seen aiRemediationChannelRequest
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		seen = recordAIRemediationChannelRequest(t, r)
		jsonResponse(t, w, http.StatusOK, savedPolicyDocument(nil))
	})

	policy, setError := testClient.SetAIRemediationSlackWebhook(nil, "")
	if setError != nil {
		t.Fatalf("SetAIRemediationSlackWebhook: %v", setError)
	}
	raw, present := seen.members["slack_webhook_id"]
	if !present {
		t.Fatalf("slack_webhook_id is missing from the body: %v", seen.members)
	}
	if string(raw) != "null" {
		t.Fatalf("slack_webhook_id = %s, want null", raw)
	}
	if _, present := seen.members["reason"]; present {
		t.Errorf("an empty reason stays off the wire: %v", seen.members)
	}
	// The platform refuses a transport (api, mcp, cli) as a requested surface
	// with a 422 and records the transport itself, so none is sent.
	if raw, present := seen.members["surface"]; present {
		t.Errorf("surface is sent (%s); the platform refuses it", raw)
	}
	if policy.SlackWebhookID != nil {
		t.Fatalf("slack_webhook_id = %v, want nil", *policy.SlackWebhookID)
	}
}

func TestSetAIRemediationSlackWebhook_SurfacesThePlatformDetail(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		status int
		detail string
	}{
		{name: "not an admin", status: http.StatusForbidden, detail: "Only organisation admins can change the approval channel."},
		{name: "not a Slack destination", status: http.StatusNotFound, detail: "Slack webhook not found."},
		{name: "validation", status: http.StatusUnprocessableEntity, detail: "reason is longer than 500 characters"},
	} {
		testClient := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
			jsonResponse(t, w, testCase.status, map[string]string{"detail": testCase.detail})
		})
		id := "0b4f1b9e-0000-4000-8000-000000000001"
		_, setError := testClient.SetAIRemediationSlackWebhook(&id, "")
		if setError == nil {
			t.Fatalf("%s: a %d is an error", testCase.name, testCase.status)
		}
		if errors.Is(setError, ErrAIRemediationChannelRouteMissing) {
			t.Fatalf("%s: a handler's own answer is not a missing route: %v", testCase.name, setError)
		}
		var unexpected *UnexpectedResponseError
		if !errors.As(setError, &unexpected) || unexpected.StatusCode != testCase.status {
			t.Fatalf("%s: error = %#v", testCase.name, setError)
		}
		if !strings.Contains(setError.Error(), testCase.detail) {
			t.Fatalf("%s: error %q lacks the detail %q", testCase.name, setError, testCase.detail)
		}
	}
}

// An older platform does not register the route: its router answers 404 with
// its own generic detail, or with no API body at all, and a 405 when the path
// is served for another method. None of them is "this webhook was not found".
func TestSetAIRemediationSlackWebhook_ReportsAPlatformWithoutTheRoute(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		respond func(w http.ResponseWriter)
	}{
		{name: "router 404", respond: func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"detail":"Not Found"}`)
		}},
		{name: "bare 404", respond: func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "404 page not found")
		}},
		{name: "405", respond: func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusMethodNotAllowed)
		}},
	} {
		testClient := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
			testCase.respond(w)
		})
		_, setError := testClient.SetAIRemediationSlackWebhook(nil, "")
		if !errors.Is(setError, ErrAIRemediationChannelRouteMissing) {
			t.Fatalf("%s: error = %v, want ErrAIRemediationChannelRouteMissing", testCase.name, setError)
		}
		if !strings.Contains(setError.Error(), "does not support changing the approval channel yet") {
			t.Fatalf("%s: error = %q", testCase.name, setError)
		}
	}
}
