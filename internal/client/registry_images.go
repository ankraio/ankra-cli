package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// Registry images: one page of a repository's images in one of the
// organisation's registry projects
// (/api/v1/org/registry-projects/{project}/images), newest push first, with
// each image's tags, size, push and pull time and vulnerability scan summary.
// The repositories themselves are listed by ListRegistryStorageRepositories.

// The scan status vocabulary.
const (
	RegistryImageScanNotStarted = "not_started"
	RegistryImageScanRunning    = "running"
	RegistryImageScanSucceeded  = "succeeded"
	RegistryImageScanFailed     = "failed"
)

// RegistryImageScan is the summary of an image's vulnerability scan.
type RegistryImageScan struct {
	Status string `json:"status" yaml:"status"`
	// Severity is the highest severity found, set once the scan succeeded.
	Severity       *string        `json:"severity" yaml:"severity"`
	Total          int            `json:"total" yaml:"total"`
	Fixable        int            `json:"fixable" yaml:"fixable"`
	SeverityCounts map[string]int `json:"severity_counts" yaml:"severity_counts"`
	CompletedAt    *string        `json:"completed_at" yaml:"completed_at"`
}

// RegistryImage is one image of a repository.
type RegistryImage struct {
	Digest string   `json:"digest" yaml:"digest"`
	Tags   []string `json:"tags" yaml:"tags"`
	// SizeBytes is the compressed size the registry reports: what a pull
	// downloads.
	SizeBytes int64  `json:"size_bytes" yaml:"size_bytes"`
	PushedAt  string `json:"pushed_at" yaml:"pushed_at"`
	// PulledAt is nil when nobody has pulled the image.
	PulledAt *string `json:"pulled_at" yaml:"pulled_at"`
	// Scan is nil when the registry holds no scan of the image.
	Scan *RegistryImageScan `json:"scan" yaml:"scan"`
}

// RegistryImagePage is one page of a repository's images.
type RegistryImagePage struct {
	Project    string `json:"project" yaml:"project"`
	Repository string `json:"repository" yaml:"repository"`
	// Path is where the images are pulled from inside the registry.
	Path   string          `json:"path" yaml:"path"`
	Images []RegistryImage `json:"images" yaml:"images"`
	// TotalCount is the repository's image count, nil when the registry did
	// not report it.
	TotalCount *int64 `json:"total_count" yaml:"total_count"`
	// NextCursor fetches the next page; nil on the last one.
	NextCursor *string `json:"next_cursor" yaml:"next_cursor"`
}

// RegistryImagesQuery selects one page.
type RegistryImagesQuery struct {
	// Project is default or an extra project's name; empty means default.
	Project    string
	Repository string
	// Limit is the page size, 1..100; 0 leaves it to the platform.
	Limit  int
	Cursor string
}

const registryImagesRequestFailedOperation = "registry images request failed"

// ListRegistryImages reads one page of a repository's images.
func (c *Client) ListRegistryImages(ctx context.Context, query RegistryImagesQuery) (*RegistryImagePage, error) {
	project := query.Project
	if project == "" {
		project = RegistryDefaultProjectName
	}
	parameters := url.Values{"repository": {query.Repository}}
	if query.Limit > 0 {
		parameters.Set("limit", strconv.Itoa(query.Limit))
	}
	if query.Cursor != "" {
		parameters.Set("cursor", query.Cursor)
	}
	path := fmt.Sprintf("/api/v1/org/registry-projects/%s/images", url.PathEscape(project)) + "?" + parameters.Encode()
	body, requestError := c.doRegistryRequest(ctx, registryImagesRequestFailedOperation, http.MethodGet, path, nil,
		http.StatusOK)
	if requestError != nil {
		return nil, requestError
	}
	var page RegistryImagePage
	if unmarshalError := json.Unmarshal(body, &page); unmarshalError != nil {
		return nil, fmt.Errorf("parse response: %w", unmarshalError)
	}
	return &page, nil
}
