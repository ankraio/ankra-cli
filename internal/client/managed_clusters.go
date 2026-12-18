package client

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

type ManagedK8sProvider string

const (
	ManagedK8sProviderDoks    ManagedK8sProvider = "doks"
	ManagedK8sProviderUks     ManagedK8sProvider = "uks"
	ManagedK8sProviderGke     ManagedK8sProvider = "gke"
	ManagedK8sProviderOvhMks  ManagedK8sProvider = "ovh_mks"
	ManagedK8sProviderAks     ManagedK8sProvider = "aks"
	ManagedK8sProviderEks     ManagedK8sProvider = "eks"
	ManagedK8sProviderKapsule ManagedK8sProvider = "kapsule"
	// ManagedK8sProviderAnkraCloudK8s is Ankra Cloud Kubernetes: the control
	// plane is run by the Ankra team, and it reuses the ankracloud credential.
	ManagedK8sProviderAnkraCloudK8s ManagedK8sProvider = "ankracloud_k8s"
	// ManagedK8sProviderTransIP is TransIP Kubernetes: TransIP runs the
	// control plane and the node pools are in the customer's TransIP
	// account. Every route for it answers 404 while the organisation's
	// transip_provider flag is off (closed beta).
	ManagedK8sProviderTransIP ManagedK8sProvider = "transip"
)

// managedProviderDeleteIsExplicit reports whether a provider keeps the bare
// DELETE as a disconnect and deletes the provider-side cluster only through
// POST .../delete-provider-cluster. Kapsule and Ankra Cloud Kubernetes do.
// TransIP does not: its bare DELETE cancels the cluster at TransIP, as on
// GKE or OVH MKS, and needs force for an imported cluster.
func managedProviderDeleteIsExplicit(provider ManagedK8sProvider) bool {
	return provider == ManagedK8sProviderKapsule || provider == ManagedK8sProviderAnkraCloudK8s
}

// ManagedNodePoolAutoscaling mirrors the backend's node-pool autoscaling
// request member: when Enabled, the pool scales between MinCount and MaxCount.
type ManagedNodePoolAutoscaling struct {
	Enabled  bool `json:"enabled"`
	MinCount int  `json:"min_count"`
	MaxCount int  `json:"max_count"`
}

// ManagedNodePoolSpot asks for a pool on spot / preemptible capacity (AKS);
// MaxPrice is the hourly cap in the provider's currency, nil = on-demand cap.
type ManagedNodePoolSpot struct {
	Enabled  bool     `json:"enabled"`
	MaxPrice *float64 `json:"max_price,omitempty"`
}

// ManagedNodePoolPlacement carries the provider-specific pool placement
// members shared by the create and add-pool requests: availability
// zone(s), the OS / root disk, and spot capacity.
type ManagedNodePoolPlacement struct {
	Zone             *string              `json:"zone,omitempty"`
	RootVolumeType   *string              `json:"root_volume_type,omitempty"`
	RootVolumeSizeGB *int                 `json:"root_volume_size_gb,omitempty"`
	Spot             *ManagedNodePoolSpot `json:"spot,omitempty"`
}

type ManagedClusterNodePoolRequest struct {
	Name        string                      `json:"name"`
	Size        string                      `json:"size"`
	Count       int                         `json:"count"`
	Labels      map[string]string           `json:"labels,omitempty"`
	Taints      []NodeTaint                 `json:"taints,omitempty"`
	Autoscaling *ManagedNodePoolAutoscaling `json:"autoscaling,omitempty"`
	ManagedNodePoolPlacement
}

// AksMaintenanceWindow pins when Azure may run control-plane upgrades and
// node reboots: an English weekday, a 0-23 UTC start hour, 4-24 hours.
type AksMaintenanceWindow struct {
	Day           string `json:"day"`
	StartHour     int    `json:"start_hour"`
	DurationHours int    `json:"duration_hours"`
}

// AksClusterOptions carries the Azure-specific create options.
type AksClusterOptions struct {
	ResourceGroup     *string               `json:"resource_group,omitempty"`
	NetworkPlugin     string                `json:"network_plugin,omitempty"`
	PrivateCluster    bool                  `json:"private_cluster"`
	SkuTier           *string               `json:"sku_tier,omitempty"`
	VnetSubnetID      *string               `json:"vnet_subnet_id,omitempty"`
	MaintenanceWindow *AksMaintenanceWindow `json:"maintenance_window,omitempty"`
}

