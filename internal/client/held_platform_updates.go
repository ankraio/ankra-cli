package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// HeldPlatformUpdateNotice is one notification about platform add-on updates
// Ankra has not applied. ID and Data.Fingerprint are what a take asks for.
type HeldPlatformUpdateNotice struct {
	ID    string                 `json:"id" yaml:"id"`
	Title string                 `json:"title" yaml:"title"`
	Body  string                 `json:"body" yaml:"body"`
	State string                 `json:"state" yaml:"state"`
	Data  HeldPlatformUpdateData `json:"data" yaml:"data"`
}

// HeldPlatformUpdateData is the notification's own list of updates.
type HeldPlatformUpdateData struct {
	Fingerprint string               `json:"fingerprint" yaml:"fingerprint"`
	Updates     []HeldPlatformUpdate `json:"pin_moves_held" yaml:"pin_moves_held"`
	TakenBy     string               `json:"taken_by,omitempty" yaml:"taken_by,omitempty"`
	TakenAt     string               `json:"taken_at,omitempty" yaml:"taken_at,omitempty"`
}

// HeldPlatformUpdateList is one page of a cluster's held updates.
type HeldPlatformUpdateList struct {
	RawDocument `json:"-" yaml:"-"`

	Items      []HeldPlatformUpdateNotice `json:"items" yaml:"items"`
	Total      int                        `json:"total" yaml:"total"`
	Page       int                        `json:"page" yaml:"page"`
	PageSize   int                        `json:"page_size" yaml:"page_size"`
	TotalPages int                        `json:"total_pages" yaml:"total_pages"`
}

// ListHeldPlatformUpdates reads the updates waiting on a cluster
// (GET /api/v1/org/clusters/{cluster_id}/held-platform-updates).
func (c *Client) ListHeldPlatformUpdates(ctx context.Context, clusterID string, page int, pageSize int) (*HeldPlatformUpdateList, error) {
	query := url.Values{"page": {strconv.Itoa(page)}, "page_size": {strconv.Itoa(pageSize)}}
	requestURL := fmt.Sprintf("%s/api/v1/org/clusters/%s/held-platform-updates?%s", c.BaseURL, url.PathEscape(clusterID), query.Encode())
	var updates HeldPlatformUpdateList
	if getError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &updates); getError != nil {
		return nil, getError
	}
	return &updates, nil
}
