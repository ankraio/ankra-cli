package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

type CreateDigitaloceanClusterRequest struct {
	Name               string  `json:"name"`
	Description        *string `json:"description,omitempty"`
	CredentialID       string  `json:"credential_id"`
	SSHKeyCredentialID string  `json:"ssh_key_credential_id,omitempty"`
	Region             string  `json:"region"`
	NetworkIPRange     string  `json:"network_ip_range,omitempty"`
	BastionSize        string  `json:"bastion_size,omitempty"`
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
	ControlPlaneSize      string   `json:"control_plane_size,omitempty"`
	WorkerCount           int      `json:"worker_count"`
	WorkerSize            string   `json:"worker_size,omitempty"`
	Distribution          string   `json:"distribution"`
	KubernetesVersion     *string  `json:"kubernetes_version,omitempty"`
	EtcdTopology          string   `json:"etcd_topology,omitempty"`
	EtcdNodeCount         int      `json:"etcd_node_count,omitempty"`
	EtcdSize              string   `json:"etcd_size,omitempty"`
	ExternalCloudProvider bool     `json:"external_cloud_provider"`
	IncludeNetworking     bool     `json:"include_networking"`
	GatewayAPI            bool     `json:"gateway_api,omitempty"`
	IncludeDNS            bool     `json:"include_dns"`
	GitopsCredentialName  *string  `json:"gitops_credential_name,omitempty"`
	GitopsRepository      *string  `json:"gitops_repository,omitempty"`
	GitopsBranch          *string  `json:"gitops_branch,omitempty"`
	Environment           *string  `json:"environment,omitempty"`
	Criticality           *string  `json:"criticality,omitempty"`

	CNI                   string       `json:"cni,omitempty"`
	CNIFeatures           *CNIFeatures `json:"cni_features,omitempty"`
	K3sDisabledComponents []string     `json:"k3s_disabled_components,omitempty"`
	// NodeGroups names the cluster's workers as groups instead of the
	// worker_count pool.
	NodeGroups []AddNodeGroupRequest `json:"node_groups,omitempty"`

	// The GitOps source's provider: github when omitted, or bitbucket_cloud,
	// whose repository is named by GitopsWorkspace and GitopsRepoSlug
	// (GitopsRepository is then their "workspace/repo_slug").
	GitopsProvider  *string `json:"gitops_provider,omitempty"`
	GitopsWorkspace *string `json:"gitops_workspace,omitempty"`
	GitopsRepoSlug  *string `json:"gitops_repo_slug,omitempty"`
}

type CreateDigitaloceanClusterResponse struct {
	ClusterID string `json:"cluster_id"`
	Name      string `json:"name"`
}

type StopDigitaloceanClusterResponse struct {
	Success        bool              `json:"success"`
	ClusterID      string            `json:"cluster_id"`
	OperationID    *string           `json:"operation_id,omitempty"`
	StatePreserved bool              `json:"state_preserved"`
	StateSnapshot  *StateSnapshotRef `json:"state_snapshot,omitempty"`
	Message        string            `json:"message,omitempty"`
	StopMode       string            `json:"stop_mode,omitempty"`
}

type StartDigitaloceanClusterResult struct {
	MarkedToStartAt   string  `json:"marked_to_start_at"`
	Scope             string  `json:"scope"`
	CreatedOperations int     `json:"created_operations"`
	StateRestore      string  `json:"state_restore,omitempty"`
	StateSnapshotID   *string `json:"state_snapshot_id,omitempty"`
	// StateRestoreMessage is the platform's sentence on what the start does
	// with the cluster's state; "" from older backends.
	StateRestoreMessage string `json:"state_restore_message,omitempty"`
}

// DeprovisionDigitaloceanClusterResponse mirrors the backend's shared
// DeprovisionClusterResponse.
type DeprovisionDigitaloceanClusterResponse struct {
	Success     bool    `json:"success"`
	ClusterID   string  `json:"cluster_id"`
	OperationID *string `json:"operation_id,omitempty"`
}