// KapsuleClusterOptions carries the Scaleway Kapsule-specific create options;
// the backend requires private_network_id for Kapsule clusters.
type KapsuleClusterOptions struct {
	PrivateNetworkID string `json:"private_network_id"`
}

// AnkraCloudK8sClusterOptions carries the optional Ankra Cloud Kubernetes
// create options: adopt an existing private network, or size the ankra-<name>
// network the platform creates (server default 10.0.0.0/24), and whether
// the API endpoint takes a public IPv4 address (server default true).
// DevCluster asks for a dev cluster instead: one Ankra Cloud server that is
// the control plane, the only node, the load balancer and its own gateway,
// sized by the single one-node pool. ControlPlane names the control plane
// tier of a managed cluster, development or production; empty leaves the
// platform default. APIFirewall sets the API firewall the cluster starts
// with; nil leaves the Kubernetes API endpoint open to every address, and a
// dev cluster takes none.
type AnkraCloudK8sClusterOptions struct {
	PrivateNetworkID *string             `json:"private_network_id,omitempty"`
	NetworkCIDR      *string             `json:"network_cidr,omitempty"`
	PublicIPv4       *bool               `json:"public_ipv4,omitempty"`
	DevCluster       bool                `json:"dev_cluster,omitempty"`
	ControlPlane     string              `json:"control_plane,omitempty"`
	APIFirewall      *ManagedAPIFirewall `json:"api_firewall,omitempty"`
}

// ManagedAPIFirewall is the API firewall of an Ankra Cloud Kubernetes
// cluster. With Enabled, the cluster's Kubernetes API endpoint accepts
// connections only from AllowedNetworks (IPv4 or IPv6 addresses or CIDRs),
// the cluster's own nodes and Ankra; without it, from every address. Every
// change replaces the whole setting, so a request always carries the list,
// empty when no network of the customer's own is allowed.
type ManagedAPIFirewall struct {
	Enabled         bool     `json:"enabled" yaml:"enabled"`
	AllowedNetworks []string `json:"allowed_networks" yaml:"allowed_networks"`
}

// MarshalJSON sends AllowedNetworks as a list even when it holds nothing:
// the platform reads the setting as a whole and does not take null for it.
func (firewall ManagedAPIFirewall) MarshalJSON() ([]byte, error) {
	type wireFirewall ManagedAPIFirewall
	wire := wireFirewall(firewall)
	if wire.AllowedNetworks == nil {
		wire.AllowedNetworks = []string{}
	}
	return json.Marshal(wire)
}

// ManagedAPIFirewallResponse is the platform's answer to an API firewall
// change: the setting as it now stands, its networks in canonical CIDR form.
// The change is applied before the platform answers. APIFirewall is nil when
// the answer carries no setting, which says nothing about the firewall: it
// is not read as off. -o json prints the platform's whole answer.
type ManagedAPIFirewallResponse struct {
	RawDocument `json:"-" yaml:"-"`
	ClusterID   string              `json:"cluster_id"`
	APIFirewall *ManagedAPIFirewall `json:"api_firewall"`
}

type CreateManagedClusterRequest struct {
	Name                 string                          `json:"name"`
	Description          *string                         `json:"description,omitempty"`
	CredentialID         string                          `json:"credential_id,omitempty"`
	Location             string                          `json:"location"`
	KubernetesVersion    *string                         `json:"kubernetes_version,omitempty"`
	NodePools            []ManagedClusterNodePoolRequest `json:"node_pools"`
	GitopsCredentialName *string                         `json:"gitops_credential_name,omitempty"`
	GitopsRepository     *string                         `json:"gitops_repository,omitempty"`
	GitopsBranch         *string                         `json:"gitops_branch,omitempty"`
	Kapsule              *KapsuleClusterOptions          `json:"kapsule,omitempty"`
	AnkraCloudK8s        *AnkraCloudK8sClusterOptions    `json:"ankracloud_k8s,omitempty"`
	Aks                  *AksClusterOptions              `json:"aks,omitempty"`
	// IncludeNetworking and IncludeDNS are sent only when the caller set
	// them: the platform defaults both on, and an older platform that does
	// not know them would otherwise read a value it never asked for.
	IncludeNetworking *bool   `json:"include_networking,omitempty"`
	IncludeDNS        *bool   `json:"include_dns,omitempty"`
	Environment       *string `json:"environment,omitempty"`
	Criticality       *string `json:"criticality,omitempty"`
}

