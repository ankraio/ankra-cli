package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestListPipelineRunsHappyPath(t *testing.T) {
	var capturedPath, capturedQuery string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		capturedQuery = r.URL.RawQuery
		_, _ = fmt.Fprint(w, `{"runs":[{"id":"run-1","run_id":"umbrella-1","organisation_id":"org-1",
			"repository_id":"repo-1","application_id":"app-1","definition_id":"def-1","run_number":3,
			"trigger":"push","trigger_ref":"refs/heads/main","head_sha":"`+strings.Repeat("a", 40)+`",
			"base_sha":"","is_fork":false,"concurrency_group":"repo-1:main","status":"concluded",
			"outcome":"success","requested_by":"user:1","queued_at":"2026-09-01T00:00:00Z",
			"created_at":"2026-09-01T00:00:00Z","updated_at":"2026-09-01T00:00:00Z"}],"next_cursor":null}`)
	})

	list, err := testClient.ListPipelineRuns(context.Background(),
		PipelineSelector{ApplicationID: "app-1"}, ListPipelineRunsOptions{Status: "concluded", Limit: 10})
	if err != nil {
		t.Fatalf("ListPipelineRuns error = %v", err)
	}
	if capturedPath != "/api/v1/org/applications/app-1/pipeline-runs" {
		t.Errorf("path = %q", capturedPath)
	}
	if !strings.Contains(capturedQuery, "status=concluded") || !strings.Contains(capturedQuery, "limit=10") {
		t.Errorf("query = %q", capturedQuery)
	}
	if len(list.Runs) != 1 || list.Runs[0].ID != "run-1" || list.Runs[0].RunNumber != 3 {
		t.Fatalf("runs = %+v", list.Runs)
	}
	if list.NextCursor != nil {
		t.Errorf("next cursor = %v, want nil", list.NextCursor)
	}
}

func TestListPipelineRunsEmpty(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"runs":[],"next_cursor":null}`)
	})
	list, err := testClient.ListPipelineRuns(context.Background(), PipelineSelector{RepositoryID: "repo-1"}, ListPipelineRunsOptions{})
	if err != nil {
		t.Fatalf("ListPipelineRuns error = %v", err)
	}
	if len(list.Runs) != 0 {
		t.Fatalf("runs = %+v, want empty", list.Runs)
	}
}

func TestListPipelineRunsByRepositoryPath(t *testing.T) {
	var capturedPath string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		_, _ = fmt.Fprint(w, `{"runs":[],"next_cursor":null}`)
	})
	if _, err := testClient.ListPipelineRuns(context.Background(), PipelineSelector{RepositoryID: "repo-9"}, ListPipelineRunsOptions{}); err != nil {
		t.Fatalf("ListPipelineRuns error = %v", err)
	}
	if capturedPath != "/api/v1/org/pipeline-repositories/repo-9/pipeline-runs" {
		t.Errorf("path = %q", capturedPath)
	}
}

func TestGetPipelineRunNotFound(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"detail":"Pipeline run not found"}`)
	})
	_, err := testClient.GetPipelineRun(context.Background(), PipelineSelector{ApplicationID: "app-1"}, "missing-run")
	if err == nil {
		t.Fatal("expected an error")
	}
	// The server's sentinel text is rendered verbatim, so a caller cannot
	// tell "absent" from "belongs to another organisation" - matching the
	// route's own contract.
	if err.Error() != "Pipeline run not found" {
		t.Errorf("error = %q, want the server's sentinel text verbatim", err.Error())
	}
}

func TestCreatePipelineRunRequiresHeadSHA(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = fmt.Fprint(w, `{"detail":"A pipeline run needs the full commit sha to run at"}`)
	})
	_, err := testClient.CreatePipelineRun(context.Background(), PipelineSelector{ApplicationID: "app-1"},
		CreatePipelineRunRequest{Ref: "main"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if err.Error() != "A pipeline run needs the full commit sha to run at" {
		t.Errorf("error = %q", err.Error())
	}
}

// TestCreatePipelineRunPlanRefusalCarriesDiagnostics pins the
// PipelineValidationError shape the planner-refusal 422
// ({"detail": "...", "diagnostics": [...]}) decodes into, so a caller can
// show every diagnostic the planner recorded, not just the headline reason.
func TestCreatePipelineRunPlanRefusalCarriesDiagnostics(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = fmt.Fprint(w, `{"detail":"This pipeline definition has at least one fatal violation",
			"diagnostics":["pipeline_stages: stage \"build\" has no kind","pipeline_matrix: matrix leg 2 is empty"]}`)
	})
	_, err := testClient.CreatePipelineRun(context.Background(), PipelineSelector{ApplicationID: "app-1"},
		CreatePipelineRunRequest{HeadSHA: strings.Repeat("a", 40)})
	if err == nil {
		t.Fatal("expected an error")
	}
	var validationError *PipelineValidationError
	if !errors.As(err, &validationError) {
		t.Fatalf("error = %v (%T), want *PipelineValidationError", err, err)
	}
	if validationError.Reason != "This pipeline definition has at least one fatal violation" {
		t.Errorf("reason = %q", validationError.Reason)
	}
	if len(validationError.Diagnostics) != 2 {
		t.Fatalf("diagnostics = %v", validationError.Diagnostics)
	}
}

// TestPipelineScheduleValidationErrorFlattensPydanticShape pins the other
// 422 shape a schedule write can answer: pydantic's
// {"detail": [{"loc": [...], "msg": "..."}]}, which carries no diagnostics
// array and so must not be mistaken for a plan refusal.
func TestPipelineScheduleValidationErrorFlattensPydanticShape(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = fmt.Fprint(w, `{"detail":[{"loc":["body","cron"],"msg":"invalid cron expression"}]}`)
	})
	_, err := testClient.CreatePipelineSchedule(context.Background(), PipelineSelector{ApplicationID: "app-1"},
		CreatePipelineScheduleRequest{Cron: "not a cron"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "cron") || !strings.Contains(err.Error(), "invalid cron expression") {
		t.Errorf("error = %q, want it to name the field and the message", err.Error())
	}
	var validationError *PipelineValidationError
	if errors.As(err, &validationError) {
		t.Errorf("a pydantic validation error must not decode as *PipelineValidationError: %+v", validationError)
	}
}

func TestCancelPipelineRunAlreadyConcluded(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = fmt.Fprint(w, `{"detail":"This pipeline run has already concluded"}`)
	})
	_, err := testClient.CancelPipelineRun(context.Background(), PipelineSelector{ApplicationID: "app-1"}, "run-1", false)
	if err == nil || err.Error() != "This pipeline run has already concluded" {
		t.Fatalf("error = %v", err)
	}
}

