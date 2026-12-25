package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

const scalewayKind = "scaleway"

// CreateScalewayClusterRequest mirrors the cluster-api decoder for
// POST /api/v1/clusters/scaleway (providerapi.decodeCreateScalewayClusterRequest).
// Omitted optional members take the server's default, so the zero value of an
// omitempty field means "let the server decide" rather than "send zero":
// gateway_type VPC-GW-S, bastion_port 61000, control_plane_type / worker_type /
// etcd_type DEV1-M, distribution kubeadm, etcd_topology stacked, etcd_node_count 3,
// gitops_branch master, retention_policy retain.
//
// Scaleway has no external_cloud_provider member: its networking rides the
// Public Gateway rather than a CCM.
type CreateScalewayClusterRequest struct {
	Name                 string                `json:"name"`
	Description          *string               `json:"description,omitempty"`
	CredentialID         string                `json:"credential_id"`
	RuntimeCredentialID  *string               `json:"runtime_credential_id,omitempty"`
	SSHKeyCredentialID   string                `json:"ssh_key_credential_id,omitempty"`
	Region               string                `json:"region"`
	Zone                 string                `json:"zone"`
	PrivateNetworkID     *string               `json:"private_network_id,omitempty"`
	NetworkIPRange       *string               `json:"network_ip_range,omitempty"`
	GatewayType          string                `json:"gateway_type,omitempty"`
	BastionPort          int                   `json:"bastion_port,omitempty"`
	GatewayAllowedIPs    []string              `json:"gateway_allowed_ips,omitempty"`
	ControlPlaneCount    int                   `json:"control_plane_count,omitempty"`
	ControlPlaneType     string                `json:"control_plane_type,omitempty"`
	WorkerCount          *int                  `json:"worker_count,omitempty"`
	WorkerType           string                `json:"worker_type,omitempty"`
	Distribution         string                `json:"distribution,omitempty"`
	KubernetesVersion    *string               `json:"kubernetes_version,omitempty"`
	EtcdTopology         string                `json:"etcd_topology,omitempty"`
	EtcdNodeCount        int                   `json:"etcd_node_count,omitempty"`
	EtcdType             string                `json:"etcd_type,omitempty"`
	CNI                  string                `json:"cni,omitempty"`
	NodeGroups           []AddNodeGroupRequest `json:"node_groups,omitempty"`
	GitopsCredentialName *string               `json:"gitops_credential_name,omitempty"`
	GitopsRepository     *string               `json:"gitops_repository,omitempty"`
	GitopsBranch         *string               `json:"gitops_branch,omitempty"`
	IncludeNetworking    *bool                 `json:"include_networking,omitempty"`
	GatewayAPI           bool                  `json:"gateway_api,omitempty"`
	IncludeDNS           *bool                 `json:"include_dns,omitempty"`
	RetentionPolicy      string                `json:"retention_policy,omitempty"`
	Environment          *string               `json:"environment,omitempty"`
	Criticality          *string               `json:"criticality,omitempty"`

	CNIFeatures           *CNIFeatures `json:"cni_features,omitempty"`
	K3sDisabledComponents []string     `json:"k3s_disabled_components,omitempty"`

	// The GitOps source's provider: github when omitted, or bitbucket_cloud,
	// whose repository is named by GitopsWorkspace and GitopsRepoSlug
	// (GitopsRepository is then their "workspace/repo_slug").
	GitopsProvider  *string `json:"gitops_provider,omitempty"`
	GitopsWorkspace *string `json:"gitops_workspace,omitempty"`
	GitopsRepoSlug  *string `json:"gitops_repo_slug,omitempty"`
}

type CreateScalewayClusterResponse struct {
	ClusterID string `json:"cluster_id"`
	Name      string `json:"name"`
}

