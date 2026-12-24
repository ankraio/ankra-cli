package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type HetznerLocation struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	City        string `json:"city"`
	Country     string `json:"country"`
	NetworkZone string `json:"network_zone"`
}

// HetznerServerType is one Hetzner Cloud server type. PriceMonthly is nil
// when the platform has no price for the location, which is unknown, never
// free. CPUType is Hetzner's own shared/dedicated; CPUVendor, CPUModel and
// X86_64Level are what Hetzner documents about the CPU behind the type, nil
// when it documents nothing (and always from an older Ankra API).
type HetznerServerType struct {
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Cores        int      `json:"cores"`
	Memory       float64  `json:"memory"`
	Disk         int      `json:"disk"`
	Architecture string   `json:"architecture"`
	CPUType      string   `json:"cpu_type"`
	PriceMonthly *float64 `json:"price_monthly"`
	Available    bool     `json:"available"`
	CPUVendor    *string  `json:"cpu_vendor"`
	CPUModel     *string  `json:"cpu_model"`
	X86_64Level  *int     `json:"x86_64_level"`
}

type NodeTaint struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Effect string `json:"effect"`
}

type CreateNodeGroupRequest struct {
	Name         string            `json:"name"`
	InstanceType string            `json:"instance_type"`
	Count        int               `json:"count"`
	Labels       map[string]string `json:"labels,omitempty"`
	Taints       []NodeTaint       `json:"taints,omitempty"`

	// Autoscaling turns the Cluster Autoscaler on for the group from the
	// start. Omitted leaves the group at Count. The platform refuses it on
	// Proxmox VE, which also takes this shape.
	Autoscaling *NodeGroupAutoscalingRequest `json:"autoscaling,omitempty"`
}

type CreateHetznerClusterRequest struct {
	Name                string   `json:"name"`
	Description         *string  `json:"description,omitempty"`
	CredentialID        string   `json:"credential_id"`
	SSHKeyCredentialID  string   `json:"ssh_key_credential_id,omitempty"`
	SSHKeyCredentialIDs []string `json:"ssh_key_credential_ids,omitempty"`
	Location            string   `json:"location"`
	NetworkIPRange      string   `json:"network_ip_range"`
	SubnetRange         string   `json:"subnet_range"`
	BastionServerType   string   `json:"bastion_server_type,omitempty"`
	// BastionAllowedIPs narrows the bastion's SSH port to these IPv4
	// addresses or CIDRs, plus the platform's own egress. Omitted (nil)
	// keeps the bastion open, as on every platform before the field existed,
	// unless BastionSSHRestricted is true: that restricts the port to the
	// platform's own egress and the private networks with no address of the
	// caller's own. False stays off the wire, and a platform that predates
	// the member ignores it.
	BastionAllowedIPs      []string                 `json:"bastion_allowed_ips,omitempty"`
	BastionSSHRestricted   bool                     `json:"bastion_ssh_restricted,omitempty"`
	ControlPlaneCount      int                      `json:"control_plane_count"`
	ControlPlaneServerType string                   `json:"control_plane_server_type,omitempty"`
	WorkerCount            int                      `json:"worker_count"`
	WorkerServerType       string                   `json:"worker_server_type,omitempty"`
	Distribution           string                   `json:"distribution"`
	KubernetesVersion      *string                  `json:"kubernetes_version,omitempty"`
	EtcdTopology           string                   `json:"etcd_topology,omitempty"`
	EtcdNodeCount          int                      `json:"etcd_node_count,omitempty"`
	EtcdServerType         string                   `json:"etcd_server_type,omitempty"`
	NodeGroups             []CreateNodeGroupRequest `json:"node_groups,omitempty"`
	ExternalCloudProvider  bool                     `json:"external_cloud_provider"`
	IncludeNetworking      bool                     `json:"include_networking"`
	GatewayAPI             bool                     `json:"gateway_api,omitempty"`
	IncludeDNS             bool                     `json:"include_dns"`
	GitopsCredentialName   *string                  `json:"gitops_credential_name,omitempty"`
	GitopsRepository       *string                  `json:"gitops_repository,omitempty"`
	GitopsBranch           *string                  `json:"gitops_branch,omitempty"`
	Environment            *string                  `json:"environment,omitempty"`
	Criticality            *string                  `json:"criticality,omitempty"`

	CNI                   string       `json:"cni,omitempty"`
	CNIFeatures           *CNIFeatures `json:"cni_features,omitempty"`
	K3sDisabledComponents []string     `json:"k3s_disabled_components,omitempty"`

	// The GitOps source's provider: github when omitted, or bitbucket_cloud,
	// whose repository is named by GitopsWorkspace and GitopsRepoSlug
	// (GitopsRepository is then their "workspace/repo_slug").
	GitopsProvider  *string `json:"gitops_provider,omitempty"`
	GitopsWorkspace *string `json:"gitops_workspace,omitempty"`
	GitopsRepoSlug  *string `json:"gitops_repo_slug,omitempty"`
}

