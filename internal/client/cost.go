package client

import (
	"fmt"
	"net/http"
	neturl "net/url"
)

// Each cost route is written out as a whole /api/v1 literal rather than
// composed from a shared prefix: TestClusterRoutesAreRegistered checks the
// literals it can see against the cluster route census, and a prefix plus a
// suffix hides the full path from it.

// FleetProviderCost is one provider's slice of the organisation-wide cost
// rollup. Amounts are integer cents in the organisation's display currency.
type FleetProviderCost struct {
	Provider                 string `json:"provider" yaml:"provider"`
	ClusterCount             int    `json:"cluster_count" yaml:"cluster_count"`
	MonthlyCostEstimateCents int64  `json:"monthly_cost_estimate_cents" yaml:"monthly_cost_estimate_cents"`
	MonthToDateCents         int64  `json:"month_to_date_cents" yaml:"month_to_date_cents"`
	ProjectedMonthEndCents   int64  `json:"projected_month_end_cents" yaml:"projected_month_end_cents"`
}

// MonthHours is how many hours of the UTC month so far a month-to-date
// figure holds, for one cluster or summed over several. HoursElapsed is the
// hours the figure could hold (each hour since the cluster was first priced,
// up to its deletion), HoursMetered how many of them a cost reading holds,
// and HoursEstimated how many of those were only copied from the next
// reading because no metering ran for them. IsShort is true when
// HoursMetered is below HoursElapsed: the month to date, and the month end
// built on it, are floors. Summed over clusters the hours are cluster hours,
// ClusterCount says how many clusters and ShortClusterCount how many of them
// are short. Note is the platform's own sentence; the CLI words the counts
// itself. A platform that predates the field, or could not count every
// cluster, sends none: a nil MonthHours is "not counted", never "whole".
// HoursMeasured (cluster#5909) is the metered hours a metering pass
// measured, HoursMetered without the estimated ones; nil from a platform
// that predates it, which is not known, never "every hour was measured".
type MonthHours struct {
	HoursElapsed      int    `json:"hours_elapsed" yaml:"hours_elapsed"`
	HoursMetered      int    `json:"hours_metered" yaml:"hours_metered"`
	HoursMeasured     *int   `json:"hours_measured,omitempty" yaml:"hours_measured,omitempty"`
	HoursEstimated    int    `json:"hours_estimated" yaml:"hours_estimated"`
	IsShort           bool   `json:"is_short" yaml:"is_short"`
	ClusterCount      int    `json:"cluster_count" yaml:"cluster_count"`
	ShortClusterCount int    `json:"short_cluster_count" yaml:"short_cluster_count"`
	Note              string `json:"note,omitempty" yaml:"note,omitempty"`
}

// FleetClusterCost is one of the organisation's costliest clusters.
// MonthHours is nil when the platform did not count its hours.
type FleetClusterCost struct {
	ClusterID                string      `json:"cluster_id" yaml:"cluster_id"`
	ClusterName              string      `json:"cluster_name" yaml:"cluster_name"`
	Provider                 string      `json:"provider" yaml:"provider"`
	MonthlyCostEstimateCents int64       `json:"monthly_cost_estimate_cents" yaml:"monthly_cost_estimate_cents"`
	MonthToDateCents         int64       `json:"month_to_date_cents" yaml:"month_to_date_cents"`
	ProjectedMonthEndCents   int64       `json:"projected_month_end_cents" yaml:"projected_month_end_cents"`
	ConfidenceLevel          string      `json:"confidence_level" yaml:"confidence_level"`
	MonthHours               *MonthHours `json:"month_hours,omitempty" yaml:"month_hours,omitempty"`
}

// FleetProjectCost is one project's slice of the cost rollup. A nil project
// id with a nil name is the spend of clusters outside any project, which a
// platform with projects off reports as one unnamed bucket.
type FleetProjectCost struct {
	ProjectID                *string `json:"project_id" yaml:"project_id"`
	ProjectName              *string `json:"project_name" yaml:"project_name"`
	ClusterCount             int     `json:"cluster_count" yaml:"cluster_count"`
	MonthlyCostEstimateCents int64   `json:"monthly_cost_estimate_cents" yaml:"monthly_cost_estimate_cents"`
	MonthToDateCents         int64   `json:"month_to_date_cents" yaml:"month_to_date_cents"`
	ProjectedMonthEndCents   int64   `json:"projected_month_end_cents" yaml:"projected_month_end_cents"`
}

// FleetCredentialCost is the fleet grouped by the cloud credential that
// provisioned the clusters; CredentialID is nil for clusters no credential
// provisioned (imported clusters).
type FleetCredentialCost struct {
	CredentialID             *string `json:"credential_id" yaml:"credential_id"`
	CredentialName           *string `json:"credential_name" yaml:"credential_name"`
	Provider                 string  `json:"provider" yaml:"provider"`
	ClusterCount             int     `json:"cluster_count" yaml:"cluster_count"`
	MonthlyCostEstimateCents int64   `json:"monthly_cost_estimate_cents" yaml:"monthly_cost_estimate_cents"`
	MonthToDateCents         int64   `json:"month_to_date_cents" yaml:"month_to_date_cents"`
	ProjectedMonthEndCents   int64   `json:"projected_month_end_cents" yaml:"projected_month_end_cents"`
}

// FleetCostScope says which project a fleet cost read covered: one project
// (named), or the whole organisation (AllProjects). Partial is true when the
// caller's cluster permissions narrowed the read, so every figure is a floor.
type FleetCostScope struct {
	ProjectID   *string `json:"project_id" yaml:"project_id"`
	ProjectName *string `json:"project_name" yaml:"project_name"`
	AllProjects bool    `json:"all_projects" yaml:"all_projects"`
	Partial     bool    `json:"partial" yaml:"partial"`
}

