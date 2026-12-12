package client

// The organisation-wide DNS overview behind `ankra dns`: every zone the
// organisation reaches whichever provider hosts it, the records of a cluster's
// generated zone, the records of an Avura domain, and the verification of the
// custom zones the organisation declared.
//
// Ankra plays two roles here. It hosts zones (each cluster's generated zone,
// the organisation zone, the zones in Ankra Cloud) and it writes into zones
// the customer hosts elsewhere (Cloudflare and Avura through a connected
// credential, any other provider through external-dns). The overview route
// names which role applies to each zone, so a caller can route a record
// operation to the API family that owns it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	neturl "net/url"
	"strconv"
)

// DNS zone providers as the overview route reports them.
const (
	DNSProviderAnkra      = "ankra"
	DNSProviderAnkraCloud = "ankra_cloud"
	DNSProviderAvura      = "avura"
	DNSProviderCloudflare = "cloudflare"
	DNSProviderCustom     = "custom"
)

// DNS zone scopes: a zone the whole organisation uses, or one generated for a
// single cluster.
const (
	DNSScopeOrganisation = "organisation"
	DNSScopeCluster      = "cluster"
)

// Record access levels the overview reports per zone.
const (
	DNSRecordAccessReadWrite = "read_write"
	DNSRecordAccessRead      = "read"
	DNSRecordAccessNone      = "none"
)

// DNSDomain is one zone the organisation reaches. CredentialName names the
// connected credential for a zone hosted at the customer's provider, ZoneID
// is that provider's own identifier, and ExternalDNS reports whether
// external-dns on a cluster publishes into the zone.
type DNSDomain struct {
	Name           string  `json:"name"`
	Provider       string  `json:"provider"`
	Scope          string  `json:"scope"`
	ClusterID      *string `json:"cluster_id"`
	ClusterName    *string `json:"cluster_name"`
	CredentialName *string `json:"credential_name"`
	ZoneID         *string `json:"zone_id"`
	State          string  `json:"state"`
	RecordAccess   string  `json:"record_access"`
	ExternalDNS    bool    `json:"external_dns"`
}

// DNSDomainError is one provider the overview could not read. The rest of the
// list is still complete for every other provider.
type DNSDomainError struct {
	Provider string `json:"provider"`
	Detail   string `json:"detail"`
}

// DNSDomainsResult is the overview: the zones that were read and the
// providers that could not be.
type DNSDomainsResult struct {
	Items  []DNSDomain      `json:"items"`
	Errors []DNSDomainError `json:"errors"`
}

// ClusterDNSZoneRecord is one record in a cluster's generated zone. Source
// says who wrote it (external-dns, platform, user, system, unknown); Owner is
// the external-dns owner id when the record carries one.
type ClusterDNSZoneRecord struct {
	ID         *string `json:"id"`
	Name       string  `json:"name"`
	RecordType string  `json:"record_type"`
	Content    string  `json:"content"`
	TTL        int     `json:"ttl"`
	Source     string  `json:"source"`
	Owner      *string `json:"owner"`
}

// ClusterDNSZoneRecordsPage is one page of a cluster zone's records.
// NextCursor is nil on the last page.
type ClusterDNSZoneRecordsPage struct {
	FQDN       string                 `json:"fqdn"`
	Provider   string                 `json:"provider"`
	Items      []ClusterDNSZoneRecord `json:"items"`
	NextCursor *string                `json:"next_cursor"`
}

// AvuraDomain is one domain the linked Avura tenant shared with Ankra.
type AvuraDomain struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	ZoneID         string `json:"zone_id,omitempty"`
	ParentDomainID string `json:"parent_domain_id,omitempty"`
}

// AvuraDomainsResult lists the shared Avura domains.
type AvuraDomainsResult struct {
	Items []AvuraDomain `json:"items"`
}

// AvuraRecord is one record in an Avura domain. A record's identity is its
// name and type, so only content and TTL can change.
type AvuraRecord struct {
	ID         string `json:"id"`
	DomainID   string `json:"domain_id"`
	DomainName string `json:"domain_name"`
	ZoneID     string `json:"zone_id"`
	Name       string `json:"name"`
	RecordType string `json:"record_type"`
	Content    string `json:"content"`
	TTL        *int   `json:"ttl"`
}

// AvuraRecordsResult lists an Avura domain's records.
type AvuraRecordsResult struct {
	Items []AvuraRecord `json:"items"`
}

// CreateAvuraRecordInput is the create request for an Avura record. An unset
// TTL keeps Avura's default.
type CreateAvuraRecordInput struct {
	Name       string `json:"name"`
	RecordType string `json:"record_type"`
	Content    string `json:"content"`
	TTL        *int   `json:"ttl,omitempty"`
}

