package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const pipelineOutcomeTestBody = `{"window":"7d","from":"2026-11-23T00:00:00Z","to":"2026-11-30T00:00:00Z",
	"bucket_seconds":10800,
	"totals":{"runs":5,"succeeded":3,"failed":1,"infra_error":1,"timed_out":0,"cancelled":0,"skipped":0},
	"buckets":[{"start":"2026-11-23T00:00:00Z","runs":5,"succeeded":3,"failed":1,"infra_error":1,
	"timed_out":0,"cancelled":0,"skipped":0}],
	"repositories":[{"repository_id":"repo-1","full_name":"acme/api","p95_queue_seconds":null,
	"p95_duration_seconds":240,"runs":5,"succeeded":3,"failed":1,"infra_error":1,"timed_out":0,
	"cancelled":0,"skipped":0}],"added_later":true}`

func TestGetPipelineOutcomeHistoryAddressesTheOrganisationOrOnePipeline(t *testing.T) {
	for name, testCase := range map[string]struct {
		selector PipelineSelector
		window   string
		path     string
		query    string
	}{
		"organisation": {selector: PipelineSelector{}, window: "24h",
			path: "/api/v1/org/pipelines/outcomes", query: "window=24h"},
		"repository": {selector: PipelineSelector{RepositoryID: "repo-1"}, window: "7d",
			path: "/api/v1/org/pipeline-repositories/repo-1/pipeline-outcomes", query: "window=7d"},
		"application": {selector: PipelineSelector{ApplicationID: "app-1"},
			path: "/api/v1/org/applications/app-1/pipeline-outcomes", query: ""},
	} {
		t.Run(name, func(t *testing.T) {
			capturedPath, capturedQuery := "", ""
			testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
				capturedPath, capturedQuery = request.URL.Path, request.URL.RawQuery
				_, _ = fmt.Fprint(writer, pipelineOutcomeTestBody)
			})
			history, readError := testClient.GetPipelineOutcomeHistory(context.Background(),
				testCase.selector, testCase.window)
			if readError != nil {
				t.Fatalf("GetPipelineOutcomeHistory: %v", readError)
			}
			if capturedPath != testCase.path || capturedQuery != testCase.query {
				t.Errorf("requested %q?%q, want %q?%q", capturedPath, capturedQuery, testCase.path, testCase.query)
			}
			if history.Totals.Runs != 5 || history.BucketSeconds != 10800 || len(history.Buckets) != 1 ||
				len(history.Repositories) != 1 || history.Repositories[0].P95QueueSeconds != nil ||
				history.Repositories[0].P95DurationSeconds == nil || *history.Repositories[0].P95DurationSeconds != 240 ||
				history.Repositories[0].InfraError != 1 {
				t.Fatalf("decoded = %+v", history)
			}
			if !strings.Contains(string(history.RawJSON()), `"added_later":true`) {
				t.Errorf("raw document lost a field the CLI does not declare: %s", history.RawJSON())
			}
		})
	}
}

func TestGetPipelineOutcomeHistoryTreatsA404AsUnavailable(t *testing.T) {
	testClient := newTestClient(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(writer, `{"detail":"Not Found"}`)
	})
	_, readError := testClient.GetPipelineOutcomeHistory(context.Background(),
		PipelineSelector{ApplicationID: "app-1"}, "24h")
	if !errors.Is(readError, ErrPipelineOutcomesUnavailable) {
		t.Fatalf("error = %v, want ErrPipelineOutcomesUnavailable", readError)
	}
}

func TestGetPipelineOutcomeHistoryRelaysARoleDenial(t *testing.T) {
	testClient := newTestClient(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprint(writer, `{"detail":"permission_denied","permission":"pipelines.read"}`)
	})
	_, readError := testClient.GetPipelineOutcomeHistory(context.Background(), PipelineSelector{}, "24h")
	var denied *PermissionDeniedError
	if !errors.As(readError, &denied) || denied.Permission != "pipelines.read" {
		t.Fatalf("error = %v, want a permission denial naming pipelines.read", readError)
	}
}

func TestPipelineOutcomeCountsUnsuccessfulPercent(t *testing.T) {
	if _, isKnown := (PipelineOutcomeCounts{Runs: 2, Cancelled: 1, Skipped: 1}).UnsuccessfulPercent(); isKnown {
		t.Error("runs that reached no result must have no rate, not 0 %")
	}
	rate, isKnown := (PipelineOutcomeCounts{Runs: 6, Succeeded: 3, Failed: 1, InfraError: 1, Cancelled: 1}).
		UnsuccessfulPercent()
	if !isKnown || rate != 40 {
		t.Errorf("rate = %v (%v), want 40", rate, isKnown)
	}
}