// FleetUnmeteredCluster is a cluster that spent money this month but has no
// cost snapshot from the last day: deleted this month (IsDeleted), moved to
// another project after spending under the one read (IsMovedOut, project
// reads only), or otherwise stopped reporting. Its month so far is in the
// rollup's month to date and month end, never in a provider, credential or
// top-cluster row. LastSnapshotAt is when it was last metered (RFC 3339);
// nil when no snapshot of it is left.
type FleetUnmeteredCluster struct {
	ClusterID        string  `json:"cluster_id" yaml:"cluster_id"`
	ClusterName      string  `json:"cluster_name" yaml:"cluster_name"`
	Provider         *string `json:"provider" yaml:"provider"`
	MonthToDateCents int64   `json:"month_to_date_cents" yaml:"month_to_date_cents"`
	IsDeleted        bool    `json:"is_deleted" yaml:"is_deleted"`
	IsMovedOut       bool    `json:"is_moved_out" yaml:"is_moved_out"`
	LastSnapshotAt   *string `json:"last_snapshot_at" yaml:"last_snapshot_at"`
}

// FleetCloudCost is the organisation-wide cost rollup in the display
// currency. ClusterCount, the run rate and the provider, credential and
// top-cluster rows cover the clusters metered in the last day; the month to
// date and the month end also carry what UnmeteredClusters spent this month.
// ByProject and Scope arrive from a platform with projects; an older
// platform leaves them empty. The unmetered fields keep "not reported"
// apart from "none": a platform that predates them leaves
// UnmeteredClusters and UnmeteredMonthToDateCents nil (an absent or null
// key), while one that reports them sends a list, empty but not nil when
// nothing in scope is unmetered, and a total. GetFleetCloudCost never fills
// in a nil list, so a reader can tell the two apart. The summary says nothing
// about unmetered spend in either case, never a zero or "none". An older
// platform also left that spend out of its month to date, so its provider
// rows add up and there is no gap to name. GeneratedAt is nil when not sent.
// MonthHours is the hours of every cluster the month to date counts, summed;
// nil when the platform did not count them.
type FleetCloudCost struct {
	RawDocument `json:"-" yaml:"-"`

	Currency                  string                  `json:"currency" yaml:"currency"`
	ClusterCount              int                     `json:"cluster_count" yaml:"cluster_count"`
	MonthlyCostEstimateCents  int64                   `json:"monthly_cost_estimate_cents" yaml:"monthly_cost_estimate_cents"`
	MonthToDateCents          int64                   `json:"month_to_date_cents" yaml:"month_to_date_cents"`
	ProjectedMonthEndCents    int64                   `json:"projected_month_end_cents" yaml:"projected_month_end_cents"`
	ByProvider                []FleetProviderCost     `json:"by_provider" yaml:"by_provider"`
	ByProject                 []FleetProjectCost      `json:"by_project,omitempty" yaml:"by_project,omitempty"`
	ByCredential              []FleetCredentialCost   `json:"by_credential,omitempty" yaml:"by_credential,omitempty"`
	TopClusters               []FleetClusterCost      `json:"top_clusters" yaml:"top_clusters"`
	Scope                     *FleetCostScope         `json:"scope,omitempty" yaml:"scope,omitempty"`
	UnmeteredClusters         []FleetUnmeteredCluster `json:"unmetered_clusters,omitempty" yaml:"unmetered_clusters,omitempty"`
	UnmeteredMonthToDateCents *int64                  `json:"unmetered_month_to_date_cents,omitempty" yaml:"unmetered_month_to_date_cents,omitempty"`
	GeneratedAt               *string                 `json:"generated_at,omitempty" yaml:"generated_at,omitempty"`
	MonthHours                *MonthHours             `json:"month_hours,omitempty" yaml:"month_hours,omitempty"`
	// UnpricedClusterCount is how many live clusters in scope have no price
	// from the last day and are not known to spend nothing: what they cost is
	// unknown, not zero, so the run rate and the month end are floors. The
	// platform counts them by the rule its budgets use. nil when the platform
	// did not send it, which says nothing about whether any cluster is
	// unpriced.
	UnpricedClusterCount *int `json:"unpriced_cluster_count,omitempty" yaml:"unpriced_cluster_count,omitempty"`
}

// CostReadiness explains why a cluster has no estimate yet (or that it is
// ready). State is one of ready, no_credential, unsupported_provider,
// cluster_offline, awaiting_nodes, awaiting_pricing, estimate_pending.
type CostReadiness struct {
	State              string  `json:"state" yaml:"state"`
	Provider           *string `json:"provider" yaml:"provider"`
	HasCloudCredential bool    `json:"has_cloud_credential" yaml:"has_cloud_credential"`
	NodesSynced        bool    `json:"nodes_synced" yaml:"nodes_synced"`
	ClusterOnline      bool    `json:"cluster_online" yaml:"cluster_online"`
	PricingAvailable   bool    `json:"pricing_available" yaml:"pricing_available"`
}

