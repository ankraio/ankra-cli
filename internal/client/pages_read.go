package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strconv"
	"time"
)

// Reading a page (ankra-pwj130.94): an agent reads the file a Pages address
// serves with its member's own token, wherever the member's browser would be
// let in, through the platform's page read. The token goes to the platform
// API only, never to the Pages edge: the edge is read straight only
// anonymously or with a site's password.

// pagesReadPath is the platform's page read.
const pagesReadPath = "/api/v1/org/pages/read"

// MaxPagesPageBytes bounds one page read: the largest file a Pages
// deployment may hold.
const MaxPagesPageBytes = 25 << 20

// pagesEdgeTimeout bounds one read straight from the Pages edge.
const pagesEdgeTimeout = 2 * time.Minute

// MaxPagesEdgeRedirects bounds the redirects a read straight from the edge
// follows, as a browser would.
const MaxPagesEdgeRedirects = 10

// The page read's refusals.
const (
	PagesCodePageAddressInvalid     = "pages_page_address_invalid"
	PagesCodePageNotFound           = "pages_page_not_found"
	PagesCodePageAccessRefused      = "pages_page_access_refused"
	PagesCodePagePasswordProtected  = "pages_page_password_protected"
	PagesCodePageRedirectsElsewhere = "pages_page_redirects_elsewhere"
	PagesCodePageRedirectLoop       = "pages_page_redirect_loop"
	PagesCodePageAccessUndecided    = "pages_page_access_undecided"
	// PagesCodePageNetworksRestricted refuses a page of a site that opens only
	// from listed networks: a read through Ankra comes from none of them.
	PagesCodePageNetworksRestricted = "pages_page_networks_restricted"
)

// PagesPage is the file a Pages address serves.
type PagesPage struct {
	// URL is the address the file was read at: the one asked for, or where
	// the site's own redirects led.
	URL string `json:"url" yaml:"url"`
	// SiteName and DeploymentID are empty for a read straight from the edge,
	// which does not name them.
	SiteName     string `json:"site,omitempty" yaml:"site,omitempty"`
	DeploymentID string `json:"deployment_id,omitempty" yaml:"deployment_id,omitempty"`
	FilePath     string `json:"file,omitempty" yaml:"file,omitempty"`
	// Status is 200, or 404 when the file is the site's own 404 page.
	Status      int    `json:"status" yaml:"status"`
	ContentType string `json:"content_type" yaml:"content_type"`
	// Audience is who may open the address (public or organisation); empty
	// for a read straight from the edge.
	Audience string `json:"audience,omitempty" yaml:"audience,omitempty"`
	Content  []byte `json:"-" yaml:"-"`
}

// ErrPagesEdgeRefused is a read straight from the edge that the edge did not
// let in: the address asks for an Ankra sign-in or a password.
var ErrPagesEdgeRefused = errors.New("the Pages edge asks for a sign-in or a password at this address")

// ErrPagesPageTooLarge is a file larger than any Pages deployment holds.
var ErrPagesPageTooLarge = errors.New("the answer is larger than any Pages file may be")