type CreateManagedClusterResponse struct {
	ClusterID string `json:"cluster_id"`
	Name      string `json:"name"`
	// Warnings are what the provider said about the create while accepting
	// it, such as credit that runs out soon. Empty on a create the provider
	// had nothing to say about, and on platforms that predate the field.
	Warnings []ManagedClusterCreateWarning `json:"warnings,omitempty"`
}

// ManagedClusterCreateWarning is one thing the provider said about a create
// it accepted: a machine-readable code and the sentence to show a person.
type ManagedClusterCreateWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type DeprovisionManagedClusterResponse struct {
	Success         bool     `json:"success"`
	ClusterID       string   `json:"cluster_id"`
	OperationID     *string  `json:"operation_id,omitempty"`
	ResourcesMarked int      `json:"resources_marked"`
	Errors          []string `json:"errors"`
}

type ScaleManagedNodePoolRequest struct {
	Count int `json:"count"`
}

type ScaleManagedNodePoolResponse struct {
	ClusterID    string `json:"cluster_id"`
	NodePoolName string `json:"node_pool_name"`
	Count        int    `json:"count"`
}

type AddManagedNodePoolRequest struct {
	Name        string                      `json:"name"`
	Size        string                      `json:"size"`
	Count       int                         `json:"count"`
	Labels      map[string]string           `json:"labels,omitempty"`
	Taints      []NodeTaint                 `json:"taints,omitempty"`
	Autoscaling *ManagedNodePoolAutoscaling `json:"autoscaling,omitempty"`
	ManagedNodePoolPlacement
}

type AddManagedNodePoolResponse struct {
	ClusterID    string `json:"cluster_id"`
	NodePoolName string `json:"node_pool_name"`
	Count        int    `json:"count"`
}

type DeleteManagedNodePoolResponse struct {
	ClusterID    string `json:"cluster_id"`
	NodePoolName string `json:"node_pool_name"`
}

// UpdateManagedNodePoolRequest mirrors the backend's ManagedPoolUpdateRequest:
// every member is optional, but the backend rejects an empty body, so callers
// must set at least one field.
type UpdateManagedNodePoolRequest struct {
	Count              *int  `json:"count,omitempty"`
	AutoscalingEnabled *bool `json:"autoscaling_enabled,omitempty"`
	AutoscalingMin     *int  `json:"autoscaling_min,omitempty"`
	AutoscalingMax     *int  `json:"autoscaling_max,omitempty"`
	ExternallyManaged  *bool `json:"externally_managed,omitempty"`
}

// UpdateManagedNodePoolResponse mirrors the backend's
// ManagedPoolOperationResponse; nullable members stay pointers.
type UpdateManagedNodePoolResponse struct {
	ClusterID          string `json:"cluster_id"`
	NodePoolName       string `json:"node_pool_name"`
	Count              *int   `json:"count"`
	AutoscalingEnabled *bool  `json:"autoscaling_enabled"`
	AutoscalingMin     *int   `json:"autoscaling_min"`
	AutoscalingMax     *int   `json:"autoscaling_max"`
	ExternallyManaged  *bool  `json:"externally_managed"`
}

// ManagedClusterLifecycleResponse is the status payload the stop and start
// endpoints return.
type ManagedClusterLifecycleResponse struct {
	ClusterID string `json:"cluster_id"`
	Status    string `json:"status"`
}

type UpgradeManagedK8sVersionRequest struct {
	Version string `json:"version"`
}

// UpgradeManagedK8sVersionResponse is the platform's answer to a managed
// upgrade: it accepted the target and started the managed_k8s_upgrade
// operation that runs it. That operation is platform-scoped - it carries no
// cluster id - so `ankra cluster operations list --cluster <id>` never lists
// it; OperationID is the only handle on it, read by id.
type UpgradeManagedK8sVersionResponse struct {
	ClusterID   string `json:"cluster_id"`
	Version     string `json:"version"`
	OperationID string `json:"operation_id,omitempty"`
}

