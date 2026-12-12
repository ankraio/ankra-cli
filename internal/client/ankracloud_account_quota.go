package client

// The Ankra Cloud account quota without naming a cluster: the limits and
// usage of the account the organisation's built-in Ankra Cloud credential
// (or a stored ankracloud credential) reaches, and the requests for higher
// limits Ankra Cloud staff decide (GET /api/v1/clusters/ankracloud/quotas,
// GET and POST /api/v1/clusters/ankracloud/quota-requests).

import (
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Quota request states the platform reports.
const (
	AnkraCloudQuotaRequestStatePending   = "pending"
	AnkraCloudQuotaRequestStateApproved  = "approved"
	AnkraCloudQuotaRequestStateDeclined  = "declined"
	AnkraCloudQuotaRequestStateWithdrawn = "withdrawn"
)

// AnkraCloudQuotaRequest is one request for higher limits and its decision.
// Limits are keyed as the account quota keys them (provider_quota_name:
// servers, cores, memory_mebibytes, storage_gibibytes, floating_ips, routers,
// private_networks), each the value asked for.
type AnkraCloudQuotaRequest struct {
	ID               string         `json:"id" yaml:"id"`
	State            string         `json:"state" yaml:"state"`
	Limits           map[string]int `json:"limits" yaml:"limits"`
	Reason           string         `json:"reason" yaml:"reason"`
	StaffReason      *string        `json:"staff_reason" yaml:"staff_reason"`
	RequestedByEmail string         `json:"requested_by_email" yaml:"requested_by_email"`
	CreatedAt        time.Time      `json:"created_at" yaml:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at" yaml:"updated_at"`
	DecidedAt        *time.Time     `json:"decided_at" yaml:"decided_at"`
}

// AnkraCloudQuotaRequestPage is one page of the account's requests, newest
// first. NextCursor is nil on the last page.
type AnkraCloudQuotaRequestPage struct {
	Items      []AnkraCloudQuotaRequest `json:"items" yaml:"items"`
	NextCursor *string                  `json:"next_cursor" yaml:"next_cursor"`
}

// CreateAnkraCloudQuotaRequest asks for each limit in Limits to be raised to
// at least the value given; a limit left out stays as it is. CredentialID
// names a stored ankracloud credential; empty means the organisation's
// built-in one.
type CreateAnkraCloudQuotaRequest struct {
	CredentialID string         `json:"credential_id,omitempty"`
	Limits       map[string]int `json:"limits"`
	Reason       string         `json:"reason"`
}

type ankraCloudQuotaRequestEnvelope struct {
	Request AnkraCloudQuotaRequest `json:"request"`
}

// The account quota routes; constants, so no argument reaches the path.
const (
	ankraCloudAccountQuotasPath        = "/api/v1/clusters/ankracloud/quotas"
	ankraCloudAccountQuotaRequestsPath = "/api/v1/clusters/ankracloud/quota-requests"
)

func (c *Client) ankraCloudAccountURL(path string, query url.Values) string {
	endpoint := c.BaseURL + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return endpoint
}

// optionalCredentialQuery names credentialID, or nothing for the built-in
// credential.
func optionalCredentialQuery(credentialID string) url.Values {
	query := url.Values{}
	if credentialID != "" {
		query.Set("credential_id", credentialID)
	}
	return query
}

// GetAnkraCloudAccountQuotas reads the limits, usage and what is left of the
// Ankra Cloud account a credential reaches: the organisation's built-in one
// when credentialID is empty.
func (c *Client) GetAnkraCloudAccountQuotas(credentialID string) (*ClusterQuotaReport, error) {
	query := optionalCredentialQuery(credentialID)
	query.Set("measurement_version", quotaMeasurementVersion)
	var report ClusterQuotaReport
	if getError := c.sendJSON(http.MethodGet, c.ankraCloudAccountURL(ankraCloudAccountQuotasPath, query), nil, &report); getError != nil {
		return nil, getError
	}
	return &report, nil
}

// ListAnkraCloudQuotaRequests answers the newest requests for higher limits
// on the account, at most limit of them (1 to 100; 0 leaves the platform's
// default).
func (c *Client) ListAnkraCloudQuotaRequests(credentialID string, limit int) (*AnkraCloudQuotaRequestPage, error) {
	query := optionalCredentialQuery(credentialID)
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	var page AnkraCloudQuotaRequestPage
	if getError := c.getJSON(c.ankraCloudAccountURL(ankraCloudAccountQuotaRequestsPath, query), &page); getError != nil {
		return nil, getError
	}
	return &page, nil
}

// CreateAnkraCloudQuotaRequestForAccount files a request for higher limits
// on the account for Ankra Cloud staff to decide, and answers it as
// recorded (normally pending).
func (c *Client) CreateAnkraCloudQuotaRequestForAccount(request CreateAnkraCloudQuotaRequest) (*AnkraCloudQuotaRequest, error) {
	var envelope ankraCloudQuotaRequestEnvelope
	if sendError := c.sendJSON(http.MethodPost, c.ankraCloudAccountURL(ankraCloudAccountQuotaRequestsPath, nil), request, &envelope); sendError != nil {
		return nil, sendError
	}
	return &envelope.Request, nil
}

// WithdrawAnkraCloudQuotaRequest withdraws a pending request for higher
// limits and answers it as recorded (withdrawn). The platform answers 409
// for a request that is no longer pending and 404 for one the account does
// not hold.
func (c *Client) WithdrawAnkraCloudQuotaRequest(credentialID string, requestID string) (*AnkraCloudQuotaRequest, error) {
	endpoint := c.ankraCloudAccountURL(ankraCloudAccountQuotaRequestsPath+"/"+url.PathEscape(requestID),
		optionalCredentialQuery(credentialID))
	var envelope ankraCloudQuotaRequestEnvelope
	if sendError := c.sendJSON(http.MethodDelete, endpoint, nil, &envelope); sendError != nil {
		return nil, sendError
	}
	return &envelope.Request, nil
}
