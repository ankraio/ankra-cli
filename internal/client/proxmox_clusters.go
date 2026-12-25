package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
)

const proxmoxKind = "proxmox"

type CreateProxmoxClusterRequest struct {
	Name                     string   `json:"name"`
	Description              *string  `json:"description,omitempty"`
	CredentialID             string   `json:"credential_id"`
	SSHKeyCredentialID       string   `json:"ssh_key_credential_id,omitempty"`
	Node                     string   `json:"node"`
	PlacementNodes           []string `json:"placement_nodes,omitempty"`
	Bridge                   string   `json:"bridge"`
	Storage                  string   `json:"storage,omitempty"`
	Template                 string   `json:"template,omitempty"`
	BastionInstanceType      string   `json:"bastion_instance_type,omitempty"`
	ControlPlaneCount        int      `json:"control_plane_count"`
	ControlPlaneInstanceType string   `json:"control_plane_instance_type,omitempty"`
	WorkerCount              int      `json:"worker_count"`
	WorkerInstanceType       string   `json:"worker_instance_type,omitempty"`
	Distribution             string   `json:"distribution"`
	KubernetesVersion        *string  `json:"kubernetes_version,omitempty"`
	EtcdTopology             string   `json:"etcd_topology,omitempty"`
	EtcdNodeCount            int      `json:"etcd_node_count,omitempty"`
	EtcdInstanceType         string   `json:"etcd_instance_type,omitempty"`
	CNI                      string   `json:"cni,omitempty"`
	// NetworkMode is private_network (default) or wireguard_mesh: the
	// platform WireGuard overlay behind the cluster bastion's site gateway.
	NetworkMode string `json:"network_mode,omitempty"`
	// SitePublicIP is the address other sites dial this cluster's bastion on
	// for the overlay; required with wireguard_mesh.
	SitePublicIP      string  `json:"site_public_ip,omitempty"`
	IncludeNetworking bool    `json:"include_networking"`
	GatewayAPI        bool    `json:"gateway_api,omitempty"`
	IncludeDNS        bool    `json:"include_dns"`
	Environment       *string `json:"environment,omitempty"`
	Criticality       *string `json:"criticality,omitempty"`

	// GitOps source the generated stack is committed to (ankra-ujbj6s.18).
	// It needs IncludeNetworking: the cluster is connected to the repository
	// when the networking stack is published.
	GitopsCredentialName *string `json:"gitops_credential_name,omitempty"`
	GitopsRepository     *string `json:"gitops_repository,omitempty"`
	GitopsBranch         *string `json:"gitops_branch,omitempty"`
	GitopsProvider       *string `json:"gitops_provider,omitempty"`
	GitopsWorkspace      *string `json:"gitops_workspace,omitempty"`
	GitopsRepoSlug       *string `json:"gitops_repo_slug,omitempty"`

	K3sDisabledComponents []string `json:"k3s_disabled_components,omitempty"`
	// NodeGroups names the cluster's workers as groups instead of the
	// worker_count pool: 1 to 50 nodes each, sized by an instance-size
	// preset. The platform refuses autoscaling on Proxmox VE.
	NodeGroups []CreateNodeGroupRequest `json:"node_groups,omitempty"`
}

type CreateProxmoxClusterResponse struct {
	ClusterID string `json:"cluster_id"`
	Name      string `json:"name"`
}

// ProxmoxNode is one Proxmox VE host node from the provider catalog.
type ProxmoxNode struct {
	Node        string `json:"node"`
	Status      string `json:"status"`
	CPUCount    int    `json:"cpu_count"`
	MemoryBytes int64  `json:"memory_bytes"`
}

type ProxmoxStorage struct {
	Storage        string   `json:"storage"`
	Type           string   `json:"type"`
	Content        []string `json:"content"`
	Active         bool     `json:"active"`
	Shared         bool     `json:"shared"`
	AvailableBytes int64    `json:"available_bytes"`
	TotalBytes     int64    `json:"total_bytes"`
}

// ProxmoxBridge is one network a cluster's VMs can attach to. Source says
// where it comes from: ProxmoxBridgeSourceHost for a Linux bridge on the
// host node, ProxmoxBridgeSourceSDN for a Proxmox SDN vnet, which spans the
// cluster's nodes and whose VM addresses the SDN IPAM allocates. A host
// bridge without a CIDR cannot be told from a vnet any other way.
type ProxmoxBridge struct {
	Name     string  `json:"name"`
	Active   bool    `json:"active"`
	CIDR     *string `json:"cidr"`
	Comments *string `json:"comments"`
	Source   string  `json:"source"`
}

