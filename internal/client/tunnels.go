package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

const tunnelsPath = "/api/v1/org/tunnels"

// TunnelHostname is one public hostname of a tunnel, the URL its connector forwards it to and the DNS zone it is in.
type TunnelHostname struct {
	Hostname  string `json:"hostname"`
	OriginURL string `json:"origin_url"`
	ZoneName  string `json:"zone_name"`
}

// TunnelConnector is one connector connected to a tunnel now.
type TunnelConnector struct {
	Name        string    `json:"name"`
	Remote      string    `json:"remote"`
	ConnectedAt time.Time `json:"connected_at"`
}

// TunnelInstall is what a connector runs with. Image is nil while no image is published.
type TunnelInstall struct {
	RelayAddress string  `json:"relay_address"`
	Image        *string `json:"image"`
	Available    bool    `json:"available"`
}

// Tunnel holds the fields the CLI displays and changes. Structured output prints the platform's own document.
type Tunnel struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Status          string            `json:"status"`
	TokenPrefix     string            `json:"token_prefix"`
	TokenRotatedAt  time.Time         `json:"token_rotated_at"`
	Hostnames       []TunnelHostname  `json:"hostnames"`
	Connectors      []TunnelConnector `json:"connectors"`
	LastConnectedAt *time.Time        `json:"last_connected_at"`
	Install         TunnelInstall     `json:"install"`
	// ManagedClusterID is the cluster Ankra runs this tunnel for. Such a tunnel is read-only.
	ManagedClusterID *string   `json:"managed_cluster_id"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// TunnelResponse is the answer to a read or a change of one tunnel.
type TunnelResponse struct {
	RawDocument `json:"-" yaml:"-"`
	Tunnel      Tunnel `json:"tunnel"`
}

// MintedTunnel is a tunnel with a newly minted connector token, which no later answer repeats.
type MintedTunnel struct {
	RawDocument `json:"-" yaml:"-"`
	Tunnel      Tunnel `json:"tunnel"`
	Token       string `json:"token"`
}

// TunnelList is every tunnel of the organisation, newest first.
type TunnelList struct {
	RawDocument `json:"-" yaml:"-"`
	Items       []Tunnel `json:"items"`
	NextCursor  *string  `json:"next_cursor"`
}

// TunnelHostnameInput is a hostname as a create or a change writes it.
type TunnelHostnameInput struct {
	Hostname  string `json:"hostname"`
	OriginURL string `json:"origin_url"`
}

// TunnelChange is a change to a tunnel. A nil field stays as it is; Hostnames replaces the complete list.
type TunnelChange struct {
	Name      *string                `json:"name,omitempty"`
	Hostnames *[]TunnelHostnameInput `json:"hostnames,omitempty"`
}

// Reasons the platform refuses a tunnel request for that a caller tells apart.
const (
	TunnelReasonNotFound          = "tunnel_not_found"
	TunnelReasonAccountNotFound   = "organisation_account_not_found"
	TunnelReasonManagedByPlatform = "tunnel_managed_by_platform"
	TunnelReasonUnavailable       = "tunnels_unavailable"
)

var tunnelReasonSentences = map[string]string{
	TunnelReasonNotFound:          "there is no such tunnel in this organisation",
	TunnelReasonAccountNotFound:   "this organisation has no Ankra Cloud account yet, and a tunnel publishes hostnames of its Ankra Cloud DNS zones",
	TunnelReasonManagedByPlatform: "Ankra runs this tunnel for one of your clusters, so it can be read but not changed",
	TunnelReasonUnavailable:       "tunnels cannot be changed right now, try again later",
	"invalid_tunnel_name":         "a tunnel name has 1 to 63 lowercase letters, digits and hyphens, and starts and ends with a letter or digit",
	"invalid_hostname":            "a hostname must be complete, such as app.example.com, and cannot be a wildcard",
	"invalid_origin_url":          "an origin must be an http or https URL without a login, query or fragment, such as http://localhost:3000",
	"duplicate_hostname":          "each hostname can appear only once",
	"too_many_hostnames":          "a tunnel holds at most 50 hostnames",
	"hostname_zone_not_found":     "a hostname must be in one of the organisation's verified Ankra Cloud DNS zones",
	"zone_not_verified":           "the DNS zone of this hostname is not verified yet",
	"hostname_taken":              "another tunnel already publishes this hostname",
	"hostname_proxied":            "a proxied DNS record already uses this hostname: turn its proxy off or delete it first",
	"hostname_has_records":        "this hostname already has an A, AAAA or CNAME record: delete the record first",
	"tunnel_name_taken":           "there is already a tunnel with this name",
	"tunnel_limit_reached":        "there is no room for another tunnel: delete one you no longer need first",
}

// ErrTunnelsNotAvailable reports a platform that does not serve tunnels to the organisation: every route of a feature
// that is off answers a bare "Not Found", while a missing tunnel is named by its reason or its detail.
var ErrTunnelsNotAvailable = errors.New("tunnels are not available for this organisation yet")

// TunnelRefusalError is a tunnel request the platform refused. Reason is its stable code, empty when it gave none.
type TunnelRefusalError struct {
	StatusCode int
	Reason     string
	Detail     string
}

func (refusal *TunnelRefusalError) Error() string {
	sentence, isKnown := tunnelReasonSentences[refusal.Reason]
	if !isKnown {
		sentence = refusal.Detail
	}
	if refusal.Reason == "" || refusal.Reason == sentence {
		return sentence
	}
	return sentence + " (" + refusal.Reason + ")"
}

// NewTunnelRefusal is a refusal the CLI knows of before it asks the platform.
func NewTunnelRefusal(statusCode int, reason string) *TunnelRefusalError {
	return &TunnelRefusalError{StatusCode: statusCode, Reason: reason, Detail: reason}
}

func tunnelErrorFromResponse(statusCode int, body []byte) error {
	if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
		return errorFromResponse(statusCode, body)
	}
	if restricted := BillingRestrictedFromResponse(body); restricted != nil {
		return restricted
	}
	var problem struct {
		Detail string `json:"detail"`
		Reason string `json:"reason"`
	}
	hasProblem := json.Unmarshal(body, &problem) == nil && (problem.Detail != "" || problem.Reason != "")
	if problem.Reason == "" {
		if _, isKnown := tunnelReasonSentences[problem.Detail]; isKnown {
			problem.Reason = problem.Detail
		}
	}
	if problem.Detail == "" {
		problem.Detail = problem.Reason
	}
	refusal := &TunnelRefusalError{StatusCode: statusCode, Reason: problem.Reason, Detail: problem.Detail}
	switch statusCode {
	case http.StatusNotFound:
		if problem.Reason == "" && (problem.Detail == "" || problem.Detail == "Not Found") {
			return ErrTunnelsNotAvailable
		}
		return refusal
	case http.StatusBadRequest, http.StatusConflict, http.StatusUnprocessableEntity:
		if hasProblem {
			return refusal
		}
	}
	if _, isKnown := tunnelReasonSentences[problem.Reason]; isKnown {
		return refusal
	}
	return errorFromResponse(statusCode, body)
}

func (c *Client) tunnelRequest(ctx context.Context, method string, address string, payload any, target any) error {
	encoded := []byte{}
	if payload != nil {
		body, encodeError := json.Marshal(payload)
		if encodeError != nil {
			return fmt.Errorf("encode tunnel request: %w", encodeError)
		}
		encoded = body
	}
	request, buildError := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(encoded))
	if buildError != nil {
		return fmt.Errorf("create tunnel request: %w", buildError)
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	statusCode, body, sendError := c.exchangeAuthenticated(c.HTTP, request)
	if sendError != nil {
		return sendError
	}
	if statusCode < 200 || statusCode > 299 {
		return tunnelErrorFromResponse(statusCode, body)
	}
	if target == nil {
		return nil
	}
	if decodeError := decodeKeepingRawDocument(body, target); decodeError != nil {
		return newUnexpectedResponseErrorWithMessage(statusCode, "the platform's answer about the tunnel could not be read")
	}
	return nil
}

func errMissingTunnelDocument(member string) error {
	return newUnexpectedResponseErrorWithMessage(http.StatusOK, "the platform's answer carried no "+member)
}

// ListTunnels reads every page of the organisation's tunnels.
func (c *Client) ListTunnels(ctx context.Context) (*TunnelList, error) {
	documents := []json.RawMessage{}
	seenCursors := map[string]bool{}
	address := c.BaseURL + tunnelsPath
	for {
		var page struct {
			Items      []json.RawMessage `json:"items"`
			NextCursor *string           `json:"next_cursor"`
		}
		if listError := c.tunnelRequest(ctx, http.MethodGet, address, nil, &page); listError != nil {
			return nil, listError
		}
		if page.Items == nil {
			return nil, errMissingTunnelDocument("tunnels")
		}
		documents = append(documents, page.Items...)
		if page.NextCursor == nil || *page.NextCursor == "" {
			break
		}
		if seenCursors[*page.NextCursor] {
			return nil, newUnexpectedResponseErrorWithMessage(http.StatusOK, "the platform repeated a page of tunnels, so the list would be incomplete")
		}
		seenCursors[*page.NextCursor] = true
		address = c.BaseURL + tunnelsPath + "?cursor=" + url.QueryEscape(*page.NextCursor)
	}
	combined, encodeError := json.Marshal(map[string]any{"items": documents, "next_cursor": nil})
	if encodeError != nil {
		return nil, fmt.Errorf("combine tunnel pages: %w", encodeError)
	}
	var list TunnelList
	if decodeError := decodeKeepingRawDocument(combined, &list); decodeError != nil {
		return nil, fmt.Errorf("parse tunnels: %w", decodeError)
	}
	return &list, nil
}

func (c *Client) tunnelAddress(tunnelID string) string {
	return fmt.Sprintf("%s/api/v1/org/tunnels/%s", c.BaseURL, url.PathEscape(tunnelID))
}

func (c *Client) exchangeTunnel(ctx context.Context, method string, tunnelID string, payload any) (*TunnelResponse, error) {
	var answer TunnelResponse
	if requestError := c.tunnelRequest(ctx, method, c.tunnelAddress(tunnelID), payload, &answer); requestError != nil {
		return nil, requestError
	}
	if answer.Tunnel.ID == "" {
		return nil, errMissingTunnelDocument("tunnel")
	}
	return &answer, nil
}

// GetTunnel reads one tunnel by its id.
func (c *Client) GetTunnel(ctx context.Context, tunnelID string) (*TunnelResponse, error) {
	return c.exchangeTunnel(ctx, http.MethodGet, tunnelID, nil)
}

// UpdateTunnel changes a tunnel's name, its complete hostname list, or both.
func (c *Client) UpdateTunnel(ctx context.Context, tunnelID string, change TunnelChange) (*TunnelResponse, error) {
	return c.exchangeTunnel(ctx, http.MethodPatch, tunnelID, change)
}

// DeleteTunnel deletes a tunnel and ends its token.
func (c *Client) DeleteTunnel(ctx context.Context, tunnelID string) error {
	return c.tunnelRequest(ctx, http.MethodDelete, c.tunnelAddress(tunnelID), nil, nil)
}

func (c *Client) mintTunnel(ctx context.Context, address string, payload any) (*MintedTunnel, error) {
	var minted MintedTunnel
	if requestError := c.tunnelRequest(ctx, http.MethodPost, address, payload, &minted); requestError != nil {
		return nil, requestError
	}
	if minted.Tunnel.ID == "" || minted.Token == "" {
		return nil, errMissingTunnelDocument("token")
	}
	return &minted, nil
}

// CreateTunnel creates a tunnel and mints its token.
func (c *Client) CreateTunnel(ctx context.Context, name string, hostnames []TunnelHostnameInput) (*MintedTunnel, error) {
	payload := struct {
		Name      string                `json:"name"`
		Hostnames []TunnelHostnameInput `json:"hostnames"`
	}{Name: name, Hostnames: append([]TunnelHostnameInput{}, hostnames...)}
	return c.mintTunnel(ctx, c.BaseURL+tunnelsPath, payload)
}

// RotateTunnelToken mints a new token; the platform stops accepting the old one.
func (c *Client) RotateTunnelToken(ctx context.Context, tunnelID string) (*MintedTunnel, error) {
	return c.mintTunnel(ctx, fmt.Sprintf("%s/api/v1/org/tunnels/%s/token/rotate", c.BaseURL, url.PathEscape(tunnelID)), nil)
}