// ClusterCostSummary is a cluster's latest cost snapshot. The component
// fields (compute, storage, network, control plane, infrastructure, idle,
// unallocated) are HOURLY cents; the monthly, month-to-date and projected
// totals are already monthly. MonthHours is the hours of the month the
// month to date holds; nil when the platform did not count them.
//
// The *MonthlyCents fields are the same components over a month
// (ankra-bn86k4.4.23), from the full-precision hourly figures: the six
// compute, storage, network, control plane and infrastructure parts add up
// to MonthlyCostEstimateCents, and a part under a cent an hour, which reads
// 0 in the hourly fields, keeps its month. Idle and unallocated overlap the
// others and are rounded on their own. Each is nil when the platform did not
// send it (a platform before that change).
type ClusterCostSummary struct {
	Provider                 string      `json:"provider" yaml:"provider"`
	Currency                 string      `json:"currency" yaml:"currency"`
	TotalNodeCount           int         `json:"total_node_count" yaml:"total_node_count"`
	PricedNodeCount          int         `json:"priced_node_count" yaml:"priced_node_count"`
	CoverageIncomplete       bool        `json:"coverage_incomplete" yaml:"coverage_incomplete"`
	HourlyCostCents          int64       `json:"hourly_cost_cents" yaml:"hourly_cost_cents"`
	MonthlyCostEstimateCents int64       `json:"monthly_cost_estimate_cents" yaml:"monthly_cost_estimate_cents"`
	MonthToDateCents         int64       `json:"month_to_date_cents" yaml:"month_to_date_cents"`
	ProjectedMonthEndCents   int64       `json:"projected_month_end_cents" yaml:"projected_month_end_cents"`
	ConfidenceLevel          string      `json:"confidence_level" yaml:"confidence_level"`
	IsEstimated              bool        `json:"is_estimated" yaml:"is_estimated"`
	SnapshotAt               string      `json:"snapshot_at" yaml:"snapshot_at"`
	ComputeOnDemandCents     int64       `json:"compute_on_demand_cents" yaml:"compute_on_demand_cents"`
	ComputeSpotCents         int64       `json:"compute_spot_cents" yaml:"compute_spot_cents"`
	StorageCents             int64       `json:"storage_cents" yaml:"storage_cents"`
	NetworkCents             int64       `json:"network_cents" yaml:"network_cents"`
	ControlPlaneCents        int64       `json:"control_plane_cents" yaml:"control_plane_cents"`
	InfrastructureCents      int64       `json:"infrastructure_cents" yaml:"infrastructure_cents"`
	IdleHourlyCents          int64       `json:"idle_hourly_cents" yaml:"idle_hourly_cents"`
	UnallocatedHourlyCents   int64       `json:"unallocated_hourly_cents" yaml:"unallocated_hourly_cents"`
	SpotNodeCount            int         `json:"spot_node_count" yaml:"spot_node_count"`
	OnDemandNodeCount        int         `json:"on_demand_node_count" yaml:"on_demand_node_count"`
	StorageVolumeCount       int         `json:"storage_volume_count" yaml:"storage_volume_count"`
	UnpricedVolumeCount      int         `json:"unpriced_volume_count" yaml:"unpriced_volume_count"`
	AppliedDiscountPct       float64     `json:"applied_discount_pct" yaml:"applied_discount_pct"`
	MonthHours               *MonthHours `json:"month_hours,omitempty" yaml:"month_hours,omitempty"`

	ComputeOnDemandMonthlyCents *int64 `json:"compute_on_demand_monthly_cents,omitempty" yaml:"compute_on_demand_monthly_cents,omitempty"`
	ComputeSpotMonthlyCents     *int64 `json:"compute_spot_monthly_cents,omitempty" yaml:"compute_spot_monthly_cents,omitempty"`
	StorageMonthlyCents         *int64 `json:"storage_monthly_cents,omitempty" yaml:"storage_monthly_cents,omitempty"`
	NetworkMonthlyCents         *int64 `json:"network_monthly_cents,omitempty" yaml:"network_monthly_cents,omitempty"`
	ControlPlaneMonthlyCents    *int64 `json:"control_plane_monthly_cents,omitempty" yaml:"control_plane_monthly_cents,omitempty"`
	InfrastructureMonthlyCents  *int64 `json:"infrastructure_monthly_cents,omitempty" yaml:"infrastructure_monthly_cents,omitempty"`
	IdleMonthlyCents            *int64 `json:"idle_monthly_cents,omitempty" yaml:"idle_monthly_cents,omitempty"`
	UnallocatedMonthlyCents     *int64 `json:"unallocated_monthly_cents,omitempty" yaml:"unallocated_monthly_cents,omitempty"`
}

// CostTrendPoint is one day of the monthly estimate series.
type CostTrendPoint struct {
	Day                      string `json:"day" yaml:"day"`
	MonthlyCostEstimateCents int64  `json:"monthly_cost_estimate_cents" yaml:"monthly_cost_estimate_cents"`
}

// NamespaceCost is a namespace's allocated share of the cluster estimate.
type NamespaceCost struct {
	Namespace                    string  `json:"namespace" yaml:"namespace"`
	StackID                      *string `json:"stack_id" yaml:"stack_id"`
	AllocatedHourlyCents         int64   `json:"allocated_hourly_cents" yaml:"allocated_hourly_cents"`
	AllocatedMonthlyCents        int64   `json:"allocated_monthly_cents" yaml:"allocated_monthly_cents"`
	AllocatedComputeMonthlyCents int64   `json:"allocated_compute_monthly_cents" yaml:"allocated_compute_monthly_cents"`
	AllocatedStorageMonthlyCents int64   `json:"allocated_storage_monthly_cents" yaml:"allocated_storage_monthly_cents"`
	CPUShare                     float64 `json:"cpu_share" yaml:"cpu_share"`
	MemoryShare                  float64 `json:"memory_share" yaml:"memory_share"`
	AllocationSource             string  `json:"allocation_source" yaml:"allocation_source"`
}

