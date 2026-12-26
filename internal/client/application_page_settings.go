package client

// What an application's own pages keep beside the application (its plain
// environment values, the tabs of its Metrics page, the log patterns marked
// resolved or ignored, the decisions its setup waits for, its alerts firing
// now) and the applications of one cluster. Every answer is returned as the
// platform sent it.

import (
	"context"
	"encoding/json"
	"net/http"
	neturl "net/url"
	"strconv"
)

const organisationClusterAPIPrefix = "/api/v1/org/clusters/"

func applicationPagePath(applicationID string, suffix string) string {
	return applicationPath(neturl.PathEscape(applicationID), suffix)
}

func environmentQuery(environmentID string) neturl.Values {
	query := neturl.Values{}
	if environmentID != "" {
		query.Set("environment_id", environmentID)
	}
	return query
}

// requestDocumentSlow is requestDocument for a read the platform may take
// longer than the shared client's response-header timeout to answer. ctx
// bounds it.
func (c *Client) requestDocumentSlow(ctx context.Context, method string, path string, payload any) (json.RawMessage, error) {
	var document json.RawMessage
	if requestError := c.sendJSONSlow(ctx, method, c.BaseURL+path, payload, &document); requestError != nil {
		return nil, requestError
	}
	return document, nil
}

// ListApplicationEnvValues reads an application's plain environment values:
// the shared ones, or with an environmentID what that environment runs with.
// GET /api/v1/org/applications/{application_id}/env-values
func (c *Client) ListApplicationEnvValues(ctx context.Context, applicationID string, environmentID string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet,
		pathWithQuery(applicationPagePath(applicationID, "/env-values"), environmentQuery(environmentID)), nil)
}

// SetApplicationEnvValue stores one plain value, shared by every environment
// or for one environment. confirmPlain stores a value the platform reads as
// a secret as plain text all the same.
// PUT /api/v1/org/applications/{application_id}/env-values/{key}
func (c *Client) SetApplicationEnvValue(ctx context.Context, applicationID string, environmentID string, key string, value string, confirmPlain bool) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPut,
		pathWithQuery(applicationPagePath(applicationID, "/env-values/"+neturl.PathEscape(key)), environmentQuery(environmentID)),
		struct {
			Value        string `json:"value"`
			ConfirmPlain bool   `json:"confirm_plain"`
		}{Value: value, ConfirmPlain: confirmPlain})
}

// DeleteApplicationEnvValue removes the shared value, or with an
// environmentID turns the key off in that environment.
// DELETE /api/v1/org/applications/{application_id}/env-values/{key}
func (c *Client) DeleteApplicationEnvValue(ctx context.Context, applicationID string, environmentID string, key string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodDelete,
		pathWithQuery(applicationPagePath(applicationID, "/env-values/"+neturl.PathEscape(key)), environmentQuery(environmentID)), nil)
}

// InheritApplicationEnvValue drops an environment's own value, so it uses the
// shared one again.
// POST /api/v1/org/applications/{application_id}/env-values/{key}/inherit
func (c *Client) InheritApplicationEnvValue(ctx context.Context, applicationID string, environmentID string, key string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPost,
		pathWithQuery(applicationPagePath(applicationID, "/env-values/"+neturl.PathEscape(key)+"/inherit"), environmentQuery(environmentID)), nil)
}

// MetricsTabsOwner is what a Metrics page belongs to.
type MetricsTabsOwner string

const (
	MetricsTabsOwnerApplication MetricsTabsOwner = "application"
	MetricsTabsOwnerCluster     MetricsTabsOwner = "cluster"
)

func metricsTabsPath(owner MetricsTabsOwner, ownerID string) string {
	if owner == MetricsTabsOwnerCluster {
		return organisationClusterAPIPrefix + neturl.PathEscape(ownerID) + "/metrics-tabs"
	}
	return applicationPagePath(ownerID, "/metrics-tabs")
}

// GetMetricsTabs reads the tabs of a Metrics page: the shared order, the
// caller's own tabs and the tab the caller last had open.
// GET /api/v1/org/{applications|clusters}/{id}/metrics-tabs
func (c *Client) GetMetricsTabs(ctx context.Context, owner MetricsTabsOwner, ownerID string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet, metricsTabsPath(owner, ownerID), nil)
}

// SetMetricsTabs replaces the shared order for everyone. baseVersion is the
// version the change was made from, nil while Ankra's own order is in use.
// PUT /api/v1/org/{applications|clusters}/{id}/metrics-tabs
func (c *Client) SetMetricsTabs(ctx context.Context, owner MetricsTabsOwner, ownerID string, tabs []string, baseVersion *int64) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPut, metricsTabsPath(owner, ownerID), struct {
		Tabs        []string `json:"tabs"`
		BaseVersion *int64   `json:"base_version"`
	}{Tabs: tabs, BaseVersion: baseVersion})
}

// ResetMetricsTabs goes back to Ankra's own order for everyone.
// DELETE /api/v1/org/{applications|clusters}/{id}/metrics-tabs
func (c *Client) ResetMetricsTabs(ctx context.Context, owner MetricsTabsOwner, ownerID string, baseVersion int64) (json.RawMessage, error) {
	query := neturl.Values{"base_version": []string{strconv.FormatInt(baseVersion, 10)}}
	return c.requestDocument(ctx, http.MethodDelete, pathWithQuery(metricsTabsPath(owner, ownerID), query), nil)
}

