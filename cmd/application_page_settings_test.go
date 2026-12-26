package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// These drive the commands through the real client against a stub platform,
// so what is asserted is the request that leaves and what is printed.

const (
	pageSettingsApplication = "/api/v1/org/applications/" + testApplicationID
	pageSettingsEnvironment = "5a1d7c3e-9b2f-4e6a-8c1d-2f3e4a5b6c7d"
	pageSettingsDecision    = "6b2e8d4f-0c3a-4f7b-9d2e-3a4f5b6c7d8e"
	pageSettingsBoard       = "board:7c3f9e5a-1d4b-4a8c-8e3f-4b5a6c7d8e9f"
)

func runPageSettings(t *testing.T, input string, arguments ...string) (string, string, error) {
	t.Helper()
	return runFreshCommand(t, newApplicationCommand(), apiClient, input, arguments...)
}

func requireExitCode(t *testing.T, runError error, code int) {
	t.Helper()
	if runError == nil || exitCodeFor(runError) != code {
		t.Fatalf("exit code = %d (%v), want %d", exitCodeFor(runError), runError, code)
	}
}

func requireContains(t *testing.T, output string, wanted ...string) {
	t.Helper()
	for _, text := range wanted {
		if !strings.Contains(output, text) {
			t.Errorf("output lacks %q:\n%s", text, output)
		}
	}
}

func requireBody(t *testing.T, request clusterParityRequest, wanted string) {
	t.Helper()
	var expected map[string]any
	if decodeError := json.Unmarshal([]byte(wanted), &expected); decodeError != nil {
		t.Fatalf("the wanted body is not JSON: %v", decodeError)
	}
	if !reflect.DeepEqual(request.body, expected) {
		t.Errorf("body = %v, want %v", request.body, expected)
	}
}

