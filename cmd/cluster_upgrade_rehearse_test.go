package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"ankra/internal/client"
)

const (
	rehearsalTestClusterID = "0b7c4d0e-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	rehearsalTestID        = "7d8ea1c1-4ca3-475e-9aec-d2afd27da684"
	rehearsalTestPrefix    = "/api/v1/org/clusters/" + rehearsalTestClusterID + "/upgrade-rehearsals"
)

// rehearsalTestEstimate is the estimate the fake platform answers unless a
// test replaces it.
const rehearsalTestEstimate = `{"cluster_id":"` + rehearsalTestClusterID + `","source_version":"v1.32.4+k3s1",` +
	`"target_version":"v1.34.2","version_path":["v1.33.6+k3s1","v1.34.2+k3s1"],"servers":6,"estimated_hours":2,` +
	`"estimate_cents":1607,"currency":"EUR","teardown_after_hours":3}`

// rehearsalTestRehearsal is one rehearsal as the source organisation reads it.
const rehearsalTestRehearsal = `{"id":"` + rehearsalTestID + `","cluster_id":"` + rehearsalTestClusterID + `",` +
	`"status":"running","phase":"hop","source_version":"v1.32.4+k3s1","version_path":["v1.33.6+k3s1","v1.34.2+k3s1"],` +
	`"estimate_cents":1607,"actual_cents":null,"currency":"EUR","deadline_at":"2026-12-01T12:00:00Z","keep_until":null,` +
	`"requested_by":"8a1d6f0e-3b0c-4d6a-9a43-2f1c0e5b7d11","consent_reason":"before the window",` +
	`"created_at":"2026-12-01T09:00:00Z","updated_at":"2026-12-01T09:30:00Z","finished_at":null,` +
	`"cancel_requested_at":null,"failure_reason":"","has_report":false,"verdict":""}`

// rehearsalReportRoute is the report route, the page form when markdown.
func rehearsalReportRoute(markdown bool) string {
	route := "GET " + rehearsalTestPrefix + "/" + rehearsalTestID + "/report"
	if markdown {
		route += "?format=markdown"
	}
	return route
}

// fakeRehearsalAnswer is what the fake platform answers one route with.
type fakeRehearsalAnswer struct {
	status      int
	contentType string
	body        string
}

// jsonRehearsalAnswer is a JSON answer with the status.
func jsonRehearsalAnswer(status int, body string) fakeRehearsalAnswer {
	return fakeRehearsalAnswer{status: status, contentType: "application/json", body: body}
}

// fakeRehearsalPlatform serves the source organisation's rehearsal routes
// over HTTP, so the commands run through the real client, and records every
// request it was sent. A route it has no answer for gets the router's own
// 404, the answer of a platform without the route.
type fakeRehearsalPlatform struct {
	mutex       sync.Mutex
	answers     map[string]fakeRehearsalAnswer
	requests    []string
	startBodies []map[string]string
}

// newFakeRehearsalPlatform answers every route with a success and installs a
// real client pointed at it as the CLI's client.
func newFakeRehearsalPlatform(t *testing.T) *fakeRehearsalPlatform {
	t.Helper()
	queued := strings.Replace(rehearsalTestRehearsal, `"status":"running"`, `"status":"queued"`, 1)
	platform := &fakeRehearsalPlatform{answers: map[string]fakeRehearsalAnswer{
		"GET " + rehearsalTestPrefix + "/estimate": jsonRehearsalAnswer(http.StatusOK, `{"estimate":`+rehearsalTestEstimate+`}`),
		"POST " + rehearsalTestPrefix: jsonRehearsalAnswer(http.StatusAccepted,
			`{"rehearsal":`+queued+`,"estimate":`+rehearsalTestEstimate+`}`),
		"GET " + rehearsalTestPrefix: jsonRehearsalAnswer(http.StatusOK,
			`{"rehearsals":[`+rehearsalTestRehearsal+`],"truncated":true}`),
		"GET " + rehearsalTestPrefix + "/" + rehearsalTestID: jsonRehearsalAnswer(http.StatusOK,
			`{"rehearsal":`+rehearsalTestRehearsal+`}`),
		"POST " + rehearsalTestPrefix + "/" + rehearsalTestID + "/cancel": jsonRehearsalAnswer(http.StatusAccepted,
			`{"rehearsal":`+rehearsalTestRehearsal+`}`),
		rehearsalReportRoute(false): jsonRehearsalAnswer(http.StatusOK, `{"report":{"verdict":"passed","hops":[]}}`),
		rehearsalReportRoute(true): {status: http.StatusOK, contentType: "text/markdown; charset=utf-8",
			body: "# Upgrade rehearsal report\n\nVerdict: passed"},
	}}
	server := httptest.NewServer(http.HandlerFunc(platform.serve))
	t.Cleanup(server.Close)
	setMockClient(t, client.New("test-token", server.URL))
	return platform
}