// ManagedControlPlaneTierDevelopment and ManagedControlPlaneTierProduction
// are the Ankra Cloud Kubernetes control plane tiers: one replica with no
// control plane fee, or three replicas.
const (
	ManagedControlPlaneTierDevelopment = "development"
	ManagedControlPlaneTierProduction  = "production"
)

// ChangeManagedControlPlaneRequest moves a managed cluster to another control
// plane tier. ConfirmAvailabilityReduction must be true to go from
// production to development, which drops the control plane to one replica.
type ChangeManagedControlPlaneRequest struct {
	Tier                         string `json:"tier"`
	ConfirmAvailabilityReduction bool   `json:"confirm_availability_reduction"`
}

// ChangeManagedControlPlaneResponse is the platform's answer to a tier
// change: it accepted the tier and started the operation that applies it.
// OperationID is empty only when the platform named none. -o json prints the
// platform's whole answer.
type ChangeManagedControlPlaneResponse struct {
	RawDocument `json:"-" yaml:"-"`
	ClusterID   string `json:"cluster_id"`
	Tier        string `json:"tier,omitempty"`
	OperationID string `json:"operation_id,omitempty"`
}

// ManagedClusterPlacement says where the provider stands on placing a
// managed cluster's control plane: "placed", "pending_spread" (waiting for
// room to spread its replicas) or "spreading". BillingNote says how the wait
// is billed. Since is nil when the platform recorded no start.
type ManagedClusterPlacement struct {
	State       string   `json:"state"`
	Reasons     []string `json:"reasons,omitempty"`
	Since       *string  `json:"since,omitempty"`
	BillingNote *string  `json:"billing_note,omitempty"`
}

// ManagedClusterNodePoolSummary is one node pool as the managed status
// endpoint reports it. Fields the CLI does not render are left undecoded.
type ManagedClusterNodePoolSummary struct {
	Name  string `json:"name"`
	Size  string `json:"size"`
	Count int    `json:"count"`
}

// ManagedClusterStatusResponse is the provider-side status of a managed
// cluster. Placement is nil for providers and platforms that report none,
// and APIFirewall is nil when the platform does not know the cluster's API
// firewall. -o json prints the platform's whole answer.
type ManagedClusterStatusResponse struct {
	RawDocument       `json:"-" yaml:"-"`
	ClusterID         string                          `json:"cluster_id"`
	ProviderClusterID string                          `json:"provider_cluster_id"`
	Status            string                          `json:"status"`
	Version           *string                         `json:"version"`
	Endpoint          *string                         `json:"endpoint"`
	CNI               *string                         `json:"cni"`
	NodePools         []ManagedClusterNodePoolSummary `json:"node_pools"`
	Placement         *ManagedClusterPlacement        `json:"placement,omitempty"`
	APIFirewall       *ManagedAPIFirewall             `json:"api_firewall,omitempty"`
}

// ManagedControlPlaneOption is one control plane tier a create can name.
// EarlyAccess marks a tier offered before general availability; it is false
// on platforms that predate the field.
type ManagedControlPlaneOption struct {
	ControlPlane          string  `json:"control_plane"`
	Replicas              int     `json:"replicas"`
	HighAvailability      bool    `json:"high_availability"`
	FeeMonthly            float64 `json:"fee_monthly"`
	IsDefault             bool    `json:"is_default"`
	ProductionRecommended bool    `json:"production_recommended"`
	Description           string  `json:"description"`
	EarlyAccess           bool    `json:"early_access,omitempty"`
}

// ManagedLocationOption is one region or zone a create can name.
type ManagedLocationOption struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name,omitempty"`
}

// ManagedVersionOption is one Kubernetes version a create can name.
type ManagedVersionOption struct {
	Version   string `json:"version"`
	IsDefault bool   `json:"is_default"`
}

