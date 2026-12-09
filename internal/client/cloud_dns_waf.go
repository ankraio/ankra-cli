package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// WAFPolicy is an edge WAF policy: mode block, monitor or off, and sensitivity standard or strict.
type WAFPolicy struct {
	Mode        string `json:"mode"`
	Sensitivity string `json:"sensitivity"`
}

// WAFEffectivePolicy is the policy a zone's hostnames without one of their own get, and where it was set: a zone
// (SourceZone), the zone's project (SourceProject), or the default.
type WAFEffectivePolicy struct {
	Mode          string  `json:"mode"`
	Sensitivity   string  `json:"sensitivity"`
	Source        string  `json:"source"`
	SourceZone    *string `json:"source_zone"`
	SourceProject *string `json:"source_project"`
}

// WAFHostnamePolicy is one hostname's own policy, and the zone it was set at.
type WAFHostnamePolicy struct {
	Hostname  string    `json:"hostname"`
	WAF       WAFPolicy `json:"waf"`
	SetAtZone string    `json:"set_at_zone"`
	UpdatedAt time.Time `json:"updated_at"`
}

// WAFSettings is everything that decides a zone's WAF.
type WAFSettings struct {
	ZoneID    string              `json:"zone_id"`
	ZoneName  string              `json:"zone_name"`
	WAF       WAFPolicy           `json:"waf"`
	Inherits  bool                `json:"inherits"`
	Effective WAFEffectivePolicy  `json:"effective"`
	Hostnames []WAFHostnamePolicy `json:"hostnames"`
}

