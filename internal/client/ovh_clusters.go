package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// OvhRegionListResult is the platform's OVH region catalogue. Regions names
// the regions a cluster can be created in (instance service up, or not
// readable); RegionDetails describes every region the project has. An
// Ankra API older than the compute marker sends RegionDetails only when
// details were requested, and no Compute on them.
type OvhRegionListResult struct {
	Regions       []string          `json:"regions"`
	RegionDetails []OvhRegionDetail `json:"region_details,omitempty"`
}

// The Compute values of an OvhRegionDetail.
const (
	OvhRegionComputeAvailable   = "available"
	OvhRegionComputeUnavailable = "unavailable"
	OvhRegionComputeNone        = "none"
	OvhRegionComputeUnknown     = "unknown"
)

// OvhRegionDetail carries a region's placement shape and whether it can
// host servers. Zone names are region-scoped ("eu-west-par-a"), so listing
// them is what lets a caller spell an --availability-zone correctly without
// reading OVH's API docs. Compute is available, unavailable (instance
// service or region down or in maintenance), none (OVH lists the region for
// other services only, such as Object Storage) or unknown (not readable);
// empty from an Ankra API that predates it. ComputeRegions names, for a
// region without compute, the compute regions in the same location.
type OvhRegionDetail struct {
	Name               string             `json:"name"`
	Type               string             `json:"type"`
	AvailabilityZones  []string           `json:"availability_zones"`
	Status             string             `json:"status,omitempty"`
	DatacenterLocation string             `json:"datacenter_location,omitempty"`
	Services           []OvhRegionService `json:"services,omitempty"`
	Compute            string             `json:"compute,omitempty"`
	ComputeRegions     []string           `json:"compute_regions,omitempty"`
}

// OvhRegionService is one Public Cloud service OVH runs in a region;
// "instance" is compute.
type OvhRegionService struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

type CreateOvhClusterRequest struct {
	Name               string  `json:"name"`
	Description        *string `json:"description,omitempty"`
	CredentialID       string  `json:"credential_id"`
	SSHKeyCredentialID string  `json:"ssh_key_credential_id,omitempty"`
	Region             string  `json:"region"`
	NetworkVlanID      int     `json:"network_vlan_id"`
	SubnetCIDR         string  `json:"subnet_cidr"`
	DHCPStart          string  `json:"dhcp_start"`
	DHCPEnd            string  `json:"dhcp_end"`
	// GatewayFlavorID is the flavor of the cluster's SSH bastion (the CLI's
	// --bastion-flavor-id): the platform's wire name predates the managed
	// gateway, which carries the cluster's egress and is sized by
	// GatewayModel.
	GatewayFlavorID string `json:"gateway_flavor_id,omitempty"`
	// GatewayModel sizes the OVH managed network gateway: s, m, l, xl, 2xl or
	// 3xl. Omitted takes the platform default (s); an empty string must stay
	// off the wire, because the platform refuses one.
	GatewayModel string `json:"gateway_model,omitempty"`
	// BastionAllowedIPs narrows the bastion's SSH port to these IPv4
	// addresses or CIDRs, plus the platform's own egress. Omitted (nil)
	// keeps the bastion open, as on every platform before the field existed,
	// unless BastionSSHRestricted is true: that restricts the port to the
	// platform's own egress and the private networks with no address of the
	// caller's own. False stays off the wire, and a platform that predates
	// the member ignores it.
	BastionAllowedIPs     []string `json:"bastion_allowed_ips,omitempty"`
	BastionSSHRestricted  bool     `json:"bastion_ssh_restricted,omitempty"`
	ControlPlaneCount     int      `json:"control_plane_count"`
	ControlPlaneFlavorID  string   `json:"control_plane_flavor_id,omitempty"`
	WorkerCount           int      `json:"worker_count"`
	WorkerFlavorID        string   `json:"worker_flavor_id,omitempty"`
	Distribution          string   `json:"distribution"`
	KubernetesVersion     *string  `json:"kubernetes_version,omitempty"`
	EtcdTopology          string   `json:"etcd_topology,omitempty"`
	EtcdNodeCount         int      `json:"etcd_node_count,omitempty"`
	EtcdFlavorID          string   `json:"etcd_flavor_id,omitempty"`
	ExternalCloudProvider bool     `json:"external_cloud_provider"`
	IncludeNetworking     bool     `json:"include_networking"`
	GatewayAPI            bool     `json:"gateway_api,omitempty"`
	IncludeDNS            bool     `json:"include_dns"`
	GitopsCredentialName  *string  `json:"gitops_credential_name,omitempty"`
	GitopsRepository      *string  `json:"gitops_repository,omitempty"`
	GitopsBranch          *string  `json:"gitops_branch,omitempty"`

	// AvailabilityZones spreads the cluster across the zones of a 3-AZ
	// region. Omitted leaves placement to OVH, which puts every instance of
	// the cluster in one zone.
	AvailabilityZones []string `json:"availability_zones,omitempty"`
	Environment       *string  `json:"environment,omitempty"`
	Criticality       *string  `json:"criticality,omitempty"`

	CNI                   string       `json:"cni,omitempty"`
	CNIFeatures           *CNIFeatures `json:"cni_features,omitempty"`
	K3sDisabledComponents []string     `json:"k3s_disabled_components,omitempty"`
	// NodeGroups names the cluster's workers as groups instead of the
	// worker_count pool. A group may pin an availability zone of a 3-AZ
	// region and carry its own cloud-init user data.
	NodeGroups []AddNodeGroupRequest `json:"node_groups,omitempty"`

	// The GitOps source's provider: github when omitted, or bitbucket_cloud,
	// whose repository is named by GitopsWorkspace and GitopsRepoSlug
	// (GitopsRepository is then their "workspace/repo_slug").
	GitopsProvider  *string `json:"gitops_provider,omitempty"`
	GitopsWorkspace *string `json:"gitops_workspace,omitempty"`
	GitopsRepoSlug  *string `json:"gitops_repo_slug,omitempty"`
}