// TestCancelPipelineRunSendsForceOnlyWhenAsked pins the force query: absent
// unless the caller asked for it, so an ordinary cancel still lets the run's
// finally stages run, and the run's cancelling flag is read back.
func TestCancelPipelineRunSendsForceOnlyWhenAsked(t *testing.T) {
	var queries []string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		_, _ = fmt.Fprint(w, `{"id":"run-1","run_number":7,"status":"running","cancelling":true}`)
	})
	run, err := testClient.CancelPipelineRun(context.Background(), PipelineSelector{ApplicationID: "app-1"}, "run-1", false)
	if err != nil {
		t.Fatalf("cancel error = %v", err)
	}
	if !run.Cancelling {
		t.Error("the run's cancelling flag was not read")
	}
	if _, err := testClient.CancelPipelineRun(context.Background(), PipelineSelector{ApplicationID: "app-1"}, "run-1", true); err != nil {
		t.Fatalf("forced cancel error = %v", err)
	}
	if len(queries) != 2 || queries[0] != "" || queries[1] != "force=true" {
		t.Errorf("queries = %q, want no query and then force=true", queries)
	}
}

func TestSelectorRequiresExactlyOneAddress(t *testing.T) {
	if _, err := (PipelineSelector{}).basePath(); !errors.Is(err, ErrPipelineSelectorRequired) {
		t.Errorf("empty selector error = %v, want ErrPipelineSelectorRequired", err)
	}
}

func TestListPipelineArtifactsEmpty(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"artifacts":[],"next_cursor":null}`)
	})
	list, err := testClient.ListPipelineArtifacts(context.Background(), PipelineSelector{ApplicationID: "app-1"}, "run-1",
		ListPipelineArtifactsOptions{})
	if err != nil {
		t.Fatalf("ListPipelineArtifacts error = %v", err)
	}
	if len(list.Artifacts) != 0 {
		t.Fatalf("artifacts = %+v, want empty", list.Artifacts)
	}
}

func TestListPipelineArtifactsDecodesKindStatusAndNullableStepID(t *testing.T) {
	var capturedPath string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		_, _ = fmt.Fprint(w, `{"artifacts":[
			{"id":"artifact-1","run_id":"run-1","step_id":"step-1","kind":"step_log","name":"step.log",
			 "content_type":"text/plain; charset=utf-8","size_bytes":512,"sha256":"deadbeef",
			 "status":"uploaded","error_message":"","expires_at":"2026-10-01T00:00:00Z",
			 "created_at":"2026-09-01T00:00:00Z","uploaded_at":"2026-09-01T00:05:00Z"},
			{"id":"artifact-2","run_id":"run-1","step_id":null,"kind":"artifact","name":"coverage.xml",
			 "content_type":"application/octet-stream","size_bytes":0,"sha256":"","status":"pending",
			 "error_message":"","expires_at":"2026-10-01T00:00:00Z","created_at":"2026-09-01T00:00:00Z",
			 "uploaded_at":null}
		],"next_cursor":null}`)
	})
	list, err := testClient.ListPipelineArtifacts(context.Background(), PipelineSelector{RepositoryID: "repo-1"}, "run-1",
		ListPipelineArtifactsOptions{})
	if err != nil {
		t.Fatalf("ListPipelineArtifacts error = %v", err)
	}
	if capturedPath != "/api/v1/org/pipeline-repositories/repo-1/pipeline-runs/run-1/artifacts" {
		t.Errorf("path = %q", capturedPath)
	}
	if len(list.Artifacts) != 2 {
		t.Fatalf("artifacts = %+v", list.Artifacts)
	}
	stepLog := list.Artifacts[0]
	if stepLog.Kind != PipelineArtifactKindStepLog || stepLog.Status != PipelineArtifactStatusUploaded {
		t.Errorf("step log artifact = %+v", stepLog)
	}
	if stepLog.StepID == nil || *stepLog.StepID != "step-1" {
		t.Errorf("step log artifact step id = %v, want \"step-1\"", stepLog.StepID)
	}
	declared := list.Artifacts[1]
	if declared.Kind != PipelineArtifactKindArtifact || declared.Status != PipelineArtifactStatusPending {
		t.Errorf("declared artifact = %+v", declared)
	}
	if declared.StepID != nil {
		t.Errorf("declared artifact step id = %v, want nil (a run-level object)", declared.StepID)
	}
}

func TestListPipelineArtifactsSendsCursorAndLimit(t *testing.T) {
	var capturedCursor, capturedLimit string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		capturedCursor = r.URL.Query().Get("cursor")
		capturedLimit = r.URL.Query().Get("limit")
		_, _ = fmt.Fprint(w, `{"artifacts":[],"next_cursor":"cursor-2"}`)
	})
	list, err := testClient.ListPipelineArtifacts(context.Background(), PipelineSelector{ApplicationID: "app-1"}, "run-1",
		ListPipelineArtifactsOptions{Cursor: "cursor-1", Limit: 100})
	if err != nil {
		t.Fatalf("ListPipelineArtifacts error = %v", err)
	}
	if capturedCursor != "cursor-1" || capturedLimit != "100" {
		t.Errorf("query cursor = %q, limit = %q, want \"cursor-1\" and \"100\"", capturedCursor, capturedLimit)
	}
	if list.NextCursor == nil || *list.NextCursor != "cursor-2" {
		t.Errorf("next cursor = %v, want the server's own", list.NextCursor)
	}
}

func TestListPipelineArtifactsOmitsUnsetPaging(t *testing.T) {
	var capturedRawQuery string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		capturedRawQuery = r.URL.RawQuery
		_, _ = fmt.Fprint(w, `{"artifacts":[],"next_cursor":null}`)
	})
	if _, err := testClient.ListPipelineArtifacts(context.Background(), PipelineSelector{ApplicationID: "app-1"}, "run-1",
		ListPipelineArtifactsOptions{}); err != nil {
		t.Fatalf("ListPipelineArtifacts error = %v", err)
	}
	if capturedRawQuery != "" {
		t.Errorf("raw query = %q, want none so the server chooses its own page", capturedRawQuery)
	}
}

func TestDownloadPipelineArtifactNotFound(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"detail":"Pipeline artifact not found"}`)
	})
	var buf strings.Builder
	err := testClient.DownloadPipelineArtifact(context.Background(), PipelineSelector{ApplicationID: "app-1"}, "artifact-1", &buf)
	if err == nil || err.Error() != "Pipeline artifact not found" {
		t.Fatalf("error = %v, want the server's sentinel text verbatim", err)
	}
	// The status code rides along so a caller with somewhere else to look -
	// `pipeline logs` and the platform's retained log stream - can tell a
	// missing artifact from a refusal it has to report.
	var downloadRefusal *PipelineArtifactDownloadError
	if !errors.As(err, &downloadRefusal) || downloadRefusal.StatusCode != http.StatusNotFound {
		t.Fatalf("error = %v (%T), want a *PipelineArtifactDownloadError carrying 404", err, err)
	}
}