// set replaces the answer of one route, keyed "METHOD path" (with
// "?format=markdown" for the report page).
func (platform *fakeRehearsalPlatform) set(route string, answer fakeRehearsalAnswer) {
	platform.mutex.Lock()
	defer platform.mutex.Unlock()
	platform.answers[route] = answer
}

// refuse makes one route answer the status with the platform's detail.
func (platform *fakeRehearsalPlatform) refuse(route string, status int, detail string) {
	body, _ := json.Marshal(map[string]string{"detail": detail})
	platform.set(route, jsonRehearsalAnswer(status, string(body)))
}

// serve answers one request and records it.
func (platform *fakeRehearsalPlatform) serve(writer http.ResponseWriter, request *http.Request) {
	platform.mutex.Lock()
	defer platform.mutex.Unlock()
	platform.requests = append(platform.requests, request.Method+" "+request.URL.RequestURI())
	route := request.Method + " " + request.URL.Path
	if request.URL.Query().Get("format") == "markdown" {
		route += "?format=markdown"
	}
	if request.Method == http.MethodPost && request.URL.Path == rehearsalTestPrefix {
		var startBody map[string]string
		_ = json.NewDecoder(request.Body).Decode(&startBody)
		platform.startBodies = append(platform.startBodies, startBody)
	}
	answer, known := platform.answers[route]
	if !known {
		answer = jsonRehearsalAnswer(http.StatusNotFound, `{"detail":"Not Found"}`)
	}
	writer.Header().Set("Content-Type", answer.contentType)
	writer.WriteHeader(answer.status)
	_, _ = io.WriteString(writer, answer.body)
}

// sent reports the requests the platform was sent, in order.
func (platform *fakeRehearsalPlatform) sent() []string {
	platform.mutex.Lock()
	defer platform.mutex.Unlock()
	return append([]string(nil), platform.requests...)
}

// starts reports the bodies of the start requests the platform was sent.
func (platform *fakeRehearsalPlatform) starts() []map[string]string {
	platform.mutex.Lock()
	defer platform.mutex.Unlock()
	return append([]map[string]string(nil), platform.startBodies...)
}

// runUpgradeRehearsalCommand runs `ankra cluster upgrade <arguments>`, on a
// terminal or not, with input on stdin, and returns stdout and stderr apart.
func runUpgradeRehearsalCommand(t *testing.T, interactive bool, input string, arguments ...string) (string, string, error) {
	t.Helper()
	previous := promptIsInteractive
	promptIsInteractive = func(io.Reader) bool { return interactive }
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(stderr)
	rootCmd.SetIn(strings.NewReader(input))
	rootCmd.SetArgs(append([]string{"cluster", "upgrade"}, arguments...))
	defer func() {
		promptIsInteractive = previous
		rootCmd.SetIn(nil)
		resetTreeFlags(t, clusterUpgradeCmd, clusterUpgradeRehearseCmd, clusterUpgradeRehearsalsCmd,
			clusterUpgradeRehearsalGetCmd, clusterUpgradeRehearsalReportCmd, clusterUpgradeRehearsalCancelCmd)
	}()
	runError := rootCmd.Execute()
	return stdout.String(), stderr.String(), runError
}

