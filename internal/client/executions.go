package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type StepSummary struct {
	Total     int `json:"total"`
	Succeeded int `json:"succeeded"`
	Failed    int `json:"failed"`
	Running   int `json:"running"`
	Pending   int `json:"pending"`
}

type ExecutionSummary struct {
	ID             string      `json:"id"`
	Scope          string      `json:"scope"`
	ClusterID      *string     `json:"cluster_id"`
	ClusterName    *string     `json:"cluster_name"`
	OrganisationID string      `json:"organisation_id"`
	Name           string      `json:"name"`
	DisplayName    string      `json:"display_name"`
	Type           string      `json:"type"`
	Status         string      `json:"status"`
	ErrorExcerpt   *string     `json:"error_excerpt"`
	StepSummary    StepSummary `json:"step_summary"`
	// Intent says what the execution does to its cluster as a whole:
	// "cluster_create" or "cluster_delete". Nil on every other execution,
	// on one started before the platform recorded it, and on platforms that
	// predate the field.
	Intent *string `json:"intent,omitempty"`
	// UserID is the user the platform recorded as starting the execution;
	// nil when none was recorded (an automated run, an older operation) or
	// the platform predates the field.
	UserID *string `json:"user_id"`
	// InitiatedBy names that user (their email or a service principal's
	// name). The platform fills it on a single-execution read, and only for
	// an active member of the organisation or one of its service principals;
	// for anyone else UserID is all it gives.
	InitiatedBy *string `json:"initiated_by"`
	CreatedAt   *string `json:"created_at"`
	UpdatedAt   *string `json:"updated_at"`
	// AttentionState is derived by the platform on every read: "none"
	// unless the execution ended failed, critical or cancelled; "resolved"
	// once every resource its failed steps targeted has recovered (a later
	// write execution on the same resource succeeded, the resource is up,
	// or it is gone); "open" otherwise. Empty on platforms that predate it.
	AttentionState string `json:"attention_state,omitempty"`
	// ResolvedByExecutionID names the later execution that cleared the
	// attention; nil when the resource itself recovered or nothing did.
	ResolvedByExecutionID *string `json:"resolved_by_execution_id,omitempty"`
}

type ExecutionStep struct {
	ID                 string                `json:"id"`
	Name               string                `json:"name"`
	Status             string                `json:"status"`
	Type               *string               `json:"type"`
	TargetResourceKind *string               `json:"target_resource_kind"`
	TargetResourceID   *string               `json:"target_resource_id"`
	ErrorExcerpt       *string               `json:"error_excerpt"`
	SchedulerName      *string               `json:"scheduler_name"`
	StartAt            *string               `json:"start_at"`
	StopAt             *string               `json:"stop_at"`
	CreatedAt          *string               `json:"created_at"`
	UpdatedAt          *string               `json:"updated_at"`
	DriftResources     []DriftResourceDetail `json:"drift_resources,omitempty"`
}

type DriftResourceDetail struct {
	APIVersion string   `json:"api_version,omitempty"`
	Kind       string   `json:"kind,omitempty"`
	Namespace  string   `json:"namespace,omitempty"`
	Name       string   `json:"name,omitempty"`
	DriftType  string   `json:"drift_type,omitempty"`
	Paths      []string `json:"paths,omitempty"`
}

type ExecutionDetail struct {
	Execution   ExecutionSummary `json:"execution"`
	Steps       []ExecutionStep  `json:"steps"`
	StepSummary StepSummary      `json:"step_summary"`
}

type ExecutionResultResponse struct {
	ExecutionID string       `json:"execution_id"`
	Results     []StepResult `json:"results"`
}

type StepResult struct {
	StepID    string         `json:"step_id"`
	Result    map[string]any `json:"result"`
	UpdatedAt *string        `json:"updated_at"`
}

type ExecutionListResponse struct {
	Result     []ExecutionSummary `json:"result"`
	Pagination Pagination         `json:"pagination"`
}

type ListExecutionsOptions struct {
	ClusterID          string
	Scope              string
	StatusList         []string
	TargetResourceKind string
	TargetResourceID   string
	// IncludeInternalExecutions also lists the platform's internal
	// maintenance executions, which every default listing hides: the
	// GitOps reconcile snapshot push that lands a "Sync cluster state from
	// Ankra" commit and may re-encrypt sealed files. It is sent only when
	// set, so the server default (hidden) is untouched otherwise.
	IncludeInternalExecutions bool
	// IncludePipelineSteps also lists the steps and reaps of the Ankra
	// Pipelines runs a CI cluster hosts (pipeline_step,
	// reap_pipeline_resources, reap_pipeline_workspace). They are a run's
	// work, not a change to the cluster, so the default listing leaves them
	// out. It is sent only when set; a platform that predates the parameter
	// ignores it and lists them anyway.
	IncludePipelineSteps bool
	// AttentionState keeps only executions in that derived attention state
	// ("open" for the needs-attention view, "resolved" for failures a later
	// run already cleared); empty lists every execution.
	AttentionState string
	Page           int
	PageSize       int
}

type CancelExecutionResponse struct {
	ExecutionID string  `json:"execution_id"`
	Status      string  `json:"status"`
	UpdatedAt   *string `json:"updated_at"`
}

type CancelStepResponse struct {
	ExecutionID string `json:"execution_id"`
	StepID      string `json:"step_id"`
	Status      string `json:"status"`
}