// WAFRule is a customer WAF rule, set at a zone (ZoneID, SetAtZone) or at a project (ProjectID).
type WAFRule struct {
	ID          string    `json:"id"`
	ZoneID      string    `json:"zone_id"`
	SetAtZone   string    `json:"set_at_zone"`
	ProjectID   *string   `json:"project_id"`
	Hostname    *string   `json:"hostname"`
	Description string    `json:"description"`
	Action      string    `json:"action"`
	PathPrefix  *string   `json:"path_prefix"`
	Methods     []string  `json:"methods"`
	Sources     []string  `json:"sources"`
	RuleIDs     []int     `json:"rule_ids"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// WAFRuleInput is a rule as the CLI writes it.
type WAFRuleInput struct {
	Action      string   `json:"action"`
	Hostname    string   `json:"hostname,omitempty"`
	Description string   `json:"description,omitempty"`
	PathPrefix  string   `json:"path_prefix,omitempty"`
	Methods     []string `json:"methods,omitempty"`
	Sources     []string `json:"sources,omitempty"`
	RuleIDs     []int    `json:"rule_ids,omitempty"`
	Enabled     *bool    `json:"enabled,omitempty"`
}

// ProjectWAFSettings is a project's edge WAF: the policy every zone of the project without one of its own follows, or
// none (WAF nil, Inherits true), in which case those zones follow the zones above them.
type ProjectWAFSettings struct {
	ProjectID string     `json:"project_id"`
	WAF       *WAFPolicy `json:"waf"`
	Inherits  bool       `json:"inherits"`
	UpdatedAt *time.Time `json:"updated_at"`
}

// WAFRules is the rules that apply at or below a zone, broadest zone first.
type WAFRules struct {
	Rules []WAFRule `json:"rules"`
}

// WAFEvent is one review log entry.
type WAFEvent struct {
	ID            string    `json:"id"`
	Hostname      string    `json:"hostname"`
	OccurredAt    time.Time `json:"occurred_at"`
	Outcome       string    `json:"outcome"`
	Reason        string    `json:"reason"`
	Mode          string    `json:"mode"`
	RuleIDs       []int     `json:"rule_ids"`
	CustomRuleID  *string   `json:"custom_rule_id"`
	Method        string    `json:"method"`
	Path          string    `json:"path"`
	ClientAddress string    `json:"client_address"`
	Count         int       `json:"count"`
}

// WAFEventPage is a page of review log entries and the cursor of the next, nil after the last.
type WAFEventPage struct {
	Events     []WAFEvent `json:"events"`
	NextCursor *string    `json:"next_cursor"`
}

// WAFEventQuery narrows and pages the review log.
type WAFEventQuery struct {
	Hostname string
	Cursor   string
	Limit    int
}

// WAFHistoryRule names the rule a history entry concerns and summarises it.
type WAFHistoryRule struct {
	ID      string `json:"id"`
	Summary string `json:"summary"`
}

// WAFHistoryState is a zone's or hostname's policy (mode and sensitivity), or a rule, before or after a change; the
// keys that do not apply to the entry are absent.
type WAFHistoryState struct {
	Mode        string   `json:"mode,omitempty"`
	Sensitivity string   `json:"sensitivity,omitempty"`
	Action      string   `json:"action,omitempty"`
	Hostname    *string  `json:"hostname,omitempty"`
	Description string   `json:"description,omitempty"`
	PathPrefix  *string  `json:"path_prefix,omitempty"`
	Methods     []string `json:"methods,omitempty"`
	Sources     []string `json:"sources,omitempty"`
	RuleIDs     []int    `json:"rule_ids,omitempty"`
	Enabled     *bool    `json:"enabled,omitempty"`
}

// WAFHistoryActor is who made a change: a platform member (platform_user), an Ankra Cloud user (cloud_user), or Ankra.
type WAFHistoryActor struct {
	Kind  string  `json:"kind"`
	Name  *string `json:"name"`
	Email *string `json:"email"`
}

// WAFHistoryEntry is one change to a zone's edge WAF: its policy, a hostname's own policy, or a rule.
type WAFHistoryEntry struct {
	ID         string           `json:"id"`
	OccurredAt time.Time        `json:"occurred_at"`
	Action     string           `json:"action"`
	Hostname   *string          `json:"hostname"`
	Rule       *WAFHistoryRule  `json:"rule"`
	Before     *WAFHistoryState `json:"before"`
	After      *WAFHistoryState `json:"after"`
	Actor      WAFHistoryActor  `json:"actor"`
	Detail     string           `json:"detail"`
}

// WAFHistoryPage is a page of changes, newest first, and the cursor of the next, nil after the last.
type WAFHistoryPage struct {
	Entries    []WAFHistoryEntry `json:"entries"`
	NextCursor *string           `json:"next_cursor"`
}

// WAFHistoryQuery pages the change history.
type WAFHistoryQuery struct {
	Cursor string
	Limit  int
}

// ErrWAFNotFound reports a zone the organisation does not host, or a hostname policy or rule the zone does not hold.
var ErrWAFNotFound = errors.New("not found")

// WAFRefusalError is a request the server refused as invalid or conflicting; Reason is the stable code.
type WAFRefusalError struct {
	Detail string
	Reason string
}

func (refusal *WAFRefusalError) Error() string {
	if refusal.Reason != "" && refusal.Reason != refusal.Detail {
		return refusal.Detail + " (" + refusal.Reason + ")"
	}
	return refusal.Detail
}

// errMissingWAFDocument is a success answer without the member the call reads: never shown as an empty result, which
// would read as "no rules" or "no events" when the platform said nothing at all.
func errMissingWAFDocument(member string) error {
	return newUnexpectedResponseErrorWithMessage(http.StatusOK, "WAF response carried no "+member)
}

func (c *Client) wafPath(zone string, suffix string) string {
	return c.BaseURL + fmt.Sprintf("/api/v1/org/dns/zones/%s/waf", url.PathEscape(zone)) + suffix
}

func (c *Client) wafRequest(ctx context.Context, method string, path string, payload any, into any) error {
	var bodyReader *bytes.Reader
	if payload != nil {
		encoded, encodeError := json.Marshal(payload)
		if encodeError != nil {
			return fmt.Errorf("encode WAF request: %w", encodeError)
		}
		bodyReader = bytes.NewReader(encoded)
	} else {
		bodyReader = bytes.NewReader(nil)
	}
	request, buildError := http.NewRequestWithContext(ctx, method, path, bodyReader)
	if buildError != nil {
		return fmt.Errorf("create WAF request: %w", buildError)
	}
	request.Header.Set("Authorization", "Bearer "+c.Token)
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, sendError := c.HTTP.Do(request)
	if sendError != nil {
		return fmt.Errorf("WAF request failed: %w", sendError)
	}
	defer closeBody(response)
	body, readError := readResponseBody(response)
	if readError != nil {
		return fmt.Errorf("read WAF response: %w", readError)
	}
	var refusal struct {
		Detail     string `json:"detail"`
		Reason     string `json:"reason"`
		Permission string `json:"permission"`
	}
	switch response.StatusCode {
	case http.StatusOK, http.StatusCreated:
		if into == nil {
			return nil
		}
		if decodeError := json.Unmarshal(body, into); decodeError != nil {
			return fmt.Errorf("parse WAF response: %w", decodeError)
		}
		return nil
	case http.StatusNoContent:
		if into != nil {
			return newUnexpectedResponseError("WAF request failed", response.StatusCode, "no document where one was expected")
		}
		return nil
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusForbidden:
		_ = json.Unmarshal(body, &refusal)
		return &PermissionDeniedError{Detail: refusal.Detail, Permission: refusal.Permission}
	case http.StatusNotFound:
		return ErrWAFNotFound
	case http.StatusBadRequest, http.StatusConflict:
		if json.Unmarshal(body, &refusal) == nil && refusal.Detail != "" {
			return &WAFRefusalError{Detail: refusal.Detail, Reason: refusal.Reason}
		}
		return newUnexpectedResponseError("WAF request failed", response.StatusCode, truncateForError(body, 500))
	default:
		return newUnexpectedResponseError("WAF request failed", response.StatusCode, truncateForError(body, 500))
	}
}

func (c *Client) wafSettings(ctx context.Context, method string, path string, payload any) (*WAFSettings, error) {
	var envelope struct {
		WAFSettings *WAFSettings `json:"waf_settings"`
	}
	if requestError := c.wafRequest(ctx, method, path, payload, &envelope); requestError != nil {
		return nil, requestError
	}
	if envelope.WAFSettings == nil {
		return nil, errMissingWAFDocument("waf_settings")
	}
	return envelope.WAFSettings, nil
}

// GetZoneWAF reads a hosted zone's WAF settings by its DNS name.
func (c *Client) GetZoneWAF(ctx context.Context, zone string) (*WAFSettings, error) {
	return c.wafSettings(ctx, http.MethodGet, c.wafPath(zone, ""), nil)
}

// UpdateZoneWAF gives a zone a policy of its own, ending any inheritance.
func (c *Client) UpdateZoneWAF(ctx context.Context, zone string, policy WAFPolicy) (*WAFSettings, error) {
	return c.wafSettings(ctx, http.MethodPut, c.wafPath(zone, ""), policy)
}

// InheritZoneWAF makes a zone follow the nearest zone above it.
func (c *Client) InheritZoneWAF(ctx context.Context, zone string) (*WAFSettings, error) {
	return c.wafSettings(ctx, http.MethodDelete, c.wafPath(zone, ""), nil)
}

// SetHostnameWAF gives one hostname at or below the zone its own policy.
func (c *Client) SetHostnameWAF(ctx context.Context, zone string, hostname string, policy WAFPolicy) (*WAFSettings, error) {
	return c.wafSettings(ctx, http.MethodPut, c.wafPath(zone, "/hostnames/"+url.PathEscape(hostname)), policy)
}

// RemoveHostnameWAF drops a hostname policy set at the zone.
func (c *Client) RemoveHostnameWAF(ctx context.Context, zone string, hostname string) (*WAFSettings, error) {
	return c.wafSettings(ctx, http.MethodDelete, c.wafPath(zone, "/hostnames/"+url.PathEscape(hostname)), nil)
}

// ListZoneWAFRules lists the rules that apply at or below a zone.
func (c *Client) ListZoneWAFRules(ctx context.Context, zone string) (*WAFRules, error) {
	var envelope struct {
		Rules *[]WAFRule `json:"rules"`
	}
	if requestError := c.wafRequest(ctx, http.MethodGet, c.wafPath(zone, "/rules"), nil, &envelope); requestError != nil {
		return nil, requestError
	}
	if envelope.Rules == nil {
		return nil, errMissingWAFDocument("rules")
	}
	return &WAFRules{Rules: *envelope.Rules}, nil
}

// CreateZoneWAFRule adds a rule at a zone.
func (c *Client) CreateZoneWAFRule(ctx context.Context, zone string, input WAFRuleInput) (*WAFRule, error) {
	var envelope struct {
		Rule *WAFRule `json:"rule"`
	}
	if requestError := c.wafRequest(ctx, http.MethodPost, c.wafPath(zone, "/rules"), input, &envelope); requestError != nil {
		return nil, requestError
	}
	if envelope.Rule == nil {
		return nil, errMissingWAFDocument("rule")
	}
	return envelope.Rule, nil
}

// UpdateZoneWAFRule replaces a rule set at a zone.
func (c *Client) UpdateZoneWAFRule(ctx context.Context, zone string, ruleID string, input WAFRuleInput) (*WAFRule, error) {
	var envelope struct {
		Rule *WAFRule `json:"rule"`
	}
	if requestError := c.wafRequest(ctx, http.MethodPut, c.wafPath(zone, "/rules/"+url.PathEscape(ruleID)), input, &envelope); requestError != nil {
		return nil, requestError
	}
	if envelope.Rule == nil {
		return nil, errMissingWAFDocument("rule")
	}
	return envelope.Rule, nil
}

// DeleteZoneWAFRule removes a rule set at a zone.
func (c *Client) DeleteZoneWAFRule(ctx context.Context, zone string, ruleID string) error {
	return c.wafRequest(ctx, http.MethodDelete, c.wafPath(zone, "/rules/"+url.PathEscape(ruleID)), nil, nil)
}

// ListZoneWAFEvents reads the review log of what the edge WAF blocked and detected at or below a zone.
func (c *Client) ListZoneWAFEvents(ctx context.Context, zone string, query WAFEventQuery) (*WAFEventPage, error) {
	values := url.Values{}
	if query.Hostname != "" {
		values.Set("hostname", query.Hostname)
	}
	if query.Cursor != "" {
		values.Set("cursor", query.Cursor)
	}
	if query.Limit > 0 {
		values.Set("limit", strconv.Itoa(query.Limit))
	}
	path := c.wafPath(zone, "/events")
	if encoded := values.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var envelope struct {
		Events     *[]WAFEvent `json:"events"`
		NextCursor *string     `json:"next_cursor"`
	}
	if requestError := c.wafRequest(ctx, http.MethodGet, path, nil, &envelope); requestError != nil {
		return nil, requestError
	}
	if envelope.Events == nil {
		return nil, errMissingWAFDocument("events")
	}
	return &WAFEventPage{Events: *envelope.Events, NextCursor: envelope.NextCursor}, nil
}

// ListZoneWAFHistory reads who changed the edge WAF of a zone and when, newest first.
func (c *Client) ListZoneWAFHistory(ctx context.Context, zone string, query WAFHistoryQuery) (*WAFHistoryPage, error) {
	values := url.Values{}
	if query.Cursor != "" {
		values.Set("cursor", query.Cursor)
	}
	if query.Limit > 0 {
		values.Set("limit", strconv.Itoa(query.Limit))
	}
	path := c.wafPath(zone, "/history")
	if encoded := values.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var envelope struct {
		Entries    *[]WAFHistoryEntry `json:"entries"`
		NextCursor *string            `json:"next_cursor"`
	}
	if requestError := c.wafRequest(ctx, http.MethodGet, path, nil, &envelope); requestError != nil {
		return nil, requestError
	}
	if envelope.Entries == nil {
		return nil, errMissingWAFDocument("entries")
	}
	return &WAFHistoryPage{Entries: *envelope.Entries, NextCursor: envelope.NextCursor}, nil
}

func (c *Client) projectWAFPath(project string, suffix string) string {
	return c.BaseURL + fmt.Sprintf("/api/v1/org/projects/%s/waf", url.PathEscape(project)) + suffix
}

func (c *Client) projectWAFSettings(ctx context.Context, method string, path string, payload any) (*ProjectWAFSettings, error) {
	var envelope struct {
		WAFSettings *ProjectWAFSettings `json:"waf_settings"`
	}
	if requestError := c.wafRequest(ctx, method, path, payload, &envelope); requestError != nil {
		return nil, requestError
	}
	if envelope.WAFSettings == nil {
		return nil, errMissingWAFDocument("waf_settings")
	}
	return envelope.WAFSettings, nil
}

// GetProjectWAF reads a project's edge WAF policy; the project is named by id or slug.
func (c *Client) GetProjectWAF(ctx context.Context, project string) (*ProjectWAFSettings, error) {
	return c.projectWAFSettings(ctx, http.MethodGet, c.projectWAFPath(project, ""), nil)
}

// SetProjectWAF gives a project a policy, which every zone of the project without one of its own follows.
func (c *Client) SetProjectWAF(ctx context.Context, project string, policy WAFPolicy) (*ProjectWAFSettings, error) {
	return c.projectWAFSettings(ctx, http.MethodPut, c.projectWAFPath(project, ""), policy)
}

// InheritProjectWAF drops a project's policy, so its zones follow the zones above them again.
func (c *Client) InheritProjectWAF(ctx context.Context, project string) (*ProjectWAFSettings, error) {
	return c.projectWAFSettings(ctx, http.MethodDelete, c.projectWAFPath(project, ""), nil)
}

// ListProjectWAFRules lists the rules set at a project, oldest first.
func (c *Client) ListProjectWAFRules(ctx context.Context, project string) (*WAFRules, error) {
	var envelope struct {
		Rules *[]WAFRule `json:"rules"`
	}
	if requestError := c.wafRequest(ctx, http.MethodGet, c.projectWAFPath(project, "/rules"), nil, &envelope); requestError != nil {
		return nil, requestError
	}
	if envelope.Rules == nil {
		return nil, errMissingWAFDocument("rules")
	}
	return &WAFRules{Rules: *envelope.Rules}, nil
}

func (c *Client) writeProjectWAFRule(ctx context.Context, method string, path string, input WAFRuleInput) (*WAFRule, error) {
	var envelope struct {
		Rule *WAFRule `json:"rule"`
	}
	if requestError := c.wafRequest(ctx, method, path, input, &envelope); requestError != nil {
		return nil, requestError
	}
	if envelope.Rule == nil {
		return nil, errMissingWAFDocument("rule")
	}
	return envelope.Rule, nil
}

// CreateProjectWAFRule adds a rule at a project, for every hostname of its zones or one.
func (c *Client) CreateProjectWAFRule(ctx context.Context, project string, input WAFRuleInput) (*WAFRule, error) {
	return c.writeProjectWAFRule(ctx, http.MethodPost, c.projectWAFPath(project, "/rules"), input)
}

// UpdateProjectWAFRule replaces a rule set at a project.
func (c *Client) UpdateProjectWAFRule(ctx context.Context, project string, ruleID string, input WAFRuleInput) (*WAFRule, error) {
	return c.writeProjectWAFRule(ctx, http.MethodPut, c.projectWAFPath(project, "/rules/"+url.PathEscape(ruleID)), input)
}

// DeleteProjectWAFRule removes a rule set at a project.
func (c *Client) DeleteProjectWAFRule(ctx context.Context, project string, ruleID string) error {
	return c.wafRequest(ctx, http.MethodDelete, c.projectWAFPath(project, "/rules/"+url.PathEscape(ruleID)), nil, nil)
}
