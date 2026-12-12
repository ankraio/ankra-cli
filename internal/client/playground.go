package client

// Playground: a real, writable Kubernetes cluster Ankra creates for the
// organisation on Ankra Cloud. Every organisation may hold one.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	neturl "net/url"
)

// CreatePlaygroundResult is the POST body.
type CreatePlaygroundResult struct {
	ClusterID string `json:"cluster_id"`
	Success   bool   `json:"success"`
}

// PlaygroundOrderedPlan is the size the environment was ordered at and its
// price of record; OrderedAt is null for a free environment nobody ordered.
type PlaygroundOrderedPlan struct {
	ID                string  `json:"id"`
	DisplayName       string  `json:"display_name"`
	Vcpus             int     `json:"vcpus"`
	MemoryGB          float64 `json:"memory_gb"`
	PriceMonthlyCents int     `json:"price_monthly_cents"`
	Currency          string  `json:"currency"`
	OrderedAt         *string `json:"ordered_at"`
}

// PlaygroundStatus is the provisioning state machine's public shape.
type PlaygroundStatus struct {
	ClusterID     string                 `json:"cluster_id"`
	Phase         string                 `json:"phase"`
	StatusMessage *string                `json:"status_message"`
	ExpiresAt     string                 `json:"expires_at"`
	Plan          *PlaygroundOrderedPlan `json:"plan"`
	// IsTrial reports an Ankra Cloud trial dev cluster, deleted at
	// TrialExpiresAt unless a card is saved first.
	IsTrial bool `json:"is_trial"`
	// TrialExpiresAt is when the trial ends, null for anything that is not a
	// live trial.
	TrialExpiresAt *string `json:"trial_expires_at"`
	// Shape is what the playground runs on: PlaygroundShapeDevCluster or
	// PlaygroundShapeManaged. Null from a platform that does not say.
	Shape *string `json:"shape"`
	// ExpectedReadySeconds is how long a playground of its shape usually
	// takes from order to ready. Null from a platform that does not say.
	ExpectedReadySeconds *int `json:"expected_ready_seconds"`
}

// Playground shapes the status reports.
const (
	// PlaygroundShapeDevCluster is an Ankra Cloud dev cluster: one server.
	PlaygroundShapeDevCluster = "dev_cluster"
	// PlaygroundShapeManaged is an Ankra Cloud Kubernetes cluster.
	PlaygroundShapeManaged = "managed"
)

// PlaygroundPlan is one orderable playground size with its price.
type PlaygroundPlan struct {
	ID                string  `json:"id"`
	DisplayName       string  `json:"display_name"`
	Summary           string  `json:"summary"`
	Vcpus             int     `json:"vcpus"`
	MemoryGB          float64 `json:"memory_gb"`
	StorageGB         int     `json:"storage_gb"`
	MaxPods           int     `json:"max_pods"`
	PriceMonthlyCents int     `json:"price_monthly_cents"`
	Currency          string  `json:"currency"`
	Available         bool    `json:"available"`
}

// PlaygroundMemoryQuota is the organisation's playground memory budget.
type PlaygroundMemoryQuota struct {
	LimitMiB int `json:"limit_mib"`
	UsedMiB  int `json:"used_mib"`
}

// PlaygroundPlanCatalog is the GET body of the plans route.
type PlaygroundPlanCatalog struct {
	Plans         []PlaygroundPlan `json:"plans"`
	DefaultPlanID string           `json:"default_plan_id"`
	Currency      string           `json:"currency"`
	// OrganisationHasPaidPlan reports whether a paid size can be ordered at
	// all - ordering one without a paid billing plan is refused with 402.
	OrganisationHasPaidPlan bool `json:"organisation_has_paid_plan"`
	// OrganisationHasPaymentCard is the second half of that answer: paid
	// orders also refuse without a card on file.
	OrganisationHasPaymentCard bool `json:"organisation_has_payment_card"`
	// OrganisationRequiresPaymentCard says whether that card is a condition
	// of ordering at all. It is false for an organisation on a custom plan,
	// which is invoiced against its agreement rather than collected by
	// Stripe. A pointer because an older server omits the field entirely,
	// and an absent answer is not an exemption - see RequiresPaymentCard.
	OrganisationRequiresPaymentCard *bool `json:"organisation_requires_payment_card"`
	// Quota is the memory budget paid playgrounds share (the free trial
	// sits outside it).
	Quota PlaygroundMemoryQuota `json:"quota"`
}

