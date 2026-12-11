package client

import (
	"context"
	"net/http"
	"net/url"
)

// NodeGroupNewNodeSettingsRequest is the body of a write to the settings a
// node group's new servers are built with (PUT .../node-groups/<group>/
// host-config). A nil member is left as it is; a present empty value clears
// the setting: "" removes the CPU pool pin, 0 gives new servers their plan's
// included disk and "" the zone's default disk tier.
type NodeGroupNewNodeSettingsRequest struct {
	CPUPool       *string `json:"cpu_pool,omitempty"`
	DiskGibibytes *int    `json:"disk_gibibytes,omitempty"`
	DiskTier      *string `json:"disk_tier,omitempty"`
}

// NodeGroupNewNodeSettingsResult is the platform's answer: the settings the
// group's new servers now get, whether or not this write named them, and how
// many existing workers keep what they were created with. DiskGibibytes,
// DiskTier and CPUPool are empty for a setting the group does not choose.
type NodeGroupNewNodeSettingsResult struct {
	RawDocument     `json:"-" yaml:"-"`
	GroupName       string `json:"group_name"`
	CPUPool         string `json:"cpu_pool,omitempty"`
	DiskGibibytes   int    `json:"disk_gibibytes,omitempty"`
	DiskTier        string `json:"disk_tier,omitempty"`
	SwapGibibytes   int    `json:"swap_gibibytes"`
	SwapBehavior    string `json:"swap_behavior,omitempty"`
	ExistingWorkers int    `json:"existing_workers"`
	Message         string `json:"message"`
}

// UpdateNodeGroupNewNodeSettings changes the CPU pool and root disk the
// servers node group groupName creates from now on are built with, on a
// cluster of the given kind. Only Ankra Cloud serves these settings; the
// route exists on every kind and refuses them elsewhere. The platform writes
// the group's definitions and answers: no server is changed or replaced.
func (c *Client) UpdateNodeGroupNewNodeSettings(ctx context.Context, kind, clusterID, groupName string,
	request NodeGroupNewNodeSettingsRequest) (*NodeGroupNewNodeSettingsResult, error) {
	endpoint := c.providerClusterURL(kind, clusterID, "node-groups") + "/" + url.PathEscape(groupName) + "/host-config"
	var result NodeGroupNewNodeSettingsResult
	if sendError := c.sendJSONContext(ctx, http.MethodPut, endpoint, request, &result); sendError != nil {
		return nil, sendError
	}
	return &result, nil
}
