package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// ClusterGroup is a set of clusters that a role assignment can be scoped to:
// a static group lists its clusters, a dynamic group selects them by label.
type ClusterGroup struct {
	ID             string            `json:"id" yaml:"id"`
	Name           string            `json:"name" yaml:"name"`
	Slug           string            `json:"slug" yaml:"slug"`
	Description    string            `json:"description" yaml:"description"`
	MembershipMode string            `json:"membership_mode" yaml:"membership_mode"`
	Selector       map[string]string `json:"selector,omitempty" yaml:"selector,omitempty"`
	CreatedAt      string            `json:"created_at" yaml:"created_at"`
}

// ClusterGroupList is the organisation's cluster groups.
type ClusterGroupList struct {
	Groups []ClusterGroup `json:"groups" yaml:"groups"`
}

// CreateClusterGroupRequest creates a group. A dynamic group needs a
// Selector; a static group takes none and starts empty.
type CreateClusterGroupRequest struct {
	Name           string            `json:"name"`
	Slug           string            `json:"slug"`
	Description    string            `json:"description,omitempty"`
	MembershipMode string            `json:"membership_mode"`
	Selector       map[string]string `json:"selector,omitempty"`
}

// ClusterGroupMembership is the clusters a group holds now.
type ClusterGroupMembership struct {
	ClusterIDs []string `json:"cluster_ids" yaml:"cluster_ids"`
}

type clusterGroupMembersRequest struct {
	ClusterIDs []string `json:"cluster_ids"`
}

type clusterGroupSelectorRequest struct {
	Selector map[string]string `json:"selector"`
}

func clusterGroupsURL(baseURL string) string {
	return baseURL + "/api/v1/org/organisation/cluster-groups"
}

// ListClusterGroups lists the organisation's cluster groups.
func (c *Client) ListClusterGroups(ctx context.Context) (*ClusterGroupList, error) {
	var groups ClusterGroupList
	if getError := c.sendJSONContext(ctx, http.MethodGet, clusterGroupsURL(c.BaseURL), nil, &groups); getError != nil {
		return nil, getError
	}
	return &groups, nil
}

// CreateClusterGroup creates a cluster group.
func (c *Client) CreateClusterGroup(ctx context.Context, request CreateClusterGroupRequest) (*ClusterGroup, error) {
	var group ClusterGroup
	if postError := c.sendJSONContext(ctx, http.MethodPost, clusterGroupsURL(c.BaseURL), request, &group); postError != nil {
		return nil, postError
	}
	return &group, nil
}

// DeleteClusterGroup deletes a group and the role assignments scoped to it.
func (c *Client) DeleteClusterGroup(ctx context.Context, groupID string) error {
	requestURL := fmt.Sprintf("%s/api/v1/org/organisation/cluster-groups/%s", c.BaseURL, url.PathEscape(groupID))
	return c.sendJSONContext(ctx, http.MethodDelete, requestURL, nil, nil)
}

// SetClusterGroupMembers replaces the clusters of a static group.
func (c *Client) SetClusterGroupMembers(ctx context.Context, groupID string, clusterIDs []string) error {
	requestURL := fmt.Sprintf("%s/api/v1/org/organisation/cluster-groups/%s/members", c.BaseURL, url.PathEscape(groupID))
	return c.sendJSONContext(ctx, http.MethodPut, requestURL, clusterGroupMembersRequest{ClusterIDs: clusterIDs}, nil)
}

// SetClusterGroupSelector makes a group dynamic with this label selector.
func (c *Client) SetClusterGroupSelector(ctx context.Context, groupID string, selector map[string]string) error {
	requestURL := fmt.Sprintf("%s/api/v1/org/organisation/cluster-groups/%s/selector", c.BaseURL, url.PathEscape(groupID))
	return c.sendJSONContext(ctx, http.MethodPut, requestURL, clusterGroupSelectorRequest{Selector: selector}, nil)
}

// GetClusterGroupMembership reads the clusters a group holds now. The
// platform serves it to a personal token with no scopes and no project pin,
// and refuses any narrower token with 403.
func (c *Client) GetClusterGroupMembership(ctx context.Context, groupID string) (*ClusterGroupMembership, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/organisation/cluster-groups/%s/membership", c.BaseURL, url.PathEscape(groupID))
	var membership ClusterGroupMembership
	if getError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &membership); getError != nil {
		return nil, getError
	}
	return &membership, nil
}
