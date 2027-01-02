package cmd

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ankra/internal/client"
)

const pipelineOutcomeTestOrganisationBody = `{"window":"7d","from":"2026-11-23T00:00:00Z",
	"to":"2026-11-30T00:00:00Z","bucket_seconds":10800,
	"totals":{"runs":12,"succeeded":8,"failed":2,"infra_error":1,"timed_out":0,"cancelled":1,"skipped":0},
	"buckets":[],
	"repositories":[
	{"repository_id":"repo-1","full_name":"acme/api","p95_queue_seconds":45,"p95_duration_seconds":5400,
	 "runs":4,"succeeded":0,"failed":3,"infra_error":0,"timed_out":0,"cancelled":1,"skipped":0},
	{"repository_id":"repo-2","full_name":"acme/web","p95_queue_seconds":null,"p95_duration_seconds":null,
	 "runs":8,"succeeded":8,"failed":0,"infra_error":0,"timed_out":0,"cancelled":0,"skipped":0}],
	"added_later":"kept"}`

const pipelineOutcomeTestRepositoryBody = `{"window":"24h","from":"2026-11-29T00:00:00Z",
	"to":"2026-11-30T00:00:00Z","bucket_seconds":1800,
	"totals":{"runs":3,"succeeded":2,"failed":0,"infra_error":1,"timed_out":0,"cancelled":0,"skipped":0},
	"buckets":[],
	"repositories":[{"repository_id":"` + testPipelineRepositoryID + `","full_name":"acme/api",
	"p95_queue_seconds":null,"p95_duration_seconds":240,
	"runs":3,"succeeded":2,"failed":0,"infra_error":1,"timed_out":0,"cancelled":0,"skipped":0}]}`

// servePipelineOutcomes answers every request with status and body and
// records the path and query it was asked for.
func servePipelineOutcomes(t *testing.T, status int, body string) (*httptest.Server, *string) {
	t.Helper()
	requested := ""
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requested = request.URL.Path + "?" + request.URL.RawQuery
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		_, _ = fmt.Fprint(writer, body)
	}))
	t.Cleanup(server.Close)
	return server, &requested
}

func runPipelineOutcomesAgainst(t *testing.T, server *httptest.Server, arguments ...string) (string, string, error) {
	t.Helper()
	useTestClient(t, server.URL)
	pipelineCommand := newPipelineCommand()
	var stdout, stderr bytes.Buffer
	pipelineCommand.SetOut(&stdout)
	pipelineCommand.SetErr(&stderr)
	pipelineCommand.SetArgs(append([]string{"outcomes"}, arguments...))
	executeError := pipelineCommand.Execute()
	return stdout.String(), stderr.String(), executeError
}

func TestPipelineOutcomesReadsTheOrganisation(t *testing.T) {
	server, requested := servePipelineOutcomes(t, http.StatusOK, pipelineOutcomeTestOrganisationBody)
	stdout, _, executeError := runPipelineOutcomesAgainst(t, server, "--window", "7d")
	if executeError != nil {
		t.Fatalf("pipeline outcomes: %v", executeError)
	}
	if *requested != "/api/v1/org/pipelines/outcomes?window=7d" {
		t.Errorf("requested %q", *requested)
	}
	lines := strings.Split(stdout, "\n")
	wantSummary := "12 runs finished in the last 7 days: 8 succeeded, 2 failed, 1 not run by Ankra, 1 cancelled. " +
		"27 % of the runs that reached a result were unsuccessful."
	if lines[0] != wantSummary {
		t.Fatalf("summary:\nwant %q\ngot  %q", wantSummary, lines[0])
	}
	for _, want := range []string{
		"REPOSITORY", "P95 WAIT", "P95 RUN TIME", "HINT",
		"acme/api", "100 % unsuccessful", "45 s", "1.5 h", "No run succeeded.",
		"acme/web", "0 % unsuccessful", "not known",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output lacks %q:\n%s", want, stdout)
		}
	}
	if strings.Index(stdout, "acme/api") > strings.Index(stdout, "acme/web") {
		t.Errorf("repositories must keep the platform's order, most unsuccessful first:\n%s", stdout)
	}
}

