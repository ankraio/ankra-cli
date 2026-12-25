package client

import (
	"context"
	"net/http"
)

// PagesCodeHeadersNotAvailable is the CLI's own code for a platform that has
// no settings for what browsers and search engines are told of a site.
const PagesCodeHeadersNotAvailable = "pages_headers_not_available"

// What keeps search engines from listing a site
// (PagesSiteHeaders.IndexingBlockedBy). A newer platform may name others.
const (
	PagesIndexingBlockedBySite          = "site"
	PagesIndexingBlockedByAccess        = "access"
	PagesIndexingBlockedByAccessUnknown = "access_unknown"
	PagesIndexingBlockedByNetworks      = "networks"
	PagesIndexingBlockedByOrganisation  = "organisation"
	PagesIndexingBlockedByTakedown      = "taken_down"
)

// What is known of the headers the live version sets
// (PagesLiveVersionHeaders.State).
const (
	PagesLiveHeadersNone    = "none"
	PagesLiveHeadersRead    = "read"
	PagesLiveHeadersUnknown = "unknown"
)

// PagesSiteHeaders is what browsers and search engines are told of a site.
type PagesSiteHeaders struct {
	// IsIndexingAllowed is the site's setting: search engines may list the
	// site where nothing in IndexingBlockedBy keeps it out.
	IsIndexingAllowed bool     `json:"is_indexing_allowed" yaml:"is_indexing_allowed"`
	IndexingBlockedBy []string `json:"indexing_blocked_by" yaml:"indexing_blocked_by"`
	// IsFramingAllowed is the site's setting: another site may show this one
	// in a frame.
	IsFramingAllowed bool                    `json:"is_framing_allowed" yaml:"is_framing_allowed"`
	LiveVersion      PagesLiveVersionHeaders `json:"live_version" yaml:"live_version"`
}

// PagesLiveVersionHeaders is what the live version's _headers file does to the
// same headers. State unknown is a file that could not be read, so Headers
// says nothing.
type PagesLiveVersionHeaders struct {
	State        string            `json:"state" yaml:"state"`
	DeploymentID string            `json:"deployment_id,omitempty" yaml:"deployment_id,omitempty"`
	Headers      []PagesFileHeader `json:"headers" yaml:"headers"`
}

// PagesFileHeader is one line of a _headers file: the header it sets on the
// paths Path matches, or takes off them.
type PagesFileHeader struct {
	Path      string `json:"path" yaml:"path"`
	Name      string `json:"name" yaml:"name"`
	Value     string `json:"value,omitempty" yaml:"value,omitempty"`
	IsRemoved bool   `json:"is_removed,omitempty" yaml:"is_removed,omitempty"`
}

// PagesSiteHeadersRequest changes a site's headers; a nil setting keeps the
// one the site has.
type PagesSiteHeadersRequest struct {
	IsIndexingAllowed *bool `json:"is_indexing_allowed,omitempty"`
	IsFramingAllowed  *bool `json:"is_framing_allowed,omitempty"`
}

// GetPagesSiteHeaders answers what browsers and search engines are told of the
// site. A platform without the settings is a PagesError with
// PagesCodeHeadersNotAvailable.
func (c *Client) GetPagesSiteHeaders(ctx context.Context, siteName string) (*PagesSiteHeaders, error) {
	var out PagesSiteHeaders
	if requestError := c.doPagesJSON(ctx, http.MethodGet, c.pagesSiteURL(siteName)+"/headers", nil, &out); requestError != nil {
		return nil, pagesHeadersRouteError(requestError)
	}
	return &out, nil
}

// SetPagesSiteHeaders changes the settings the request names, and answers the
// site's headers after it.
func (c *Client) SetPagesSiteHeaders(ctx context.Context, siteName string,
	request PagesSiteHeadersRequest) (*PagesSiteHeaders, error) {
	var out PagesSiteHeaders
	if requestError := c.doPagesJSON(ctx, http.MethodPut, c.pagesSiteURL(siteName)+"/headers", request, &out); requestError != nil {
		if routeError := pagesHeadersRouteError(requestError); IsPagesError(routeError, PagesCodeHeadersNotAvailable) {
			return nil, routeError
		}
		return nil, unknownOutcome(requestError, "change the headers of site "+siteName, "ankra pages headers "+siteName,
			"replace a setting somebody else changed in between")
	}
	return &out, nil
}

// pagesHeadersRouteError names a platform that has no headers route.
func pagesHeadersRouteError(requestError error) error {
	if refusal, isRefusal := AsPagesError(pagesAccessRouteError(requestError)); isRefusal && refusal.Code == PagesCodeAccessNotAvailable {
		return &PagesError{StatusCode: refusal.StatusCode, Code: PagesCodeHeadersNotAvailable,
			Message: "This Ankra platform cannot set what browsers and search engines are told of a Pages site yet."}
	}
	return requestError
}