func TestApplicationEnvValues(t *testing.T) {
	path := pageSettingsApplication + "/env-values"
	t.Run("list for one environment", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"GET " + path: `{"environment_id":"x","values":[
			{"key":"LOG_LEVEL","value":"debug","source":"environment","status":"set","updated_at":"2026-12-20T10:00:00Z","updated_by":{"user_id":"u","name":"Kim"}},
			{"key":"REGION","value":null,"source":"environment","status":"disabled","updated_at":null,"updated_by":null}],"revision":"r"}`})
		stdout, _, runError := runPageSettings(t, "", "env-values", "list", testApplicationID, "--environment", pageSettingsEnvironment)
		if runError != nil {
			t.Fatal(runError)
		}
		requireContains(t, stdout, "LOG_LEVEL", "debug", "Kim", "2026-12-20 10:00 UTC", "(turned off here)")
		if query := server.seen()[0].query; query != "environment_id="+pageSettingsEnvironment {
			t.Errorf("query = %q", query)
		}
	})
	t.Run("list says when nothing is set and keeps the raw answer", func(t *testing.T) {
		newClusterParityServer(t, map[string]string{"GET " + path: `{"values":[],"newer":1}`})
		stdout, _, runError := runPageSettings(t, "", "env-values", "list", testApplicationID)
		if runError != nil {
			t.Fatal(runError)
		}
		requireContains(t, stdout, "No plain environment values are set.")
		stdout, _, runError = runPageSettings(t, "", "env-values", "list", testApplicationID, "-o", "json")
		if runError != nil {
			t.Fatal(runError)
		}
		requireContains(t, stdout, `"newer": 1`)
	})
	t.Run("set reads stdin and points at apply", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"PUT " + path + "/FEATURES": `{"values":[]}`})
		_, stderr, runError := runPageSettings(t, "a b\n\n", "env-values", "set", testApplicationID, "FEATURES")
		if runError != nil {
			t.Fatal(runError)
		}
		requireContains(t, stderr, "env-secrets apply")
		requireBody(t, server.seen()[0], `{"value":"a b\n","confirm_plain":false}`)
	})
	t.Run("a value that looks like a secret is refused until it is confirmed", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"PUT " + path + "/API_KEY": `{"detail":"This looks like a secret; send confirm_plain: true."}`})
		server.statuses["PUT "+path+"/API_KEY"] = http.StatusBadRequest
		_, _, runError := runPageSettings(t, "", "env-values", "set", testApplicationID, "API_KEY", "--value", "abc")
		requireExitCode(t, runError, exitUsage)
		requireContains(t, runError.Error(), "--confirm-plain", "env-secrets set")
		if strings.Contains(runError.Error(), "abc") {
			t.Errorf("the refusal prints the value: %v", runError)
		}
		server.statuses["PUT "+path+"/API_KEY"] = http.StatusOK
		if _, _, runError = runPageSettings(t, "", "env-values", "set", testApplicationID, "API_KEY", "--value", "abc", "--confirm-plain"); runError != nil {
			t.Fatal(runError)
		}
		requireBody(t, server.seen()[1], `{"value":"abc","confirm_plain":true}`)
	})
	t.Run("an empty value and a bad key send nothing", func(t *testing.T) {
		server := newClusterParityServer(t, nil)
		_, _, runError := runPageSettings(t, "", "env-values", "set", testApplicationID, "LOG_LEVEL", "--value", "")
		requireExitCode(t, runError, exitUsage)
		_, _, runError = runPageSettings(t, "", "env-values", "set", testApplicationID, "1BAD", "--value", "x")
		requireExitCode(t, runError, exitUsage)
		if requests := server.seen(); len(requests) != 0 {
			t.Errorf("sent %v", requests)
		}
	})
	t.Run("delete asks, and a blank environment never means every environment", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"DELETE " + path + "/LOG_LEVEL": `{"deleted":true}`})
		_, stderr, runError := runPageSettings(t, "n\n", "env-values", "delete", testApplicationID, "LOG_LEVEL")
		requireExitCode(t, runError, exitCancelled)
		requireContains(t, stderr, "shared value")
		_, _, runError = runPageSettings(t, "", "env-values", "delete", testApplicationID, "LOG_LEVEL", "--environment", "", "--yes")
		requireExitCode(t, runError, exitUsage)
		if requests := server.seen(); len(requests) != 0 {
			t.Fatalf("sent %v", requests)
		}
		if _, stderr, runError = runPageSettings(t, "y\n", "env-values", "delete", testApplicationID, "LOG_LEVEL", "--environment", pageSettingsEnvironment); runError != nil {
			t.Fatal(runError)
		}
		requireContains(t, stderr, "Turn LOG_LEVEL off")
	})
	t.Run("inherit needs an environment", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"POST " + path + "/LOG_LEVEL/inherit": `{"inherited":true}`})
		_, _, runError := runPageSettings(t, "", "env-values", "inherit", testApplicationID, "LOG_LEVEL", "--yes")
		requireExitCode(t, runError, exitUsage)
		if _, _, runError = runPageSettings(t, "", "env-values", "inherit", testApplicationID, "LOG_LEVEL", "--environment", pageSettingsEnvironment, "--yes"); runError != nil {
			t.Fatal(runError)
		}
		requireOneClusterParityRequest(t, server, http.MethodPost, path+"/LOG_LEVEL/inherit")
	})
}

const pageSettingsTabs = `{"tabs":[{"key":"traffic","kind":"ankra","dashboard_id":null,"title":"Traffic"}],"ankra_order":false,"left_out":1,
	"version":4,"updated_by":{"user_id":"u","name":"Kim"},"updated_at":"2026-12-20T10:00:00Z","last":{"tab":"traffic","dashboard_id":null},
	"own_tabs":[{"key":"` + pageSettingsBoard + `","kind":"dashboard","title":"Mine","shared_with":"only_you"}],"own_left_out":0}`

