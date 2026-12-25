package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
)

// The states one repository of a GitHub import can be in. A preview reports
// what an import would do; an import reports what it did, where
// GithubImportStateCreated replaces GithubImportStateReady.
const (
	GithubImportStateReady        = "ready"
	GithubImportStateCreated      = "created"
	GithubImportStateImported     = "imported"
	GithubImportStateForkRequired = "fork_required"
	GithubImportStateNotGranted   = "not_granted"
	GithubImportStateNameTaken    = "name_taken"
	GithubImportStateEmpty        = "empty"
	GithubImportStateRefused      = "refused"
)

// GithubImportSelection is one source repository to import, by its name
// under the source owner (owner/name is accepted too), and optionally the
// application name to give it.
type GithubImportSelection struct {
	Repository string `json:"repository"`
	Name       string `json:"name,omitempty"`
}

// ImportGithubRequest mirrors the platform's ImportGithubRequest. An empty
// Repositories list imports the source itself when the source is one
// repository.
type ImportGithubRequest struct {
	RepositoryCredentialName string                  `json:"app_repo_credential_name"`
	SourceURL                string                  `json:"source_url"`
	Repositories             []GithubImportSelection `json:"repositories"`
}

// GithubImportCandidate is one repository of an import: what it is upstream
// and what the import does (or did) with it. Signals is nil when the
// platform could not read the repository's files.
type GithubImportCandidate struct {
	Repository       string   `json:"repository" yaml:"repository"`
	Description      string   `json:"description" yaml:"description"`
	Language         string   `json:"language" yaml:"language"`
	DefaultBranch    string   `json:"default_branch" yaml:"default_branch"`
	WebURL           string   `json:"web_url" yaml:"web_url"`
	IsArchived       bool     `json:"is_archived" yaml:"is_archived"`
	IsFork           bool     `json:"is_fork" yaml:"is_fork"`
	IsRecommended    bool     `json:"is_recommended" yaml:"is_recommended"`
	Signals          []string `json:"signals" yaml:"signals"`
	State            string   `json:"state" yaml:"state"`
	ImportRepository string   `json:"import_repository" yaml:"import_repository"`
	ApplicationName  string   `json:"application_name" yaml:"application_name"`
	ApplicationID    *string  `json:"application_id" yaml:"application_id"`
	ForkURL          string   `json:"fork_url" yaml:"fork_url"`
	SettingsURL      string   `json:"settings_url" yaml:"settings_url"`
	Message          string   `json:"message" yaml:"message"`
}

// GithubImportResponse answers a preview or an import. Errors is set, and
// Repositories empty, when the platform refused the request for a reason
// the caller can act on.
type GithubImportResponse struct {
	RawDocument  `json:"-" yaml:"-"`
	Source       string                  `json:"source" yaml:"source"`
	Account      string                  `json:"account" yaml:"account"`
	Repositories []GithubImportCandidate `json:"repositories" yaml:"repositories"`
	IsTruncated  bool                    `json:"is_truncated" yaml:"is_truncated"`
	Errors       []ApplicationErrorItem  `json:"errors" yaml:"errors"`
}

const githubImportPath = "/api/v1/org/applications/imports/github"

// PreviewGithubImport asks what importing sourceURL through the GitHub
// credential credentialName would do, one row per source repository.
// Nothing is changed.
func (client *Client) PreviewGithubImport(requestContext context.Context, credentialName string, sourceURL string) (*GithubImportResponse, error) {
	query := neturl.Values{}
	query.Set("app_repo_credential_name", credentialName)
	query.Set("source_url", sourceURL)
	return client.sendGithubImport(requestContext, http.MethodGet,
		client.BaseURL+githubImportPath+"?"+query.Encode(), nil, "preview github import failed")
}

// ImportGithubApplications registers an application for every selected
// repository that is ready and reports the state of each, so it is called
// again after the person forks.
func (client *Client) ImportGithubApplications(requestContext context.Context, importRequest ImportGithubRequest) (*GithubImportResponse, error) {
	if importRequest.Repositories == nil {
		importRequest.Repositories = []GithubImportSelection{}
	}
	requestBody, marshalError := json.Marshal(importRequest)
	if marshalError != nil {
		return nil, fmt.Errorf("marshal request: %w", marshalError)
	}
	return client.sendGithubImport(requestContext, http.MethodPost,
		client.BaseURL+githubImportPath, bytes.NewReader(requestBody), "import github applications failed")
}

func (client *Client) sendGithubImport(requestContext context.Context, method string, requestURL string,
	body io.Reader, operation string) (*GithubImportResponse, error) {
	request, requestError := http.NewRequestWithContext(requestContext, method, requestURL, body)
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Authorization", "Bearer "+client.Token)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, sendError := client.HTTP.Do(request)
	if sendError != nil {
		return nil, fmt.Errorf("request failed: %w", sendError)
	}
	defer closeBody(response)

	responseBody, readError := readResponseBody(response)
	if readError != nil {
		return nil, fmt.Errorf("read response: %w", readError)
	}
	if response.StatusCode == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	if response.StatusCode != http.StatusOK {
		if permissionDenied := PermissionDeniedFromResponse(response.StatusCode, responseBody); permissionDenied != nil {
			return nil, permissionDenied
		}
		return nil, newUnexpectedResponseError(operation, response.StatusCode, redactedBodyForError(responseBody, 500))
	}

	var importResponse GithubImportResponse
	if unmarshalError := json.Unmarshal(responseBody, &importResponse); unmarshalError != nil {
		return nil, fmt.Errorf("parse response: %w", unmarshalError)
	}
	importResponse.keepRawJSON(responseBody)
	if importResponse.Repositories == nil {
		importResponse.Repositories = []GithubImportCandidate{}
	}
	return &importResponse, nil
}