func TestDownloadPipelineArtifactNotYetUploaded(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = fmt.Fprint(w, `{"detail":"This artifact has not been uploaded yet"}`)
	})
	var buf strings.Builder
	err := testClient.DownloadPipelineArtifact(context.Background(), PipelineSelector{ApplicationID: "app-1"}, "artifact-1", &buf)
	if err == nil || err.Error() != "This artifact has not been uploaded yet" {
		t.Fatalf("error = %v, want the server's 409 sentinel text verbatim", err)
	}
}

func TestDownloadPipelineArtifactHappyPathStreamsTheBody(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/org/applications/app-1/artifacts/artifact-1/download" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, "line one\nline two\n")
	})
	var buf strings.Builder
	err := testClient.DownloadPipelineArtifact(context.Background(), PipelineSelector{ApplicationID: "app-1"}, "artifact-1", &buf)
	if err != nil {
		t.Fatalf("DownloadPipelineArtifact error = %v", err)
	}
	if buf.String() != "line one\nline two\n" {
		t.Errorf("body = %q", buf.String())
	}
}

func TestListPipelineFindingsHappyPath(t *testing.T) {
	var capturedPath string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		_, _ = fmt.Fprint(w, `{"findings":[{"id":"finding-1","run_id":"run-1","step_id":"step-1",
			"head_sha":"`+strings.Repeat("a", 40)+`","tool":"trivy","severity":"CRITICAL",
			"identity_hash":"hash-1","rule_id":"","cve_id":"CVE-2026-1234","package_name":"openssl",
			"package_version":"1.0.0","fixed_version":"1.0.1","path":"","line":null,
			"title":"OpenSSL vulnerability","detail":{},"first_seen_run_id":"run-1",
			"first_seen_at":"2026-09-01T00:00:00Z","created_at":"2026-09-01T00:00:00Z",
			"updated_at":"2026-09-01T00:00:00Z"}]}`)
	})
	list, err := testClient.ListPipelineFindings(context.Background(), PipelineSelector{ApplicationID: "app-1"}, "run-1")
	if err != nil {
		t.Fatalf("ListPipelineFindings error = %v", err)
	}
	if capturedPath != "/api/v1/org/applications/app-1/pipeline-runs/run-1/findings" {
		t.Errorf("path = %q", capturedPath)
	}
	if len(list.Findings) != 1 || list.Findings[0].Tool != PipelineFindingToolTrivy ||
		list.Findings[0].Severity != PipelineFindingSeverityCritical {
		t.Fatalf("findings = %+v", list.Findings)
	}
	if list.Findings[0].CVEID == nil || *list.Findings[0].CVEID != "CVE-2026-1234" {
		t.Errorf("cve id = %v", list.Findings[0].CVEID)
	}
}

func TestListPipelineFindingsEmptyRunHasNoScanStep(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"findings":[]}`)
	})
	list, err := testClient.ListPipelineFindings(context.Background(), PipelineSelector{RepositoryID: "repo-1"}, "run-1")
	if err != nil {
		t.Fatalf("ListPipelineFindings error = %v", err)
	}
	if len(list.Findings) != 0 {
		t.Fatalf("findings = %+v, want empty", list.Findings)
	}
}

func TestListPipelineFindingsRunNotFound(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"detail":"Pipeline run not found"}`)
	})
	_, err := testClient.ListPipelineFindings(context.Background(), PipelineSelector{ApplicationID: "app-1"}, "missing-run")
	if err == nil || err.Error() != "Pipeline run not found" {
		t.Fatalf("error = %v, want the server's sentinel text verbatim", err)
	}
}

func TestValidatePipelineDefinitionEmptySpecValidatesStored(t *testing.T) {
	var capturedBody string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		capturedBody = string(body)
		_, _ = fmt.Fprint(w, `{"severity":"ok","violations":[],"events":[]}`)
	})
	validation, err := testClient.ValidatePipelineDefinition(context.Background(), PipelineSelector{ApplicationID: "app-1"}, "", nil)
	if err != nil {
		t.Fatalf("ValidatePipelineDefinition error = %v", err)
	}
	if validation.Severity != "ok" {
		t.Errorf("severity = %q", validation.Severity)
	}
	if !strings.Contains(capturedBody, `"spec_yaml":""`) {
		t.Errorf("body = %q, want an explicit empty spec_yaml", capturedBody)
	}
	if strings.Contains(capturedBody, "changed_files") {
		t.Errorf("body = %q, want no changed_files when none were named", capturedBody)
	}
}

// TestValidatePipelineDefinitionSendsTheDryRunDiff pins --changed-file's wire
// half: the named paths travel as changed_files.
func TestValidatePipelineDefinitionSendsTheDryRunDiff(t *testing.T) {
	var capturedBody string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		capturedBody = string(body)
		_, _ = fmt.Fprint(w, `{"severity":"ok","violations":[],"events":[]}`)
	})
	if _, err := testClient.ValidatePipelineDefinition(context.Background(), PipelineSelector{RepositoryID: "repo-1"},
		"", []string{"frontend/app.ts", ".ankra/pipeline.yaml"}); err != nil {
		t.Fatalf("ValidatePipelineDefinition error = %v", err)
	}
	if !strings.Contains(capturedBody, `"changed_files":["frontend/app.ts",".ankra/pipeline.yaml"]`) {
		t.Errorf("body = %q, want the changed files", capturedBody)
	}
}

// TestValidatePipelineDefinitionKeepsEachStepsNetworkTier pins the field a
// dry run answers with what each step will be allowed to reach. Dropping it
// at decode is silent - the plan still prints, one column short - so the
// decode is asserted rather than left to the command tests.
func TestValidatePipelineDefinitionKeepsEachStepsNetworkTier(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"severity":"ok","violations":[],"events":[{"event":"push","run":true,
			"steps":[{"step_key":"build","stage":"build","kind":"build","network":"egress-https",
			"depends_on":["checkout"],"run_condition":"on_success","timeout_seconds":1800}],
			"skipped":[],"diagnostics":[]}]}`)
	})
	validation, err := testClient.ValidatePipelineDefinition(context.Background(),
		PipelineSelector{RepositoryID: "repo-1"}, "", nil)
	if err != nil {
		t.Fatalf("ValidatePipelineDefinition error = %v", err)
	}
	if len(validation.Events) != 1 || len(validation.Events[0].Steps) != 1 {
		t.Fatalf("validation = %+v", validation)
	}
	if validation.Events[0].Steps[0].Network != "egress-https" {
		t.Errorf("network = %q, want the resolved tier", validation.Events[0].Steps[0].Network)
	}
}

// TestValidatePipelineDefinitionOlderPlatformSendsNoNetworkTier records that
// an absent field decodes as "", the value the printer reads as "this Ankra
// does not resolve tiers" rather than as a step planned with no egress.
func TestValidatePipelineDefinitionOlderPlatformSendsNoNetworkTier(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"severity":"ok","violations":[],"events":[{"event":"push","run":true,
			"steps":[{"step_key":"build","stage":"build","kind":"build","depends_on":[],
			"run_condition":"on_success","timeout_seconds":1800}],"skipped":[],"diagnostics":[]}]}`)
	})
	validation, err := testClient.ValidatePipelineDefinition(context.Background(),
		PipelineSelector{RepositoryID: "repo-1"}, "", nil)
	if err != nil {
		t.Fatalf("ValidatePipelineDefinition error = %v", err)
	}
	if validation.Events[0].Steps[0].Network != "" {
		t.Errorf("network = %q, want an empty tier", validation.Events[0].Steps[0].Network)
	}
}

