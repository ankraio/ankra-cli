package client

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// needsYouPath is the bearer twin of the read behind the portal's Needs you
// page: everything that waits on the caller, in the page's own order.
const needsYouPath = "/api/v1/org/me/needs-you"

// NeedsYouRead is whether the platform could read a section. A failed
// section's rows are unknown, never none.
const (
	NeedsYouReadReady  = "ready"
	NeedsYouReadFailed = "failed"
)

// NeedsYouSection is one part of the page (alerts, pipeline approvals, ...).
// A section the caller's role does not see is left out of the answer.
type NeedsYouSection struct {
	Key   string `json:"key" yaml:"key"`
	Label string `json:"label" yaml:"label"`
	// Read is ready or failed.
	Read string `json:"read" yaml:"read"`
	// Floor is set when the section holds more than it lists.
	Floor           bool `json:"floor" yaml:"floor"`
	Count           int  `json:"count" yaml:"count"`
	WaitingOnOthers int  `json:"waiting_on_others" yaml:"waiting_on_others"`
	// Reason says why a failed section could not be read.
	Reason *string `json:"reason" yaml:"reason"`
	// NotChecked says what a ready section left unread.
	NotChecked *string `json:"not_checked" yaml:"not_checked"`
	Link       string  `json:"link" yaml:"link"`
}

// NeedsYouCluster is the cluster a row is about.
type NeedsYouCluster struct {
	ID   *string `json:"id" yaml:"id"`
	Name string  `json:"name" yaml:"name"`
}

// NeedsYouDeadline is when a row stops being possible, and what it is
// called.
type NeedsYouDeadline struct {
	Label string `json:"label" yaml:"label"`
	At    string `json:"at" yaml:"at"`
}

// NeedsYouItem is one row. Band is today, week or later; Link is a path on
// the portal; Action is open, review, approve or decide.
type NeedsYouItem struct {
	ID          string            `json:"id" yaml:"id"`
	Section     string            `json:"section" yaml:"section"`
	Kind        string            `json:"kind" yaml:"kind"`
	Area        string            `json:"area" yaml:"area"`
	Band        string            `json:"band" yaml:"band"`
	Title       string            `json:"title" yaml:"title"`
	Subtitle    *string           `json:"subtitle" yaml:"subtitle"`
	Urgency     string            `json:"urgency" yaml:"urgency"`
	Exploited   bool              `json:"exploited" yaml:"exploited"`
	Cluster     *NeedsYouCluster  `json:"cluster" yaml:"cluster"`
	Since       *string           `json:"since" yaml:"since"`
	Deadline    *NeedsYouDeadline `json:"deadline" yaml:"deadline"`
	Link        string            `json:"link" yaml:"link"`
	Action      string            `json:"action" yaml:"action"`
	ActionLabel string            `json:"action_label" yaml:"action_label"`
	Fingerprint string            `json:"fingerprint" yaml:"fingerprint"`
}

// NeedsYou is the GET /api/v1/org/me/needs-you body. Total is a floor when
// AtLeast is set: a section failed, or holds more than it lists.
type NeedsYou struct {
	RawDocument     `json:"-" yaml:"-"`
	Title           string            `json:"title" yaml:"title"`
	Total           int               `json:"total" yaml:"total"`
	AtLeast         bool              `json:"at_least" yaml:"at_least"`
	Sections        []NeedsYouSection `json:"sections" yaml:"sections"`
	Items           []NeedsYouItem    `json:"items" yaml:"items"`
	WaitingOnOthers []NeedsYouItem    `json:"waiting_on_others" yaml:"waiting_on_others"`
	IgnoredCount    int               `json:"ignored_count" yaml:"ignored_count"`
	IgnoresRead     string            `json:"ignores_read" yaml:"ignores_read"`
	CheckedAt       string            `json:"checked_at" yaml:"checked_at"`
}

// GetNeedsYou reads everything that waits on the caller.
func (c *Client) GetNeedsYou() (*NeedsYou, error) {
	var needsYou NeedsYou
	if readError := c.sendJSON(http.MethodGet, c.BaseURL+needsYouPath, nil, &needsYou); readError != nil {
		return nil, readError
	}
	return &needsYou, nil
}

// Matching is the answer with only the rows of an area (any case) and a
// band; an empty value matches every row. The total and the sections stay
// the whole answer's, and so does everything else the platform sent.
func (needsYou *NeedsYou) Matching(area string, band string) (*NeedsYou, error) {
	if area == "" && band == "" {
		return needsYou, nil
	}
	filtered := *needsYou
	filtered.Items = needsYouItemsMatching(needsYou.Items, area, band)
	filtered.WaitingOnOthers = needsYouItemsMatching(needsYou.WaitingOnOthers, area, band)
	document := needsYou.RawJSON()
	if len(document) == 0 {
		return &filtered, nil
	}
	var members map[string]json.RawMessage
	if decodeError := json.Unmarshal(document, &members); decodeError != nil {
		return nil, fmt.Errorf("filtering the answer: %w", decodeError)
	}
	for _, name := range []string{"items", "waiting_on_others"} {
		if filterError := filterNeedsYouRows(members, name, area, band); filterError != nil {
			return nil, fmt.Errorf("filtering the answer: %w", filterError)
		}
	}
	encoded, encodeError := json.Marshal(members)
	if encodeError != nil {
		return nil, fmt.Errorf("filtering the answer: %w", encodeError)
	}
	filtered.RawDocument = NewRawDocument(encoded)
	return &filtered, nil
}

func needsYouItemsMatching(items []NeedsYouItem, area string, band string) []NeedsYouItem {
	matching := make([]NeedsYouItem, 0, len(items))
	for _, item := range items {
		if item.matches(area, band) {
			matching = append(matching, item)
		}
	}
	return matching
}

func (item NeedsYouItem) matches(area string, band string) bool {
	return (area == "" || strings.EqualFold(item.Area, area)) && (band == "" || item.Band == band)
}

// filterNeedsYouRows keeps the matching rows of one list of the response
// document, each as the platform sent it.
func filterNeedsYouRows(members map[string]json.RawMessage, name string, area string, band string) error {
	document, isSent := members[name]
	if !isSent {
		return nil
	}
	var rows []json.RawMessage
	if decodeError := json.Unmarshal(document, &rows); decodeError != nil {
		return decodeError
	}
	matching := make([]json.RawMessage, 0, len(rows))
	for _, row := range rows {
		var item NeedsYouItem
		if decodeError := json.Unmarshal(row, &item); decodeError != nil {
			return decodeError
		}
		if item.matches(area, band) {
			matching = append(matching, row)
		}
	}
	encoded, encodeError := json.Marshal(matching)
	if encodeError != nil {
		return encodeError
	}
	members[name] = encoded
	return nil
}
