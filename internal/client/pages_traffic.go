package client

import (
	"context"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strconv"
)

// The traffic of Pages sites (ankra-pwj130.35): counted at the edge without a
// cookie, a UTC day at a time. A figure that is nil is not known or not shown,
// which is never zero.

// pagesTrafficPath is the read of every site's visits.
const pagesTrafficPath = "/api/v1/org/pages/traffic"

// The most days one traffic read may cover.
const (
	MaxPagesSiteTrafficDays = 395
	MaxPagesTrafficListDays = 31
)

// The traffic read's refusals.
const (
	// PagesCodeTrafficUnavailable: traffic is not on for the organisation.
	PagesCodeTrafficUnavailable = "pages_traffic_unavailable"
	// PagesCodeTrafficAccessRefused: the site is limited to people and the
	// caller is not one of them.
	PagesCodeTrafficAccessRefused = "pages_traffic_access_refused"
)

// PagesTrafficFigures is what some days add up to. Visits are the distinct
// visitors of each day, added up over the days.
type PagesTrafficFigures struct {
	Visits      *int64 `json:"visits" yaml:"visits"`
	PageViews   *int64 `json:"page_views" yaml:"page_views"`
	NotFound    *int64 `json:"not_found" yaml:"not_found"`
	BytesServed *int64 `json:"bytes_served" yaml:"bytes_served"`
}

// PagesTrafficDay is one UTC day of a site.
type PagesTrafficDay struct {
	Day         string `json:"day" yaml:"day"`
	Visits      *int64 `json:"visits" yaml:"visits"`
	PageViews   *int64 `json:"page_views" yaml:"page_views"`
	NotFound    *int64 `json:"not_found" yaml:"not_found"`
	BytesServed *int64 `json:"bytes_served" yaml:"bytes_served"`
}

// PagesTrafficPage is one page and its views.
type PagesTrafficPage struct {
	Path  string `json:"path" yaml:"path"`
	Views int64  `json:"views" yaml:"views"`
}

// PagesTrafficSource is where visits came from.
type PagesTrafficSource struct {
	Source string `json:"source" yaml:"source"`
	Visits int64  `json:"visits" yaml:"visits"`
}

// PagesTrafficDevice is a kind of device and its visits.
type PagesTrafficDevice struct {
	Device string `json:"device" yaml:"device"`
	Visits int64  `json:"visits" yaml:"visits"`
}

// PagesTrafficMissing is a page the site does not have that was asked for.
// Path is what the visitor asked for, so anybody chooses it.
type PagesTrafficMissing struct {
	Path       string  `json:"path" yaml:"path"`
	Times      int64   `json:"times" yaml:"times"`
	LinkedFrom *string `json:"linked_from" yaml:"linked_from"`
}

// PagesSiteTraffic is one site's traffic over some days, today included.
type PagesSiteTraffic struct {
	RawDocument     `json:"-" yaml:"-"`
	Site            string `json:"site" yaml:"site"`
	SiteID          string `json:"site_id" yaml:"site_id"`
	From            string `json:"from" yaml:"from"`
	To              string `json:"to" yaml:"to"`
	Days            int    `json:"days" yaml:"days"`
	RetentionMonths int    `json:"retention_months" yaml:"retention_months"`
	// IsLimited is a site open only to some people, a password or some
	// networks. Its days are shown up to ShownThrough, and only with
	// MinimumVisits.
	IsLimited     bool    `json:"is_limited" yaml:"is_limited"`
	MinimumVisits int     `json:"minimum_visits" yaml:"minimum_visits"`
	ShownThrough  *string `json:"shown_through" yaml:"shown_through"`
	// CountedSince is the first day the site was counted; nil while nothing
	// was.
	CountedSince *string `json:"counted_since" yaml:"counted_since"`
	// Now is the visitors of the last five minutes.
	Now      *int64              `json:"now" yaml:"now"`
	Totals   PagesTrafficFigures `json:"totals" yaml:"totals"`
	BotViews *int64              `json:"bot_views" yaml:"bot_views"`
	// Previous is what the days without today compare with, moved back by
	// Days; nil unless every one of them is known.
	Previous *PagesTrafficFigures  `json:"previous" yaml:"previous"`
	Daily    []PagesTrafficDay     `json:"daily" yaml:"daily"`
	Pages    []PagesTrafficPage    `json:"pages" yaml:"pages"`
	Sources  []PagesTrafficSource  `json:"sources" yaml:"sources"`
	Devices  []PagesTrafficDevice  `json:"devices" yaml:"devices"`
	Missing  []PagesTrafficMissing `json:"missing" yaml:"missing"`
}

