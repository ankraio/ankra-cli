package client

// What an organisation's Ankra Pages sites open to people outside it, and the
// parts of sharing one site beyond adding and removing a grant. Every answer
// is returned as the platform sent it.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strconv"
	"time"
)

const pagesOutsidePath = "/api/v1/org/pages/outside"

// Refusals of the routes in this file.
const (
	PagesCodeOutsideOrganisationOnly = "pages_outside_organisation_only"
	PagesCodeAccessRecordForbidden   = "pages_access_record_forbidden"
	PagesCodeClosureNotFound         = "pages_closure_not_found"
	PagesCodeClosureSettled          = "pages_closure_settled"
	PagesCodeClosureUndecided        = "pages_closure_undecided"
	PagesCodeAskNotFound             = "pages_ask_not_found"
	PagesCodeAskAnswered             = "pages_ask_answered"
)

// PagesCloseOutsideRequest closes every site (All) or the named ones, never
// neither. DryRun answers what would be closed and writes nothing. Cursor goes
// on after a request that stopped before the end.
type PagesCloseOutsideRequest struct {
	All    bool     `json:"all,omitempty"`
	Sites  []string `json:"sites,omitempty"`
	DryRun bool     `json:"dry_run"`
	Cursor string   `json:"cursor,omitempty"`
}

func (c *Client) pagesDocument(ctx context.Context, method string, target string, payload any) (json.RawMessage, error) {
	var document json.RawMessage
	if requestError := c.doPagesJSON(ctx, method, target, payload, &document); requestError != nil {
		return nil, requestError
	}
	return document, nil
}

func pagesPageQuery(limit int, cursor string) neturl.Values {
	query := neturl.Values{}
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	if cursor != "" {
		query.Set("cursor", cursor)
	}
	return query
}

// ListPagesOutsideSites reads one page of the sites open outside, by name.
// GET /api/v1/org/pages/outside
func (c *Client) ListPagesOutsideSites(ctx context.Context, limit int, cursor string) (json.RawMessage, error) {
	return c.pagesDocument(ctx, http.MethodGet, c.BaseURL+pathWithQuery(pagesOutsidePath, pagesPageQuery(limit, cursor)), nil)
}

// ListPagesOutsideGuests reads one page of the addresses and email domains the
// sites are shared with.
// GET /api/v1/org/pages/outside/guests
func (c *Client) ListPagesOutsideGuests(ctx context.Context, limit int, cursor string) (json.RawMessage, error) {
	return c.pagesDocument(ctx, http.MethodGet, c.BaseURL+pathWithQuery(pagesOutsidePath+"/guests", pagesPageQuery(limit, cursor)), nil)
}

// ClosePagesOutside closes sites to everyone outside the organisation. A
// request that names neither every site nor one is refused here.
// POST /api/v1/org/pages/outside/close
func (c *Client) ClosePagesOutside(ctx context.Context, request PagesCloseOutsideRequest) (json.RawMessage, error) {
	if request.All == (len(request.Sites) > 0) {
		return nil, fmt.Errorf("closing Pages sites needs either all of them or the names of some")
	}
	return c.pagesDocument(ctx, http.MethodPost, c.BaseURL+pagesOutsidePath+"/close", request)
}

// ReopenPagesSite puts a site back as the closing with auditID found it.
// POST /api/v1/org/pages/sites/{site_name}/reopen
func (c *Client) ReopenPagesSite(ctx context.Context, siteName string, auditID string) (json.RawMessage, error) {
	return c.pagesDocument(ctx, http.MethodPost, c.pagesSiteURL(siteName)+"/reopen", map[string]string{"audit_id": auditID})
}

// WritePagesAccessRecord writes who could open what between from and to, as
// CSV, to out. A download that ends early is an error, with what came already
// written.
// GET /api/v1/org/pages/outside/record.csv
func (c *Client) WritePagesAccessRecord(ctx context.Context, from string, to string, out io.Writer) error {
	query := neturl.Values{"from": {from}, "to": {to}}
	request, requestError := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+pathWithQuery(pagesOutsidePath+"/record.csv", query), nil)
	if requestError != nil {
		return fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Accept", "text/csv")
	request.Header.Set("Authorization", "Bearer "+c.Token)
	response, sendError := c.pagesHTTPClient().Do(request)
	if sendError != nil {
		return fmt.Errorf("request failed: %w", sendError)
	}
	defer closeBody(response)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, readError := readResponseBody(response)
		if readError != nil {
			return fmt.Errorf("read response: %w", readError)
		}
		return pagesErrorFromResponse(response.StatusCode, body)
	}
	if _, copyError := io.Copy(out, response.Body); copyError != nil {
		return fmt.Errorf("the download stopped before its end, so what was written is not complete: %w", copyError)
	}
	return nil
}

