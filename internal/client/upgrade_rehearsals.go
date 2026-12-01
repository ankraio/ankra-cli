package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Upgrade rehearsal statuses, as the platform sends them. A rehearsal is
// live while it is queued, running, kept or tearing down.
const (
	UpgradeRehearsalStatusQueued      = "queued"
	UpgradeRehearsalStatusRunning     = "running"
	UpgradeRehearsalStatusKept        = "kept"
	UpgradeRehearsalStatusTearingDown = "tearing_down"
	UpgradeRehearsalStatusFinished    = "finished"
	UpgradeRehearsalStatusFailed      = "failed"
	UpgradeRehearsalStatusCancelled   = "cancelled"
)

// UpgradeRehearsalEstimate is what an upgrade rehearsal of a cluster to a
// target would run and cost. The organisation is never charged for it.
type UpgradeRehearsalEstimate struct {
	ClusterID     string   `json:"cluster_id"`
	SourceVersion string   `json:"source_version"`
	TargetVersion string   `json:"target_version"`
	VersionPath   []string `json:"version_path"`
	// Servers is how many servers the rehearsal twin runs.
	Servers        int     `json:"servers"`
	EstimatedHours float64 `json:"estimated_hours"`
	// EstimateCents is what the twin costs Ankra, nil when a plan it needs
	// carries no price: the cost is then unknown, not zero.
	EstimateCents      *int64  `json:"estimate_cents"`
	Currency           string  `json:"currency"`
	TeardownAfterHours float64 `json:"teardown_after_hours"`
}

// UpgradeRehearsal is one upgrade rehearsal of a cluster, as the cluster's
// organisation reads it. It never names the twin cluster.
type UpgradeRehearsal struct {
	ID                string   `json:"id"`
	ClusterID         string   `json:"cluster_id"`
	Status            string   `json:"status"`
	Phase             string   `json:"phase"`
	SourceVersion     string   `json:"source_version"`
	VersionPath       []string `json:"version_path"`
	EstimateCents     *int64   `json:"estimate_cents"`
	ActualCents       *int64   `json:"actual_cents"`
	Currency          string   `json:"currency"`
	DeadlineAt        string   `json:"deadline_at"`
	KeepUntil         *string  `json:"keep_until"`
	RequestedBy       string   `json:"requested_by"`
	ConsentReason     string   `json:"consent_reason"`
	CreatedAt         string   `json:"created_at"`
	UpdatedAt         string   `json:"updated_at"`
	FinishedAt        *string  `json:"finished_at"`
	CancelRequestedAt *string  `json:"cancel_requested_at"`
	FailureReason     string   `json:"failure_reason"`
	HasReport         bool     `json:"has_report"`
	Verdict           string   `json:"verdict"`
}

// UpgradeRehearsalEstimateResponse is the estimate route's answer.
type UpgradeRehearsalEstimateResponse struct {
	RawDocument `json:"-" yaml:"-"`
	Estimate    UpgradeRehearsalEstimate `json:"estimate"`
}

// UpgradeRehearsalStartResponse is a started rehearsal and the estimate it
// recorded.
type UpgradeRehearsalStartResponse struct {
	RawDocument `json:"-" yaml:"-"`
	Rehearsal   UpgradeRehearsal         `json:"rehearsal"`
	Estimate    UpgradeRehearsalEstimate `json:"estimate"`
}

// UpgradeRehearsalResponse is one rehearsal.
type UpgradeRehearsalResponse struct {
	RawDocument `json:"-" yaml:"-"`
	Rehearsal   UpgradeRehearsal `json:"rehearsal"`
}

// UpgradeRehearsalListResponse is a cluster's rehearsals, newest first.
// Truncated is true when the platform left older ones out.
type UpgradeRehearsalListResponse struct {
	RawDocument `json:"-" yaml:"-"`
	Rehearsals  []UpgradeRehearsal `json:"rehearsals"`
	Truncated   bool               `json:"truncated"`
}

// UpgradeRehearsalReportResponse is a rehearsal's report, kept as the
// platform wrote it.
type UpgradeRehearsalReportResponse struct {
	RawDocument `json:"-" yaml:"-"`
	Report      json.RawMessage `json:"report"`
}