type updateAvuraRecordRequest struct {
	Content string `json:"content"`
	TTL     *int   `json:"ttl,omitempty"`
}

// CustomDNSRequiredRecord is the record the customer creates at their own
// provider to make a published hostname resolve.
type CustomDNSRequiredRecord struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

// CustomDNSHostnameProbe is what public DNS answered for one published
// hostname.
type CustomDNSHostnameProbe struct {
	Hostname          string                   `json:"hostname"`
	ClusterName       string                   `json:"cluster_name"`
	State             string                   `json:"state"`
	ObservedAddresses []string                 `json:"observed_addresses"`
	ExpectedAddresses []string                 `json:"expected_addresses"`
	RequiredRecord    *CustomDNSRequiredRecord `json:"required_record,omitempty"`
}

// CustomDNSZoneCheck is one verification check with what it observed and
// what it expected.
type CustomDNSZoneCheck struct {
	Check     string                   `json:"check"`
	State     string                   `json:"state"`
	Observed  string                   `json:"observed"`
	Expected  string                   `json:"expected"`
	Hostnames []CustomDNSHostnameProbe `json:"hostnames,omitempty"`
}

// CustomDNSZoneVerification is one declared custom zone's verdict: verified,
// misconfigured or unknown.
type CustomDNSZoneVerification struct {
	Zone           string               `json:"zone"`
	CredentialName string               `json:"credential_name"`
	Scope          string               `json:"scope"`
	ClusterID      string               `json:"cluster_id"`
	ClusterName    string               `json:"cluster_name"`
	Verdict        string               `json:"verdict"`
	Checks         []CustomDNSZoneCheck `json:"checks"`
}

// CustomDNSZoneVerificationResult is every declared custom zone's verdict.
type CustomDNSZoneVerificationResult struct {
	Zones []CustomDNSZoneVerification `json:"zones"`
}

// ErrDNSOverviewNotServed is returned when the platform answers 404 for a
// route of the DNS overview: the platform predates it.
var ErrDNSOverviewNotServed = errors.New("this Ankra API does not serve the DNS overview yet; update the platform")

// ErrDNSNotFound is returned for a zone, domain or record the platform
// reports as not found. The backend's detail follows the sentinel.
var ErrDNSNotFound = errors.New("not found")

// ListDNSDomains returns every zone the organisation reaches, from
// GET /api/v1/org/dns/domains.
func (c *Client) ListDNSDomains(ctx context.Context) (*DNSDomainsResult, error) {
	body, err := c.doDNSOverviewRequest(ctx, http.MethodGet, c.BaseURL+"/api/v1/org/dns/domains", nil, true)
	if err != nil {
		return nil, err
	}
	var out DNSDomainsResult
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &out, nil
}

// ListClusterDNSZoneRecords returns one page of the records in a cluster's
// generated zone. An empty cursor asks for the first page.
func (c *Client) ListClusterDNSZoneRecords(ctx context.Context, clusterID, cursor string) (*ClusterDNSZoneRecordsPage, error) {
	requestURL := fmt.Sprintf("%s/api/v1/clusters/%s/dns-zone/records", c.BaseURL, neturl.PathEscape(clusterID))
	if cursor != "" {
		requestURL += "?" + neturl.Values{"cursor": []string{cursor}}.Encode()
	}
	body, err := c.doDNSOverviewRequest(ctx, http.MethodGet, requestURL, nil, false)
	if err != nil {
		return nil, err
	}
	var out ClusterDNSZoneRecordsPage
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &out, nil
}

// ListAvuraDomains returns the domains the linked Avura tenant shared.
func (c *Client) ListAvuraDomains(ctx context.Context) (*AvuraDomainsResult, error) {
	body, err := c.doDNSOverviewRequest(ctx, http.MethodGet, c.BaseURL+"/api/v1/org/avura/domains", nil, false)
	if err != nil {
		return nil, err
	}
	var out AvuraDomainsResult
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &out, nil
}

// ListAvuraRecords returns the records in one Avura domain.
func (c *Client) ListAvuraRecords(ctx context.Context, domainID string) (*AvuraRecordsResult, error) {
	body, err := c.doDNSOverviewRequest(ctx, http.MethodGet, c.avuraRecordsURL(domainID, ""), nil, false)
	if err != nil {
		return nil, err
	}
	var out AvuraRecordsResult
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &out, nil
}

// CreateAvuraRecord adds a record to an Avura domain.
func (c *Client) CreateAvuraRecord(ctx context.Context, domainID string, input CreateAvuraRecordInput) (*AvuraRecord, error) {
	payload, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	body, err := c.doDNSOverviewRequest(ctx, http.MethodPost, c.avuraRecordsURL(domainID, ""), payload, false)
	if err != nil {
		return nil, err
	}
	var out AvuraRecord
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &out, nil
}