func TestUpdatePipelineScheduleOnlyChangedFieldsCross(t *testing.T) {
	var capturedBody string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		capturedBody = string(body)
		_, _ = fmt.Fprint(w, `{"id":"sched-1","repository_id":"repo-1","cron":"0 0 * * *","timezone":"UTC","ref":"main",
			"inputs":{},"enabled":false,"created_at":"2026-09-01T00:00:00Z","updated_at":"2026-09-01T00:00:00Z"}`)
	})
	enabled := false
	schedule, err := testClient.UpdatePipelineSchedule(context.Background(), PipelineSelector{ApplicationID: "app-1"},
		"sched-1", UpdatePipelineScheduleRequest{Enabled: &enabled})
	if err != nil {
		t.Fatalf("UpdatePipelineSchedule error = %v", err)
	}
	if schedule.Enabled {
		t.Errorf("enabled = %v, want false", schedule.Enabled)
	}
	// Only "enabled" was set on the request, so the body must not carry
	// cron/timezone/ref/inputs at all - the server contract is "an omitted
	// field leaves the stored value alone".
	for _, field := range []string{"cron", "timezone", "ref", "inputs"} {
		if strings.Contains(capturedBody, `"`+field+`"`) {
			t.Errorf("body = %q, must not carry unset field %q", capturedBody, field)
		}
	}
}

func TestDeletePipelineScheduleNotFound(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"detail":"Pipeline schedule not found"}`)
	})
	err := testClient.DeletePipelineSchedule(context.Background(), PipelineSelector{ApplicationID: "app-1"}, "sched-missing")
	if err == nil || err.Error() != "Pipeline schedule not found" {
		t.Fatalf("error = %v", err)
	}
}

func TestConnectPipelineRepositoryHappyPath(t *testing.T) {
	var capturedPath, capturedBody string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		body, _ := io.ReadAll(r.Body)
		capturedBody = string(body)
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprint(w, `{"id":"repo-1","organisation_id":"org-1","provider":"github","owner":"acme",
			"name":"webapp","credential_name":"github-app","default_branch":"main","application_id":null,
			"created_at":"2026-09-01T00:00:00Z","updated_at":"2026-09-01T00:00:00Z",
			"definition":{"status":"recorded","detail":"Recorded the committed .ankra/pipeline.yaml as the pipeline definition of record.",
			"definition_id":"def-1","spec_hash":"sha256:abc","violations":[],"read_error":null}}`)
	})
	result, err := testClient.ConnectPipelineRepository(context.Background(), ConnectPipelineRepositoryRequest{
		Provider: "github", Owner: "acme", Name: "webapp", CredentialName: "github-app",
	})
	if err != nil {
		t.Fatalf("ConnectPipelineRepository error = %v", err)
	}
	if capturedPath != "/api/v1/org/pipelines/repositories" {
		t.Errorf("path = %q", capturedPath)
	}
	if !strings.Contains(capturedBody, `"provider":"github"`) || !strings.Contains(capturedBody, `"owner":"acme"`) {
		t.Errorf("body = %q", capturedBody)
	}
	if result.ID != "repo-1" || result.Owner != "acme" || result.Name != "webapp" {
		t.Fatalf("result = %+v", result)
	}
	if result.Definition.Status != "recorded" || result.Definition.DefinitionID == nil || *result.Definition.DefinitionID != "def-1" {
		t.Errorf("definition = %+v", result.Definition)
	}
}

// TestConnectPipelineRepositoryAlreadyConnectedCarriesTheExistingID pins the
// 409 shape go/internal/pipelineapi/repositories.go writeRepositoryError
// answers for a duplicate connect: the sentence, plus the existing
// repository's id as its own field so a caller does not have to parse the
// sentence to act on it.
func TestConnectPipelineRepositoryAlreadyConnectedCarriesTheExistingID(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = fmt.Fprint(w, `{"detail":"This repository is already connected to pipelines (repository repo-existing)",
			"repository_id":"repo-existing"}`)
	})
	_, err := testClient.ConnectPipelineRepository(context.Background(), ConnectPipelineRepositoryRequest{
		Provider: "github", Owner: "acme", Name: "webapp",
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	var alreadyConnected *PipelineRepositoryAlreadyConnectedError
	if !errors.As(err, &alreadyConnected) {
		t.Fatalf("error = %v (%T), want *PipelineRepositoryAlreadyConnectedError", err, err)
	}
	if alreadyConnected.RepositoryID != "repo-existing" {
		t.Errorf("repository id = %q", alreadyConnected.RepositoryID)
	}
	if !strings.Contains(alreadyConnected.Error(), "already connected") {
		t.Errorf("error text = %q, want the server's sentence verbatim", alreadyConnected.Error())
	}
}

// TestConnectPipelineRepositoryUnknownProviderFlattensPydanticShape pins that
// the HTTP-layer provider-enum refusal (pyvalidation.Enum, decoded ahead of
// the usecase) - the pydantic v2 {"detail": [{"loc": [...], "msg": "..."}]}
// shape - is not mistaken for either the duplicate-connect 409 or the
// planner-refusal shape.
func TestConnectPipelineRepositoryUnknownProviderFlattensPydanticShape(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = fmt.Fprint(w, `{"detail":[{"loc":["body","provider"],"msg":"value is not a valid enumeration member"}]}`)
	})
	_, err := testClient.ConnectPipelineRepository(context.Background(), ConnectPipelineRepositoryRequest{
		Provider: "svn", Owner: "acme", Name: "webapp",
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "provider") || !strings.Contains(err.Error(), "enumeration") {
		t.Errorf("error = %q, want it to name the field and the message", err.Error())
	}
	var alreadyConnected *PipelineRepositoryAlreadyConnectedError
	if errors.As(err, &alreadyConnected) {
		t.Errorf("a provider refusal must not decode as *PipelineRepositoryAlreadyConnectedError: %+v", alreadyConnected)
	}
}

func TestConnectPipelineRepositoryIdentityRequired(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = fmt.Fprint(w, `{"detail":"A pipeline repository needs an owner and a name"}`)
	})
	_, err := testClient.ConnectPipelineRepository(context.Background(), ConnectPipelineRepositoryRequest{Provider: "github"})
	if err == nil || err.Error() != "A pipeline repository needs an owner and a name" {
		t.Fatalf("error = %v, want the sentinel text verbatim", err)
	}
}

func TestListPipelineRepositoriesHappyPath(t *testing.T) {
	var capturedPath, capturedQuery string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		capturedQuery = r.URL.RawQuery
		_, _ = fmt.Fprint(w, `{"repositories":[{"id":"repo-1","organisation_id":"org-1","provider":"github",
			"owner":"acme","name":"webapp","credential_name":"github-app","default_branch":"main",
			"application_id":null,"created_at":"2026-09-01T00:00:00Z","updated_at":"2026-09-01T00:00:00Z"}],
			"next_cursor":null}`)
	})
	list, err := testClient.ListPipelineRepositories(context.Background(),
		ListPipelineRepositoriesOptions{Provider: "github", Limit: 10})
	if err != nil {
		t.Fatalf("ListPipelineRepositories error = %v", err)
	}
	if capturedPath != "/api/v1/org/pipelines/repositories" {
		t.Errorf("path = %q", capturedPath)
	}
	if !strings.Contains(capturedQuery, "provider=github") || !strings.Contains(capturedQuery, "limit=10") {
		t.Errorf("query = %q", capturedQuery)
	}
	if len(list.Repositories) != 1 || list.Repositories[0].ID != "repo-1" {
		t.Fatalf("repositories = %+v", list.Repositories)
	}
	if list.NextCursor != nil {
		t.Errorf("next cursor = %v, want nil", list.NextCursor)
	}
}

// TestListPipelineRepositoriesSendsTheIdentityFilterAndReadsTheTrain pins
// the lookup a checkout makes from its origin (cluster ankra-q573dh.37): the
// owner and name ride the query, and the merge train settings decode when
// the platform sends them and stay nil (unknown) when it does not.
func TestListPipelineRepositoriesSendsTheIdentityFilterAndReadsTheTrain(t *testing.T) {
	var capturedQuery string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		capturedQuery = r.URL.RawQuery
		_, _ = fmt.Fprint(w, `{"repositories":[{"id":"repo-1","provider":"github","owner":"acme","name":"webapp",
			"merge_train_enabled":true,"merge_train_max_cars":2},
			{"id":"repo-2","provider":"github","owner":"acme","name":"legacy"}],"next_cursor":null}`)
	})
	list, err := testClient.ListPipelineRepositories(context.Background(),
		ListPipelineRepositoriesOptions{Provider: "github", Owner: "acme", Name: "webapp"})
	if err != nil {
		t.Fatalf("ListPipelineRepositories error = %v", err)
	}
	if !strings.Contains(capturedQuery, "owner=acme") || !strings.Contains(capturedQuery, "name=webapp") {
		t.Errorf("query = %q, want owner and name sent", capturedQuery)
	}
	withTrain, withoutTrain := list.Repositories[0], list.Repositories[1]
	if withTrain.MergeTrainEnabled == nil || !*withTrain.MergeTrainEnabled ||
		withTrain.MergeTrainMaxCars == nil || *withTrain.MergeTrainMaxCars != 2 {
		t.Errorf("train settings = %v/%v, want on with 2 cars", withTrain.MergeTrainEnabled, withTrain.MergeTrainMaxCars)
	}
	if withoutTrain.MergeTrainEnabled != nil || withoutTrain.MergeTrainMaxCars != nil {
		t.Errorf("an older platform's row must leave the train unknown, got %v/%v",
			withoutTrain.MergeTrainEnabled, withoutTrain.MergeTrainMaxCars)
	}
}

func TestListPipelineRepositoriesEmpty(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"repositories":[],"next_cursor":null}`)
	})
	list, err := testClient.ListPipelineRepositories(context.Background(), ListPipelineRepositoriesOptions{})
	if err != nil {
		t.Fatalf("ListPipelineRepositories error = %v", err)
	}
	if len(list.Repositories) != 0 {
		t.Fatalf("repositories = %+v, want empty", list.Repositories)
	}
}

