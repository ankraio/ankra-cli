package client

import (
	"context"
	"fmt"
	"net/http"
	neturl "net/url"
)

// Credential mirrors cluster's ListCredentialResponseListItem
// from src/usecase/credentials_v2/list_credentials.py. The legacy
// `cluster_count` and `usage_count` fields the CLI used to render were
// removed in the v2 list; they are kept here only for backwards
// compatibility against older platform versions.
type Credential struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	Provider            string  `json:"provider"`
	OrganisationID      string  `json:"organisation_id"`
	System              bool    `json:"system"`
	Available           bool    `json:"available"`
	State               *string `json:"state,omitempty"`
	CreatedAt           string  `json:"created_at"`
	UpdatedAt           *string `json:"updated_at,omitempty"`
	AccountLogin        *string `json:"account_login,omitempty"`
	AccountType         *string `json:"account_type,omitempty"`
	InstallationID      *int    `json:"installation_id,omitempty"`
	RepositorySelection *string `json:"repository_selection,omitempty"`
	CoTenantCount       *int    `json:"co_tenant_count,omitempty"`
	// GitLabURL is the GitLab instance a GitLab credential reaches. Nil when
	// the platform does not say, which its listing does not today: a client
	// cannot then tell a gitlab.com credential from a self-managed one.
	GitLabURL *string `json:"gitlab_url,omitempty"`
	// Scope and AuthMethod are answered for AWS credentials only: the
	// onboarding scope the role was launched for (cost, provisioning,
	// self_managed) and whether the credential is an access-key pair or an
	// assumable role. Nil means the platform did not say, not "none".
	Scope           *string                  `json:"scope,omitempty"`
	AuthMethod      *string                  `json:"auth_method,omitempty"`
	LastSyncedAt    *string                  `json:"last_synced_at,omitempty"`
	Syncing         bool                     `json:"syncing"`
	RepositoryCount *int                     `json:"repository_count,omitempty"`
	Health          *CredentialHealthSummary `json:"health,omitempty"`

	// Legacy fields kept for old responses; preferring backend values
	// where available.
	Description  *string `json:"description,omitempty"`
	LastUsedAt   *string `json:"last_used_at,omitempty"`
	UsageCount   int     `json:"usage_count"`
	ClusterCount int     `json:"cluster_count"`
}

// CredentialHealthSummary mirrors cluster's CredentialHealthSummary
// from src/usecase/credentials_v2/_credential_health_loader.py.
type CredentialHealthSummary struct {
	State               string  `json:"state"`
	ConsecutiveFailures int     `json:"consecutive_failures"`
	LastErrorClass      *string `json:"last_error_class,omitempty"`
	NextAttemptAt       *string `json:"next_attempt_at,omitempty"`
}

type CredentialValidationResult struct {
	Valid   bool    `json:"valid"`
	Message *string `json:"message,omitempty"`
}

type CredentialDetail struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Provider       string  `json:"provider"`
	Description    *string `json:"description,omitempty"`
	CreatedAt      string  `json:"created_at"`
	OrganisationID string  `json:"organisation_id"`
	InstallationID *string `json:"installation_id,omitempty"`
	Repository     *string `json:"repository,omitempty"`
	Owner          *string `json:"owner,omitempty"`
	// Available is the platform's verdict on whether this credential can be
	// used. The route has always sent it; it was simply not read, so the
	// detail view could not say that a credential `credentials list` shows
	// as down is unusable, let alone why.
	Available bool `json:"available"`
	// SSHPublicKey is answered for an ssh-key credential only: the public
	// key line it holds, comment included.
	SSHPublicKey *string `json:"ssh_public_key,omitempty"`
	// Fingerprint is not sent by today's platform (ankra-xjadx1); it is read
	// so the platform's own value wins the day it is.
	Fingerprint *string `json:"fingerprint,omitempty"`
	// AnkraCloudAccount is answered for an Ankra Cloud credential only: the
	// Ankra Cloud account its token acts in, read live by the platform.
	// AnkraCloudAccountError says why it is missing when the platform could
	// not read it; both are absent from a platform that predates them.
	AnkraCloudAccount      *CredentialAnkraCloudAccount `json:"ankra_cloud_account,omitempty"`
	AnkraCloudAccountError *string                      `json:"ankra_cloud_account_error,omitempty"`
}

