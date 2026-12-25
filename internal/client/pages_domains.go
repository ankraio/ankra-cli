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

// Where a hostname stands on its way to serving the site
// (PagesCustomDomain.State).
const (
	// PagesCustomDomainWaitingForDNS is a hostname a missing record holds up.
	PagesCustomDomainWaitingForDNS = "waiting_for_dns"
	// PagesCustomDomainPointsElsewhere is a hostname that resolves to
	// something other than Ankra Pages.
	PagesCustomDomainPointsElsewhere = "points_elsewhere"
	// PagesCustomDomainTaken is a hostname that serves another site.
	PagesCustomDomainTaken = "taken"
	// PagesCustomDomainGettingCertificate is a hostname with both records
	// whose certificate has not been issued yet.
	PagesCustomDomainGettingCertificate = "getting_certificate"
	// PagesCustomDomainNoCertificate is a hostname with both records whose
	// last certificate requests failed, or whose first waits for its turn.
	PagesCustomDomainNoCertificate = "no_certificate"
	// PagesCustomDomainServing is a hostname that serves the site.
	PagesCustomDomainServing = "serving"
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
	// FoundStatus is what the last check found of the record: found, missing
	// or different, or empty before a check could tell. FoundValue is what is
	// published in place of a different one.
	FoundStatus string `json:"found_status,omitempty" yaml:"found_status,omitempty"`
	FoundValue  string `json:"found_value,omitempty" yaml:"found_value,omitempty"`
}

// PagesCustomDomain is a custom hostname of a site.
type PagesCustomDomain struct {
	RawDocument `json:"-" yaml:"-"`
	Hostname    string `json:"hostname" yaml:"hostname"`
	// IsApex is a registrable domain itself (example.com), which cannot
	// carry a CNAME: its routing record is an ALIAS.
	IsApex bool   `json:"is_apex" yaml:"is_apex"`
	Status string `json:"status" yaml:"status"`
	// State is where the hostname stands (PagesCustomDomain* states); empty
	// on a platform that answers only Status.
	State string `json:"state,omitempty" yaml:"state,omitempty"`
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
	// NextCheckAt is when the platform reads the records next by itself;
	// empty when it does not.
	NextCheckAt string `json:"next_check_at,omitempty" yaml:"next_check_at,omitempty"`
	// CertificateRetryAt is when a certificate may be asked for again after
	// the last requests failed, for the reason in CertificateProblem.
	CertificateRetryAt string `json:"certificate_retry_at,omitempty" yaml:"certificate_retry_at,omitempty"`
	CertificateProblem string `json:"certificate_problem,omitempty" yaml:"certificate_problem,omitempty"`
	// IsPrimary is the hostname the visitors of the site's other addresses
	// are sent to while it serves the site; nil on a platform that cannot send
	// them on.
	IsPrimary *bool `json:"is_primary,omitempty" yaml:"is_primary,omitempty"`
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

// SetPagesPrimaryCustomDomain sends the visitors of the site's other addresses
// to the hostname, in place of one chosen before, and answers it. A hostname
// that does not serve the site is refused with PagesCodeDomainNotServing.
func (c *Client) SetPagesPrimaryCustomDomain(ctx context.Context, siteName string, hostname string) (*PagesCustomDomain, error) {
	var out PagesCustomDomain
	if requestError := c.doPagesJSON(ctx, http.MethodPut, c.pagesDomainURL(siteName, hostname)+"/primary", nil,
		&out); requestError != nil {
		return nil, pagesPrimaryDomainRouteError(requestError)
	}
	return &out, nil
}

// ClearPagesPrimaryCustomDomain stops sending the site's visitors to the
// hostname. One that is not chosen stays as it is.
func (c *Client) ClearPagesPrimaryCustomDomain(ctx context.Context, siteName string, hostname string) error {
	if requestError := c.doPagesJSON(ctx, http.MethodDelete, c.pagesDomainURL(siteName, hostname)+"/primary", nil,
		nil); requestError != nil {
		return pagesPrimaryDomainRouteError(requestError)
	}
	return nil
}

// pagesPrimaryDomainRouteError tells a platform that has custom domains and no
// route to choose the primary one from one that refused the request.
func pagesPrimaryDomainRouteError(requestError error) error {
	if statusCode, isMissing := missingPagesRoute(requestError); isMissing {
		return &PagesError{StatusCode: statusCode, Code: PagesCodePrimaryDomainUnavailable,
			Message: "Choosing the custom domain visitors land at is not available on this platform yet."}
	}
	return requestError
}

// pagesDomainsRouteError tells a platform without the custom domain routes
// from one that refused the request. It is reported as custom domains not
// being available, like a platform that has them off.
func pagesDomainsRouteError(requestError error) error {
	if statusCode, isMissing := missingPagesRoute(requestError); isMissing {
		return &PagesError{StatusCode: statusCode, Code: PagesCodeCustomDomainsUnavailable,
			Message: "Custom domains are not available on this platform yet."}
	}
	return requestError
}

// missingPagesRoute answers the status of a platform that lacks the route: 404
// without a Pages code (which reads as no Pages at all), or 405.
func missingPagesRoute(requestError error) (int, bool) {
	var unexpected *UnexpectedResponseError
	if errors.As(requestError, &unexpected) && unexpected.StatusCode == http.StatusMethodNotAllowed {
		return http.StatusMethodNotAllowed, true
	}
	return http.StatusNotFound, IsPagesError(requestError, PagesCodeNotAvailable)
}