func TestGetPipelineRepositoryHappyPath(t *testing.T) {
	var capturedPath string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		_, _ = fmt.Fprint(w, `{"id":"repo-1","organisation_id":"org-1","provider":"gitlab","owner":"acme",
			"name":"webapp","credential_name":"","default_branch":"develop","application_id":"app-1",
			"created_at":"2026-09-01T00:00:00Z","updated_at":"2026-09-01T00:00:00Z"}`)
	})
	repository, err := testClient.GetPipelineRepository(context.Background(), "repo-1")
	if err != nil {
		t.Fatalf("GetPipelineRepository error = %v", err)
	}
	if capturedPath != "/api/v1/org/pipelines/repositories/repo-1" {
		t.Errorf("path = %q", capturedPath)
	}
	if repository.DefaultBranch != "develop" || repository.ApplicationID == nil || *repository.ApplicationID != "app-1" {
		t.Fatalf("repository = %+v", repository)
	}
}

func TestGetPipelineRepositoryNotFound(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"detail":"Pipeline repository not found"}`)
	})
	_, err := testClient.GetPipelineRepository(context.Background(), "repo-missing")
	if err == nil || err.Error() != "Pipeline repository not found" {
		t.Fatalf("error = %v, want the sentinel text verbatim", err)
	}
}

// TestConnectPipelineRepositoryWithApplicationAndCluster pins that
// --application/--cluster (cluster PR #2509) round-trip through the request
// body and the response's application_id/cluster_id fields.
func TestConnectPipelineRepositoryWithApplicationAndCluster(t *testing.T) {
	var capturedBody string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		capturedBody = string(body)
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprint(w, `{"id":"repo-1","organisation_id":"org-1","provider":"github","owner":"acme",
			"name":"webapp","credential_name":"","default_branch":"main","application_id":"app-1",
			"cluster_id":"cluster-1","created_at":"2026-09-01T00:00:00Z","updated_at":"2026-09-01T00:00:00Z",
			"definition":{"status":"absent","detail":"no file","definition_id":null,"spec_hash":null,"violations":[],"read_error":null}}`)
	})
	result, err := testClient.ConnectPipelineRepository(context.Background(), ConnectPipelineRepositoryRequest{
		Provider: "github", Owner: "acme", Name: "webapp", ApplicationID: "app-1", ClusterID: "cluster-1",
	})
	if err != nil {
		t.Fatalf("ConnectPipelineRepository error = %v", err)
	}
	if !strings.Contains(capturedBody, `"application_id":"app-1"`) || !strings.Contains(capturedBody, `"cluster_id":"cluster-1"`) {
		t.Errorf("body = %q, want both ids sent", capturedBody)
	}
	if result.ApplicationID == nil || *result.ApplicationID != "app-1" {
		t.Errorf("application_id = %v", result.ApplicationID)
	}
	if result.ClusterID == nil || *result.ClusterID != "cluster-1" {
		t.Errorf("cluster_id = %v", result.ClusterID)
	}
}

func TestConnectPipelineRepositoryApplicationNotFound(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = fmt.Fprint(w, `{"detail":"Application not found in this organisation"}`)
	})
	_, err := testClient.ConnectPipelineRepository(context.Background(), ConnectPipelineRepositoryRequest{
		Provider: "github", Owner: "acme", Name: "webapp", ApplicationID: "00000000-0000-0000-0000-000000000000",
	})
	if err == nil || err.Error() != "Application not found in this organisation" {
		t.Fatalf("error = %v, want the sentinel text verbatim", err)
	}
}

func TestConnectPipelineRepositoryClusterCannotRunPipelines(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = fmt.Fprint(w, `{"detail":"This cluster's agent cannot run pipeline steps"}`)
	})
	_, err := testClient.ConnectPipelineRepository(context.Background(), ConnectPipelineRepositoryRequest{
		Provider: "github", Owner: "acme", Name: "webapp", ClusterID: "00000000-0000-0000-0000-000000000000",
	})
	if err == nil || err.Error() != "This cluster's agent cannot run pipeline steps" {
		t.Fatalf("error = %v, want the sentinel text verbatim", err)
	}
}

func TestDisconnectPipelineRepositoryHappyPath(t *testing.T) {
	var capturedMethod, capturedPath string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		capturedMethod = r.Method
		capturedPath = r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	})
	err := testClient.DisconnectPipelineRepository(context.Background(), "repo-1")
	if err != nil {
		t.Fatalf("DisconnectPipelineRepository error = %v", err)
	}
	if capturedMethod != http.MethodDelete {
		t.Errorf("method = %q", capturedMethod)
	}
	if capturedPath != "/api/v1/org/pipelines/repositories/repo-1" {
		t.Errorf("path = %q", capturedPath)
	}
}

// TestDisconnectPipelineRepositoryHasLiveRun pins the 409 cluster PR #2509
// added for a repository with a queued or running pipeline run: the plain
// {"detail": "..."} shape, rendered verbatim rather than as the typed
// duplicate-connect error (it carries no repository_id field).
func TestDisconnectPipelineRepositoryHasLiveRun(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = fmt.Fprint(w, `{"detail":"This repository has a pipeline run that is queued or running"}`)
	})
	err := testClient.DisconnectPipelineRepository(context.Background(), "repo-1")
	if err == nil || err.Error() != "This repository has a pipeline run that is queued or running" {
		t.Fatalf("error = %v, want the sentinel text verbatim", err)
	}
	var alreadyConnected *PipelineRepositoryAlreadyConnectedError
	if errors.As(err, &alreadyConnected) {
		t.Errorf("a live-run refusal must not decode as *PipelineRepositoryAlreadyConnectedError: %+v", alreadyConnected)
	}
}

func TestDisconnectPipelineRepositoryNotFound(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"detail":"Pipeline repository not found"}`)
	})
	err := testClient.DisconnectPipelineRepository(context.Background(), "repo-missing")
	if err == nil || err.Error() != "Pipeline repository not found" {
		t.Fatalf("error = %v, want the sentinel text verbatim", err)
	}
}

