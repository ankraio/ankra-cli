package cmd

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"ankra/internal/client"
)

const logStoreTestPath = "/api/v1/org/clusters/imported/" + testClusterID + "/logs/"

func TestLogStoreQuery(t *testing.T) {
	path := "POST " + logStoreTestPath + "query"
	server := newClusterParityServer(t, map[string]string{path: `{"provider":"victorialogs","source":"ankra_hosted","entries":[{"timestamp":"2026-12-24T10:00:00Z","line":"connection refused","labels":{"namespace":"shop","pod":"shop-0","container":"web"}}],
		"total_hits":40,"total_hits_relation":"gte","truncated":true,"start":"2026-12-24T04:00:00Z","end":"2026-12-24T10:00:00Z","next_cursor":"older","kept_days":7}`})
	stdout, _, runError := runClusterParityCommand(t, "cluster", "log-store", "query", "--namespace", "shop", "--level", "error", "--since", "6h",
		"--exclude-pod", "shop-1", "--limit", "1", "--oldest-first")
	if runError != nil {
		t.Fatal(runError)
	}
	for _, wanted := range []string{"2026-12-24T10:00:00Z shop/shop-0/web connection refused", "1 of at least 40 matching lines", "Ankra's hosted logs", "at most 7 days", "--cursor older"} {
		if !strings.Contains(stdout, wanted) {
			t.Fatalf("missing %q in:\n%s", wanted, stdout)
		}
	}
	sent, _ := json.Marshal(server.seen()[0].body)
	if string(sent) != `{"direction":"forward","exclude":{"pods":["shop-1"]},"levels":["error"],"limit":1,"namespaces":["shop"],"since":"6h"}` {
		t.Fatalf("sent %s", sent)
	}

	server.responses[path] = `{"provider":"loki","entries":[],"total_hits":0,"total_hits_relation":"eq","start":"a","end":"b","note":"No line from this cluster."}`
	stdout, _, runError = runClusterParityCommand(t, "cluster", "log-store", "query")
	if runError != nil || !strings.Contains(stdout, "No line matches.") || !strings.Contains(stdout, "No line from this cluster.") {
		t.Fatalf("%v %s", runError, stdout)
	}
	server.responses[path] = `{"entries":[],"total_hits":7,"total_hits_relation":"gte","truncated":true}`
	patternsPath := strings.TrimSuffix(path, "query") + "patterns"
	server.responses[patternsPath] = `{"patterns":[],"total_hits":7,"counts_are_exact":false}`
	for _, read := range []string{"query", "patterns"} {
		stdout, _, runError = runClusterParityCommand(t, "cluster", "log-store", read)
		if runError != nil || strings.Contains(stdout, "No line matches.") || !strings.Contains(stdout, "although lines match") {
			t.Fatalf("%s: %v %s", read, runError, stdout)
		}
	}
}

func TestLogStoreRefusals(t *testing.T) {
	server := newClusterParityServer(t, map[string]string{})
	for _, arguments := range [][]string{{"query", "--since", "1h", "--start", "2026-12-24T10:00:00Z"}, {"query", "--limit", "0"},
		{"fields"}, {"patterns", "--step", "500ms"}, {"volume", "--step", "0s"}} {
		_, _, runError := runClusterParityCommand(t, append([]string{"cluster", "log-store"}, arguments...)...)
		if exitCodeFor(runError) != exitUsage {
			t.Fatalf("%v answered %v", arguments, runError)
		}
	}
	if len(server.seen()) != 0 {
		t.Fatalf("sent %+v", server.seen())
	}
	for status, wanted := range map[int]int{http.StatusUnauthorized: exitAuth, http.StatusForbidden: exitForbidden, http.StatusNotFound: exitNotFound} {
		server.responses["POST "+logStoreTestPath+"query"] = `{"detail":"No log source configured for this cluster.","error_code":"missing_log_source"}`
		server.statuses["POST "+logStoreTestPath+"query"] = status
		_, _, runError := runClusterParityCommand(t, "cluster", "log-store", "query")
		if exitCodeFor(runError) != wanted {
			t.Fatalf("status %d answered exit %d: %v", status, exitCodeFor(runError), runError)
		}
	}
}