// ReadPagesPage reads the file the address serves through the platform, as
// the member the client's token belongs to. A refusal is a PagesError.
func (c *Client) ReadPagesPage(ctx context.Context, pageURL string) (*PagesPage, error) {
	target := c.BaseURL + pagesReadPath + "?url=" + neturl.QueryEscape(pageURL)
	request, requestError := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Accept", "*/*")
	request.Header.Set("Authorization", "Bearer "+c.Token)
	response, sendError := c.pagesHTTPClient().Do(request)
	if sendError != nil {
		return nil, fmt.Errorf("request failed: %w", sendError)
	}
	defer closeBody(response)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, readError := readResponseBody(response)
		if readError != nil {
			return nil, fmt.Errorf("read response: %w", readError)
		}
		return nil, pagesErrorFromResponse(response.StatusCode, body)
	}
	content, readError := readPagesPageBody(response.Body)
	if readError != nil {
		return nil, readError
	}
	status, parseError := strconv.Atoi(response.Header.Get("X-Ankra-Pages-Status"))
	if parseError != nil {
		return nil, fmt.Errorf("the platform's answer carries no usable X-Ankra-Pages-Status header (%q), so whether this is the page or the site's 404 page is unknown",
			response.Header.Get("X-Ankra-Pages-Status"))
	}
	return &PagesPage{URL: response.Header.Get("X-Ankra-Pages-URL"), SiteName: response.Header.Get("X-Ankra-Pages-Site"),
		DeploymentID: response.Header.Get("X-Ankra-Pages-Deployment"), FilePath: response.Header.Get("X-Ankra-Pages-File"),
		Status: status, ContentType: response.Header.Get("Content-Type"),
		Audience: response.Header.Get("X-Ankra-Pages-Audience"), Content: content}, nil
}

// ErrPagesPasswordNeedsHTTPS is a site password that would have gone to the
// edge, or been redirected there, over plain HTTP.
var ErrPagesPasswordNeedsHTTPS = errors.New("a site's password is sent only over https")

// FetchPagesPageFromEdge reads the address straight from the Pages edge with
// a client that never carries the Ankra token (nil: a plain one):
// anonymously, or with the site's password as HTTP basic authentication
// (user name ankra) when password is set, which goes over https only, on
// every redirect too. A 401 or 403 is ErrPagesEdgeRefused; any other answer
// but a page or the site's own 404 page is an error naming the status.
func FetchPagesPageFromEdge(ctx context.Context, httpClient *http.Client, pageURL string, password string) (*PagesPage, error) {
	request, requestError := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Accept", "*/*")
	edgeClient := http.Client{Timeout: pagesEdgeTimeout, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}}
	if httpClient != nil {
		edgeClient = *httpClient
	}
	// CheckRedirect is installed only when a password is sent: the anonymous
	// path carries no secret, so it needs no https enforcement. Code that
	// reuses this path to send credentials must not assume it is set.
	if password != "" {
		if request.URL.Scheme != "https" {
			return nil, ErrPagesPasswordNeedsHTTPS
		}
		request.SetBasicAuth("ankra", password)
		edgeClient.CheckRedirect = func(next *http.Request, via []*http.Request) error {
			if next.URL.Scheme != "https" {
				return ErrPagesPasswordNeedsHTTPS
			}
			if len(via) >= MaxPagesEdgeRedirects {
				return fmt.Errorf("stopped after %d redirects", MaxPagesEdgeRedirects)
			}
			return nil
		}
	}
	response, sendError := edgeClient.Do(request)
	if sendError != nil {
		if errors.Is(sendError, ErrPagesPasswordNeedsHTTPS) {
			return nil, ErrPagesPasswordNeedsHTTPS
		}
		return nil, fmt.Errorf("request failed: %w", sendError)
	}
	defer closeBody(response)
	switch {
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		return nil, ErrPagesEdgeRefused
	case response.StatusCode != http.StatusOK && response.StatusCode != http.StatusNotFound:
		return nil, fmt.Errorf("the Pages edge answered %d", response.StatusCode)
	}
	content, readError := readPagesPageBody(response.Body)
	if readError != nil {
		return nil, readError
	}
	return &PagesPage{URL: response.Request.URL.String(), Status: response.StatusCode,
		ContentType: response.Header.Get("Content-Type"), Content: content}, nil
}

// readPagesPageBody reads a page's bytes, refusing more than any Pages file
// holds rather than answering a cut file as the whole page.
func readPagesPageBody(body io.Reader) ([]byte, error) {
	content, readError := io.ReadAll(io.LimitReader(body, MaxPagesPageBytes+1))
	if readError != nil {
		return nil, fmt.Errorf("read response: %w", readError)
	}
	if len(content) > MaxPagesPageBytes {
		return nil, ErrPagesPageTooLarge
	}
	return content, nil
}