type CreateHetznerClusterResponse struct {
	ClusterID string `json:"cluster_id"`
	Name      string `json:"name"`
	// ServerTypes names the server type each provisioned role got,
	// including the ones the platform picked from the location's live
	// availability for roles the request left empty. Absent from older
	// platform versions.
	ServerTypes *HetznerRoleServerTypes `json:"server_types,omitempty"`
}

// HetznerRoleServerTypes is the server type per cluster role of a Hetzner
// create. Worker is empty when the cluster was created with node groups,
// and Etcd is empty unless the etcd topology is external.
type HetznerRoleServerTypes struct {
	Bastion      string `json:"bastion,omitempty"`
	ControlPlane string `json:"control_plane,omitempty"`
	Worker       string `json:"worker,omitempty"`
	Etcd         string `json:"etcd,omitempty"`
}

// Summary renders the roles that carry a type in the order bastion,
// control plane, etcd, worker: "bastion cx23, control plane cpx32, worker
// cx23". Empty when none do.
func (serverTypes HetznerRoleServerTypes) Summary() string {
	parts := []string{}
	for _, role := range []struct{ label, serverType string }{
		{"bastion", serverTypes.Bastion},
		{"control plane", serverTypes.ControlPlane},
		{"etcd", serverTypes.Etcd},
		{"worker", serverTypes.Worker},
	} {
		if role.serverType != "" {
			parts = append(parts, role.label+" "+role.serverType)
		}
	}
	return strings.Join(parts, ", ")
}

type DeprovisionHetznerClusterResponse struct {
	Success     bool    `json:"success"`
	ClusterID   string  `json:"cluster_id"`
	OperationID *string `json:"operation_id,omitempty"`
}

type WorkerCountResult struct {
	WorkerCount int `json:"worker_count"`
	Min         int `json:"min"`
	Max         int `json:"max"`
}

type ScaleWorkersRequest struct {
	WorkerCount int `json:"worker_count"`
	// ForceDrain removes the workers a scale-down takes away without
	// honouring their pods' PodDisruptionBudgets (see DrainOptions).
	// Omitted when false.
	ForceDrain bool `json:"force_drain,omitempty"`
}

type ScaleWorkersResult struct {
	PreviousCount int `json:"previous_count"`
	NewCount      int `json:"new_count"`
}

type K8sVersionInfo struct {
	CurrentVersion *string `json:"current_version"`
	Distribution   string  `json:"distribution"`
}

type UpgradeK8sVersionRequest struct {
	TargetVersion string `json:"target_version"`
	// Force relaxes the PDB-respecting node drain to warn-and-continue.
	Force bool `json:"force,omitempty"`
}

type UpgradeK8sVersionResult struct {
	PreviousVersion *string `json:"previous_version"`
	NewVersion      string  `json:"new_version"`
	NodesAffected   int     `json:"nodes_affected"`
	OperationID     *string `json:"operation_id,omitempty"`
}

