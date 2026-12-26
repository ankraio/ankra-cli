package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// ClusterCreationShape is what decides how long a self-managed cluster takes
// to set up. WorkerType is read only when WorkerCount is above zero.
type ClusterCreationShape struct {
	Provider          string
	Location          string
	Distribution      string
	ControlPlaneCount int
	ControlPlaneType  string
	WorkerCount       int
	WorkerType        string
}

// ClusterCreationEstimate is how long clusters of that shape took. Status is
// available, insufficient_history or unavailable; the seconds are set only
// when it is available.
type ClusterCreationEstimate struct {
	Status         string `json:"status" yaml:"status"`
	TypicalSeconds *int   `json:"typical_seconds" yaml:"typical_seconds"`
	SlowSeconds    *int   `json:"slow_seconds" yaml:"slow_seconds"`
}

// GetClusterCreationEstimate reads the expected setup time of a cluster that
// does not exist yet (GET /api/v1/clusters/creation-estimate).
func (c *Client) GetClusterCreationEstimate(ctx context.Context, shape ClusterCreationShape) (*ClusterCreationEstimate, error) {
	query := url.Values{
		"provider":            {shape.Provider},
		"location":            {shape.Location},
		"distribution":        {shape.Distribution},
		"control_plane_count": {strconv.Itoa(shape.ControlPlaneCount)},
		"control_plane_type":  {shape.ControlPlaneType},
		"worker_count":        {strconv.Itoa(shape.WorkerCount)},
	}
	if shape.WorkerCount > 0 {
		query.Set("worker_type", shape.WorkerType)
	}
	var estimate ClusterCreationEstimate
	if getError := c.sendJSONContext(ctx, http.MethodGet, c.BaseURL+"/api/v1/clusters/creation-estimate?"+query.Encode(), nil, &estimate); getError != nil {
		return nil, getError
	}
	return &estimate, nil
}
