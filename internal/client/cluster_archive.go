package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// ClusterArchive says when a cluster was archived; ArchivedAt is nil once it
// is restored.
type ClusterArchive struct {
	ArchivedAt *string `json:"archived_at" yaml:"archived_at"`
}

type clusterArchiveRequest struct {
	Archived bool `json:"archived"`
}

// SetClusterArchived archives a cluster out of the default cluster lists, or
// restores it (PATCH /api/v1/org/clusters/imported/{cluster_id}/archive).
func (c *Client) SetClusterArchived(ctx context.Context, clusterID string, archived bool) (*ClusterArchive, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/archive", c.BaseURL, url.PathEscape(clusterID))
	var archive ClusterArchive
	if patchError := c.sendJSONContext(ctx, http.MethodPatch, requestURL, clusterArchiveRequest{Archived: archived}, &archive); patchError != nil {
		return nil, patchError
	}
	return &archive, nil
}