func TestApplicationMetricsTabs(t *testing.T) {
	path := pageSettingsApplication + "/metrics-tabs"
	t.Run("get", func(t *testing.T) {
		newClusterParityServer(t, map[string]string{"GET " + path: pageSettingsTabs})
		stdout, _, runError := runPageSettings(t, "", "metrics-tabs", "get", testApplicationID)
		if runError != nil {
			t.Fatal(runError)
		}
		requireContains(t, stdout, "Arranged by Kim", "everyone", "you", pageSettingsBoard, "opens on traffic", "1 shared tab(s) are left out")
	})
	t.Run("set sends the version it read", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"GET " + path: pageSettingsTabs, "PUT " + path: pageSettingsTabs})
		_, stderr, runError := runPageSettings(t, "", "metrics-tabs", "set", testApplicationID, "--tabs", "traffic, "+pageSettingsBoard)
		if runError != nil {
			t.Fatal(runError)
		}
		requireContains(t, stderr, "this order replaces them")
		requireBody(t, server.seen()[1], `{"tabs":["traffic","`+pageSettingsBoard+`"],"base_version":4}`)
	})
	t.Run("set sends null while Ankra's order is in use, and a conflict is a failure", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"GET " + path: `{"tabs":[],"ankra_order":true,"version":null}`,
			"PUT " + path: `{"detail":"The tabs of Metrics changed since base_version; reload them and apply the change again.","error_code":"metrics_tabs_conflict"}`})
		server.statuses["PUT "+path] = http.StatusConflict
		_, _, runError := runPageSettings(t, "", "metrics-tabs", "set", testApplicationID, "--tabs", "traffic")
		requireExitCode(t, runError, exitError)
		requireContains(t, runError.Error(), "changed since")
		requireBody(t, server.seen()[1], `{"tabs":["traffic"],"base_version":null}`)
	})
	t.Run("reset asks, and changes nothing when Ankra's order is in use", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"GET " + path: pageSettingsTabs, "DELETE " + path: `{"tabs":[],"ankra_order":true,"version":null}`})
		_, _, runError := runPageSettings(t, "n\n", "metrics-tabs", "reset", testApplicationID)
		requireExitCode(t, runError, exitCancelled)
		if _, _, runError = runPageSettings(t, "", "metrics-tabs", "reset", testApplicationID, "--yes"); runError != nil {
			t.Fatal(runError)
		}
		requests := server.seen()
		if last := requests[len(requests)-1]; last.method != http.MethodDelete || last.query != "base_version=4" {
			t.Errorf("last request = %+v", last)
		}
		server = newClusterParityServer(t, map[string]string{"GET " + path: `{"tabs":[],"ankra_order":true,"version":null}`})
		if _, _, runError = runPageSettings(t, "", "metrics-tabs", "reset", testApplicationID); runError != nil {
			t.Fatal(runError)
		}
		requireOneClusterParityRequest(t, server, http.MethodGet, path)
	})
	t.Run("own tabs and the last tab", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"PUT " + path + "/own": pageSettingsTabs, "PUT " + path + "/last": ""})
		server.statuses["PUT "+path+"/last"] = http.StatusNoContent
		_, _, runError := runPageSettings(t, "", "metrics-tabs", "set-own", testApplicationID)
		requireExitCode(t, runError, exitUsage)
		if _, _, runError = runPageSettings(t, "", "metrics-tabs", "set-own", testApplicationID, "--none"); runError != nil {
			t.Fatal(runError)
		}
		if _, _, runError = runPageSettings(t, "", "metrics-tabs", "set-last", testApplicationID, "--tab", pageSettingsBoard); runError != nil {
			t.Fatal(runError)
		}
		requireBody(t, server.seen()[0], `{"tabs":[]}`)
		requireBody(t, server.seen()[1], `{"tab":"`+pageSettingsBoard+`","dashboard_id":"`+strings.TrimPrefix(pageSettingsBoard, "board:")+`"}`)
	})
}