// TestGetPipelineDefinitionApprovalTargetsTheOrganisationRoute pins that the
// definition-approval read is addressed by the definition's own id alone -
// no PipelineSelector prefix, unlike every other route in this file - and
// decodes every field of the response.
func TestGetPipelineDefinitionApprovalTargetsTheOrganisationRoute(t *testing.T) {
	var capturedMethod, capturedPath string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		capturedMethod = r.Method
		capturedPath = r.URL.Path
		_, _ = fmt.Fprint(w, `{"definition_id":"def-1","protected_hash":`+
			`"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",`+
			`"approved_hash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",`+
			`"approved_at":"2026-09-01T00:00:00Z","approved_by":"user-1"}`)
	})

	approval, err := testClient.GetPipelineDefinitionApproval(context.Background(), "def-1")
	if err != nil {
		t.Fatalf("GetPipelineDefinitionApproval error = %v", err)
	}
	if capturedMethod != http.MethodGet {
		t.Errorf("method = %s, want GET", capturedMethod)
	}
	if capturedPath != "/api/v1/org/pipelines/definitions/def-1" {
		t.Errorf("path = %s", capturedPath)
	}
	if approval.DefinitionID != "def-1" || approval.ApprovedBy != "user-1" {
		t.Errorf("approval = %+v", approval)
	}
	if approval.ApprovedHash != approval.ProtectedHash {
		t.Errorf("approved hash = %q, want it to equal the protected hash %q", approval.ApprovedHash, approval.ProtectedHash)
	}
	if approval.ApprovedAt == nil || *approval.ApprovedAt != "2026-09-01T00:00:00Z" {
		t.Errorf("approved at = %v", approval.ApprovedAt)
	}
}