func TestUpgradeRehearseShowsTheEstimateAndStartsOnlyOnceConfirmed(t *testing.T) {
	platform := newFakeRehearsalPlatform(t)
	stdout, stderr, runError := runUpgradeRehearsalCommand(t, true, "y\n",
		"rehearse", rehearsalTestClusterID, "v1.34.2", "--reason", " before the window ")
	if runError != nil {
		t.Fatalf("a confirmed start succeeds: %v\n%s", runError, stderr)
	}
	for _, want := range []string{"v1.33.6+k3s1 -> v1.34.2+k3s1", "Twin servers:     6", "EUR 16.07",
		"not charged", "Torn down after:  3.0 hours", "Start the rehearsal? [y/N]"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("the estimate and prompt must carry %q:\n%s", want, stderr)
		}
	}
	sent := platform.sent()
	if len(sent) != 2 || sent[0] != "GET "+rehearsalTestPrefix+"/estimate?target_version=v1.34.2" ||
		sent[1] != "POST "+rehearsalTestPrefix {
		t.Fatalf("the estimate, then the start: %v", sent)
	}
	starts := platform.starts()
	if len(starts) != 1 || starts[0]["target_version"] != "v1.34.2" || starts[0]["consent_reason"] != "before the window" {
		t.Fatalf("the start must carry the target and the trimmed reason: %v", starts)
	}
	if !strings.Contains(stdout, rehearsalTestID) || !strings.Contains(stdout, "ankra cluster upgrade rehearsals get") {
		t.Fatalf("the start must say how to follow it:\n%s", stdout)
	}
}

func TestUpgradeRehearseDeclinedStartsNothingAndExitsFour(t *testing.T) {
	platform := newFakeRehearsalPlatform(t)
	_, _, runError := runUpgradeRehearsalCommand(t, true, "n\n",
		"rehearse", rehearsalTestClusterID, "v1.34.2", "--reason", "before the window")
	if exitCodeFor(runError) != exitCancelled || len(platform.starts()) != 0 {
		t.Fatalf("a declined start exits %d and starts nothing: %d %v, sent %v", exitCancelled,
			exitCodeFor(runError), runError, platform.sent())
	}
}

func TestUpgradeRehearseNeedsAReasonAndATerminalOrYes(t *testing.T) {
	platform := newFakeRehearsalPlatform(t)
	_, _, runError := runUpgradeRehearsalCommand(t, true, "y\n", "rehearse", rehearsalTestClusterID, "v1.34.2")
	if exitCodeFor(runError) != exitUsage || len(platform.sent()) != 0 || !strings.Contains(runError.Error(), "--reason") {
		t.Fatalf("a start without --reason is a usage error before any request: %v, sent %v", runError, platform.sent())
	}
	_, _, runError = runUpgradeRehearsalCommand(t, false, "",
		"rehearse", rehearsalTestClusterID, "v1.34.2", "--reason", "nightly")
	if exitCodeFor(runError) != exitUsage || len(platform.starts()) != 0 || !strings.Contains(runError.Error(), "--yes") {
		t.Fatalf("no terminal and no --yes must not start: %v, starts %v", runError, platform.starts())
	}
	_, _, runError = runUpgradeRehearsalCommand(t, false, "",
		"rehearse", rehearsalTestClusterID, "v1.34.2", "--reason", "nightly", "--yes")
	if runError != nil || len(platform.starts()) != 1 {
		t.Fatalf("--yes starts without a terminal: %v, starts %v", runError, platform.starts())
	}
}

func TestUpgradeRehearseEstimateOnlyStartsNothingAndPrintsTheEstimateAlone(t *testing.T) {
	platform := newFakeRehearsalPlatform(t)
	stdout, _, runError := runUpgradeRehearsalCommand(t, false, "",
		"rehearse", rehearsalTestClusterID, "v1.34", "--estimate-only", "-o", "json")
	if runError != nil || len(platform.starts()) != 0 {
		t.Fatalf("--estimate-only starts nothing: %v, sent %v", runError, platform.sent())
	}
	var decoded struct {
		Estimate struct {
			Servers       int    `json:"servers"`
			EstimateCents *int64 `json:"estimate_cents"`
		} `json:"estimate"`
	}
	if decodeError := json.Unmarshal([]byte(stdout), &decoded); decodeError != nil || decoded.Estimate.Servers != 6 ||
		decoded.Estimate.EstimateCents == nil || *decoded.Estimate.EstimateCents != 1607 {
		t.Fatalf("-o json prints the platform's estimate alone on stdout: %v\n%s", decodeError, stdout)
	}
}

