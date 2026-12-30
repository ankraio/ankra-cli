package client

// Ankra Pipelines (ankra-vn0bd.2.8, WS-B item B8): the typed client for
// go/internal/pipelineapi on the cluster-api - runs, artifacts, findings,
// the definition of record, and cron schedules - plus the organisation-scoped
// repository onboarding routes cluster PRs #2490 and #2509 added
// (ankra-vn0bd.4.2, WS-D item D2): connect (optionally linking an application
// and a CI cluster override), list, get and disconnect a connected
// repository.
//
// The server mounts every selector-addressed route four times (session/token
// twin x by-application/by-repository twin); this client only ever speaks
// the bearer-PAT twin, and PipelineSelector picks which of the two addresses
// a call uses. The repository routes are mounted differently
// (mountOrganisation, not mountScoped): they address the organisation alone,
// so ConnectPipelineRepository, ListPipelineRepositories,
// GetPipelineRepository and DisconnectPipelineRepository take no
// PipelineSelector.
//
// PipelineSelector.RepositoryID still takes the repository's id, not
// "owner/name": the new listing filters by provider, not by owner/name, so
// resolving a name the way resolveApplicationID does for applications would
// mean paging the whole listing client-side. Left for an item that wants
// that enough to pay for it.
//
// The definition-approval pair - GetPipelineDefinitionApproval and
// ApprovePipelineDefinition (ankra-vn0bd.10.8) - is addressed the same way
// as the repository routes: go/internal/pipelineapi/approval.go mounts them
// with mountOrganisation, through a stored definition's own id, so neither
// takes a PipelineSelector either.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
)

// PipelineStepCache is one cache archive of a step: its outcome (hit,
// restored, miss or failed), why (Reason, from an agent advertising
// ci_cache_outcomes_v2, empty from an older one), how long its restore took,
// how many bytes it downloaded, and whether the step's archive was saved.
type PipelineStepCache struct {
	Path                 string `json:"path"`
	Key                  string `json:"key"`
	Outcome              string `json:"outcome"`
	Reason               string `json:"reason"`
	Error                string `json:"error"`
	Bytes                int64  `json:"bytes"`
	DurationMilliseconds int64  `json:"duration_ms"`
	Saved                bool   `json:"saved"`
	SavedBytes           int64  `json:"saved_bytes"`
	// SaveDurationMilliseconds is how long packing and uploading the step's
	// archive took, 0 when no save ran or the platform predates the field.
	SaveDurationMilliseconds int64 `json:"save_duration_ms"`
}

// PipelineSelector addresses one pipeline: either the repository directly, or
// the application it is linked to. Exactly one of the two must be set; the
// CLI's flag parsing enforces that before a selector ever reaches the client.
type PipelineSelector struct {
	ApplicationID string
	RepositoryID  string
}

