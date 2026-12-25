package client

import (
	"context"
	"net/http"
	"net/url"
)

// ProxmoxLoadBalancerHost is a Proxmox VE node that runs HAProxy for the
// estate's ingress, and the public IPv4 address it answers on.
type ProxmoxLoadBalancerHost struct {
	Node     string `json:"node"`
	PublicIP string `json:"public_ip"`
}

// ProxmoxLoadBalancerPoolEntry is one public IPv4 address a cluster's
// ingress can be given: attached on a load balancer host (attach "host",
// with node) or on the cluster's bastion (attach "bastion", with gateway).
// Prefix 0 leaves the platform's default of 32.
type ProxmoxLoadBalancerPoolEntry struct {
	IP         string `json:"ip"`
	Prefix     int    `json:"prefix,omitempty"`
	Gateway    string `json:"gateway,omitempty"`
	Attach     string `json:"attach"`
	Node       string `json:"node,omitempty"`
	VirtualMAC string `json:"virtual_mac,omitempty"`
}

// ProxmoxLoadBalancer is the estate ingress load balancer settings a Proxmox
// VE credential stores.
type ProxmoxLoadBalancer struct {
	Enabled bool                           `json:"enabled"`
	Hosts   []ProxmoxLoadBalancerHost      `json:"hosts"`
	IPPool  []ProxmoxLoadBalancerPoolEntry `json:"ip_pool"`
}

// ProxmoxLoadBalancerAllocation is the address one cluster of the estate
// holds, and how far the reconciler got with it.
type ProxmoxLoadBalancerAllocation struct {
	ClusterID   string  `json:"cluster_id"`
	ClusterName string  `json:"cluster_name"`
	PoolIP      *string `json:"pool_ip"`
	AttachMode  *string `json:"attach_mode"`
	DNSTargets  []any   `json:"dns_targets"`
	State       string  `json:"state"`
	LastError   *string `json:"last_error"`
}

// ProxmoxLoadBalancerState is GET .../load-balancer: the credential's
// settings (Enabled, Hosts and IPPool are present only when Configured), the
// reconciler's estate status (empty before its first pass) and the address
// each cluster holds.
type ProxmoxLoadBalancerState struct {
	Configured  bool                            `json:"configured"`
	Enabled     *bool                           `json:"enabled,omitempty"`
	Hosts       []ProxmoxLoadBalancerHost       `json:"hosts,omitempty"`
	IPPool      []ProxmoxLoadBalancerPoolEntry  `json:"ip_pool,omitempty"`
	Status      map[string]any                  `json:"status"`
	Allocations []ProxmoxLoadBalancerAllocation `json:"allocations"`
}

// updateProxmoxLoadBalancerRequest keeps the member explicit: a null
// "load_balancer" clears the settings, an object sets them.
type updateProxmoxLoadBalancerRequest struct {
	LoadBalancer *ProxmoxLoadBalancer `json:"load_balancer"`
}

// proxmoxCredentialURL is the bearer route of a Proxmox VE credential.
func (c *Client) proxmoxCredentialURL(credentialID string) string {
	return c.BaseURL + "/api/v1/credentials/proxmox/" + url.PathEscape(credentialID)
}

// GetProxmoxCredentialLoadBalancer reads a Proxmox VE credential's estate
// ingress load balancer settings, the reconciler's status and the
// per-cluster allocations.
func (c *Client) GetProxmoxCredentialLoadBalancer(credentialID string) (*ProxmoxLoadBalancerState, error) {
	var state ProxmoxLoadBalancerState
	if readError := c.getJSON(c.proxmoxCredentialURL(credentialID)+"/load-balancer", &state); readError != nil {
		return nil, readError
	}
	return &state, nil
}

// UpdateProxmoxCredentialLoadBalancer stores a Proxmox VE credential's estate
// ingress load balancer settings, or clears them when settings is nil. The
// platform's reconciler applies them on its next pass. A refusal carries the
// platform's own sentence.
func (c *Client) UpdateProxmoxCredentialLoadBalancer(credentialID string, settings *ProxmoxLoadBalancer) error {
	return c.sendJSON(http.MethodPut, c.proxmoxCredentialURL(credentialID)+"/load-balancer",
		updateProxmoxLoadBalancerRequest{LoadBalancer: settings}, nil)
}

// EnsureProxmoxCredentialInfrastructure re-runs the storage, network and
// template setup a Proxmox VE credential create runs once. The setup can
// download a cloud image, so it rides the slow-write client, bounded by ctx.
func (c *Client) EnsureProxmoxCredentialInfrastructure(ctx context.Context, credentialID string) error {
	return c.sendJSONSlow(ctx, http.MethodPost, c.proxmoxCredentialURL(credentialID)+"/ensure-infrastructure",
		map[string]any{}, nil)
}