// CredentialAnkraCloudAccount is the Ankra Cloud account behind an Ankra
// Cloud credential, with the Ankra organisation it is linked to (nil when it
// is not linked to one).
type CredentialAnkraCloudAccount struct {
	ID           string                                   `json:"id"`
	Name         string                                   `json:"name"`
	Organisation *CredentialAnkraCloudAccountOrganisation `json:"organisation"`
}

// CredentialAnkraCloudAccountOrganisation is the Ankra organisation an Ankra
// Cloud account is linked to.
type CredentialAnkraCloudAccountOrganisation struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type DeleteCredentialResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// CredentialRepositorySubject is the credential the coverage answer is about,
// echoed back so a rendered report names what it inspected.
type CredentialRepositorySubject struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Provider       string  `json:"provider"`
	State          string  `json:"state"`
	Available      bool    `json:"available"`
	AccountLogin   *string `json:"account_login,omitempty"`
	AccountType    *string `json:"account_type,omitempty"`
	InstallationID *int64  `json:"installation_id,omitempty"`
	AppBacked      bool    `json:"app_backed"`
	LastSyncedAt   *string `json:"last_synced_at,omitempty"`
	Syncing        bool    `json:"syncing"`
}

// CredentialRepositoryCoverage answers which repositories a credential can
// actually reach against the ones Ankra needs from it.
//
// AccessibleRepositories is a pointer on purpose: the server sends null, not
// an empty list, when the listing could not be read. The two mean opposite
// things - "this credential reaches nothing" versus "we could not find out" -
// and the whole point of the endpoint is that the second was previously
// indistinguishable from a healthy credential (PLA-786).
type CredentialRepositoryCoverage struct {
	Credential                     CredentialRepositorySubject `json:"credential"`
	Coverage                       string                      `json:"coverage"`
	CoverageMessage                string                      `json:"coverage_message"`
	AccessibleRepositories         *[]string                   `json:"accessible_repositories"`
	AccessibleRepositoriesComplete bool                        `json:"accessible_repositories_complete"`
	AccessibleRepositoriesError    *string                     `json:"accessible_repositories_error"`
	RequiredRepositories           []string                    `json:"required_repositories"`
	RequiredRepositoriesComplete   bool                        `json:"required_repositories_complete"`
	UnreachableRepositories        []string                    `json:"unreachable_repositories"`
	UnverifiedRepositories         []string                    `json:"unverified_repositories"`
}

func (c *Client) ListCredentials(provider *string) ([]Credential, error) {
	url := c.BaseURL + "/api/v1/org/credentials"
	if provider != nil && *provider != "" {
		url = url + "?provider=" + neturl.QueryEscape(*provider)
	}
	var creds []Credential
	if err := c.getJSON(url, &creds); err != nil {
		return nil, err
	}
	return creds, nil
}

func (c *Client) GetCredential(credentialID string) (*CredentialDetail, error) {
	url := fmt.Sprintf("%s/api/v1/org/credentials/%s", c.BaseURL, neturl.PathEscape(credentialID))
	var cred CredentialDetail
	if err := c.getJSON(url, &cred); err != nil {
		return nil, err
	}
	return &cred, nil
}

// CredentialAnkraCloudAccountRead is the platform's answer to which Ankra
// Cloud account an Ankra Cloud credential is connected to, on
// credentials.read. Exactly one of Account and AccountError is set.
type CredentialAnkraCloudAccountRead struct {
	CredentialID string                       `json:"credential_id"`
	Account      *CredentialAnkraCloudAccount `json:"account"`
	AccountError *string                      `json:"account_error"`
}

// GetCredentialAnkraCloudAccount reads which Ankra Cloud account an Ankra
// Cloud credential is connected to. The route is separate from the
// credential detail because that one is gated on credentials.reveal, while
// the account is no secret and needs only credentials.read.
func (c *Client) GetCredentialAnkraCloudAccount(credentialID string) (*CredentialAnkraCloudAccountRead, error) {
	url := fmt.Sprintf("%s/api/v1/org/credentials/%s/ankra-cloud-account", c.BaseURL, neturl.PathEscape(credentialID))
	var account CredentialAnkraCloudAccountRead
	if err := c.getJSON(url, &account); err != nil {
		return nil, err
	}
	return &account, nil
}