// SetOwnMetricsTabs replaces the dashboards only the caller sees as tabs.
// PUT /api/v1/org/{applications|clusters}/{id}/metrics-tabs/own
func (c *Client) SetOwnMetricsTabs(ctx context.Context, owner MetricsTabsOwner, ownerID string, tabs []string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPut, metricsTabsPath(owner, ownerID)+"/own", struct {
		Tabs []string `json:"tabs"`
	}{Tabs: tabs})
}

// SetLastMetricsTab keeps the tab the caller's Metrics page opens on. The
// platform answers 204.
// PUT /api/v1/org/{applications|clusters}/{id}/metrics-tabs/last
func (c *Client) SetLastMetricsTab(ctx context.Context, owner MetricsTabsOwner, ownerID string, tab string, dashboardID *string) error {
	return c.sendJSONContext(ctx, http.MethodPut, c.BaseURL+metricsTabsPath(owner, ownerID)+"/last", struct {
		Tab         string  `json:"tab"`
		DashboardID *string `json:"dashboard_id"`
	}{Tab: tab, DashboardID: dashboardID}, nil)
}

func logPatternMarksPath(applicationID string, environmentID string) string {
	return applicationPagePath(applicationID, "/environments/"+neturl.PathEscape(environmentID)+"/log-pattern-marks")
}

// ListLogPatternMarks reads the log patterns of one environment marked
// resolved or ignored.
// GET /api/v1/org/applications/{application_id}/environments/{environment_id}/log-pattern-marks
func (c *Client) ListLogPatternMarks(ctx context.Context, applicationID string, environmentID string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet, logPatternMarksPath(applicationID, environmentID), nil)
}

// SetLogPatternMark marks one pattern resolved or ignored, replacing a mark
// it already has.
// PUT /api/v1/org/applications/{application_id}/environments/{environment_id}/log-pattern-marks
func (c *Client) SetLogPatternMark(ctx context.Context, applicationID string, environmentID string, pattern string, mark string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPut, logPatternMarksPath(applicationID, environmentID), struct {
		Pattern string `json:"pattern"`
		Mark    string `json:"mark"`
	}{Pattern: pattern, Mark: mark})
}

// DeleteLogPatternMark takes the mark off a pattern. The platform answers
// 204.
// DELETE /api/v1/org/applications/{application_id}/environments/{environment_id}/log-pattern-marks/{pattern_hash}
func (c *Client) DeleteLogPatternMark(ctx context.Context, applicationID string, environmentID string, patternHash string) error {
	return c.sendJSONContext(ctx, http.MethodDelete,
		c.BaseURL+logPatternMarksPath(applicationID, environmentID)+"/"+neturl.PathEscape(patternHash), nil, nil)
}

// ListFiringApplicationAlerts reads the alerts firing now that are about the
// application.
// GET /api/v1/org/applications/{application_id}/alerts/firing
func (c *Client) ListFiringApplicationAlerts(ctx context.Context, applicationID string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet, applicationPagePath(applicationID, "/alerts/firing"), nil)
}

// PreviewApplicationAlert counts how often a log alert would have fired in
// the last 7 days, storing nothing. The platform reads the log store for up
// to 30 seconds.
// POST /api/v1/org/applications/{application_id}/alerts/preview
func (c *Client) PreviewApplicationAlert(ctx context.Context, applicationID string, environmentID string, condition ApplicationAlertCondition) (json.RawMessage, error) {
	return c.requestDocumentSlow(ctx, http.MethodPost, applicationPagePath(applicationID, "/alerts/preview"), struct {
		EnvironmentID string                    `json:"environment_id"`
		Condition     ApplicationAlertCondition `json:"condition"`
	}{EnvironmentID: environmentID, Condition: condition})
}

// ListApplicationDecisions reads what the application's setup waits for a
// person to decide, and every answer given.
// GET /api/v1/org/applications/{application_id}/decisions
func (c *Client) ListApplicationDecisions(ctx context.Context, applicationID string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet, applicationPagePath(applicationID, "/decisions"), nil)
}

// ApplicationDecisionAnswer is what an accept carries: the value of a missing
// value decision, or the review date of an accepted risk. Both are left out
// when nil.
type ApplicationDecisionAnswer struct {
	Value     *string `json:"value,omitempty"`
	ExpiresAt *string `json:"expires_at,omitempty"`
}

// AcceptApplicationDecision accepts a decision and answers it as it stands
// after. The answer never carries the value.
// POST /api/v1/org/applications/{application_id}/decisions/{decision_id}/accept
func (c *Client) AcceptApplicationDecision(ctx context.Context, applicationID string, decisionID string, answer ApplicationDecisionAnswer) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPost,
		applicationPagePath(applicationID, "/decisions/"+neturl.PathEscape(decisionID)+"/accept"), answer)
}

// DeclineApplicationDecision declines a decision.
// POST /api/v1/org/applications/{application_id}/decisions/{decision_id}/decline
func (c *Client) DeclineApplicationDecision(ctx context.Context, applicationID string, decisionID string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPost,
		applicationPagePath(applicationID, "/decisions/"+neturl.PathEscape(decisionID)+"/decline"), nil)
}

// ListClusterApplications reads the applications deployed on a cluster.
// GET /api/v1/org/clusters/{cluster_id}/applications
func (c *Client) ListClusterApplications(ctx context.Context, clusterID string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet,
		organisationClusterAPIPrefix+neturl.PathEscape(clusterID)+"/applications", nil)
}
