package client

// What happens to an alert's ticket once the alert stops firing, and the
// alerts of one managed service. Every answer is returned as the platform
// sent it.

import (
	"context"
	"encoding/json"
	"net/http"
	neturl "net/url"
)

const alertStopPolicyPath = "/api/v1/org/alerts/stop-policy"

// AlertStopSetting is one choice: OnStop is close or keep_open, and
// QuietMinutes, how long the alert must stay quiet before its ticket closes,
// is set only with close.
type AlertStopSetting struct {
	OnStop       string `json:"on_stop"`
	QuietMinutes *int   `json:"quiet_minutes,omitempty"`
}

// GetAlertStopSettings reads the organisation's setting, the environments and
// clusters with their own, and the platform's default.
// GET /api/v1/org/alerts/stop-policy
func (c *Client) GetAlertStopSettings(ctx context.Context) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet, alertStopPolicyPath, nil)
}

// SetOrganisationAlertStopSetting sets what applies where nothing closer does.
// PUT /api/v1/org/alerts/stop-policy
func (c *Client) SetOrganisationAlertStopSetting(ctx context.Context, setting AlertStopSetting) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPut, alertStopPolicyPath, setting)
}

// SetEnvironmentAlertStopSetting sets it for every cluster with an
// environment label.
// PUT /api/v1/org/alerts/stop-policy/environments
func (c *Client) SetEnvironmentAlertStopSetting(ctx context.Context, environment string, setting AlertStopSetting) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPut, alertStopPolicyPath+"/environments", struct {
		Environment string `json:"environment"`
		AlertStopSetting
	}{Environment: environment, AlertStopSetting: setting})
}

// RemoveEnvironmentAlertStopSetting takes an environment's own setting away.
// DELETE /api/v1/org/alerts/stop-policy/environments
func (c *Client) RemoveEnvironmentAlertStopSetting(ctx context.Context, environment string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodDelete,
		pathWithQuery(alertStopPolicyPath+"/environments", neturl.Values{"environment": []string{environment}}), nil)
}

// GetClusterAlertStopSetting reads the setting that applies to one cluster and
// the one it would have without its own.
// GET /api/v1/org/alerts/stop-policy/clusters/{cluster_id}
func (c *Client) GetClusterAlertStopSetting(ctx context.Context, clusterID string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet, alertStopPolicyPath+"/clusters/"+neturl.PathEscape(clusterID), nil)
}

// SetClusterAlertStopSetting sets it for one cluster.
// PUT /api/v1/org/alerts/stop-policy/clusters/{cluster_id}
func (c *Client) SetClusterAlertStopSetting(ctx context.Context, clusterID string, setting AlertStopSetting) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPut, alertStopPolicyPath+"/clusters/"+neturl.PathEscape(clusterID), setting)
}

// RemoveClusterAlertStopSetting takes a cluster's own setting away.
// DELETE /api/v1/org/alerts/stop-policy/clusters/{cluster_id}
func (c *Client) RemoveClusterAlertStopSetting(ctx context.Context, clusterID string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodDelete, alertStopPolicyPath+"/clusters/"+neturl.PathEscape(clusterID), nil)
}

// ServiceAlertCondition is what a service alert watches: Signal is
// not_answering, copy_not_ready, disk_above or backup_failed, and
// ThresholdPercent is set only for disk_above.
type ServiceAlertCondition struct {
	Signal           string `json:"signal"`
	HoldMinutes      int    `json:"hold_minutes"`
	ThresholdPercent int    `json:"threshold_percent,omitempty"`
}

// ServiceAlertRequest is the body of a create or a full update. An empty Name
// is left out, and the platform names the alert after its condition; an empty
// Severity is left out too, and an update keeps the stored one.
type ServiceAlertRequest struct {
	Name      string                `json:"name,omitempty"`
	Condition ServiceAlertCondition `json:"condition"`
	SendTo    []string              `json:"send_to"`
	Severity  string                `json:"severity,omitempty"`
}

func serviceAlertsPath(instanceID string) string {
	return "/api/v1/org/service-admission/instances/" + neturl.PathEscape(instanceID) + "/alerts"
}

// ListServiceAlerts reads the alerts of one managed service.
// GET /api/v1/org/service-admission/instances/{instance_id}/alerts
func (c *Client) ListServiceAlerts(ctx context.Context, instanceID string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet, serviceAlertsPath(instanceID), nil)
}

// CreateServiceAlert adds an alert to a managed service.
// POST /api/v1/org/service-admission/instances/{instance_id}/alerts
func (c *Client) CreateServiceAlert(ctx context.Context, instanceID string, request ServiceAlertRequest) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPost, serviceAlertsPath(instanceID), request)
}

// UpdateServiceAlert replaces one of a service's own alerts.
// PUT /api/v1/org/service-admission/instances/{instance_id}/alerts/{alert_id}
func (c *Client) UpdateServiceAlert(ctx context.Context, instanceID string, alertID string, request ServiceAlertRequest) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodPut, serviceAlertsPath(instanceID)+"/"+neturl.PathEscape(alertID), request)
}

// DeleteServiceAlert removes one of a service's own alerts with its rule.
// DELETE /api/v1/org/service-admission/instances/{instance_id}/alerts/{alert_id}
func (c *Client) DeleteServiceAlert(ctx context.Context, instanceID string, alertID string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodDelete, serviceAlertsPath(instanceID)+"/"+neturl.PathEscape(alertID), nil)
}