func TestUpgradeRehearseShowsAnUnknownCostAsUnknownNotZero(t *testing.T) {
	platform := newFakeRehearsalPlatform(t)
	unpriced := strings.Replace(rehearsalTestEstimate, `"estimate_cents":1607`, `"estimate_cents":null`, 1)
	platform.set("GET "+rehearsalTestPrefix+"/estimate", jsonRehearsalAnswer(http.StatusOK, `{"estimate":`+unpriced+`}`))
	stdout, _, runError := runUpgradeRehearsalCommand(t, false, "", "rehearse", rehearsalTestClusterID, "v1.34.2", "--estimate-only")
	if runError != nil || !strings.Contains(stdout, "Cost to Ankra:    unknown") || strings.Contains(stdout, "EUR 0.00") {
		t.Fatalf("an estimate without a price reads unknown: %v\n%s", runError, stdout)
	}
}

func TestUpgradeRehearsalRefusalsExitWithTheirClass(t *testing.T) {
	cases := []struct {
		name     string
		route    string
		status   int
		detail   string
		args     []string
		exitCode int
		mentions string
	}{
		{"rehearsals off for the organisation", "GET " + rehearsalTestPrefix + "/estimate", http.StatusNotFound, "Not Found",
			[]string{"rehearse", rehearsalTestClusterID, "v1.34.2", "--estimate-only"}, exitNotFound, "not enabled"},
		{"a cluster the caller cannot see", "GET " + rehearsalTestPrefix + "/estimate", http.StatusNotFound, "Cluster not found",
			[]string{"rehearse", rehearsalTestClusterID, "v1.34.2", "--estimate-only"}, exitNotFound, "Cluster not found"},
		{"a target the platform refuses", "GET " + rehearsalTestPrefix + "/estimate", http.StatusConflict,
			"A rehearsal twin cannot itself be rehearsed",
			[]string{"rehearse", rehearsalTestClusterID, "v1.34.2", "--estimate-only"}, exitBlocked, "cannot itself be rehearsed"},
		{"a rehearsal already in progress", "POST " + rehearsalTestPrefix, http.StatusConflict,
			"This cluster already has an upgrade rehearsal in progress",
			[]string{"rehearse", rehearsalTestClusterID, "v1.34.2", "--reason", "x", "--yes"}, exitBlocked, "in progress"},
		{"a caller who cannot consent", "POST " + rehearsalTestPrefix, http.StatusForbidden,
			"An upgrade rehearsal must be started by a member of the organisation",
			[]string{"rehearse", rehearsalTestClusterID, "v1.34.2", "--reason", "x", "--yes"}, exitForbidden, "member"},
		{"rehearsals unavailable", "POST " + rehearsalTestPrefix, http.StatusServiceUnavailable,
			"Upgrade rehearsals are not available right now",
			[]string{"rehearse", rehearsalTestClusterID, "v1.34.2", "--reason", "x", "--yes"}, exitError, "not available right now"},
		{"a report not written yet", rehearsalReportRoute(true), http.StatusConflict, upgradeRehearsalReportNotReadyDetail,
			[]string{"rehearsals", "report", rehearsalTestClusterID, rehearsalTestID}, exitWaiting, "still running"},
		{"an unknown rehearsal", "GET " + rehearsalTestPrefix + "/" + rehearsalTestID, http.StatusNotFound,
			"Upgrade rehearsal not found",
			[]string{"rehearsals", "get", rehearsalTestClusterID, rehearsalTestID}, exitNotFound, "Upgrade rehearsal not found"},
		{"a cancel after the end", "POST " + rehearsalTestPrefix + "/" + rehearsalTestID + "/cancel", http.StatusConflict,
			"Upgrade rehearsal is not in progress",
			[]string{"rehearsals", "cancel", rehearsalTestClusterID, rehearsalTestID, "--yes"}, exitError, "not in progress"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			platform := newFakeRehearsalPlatform(t)
			platform.refuse(testCase.route, testCase.status, testCase.detail)
			_, _, runError := runUpgradeRehearsalCommand(t, false, "", testCase.args...)
			if exitCodeFor(runError) != testCase.exitCode || runError == nil || !strings.Contains(runError.Error(), testCase.mentions) {
				t.Fatalf("exit %d (%v), want %d mentioning %q", exitCodeFor(runError), runError, testCase.exitCode, testCase.mentions)
			}
		})
	}
}

