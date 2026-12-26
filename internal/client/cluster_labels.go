package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// ClusterLabels are the free-form labels of a cluster. Environment is the
// cluster's own setting, not a label: a dynamic cluster group reads it under
// the reserved key named in ReservedKeys.
type ClusterLabels struct {
	ClusterID    string            `json:"cluster_id" yaml:"cluster_id"`
	Labels       map[string]string `json:"labels" yaml:"labels"`
	Environment  *string           `json:"environment" yaml:"environment"`
	ReservedKeys []string          `json:"reserved_keys" yaml:"reserved_keys"`
}

// ClusterLabelsChange sets and removes labels in one write.
type ClusterLabelsChange struct {
	Set    map[string]string `json:"set,omitempty"`
	Remove []string          `json:"remove,omitempty"`
}

func clusterLabelsURL(baseURL string, clusterID string) string {
	return fmt.Sprintf("%s/api/v1/org/clusters/%s/labels", baseURL, url.PathEscape(clusterID))
}

// GetClusterLabels reads a cluster's labels.
func (c *Client) GetClusterLabels(ctx context.Context, clusterID string) (*ClusterLabels, error) {
	var labels ClusterLabels
	if getError := c.sendJSONContext(ctx, http.MethodGet, clusterLabelsURL(c.BaseURL, clusterID), nil, &labels); getError != nil {
		return nil, getError
	}
	return &labels, nil
}

// UpdateClusterLabels sets and removes labels and answers the labels after
// the change. The platform asks for clusters.write at organisation scope,
// because a label moves the cluster into or out of dynamic cluster groups.
func (c *Client) UpdateClusterLabels(ctx context.Context, clusterID string, change ClusterLabelsChange) (*ClusterLabels, error) {
	var labels ClusterLabels
	if patchError := c.sendJSONContext(ctx, http.MethodPatch, clusterLabelsURL(c.BaseURL, clusterID), change, &labels); patchError != nil {
		return nil, patchError
	}
	return &labels, nil
}
