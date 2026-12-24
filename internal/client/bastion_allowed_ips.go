package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	neturl "net/url"
)

// One literal path per provider, with %s for the cluster id, so the route
// census check can match each one against the cluster router. The read and
// the update share a path and differ in the method.
const (
	hetznerBastionAllowedIPsPath      = "/api/v1/clusters/hetzner/%s/bastion/allowed-ips"
	ovhBastionAllowedIPsPath          = "/api/v1/clusters/ovh/%s/bastion/allowed-ips"
	upcloudBastionAllowedIPsPath      = "/api/v1/clusters/upcloud/%s/bastion/allowed-ips"
	digitaloceanBastionAllowedIPsPath = "/api/v1/clusters/digitalocean/%s/bastion/allowed-ips"
	awsBastionAllowedIPsPath          = "/api/v1/clusters/aws/%s/bastion/allowed-ips"
	scalewayBastionAllowedIPsPath     = "/api/v1/clusters/scaleway/%s/bastion/allowed-ips"
	ankraCloudBastionAllowedIPsPath   = "/api/v1/clusters/ankracloud/%s/bastion/allowed-ips"
)

// UpdateBastionAllowedIPsRequest replaces a cluster's bastion SSH source
// policy. The list is the complete new one and is always sent, even empty,
// because the platform reads a missing member as a validation error rather
// than as "clear". A list with entries restricts the bastion to them. An
// empty list opens it to every source, unless BastionSSHRestricted is true,
// which restricts it to the platform's own egress and the private networks
// with no address of the caller's own. A nil BastionSSHRestricted stays off
// the wire, so a request that does not use it has the body it always had.
type UpdateBastionAllowedIPsRequest struct {
	BastionAllowedIPs    []string `json:"bastion_allowed_ips"`
	BastionSSHRestricted *bool    `json:"bastion_ssh_restricted,omitempty"`
}

// UpdateBastionAllowedIPsResult reports the bastion whose policy was
// written, the normalised list the platform stored and the operation that
// applies it to the bastion. BastionSSHRestricted is the stored posture; it
// is nil when the platform predates the member and did not answer it, and
// IsRestricted reads the result either way. A null OperationID means nothing
// was scheduled: the policy already matched, the cluster is stopped (it
// applies on start), or an operation already covers the bastion.
//
// -o yaml encodes this struct with yaml's default keys (nodeid,
// bastionallowedips). The yaml tag below spells the new member the same way
// and leaves it out when it was not answered, so the document an older
// platform's answer prints is the one it always printed.
type UpdateBastionAllowedIPsResult struct {
	NodeID               string   `json:"node_id"`
	Kind                 string   `json:"kind"`
	Name                 string   `json:"name"`
	BastionAllowedIPs    []string `json:"bastion_allowed_ips"`
	BastionSSHRestricted *bool    `json:"bastion_ssh_restricted,omitempty" yaml:"bastionsshrestricted,omitempty"`
	OperationID          *string  `json:"operation_id"`
}

// IsRestricted reports whether the bastion drops SSH from sources outside
// the platform's egress, the private networks and the stored list.
func (result *UpdateBastionAllowedIPsResult) IsRestricted() bool {
	return isBastionSSHRestricted(result.BastionSSHRestricted, result.BastionAllowedIPs)
}

// BastionAllowedIPsPolicy is a cluster's stored bastion SSH source policy.
// BastionSSHRestricted is nil when the platform predates the member, which
// is also how a caller tells that the platform cannot restrict a bastion
// without an address yet. Configured tells "an empty list was stored" from
// "no list was ever stored".
type BastionAllowedIPsPolicy struct {
	RawDocument          `json:"-" yaml:"-"`
	NodeID               string   `json:"node_id" yaml:"node_id"`
	Kind                 string   `json:"kind" yaml:"kind"`
	Name                 string   `json:"name" yaml:"name"`
	BastionAllowedIPs    []string `json:"bastion_allowed_ips" yaml:"bastion_allowed_ips"`
	BastionSSHRestricted *bool    `json:"bastion_ssh_restricted,omitempty" yaml:"bastion_ssh_restricted,omitempty"`
	Configured           bool     `json:"configured" yaml:"configured"`
}

// IsRestricted reports whether the bastion drops SSH from sources outside
// the platform's egress, the private networks and the stored list.
func (policy *BastionAllowedIPsPolicy) IsRestricted() bool {
	return isBastionSSHRestricted(policy.BastionSSHRestricted, policy.BastionAllowedIPs)
}

// isBastionSSHRestricted reads the platform's answer when it gave one. A
// platform that predates bastion_ssh_restricted restricts exactly when the
// list has entries, so that is the answer when the member is absent.
func isBastionSSHRestricted(answeredRestricted *bool, allowedIPs []string) bool {
	if answeredRestricted != nil {
		return *answeredRestricted
	}
	return len(allowedIPs) > 0
}

func (c *Client) GetHetznerBastionAllowedIPs(ctx context.Context, clusterID string) (*BastionAllowedIPsPolicy, error) {
	return c.getBastionAllowedIPs(ctx, hetznerBastionAllowedIPsPath, clusterID)
}

func (c *Client) GetOvhBastionAllowedIPs(ctx context.Context, clusterID string) (*BastionAllowedIPsPolicy, error) {
	return c.getBastionAllowedIPs(ctx, ovhBastionAllowedIPsPath, clusterID)
}

func (c *Client) GetUpcloudBastionAllowedIPs(ctx context.Context, clusterID string) (*BastionAllowedIPsPolicy, error) {
	return c.getBastionAllowedIPs(ctx, upcloudBastionAllowedIPsPath, clusterID)
}

