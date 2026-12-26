package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	neturl "net/url"
)

// DeployFileImportRequest records a stack that was installed from a
// repository's deploy file as an application.
type DeployFileImportRequest struct {
	ClusterID  string                     `json:"cluster_id"`
	StackName  string                     `json:"stack_name"`
	Repository DeployFileImportRepository `json:"repository"`
	CommitSHA  string                     `json:"commit_sha"`
	DeployFile DeployFileImportFile       `json:"deploy_file"`
}

type DeployFileImportRepository struct {
	Host  string `json:"host"`
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

type DeployFileImportFile struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
	URLTemplate *string `json:"url_template"`
}

// ImportDeployFileInstall records the install.
// POST /api/v1/org/applications/imports/deploy-file
func (c *Client) ImportDeployFileInstall(ctx context.Context, request DeployFileImportRequest) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPost, "/api/v1/org/applications/imports/deploy-file", request)
}

// GetStackProfileDocument reads a stack profile as the platform sent it, with
// its publisher and who may use it.
// GET /api/v1/org/stack-profiles/{profile_id}
func (c *Client) GetStackProfileDocument(ctx context.Context, profileID string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet, "/api/v1/org/stack-profiles/"+neturl.PathEscape(profileID), nil)
}

// IsSecretSlotRefused reports that the platform refused to store a secret, so
// nothing was stored. A server error or an answer that never came is not one.
func IsSecretSlotRefused(requestError error) bool {
	var refusal *orgRouteRefusal
	return errors.Is(requestError, ErrSecretSlotNotFound) ||
		(errors.As(requestError, &refusal) && refusal.StatusCode != http.StatusInternalServerError)
}

// UnpushedWrite is a stack write the platform saved and started deploying
// while its commit to the GitOps repository did not go through. IsDeferred
// says the platform commits it by itself later.
type UnpushedWrite struct {
	Message     string
	OperationID string
	IsDeferred  bool
}

// UnpushedWriteFrom reads such a write from the refusal the platform answers
// it with, and nil from any other error.
func UnpushedWriteFrom(requestError error) *UnpushedWrite {
	var unexpected *UnexpectedResponseError
	if !errors.As(requestError, &unexpected) {
		return nil
	}
	switch unexpected.ErrorCode {
	case gitPushErrorCodeDeferred, gitPushErrorCodeFailed:
		return &UnpushedWrite{Message: unexpected.Detail, OperationID: unexpected.OperationID, IsDeferred: unexpected.ErrorCode == gitPushErrorCodeDeferred}
	default:
		return nil
	}
}

func operationIDFromBody(body []byte) string {
	var parsed struct {
		OperationID string `json:"operation_id"`
	}
	if json.Unmarshal(body, &parsed) != nil {
		return ""
	}
	return parsed.OperationID
}
