package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// CreateApplicationRequest mirrors the platform create_application body.
//
// ImageRegistry is optional and omitted entirely when no registry is
// declared: an application created without one publishes into the
// organisation's own Ankra registry project, and an empty declaration is not
// the same as none.
//
// RepositoryProvider is the repository's host: empty for GitHub, which the
// platform assumes when the key is absent, or "bitbucket_cloud", for which
// RepositoryOwner is the Bitbucket workspace, RepositoryName the repository
// slug and RepositoryCredentialName a Bitbucket Cloud credential. It is
// omitted when empty, so a GitHub request is the body it has always been.
type CreateApplicationRequest struct {
	Name                     string                    `json:"name"`
	RepositoryProvider       string                    `json:"app_repo_provider,omitempty"`
	RepositoryCredentialName string                    `json:"app_repo_credential_name"`
	RepositoryOwner          string                    `json:"app_repo_owner"`
	RepositoryName           string                    `json:"app_repo_name"`
	RepositoryBranch         string                    `json:"app_repo_branch"`
	ImageRegistry            *ApplicationImageRegistry `json:"image_registry,omitempty"`
}

type ApplicationErrorItem struct {
	Key     string `json:"key"`
	Message string `json:"message"`
}

type ApplicationResourceError struct {
	Name   string                 `json:"name"`
	Kind   string                 `json:"kind"`
	Errors []ApplicationErrorItem `json:"errors"`
}

type CreateApplicationResponse struct {
	ID     *string                    `json:"id"`
	Errors []ApplicationResourceError `json:"errors"`
}

func (client *Client) CreateApplication(requestContext context.Context, applicationRequest CreateApplicationRequest) (*CreateApplicationResponse, error) {
	requestBody, marshalError := json.Marshal(applicationRequest)
	if marshalError != nil {
		return nil, fmt.Errorf("marshal request: %w", marshalError)
	}

	request, requestError := http.NewRequestWithContext(
		requestContext,
		http.MethodPost,
		client.BaseURL+"/api/v1/org/applications",
		bytes.NewReader(requestBody),
	)
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Authorization", "Bearer "+client.Token)
	request.Header.Set("Content-Type", "application/json")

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
		return nil, newUnexpectedResponseError(
			"create application failed",
			response.StatusCode,
			redactedBodyForError(responseBody, 500),
		)
	}

	var applicationResponse CreateApplicationResponse
	if unmarshalError := json.Unmarshal(responseBody, &applicationResponse); unmarshalError != nil {
		return nil, fmt.Errorf("parse response: %w", unmarshalError)
	}
	return &applicationResponse, nil
}