func TestClusterMetricsTabsAndApplications(t *testing.T) {
	cluster := "/api/v1/org/clusters/" + testClusterID
	t.Run("tabs of the selected cluster", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"GET " + cluster + "/metrics-tabs": pageSettingsTabs, "PUT " + cluster + "/metrics-tabs": pageSettingsTabs})
		if _, _, runError := runClusterParityCommand(t, "cluster", "metrics", "tabs", "set", "--tabs", "nodes"); runError != nil {
			t.Fatal(runError)
		}
		requireBody(t, server.seen()[1], `{"tabs":["nodes"],"base_version":4}`)
	})
	t.Run("tabs refused without the permission", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"GET " + cluster + "/metrics-tabs": `{"detail":"permission_denied","permission":"clusters.read"}`})
		server.statuses["GET "+cluster+"/metrics-tabs"] = http.StatusForbidden
		_, _, runError := runClusterParityCommand(t, "cluster", "metrics", "tabs", "get")
		requireExitCode(t, runError, exitForbidden)
	})
	t.Run("applications", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"GET " + cluster + "/applications": `{"applications":[
			{"application_id":"a1","name":"shop","namespace":"shop-prod","environment":{"id":"e","name":"production","role":"production"}},
			{"application_id":"a2","name":"blog","namespace":"blog","environment":null}]}`})
		stdout, _, runError := runClusterParityCommand(t, "cluster", "applications", "list")
		if runError != nil {
			t.Fatal(runError)
		}
		requireContains(t, stdout, "shop-prod", "production", "blog", "a2")
		server.responses["GET "+cluster+"/applications"] = `{"applications":[]}`
		stdout, _, runError = runClusterParityCommand(t, "cluster", "applications", "list")
		if runError != nil {
			t.Fatal(runError)
		}
		requireContains(t, stdout, "No applications are deployed")
		server.statuses["GET "+cluster+"/applications"] = http.StatusNotFound
		server.responses["GET "+cluster+"/applications"] = `{"detail":"Cluster not found"}`
		_, _, runError = runClusterParityCommand(t, "cluster", "applications", "list")
		requireExitCode(t, runError, exitNotFound)
	})
}

func TestApplicationLogPatternMarks(t *testing.T) {
	path := pageSettingsApplication + "/environments/" + pageSettingsEnvironment + "/log-pattern-marks"
	pattern := " connection to <*> timed out\x1b[31m"
	mark := `{"pattern":` + mustQuoteJSON(t, pattern) + `,"pattern_hash":"h","mark":"ignored","marked_by":{"user_id":"u","name":"Kim"},"marked_at":"2026-12-20T10:00:00Z"}`
	digest := sha256.Sum256([]byte(pattern))
	hash := hex.EncodeToString(digest[:])
	server := newClusterParityServer(t, map[string]string{"GET " + path: `{"marks":[` + mark + `],"limit":500}`, "PUT " + path: mark, "DELETE " + path + "/" + hash: ""})
	server.statuses["PUT "+path] = http.StatusCreated
	server.statuses["DELETE "+path+"/"+hash] = http.StatusNoContent

	stdout, _, runError := runPageSettings(t, "", "log-pattern-marks", "list", testApplicationID, "--environment", pageSettingsEnvironment)
	if runError != nil {
		t.Fatal(runError)
	}
	requireContains(t, stdout, "ignored", "Kim")
	if strings.Contains(stdout, "\x1b[31m") {
		t.Error("a pattern's escape sequence reached the terminal")
	}
	if _, _, runError = runPageSettings(t, "", "log-pattern-marks", "set", testApplicationID, "--environment", pageSettingsEnvironment,
		"--pattern", pattern, "--mark", "ignored"); runError != nil {
		t.Fatal(runError)
	}
	if sent := server.seen()[1].body["pattern"]; sent != pattern {
		t.Errorf("pattern sent = %q, want it untouched", sent)
	}
	if _, _, runError = runPageSettings(t, "", "log-pattern-marks", "remove", testApplicationID, "--environment", pageSettingsEnvironment,
		"--pattern", pattern); runError != nil {
		t.Fatal(runError)
	}
	_, _, runError = runPageSettings(t, "", "log-pattern-marks", "set", testApplicationID, "--environment", pageSettingsEnvironment,
		"--pattern", pattern, "--mark", "open")
	requireExitCode(t, runError, exitUsage)
	_, _, runError = runPageSettings(t, "", "log-pattern-marks", "list", testApplicationID)
	requireExitCode(t, runError, exitUsage)
	if count := len(server.seen()); count != 3 {
		t.Errorf("%d requests were sent, want 3", count)
	}
}

func mustQuoteJSON(t *testing.T, text string) string {
	t.Helper()
	encoded, marshalError := json.Marshal(text)
	if marshalError != nil {
		t.Fatal(marshalError)
	}
	return string(encoded)
}

