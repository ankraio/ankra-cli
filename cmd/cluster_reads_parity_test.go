package cmd

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
)

const (
	readsImportedPrefix      = "/api/v1/org/clusters/imported/" + testClusterID
	githubCredentialPrefix   = "/api/v1/org/credentials/github/"
	githubCredentialID       = "0b7c4d21-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	githubTargetCredentialID = "0b7c4d22-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
)

func requireReadsExit(t *testing.T, runError error, expected int) {
	t.Helper()
	if runError == nil || exitCodeFor(runError) != expected {
		t.Fatalf("expected exit %d, got %v (exit %d)", expected, runError, exitCodeFor(runError))
	}
}

// runReadsCommand runs a command with this stdin. The flags of both trees the
// commands live in are reset around the run.
func runReadsCommand(t *testing.T, stdin string, arguments ...string) (string, string, error) {
	t.Helper()
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(stderr)
	rootCmd.SetIn(strings.NewReader(stdin))
	t.Cleanup(func() { rootCmd.SetIn(nil) })
	rootCmd.SetArgs(arguments)
	commands := clusterTreeCommands()
	for _, command := range credentialsCmd.Commands() {
		commands = append(commands, command)
		commands = append(commands, command.Commands()...)
	}
	resetTreeFlags(t, commands...)
	t.Cleanup(func() { resetTreeFlags(t, commands...) })
	runError := rootCmd.Execute()
	return stdout.String(), stderr.String(), runError
}

// requireUnknownOutcome wants a change whose answer said nothing to be neither
// a success nor a failure.
func requireUnknownOutcome(t *testing.T, stdout string, runError error, check string) {
	t.Helper()
	requireReadsExit(t, runError, exitError)
	assertContainsAll(t, runError.Error(), []string{"may or may not have been done", check})
	if stdout != "" {
		t.Fatalf("an unknown outcome printed a result: %s", stdout)
	}
}

func TestClusterOverviewCommand(t *testing.T) {
	path := readsImportedPrefix + "/overview/summary"
	recorder := newClusterParityServer(t, map[string]string{"GET " + path: `{
		"cluster_info":{"name":"prod","kubernetes_version":"v1.34.1","environment":"production"},
		"health_score":{"status":"degraded","score":71},
		"agent_status":{"is_online":false,"version":"3.1.0","upgrade_available":true,"latest_version":"3.2.0","last_checkin":"2026-12-26T09:00:00Z"},
		"git_status":{"connected":true,"repository_url":"https://github.com/acme/gitops","branch":"main"},
		"node_stats":{"total":4,"ready":3},"pod_stats":{"total":40,"running":37,"pending":2,"failed":1},
		"addon_stats":{"total":5,"healthy":4,"degraded":1},"ingress_stats":{"total":3,"with_tls":2},"namespace_count":9,
		"recent_operation":{"id":"op-1","name":"Update stack","status":"failed","created_at":null},
		"cache_info":{"staleness_seconds":-1},
		"setup_stopped":{"execution_id":"op-0","status":"failed","error_excerpt":"no capacity"},
		"credential_rejection":{"credential_name":"cloud","provider":"UpCloud","secret_name":"API token"},
		"top_addons":[{"name":"kept-in-json"}]}`})
	stdout, _, runError := runReadsCommand(t, "", "cluster", "overview")
	if runError != nil {
		t.Fatalf("overview failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{
		"production", "degraded (score 71)", "offline, version 3.1.0, 3.2.0 available, last seen 2026-12-26T09:00:00Z",
		"https://github.com/acme/gitops (main)", "3 ready of 4", "37 running of 40, 2 pending, 1 failed",
		"Update stack, failed (op-1)", "is not known", "setup stopped (failed) at operation op-0", "no capacity",
		"UpCloud refused credential 'cloud': replace its API token",
	})
	stdout, _, runError = runReadsCommand(t, "", "cluster", "overview", "-o", "json")
	if runError != nil || !strings.Contains(stdout, "kept-in-json") {
		t.Fatalf("-o json must print the whole answer: %v %s", runError, stdout)
	}
	recorder.responses["GET "+path] = `{"cluster_info":{"name":"prod"},"health_score":{"status":"unknown","score":0},"cache_info":{"staleness_seconds":-1}}`
	stdout, _, runError = runReadsCommand(t, "", "cluster", "overview")
	if runError != nil || strings.Contains(stdout, "score 0") || strings.Contains(stdout, "0 ready of 0") {
		t.Fatalf("a cluster never read showed zeros: %v %s", runError, stdout)
	}
	assertContainsAll(t, stdout, []string{"not known", "not read yet", "never"})
	recorder.responses["GET "+path] = `{"detail":"Permission denied"}`
	recorder.statuses["GET "+path] = http.StatusForbidden
	_, _, runError = runReadsCommand(t, "", "cluster", "overview")
	requireReadsExit(t, runError, exitForbidden)
}