// What the list says of a site's visits.
const (
	PagesVisitsShown    = "shown"
	PagesVisitsNotShown = "not_shown"
)

// PagesDayVisits is the visits of one UTC day.
type PagesDayVisits struct {
	Day    string `json:"day" yaml:"day"`
	Visits *int64 `json:"visits" yaml:"visits"`
}

// PagesSiteVisits is one site's visits in the list of every site.
type PagesSiteVisits struct {
	Site   string `json:"site" yaml:"site"`
	SiteID string `json:"site_id" yaml:"site_id"`
	State  string `json:"state" yaml:"state"`
	Visits *int64 `json:"visits" yaml:"visits"`
	// PreviousVisits is what the days without today compare with; nil unless
	// every one of them is known.
	PreviousVisits *int64           `json:"previous_visits" yaml:"previous_visits"`
	Daily          []PagesDayVisits `json:"daily" yaml:"daily"`
}

// PagesTrafficList is the visits of every site the caller reaches.
type PagesTrafficList struct {
	RawDocument   `json:"-" yaml:"-"`
	From          string            `json:"from" yaml:"from"`
	To            string            `json:"to" yaml:"to"`
	Days          int               `json:"days" yaml:"days"`
	MinimumVisits int               `json:"minimum_visits" yaml:"minimum_visits"`
	Sites         []PagesSiteVisits `json:"sites" yaml:"sites"`
}

// pagesTrafficQuery answers the query of a traffic read; zero days leaves the
// number to the platform.
func pagesTrafficQuery(days int) string {
	if days == 0 {
		return ""
	}
	return "?" + neturl.Values{"days": {strconv.Itoa(days)}}.Encode()
}

// GetPagesSiteTraffic answers one site's traffic over the days, today included.
func (c *Client) GetPagesSiteTraffic(ctx context.Context, siteName string, days int) (*PagesSiteTraffic, error) {
	var out PagesSiteTraffic
	if requestError := c.doPagesJSON(ctx, http.MethodGet, c.pagesSiteURL(siteName)+"/traffic"+pagesTrafficQuery(days),
		nil, &out); requestError != nil {
		return nil, requestError
	}
	return &out, nil
}

// ListPagesTraffic answers the visits of every site the caller reaches.
func (c *Client) ListPagesTraffic(ctx context.Context, days int) (*PagesTrafficList, error) {
	var out PagesTrafficList
	if requestError := c.doPagesJSON(ctx, http.MethodGet, c.BaseURL+pagesTrafficPath+pagesTrafficQuery(days), nil,
		&out); requestError != nil {
		return nil, requestError
	}
	return &out, nil
}

// WritePagesSiteTrafficCSV writes the page views of every page on every day to
// out as the platform sends them. It copies the answer instead of reading it
// whole: a year of a large site is larger than one JSON answer may be, and the
// shared reader cuts such an answer off without a word. A download that ends
// early is an error, with what came already written.
func (c *Client) WritePagesSiteTrafficCSV(ctx context.Context, siteName string, days int, out io.Writer) error {
	request, requestError := http.NewRequestWithContext(ctx, http.MethodGet,
		c.pagesSiteURL(siteName)+"/traffic/export"+pagesTrafficQuery(days), nil)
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
