package client

// The pipeline outcome reads (ankra-ynsxc7.3): how the pipeline runs of a
// repository, or of every repository the caller may see, concluded over a
// window (go/internal/pipelineapi/outcomes.go on the cluster-api).
//
//	GET /org/pipelines/outcomes?window=24h|7d|30d   every repository the caller may see
//	GET …/pipeline-outcomes?window=24h|7d|30d       one repository or application
//
// infra_error is Ankra failing to run the pipeline, never the pipeline's own
// work failing. A repository's percentiles are nil when no run in the window
// started: unknown, never zero.

import (
	"context"
	"errors"
	neturl "net/url"
)

// ErrPipelineOutcomesUnavailable is a platform that answers the outcome read
// with 404: one older than the routes, or an application with no pipeline
// repository.
var ErrPipelineOutcomesUnavailable = errors.New("the platform does not report pipeline outcomes for this selection")

// PipelineOutcomeCounts is how many runs concluded with each outcome.
type PipelineOutcomeCounts struct {
	Runs       int `json:"runs" yaml:"runs"`
	Succeeded  int `json:"succeeded" yaml:"succeeded"`
	Failed     int `json:"failed" yaml:"failed"`
	InfraError int `json:"infra_error" yaml:"infra_error"`
	TimedOut   int `json:"timed_out" yaml:"timed_out"`
	Cancelled  int `json:"cancelled" yaml:"cancelled"`
	Skipped    int `json:"skipped" yaml:"skipped"`
}

// Unsuccessful is the runs that failed, timed out or Ankra could not run.
func (counts PipelineOutcomeCounts) Unsuccessful() int {
	return counts.Failed + counts.TimedOut + counts.InfraError
}

// Decisive is the runs that reached a verdict on the work: succeeded or
// unsuccessful. Cancelled and skipped runs said nothing about it.
func (counts PipelineOutcomeCounts) Decisive() int {
	return counts.Succeeded + counts.Unsuccessful()
}

// UnsuccessfulPercent is the unsuccessful share of decisive runs, in percent,
// and false when no run reached a verdict, which is not 0 %.
func (counts PipelineOutcomeCounts) UnsuccessfulPercent() (float64, bool) {
	decisive := counts.Decisive()
	if decisive == 0 {
		return 0, false
	}
	return float64(counts.Unsuccessful()) / float64(decisive) * 100, true
}

// PipelineOutcomeBucket is one bucket of the window and the runs that
// finished in it. Every bucket is present, oldest first.
type PipelineOutcomeBucket struct {
	Start                 string `json:"start" yaml:"start"`
	PipelineOutcomeCounts `yaml:",inline"`
}

// PipelineOutcomeRepository is one repository's runs over the window.
type PipelineOutcomeRepository struct {
	RepositoryID          string `json:"repository_id" yaml:"repository_id"`
	FullName              string `json:"full_name" yaml:"full_name"`
	P95QueueSeconds       *int64 `json:"p95_queue_seconds" yaml:"p95_queue_seconds"`
	P95DurationSeconds    *int64 `json:"p95_duration_seconds" yaml:"p95_duration_seconds"`
	PipelineOutcomeCounts `yaml:",inline"`
}

// Holdup standings: a stage named, runs that name no single stage, too few
// successful runs to call a pattern, and a read of the runs' steps that failed.
const (
	PipelineHoldupFound        = "found"
	PipelineHoldupNoClearStage = "no_clear_stage"
	PipelineHoldupTooFewRuns   = "too_few_runs"
	PipelineHoldupUnknown      = "unknown"
)