func TestClusterArchitectureCommand(t *testing.T) {
	path := "/api/v1/clusters/" + testClusterID + "/architecture"
	recorder := newClusterParityServer(t, map[string]string{"GET " + path: `{
		"mirror":"stale","observed_at":"2026-12-26T09:00:00Z",
		"groups":[{"namespace":"shop","expanded":true,"owner":{"kind":"managed_service","name":"orders-db"},"counts":{"entry_points":1,"services":2,"workloads":3,"storage":4}}],
		"nodes":[{"id":"Deployment/shop/web","detail":"2 of 3 ready","state":"attention"}],
		"edges":[{"from":"Ingress/shop/web","to":"Service/shop/web","says":"routes_to"}],
		"capped":true,"not_drawn":["traffic","gateway_api"]}`})
	stdout, _, runError := runReadsCommand(t, "", "cluster", "architecture", "--application", "a1", "--environment", "e1")
	if runError != nil {
		t.Fatalf("architecture failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{
		"out of date", "shop", "managed service orders-db", "Deployment/shop/web", "2 of 3 ready", "attention",
		"routes to", "Service/shop/web", "not the whole cluster", "traffic, gateway api",
	})
	if query := recorder.seen()[0].query; query != "application_id=a1&environment_id=e1" {
		t.Fatalf("unexpected query %q", query)
	}

	recorder.responses["GET "+path] = `{"mirror":"not_synced","groups":[],"nodes":[],"edges":[],"not_drawn":[]}`
	stdout, _, runError = runReadsCommand(t, "", "cluster", "architecture")
	if runError != nil || !strings.Contains(stdout, "has not read cluster") {
		t.Fatalf("a cluster never read must not look empty: %v %q", runError, stdout)
	}
	sent := len(recorder.seen())
	_, _, runError = runReadsCommand(t, "", "cluster", "architecture", "--environment", "e1")
	requireReadsExit(t, runError, exitUsage)
	if len(recorder.seen()) != sent {
		t.Fatal("a usage error must send nothing")
	}
}