// ManagedSizeOption is one node size a pool can name. Nullable numbers stay
// pointers, since providers do not report every one.
type ManagedSizeOption struct {
	Slug         string   `json:"slug"`
	Label        string   `json:"label"`
	Region       string   `json:"region"`
	VCPUs        *int     `json:"vcpus"`
	MemoryGB     *float64 `json:"memory_gb"`
	DiskGB       *int     `json:"disk_gb"`
	PriceMonthly *float64 `json:"price_monthly"`
}

// ManagedOptionsResponse is what a create can choose from at a provider:
// locations, versions, node sizes and, on Ankra Cloud Kubernetes, the
// control plane tiers. Fields the CLI does not render are left undecoded;
// -o json prints the platform's whole answer.
type ManagedOptionsResponse struct {
	RawDocument            `json:"-" yaml:"-"`
	Locations              []ManagedLocationOption     `json:"locations"`
	VersionOptions         []ManagedVersionOption      `json:"version_options"`
	Sizes                  []ManagedSizeOption         `json:"sizes"`
	ControlPlanes          []ManagedControlPlaneOption `json:"control_planes,omitempty"`
	ControlPlaneFeeMonthly *float64                    `json:"control_plane_fee_monthly,omitempty"`
	PricingUnavailable     bool                        `json:"pricing_unavailable"`
	Incomplete             bool                        `json:"incomplete"`
	IncompleteRegions      []string                    `json:"incomplete_regions,omitempty"`
}

func (c *Client) managedClusterBasePath(provider ManagedK8sProvider) string {
	return fmt.Sprintf("%s/api/v1/clusters/managed/%s", c.BaseURL, url.PathEscape(string(provider)))
}

func (c *Client) CreateManagedCluster(provider ManagedK8sProvider, request CreateManagedClusterRequest) (*CreateManagedClusterResponse, error) {
	requestURL := c.managedClusterBasePath(provider)
	var response CreateManagedClusterResponse
	if err := c.postCSRFJSON(requestURL, request, &response, "create managed cluster"); err != nil {
		return nil, err
	}
	return &response, nil
}

// DeprovisionManagedCluster deletes the cluster at the provider and in
// Ankra. For the providers whose bare DELETE only disconnects (Kapsule,
// Ankra Cloud Kubernetes) it goes through delete-provider-cluster, so the
// provider-side cluster is really removed.
func (c *Client) DeprovisionManagedCluster(provider ManagedK8sProvider, clusterID string, force bool) (*DeprovisionManagedClusterResponse, error) {
	requestURL := fmt.Sprintf("%s/%s", c.managedClusterBasePath(provider), url.PathEscape(clusterID))
	if managedProviderDeleteIsExplicit(provider) {
		requestURL += "/delete-provider-cluster"
	}
	if force {
		requestURL += "?force=true"
	}
	var response DeprovisionManagedClusterResponse
	if managedProviderDeleteIsExplicit(provider) {
		if deleteError := c.postCSRFJSON(requestURL, nil, &response, "delete provider managed cluster"); deleteError != nil {
			return nil, deleteError
		}
		return &response, nil
	}
	if deleteError := c.deleteCSRFJSON(requestURL, &response, "deprovision managed cluster"); deleteError != nil {
		return nil, deleteError
	}
	return &response, nil
}

// DisconnectManagedCluster removes the cluster from Ankra and leaves it
// running at the provider, whether Ankra created it or imported it.
func (c *Client) DisconnectManagedCluster(provider ManagedK8sProvider, clusterID string, force bool) (*DeprovisionManagedClusterResponse, error) {
	requestURL := fmt.Sprintf("%s/%s/disconnect", c.managedClusterBasePath(provider), url.PathEscape(clusterID))
	if force {
		requestURL += "?force=true"
	}
	var response DeprovisionManagedClusterResponse
	if disconnectError := c.postCSRFJSON(requestURL, nil, &response, "disconnect managed cluster"); disconnectError != nil {
		return nil, disconnectError
	}
	return &response, nil
}

func (c *Client) ScaleManagedNodePool(provider ManagedK8sProvider, clusterID, nodePoolName string, count int) (*ScaleManagedNodePoolResponse, error) {
	requestURL := fmt.Sprintf(
		"%s/%s/node-pools/%s/scale",
		c.managedClusterBasePath(provider),
		url.PathEscape(clusterID),
		url.PathEscape(nodePoolName),
	)
	var response ScaleManagedNodePoolResponse
	requestBody := ScaleManagedNodePoolRequest{Count: count}
	if err := c.postCSRFJSON(requestURL, requestBody, &response, "scale managed node pool"); err != nil {
		return nil, err
	}
	return &response, nil
}

