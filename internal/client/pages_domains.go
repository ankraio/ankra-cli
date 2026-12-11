package client

import (
	"context"
	"errors"
	"net/http"
	neturl "net/url"
)

// Custom domains of Ankra Pages sites (ankra-pwj130.22): a site answers at
// hostnames its organisation proved it controls, beside
// <site>.<pages domain>. A hostname is claimed pending; verifying looks up
// its ownership TXT record and its routing record together and, when both
// are there, attaches it. The platform never checks a pending hostname by
// itself: only a verification does.

// Custom domain statuses (PagesCustomDomain.Status).
const (
	// PagesCustomDomainPending is a hostname whose records were not found
	// yet: it serves nothing.
	PagesCustomDomainPending = "pending"
	// PagesCustomDomainVerified is a hostname that serves the site.
	PagesCustomDomainVerified = "verified"
)

// What a custom domain's DNS record is for (PagesCustomDomainRecord.Purpose).
const (
	// PagesDomainRecordOwnership is the TXT record at
	// _ankra-pages.<hostname> that proves the organisation controls it.
	PagesDomainRecordOwnership = "ownership"
	// PagesDomainRecordRouting is the CNAME (ALIAS for an apex domain) that
	// sends the hostname to the site.
	PagesDomainRecordRouting = "routing"
)

// PagesCustomDomainRecord is one DNS record the organisation publishes for a
// hostname.
type PagesCustomDomainRecord struct {
	// Type is TXT, CNAME or ALIAS.
	Type    string `json:"type" yaml:"type"`
	Name    string `json:"name" yaml:"name"`
	Value   string `json:"value" yaml:"value"`
	Purpose string `json:"purpose" yaml:"purpose"`
}

// PagesCustomDomain is a custom hostname of a site.
type PagesCustomDomain struct {
	RawDocument `json:"-" yaml:"-"`
	Hostname    string `json:"hostname" yaml:"hostname"`
	// IsApex is a registrable domain itself (example.com), which cannot
	// carry a CNAME: its routing record is an ALIAS.
	IsApex bool   `json:"is_apex" yaml:"is_apex"`
	Status string `json:"status" yaml:"status"`
	// URL is the address the hostname serves the site's production alias
	// at once it is verified.
	URL string `json:"url" yaml:"url"`
	// DNSRecords is the records to publish: the ownership TXT record, and
	// the routing record when the platform has a Pages domain configured.
	DNSRecords       []PagesCustomDomainRecord `json:"dns_records" yaml:"dns_records"`
	CreatedAt        string                    `json:"created_at" yaml:"created_at"`
	VerifiedAt       string                    `json:"verified_at,omitempty" yaml:"verified_at,omitempty"`
	LastCheckedAt    string                    `json:"last_checked_at,omitempty" yaml:"last_checked_at,omitempty"`
	LastCheckMessage string                    `json:"last_check_message,omitempty" yaml:"last_check_message,omitempty"`
}

// Record answers the hostname's record for the purpose and whether it has
// one.
func (domain PagesCustomDomain) Record(purpose string) (PagesCustomDomainRecord, bool) {
	for _, record := range domain.DNSRecords {
		if record.Purpose == purpose {
			return record, true
		}
	}
	return PagesCustomDomainRecord{}, false
}

// PagesCustomDomainList is a site's custom hostnames, by name.
type PagesCustomDomainList struct {
	RawDocument `json:"-" yaml:"-"`
	Items       []PagesCustomDomain `json:"items" yaml:"items"`
	// Enabled says whether the platform has custom domains switched on, so
	// hostnames can be added and verified; listing and removing always
	// work. Nil on a platform that does not say.
	Enabled *bool `json:"enabled,omitempty" yaml:"enabled,omitempty"`
}

func (c *Client) pagesDomainsURL(siteName string) string {
	return c.pagesSiteURL(siteName) + "/domains"
}

func (c *Client) pagesDomainURL(siteName string, hostname string) string {
	return c.pagesDomainsURL(siteName) + "/" + neturl.PathEscape(hostname)
}

// ListPagesCustomDomains answers the site's custom hostnames.
func (c *Client) ListPagesCustomDomains(ctx context.Context, siteName string) (*PagesCustomDomainList, error) {
	var out PagesCustomDomainList
	if requestError := c.doPagesJSON(ctx, http.MethodGet, c.pagesDomainsURL(siteName), nil, &out); requestError != nil {
		return nil, pagesDomainsRouteError(requestError)
	}
	return &out, nil
}

// AddPagesCustomDomain claims the hostname for the site, pending until it is
// verified, and answers the records that verify it. The hostname goes as
// given: the platform takes ASCII labels only, an internationalised name in
// its xn-- form.
func (c *Client) AddPagesCustomDomain(ctx context.Context, siteName string, hostname string) (*PagesCustomDomain, error) {
	var out PagesCustomDomain
	if requestError := c.doPagesJSON(ctx, http.MethodPost, c.pagesDomainsURL(siteName),
		map[string]string{"hostname": hostname}, &out); requestError != nil {
		return nil, unknownOutcome(pagesDomainsRouteError(requestError), "add "+hostname+" to site "+siteName,
			"ankra pages domains list "+siteName, "be refused as already claimed")
	}
	return &out, nil
}

// VerifyPagesCustomDomain looks up the hostname's records and, when every one
// is there, attaches it to the site. A record that is missing is a PagesError
// with PagesCodeDomainNotVerified and PagesError.Missing; the hostname stays
// pending. Verifying a verified hostname answers it as it is.
func (c *Client) VerifyPagesCustomDomain(ctx context.Context, siteName string, hostname string) (*PagesCustomDomain, error) {
	var out PagesCustomDomain
	if requestError := c.doPagesJSON(ctx, http.MethodPost, c.pagesDomainURL(siteName, hostname)+"/verify", nil,
		&out); requestError != nil {
		return nil, pagesDomainsRouteError(requestError)
	}
	return &out, nil
}

// RemovePagesCustomDomain drops the site's claim of the hostname; a verified
// one stops serving the site.
func (c *Client) RemovePagesCustomDomain(ctx context.Context, siteName string, hostname string) error {
	if requestError := c.doPagesJSON(ctx, http.MethodDelete, c.pagesDomainURL(siteName, hostname), nil,
		nil); requestError != nil {
		return pagesDomainsRouteError(requestError)
	}
	return nil
}

// pagesDomainsRouteError tells a platform without the custom domain routes
// from one that refused the request: such a platform answers 404 without a
// Pages code (which reads as no Pages at all) or 405. Both are reported as
// custom domains not being available, like a platform that has them off.
func pagesDomainsRouteError(requestError error) error {
	var unexpected *UnexpectedResponseError
	isMethodNotAllowed := errors.As(requestError, &unexpected) && unexpected.StatusCode == http.StatusMethodNotAllowed
	if IsPagesError(requestError, PagesCodeNotAvailable) || isMethodNotAllowed {
		statusCode := http.StatusNotFound
		if isMethodNotAllowed {
			statusCode = http.StatusMethodNotAllowed
		}
		return &PagesError{StatusCode: statusCode, Code: PagesCodeCustomDomainsUnavailable,
			Message: "Custom domains are not available on this platform yet."}
	}
	return requestError
}