func TestPipelineOutcomesReadsOneRepositoryWithTheDefaultWindow(t *testing.T) {
	server, requested := servePipelineOutcomes(t, http.StatusOK, pipelineOutcomeTestRepositoryBody)
	stdout, _, executeError := runPipelineOutcomesAgainst(t, server, "--repository", testPipelineRepositoryID)
	if executeError != nil {
		t.Fatalf("pipeline outcomes: %v", executeError)
	}
	if *requested != "/api/v1/org/pipeline-repositories/"+testPipelineRepositoryID+"/pipeline-outcomes?window=24h" {
		t.Errorf("requested %q", *requested)
	}
	want := "3 runs finished in the last 24 hours: 2 succeeded, 1 not run by Ankra. " +
		"33 % of the runs that reached a result were unsuccessful.\n" +
		"\nWait to start (p95): not known\n" +
		"Run time (p95): 4 min\n" +
		"Hint: Ankra could not run 1 run. That is a platform problem, not your pipeline.\n"
	if stdout != want {
		t.Fatalf("output:\nwant:\n%s\ngot:\n%s", want, stdout)
	}
}

const pipelineOutcomeTestHoldupBody = `{"window":"7d","from":"2026-12-21T00:00:00Z",
	"to":"2026-12-28T00:00:00Z","bucket_seconds":10800,
	"totals":{"runs":80,"succeeded":80,"failed":0,"infra_error":0,"timed_out":0,"cancelled":0,"skipped":0},
	"buckets":[],
	"repositories":[{"repository_id":"` + testPipelineRepositoryID + `","full_name":"acme/api",
	"p95_queue_seconds":20,"p95_duration_seconds":420,
	"runs":80,"succeeded":80,"failed":0,"infra_error":0,"timed_out":0,"cancelled":0,"skipped":0}],
	"holdup":{"standing":"found","runs_read":80,"stage":"pan-checks","runs_with_stage":74,"runs_held_up":63,
	"median_run_seconds":379,"median_sooner_seconds":118,"median_wait_seconds":43,"median_work_seconds":321,
	"runs_retried":0,
	"wait":{"slot_seconds":2,"node_room_seconds":18,"volume_seconds":1,"image_pull_seconds":31},
	"limit":"cpu","wait_is_ankras":null,"cpu_limit":"4","cpu_throttled_share":0.24,"suggested_cpu":"6",
	"suggested_cpu_request":"2","suggested_memory":null,
	"finding":"pan-checks decides how long runs take: it held up 63 of the 74 runs it ran in.",
	"advice":"In .ankra/pipeline.yaml set its resources.cpu to 6."}}`

func TestPipelineOutcomesNamesTheStageThatHoldsTheRunsUp(t *testing.T) {
	server, _ := servePipelineOutcomes(t, http.StatusOK, pipelineOutcomeTestHoldupBody)
	stdout, _, executeError := runPipelineOutcomesAgainst(t, server, "--repository", testPipelineRepositoryID,
		"--window", "7d")
	if executeError != nil {
		t.Fatalf("pipeline outcomes: %v", executeError)
	}
	want := "Run time (p95): 7 min\nHoldup: pan-checks decides how long runs take: it held up 63 of the 74 " +
		"runs it ran in. In .ankra/pipeline.yaml set its resources.cpu to 6.\n"
	if !strings.HasSuffix(stdout, want) {
		t.Fatalf("output:\nwant suffix:\n%s\ngot:\n%s", want, stdout)
	}
}

