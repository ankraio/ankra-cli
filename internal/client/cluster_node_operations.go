package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// The error_code values a node operation is refused with.
const (
	NodeNotFoundErrorCode                = "NODE_NOT_FOUND"
	NodeOperationConflictErrorCode       = "NODE_OPERATION_CONFLICT"
	NodeOperationUnsupportedErrorCode    = "NODE_OPERATION_UNSUPPORTED"
	NodeOperationSupportUnknownErrorCode = "NODE_OPERATION_SUPPORT_UNKNOWN"
)

// The states of a console read or a diagnosis. A running one has not
// answered yet; repeating the call attaches to the same run.
const (
	NodeReadCompleted = "completed"
	NodeReadRunning   = "running"
	NodeReadFailed    = "failed"
)

// ClusterNodeEnvelope names the cluster a node answer is about. Family is the
// lane that answered: provisioned, managed, none or unknown.
type ClusterNodeEnvelope struct {
	ClusterID   string `json:"cluster_id"`
	ClusterKind string `json:"cluster_kind"`
	Family      string `json:"family"`
}

// ClusterNodeCapability says whether a cluster has one node operation:
// supported, unsupported or unknown. Reason is nil when it is supported.
type ClusterNodeCapability struct {
	Status string  `json:"status"`
	Reason *string `json:"reason"`
}

// ClusterNodeCapabilities answers every node operation of a cluster.
type ClusterNodeCapabilities struct {
	List     ClusterNodeCapability `json:"list"`
	Get      ClusterNodeCapability `json:"get"`
	Restart  ClusterNodeCapability `json:"restart"`
	Console  ClusterNodeCapability `json:"console"`
	Diagnose ClusterNodeCapability `json:"diagnose"`
}

// ClusterNodeCapabilitiesResult answers GET .../nodes/capabilities.
type ClusterNodeCapabilitiesResult struct {
	RawDocument `json:"-" yaml:"-"`
	ClusterNodeEnvelope
	Capabilities ClusterNodeCapabilities `json:"capabilities"`
}

// ClusterNode is one node of a cluster of any kind. A nil field is not known
// for that kind of cluster, never a negative answer. ID is the platform's id
// of a provisioned node, ServerID the provider's id of a managed one.
// KubernetesReady is ready, not_ready or unknown, and nil for a machine that
// runs no kubelet (the bastion or gateway).
type ClusterNode struct {
	Name                   string  `json:"name"`
	ID                     *string `json:"id"`
	ServerName             *string `json:"server_name"`
	ServerID               *string `json:"server_id"`
	Kind                   *string `json:"kind"`
	Role                   *string `json:"role"`
	NodeGroup              *string `json:"node_group"`
	InstanceType           *string `json:"instance_type"`
	Location               *string `json:"location"`
	State                  string  `json:"state"`
	KubernetesReady        *string `json:"kubernetes_ready"`
	KubernetesReadySince   *string `json:"kubernetes_ready_since"`
	KubernetesVersion      *string `json:"kubernetes_version"`
	PrivateIP              *string `json:"private_ip"`
	PublicIP               *string `json:"public_ip"`
	AvailabilityZone       *string `json:"availability_zone"`
	AvailabilityZoneSource *string `json:"availability_zone_source"`
	ProviderStatus         *string `json:"provider_status"`
	ProviderPowerState     *string `json:"provider_power_state"`
	CPUPool                *string `json:"cpu_pool"`
	CreatedAt              *string `json:"created_at"`
	UpdatedAt              *string `json:"updated_at"`
}

// ClusterNodeListResult answers GET .../nodes.
type ClusterNodeListResult struct {
	RawDocument `json:"-" yaml:"-"`
	ClusterNodeEnvelope
	Nodes []ClusterNode `json:"nodes"`
}

// ClusterNodeResult answers GET .../nodes/{node}. Detail is the platform's
// record of a provisioned node, nil for a managed one.
type ClusterNodeResult struct {
	RawDocument `json:"-" yaml:"-"`
	ClusterNodeEnvelope
	Node   ClusterNode `json:"node"`
	Detail *NodeDetail `json:"detail"`
}

// ClusterNodeReference names the node an operation ran on.
type ClusterNodeReference struct {
	Node     string  `json:"node"`
	NodeID   *string `json:"node_id"`
	ServerID *string `json:"server_id"`
}

// ClusterNodeRestartResult is an accepted restart. OperationID is the Ankra
// operation to follow, ProviderOperationID the provider's own when it has one.
type ClusterNodeRestartResult struct {
	RawDocument `json:"-" yaml:"-"`
	ClusterNodeEnvelope
	ClusterNodeReference
	OperationID         string  `json:"operation_id"`
	ProviderOperationID *string `json:"provider_operation_id"`
	Status              string  `json:"status"`
}