func (c *Client) AddManagedNodePool(provider ManagedK8sProvider, clusterID string, request AddManagedNodePoolRequest) (*AddManagedNodePoolResponse, error) {
	requestURL := fmt.Sprintf("%s/%s/node-pools", c.managedClusterBasePath(provider), url.PathEscape(clusterID))
	var response AddManagedNodePoolResponse
	if err := c.postCSRFJSON(requestURL, request, &response, "add managed node pool"); err != nil {
		return nil, err
	}
	return &response, nil
}

func (c *Client) DeleteManagedNodePool(provider ManagedK8sProvider, clusterID, nodePoolName string) (*DeleteManagedNodePoolResponse, error) {
	requestURL := fmt.Sprintf(
		"%s/%s/node-pools/%s",
		c.managedClusterBasePath(provider),
		url.PathEscape(clusterID),
		url.PathEscape(nodePoolName),
	)
	var response DeleteManagedNodePoolResponse
	if err := c.deleteCSRFJSON(requestURL, &response, "delete managed node pool"); err != nil {
		return nil, err
	}
	return &response, nil
}

func (c *Client) UpdateManagedNodePool(provider ManagedK8sProvider, clusterID, nodePoolName string, request UpdateManagedNodePoolRequest) (*UpdateManagedNodePoolResponse, error) {
	requestURL := fmt.Sprintf(
		"%s/%s/node-pools/%s",
		c.managedClusterBasePath(provider),
		url.PathEscape(clusterID),
		url.PathEscape(nodePoolName),
	)
	var response UpdateManagedNodePoolResponse
	if err := c.patchCSRFJSON(requestURL, request, &response, "update managed node pool"); err != nil {
		return nil, err
	}
	return &response, nil
}

func (c *Client) StopManagedCluster(provider ManagedK8sProvider, clusterID string) (*ManagedClusterLifecycleResponse, error) {
	requestURL := fmt.Sprintf("%s/%s/stop", c.managedClusterBasePath(provider), url.PathEscape(clusterID))
	var response ManagedClusterLifecycleResponse
	if err := c.postCSRFJSON(requestURL, nil, &response, "stop managed cluster"); err != nil {
		return nil, err
	}
	return &response, nil
}

func (c *Client) StartManagedCluster(provider ManagedK8sProvider, clusterID string) (*ManagedClusterLifecycleResponse, error) {
	requestURL := fmt.Sprintf("%s/%s/start", c.managedClusterBasePath(provider), url.PathEscape(clusterID))
	var response ManagedClusterLifecycleResponse
	if err := c.postCSRFJSON(requestURL, nil, &response, "start managed cluster"); err != nil {
		return nil, err
	}
	return &response, nil
}

func (c *Client) UpgradeManagedK8sVersion(provider ManagedK8sProvider, clusterID, version string) (*UpgradeManagedK8sVersionResponse, error) {
	requestURL := fmt.Sprintf("%s/%s/upgrade", c.managedClusterBasePath(provider), url.PathEscape(clusterID))
	var response UpgradeManagedK8sVersionResponse
	requestBody := UpgradeManagedK8sVersionRequest{Version: version}
	if err := c.postCSRFJSON(requestURL, requestBody, &response, "upgrade managed kubernetes version"); err != nil {
		return nil, err
	}
	return &response, nil
}

// ChangeManagedControlPlane moves a managed cluster to another control
// plane tier.
func (c *Client) ChangeManagedControlPlane(provider ManagedK8sProvider, clusterID string, request ChangeManagedControlPlaneRequest) (*ChangeManagedControlPlaneResponse, error) {
	requestURL := fmt.Sprintf("%s/%s/control-plane", c.managedClusterBasePath(provider), url.PathEscape(clusterID))
	var response ChangeManagedControlPlaneResponse
	if err := c.postCSRFJSON(requestURL, request, &response, "change managed control plane"); err != nil {
		return nil, err
	}
	return &response, nil
}

