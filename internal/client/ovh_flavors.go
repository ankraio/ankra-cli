package client

// The live OVH flavor catalogue (ankra-ujbj6s.2). The platform reads it from
// the credential's OVH project for one region and prices each flavor from
// OVH's public catalogue, so it is the list the create and resize flags take.
// The path is spelled as a literal so the route census
// (cluster_routes_test.go) can check it.

import (
	"context"
	"net/http"
	"net/url"
)

// OvhFlavor is one OVH instance flavor as the platform reports it. RAMMB is
// mebibytes (OVH counts GiB; the platform scales it). Available is OVH's own
// stock flag for the region. PriceMonthly is the monthly EUR list price from
// OVH's public catalogue, nil when the catalogue does not price the flavor
// or could not be read. CPUVendor, CPUModel and X86_64Level are what OVH
// documents about the CPU behind the flavor family, and CPUType whether its
// vCPUs are shared or dedicated; each is nil where OVH documents nothing,
// which is unknown, never "none" (ankra-ujbj6s.13).
type OvhFlavor struct {
	Name         string   `json:"name" yaml:"name"`
	Region       string   `json:"region" yaml:"region"`
	Vcpus        int      `json:"vcpus" yaml:"vcpus"`
	RAMMB        int      `json:"ram_mb" yaml:"ram_mb"`
	DiskGB       int      `json:"disk_gb" yaml:"disk_gb"`
	Available    bool     `json:"available" yaml:"available"`
	PriceMonthly *float64 `json:"price_monthly" yaml:"price_monthly"`
	CPUVendor    *string  `json:"cpu_vendor" yaml:"cpu_vendor"`
	CPUModel     *string  `json:"cpu_model" yaml:"cpu_model"`
	X86_64Level  *int     `json:"x86_64_level" yaml:"x86_64_level"`
	CPUType      *string  `json:"cpu_type" yaml:"cpu_type"`
}

// OvhFlavorList is the answer of GET /api/v1/clusters/ovh/flavors. An empty
// list is what OVH answers for a region the project has not activated.
type OvhFlavorList struct {
	Flavors []OvhFlavor `json:"flavors" yaml:"flavors"`
}

// ListOvhFlavors reads the flavors the credential's OVH project offers in
// region (GET /api/v1/clusters/ovh/flavors?credential_id=&region=).
func (c *Client) ListOvhFlavors(ctx context.Context, credentialID string, region string) (*OvhFlavorList, error) {
	query := url.Values{}
	query.Set("credential_id", credentialID)
	query.Set("region", region)
	var result OvhFlavorList
	if getError := c.sendJSONContext(ctx, http.MethodGet, c.servicesURL("/api/v1/clusters/ovh/flavors", query), nil, &result); getError != nil {
		return nil, getError
	}
	if result.Flavors == nil {
		result.Flavors = []OvhFlavor{}
	}
	return &result, nil
}