// upgradeRehearsalsURL is the bearer route of a cluster's rehearsals, with
// the path segments after it escaped one by one.
func (c *Client) upgradeRehearsalsURL(clusterID string, segments ...string) string {
	endpoint := fmt.Sprintf("%s/api/v1/org/clusters/%s/upgrade-rehearsals", c.BaseURL, url.PathEscape(clusterID))
	for _, segment := range segments {
		endpoint += "/" + url.PathEscape(segment)
	}
	return endpoint
}

// EstimateUpgradeRehearsal answers what a rehearsal of the cluster to
// targetVersion would run and cost. Nothing is written.
func (c *Client) EstimateUpgradeRehearsal(clusterID, targetVersion string) (*UpgradeRehearsalEstimateResponse, error) {
	endpoint := c.upgradeRehearsalsURL(clusterID, "estimate") + "?" +
		url.Values{"target_version": []string{targetVersion}}.Encode()
	var response UpgradeRehearsalEstimateResponse
	if requestError := c.sendJSON(http.MethodGet, endpoint, nil, &response); requestError != nil {
		return nil, requestError
	}
	return &response, nil
}

// StartUpgradeRehearsal queues a rehearsal of the cluster to targetVersion,
// recording consentReason as the organisation's consent.
func (c *Client) StartUpgradeRehearsal(clusterID, targetVersion, consentReason string) (*UpgradeRehearsalStartResponse, error) {
	payload := map[string]string{"target_version": targetVersion, "consent_reason": consentReason}
	var response UpgradeRehearsalStartResponse
	if requestError := c.sendJSON(http.MethodPost, c.upgradeRehearsalsURL(clusterID), payload, &response); requestError != nil {
		return nil, requestError
	}
	return &response, nil
}

// ListUpgradeRehearsals lists the cluster's rehearsals, newest first.
func (c *Client) ListUpgradeRehearsals(clusterID string) (*UpgradeRehearsalListResponse, error) {
	var response UpgradeRehearsalListResponse
	if requestError := c.sendJSON(http.MethodGet, c.upgradeRehearsalsURL(clusterID), nil, &response); requestError != nil {
		return nil, requestError
	}
	return &response, nil
}

// GetUpgradeRehearsal reads one rehearsal of the cluster.
func (c *Client) GetUpgradeRehearsal(clusterID, rehearsalID string) (*UpgradeRehearsalResponse, error) {
	var response UpgradeRehearsalResponse
	if requestError := c.sendJSON(http.MethodGet, c.upgradeRehearsalsURL(clusterID, rehearsalID), nil, &response); requestError != nil {
		return nil, requestError
	}
	return &response, nil
}

// CancelUpgradeRehearsal asks a rehearsal of the cluster to stop and tear
// its twin down.
func (c *Client) CancelUpgradeRehearsal(clusterID, rehearsalID string) (*UpgradeRehearsalResponse, error) {
	var response UpgradeRehearsalResponse
	if requestError := c.sendJSON(http.MethodPost, c.upgradeRehearsalsURL(clusterID, rehearsalID, "cancel"), nil,
		&response); requestError != nil {
		return nil, requestError
	}
	return &response, nil
}

// GetUpgradeRehearsalReport reads a rehearsal's report as JSON.
func (c *Client) GetUpgradeRehearsalReport(clusterID, rehearsalID string) (*UpgradeRehearsalReportResponse, error) {
	var response UpgradeRehearsalReportResponse
	if requestError := c.sendJSON(http.MethodGet, c.upgradeRehearsalsURL(clusterID, rehearsalID, "report"), nil,
		&response); requestError != nil {
		return nil, requestError
	}
	return &response, nil
}

// GetUpgradeRehearsalReportMarkdown reads a rehearsal's report as the
// markdown page the platform renders from it.
func (c *Client) GetUpgradeRehearsalReportMarkdown(clusterID, rehearsalID string) (string, error) {
	endpoint := c.upgradeRehearsalsURL(clusterID, rehearsalID, "report") + "?format=markdown"
	request, requestError := http.NewRequestWithContext(context.Background(), http.MethodGet, endpoint, nil)
	if requestError != nil {
		return "", fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Authorization", "Bearer "+c.Token)
	request.Header.Set("Accept", "text/markdown")
	response, doError := c.HTTP.Do(request)
	if doError != nil {
		return "", fmt.Errorf("request failed: %w", doError)
	}
	defer closeBody(response)
	body, readError := readResponseBody(response)
	if readError != nil {
		return "", fmt.Errorf("read response: %w", readError)
	}
	if responseError := errorFromResponse(response.StatusCode, body); responseError != nil {
		return "", responseError
	}
	return string(body), nil
}
