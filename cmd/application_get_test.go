package cmd

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const (
	applicationGetTestPath   = "/api/v1/org/applications/" + testApplicationID
	applicationGetTestDetail = `{"name":"web","id":"` + testApplicationID + `","state":"up","deployment_state":"not_deployed"}`
	applicationGetTestStop   = `{"application_id":"` + testApplicationID + `","status":"stopped","stage":"connect",
		"stop":{"cause":"customer_access","next_actor":"customer",
		"next_action":{"id":"grant_repository_access","text":"Give Ankra's GitHub App access to the repository."},
		"evidence":{"analysis_step":"fetch_repo_tree"},"fingerprint":"0123456789abcdef","stage":"connect",
		"since":"2026-12-08T09:00:00Z"},"inputs_not_read":["setup_baseline","onboarding_case"]}`
	applicationGetTestLive = `{"application_id":"` + testApplicationID + `","status":"live","stage":"healthy","stop":null,
		"inputs_not_read":["setup_baseline"]}`
)

// decodedApplicationGet decodes the detail `ankra application get` printed.
func decodedApplicationGet(t *testing.T, stdout string) map[string]any {
	t.Helper()
	document := map[string]any{}
	if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", decodeError, stdout)
	}
	return document
}

// A stopped onboarding: stdout stays the parseable detail with the record
// folded in as served, and stderr names the status, the stage, the cause,
// who acts next and what they do.
func TestApplicationGetShowsAStoppedOnboardingsStopRecord(t *testing.T) {
	server, calls := serveDocuments(t, map[string]documentRoute{
		"GET " + applicationGetTestPath:                      {http.StatusOK, applicationGetTestDetail},
		"GET " + applicationGetTestPath + "/onboarding-stop": {http.StatusOK, applicationGetTestStop},
	})
	stdout, stderr, runError := runDocumentCommand(t, server, newApplicationCommand(), "", "get", testApplicationID)
	if runError != nil {
		t.Fatalf("application get: %v", runError)
	}
	requireDocumentCalls(t, calls, "GET "+applicationGetTestPath, "GET "+applicationGetTestPath+"/onboarding-stop")
	document := decodedApplicationGet(t, stdout)
	onboarding, _ := document["onboarding"].(map[string]any)
	var served map[string]any
	_ = json.Unmarshal([]byte(applicationGetTestStop), &served)
	encodedOnboarding, _ := json.Marshal(onboarding)
	encodedServed, _ := json.Marshal(served)
	if string(encodedOnboarding) != string(encodedServed) {
		t.Fatalf("the onboarding member must be the record as served:\n got: %s\nwant: %s", encodedOnboarding, encodedServed)
	}
	if document["name"] != "web" || document["deployment_state"] != "not_deployed" {
		t.Fatalf("the application's own members must stay, got %v", document)
	}
	for _, want := range []string{"Onboarding:   stopped", "Stage:        connect", "Cause:        customer_access",
		"Next actor:   customer", "Next action:  Give Ankra's GitHub App access to the repository."} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr missing %q:\n%s", want, stderr)
		}
	}
}

// -o json carries the record as served and prints no summary.
func TestApplicationGetJSONCarriesTheRecordAndNoSummary(t *testing.T) {
	server, _ := serveDocuments(t, map[string]documentRoute{
		"GET " + applicationGetTestPath:                      {http.StatusOK, applicationGetTestDetail},
		"GET " + applicationGetTestPath + "/onboarding-stop": {http.StatusOK, applicationGetTestStop},
	})
	stdout, stderr, runError := runDocumentCommand(t, server, newApplicationCommand(), "", "get", testApplicationID,
		"-o", "json")
	if runError != nil {
		t.Fatalf("application get -o json: %v", runError)
	}
	onboarding, _ := decodedApplicationGet(t, stdout)["onboarding"].(map[string]any)
	stop, _ := onboarding["stop"].(map[string]any)
	nextAction, _ := stop["next_action"].(map[string]any)
	if onboarding["status"] != "stopped" || stop["cause"] != "customer_access" ||
		nextAction["id"] != "grant_repository_access" {
		t.Fatalf("-o json must carry the stop record, got %v", onboarding)
	}
	if strings.Contains(stderr, "Onboarding:") {
		t.Fatalf("-o json must print no summary, stderr = %q", stderr)
	}
}

// A live onboarding prints its status and stage and nothing about a stop.
func TestApplicationGetShowsALiveOnboardingWithNoStop(t *testing.T) {
	server, _ := serveDocuments(t, map[string]documentRoute{
		"GET " + applicationGetTestPath:                      {http.StatusOK, applicationGetTestDetail},
		"GET " + applicationGetTestPath + "/onboarding-stop": {http.StatusOK, applicationGetTestLive},
	})
	_, stderr, runError := runDocumentCommand(t, server, newApplicationCommand(), "", "get", testApplicationID)
	if runError != nil {
		t.Fatalf("application get: %v", runError)
	}
	if !strings.Contains(stderr, "Onboarding:   live") || !strings.Contains(stderr, "Stage:        healthy") {
		t.Fatalf("stderr = %q, want the live status and stage", stderr)
	}
	if strings.Contains(stderr, "Cause:") || strings.Contains(stderr, "Next action:") {
		t.Fatalf("a live onboarding names no stop, stderr = %q", stderr)
	}
}