type CreateOvhClusterResponse struct {
	ClusterID string `json:"cluster_id"`
	Name      string `json:"name"`
}

// DeprovisionOvhClusterResponse mirrors the backend's shared
// DeprovisionClusterResponse: deprovisioning is asynchronous, so the
// response carries the created operation id rather than deleted resources.
type DeprovisionOvhClusterResponse struct {
	Success     bool    `json:"success"`
	ClusterID   string  `json:"cluster_id"`
	OperationID *string `json:"operation_id,omitempty"`
}

type StopOvhClusterResponse struct {
	Success        bool              `json:"success"`
	ClusterID      string            `json:"cluster_id"`
	OperationID    *string           `json:"operation_id,omitempty"`
	StatePreserved bool              `json:"state_preserved"`
	StateSnapshot  *StateSnapshotRef `json:"state_snapshot,omitempty"`
	Message        string            `json:"message,omitempty"`
	StopMode       string            `json:"stop_mode,omitempty"`
}

type StartOvhClusterResult struct {
	MarkedToStartAt   string  `json:"marked_to_start_at"`
	Scope             string  `json:"scope"`
	CreatedOperations int     `json:"created_operations"`
	StateRestore      string  `json:"state_restore,omitempty"`
	StateSnapshotID   *string `json:"state_snapshot_id,omitempty"`
	// StateRestoreMessage is the platform's sentence on what the start does
	// with the cluster's state; "" from older backends.
	StateRestoreMessage string `json:"state_restore_message,omitempty"`
}

type ClusterSSHKeyEntry struct {
	CredentialID string `json:"credential_id"`
	Name         string `json:"name"`
}

type ClusterSSHKeysResult struct {
	SSHKeyCredentialIDs []string             `json:"ssh_key_credential_ids"`
	AvailableSSHKeys    []ClusterSSHKeyEntry `json:"available_ssh_keys"`
}

type UpdateClusterSSHKeysRequest struct {
	SSHKeyCredentialIDs []string `json:"ssh_key_credential_ids"`
}

type UpdateClusterSSHKeysResult struct {
	SSHKeyCredentialIDs []string `json:"ssh_key_credential_ids"`
}

type ClusterAccessInfo struct {
	BastionIP       *string  `json:"bastion_ip"`
	ControlPlaneIP  *string  `json:"control_plane_ip"`
	ControlPlaneIPs []string `json:"control_plane_ips"`
	ClusterName     *string  `json:"cluster_name"`
}

