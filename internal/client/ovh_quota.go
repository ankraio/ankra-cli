package client

// OVHcloud quota tiers and the quota increase (ankra-ujbj6s.39).
//
// OVHcloud sells a region's limits in named quota tiers. The platform reads
// the tiers a region may switch to, and raises a limit by switching the
// region to the smallest allowed tier that meets it, through OVHcloud's own
// quota API:
//
//	GET  /api/v1/credentials/ovh/{credential_id}/quotas/tiers?region=DE1
//	POST /api/v1/credentials/ovh/{credential_id}/quotas/increase

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// QuotaTierLimit is one limit of a quota tier or of a region, in the
// platform's units (memory and volume in GB). Limit is nil when OVHcloud did
// not report it, which is not a limit of zero.
type QuotaTierLimit struct {
	Dimension string   `json:"dimension" yaml:"dimension"`
	Unit      string   `json:"unit" yaml:"unit"`
	Limit     *float64 `json:"limit" yaml:"limit"`
}

// OvhQuotaTier is one tier OVHcloud allows the project to switch a region
// to. Lowers names the limits it would lower; the platform never picks such
// a tier.
type OvhQuotaTier struct {
	Name      string           `json:"name" yaml:"name"`
	Limits    []QuotaTierLimit `json:"limits" yaml:"limits"`
	IsCurrent bool             `json:"is_current" yaml:"is_current"`
	Lowers    []string         `json:"lowers" yaml:"lowers"`
}

// OvhQuotaTierReport is a region's OVHcloud limits now and the tiers the
// project may switch it to.
type OvhQuotaTierReport struct {
	RawDocument     `json:"-" yaml:"-"`
	Provider        string           `json:"provider" yaml:"provider"`
	Region          string           `json:"region" yaml:"region"`
	Current         []QuotaTierLimit `json:"current" yaml:"current"`
	Tiers           []OvhQuotaTier   `json:"tiers" yaml:"tiers"`
	CostImplication string           `json:"cost_implication" yaml:"cost_implication"`
}

// QuotaIncreaseRequest is the body of a quota increase: the limit, the
// value wanted in the limit's unit, and the region it applies in.
type QuotaIncreaseRequest struct {
	Dimension string `json:"dimension"`
	NewLimit  int    `json:"new_limit"`
	Location  string `json:"location,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// QuotaTierChange is one limit a tier change moves. Previous is nil when
// OVHcloud did not report the limit before the change.
type QuotaTierChange struct {
	Dimension string   `json:"dimension" yaml:"dimension"`
	Unit      string   `json:"unit" yaml:"unit"`
	Previous  *float64 `json:"previous" yaml:"previous"`
	New       *float64 `json:"new" yaml:"new"`
}

// QuotaEscalation is what a person has to do when the platform cannot raise
// the limit itself.
type QuotaEscalation struct {
	Provider       string            `json:"provider" yaml:"provider"`
	Dimension      string            `json:"dimension" yaml:"dimension"`
	Location       string            `json:"location,omitempty" yaml:"location,omitempty"`
	Unit           string            `json:"unit,omitempty" yaml:"unit,omitempty"`
	CurrentLimit   *float64          `json:"current_limit,omitempty" yaml:"current_limit,omitempty"`
	RequestedLimit *float64          `json:"requested_limit,omitempty" yaml:"requested_limit,omitempty"`
	Increase       QuotaIncreasePath `json:"increase" yaml:"increase"`
	RequestText    string            `json:"request_text" yaml:"request_text"`
}

// QuotaIncreaseOutcome is where a quota increase landed: applied (the new
// limit reads back), submitted (the provider is still applying it), or
// manual_action_required (nothing was changed; Escalation says what a person
// does). NewLimit is nil when the limit was not read back, which is unknown,
// not unchanged.
type QuotaIncreaseOutcome struct {
	RawDocument       `json:"-" yaml:"-"`
	Provider          string            `json:"provider" yaml:"provider"`
	Status            string            `json:"status" yaml:"status"`
	Submitted         bool              `json:"submitted" yaml:"submitted"`
	Dimension         string            `json:"dimension" yaml:"dimension"`
	Location          string            `json:"location,omitempty" yaml:"location,omitempty"`
	Unit              string            `json:"unit,omitempty" yaml:"unit,omitempty"`
	PreviousLimit     *float64          `json:"previous_limit,omitempty" yaml:"previous_limit,omitempty"`
	RequestedLimit    float64           `json:"requested_limit" yaml:"requested_limit"`
	NewLimit          *float64          `json:"new_limit,omitempty" yaml:"new_limit,omitempty"`
	ProviderRequestID string            `json:"provider_request_id,omitempty" yaml:"provider_request_id,omitempty"`
	ProviderState     string            `json:"provider_state,omitempty" yaml:"provider_state,omitempty"`
	ProviderTier      string            `json:"provider_tier,omitempty" yaml:"provider_tier,omitempty"`
	TierChanges       []QuotaTierChange `json:"tier_changes,omitempty" yaml:"tier_changes,omitempty"`
	CostImplication   string            `json:"cost_implication,omitempty" yaml:"cost_implication,omitempty"`
	Escalation        *QuotaEscalation  `json:"escalation,omitempty" yaml:"escalation,omitempty"`
	Detail            string            `json:"detail" yaml:"detail"`
}

// Quota increase statuses the platform answers.
const (
	QuotaIncreaseApplied              = "applied"
	QuotaIncreaseSubmitted            = "submitted"
	QuotaIncreaseManualActionRequired = "manual_action_required"
)

// GetOvhQuotaTiers reads one region's OVHcloud limits and the quota tiers
// the project may switch it to.
func (c *Client) GetOvhQuotaTiers(credentialID, region string) (*OvhQuotaTierReport, error) {
	endpoint := fmt.Sprintf("%s/api/v1/credentials/ovh/%s/quotas/tiers?%s", c.BaseURL,
		url.PathEscape(credentialID), url.Values{"region": {region}}.Encode())
	var report OvhQuotaTierReport
	if getError := c.sendJSON(http.MethodGet, endpoint, nil, &report); getError != nil {
		return nil, getError
	}
	return &report, nil
}

// RequestOvhQuotaIncrease asks the platform to raise an OVHcloud limit. The
// platform spends up to 20 seconds following OVHcloud's operation, on top of
// its reads of the region's quota, before it answers, which can pass the
// shared client's 30-second header timeout. So the call rides the
// slow-write client, and the caller's ctx is the only bound on it (`ankra
// credentials ovh quotas request` gives it ovhQuotaRequestTimeout, 2
// minutes).
func (c *Client) RequestOvhQuotaIncrease(ctx context.Context, credentialID string,
	request QuotaIncreaseRequest) (*QuotaIncreaseOutcome, error) {
	endpoint := fmt.Sprintf("%s/api/v1/credentials/ovh/%s/quotas/increase", c.BaseURL, url.PathEscape(credentialID))
	var outcome QuotaIncreaseOutcome
	if postError := c.sendJSONSlow(ctx, http.MethodPost, endpoint, request, &outcome); postError != nil {
		return nil, postError
	}
	return &outcome, nil
}
