package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
)

const morpheusKind = "morpheus"

// CreateMorpheusNodeGroupRequest is one node group of an HPE Morpheus
// create. Morpheus sizes a group by a service plan id instead of an
// instance-type name, and the platform refuses autoscaling on Morpheus, so
// the group carries none.
type CreateMorpheusNodeGroupRequest struct {
	Name   string            `json:"name"`
	PlanID int64             `json:"plan_id"`
	Count  int               `json:"count"`
	Labels map[string]string `json:"labels,omitempty"`
	Taints []NodeTaint       `json:"taints,omitempty"`
}

type CreateMorpheusClusterRequest struct {
	Name               string  `json:"name"`
	Description        *string `json:"description,omitempty"`
	CredentialID       string  `json:"credential_id"`
	SSHKeyCredentialID string  `json:"ssh_key_credential_id,omitempty"`
	GroupID            int64   `json:"group_id"`
	CloudID            int64   `json:"cloud_id"`
	NetworkID          int64   `json:"network_id"`
	LayoutID           int64   `json:"layout_id"`
	VirtualImageID     *int64  `json:"virtual_image_id,omitempty"`
	BastionPlanID      int64   `json:"bastion_plan_id"`
	ControlPlaneCount  int     `json:"control_plane_count"`
	ControlPlanePlanID int64   `json:"control_plane_plan_id"`
	WorkerCount        int     `json:"worker_count"`
	WorkerPlanID       int64   `json:"worker_plan_id"`
	Distribution       string  `json:"distribution"`
	KubernetesVersion  *string `json:"kubernetes_version,omitempty"`
	EtcdTopology       string  `json:"etcd_topology,omitempty"`
	EtcdNodeCount      int     `json:"etcd_node_count,omitempty"`
	EtcdPlanID         *int64  `json:"etcd_plan_id,omitempty"`
	CNI                string  `json:"cni,omitempty"`
	IncludeNetworking  bool    `json:"include_networking"`
	GatewayAPI         bool    `json:"gateway_api,omitempty"`
	IncludeDNS         bool    `json:"include_dns"`
	Environment        *string `json:"environment,omitempty"`
	Criticality        *string `json:"criticality,omitempty"`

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
	// worker_count pool, each sized by a service plan id. The platform
	// still requires worker_plan_id beside them.
	NodeGroups []CreateMorpheusNodeGroupRequest `json:"node_groups,omitempty"`
}

type CreateMorpheusClusterResponse struct {
	ClusterID string `json:"cluster_id"`
	Name      string `json:"name"`
}

type MorpheusGroup struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Location *string `json:"location"`
}

type MorpheusCloud struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	CloudType *string `json:"cloud_type"`
}

type MorpheusPlan struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	Code           *string `json:"code"`
	MaxCores       *int64  `json:"max_cores"`
	MaxMemoryBytes *int64  `json:"max_memory_bytes"`
}

// MorpheusVirtualImage is one image a create's --virtual-image-id names. A
// field Morpheus did not send is nil.
type MorpheusVirtualImage struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	ImageType   *string `json:"image_type"`
	OSType      *string `json:"os_type"`
	Platform    *string `json:"platform"`
	Visibility  *string `json:"visibility"`
	Status      *string `json:"status"`
	SystemImage *bool   `json:"system_image"`
	CloudIDs    []int64 `json:"cloud_ids"`
}

type MorpheusLayout struct {
	ID               int64   `json:"id"`
	Name             string  `json:"name"`
	InstanceTypeID   int64   `json:"instance_type_id"`
	InstanceTypeName string  `json:"instance_type_name"`
	ProvisionType    *string `json:"provision_type"`
}

type MorpheusNetwork struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	CIDR    *string `json:"cidr"`
	CloudID *int64  `json:"cloud_id"`
}

func (c *Client) CreateMorpheusCluster(request CreateMorpheusClusterRequest) (*CreateMorpheusClusterResponse, error) {
	var result CreateMorpheusClusterResponse
	if createError := c.createProviderCluster(morpheusKind, request, &result); createError != nil {
		return nil, createError
	}
	return &result, nil
}

// DeprovisionMorpheusCluster sends the options like every other provider: the
// platform honours force on a Morpheus teardown too, and an earlier version
// of this method dropped it.
func (c *Client) DeprovisionMorpheusCluster(clusterID string, options DeprovisionOptions) (*ProviderDeprovisionClusterResponse, error) {
	return c.deprovisionProviderCluster(morpheusKind, clusterID, options)
}

