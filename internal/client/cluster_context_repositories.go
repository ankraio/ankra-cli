package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// ClusterContextRepository is a repository Ankra AI reads when it works on
// the cluster. A nil Branch is the repository's default branch.
type ClusterContextRepository struct {
	ID        string  `json:"id" yaml:"id"`
	Provider  string  `json:"provider" yaml:"provider"`
	Owner     string  `json:"repo_owner" yaml:"repo_owner"`
	Name      string  `json:"repo_name" yaml:"repo_name"`
	Branch    *string `json:"branch" yaml:"branch"`
	Note      *string `json:"note" yaml:"note"`
	CreatedBy string  `json:"created_by" yaml:"created_by"`
	CreatedAt string  `json:"created_at" yaml:"created_at"`
	UpdatedAt string  `json:"updated_at" yaml:"updated_at"`
}

// ClusterContextRepositoryList is the cluster's tagged repositories.
type ClusterContextRepositoryList struct {
	Items []ClusterContextRepository `json:"items" yaml:"items"`
}

// AddClusterContextRepositoryRequest tags one repository on a cluster.
type AddClusterContextRepositoryRequest struct {
	Provider string  `json:"provider"`
	Owner    string  `json:"repo_owner"`
	Name     string  `json:"repo_name"`
	Branch   *string `json:"branch,omitempty"`
	Note     *string `json:"note,omitempty"`
}

// ClusterContextRepositoryChange edits a tag. A nil member stays as it is; an
// empty one is sent as null, which clears it.
type ClusterContextRepositoryChange struct {
	Branch *string
	Note   *string
}

// MarshalJSON sends only the members that change.
func (change ClusterContextRepositoryChange) MarshalJSON() ([]byte, error) {
	fields := map[string]any{}
	for name, value := range map[string]*string{"branch": change.Branch, "note": change.Note} {
		switch {
		case value == nil:
		case *value == "":
			fields[name] = nil
		default:
			fields[name] = *value
		}
	}
	return json.Marshal(fields)
}

func clusterContextRepositoriesURL(baseURL string, clusterID string) string {
	return fmt.Sprintf("%s/api/v1/org/clusters/%s/context-repos", baseURL, url.PathEscape(clusterID))
}

func clusterContextRepositoryURL(baseURL string, clusterID string, repositoryID string) string {
	return fmt.Sprintf("%s/api/v1/org/clusters/%s/context-repos/%s", baseURL, url.PathEscape(clusterID), url.PathEscape(repositoryID))
}

// ListClusterContextRepositories reads the tagged repositories. The platform
// serves it to a personal token with no scopes and no project pin, and
// refuses any narrower token with 403.
func (c *Client) ListClusterContextRepositories(ctx context.Context, clusterID string) (*ClusterContextRepositoryList, error) {
	var repositories ClusterContextRepositoryList
	if getError := c.sendJSONContext(ctx, http.MethodGet, clusterContextRepositoriesURL(c.BaseURL, clusterID), nil, &repositories); getError != nil {
		return nil, getError
	}
	return &repositories, nil
}

// AddClusterContextRepository tags a repository on the cluster.
func (c *Client) AddClusterContextRepository(ctx context.Context, clusterID string, request AddClusterContextRepositoryRequest) (*ClusterContextRepository, error) {
	var repository ClusterContextRepository
	if postError := c.sendJSONContext(ctx, http.MethodPost, clusterContextRepositoriesURL(c.BaseURL, clusterID), request, &repository); postError != nil {
		return nil, postError
	}
	return &repository, nil
}

// UpdateClusterContextRepository changes a tag's branch or note.
func (c *Client) UpdateClusterContextRepository(ctx context.Context, clusterID string, repositoryID string, change ClusterContextRepositoryChange) (*ClusterContextRepository, error) {
	var repository ClusterContextRepository
	if patchError := c.sendJSONContext(ctx, http.MethodPatch, clusterContextRepositoryURL(c.BaseURL, clusterID, repositoryID), change, &repository); patchError != nil {
		return nil, patchError
	}
	return &repository, nil
}

// RemoveClusterContextRepository removes a tag; the repository is untouched.
func (c *Client) RemoveClusterContextRepository(ctx context.Context, clusterID string, repositoryID string) error {
	return c.sendJSONContext(ctx, http.MethodDelete, clusterContextRepositoryURL(c.BaseURL, clusterID, repositoryID), nil, nil)
}
