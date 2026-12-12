package client

import (
	"fmt"
	"net/http"
	"net/url"
)

// ManagedClusterNode is one server behind a node of a managed cluster: the
// Kubernetes node name, its pool, the provider's server id and state, and
// whether Kubernetes reports it ready. IsReady is nil when the provider did
// not say, which is not knowing, never a node that is not ready.
type ManagedClusterNode struct {
	NodeName string `json:"node_name"`
	ServerID string `json:"server_id"`
	NodePool string `json:"node_pool"`
	State    string `json:"state"`
	IsReady  *bool  `json:"is_ready"`
}

// ManagedClusterNodesResponse lists the servers behind a managed cluster's
// nodes.
type ManagedClusterNodesResponse struct {
	ClusterID string               `json:"cluster_id"`
	Nodes     []ManagedClusterNode `json:"nodes"`
}

// ManagedClusterNodeRestartResponse is an accepted restart of the server
// behind one node; the provider runs it as ProviderOperationID.
type ManagedClusterNodeRestartResponse struct {
	ClusterID           string `json:"cluster_id"`
	NodeName            string `json:"node_name"`
	ServerID            string `json:"server_id"`
	ProviderOperationID string `json:"provider_operation_id"`
	Status              string `json:"status"`
}

// ManagedClusterNodeConsoleResponse is the tail of the serial console of
// the server behind one node.
type ManagedClusterNodeConsoleResponse struct {
	ClusterID   string `json:"cluster_id"`
	NodeName    string `json:"node_name"`
	ServerID    string `json:"server_id"`
	Console     string `json:"console"`
	IsTruncated bool   `json:"is_truncated"`
}

func (c *Client) managedClusterNodePath(provider ManagedK8sProvider, clusterID string, nodeName string, action string) string {
	return fmt.Sprintf("%s/%s/nodes/%s/%s", c.managedClusterBasePath(provider),
		url.PathEscape(clusterID), url.PathEscape(nodeName), action)
}

// ListManagedClusterNodes lists the servers behind a managed cluster's nodes
// (Ankra Cloud Kubernetes today).
func (c *Client) ListManagedClusterNodes(provider ManagedK8sProvider, clusterID string) (*ManagedClusterNodesResponse, error) {
	requestURL := fmt.Sprintf("%s/%s/nodes", c.managedClusterBasePath(provider), url.PathEscape(clusterID))
	var response ManagedClusterNodesResponse
	if requestError := c.sendJSON(http.MethodGet, requestURL, nil, &response); requestError != nil {
		return nil, requestError
	}
	return &response, nil
}

// RestartManagedClusterNode restarts the server behind one node of a
// managed cluster.
func (c *Client) RestartManagedClusterNode(provider ManagedK8sProvider, clusterID string, nodeName string) (*ManagedClusterNodeRestartResponse, error) {
	var response ManagedClusterNodeRestartResponse
	if requestError := c.postCSRFJSON(c.managedClusterNodePath(provider, clusterID, nodeName, "restart"), nil, &response,
		"restart managed cluster node"); requestError != nil {
		return nil, requestError
	}
	return &response, nil
}

// GetManagedClusterNodeConsole reads the tail of the serial console of the
// server behind one node of a managed cluster.
func (c *Client) GetManagedClusterNodeConsole(provider ManagedK8sProvider, clusterID string, nodeName string) (*ManagedClusterNodeConsoleResponse, error) {
	var response ManagedClusterNodeConsoleResponse
	if requestError := c.sendJSON(http.MethodGet, c.managedClusterNodePath(provider, clusterID, nodeName, "console"), nil, &response); requestError != nil {
		return nil, requestError
	}
	return &response, nil
}