// SetManagedAPIFirewall replaces a managed cluster's API firewall setting
// and returns the setting the platform applied.
func (c *Client) SetManagedAPIFirewall(provider ManagedK8sProvider, clusterID string, firewall ManagedAPIFirewall) (*ManagedAPIFirewallResponse, error) {
	requestURL := fmt.Sprintf("%s/%s/api-firewall", c.managedClusterBasePath(provider), url.PathEscape(clusterID))
	var response ManagedAPIFirewallResponse
	if setError := c.putCSRFJSON(requestURL, firewall, &response, "set managed api firewall"); setError != nil {
		return nil, setError
	}
	return &response, nil
}

// GetManagedClusterStatus reads a managed cluster's provider-side status.
func (c *Client) GetManagedClusterStatus(provider ManagedK8sProvider, clusterID string) (*ManagedClusterStatusResponse, error) {
	requestURL := fmt.Sprintf("%s/%s/status", c.managedClusterBasePath(provider), url.PathEscape(clusterID))
	var response ManagedClusterStatusResponse
	if err := c.sendJSON(http.MethodGet, requestURL, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// GetManagedOptions lists what a create can choose from at the provider.
// credentialID may be empty for Ankra Cloud Kubernetes, which then uses the
// organisation's built-in Ankra Cloud credential; region narrows the sizes.
func (c *Client) GetManagedOptions(provider ManagedK8sProvider, credentialID, region string) (*ManagedOptionsResponse, error) {
	query := url.Values{}
	if credentialID != "" {
		query.Set("credential_id", credentialID)
	}
	if region != "" {
		query.Set("region", region)
	}
	requestURL := c.managedClusterBasePath(provider) + "/options"
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	var response ManagedOptionsResponse
	if err := c.sendJSON(http.MethodGet, requestURL, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// DiscoveredManagedCluster is one cluster the provider account already runs,
// as returned by the discover endpoint. Fields the CLI does not render
// (node pools, CNI, ownership) are deliberately left undecoded.
type DiscoveredManagedCluster struct {
	ProviderClusterID string  `json:"provider_cluster_id"`
	Name              string  `json:"name"`
	Location          string  `json:"location"`
	Version           *string `json:"version"`
	Status            string  `json:"status"`
	NodeCount         int     `json:"node_count"`
	AlreadyImported   bool    `json:"already_imported"`
}

type DiscoverManagedClustersResponse struct {
	Clusters          []DiscoveredManagedCluster `json:"clusters"`
	Incomplete        bool                       `json:"incomplete"`
	IncompleteRegions []string                   `json:"incomplete_regions"`
}

// DiscoverManagedClusters lists the managed Kubernetes clusters the
// credential can see at the provider, marking the ones already imported.
func (c *Client) DiscoverManagedClusters(provider ManagedK8sProvider, credentialID string) (*DiscoverManagedClustersResponse, error) {
	requestURL := fmt.Sprintf("%s/discover?credential_id=%s",
		c.managedClusterBasePath(provider), url.QueryEscape(credentialID))
	var response DiscoverManagedClustersResponse
	if err := c.getJSON(requestURL, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

type ImportManagedClusterRequest struct {
	ProviderClusterID string  `json:"provider_cluster_id"`
	CredentialID      string  `json:"credential_id"`
	Name              *string `json:"name,omitempty"`
	Description       *string `json:"description,omitempty"`
	Environment       *string `json:"environment,omitempty"`
	Criticality       *string `json:"criticality,omitempty"`
}

type ImportManagedClusterResponse struct {
	ClusterID         string `json:"cluster_id"`
	Name              string `json:"name"`
	ProviderClusterID string `json:"provider_cluster_id"`
}

// ImportManagedCluster adopts an existing provider-side managed cluster into
// Ankra: the backend fetches the kubeconfig through the provider API and
// installs the agent, so there is nothing to run against the cluster.
func (c *Client) ImportManagedCluster(provider ManagedK8sProvider, request ImportManagedClusterRequest) (*ImportManagedClusterResponse, error) {
	requestURL := c.managedClusterBasePath(provider) + "/import"
	var response ImportManagedClusterResponse
	if err := c.postCSRFJSON(requestURL, request, &response, "import managed cluster"); err != nil {
		return nil, err
	}
	return &response, nil
}