// UpdateAvuraRecord re-points an Avura record. A nil ttl keeps the record's
// current TTL.
func (c *Client) UpdateAvuraRecord(ctx context.Context, domainID, recordID, content string, ttl *int) (*AvuraRecord, error) {
	payload, err := json.Marshal(updateAvuraRecordRequest{Content: content, TTL: ttl})
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	body, err := c.doDNSOverviewRequest(ctx, http.MethodPatch, c.avuraRecordsURL(domainID, recordID), payload, false)
	if err != nil {
		return nil, err
	}
	var out AvuraRecord
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &out, nil
}

// DeleteAvuraRecord removes a record from an Avura domain.
func (c *Client) DeleteAvuraRecord(ctx context.Context, domainID, recordID string) error {
	_, err := c.doDNSOverviewRequest(ctx, http.MethodDelete, c.avuraRecordsURL(domainID, recordID), nil, false)
	return err
}

// VerifyOrganisationCustomDNSZones probes public DNS for every custom zone
// the organisation declares and returns each zone's verdict. It is a read:
// it never creates a record.
func (c *Client) VerifyOrganisationCustomDNSZones(ctx context.Context) (*CustomDNSZoneVerificationResult, error) {
	body, err := c.doDNSOverviewRequest(ctx, http.MethodGet,
		c.BaseURL+"/api/v1/org/custom-dns-zones/verification", nil, false)
	if err != nil {
		return nil, err
	}
	var out CustomDNSZoneVerificationResult
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &out, nil
}

func (c *Client) avuraRecordsURL(domainID, recordID string) string {
	requestURL := c.BaseURL + "/api/v1/org/avura/domains/" + neturl.PathEscape(domainID) + "/records"
	if recordID != "" {
		requestURL += "/" + neturl.PathEscape(recordID)
	}
	return requestURL
}

// doDNSOverviewRequest sends an authenticated JSON request to a DNS overview
// route. A 404 on a route that only a newer platform serves
// (isOverviewRoute), or a 404 carrying the router's own "Not Found" detail,
// is ErrDNSOverviewNotServed; any other 404 wraps ErrDNSNotFound with the
// backend's detail. Refusals the operator can act on surface the backend's
// detail verbatim.
func (c *Client) doDNSOverviewRequest(ctx context.Context, method, requestURL string, body []byte, isOverviewRoute bool) ([]byte, error) {
	var request *http.Request
	var requestError error
	if body != nil {
		request, requestError = http.NewRequestWithContext(ctx, method, requestURL, bytes.NewReader(body))
	} else {
		request, requestError = http.NewRequestWithContext(ctx, method, requestURL, nil)
	}
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Authorization", "Bearer "+c.Token)

	response, sendError := c.HTTP.Do(request)
	if sendError != nil {
		return nil, fmt.Errorf("request failed: %w", sendError)
	}
	defer closeBody(response)

	responseBody, readError := readResponseBody(response)
	if readError != nil {
		return nil, fmt.Errorf("read response: %w", readError)
	}

	detail := dnsDetailFromBody(responseBody)
	switch response.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		return responseBody, nil
	case http.StatusUnauthorized:
		return nil, ErrUnauthorized
	case http.StatusNotFound:
		if isOverviewRoute || detail == "" || detail == "Not Found" {
			return nil, ErrDNSOverviewNotServed
		}
		return nil, fmt.Errorf("%w: %s", ErrDNSNotFound, detail)
	case http.StatusForbidden:
		if denied := PermissionDeniedFromResponse(response.StatusCode, responseBody); denied != nil {
			return nil, denied
		}
		if detail != "" {
			return nil, errors.New(detail)
		}
		return nil, newUnexpectedResponseError("DNS request failed", response.StatusCode, truncateForError(responseBody, 500))
	case http.StatusServiceUnavailable:
		if detail == "" {
			detail = "the DNS provider is currently unavailable."
		}
		if retryAfter := response.Header.Get("Retry-After"); retryAfter != "" {
			if seconds, parseError := strconv.Atoi(retryAfter); parseError == nil && seconds > 0 {
				return nil, fmt.Errorf("%s Retry in %d seconds", detail, seconds)
			}
		}
		return nil, errors.New(detail)
	case http.StatusBadRequest, http.StatusConflict, http.StatusUnprocessableEntity:
		if detail != "" {
			return nil, errors.New(detail)
		}
		return nil, newUnexpectedResponseError("DNS request failed", response.StatusCode, truncateForError(responseBody, 500))
	default:
		return nil, newUnexpectedResponseError("DNS request failed", response.StatusCode, truncateForError(responseBody, 500))
	}
}
