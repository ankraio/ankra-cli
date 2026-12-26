package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// When step 1 of an upgrade plan starts.
const (
	UpgradePlanStartNow    = "now"
	UpgradePlanStartAt     = "at"
	UpgradePlanStartWindow = "window"
)

// UpgradePlanStart says when an upgrade plan starts. At is set only with
// UpgradePlanStartAt.
type UpgradePlanStart struct {
	Mode string  `json:"mode"`
	At   *string `json:"at,omitempty"`
}

// UpgradePlanPreview is what creating an upgrade plan now would do.
type UpgradePlanPreview struct {
	RawDocument `json:"-" yaml:"-"`

	FromVersion   *string `json:"from_version"`
	TargetVersion string  `json:"target_version"`
	Hops          []struct {
		Index              int                     `json:"index"`
		Version            string                  `json:"version"`
		StartsAt           *string                 `json:"starts_at"`
		FinishesAt         *string                 `json:"finishes_at"`
		LiveChecksDeferred bool                    `json:"live_checks_deferred"`
		Preflight          *UpgradePreflightReport `json:"preflight"`
	} `json:"hops"`
	Estimate *struct {
		Description string `json:"description"`
	} `json:"estimate"`
	Window *struct {
		Description string `json:"window_description"`
	} `json:"window"`
	StartNote   string                   `json:"start_note"`
	Message     string                   `json:"message"`
	Refusal     *UpgradePlanRefusal      `json:"refusal"`
	RemovedAPIs *UpgradePreflightFinding `json:"removed_apis"`
}

// UpgradePlanRefusal is why the platform does not take a plan, with the
// preflight when a check blocked it.
type UpgradePlanRefusal struct {
	Kind      string                  `json:"kind"`
	Detail    string                  `json:"detail"`
	Preflight *UpgradePreflightReport `json:"preflight"`
}

// UpgradePlanRefusedError is a refused create or resume. Nothing changed.
type UpgradePlanRefusedError struct {
	UpgradePlanRefusal
}

func (refused *UpgradePlanRefusedError) Error() string {
	return refused.Detail
}

// UpgradePlan is a Kubernetes upgrade that moves one minor version at a time.
type UpgradePlan struct {
	RawDocument `json:"-" yaml:"-"`

	ID            string           `json:"id"`
	Status        string           `json:"status"`
	StatusReason  *string          `json:"status_reason"`
	StatusDetail  *string          `json:"status_detail"`
	Message       string           `json:"message"`
	FromVersion   string           `json:"from_version"`
	TargetVersion string           `json:"target_version"`
	HopCount      int              `json:"hop_count"`
	Start         UpgradePlanStart `json:"start"`
	Origin        string           `json:"origin"`
	CreatedAt     string           `json:"created_at"`
	NextCheckAt   *string          `json:"next_check_at"`
	CreatedBy     struct {
		Name string `json:"name"`
	} `json:"created_by"`
	Hops []struct {
		Index          int     `json:"index"`
		Status         string  `json:"status"`
		PlannedVersion string  `json:"planned_version"`
		Version        *string `json:"version"`
		ExecutionID    *string `json:"execution_id"`
		OutcomeDetail  *string `json:"outcome_detail"`
	} `json:"hops"`
}

// UpgradePlanList is a cluster's upgrade plans, newest first.
type UpgradePlanList struct {
	RawDocument `json:"-" yaml:"-"`

	Plans     []UpgradePlan `json:"plans"`
	Truncated bool          `json:"truncated"`
}

// CreateUpgradePlanRequest asks for a plan to a target version.
type CreateUpgradePlanRequest struct {
	TargetVersion    string           `json:"target_version"`
	Start            UpgradePlanStart `json:"start"`
	PauseBetweenHops bool             `json:"pause_between_hops,omitempty"`
	ForceDrain       bool             `json:"force_drain,omitempty"`
}