func TestSourceTestSendsTheSecretOnlyToThePlatform(t *testing.T) {
	path := readsImportedPrefix + "/metrics-source/test"
	recorder := newClusterParityServer(t, map[string]string{"POST " + path: `{"ok":true,"message":"Connection successful.","sample_count":7}`})
	stdout, stderr, runError := runReadsCommand(t, "s3cret\n", "cluster", "metrics", "source", "test",
		"--endpoint", "https://metrics.example.com", "--username", "ankra", "--password-stdin", "--verify-tls")
	if runError != nil {
		t.Fatalf("test failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"answered", "read 7 results"})
	if strings.Contains(stdout+stderr, "s3cret") {
		t.Fatal("the password must never be printed")
	}
	body := recorder.seen()[0].body
	credential, _ := body["credential"].(map[string]any)
	if credential["username"] != "ankra" || credential["password"] != "s3cret" || body["verify_ssl"] != true ||
		body["endpoint"] != "https://metrics.example.com" {
		t.Fatalf("unexpected body: %+v", body)
	}

	if _, _, runError = runReadsCommand(t, "", "cluster", "metrics", "source", "test"); runError != nil {
		t.Fatalf("testing the saved source failed: %v", runError)
	}
	if saved := recorder.seen()[1].body; len(saved) != 0 {
		t.Fatalf("testing the saved source must override nothing: %+v", saved)
	}
}

func TestLogSourceTestReportsAFailedProbe(t *testing.T) {
	path := readsImportedPrefix + "/log-source/test"
	recorder := newClusterParityServer(t, map[string]string{
		"POST " + path: `{"ok":false,"error_code":"unauthorized","message":"The log store refused the credential.","upstream_status_code":401}`})
	stdout, _, runError := runReadsCommand(t, "tok", "cluster", "log-source", "test", "--provider", "loki",
		"--endpoint", "http://loki:3100", "--index-pattern", "logs-*", "--token-stdin", "-o", "json")
	requireReadsExit(t, runError, exitError)
	assertContainsAll(t, runError.Error(), []string{"refused the credential", "401"})
	if !strings.Contains(stdout, `"error_code"`) {
		t.Fatalf("-o json must carry the outcome: %s", stdout)
	}
	body := recorder.seen()[0].body
	credential, _ := body["credential"].(map[string]any)
	if body["provider"] != "loki" || body["index_pattern"] != "logs-*" || credential["token"] != "tok" {
		t.Fatalf("unexpected body: %+v", body)
	}
}

func TestSourceTestUsageErrorsSendNothing(t *testing.T) {
	promptsNotInteractive(t)
	recorder := newClusterParityServer(t, map[string]string{})
	for _, flags := range [][]string{
		{"--token-stdin", "--username", "ankra"},
		{"--password-stdin"},
		{"--credential-name", "stored", "--token-stdin"},
		{"--username", "ankra"},
		{"--token-stdin"},
	} {
		_, _, runError := runReadsCommand(t, "", append([]string{"cluster", "log-source", "test"}, flags...)...)
		requireReadsExit(t, runError, exitUsage)
	}
	if len(recorder.seen()) != 0 {
		t.Fatalf("a usage error must send nothing: %+v", recorder.seen())
	}
}

func TestObservabilityRemovalsAskFirst(t *testing.T) {
	promptsNotInteractive(t)
	for name, scenario := range map[string]struct {
		arguments []string
		path      string
	}{
		"metrics source":     {[]string{"cluster", "metrics", "source", "remove"}, "/metrics-source"},
		"metrics credential": {[]string{"cluster", "metrics", "source", "delete-credential", "login"}, "/prometheus-credential/login"},
		"log source":         {[]string{"cluster", "log-source", "remove"}, "/log-source"},
		"log credential":     {[]string{"cluster", "log-source", "delete-credential", "login"}, "/log-credential/login"},
		"log viewer":         {[]string{"cluster", "log-viewer", "remove"}, "/external-log-viewer"},
	} {
		t.Run(name, func(t *testing.T) {
			path := readsImportedPrefix + scenario.path
			recorder := newClusterParityServer(t, map[string]string{"DELETE " + path: `{"marked_for_deletion_at":"2026-12-26T10:00:00"}`})
			_, _, runError := runReadsCommand(t, "", scenario.arguments...)
			requireReadsExit(t, runError, exitUsage)
			if len(recorder.seen()) != 0 {
				t.Fatalf("nothing may be removed unconfirmed: %+v", recorder.seen())
			}
			if _, _, runError = runReadsCommand(t, "", append(scenario.arguments, "--yes")...); runError != nil {
				t.Fatalf("remove failed: %v", runError)
			}
			if requests := recorder.seen(); len(requests) != 1 || requests[0].method != http.MethodDelete || requests[0].path != path {
				t.Fatalf("unexpected requests: %+v", requests)
			}
			for _, answer := range []string{"", `{}`} {
				recorder.responses["DELETE "+path] = answer
				stdout, _, unread := runReadsCommand(t, "", append(scenario.arguments, "--yes")...)
				requireUnknownOutcome(t, stdout, unread, "Check with 'ankra cluster ")
			}
			recorder.responses["DELETE "+path] = `{"detail":"nothing configured for this cluster"}`
			recorder.statuses["DELETE "+path] = http.StatusNotFound
			_, _, runError = runReadsCommand(t, "", append(scenario.arguments, "--yes")...)
			requireReadsExit(t, runError, exitNotFound)
		})
	}
}

func TestClusterLogSourceShow(t *testing.T) {
	path := readsImportedPrefix + "/log-source"
	recorder := newClusterParityServer(t, map[string]string{
		"GET " + path: `{"provider":"loki","endpoint":"http://loki:3100","state":"up","verify_ssl":false,"tenant_id":"team-a","credential_name":"loki-login"}`})
	stdout, _, runError := runReadsCommand(t, "", "cluster", "log-source", "show")
	if runError != nil {
		t.Fatalf("show failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"loki", "http://loki:3100", "team-a", "loki-login"})
	recorder.responses["GET "+path] = `{"detail":"Log source not found for this cluster"}`
	recorder.statuses["GET "+path] = http.StatusNotFound
	_, _, runError = runReadsCommand(t, "", "cluster", "log-source", "show")
	requireReadsExit(t, runError, exitNotFound)
}

func TestClusterLogSourceDetectedAndConnect(t *testing.T) {
	detectedPath := readsImportedPrefix + "/log-source/detected"
	connectPath := readsImportedPrefix + "/log-source/connect-detected"
	candidate := `"candidate":{"fingerprint":"fp-1","provider":"loki","endpoint_host":"loki.logging.svc","addon_name":"loki"}`
	recorder := newClusterParityServer(t, map[string]string{
		"GET " + detectedPath: `{"can_connect":true,` + candidate + `,"connect_blocked_reason":null,"existing_source":null}`,
		"POST " + connectPath: `{"provider":"loki","endpoint_host":"loki.logging.svc","settings_path":"/x"}`,
	})
	stdout, _, runError := runReadsCommand(t, "", "cluster", "log-source", "detected")
	if runError != nil {
		t.Fatalf("detected failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"loki at loki.logging.svc", "connect-detected"})
	stdout, _, runError = runReadsCommand(t, "", "cluster", "log-source", "connect-detected")
	if runError != nil || !strings.Contains(stdout, "now reads its logs from loki") {
		t.Fatalf("connect failed: %v %q", runError, stdout)
	}
	requests := recorder.seen()
	if last := requests[len(requests)-1]; last.path != connectPath || last.body["fingerprint"] != "fp-1" {
		t.Fatalf("unexpected connect: %+v", last)
	}

	recorder.responses["POST "+connectPath] = `{}`
	stdout, _, runError = runReadsCommand(t, "", "cluster", "log-source", "connect-detected")
	requireUnknownOutcome(t, stdout, runError, "ankra cluster log-source show")

	recorder.responses["GET "+detectedPath] = `{"can_connect":null,` + candidate + `,"connect_blocked_reason":"PERMISSION_CHECK_UNAVAILABLE","existing_source":null}`
	stdout, _, runError = runReadsCommand(t, "", "cluster", "log-source", "connect-detected")
	requireReadsExit(t, runError, exitBlocked)
	assertContainsAll(t, runError.Error(), []string{"could not be checked", "PERMISSION_CHECK_UNAVAILABLE", "Nothing was changed", "ankra cluster log-source detected"})
	if stdout != "" {
		t.Fatalf("a refusal printed a result: %s", stdout)
	}
	recorder.responses["GET "+detectedPath] = `{"can_connect":false,` + candidate + `,"connect_blocked_reason":"only an admin can connect it","existing_source":null}`
	_, _, runError = runReadsCommand(t, "", "cluster", "log-source", "connect-detected")
	requireReadsExit(t, runError, exitBlocked)
	recorder.responses["GET "+detectedPath] = `{"can_connect":false,"candidate":null,"connect_blocked_reason":"none","existing_source":null}`
	_, _, runError = runReadsCommand(t, "", "cluster", "log-source", "connect-detected")
	requireReadsExit(t, runError, exitNotFound)
	connects := 0
	for _, request := range recorder.seen() {
		if request.path == connectPath {
			connects++
		}
	}
	if connects != 2 {
		t.Fatalf("a blocked or missing log store must not be connected, got %d connects", connects)
	}
}

func TestClusterLogViewer(t *testing.T) {
	path := readsImportedPrefix + "/external-log-viewer"
	answer := `{"url_template":"https://grafana.example.com","display_name":"Grafana","updated_at":"2026-12-26T10:00:00"}`
	recorder := newClusterParityServer(t, map[string]string{"GET " + path: answer, "PUT " + path: answer})
	stdout, _, runError := runReadsCommand(t, "", "cluster", "log-viewer", "set", "--name", "Grafana", "--url", "https://grafana.example.com")
	if runError != nil || !strings.Contains(stdout, "links to Grafana: https://grafana.example.com") {
		t.Fatalf("set failed: %v %q", runError, stdout)
	}
	if body := recorder.seen()[0].body; body["url_template"] != "https://grafana.example.com" || body["display_name"] != "Grafana" {
		t.Fatalf("unexpected body: %+v", body)
	}
	if _, _, runError = runReadsCommand(t, "", "cluster", "log-viewer", "show"); runError != nil {
		t.Fatalf("show failed: %v", runError)
	}
	for _, unread := range []string{"", `{}`} {
		recorder.responses["PUT "+path] = unread
		stdout, _, runError = runReadsCommand(t, "", "cluster", "log-viewer", "set", "--name", "Grafana", "--url", "https://grafana.example.com")
		requireUnknownOutcome(t, stdout, runError, "ankra cluster log-viewer show")
	}
	_, _, runError = runReadsCommand(t, "", "cluster", "log-viewer", "set", "--name", "Grafana")
	requireReadsExit(t, runError, exitUsage)
}

func TestGithubCredentialReads(t *testing.T) {
	prefix := githubCredentialPrefix + githubCredentialID
	recorder := newClusterParityServer(t, map[string]string{
		"GET " + prefix + "/usages": `{"ambiguous_credential_name":true,"dependent_count":2,
			"usages":[{"cluster_name":"prod","repository":"acme/gitops","branch":"main"}],
			"applications":[{"name":"checkout","repo_owner":"acme","repo_name":"checkout"}]}`,
		"GET " + prefix + "/activity": `{"events":[{"id":"e1","event_type":"installation","action":"suspend","received_at":"2026-12-26T09:00:00Z"}],
			"next_before_received_at":"2026-12-26T09:00:00Z","next_before_id":"e1"}`,
		"GET " + prefix + "/verify": `{"passed":false,"cached":true,"steps":[{"name":"token","status":"failed","error_message":"suspended","latency_ms":12}]}`,
		"POST " + prefix + "/replacement-plan": `{"sync_required":true,
			"eligible_usages":[{"usage":{"cluster_name":"prod","repository":"acme/gitops","branch":"main"}}],
			"blocked_usages":[{"usage":{"cluster_name":"dev","repository":"acme/dev"},"message":"The target credential cannot access acme/dev."}]}`,
	})
	stdout, _, runError := runReadsCommand(t, "", "credentials", "github", "usages", githubCredentialID)
	if runError != nil {
		t.Fatalf("usages failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"More than one", "prod", "acme/gitops (main)", "checkout", "acme/checkout"})
	recorder.responses["GET "+prefix+"/usages"] = `{"usages":[],"applications":[]}`
	stdout, _, runError = runReadsCommand(t, "", "credentials", "github", "usages", githubCredentialID)
	if runError != nil || !strings.Contains(stdout, "Nothing depends on this credential.") {
		t.Fatalf("no usages: %v %s", runError, stdout)
	}
	t.Setenv("ANKRA_PROJECT", githubTargetCredentialID)
	stdout, _, runError = runReadsCommand(t, "", "credentials", "github", "usages", githubCredentialID)
	if runError != nil || strings.Contains(stdout, "Nothing depends") || !strings.Contains(stdout, "Other projects are not covered") {
		t.Fatalf("one project's usages read as all of them: %v %s", runError, stdout)
	}
	t.Setenv("ANKRA_PROJECT", "")

	stdout, _, runError = runReadsCommand(t, "", "credentials", "github", "activity", githubCredentialID, "--limit", "5", "--before", "2026-12-27T00:00:00Z", "--before-id", "e9")
	if runError != nil {
		t.Fatalf("activity failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"installation", "suspend", "--before 2026-12-26T09:00:00Z --before-id e1"})
	requests := recorder.seen()
	if query := requests[len(requests)-1].query; query != "before_id=e9&before_received_at=2026-12-27T00%3A00%3A00Z&limit=5" {
		t.Fatalf("unexpected query %q", query)
	}

	stdout, _, runError = runReadsCommand(t, "", "credentials", "github", "verify", githubCredentialID)
	requireReadsExit(t, runError, exitError)
	assertContainsAll(t, stdout, []string{"token", "failed", "suspended", "recent check"})

	stdout, _, runError = runReadsCommand(t, "", "credentials", "github", "replacement-plan", githubCredentialID, "--to", githubTargetCredentialID)
	if runError != nil {
		t.Fatalf("plan failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"Sync the target credential first", "can move", "blocked", "cannot access acme/dev"})
	requests = recorder.seen()
	if requests[len(requests)-1].body["target_credential_id"] != githubTargetCredentialID {
		t.Fatalf("unexpected body: %+v", requests[len(requests)-1].body)
	}

	for _, arguments := range [][]string{
		{"activity", githubCredentialID, "--limit", "0"},
		{"activity", githubCredentialID, "--before", "2026-12-27T00:00:00Z"},
		{"replacement-plan", githubCredentialID},
	} {
		_, _, runError = runReadsCommand(t, "", append([]string{"credentials", "github"}, arguments...)...)
		requireReadsExit(t, runError, exitUsage)
	}
}

func TestGithubCredentialSyncAndDelete(t *testing.T) {
	promptsNotInteractive(t)
	syncPath := githubCredentialPrefix + "acme-github/sync"
	deletePath := githubCredentialPrefix + githubCredentialID
	recorder := newClusterParityServer(t, map[string]string{
		"POST " + syncPath:     `{"syncing":true}`,
		"DELETE " + deletePath: `{"marked_for_deletion_at":"2026-12-26T10:00:00"}`,
	})
	stdout, _, runError := runReadsCommand(t, "", "credentials", "github", "sync", "acme-github")
	if runError != nil || !strings.Contains(stdout, "'acme-github' again") {
		t.Fatalf("sync failed: %v %q", runError, stdout)
	}
	_, _, runError = runReadsCommand(t, "", "credentials", "github", "delete", githubCredentialID)
	requireReadsExit(t, runError, exitUsage)
	if requests := recorder.seen(); len(requests) != 1 {
		t.Fatalf("nothing may be deleted unconfirmed: %+v", requests)
	}
	if _, _, runError = runReadsCommand(t, "", "credentials", "github", "delete", githubCredentialID, "--replacement", githubTargetCredentialID, "--yes"); runError != nil {
		t.Fatalf("delete failed: %v", runError)
	}
	if query := recorder.seen()[1].query; query != "replacement_credential_id="+githubTargetCredentialID {
		t.Fatalf("unexpected query %q", query)
	}
	for _, unread := range []string{"", `{}`} {
		recorder.responses["DELETE "+deletePath], recorder.responses["POST "+syncPath] = unread, unread
		stdout, _, runError = runReadsCommand(t, "", "credentials", "github", "delete", githubCredentialID, "--yes")
		requireUnknownOutcome(t, stdout, runError, "ankra credentials list")
		stdout, _, runError = runReadsCommand(t, "", "credentials", "github", "sync", "acme-github")
		requireUnknownOutcome(t, stdout, runError, "ankra credentials repositories acme-github")
	}
	recorder.responses["DELETE "+deletePath] = `{"detail":"Cluster GitOps repositories still reference the credential"}`
	recorder.statuses["DELETE "+deletePath] = http.StatusConflict
	_, _, runError = runReadsCommand(t, "", "credentials", "github", "delete", githubCredentialID, "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "still reference") {
		t.Fatalf("the platform's refusal must reach the user, got %v", runError)
	}
}