// ScalewayPreflightItem is one check from POST /clusters/scaleway/preflight.
// Scaleway is the only provider exposing preflight as a route; the check
// proves availability, not hard quota.
type ScalewayPreflightItem struct {
	Check   string `json:"check"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

type ScalewayPreflightResult struct {
	CanProceed bool                    `json:"can_proceed"`
	Items      []ScalewayPreflightItem `json:"items"`
}

// ScalewayLocation is one region/zone pair from the locations catalog.
type ScalewayLocation struct {
	Region string   `json:"region"`
	Zones  []string `json:"zones"`
}

// ScalewayInstanceType is one commercial type from the instance-types
// catalog, in the platform's shape (cluster
// go/internal/usecase/providers/scaleway_catalogs.go): Scaleway's own core
// count, RAM in bytes and architecture, its hourly price in EUR, the
// platform's monthly figure from it, and whether a create can use it.
// Available is false for a type Scaleway has marked end of service or
// reports a shortage of in the zone, and UnavailableReason says which
// (end_of_service, shortage). Stock is Scaleway's stock of the type in the
// zone: available, scarce, shortage, or unknown when the platform could not
// read it; a platform that predates the stock read sends none.
type ScalewayInstanceType struct {
	Name              string  `json:"name" yaml:"name"`
	VCPUs             int     `json:"vcpus" yaml:"vcpus"`
	MemoryBytes       uint64  `json:"memory_bytes" yaml:"memory_bytes"`
	Arch              string  `json:"arch" yaml:"arch"`
	HourlyEUR         float64 `json:"hourly_eur" yaml:"hourly_eur"`
	MonthlyEUR        float64 `json:"monthly_eur" yaml:"monthly_eur"`
	Available         bool    `json:"available" yaml:"available"`
	Stock             string  `json:"stock,omitempty" yaml:"stock,omitempty"`
	UnavailableReason string  `json:"unavailable_reason,omitempty" yaml:"unavailable_reason,omitempty"`
}

// ScalewayGatewayType is one Public Gateway size. Scaleway's gateway API
// publishes a size's bandwidth (bits per second) and zone, not its price,
// so the platform sends none.
type ScalewayGatewayType struct {
	Name      string `json:"name" yaml:"name"`
	Bandwidth uint64 `json:"bandwidth" yaml:"bandwidth"`
	Zone      string `json:"zone" yaml:"zone"`
}

type ScalewayNetwork struct {
	ID      string   `json:"id" yaml:"id"`
	Name    string   `json:"name" yaml:"name"`
	Region  string   `json:"region,omitempty" yaml:"region,omitempty"`
	Subnets []string `json:"subnets" yaml:"subnets"`
}

// ScalewayCatalogResult is the envelope the catalog routes return. Pricing is
// deliberately allowed to be incomplete: gateway, flexible IP and dependent
// networking prices are not published, so PricingComplete can be false with
// IncompleteReason naming what is missing.
type ScalewayCatalogResult struct {
	Locations        []ScalewayLocation     `json:"locations,omitempty" yaml:"locations,omitempty"`
	InstanceTypes    []ScalewayInstanceType `json:"instance_types,omitempty" yaml:"instance_types,omitempty"`
	GatewayTypes     []ScalewayGatewayType  `json:"gateway_types,omitempty" yaml:"gateway_types,omitempty"`
	Networks         []ScalewayNetwork      `json:"networks,omitempty" yaml:"networks,omitempty"`
	PricingComplete  bool                   `json:"pricing_complete" yaml:"pricing_complete"`
	IncompleteReason []string               `json:"incomplete_reasons,omitempty" yaml:"incomplete_reasons,omitempty"`
	// StockUnknownReason says why Scaleway's stock could not be read for
	// the zone, in which case every type's Stock is unknown.
	StockUnknownReason string `json:"stock_unknown_reason,omitempty" yaml:"stock_unknown_reason,omitempty"`
}

func (c *Client) CreateScalewayCluster(request CreateScalewayClusterRequest) (*CreateScalewayClusterResponse, error) {
	var result CreateScalewayClusterResponse
	if createError := c.createProviderCluster(scalewayKind, request, &result); createError != nil {
		return nil, createError
	}
	return &result, nil
}

// PreflightScalewayCluster validates a create request without provisioning.
func (c *Client) PreflightScalewayCluster(request CreateScalewayClusterRequest) (*ScalewayPreflightResult, error) {
	endpoint := c.BaseURL + "/api/v1/clusters/scaleway/preflight"
	payload, marshalError := json.Marshal(request)
	if marshalError != nil {
		return nil, fmt.Errorf("marshal request: %w", marshalError)
	}

	httpRequest, requestError := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Authorization", "Bearer "+c.Token)

	httpResponse, sendError := c.HTTP.Do(httpRequest)
	if sendError != nil {
		return nil, fmt.Errorf("request failed: %w", sendError)
	}
	defer closeBody(httpResponse)

	body, readError := readResponseBody(httpResponse)
	if readError != nil {
		return nil, fmt.Errorf("read response: %w", readError)
	}
	if httpResponse.StatusCode != http.StatusOK {
		return nil, newUnexpectedResponseError("preflight failed", httpResponse.StatusCode, redactedBodyForError(body, 500))
	}

	var result ScalewayPreflightResult
	if decodeError := json.Unmarshal(body, &result); decodeError != nil {
		return nil, fmt.Errorf("parse response: %w", decodeError)
	}
	return &result, nil
}

func (c *Client) DeprovisionScalewayCluster(clusterID string, options DeprovisionOptions) (*ProviderDeprovisionClusterResponse, error) {
	return c.deprovisionProviderCluster(scalewayKind, clusterID, options)
}

func (c *Client) StopScalewayCluster(clusterID string, options StopClusterOptions) (*ProviderStopClusterResponse, error) {
	return c.stopProviderCluster(scalewayKind, clusterID, options)
}

func (c *Client) StartScalewayCluster(clusterID string, options StartClusterOptions) (*ProviderStartClusterResult, error) {
	return c.startProviderCluster(scalewayKind, clusterID, options)
}

func (c *Client) GetScalewayWorkerCount(clusterID string) (*WorkerCountResult, error) {
	return c.getProviderWorkerCount(scalewayKind, clusterID)
}

func (c *Client) ScaleScalewayWorkers(clusterID string, workerCount int, drainOptions DrainOptions) (*ScaleWorkersResult, error) {
	return c.scaleProviderWorkers(scalewayKind, clusterID, workerCount, drainOptions)
}

func (c *Client) GetScalewayK8sVersion(clusterID string) (*K8sVersionInfo, error) {
	return c.getProviderK8sVersion(scalewayKind, clusterID)
}

func (c *Client) UpgradeScalewayK8sVersion(clusterID, targetVersion string, force bool) (*UpgradeK8sVersionResult, error) {
	return c.upgradeProviderK8sVersion(scalewayKind, clusterID, targetVersion, force)
}

func (c *Client) ListScalewayNodeGroups(clusterID string) (*NodeGroupListResult, error) {
	return c.listProviderNodeGroups(scalewayKind, clusterID)
}

func (c *Client) AddScalewayNodeGroup(ctx context.Context, clusterID string, request AddNodeGroupRequest, wait bool) (*AddNodeGroupResult, bool, error) {
	return c.addProviderNodeGroup(ctx, scalewayKind, clusterID, request, wait)
}

func (c *Client) ScaleScalewayNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions DrainOptions, wait bool) (*ScaleNodeGroupResult, bool, error) {
	return c.scaleProviderNodeGroup(ctx, scalewayKind, clusterID, groupName, count, drainOptions, wait)
}

func (c *Client) UpdateScalewayNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions DrainOptions, wait bool) (*UpdateNodeGroupResult, bool, error) {
	return c.updateProviderNodeGroupInstanceType(ctx, scalewayKind, clusterID, groupName, instanceType, drainOptions, wait)
}

func (c *Client) UpdateScalewayNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/scaleway/%s/node-groups/%s/labels", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, marshalError := json.Marshal(UpdateLabelsRequest{Labels: labels})
	if marshalError != nil {
		return nil, false, fmt.Errorf("marshal request: %w", marshalError)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) UpdateScalewayNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []NodeTaint, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/scaleway/%s/node-groups/%s/taints", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, marshalError := json.Marshal(UpdateTaintsRequest{Taints: taints})
	if marshalError != nil {
		return nil, false, fmt.Errorf("marshal request: %w", marshalError)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) DeleteScalewayNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions DrainOptions, wait bool) (*DeleteNodeGroupResult, bool, error) {
	return c.deleteProviderNodeGroup(ctx, scalewayKind, clusterID, groupName, drainOptions, wait)
}

func (c *Client) GetScalewayNodeGroupAutoscaling(clusterID, groupName string) (*NodeGroupAutoscalingResult, error) {
	return c.getProviderNodeGroupAutoscaling(scalewayKind, clusterID, groupName)
}

func (c *Client) UpdateScalewayNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, request NodeGroupAutoscalingRequest, wait bool) (*NodeGroupAutoscalingResult, bool, error) {
	return c.updateProviderNodeGroupAutoscaling(ctx, scalewayKind, clusterID, groupName, request, wait)
}

func (c *Client) GetScalewayControlPlane(clusterID string) (*ControlPlaneInfo, error) {
	return c.getControlPlane(scalewayKind, clusterID)
}

func (c *Client) ChangeScalewayControlPlaneCount(clusterID string, count int) (*ChangeControlPlaneCountResult, error) {
	return c.changeControlPlaneCount(scalewayKind, clusterID, count)
}

func (c *Client) ChangeScalewayControlPlaneInstanceType(clusterID, instanceType string, options ControlPlaneInstanceTypeOptions) (*ChangeControlPlaneInstanceTypeResult, error) {
	return c.changeControlPlaneInstanceType(scalewayKind, clusterID, instanceType, options)
}

func (c *Client) ListScalewayClusterNodes(clusterID string) (*NodeListResult, error) {
	return c.listClusterNodes(scalewayKind, clusterID)
}

func (c *Client) GetScalewayClusterNode(clusterID, nodeID string) (*NodeDetail, error) {
	return c.getClusterNode(scalewayKind, clusterID, nodeID)
}

func (c *Client) RestartScalewayClusterNode(clusterID, nodeID string) (*RestartNodeResult, error) {
	return c.restartClusterNode(scalewayKind, clusterID, nodeID)
}

func (c *Client) GetScalewayClusterSSHKeys(clusterID string) (*ClusterSSHKeysResult, error) {
	return c.getClusterSSHKeys(scalewayKind, clusterID)
}

func (c *Client) UpdateScalewayClusterSSHKeys(clusterID string, sshKeyCredentialIDs []string) (*UpdateClusterSSHKeysResult, error) {
	return c.updateClusterSSHKeys(scalewayKind, clusterID, sshKeyCredentialIDs)
}

func (c *Client) ResyncScalewayClusterSSHKeys(clusterID string) (*ResyncSSHKeysResult, error) {
	return c.resyncClusterSSHKeys(scalewayKind, clusterID)
}

// scalewayCatalog reads one of the credential-scoped provider catalogs.
func (c *Client) scalewayCatalog(catalog, credentialID, region, zone string) (*ScalewayCatalogResult, error) {
	query := url.Values{}
	query.Set("credential_id", credentialID)
	if region != "" {
		query.Set("region", region)
	}
	if zone != "" {
		query.Set("zone", zone)
	}
	endpoint := fmt.Sprintf("%s/api/v1/clusters/scaleway/%s?%s", c.BaseURL, catalog, query.Encode())
	var result ScalewayCatalogResult
	if getError := c.getJSON(endpoint, &result); getError != nil {
		return nil, getError
	}
	return &result, nil
}

func (c *Client) ListScalewayLocations(credentialID string) (*ScalewayCatalogResult, error) {
	return c.scalewayCatalog("locations", credentialID, "", "")
}

func (c *Client) ListScalewayInstanceTypes(credentialID, region, zone string) (*ScalewayCatalogResult, error) {
	return c.scalewayCatalog("instance-types", credentialID, region, zone)
}

func (c *Client) ListScalewayGatewayTypes(credentialID, region, zone string) (*ScalewayCatalogResult, error) {
	return c.scalewayCatalog("gateway-types", credentialID, region, zone)
}

// scalewayClusterCatalog reads one of the catalogs under an existing
// cluster's own credential, in the cluster's zone. Each caller spells its
// route out in full, so the cluster route check can resolve it.
func (c *Client) scalewayClusterCatalog(endpoint string) (*ScalewayCatalogResult, error) {
	var result ScalewayCatalogResult
	if getError := c.getJSON(endpoint, &result); getError != nil {
		return nil, getError
	}
	return &result, nil
}

func (c *Client) ListScalewayClusterInstanceTypes(clusterID string) (*ScalewayCatalogResult, error) {
	return c.scalewayClusterCatalog(fmt.Sprintf("%s/api/v1/clusters/scaleway/%s/instance-types", c.BaseURL, url.PathEscape(clusterID)))
}

func (c *Client) ListScalewayClusterGatewayTypes(clusterID string) (*ScalewayCatalogResult, error) {
	return c.scalewayClusterCatalog(fmt.Sprintf("%s/api/v1/clusters/scaleway/%s/gateway-types", c.BaseURL, url.PathEscape(clusterID)))
}

func (c *Client) ListScalewayNetworks(credentialID, region, zone string) (*ScalewayCatalogResult, error) {
	return c.scalewayCatalog("networks", credentialID, region, zone)
}
