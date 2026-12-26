package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// OrganisationSSOConnection is how the organisation's members sign in through
// their identity provider. The platform never answers the client secret.
type OrganisationSSOConnection struct {
	ID                    string   `json:"id"`
	Strategy              string   `json:"strategy"`
	Issuer                string   `json:"issuer"`
	ClientID              string   `json:"client_id"`
	IsEnabled             bool     `json:"is_enabled"`
	Enforcement           string   `json:"enforcement"`
	JITEnabled            bool     `json:"jit_enabled"`
	JITDefaultRole        string   `json:"jit_default_role"`
	ReverifyIntervalHours int      `json:"reverify_interval_hours"`
	BreakGlassUserIDs     []string `json:"break_glass_user_ids"`
	LastLoginAt           *string  `json:"last_login_at"`
}

// OrganisationSSODomain is an email domain the organisation claimed, with the
// TXT record that proves it.
type OrganisationSSODomain struct {
	ID                      string  `json:"id"`
	Domain                  string  `json:"domain"`
	IsVerified              bool    `json:"is_verified"`
	VerifiedAt              *string `json:"verified_at"`
	LastCheckedAt           *string `json:"last_checked_at"`
	VerificationRecordName  string  `json:"verification_record_name"`
	VerificationRecordValue string  `json:"verification_record_value"`
}

// OrganisationSSOGroupMapping gives the members of an identity provider group
// a role.
type OrganisationSSOGroupMapping struct {
	ID    string `json:"id,omitempty"`
	Group string `json:"group"`
	Role  string `json:"role"`
}

// OrganisationSSO is the organisation's single sign-on settings. Connection is
// nil while none is configured.
type OrganisationSSO struct {
	RawDocument
	Connection           *OrganisationSSOConnection    `json:"connection"`
	Domains              []OrganisationSSODomain       `json:"domains"`
	GroupMappings        []OrganisationSSOGroupMapping `json:"group_mappings"`
	GovernedMemberCount  int                           `json:"governed_member_count"`
	SuspendedMemberCount int                           `json:"suspended_member_count"`
	IsAvailable          bool                          `json:"is_available"`
	RedirectURI          string                        `json:"redirect_uri"`
	SignInURL            *string                       `json:"sign_in_url"`
}

// ConfigureOrganisationSSORequest creates the connection or rotates its
// secret. ClientSecret is required on the first save.
type ConfigureOrganisationSSORequest struct {
	Issuer       string `json:"issuer"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
}

// OrganisationSSOPolicyChange holds the members of the policy to change; what
// is left out keeps its value.
type OrganisationSSOPolicyChange struct {
	IsEnabled             *bool     `json:"is_enabled,omitempty"`
	Enforcement           *string   `json:"enforcement,omitempty"`
	JITEnabled            *bool     `json:"jit_enabled,omitempty"`
	JITDefaultRole        *string   `json:"jit_default_role,omitempty"`
	ReverifyIntervalHours *int      `json:"reverify_interval_hours,omitempty"`
	BreakGlassUserIDs     *[]string `json:"break_glass_user_ids,omitempty"`
}

// OrganisationSSODeletion is the platform's answer to a deleted connection.
// Success is nil when the answer does not say.
type OrganisationSSODeletion struct {
	Success *bool  `json:"success"`
	Message string `json:"message"`
}

func (c *Client) organisationSSOURL(organisationID string, suffix string) string {
	return fmt.Sprintf("%s/api/v1/org/organisation/%s/sso", c.BaseURL, url.PathEscape(organisationID)) + suffix
}

func (c *Client) organisationSSO(ctx context.Context, method string, target string, body any) (*OrganisationSSO, error) {
	var settings OrganisationSSO
	if requestError := c.sendJSONContext(ctx, method, target, body, &settings); requestError != nil {
		return nil, requestError
	}
	return &settings, nil
}

// GetOrganisationSSO reads the single sign-on settings.
func (c *Client) GetOrganisationSSO(ctx context.Context, organisationID string) (*OrganisationSSO, error) {
	return c.organisationSSO(ctx, http.MethodGet, c.organisationSSOURL(organisationID, ""), nil)
}

// ConfigureOrganisationSSO creates the connection or rotates its secret. The
// platform refuses a token that changes the issuer or the client id.
func (c *Client) ConfigureOrganisationSSO(ctx context.Context, organisationID string, request ConfigureOrganisationSSORequest) (*OrganisationSSO, error) {
	return c.organisationSSO(ctx, http.MethodPut, c.organisationSSOURL(organisationID, ""), request)
}

// UpdateOrganisationSSOPolicy changes who has to sign in through the provider
// and how members are added.
func (c *Client) UpdateOrganisationSSOPolicy(ctx context.Context, organisationID string, change OrganisationSSOPolicyChange) (*OrganisationSSO, error) {
	return c.organisationSSO(ctx, http.MethodPatch, c.organisationSSOURL(organisationID, ""), change)
}

// DeleteOrganisationSSO removes the connection.
func (c *Client) DeleteOrganisationSSO(ctx context.Context, organisationID string) (*OrganisationSSODeletion, error) {
	var deletion OrganisationSSODeletion
	if deleteError := c.sendJSONContext(ctx, http.MethodDelete, c.organisationSSOURL(organisationID, ""), nil, &deletion); deleteError != nil {
		return nil, deleteError
	}
	return &deletion, nil
}

// AddOrganisationSSODomain claims an email domain.
func (c *Client) AddOrganisationSSODomain(ctx context.Context, organisationID string, domain string) (*OrganisationSSO, error) {
	return c.organisationSSO(ctx, http.MethodPost, c.organisationSSOURL(organisationID, "/domains"), map[string]string{"domain": domain})
}

// VerifyOrganisationSSODomain checks the TXT record of a claimed domain.
func (c *Client) VerifyOrganisationSSODomain(ctx context.Context, organisationID string, domainID string) (*OrganisationSSO, error) {
	return c.organisationSSO(ctx, http.MethodPost, c.organisationSSOURL(organisationID, "/domains/"+url.PathEscape(domainID)+"/verify"), nil)
}

// RemoveOrganisationSSODomain gives a claimed domain up.
func (c *Client) RemoveOrganisationSSODomain(ctx context.Context, organisationID string, domainID string) (*OrganisationSSO, error) {
	return c.organisationSSO(ctx, http.MethodDelete, c.organisationSSOURL(organisationID, "/domains/"+url.PathEscape(domainID)), nil)
}

// SetOrganisationSSOGroupMappings replaces every group mapping.
func (c *Client) SetOrganisationSSOGroupMappings(ctx context.Context, organisationID string, mappings []OrganisationSSOGroupMapping) (*OrganisationSSO, error) {
	return c.organisationSSO(ctx, http.MethodPut, c.organisationSSOURL(organisationID, "/group-mappings"), map[string]any{"mappings": mappings})
}
