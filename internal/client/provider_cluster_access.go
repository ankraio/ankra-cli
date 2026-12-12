package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// ProviderClusterAccessInfo is GET /api/v1/clusters/{provider}/{cluster_id}/
// access-info, served for every self-managed provider: the bastion's public
// address and the control plane's private ones. BastionHost, BastionPort,
// BastionUser and TargetUser are filled only where the platform knows them
// (Scaleway's Public Gateway transport, AWS, Ankra Cloud); for the other
// providers the members are left out and the caller supplies the provider's
// login account. BastionIP and ControlPlaneIP are null while the machines
// have no address yet.
type ProviderClusterAccessInfo struct {
	BastionIP       *string  `json:"bastion_ip"`
	BastionHost     *string  `json:"bastion_host,omitempty"`
	BastionPort     int      `json:"bastion_port,omitempty"`
	BastionUser     string   `json:"bastion_user,omitempty"`
	TargetUser      string   `json:"target_user,omitempty"`
	ControlPlaneIP  *string  `json:"control_plane_ip"`
	ControlPlaneIPs []string `json:"control_plane_ips"`
	ClusterName     *string  `json:"cluster_name"`
}

// GetProviderClusterAccessInfo reads the access details of a cluster of the
// given provider kind (hetzner, ovh, upcloud, digitalocean, scaleway,
// ankracloud, aws, proxmox, morpheus).
func (c *Client) GetProviderClusterAccessInfo(provider, clusterID string) (*ProviderClusterAccessInfo, error) {
	var result ProviderClusterAccessInfo
	if getError := c.sendJSON(http.MethodGet, c.providerClusterURL(provider, clusterID, "access-info"), nil, &result); getError != nil {
		return nil, getError
	}
	return &result, nil
}