func TestPipelineOutcomeHoldupLineSaysNothingWithoutAStage(t *testing.T) {
	finding := "build decides how long runs take."
	for _, holdup := range []*client.PipelineOutcomeHoldup{
		nil,
		{Standing: client.PipelineHoldupNoClearStage, RunsRead: 75},
		{Standing: client.PipelineHoldupTooFewRuns, RunsRead: 3},
		{Standing: client.PipelineHoldupUnknown},
		{Standing: client.PipelineHoldupFound},
		{Standing: client.PipelineHoldupNoClearStage, Finding: &finding},
	} {
		if line := pipelineOutcomeHoldupLine(holdup); line != "" {
			t.Fatalf("%+v printed %q", holdup, line)
		}
	}
	if line := pipelineOutcomeHoldupLine(&client.PipelineOutcomeHoldup{Standing: client.PipelineHoldupFound,
		Finding: &finding}); line != finding {
		t.Fatalf("a finding without advice is printed alone, got %q", line)
	}
}

func TestPipelineOutcomesJSONPassesTheBodyThrough(t *testing.T) {
	server, _ := servePipelineOutcomes(t, http.StatusOK, pipelineOutcomeTestOrganisationBody)
	stdout, _, executeError := runPipelineOutcomesAgainst(t, server, "--window", "7d", "-o", "json")
	if executeError != nil {
		t.Fatalf("pipeline outcomes -o json: %v", executeError)
	}
	for _, want := range []string{`"added_later": "kept"`, `"p95_queue_seconds": null`, `"infra_error": 1`} {
		if !strings.Contains(stdout, want) {
			t.Errorf("JSON lacks %s:\n%s", want, stdout)
		}
	}
}

func TestPipelineOutcomesRefusesAnUnknownWindow(t *testing.T) {
	server, requested := servePipelineOutcomes(t, http.StatusOK, pipelineOutcomeTestOrganisationBody)
	_, _, executeError := runPipelineOutcomesAgainst(t, server, "--window", "90d")
	if executeError == nil || exitCodeFor(executeError) != exitUsage {
		t.Fatalf("error = %v, want a usage error", executeError)
	}
	if !strings.Contains(executeError.Error(), "24h, 7d, 30d") {
		t.Errorf("error = %v, want it to name the windows", executeError)
	}
	if *requested != "" {
		t.Errorf("an invalid window must not reach the platform, requested %q", *requested)
	}
}

func TestPipelineOutcomesReportsAPlatformWithoutTheRoute(t *testing.T) {
	server, _ := servePipelineOutcomes(t, http.StatusNotFound, `{"detail":"Not Found"}`)
	_, _, executeError := runPipelineOutcomesAgainst(t, server)
	if executeError == nil || exitCodeFor(executeError) != exitNotFound ||
		!strings.Contains(executeError.Error(), "does not report pipeline outcomes") {
		t.Fatalf("error = %v, want a not-found naming the missing report", executeError)
	}
}

func TestPipelineOutcomesRelaysARoleDenial(t *testing.T) {
	server, _ := servePipelineOutcomes(t, http.StatusForbidden,
		`{"detail":"permission_denied","permission":"pipelines.read"}`)
	_, _, executeError := runPipelineOutcomesAgainst(t, server)
	if executeError == nil || exitCodeFor(executeError) != exitForbidden ||
		!strings.Contains(executeError.Error(), "pipelines.read") {
		t.Fatalf("error = %v, want exit %d naming pipelines.read", executeError, exitForbidden)
	}
}

func TestPipelineOutcomesRelaysThePlatformsRefusalSentence(t *testing.T) {
	sentence := "You need the pipelines.read permission to read pipelines."
	server, _ := servePipelineOutcomes(t, http.StatusForbidden, `{"detail":"`+sentence+`"}`)
	_, _, executeError := runPipelineOutcomesAgainst(t, server, "--repository", testPipelineRepositoryID)
	if executeError == nil || !strings.Contains(executeError.Error(), sentence) {
		t.Fatalf("error = %v, want the platform's sentence", executeError)
	}
}

