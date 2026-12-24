package client

// The live UpCloud server plan catalogue (ankra-ujbj6s.4), read either with a
// credential and zone before a cluster exists or under an existing cluster's
// own credential and zone. Both routes answer the same list. The paths are
// spelled as literals so the route census (cluster_routes_test.go) can check
// them.

import (
	"context"
	"net/http"
)

// UpcloudPlan is one UpCloud server plan as the platform reports it, GPU
// plans included. CurrentOffering is false for a plan UpCloud still lists but
// no longer sells to new servers. PriceMonthly is the monthly EUR list price
// for the zone asked about, nil when UpCloud's price list does not carry the
// plan. UpCloud publishes no per-zone stock, so nothing here says whether a
// zone can create the plan right now.
type UpcloudPlan struct {
	Name            string   `json:"name" yaml:"name"`
	Family          string   `json:"family" yaml:"family"`
	Vcpus           int      `json:"vcpus" yaml:"vcpus"`
	MemoryGB        float64  `json:"memory_gb" yaml:"memory_gb"`
	StorageGB       int      `json:"storage_gb" yaml:"storage_gb"`
	CurrentOffering bool     `json:"current_offering" yaml:"current_offering"`
	IsGPU           bool     `json:"is_gpu" yaml:"is_gpu"`
	GPUCount        int      `json:"gpu_count,omitempty" yaml:"gpu_count,omitempty"`
	GPUModel        string   `json:"gpu_model,omitempty" yaml:"gpu_model,omitempty"`
	PriceMonthly    *float64 `json:"price_monthly" yaml:"price_monthly"`
}

// ListUpcloudPlans reads UpCloud's plan catalogue with a credential, priced
// for zone (GET /api/v1/clusters/upcloud/plans?credential_id=&zone=).
func (c *Client) ListUpcloudPlans(ctx context.Context, credentialID string, zone string) ([]UpcloudPlan, error) {
	query := credentialQuery(credentialID)
	if zone != "" {
		query.Set("zone", zone)
	}
	return c.listUpcloudPlans(ctx, c.servicesURL("/api/v1/clusters/upcloud/plans", query))
}

// ListUpcloudClusterPlans reads the same catalogue under an existing
// cluster's own credential, priced for the cluster's zone
// (GET /api/v1/clusters/upcloud/{cluster_id}/plans).
func (c *Client) ListUpcloudClusterPlans(ctx context.Context, clusterID string) ([]UpcloudPlan, error) {
	return c.listUpcloudPlans(ctx, c.servicesURL("/api/v1/clusters/upcloud/%s/plans", nil, clusterID))
}

func (c *Client) listUpcloudPlans(ctx context.Context, address string) ([]UpcloudPlan, error) {
	plans := []UpcloudPlan{}
	if getError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &plans); getError != nil {
		return nil, getError
	}
	if plans == nil {
		plans = []UpcloudPlan{}
	}
	return plans, nil
}