func TestUpgradeRehearsalsMissingPermissionExitsSeven(t *testing.T) {
	platform := newFakeRehearsalPlatform(t)
	platform.set("GET "+rehearsalTestPrefix, jsonRehearsalAnswer(http.StatusForbidden,
		`{"detail":"permission_denied","permission":"clusters.read"}`))
	_, _, runError := runUpgradeRehearsalCommand(t, false, "", "rehearsals", rehearsalTestClusterID)
	if exitCodeFor(runError) != exitForbidden {
		t.Fatalf("a missing permission exits %d: %d (%v)", exitForbidden, exitCodeFor(runError), runError)
	}
}

func TestUpgradeRehearsalsListsAndSaysWhenOlderOnesWereLeftOut(t *testing.T) {
	newFakeRehearsalPlatform(t)
	stdout, _, runError := runUpgradeRehearsalCommand(t, false, "", "rehearsals", rehearsalTestClusterID)
	if runError != nil || !strings.Contains(stdout, rehearsalTestID) || !strings.Contains(stdout, "v1.34.2+k3s1") ||
		!strings.Contains(stdout, "older rehearsals were left out") {
		t.Fatalf("the list names each rehearsal and its truncation: %v\n%s", runError, stdout)
	}
	stdout, _, runError = runUpgradeRehearsalCommand(t, false, "", "rehearsals", "get", rehearsalTestClusterID, rehearsalTestID)
	if runError != nil || !strings.Contains(stdout, "running (hop)") || !strings.Contains(stdout, "no report yet") {
		t.Fatalf("one rehearsal shows its status and that it has no report yet: %v\n%s", runError, stdout)
	}
}

func TestUpgradeRehearsalReportPrintsThePageOrTheRecord(t *testing.T) {
	platform := newFakeRehearsalPlatform(t)
	stdout, _, runError := runUpgradeRehearsalCommand(t, false, "", "rehearsals", "report", rehearsalTestClusterID, rehearsalTestID)
	if runError != nil || stdout != "# Upgrade rehearsal report\n\nVerdict: passed\n" {
		t.Fatalf("the default report is the page, ending in a newline: %v %q", runError, stdout)
	}
	stdout, _, runError = runUpgradeRehearsalCommand(t, false, "", "rehearsals", "report", rehearsalTestClusterID, rehearsalTestID,
		"-o", "json")
	if runError != nil || !strings.Contains(strings.ReplaceAll(stdout, " ", ""), `"verdict":"passed"`) {
		t.Fatalf("-o json is the record: %v %q", runError, stdout)
	}
	sent := platform.sent()
	if len(sent) != 2 || !strings.HasSuffix(sent[0], "/report?format=markdown") || !strings.HasSuffix(sent[1], "/report") {
		t.Fatalf("the page, then the record: %v", sent)
	}
}

func TestUpgradeRehearsalCancelAsksFirst(t *testing.T) {
	platform := newFakeRehearsalPlatform(t)
	_, _, runError := runUpgradeRehearsalCommand(t, true, "n\n", "rehearsals", "cancel", rehearsalTestClusterID, rehearsalTestID)
	if exitCodeFor(runError) != exitCancelled || len(platform.sent()) != 0 {
		t.Fatalf("a declined cancel exits %d and sends nothing: %v %v", exitCancelled, runError, platform.sent())
	}
	_, _, runError = runUpgradeRehearsalCommand(t, false, "", "rehearsals", "cancel", rehearsalTestClusterID, rehearsalTestID)
	if exitCodeFor(runError) != exitUsage || len(platform.sent()) != 0 {
		t.Fatalf("no terminal and no --yes must not cancel: %v %v", runError, platform.sent())
	}
	stdout, _, runError := runUpgradeRehearsalCommand(t, true, "y\n", "rehearsals", "cancel", rehearsalTestClusterID, rehearsalTestID)
	if runError != nil || !strings.Contains(stdout, "recorded") ||
		len(platform.sent()) != 1 || platform.sent()[0] != "POST "+rehearsalTestPrefix+"/"+rehearsalTestID+"/cancel" {
		t.Fatalf("a confirmed cancel: %v %v\n%s", runError, platform.sent(), stdout)
	}
}