func (c *Client) CreateHetznerCluster(req CreateHetznerClusterRequest) (*CreateHetznerClusterResponse, error) {
	url := c.BaseURL + "/api/v1/clusters/hetzner"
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
		return nil, newUnexpectedResponseErrorWithMessage(resp.StatusCode, fmt.Sprintf("create failed: status %d: %s", resp.StatusCode, redactedBodyForError(body, 500)))
	}

	var result CreateHetznerClusterResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

func (c *Client) DeprovisionHetznerCluster(clusterID string, options DeprovisionOptions) (*DeprovisionHetznerClusterResponse, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s", c.BaseURL, url.PathEscape(clusterID)) + options.query()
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
		return nil, newUnexpectedResponseErrorWithMessage(resp.StatusCode, fmt.Sprintf("deprovision failed: status %d: %s", resp.StatusCode, redactedBodyForError(body, 500)))
	}

	var result DeprovisionHetznerClusterResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

func (c *Client) StopHetznerCluster(clusterID string, options StopClusterOptions) (*ProviderStopClusterResponse, error) {
	return c.stopProviderCluster("hetzner", clusterID, options)
}

func (c *Client) StartHetznerCluster(clusterID string, options StartClusterOptions) (*ProviderStartClusterResult, error) {
	return c.startProviderCluster("hetzner", clusterID, options)
}

