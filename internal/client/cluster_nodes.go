package client

import (
	"fmt"
	"net/http"
	"net/url"
)

type NodeSummary struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind"`
	Name         string  `json:"name"`
	Role         *string `json:"role,omitempty"`
	NodeGroup    *string `json:"node_group,omitempty"`
	InstanceType string  `json:"instance_type"`
	Location     string  `json:"location"`
	State        string  `json:"state"`
	PrivateIP    *string `json:"private_ip,omitempty"`
	IsDeleted    bool    `json:"is_deleted"`
	CreatedAt    string  `json:"created_at"`
	UpdatedAt    string  `json:"updated_at"`
	// ProviderStatus / ProviderPowerState surface the cloud provider's live
	// status (e.g. OVH ACTIVE/SHUTOFF/ERROR) as last recorded by the
	// provider's read job; nil until the first read, or always nil for
	// providers without one. They print as null rather than vanish from
	// -o json, so a script reads the same key list for every node.
	ProviderStatus     *string `json:"provider_status"`
	ProviderPowerState *string `json:"provider_power_state"`
	// KubernetesVersion is the kubelet version the platform last observed
	// on the machine; nil for the bastion or gateway and for a node that
	// has not reported one.
	KubernetesVersion *string `json:"kubernetes_version"`
	// PublicIP is the address the platform recorded for the machine; nil
	// for a machine that has none (nodes behind the bastion) and for an
	// address attached to the server outside Ankra.
	PublicIP *string `json:"public_ip"`
	// AvailabilityZone is the zone the machine runs in (eu-west-par-a); on
	// OVH and AWS Location is the region, which spans several zones.
	// AvailabilityZoneSource says where the platform read it: "provider",
	// "location", "kubernetes", or "requested" when only the node group
	// asked for it. Both are nil when the platform knows no zone, and
	// against a platform that does not serve the fields yet.
	AvailabilityZone       *string `json:"availability_zone"`
	AvailabilityZoneSource *string `json:"availability_zone_source"`
	// CPUPool is the Ankra Cloud CPU pool the Cloud placed the server in,
	// which decides the CPU its workloads see; nil on other providers, for
	// a server whose create recorded no pool, and from an older Ankra API.
	CPUPool *string `json:"cpu_pool"`
}

// AvailabilityZoneSourceRequested is the availability_zone_source the
// platform answers when a node's zone is only the one its definition asked
// for: the provider has not confirmed the node runs there. A node whose
// Kubernetes zone label names that same zone stays "requested", because the
// platform can have written that label from the request.
const AvailabilityZoneSourceRequested = "requested"

type NodeListResult struct {
	Nodes []NodeSummary `json:"nodes"`
}

type NodeDetail struct {
	ID            string                 `json:"id"`
	Kind          string                 `json:"kind"`
	Name          string                 `json:"name"`
	Role          *string                `json:"role,omitempty"`
	NodeGroup     *string                `json:"node_group,omitempty"`
	State         string                 `json:"state"`
	IsDeleted     bool                   `json:"is_deleted"`
	CreatedAt     string                 `json:"created_at"`
	UpdatedAt     string                 `json:"updated_at"`
	Definition    map[string]interface{} `json:"definition"`
	Info          map[string]interface{} `json:"info,omitempty"`
	Data          map[string]interface{} `json:"data,omitempty"`
	Dependencies  map[string][]string    `json:"dependencies"`
	Relationships map[string][]string    `json:"relationships"`
	Groups        map[string][]string    `json:"groups"`
}

func (c *Client) ListHetznerClusterNodes(clusterID string) (*NodeListResult, error) {
	return c.listClusterNodes("hetzner", clusterID)
}

func (c *Client) ListOvhClusterNodes(clusterID string) (*NodeListResult, error) {
	return c.listClusterNodes("ovh", clusterID)
}

func (c *Client) ListUpcloudClusterNodes(clusterID string) (*NodeListResult, error) {
	return c.listClusterNodes("upcloud", clusterID)
}

func (c *Client) ListDigitaloceanClusterNodes(clusterID string) (*NodeListResult, error) {
	return c.listClusterNodes("digitalocean", clusterID)
}

func (c *Client) GetHetznerClusterNode(clusterID, nodeID string) (*NodeDetail, error) {
	return c.getClusterNode("hetzner", clusterID, nodeID)
}

func (c *Client) GetOvhClusterNode(clusterID, nodeID string) (*NodeDetail, error) {
	return c.getClusterNode("ovh", clusterID, nodeID)
}

func (c *Client) GetUpcloudClusterNode(clusterID, nodeID string) (*NodeDetail, error) {
	return c.getClusterNode("upcloud", clusterID, nodeID)
}

func (c *Client) GetDigitaloceanClusterNode(clusterID, nodeID string) (*NodeDetail, error) {
	return c.getClusterNode("digitalocean", clusterID, nodeID)
}