func (c *Client) StopMorpheusCluster(clusterID string, options StopClusterOptions) (*ProviderStopClusterResponse, error) {
	return c.stopProviderCluster(morpheusKind, clusterID, options)
}

func (c *Client) StartMorpheusCluster(clusterID string, options StartClusterOptions) (*ProviderStartClusterResult, error) {
	return c.startProviderCluster(morpheusKind, clusterID, options)
}

func (c *Client) GetMorpheusWorkerCount(clusterID string) (*WorkerCountResult, error) {
	return c.getProviderWorkerCount(morpheusKind, clusterID)
}

func (c *Client) ScaleMorpheusWorkers(clusterID string, workerCount int, drainOptions DrainOptions) (*ScaleWorkersResult, error) {
	return c.scaleProviderWorkers(morpheusKind, clusterID, workerCount, drainOptions)
}

func (c *Client) GetMorpheusK8sVersion(clusterID string) (*K8sVersionInfo, error) {
	return c.getProviderK8sVersion(morpheusKind, clusterID)
}

func (c *Client) UpgradeMorpheusK8sVersion(clusterID, targetVersion string, force bool) (*UpgradeK8sVersionResult, error) {
	return c.upgradeProviderK8sVersion(morpheusKind, clusterID, targetVersion, force)
}

func (c *Client) ListMorpheusNodeGroups(clusterID string) (*NodeGroupListResult, error) {
	return c.listProviderNodeGroups(morpheusKind, clusterID)
}

func (c *Client) AddMorpheusNodeGroup(ctx context.Context, clusterID string, request AddNodeGroupRequest, wait bool) (*AddNodeGroupResult, bool, error) {
	return c.addProviderNodeGroup(ctx, morpheusKind, clusterID, request, wait)
}

func (c *Client) ScaleMorpheusNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions DrainOptions, wait bool) (*ScaleNodeGroupResult, bool, error) {
	return c.scaleProviderNodeGroup(ctx, morpheusKind, clusterID, groupName, count, drainOptions, wait)
}

func (c *Client) UpdateMorpheusNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions DrainOptions, wait bool) (*UpdateNodeGroupResult, bool, error) {
	return c.updateProviderNodeGroupInstanceType(ctx, morpheusKind, clusterID, groupName, instanceType, drainOptions, wait)
}

func (c *Client) UpdateMorpheusNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/morpheus/%s/node-groups/%s/labels", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(UpdateLabelsRequest{Labels: labels})
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) UpdateMorpheusNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []NodeTaint, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/morpheus/%s/node-groups/%s/taints", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(UpdateTaintsRequest{Taints: taints})
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) DeleteMorpheusNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions DrainOptions, wait bool) (*DeleteNodeGroupResult, bool, error) {
	return c.deleteProviderNodeGroup(ctx, morpheusKind, clusterID, groupName, drainOptions, wait)
}

func (c *Client) GetMorpheusNodeGroupAutoscaling(clusterID, groupName string) (*NodeGroupAutoscalingResult, error) {
	return c.getProviderNodeGroupAutoscaling(morpheusKind, clusterID, groupName)
}

func (c *Client) UpdateMorpheusNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, request NodeGroupAutoscalingRequest, wait bool) (*NodeGroupAutoscalingResult, bool, error) {
	return c.updateProviderNodeGroupAutoscaling(ctx, morpheusKind, clusterID, groupName, request, wait)
}

func (c *Client) GetMorpheusControlPlane(clusterID string) (*ControlPlaneInfo, error) {
	return c.getControlPlane(morpheusKind, clusterID)
}

func (c *Client) ChangeMorpheusControlPlaneCount(clusterID string, count int) (*ChangeControlPlaneCountResult, error) {
	return c.changeControlPlaneCount(morpheusKind, clusterID, count)
}

func (c *Client) ChangeMorpheusControlPlaneInstanceType(clusterID, instanceType string, options ControlPlaneInstanceTypeOptions) (*ChangeControlPlaneInstanceTypeResult, error) {
	return c.changeControlPlaneInstanceType(morpheusKind, clusterID, instanceType, options)
}

