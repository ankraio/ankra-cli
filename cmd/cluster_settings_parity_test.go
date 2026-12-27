package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	clusterSettingsPrefix  = "/api/v1/org/clusters/" + testClusterID
	importedClusterPrefix  = "/api/v1/org/clusters/imported/" + testClusterID
	argocdPreflightPath    = importedClusterPrefix + "/decommission-argocd/preflight"
	argocdScanPath         = argocdPreflightPath + "/scan"
	argocdDecommissionPath = importedClusterPrefix + "/decommission-argocd"
	contextRepositoryID    = "0b7c4d11-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
)

func fastArgocdScanPolling(t *testing.T) {
	t.Helper()
	previous := argocdScanPollInterval
	argocdScanPollInterval = time.Millisecond
	t.Cleanup(func() { argocdScanPollInterval = previous })
}

func TestClusterLabelCommands(t *testing.T) {
	path := clusterSettingsPrefix + "/labels"
	answer := `{"cluster_id":"c1","labels":{"tier":"gold","team":"payments"},"environment":"production","reserved_keys":["environment"]}`
	recorder := newClusterParityServer(t, map[string]string{"GET " + path: answer, "PATCH " + path: answer})

	stdout, _, runError := runClusterParityCommand(t, "cluster", "label", "list")
	if runError != nil {
		t.Fatalf("list failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"Environment: production", "tier", "gold", "team", "payments"})

	if _, _, runError = runClusterParityCommand(t, "cluster", "label", "set", "tier=gold", "note=a=b", "empty="); runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	if _, _, runError = runClusterParityCommand(t, "cluster", "label", "rm", "old"); runError != nil {
		t.Fatalf("rm failed: %v", runError)
	}
	requests := recorder.seen()
	if len(requests) != 3 {
		t.Fatalf("expected three requests, got %+v", requests)
	}
	set, _ := requests[1].body["set"].(map[string]any)
	if set["tier"] != "gold" || set["note"] != "a=b" || set["empty"] != "" || requests[1].body["remove"] != nil {
		t.Fatalf("unexpected set body: %+v", requests[1].body)
	}
	removed, _ := requests[2].body["remove"].([]any)
	if len(removed) != 1 || removed[0] != "old" || requests[2].body["set"] != nil {
		t.Fatalf("unexpected rm body: %+v", requests[2].body)
	}
}

func TestClusterLabelRefusals(t *testing.T) {
	path := clusterSettingsPrefix + "/labels"
	recorder := newClusterParityServer(t, map[string]string{"PATCH " + path: `{"detail":"the label key environment is reserved"}`})
	recorder.statuses["PATCH "+path] = http.StatusUnprocessableEntity
	for _, arguments := range [][]string{
		{"set", "tier"}, {"set", "=gold"}, {"set", "tier=a", "tier=b"}, {"rm", "tier=gold"},
	} {
		_, _, runError := runClusterParityCommand(t, append([]string{"cluster", "label"}, arguments...)...)
		requireExitCode(t, runError, exitUsage)
	}
	if len(recorder.seen()) != 0 {
		t.Fatalf("a usage error must send nothing: %+v", recorder.seen())
	}
	_, _, runError := runClusterParityCommand(t, "cluster", "label", "set", "environment=prod")
	if runError == nil || !strings.Contains(runError.Error(), "reserved") {
		t.Fatalf("the platform's refusal must reach the user, got %v", runError)
	}
}

const archiveClusterListing = `{"result":[{"id":"` + testClusterID + `","name":"demo","kind":"hetzner","organisation_id":"org-acme"}],"pagination":{"total_pages":1,"page":1,"page_size":1}}`

func TestClusterArchiveAndUnarchive(t *testing.T) {
	path := importedClusterPrefix + "/archive"
	recorder := newClusterParityServer(t, map[string]string{
		"GET /api/v1/clusters":         archiveClusterListing,
		"GET /api/v1/org/organisation": `[{"organisation_id":"org-acme","name":"Acme"}]`,
		"PATCH " + path:                `{"archived_at":"2026-12-26T10:00:00Z"}`,
	})
	stdout, _, runError := runClusterParityCommand(t, "cluster", "archive", "--yes")
	if runError != nil {
		t.Fatalf("archive failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"archived since 2026-12-26T10:00:00Z", "ankra cluster unarchive"})

	recorder.responses["PATCH "+path] = `{"archived_at":null}`
	stdout, _, runError = runClusterParityCommand(t, "cluster", "unarchive")
	if runError != nil || !strings.Contains(stdout, "is not archived") {
		t.Fatalf("unarchive failed: %v %q", runError, stdout)
	}
	requests := requestsWithMethod(recorder, http.MethodPatch)
	if len(requests) != 2 || requests[0].body["archived"] != true || requests[1].body["archived"] != false {
		t.Fatalf("unexpected requests: %+v", requests)
	}

	recorder.responses["PATCH "+path] = `{"detail":"The cluster is being created"}`
	recorder.statuses["PATCH "+path] = http.StatusConflict
	_, _, runError = runClusterParityCommand(t, "cluster", "archive", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "being created") {
		t.Fatalf("a refusal must be an error, got %v", runError)
	}
}

func TestClusterArchiveAsksAndSaysWhatStops(t *testing.T) {
	path := importedClusterPrefix + "/archive"
	recorder := newClusterParityServer(t, map[string]string{
		"GET /api/v1/clusters":         archiveClusterListing,
		"GET /api/v1/org/organisation": `[{"organisation_id":"org-acme","name":"Acme"}]`,
		"PATCH " + path:                `{"archived_at":"2026-12-26T10:00:00Z"}`,
	})
	effects := []string{"cluster 'demo'", `organisation "Acme" (org-acme)`, "scheduled backups", "missed backups", "alerts on the state of the cluster", "service storage no longer grows"}
	promptsNotInteractive(t)
	_, _, runError := runClusterParityCommand(t, "cluster", "archive")
	requireExitCode(t, runError, exitUsage)
	assertContainsAll(t, runError.Error(), effects)

	promptIsInteractive = func(io.Reader) bool { return true }
	_, stderr, runError := runClusterParityCommand(t, "cluster", "archive")
	requireExitCode(t, runError, exitCancelled)
	assertContainsAll(t, stderr, effects)
	if sent := requestsWithMethod(recorder, http.MethodPatch); len(sent) != 0 {
		t.Fatalf("an archive nobody confirmed was sent: %+v", sent)
	}
}

func requestsWithMethod(recorder *clusterParityServer, method string) []clusterParityRequest {
	matching := []clusterParityRequest{}
	for _, request := range recorder.seen() {
		if request.method == method {
			matching = append(matching, request)
		}
	}
	return matching
}

func argocdPreflightAnswer(blockers string, warnings string, scanStatus string) string {
	return `{"cluster_id":"c1","addons_on_argocd":[{"addon_name":"grafana","current_engine":"argo_cd","namespace":"monitoring","chart_version":"8.1.0","is_migratable":true}],` +
		`"blockers":` + blockers + `,"warnings":` + warnings + `,"foreign_application_count":0,` +
		`"last_scan_execution":{"execution_id":"scan-1","status":"` + scanStatus + `"}}`
}

func TestArgocdDecommissionScansThenConfirmsThenMoves(t *testing.T) {
	fastArgocdScanPolling(t)
	recorder := newClusterParityServer(t, map[string]string{
		"POST " + argocdScanPath:         `{"execution_id":"scan-1","step_id":"s1"}`,
		"GET " + argocdPreflightPath:     argocdPreflightAnswer(`[]`, `[]`, "success"),
		"POST " + argocdDecommissionPath: `{"execution_id":"move-1","addon_migrations":[{"addon_name":"grafana","addon_resource_id":"r1","step_id":"s2"}]}`,
	})
	stdout, stderr, runError := runClusterParityCommand(t, "cluster", "argocd", "decommission", "--yes")
	if runError != nil {
		t.Fatalf("decommission failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"Moving 1 add-on", "move-1", "grafana", "ankra cluster operations list move-1 --watch"})
	assertContainsAll(t, stderr, []string{"Scanning", "8.1.0"})
	requests := recorder.seen()
	if len(requests) != 3 || requests[0].path != argocdScanPath || requests[1].path != argocdPreflightPath ||
		requests[2].path != argocdDecommissionPath || requests[2].body["allow_warnings"] != false {
		t.Fatalf("the scan and the preflight must come before the move: %+v", requests)
	}
}

func TestArgocdDecommissionHoldsBeforeTheMove(t *testing.T) {
	fastArgocdScanPolling(t)
	promptsNotInteractive(t)
	for name, scenario := range map[string]struct {
		preflight string
		arguments []string
		exitCode  int
		message   string
	}{
		"blocked":       {argocdPreflightAnswer(`[{"kind":"foreign_applications","message":"2 applications are not Ankra's"}]`, `[]`, "success"), []string{"--yes"}, exitBlocked, "nothing was changed"},
		"warnings":      {argocdPreflightAnswer(`[]`, `["grafana has local changes"]`, "success"), []string{"--yes"}, exitBlocked, "--allow-warnings"},
		"failed scan":   {argocdPreflightAnswer(`[]`, `[]`, "failed"), []string{"--yes"}, exitError, "ended as failed"},
		"running scan":  {argocdPreflightAnswer(`[]`, `[]`, "running"), []string{"--yes", "--scan-timeout", "5ms"}, exitWaitTimeout, "--scan-timeout"},
		"count unknown": {strings.Replace(argocdPreflightAnswer(`[]`, `[]`, "success"), `"foreign_application_count":0`, `"foreign_application_count":null`, 1), []string{"--yes"}, exitBlocked, "nothing was changed"},
		"unconfirmed":   {argocdPreflightAnswer(`[]`, `[]`, "success"), nil, exitUsage, "--yes"},
		"wrong timeout": {argocdPreflightAnswer(`[]`, `[]`, "success"), []string{"--scan-timeout", "0s"}, exitUsage, "--scan-timeout"},
	} {
		t.Run(name, func(t *testing.T) {
			recorder := newClusterParityServer(t, map[string]string{
				"POST " + argocdScanPath:     `{"execution_id":"scan-1","step_id":"s1"}`,
				"GET " + argocdPreflightPath: scenario.preflight,
			})
			_, _, runError := runClusterParityCommand(t, append([]string{"cluster", "argocd", "decommission"}, scenario.arguments...)...)
			requireExitCode(t, runError, scenario.exitCode)
			if !strings.Contains(runError.Error(), scenario.message) {
				t.Fatalf("expected %q in %v", scenario.message, runError)
			}
			for _, request := range recorder.seen() {
				if request.path == argocdDecommissionPath {
					t.Fatal("the move must not be requested")
				}
			}
		})
	}
}

func TestArgocdDecommissionDeclinedSendsNothing(t *testing.T) {
	fastArgocdScanPolling(t)
	previous := promptIsInteractive
	promptIsInteractive = func(io.Reader) bool { return true }
	t.Cleanup(func() { promptIsInteractive = previous })
	recorder := newClusterParityServer(t, map[string]string{
		"POST " + argocdScanPath:     `{"sandbox":true,"foreign_count":0}`,
		"GET " + argocdPreflightPath: argocdPreflightAnswer(`[]`, `[]`, "running"),
	})
	_, stderr, runError := runClusterParityCommand(t, "cluster", "argocd", "decommission")
	requireExitCode(t, runError, exitCancelled)
	assertContainsAll(t, stderr, []string{"no command that moves them back", "[y/N]"})
	if len(recorder.seen()) != 2 {
		t.Fatalf("a declined move must not be requested: %+v", recorder.seen())
	}
}

func TestArgocdDecommissionNeverTrustsAnotherScan(t *testing.T) {
	fastArgocdScanPolling(t)
	recorder := newClusterParityServer(t, map[string]string{
		"POST " + argocdScanPath:     `{"detail":"A scan is already running"}`,
		"GET " + argocdPreflightPath: argocdPreflightAnswer(`[]`, `[]`, "success"),
	})
	recorder.statuses["POST "+argocdScanPath] = http.StatusConflict
	_, _, runError := runClusterParityCommand(t, "cluster", "argocd", "decommission", "--yes", "--scan-timeout", "20ms")
	requireExitCode(t, runError, exitWaitTimeout)
	assertContainsAll(t, runError.Error(), []string{"A scan is already running", "nothing was changed"})
	starts := 0
	for _, request := range recorder.seen() {
		if request.path != argocdScanPath {
			t.Fatalf("an earlier scan's result must not be read as this one's: %+v", request)
		}
		starts++
	}
	if starts < 2 {
		t.Fatalf("a busy scan must be tried again, got %d tries", starts)
	}
}

func TestArgocdDecommissionWaitsForItsOwnScan(t *testing.T) {
	fastArgocdScanPolling(t)
	recorder := newClusterParityServer(t, map[string]string{
		"POST " + argocdScanPath:     `{"execution_id":"scan-2","step_id":"s1"}`,
		"GET " + argocdPreflightPath: argocdPreflightAnswer(`[]`, `[]`, "success"),
	})
	_, _, runError := runClusterParityCommand(t, "cluster", "argocd", "decommission", "--yes", "--scan-timeout", "20ms")
	requireExitCode(t, runError, exitWaitTimeout)
	for _, request := range recorder.seen() {
		if request.path == argocdDecommissionPath {
			t.Fatal("the move must not start on the result of scan-1 while scan-2 has none")
		}
	}
}

func TestArgocdDecommissionReportsThePlatformsRefusal(t *testing.T) {
	fastArgocdScanPolling(t)
	recorder := newClusterParityServer(t, map[string]string{
		"POST " + argocdScanPath:         `{"execution_id":"scan-1","step_id":"s1"}`,
		"GET " + argocdPreflightPath:     argocdPreflightAnswer(`[]`, `["w"]`, "success"),
		"POST " + argocdDecommissionPath: `{"detail":{"message":"Preflight blocked","blockers":[{"kind":"addon","message":"grafana is being deployed","addon_resource_id":null}]}}`,
	})
	recorder.statuses["POST "+argocdDecommissionPath] = http.StatusBadRequest
	_, _, runError := runClusterParityCommand(t, "cluster", "argocd", "decommission", "--yes", "--allow-warnings")
	requireExitCode(t, runError, exitBlocked)
	assertContainsAll(t, runError.Error(), []string{"Preflight blocked", "grafana is being deployed"})
	requests := recorder.seen()
	if requests[len(requests)-1].body["allow_warnings"] != true {
		t.Fatalf("--allow-warnings must reach the platform: %+v", requests)
	}
}

func TestArgocdPreflightScanAndEngine(t *testing.T) {
	enginePath := importedClusterPrefix + "/default-deployment-engine"
	recorder := newClusterParityServer(t, map[string]string{
		"POST " + argocdScanPath:     `{"execution_id":"scan-1","step_id":"s1"}`,
		"GET " + argocdPreflightPath: argocdPreflightAnswer(`[{"kind":"x","message":"stop here"}]`, `["careful"]`, "success"),
		"PUT " + enginePath:          `{"cluster_id":"c1","default_deployment_engine":"ankra_native"}`,
	})
	stdout, _, runError := runClusterParityCommand(t, "cluster", "argocd", "preflight")
	if runError != nil {
		t.Fatalf("preflight failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"grafana", "Blocker: stop here", "Warning: careful", "did not create: 0"})
	stdout, _, runError = runClusterParityCommand(t, "cluster", "argocd", "scan")
	if runError != nil || !strings.Contains(stdout, "scan-1") {
		t.Fatalf("scan failed: %v %q", runError, stdout)
	}
	stdout, _, runError = runClusterParityCommand(t, "cluster", "argocd", "set-default-engine", "ankra_native", "--yes")
	if runError != nil || !strings.Contains(stdout, "deploy with ankra_native") {
		t.Fatalf("set-default-engine failed: %v %q", runError, stdout)
	}
	_, _, runError = runClusterParityCommand(t, "cluster", "argocd", "set-default-engine", "flux", "--yes")
	requireExitCode(t, runError, exitUsage)

	recorder.responses["PUT "+enginePath] = `{"detail":{"message":"Add-ons still run on ArgoCD","blockers":["grafana"]}}`
	recorder.statuses["PUT "+enginePath] = http.StatusConflict
	_, _, runError = runClusterParityCommand(t, "cluster", "argocd", "set-default-engine", "ankra_native", "--yes")
	requireExitCode(t, runError, exitBlocked)
	assertContainsAll(t, runError.Error(), []string{"Add-ons still run on ArgoCD", "grafana"})

	recorder.responses["GET "+argocdPreflightPath] = `{"detail":"This read has no /api/v1 route of its own"}`
	recorder.statuses["GET "+argocdPreflightPath] = http.StatusForbidden
	_, _, runError = runClusterParityCommand(t, "cluster", "argocd", "preflight")
	requireExitCode(t, runError, exitForbidden)
}

func TestClusterAIInsightsList(t *testing.T) {
	path := "/api/v1/clusters/" + testClusterID + "/ai-insights"
	recorder := newClusterParityServer(t, map[string]string{
		"GET " + path: `{"items":[{"id":"i1","title":"Pod \u200bcrashloops","severity":"critical","status":"open","recurrence_count":3,"last_seen_at":"2026-12-26T10:00:00Z","affected_resources":[],"namespace":"payments","root_cause_summary":"out of memory","issue_id":"n1"}],"total":1,"page":1,"page_size":25,"total_pages":1}`,
	})
	stdout, _, runError := runClusterParityCommand(t, "cluster", "ai-insights", "list", "--severity", "critical", "--namespace", "payments")
	if runError != nil {
		t.Fatalf("list failed: %v", runError)
	}
	request := requireOneClusterParityRequest(t, recorder, http.MethodGet, path)
	assertContainsAll(t, request.query, []string{"severity=critical", "namespace=payments", "page=1", "page_size=25"})
	assertContainsAll(t, stdout, []string{"Pod crashloops", "payments", "1 in total"})

	stdout, _, runError = runClusterParityCommand(t, "cluster", "ai-insights", "list", "-o", "json")
	var decoded map[string]any
	if runError != nil || json.Unmarshal([]byte(stdout), &decoded) != nil || !strings.Contains(stdout, `"issue_id"`) {
		t.Fatalf("-o json must carry the platform's whole answer: %v %q", runError, stdout)
	}
	recorder.responses["GET "+path] = `{"items":[],"total":0,"page":1,"page_size":25,"total_pages":0}`
	stdout, _, runError = runClusterParityCommand(t, "cluster", "ai-insights", "list")
	if runError != nil || !strings.Contains(stdout, "No AI insights to show") {
		t.Fatalf("an empty list must say so: %v %q", runError, stdout)
	}
	recorder.responses["GET "+path] = `{"items":[],"total":7,"page":9,"page_size":25,"total_pages":1}`
	stdout, _, runError = runClusterParityCommand(t, "cluster", "ai-insights", "list", "--page", "9")
	if runError != nil || !strings.Contains(stdout, "Page 9 is past the end") || !strings.Contains(stdout, "7 AI insights") {
		t.Fatalf("a page past the end must not say there are none: %v %q", runError, stdout)
	}
	_, _, runError = runClusterParityCommand(t, "cluster", "ai-insights", "list", "--page", "0")
	requireExitCode(t, runError, exitUsage)
}

func TestClusterAIInsightsSet(t *testing.T) {
	path := importedClusterPrefix + "/ai-insights/settings"
	recorder := newClusterParityServer(t, map[string]string{
		"PATCH " + path: `{"ai_insights_enabled":false,"ai_insights_paused_until":null,"settled_insights":2}`,
	})
	promptsNotInteractive(t)
	for _, arguments := range [][]string{
		{}, {"--pause-for", "-1h"}, {"--pause-until", "tomorrow"}, {"--settle-open"},
		{"--enabled=false", "--settle-open"}, {"--resume", "--pause-for", "1h"},
	} {
		_, _, runError := runClusterParityCommand(t, append([]string{"cluster", "ai-insights", "set"}, arguments...)...)
		requireExitCode(t, runError, exitUsage)
	}
	if len(recorder.seen()) != 0 {
		t.Fatalf("a usage error must send nothing: %+v", recorder.seen())
	}
	stdout, _, runError := runClusterParityCommand(t, "cluster", "ai-insights", "set", "--enabled=false", "--settle-open", "--yes")
	if runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"disabled", "Dismissed open insights: 2"})
	if _, _, runError = runClusterParityCommand(t, "cluster", "ai-insights", "set", "--resume"); runError != nil {
		t.Fatalf("resume failed: %v", runError)
	}
	if _, _, runError = runClusterParityCommand(t, "cluster", "ai-insights", "set", "--pause-until", "2027-01-10T08:00:00Z"); runError != nil {
		t.Fatalf("pause failed: %v", runError)
	}
	requests := recorder.seen()
	if requests[0].body["ai_insights_enabled"] != false || requests[0].body["settle_open_insights"] != true {
		t.Fatalf("unexpected body: %+v", requests[0].body)
	}
	pausedUntil, isSent := requests[1].body["ai_insights_paused_until"]
	if _, hasEnabled := requests[1].body["ai_insights_enabled"]; !isSent || pausedUntil != nil || hasEnabled {
		t.Fatalf("a resume must send an explicit null and leave the switch alone: %+v", requests[1].body)
	}
	if requests[2].body["ai_insights_paused_until"] != "2027-01-10T08:00:00Z" {
		t.Fatalf("unexpected pause body: %+v", requests[2].body)
	}
}

func TestClusterContextRepositories(t *testing.T) {
	path := clusterSettingsPrefix + "/context-repos"
	item := `{"id":"` + contextRepositoryID + `","provider":"github","repo_owner":"acme","repo_name":"payments","branch":null,"note":"checkout"}`
	recorder := newClusterParityServer(t, map[string]string{
		"GET " + path:  `{"items":[` + item + `]}`,
		"POST " + path: item,
		"PATCH " + path + "/" + contextRepositoryID:  item,
		"DELETE " + path + "/" + contextRepositoryID: ``,
	})
	recorder.statuses["DELETE "+path+"/"+contextRepositoryID] = http.StatusNoContent
	stdout, _, runError := runClusterParityCommand(t, "cluster", "context-repos", "list")
	if runError != nil {
		t.Fatalf("list failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{contextRepositoryID, "acme/payments", "default branch", "checkout"})
	if _, _, runError = runClusterParityCommand(t, "cluster", "context-repos", "add", "acme/payments", "--note", "checkout"); runError != nil {
		t.Fatalf("add failed: %v", runError)
	}
	if _, _, runError = runClusterParityCommand(t, "cluster", "context-repos", "update", contextRepositoryID, "--note", ""); runError != nil {
		t.Fatalf("update failed: %v", runError)
	}
	if _, _, runError = runClusterParityCommand(t, "cluster", "context-repos", "remove", contextRepositoryID); runError != nil {
		t.Fatalf("remove failed: %v", runError)
	}
	requests := recorder.seen()
	if len(requests) != 4 || requests[1].body["repo_owner"] != "acme" || requests[1].body["repo_name"] != "payments" || requests[1].body["provider"] != "github" {
		t.Fatalf("unexpected requests: %+v", requests)
	}
	note, isNoteSent := requests[2].body["note"]
	if _, isBranchSent := requests[2].body["branch"]; !isNoteSent || note != nil || isBranchSent {
		t.Fatalf("an empty --note must clear it and leave the branch alone: %+v", requests[2].body)
	}
	for _, arguments := range [][]string{{"add", "acme"}, {"add", "a/b/c"}, {"update", contextRepositoryID}, {"update", "x", "--note", "n"}, {"remove", "payments"}} {
		_, _, runError = runClusterParityCommand(t, append([]string{"cluster", "context-repos"}, arguments...)...)
		requireExitCode(t, runError, exitUsage)
	}
	recorder.responses["GET "+path] = `{"items":[]}`
	stdout, _, runError = runClusterParityCommand(t, "cluster", "context-repos", "list")
	if runError != nil || !strings.Contains(stdout, "no context repositories") {
		t.Fatalf("an empty list must say so: %v %q", runError, stdout)
	}
}

func TestClusterSettingWritesWithoutAReadableAnswerAreNotFailures(t *testing.T) {
	fastArgocdScanPolling(t)
	repositories := clusterSettingsPrefix + "/context-repos"
	const listed = "Check with 'ankra cluster "
	for _, scenario := range []struct {
		route     string
		check     string
		arguments []string
	}{
		{"PATCH " + clusterSettingsPrefix + "/labels", listed + "label list", []string{"label", "set", "tier=gold"}},
		{"PATCH " + importedClusterPrefix + "/archive", listed + "list'", []string{"archive", "--yes"}},
		{"PATCH " + importedClusterPrefix + "/ai-insights/settings", "Setting it again is safe", []string{"ai-insights", "set", "--resume"}},
		{"PUT " + importedClusterPrefix + "/default-deployment-engine", "Setting it again is safe", []string{"argocd", "set-default-engine", "ankra_native", "--yes"}},
		{"POST " + argocdDecommissionPath, listed + "operations list", []string{"argocd", "decommission", "--yes"}},
		{"POST " + argocdScanPath, listed + "argocd preflight", []string{"argocd", "scan"}},
		{"POST " + repositories, listed + "context-repos list", []string{"context-repos", "add", "acme/payments"}},
		{"PATCH " + repositories + "/" + contextRepositoryID, listed + "context-repos list", []string{"context-repos", "update", contextRepositoryID, "--note", "n"}},
	} {
		for _, answer := range []string{"", `{}`} {
			recorder := newClusterParityServer(t, map[string]string{
				"GET /api/v1/clusters":         archiveClusterListing,
				"GET /api/v1/org/organisation": `[{"organisation_id":"org-acme","name":"Acme"}]`,
				"POST " + argocdScanPath:       `{"execution_id":"scan-1"}`,
				"GET " + argocdPreflightPath:   argocdPreflightAnswer(`[]`, `[]`, "success"),
			})
			recorder.responses[scenario.route] = answer
			stdout, _, runError := runClusterParityCommand(t, append([]string{"cluster"}, scenario.arguments...)...)
			requireExitCode(t, runError, exitError)
			assertContainsAll(t, runError.Error(), []string{"may or may not have been done", scenario.check})
			if stdout != "" {
				t.Fatalf("%v printed a result: %s", scenario.arguments, stdout)
			}
		}
	}

	recorder := newClusterParityServer(t, map[string]string{"DELETE " + repositories + "/" + contextRepositoryID: `<html>`})
	recorder.statuses["DELETE "+repositories+"/"+contextRepositoryID] = http.StatusBadGateway
	_, _, runError := runClusterParityCommand(t, "cluster", "context-repos", "remove", contextRepositoryID)
	requireExitCode(t, runError, exitError)
	assertContainsAll(t, runError.Error(), []string{"may or may not have been done", listed + "context-repos list"})
}

func TestArgocdPreflightReadInPartIsNotAnAllClear(t *testing.T) {
	fastArgocdScanPolling(t)
	recorder := newClusterParityServer(t, map[string]string{
		"POST " + argocdScanPath:     `{"execution_id":"scan-1"}`,
		"GET " + argocdPreflightPath: `{"foreign_application_count":0,"last_scan_execution":{"execution_id":"scan-1","status":"success"}}`,
	})
	stdout, _, runError := runClusterParityCommand(t, "cluster", "argocd", "preflight")
	requireExitCode(t, runError, exitError)
	if strings.Contains(stdout, "No add-on") {
		t.Fatalf("a preflight without its lists read as all clear: %s", stdout)
	}
	for _, scan := range []string{`{"execution_id":"scan-1"}`, `{}`} {
		recorder.responses["POST "+argocdScanPath] = scan
		if scan == `{}` {
			recorder.responses["GET "+argocdPreflightPath] = argocdPreflightAnswer(`[]`, `[]`, "success")
		}
		_, _, runError = runClusterParityCommand(t, "cluster", "argocd", "decommission", "--yes")
		requireExitCode(t, runError, exitError)
	}
	for _, request := range recorder.seen() {
		if request.path == argocdDecommissionPath {
			t.Fatal("the move must not start on an answer that says nothing")
		}
	}

	truncated := argocdPreflightAnswer(`[{"kind":"scan_truncated","message":"cut off"}]`, `[]`, "success")
	recorder.responses["GET "+argocdPreflightPath] = truncated
	stdout, _, runError = runClusterParityCommand(t, "cluster", "argocd", "preflight")
	if runError != nil || !strings.Contains(stdout, "at least 0") {
		t.Fatalf("a scan that was cut off read as complete: %v %s", runError, stdout)
	}
	recorder.responses["GET "+argocdPreflightPath] = strings.Replace(argocdPreflightAnswer(`[]`, `[]`, "failed"), `"foreign_application_count":0`, `"foreign_application_count":null`, 1)
	stdout, _, runError = runClusterParityCommand(t, "cluster", "argocd", "preflight")
	if runError != nil || !strings.Contains(stdout, "the last scan is failed") {
		t.Fatalf("a failed scan read as none: %v %s", runError, stdout)
	}
}