// ResumeUpgradePlanRequest says how a paused plan goes on.
type ResumeUpgradePlanRequest struct {
	AcceptFailedCheck bool `json:"accept_failed_check,omitempty"`
	ForceDrain        bool `json:"force_drain,omitempty"`
}

// PreviewUpgradePlan answers what a plan would do. It changes nothing.
func (c *Client) PreviewUpgradePlan(ctx context.Context, kind string, clusterID string, targetVersion string, start UpgradePlanStart) (*UpgradePlanPreview, error) {
	query := url.Values{"target_version": {targetVersion}, "start": {start.Mode}}
	if start.At != nil {
		query.Set("start_at", *start.At)
	}
	var preview UpgradePlanPreview
	if previewError := c.sendUpgradePlan(ctx, http.MethodGet, c.providerClusterURL(kind, clusterID, "upgrade-plans/preview")+"?"+query.Encode(), nil, &preview); previewError != nil {
		return nil, previewError
	}
	return &preview, nil
}

// ListUpgradePlans lists a cluster's upgrade plans.
func (c *Client) ListUpgradePlans(ctx context.Context, kind string, clusterID string, limit int) (*UpgradePlanList, error) {
	var plans UpgradePlanList
	requestURL := c.providerClusterURL(kind, clusterID, "upgrade-plans") + "?limit=" + strconv.Itoa(limit)
	if listError := c.sendUpgradePlan(ctx, http.MethodGet, requestURL, nil, &plans); listError != nil {
		return nil, listError
	}
	return &plans, nil
}

// GetUpgradePlan reads one upgrade plan.
func (c *Client) GetUpgradePlan(ctx context.Context, kind string, clusterID string, planID string) (*UpgradePlan, error) {
	return c.upgradePlanRequest(ctx, http.MethodGet, c.providerClusterURL(kind, clusterID, "upgrade-plans/"+url.PathEscape(planID)), nil)
}

// CreateUpgradePlan creates a plan. The platform answers an
// *UpgradePlanRefusedError, and creates nothing, when a check blocks.
func (c *Client) CreateUpgradePlan(ctx context.Context, kind string, clusterID string, request CreateUpgradePlanRequest) (*UpgradePlan, error) {
	return c.upgradePlanRequest(ctx, http.MethodPost, c.providerClusterURL(kind, clusterID, "upgrade-plans"), request)
}

// PauseUpgradePlan stops a plan before its next step.
func (c *Client) PauseUpgradePlan(ctx context.Context, kind string, clusterID string, planID string) (*UpgradePlan, error) {
	return c.upgradePlanRequest(ctx, http.MethodPost, c.providerClusterURL(kind, clusterID, "upgrade-plans/"+url.PathEscape(planID)+"/pause"), nil)
}

// ResumeUpgradePlan lets a paused plan go on.
func (c *Client) ResumeUpgradePlan(ctx context.Context, kind string, clusterID string, planID string, request ResumeUpgradePlanRequest) (*UpgradePlan, error) {
	return c.upgradePlanRequest(ctx, http.MethodPost, c.providerClusterURL(kind, clusterID, "upgrade-plans/"+url.PathEscape(planID)+"/resume"), request)
}

// CancelUpgradePlan ends a plan. A step in progress finishes; nothing is
// rolled back.
func (c *Client) CancelUpgradePlan(ctx context.Context, kind string, clusterID string, planID string) (*UpgradePlan, error) {
	return c.upgradePlanRequest(ctx, http.MethodPost, c.providerClusterURL(kind, clusterID, "upgrade-plans/"+url.PathEscape(planID)+"/cancel"), nil)
}

func (c *Client) upgradePlanRequest(ctx context.Context, method string, requestURL string, payload any) (*UpgradePlan, error) {
	var plan UpgradePlan
	if planError := c.sendUpgradePlan(ctx, method, requestURL, payload, &plan); planError != nil {
		return nil, planError
	}
	return &plan, nil
}