func TestApplicationAlertsFiringAndPreview(t *testing.T) {
	firingPath := pageSettingsApplication + "/alerts/firing"
	previewPath := pageSettingsApplication + "/alerts/preview"
	server := newClusterParityServer(t, map[string]string{
		"GET " + firingPath: `{"firing":[{"trigger_id":"t1","alert_id":"a","name":"Errors","summary":"5% failed","severity":"critical",
			"since":"2026-12-20T10:00:00Z","environment_id":null,"acknowledged_by":null,"matched_by":"repository_rule","rule_file":"x"}],"truncated":true}`,
		"POST " + previewPath: `{"checked_from":"2026-12-13T00:00:00Z","checked_to":"2026-12-20T00:00:00Z","counted_from":"2026-12-15T00:00:00Z",
			"first_line_day":"2026-12-15","kept_days":5,"would_have_told":2,"firings":[{"from":"2026-12-16T00:00:00Z","to":"2026-12-16T00:05:00Z","most_lines":44}],
			"firings_truncated":true,"could_not_check":null}`})
	stdout, _, runError := runPageSettings(t, "", "alerts", "firing", testApplicationID)
	if runError != nil {
		t.Fatal(runError)
	}
	requireContains(t, stdout, "Errors", "repository rule", "2026-12-20 10:00 UTC", "More alerts are firing")

	preview := []string{"alerts", "preview", testApplicationID, "--environment", pageSettingsEnvironment, "--threshold", "20",
		"--log-words", "timeout", "--log-level", "error,warn", "--log-exclude", "a, b"}
	stdout, _, runError = runPageSettings(t, "", preview...)
	if runError != nil {
		t.Fatal(runError)
	}
	requireContains(t, stdout, "fired 2 time(s)", "44", "only since 2026-12-15", "kept for 5 day(s)", "Showing the newest 1")
	requireBody(t, server.seen()[1], `{"environment_id":"`+pageSettingsEnvironment+`","condition":{"condition_type":"app_log","metric":"log_lines",
		"threshold":20,"hold_minutes":0,"window_minutes":5,"search":{"words":"timeout","levels":["error","warn"],
		"exclude":{"levels":[],"words":["a, b"]},"source":"ankra_hosted"}}}`)

	server.responses["POST "+previewPath] = `{"would_have_told":null,"firings":null,"could_not_check":{"reason":"timeout","sentence":"It could not be checked."}}`
	server.responses["GET "+firingPath] = `{"firing":[],"truncated":false}`
	stdout, _, runError = runPageSettings(t, "", preview...)
	if runError != nil {
		t.Fatal(runError)
	}
	requireContains(t, stdout, "It could not be checked.")
	if strings.Contains(stdout, "would not have fired") {
		t.Error("a check that could not be made reads as no firing")
	}
	stdout, _, runError = runPageSettings(t, "", "alerts", "firing", testApplicationID)
	if runError != nil {
		t.Fatal(runError)
	}
	requireContains(t, stdout, "No alert about this application is firing.")
}