// PipelineOutcomeHoldup is the stage that decides how long one repository's
// successful runs take (ankra-5lg6oi), read over the last 7 days whatever the
// window: the stage on the critical path of most of the runs it ran in, how
// much sooner they would end without it, what holds it back and the one
// change to make. Only a "found" standing carries a stage and a finding, and
// Advice stays nil where there is nothing to change in the pipeline file;
// every other standing names none, and "unknown" says the platform could not
// read the runs, not that nothing holds them up. RunsRetried counts the runs
// the stage was retried in, which the wait and work medians leave out.
type PipelineOutcomeHoldup struct {
	Standing            string  `json:"standing" yaml:"standing"`
	RunsRead            int     `json:"runs_read" yaml:"runs_read"`
	Stage               *string `json:"stage" yaml:"stage"`
	RunsWithStage       *int    `json:"runs_with_stage" yaml:"runs_with_stage"`
	RunsHeldUp          *int    `json:"runs_held_up" yaml:"runs_held_up"`
	MedianRunSeconds    *int64  `json:"median_run_seconds" yaml:"median_run_seconds"`
	MedianSoonerSeconds *int64  `json:"median_sooner_seconds" yaml:"median_sooner_seconds"`
	MedianWaitSeconds   *int64  `json:"median_wait_seconds" yaml:"median_wait_seconds"`
	MedianWorkSeconds   *int64  `json:"median_work_seconds" yaml:"median_work_seconds"`
	RunsRetried         *int    `json:"runs_retried" yaml:"runs_retried"`
	Limit               *string `json:"limit" yaml:"limit"`
	WaitIsAnkras        *bool   `json:"wait_is_ankras" yaml:"wait_is_ankras"`
	SuggestedCPU        *string `json:"suggested_cpu" yaml:"suggested_cpu"`
	SuggestedCPURequest *string `json:"suggested_cpu_request" yaml:"suggested_cpu_request"`
	SuggestedMemory     *string `json:"suggested_memory" yaml:"suggested_memory"`
	Finding             *string `json:"finding" yaml:"finding"`
	Advice              *string `json:"advice" yaml:"advice"`
}

// PipelineOutcomeHistory is the body of every outcome route. Repositories
// come most unsuccessful runs first. Holdup is present on one repository's or
// application's outcomes only, and nil from a platform that predates it.
type PipelineOutcomeHistory struct {
	RawDocument   `json:"-" yaml:"-"`
	Window        string                      `json:"window" yaml:"window"`
	From          string                      `json:"from" yaml:"from"`
	To            string                      `json:"to" yaml:"to"`
	BucketSeconds int64                       `json:"bucket_seconds" yaml:"bucket_seconds"`
	Totals        PipelineOutcomeCounts       `json:"totals" yaml:"totals"`
	Buckets       []PipelineOutcomeBucket     `json:"buckets" yaml:"buckets"`
	Repositories  []PipelineOutcomeRepository `json:"repositories" yaml:"repositories"`
	Holdup        *PipelineOutcomeHoldup      `json:"holdup,omitempty" yaml:"holdup,omitempty"`
}

// GetPipelineOutcomeHistory reads how pipeline runs concluded over a window
// ("24h", "7d" or "30d"; empty takes the platform's default, 24h). A selector
// naming neither a repository nor an application reads every repository the
// caller may see. A 404 answers ErrPipelineOutcomesUnavailable.
func (c *Client) GetPipelineOutcomeHistory(ctx context.Context, selector PipelineSelector,
	window string) (*PipelineOutcomeHistory, error) {
	endpoint := c.BaseURL + "/api/v1/org/pipelines/outcomes"
	if selector.RepositoryID != "" || selector.ApplicationID != "" {
		base, selectorError := selector.basePath()
		if selectorError != nil {
			return nil, selectorError
		}
		endpoint = c.BaseURL + base + "/pipeline-outcomes"
	}
	if window != "" {
		endpoint += "?" + neturl.Values{"window": []string{window}}.Encode()
	}
	var result PipelineOutcomeHistory
	if requestError := c.doPipelineReadRequest(ctx, endpoint, &result,
		ErrPipelineOutcomesUnavailable); requestError != nil {
		return nil, requestError
	}
	if result.Buckets == nil {
		result.Buckets = []PipelineOutcomeBucket{}
	}
	if result.Repositories == nil {
		result.Repositories = []PipelineOutcomeRepository{}
	}
	return &result, nil
}
