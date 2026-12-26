package cmd

import (
	"context"
	"encoding/json"

	"ankra/internal/client"
)

// The baseMock stubs of applicationPageSettingsAPIClient. Every one refuses,
// so a test that reaches a call it did not mock fails on it.

func (m baseMock) ListApplicationEnvValues(context.Context, string, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) SetApplicationEnvValue(context.Context, string, string, string, string, bool) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) DeleteApplicationEnvValue(context.Context, string, string, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) InheritApplicationEnvValue(context.Context, string, string, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) GetMetricsTabs(context.Context, client.MetricsTabsOwner, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) SetMetricsTabs(context.Context, client.MetricsTabsOwner, string, []string, *int64) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) ResetMetricsTabs(context.Context, client.MetricsTabsOwner, string, int64) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) SetOwnMetricsTabs(context.Context, client.MetricsTabsOwner, string, []string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) SetLastMetricsTab(context.Context, client.MetricsTabsOwner, string, string, *string) error {
	return errOperationParityNotMocked
}

func (m baseMock) ListLogPatternMarks(context.Context, string, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) SetLogPatternMark(context.Context, string, string, string, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) DeleteLogPatternMark(context.Context, string, string, string) error {
	return errOperationParityNotMocked
}

func (m baseMock) ListFiringApplicationAlerts(context.Context, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) PreviewApplicationAlert(context.Context, string, string, client.ApplicationAlertCondition) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) ListApplicationDecisions(context.Context, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) AcceptApplicationDecision(context.Context, string, string, client.ApplicationDecisionAnswer) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) DeclineApplicationDecision(context.Context, string, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) ListClusterApplications(context.Context, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}