// A platform that does not serve the record yet (404 or 405) shows the
// detail exactly as before: no member, no summary, no error.
func TestApplicationGetOnAnOlderPlatformShowsNoOnboarding(t *testing.T) {
	for name, status := range map[string]int{"404": http.StatusNotFound, "405": http.StatusMethodNotAllowed} {
		t.Run(name, func(t *testing.T) {
			routes := map[string]documentRoute{"GET " + applicationGetTestPath: {http.StatusOK, applicationGetTestDetail}}
			if status == http.StatusMethodNotAllowed {
				routes["GET "+applicationGetTestPath+"/onboarding-stop"] = documentRoute{status, `{"detail":"Method Not Allowed"}`}
			}
			server, _ := serveDocuments(t, routes)
			stdout, stderr, runError := runDocumentCommand(t, server, newApplicationCommand(), "", "get", testApplicationID)
			if runError != nil {
				t.Fatalf("an older platform must not fail application get: %v", runError)
			}
			if _, isPresent := decodedApplicationGet(t, stdout)["onboarding"]; isPresent {
				t.Fatalf("an older platform must show no onboarding member:\n%s", stdout)
			}
			if strings.Contains(stderr, "Onboarding:") {
				t.Fatalf("an older platform must print no summary, stderr = %q", stderr)
			}
		})
	}
}

// A record read that failed is an unavailable onboarding with the reason,
// never a missing or a live one, and never a failed application get.
func TestApplicationGetMarksAnUnreadOnboardingUnavailable(t *testing.T) {
	server, _ := serveDocuments(t, map[string]documentRoute{
		"GET " + applicationGetTestPath:                      {http.StatusOK, applicationGetTestDetail},
		"GET " + applicationGetTestPath + "/onboarding-stop": {http.StatusInternalServerError, `{"detail":"Internal Server Error"}`},
	})
	stdout, stderr, runError := runDocumentCommand(t, server, newApplicationCommand(), "", "get", testApplicationID)
	if runError != nil {
		t.Fatalf("an unread record must not fail application get: %v", runError)
	}
	onboarding, _ := decodedApplicationGet(t, stdout)["onboarding"].(map[string]any)
	reason, _ := onboarding["reason"].(string)
	if onboarding["status"] != "unavailable" || !strings.HasPrefix(reason, "The onboarding stop record could not be read: ") {
		t.Fatalf("an unread record must be status unavailable with the reason, got %v", onboarding)
	}
	if _, hasStop := onboarding["stop"]; hasStop {
		t.Fatalf("an unread record carries no stop, got %v", onboarding)
	}
	if !strings.Contains(stderr, "Onboarding:   unavailable - The onboarding stop record could not be read") {
		t.Fatalf("stderr = %q, want the unavailable onboarding", stderr)
	}
}

// A detail that already carries the record is shown as it is, and the
// record is not read a second time.
func TestApplicationGetUsesTheRecordTheDetailCarries(t *testing.T) {
	detail := `{"name":"web","id":"` + testApplicationID + `","onboarding":` + applicationGetTestLive + `}`
	server, calls := serveDocuments(t, map[string]documentRoute{"GET " + applicationGetTestPath: {http.StatusOK, detail}})
	stdout, stderr, runError := runDocumentCommand(t, server, newApplicationCommand(), "", "get", testApplicationID)
	if runError != nil {
		t.Fatalf("application get: %v", runError)
	}
	requireDocumentCalls(t, calls, "GET "+applicationGetTestPath)
	if strings.Count(stdout, `"onboarding"`) != 1 || !strings.Contains(stderr, "Onboarding:   live") {
		t.Fatalf("the carried record must be shown once, stdout:\n%s\nstderr: %q", stdout, stderr)
	}
}

// The member is only spliced into an object: a detail that is not one (a
// null) is returned untouched, never corrupted into invalid JSON.
func TestWithApplicationOnboardingSplicesOnlyIntoAnObject(t *testing.T) {
	onboarding := json.RawMessage(applicationGetTestLive)
	for _, detail := range []string{"null", " null "} {
		folded, foldError := withApplicationOnboarding(json.RawMessage(detail), onboarding)
		if foldError != nil || string(folded) != detail {
			t.Fatalf("a %q detail must come back untouched, got %q, %v", detail, folded, foldError)
		}
	}
	for detail, want := range map[string]string{
		`{}`:            `{"onboarding":` + applicationGetTestLive + `}`,
		` {"a":1} `:     `{"a":1,"onboarding":` + applicationGetTestLive + `}`,
		`{"a":1,"b":2}`: `{"a":1,"b":2,"onboarding":` + applicationGetTestLive + `}`,
	} {
		folded, foldError := withApplicationOnboarding(json.RawMessage(detail), onboarding)
		if foldError != nil || string(folded) != want {
			t.Fatalf("detail %q folded to %q (%v), want %q", detail, folded, foldError, want)
		}
		if !json.Valid(folded) {
			t.Fatalf("detail %q folded to invalid JSON %q", detail, folded)
		}
	}
}