func TestApplicationLogAlertCreateAndUpdate(t *testing.T) {
	collection := pageSettingsApplication + "/alerts"
	alert := `{"alert_id":"` + alertsTestErrorsID + `","name":"Timeouts","own":true,"environment_id":"` + pageSettingsEnvironment + `","says":"more than 20 lines",
		"condition":{"condition_type":"app_log","metric":"log_lines","route":null,"operator":"gt","threshold":20,"hold_minutes":0,"window_minutes":5,
		"search":{"words":"timeout","levels":["error"],"exclude":{"levels":[],"words":[]},"source":"connected"}},
		"severity":"warning","send_to":[{"integration_id":"` + alertsTestSlackID + `"}],"enabled":true,"evaluation":"ok"}`
	server := newClusterParityServer(t, map[string]string{"POST " + collection: alert,
		"GET " + collection: `{"alerts":[` + alert + `]}`, "PUT " + collection + "/" + alertsTestErrorsID: alert})
	create := []string{"alerts", "create", testApplicationID, "--name", "Timeouts", "--environment", pageSettingsEnvironment, "--send-to", alertsTestSlackID}
	if _, _, runError := runPageSettings(t, "", append(create, "--metric", "log_lines", "--threshold", "20", "--log-words", "timeout")...); runError != nil {
		t.Fatal(runError)
	}
	condition, _ := server.seen()[0].body["condition"].(map[string]any)
	if condition["condition_type"] != "app_log" || condition["hold_minutes"] != float64(0) || condition["window_minutes"] != float64(5) {
		t.Errorf("condition = %v", condition)
	}

	update := []string{"alerts", "update", testApplicationID, alertsTestErrorsID}
	if _, _, runError := runPageSettings(t, "", append(update, "--threshold", "50")...); runError != nil {
		t.Fatal(runError)
	}
	requests := server.seen()
	condition, _ = requests[len(requests)-1].body["condition"].(map[string]any)
	search, _ := condition["search"].(map[string]any)
	if condition["condition_type"] != "app_log" || condition["threshold"] != float64(50) || search["words"] != "timeout" || search["source"] != "connected" {
		t.Errorf("changing the threshold did not keep the search: %v", condition)
	}

	if _, _, runError := runPageSettings(t, "", append(update, "--metric", "p95_ms", "--threshold", "800", "--hold-minutes", "5")...); runError != nil {
		t.Fatal(runError)
	}
	requests = server.seen()
	condition, _ = requests[len(requests)-1].body["condition"].(map[string]any)
	if _, hasSearch := condition["search"]; hasSearch || condition["condition_type"] != "app_metric" || condition["hold_minutes"] != float64(5) {
		t.Errorf("a metric condition still carries the log search: %v", condition)
	}

	sent := len(server.seen())
	for name, arguments := range map[string][]string{
		"hold minutes on a log alert":     append(create, "--metric", "log_lines", "--threshold", "20", "--hold-minutes", "5"),
		"log flags on a metric alert":     append(create, "--metric", "restarts", "--threshold", "3", "--hold-minutes", "5", "--log-words", "x"),
		"a metric alert without its hold": append(create, "--metric", "restarts", "--threshold", "3"),
	} {
		_, _, runError := runPageSettings(t, "", arguments...)
		if exitCodeFor(runError) != exitUsage {
			t.Errorf("%s: exit code %d (%v)", name, exitCodeFor(runError), runError)
		}
	}
	_, _, runError := runPageSettings(t, "", append(update, "--metric", "restarts")...)
	requireExitCode(t, runError, exitUsage)
	for _, request := range server.seen()[sent:] {
		if request.method != http.MethodGet {
			t.Errorf("a refused command sent %s %s", request.method, request.path)
		}
	}
}

