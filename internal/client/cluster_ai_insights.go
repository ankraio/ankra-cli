package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// ClusterAIInsightsSettings is the cluster's Ankra AI insights switch as the
// write stored it, and how many open insights the write dismissed.
type ClusterAIInsightsSettings struct {
	Enabled         bool    `json:"ai_insights_enabled" yaml:"ai_insights_enabled"`
	PausedUntil     *string `json:"ai_insights_paused_until" yaml:"ai_insights_paused_until"`
	SettledInsights int     `json:"settled_insights" yaml:"settled_insights"`
}

// ClusterAIInsightsUpdate is a write to the switch. Every write sets the
// pause: leaving PausedUntil nil ends one that is in place.
type ClusterAIInsightsUpdate struct {
	Enabled            *bool   `json:"ai_insights_enabled,omitempty"`
	PausedUntil        *string `json:"ai_insights_paused_until"`
	SettleOpenInsights bool    `json:"settle_open_insights,omitempty"`
}

// ClusterAIInsight is one insight of a cluster's listing.
type ClusterAIInsight struct {
	ID                string   `json:"id" yaml:"id"`
	Title             string   `json:"title" yaml:"title"`
	Severity          string   `json:"severity" yaml:"severity"`
	Status            string   `json:"status" yaml:"status"`
	RecurrenceCount   int      `json:"recurrence_count" yaml:"recurrence_count"`
	LastSeenAt        string   `json:"last_seen_at" yaml:"last_seen_at"`
	AffectedResources []string `json:"affected_resources" yaml:"affected_resources"`
	Namespace         *string  `json:"namespace" yaml:"namespace"`
	RootCauseSummary  *string  `json:"root_cause_summary" yaml:"root_cause_summary"`
}

// ClusterAIInsightList is one page of a cluster's insights.
type ClusterAIInsightList struct {
	RawDocument `json:"-" yaml:"-"`

	Items      []ClusterAIInsight `json:"items" yaml:"items"`
	Total      int                `json:"total" yaml:"total"`
	Page       int                `json:"page" yaml:"page"`
	PageSize   int                `json:"page_size" yaml:"page_size"`
	TotalPages int                `json:"total_pages" yaml:"total_pages"`
}

// UpdateClusterAIInsights changes the cluster's Ankra AI insights switch
// (PATCH /api/v1/org/clusters/imported/{cluster_id}/ai-insights/settings).
func (c *Client) UpdateClusterAIInsights(ctx context.Context, clusterID string, update ClusterAIInsightsUpdate) (*ClusterAIInsightsSettings, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/ai-insights/settings", c.BaseURL, url.PathEscape(clusterID))
	var settings ClusterAIInsightsSettings
	if patchError := c.sendJSONContext(ctx, http.MethodPatch, requestURL, update, &settings); patchError != nil {
		return nil, patchError
	}
	return &settings, nil
}

// ListClusterAIInsights reads one page of the cluster's insights
// (GET /api/v1/clusters/{cluster_id}/ai-insights).
func (c *Client) ListClusterAIInsights(ctx context.Context, clusterID string, query url.Values) (*ClusterAIInsightList, error) {
	requestURL := fmt.Sprintf("%s/api/v1/clusters/%s/ai-insights?%s", c.BaseURL, url.PathEscape(clusterID), query.Encode())
	var insights ClusterAIInsightList
	if getError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &insights); getError != nil {
		return nil, getError
	}
	return &insights, nil
}