// ClusterCost is GET /org/clusters/{cluster_id}/cost. HasData false means no
// snapshot exists yet; Readiness then says why.
type ClusterCost struct {
	RawDocument `json:"-" yaml:"-"`

	HasData    bool                `json:"has_data" yaml:"has_data"`
	Summary    *ClusterCostSummary `json:"summary" yaml:"summary"`
	Trend      []CostTrendPoint    `json:"trend" yaml:"trend"`
	Namespaces []NamespaceCost     `json:"namespaces" yaml:"namespaces"`
	Readiness  *CostReadiness      `json:"readiness,omitempty" yaml:"readiness,omitempty"`
	// DiscountAccount is the cloud provider account the cluster's figures are
	// priced through, whose discount Summary.AppliedDiscountPct is. Nil when
	// the cluster is priced through no account (its figures carry the
	// organisation's Everything else discount), when it has no current bill,
	// and from a platform that predates per-account discounts.
	DiscountAccount *ClusterDiscountAccount `json:"discount_account,omitempty" yaml:"discount_account,omitempty"`
}

// ClusterDiscountAccount names the provider account a cluster's discount
// comes from. For a reader confined to a project, an account that is a
// credential pinned to another project reads with CredentialOutsideProjects
// true and no id or name: the reader learns the provider, never which
// account.
type ClusterDiscountAccount struct {
	CredentialID              *string `json:"credential_id" yaml:"credential_id"`
	CredentialName            *string `json:"credential_name" yaml:"credential_name"`
	Provider                  string  `json:"provider" yaml:"provider"`
	CredentialOutsideProjects bool    `json:"credential_outside_projects" yaml:"credential_outside_projects"`
}

// CostSettings is the organisation's pricing configuration: the display
// currency (usd, eur or gbp), the discounts off list price, and
// IncludeNetworkEgressEstimate, which is stored, not metered yet: no figure
// includes network egress today, whichever way it is set (ankra-bn86k4.8.21).
//
// A discount is negotiated on a cloud provider account, so each account has
// its own (AccountDiscounts, ankra-pmyd49) and a cluster's figures carry the
// discount of the account it is priced through. EffectiveDiscountPct is the
// "Everything else" discount: the one every cluster priced through no
// provider account carries (an imported cluster, one whose account was
// removed), EverythingElseClusterCount of them. AccountDiscounts and
// EverythingElseClusterCount are nil when the platform could not read the
// accounts (or predates them): every cluster then carries
// EffectiveDiscountPct. AccountDiscountChanges is how an update states or
// clears accounts' figures, and is never serialised.
//
// AnalysedClusterLimit is how many of the costliest priced clusters the
// savings model analyses: the limit in effect (the organisation's own, or the
// platform default of 8). It is nil when the platform predates the setting,
// which is unknown, not 8. It is read only: UpdateCostSettings never sends it
// back, so restating the other settings cannot turn the default into an
// organisation's own limit. AnalysedClusterLimitChange is how an update
// changes it, and is never serialised.
type CostSettings struct {
	RawDocument `json:"-" yaml:"-"`

	EffectiveDiscountPct         float64                     `json:"effective_discount_pct" yaml:"effective_discount_pct"`
	Currency                     string                      `json:"currency" yaml:"currency"`
	IncludeNetworkEgressEstimate bool                        `json:"include_network_egress_estimate" yaml:"include_network_egress_estimate"`
	AnalysedClusterLimit         *int                        `json:"analysed_cluster_limit,omitempty" yaml:"analysed_cluster_limit,omitempty"`
	AccountDiscounts             []CostAccountDiscount       `json:"account_discounts,omitempty" yaml:"account_discounts,omitempty"`
	EverythingElseClusterCount   *int                        `json:"everything_else_cluster_count,omitempty" yaml:"everything_else_cluster_count,omitempty"`
	AnalysedClusterLimitChange   *AnalysedClusterLimitChange `json:"-" yaml:"-"`
	AccountDiscountChanges       []AccountDiscountChange     `json:"-" yaml:"-"`
}

// Where the discount an account's clusters carry comes from
// (CostAccountDiscount.Source).
const (
	// CostDiscountSourceAccount is the figure stated for the account.
	CostDiscountSourceAccount = "account"
	// CostDiscountSourceListPrice is an account with no figure of its own:
	// its clusters show list price.
	CostDiscountSourceListPrice = "list_price"
)

// CostAccountDiscount is one cloud provider account on the pricing settings:
// the account a discount is negotiated on (its credential), how many clusters
// it prices now, the figure stated for it (DiscountPct, nil when none is, so
// its clusters show list price) and the discount those clusters carry with
// where it comes from (Source).
type CostAccountDiscount struct {
	CredentialID       string   `json:"credential_id" yaml:"credential_id"`
	CredentialName     string   `json:"credential_name" yaml:"credential_name"`
	Provider           string   `json:"provider" yaml:"provider"`
	ClusterCount       int      `json:"cluster_count" yaml:"cluster_count"`
	DiscountPct        *float64 `json:"discount_pct" yaml:"discount_pct"`
	AppliedDiscountPct float64  `json:"applied_discount_pct" yaml:"applied_discount_pct"`
	Source             string   `json:"source" yaml:"source"`
}

// AccountDiscountChange is what a settings update does to one provider
// account's discount: state DiscountPct (0 to 100), or clear it when
// DiscountPct is nil (sent as null), so the account's clusters show list
// price. An account no change names keeps its figure.
type AccountDiscountChange struct {
	CredentialID string
	DiscountPct  *float64
}