// ProxmoxBridge source values the platform sends.
const (
	ProxmoxBridgeSourceHost = "bridge"
	ProxmoxBridgeSourceSDN  = "sdn"
)

type ProxmoxTemplate struct {
	VMID int    `json:"vmid"`
	Name string `json:"name"`
	Node string `json:"node"`
}

type ProxmoxSize struct {
	Slug      string `json:"slug"`
	VCPUs     int    `json:"vcpus"`
	MemoryMB  int    `json:"memory_mb"`
	DiskGB    int    `json:"disk_gb"`
	Available bool   `json:"available"`
}

func (c *Client) CreateProxmoxCluster(request CreateProxmoxClusterRequest) (*CreateProxmoxClusterResponse, error) {
	var result CreateProxmoxClusterResponse
	if createError := c.createProviderCluster(proxmoxKind, request, &result); createError != nil {
		return nil, createError
	}
	return &result, nil
}

// DeprovisionProxmoxCluster tears the cluster down. Force asks the platform to
// finish even when Proxmox itself cannot be reached: the VMs are marked down
// and may leak, which is the only way a cluster whose host or jumphost is gone
// can leave "deprovisioning" (ankra-4tret). AcceptVolumeDataLoss lets the
// platform delete the disks the cluster's CSI driver provisioned; without it
// a cluster that has some is refused with 409.
func (c *Client) DeprovisionProxmoxCluster(clusterID string, options DeprovisionOptions) (*ProviderDeprovisionClusterResponse, error) {
	return c.deprovisionProviderCluster(proxmoxKind, clusterID, options)
}

func (c *Client) StopProxmoxCluster(clusterID string, options StopClusterOptions) (*ProviderStopClusterResponse, error) {
	return c.stopProviderCluster(proxmoxKind, clusterID, options)
}

func (c *Client) StartProxmoxCluster(clusterID string, options StartClusterOptions) (*ProviderStartClusterResult, error) {
	return c.startProviderCluster(proxmoxKind, clusterID, options)
}

func (c *Client) GetProxmoxWorkerCount(clusterID string) (*WorkerCountResult, error) {
	return c.getProviderWorkerCount(proxmoxKind, clusterID)
}

func (c *Client) ScaleProxmoxWorkers(clusterID string, workerCount int, drainOptions DrainOptions) (*ScaleWorkersResult, error) {
	return c.scaleProviderWorkers(proxmoxKind, clusterID, workerCount, drainOptions)
}

func (c *Client) GetProxmoxK8sVersion(clusterID string) (*K8sVersionInfo, error) {
	return c.getProviderK8sVersion(proxmoxKind, clusterID)
}

func (c *Client) UpgradeProxmoxK8sVersion(clusterID, targetVersion string, force bool) (*UpgradeK8sVersionResult, error) {
	return c.upgradeProviderK8sVersion(proxmoxKind, clusterID, targetVersion, force)
}

func (c *Client) ListProxmoxNodeGroups(clusterID string) (*NodeGroupListResult, error) {
	return c.listProviderNodeGroups(proxmoxKind, clusterID)
}

func (c *Client) AddProxmoxNodeGroup(ctx context.Context, clusterID string, request AddNodeGroupRequest, wait bool) (*AddNodeGroupResult, bool, error) {
	return c.addProviderNodeGroup(ctx, proxmoxKind, clusterID, request, wait)
}

func (c *Client) ScaleProxmoxNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions DrainOptions, wait bool) (*ScaleNodeGroupResult, bool, error) {
	return c.scaleProviderNodeGroup(ctx, proxmoxKind, clusterID, groupName, count, drainOptions, wait)
}

func (c *Client) UpdateProxmoxNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions DrainOptions, wait bool) (*UpdateNodeGroupResult, bool, error) {
	return c.updateProviderNodeGroupInstanceType(ctx, proxmoxKind, clusterID, groupName, instanceType, drainOptions, wait)
}

