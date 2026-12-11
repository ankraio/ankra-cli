package client

// Quota and capacity reads for the provider accounts Ankra builds clusters on
// (ankra-ujbj6s.9): the normalised quota report and the provider's own
// capacity report of the account a stored credential reaches, and the quota
// report of the account a cluster draws on.
//
//	GET /api/v1/credentials/{provider}/{credential_id}/quotas
//	GET /api/v1/credentials/{provider}/{credential_id}/capacity
//	GET /api/v1/clusters/{provider}/{cluster_id}/quotas
//
// The platform serves the credential routes for the providers in
// QuotaProviders and the cluster route for every provider Ankra builds on;
// AWS answers that it has no quota report.

import (
	"fmt"
	"net/http"
	"net/url"
)

// quotaMeasurementVersion asks the quota and capacity routes for the shape
// that keeps a figure the provider did not report null. The older shape wrote
// 0 there, which read as nothing used.
const quotaMeasurementVersion = "1"

// QuotaProviders are the providers whose credentials the platform reads a
// quota and capacity report for, in the order the CLI lists them.
var QuotaProviders = []string{"hetzner", "ovh", "upcloud", "digitalocean", "scaleway", "proxmox", "morpheus", "azure"}

// CredentialCapacity is the provider's own capacity report for the account a
// credential reaches: one provider-named section (hetzner, ovh, upcloud,
// digitalocean, scaleway, proxmox, morpheus or azure) whose fields are that
// provider's. The CLI declares only what every report shares and prints the
// platform's document as it came.
type CredentialCapacity struct {
	RawDocument        `json:"-" yaml:"-"`
	MeasurementVersion int    `json:"measurement_version" yaml:"measurement_version"`
	Provider           string `json:"provider" yaml:"provider"`
}

// quotaMeasurementQuery is the query every quota and capacity read sends.
func quotaMeasurementQuery() string {
	return url.Values{"measurement_version": {quotaMeasurementVersion}}.Encode()
}

// GetCredentialQuotas reads the limits, usage and what is left of the
// provider account a stored credential reaches.
func (c *Client) GetCredentialQuotas(provider, credentialID string) (*ClusterQuotaReport, error) {
	var report ClusterQuotaReport
	endpoint := fmt.Sprintf("%s/api/v1/credentials/%s/%s/quotas?%s", c.BaseURL,
		url.PathEscape(provider), url.PathEscape(credentialID), quotaMeasurementQuery())
	if getError := c.sendJSON(http.MethodGet, endpoint, nil, &report); getError != nil {
		return nil, getError
	}
	return &report, nil
}

// GetCredentialCapacity reads the provider's own capacity report for the
// account a stored credential reaches.
func (c *Client) GetCredentialCapacity(provider, credentialID string) (*CredentialCapacity, error) {
	var capacity CredentialCapacity
	endpoint := fmt.Sprintf("%s/api/v1/credentials/%s/%s/capacity?%s", c.BaseURL,
		url.PathEscape(provider), url.PathEscape(credentialID), quotaMeasurementQuery())
	if getError := c.sendJSON(http.MethodGet, endpoint, nil, &capacity); getError != nil {
		return nil, getError
	}
	return &capacity, nil
}

// GetClusterQuotas reads the quota of the account a cluster Ankra built on
// provider kind draws on, through the cluster's own credential.
func (c *Client) GetClusterQuotas(kind, clusterID string) (*ClusterQuotaReport, error) {
	endpoint := c.providerClusterURL(kind, clusterID, "quotas") + "?" + quotaMeasurementQuery()
	var report ClusterQuotaReport
	if getError := c.sendJSON(http.MethodGet, endpoint, nil, &report); getError != nil {
		return nil, getError
	}
	return &report, nil
}
