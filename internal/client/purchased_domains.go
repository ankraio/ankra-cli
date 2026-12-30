package client

// The domains an organisation buys through Ankra, and the landing page they
// show. Every answer is returned as the platform sent it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	neturl "net/url"
)

const (
	domainSearchPath          = "/api/v1/org/domains/search"
	domainAvailabilityPath    = "/api/v1/org/domains/availability"
	domainPurchasePath        = "/api/v1/org/domains/purchase"
	domainPurchasesPath       = "/api/v1/org/domains/purchases"
	organisationDomainsPrefix = "/api/v1/org/domains/"
	domainPurchasesPrefix     = "/api/v1/org/domains/purchases/"
	domainLandingPagePath     = "/api/v1/org/domains/landing-page"
	domainLandingPageLogoPath = "/api/v1/org/domains/landing-page/logo"
)

// DomainRegistrant is who a domain is registered to. IdentificationNumber is
// personal data: it is sent with the purchase and printed nowhere.
type DomainRegistrant struct {
	Name                 string `json:"name"`
	Organisation         string `json:"organisation,omitempty"`
	Email                string `json:"email"`
	Phone                string `json:"phone"`
	Street               string `json:"street"`
	City                 string `json:"city"`
	PostalCode           string `json:"postal_code"`
	CountryCode          string `json:"country_code"`
	IdentificationNumber string `json:"identification_number,omitempty"`
}

// DomainPurchaseRequest buys a domain with the organisation's money.
type DomainPurchaseRequest struct {
	Name                        string           `json:"name"`
	Years                       int              `json:"years"`
	Registrant                  DomainRegistrant `json:"registrant"`
	AcceptRegistrationAgreement bool             `json:"accept_registration_agreement"`
	UseAsAnkraDomain            bool             `json:"use_as_ankra_domain"`
}

// DomainPurchaseOutcomeUnknownError is a purchase whose answer never came, so
// the domain may have been bought.
type DomainPurchaseOutcomeUnknownError struct {
	Name  string
	cause error
}

func (unknown *DomainPurchaseOutcomeUnknownError) Error() string {
	return fmt.Sprintf("no answer came back about buying %s, so it may have been bought: %v", unknown.Name, unknown.cause)
}

func (unknown *DomainPurchaseOutcomeUnknownError) Unwrap() error { return unknown.cause }

// SearchDomainNames answers the names a query can be bought as.
// GET /api/v1/org/domains/search
func (c *Client) SearchDomainNames(ctx context.Context, query string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet, pathWithQuery(domainSearchPath, neturl.Values{"query": {query}}), nil)
}

// CheckDomainName answers whether one name can be bought, and its price.
// GET /api/v1/org/domains/availability
func (c *Client) CheckDomainName(ctx context.Context, name string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet, pathWithQuery(domainAvailabilityPath, neturl.Values{"name": {name}}), nil)
}

// ListPurchasedDomains answers the domains the organisation bought.
// GET /api/v1/org/domains/purchases
func (c *Client) ListPurchasedDomains(ctx context.Context) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet, domainPurchasesPath, nil)
}

// PurchaseDomain buys a domain. It sends the request once: the platform gives
// every request its own idempotency key, so a second one could buy twice. An
// answer that is not a clear refusal is a DomainPurchaseOutcomeUnknownError.
// POST /api/v1/org/domains/purchase
func (c *Client) PurchaseDomain(ctx context.Context, request DomainPurchaseRequest) (json.RawMessage, error) {
	var document json.RawMessage
	sendError := c.sendJSONSlow(ctx, http.MethodPost, c.BaseURL+domainPurchasePath, request, &document)
	if sendError != nil && isDomainPurchaseRefusal(sendError) {
		return nil, sendError
	}
	if sendError == nil {
		var answer struct {
			Purchase struct {
				Name string `json:"name"`
			} `json:"purchase"`
		}
		if json.Unmarshal(document, &answer) == nil && answer.Purchase.Name != "" {
			return document, nil
		}
		sendError = errors.New("the answer does not say what was bought")
	}
	return nil, &DomainPurchaseOutcomeUnknownError{Name: request.Name, cause: sendError}
}