func TestPipelineOutcomeSummaryWithoutAResult(t *testing.T) {
	if got := pipelineOutcomeSummary(client.PipelineOutcomeHistory{Window: "30d"}); got !=
		"No pipeline run finished in the last 30 days." {
		t.Errorf("idle summary = %q", got)
	}
	got := pipelineOutcomeSummary(client.PipelineOutcomeHistory{Window: "24h",
		Totals: client.PipelineOutcomeCounts{Runs: 2, Cancelled: 1, Skipped: 1}})
	if got != "2 runs finished in the last 24 hours: 1 cancelled, 1 skipped." {
		t.Errorf("summary = %q, want no unsuccessful share when no run reached a result", got)
	}
	if result := pipelineOutcomeResult(client.PipelineOutcomeCounts{Runs: 1, Cancelled: 1}); result != "no result yet" {
		t.Errorf("result = %q, want no result yet, never 0 %%", result)
	}
}

func TestPipelineOutcomeRepositoryHint(t *testing.T) {
	longQueue := int64(pipelineOutcomeLongQueueSeconds + 1)
	for name, testCase := range map[string]struct {
		repository client.PipelineOutcomeRepository
		want       string
	}{
		"every run failing": {client.PipelineOutcomeRepository{
			PipelineOutcomeCounts: client.PipelineOutcomeCounts{Failed: 3}},
			"No run succeeded. The pipeline definition, a secret or a setting it needs may be wrong."},
		"too few runs to call a pattern": {client.PipelineOutcomeRepository{
			PipelineOutcomeCounts: client.PipelineOutcomeCounts{Failed: 2}}, ""},
		"timeouts": {client.PipelineOutcomeRepository{
			PipelineOutcomeCounts: client.PipelineOutcomeCounts{Succeeded: 6, TimedOut: 2}},
			"Runs keep timing out. A stage may hang, or its timeout may be too short for what it does."},
		"runs Ankra could not start": {client.PipelineOutcomeRepository{
			PipelineOutcomeCounts: client.PipelineOutcomeCounts{Succeeded: 5, InfraError: 2}},
			"Ankra could not run 2 runs. That is a platform problem, not your pipeline."},
		"a long wait": {client.PipelineOutcomeRepository{P95QueueSeconds: &longQueue,
			PipelineOutcomeCounts: client.PipelineOutcomeCounts{Succeeded: 5}},
			"Runs wait a long time to start. The CI cluster may need more build slots."},
		"nothing stands out": {client.PipelineOutcomeRepository{
			PipelineOutcomeCounts: client.PipelineOutcomeCounts{Succeeded: 5, Failed: 1}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := pipelineOutcomeRepositoryHint(testCase.repository); got != testCase.want {
				t.Errorf("hint = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestDescribePipelineOutcomeSeconds(t *testing.T) {
	for _, testCase := range []struct {
		seconds *int64
		want    string
	}{
		{nil, "not known"},
		{pointerToInt64(0), "0 s"},
		{pointerToInt64(45), "45 s"},
		{pointerToInt64(240), "4 min"},
		{pointerToInt64(3569), "59 min"},
		{pointerToInt64(3590), "1 h"},
		{pointerToInt64(3600), "1 h"},
		{pointerToInt64(5400), "1.5 h"},
	} {
		if got := describePipelineOutcomeSeconds(testCase.seconds); got != testCase.want {
			t.Errorf("describePipelineOutcomeSeconds(%v) = %q, want %q", testCase.seconds, got, testCase.want)
		}
	}
	for value, want := range map[float64]string{2.5: "2.5 %", 9.94: "9.9 %", 9.96: "10 %", 0: "0 %", 33.4: "33 %"} {
		if got := formatOutcomePercent(value); got != want {
			t.Errorf("formatOutcomePercent(%v) = %q, want %q", value, got, want)
		}
	}
}

func pointerToInt64(value int64) *int64 {
	return &value
}