func TestLogStoreFields(t *testing.T) {
	server := newClusterParityServer(t, map[string]string{"POST " + logStoreTestPath + "fields": `{"provider":"victorialogs","start":"a","end":"b","fields":[
		{"field":"pod","state":"counted","values":[{"value":"shop-0","count":12}],"values_capped":true,"distinct_values":140,"lines_without_value":3,"counts_are_exact":false},
		{"field":"record.route","state":"not_counted","note":"The store keeps the line as text.","values":null}]}`})
	stdout, _, runError := runClusterParityCommand(t, "cluster", "log-store", "fields", "--field", "pod", "--field", "record.route")
	if runError != nil {
		t.Fatal(runError)
	}
	for _, wanted := range []string{"12  shop-0", "3  (no value)", "140 values in all", "estimates", "Not counted: The store keeps the line as text."} {
		if !strings.Contains(stdout, wanted) {
			t.Fatalf("missing %q in:\n%s", wanted, stdout)
		}
	}
	if sent, _ := json.Marshal(server.seen()[0].body); string(sent) != `{"fields":["pod","record.route"]}` {
		t.Fatalf("sent %s", sent)
	}
}

func TestLogStorePatternsAndVolume(t *testing.T) {
	server := newClusterParityServer(t, map[string]string{
		"POST " + logStoreTestPath + "patterns": `{"provider":"loki","start":"a","end":"b","patterns":[{"level":"error","namespace":"shop","container":"web","pattern":"timed out after <*>","count":9,"last_seen":"2026-12-24T10:00:00Z","history":"new"}],
			"distinct_patterns":30,"patterns_truncated":true,"sampled_lines":1000,"total_hits":4000,"total_hits_relation":"eq","counts_are_exact":false}`,
		"POST " + logStoreTestPath + "volume": `{"provider":"loki","start":"a","end":"b","step_seconds":3600,"exact":true,"buckets":[{"start":"2026-12-24T10:00:00Z","total":7,"levels":{"error":2,"warn":0,"info":5,"debug":0,"other":0}}]}`})
	stdout, _, runError := runClusterParityCommand(t, "cluster", "log-store", "patterns", "--since", "24h")
	if runError != nil {
		t.Fatal(runError)
	}
	for _, wanted := range []string{"timed out after <*>", "new", "most frequent 1 of 30", "newest 1000 of 4000"} {
		if !strings.Contains(stdout, wanted) {
			t.Fatalf("missing %q in:\n%s", wanted, stdout)
		}
	}
	stdout, _, runError = runClusterParityCommand(t, "cluster", "log-store", "volume", "--step", "1h")
	if runError != nil || !strings.Contains(stdout, "7 lines in steps of 1h0m0s") {
		t.Fatalf("%v %s", runError, stdout)
	}
	requests := server.seen()
	if requests[0].body["step_seconds"] != float64(3600) || requests[1].body["step_seconds"] != float64(3600) {
		t.Fatalf("steps %v and %v", requests[0].body, requests[1].body)
	}
}

func TestLogStoreStepFitsTheWindow(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	command := newLogStoreVolumeCommand()
	if step, stepError := logStoreStep(command, client.LogStoreRequest{Since: "999999w"}, now); stepError != nil || step != 604800 {
		t.Errorf("a window past the clock's range: step %d (%v)", step, stepError)
	}
	for wanted, request := range map[int]client.LogStoreRequest{
		300:    {},
		30:     {Since: "15m"},
		86400:  {Since: "2w"},
		604800: {Since: "900w"},
		60:     {Start: "2026-12-24T11:30:00Z"},
		10:     {Start: "2026-12-24T11:00:00Z", End: "2026-12-24T11:05:00Z"},
	} {
		if step, stepError := logStoreStep(command, request, now); stepError != nil || step != wanted {
			t.Errorf("%+v: step %d, want %d (%v)", request, step, wanted, stepError)
		}
	}
}