type BatchCancelExecutionsRequest struct {
	ExecutionIDs []string `json:"execution_ids"`
}

type BatchCancelExecutionsResponse struct {
	Cancelled  []string `json:"cancelled"`
	NotFound   []string `json:"not_found"`
	NotRunning []string `json:"not_running"`
}

func (c *Client) ListExecutions(opts ListExecutionsOptions) (ExecutionListResponse, error) {
	endpoint := fmt.Sprintf("%s/api/v1/org/executions", c.BaseURL)
	params := url.Values{}
	if opts.ClusterID != "" {
		params.Set("cluster_id", opts.ClusterID)
	}
	if opts.Scope != "" {
		params.Set("scope", opts.Scope)
	}
	for _, status := range opts.StatusList {
		if status != "" {
			params.Add("status", status)
		}
	}
	if opts.TargetResourceKind != "" {
		params.Set("target_resource_kind", opts.TargetResourceKind)
	}
	if opts.TargetResourceID != "" {
		params.Set("target_resource_id", opts.TargetResourceID)
	}
	if opts.IncludeInternalExecutions {
		params.Set("include_internal_executions", "true")
	}
	if opts.IncludePipelineSteps {
		params.Set("include_pipeline_steps", "true")
	}
	if opts.AttentionState != "" {
		params.Set("attention_state", opts.AttentionState)
	}
	if opts.Page > 0 {
		params.Set("page", fmt.Sprintf("%d", opts.Page))
	}
	if opts.PageSize > 0 {
		params.Set("page_size", fmt.Sprintf("%d", opts.PageSize))
	}
	if encoded := params.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}

	var response ExecutionListResponse
	if err := c.getJSON(endpoint, &response); err != nil {
		return ExecutionListResponse{}, err
	}
	return response, nil
}

func (c *Client) GetExecution(executionID string) (ExecutionDetail, error) {
	endpoint := fmt.Sprintf("%s/api/v1/org/executions/%s", c.BaseURL, url.PathEscape(executionID))
	var detail ExecutionDetail
	if err := c.getJSON(endpoint, &detail); err != nil {
		return ExecutionDetail{}, err
	}
	return detail, nil
}

func (c *Client) GetExecutionResult(executionID string) (ExecutionResultResponse, error) {
	endpoint := fmt.Sprintf("%s/api/v1/org/executions/%s/result", c.BaseURL, url.PathEscape(executionID))
	var response ExecutionResultResponse
	if err := c.getJSON(endpoint, &response); err != nil {
		return ExecutionResultResponse{}, err
	}
	return response, nil
}

func (c *Client) ListExecutionSteps(executionID string) ([]ExecutionStep, error) {
	endpoint := fmt.Sprintf("%s/api/v1/org/executions/%s/steps", c.BaseURL, url.PathEscape(executionID))
	var steps []ExecutionStep
	if err := c.getJSON(endpoint, &steps); err != nil {
		return nil, err
	}
	return steps, nil
}

func (c *Client) CancelExecution(ctx context.Context, executionID string) (*CancelExecutionResponse, error) {
	endpoint := fmt.Sprintf("%s/api/v1/org/executions/%s/cancel", c.BaseURL, url.PathEscape(executionID))
	return doExecutionPostJSON[CancelExecutionResponse](c, ctx, endpoint, nil)
}

func (c *Client) CancelExecutionStep(ctx context.Context, executionID, stepID string) (*CancelStepResponse, error) {
	endpoint := fmt.Sprintf("%s/api/v1/org/executions/%s/steps/%s/cancel", c.BaseURL, url.PathEscape(executionID), url.PathEscape(stepID))
	return doExecutionPostJSON[CancelStepResponse](c, ctx, endpoint, nil)
}

func (c *Client) BatchCancelExecutions(ctx context.Context, executionIDs []string) (*BatchCancelExecutionsResponse, error) {
	endpoint := fmt.Sprintf("%s/api/v1/org/executions/cancel", c.BaseURL)
	body := BatchCancelExecutionsRequest{ExecutionIDs: executionIDs}
	return doExecutionPostJSON[BatchCancelExecutionsResponse](c, ctx, endpoint, body)
}

func (c *Client) RetryExecution(ctx context.Context, executionID string) (*ExecutionSummary, error) {
	endpoint := fmt.Sprintf("%s/api/v1/org/executions/%s/retry", c.BaseURL, url.PathEscape(executionID))
	return doExecutionPostJSON[ExecutionSummary](c, ctx, endpoint, nil)
}

func doExecutionPostJSON[T any](c *Client, ctx context.Context, endpoint string, payload any) (*T, error) {
	var bodyReader *bytes.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("marshal payload: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	var req *http.Request
	var err error
	if bodyReader != nil {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bodyReader)
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	}
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	// An RBAC refusal (executions.operate at the execution's cluster, since
	// cluster#4672) says which permission is missing, like every other
	// client call, instead of the raw JSON body.
	if denied := PermissionDeniedFromResponse(resp.StatusCode, body); denied != nil {
		return nil, denied
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		trimmed := strings.TrimSpace(string(body))
		return nil, newUnexpectedResponseErrorWithMessage(resp.StatusCode, fmt.Sprintf("execution endpoint returned status %d: %s", resp.StatusCode, redactedBodyForError([]byte(trimmed), 500)))
	}

	if len(body) == 0 {
		var zero T
		return &zero, nil
	}

	var decoded T
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &decoded, nil
}
