package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// GithubCredentialGitopsUsage is one cluster GitOps connection that names the
// credential.
type GithubCredentialGitopsUsage struct {
	ClusterName string `json:"cluster_name"`
	Repository  string `json:"repository"`
	Branch      string `json:"branch"`
}

// GithubCredentialUsages is what depends on a GitHub credential.
type GithubCredentialUsages struct {
	RawDocument `json:"-" yaml:"-"`

	AmbiguousCredentialName bool                          `json:"ambiguous_credential_name"`
	DependentCount          int                           `json:"dependent_count"`
	Usages                  []GithubCredentialGitopsUsage `json:"usages"`
	Applications            []struct {
		Name            string  `json:"name"`
		RepositoryOwner *string `json:"repo_owner"`
		RepositoryName  *string `json:"repo_name"`
		ClusterName     *string `json:"cluster_name"`
	} `json:"applications"`
}

// GithubCredentialActivity is one page of the GitHub App installation events
// Ankra received for a credential, newest first.
type GithubCredentialActivity struct {
	RawDocument `json:"-" yaml:"-"`

	Events []struct {
		ID         string  `json:"id"`
		EventType  string  `json:"event_type"`
		Action     *string `json:"action"`
		ReceivedAt string  `json:"received_at"`
	} `json:"events"`
	NextBeforeReceivedAt *string `json:"next_before_received_at"`
	NextBeforeID         *string `json:"next_before_id"`
}

// GithubCredentialActivityQuery pages the activity. Both Before members come
// from the previous page.
type GithubCredentialActivityQuery struct {
	Limit            int
	BeforeReceivedAt string
	BeforeID         string
}

// GithubCredentialVerification is a step by step check of the credential's
// GitHub App installation.
type GithubCredentialVerification struct {
	RawDocument `json:"-" yaml:"-"`

	Passed bool `json:"passed"`
	Cached bool `json:"cached"`
	Steps  []struct {
		Name         string  `json:"name"`
		Status       string  `json:"status"`
		ErrorMessage *string `json:"error_message"`
		LatencyMS    int     `json:"latency_ms"`
	} `json:"steps"`
}

// GithubCredentialPlannedUsage is one GitOps connection in a replacement plan
// and, when it is blocked, why.
type GithubCredentialPlannedUsage struct {
	Usage   GithubCredentialGitopsUsage `json:"usage"`
	Message *string                     `json:"message"`
}

// GithubCredentialReplacementPlan is a dry run of moving GitOps connections
// from one credential to another.
type GithubCredentialReplacementPlan struct {
	RawDocument `json:"-" yaml:"-"`

	SyncRequired   bool                           `json:"sync_required"`
	EligibleUsages []GithubCredentialPlannedUsage `json:"eligible_usages"`
	BlockedUsages  []GithubCredentialPlannedUsage `json:"blocked_usages"`
}

// GithubCredentialSync says whether a repository listing was started.
type GithubCredentialSync struct {
	Syncing bool `json:"syncing" yaml:"syncing"`
}

// GithubCredentialDeletion says when the credential was marked for deletion.
type GithubCredentialDeletion struct {
	MarkedForDeletionAt string `json:"marked_for_deletion_at" yaml:"marked_for_deletion_at"`
}

type githubCredentialReplacementPlanRequest struct {
	TargetCredentialID string `json:"target_credential_id"`
}

// GetGithubCredentialUsages lists what depends on a GitHub credential.
func (c *Client) GetGithubCredentialUsages(ctx context.Context, credentialID string) (*GithubCredentialUsages, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/credentials/github/%s/usages", c.BaseURL, url.PathEscape(credentialID))
	var usages GithubCredentialUsages
	if getError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &usages); getError != nil {
		return nil, getError
	}
	return &usages, nil
}

// ListGithubCredentialActivity lists a credential's installation events.
func (c *Client) ListGithubCredentialActivity(ctx context.Context, credentialID string, page GithubCredentialActivityQuery) (*GithubCredentialActivity, error) {
	query := url.Values{"limit": {strconv.Itoa(page.Limit)}}
	if page.BeforeReceivedAt != "" {
		query.Set("before_received_at", page.BeforeReceivedAt)
	}
	if page.BeforeID != "" {
		query.Set("before_id", page.BeforeID)
	}
	requestURL := fmt.Sprintf("%s/api/v1/org/credentials/github/%s/activity?%s", c.BaseURL, url.PathEscape(credentialID), query.Encode())
	var activity GithubCredentialActivity
	if getError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &activity); getError != nil {
		return nil, getError
	}
	return &activity, nil
}

// VerifyGithubCredential checks that the credential's installation answers.
func (c *Client) VerifyGithubCredential(ctx context.Context, credentialID string) (*GithubCredentialVerification, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/credentials/github/%s/verify", c.BaseURL, url.PathEscape(credentialID))
	var verification GithubCredentialVerification
	if getError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &verification); getError != nil {
		return nil, getError
	}
	return &verification, nil
}

// PlanGithubCredentialReplacement works out which GitOps connections could
// move to the target credential. It changes nothing.
func (c *Client) PlanGithubCredentialReplacement(ctx context.Context, credentialID string, targetCredentialID string) (*GithubCredentialReplacementPlan, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/credentials/github/%s/replacement-plan", c.BaseURL, url.PathEscape(credentialID))
	var plan GithubCredentialReplacementPlan
	if postError := c.sendJSONContext(ctx, http.MethodPost, requestURL,
		githubCredentialReplacementPlanRequest{TargetCredentialID: targetCredentialID}, &plan); postError != nil {
		return nil, postError
	}
	return &plan, nil
}

// SyncGithubCredential lists the credential's repositories again. The route
// takes the credential's name, not its id.
func (c *Client) SyncGithubCredential(ctx context.Context, credentialName string) (*GithubCredentialSync, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/credentials/github/%s/sync", c.BaseURL, url.PathEscape(credentialName))
	var started GithubCredentialSync
	if postError := c.sendJSONContext(ctx, http.MethodPost, requestURL, nil, &started); postError != nil {
		return nil, postError
	}
	return &started, nil
}

// DeleteGithubCredential marks a GitHub credential for deletion. A non-empty
// replacementCredentialID first takes over the GitOps connections that name it.
func (c *Client) DeleteGithubCredential(ctx context.Context, credentialID string, replacementCredentialID string) (*GithubCredentialDeletion, error) {
	query := url.Values{}
	if replacementCredentialID != "" {
		query.Set("replacement_credential_id", replacementCredentialID)
	}
	requestURL := fmt.Sprintf("%s/api/v1/org/credentials/github/%s?%s", c.BaseURL, url.PathEscape(credentialID), query.Encode())
	var deletion GithubCredentialDeletion
	if deleteError := c.sendJSONContext(ctx, http.MethodDelete, requestURL, nil, &deletion); deleteError != nil {
		return nil, deleteError
	}
	return &deletion, nil
}