func (c *Client) GetHetznerWorkerCount(clusterID string) (*WorkerCountResult, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s/worker-count", c.BaseURL, url.PathEscape(clusterID))
	var result WorkerCountResult
	if err := c.getJSON(url, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) GetHetznerK8sVersion(clusterID string) (*K8sVersionInfo, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s/k8s-version", c.BaseURL, url.PathEscape(clusterID))
	var result K8sVersionInfo
	if err := c.getJSON(url, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) UpgradeHetznerK8sVersion(clusterID, targetVersion string, force bool) (*UpgradeK8sVersionResult, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s/upgrade-k8s-version", c.BaseURL, url.PathEscape(clusterID))
	return c.doUpgradeK8sVersion(url, targetVersion, force)
}

func (c *Client) ScaleHetznerWorkers(clusterID string, workerCount int, drainOptions DrainOptions) (*ScaleWorkersResult, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s/scale-workers", c.BaseURL, url.PathEscape(clusterID))
	return c.doScaleWorkers(url, workerCount, drainOptions)
}

type NodeGroupInfo struct {
	Name               string            `json:"name"`
	InstanceType       string            `json:"instance_type"`
	Count              int               `json:"count"`
	Min                int               `json:"min"`
	Max                int               `json:"max"`
	AutoscalingEnabled bool              `json:"autoscaling_enabled"`
	Labels             map[string]string `json:"labels"`
	Taints             []NodeTaint       `json:"taints"`
	// AvailabilityZones lists the zones the group's nodes were requested
	// into, on OVH 3-AZ regions. Empty for every provider without zone
	// placement, for a group created before it existed, and against a
	// platform that predates the field.
	AvailabilityZones []string `json:"availability_zones,omitempty"`
	// Zones is the same listing for an UpCloud multi-zone cluster: the
	// distinct zones of the pool the group's nodes were placed in.
	Zones []string `json:"zones,omitempty"`
	// JoinedCount is how many of the counted workers are Kubernetes
	// nodes. Count is the platform's worker records, and a record can
	// exist with no node behind it; this is the listing-side sign of that.
	// Nil when the platform cannot tell (empty node mirror, stopped
	// cluster, AWS) and against a platform that predates the field.
	JoinedCount *int `json:"joined_count,omitempty"`
	// UnregisteredWorkers names the counted workers that have no
	// Kubernetes node behind them.
	UnregisteredWorkers []string `json:"unregistered_workers,omitempty"`
	// DiskGibibytes is the root disk size the group's servers are created
	// with (Ankra Cloud and AWS). Omitted when an Ankra Cloud group chose
	// none and its servers take their plan's included disk.
	DiskGibibytes int `json:"disk_gibibytes,omitempty"`
	// DiskTier is the storage tier of the group's servers' root disks
	// (Ankra Cloud). Omitted when the group chose none.
	DiskTier string `json:"disk_tier,omitempty"`
	// DiskType is the EBS volume type of the group's servers' root volumes
	// (AWS). Omitted when the group chose none and its servers boot gp3, and
	// against a platform that predates the field.
	DiskType string `json:"disk_type,omitempty"`
	// CPUPool is the Ankra Cloud CPU pool the group pins its servers to.
	// Omitted when the group pinned none, and against a platform that
	// predates the field.
	CPUPool string `json:"cpu_pool,omitempty"`
}

type NodeGroupListResult struct {
	NodeGroups []NodeGroupInfo `json:"node_groups"`
}

type AddNodeGroupRequest struct {
	Name         string            `json:"name"`
	InstanceType string            `json:"instance_type"`
	Count        int               `json:"count"`
	Labels       map[string]string `json:"labels,omitempty"`
	Taints       []NodeTaint       `json:"taints,omitempty"`
	// AvailabilityZone pins every node of the group to one zone: on OVH 3-AZ
	// regions, and on AWS, where it must be a zone of the cluster's node
	// subnets. Omitted spreads the group across the cluster's zone pool when
	// it has one, and leaves placement to the provider when it does not.
	AvailabilityZone string `json:"availability_zone,omitempty"`
	// Zone pins every node of the group to one zone of an UpCloud
	// multi-zone cluster's pool. Omitted spreads the group across the pool.
	Zone string `json:"zone,omitempty"`
	// UserData is the group's opaque cloud-init document (OVH clusters
	// only), applied verbatim at first boot by every instance the group
	// ever creates, replacements included. The platform sends no cloud-init
	// of its own, and refuses documents over 65535 bytes.
	UserData string `json:"user_data,omitempty"`
	// DiskGibibytes is the root disk size of every server the group creates,
	// scale-ups included (Ankra Cloud and AWS clusters; the platform refuses
	// it for other providers). Omitted, each server takes its plan's
	// included disk on Ankra Cloud and the cluster's root volume size on
	// AWS.
	DiskGibibytes int `json:"disk_gibibytes,omitempty"`
	// DiskTier is the storage tier of every server's root disk the group
	// creates, scale-ups included (Ankra Cloud clusters only): local-nvme,
	// standard, maxiops or hdd. Omitted, the zone's default tier applies.
	DiskTier string `json:"disk_tier,omitempty"`
	// DiskType is the EBS volume type of every server's root volume the
	// group creates, scale-ups included (AWS clusters only): gp3 or gp2.
	// Omitted, the volume is gp3.
	DiskType string `json:"disk_type,omitempty"`
	// CPUPool pins every server the group creates, scale-ups included, to one
	// CPU pool of the cluster's zone (Ankra Cloud clusters only), for example
	// a pool of x86-64 level 3 for workloads that need AVX2. Omitted, the
	// Cloud places each server.
	CPUPool string `json:"cpu_pool,omitempty"`
	// Autoscaling turns the Cluster Autoscaler on for the group in the same
	// request that adds it, at a day-2 add or in a create's node_groups, so
	// the group never runs without its bounds between two calls. Omitted
	// leaves the group at Count. The platform refuses it on Proxmox VE and
	// HPE Morpheus clusters.
	Autoscaling *NodeGroupAutoscalingRequest `json:"autoscaling,omitempty"`
}

type AddNodeGroupResult struct {
	GroupName string `json:"group_name"`
	Count     int    `json:"count"`
}

type ScaleNodeGroupRequest struct {
	Count int `json:"count"`
	// ForceDrain removes the nodes a scale-down takes away without
	// honouring their pods' PodDisruptionBudgets (see DrainOptions).
	// Omitted when false.
	ForceDrain bool `json:"force_drain,omitempty"`
	// RemoveNodes names the nodes a scale-down removes instead of the ones
	// the platform picks (see DrainOptions). Omitted when empty.
	RemoveNodes []string `json:"remove_nodes,omitempty"`
}

type ScaleNodeGroupResult struct {
	GroupName     string `json:"group_name"`
	PreviousCount int    `json:"previous_count"`
	NewCount      int    `json:"new_count"`
}

type UpdateInstanceTypeRequest struct {
	InstanceType string `json:"instance_type"`
}

// UpdateNodeGroupInstanceTypeRequest is the PUT .../node-groups/{group}/
// instance-type body. It is UpdateInstanceTypeRequest (the bastion resize's
// body) plus force_drain, which only the node-group resize reads: a resize
// power-cycles every node in the group and drains each one first.
type UpdateNodeGroupInstanceTypeRequest struct {
	InstanceType string `json:"instance_type"`
	// ForceDrain drains each node before its resize without honouring its
	// pods' PodDisruptionBudgets (see DrainOptions). Omitted when false.
	ForceDrain bool `json:"force_drain,omitempty"`
}

type UpdateLabelsRequest struct {
	Labels map[string]string `json:"labels"`
}

type UpdateTaintsRequest struct {
	Taints []NodeTaint `json:"taints"`
}

type UpdateNodeGroupResult struct {
	GroupName string `json:"group_name"`
	Updated   int    `json:"updated"`
	// OperationID is the operation an instance-type change started to
	// resize the group's nodes, which it does after answering. It is unset
	// when the change started none (a stopped cluster applies it on start,
	// and a group being created or already being changed takes it up in
	// that work), and on a labels or taints change, which answers none.
	OperationID *string `json:"operation_id,omitempty"`
	// Notice is set by an instance-type change that is not the in-place
	// resize the caller asked for: an UpCloud plan in another family than
	// the nodes' current one replaces each node instead.
	Notice string `json:"notice,omitempty"`
}

type DeleteNodeGroupResult struct {
	GroupName string `json:"group_name"`
	Deleted   int    `json:"deleted"`
}

// NodeGroupAutoscalingRequest is the PUT .../node-groups/{g}/autoscaling
// body (Cluster Autoscaler min/max bounds). Both bounds are always sent: the
// platform does not keep the recorded bound for one the body leaves out, it
// saves its default (min_count 1, max_count 100) in its place, so the caller
// sends the bound it means to keep (ankra-v3qdto.6). min_count 0
// (scale-to-zero) is accepted where the platform can size a node from the
// group's instance type and the cluster's agent serves the node template.
type NodeGroupAutoscalingRequest struct {
	Enabled  bool `json:"enabled"`
	MinCount int  `json:"min_count"`
	MaxCount int  `json:"max_count"`
	// RemoveNodes names the nodes the scale-down to a lowered MaxCount
	// removes instead of the least busy ones, exactly as many as it removes.
	// Omitted when empty.
	RemoveNodes []string `json:"remove_nodes,omitempty"`
}

// NodeGroupAutoscalingResult is the GET/PUT autoscaling response body. The
// members after MaxCount are the PUT's only: what the write does to the
// group's node count. A max_count below the group's node count scales the
// group down to it, a min_count above it scales the group up to it.
type NodeGroupAutoscalingResult struct {
	GroupName string `json:"group_name"`
	Enabled   bool   `json:"enabled"`
	MinCount  int    `json:"min_count"`
	MaxCount  int    `json:"max_count"`
	// NodeCount is the group's node count when the write was made.
	NodeCount *int `json:"node_count,omitempty"`
	// TargetCount is the node count the write moves the group to.
	TargetCount *int `json:"target_count,omitempty"`
	// OperationID is the operation applying the write; nil when none was
	// created now.
	OperationID *string `json:"operation_id,omitempty"`
	// Message says in words what will happen to the group.
	Message string `json:"message,omitempty"`
	// ScaleDownHold is set by the read while the platform keeps the group's
	// nodes because the provider has just refused it one; nil otherwise.
	ScaleDownHold *NodeGroupScaleDownHold `json:"scale_down_hold,omitempty"`
}

// NodeGroupScaleDownHold is a held group's hold: the provider's refusal, when
// it last refused, when the hold ends unless it refuses again, and the hold
// in one sentence.
type NodeGroupScaleDownHold struct {
	Reason    string    `json:"reason"`
	RefusedAt time.Time `json:"refused_at"`
	Until     time.Time `json:"until"`
	Message   string    `json:"message"`
}

// ChangesNodeCount reports whether the write moves the group to another
// node count.
func (result NodeGroupAutoscalingResult) ChangesNodeCount() bool {
	return result.NodeCount != nil && result.TargetCount != nil && *result.NodeCount != *result.TargetCount
}

func (c *Client) ListHetznerNodeGroups(clusterID string) (*NodeGroupListResult, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s/node-groups", c.BaseURL, url.PathEscape(clusterID))
	var result NodeGroupListResult
	if err := c.getJSON(endpoint, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) AddHetznerNodeGroup(ctx context.Context, clusterID string, req AddNodeGroupRequest, wait bool) (*AddNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s/node-groups", c.BaseURL, url.PathEscape(clusterID))
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doAddNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) ScaleHetznerNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions DrainOptions, wait bool) (*ScaleNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s/node-groups/%s/scale", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(drainOptions.scaleNodeGroupRequest(count))
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doScaleNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) UpdateHetznerNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions DrainOptions, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s/node-groups/%s/instance-type", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(UpdateNodeGroupInstanceTypeRequest{InstanceType: instanceType, ForceDrain: drainOptions.ForceDrain})
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) UpdateHetznerNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s/node-groups/%s/labels", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(UpdateLabelsRequest{Labels: labels})
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) UpdateHetznerNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []NodeTaint, wait bool) (*UpdateNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s/node-groups/%s/taints", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(UpdateTaintsRequest{Taints: taints})
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroup(ctx, endpoint, payload, wait)
}