func (c *Client) ListMorpheusClusterNodes(clusterID string) (*NodeListResult, error) {
	return c.listClusterNodes(morpheusKind, clusterID)
}

func (c *Client) GetMorpheusClusterNode(clusterID, nodeID string) (*NodeDetail, error) {
	return c.getClusterNode(morpheusKind, clusterID, nodeID)
}

func (c *Client) GetMorpheusClusterSSHKeys(clusterID string) (*ClusterSSHKeysResult, error) {
	return c.getClusterSSHKeys(morpheusKind, clusterID)
}

func (c *Client) UpdateMorpheusClusterSSHKeys(clusterID string, sshKeyCredentialIDs []string) (*UpdateClusterSSHKeysResult, error) {
	return c.updateClusterSSHKeys(morpheusKind, clusterID, sshKeyCredentialIDs)
}

func (c *Client) ResyncMorpheusClusterSSHKeys(clusterID string) (*ResyncSSHKeysResult, error) {
	return c.resyncClusterSSHKeys(morpheusKind, clusterID)
}

func (c *Client) listMorpheusCatalog(catalog, credentialID string, result interface{}) error {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/morpheus/%s?credential_id=%s",
		c.BaseURL, catalog, url.QueryEscape(credentialID))
	return c.getJSON(endpoint, result)
}

func (c *Client) ListMorpheusGroups(credentialID string) ([]MorpheusGroup, error) {
	var result []MorpheusGroup
	if getError := c.listMorpheusCatalog("groups", credentialID, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}

func (c *Client) ListMorpheusClouds(credentialID string) ([]MorpheusCloud, error) {
	var result []MorpheusCloud
	if getError := c.listMorpheusCatalog("clouds", credentialID, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}

func (c *Client) ListMorpheusPlans(credentialID string) ([]MorpheusPlan, error) {
	var result []MorpheusPlan
	if getError := c.listMorpheusCatalog("plans", credentialID, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}

// ListMorpheusPlacementPlans lists only the plans Morpheus can provision in
// one cloud, group and layout: the read a create checks its plans against.
func (c *Client) ListMorpheusPlacementPlans(credentialID string, cloudID, groupID, layoutID int64) ([]MorpheusPlan, error) {
	query := url.Values{}
	query.Set("credential_id", credentialID)
	query.Set("cloud_id", strconv.FormatInt(cloudID, 10))
	query.Set("group_id", strconv.FormatInt(groupID, 10))
	query.Set("layout_id", strconv.FormatInt(layoutID, 10))
	endpoint := fmt.Sprintf("%s/api/v1/clusters/morpheus/plans?%s", c.BaseURL, query.Encode())
	var result []MorpheusPlan
	if getError := c.getJSON(endpoint, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}

// ListMorpheusClusterProvisionablePlans lists the plans Morpheus can
// provision in an existing cluster's own cloud, group and layout, under its
// own credential: the plans a new node group of the cluster can take.
func (c *Client) ListMorpheusClusterProvisionablePlans(clusterID string) ([]MorpheusPlan, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/morpheus/%s/plans?provisionable=true", c.BaseURL, url.PathEscape(clusterID))
	var result []MorpheusPlan
	if getError := c.getJSON(endpoint, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}

// ListMorpheusVirtualImages lists the virtual images a credential can see.
// An empty filterType lists all of them; an empty phrase matches every image.
func (c *Client) ListMorpheusVirtualImages(credentialID, filterType, phrase string) ([]MorpheusVirtualImage, error) {
	query := url.Values{}
	query.Set("credential_id", credentialID)
	if filterType != "" {
		query.Set("filter_type", filterType)
	}
	if phrase != "" {
		query.Set("phrase", phrase)
	}
	endpoint := fmt.Sprintf("%s/api/v1/clusters/morpheus/virtual-images?%s", c.BaseURL, query.Encode())
	var result []MorpheusVirtualImage
	if getError := c.getJSON(endpoint, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}

func (c *Client) ListMorpheusLayouts(credentialID string) ([]MorpheusLayout, error) {
	var result []MorpheusLayout
	if getError := c.listMorpheusCatalog("layouts", credentialID, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}

func (c *Client) ListMorpheusNetworks(credentialID string) ([]MorpheusNetwork, error) {
	var result []MorpheusNetwork
	if getError := c.listMorpheusCatalog("networks", credentialID, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}