// ListPagesSiteHistory reads one page of a site's History, newest first.
// GET /api/v1/org/pages/sites/{site_name}/history
func (c *Client) ListPagesSiteHistory(ctx context.Context, siteName string, limit int, cursor string) (json.RawMessage, error) {
	return c.pagesDocument(ctx, http.MethodGet, pathWithQuery(c.pagesSiteURL(siteName)+"/history", pagesPageQuery(limit, cursor)), nil)
}

// GetPagesSharingDocument reads who a site is shared with and who asks to be
// let in.
// GET /api/v1/org/pages/sites/{site_name}/sharing
func (c *Client) GetPagesSharingDocument(ctx context.Context, siteName string) (json.RawMessage, error) {
	return c.pagesDocument(ctx, http.MethodGet, c.pagesSiteURL(siteName)+"/sharing", nil)
}

func (c *Client) pagesGrantURL(siteName string, grantID string) string {
	return c.pagesSiteURL(siteName) + "/grants/" + neturl.PathEscape(grantID)
}

// ChangePagesGrantEnd changes when a grant ends; a nil endsAt never ends.
// PATCH /api/v1/org/pages/sites/{site_name}/grants/{grant_id}
func (c *Client) ChangePagesGrantEnd(ctx context.Context, siteName string, grantID string, endsAt *time.Time) (json.RawMessage, error) {
	return c.pagesDocument(ctx, http.MethodPatch, c.pagesGrantURL(siteName, grantID), map[string]*time.Time{"ends_at": endsAt})
}

// ResendPagesShareEmail sends a grant's share email again.
// POST /api/v1/org/pages/sites/{site_name}/grants/{grant_id}/resend
func (c *Client) ResendPagesShareEmail(ctx context.Context, siteName string, grantID string) (json.RawMessage, error) {
	return c.pagesDocument(ctx, http.MethodPost, c.pagesGrantURL(siteName, grantID)+"/resend", nil)
}

// TakeOverPagesGrant makes the caller the owner of a grant whose owner left.
// POST /api/v1/org/pages/sites/{site_name}/grants/{grant_id}/take-over
func (c *Client) TakeOverPagesGrant(ctx context.Context, siteName string, grantID string) (json.RawMessage, error) {
	return c.pagesDocument(ctx, http.MethodPost, c.pagesGrantURL(siteName, grantID)+"/take-over", nil)
}

// LetInPagesAsk lets in someone who asked. A nil endsAt gives them the end the
// platform proposes.
// POST /api/v1/org/pages/sites/{site_name}/asks/{ask_id}/let-in
func (c *Client) LetInPagesAsk(ctx context.Context, siteName string, askID string, endsAt *time.Time) (json.RawMessage, error) {
	body := map[string]time.Time{}
	if endsAt != nil {
		body["ends_at"] = *endsAt
	}
	return c.pagesDocument(ctx, http.MethodPost, c.pagesSiteURL(siteName)+"/asks/"+neturl.PathEscape(askID)+"/let-in", body)
}

// TurnDownPagesAsks turns down the asks named, emailing the people only with
// notify.
// POST /api/v1/org/pages/sites/{site_name}/asks/turn-down
func (c *Client) TurnDownPagesAsks(ctx context.Context, siteName string, askIDs []string, notify bool) (json.RawMessage, error) {
	return c.pagesDocument(ctx, http.MethodPost, c.pagesSiteURL(siteName)+"/asks/turn-down",
		map[string]any{"ask_ids": askIDs, "notify": notify})
}

// EndPagesGuestSessions signs a site's guests out: every one, or with a
// grantID those of that grant.
// POST /api/v1/org/pages/sites/{site_name}/sessions/end
func (c *Client) EndPagesGuestSessions(ctx context.Context, siteName string, grantID string) (json.RawMessage, error) {
	body := map[string]string{}
	if grantID != "" {
		body["grant_id"] = grantID
	}
	return c.pagesDocument(ctx, http.MethodPost, c.pagesSiteURL(siteName)+"/sessions/end", body)
}
