package client

// The CI pool's degraded marks (ankra-rctc5p.28): GET
// /api/v1/org/clusters/{cluster_id}/agent/ci-nodes lists the nodes of a
// cluster's CI pool with the ankra.io/ci-degraded mark each carries, and POST
// .../ci-nodes/{node_name}/undegrade lifts one, leaving a hold-off before
// which the platform's loops do not mark the node again.

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// AgentCINode is one node of a cluster's CI pool. Reason, MarkedBy, MarkedAt
// and Evidence are nil on a node that is not marked; MarkedAt is also nil on a
// mark an operator set, which carries no stamp. HoldOffUntil is nil unless an
// operator lifted the node's mark and the hold-off they left is still running.
type AgentCINode struct {
	Name         string  `json:"name" yaml:"name"`
	IsDegraded   bool    `json:"is_degraded" yaml:"is_degraded"`
	Reason       *string `json:"reason" yaml:"reason"`
	MarkedBy     *string `json:"marked_by" yaml:"marked_by"`
	MarkedAt     *string `json:"marked_at" yaml:"marked_at"`
	Evidence     *string `json:"evidence" yaml:"evidence"`
	HoldOffUntil *string `json:"hold_off_until" yaml:"hold_off_until"`
	HoldOffBy    *string `json:"hold_off_by" yaml:"hold_off_by"`
}

// AgentCINodeList is the answer of the list route.
type AgentCINodeList struct {
	Nodes []AgentCINode `json:"nodes" yaml:"nodes"`
}

// AgentCINodeUndegradeResult is what a lifted mark answers: the mark it
// carried and the hold-off now on the node, nil HoldOffUntil when none was
// left.
type AgentCINodeUndegradeResult struct {
	Node             string  `json:"node" yaml:"node"`
	PreviousReason   string  `json:"previous_reason" yaml:"previous_reason"`
	PreviousMarkedBy string  `json:"previous_marked_by" yaml:"previous_marked_by"`
	HoldOffUntil     *string `json:"hold_off_until" yaml:"hold_off_until"`
	HoldOffMinutes   int     `json:"hold_off_minutes" yaml:"hold_off_minutes"`
}

type agentCINodeUndegradeBody struct {
	HoldOffMinutes *int `json:"hold_off_minutes,omitempty"`
}

// agentCINodesURL builds the CI nodes URL for one cluster. The id is escaped
// because it reaches the client straight from --cluster resolution.
func agentCINodesURL(baseURL string, clusterID string) string {
	return fmt.Sprintf("%s/api/v1/org/clusters/%s/agent/ci-nodes", baseURL, url.PathEscape(clusterID))
}

// ListAgentCINodes lists the nodes of one cluster's CI pool with their marks.
func (c *Client) ListAgentCINodes(ctx context.Context, clusterID string) (*AgentCINodeList, error) {
	var list AgentCINodeList
	if getError := c.sendJSONContext(ctx, http.MethodGet, agentCINodesURL(c.BaseURL, clusterID), nil,
		&list); getError != nil {
		return nil, getError
	}
	return &list, nil
}

// UndegradeAgentCINode lifts the degraded mark of one CI pool node. A nil
// holdOffMinutes sends no body, and the platform takes its default of two
// hours; zero leaves no hold-off. The platform owns the bounds, so a value it
// refuses comes back as its own 422.
func (c *Client) UndegradeAgentCINode(ctx context.Context, clusterID string, nodeName string,
	holdOffMinutes *int) (*AgentCINodeUndegradeResult, error) {
	var body any
	if holdOffMinutes != nil {
		body = agentCINodeUndegradeBody{HoldOffMinutes: holdOffMinutes}
	}
	var result AgentCINodeUndegradeResult
	endpoint := agentCINodesURL(c.BaseURL, clusterID) + "/" + url.PathEscape(nodeName) + "/undegrade"
	if postError := c.sendJSONContext(ctx, http.MethodPost, endpoint, body, &result); postError != nil {
		return nil, postError
	}
	return &result, nil
}
