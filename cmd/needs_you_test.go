package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ankra/internal/client"
)

// needsYouDocument is an answer as the platform sends it: rows in every
// band, a section it could not read, one it read in part, a row that waits
// on others, an ignored row, and a member this CLI does not declare.
const needsYouDocument = `{
  "title": "At least 3 things need you", "total": 3, "at_least": true,
  "sections": [
    {"key": "security", "label": "Security", "read": "failed", "floor": true, "count": 0, "waiting_on_others": 0,
     "reason": "Security findings are not counted here yet.", "not_checked": null, "link": "/next/security"},
    {"key": "clusters", "label": "Clusters", "read": "ready", "floor": true, "count": 0, "waiting_on_others": 0,
     "reason": null, "not_checked": "Node pools are not checked here.", "link": "/next/clusters"},
    {"key": "alerts", "label": "Alerts", "read": "ready", "floor": false, "count": 1, "waiting_on_others": 1,
     "reason": null, "not_checked": null, "link": "/next/ai/watching"},
    {"key": "pipelines", "label": "Pipelines", "read": "ready", "floor": true, "count": 1, "waiting_on_others": 0,
     "reason": null, "not_checked": null, "link": "/next/organisation/pipelines?view=approvals"}
  ],
  "items": [
    {"id": "alert-1", "section": "alerts", "kind": "Alert", "area": "Clusters", "band": "today", "title": "DiskFull is firing",
     "subtitle": null, "urgency": "danger", "exploited": false, "cluster": {"id": "c-1", "name": "production"},
     "since": "2026-12-21T08:00:00Z", "deadline": null, "link": "/next/ai/watching/1", "action": "open",
     "action_label": "Open the alert", "fingerprint": "f", "added_later": "kept"},
    {"id": "authority-1", "section": "pipelines", "kind": "Pipeline approval", "area": "Pipelines", "band": "week",
     "title": "Approve the pipeline of acme/shop #12", "subtitle": "opened by a contributor", "urgency": "warning",
     "exploited": false, "cluster": null, "since": null, "deadline": {"label": "Expires", "at": "2026-12-28T08:00:00Z"},
     "link": "/next/organisation/pipelines?view=approvals", "action": "approve", "action_label": "Review", "fingerprint": "f"},
    {"id": "budget-1", "section": "budgets", "kind": "Budget", "area": "Cost", "band": "later",
     "title": "Organisation: will cross its budget", "subtitle": null, "urgency": "warning", "exploited": false,
     "cluster": null, "since": null, "deadline": null, "link": "/next/cost?tab=budgets", "action": "review",
     "action_label": "Review", "fingerprint": "f"}
  ],
  "waiting_on_others": [
    {"id": "alert-2", "section": "alerts", "kind": "Alert", "area": "Applications", "band": "today", "title": "Checkout is slow",
     "subtitle": null, "urgency": "warning", "exploited": false, "cluster": null, "since": null, "deadline": null,
     "link": "/next/ai/watching/2", "action": "open", "action_label": "Open", "fingerprint": "f"}
  ],
  "ignored_count": 2, "ignores_read": "ready", "checked_at": "2026-12-21T09:35:00Z", "added_later": {"kept": true}
}`

// runNeedsYou runs the command against a platform that answers status and
// body, and returns the requests it received.
func runNeedsYou(t *testing.T, status int, body string, args ...string) (string, []string, error) {
	t.Helper()
	withTempHome(t)
	t.Setenv("ANKRA_BASE_URL", "https://test.ankra.app")
	setTestBaseURL(t, "https://test.ankra.app")
	requests := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		requests <- request.Method + " " + request.URL.RequestURI()
		responseWriter.Header().Set("Content-Type", "application/json")
		responseWriter.WriteHeader(status)
		_, _ = responseWriter.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	setMockClient(t, &client.Client{Token: "test-token", BaseURL: server.URL, HTTP: server.Client()})
	stdout := new(bytes.Buffer)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs(args)
	resetTreeFlags(t, needsYouCmd)
	t.Cleanup(func() { resetTreeFlags(t, needsYouCmd) })
	runError := rootCmd.Execute()
	server.Close()
	close(requests)
	var received []string
	for request := range requests {
		received = append(received, request)
	}
	return stdout.String(), received, runError
}

func TestNeedsYouListsTheRowsByBandAndNamesWhatIsLeftOut(t *testing.T) {
	stdout, requests, runError := runNeedsYou(t, http.StatusOK, needsYouDocument, "needs-you")
	if runError != nil {
		t.Fatalf("needs-you failed: %v", runError)
	}
	if len(requests) != 1 || requests[0] != "GET /api/v1/org/me/needs-you" {
		t.Fatalf("requests = %v", requests)
	}
	position := -1
	for _, fragment := range []string{
		"At least 3 things need you",
		"Act today (1)", "DiskFull is firing", "production", "https://test.ankra.app/next/ai/watching/1",
		"Act this week (1)", "Approve the pipeline of acme/shop #12", "Expires",
		"https://test.ankra.app/next/organisation/pipelines?view=approvals",
		"When you can (1)", "Organisation: will cross its budget",
		"Waiting on others (1)", "Checkout is slow",
		"Ignored by you and left out: 2",
		"Not in this count:", "Security: Security findings are not counted here yet.", "https://test.ankra.app/next/security",
		"Clusters: Node pools are not checked here.", "Pipelines: holds more than is listed here",
	} {
		next := strings.Index(stdout[position+1:], fragment)
		if next < 0 {
			t.Fatalf("expected %q after the text before it, got:\n%s", fragment, stdout)
		}
		position += 1 + next
	}
	if strings.Contains(stdout, "Alerts:") {
		t.Errorf("a section read in full must not be named as left out:\n%s", stdout)
	}
}

