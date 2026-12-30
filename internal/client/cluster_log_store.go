package client

// Reads of the log store behind a cluster: the cluster's own connected log
// source, or Ankra's hosted logs. They answer what the store kept, unlike the
// pod log read, which asks the running pod.

import (
	"context"
	"encoding/json"
	"net/http"
	neturl "net/url"
)

const logStoreClusterPrefix = "/api/v1/org/clusters/imported/"

// LogStoreExclusions leaves lines out of a read.
type LogStoreExclusions struct {
	Pods     []string `json:"pods,omitempty"`
	Levels   []string `json:"levels,omitempty"`
	Words    []string `json:"words,omitempty"`
	Routes   []string `json:"routes,omitempty"`
	Statuses []string `json:"statuses,omitempty"`
}

// LogStoreRequest is the body the four reads share. The platform refuses a
// member the read does not apply by name instead of reading without it, so
// each command sends only what its read takes.
type LogStoreRequest struct {
	Source        string              `json:"source,omitempty"`
	Start         string              `json:"start,omitempty"`
	End           string              `json:"end,omitempty"`
	Since         string              `json:"since,omitempty"`
	Namespaces    []string            `json:"namespaces,omitempty"`
	Pods          []string            `json:"pods,omitempty"`
	Containers    []string            `json:"containers,omitempty"`
	Search        string              `json:"search,omitempty"`
	RawQuery      string              `json:"raw_query,omitempty"`
	Levels        []string            `json:"levels,omitempty"`
	Routes        []string            `json:"routes,omitempty"`
	Statuses      []string            `json:"statuses,omitempty"`
	Exclude       *LogStoreExclusions `json:"exclude,omitempty"`
	Limit         int                 `json:"limit,omitempty"`
	Direction     string              `json:"direction,omitempty"`
	Cursor        string              `json:"cursor,omitempty"`
	IncludeRecord bool                `json:"include_record,omitempty"`
	Fields        []string            `json:"fields,omitempty"`
	StepSeconds   int                 `json:"step_seconds,omitempty"`
}

func (c *Client) readClusterLogStore(ctx context.Context, clusterID string, read string, request LogStoreRequest) (json.RawMessage, error) {
	var document json.RawMessage
	target := c.BaseURL + logStoreClusterPrefix + neturl.PathEscape(clusterID) + "/logs/" + read
	if requestError := c.sendJSONSlow(ctx, http.MethodPost, target, request, &document); requestError != nil {
		return nil, requestError
	}
	return document, nil
}

// QueryClusterLogStore reads the matching lines, one page of them.
// POST /api/v1/org/clusters/imported/{cluster_id}/logs/query
func (c *Client) QueryClusterLogStore(ctx context.Context, clusterID string, request LogStoreRequest) (json.RawMessage, error) {
	return c.readClusterLogStore(ctx, clusterID, "query", request)
}

// CountClusterLogStoreFields counts the matching lines by each field asked for.
// POST /api/v1/org/clusters/imported/{cluster_id}/logs/fields
func (c *Client) CountClusterLogStoreFields(ctx context.Context, clusterID string, request LogStoreRequest) (json.RawMessage, error) {
	return c.readClusterLogStore(ctx, clusterID, "fields", request)
}

// ReadClusterLogStorePatterns groups the newest matching lines into patterns.
// POST /api/v1/org/clusters/imported/{cluster_id}/logs/patterns
func (c *Client) ReadClusterLogStorePatterns(ctx context.Context, clusterID string, request LogStoreRequest) (json.RawMessage, error) {
	return c.readClusterLogStore(ctx, clusterID, "patterns", request)
}

// CountClusterLogStoreVolume counts the matching lines per step and level.
// POST /api/v1/org/clusters/imported/{cluster_id}/logs/volume
func (c *Client) CountClusterLogStoreVolume(ctx context.Context, clusterID string, request LogStoreRequest) (json.RawMessage, error) {
	return c.readClusterLogStore(ctx, clusterID, "volume", request)
}