func (c *Client) DeleteHetznerNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions DrainOptions, wait bool) (*DeleteNodeGroupResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s/node-groups/%s", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	return c.doDeleteNodeGroup(ctx, endpoint, drainOptions, wait)
}

func (c *Client) GetHetznerNodeGroupAutoscaling(clusterID, groupName string) (*NodeGroupAutoscalingResult, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s/node-groups/%s/autoscaling", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	return c.doGetNodeGroupAutoscaling(endpoint)
}

func (c *Client) UpdateHetznerNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, req NodeGroupAutoscalingRequest, wait bool) (*NodeGroupAutoscalingResult, bool, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s/node-groups/%s/autoscaling", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(groupName))
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}
	return c.doUpdateNodeGroupAutoscaling(ctx, endpoint, payload, groupName, req, wait)
}

func (c *Client) doGetNodeGroupAutoscaling(url string) (*NodeGroupAutoscalingResult, error) {
	var result NodeGroupAutoscalingResult
	if err := c.getJSON(url, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// doUpdateNodeGroupAutoscaling answers the write's result, or, for a write
// the platform accepted without waiting, nil and true - unless the accepted
// answer already says what the write does (a platform that finished it
// inside its verdict window), which is then answered with true and the
// group name and bounds of the request that was accepted, so a structured
// rendering of it never shows zero bounds.
func (c *Client) doUpdateNodeGroupAutoscaling(ctx context.Context, url string, payload []byte, groupName string,
	request NodeGroupAutoscalingRequest, wait bool) (*NodeGroupAutoscalingResult, bool, error) {
	var result NodeGroupAutoscalingResult
	accepted, writeError := c.doJSONWriteRequestAccepted(ctx, http.MethodPut, url, payload, wait, &result)
	if writeError != nil {
		return nil, false, writeError
	}
	if accepted != nil {
		if accepted.Message == "" && accepted.OperationID == "" {
			return nil, true, nil
		}
		acceptedResult := &NodeGroupAutoscalingResult{
			GroupName:   groupName,
			Enabled:     request.Enabled,
			MinCount:    request.MinCount,
			MaxCount:    request.MaxCount,
			NodeCount:   accepted.NodeCount,
			TargetCount: accepted.TargetCount,
			Message:     accepted.Message,
		}
		if accepted.OperationID != "" {
			operationID := accepted.OperationID
			acceptedResult.OperationID = &operationID
		}
		return acceptedResult, true, nil
	}
	return &result, false, nil
}

func (c *Client) doAddNodeGroup(ctx context.Context, url string, payload []byte, wait bool) (*AddNodeGroupResult, bool, error) {
	var result AddNodeGroupResult
	submitted, err := c.doJSONWriteRequest(ctx, http.MethodPost, url, payload, wait, &result)
	if err != nil {
		return nil, false, err
	}
	if submitted {
		return nil, true, nil
	}
	return &result, false, nil
}

func (c *Client) doScaleNodeGroup(ctx context.Context, url string, payload []byte, wait bool) (*ScaleNodeGroupResult, bool, error) {
	var result ScaleNodeGroupResult
	submitted, err := c.doJSONWriteRequest(ctx, http.MethodPut, url, payload, wait, &result)
	if err != nil {
		return nil, false, err
	}
	if submitted {
		return nil, true, nil
	}
	return &result, false, nil
}

func (c *Client) doUpdateNodeGroup(ctx context.Context, url string, payload []byte, wait bool) (*UpdateNodeGroupResult, bool, error) {
	var result UpdateNodeGroupResult
	submitted, err := c.doJSONWriteRequest(ctx, http.MethodPut, url, payload, wait, &result)
	if err != nil {
		return nil, false, err
	}
	if submitted {
		return nil, true, nil
	}
	return &result, false, nil
}

// doDeleteNodeGroup deletes the node group at url. The delete has no body,
// so a forced drain rides on the force_drain query flag.
func (c *Client) doDeleteNodeGroup(ctx context.Context, url string, drainOptions DrainOptions, wait bool) (*DeleteNodeGroupResult, bool, error) {
	var result DeleteNodeGroupResult
	submitted, err := c.doJSONWriteRequest(ctx, http.MethodDelete, url+drainOptions.query(), nil, wait, &result)
	if err != nil {
		return nil, false, err
	}
	if submitted {
		return nil, true, nil
	}
	return &result, false, nil
}

func (c *Client) doScaleWorkers(url string, workerCount int, drainOptions DrainOptions) (*ScaleWorkersResult, error) {
	payload, err := json.Marshal(ScaleWorkersRequest{WorkerCount: workerCount, ForceDrain: drainOptions.ForceDrain})
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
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
		return nil, newUnexpectedResponseErrorWithMessage(resp.StatusCode, fmt.Sprintf("scale failed: status %d: %s", resp.StatusCode, redactedBodyForError(body, 500)))
	}

	var result ScaleWorkersResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

func (c *Client) doUpgradeK8sVersion(url, targetVersion string, force bool) (*UpgradeK8sVersionResult, error) {
	payload, err := json.Marshal(UpgradeK8sVersionRequest{TargetVersion: targetVersion, Force: force})
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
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
		return nil, newUnexpectedResponseErrorWithMessage(resp.StatusCode, fmt.Sprintf("upgrade failed: status %d: %s", resp.StatusCode, redactedBodyForError(body, 500)))
	}

	var result UpgradeK8sVersionResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

func (c *Client) ListHetznerLocations(credentialID string) ([]HetznerLocation, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/hetzner/locations?credential_id=%s", c.BaseURL, url.QueryEscape(credentialID))
	var result []HetznerLocation
	if err := c.getJSON(endpoint, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// ListHetznerClusterServerTypes reads the server types under an existing
// cluster's own credential, with availability in the cluster's location.
func (c *Client) ListHetznerClusterServerTypes(clusterID string) ([]HetznerServerType, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/hetzner/%s/server-types", c.BaseURL, url.PathEscape(clusterID))
	var result []HetznerServerType
	if getError := c.getJSON(endpoint, &result); getError != nil {
		return nil, getError
	}
	return result, nil
}

func (c *Client) ListHetznerServerTypes(credentialID, location string) ([]HetznerServerType, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/hetzner/server-types?credential_id=%s", c.BaseURL, url.QueryEscape(credentialID))
	if location != "" {
		endpoint += "&location=" + url.QueryEscape(location)
	}
	var result []HetznerServerType
	if err := c.getJSON(endpoint, &result); err != nil {
		return nil, err
	}
	return result, nil
}
