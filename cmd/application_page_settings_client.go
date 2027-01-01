package cmd

import (
	"context"
	"encoding/json"

	"ankra/internal/client"
)

// applicationPageSettingsAPIClient is the part of APIClient behind the
// commands for what an application's and a cluster's own pages keep: plain
// environment values, Metrics tabs, log pattern marks, firing alerts and the
// log alert check, the setup decisions, and the applications of a cluster.
type applicationPageSettingsAPIClient interface {
	ListApplicationEnvValues(ctx context.Context, applicationID string, environmentID string) (json.RawMessage, error)
	SetApplicationEnvValue(ctx context.Context, applicationID string, environmentID string, key string, value string, confirmPlain bool) (json.RawMessage, error)
	DeleteApplicationEnvValue(ctx context.Context, applicationID string, environmentID string, key string) (json.RawMessage, error)
	InheritApplicationEnvValue(ctx context.Context, applicationID string, environmentID string, key string) (json.RawMessage, error)

	GetMetricsTabs(ctx context.Context, owner client.MetricsTabsOwner, ownerID string) (json.RawMessage, error)
	SetMetricsTabs(ctx context.Context, owner client.MetricsTabsOwner, ownerID string, tabs []string, baseVersion *int64) (json.RawMessage, error)
	ResetMetricsTabs(ctx context.Context, owner client.MetricsTabsOwner, ownerID string, baseVersion int64) (json.RawMessage, error)
	SetOwnMetricsTabs(ctx context.Context, owner client.MetricsTabsOwner, ownerID string, tabs []string) (json.RawMessage, error)
	SetLastMetricsTab(ctx context.Context, owner client.MetricsTabsOwner, ownerID string, tab string, dashboardID *string) error

	ListLogPatternMarks(ctx context.Context, applicationID string, environmentID string) (json.RawMessage, error)
	SetLogPatternMark(ctx context.Context, applicationID string, environmentID string, pattern string, mark string) (json.RawMessage, error)
	DeleteLogPatternMark(ctx context.Context, applicationID string, environmentID string, patternHash string) error

	ListFiringApplicationAlerts(ctx context.Context, applicationID string) (json.RawMessage, error)
	PreviewApplicationAlert(ctx context.Context, applicationID string, environmentID string, condition client.ApplicationAlertCondition) (json.RawMessage, error)

	ListApplicationDecisions(ctx context.Context, applicationID string) (json.RawMessage, error)
	AcceptApplicationDecision(ctx context.Context, applicationID string, decisionID string, answer client.ApplicationDecisionAnswer) (json.RawMessage, error)
	DeclineApplicationDecision(ctx context.Context, applicationID string, decisionID string) (json.RawMessage, error)

	ListClusterApplications(ctx context.Context, clusterID string) (json.RawMessage, error)
}