// AnalysedClusterLimitChange is what a settings update does to the
// analysed-cluster limit: set it to Limit (1 to 50), or return it to the
// platform default when Default is true (sent as null). An update without a
// change does not send the field at all, which keeps the stored limit.
type AnalysedClusterLimitChange struct {
	Limit   int
	Default bool
}

// GetFleetCloudCost returns the organisation-wide cost rollup.
// GET /api/v1/org/cloud-cost/summary
func (c *Client) GetFleetCloudCost() (*FleetCloudCost, error) {
	var result FleetCloudCost
	if err := c.sendJSON(http.MethodGet, c.costScopedURL(c.BaseURL+"/api/v1/org/cloud-cost/summary"), nil, &result); err != nil {
		return nil, err
	}
	if result.ByProvider == nil {
		result.ByProvider = []FleetProviderCost{}
	}
	if result.TopClusters == nil {
		result.TopClusters = []FleetClusterCost{}
	}
	return &result, nil
}

// GetClusterCost returns a cluster's latest cost estimate with its namespace
// allocation and daily trend, or its readiness when there is no estimate yet.
// GET /api/v1/org/clusters/{cluster_id}/cost
func (c *Client) GetClusterCost(clusterID string) (*ClusterCost, error) {
	url := fmt.Sprintf("%s/api/v1/org/clusters/%s/cost", c.BaseURL, neturl.PathEscape(clusterID))
	var result ClusterCost
	if err := c.sendJSON(http.MethodGet, url, nil, &result); err != nil {
		return nil, err
	}
	if result.Trend == nil {
		result.Trend = []CostTrendPoint{}
	}
	if result.Namespaces == nil {
		result.Namespaces = []NamespaceCost{}
	}
	return &result, nil
}

