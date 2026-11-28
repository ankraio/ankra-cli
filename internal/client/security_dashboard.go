package client

import (
	"fmt"
	neturl "net/url"
	"strconv"
	"strings"
)

// The Security Dashboard reads: the organisation's daily posture history, its
// fix performance, and the fix deadlines that performance is measured
// against. History and fix performance answer for the clusters in the
// Security Center's project scope (SetSecurityProjectScope) and can be
// narrowed to one cluster; the deadlines are the organisation's whatever the
// project.

// SecurityDashboardOptions selects the window and the clusters of a dashboard
// read: Days counts UTC days ending today (the platform answers 1 to 365 and
// refuses anything else), ClusterID narrows the read to one cluster.
type SecurityDashboardOptions struct {
	Days      int
	ClusterID string
}

// OrganisationSecurityHistoryDay is the organisation's posture on one UTC
// day: the sums over the clusters that reported that day. The severity
// counts are actionable occurrences, the unit of the overview's actionable
// total. KnownExploited counts the distinct CVEs on CISA's KEV list among
// them and is nil on a day no reporting cluster recorded them: not recorded,
// never none.
type OrganisationSecurityHistoryDay struct {
	Date              string `json:"date" yaml:"date"`
	ClustersReporting int    `json:"clusters_reporting" yaml:"clusters_reporting"`
	Critical          int    `json:"critical" yaml:"critical"`
	High              int    `json:"high" yaml:"high"`
	Medium            int    `json:"medium" yaml:"medium"`
	Low               int    `json:"low" yaml:"low"`
	Unknown           int    `json:"unknown" yaml:"unknown"`
	FixableCritical   int    `json:"fixable_critical" yaml:"fixable_critical"`
	FixableHigh       int    `json:"fixable_high" yaml:"fixable_high"`
	KnownExploited    *int   `json:"known_exploited" yaml:"known_exploited"`
	AcceptedRisk      int    `json:"accepted_risk" yaml:"accepted_risk"`
}

// Actionable is the day's actionable occurrences over every severity.
func (day OrganisationSecurityHistoryDay) Actionable() int {
	return day.Critical + day.High + day.Medium + day.Low + day.Unknown
}

// OrganisationSecurityHistory is GET /api/v1/org/security/history. A day no
// cluster reported on is absent from Items, never a row of zeros: it was not
// measured.
type OrganisationSecurityHistory struct {
	Days            int                              `json:"days" yaml:"days"`
	ClustersInScope int                              `json:"clusters_in_scope" yaml:"clusters_in_scope"`
	Items           []OrganisationSecurityHistoryDay `json:"items" yaml:"items"`
}

// SecurityFixDeadlines are the days a critical and a high issue may stay
// open, as the fix performance read measured them.
type SecurityFixDeadlines struct {
	CriticalDays int `json:"critical_days" yaml:"critical_days"`
	HighDays     int `json:"high_days" yaml:"high_days"`
}

// SecurityFixPerformanceDay counts the critical and high issues found and
// fixed on one UTC day.
type SecurityFixPerformanceDay struct {
	Date          string `json:"date" yaml:"date"`
	FoundCritical int    `json:"found_critical" yaml:"found_critical"`
	FoundHigh     int    `json:"found_high" yaml:"found_high"`
	FixedCritical int    `json:"fixed_critical" yaml:"fixed_critical"`
	FixedHigh     int    `json:"fixed_high" yaml:"fixed_high"`
}

// SecurityFixedIssues summarises the issues of one severity fixed in the
// window. MedianDays is nil when none were.
type SecurityFixedIssues struct {
	Count          int      `json:"count" yaml:"count"`
	MedianDays     *float64 `json:"median_days" yaml:"median_days"`
	WithinDeadline int      `json:"within_deadline" yaml:"within_deadline"`
}

// SecurityOpenIssues summarises the issues of one severity open now.
// OldestDays is nil when none are.
type SecurityOpenIssues struct {
	Count        int  `json:"count" yaml:"count"`
	PastDeadline int  `json:"past_deadline" yaml:"past_deadline"`
	OldestDays   *int `json:"oldest_days" yaml:"oldest_days"`
}

// SecurityFixedIssuesBySeverity splits the fixed issues by severity.
type SecurityFixedIssuesBySeverity struct {
	Critical SecurityFixedIssues `json:"critical" yaml:"critical"`
	High     SecurityFixedIssues `json:"high" yaml:"high"`
}

// SecurityOpenIssuesBySeverity splits the open issues by severity.
type SecurityOpenIssuesBySeverity struct {
	Critical SecurityOpenIssues `json:"critical" yaml:"critical"`
	High     SecurityOpenIssues `json:"high" yaml:"high"`
}

