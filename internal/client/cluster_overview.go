package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// ClusterOverview is what the cluster's overview page shows at a glance. The
// platform's whole answer stays in RawDocument.
type ClusterOverview struct {
	RawDocument `json:"-" yaml:"-"`

	ClusterInfo struct {
		Name              string  `json:"name"`
		KubernetesVersion string  `json:"kubernetes_version"`
		Environment       *string `json:"environment"`
	} `json:"cluster_info"`
	HealthScore struct {
		Status string `json:"status"`
		Score  int    `json:"score"`
	} `json:"health_score"`
	AgentStatus struct {
		IsOnline         bool    `json:"is_online"`
		Version          *string `json:"version"`
		UpgradeAvailable bool    `json:"upgrade_available"`
		LatestVersion    *string `json:"latest_version"`
		LastCheckin      *string `json:"last_checkin"`
	} `json:"agent_status"`
	GitStatus struct {
		Connected     bool    `json:"connected"`
		RepositoryURL *string `json:"repository_url"`
		Branch        *string `json:"branch"`
	} `json:"git_status"`
	NodeStats struct {
		Total int `json:"total"`
		Ready int `json:"ready"`
	} `json:"node_stats"`
	PodStats struct {
		Total   int `json:"total"`
		Running int `json:"running"`
		Pending int `json:"pending"`
		Failed  int `json:"failed"`
	} `json:"pod_stats"`
	AddonStats struct {
		Total    int `json:"total"`
		Healthy  int `json:"healthy"`
		Degraded int `json:"degraded"`
	} `json:"addon_stats"`
	IngressStats struct {
		Total   int `json:"total"`
		WithTLS int `json:"with_tls"`
	} `json:"ingress_stats"`
	NamespaceCount  int `json:"namespace_count"`
	RecentOperation *struct {
		ID        string  `json:"id"`
		Name      string  `json:"name"`
		Status    string  `json:"status"`
		CreatedAt *string `json:"created_at"`
	} `json:"recent_operation"`
	CacheInfo struct {
		StalenessSeconds int `json:"staleness_seconds"`
	} `json:"cache_info"`
	SetupStopped *struct {
		ExecutionID  string  `json:"execution_id"`
		Status       string  `json:"status"`
		ErrorExcerpt *string `json:"error_excerpt"`
	} `json:"setup_stopped"`
	CredentialRejection *struct {
		CredentialName string `json:"credential_name"`
		Provider       string `json:"provider"`
		SecretName     string `json:"secret_name"`
	} `json:"credential_rejection"`
}

// ClusterArchitecture is the map of a cluster's namespaces and the parts in
// them.
type ClusterArchitecture struct {
	RawDocument `json:"-" yaml:"-"`

	Mirror     string  `json:"mirror"`
	ObservedAt *string `json:"observed_at"`
	Groups     []struct {
		Namespace string `json:"namespace"`
		Expanded  bool   `json:"expanded"`
		Owner     struct {
			Kind string  `json:"kind"`
			Name *string `json:"name"`
		} `json:"owner"`
		Counts struct {
			EntryPoints int `json:"entry_points"`
			Services    int `json:"services"`
			Workloads   int `json:"workloads"`
			Storage     int `json:"storage"`
		} `json:"counts"`
	} `json:"groups"`
	Nodes []struct {
		ID     string  `json:"id"`
		Detail *string `json:"detail"`
		State  string  `json:"state"`
	} `json:"nodes"`
	Edges []struct {
		From string `json:"from"`
		To   string `json:"to"`
		Says string `json:"says"`
	} `json:"edges"`
	Capped   bool     `json:"capped"`
	NotDrawn []string `json:"not_drawn"`
}

// GetClusterOverview reads the overview summary
// (GET /api/v1/org/clusters/imported/{cluster_id}/overview/summary).
func (c *Client) GetClusterOverview(ctx context.Context, clusterID string) (*ClusterOverview, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/overview/summary", c.BaseURL, url.PathEscape(clusterID))
	var overview ClusterOverview
	if getError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &overview); getError != nil {
		return nil, getError
	}
	return &overview, nil
}

// GetClusterArchitecture reads the architecture map
// (GET /api/v1/clusters/{cluster_id}/architecture). An empty applicationID
// asks for the whole cluster; environmentID narrows applicationID.
func (c *Client) GetClusterArchitecture(ctx context.Context, clusterID string, applicationID string, environmentID string) (*ClusterArchitecture, error) {
	query := url.Values{}
	if applicationID != "" {
		query.Set("application_id", applicationID)
	}
	if environmentID != "" {
		query.Set("environment_id", environmentID)
	}
	requestURL := fmt.Sprintf("%s/api/v1/clusters/%s/architecture?%s", c.BaseURL, url.PathEscape(clusterID), query.Encode())
	var architecture ClusterArchitecture
	if getError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &architecture); getError != nil {
		return nil, getError
	}
	return &architecture, nil
}
