package cmd

import (
	"context"
	"encoding/json"

	"ankra/internal/client"
)

// alertSettingsAPIClient is the part of APIClient behind 'ankra alerts
// stop-setting' and 'ankra services alerts'.
type alertSettingsAPIClient interface {
	GetAlertStopSettings(ctx context.Context) (json.RawMessage, error)
	SetOrganisationAlertStopSetting(ctx context.Context, setting client.AlertStopSetting) (json.RawMessage, error)
	SetEnvironmentAlertStopSetting(ctx context.Context, environment string, setting client.AlertStopSetting) (json.RawMessage, error)
	RemoveEnvironmentAlertStopSetting(ctx context.Context, environment string) (json.RawMessage, error)
	GetClusterAlertStopSetting(ctx context.Context, clusterID string) (json.RawMessage, error)
	SetClusterAlertStopSetting(ctx context.Context, clusterID string, setting client.AlertStopSetting) (json.RawMessage, error)
	RemoveClusterAlertStopSetting(ctx context.Context, clusterID string) (json.RawMessage, error)

	ListServiceAlerts(ctx context.Context, instanceID string) (json.RawMessage, error)
	CreateServiceAlert(ctx context.Context, instanceID string, request client.ServiceAlertRequest) (json.RawMessage, error)
	UpdateServiceAlert(ctx context.Context, instanceID string, alertID string, request client.ServiceAlertRequest) (json.RawMessage, error)
	DeleteServiceAlert(ctx context.Context, instanceID string, alertID string) (json.RawMessage, error)
}