// StandaloneVM is one standalone VM of a cluster: a machine on the cluster's
// network that is not a Kubernetes node (a database host, a build box). Name
// is the name it was added with; ServerName is the provider-side server name
// the platform derived from it. The addresses and ProviderID are null until
// the provider has reported them.
type StandaloneVM struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	ServerName     string  `json:"server_name"`
	InstanceType   string  `json:"instance_type"`
	Location       string  `json:"location"`
	PublicIP       bool    `json:"public_ip"`
	State          string  `json:"state"`
	PublicAddress  *string `json:"public_address"`
	PrivateAddress *string `json:"private_address"`
	ProviderID     *string `json:"provider_id"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
}

// StandaloneVMList is GET /api/v1/clusters/{provider}/{cluster_id}/vms.
type StandaloneVMList struct {
	VMs         []StandaloneVM `json:"vms"`
	RawDocument `json:"-" yaml:"-"`
}

// AddStandaloneVMRequest is the POST .../vms body. Location defaults to the
// bastion's on the platform, so the VM joins the network the bastion fronts.
type AddStandaloneVMRequest struct {
	Name         string `json:"name"`
	InstanceType string `json:"instance_type"`
	Location     string `json:"location,omitempty"`
	PublicIP     bool   `json:"public_ip"`
}

// AddStandaloneVMResult reports the planned VM. OperationID is null when the
// write scheduled no work (a stopped cluster creates the VM on start).
type AddStandaloneVMResult struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	ServerName   string  `json:"server_name"`
	InstanceType string  `json:"instance_type"`
	Location     string  `json:"location"`
	PublicIP     bool    `json:"public_ip"`
	OperationID  *string `json:"operation_id"`
}

// RemoveStandaloneVMResult reports the VM handed to the teardown.
type RemoveStandaloneVMResult struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	OperationID *string `json:"operation_id"`
}

// ResizeStandaloneVMResult reports the VM whose instance type was changed.
type ResizeStandaloneVMResult struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	InstanceType string  `json:"instance_type"`
	OperationID  *string `json:"operation_id"`
}

func (c *Client) standaloneVMURL(provider, clusterID, vmID, suffix string) string {
	endpoint := c.providerClusterURL(provider, clusterID, "vms")
	if vmID != "" {
		endpoint += "/" + url.PathEscape(vmID)
	}
	if suffix != "" {
		endpoint += "/" + suffix
	}
	return endpoint
}

// ListStandaloneVMs lists the cluster's live standalone VMs.
func (c *Client) ListStandaloneVMs(provider, clusterID string) (*StandaloneVMList, error) {
	var result StandaloneVMList
	if getError := c.sendJSON(http.MethodGet, c.standaloneVMURL(provider, clusterID, "", ""), nil, &result); getError != nil {
		return nil, getError
	}
	return &result, nil
}

// AddStandaloneVM plans a standalone VM. Without wait the platform queues the
// write and answers 202 (submitted true, no result).
func (c *Client) AddStandaloneVM(ctx context.Context, provider, clusterID string, request AddStandaloneVMRequest, wait bool) (*AddStandaloneVMResult, bool, error) {
	payload, marshalError := json.Marshal(request)
	if marshalError != nil {
		return nil, false, fmt.Errorf("marshal request: %w", marshalError)
	}
	var result AddStandaloneVMResult
	submitted, writeError := c.doJSONWriteRequest(ctx, http.MethodPost, c.standaloneVMURL(provider, clusterID, "", ""), payload, wait, &result)
	if writeError != nil {
		return nil, false, writeError
	}
	if submitted {
		return nil, true, nil
	}
	return &result, false, nil
}

// RemoveStandaloneVM hands a standalone VM to the teardown: the provider's
// delete job removes the server and its disks.
func (c *Client) RemoveStandaloneVM(ctx context.Context, provider, clusterID, vmID string, wait bool) (*RemoveStandaloneVMResult, bool, error) {
	var result RemoveStandaloneVMResult
	submitted, writeError := c.doJSONWriteRequest(ctx, http.MethodDelete, c.standaloneVMURL(provider, clusterID, vmID, ""), nil, wait, &result)
	if writeError != nil {
		return nil, false, writeError
	}
	if submitted {
		return nil, true, nil
	}
	return &result, false, nil
}

// ResizeStandaloneVM changes a standalone VM's instance type.
func (c *Client) ResizeStandaloneVM(ctx context.Context, provider, clusterID, vmID, instanceType string, wait bool) (*ResizeStandaloneVMResult, bool, error) {
	payload, marshalError := json.Marshal(UpdateInstanceTypeRequest{InstanceType: instanceType})
	if marshalError != nil {
		return nil, false, fmt.Errorf("marshal request: %w", marshalError)
	}
	var result ResizeStandaloneVMResult
	submitted, writeError := c.doJSONWriteRequest(ctx, http.MethodPut, c.standaloneVMURL(provider, clusterID, vmID, "instance-type"), payload, wait, &result)
	if writeError != nil {
		return nil, false, writeError
	}
	if submitted {
		return nil, true, nil
	}
	return &result, false, nil
}

// abandonPendingResizeRequest is the node-group instance-type body that
// cancels the group's pending resize instead of asking for one. The platform
// refuses it beside instance_type or force_drain.
type abandonPendingResizeRequest struct {
	AbandonPendingResize bool `json:"abandon_pending_resize"`
}

// AbandonNodeGroupResize cancels the resize a node group has pending: the
// group goes back to the instance type its servers run, with nothing
// drained or powered off. The platform refuses a group with no pending
// resize (409).
func (c *Client) AbandonNodeGroupResize(ctx context.Context, provider, clusterID, groupName string, wait bool) (*UpdateNodeGroupResult, bool, error) {
	payload, marshalError := json.Marshal(abandonPendingResizeRequest{AbandonPendingResize: true})
	if marshalError != nil {
		return nil, false, fmt.Errorf("marshal request: %w", marshalError)
	}
	endpoint := c.providerClusterURL(provider, clusterID, "node-groups") + "/" + url.PathEscape(groupName) + "/instance-type"
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}