// ClusterNodeReadOutcome is how a console read or a diagnosis stands.
// OperationID is nil for a read that runs no operation.
type ClusterNodeReadOutcome struct {
	Status                 string  `json:"status"`
	OperationID            *string `json:"operation_id"`
	IsAttachedToEarlierRun bool    `json:"is_attached_to_earlier_run"`
	Error                  *string `json:"error"`
}

// ClusterNodeConsoleResult is the tail of a node's serial console. Console is
// nil until the read completed; IsTruncated is nil when it is not known
// whether the console holds more. TailedToLines is set by the CLI's --lines,
// never by the platform.
type ClusterNodeConsoleResult struct {
	RawDocument `json:"-" yaml:"-"`
	ClusterNodeEnvelope
	ClusterNodeReference
	ClusterNodeReadOutcome
	Console       *string `json:"console"`
	IsTruncated   *bool   `json:"is_truncated"`
	TailedToLines int     `json:"tailed_to_lines,omitempty"`
}

// ClusterNodeDiagnosisResult is a read-only diagnosis. Source says what it
// was read from: ssh fills Report, serial_console fills Console.
type ClusterNodeDiagnosisResult struct {
	RawDocument `json:"-" yaml:"-"`
	ClusterNodeEnvelope
	ClusterNodeReference
	ClusterNodeReadOutcome
	Source      string         `json:"source"`
	Report      map[string]any `json:"report"`
	Console     *string        `json:"console"`
	IsTruncated *bool          `json:"is_truncated"`
}

// ReadClusterNodeCapabilities reads which node operations a cluster has.
func (c *Client) ReadClusterNodeCapabilities(ctx context.Context, clusterID string) (*ClusterNodeCapabilitiesResult, error) {
	requestURL := fmt.Sprintf("%s/api/v1/clusters/%s/nodes/capabilities", c.BaseURL, url.PathEscape(clusterID))
	var result ClusterNodeCapabilitiesResult
	if requestError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// ReadClusterNodes lists the nodes of a cluster of any kind.
func (c *Client) ReadClusterNodes(ctx context.Context, clusterID string) (*ClusterNodeListResult, error) {
	requestURL := fmt.Sprintf("%s/api/v1/clusters/%s/nodes", c.BaseURL, url.PathEscape(clusterID))
	var result ClusterNodeListResult
	if requestError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// ReadClusterNode reads one node. node is its Kubernetes node name, and for a
// provisioned node also its server name or its id.
func (c *Client) ReadClusterNode(ctx context.Context, clusterID string, node string) (*ClusterNodeResult, error) {
	requestURL := fmt.Sprintf("%s/api/v1/clusters/%s/nodes/%s", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(node))
	var result ClusterNodeResult
	if requestError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// RestartClusterNode restarts the server behind one node. The platform asks
// some providers while the request is open, so the call rides the slow-write
// transport, and a timeout is an unknown outcome rather than a failure.
func (c *Client) RestartClusterNode(ctx context.Context, clusterID string, node string) (*ClusterNodeRestartResult, error) {
	requestURL := fmt.Sprintf("%s/api/v1/clusters/%s/nodes/%s/restart", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(node))
	var result ClusterNodeRestartResult
	if requestError := c.sendJSONSlow(ctx, http.MethodPost, requestURL, nil, &result); requestError != nil {
		return nil, unknownOutcome(requestError, "restarting the node",
			"ankra cluster operations list --cluster "+clusterID,
			"restart the server a second time")
	}
	return &result, nil
}

// ReadClusterNodeConsole reads the tail of a node's serial console, or
// attaches to the read already running. ctx bounds the wait.
func (c *Client) ReadClusterNodeConsole(ctx context.Context, clusterID string, node string) (*ClusterNodeConsoleResult, error) {
	requestURL := fmt.Sprintf("%s/api/v1/clusters/%s/nodes/%s/console", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(node))
	var result ClusterNodeConsoleResult
	if requestError := c.sendJSONSlow(ctx, http.MethodGet, requestURL, nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// DiagnoseNodeOfCluster diagnoses a node without changing it, or attaches to
// the diagnosis already running. ctx bounds the wait.
func (c *Client) DiagnoseNodeOfCluster(ctx context.Context, clusterID string, node string) (*ClusterNodeDiagnosisResult, error) {
	requestURL := fmt.Sprintf("%s/api/v1/clusters/%s/nodes/%s/diagnose", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(node))
	var result ClusterNodeDiagnosisResult
	if requestError := c.sendJSONSlow(ctx, http.MethodPost, requestURL, nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}