// RequiresPaymentCard reports whether the organisation has to hold a card
// before a paid order is accepted. A server that does not send the field at
// all is read as requiring one: that is true of every plan but the custom
// one, so an absent answer must not be mistaken for an exemption.
func (catalog PlaygroundPlanCatalog) RequiresPaymentCard() bool {
	return catalog.OrganisationRequiresPaymentCard == nil || *catalog.OrganisationRequiresPaymentCard
}

// ListPlaygroundPlans reads the orderable sizes with their prices and
// current availability.
func (c *Client) ListPlaygroundPlans() (*PlaygroundPlanCatalog, error) {
	url := fmt.Sprintf("%s/api/v1/org/clusters/playground/plans", c.BaseURL)
	var catalog PlaygroundPlanCatalog
	if err := c.getJSON(url, &catalog); err != nil {
		return nil, err
	}
	return &catalog, nil
}

// createPlaygroundRequest is the order body; an empty plan is omitted and
// means the free trial.
type createPlaygroundRequest struct {
	Plan string `json:"plan"`
}

// PlaygroundExistsError is the 409 a create answers when the organisation
// already holds a playground: the body names it ({detail, cluster_id}), so a
// caller that only wants a playground can carry on with the one that exists.
// It reads as the server's detail and unwraps to the same 409
// *UnexpectedResponseError every other refusal is, so existing handling of
// the 409 is unchanged.
type PlaygroundExistsError struct {
	ClusterID string
	Detail    string
}

func (e *PlaygroundExistsError) Error() string {
	if e.Detail != "" {
		return e.Detail
	}
	return "the organisation already has a playground (" + e.ClusterID + ")"
}

func (e *PlaygroundExistsError) Unwrap() error {
	return newBackendDetailError(http.StatusConflict, e.Error())
}

// CreatePlayground provisions the organisation's playground at the given
// size; an empty planID orders the free trial. A 409 means one already
// exists and comes back as a *PlaygroundExistsError naming it; a 503 means
// the playground cannot be created right now; a 402 means the organisation's
// Ankra Cloud account needs a payment method first. Every refusal carries the
// server's detail text through the shared unexpected-response error.
func (c *Client) CreatePlayground(planID string) (*CreatePlaygroundResult, error) {
	url := fmt.Sprintf("%s/api/v1/org/clusters/playground", c.BaseURL)
	var body any
	if planID != "" {
		body = createPlaygroundRequest{Plan: planID}
	}
	payload, marshalError := marshalOptionalJSON(body)
	if marshalError != nil {
		return nil, marshalError
	}
	request, requestError := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Content-Type", "application/json")
	c.applyAuthAndCSRFHeaders(request)

	response, doError := c.HTTP.Do(request)
	if doError != nil {
		return nil, fmt.Errorf("request failed: %w", doError)
	}
	defer closeBody(response)
	responseBody, readError := readResponseBody(response)
	if readError != nil {
		return nil, fmt.Errorf("read response: %w", readError)
	}
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusCreated {
		detail := detailFromBody(responseBody)
		if response.StatusCode == http.StatusConflict {
			var existing struct {
				ClusterID string `json:"cluster_id"`
			}
			if json.Unmarshal(responseBody, &existing) == nil && existing.ClusterID != "" {
				return nil, &PlaygroundExistsError{ClusterID: existing.ClusterID, Detail: detail}
			}
		}
		if detail != "" {
			return nil, newBackendDetailError(response.StatusCode, detail)
		}
		return nil, newUnexpectedResponseError("create playground", response.StatusCode, redactedBodyForError(responseBody, 500))
	}
	var result CreatePlaygroundResult
	if len(responseBody) > 0 {
		if decodeError := json.Unmarshal(responseBody, &result); decodeError != nil {
			return nil, fmt.Errorf("parse response: %w", decodeError)
		}
	}
	return &result, nil
}

// ExistingPlaygroundID returns the cluster id a create refusal names when
// the organisation already holds a playground, and "" for any other error.
func ExistingPlaygroundID(err error) string {
	var existing *PlaygroundExistsError
	if errors.As(err, &existing) {
		return existing.ClusterID
	}
	return ""
}