// SecurityFixPerformance is GET /api/v1/org/security/fix-performance. An
// issue is one critical or high CVE on one cluster, from the first scan that
// listed it to the first scan without it. HistorySince is the first day the
// platform holds issue history for, nil when it holds none: no history yet,
// never nothing found. ClustersPendingHistory counts the clusters whose issue
// history is still being built; the counts leave them out until it is.
type SecurityFixPerformance struct {
	Days                   int                           `json:"days" yaml:"days"`
	HistorySince           *string                       `json:"history_since" yaml:"history_since"`
	ClustersPendingHistory int                           `json:"clusters_pending_history" yaml:"clusters_pending_history"`
	Deadlines              SecurityFixDeadlines          `json:"deadlines" yaml:"deadlines"`
	Items                  []SecurityFixPerformanceDay   `json:"items" yaml:"items"`
	Fixed                  SecurityFixedIssuesBySeverity `json:"fixed" yaml:"fixed"`
	Open                   SecurityOpenIssuesBySeverity  `json:"open" yaml:"open"`
}

// SecuritySettings is GET and PUT /api/v1/org/security/settings: the fix
// deadlines in force. IsDefault is true while the organisation has set
// neither (both are the platform's); UpdatedAt is nil until it changes one.
type SecuritySettings struct {
	CriticalFixDays int     `json:"critical_fix_days" yaml:"critical_fix_days"`
	HighFixDays     int     `json:"high_fix_days" yaml:"high_fix_days"`
	IsDefault       bool    `json:"is_default" yaml:"is_default"`
	UpdatedAt       *string `json:"updated_at" yaml:"updated_at"`
}

// SecuritySettingsUpdate is the PUT body: both deadlines, in days, each 1 to
// 365. The route requires both.
type SecuritySettingsUpdate struct {
	CriticalFixDays int `json:"critical_fix_days"`
	HighFixDays     int `json:"high_fix_days"`
}

func securityDashboardQuery(options SecurityDashboardOptions) neturl.Values {
	query := neturl.Values{}
	if options.Days > 0 {
		query.Set("days", strconv.Itoa(options.Days))
	}
	if clusterID := strings.TrimSpace(options.ClusterID); clusterID != "" {
		query.Set("cluster_id", clusterID)
	}
	return query
}

// GetOrganisationSecurityHistory reads the organisation's daily posture over
// the window, under the Security Center's project scope.
func (c *Client) GetOrganisationSecurityHistory(options SecurityDashboardOptions) (*OrganisationSecurityHistory, error) {
	var history OrganisationSecurityHistory
	requestURL := c.securityScopedURL(securityURL(c.BaseURL, "/history", securityDashboardQuery(options)))
	if err := c.getJSON(requestURL, &history); err != nil {
		return nil, fmt.Errorf("organisation security history request failed: %w", err)
	}
	if history.Items == nil {
		history.Items = []OrganisationSecurityHistoryDay{}
	}
	return &history, nil
}

// GetSecurityFixPerformance reads how fast critical and high issues were
// fixed over the window, against the organisation's deadlines, under the
// Security Center's project scope.
func (c *Client) GetSecurityFixPerformance(options SecurityDashboardOptions) (*SecurityFixPerformance, error) {
	var performance SecurityFixPerformance
	requestURL := c.securityScopedURL(securityURL(c.BaseURL, "/fix-performance", securityDashboardQuery(options)))
	if err := c.getJSON(requestURL, &performance); err != nil {
		return nil, fmt.Errorf("security fix performance request failed: %w", err)
	}
	if performance.Items == nil {
		performance.Items = []SecurityFixPerformanceDay{}
	}
	return &performance, nil
}

// GetSecuritySettings reads the organisation's fix deadlines. They are the
// organisation's, so the read sends no project scope.
func (c *Client) GetSecuritySettings() (*SecuritySettings, error) {
	var settings SecuritySettings
	if err := c.getJSON(securityURL(c.BaseURL, "/settings", neturl.Values{}), &settings); err != nil {
		return nil, fmt.Errorf("security settings request failed: %w", err)
	}
	return &settings, nil
}

// UpdateSecuritySettings stores both fix deadlines (security.manage).
func (c *Client) UpdateSecuritySettings(update SecuritySettingsUpdate) (*SecuritySettings, error) {
	var settings SecuritySettings
	if err := c.putCSRFJSON(securityURL(c.BaseURL, "/settings", neturl.Values{}), update, &settings, "update security settings"); err != nil {
		return nil, err
	}
	return &settings, nil
}
