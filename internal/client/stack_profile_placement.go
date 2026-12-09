package client

import (
	"context"
	"encoding/json"
	"net/http"
)

// SetStackProfilePlacementRequest mirrors the PUT .../placement body: the
// cluster label selector, an optional cap and spread label, a pinned version
// (nil follows the current version), the stack name and non-secret
// parameter bindings.
type SetStackProfilePlacementRequest struct {
	Selector        map[string]string  `json:"selector"`
	MaximumClusters *int               `json:"max_clusters,omitempty"`
	SpreadBy        *string            `json:"spread_by,omitempty"`
	Version         *int               `json:"version,omitempty"`
	StackName       *string            `json:"stack_name,omitempty"`
	Parameters      []ParameterBinding `json:"parameters,omitempty"`
}

// GetStackProfilePlacement reads the organisation's placement of a profile.
func (client *Client) GetStackProfilePlacement(requestContext context.Context, profileID string) (json.RawMessage, error) {
	return client.stackProfileResourceRequest(requestContext, http.MethodGet,
		stackProfilePath(profileID, "/placement"), nil, nil)
}

// SetStackProfilePlacement creates or replaces the organisation's placement
// of a profile.
func (client *Client) SetStackProfilePlacement(requestContext context.Context, profileID string, setRequest SetStackProfilePlacementRequest) (json.RawMessage, error) {
	return client.stackProfileResourceRequest(requestContext, http.MethodPut,
		stackProfilePath(profileID, "/placement"), nil, setRequest)
}

// DeleteStackProfilePlacement removes the organisation's placement of a
// profile; deployments already made stay.
func (client *Client) DeleteStackProfilePlacement(requestContext context.Context, profileID string) (json.RawMessage, error) {
	return client.stackProfileResourceRequest(requestContext, http.MethodDelete,
		stackProfilePath(profileID, "/placement"), nil, nil)
}

// PlanStackProfilePlacement reads what keeping the profile applied to every
// matching cluster would do. It changes nothing.
func (client *Client) PlanStackProfilePlacement(requestContext context.Context, profileID string) (json.RawMessage, error) {
	return client.stackProfileResourceRequest(requestContext, http.MethodGet,
		stackProfilePath(profileID, "/placement/plan"), nil, nil)
}