// PipelineAuthorityOverride is one protected section a run did not take from
// its definition: Path is where it sits in the definition, such as
// "stages[build].resources", and Message the platform's sentence about it.
type PipelineAuthorityOverride struct {
	Section string `json:"section"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

// ErrPipelineSelectorRequired refuses a call whose selector names neither a
// repository nor an application.
var ErrPipelineSelectorRequired = errors.New("a pipeline repository id or an application is required")

func (selector PipelineSelector) basePath() (string, error) {
	switch {
	case selector.RepositoryID != "":
		return "/api/v1/org/pipeline-repositories/" + neturl.PathEscape(selector.RepositoryID), nil
	case selector.ApplicationID != "":
		return "/api/v1/org/applications/" + neturl.PathEscape(selector.ApplicationID), nil
	default:
		return "", ErrPipelineSelectorRequired
	}
}

// PipelineRun is the wire shape of a `pipeline_runs` row
// (go/internal/pipelineapi/runs.go pipelineRunResponse).
type PipelineRun struct {
	ID                string  `json:"id"`
	RunID             string  `json:"run_id"`
	OrganisationID    string  `json:"organisation_id"`
	RepositoryID      string  `json:"repository_id"`
	ApplicationID     *string `json:"application_id"`
	ClusterID         *string `json:"cluster_id"`
	DefinitionID      string  `json:"definition_id"`
	RunNumber         int64   `json:"run_number"`
	Trigger           string  `json:"trigger"`
	TriggerRef        string  `json:"trigger_ref"`
	HeadSHA           string  `json:"head_sha"`
	BaseSHA           string  `json:"base_sha"`
	PullRequestNumber *int64  `json:"pull_request_number"`
	IsFork            bool    `json:"is_fork"`
	ConcurrencyGroup  string  `json:"concurrency_group"`
	Status            string  `json:"status"`
	Outcome           *string `json:"outcome"`
	ErrorClass        *string `json:"error_class"`
	ErrorMessage      *string `json:"error_message"`
	RequestedBy       string  `json:"requested_by"`
	RerunOfRunID      *string `json:"rerun_of_run_id"`
	// SupersededByRunID and SupersededByRunNumber name the run that took
	// this run's concurrency group and cancelled it. Both are null for every
	// run that was not superseded; the number alone is null when the
	// superseding run is no longer held, which is "no number to quote"
	// rather than "not superseded". A superseded run's ErrorClass is
	// "superseded", which is what tells it apart from a run a person
	// cancelled - the two settle with the same outcome.
	//
	// A server older than these fields answers neither, so their absence is
	// "this platform does not report supersessions" and prints nothing,
	// never "this run was not superseded".
	SupersededByRunID     *string `json:"superseded_by_run_id"`
	SupersededByRunNumber *int64  `json:"superseded_by_run_number"`
	// CancelledBy, CancelReason and CancelledAt are who stopped the run and
	// why (ankra-57z1w). CancelledBy is the actor in the same "<kind>:<id>"
	// vocabulary RequestedBy uses - "user:<id>" for the cancel route,
	// "github:<login>" for the Cancel action on a check run,
	// "concurrency:<run id>" for a supersession, "merge_train:<entry id>" for
	// the merge train - and CancelReason one of "user_requested",
	// "source_control", "superseded", "queued_replaced", "merge_train",
	// "pull_request_closed" (the run's pull request merged or closed, which
	// names no actor) or "step_cancelled" (nobody cancelled the run: a step
	// was stopped where it ran, and it names no actor either).
	//
	// All three are null for a run that was not cancelled, for one cancelled
	// before the platform recorded any of this, AND against a server too old
	// to answer them at all. That is "not recorded", never "nobody": Outcome
	// is what says a run was cancelled, and their absence must never be
	// printed as the platform having cancelled it.
	CancelledBy  *string `json:"cancelled_by"`
	CancelReason *string `json:"cancel_reason"`
	CancelledAt  *string `json:"cancelled_at"`
	// Cancelling is true while a run that was cancelled with work in flight
	// runs its finally stages: Status still reads "running", the fields
	// above already say who cancelled it, and it will conclude "cancelled".
	// A server too old to report it answers nothing, which reads as false.
	Cancelling bool `json:"cancelling"`
	// AuthorityState, AuthorityHash and AuthorityDefinitionID are the
	// authority the run was planned under (ankra-vn0bd.10.8): whose
	// protected sections it executes, their digest, and the stored
	// definition they came from. All three are null for a run not planned
	// yet - and for one planned before the authority was recorded - which
	// is "not recorded", never "no authority"; the definition id alone is
	// also null for a run executing under the organisation's baseline.
	//
	// AuthorityDefinitionID is never the definition to approve:
	// GetPipelineDefinitionApproval and ApprovePipelineDefinition read and
	// approve a stored definition by id, but this field names where the run's
	// CURRENTLY TRUSTED authority came from - which, for a run whose state is
	// not "approved", is typically the older definition an administrator
	// already approved, not the one waiting on approval. The run detail's
	// ApproveDefinitionID is that one; see cmd/pipeline_run.go's
	// printPipelineRunAuthority.
	AuthorityState        *string `json:"authority_state"`
	AuthorityHash         *string `json:"authority_hash"`
	AuthorityDefinitionID *string `json:"authority_definition_id"`
	QueuedAt              string  `json:"queued_at"`
	StartedAt             *string `json:"started_at"`
	FinishedAt            *string `json:"finished_at"`
	CreatedAt             string  `json:"created_at"`
	UpdatedAt             string  `json:"updated_at"`
	// PromotionOutcome is what the platform decided about promoting a push
	// run (ankra-q573dh.27): "promoted" - it published the image a pull
	// request run already built and tested for exactly this tree - or the
	// token naming why it built in full, with PromotionMessage the sentence
	// for it. PromotedFromRunID is the run it published from, and
	// HeadTreeSHA the git tree the decision compared. All are null for a run
	// that never asked to be promoted and absent from servers older than the
	// fields, which is "not reported", never "not promoted".
	PromotionOutcome  *string `json:"promotion_outcome"`
	PromotionMessage  *string `json:"promotion_message"`
	PromotedFromRunID *string `json:"promoted_from_run_id"`
	HeadTreeSHA       *string `json:"head_tree_sha"`
	// Reservation is the run's capacity reservation (ankra-q573dh.3): the
	// mode its cluster ran it under and the room estimated for it, beside the
	// peak its steps were observed to use. Nil on a server older than the
	// field and on a run its cluster never estimated.
	Reservation *PipelineRunReservation `json:"reservation,omitempty"`
	// FullRunSource says why the run set every path filter aside
	// (ankra-efrnzf.17): "dispatch" or "rerun" (asked for with --full),
	// "label" (the pull request carries ankra:full-run),
	// "organisation_policy" (the organisation runs every push to the default
	// branch in full) or "pipeline" (the definition's full_run block).
	// FullRunRequestedBy is who asked and FullRunMessage the platform's
	// sentence. All three are absent for a run that applied its filters, and
	// from servers older than the fields.
	FullRunSource      string `json:"full_run_source,omitempty"`
	FullRunRequestedBy string `json:"full_run_requested_by,omitempty"`
	FullRunMessage     string `json:"full_run_message,omitempty"`
}

// PipelineStepCarProof is the planner's car proof decision for one step.
type PipelineStepCarProof struct {
	Eligible bool    `json:"eligible"`
	Reason   *string `json:"reason"`
}

// PipelineStepHandBack is one entry of a step's hand_backs. Sentence is the
// platform's line for it: "handed back after 3m: no node had 10Gi memory
// free; re-queued".
type PipelineStepHandBack struct {
	Cause         string  `json:"cause"`
	NodeName      string  `json:"node_name"`
	WaitedSeconds int     `json:"waited_seconds"`
	Detail        string  `json:"detail"`
	HandedBackAt  *string `json:"handed_back_at"`
	Sentence      string  `json:"sentence"`
}

// PipelineStep is the wire shape of a `pipeline_run_steps` row.
type PipelineStep struct {
	ID              string          `json:"id"`
	RunID           string          `json:"run_id"`
	Stage           string          `json:"stage"`
	StepKey         string          `json:"step_key"`
	DisplayName     string          `json:"display_name"`
	Kind            string          `json:"kind"`
	Matrix          json.RawMessage `json:"matrix"`
	DependsOn       []string        `json:"depends_on"`
	Status          string          `json:"status"`
	Outcome         *string         `json:"outcome"`
	ContinueOnError bool            `json:"continue_on_error"`
	ExitCode        *int32          `json:"exit_code"`
	Attempt         int16           `json:"attempt"`
	TimeoutSeconds  int32           `json:"timeout_seconds"`
	Executor        string          `json:"executor"`
	ExecutionID     *string         `json:"execution_id"`
	ExecutionStepID *string         `json:"execution_step_id"`
	NodeName        string          `json:"node_name"`
	CacheResult     string          `json:"cache_result"`
	// Caches is what the agent reported about each of the step's cache
	// archives. Nil when no report was recorded - a step with no archives,
	// an older agent or platform - which is "not reported", never "missed".
	Caches       []PipelineStepCache `json:"caches,omitempty"`
	Outputs      json.RawMessage     `json:"outputs"`
	ErrorClass   *string             `json:"error_class"`
	ErrorMessage *string             `json:"error_message"`
	// DeferredCount is how many times the agent gave this attempt back unrun
	// because the node its run's workspace is pinned to was full, and Ankra
	// returned it to the queue. Nil on platforms older than the field.
	DeferredCount *int `json:"deferred_count,omitempty"`
	// HandBacks is every time the agent handed this attempt back before its
	// setup bound because its pod stalled, oldest first, and Ankra returned
	// it to the queue without spending a retry. Nil on platforms older than
	// the field.
	HandBacks []PipelineStepHandBack `json:"hand_backs,omitempty"`
	// DispatchedAt is when Ankra handed the step to the cluster's agent, and
	// StartedAt when the agent began it; the time between the two is the
	// step waiting for a free CI slot. DispatchedAt is nil for a step never
	// handed to an agent, and on platforms older than the field.
	DispatchedAt *string `json:"dispatched_at,omitempty"`
	StartedAt    *string `json:"started_at"`
	// The pod timestamps are the in-cluster half of a step's start, read by
	// the agent off the step's pod: created, scheduled on a node, its
	// workspace volume attached, its image pull started and finished (no
	// pull start when the node already had the image), and the step's own
	// container started. Between StartedAt and ContainerStartedAt the step
	// was Pending in the cluster, not running. Each is nil when the agent did
	// not observe it, and on platforms or agents older than the fields; they
	// are the cluster's clock, not Ankra's.
	PodCreatedAt        *string `json:"pod_created_at,omitempty"`
	PodScheduledAt      *string `json:"pod_scheduled_at,omitempty"`
	WorkspaceAttachedAt *string `json:"workspace_attached_at,omitempty"`
	ImagePullStartedAt  *string `json:"image_pull_started_at,omitempty"`
	ImagePulledAt       *string `json:"image_pulled_at,omitempty"`
	ContainerStartedAt  *string `json:"container_started_at,omitempty"`
	// The request and limit fields are what the step's own container asked
	// its node for (the stage's declared resources as the limits, the whole
	// memory limit and half the CPU limit as the requests), and the usage
	// fields what it used, read by the agent off its control group when the
	// step's script exited: the memory peak (page cache included), how often
	// it met its memory limit, OOM kills, CPU time, time throttled at its CPU
	// limit, and how long the script ran. Each is nil when not recorded - an
	// older platform or agent, a step the platform runs itself - which is not
	// a step that used nothing.
	CPURequestMillicores     *int64 `json:"cpu_request_millicores,omitempty"`
	CPULimitMillicores       *int64 `json:"cpu_limit_millicores,omitempty"`
	MemoryRequestBytes       *int64 `json:"memory_request_bytes,omitempty"`
	MemoryLimitBytes         *int64 `json:"memory_limit_bytes,omitempty"`
	MemoryPeakBytes          *int64 `json:"memory_peak_bytes,omitempty"`
	MemoryLimitHits          *int64 `json:"memory_limit_hits,omitempty"`
	MemoryOOMKills           *int64 `json:"memory_oom_kills,omitempty"`
	CPUUsageMicroseconds     *int64 `json:"cpu_usage_usec,omitempty"`
	CPUThrottledMicroseconds *int64 `json:"cpu_throttled_usec,omitempty"`
	UsageElapsedMicroseconds *int64 `json:"usage_elapsed_usec,omitempty"`
	// MemoryWorkingSetPeakBytes is the highest working set the agent sampled
	// over the step's life: memory.current less inactive_file, the kubelet's
	// definition, so reclaimable page cache is not counted the way it is in
	// MemoryPeakBytes (ankra-q573dh.79.34.2). Nil when it was not measured,
	// never zero for that.
	MemoryWorkingSetPeakBytes *int64 `json:"memory_working_set_peak_bytes,omitempty"`
	// QuarantinedTestFailures is how many failed tests the repository's test
	// quarantine forgave this step, which is why it reads success
	// (ankra-q573dh.9.10). Nil for every step the quarantine did not rescue,
	// and on platforms older than the quarantine; the run's test summary
	// lists the tests.
	QuarantinedTestFailures *int `json:"quarantined_test_failures,omitempty"`
	// ReusedFromRunID, ReusedFromRunNumber and ReusedFromStepKey name the
	// earlier result the platform's action cache or a merge train car's proof
	// answered this step from (error_class "reused_from"): the step did not
	// run. MinutesSaved is how long the step that produced it ran. All are
	// nil for a step that ran and on platforms older than the fields, and
	// MinutesSaved is also nil when that duration is not recorded.
	ReusedFromRunID     *string  `json:"reused_from_run_id,omitempty"`
	ReusedFromRunNumber *int64   `json:"reused_from_run_number,omitempty"`
	ReusedFromStepKey   *string  `json:"reused_from_step_key,omitempty"`
	MinutesSaved        *float64 `json:"minutes_saved,omitempty"`
	// CarProof is what the planner decided for the step on a merge train car
	// or main's push run: whether a car's passing result may answer it, and
	// why not when it may not. Nil for any other run and on platforms older
	// than the field.
	CarProof   *PipelineStepCarProof `json:"car_proof,omitempty"`
	FinishedAt *string               `json:"finished_at"`
	CreatedAt  string                `json:"created_at"`
	UpdatedAt  string                `json:"updated_at"`
}

// PipelineRunList is the GET …/pipeline-runs body.
type PipelineRunList struct {
	Runs       []PipelineRun `json:"runs"`
	NextCursor *string       `json:"next_cursor"`
}

// PipelineRunDetail is the GET …/pipeline-runs/{run_id} body: the run plus
// its planned steps.
//
// It keeps the body it was decoded from (RawDocument), so -o json|yaml prints
// the run as the platform answered it: the struct declares only what the
// readable detail reads, and encoding it dropped every field the platform
// added since this CLI was built (ankra-ga9b8k).
type PipelineRunDetail struct {
	RawDocument `json:"-" yaml:"-"`
	PipelineRun
	Steps []PipelineStep `json:"steps"`
	// PromotedFromRunNumber is the number of the run PromotedFromRunID
	// names, null when the run was not promoted or the source is no longer
	// held (ankra-q573dh.27).
	PromotedFromRunNumber *int64 `json:"promoted_from_run_number"`
	// ApproveDefinitionID is the definition an administrator can approve with
	// ApprovePipelineDefinition for a run that is not approved: the
	// repository's current default-branch definition. Null when there is
	// nothing the approve route would accept, and absent from servers older
	// than the field (ankra-erdtu). It is never AuthorityDefinitionID.
	ApproveDefinitionID *string `json:"approve_definition_id"`
	// AuthorityOverrides are the protected sections this run did not take from
	// its definition, because no administrator approved them.
	AuthorityOverrides []PipelineAuthorityOverride `json:"authority_overrides"`
	// QueueReason and QueueReasonMessage say why a QUEUED run has not started
	// (ankra-a0yh3): one of "planning", "waiting_on_concurrency_group",
	// "waiting_on_run_cap", "waiting_on_step_cap", "waiting_on_ci_workers",
	// "waiting_on_ci_slots" or "waiting_on_capacity", and the sentence to show
	// a person. Both are
	// empty for a run that is running or concluded, where the question does
	// not apply, and on servers older than the fields.
	QueueReason        string `json:"queue_reason"`
	QueueReasonMessage string `json:"queue_reason_message"`
	// QueueReasonUnavailable is why the server could not derive the reason,
	// empty when it did. An empty QueueReason alone is not "nothing is
	// blocking this run" while this is set.
	QueueReasonUnavailable string `json:"queue_reason_unavailable"`
	// ReservationWait says a RUNNING run's first step is waiting for a node
	// with room for the run's reservation (ankra-q573dh.3.4), or was handed
	// back to the queue while it waited. Nil when it is not waiting, and on
	// servers older than the field.
	ReservationWait *PipelineRunReservationWait `json:"reservation_wait,omitempty"`
	// ReservationWaitUnavailable is why the server could not tell whether the
	// run is waiting on its reservation. A nil ReservationWait is not "not
	// waiting" while this is set.
	ReservationWaitUnavailable string `json:"reservation_wait_unavailable,omitempty"`
}

// PipelineRunReservation is a run's capacity reservation: Mode is "off",
// "shadow" (estimated and recorded, never held) or "on" (held on the run's
// node), and each figure is nil when it is not known.
type PipelineRunReservation struct {
	Mode                  string `json:"mode"`
	CPUMillicores         *int64 `json:"cpu_millicores"`
	MemoryBytes           *int64 `json:"memory_bytes"`
	ObservedCPUMillicores *int64 `json:"observed_cpu_millicores"`
	ObservedMemoryBytes   *int64 `json:"observed_memory_bytes"`
}

// PipelineRunReservationWait is the run detail's account of a run whose
// first step waits for a node with room for its reservation. State is
// "waiting" or "returned_to_queue"; Message is the platform's sentence, shown
// as written.
type PipelineRunReservationWait struct {
	State                string `json:"state"`
	Since                string `json:"since"`
	WaitedSeconds        int64  `json:"waited_seconds"`
	CPUMillicores        *int64 `json:"cpu_millicores"`
	MemoryBytes          *int64 `json:"memory_bytes"`
	ReturnedToQueueCount int64  `json:"returned_to_queue_count"`
	Message              string `json:"message"`
}

// ListPipelineRunsOptions is the GET …/pipeline-runs query.
type ListPipelineRunsOptions struct {
	Status  string
	Trigger string
	Branch  string
	HeadSHA string
	Cursor  string
	Limit   int
}

// CreatePipelineRunRequest is the POST …/pipeline-runs body: a manual
// dispatch. HeadSHA is mandatory - the server refuses ErrHeadSHARequired
// without it, because resolving a ref to a commit is the trigger lane's job,
// not the dispatch route's.
//
// Event names the event the run stands for: empty is a manual dispatch, and
// PipelineDispatchEventPush asks for the run the tracked branch's push would
// have started for its current head - recorded and planned as that push, so
// stages filtered to push events (the generated pipeline's publish) run. The
// platform accepts it only for the tracked branch at its exact current head,
// with no inputs or spec, from a caller holding applications.deploy. A
// platform from before the field ignores it and records a manual run.
type CreatePipelineRunRequest struct {
	Ref      string            `json:"ref,omitempty"`
	HeadSHA  string            `json:"head_sha"`
	Inputs   map[string]string `json:"inputs,omitempty"`
	Reason   string            `json:"reason,omitempty"`
	SpecYAML string            `json:"spec_yaml,omitempty"`
	Event    string            `json:"event,omitempty"`
	// FullRun asks for a run of every stage whatever the pipeline's path
	// filters say (ankra-efrnzf.17). A platform from before the field ignores
	// it, and the run then reads back without full_run_source.
	FullRun bool `json:"full_run,omitempty"`
}

// PipelineDispatchEventPush is the CreatePipelineRunRequest.Event that runs
// the tracked branch's push for its current head (cluster
// pipelineapi createRunEventPush).
const PipelineDispatchEventPush = "push"

// CreatePipelineRunResult is the 202 body a dispatch or a re-run answers.
type CreatePipelineRunResult struct {
	RunID         string `json:"run_id"`
	PipelineRunID string `json:"pipeline_run_id"`
	RunNumber     int64  `json:"run_number"`
}

// The two kinds of object a PipelineArtifact.Kind carries, mirroring
// enginekit/pipelineartifacts.KindStepLog / KindArtifact: exactly one
// step_log per step attempt (the step's complete output, the durable record
// the SSE relay itself has no history for), and one artifact per declared
// artifacts: path.
const (
	PipelineArtifactKindStepLog  = "step_log"
	PipelineArtifactKindArtifact = "artifact"
)

// The life of one PipelineArtifact.Status, mirroring
// enginekit/pipelineartifacts.Status*: pending until the agent's upload is
// confirmed, then uploaded, or failed if it never arrived (ErrorMessage says
// why), or expired once the retention sweep removed the object.
const (
	PipelineArtifactStatusPending  = "pending"
	PipelineArtifactStatusUploaded = "uploaded"
	PipelineArtifactStatusFailed   = "failed"
	PipelineArtifactStatusExpired  = "expired"
)

// PipelineArtifact is the wire shape of one stored run artifact
// (go/internal/pipelineapi/artifacts.go artifactResponse): a step's complete
// log or one of its declared artifacts, stored as an object in the
// organisation's backup vault. StepID is nil for a run-level object;
// UploadedAt is nil until the upload is confirmed. A download is only good
// once Status is PipelineArtifactStatusUploaded - see DownloadPipelineArtifact.
type PipelineArtifact struct {
	ID           string  `json:"id"`
	RunID        string  `json:"run_id"`
	StepID       *string `json:"step_id"`
	Kind         string  `json:"kind"`
	Name         string  `json:"name"`
	ContentType  string  `json:"content_type"`
	SizeBytes    int64   `json:"size_bytes"`
	SHA256       string  `json:"sha256"`
	Status       string  `json:"status"`
	ErrorMessage string  `json:"error_message"`
	ExpiresAt    string  `json:"expires_at"`
	CreatedAt    string  `json:"created_at"`
	UploadedAt   *string `json:"uploaded_at"`
}

// PipelineArtifactList is the GET …/pipeline-runs/{run_id}/artifacts body.
// NextCursor is nil on the last page and carries the cursor of the next one
// otherwise, so an empty page with a NextCursor means "more to read", never
// "nothing stored".
type PipelineArtifactList struct {
	Artifacts  []PipelineArtifact `json:"artifacts"`
	NextCursor *string            `json:"next_cursor"`
}

// ListPipelineArtifactsOptions is the GET …/pipeline-runs/{run_id}/artifacts
// query. Cursor is a NextCursor handed back by an earlier page; Limit is the
// page size (the server defaults to 50 and clamps at 100).
type ListPipelineArtifactsOptions struct {
	Cursor string
	Limit  int
}

// PipelineFinding is the wire shape of one persisted scan finding
// (go/internal/pipelineapi/findings.go findingResponse): a Semgrep, Checkov
// or Trivy result, or an SBOM summary row, deduplicated by IdentityHash and
// carrying its most recent occurrence's run, step and commit. CVEID is nil
// for a tool that names no CVE (Semgrep, Checkov, SBOM). Detail is the
// tool-specific report shape verbatim - a CodeFinding, a Vulnerability or an
// SBOMSummary, distinguished by Tool - passed through rather than re-shaped.
type PipelineFinding struct {
	ID             string          `json:"id"`
	RunID          string          `json:"run_id"`
	StepID         *string         `json:"step_id"`
	HeadSHA        string          `json:"head_sha"`
	Tool           string          `json:"tool"`
	Severity       string          `json:"severity"`
	IdentityHash   string          `json:"identity_hash"`
	RuleID         string          `json:"rule_id"`
	CVEID          *string         `json:"cve_id"`
	PackageName    string          `json:"package_name"`
	PackageVersion string          `json:"package_version"`
	FixedVersion   string          `json:"fixed_version"`
	Path           string          `json:"path"`
	Line           *int64          `json:"line"`
	Title          string          `json:"title"`
	Detail         json.RawMessage `json:"detail"`
	FirstSeenRunID string          `json:"first_seen_run_id"`
	FirstSeenAt    string          `json:"first_seen_at"`
	CreatedAt      string          `json:"created_at"`
	UpdatedAt      string          `json:"updated_at"`
}

// PipelineFindingList is the GET …/pipeline-runs/{run_id}/findings body.
type PipelineFindingList struct {
	Findings []PipelineFinding `json:"findings"`
}

// The closed vocabulary of PipelineFinding.Tool, mirroring
// enginekit/pipelinefindings.Tool*. ToolSBOM findings are informational: a
// bill of materials, never a vulnerability, and never blocking whatever the
// gate policy.
const (
	PipelineFindingToolSemgrep = "semgrep"
	PipelineFindingToolCheckov = "checkov"
	PipelineFindingToolTrivy   = "trivy"
	PipelineFindingToolSBOM    = "sbom"
)

// The platform's shared severity vocabulary for PipelineFinding.Severity,
// mirroring enginekit/pipelinefindings.Severity* - CRITICAL down to
// UNKNOWN, an unrecognised or not-applicable severity (an SBOM row, for
// example).
const (
	PipelineFindingSeverityCritical = "CRITICAL"
	PipelineFindingSeverityHigh     = "HIGH"
	PipelineFindingSeverityMedium   = "MEDIUM"
	PipelineFindingSeverityLow      = "LOW"
	PipelineFindingSeverityUnknown  = "UNKNOWN"
)

// ListPipelineFindings reads a run's persisted scan findings (GET
// …/pipeline-runs/{run_id}/findings) - the same rows the application's
// Security tab reads once a pipeline run exists for it. There is no paging:
// the route answers every finding of the run's own head_sha in one body.
func (c *Client) ListPipelineFindings(ctx context.Context, selector PipelineSelector,
	runID string) (*PipelineFindingList, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result PipelineFindingList
	if requestError := c.doPipelineRequest(ctx, http.MethodGet,
		fmt.Sprintf("%s%s/pipeline-runs/%s/findings", c.BaseURL, base, neturl.PathEscape(runID)),
		nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// PipelineRepositoryReference names the repository a definition belongs to,
// carried on the definition response so a caller who addressed by
// application learns which repository answered.
type PipelineRepositoryReference struct {
	ID            string  `json:"id"`
	Provider      string  `json:"provider"`
	Owner         string  `json:"owner"`
	Name          string  `json:"name"`
	DefaultBranch string  `json:"default_branch"`
	ApplicationID *string `json:"application_id"`
}

// StoredDefinitionID is the stored definition's id: definition_id when the
// platform answers it, else id, else empty.
func (definition *PipelineDefinition) StoredDefinitionID() string {
	if definition == nil {
		return ""
	}
	if definition.DefinitionID != "" {
		return definition.DefinitionID
	}
	return definition.ID
}

// PipelineStage is one stage of a resolved definition, flattened across its
// three declaration blocks (Section is "stages", "on_failure" or "finally").
type PipelineStage struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Section string   `json:"section"`
	Needs   []string `json:"needs"`
}

// PipelineDefinition is the GET/PUT …/pipeline body: the definition of
// record. ProtectedHash is nil until the fork-policy lane (WS-D) computes it.
type PipelineDefinition struct {
	// DefinitionID is the stored definition's own id, the one
	// 'ankra pipeline definitions approve' takes, named as the connect
	// response's definition.definition_id names it. ID is the same id under
	// the plain key. Both are empty when the platform does not name it; read
	// it with StoredDefinitionID.
	DefinitionID  string                      `json:"definition_id,omitempty"`
	ID            string                      `json:"id,omitempty"`
	Source        string                      `json:"source"`
	SpecYAML      string                      `json:"spec_yaml"`
	SpecHash      string                      `json:"spec_hash"`
	ProtectedHash *string                     `json:"protected_hash"`
	Stages        []PipelineStage             `json:"stages"`
	Violations    []string                    `json:"violations"`
	Repository    PipelineRepositoryReference `json:"repository"`
}

// PipelineDefinitionApproval is the GET/POST
// …/org/pipelines/definitions/{id}[/approve] body
// (go/internal/pipelineapi/approval.go definitionApprovalResponse,
// ankra-vn0bd.10.8): one stored definition's protected-authority approval
// state, addressed by the definition's own id rather than through a
// repository or application - the id a pull request status comment names,
// or a run detail's ApproveDefinitionID (to approve) or AuthorityDefinitionID
// (to inspect the trusted authority).
//
// ApprovedHash is "" until an administrator approves it; once they do it
// equals ProtectedHash. It is redundant with ProtectedHash under today's
// one-hash-per-row model, and carried anyway so a caller that reads only
// this field learns "approved, and at exactly this hash" without
// cross-referencing ApprovedAt's presence against a second field.
type PipelineDefinitionApproval struct {
	DefinitionID  string  `json:"definition_id"`
	ProtectedHash string  `json:"protected_hash"`
	ApprovedHash  string  `json:"approved_hash"`
	ApprovedAt    *string `json:"approved_at"`
	ApprovedBy    string  `json:"approved_by"`
	// RerunRuns are the ids of the runs an approval started again: the newest
	// run of each open pull request and branch that waited for it. RerunSummary
	// says so in sentences, with the runs it left alone and why, and
	// RerunsNotStarted reports that the waiting runs could not be read, so none
	// was started. All three are empty on a read, and from a platform older
	// than them.
	RerunRuns        []string `json:"reran_runs,omitempty"`
	RerunSummary     string   `json:"rerun_summary,omitempty"`
	RerunsNotStarted bool     `json:"reruns_not_started,omitempty"`
}

// PipelinePlannedStep is one node of a dry-run DAG.
//
// Network is the egress tier the step would run on, already resolved through
// the stage, the pipeline's defaults and the kind's own default, so a
// definition naming no tier anywhere still says what each step will be
// allowed to reach. A platform that resolves tiers always names one, so ""
// means only "this Ankra is older than the field" - never "this step was
// planned with no egress", which is the tier "none". It is the one field here
// carrying omitempty, so re-encoding for -o json leaves the key out exactly
// where the platform did and a script cannot read the unknown as a value.
type PipelinePlannedStep struct {
	StepKey        string   `json:"step_key"`
	Stage          string   `json:"stage"`
	Kind           string   `json:"kind"`
	Network        string   `json:"network,omitempty"`
	DependsOn      []string `json:"depends_on"`
	RunCondition   string   `json:"run_condition"`
	TimeoutSeconds int      `json:"timeout_seconds"`
	// AffectedByGraph marks a step the run's checkout decides from the
	// dependency graph (the stage declares affected:): planned, and skipped
	// as not affected when no changed file reaches it.
	AffectedByGraph bool `json:"affected_by_graph,omitempty"`
}

// PipelineAffectedAnalysis is the dependency-graph request the run's checkout
// would answer for one event: the change, each affected: stage's resolved
// targets, and the digest of the platform's analysis program.
type PipelineAffectedAnalysis struct {
	ChangedFiles  []string                 `json:"changed_files"`
	Targets       []PipelineAffectedTarget `json:"targets"`
	ProgramDigest string                   `json:"program_sha256"`
}

// PipelineAffectedTarget is one stage's resolved affected: targets, and for
// a stage under changes: auto the scripts whose inputs are inferred.
type PipelineAffectedTarget struct {
	Stage   string                   `json:"stage"`
	Go      []string                 `json:"go"`
	Pnpm    []string                 `json:"pnpm"`
	Scripts []PipelineAffectedScript `json:"scripts,omitempty"`
}

// PipelineAffectedScript is one script handed to the inference.
type PipelineAffectedScript struct {
	WorkingDirectory string `json:"working_directory"`
	Text             string `json:"text"`
}

// PipelineAutoChangesOutcome is what changes: auto decided for one stage:
// ran, left_out, checkout (the run's checkout decides from what its script
// reads), not_inferred (it runs on every change) or skipped_other, and the
// sentence that says why.
type PipelineAutoChangesOutcome struct {
	Stage   string   `json:"stage"`
	Outcome string   `json:"outcome"`
	Reason  string   `json:"reason"`
	Group   []string `json:"group,omitempty"`
}

// PipelineSkippedStage is one stage a dry run would not execute.
type PipelineSkippedStage struct {
	Stage   string `json:"stage"`
	StepKey string `json:"step_key"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// PipelineEventPlan is the planner's answer for one synthetic event
// (`validate` probes a push and a pull request against the default branch).
type PipelineEventPlan struct {
	Event          string                 `json:"event"`
	Run            bool                   `json:"run"`
	Reason         *string                `json:"reason"`
	MatchedTrigger *string                `json:"matched_trigger"`
	Steps          []PipelinePlannedStep  `json:"steps"`
	Skipped        []PipelineSkippedStage `json:"skipped"`
	Diagnostics    []string               `json:"diagnostics"`
	// AffectedAnalysis is the dependency-graph request, nil when no stage's
	// answer is left to the run's checkout.
	AffectedAnalysis *PipelineAffectedAnalysis `json:"affected_analysis,omitempty"`
	// AutoChanges is what changes: auto decided for each stage it reaches.
	// An Ankra older than the setting sends none.
	AutoChanges []PipelineAutoChangesOutcome `json:"auto_changes,omitempty"`
	// LocalReasons is filled by `ankra pipeline validate`, not the API: for
	// a stage whose inputs were inferred, the local analysis' sentence for
	// why it runs or is skipped.
	LocalReasons map[string]string `json:"local_reasons,omitempty"`
	// LocalAffected is filled by `ankra pipeline validate`, not the API: the
	// answer the same analysis gave against the local checkout, per stage
	// (true: a changed file reaches it). A stage it gave no answer for is
	// absent, and the run's checkout decides it.
	LocalAffected map[string]bool `json:"local_affected,omitempty"`
}

// PipelineValidation is the POST …/pipeline/validate body: a dry run that
// writes nothing.
type PipelineValidation struct {
	Severity   string              `json:"severity"`
	Violations []string            `json:"violations"`
	Events     []PipelineEventPlan `json:"events"`
	// PathSets is every named path set the definition declares (path_sets:),
	// expanded. Omitted when the definition declares none, or when the
	// platform is older than the field.
	PathSets []PipelinePathSet `json:"path_sets,omitempty"`
}

// PipelinePathSet is one named path set in a dry run: its patterns with every
// set it includes expanded, the sets it includes directly, and each list that
// references it ("on.push.paths", `stage "test" paths`, `path set "backend"`).
type PipelinePathSet struct {
	Name     string   `json:"name"`
	Patterns []string `json:"patterns"`
	Includes []string `json:"includes"`
	UsedBy   []string `json:"used_by"`
}

// PipelineSchedule is the wire shape of a `pipeline_schedules` row.
// NextFireAt is null until the (not yet built) dispatch loop computes one,
// which is not the same as "never fires".
type PipelineSchedule struct {
	ID           string          `json:"id"`
	RepositoryID string          `json:"repository_id"`
	Cron         string          `json:"cron"`
	Timezone     string          `json:"timezone"`
	Ref          string          `json:"ref"`
	Inputs       json.RawMessage `json:"inputs"`
	Enabled      bool            `json:"enabled"`
	NextFireAt   *string         `json:"next_fire_at"`
	LastFiredAt  *string         `json:"last_fired_at"`
	LastRunID    *string         `json:"last_run_id"`
	CreatedAt    string          `json:"created_at"`
	UpdatedAt    string          `json:"updated_at"`
}

// PipelineScheduleList is the GET …/pipeline/schedules body.
//
// NotRunning is the pipeline file's on.schedule entries that no schedule
// starts. It is nil when the server did not read the file (Definition.State
// says why) or is too old to answer it: which entries nothing starts is then
// unknown, and not "none".
type PipelineScheduleList struct {
	Schedules  []PipelineScheduleListItem  `json:"schedules"`
	NotRunning []PipelineUnfiredSchedule   `json:"not_running"`
	Definition *PipelineScheduleDefinition `json:"definition,omitempty"`
}

// PipelineScheduleListItem is one schedule of the list with what a firing of
// it does. Runs is "yes", "no" or "unknown", and empty from a server too old
// to answer it. RunsReason says why a schedule does not run. Declared is the
// pipeline file's entry a firing runs, nil when the file has none or was not
// read.
type PipelineScheduleListItem struct {
	PipelineSchedule `yaml:",inline"`
	LastReason       *string                   `json:"last_reason"`
	Runs             string                    `json:"runs,omitempty"`
	RunsReason       *string                   `json:"runs_reason"`
	Declared         *PipelineDeclaredSchedule `json:"declared"`
}

// PipelineDeclaredSchedule is one on.schedule entry as the pipeline file has
// it. Branch is nil when the entry names none; Stages is empty when it runs
// the whole pipeline.
type PipelineDeclaredSchedule struct {
	Cron   string   `json:"cron"`
	Branch *string  `json:"branch"`
	Stages []string `json:"stages"`
}

// PipelineUnfiredSchedule is one on.schedule entry of the pipeline file that no
// schedule fires. Reachable is whether a schedule with its cron on its branch
// (the default branch when Branch is nil) would start it: false when an entry
// above it takes that firing, and nil from a server too old to answer it.
type PipelineUnfiredSchedule struct {
	PipelineDeclaredSchedule `yaml:",inline"`
	Reachable                *bool `json:"reachable,omitempty"`
}

// PipelineScheduleDefinition is what the server's read of the pipeline file
// found: State is "read", "absent", "unreadable", "unavailable" or
// "workspaces_only".
type PipelineScheduleDefinition struct {
	State    string  `json:"state"`
	SpecHash *string `json:"spec_hash"`
}

// CreatePipelineScheduleRequest is the POST …/pipeline/schedules body.
type CreatePipelineScheduleRequest struct {
	Cron     string            `json:"cron"`
	Timezone string            `json:"timezone,omitempty"`
	Ref      string            `json:"ref,omitempty"`
	Inputs   map[string]string `json:"inputs,omitempty"`
	Enabled  *bool             `json:"enabled,omitempty"`
}

// UpdatePipelineScheduleRequest is the PUT …/pipeline/schedules/{id} body.
// Every member is a pointer so an omitted field leaves the stored value
// alone - the server contract, mirrored here.
type UpdatePipelineScheduleRequest struct {
	Cron     *string            `json:"cron,omitempty"`
	Timezone *string            `json:"timezone,omitempty"`
	Ref      *string            `json:"ref,omitempty"`
	Inputs   *map[string]string `json:"inputs,omitempty"`
	Enabled  *bool              `json:"enabled,omitempty"`
}

// PipelineRepository is the wire shape of a `pipeline_repositories` row
// (go/internal/pipelineapi/repositories.go repositoryResponse): what
// `pipeline repositories list|get|connect|disconnect` (ankra-vn0bd.4.2)
// address. ApplicationID links the repository to an application inside the
// organisation without changing that application's own pipeline_source
// disposition; ClusterID overrides the organisation's declared CI cluster
// (`GET /org/ci-settings`) for this repository's pipelines. Both are nil
// when the connect named none - a repository's pipelines then fall back to
// the organisation's setting.
type PipelineRepository struct {
	ID             string  `json:"id"`
	OrganisationID string  `json:"organisation_id"`
	Provider       string  `json:"provider"`
	Owner          string  `json:"owner"`
	Name           string  `json:"name"`
	CredentialName string  `json:"credential_name"`
	DefaultBranch  string  `json:"default_branch"`
	ApplicationID  *string `json:"application_id"`
	ClusterID      *string `json:"cluster_id"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
	// MergeTrainEnabled and MergeTrainMaxCars are the repository's merge
	// train settings. Both are nil when the platform predates them in the
	// listing (cluster ankra-q573dh.37): unknown, not off - read the train
	// itself (GetPipelineMergeTrain) for an answer.
	MergeTrainEnabled *bool `json:"merge_train_enabled,omitempty"`
	MergeTrainMaxCars *int  `json:"merge_train_max_cars,omitempty"`
	// WorkspacesOnly reports a repository connected for Ankra Workspaces
	// only (cluster ankra-b5c3as.31): no trigger starts a run for it, no
	// commit status or check run is posted for it and its committed pipeline
	// file is never recorded as a definition, while 'ankra exec' and
	// 'ankra workspace' keep working. Nil when the platform predates the mode:
	// unknown, which every such repository was in practice an ordinary
	// pipeline repository.
	WorkspacesOnly *bool `json:"workspaces_only,omitempty"`
	// AutomaticInfrastructureRerun reports whether Ankra re-runs, by itself,
	// the failed steps of a push run of the default branch that ended without
	// a verdict on the code (a step Ankra failed, one never placed on a CI
	// node, a timeout on a starved CI pool), at most twice per commit (cluster
	// ankra-borw5d.1). Off by default. Nil when the platform predates the
	// setting: unknown, not off.
	AutomaticInfrastructureRerun *bool `json:"automatic_infrastructure_rerun,omitempty"`
	// ActionCache reports whether Ankra answers a step from a passing result
	// the repository already produced on exactly the same checked-out tree,
	// step definition, pipeline definition and authority, instead of running
	// it again (cluster ankra-30fbxm.3). Off by default. Nil when the platform
	// predates the setting: unknown, not off.
	ActionCache *bool `json:"action_cache,omitempty"`
	// CarProof is which steps of the default branch's push run a merge train
	// car's passing result may answer (cluster ankra-rctc5p.4): "auto" every
	// main-phase stage whose scripts read nothing that differs between a car
	// and a push, "declared" only the stages that declare
	// event_independent: true, "off" none. It matters only with ActionCache
	// on. Nil when the platform predates the setting.
	CarProof *string `json:"car_proof,omitempty"`
}

// PipelineRepositoryDefinitionOutcome is what a connect did with the
// repository's committed pipeline file (go/internal/pipelineapi/repositories.go
// definitionBootstrapResponse): one of the pipelineonboard.Definition*
// statuses ("recorded", "already_recorded", "absent", "unreadable",
// "invalid", "unknown", and "workspaces_only" for a repository connected for
// Workspaces only, whose file is not read), the sentence behind it, the definition of record
// when one was recorded, and - when the committed file could not be read -
// why. A read failure never fails the connect itself: Status answers
// "unreadable" or "unknown" instead, and ReadError names the cause.
type PipelineRepositoryDefinitionOutcome struct {
	Status       string   `json:"status"`
	Detail       string   `json:"detail"`
	DefinitionID *string  `json:"definition_id"`
	SpecHash     *string  `json:"spec_hash"`
	Violations   []string `json:"violations"`
	ReadError    *string  `json:"read_error"`
}

// ConnectPipelineRepositoryRequest is the POST /pipelines/repositories body.
// CredentialName and DefaultBranch are optional: an absent credential
// connects the repository without reading its committed pipeline file (the
// connect result's Definition says so), and an absent branch takes the
// server's "main" default (pipelines.DefaultRepositoryBranch).
// ApplicationID and ClusterID are both optional and both addressed by id, not
// by name: an empty string connects no application and stores no CI cluster
// override. The server refuses (422) an application outside the organisation,
// a cluster outside the organisation, or a cluster whose agent has not
// advertised it can run pipeline steps
// (go/internal/usecase/pipelines/repositories.go validateRepositoryLinks).
// WorkspacesOnly connects the repository for Ankra Workspaces only; it is
// left out of the body when false, so a connect that does not ask for it
// sends exactly what it always sent. A platform that predates the mode
// ignores the member and connects an ordinary pipeline repository: the
// result's WorkspacesOnly is then nil, which is how a caller tells.
type ConnectPipelineRepositoryRequest struct {
	Provider       string `json:"provider"`
	Owner          string `json:"owner"`
	Name           string `json:"name"`
	CredentialName string `json:"credential_name,omitempty"`
	DefaultBranch  string `json:"default_branch,omitempty"`
	ApplicationID  string `json:"application_id,omitempty"`
	ClusterID      string `json:"cluster_id,omitempty"`
	WorkspacesOnly bool   `json:"workspaces_only,omitempty"`
}

// ConnectPipelineRepositoryResult is the 201 body: the connected repository
// plus what the connect did with its committed pipeline file.
type ConnectPipelineRepositoryResult struct {
	PipelineRepository
	Definition PipelineRepositoryDefinitionOutcome `json:"definition"`
}

// PipelineRepositoryList is the GET /pipelines/repositories body, newest
// first. NextCursor is null when the page was the last one.
type PipelineRepositoryList struct {
	Repositories []PipelineRepository `json:"repositories"`
	NextCursor   *string              `json:"next_cursor"`
}

// ListPipelineRepositoriesOptions is the GET /pipelines/repositories query.
type ListPipelineRepositoriesOptions struct {
	// Provider filters to one provider; empty lists every provider.
	Provider string
	// Owner and Name narrow the listing to one repository identity, compared
	// without case. A platform older than cluster ankra-q573dh.37 ignores
	// them and answers the unfiltered page, so a caller looking one
	// repository up must still match the rows it gets back.
	Owner  string
	Name   string
	Cursor string
	Limit  int
}

// PipelineRepositoryAlreadyConnectedError is the 409
// go/internal/pipelineapi/repositories.go writeRepositoryError answers for a
// repository the organisation already connected: the server's sentence
// (which already names the existing repository's id in prose) plus that id
// as its own field, so a caller does not have to parse the sentence to act
// on what it already has.
type PipelineRepositoryAlreadyConnectedError struct {
	Detail       string
	RepositoryID string
}

func (alreadyConnected *PipelineRepositoryAlreadyConnectedError) Error() string {
	if alreadyConnected == nil {
		return ""
	}
	return alreadyConnected.Detail
}

// PipelineValidationError is the platform's structured 422 for a dispatch or
// a definition write the planner refused
// (go/internal/pipelineapi/pipelineapi.go writePipelineError,
// pipelines.PlanRefusedError): the frozen reason, plus every diagnostic the
// planner recorded on the way there.
type PipelineValidationError struct {
	StatusCode  int
	Reason      string
	Diagnostics []string
}

func (validationError *PipelineValidationError) Error() string {
	if validationError == nil {
		return ""
	}
	if len(validationError.Diagnostics) == 0 {
		return validationError.Reason
	}
	return validationError.Reason + "\n  - " + strings.Join(validationError.Diagnostics, "\n  - ")
}

// PipelineLogStreamUnavailableError marks the step log relay's degraded-state
// 503 (go/internal/pipelineapi/streams.go logStreamUnavailableCode): the
// stream cannot be reached right now, distinct from a step whose log is
// simply empty. RetryAfterSeconds is the server's Retry-After, defaulting to
// 10 when the header is absent or does not parse.
type PipelineLogStreamUnavailableError struct {
	Detail            string
	RetryAfterSeconds int
}

func (unavailableError *PipelineLogStreamUnavailableError) Error() string {
	if unavailableError == nil {
		return ""
	}
	return unavailableError.Detail
}

// PipelineArtifactDownloadError is one artifact download refusal, carrying
// the status code the route answered alongside the platform's own error. The
// download route says four different things (404 for an artifact that is not
// there, 409 for one not settled or whose vault is gone, 410 for one the
// retention sweep removed), and the class matters to a caller that has
// somewhere else to look: a step log recorded as uploaded but answered 404
// has no object behind it any more, so the platform's retained log stream is
// worth trying. Error and Unwrap both delegate, so the wrapped error prints
// and compares exactly as it did before.
type PipelineArtifactDownloadError struct {
	StatusCode int
	Underlying error
}

func (downloadError *PipelineArtifactDownloadError) Error() string {
	if downloadError == nil || downloadError.Underlying == nil {
		return ""
	}
	return downloadError.Underlying.Error()
}

func (downloadError *PipelineArtifactDownloadError) Unwrap() error {
	if downloadError == nil {
		return nil
	}
	return downloadError.Underlying
}

// pipelineErrorFromResponse maps one non-2xx pipeline API response onto a
// typed or detail-carrying error. It is shared by every pipeline request path
// (JSON and SSE alike) so the mapping cannot drift between them.
func pipelineErrorFromResponse(statusCode int, body []byte, retryAfterHeader string) error {
	if statusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if denied := PermissionDeniedFromResponse(statusCode, body); denied != nil {
		return denied
	}

	// The repository-already-connected shape
	// (go/internal/pipelineapi/repositories.go writeRepositoryError):
	// {"detail": "...", "repository_id": "..."}. Checked ahead of the
	// generic refusal shape below, which would otherwise decode the same
	// body and drop the id in a bare errors.New.
	if statusCode == http.StatusConflict {
		var duplicate struct {
			Detail       string `json:"detail"`
			RepositoryID string `json:"repository_id"`
		}
		if unmarshalError := json.Unmarshal(body, &duplicate); unmarshalError == nil &&
			duplicate.Detail != "" && duplicate.RepositoryID != "" {
			return &PipelineRepositoryAlreadyConnectedError{Detail: duplicate.Detail, RepositoryID: duplicate.RepositoryID}
		}
	}

	// The planner-refusal shape: {"detail": "...", "diagnostics": [...]}.
	// json.Unmarshal fails outright when "detail" is the pydantic array shape
	// instead, so this branch is skipped for that case rather than silently
	// matching it.
	var refusal struct {
		Detail      string   `json:"detail"`
		Diagnostics []string `json:"diagnostics"`
	}
	if unmarshalError := json.Unmarshal(body, &refusal); unmarshalError == nil && refusal.Detail != "" {
		switch {
		case len(refusal.Diagnostics) > 0:
			return &PipelineValidationError{StatusCode: statusCode, Reason: refusal.Detail, Diagnostics: refusal.Diagnostics}
		case statusCode == http.StatusServiceUnavailable:
			return &PipelineLogStreamUnavailableError{
				Detail:            refusal.Detail,
				RetryAfterSeconds: parseRetryAfterSeconds(retryAfterHeader),
			}
		default:
			return errors.New(refusal.Detail)
		}
	}

	// The pydantic v2 422 shape: {"detail": [{"loc": [...], "msg": "..."}]}.
	if message := pipelineValidationDetailFromBody(body); message != "" {
		return errors.New(message)
	}

	return newUnexpectedResponseError("pipeline request failed", statusCode, redactedBodyForError(body, 500))
}

// parseRetryAfterSeconds reads the Retry-After header as seconds, defaulting
// to 10 (the server's own logStreamRetryAfterSeconds) when it is absent or
// not a plain integer.
func parseRetryAfterSeconds(header string) int {
	seconds, parseError := strconv.Atoi(strings.TrimSpace(header))
	if parseError != nil || seconds <= 0 {
		return 10
	}
	return seconds
}

// pipelineValidationDetailFromBody flattens the pydantic v2 422 body
// ({"detail": [{"loc": [...], "msg": "..."}]}) into "field: message" lines,
// mirroring mcpDetailFromBody.
func pipelineValidationDetailFromBody(body []byte) string {
	var validationEnvelope struct {
		Detail []struct {
			Loc []any  `json:"loc"`
			Msg string `json:"msg"`
		} `json:"detail"`
	}
	if unmarshalError := json.Unmarshal(body, &validationEnvelope); unmarshalError != nil || len(validationEnvelope.Detail) == 0 {
		return ""
	}
	messages := make([]string, 0, len(validationEnvelope.Detail))
	for _, item := range validationEnvelope.Detail {
		var path string
		for _, member := range item.Loc {
			if member == "body" || member == "query" || member == "path" {
				continue
			}
			if path != "" {
				path += "."
			}
			path += fmt.Sprintf("%v", member)
		}
		if path != "" {
			messages = append(messages, path+": "+item.Msg)
		} else {
			messages = append(messages, item.Msg)
		}
	}
	return strings.Join(messages, "; ")
}

// doPipelineRequest issues an authenticated JSON request against the pipeline
// API and decodes a 2xx response into target (nil target discards the body,
// which is every DELETE and any GET/POST whose caller only needs the error).
// A target that embeds RawDocument also keeps the body it was decoded from.
func (c *Client) doPipelineRequest(ctx context.Context, method string, endpoint string,
	payload any, target any) error {
	var bodyReader *bytes.Reader
	if payload != nil {
		encoded, marshalError := json.Marshal(payload)
		if marshalError != nil {
			return fmt.Errorf("marshal request: %w", marshalError)
		}
		bodyReader = bytes.NewReader(encoded)
	} else {
		bodyReader = bytes.NewReader(nil)
	}

	request, requestError := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if requestError != nil {
		return fmt.Errorf("create request: %w", requestError)
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Authorization", "Bearer "+c.Token)

	response, doError := c.HTTP.Do(request)
	if doError != nil {
		return fmt.Errorf("request failed: %w", doError)
	}
	defer closeBody(response)

	body, readError := readResponseBody(response)
	if readError != nil {
		return fmt.Errorf("read response: %w", readError)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return pipelineErrorFromResponse(response.StatusCode, body, response.Header.Get("Retry-After"))
	}
	if target == nil || len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	if unmarshalError := decodeKeepingRawDocument(body, target); unmarshalError != nil {
		return fmt.Errorf("parse response: %w", unmarshalError)
	}
	return nil
}

func pipelineRunsEndpoint(base string, options ListPipelineRunsOptions) string {
	query := neturl.Values{}
	if options.Status != "" {
		query.Set("status", options.Status)
	}
	if options.Trigger != "" {
		query.Set("trigger", options.Trigger)
	}
	if options.Branch != "" {
		query.Set("branch", options.Branch)
	}
	if options.HeadSHA != "" {
		query.Set("head_sha", options.HeadSHA)
	}
	if options.Cursor != "" {
		query.Set("cursor", options.Cursor)
	}
	if options.Limit > 0 {
		query.Set("limit", strconv.Itoa(options.Limit))
	}
	endpoint := base + "/pipeline-runs"
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	return endpoint
}

// ListPipelineRuns reads one page of the selected repository's runs, newest
// first (GET …/pipeline-runs).
func (c *Client) ListPipelineRuns(ctx context.Context, selector PipelineSelector,
	options ListPipelineRunsOptions) (*PipelineRunList, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result PipelineRunList
	if requestError := c.doPipelineRequest(ctx, http.MethodGet,
		c.BaseURL+pipelineRunsEndpoint(base, options), nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// CreatePipelineRun dispatches a manual run (POST …/pipeline-runs).
func (c *Client) CreatePipelineRun(ctx context.Context, selector PipelineSelector,
	request CreatePipelineRunRequest) (*CreatePipelineRunResult, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result CreatePipelineRunResult
	if requestError := c.doPipelineRequest(ctx, http.MethodPost,
		c.BaseURL+base+"/pipeline-runs", request, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// GetPipelineRun reads one run with its steps (GET …/pipeline-runs/{run_id}).
func (c *Client) GetPipelineRun(ctx context.Context, selector PipelineSelector,
	runID string) (*PipelineRunDetail, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result PipelineRunDetail
	if requestError := c.doPipelineRequest(ctx, http.MethodGet,
		fmt.Sprintf("%s%s/pipeline-runs/%s", c.BaseURL, base, neturl.PathEscape(runID)),
		nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// RerunPipelineRun opens a new run from a run that already happened (POST
// …/pipeline-runs/{run_id}/rerun). failedOnly restricts the new run to the
// steps that did not succeed, whatever depends on them, and the upstream
// steps they consume, the checkout included; the platform refuses one that
// could not run a step that failed. fullRun (?full_run=true) sets every path
// filter aside for the new run (ankra-efrnzf.17).
func (c *Client) RerunPipelineRun(ctx context.Context, selector PipelineSelector,
	runID string, failedOnly bool, fullRun bool) (*CreatePipelineRunResult, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	endpoint := fmt.Sprintf("%s%s/pipeline-runs/%s/rerun", c.BaseURL, base, neturl.PathEscape(runID))
	query := neturl.Values{}
	if failedOnly {
		query.Set("failed_only", "true")
	}
	if fullRun {
		query.Set("full_run", "true")
	}
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var result CreatePipelineRunResult
	if requestError := c.doPipelineRequest(ctx, http.MethodPost, endpoint, nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// CancelPipelineRun stops a run that has not concluded (POST
// …/pipeline-runs/{run_id}/cancel) and returns the run as the cancel left it.
//
// A run that had started and declares finally stages runs them before it
// concludes, so the answer can still read "running" with Cancelling true.
// force (?force=true) skips them: the run concludes at once, and a run already
// cancelling has its finally stages stopped. Without force, cancelling a run
// that is already cancelling answers the server's 409.
func (c *Client) CancelPipelineRun(ctx context.Context, selector PipelineSelector,
	runID string, force bool) (*PipelineRun, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	endpoint := fmt.Sprintf("%s%s/pipeline-runs/%s/cancel", c.BaseURL, base, neturl.PathEscape(runID))
	if force {
		endpoint += "?force=true"
	}
	var result PipelineRun
	if requestError := c.doPipelineRequest(ctx, http.MethodPost, endpoint, nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// ListPipelineArtifacts reads one keyset page of a run's stored step logs
// and artifacts (GET …/pipeline-runs/{run_id}/artifacts), oldest first. The
// server pages this listing (50 rows a page by default, 100 at most), so a
// caller that needs every artifact of a run must follow the answer's
// NextCursor until it comes back nil rather than read the first page as the
// whole record.
func (c *Client) ListPipelineArtifacts(ctx context.Context, selector PipelineSelector,
	runID string, options ListPipelineArtifactsOptions) (*PipelineArtifactList, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	endpoint := fmt.Sprintf("%s%s/pipeline-runs/%s/artifacts", c.BaseURL, base, neturl.PathEscape(runID))
	query := neturl.Values{}
	if options.Cursor != "" {
		query.Set("cursor", options.Cursor)
	}
	if options.Limit > 0 {
		query.Set("limit", strconv.Itoa(options.Limit))
	}
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var result PipelineArtifactList
	if requestError := c.doPipelineRequest(ctx, http.MethodGet, endpoint, nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// DownloadPipelineArtifact follows the 302 the download route answers
// (GET …/artifacts/{artifact_id}/download) and streams the artifact into
// destination. The route answers 404 for an artifact outside the caller's
// organisation or one that never existed, 409 while its step has not
// settled or its upload failed or its vault is gone, and 410 once the
// retention sweep removed it - check the artifact's own Status first
// (PipelineArtifactStatusUploaded is the only one a download can satisfy) to
// tell those apart from a plain mistake in the id. Every refusal comes back
// as a PipelineArtifactDownloadError carrying that status code, so a caller
// can branch on the class without re-parsing the body.
func (c *Client) DownloadPipelineArtifact(ctx context.Context, selector PipelineSelector,
	artifactID string, destination io.Writer) error {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return selectorError
	}
	endpoint := fmt.Sprintf("%s%s/artifacts/%s/download", c.BaseURL, base, neturl.PathEscape(artifactID))
	request, requestError := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if requestError != nil {
		return fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Authorization", "Bearer "+c.Token)

	// The default client's redirect policy strips Authorization when a
	// redirect crosses hosts, which is exactly right here: the 302 target is
	// a presigned vault URL on a different host, and the cluster-api bearer
	// token must never reach it.
	response, doError := c.StreamingHTTP.Do(request)
	if doError != nil {
		return fmt.Errorf("request failed: %w", doError)
	}
	defer closeBody(response)

	if response.StatusCode != http.StatusOK {
		body, readError := readResponseBody(response)
		if readError != nil {
			return fmt.Errorf("read response: %w", readError)
		}
		return &PipelineArtifactDownloadError{
			StatusCode: response.StatusCode,
			Underlying: pipelineErrorFromResponse(response.StatusCode, body, ""),
		}
	}
	if _, copyError := io.Copy(destination, response.Body); copyError != nil {
		return fmt.Errorf("download artifact: %w", copyError)
	}
	return nil
}

// GetPipelineDefinition reads the definition of record (GET …/pipeline).
func (c *Client) GetPipelineDefinition(ctx context.Context, selector PipelineSelector) (*PipelineDefinition, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result PipelineDefinition
	if requestError := c.doPipelineRequest(ctx, http.MethodGet, c.BaseURL+base+"/pipeline",
		nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// PutPipelineDefinition stores a generated-spec override as the repository's
// definition of record (PUT …/pipeline).
func (c *Client) PutPipelineDefinition(ctx context.Context, selector PipelineSelector,
	specYAML string) (*PipelineDefinition, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result PipelineDefinition
	if requestError := c.doPipelineRequest(ctx, http.MethodPut, c.BaseURL+base+"/pipeline",
		struct {
			SpecYAML string `json:"spec_yaml"`
		}{SpecYAML: specYAML}, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// ValidatePipelineDefinition dry-runs a definition without writing anything
// (POST …/pipeline/validate). An empty specYAML validates the stored
// definition instead of one the caller supplies. changedFiles is an optional
// dry-run diff: nil sends none, and the platform plans with no change list;
// a list plans the push and the pull request as if those files changed, so
// path filters decide.
func (c *Client) ValidatePipelineDefinition(ctx context.Context, selector PipelineSelector,
	specYAML string, changedFiles []string) (*PipelineValidation, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result PipelineValidation
	if requestError := c.doPipelineRequest(ctx, http.MethodPost, c.BaseURL+base+"/pipeline/validate",
		struct {
			SpecYAML     string   `json:"spec_yaml"`
			ChangedFiles []string `json:"changed_files,omitempty"`
		}{SpecYAML: specYAML, ChangedFiles: changedFiles}, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// pipelineDefinitionPath is the organisation-scoped path for one stored
// pipeline definition's approval state, addressed by the definition's own
// id rather than through PipelineSelector - the fifth family this package's
// doc comment describes.
func pipelineDefinitionPath(definitionID string) string {
	return "/api/v1/org/pipelines/definitions/" + neturl.PathEscape(definitionID)
}

// GetPipelineDefinitionApproval reads one stored pipeline definition's
// protected-authority approval state by its own id (GET
// …/pipelines/definitions/{id}): the identity of its protected sections, and
// who approved them and when, if anyone has. The server answers 404 for an
// id that does not exist in the caller's organisation, verbatim through
// doPipelineRequest's shared error mapping.
func (c *Client) GetPipelineDefinitionApproval(ctx context.Context, definitionID string) (*PipelineDefinitionApproval, error) {
	var result PipelineDefinitionApproval
	if requestError := c.doPipelineRequest(ctx, http.MethodGet,
		c.BaseURL+pipelineDefinitionPath(definitionID), nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// ApprovePipelineDefinition records an administrator's approval of one
// stored pipeline definition's protected sections (POST
// …/pipelines/definitions/{id}/approve): the human act "logic is open,
// authority is closed" requires before a definition that changed authority
// on the default branch is trusted (enginekit/pipelinepolicy).
//
// Only the repository's current default-branch definition can be approved,
// and only once, and only by a human actor - a service-account token is
// refused. The server's 404 (unknown id), 409 (not the current default-branch
// definition, already approved, or its protected sections were never
// hashed) and 403 (no human actor) sentinels are returned verbatim through
// doPipelineRequest's shared error mapping; this method neither rewrites nor
// retries them.
func (c *Client) ApprovePipelineDefinition(ctx context.Context, definitionID string) (*PipelineDefinitionApproval, error) {
	var result PipelineDefinitionApproval
	if requestError := c.doPipelineRequest(ctx, http.MethodPost,
		c.BaseURL+pipelineDefinitionPath(definitionID)+"/approve", nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// ListPipelineSchedules lists the repository's cron entries (GET
// …/pipeline/schedules).
func (c *Client) ListPipelineSchedules(ctx context.Context, selector PipelineSelector) (*PipelineScheduleList, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result PipelineScheduleList
	if requestError := c.doPipelineRequest(ctx, http.MethodGet, c.BaseURL+base+"/pipeline/schedules",
		nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// CreatePipelineSchedule adds a cron entry (POST …/pipeline/schedules).
func (c *Client) CreatePipelineSchedule(ctx context.Context, selector PipelineSelector,
	request CreatePipelineScheduleRequest) (*PipelineSchedule, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result PipelineSchedule
	if requestError := c.doPipelineRequest(ctx, http.MethodPost, c.BaseURL+base+"/pipeline/schedules",
		request, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// UpdatePipelineSchedule changes a cron entry (PUT
// …/pipeline/schedules/{schedule_id}).
func (c *Client) UpdatePipelineSchedule(ctx context.Context, selector PipelineSelector,
	scheduleID string, request UpdatePipelineScheduleRequest) (*PipelineSchedule, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result PipelineSchedule
	if requestError := c.doPipelineRequest(ctx, http.MethodPut,
		fmt.Sprintf("%s%s/pipeline/schedules/%s", c.BaseURL, base, neturl.PathEscape(scheduleID)),
		request, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// DeletePipelineSchedule removes a cron entry (DELETE
// …/pipeline/schedules/{schedule_id}). A schedule that was not there answers
// 404 rather than a silent success.
func (c *Client) DeletePipelineSchedule(ctx context.Context, selector PipelineSelector, scheduleID string) error {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return selectorError
	}
	return c.doPipelineRequest(ctx, http.MethodDelete,
		fmt.Sprintf("%s%s/pipeline/schedules/%s", c.BaseURL, base, neturl.PathEscape(scheduleID)),
		nil, nil)
}

// pipelineRepositoriesBasePath is the organisation-scoped route the
// repository onboarding surface is mounted on
// (go/internal/pipelineapi/repositories.go mountOrganisation). Unlike every
// other pipeline route it addresses no single repository or application, so
// it is a fixed path rather than something PipelineSelector.basePath builds.
const pipelineRepositoriesBasePath = "/api/v1/org/pipelines/repositories"

// pipelineRepositoriesEndpoint appends the GET …/pipelines/repositories
// query (provider filter, page cursor, limit) to the base path.
func pipelineRepositoriesEndpoint(base string, options ListPipelineRepositoriesOptions) string {
	query := neturl.Values{}
	if options.Provider != "" {
		query.Set("provider", options.Provider)
	}
	if options.Owner != "" {
		query.Set("owner", options.Owner)
	}
	if options.Name != "" {
		query.Set("name", options.Name)
	}
	if options.Cursor != "" {
		query.Set("cursor", options.Cursor)
	}
	if options.Limit > 0 {
		query.Set("limit", strconv.Itoa(options.Limit))
	}
	endpoint := base
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	return endpoint
}

// ListPipelineRepositories reads one page of the organisation's connected
// repositories, newest first (GET /org/pipelines/repositories).
func (c *Client) ListPipelineRepositories(ctx context.Context,
	options ListPipelineRepositoriesOptions) (*PipelineRepositoryList, error) {
	var result PipelineRepositoryList
	endpoint := pipelineRepositoriesEndpoint(c.BaseURL+pipelineRepositoriesBasePath, options)
	if requestError := c.doPipelineRequest(ctx, http.MethodGet, endpoint, nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// GetPipelineRepository reads one connected repository by id
// (GET /org/pipelines/repositories/{repository_id}).
func (c *Client) GetPipelineRepository(ctx context.Context, repositoryID string) (*PipelineRepository, error) {
	var result PipelineRepository
	endpoint := fmt.Sprintf("%s%s/%s", c.BaseURL, pipelineRepositoriesBasePath, neturl.PathEscape(repositoryID))
	if requestError := c.doPipelineRequest(ctx, http.MethodGet, endpoint, nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// ConnectPipelineRepository connects a bare Git repository to Ankra
// Pipelines (POST /org/pipelines/repositories) so a push/PR/tag webhook on it
// can start a run. A repository the organisation already connected - by
// provider, owner and name, compared without case - answers
// *PipelineRepositoryAlreadyConnectedError with the existing row's id rather
// than a second row.
func (c *Client) ConnectPipelineRepository(ctx context.Context,
	request ConnectPipelineRepositoryRequest) (*ConnectPipelineRepositoryResult, error) {
	var result ConnectPipelineRepositoryResult
	endpoint := c.BaseURL + pipelineRepositoriesBasePath
	if requestError := c.doPipelineRequest(ctx, http.MethodPost, endpoint, request, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// SetPipelineRepositoryCluster changes a connected repository's CI cluster
// override (PATCH /org/pipelines/repositories/{repository_id}), or clears it
// when clusterID is empty, without disconnecting the repository. It changes
// where the repository's next runs go; runs already queued or running keep
// the cluster they were pinned to. The server refuses (422) a cluster outside
// the organisation or one whose agent does not run pipeline steps.
func (c *Client) SetPipelineRepositoryCluster(ctx context.Context, repositoryID string,
	clusterID string) (*PipelineRepository, error) {
	var result PipelineRepository
	endpoint := fmt.Sprintf("%s%s/%s", c.BaseURL, pipelineRepositoriesBasePath, neturl.PathEscape(repositoryID))
	request := map[string]any{"cluster_id": nil}
	if clusterID != "" {
		request["cluster_id"] = clusterID
	}
	if requestError := c.doPipelineRequest(ctx, http.MethodPatch, endpoint, request, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// SetPipelineRepositoryWorkspacesOnly turns a connected repository's
// Workspaces-only mode on or off (PATCH
// /org/pipelines/repositories/{repository_id} naming only workspaces_only),
// leaving its CI cluster override alone. Turning it on while a pipeline run
// is queued or running answers the server's 409 and changes nothing. A
// platform that predates the mode answers 422 for the missing cluster_id,
// because the body names nothing it knows.
func (c *Client) SetPipelineRepositoryWorkspacesOnly(ctx context.Context, repositoryID string,
	isWorkspacesOnly bool) (*PipelineRepository, error) {
	var result PipelineRepository
	endpoint := fmt.Sprintf("%s%s/%s", c.BaseURL, pipelineRepositoriesBasePath, neturl.PathEscape(repositoryID))
	request := map[string]any{"workspaces_only": isWorkspacesOnly}
	if requestError := c.doPipelineRequest(ctx, http.MethodPatch, endpoint, request, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// SetPipelineRepositoryAutomaticInfrastructureRerun turns a connected
// repository's automatic infrastructure re-run on or off (PATCH
// /org/pipelines/repositories/{repository_id} naming only
// automatic_infrastructure_rerun), leaving its CI cluster override and mode
// alone. Switching it changes no run already concluded. A platform that
// predates the setting answers 422 for the missing cluster_id, because the
// body names nothing it knows.
func (c *Client) SetPipelineRepositoryAutomaticInfrastructureRerun(ctx context.Context, repositoryID string,
	isOn bool) (*PipelineRepository, error) {
	var result PipelineRepository
	endpoint := fmt.Sprintf("%s%s/%s", c.BaseURL, pipelineRepositoriesBasePath, neturl.PathEscape(repositoryID))
	request := map[string]any{"automatic_infrastructure_rerun": isOn}
	if requestError := c.doPipelineRequest(ctx, http.MethodPatch, endpoint, request, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// SetPipelineRepositoryActionCache turns a connected repository's action
// cache on or off (PATCH /org/pipelines/repositories/{repository_id} naming
// only action_cache), leaving its other settings alone. Switching it changes
// no run already planned. A platform that predates the setting answers 422
// for the missing cluster_id, because the body names nothing it knows.
func (c *Client) SetPipelineRepositoryActionCache(ctx context.Context, repositoryID string,
	isOn bool) (*PipelineRepository, error) {
	var result PipelineRepository
	endpoint := fmt.Sprintf("%s%s/%s", c.BaseURL, pipelineRepositoriesBasePath, neturl.PathEscape(repositoryID))
	request := map[string]any{"action_cache": isOn}
	if requestError := c.doPipelineRequest(ctx, http.MethodPatch, endpoint, request, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// SetPipelineRepositoryCarProof sets which steps of the default branch's
// push run a merge train car's passing result may answer (PATCH
// /org/pipelines/repositories/{repository_id} naming only car_proof: "auto",
// "declared" or "off"), leaving its other settings alone. The platform
// answers 422 for any other value. A platform that predates the setting
// answers 422 for the missing cluster_id, because the body names nothing it
// knows.
func (c *Client) SetPipelineRepositoryCarProof(ctx context.Context, repositoryID string,
	carProof string) (*PipelineRepository, error) {
	var result PipelineRepository
	endpoint := fmt.Sprintf("%s%s/%s", c.BaseURL, pipelineRepositoriesBasePath, neturl.PathEscape(repositoryID))
	request := map[string]any{"car_proof": carProof}
	if requestError := c.doPipelineRequest(ctx, http.MethodPatch, endpoint, request, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// DisconnectPipelineRepository disconnects a connected repository
// (DELETE /org/pipelines/repositories/{repository_id}), answering 204 with no
// body on success. Disconnecting is reversible by construction - connecting
// the same identity again revives the row - but a repository with a pipeline
// run still queued or running refuses with the server's own 409 sentence
// ("This repository has a pipeline run that is queued or running",
// pipelines.ErrRepositoryHasLiveRun), rendered here as a plain error, and a
// repository that was never connected, or was already disconnected, answers
// the same 404 as an unknown id (pipelines.ErrRepositoryNotFound).
func (c *Client) DisconnectPipelineRepository(ctx context.Context, repositoryID string) error {
	endpoint := fmt.Sprintf("%s%s/%s", c.BaseURL, pipelineRepositoriesBasePath, neturl.PathEscape(repositoryID))
	return c.doPipelineRequest(ctx, http.MethodDelete, endpoint, nil, nil)
}