func (c *Client) GetDigitaloceanBastionAllowedIPs(ctx context.Context, clusterID string) (*BastionAllowedIPsPolicy, error) {
	return c.getBastionAllowedIPs(ctx, digitaloceanBastionAllowedIPsPath, clusterID)
}

func (c *Client) GetAwsBastionAllowedIPs(ctx context.Context, clusterID string) (*BastionAllowedIPsPolicy, error) {
	return c.getBastionAllowedIPs(ctx, awsBastionAllowedIPsPath, clusterID)
}

func (c *Client) GetScalewayBastionAllowedIPs(ctx context.Context, clusterID string) (*BastionAllowedIPsPolicy, error) {
	return c.getBastionAllowedIPs(ctx, scalewayBastionAllowedIPsPath, clusterID)
}

func (c *Client) GetAnkraCloudBastionAllowedIPs(ctx context.Context, clusterID string) (*BastionAllowedIPsPolicy, error) {
	return c.getBastionAllowedIPs(ctx, ankraCloudBastionAllowedIPsPath, clusterID)
}

func (c *Client) UpdateHetznerBastionAllowedIPs(ctx context.Context, clusterID string, request UpdateBastionAllowedIPsRequest) (*UpdateBastionAllowedIPsResult, error) {
	return c.updateBastionAllowedIPs(ctx, hetznerBastionAllowedIPsPath, clusterID, request)
}

func (c *Client) UpdateOvhBastionAllowedIPs(ctx context.Context, clusterID string, request UpdateBastionAllowedIPsRequest) (*UpdateBastionAllowedIPsResult, error) {
	return c.updateBastionAllowedIPs(ctx, ovhBastionAllowedIPsPath, clusterID, request)
}

func (c *Client) UpdateUpcloudBastionAllowedIPs(ctx context.Context, clusterID string, request UpdateBastionAllowedIPsRequest) (*UpdateBastionAllowedIPsResult, error) {
	return c.updateBastionAllowedIPs(ctx, upcloudBastionAllowedIPsPath, clusterID, request)
}

func (c *Client) UpdateDigitaloceanBastionAllowedIPs(ctx context.Context, clusterID string, request UpdateBastionAllowedIPsRequest) (*UpdateBastionAllowedIPsResult, error) {
	return c.updateBastionAllowedIPs(ctx, digitaloceanBastionAllowedIPsPath, clusterID, request)
}

func (c *Client) UpdateAwsBastionAllowedIPs(ctx context.Context, clusterID string, request UpdateBastionAllowedIPsRequest) (*UpdateBastionAllowedIPsResult, error) {
	return c.updateBastionAllowedIPs(ctx, awsBastionAllowedIPsPath, clusterID, request)
}

func (c *Client) UpdateScalewayBastionAllowedIPs(ctx context.Context, clusterID string, request UpdateBastionAllowedIPsRequest) (*UpdateBastionAllowedIPsResult, error) {
	return c.updateBastionAllowedIPs(ctx, scalewayBastionAllowedIPsPath, clusterID, request)
}

func (c *Client) UpdateAnkraCloudBastionAllowedIPs(ctx context.Context, clusterID string, request UpdateBastionAllowedIPsRequest) (*UpdateBastionAllowedIPsResult, error) {
	return c.updateBastionAllowedIPs(ctx, ankraCloudBastionAllowedIPsPath, clusterID, request)
}

// getBastionAllowedIPs reads the stored policy from pathFormat. It changes
// nothing on the platform. Every answer for a bastion carries its node_id
// (the platform answers 404 or 409 when the cluster has none), so a 2xx
// without one is an answer this client does not recognise. It is an error,
// never a policy: decoded as one it would read as an open bastion on a
// platform that predates bastion_ssh_restricted.
func (c *Client) getBastionAllowedIPs(ctx context.Context, pathFormat, clusterID string) (*BastionAllowedIPsPolicy, error) {
	endpoint := c.BaseURL + fmt.Sprintf(pathFormat, neturl.PathEscape(clusterID))
	var policy BastionAllowedIPsPolicy
	if requestError := c.sendJSONContext(ctx, http.MethodGet, endpoint, nil, &policy); requestError != nil {
		return nil, requestError
	}
	if policy.NodeID == "" {
		return nil, errors.New("the platform answered the bastion SSH source policy without a bastion")
	}
	return &policy, nil
}

// updateBastionAllowedIPs PUTs the new policy to pathFormat. The platform
// validates and normalises the list (IPv4 only, no 0.0.0.0/0, at most 64
// entries) and answers a 422 naming the bad entry, which reaches the caller
// as the backend's detail. A platform older than the endpoint answers 404 or
// 405; one older than bastion_ssh_restricted ignores the member and answers
// without it. A 2xx without the bastion's node_id is an answer this client
// does not recognise, so what the platform stored is unknown and it is an
// error rather than a result that would read as a cleared allowlist.
func (c *Client) updateBastionAllowedIPs(ctx context.Context, pathFormat, clusterID string, request UpdateBastionAllowedIPsRequest) (*UpdateBastionAllowedIPsResult, error) {
	endpoint := c.BaseURL + fmt.Sprintf(pathFormat, neturl.PathEscape(clusterID))
	if request.BastionAllowedIPs == nil {
		request.BastionAllowedIPs = []string{}
	}
	var result UpdateBastionAllowedIPsResult
	if requestError := c.sendJSONContext(ctx, http.MethodPut, endpoint, request, &result); requestError != nil {
		return nil, requestError
	}
	if result.NodeID == "" {
		return nil, errors.New("the platform answered the bastion SSH allowlist update without a bastion, so what it stored is unknown")
	}
	return &result, nil
}
