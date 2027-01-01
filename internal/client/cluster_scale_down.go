package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// AutoscalerScaleDown is why the Cluster Autoscaler keeps each autoscaled
// node of a cluster, as the platform judges it from its copy of the
// cluster. The platform's whole answer stays in RawDocument, so -o json
// prints every field, the ones this struct does not name included.
type AutoscalerScaleDown struct {
	RawDocument `json:"-" yaml:"-"`

	ClusterID   string `json:"cluster_id"`
	EvaluatedAt string `json:"evaluated_at"`
	Autoscaler  struct {
		State          string   `json:"state"`
		Namespace      string   `json:"namespace"`
		Deployment     string   `json:"deployment"`
		Version        string   `json:"version"`
		RulesVersion   string   `json:"rules_version"`
		SettingsSource string   `json:"settings_source"`
		Defaulted      []string `json:"defaulted_settings"`
	} `json:"autoscaler"`
	ClusterCopy struct {
		State      string  `json:"state"`
		ObservedAt *string `json:"observed_at"`
		AgeSeconds *int64  `json:"age_seconds"`
	} `json:"cluster_copy"`
	Groups         []ScaleDownGroup `json:"groups"`
	Nodes          []ScaleDownNode  `json:"nodes"`
	NodesNotListed int              `json:"nodes_not_listed"`
	Limits         []ScaleDownNote  `json:"limits"`
}

// ScaleDownGroup is one autoscaled node group or managed node pool.
// NodeCount and RemovableCount are nil when the platform has not read the
// cluster's nodes yet, which is not a group without nodes.
type ScaleDownGroup struct {
	Name                 string `json:"name"`
	NodeCount            *int   `json:"node_count"`
	MinCount             int    `json:"min_count"`
	MaxCount             int    `json:"max_count"`
	AutoscalerTargetSize *int   `json:"autoscaler_target_size"`
	AutoscalerMinSize    *int   `json:"autoscaler_min_size"`
	RemovableCount       *int   `json:"removable_count"`
}

// ScaleDownNode is one autoscaled node and why it stays. Group is empty for
// a node asked for by name that the platform's copy does not hold.
type ScaleDownNode struct {
	Name             string            `json:"name"`
	Group            string            `json:"group"`
	Verdict          string            `json:"verdict"`
	Summary          string            `json:"summary"`
	Reasons          []ScaleDownReason `json:"reasons"`
	ReasonsNotListed int               `json:"reasons_not_listed"`
	Utilization      *struct {
		Resource  string  `json:"resource"`
		Value     float64 `json:"value"`
		Threshold float64 `json:"threshold"`
	} `json:"utilization"`
	Unknowns []ScaleDownNote `json:"unknowns"`
}

// ScaleDownReason is one rule that keeps a node.
type ScaleDownReason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Pod     *struct {
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	} `json:"pod"`
}

// ScaleDownNote is something the answer could not judge, about one node
// (unknowns) or the whole cluster (limits).
type ScaleDownNote struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// GetAutoscalerScaleDown reads why the cluster's autoscaled nodes stay
// (GET /api/v1/clusters/{cluster_id}/autoscaler/scale-down). An empty
// groupName or nodeName asks for every autoscaled group or node.
func (c *Client) GetAutoscalerScaleDown(ctx context.Context, clusterID string, groupName string, nodeName string) (*AutoscalerScaleDown, error) {
	query := url.Values{}
	if groupName != "" {
		query.Set("node_group", groupName)
	}
	if nodeName != "" {
		query.Set("node", nodeName)
	}
	requestURL := fmt.Sprintf("%s/api/v1/clusters/%s/autoscaler/scale-down", c.BaseURL, url.PathEscape(clusterID))
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	var explanation AutoscalerScaleDown
	if getError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &explanation); getError != nil {
		return nil, getError
	}
	return &explanation, nil
}