// sendUpgradePlan sends one upgrade plan request. A refusal is a document of
// its own ({detail, kind, preflight}), so it is read before the shared error
// mapping sees the answer. The platform runs the preflight to answer some of
// them, which can outlast the ordinary response timeout.
func (c *Client) sendUpgradePlan(ctx context.Context, method string, requestURL string, payload any, target any) error {
	encoded := []byte{}
	if payload != nil {
		marshalled, marshalError := json.Marshal(payload)
		if marshalError != nil {
			return fmt.Errorf("marshal request: %w", marshalError)
		}
		encoded = marshalled
	}
	request, requestError := http.NewRequestWithContext(ctx, method, requestURL, bytes.NewReader(encoded))
	if requestError != nil {
		return fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Content-Type", "application/json")
	statusCode, body, exchangeError := c.exchangeAuthenticated(c.httpClientForSlowWrite(), request)
	if exchangeError != nil {
		return exchangeError
	}
	if statusCode == http.StatusConflict {
		refusal := UpgradePlanRefusal{}
		if json.Unmarshal(body, &refusal) == nil && refusal.Detail != "" {
			return &UpgradePlanRefusedError{UpgradePlanRefusal: refusal}
		}
	}
	if responseError := errorFromResponse(statusCode, body); responseError != nil {
		return responseError
	}
	if decodeError := decodeKeepingRawDocument(body, target); decodeError != nil {
		return fmt.Errorf("parse response: %w", decodeError)
	}
	return nil
}

// KubernetesUpgradeWindow is the weekly time upgrades may run in, in UTC.
type KubernetesUpgradeWindow struct {
	Days          []string `json:"days"`
	StartHourUTC  int      `json:"start_hour_utc"`
	DurationHours int      `json:"duration_hours"`
}

// KubernetesUpgradePolicy is when a cluster's Kubernetes may be upgraded and
// whether new patch releases are installed on their own.
type KubernetesUpgradePolicy struct {
	RawDocument `json:"-" yaml:"-"`

	AutomaticPatchUpgrades bool                    `json:"automatic_patch_upgrades"`
	Window                 KubernetesUpgradeWindow `json:"window"`
	WindowDescription      string                  `json:"window_description"`
	WindowSource           string                  `json:"window_source"`
	WindowOpenNow          bool                    `json:"window_open_now"`
	NextWindowOpensUTC     *string                 `json:"next_window_opens_utc"`
	LastAutomaticPatch     struct {
		At     *string `json:"at"`
		Status *string `json:"status"`
		Detail *string `json:"detail"`
	} `json:"last_automatic_patch"`
	Message string `json:"message"`
}

// KubernetesUpgradePolicyChange holds the members to change: one that is
// absent keeps its value and one that is nil goes back to its default.
type KubernetesUpgradePolicyChange map[string]any

// GetKubernetesUpgradePolicy reads a cluster's Kubernetes upgrade policy.
func (c *Client) GetKubernetesUpgradePolicy(ctx context.Context, kind string, clusterID string) (*KubernetesUpgradePolicy, error) {
	var policy KubernetesUpgradePolicy
	if getError := c.sendJSONContext(ctx, http.MethodGet, c.providerClusterURL(kind, clusterID, "k8s-upgrade-policy"), nil, &policy); getError != nil {
		return nil, getError
	}
	return &policy, nil
}

// UpdateKubernetesUpgradePolicy changes a cluster's Kubernetes upgrade policy.
func (c *Client) UpdateKubernetesUpgradePolicy(ctx context.Context, kind string, clusterID string, change KubernetesUpgradePolicyChange) (*KubernetesUpgradePolicy, error) {
	var policy KubernetesUpgradePolicy
	if putError := c.sendJSONContext(ctx, http.MethodPut, c.providerClusterURL(kind, clusterID, "k8s-upgrade-policy"), change, &policy); putError != nil {
		return nil, putError
	}
	return &policy, nil
}