func (c *Client) CreateOvhCluster(req CreateOvhClusterRequest) (*CreateOvhClusterResponse, error) {
	url := c.BaseURL + "/api/v1/clusters/ovh"
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, newUnexpectedResponseError("create failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var result CreateOvhClusterResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

func (c *Client) DeprovisionOvhCluster(clusterID string, options DeprovisionOptions) (*DeprovisionOvhClusterResponse, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/ovh/%s", c.BaseURL, url.PathEscape(clusterID)) + options.query()
	req, err := http.NewRequest(http.MethodDelete, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newUnexpectedResponseError("deprovision failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var result DeprovisionOvhClusterResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

// ListOvhRegions lists the regions a credential's project can create a
// cluster in. withDetails asks an older Ankra API for each region's type and
// availability zones; a current one sends them, and each region's compute
// marker, on every answer.
func (c *Client) ListOvhRegions(credentialID string, withDetails bool) (*OvhRegionListResult, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/regions?credential_id=%s", c.BaseURL, url.QueryEscape(credentialID))
	if withDetails {
		endpoint += "&details=true"
	}
	var result OvhRegionListResult
	if err := c.getJSON(endpoint, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) GetOvhWorkerCount(clusterID string) (*WorkerCountResult, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/worker-count", c.BaseURL, url.PathEscape(clusterID))
	var result WorkerCountResult
	if err := c.getJSON(url, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) GetOvhK8sVersion(clusterID string) (*K8sVersionInfo, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/k8s-version", c.BaseURL, url.PathEscape(clusterID))
	var result K8sVersionInfo
	if err := c.getJSON(url, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) UpgradeOvhK8sVersion(clusterID, targetVersion string, force bool) (*UpgradeK8sVersionResult, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/upgrade-k8s-version", c.BaseURL, url.PathEscape(clusterID))
	return c.doUpgradeK8sVersion(url, targetVersion, force)
}

func (c *Client) ListOvhNodeGroups(clusterID string) (*NodeGroupListResult, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/node-groups", c.BaseURL, url.PathEscape(clusterID))
	var result NodeGroupListResult
	if err := c.getJSON(endpoint, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) AddOvhNodeGroup(ctx context.Context, clusterID string, req AddNodeGroupRequest, wait bool) (*AddNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/node-groups", c.BaseURL, url.PathEscape(clusterID))
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doAddNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) ScaleOvhNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions DrainOptions, wait bool) (*ScaleNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/node-groups/%s/scale", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(ScaleNodeGroupRequest{Count: count, ForceDrain: drainOptions.ForceDrain})
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doScaleNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) GetOvhNodeGroupAutoscaling(clusterID, groupName string) (*NodeGroupAutoscalingResult, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/node-groups/%s/autoscaling", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	return c.doGetNodeGroupAutoscaling(endpoint)
}

func (c *Client) UpdateOvhNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, req NodeGroupAutoscalingRequest, wait bool) (*NodeGroupAutoscalingResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/node-groups/%s/autoscaling", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroupAutoscaling(ctx, endpoint, payload, groupName, req, wait)
}

func (c *Client) UpdateOvhNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions DrainOptions, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/node-groups/%s/instance-type", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(UpdateNodeGroupInstanceTypeRequest{InstanceType: instanceType, ForceDrain: drainOptions.ForceDrain})
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) UpdateOvhNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/node-groups/%s/labels", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(UpdateLabelsRequest{Labels: labels})
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) UpdateOvhNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []NodeTaint, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/node-groups/%s/taints", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(UpdateTaintsRequest{Taints: taints})
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) DeleteOvhNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions DrainOptions, wait bool) (*DeleteNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/node-groups/%s", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	return c.doDeleteNodeGroup(ctx, endpoint, drainOptions, wait)
}

func (c *Client) ScaleOvhWorkers(clusterID string, workerCount int, drainOptions DrainOptions) (*ScaleWorkersResult, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/scale-workers", c.BaseURL, url.PathEscape(clusterID))
	return c.doScaleWorkers(url, workerCount, drainOptions)
}

func (c *Client) StopOvhCluster(clusterID string, options StopClusterOptions) (*StopOvhClusterResponse, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/stop", c.BaseURL, url.PathEscape(clusterID)) + options.query()
	req, err := http.NewRequest(http.MethodPost, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newUnexpectedResponseError("stop failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var result StopOvhClusterResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

func (c *Client) StartOvhCluster(clusterID string, options StartClusterOptions) (*StartOvhClusterResult, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/start", c.BaseURL, url.PathEscape(clusterID)) + options.query()
	req, err := http.NewRequest(http.MethodPost, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newUnexpectedResponseError("start failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var result StartOvhClusterResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

func (c *Client) GetOvhClusterSSHKeys(clusterID string) (*ClusterSSHKeysResult, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/ssh-keys", c.BaseURL, url.PathEscape(clusterID))
	var result ClusterSSHKeysResult
	if err := c.getJSON(endpoint, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) UpdateOvhClusterSSHKeys(clusterID string, sshKeyCredentialIDs []string) (*UpdateClusterSSHKeysResult, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/ssh-keys", c.BaseURL, url.PathEscape(clusterID))
	payload, err := json.Marshal(UpdateClusterSSHKeysRequest{SSHKeyCredentialIDs: sshKeyCredentialIDs})
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPut, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newUnexpectedResponseError("update ssh keys failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var result UpdateClusterSSHKeysResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

func (c *Client) GetOvhAccessInfo(clusterID string) (*ClusterAccessInfo, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/ovh/%s/access-info", c.BaseURL, url.PathEscape(clusterID))
	var result ClusterAccessInfo
	if err := c.getJSON(endpoint, &result); err != nil {
		return nil, err
	}
	return &result, nil
}