func isDomainPurchaseRefusal(sendError error) bool {
	if errors.Is(sendError, ErrUnauthorized) {
		return true
	}
	var denied *PermissionDeniedError
	var restricted *BillingRestrictedError
	if errors.As(sendError, &denied) || errors.As(sendError, &restricted) {
		return true
	}
	var answer *UnexpectedResponseError
	if !errors.As(sendError, &answer) {
		return false
	}
	isStatedUnavailable := answer.StatusCode == http.StatusServiceUnavailable && answer.Detail != ""
	return isStatedUnavailable || (answer.StatusCode < http.StatusInternalServerError && answer.StatusCode != http.StatusRequestTimeout)
}

// UpdatePurchasedDomain changes the landing page of one domain. A member that
// is left out keeps its value, and a null one goes back to the default.
// PATCH /api/v1/org/domains/purchases/{purchase_id}
func (c *Client) UpdatePurchasedDomain(ctx context.Context, purchaseID string, change map[string]any) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPatch, domainPurchasesPrefix+neturl.PathEscape(purchaseID), change)
}

// ResendDomainVerificationEmail sends the registrant's verification email
// again. domainID is the purchase's cloud_domain_id.
// POST /api/v1/org/domains/{domain_id}/verification-email
func (c *Client) ResendDomainVerificationEmail(ctx context.Context, domainID string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPost, organisationDomainsPrefix+neturl.PathEscape(domainID)+"/verification-email", nil)
}

// GetDomainLandingPage answers what the organisation's domains show.
// GET /api/v1/org/domains/landing-page
func (c *Client) GetDomainLandingPage(ctx context.Context) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet, domainLandingPagePath, nil)
}

// SetDomainLandingPage replaces every setting but the logo.
// PUT /api/v1/org/domains/landing-page
func (c *Client) SetDomainLandingPage(ctx context.Context, settings json.RawMessage) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPut, domainLandingPagePath, settings)
}

// PreviewDomainLandingPage answers a short-lived page that shows a domain's
// landing page with settings, or with the stored ones when settings is nil.
// POST /api/v1/org/domains/landing-page/preview
func (c *Client) PreviewDomainLandingPage(ctx context.Context, purchaseID string, settings json.RawMessage) (json.RawMessage, error) {
	body := map[string]any{"purchase_id": purchaseID}
	if settings != nil {
		body["settings"] = settings
	}
	return c.requestDocument(ctx, http.MethodPost, domainLandingPagePath+"/preview", body)
}

// GetDomainLandingLogo answers the bytes of the stored logo.
// GET /api/v1/org/domains/landing-page/logo
func (c *Client) GetDomainLandingLogo(ctx context.Context) ([]byte, error) {
	return c.getAccepting(ctx, c.BaseURL+domainLandingPageLogoPath, "image/*")
}

// SetDomainLandingLogo stores image as the logo.
// PUT /api/v1/org/domains/landing-page/logo
func (c *Client) SetDomainLandingLogo(ctx context.Context, contentType string, image []byte) (json.RawMessage, error) {
	request, requestError := http.NewRequestWithContext(ctx, http.MethodPut, c.BaseURL+domainLandingPageLogoPath, bytes.NewReader(image))
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Content-Type", contentType)
	document, sendError := c.sendAuthenticated(c.HTTP, request)
	return json.RawMessage(document), sendError
}

// DeleteDomainLandingLogo removes the logo.
// DELETE /api/v1/org/domains/landing-page/logo
func (c *Client) DeleteDomainLandingLogo(ctx context.Context) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodDelete, domainLandingPageLogoPath, nil)
}