func TestNeedsYouFiltersByAreaAndBand(t *testing.T) {
	stdout, _, runError := runNeedsYou(t, http.StatusOK, needsYouDocument, "needs", "--area", "clusters", "--band", "Today")
	if runError != nil {
		t.Fatalf("needs failed: %v", runError)
	}
	for _, fragment := range []string{"At least 3 things need you", `Showing the 1 in clusters under "Act today".`, "DiskFull is firing"} {
		if !strings.Contains(stdout, fragment) {
			t.Errorf("expected %q in:\n%s", fragment, stdout)
		}
	}
	for _, fragment := range []string{"acme/shop", "will cross its budget", "Checkout is slow"} {
		if strings.Contains(stdout, fragment) {
			t.Errorf("unexpected %q in:\n%s", fragment, stdout)
		}
	}
	stdout, _, runError = runNeedsYou(t, http.StatusOK, needsYouDocument, "needs-you", "--area", "clutsers")
	if runError != nil || !strings.Contains(stdout, "What needs you is in: Clusters (1), Pipelines (1), Cost (1).") {
		t.Errorf("an area with no row must name the ones that have some (%v):\n%s", runError, stdout)
	}
}

func TestNeedsYouJSONKeepsThePlatformsAnswer(t *testing.T) {
	for name, one := range map[string]struct {
		args  []string
		items int
	}{
		"everything": {args: []string{"needs-you", "-o", "json"}, items: 3},
		"filtered":   {args: []string{"needs-you", "--area", "Clusters", "-o", "json"}, items: 1},
	} {
		t.Run(name, func(t *testing.T) {
			stdout, _, runError := runNeedsYou(t, http.StatusOK, needsYouDocument, one.args...)
			if runError != nil {
				t.Fatalf("needs-you failed: %v", runError)
			}
			var document map[string]any
			if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil {
				t.Fatalf("stdout is not JSON alone: %v\n%s", decodeError, stdout)
			}
			items, _ := document["items"].([]any)
			if len(items) != one.items || document["total"] != float64(3) || document["at_least"] != true {
				t.Fatalf("document = %s", stdout)
			}
			if document["added_later"] == nil || items[0].(map[string]any)["added_later"] != "kept" {
				t.Fatalf("a member this CLI does not declare was dropped: %s", stdout)
			}
		})
	}
}

func TestNeedsYouSaysWhenNothingWaits(t *testing.T) {
	stdout, _, runError := runNeedsYou(t, http.StatusOK, `{"title": "Nothing needs you", "total": 0, "at_least": false,
	  "sections": [{"key": "alerts", "label": "Alerts", "read": "ready", "floor": false, "count": 0, "link": "/next/ai/watching"}],
	  "items": [], "waiting_on_others": [], "ignored_count": 0, "ignores_read": "failed", "checked_at": "2026-12-21T09:35:00Z"}`,
		"needs-you")
	if runError != nil {
		t.Fatalf("needs-you failed: %v", runError)
	}
	if !strings.HasPrefix(stdout, "Nothing needs you\n") || strings.Contains(stdout, "Not in this count") ||
		!strings.Contains(stdout, "The rows you ignored could not be read") {
		t.Errorf("output = %s", stdout)
	}
}

func TestNeedsYouRefusals(t *testing.T) {
	_, requests, runError := runNeedsYou(t, http.StatusOK, needsYouDocument, "needs-you", "--band", "tomorrow")
	if got := exitCodeFor(runError); got != exitUsage || len(requests) != 0 {
		t.Errorf("--band tomorrow: exit %d, requests %v (%v)", got, requests, runError)
	}
	_, _, runError = runNeedsYou(t, http.StatusNotFound, `{"detail": "Not Found"}`, "needs-you")
	if got := exitCodeFor(runError); got != exitNotFound {
		t.Errorf("a platform without the read: exit %d, want %d (%v)", got, exitNotFound, runError)
	}
}

// TestNeedsYouLinkCarriesTheOrganisation: a link opens the organisation the
// command asked about, and a value that is not a portal path is printed as
// it came.
func TestNeedsYouLinkCarriesTheOrganisation(t *testing.T) {
	setTestBaseURL(t, "https://test.ankra.app")
	organisationClient := &client.Client{}
	organisationClient.SetOrganisationOverride("org-1")
	setMockClient(t, organisationClient)
	if got := needsYouLink("/next/cost?tab=budgets"); got != "https://test.ankra.app/next/cost?org=org-1&tab=budgets" {
		t.Errorf("link = %s", got)
	}
	for _, foreign := range []string{"https://elsewhere.example/next", "//elsewhere.example/next", ""} {
		if got := needsYouLink(foreign); got != foreign {
			t.Errorf("link of %q = %q", foreign, got)
		}
	}
}