// GetCredentialRepositories reads the credential's live repository coverage.
// The route is separate from the credential detail because that one is gated
// on credentials.reveal (it decrypts Vault material) while this names no
// secret and needs only credentials.read.
func (c *Client) GetCredentialRepositories(credentialID string) (*CredentialRepositoryCoverage, error) {
	url := fmt.Sprintf("%s/api/v1/org/credentials/%s/repositories",
		c.BaseURL, neturl.PathEscape(credentialID))
	var coverage CredentialRepositoryCoverage
	if err := c.getJSON(url, &coverage); err != nil {
		return nil, err
	}
	return &coverage, nil
}

// CredentialCallUsageCounts are the calls Ankra made to a source-control
// provider with one credential, and how many of them the provider refused for
// rate, timed out, or failed otherwise. NearLimit counts the answers that said
// the allowance was nearly spent.
type CredentialCallUsageCounts struct {
	Calls       int64 `json:"calls"`
	RateLimited int64 `json:"rate_limited"`
	Timeouts    int64 `json:"timeouts"`
	Errors      int64 `json:"errors"`
	NearLimit   int64 `json:"near_limit"`
}

// CredentialCallUsageByFeature is the calls one Ankra feature made of one kind.
type CredentialCallUsageByFeature struct {
	Feature string `json:"feature"`
	Kind    string `json:"kind"`
	CredentialCallUsageCounts
}

// CredentialCallUsageHour is one hour of the usage window.
type CredentialCallUsageHour struct {
	Hour string `json:"hour"`
	CredentialCallUsageCounts
}

// CredentialCallUsageRateLimit is what the provider's answers said about the
// credential's allowance. A nil field means the provider did not report it,
// which is not the same as zero.
type CredentialCallUsageRateLimit struct {
	Limit                   *int64 `json:"limit"`
	LowestRemainingLastHour *int64 `json:"lowest_remaining_last_hour"`
}

// CredentialCallUsage is GET /api/v1/org/credentials/{credential_id}/usage:
// how many calls Ankra made to the provider with the credential, by feature
// and by hour.
type CredentialCallUsage struct {
	CredentialID   string                         `json:"credential_id"`
	CredentialName string                         `json:"credential_name"`
	Provider       string                         `json:"provider"`
	AccountType    *string                        `json:"account_type"`
	WindowHours    int                            `json:"window_hours"`
	WindowStart    string                         `json:"window_start"`
	WindowEnd      string                         `json:"window_end"`
	Totals         CredentialCallUsageCounts      `json:"totals"`
	LastHour       CredentialCallUsageCounts      `json:"last_hour"`
	RateLimit      CredentialCallUsageRateLimit   `json:"rate_limit"`
	ByFeature      []CredentialCallUsageByFeature `json:"by_feature"`
	Hourly         []CredentialCallUsageHour      `json:"hourly"`
	Advice         *string                        `json:"advice"`
}

// GetCredentialCallUsage reads how many calls Ankra made to the provider with
// the credential over the last windowHours. A refusal carries the backend's
// detail, so a credential of another provider says why rather than a status.
func (c *Client) GetCredentialCallUsage(credentialID string, windowHours int) (*CredentialCallUsage, error) {
	url := fmt.Sprintf("%s/api/v1/org/credentials/%s/usage?window_hours=%d",
		c.BaseURL, neturl.PathEscape(credentialID), windowHours)
	var usage CredentialCallUsage
	if requestError := c.sendJSON(http.MethodGet, url, nil, &usage); requestError != nil {
		return nil, requestError
	}
	return &usage, nil
}

func (c *Client) ValidateCredentialName(name string) (*CredentialValidationResult, error) {
	url := fmt.Sprintf("%s/api/v1/org/credentials/validate?credential_name=%s", c.BaseURL, neturl.QueryEscape(name))
	var result CredentialValidationResult
	if err := c.getJSON(url, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) DeleteCredential(ctx context.Context, credentialID, organisationID string) (*DeleteCredentialResult, error) {
	url := fmt.Sprintf("%s/api/v1/org/credentials/%s?organisation_id=%s",
		c.BaseURL, neturl.PathEscape(credentialID), neturl.QueryEscape(organisationID))
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newUnexpectedResponseError("delete failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	return &DeleteCredentialResult{Success: true, Message: "Credential deleted"}, nil
}
