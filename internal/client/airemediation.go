package client

import (
	"errors"
	"fmt"
	"net/http"
	"time"
)

// The organisation's AI auto-remediation policy: the envelope the platform
// copies into every dispatched remediation run. The policy as a whole is
// read-only here on purpose. Its full PUT is an organisation-admin,
// CSRF-protected browser lane, and giving an API token a way to widen
// autonomy is not a convenience worth having.
//
// The one write a token has is the approval channel: PUT
// .../policy/slack-webhook changes slack_webhook_id, the Slack alert
// destination the approval cards post to, and nothing else. It cannot touch
// the autonomy level, the per-tool overrides or the cluster scope.

// AIRemediationPolicy is the wire shape of
// GET /api/v1/org/ai-remediation/policy.
//
// UpdatedAt is the only field that separates a saved policy from the
// platform defaults. An organisation with no policy row is answered with the
// default DOCUMENT (enabled false, autonomy_level "propose") and HTTP 200,
// never a 404, so "nothing is configured" arrives looking exactly like a
// configured policy apart from a null updated_at. Every reader has to key on
// it; rendering the defaults as the organisation's choice would be a lie in
// the direction that matters.
//
// ClusterAllowList keeps null and [] apart deliberately. A []string decodes
// JSON null to nil and [] to an empty non-nil slice, and the platform's
// dispatcher reads the two differently: a null (or absent) allow list admits
// every cluster, while a list admits exactly its members, so an empty list
// admits none.
type AIRemediationPolicy struct {
	Enabled               bool              `json:"enabled" yaml:"enabled"`
	AutonomyLevel         string            `json:"autonomy_level" yaml:"autonomy_level"`
	TierOverrides         map[string]string `json:"tier_overrides" yaml:"tier_overrides"`
	SlackWebhookID        *string           `json:"slack_webhook_id" yaml:"slack_webhook_id"`
	ApproverUserIDs       []string          `json:"approver_user_ids" yaml:"approver_user_ids"`
	MaxActionsPerIncident int               `json:"max_actions_per_incident" yaml:"max_actions_per_incident"`
	CooldownMinutes       int               `json:"cooldown_minutes" yaml:"cooldown_minutes"`
	ClusterAllowList      []string          `json:"cluster_allow_list" yaml:"cluster_allow_list"`
	UpdatedAt             *time.Time        `json:"updated_at" yaml:"updated_at"`
}

// IsConfigured reports whether the organisation has actually saved a policy.
// A policy the platform synthesised from its defaults has never been written,
// so it has no updated_at.
func (policy *AIRemediationPolicy) IsConfigured() bool {
	return policy != nil && policy.UpdatedAt != nil
}

const (
	aiRemediationPolicyPath       = "/api/v1/org/ai-remediation/policy"
	aiRemediationSlackWebhookPath = "/api/v1/org/ai-remediation/policy/slack-webhook"
)

// aiRemediationSurfaceCLI tells the platform which surface made the change,
// for its record of who changed the approval channel and from where.
const aiRemediationSurfaceCLI = "cli"

// ErrAIRemediationChannelRouteMissing is a platform that predates the token
// route for the approval channel: the route is not registered, which answers
// a 404 without a handler's detail, or a 405.
var ErrAIRemediationChannelRouteMissing = errors.New(
	"this platform does not support changing the approval channel yet: PUT " +
		aiRemediationSlackWebhookPath + " is not registered there. " +
		"The channel can still be changed on the auto-remediation policy in the portal")

// setAIRemediationSlackWebhookRequest is the PUT body. SlackWebhookID is
// always sent, and null clears the channel, so it has no omitempty: leaving
// the key out is not the same request. Reason is optional and stays off the
// wire when empty.
type setAIRemediationSlackWebhookRequest struct {
	SlackWebhookID *string `json:"slack_webhook_id"`
	Reason         string  `json:"reason,omitempty"`
	Surface        string  `json:"surface"`
}

// GetAIRemediationPolicy reads the organisation's auto-remediation policy.
func (c *Client) GetAIRemediationPolicy() (*AIRemediationPolicy, error) {
	var policy AIRemediationPolicy
	if err := c.getJSON(c.BaseURL+aiRemediationPolicyPath, &policy); err != nil {
		return nil, fmt.Errorf("reading the AI auto-remediation policy: %w", err)
	}
	return &policy, nil
}

// SetAIRemediationSlackWebhook points the policy's approval cards at one
// Slack alert destination, or clears the channel when slackWebhookID is nil,
// and answers the whole policy as the platform stored it. It changes
// slack_webhook_id and nothing else.
//
// The platform refuses a token without ai.manage, or whose holder is not an
// organisation admin, with a 403, and an id that is not one of the
// organisation's Slack alert destinations with a 404 naming it. Both reach
// the caller as the platform's own detail. Only a 404 the router answered (no
// handler detail) or a 405 becomes ErrAIRemediationChannelRouteMissing.
func (c *Client) SetAIRemediationSlackWebhook(slackWebhookID *string, reason string) (*AIRemediationPolicy, error) {
	request := setAIRemediationSlackWebhookRequest{
		SlackWebhookID: slackWebhookID,
		Reason:         reason,
		Surface:        aiRemediationSurfaceCLI,
	}
	var policy AIRemediationPolicy
	if err := c.sendJSON(http.MethodPut, c.BaseURL+aiRemediationSlackWebhookPath, request, &policy); err != nil {
		if isRouteMissing(err) {
			return nil, ErrAIRemediationChannelRouteMissing
		}
		return nil, err
	}
	return &policy, nil
}