func TestApplicationDecisions(t *testing.T) {
	path := pageSettingsApplication + "/decisions"
	accept := path + "/" + pageSettingsDecision + "/accept"
	risk := `{"id":"` + pageSettingsDecision + `","kind":"accepted_risk","state":"open","question":"Accept 1 finding?","recommendation":{"choice":"accept","text":"No fix exists."},
		"safe_default":"The checks stay blocked.","gates":["setup_checks"],"accept_input":"none","effect":"The checks pass until the review date.",
		"subject":{"vulnerabilities":[{"id":"CVE-2026-1","package":"zlib","installed_version":"1.2","severity":"HIGH"}]},"answers":[]}`
	value := strings.NewReplacer(`"accept_input":"none"`, `"accept_input":"value"`, `"accepted_risk"`, `"missing_value"`,
		`"subject":{`, `"subject":{"key":"STRIPE_KEY",`).Replace(risk)

	t.Run("list", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"GET " + path: `{"decisions":[` + risk + `],"inputs_not_read":["pipeline_findings"],"is_truncated":false}`})
		stdout, _, runError := runPageSettings(t, "", "decisions", "list", testApplicationID)
		if runError != nil {
			t.Fatal(runError)
		}
		requireContains(t, stdout, "Accept 1 finding?", "CVE-2026-1", "no fix named", "setup checks", "Not read, so decisions may be missing: pipeline findings.")
		server.responses["GET "+path] = `{"decisions":[],"inputs_not_read":["pipeline_findings"]}`
		stdout, _, _ = runPageSettings(t, "", "decisions", "list", testApplicationID)
		if strings.Contains(stdout, "Nothing waits") {
			t.Error("an unread input reads as nothing to decide")
		}
		server.responses["GET "+path] = `{"decisions":[],"inputs_not_read":[]}`
		stdout, _, _ = runPageSettings(t, "", "decisions", "list", testApplicationID)
		requireContains(t, stdout, "Nothing waits for your decision.")
	})
	t.Run("accepting a risk needs --yes without a terminal", func(t *testing.T) {
		promptsNotInteractive(t)
		server := newClusterParityServer(t, map[string]string{"GET " + path: `{"decisions":[` + risk + `]}`, "POST " + accept: strings.Replace(risk, `"open"`, `"accepted"`, 1)})
		_, _, runError := runPageSettings(t, "", "decisions", "accept", testApplicationID, pageSettingsDecision)
		requireExitCode(t, runError, exitUsage)
		requireOneClusterParityRequest(t, server, http.MethodGet, path)
		stdout, _, runError := runPageSettings(t, "", "decisions", "accept", testApplicationID, pageSettingsDecision, "--yes", "--expires-at", "2027-01-31")
		if runError != nil {
			t.Fatal(runError)
		}
		requireContains(t, stdout, "The decision is accepted.")
		requests := server.seen()
		requireBody(t, requests[len(requests)-1], `{"expires_at":"2027-01-31T23:59:59Z"}`)
	})
	t.Run("a value comes from stdin and is never printed", func(t *testing.T) {
		promptsNotInteractive(t)
		server := newClusterParityServer(t, map[string]string{"GET " + path: `{"decisions":[` + value + `]}`, "POST " + accept: value})
		_, _, runError := runPageSettings(t, "", "decisions", "accept", testApplicationID, pageSettingsDecision, "--yes")
		requireExitCode(t, runError, exitUsage)
		stdout, stderr, runError := runPageSettings(t, "placeholder-value\n", "decisions", "accept", testApplicationID, pageSettingsDecision, "--value-stdin")
		if runError != nil {
			t.Fatal(runError)
		}
		if strings.Contains(stdout+stderr, "placeholder-value") {
			t.Error("the value was printed")
		}
		requests := server.seen()
		requireBody(t, requests[len(requests)-1], `{"value":"placeholder-value"}`)
	})
	t.Run("decline, an unknown decision and a refusal", func(t *testing.T) {
		decline := path + "/" + pageSettingsDecision + "/decline"
		server := newClusterParityServer(t, map[string]string{"GET " + path: `{"decisions":[]}`, "POST " + decline: strings.Replace(risk, `"open"`, `"declined"`, 1)})
		stdout, _, runError := runPageSettings(t, "", "decisions", "decline", testApplicationID, pageSettingsDecision)
		if runError != nil {
			t.Fatal(runError)
		}
		requireContains(t, stdout, "The decision is declined.")
		_, _, runError = runPageSettings(t, "", "decisions", "accept", testApplicationID, pageSettingsDecision, "--yes")
		requireExitCode(t, runError, exitNotFound)
		server.statuses["POST "+decline] = http.StatusForbidden
		server.responses["POST "+decline] = `{"detail":"permission_denied","permission":"applications.write"}`
		_, _, runError = runPageSettings(t, "", "decisions", "decline", testApplicationID, pageSettingsDecision)
		requireExitCode(t, runError, exitForbidden)
		for body, wanted := range map[string]string{
			`{"decisions":[],"inputs_not_read":["pipeline_findings"]}`: "could not be read, so it may still exist: pipeline findings",
			`{"decisions":[],"is_truncated":true}`:                     "has more than are listed",
		} {
			incomplete := newClusterParityServer(t, map[string]string{"GET " + path: body})
			_, _, lookupError := runPageSettings(t, "", "decisions", "accept", testApplicationID, pageSettingsDecision, "--yes")
			if lookupError == nil || !strings.Contains(lookupError.Error(), wanted) || exitCodeFor(lookupError) == exitNotFound {
				t.Fatalf("%s answered %v", body, lookupError)
			}
			if len(incomplete.seen()) != 1 {
				t.Fatalf("an incomplete lookup went on: %+v", incomplete.seen())
			}
		}
	})
}