// GetCostSettings returns the organisation's pricing configuration.
// GET /api/v1/org/cloud-cost/settings
func (c *Client) GetCostSettings() (*CostSettings, error) {
	var result CostSettings
	if err := c.sendJSON(http.MethodGet, c.BaseURL+"/api/v1/org/cloud-cost/settings", nil, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// UpdateCostSettings replaces the organisation's pricing configuration. The
// route is organisation-admin only and guarded by the CSRF double-submit.
// analysed_cluster_limit is three-state on the route, so it is sent only for
// an AnalysedClusterLimitChange: omitted keeps the stored limit, null returns
// it to the default, a number sets it. The read-only AnalysedClusterLimit is
// never sent. account_discounts is sent only for AccountDiscountChanges: the
// route keeps every account a body does not name, so the accounts a read
// listed are never restated.
// PUT /api/v1/org/cloud-cost/settings
func (c *Client) UpdateCostSettings(settings CostSettings) (*CostSettings, error) {
	body := map[string]any{
		"effective_discount_pct":          settings.EffectiveDiscountPct,
		"currency":                        settings.Currency,
		"include_network_egress_estimate": settings.IncludeNetworkEgressEstimate,
	}
	if change := settings.AnalysedClusterLimitChange; change != nil {
		if change.Default {
			body["analysed_cluster_limit"] = nil
		} else {
			body["analysed_cluster_limit"] = change.Limit
		}
	}
	if len(settings.AccountDiscountChanges) > 0 {
		entries := make([]map[string]any, 0, len(settings.AccountDiscountChanges))
		for _, change := range settings.AccountDiscountChanges {
			var discountPct any
			if change.DiscountPct != nil {
				discountPct = *change.DiscountPct
			}
			entries = append(entries, map[string]any{"credential_id": change.CredentialID, "discount_pct": discountPct})
		}
		body["account_discounts"] = entries
	}
	var result CostSettings
	if err := c.putCSRFJSON(c.BaseURL+"/api/v1/org/cloud-cost/settings", body, &result, "update cost settings"); err != nil {
		return nil, err
	}
	return &result, nil
}

// CloudSavingsEvidence carries the numbers a recommendation was computed
// from, per kind; members that do not apply to the kind are null.
type CloudSavingsEvidence struct {
	IdleMonthlyCents        *int64  `json:"idle_monthly_cents" yaml:"idle_monthly_cents"`
	UnallocatedMonthlyCents *int64  `json:"unallocated_monthly_cents" yaml:"unallocated_monthly_cents"`
	UnallocatedSharePercent *int    `json:"unallocated_share_percent" yaml:"unallocated_share_percent"`
	StoppableMonthlyCents   *int64  `json:"stoppable_monthly_cents" yaml:"stoppable_monthly_cents"`
	OffHoursSharePercent    *int    `json:"off_hours_share_percent" yaml:"off_hours_share_percent"`
	StopCron                *string `json:"stop_cron" yaml:"stop_cron"`
	StartCron               *string `json:"start_cron" yaml:"start_cron"`
}

// CloudSavingsRecommendation is one lever on one cluster. Kind is one of
// right_size_idle, reduce_unallocated or off_hours_schedule; ID is stable
// across reads (kind and cluster).
type CloudSavingsRecommendation struct {
	ID                  string  `json:"id" yaml:"id"`
	Kind                string  `json:"kind" yaml:"kind"`
	ClusterID           string  `json:"cluster_id" yaml:"cluster_id"`
	ClusterName         string  `json:"cluster_name" yaml:"cluster_name"`
	Provider            string  `json:"provider" yaml:"provider"`
	Environment         *string `json:"environment" yaml:"environment"`
	MonthlySavingsCents int64   `json:"monthly_savings_cents" yaml:"monthly_savings_cents"`
	MonthlyCostCents    int64   `json:"monthly_cost_cents" yaml:"monthly_cost_cents"`
	SharePercent        int     `json:"share_percent" yaml:"share_percent"`
	// Confidence says what MonthlySavingsCents rests on: measured (usage the
	// metrics store read planned a right-size step), billed (an off-hours stop
	// on billed compute) or estimated (capacity less requests, or the whole run
	// rate, with no usage measured). Only measured and billed savings count in
	// the total. Nil on a platform that predates it, and absent in structured
	// output then.
	Confidence *string              `json:"confidence,omitempty" yaml:"confidence,omitempty"`
	Evidence   CloudSavingsEvidence `json:"evidence" yaml:"evidence"`
}

// CloudSavingsComponent is one billed component of a cluster's run rate.
type CloudSavingsComponent struct {
	Key          string `json:"key" yaml:"key"`
	Label        string `json:"label" yaml:"label"`
	MonthlyCents int64  `json:"monthly_cents" yaml:"monthly_cents"`
}

// CloudSavingsNamespace is one namespace's allocated share of its cluster's
// run rate.
type CloudSavingsNamespace struct {
	ClusterID    string `json:"cluster_id" yaml:"cluster_id"`
	ClusterName  string `json:"cluster_name" yaml:"cluster_name"`
	Namespace    string `json:"namespace" yaml:"namespace"`
	MonthlyCents int64  `json:"monthly_cents" yaml:"monthly_cents"`
	SharePercent int    `json:"share_percent" yaml:"share_percent"`
}

// CloudSavingsBreakdown is one analysed cluster's run rate split by
// component, with the idle and unallocated shares the recommendations read.
type CloudSavingsBreakdown struct {
	ClusterID               string                  `json:"cluster_id" yaml:"cluster_id"`
	ClusterName             string                  `json:"cluster_name" yaml:"cluster_name"`
	Provider                string                  `json:"provider" yaml:"provider"`
	MonthlyCents            int64                   `json:"monthly_cents" yaml:"monthly_cents"`
	Components              []CloudSavingsComponent `json:"components" yaml:"components"`
	IdleMonthlyCents        int64                   `json:"idle_monthly_cents" yaml:"idle_monthly_cents"`
	UnallocatedMonthlyCents int64                   `json:"unallocated_monthly_cents" yaml:"unallocated_monthly_cents"`
	BestRecommendationID    *string                 `json:"best_recommendation_id" yaml:"best_recommendation_id"`
	TopNamespaces           []CloudSavingsNamespace `json:"top_namespaces" yaml:"top_namespaces"`
}

// CloudSavingsCluster names a cluster the model could not analyse: never
// priced (unpriced_clusters), priced before but with stalled metering
// (stale_clusters), or priced but unreadable on this pass
// (unreadable_clusters, where Kind is empty).
type CloudSavingsCluster struct {
	ClusterID   string `json:"cluster_id" yaml:"cluster_id"`
	ClusterName string `json:"cluster_name" yaml:"cluster_name"`
	Kind        string `json:"kind,omitempty" yaml:"kind,omitempty"`
}

// CloudSavingsWaste summarises the open cloud-waste findings. Available is
// false when the waste scan could not be read, which is not the same as no
// waste.
//
// ScanIncomplete true means the last scan of at least one account bearing on
// the read did not finish (cluster#6020), so FindingCount 0 is unknown, not
// no waste, and a count above 0 may be missing findings; GET
// /org/cloud-cost/waste says which scan failed. It is nil on a platform that
// predates the field, which reads as it always did.
type CloudSavingsWaste struct {
	Available             bool    `json:"available" yaml:"available"`
	HasData               bool    `json:"has_data" yaml:"has_data"`
	ScannedAt             *string `json:"scanned_at" yaml:"scanned_at"`
	TotalMonthlyCostCents int64   `json:"total_monthly_cost_cents" yaml:"total_monthly_cost_cents"`
	FindingCount          int     `json:"finding_count" yaml:"finding_count"`
	UnpricedFindingCount  int     `json:"unpriced_finding_count" yaml:"unpriced_finding_count"`
	ScanIncomplete        *bool   `json:"scan_incomplete,omitempty" yaml:"scan_incomplete,omitempty"`
}

// CloudSavingsThresholds echoes the model's constants, so a reading can be
// explained without hard-coding them again. AnalysedClusterLimit is the
// organisation's limit in effect. AnalysisBudgetSeconds (how long one read may
// spend on per-cluster breakdowns) and SnapshotStaleAfterHours (how old a
// latest snapshot may be before metering counts as stopped) are nil on a
// platform that predates them, and stay absent in structured output.
type CloudSavingsThresholds struct {
	MinimumSavingsCents         int64   `json:"minimum_savings_cents" yaml:"minimum_savings_cents"`
	MinimumOffHoursMonthlyCents int64   `json:"minimum_off_hours_monthly_cents" yaml:"minimum_off_hours_monthly_cents"`
	UnallocatedShareThreshold   float64 `json:"unallocated_share_threshold" yaml:"unallocated_share_threshold"`
	OffHoursShare               float64 `json:"off_hours_share" yaml:"off_hours_share"`
	AnalysedClusterLimit        int     `json:"analysed_cluster_limit" yaml:"analysed_cluster_limit"`
	AnalysisBudgetSeconds       *int    `json:"analysis_budget_seconds,omitempty" yaml:"analysis_budget_seconds,omitempty"`
	SnapshotStaleAfterHours     *int    `json:"snapshot_stale_after_hours,omitempty" yaml:"snapshot_stale_after_hours,omitempty"`
}

// CloudSavings is GET /org/cloud-cost/savings: the organisation's savings
// model in the display currency. TotalMonthlySavingsCents counts each
// cluster once, at its best lever; on a platform that reports confidence,
// only at its best measured or billed lever, with EstimatedMonthlySavingsCents
// carrying what the estimates add above it. Only the biggest priced clusters are
// analysed (up to the organisation's limit, within the analysis time
// budget); the unanalysed, unpriced, stale and unreadable ones are named
// so an unknown never reads as nothing to save.
type CloudSavings struct {
	RawDocument `json:"-" yaml:"-"`

	Currency                 string `json:"currency" yaml:"currency"`
	GeneratedAt              string `json:"generated_at" yaml:"generated_at"`
	TotalMonthlySavingsCents int64  `json:"total_monthly_savings_cents" yaml:"total_monthly_savings_cents"`
	// EstimatedMonthlySavingsCents is what the estimated levers add above the
	// total, each cluster once, and never part of it. Nil on a platform that
	// predates confidence, whose total still counts every lever.
	EstimatedMonthlySavingsCents *int64                       `json:"estimated_monthly_savings_cents,omitempty" yaml:"estimated_monthly_savings_cents,omitempty"`
	Recommendations              []CloudSavingsRecommendation `json:"recommendations" yaml:"recommendations"`
	Breakdowns                   []CloudSavingsBreakdown      `json:"breakdowns" yaml:"breakdowns"`
	Namespaces                   []CloudSavingsNamespace      `json:"namespaces" yaml:"namespaces"`
	AnalysedClusterCount         int                          `json:"analysed_cluster_count" yaml:"analysed_cluster_count"`
	UnanalysedClusterCount       int                          `json:"unanalysed_cluster_count" yaml:"unanalysed_cluster_count"`
	// AnalysisBudgetExhausted is true when the analysis time budget, not the
	// analysed-cluster limit, left some priced clusters unanalysed; nil on a
	// platform that predates it.
	AnalysisBudgetExhausted *bool                 `json:"analysis_budget_exhausted,omitempty" yaml:"analysis_budget_exhausted,omitempty"`
	PricedClusterCount      int                   `json:"priced_cluster_count" yaml:"priced_cluster_count"`
	UnpricedClusterCount    int                   `json:"unpriced_cluster_count" yaml:"unpriced_cluster_count"`
	UnpricedClusters        []CloudSavingsCluster `json:"unpriced_clusters" yaml:"unpriced_clusters"`
	StaleClusterCount       int                   `json:"stale_cluster_count" yaml:"stale_cluster_count"`
	StaleClusters           []CloudSavingsCluster `json:"stale_clusters" yaml:"stale_clusters"`
	UnreadableClusters      []CloudSavingsCluster `json:"unreadable_clusters" yaml:"unreadable_clusters"`
	// OfflineClusters are priced clusters whose agent has not checked in: what
	// was last read of them is stale, so the model offers them nothing, which
	// is unknown rather than nothing to save. Absent on an older platform.
	OfflineClusters []CloudSavingsCluster  `json:"offline_clusters,omitempty" yaml:"offline_clusters,omitempty"`
	Waste           CloudSavingsWaste      `json:"waste" yaml:"waste"`
	Thresholds      CloudSavingsThresholds `json:"thresholds" yaml:"thresholds"`
}

// GetCloudSavings returns the organisation's savings model.
// GET /api/v1/org/cloud-cost/savings
func (c *Client) GetCloudSavings() (*CloudSavings, error) {
	var result CloudSavings
	if err := c.sendJSON(http.MethodGet, c.costScopedURL(c.BaseURL+"/api/v1/org/cloud-cost/savings"), nil, &result); err != nil {
		return nil, err
	}
	if result.Recommendations == nil {
		result.Recommendations = []CloudSavingsRecommendation{}
	}
	if result.Breakdowns == nil {
		result.Breakdowns = []CloudSavingsBreakdown{}
	}
	if result.Namespaces == nil {
		result.Namespaces = []CloudSavingsNamespace{}
	}
	if result.UnpricedClusters == nil {
		result.UnpricedClusters = []CloudSavingsCluster{}
	}
	if result.StaleClusters == nil {
		result.StaleClusters = []CloudSavingsCluster{}
	}
	if result.UnreadableClusters == nil {
		result.UnreadableClusters = []CloudSavingsCluster{}
	}
	return &result, nil
}

// CloudLedgerCounts is how many ledger rows sit in each measurement state.
// Unmeasured covers every unmeasured state (coverage moved, no snapshots,
// another change overlapped, within normal day-to-day swings).
// The counts cover the whole ledger, not only the rows returned.
type CloudLedgerCounts struct {
	Pending    int `json:"pending" yaml:"pending"`
	Measured   int `json:"measured" yaml:"measured"`
	Unmeasured int `json:"unmeasured" yaml:"unmeasured"`
	Reverted   int `json:"reverted" yaml:"reverted"`
}

// CloudLedgerVerificationDay is one judged day of a right-size's seven-day
// usage verification. State is clear, breach or unknown; a nil share is a
// resource no node reported that day.
type CloudLedgerVerificationDay struct {
	Day            int      `json:"day" yaml:"day"`
	From           string   `json:"from" yaml:"from"`
	To             string   `json:"to" yaml:"to"`
	State          string   `json:"state" yaml:"state"`
	CPUP95Share    *float64 `json:"cpu_p95_share" yaml:"cpu_p95_share"`
	MemoryP95Share *float64 `json:"memory_p95_share" yaml:"memory_p95_share"`
	HottestNode    string   `json:"hottest_node,omitempty" yaml:"hottest_node,omitempty"`
	Nodes          int      `json:"nodes" yaml:"nodes"`
	Reporting      int      `json:"reporting" yaml:"reporting"`
	Reason         string   `json:"reason,omitempty" yaml:"reason,omitempty"`
}

// CloudLedgerRow is one cost decision that was approved, is running or has
// run: what it was expected to save and what was measured seven days after
// it ran. Every money figure is monthly, in the response currency, and nil
// when it is not known: nil is unknown, never zero. A negative measured
// figure is a real measurement (the run rate rose).
//
// MeasurementStatus is not_applicable, pending (inside the verification
// window), measured, unmeasured_coverage_moved, unmeasured_no_snapshots,
// unmeasured_confounded (another measured change ran on the same cluster
// inside the window), unmeasured_within_noise (the change was no larger than
// the run rate's normal day-to-day swing) or reverted; a status this client
// predates is kept as sent. MeasurementReason is the platform's sentence for
// an unmeasured or reverted row. Days is how many whole days of the window
// have passed.
//
// VerificationStatus and VerificationDays are a right-size's usage
// verification (verifying, passed, failed, unverified_no_metrics, or
// not_applicable for every other lever). Platforms that predate it do not
// send them, and they stay absent in structured output rather than reading
// as an empty verification.
//
// ApprovalExpired says whether the approval a change that never started
// stands on has lapsed (cluster#5779): true when it was approved longer ago
// than approvals last (seven days), so it approves nothing any more and its
// expectation is left out of RunningTotalCents; false when the approval
// stands or the change is running or ran; null for a right-size rollback
// approved that long ago, whose approval may still stand (a rollback
// confirmed to undo its right-size keeps it), which only the decision itself
// can tell, and which the total leaves out too. A platform that predates the
// field sends nothing, which is not false: Present tells the two apart.
type CloudLedgerRow struct {
	DecisionID           string                        `json:"decision_id" yaml:"decision_id"`
	ClusterID            *string                       `json:"cluster_id" yaml:"cluster_id"`
	ClusterName          *string                       `json:"cluster_name" yaml:"cluster_name"`
	Lever                string                        `json:"lever" yaml:"lever"`
	Summary              string                        `json:"summary" yaml:"summary"`
	Status               string                        `json:"status" yaml:"status"`
	ApprovalExpired      OptionalBool                  `json:"approval_expired,omitzero" yaml:"approval_expired,omitempty"`
	ExpectedMonthlyCents *int64                        `json:"expected_monthly_cents" yaml:"expected_monthly_cents"`
	BaselineMonthlyCents *int64                        `json:"baseline_monthly_cents" yaml:"baseline_monthly_cents"`
	MeasuredMonthlyCents *int64                        `json:"measured_monthly_cents" yaml:"measured_monthly_cents"`
	MeasurementStatus    string                        `json:"measurement_status" yaml:"measurement_status"`
	MeasurementReason    *string                       `json:"measurement_reason" yaml:"measurement_reason"`
	Days                 *int                          `json:"days" yaml:"days"`
	DecidedAt            *string                       `json:"decided_at" yaml:"decided_at"`
	ExecutedAt           *string                       `json:"executed_at" yaml:"executed_at"`
	VerifyUntil          *string                       `json:"verify_until" yaml:"verify_until"`
	MeasuredAt           *string                       `json:"measured_at" yaml:"measured_at"`
	VerificationStatus   *string                       `json:"verification_status,omitempty" yaml:"verification_status,omitempty"`
	VerificationDays     *[]CloudLedgerVerificationDay `json:"verification_days,omitempty" yaml:"verification_days,omitempty"`
}

// CloudLedger is GET /org/cloud-cost/ledger: the measured outcomes of the
// organisation's cost decisions, newest first. MeasuredTotalCents sums the
// measured rows over the whole ledger (never an expectation);
// MeasuredThisMonthCents is the same sum over the rows measured in Month
// (the current UTC calendar month, YYYY-MM); RunningTotalCents sums the
// expectations of the changes approved, running or still verifying, leaving
// out an approval that lapsed or may have (CloudLedgerRow.ApprovalExpired). The
// totals and counts cover every row even when Truncated says the row list
// stopped at the newest ones.
type CloudLedger struct {
	RawDocument `json:"-" yaml:"-"`

	Currency               string            `json:"currency" yaml:"currency"`
	GeneratedAt            string            `json:"generated_at" yaml:"generated_at"`
	MeasuredTotalCents     int64             `json:"measured_total_cents" yaml:"measured_total_cents"`
	Month                  string            `json:"month" yaml:"month"`
	MeasuredThisMonthCents int64             `json:"measured_this_month_cents" yaml:"measured_this_month_cents"`
	RunningTotalCents      int64             `json:"running_total_cents" yaml:"running_total_cents"`
	Counts                 CloudLedgerCounts `json:"counts" yaml:"counts"`
	Rows                   []CloudLedgerRow  `json:"rows" yaml:"rows"`
	Truncated              bool              `json:"truncated" yaml:"truncated"`
}

// GetCloudLedger returns the measured outcomes of the organisation's cost
// decisions.
// GET /api/v1/org/cloud-cost/ledger
func (c *Client) GetCloudLedger() (*CloudLedger, error) {
	var result CloudLedger
	if err := c.sendJSON(http.MethodGet, c.costScopedURL(c.BaseURL+"/api/v1/org/cloud-cost/ledger"), nil, &result); err != nil {
		return nil, err
	}
	if result.Rows == nil {
		result.Rows = []CloudLedgerRow{}
	}
	return &result, nil
}