func (c *Client) CreateDigitaloceanCluster(req CreateDigitaloceanClusterRequest) (*CreateDigitaloceanClusterResponse, error) {
	url := c.BaseURL + "/api/v1/clusters/digitalocean"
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

	var result CreateDigitaloceanClusterResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

func (c *Client) DeprovisionDigitaloceanCluster(clusterID string, options DeprovisionOptions) (*DeprovisionDigitaloceanClusterResponse, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s", c.BaseURL, url.PathEscape(clusterID)) + options.query()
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

	var result DeprovisionDigitaloceanClusterResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

func (c *Client) GetDigitaloceanWorkerCount(clusterID string) (*WorkerCountResult, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/worker-count", c.BaseURL, url.PathEscape(clusterID))
	var result WorkerCountResult
	if err := c.getJSON(url, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) GetDigitaloceanK8sVersion(clusterID string) (*K8sVersionInfo, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/k8s-version", c.BaseURL, url.PathEscape(clusterID))
	var result K8sVersionInfo
	if err := c.getJSON(url, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) UpgradeDigitaloceanK8sVersion(clusterID, targetVersion string, force bool) (*UpgradeK8sVersionResult, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/upgrade-k8s-version", c.BaseURL, url.PathEscape(clusterID))
	return c.doUpgradeK8sVersion(url, targetVersion, force)
}

func (c *Client) ListDigitaloceanNodeGroups(clusterID string) (*NodeGroupListResult, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/node-groups", c.BaseURL, url.PathEscape(clusterID))
	var result NodeGroupListResult
	if err := c.getJSON(endpoint, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) AddDigitaloceanNodeGroup(ctx context.Context, clusterID string, req AddNodeGroupRequest, wait bool) (*AddNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/node-groups", c.BaseURL, url.PathEscape(clusterID))
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doAddNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) ScaleDigitaloceanNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions DrainOptions, wait bool) (*ScaleNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/node-groups/%s/scale", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(drainOptions.scaleNodeGroupRequest(count))
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doScaleNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) GetDigitaloceanNodeGroupAutoscaling(clusterID, groupName string) (*NodeGroupAutoscalingResult, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/node-groups/%s/autoscaling", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	return c.doGetNodeGroupAutoscaling(endpoint)
}

func (c *Client) UpdateDigitaloceanNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, req NodeGroupAutoscalingRequest, wait bool) (*NodeGroupAutoscalingResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/node-groups/%s/autoscaling", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroupAutoscaling(ctx, endpoint, payload, groupName, req, wait)
}

func (c *Client) UpdateDigitaloceanNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions DrainOptions, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/node-groups/%s/instance-type", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(UpdateNodeGroupInstanceTypeRequest{InstanceType: instanceType, ForceDrain: drainOptions.ForceDrain})
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) UpdateDigitaloceanNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/node-groups/%s/labels", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(UpdateLabelsRequest{Labels: labels})
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) UpdateDigitaloceanNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []NodeTaint, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/node-groups/%s/taints", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(UpdateTaintsRequest{Taints: taints})
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) DeleteDigitaloceanNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions DrainOptions, wait bool) (*DeleteNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/node-groups/%s", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	return c.doDeleteNodeGroup(ctx, endpoint, drainOptions, wait)
}

func (c *Client) ScaleDigitaloceanWorkers(clusterID string, workerCount int, drainOptions DrainOptions) (*ScaleWorkersResult, error) {
	scaleURL := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/scale-workers", c.BaseURL, url.PathEscape(clusterID))
	return c.doScaleWorkers(scaleURL, workerCount, drainOptions)
}

func (c *Client) StopDigitaloceanCluster(clusterID string, options StopClusterOptions) (*StopDigitaloceanClusterResponse, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/stop", c.BaseURL, url.PathEscape(clusterID)) + options.query()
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
		return nil, fmt.Errorf("stop failed: status %d, body: %s", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var result StopDigitaloceanClusterResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

func (c *Client) StartDigitaloceanCluster(clusterID string, options StartClusterOptions) (*StartDigitaloceanClusterResult, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/start", c.BaseURL, url.PathEscape(clusterID)) + options.query()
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
		return nil, fmt.Errorf("start failed: status %d, body: %s", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var result StartDigitaloceanClusterResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

type DigitaloceanRegion struct {
	Slug      string   `json:"slug"`
	Name      string   `json:"name"`
	Available bool     `json:"available"`
	Sizes     []string `json:"sizes"`
}

// DigitaloceanSize is one Droplet size the platform lists. PriceHourly is
// DigitalOcean's own hourly list price, nil when the platform did not send
// one (an API that predates the field, or a size DigitalOcean listed
// unpriced). Regions are the region slugs DigitalOcean lists the size in,
// nil when the platform did not send the list. CPUVendor, CPUModel,
// X86_64Level and CPUType are what DigitalOcean documents about the CPU
// behind the size's plan, nil when it documents nothing (and always from an
// older Ankra API).
type DigitaloceanSize struct {
	Slug         string   `json:"slug"`
	Description  string   `json:"description"`
	Vcpus        int      `json:"vcpus"`
	Memory       int      `json:"memory"`
	Disk         int      `json:"disk"`
	PriceMonthly float64  `json:"price_monthly"`
	PriceHourly  *float64 `json:"price_hourly"`
	Regions      []string `json:"regions"`
	Available    bool     `json:"available"`
	CPUVendor    *string  `json:"cpu_vendor"`
	CPUModel     *string  `json:"cpu_model"`
	X86_64Level  *int     `json:"x86_64_level"`
	CPUType      *string  `json:"cpu_type"`
}

func (c *Client) ListDigitaloceanRegions(credentialID string) ([]DigitaloceanRegion, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/digitalocean/regions?credential_id=%s", c.BaseURL, url.QueryEscape(credentialID))
	var result []DigitaloceanRegion
	if err := c.getJSON(endpoint, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// ListDigitaloceanClusterSizes reads the droplet sizes under an existing
// cluster's own credential, with availability in the cluster's region.
func (c *Client) ListDigitaloceanClusterSizes(clusterID string) ([]DigitaloceanSize, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/digitalocean/%s/sizes", c.BaseURL, url.PathEscape(clusterID))
	var result []DigitaloceanSize
	if getError := c.getJSON(endpoint, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}

func (c *Client) ListDigitaloceanSizes(credentialID, region string) ([]DigitaloceanSize, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/digitalocean/sizes?credential_id=%s", c.BaseURL, url.QueryEscape(credentialID))
	if region != "" {
		endpoint += "&region=" + url.QueryEscape(region)
	}
	var result []DigitaloceanSize
	if err := c.getJSON(endpoint, &result); err != nil {
		return nil, err
	}
	return result, nil
}