func (c *Client) UpdateProxmoxNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/proxmox/%s/node-groups/%s/labels", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(UpdateLabelsRequest{Labels: labels})
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) UpdateProxmoxNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []NodeTaint, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/proxmox/%s/node-groups/%s/taints", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(UpdateTaintsRequest{Taints: taints})
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) DeleteProxmoxNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions DrainOptions, wait bool) (*DeleteNodeGroupResult, bool, error) {
	return c.deleteProviderNodeGroup(ctx, proxmoxKind, clusterID, groupName, drainOptions, wait)
}

func (c *Client) GetProxmoxNodeGroupAutoscaling(clusterID, groupName string) (*NodeGroupAutoscalingResult, error) {
	return c.getProviderNodeGroupAutoscaling(proxmoxKind, clusterID, groupName)
}

func (c *Client) UpdateProxmoxNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, request NodeGroupAutoscalingRequest, wait bool) (*NodeGroupAutoscalingResult, bool, error) {
	return c.updateProviderNodeGroupAutoscaling(ctx, proxmoxKind, clusterID, groupName, request, wait)
}

func (c *Client) GetProxmoxControlPlane(clusterID string) (*ControlPlaneInfo, error) {
	return c.getControlPlane(proxmoxKind, clusterID)
}

func (c *Client) ChangeProxmoxControlPlaneCount(clusterID string, count int) (*ChangeControlPlaneCountResult, error) {
	return c.changeControlPlaneCount(proxmoxKind, clusterID, count)
}

func (c *Client) ChangeProxmoxControlPlaneInstanceType(clusterID, instanceType string, options ControlPlaneInstanceTypeOptions) (*ChangeControlPlaneInstanceTypeResult, error) {
	return c.changeControlPlaneInstanceType(proxmoxKind, clusterID, instanceType, options)
}

func (c *Client) ListProxmoxClusterNodes(clusterID string) (*NodeListResult, error) {
	return c.listClusterNodes(proxmoxKind, clusterID)
}

func (c *Client) GetProxmoxClusterNode(clusterID, nodeID string) (*NodeDetail, error) {
	return c.getClusterNode(proxmoxKind, clusterID, nodeID)
}

func (c *Client) GetProxmoxClusterSSHKeys(clusterID string) (*ClusterSSHKeysResult, error) {
	return c.getClusterSSHKeys(proxmoxKind, clusterID)
}

func (c *Client) UpdateProxmoxClusterSSHKeys(clusterID string, sshKeyCredentialIDs []string) (*UpdateClusterSSHKeysResult, error) {
	return c.updateClusterSSHKeys(proxmoxKind, clusterID, sshKeyCredentialIDs)
}

func (c *Client) ResyncProxmoxClusterSSHKeys(clusterID string) (*ResyncSSHKeysResult, error) {
	return c.resyncClusterSSHKeys(proxmoxKind, clusterID)
}

// ListProxmoxNodes lists the Proxmox VE host nodes the credential can deploy
// on.
func (c *Client) ListProxmoxNodes(credentialID string) ([]ProxmoxNode, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/proxmox/nodes?credential_id=%s", c.BaseURL, url.QueryEscape(credentialID))
	var result []ProxmoxNode
	if getError := c.getJSON(endpoint, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}

func (c *Client) listProxmoxNodeScopedCatalog(catalog, credentialID, node string, result interface{}) error {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/proxmox/%s?credential_id=%s&node=%s",
		c.BaseURL, catalog, url.QueryEscape(credentialID), url.QueryEscape(node))
	return c.getJSON(endpoint, result)
}

func (c *Client) ListProxmoxStorages(credentialID, node string) ([]ProxmoxStorage, error) {
	var result []ProxmoxStorage
	if getError := c.listProxmoxNodeScopedCatalog("storages", credentialID, node, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}

func (c *Client) ListProxmoxBridges(credentialID, node string) ([]ProxmoxBridge, error) {
	var result []ProxmoxBridge
	if getError := c.listProxmoxNodeScopedCatalog("bridges", credentialID, node, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}

func (c *Client) ListProxmoxTemplates(credentialID, node string) ([]ProxmoxTemplate, error) {
	var result []ProxmoxTemplate
	if getError := c.listProxmoxNodeScopedCatalog("templates", credentialID, node, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}

// ListProxmoxSizes lists the static Proxmox instance-size presets.
func (c *Client) ListProxmoxSizes() ([]ProxmoxSize, error) {
	endpoint := c.BaseURL + "/api/v1/clusters/proxmox/sizes"
	var result []ProxmoxSize
	if getError := c.getJSON(endpoint, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}