// ResizePlaygroundResult is the resize POST body. Message, RestartsServer
// and Disk are what an Ankra Cloud playground's resize answers; an older
// platform leaves them out.
type ResizePlaygroundResult struct {
	ClusterID      string                `json:"cluster_id"`
	Plan           PlaygroundOrderedPlan `json:"plan"`
	RestartsServer bool                  `json:"restarts_server,omitempty"`
	Message        string                `json:"message,omitempty"`
	Disk           *PlaygroundDiskGrowth `json:"disk,omitempty"`
}

// PlaygroundDiskGrowth is the disk growth a resize with a disk size
// started: the size the disk had (0 when the platform did not say), the
// size asked for, and the Ankra Cloud operation growing it.
type PlaygroundDiskGrowth struct {
	FromGB      int    `json:"from_gb"`
	ToGB        int    `json:"to_gb"`
	OperationID string `json:"operation_id"`
}

type resizePlaygroundDiskRequest struct {
	DiskGB int `json:"disk_gb"`
}

// ResizePlayground moves a playground's server to another Ankra Cloud plan in
// place. Ankra Cloud stops the server, moves it to the new plan and starts it
// again, and bills the new plan to the organisation's Ankra Cloud account from
// the change. A trial keeps its size, and a plan the playground cannot move
// to is refused with the plans it can.
func (c *Client) ResizePlayground(clusterID string, planID string) (*ResizePlaygroundResult, error) {
	url := fmt.Sprintf("%s/api/v1/org/clusters/playground/%s/resize",
		c.BaseURL, neturl.PathEscape(clusterID))
	var result ResizePlaygroundResult
	if err := c.postCSRFJSON(url, createPlaygroundRequest{Plan: planID}, &result, "resize playground"); err != nil {
		return nil, err
	}
	return &result, nil
}

// ResizePlaygroundDisk grows an Ankra Cloud playground's disk to diskGB
// without changing its plan. Ankra Cloud grows the disk while the
// playground runs, then restarts its server so the node sees the new size,
// and bills the disk beyond what the plan includes. The disk only grows, and
// a trial keeps its disk.
func (c *Client) ResizePlaygroundDisk(clusterID string, diskGB int) (*ResizePlaygroundResult, error) {
	url := fmt.Sprintf("%s/api/v1/org/clusters/playground/%s/resize",
		c.BaseURL, neturl.PathEscape(clusterID))
	var result ResizePlaygroundResult
	if err := c.postCSRFJSON(url, resizePlaygroundDiskRequest{DiskGB: diskGB}, &result, "grow playground disk"); err != nil {
		return nil, err
	}
	return &result, nil
}

// GetPlaygroundStatus reads the provisioning phase.
func (c *Client) GetPlaygroundStatus(clusterID string) (*PlaygroundStatus, error) {
	url := fmt.Sprintf("%s/api/v1/org/clusters/playground/%s/status",
		c.BaseURL, neturl.PathEscape(clusterID))
	var status PlaygroundStatus
	if err := c.getJSON(url, &status); err != nil {
		return nil, err
	}
	return &status, nil
}

// DestroyPlaygroundResult is the DELETE body: the phase the environment
// holds after the call, which is `deprovisioning` once teardown is
// scheduled, or the terminal phase it had already reached.
type DestroyPlaygroundResult struct {
	ClusterID string `json:"cluster_id"`
	Phase     string `json:"phase"`
}

// DestroyPlayground tears the organisation's playground down. Idempotent -
// an environment already deprovisioning or removed answers its current
// phase rather than an error, so a retry after a dropped response is not a
// failure.
//
// This is also the way out of a refused `ankra org domain set`: a live
// playground's wildcard DNS record is reconciled, so it is re-created every
// time an admin deletes it, and destroying the environment is what actually
// clears that blocker.
func (c *Client) DestroyPlayground(clusterID string) (*DestroyPlaygroundResult, error) {
	url := fmt.Sprintf("%s/api/v1/org/clusters/playground/%s",
		c.BaseURL, neturl.PathEscape(clusterID))
	var result DestroyPlaygroundResult
	if err := c.deleteCSRFJSON(url, &result, "destroy playground"); err != nil {
		return nil, err
	}
	return &result, nil
}