// TestGetPipelineDefinitionApprovalNotFound pins that an unknown id's 404
// sentinel reaches the caller verbatim.
func TestGetPipelineDefinitionApprovalNotFound(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"detail":"Pipeline definition not found"}`)
	})
	_, err := testClient.GetPipelineDefinitionApproval(context.Background(), "missing-definition")
	if err == nil || err.Error() != "Pipeline definition not found" {
		t.Fatalf("error = %v, want the server's sentinel text verbatim", err)
	}
}

// TestApprovePipelineDefinitionSendsNoBody pins the method, path and empty
// body of the approve route - a path typo or a stray request body here
// passes every command-level test that only checks the wiring and fails as
// a 404/422 against a real platform.
func TestApprovePipelineDefinitionSendsNoBody(t *testing.T) {
	var capturedMethod, capturedPath string
	var capturedContentLength int64
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		capturedMethod = r.Method
		capturedPath = r.URL.Path
		capturedContentLength = r.ContentLength
		_, _ = fmt.Fprint(w, `{"definition_id":"def-1",`+
			`"protected_hash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",`+
			`"approved_hash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",`+
			`"approved_at":"2026-09-01T00:00:00Z","approved_by":"user-1"}`)
	})

	approval, err := testClient.ApprovePipelineDefinition(context.Background(), "def-1")
	if err != nil {
		t.Fatalf("ApprovePipelineDefinition error = %v", err)
	}
	if capturedMethod != http.MethodPost {
		t.Errorf("method = %s, want POST", capturedMethod)
	}
	if capturedPath != "/api/v1/org/pipelines/definitions/def-1/approve" {
		t.Errorf("path = %s", capturedPath)
	}
	if capturedContentLength > 0 {
		t.Errorf("content length = %d, want no body", capturedContentLength)
	}
	if approval.ApprovedHash == "" {
		t.Errorf("approved hash = %q, want it set", approval.ApprovedHash)
	}
}

// TestApprovePipelineDefinitionConflict and
// TestApprovePipelineDefinitionForbidden pin that the approval route's 409
// and 403 sentinels - not-current, already-approved, and no-human-actor -
// reach the caller verbatim, the way TestGetPipelineDefinitionApprovalNotFound
// pins its 404.
func TestApprovePipelineDefinitionConflict(t *testing.T) {
	for _, sentinel := range []string{
		"Only the repository's current default-branch definition can be approved",
		"This pipeline definition is already approved",
		"This pipeline definition's protected sections have not been assessed",
	} {
		t.Run(sentinel, func(t *testing.T) {
			testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusConflict)
				_, _ = fmt.Fprintf(w, `{"detail":%q}`, sentinel)
			})
			_, err := testClient.ApprovePipelineDefinition(context.Background(), "def-1")
			if err == nil || err.Error() != sentinel {
				t.Fatalf("error = %v, want the server's sentinel text verbatim", err)
			}
		})
	}
}

func TestApprovePipelineDefinitionForbidden(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprint(w, `{"detail":"A pipeline definition's authority can only be approved by a human administrator"}`)
	})
	_, err := testClient.ApprovePipelineDefinition(context.Background(), "def-1")
	if err == nil || err.Error() != "A pipeline definition's authority can only be approved by a human administrator" {
		t.Fatalf("error = %v, want the server's sentinel text verbatim", err)
	}
	// This 403 body's detail is not the RBAC "permission_denied" shape, so it
	// must not decode as a *PermissionDeniedError - that would rewrite the
	// human-actor sentinel into a generic permission message.
	var permissionDenied *PermissionDeniedError
	if errors.As(err, &permissionDenied) {
		t.Errorf("decoded as *PermissionDeniedError: %+v, want the plain sentinel error", permissionDenied)
	}
}

func TestMovePipelineMergeTrainToFrontPostsToTheEntrysFrontPath(t *testing.T) {
	var capturedMethod, capturedPath string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		capturedMethod = r.Method
		capturedPath = r.URL.Path
		_, _ = fmt.Fprint(w, `{"id":"entry-1","pull_request_number":776,"status":"queued","position":4}`)
	})
	entry, err := testClient.MovePipelineMergeTrainToFront(context.Background(),
		PipelineSelector{RepositoryID: "repo-1"}, "entry-1", PipelineMergeTrainFrontOptions{})
	if err != nil {
		t.Fatalf("MovePipelineMergeTrainToFront error = %v", err)
	}
	if capturedMethod != http.MethodPost ||
		capturedPath != "/api/v1/org/pipeline-repositories/repo-1/merge-train/entries/entry-1/front" {
		t.Errorf("request = %s %s", capturedMethod, capturedPath)
	}
	if entry.PullRequestNumber != 776 || entry.Position != 4 || entry.Front != nil {
		t.Fatalf("entry = %+v", entry)
	}
}

func TestMovePipelineMergeTrainToFrontSendsABodyOnlyForAnOption(t *testing.T) {
	var capturedBodies []string
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		capturedBodies = append(capturedBodies, string(body))
		_, _ = fmt.Fprint(w, `{"id":"entry-1","pull_request_number":776,"status":"queued","position":4,
			"front":{"cancel_running":true,"moved":true,"place_before":9,"place":1,
			"cars_rebuilt":6,"runs_stopped":2,"passes_lost":3,
			"if_cancel_running":{"place":1,"cars_rebuilt":6,"runs_stopped":2,"passes_lost":3}}}`)
	})
	selector := PipelineSelector{RepositoryID: "repo-1"}
	if _, err := testClient.MovePipelineMergeTrainToFront(context.Background(), selector, "entry-1",
		PipelineMergeTrainFrontOptions{}); err != nil {
		t.Fatalf("the default move: %v", err)
	}
	move, err := testClient.MovePipelineMergeTrainToFront(context.Background(), selector, "entry-1",
		PipelineMergeTrainFrontOptions{CancelRunning: true})
	if err != nil {
		t.Fatalf("the move with options: %v", err)
	}
	if len(capturedBodies) != 2 || capturedBodies[0] != "" ||
		capturedBodies[1] != `{"cancel_running":true}` {
		t.Fatalf("no option sends no body, as earlier releases did, and options are sent by name, got %q",
			capturedBodies)
	}
	if move.Front == nil || !move.Front.Moved || move.Front.PlaceBefore != 9 || move.Front.Place != 1 ||
		move.Front.CarsRebuilt != 6 || move.Front.IfCancelRunning.PassesLost != 3 {
		t.Fatalf("the move's cost is decoded, got %+v", move.Front)
	}
}

func TestSetPipelineMergeTrainSettingsSendsOnlyWhatIsNamed(t *testing.T) {
	criterion := PipelineMergeTrainCriterionReadyShadow
	defaultList := []string(nil)
	nothing := []string{}
	patterns := []string{"alembic/**", "!alembic/docs/**"}
	labels := []string{"security", "needs-review"}
	maxChangedFiles := 40
	bound := &maxChangedFiles
	var noBound *int
	staleGreen := PipelineMergeTrainStaleGreenAdmit
	cases := map[string]struct {
		request SetPipelineMergeTrainSettingsRequest
		want    string
	}{
		"naming nothing": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true},
			want:    `{"enabled":true}`,
		},
		"the criterion": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, AutoAdmitCriterion: &criterion},
			want:    `{"enabled":true,"auto_admit_criterion":"ready_shadow"}`,
		},
		"the default list is null": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, AutoAdmitProtectedPaths: &defaultList},
			want:    `{"enabled":true,"auto_admit_protected_paths":null}`,
		},
		"nothing protected is an empty list": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, AutoAdmitProtectedPaths: &nothing},
			want:    `{"enabled":true,"auto_admit_protected_paths":[]}`,
		},
		"a list": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, AutoAdmitProtectedPaths: &patterns},
			want:    `{"enabled":true,"auto_admit_protected_paths":["alembic/**","!alembic/docs/**"]}`,
		},
		"excluded paths": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, AutoAdmitExcludedPaths: &patterns},
			want:    `{"enabled":true,"auto_admit_excluded_paths":["alembic/**","!alembic/docs/**"]}`,
		},
		"no excluded path is an empty list": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, AutoAdmitExcludedPaths: &nothing},
			want:    `{"enabled":true,"auto_admit_excluded_paths":[]}`,
		},
		"excluded labels": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, AutoAdmitExcludedLabels: &labels},
			want:    `{"enabled":true,"auto_admit_excluded_labels":["security","needs-review"]}`,
		},
		"no excluded label is an empty list": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, AutoAdmitExcludedLabels: &nothing},
			want:    `{"enabled":true,"auto_admit_excluded_labels":[]}`,
		},
		"a changed-file bound": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, AutoAdmitMaxChangedFiles: &bound},
			want:    `{"enabled":true,"auto_admit_max_changed_files":40}`,
		},
		"no changed-file bound is null": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, AutoAdmitMaxChangedFiles: &noBound},
			want:    `{"enabled":true,"auto_admit_max_changed_files":null}`,
		},
		"the stale green rule": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, AutoAdmitStaleGreen: &staleGreen},
			want:    `{"enabled":true,"auto_admit_stale_green":"admit"}`,
		},
		"max cars as a number": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, MaxCars: PipelineMergeTrainNumber(4)},
			want:    `{"enabled":true,"max_cars":4}`,
		},
		"max cars in auto": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, MaxCars: PipelineMergeTrainAutoCount()},
			want:    `{"enabled":true,"max_cars":"auto"}`,
		},
		"no side lane is 0, not dropped": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, SideLanes: PipelineMergeTrainNumber(0)},
			want:    `{"enabled":true,"side_lanes":0}`,
		},
		"side lanes in auto": {
			request: SetPipelineMergeTrainSettingsRequest{Enabled: true, SideLanes: PipelineMergeTrainAutoCount()},
			want:    `{"enabled":true,"side_lanes":"auto"}`,
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			var capturedMethod, capturedPath, capturedBody string
			testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				capturedMethod = r.Method
				capturedPath = r.URL.Path
				body, _ := io.ReadAll(r.Body)
				capturedBody = string(body)
				_, _ = fmt.Fprint(w, `{"enabled":true,"max_cars":1,"auto_admit":"on"}`)
			})
			if _, err := testClient.SetPipelineMergeTrainSettings(context.Background(),
				PipelineSelector{RepositoryID: "repo-1"}, testCase.request); err != nil {
				t.Fatalf("SetPipelineMergeTrainSettings error = %v", err)
			}
			if capturedMethod != http.MethodPut ||
				capturedPath != "/api/v1/org/pipeline-repositories/repo-1/merge-train/settings" {
				t.Errorf("request = %s %s", capturedMethod, capturedPath)
			}
			if capturedBody != testCase.want {
				t.Errorf("body = %s, want %s", capturedBody, testCase.want)
			}
		})
	}
}

func TestPipelineMergeTrainSettingsTellsAnEmptyListFromAMissingOne(t *testing.T) {
	cases := map[string]struct {
		body string
		want string
	}{
		"a platform with the criterion": {
			body: `{"enabled":true,"max_cars":1,"auto_admit_criterion":"ready",` +
				`"auto_admit_protected_paths":["alembic/**"],"auto_admit_protected_paths_is_default":true}`,
			want: `{"enabled":true,"max_cars":1,"auto_admit_criterion":"ready",` +
				`"auto_admit_protected_paths":["alembic/**"],"auto_admit_protected_paths_is_default":true}`,
		},
		"a list that protects nothing": {
			body: `{"enabled":true,"max_cars":1,"auto_admit_criterion":"ready",` +
				`"auto_admit_protected_paths":[],"auto_admit_protected_paths_is_default":false}`,
			want: `{"enabled":true,"max_cars":1,"auto_admit_criterion":"ready",` +
				`"auto_admit_protected_paths":[],"auto_admit_protected_paths_is_default":false}`,
		},
		"a platform that predates it": {
			body: `{"enabled":true,"max_cars":1}`,
			want: `{"enabled":true,"max_cars":1}`,
		},
		"a platform with exclusions set": {
			body: `{"enabled":true,"max_cars":1,"auto_admit_excluded_paths":["deploy/**"],` +
				`"auto_admit_excluded_labels":["security"],"auto_admit_max_changed_files":40,` +
				`"auto_admit_stale_green":"admit"}`,
			want: `{"enabled":true,"max_cars":1,"auto_admit_excluded_paths":["deploy/**"],` +
				`"auto_admit_excluded_labels":["security"],"auto_admit_max_changed_files":40,` +
				`"auto_admit_stale_green":"admit"}`,
		},
		"a platform that excludes nothing": {
			body: `{"enabled":true,"max_cars":1,"auto_admit_excluded_paths":[],"auto_admit_excluded_labels":[],` +
				`"auto_admit_max_changed_files":null,"auto_admit_stale_green":"hold"}`,
			want: `{"enabled":true,"max_cars":1,"auto_admit_excluded_paths":[],"auto_admit_excluded_labels":[],` +
				`"auto_admit_stale_green":"hold"}`,
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			var settings PipelineMergeTrainSettings
			if err := json.Unmarshal([]byte(testCase.body), &settings); err != nil {
				t.Fatalf("decode: %v", err)
			}
			encoded, err := json.Marshal(settings)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			if string(encoded) != testCase.want {
				t.Errorf("encoded = %s, want %s", encoded, testCase.want)
			}
		})
	}
}

func TestSetPipelineMergeTrainSettingsSurfacesThePlatformsRefusal(t *testing.T) {
	for _, sentence := range []string{
		"Merge train auto-admit can only be set to admit at ready by a human member, not a service account token.",
		"Merge train auto-admit's protected paths can only be changed by a human member, not a service account token.",
	} {
		testClient := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = fmt.Fprintf(w, `{"detail":%q}`, sentence)
		})
		criterion := PipelineMergeTrainCriterionReady
		_, err := testClient.SetPipelineMergeTrainSettings(context.Background(),
			PipelineSelector{RepositoryID: "repo-1"},
			SetPipelineMergeTrainSettingsRequest{Enabled: true, AutoAdmitCriterion: &criterion})
		if err == nil || err.Error() != sentence {
			t.Fatalf("error = %v, want the platform's sentence as it reads", err)
		}
		var permissionDenied *PermissionDeniedError
		if errors.As(err, &permissionDenied) {
			t.Errorf("decoded as *PermissionDeniedError: %+v, which would replace the sentence", permissionDenied)
		}
	}
}

// TestPipelineDefinitionNamesTheStoredDefinitionID pins how the definition
// GET and PUT answers name the stored definition: definition_id (the key the
// connect response's definition.definition_id uses) first, then id, then
// nothing for a platform that names neither.
func TestPipelineDefinitionNamesTheStoredDefinitionID(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"definition_id", `{"definition_id":"def-1","source":"generated","spec_yaml":"","spec_hash":"h","repository":{"id":"repo-1"}}`, "def-1"},
		{"definition_id wins over id", `{"definition_id":"def-1","id":"def-2","source":"generated","repository":{"id":"repo-1"}}`, "def-1"},
		{"id", `{"id":"def-2","source":"generated","repository":{"id":"repo-1"}}`, "def-2"},
		{"neither", `{"source":"generated","repository":{"id":"repo-1"}}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testClient := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, tc.body)
			})
			selector := PipelineSelector{RepositoryID: "repo-1"}
			stored, putError := testClient.PutPipelineDefinition(context.Background(), selector, "kind: Pipeline\n")
			if putError != nil {
				t.Fatalf("PutPipelineDefinition error = %v", putError)
			}
			current, getError := testClient.GetPipelineDefinition(context.Background(), selector)
			if getError != nil {
				t.Fatalf("GetPipelineDefinition error = %v", getError)
			}
			for answer, definition := range map[string]*PipelineDefinition{"PUT": stored, "GET": current} {
				if got := definition.StoredDefinitionID(); got != tc.want {
					t.Errorf("%s StoredDefinitionID() = %q, want %q", answer, got, tc.want)
				}
				if definition.Repository.ID != "repo-1" {
					t.Errorf("%s repository.id = %q: the nested id must not be read as the definition's", answer, definition.Repository.ID)
				}
			}
		})
	}
	var absent *PipelineDefinition
	if got := absent.StoredDefinitionID(); got != "" {
		t.Errorf("nil StoredDefinitionID() = %q", got)
	}
}