// RestartNodeResult reports the operation scheduled to restart a node.
type RestartNodeResult struct {
	OperationID string `json:"operation_id"`
	NodeID      string `json:"node_id"`
	JobName     string `json:"job_name"`
}

func (c *Client) RestartHetznerClusterNode(clusterID, nodeID string) (*RestartNodeResult, error) {
	return c.restartClusterNode("hetzner", clusterID, nodeID)
}

func (c *Client) RestartOvhClusterNode(clusterID, nodeID string) (*RestartNodeResult, error) {
	return c.restartClusterNode("ovh", clusterID, nodeID)
}

func (c *Client) RestartUpcloudClusterNode(clusterID, nodeID string) (*RestartNodeResult, error) {
	return c.restartClusterNode("upcloud", clusterID, nodeID)
}

func (c *Client) RestartDigitaloceanClusterNode(clusterID, nodeID string) (*RestartNodeResult, error) {
	return c.restartClusterNode("digitalocean", clusterID, nodeID)
}

func (c *Client) RestartProxmoxClusterNode(clusterID, nodeID string) (*RestartNodeResult, error) {
	return c.restartClusterNode("proxmox", clusterID, nodeID)
}

// NodeCloudInitLogResult mirrors the platform's NodeRemediationResult wire
// shape for the cloud-init log fetch. When the SSH round trip finishes
// within the platform's wait budget, Completed is true and Report carries
// cloud_init_status / log_tail; otherwise the operation ids are the poll
// handle.
type NodeCloudInitLogResult struct {
	OperationID  string                 `json:"operation_id"`
	StepID       string                 `json:"step_id"`
	NodeID       string                 `json:"node_id"`
	JobName      string                 `json:"job_name"`
	Status       string                 `json:"status"`
	Completed    bool                   `json:"completed"`
	Attached     bool                   `json:"attached_to_existing_run,omitempty"`
	Report       map[string]interface{} `json:"report,omitempty"`
	ErrorExcerpt string                 `json:"error_excerpt,omitempty"`
}

func (c *Client) HetznerNodeCloudInitLog(clusterID, nodeID string) (*NodeCloudInitLogResult, error) {
	return c.nodeCloudInitLog("hetzner", clusterID, nodeID)
}

func (c *Client) OvhNodeCloudInitLog(clusterID, nodeID string) (*NodeCloudInitLogResult, error) {
	return c.nodeCloudInitLog("ovh", clusterID, nodeID)
}

func (c *Client) UpcloudNodeCloudInitLog(clusterID, nodeID string) (*NodeCloudInitLogResult, error) {
	return c.nodeCloudInitLog("upcloud", clusterID, nodeID)
}

func (c *Client) DigitaloceanNodeCloudInitLog(clusterID, nodeID string) (*NodeCloudInitLogResult, error) {
	return c.nodeCloudInitLog("digitalocean", clusterID, nodeID)
}

func (c *Client) ScalewayNodeCloudInitLog(clusterID, nodeID string) (*NodeCloudInitLogResult, error) {
	return c.nodeCloudInitLog("scaleway", clusterID, nodeID)
}

// nodeCloudInitLog fetches the node's cloud-init status and output-log tail
// over the platform's bastion SSH lane. POST because the fetch runs as a
// tracked execution; repeated calls attach to an in-flight run rather than
// dispatching duplicates.
func (c *Client) nodeCloudInitLog(provider, clusterID, nodeID string) (*NodeCloudInitLogResult, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/%s/%s/nodes/%s/cloud-init-log", c.BaseURL, url.PathEscape(provider), url.PathEscape(clusterID), url.PathEscape(nodeID))
	var result NodeCloudInitLogResult
	if err := c.sendJSON(http.MethodPost, url, nil, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// restartClusterNode schedules a one-shot restart operation. Unlike the
// node-group writes, this endpoint has no async accept/wait contract - it
// always runs synchronously and answers 200 with the scheduled operation.
func (c *Client) restartClusterNode(provider, clusterID, nodeID string) (*RestartNodeResult, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/%s/%s/nodes/%s/restart", c.BaseURL, url.PathEscape(provider), url.PathEscape(clusterID), url.PathEscape(nodeID))
	var result RestartNodeResult
	if err := c.sendJSON(http.MethodPost, url, nil, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) listClusterNodes(provider, clusterID string) (*NodeListResult, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/%s/%s/nodes", c.BaseURL, url.PathEscape(provider), url.PathEscape(clusterID))
	var result NodeListResult
	if err := c.getJSON(url, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) getClusterNode(provider, clusterID, nodeID string) (*NodeDetail, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/%s/%s/nodes/%s", c.BaseURL, url.PathEscape(provider), url.PathEscape(clusterID), url.PathEscape(nodeID))
	var result NodeDetail
	if err := c.getJSON(url, &result); err != nil {
		return nil, err
	}
	return &result, nil
}
