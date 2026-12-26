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

// IsGitPushDeferred says whether a refused write is one the platform saved and
// deployed, with only its commit to the GitOps repository still to come.
func IsGitPushDeferred(requestError error) bool {
	var unexpected *UnexpectedResponseError
	return errors.As(requestError, &unexpected) && unexpected.ErrorCode == gitPushErrorCodeDeferred
}
