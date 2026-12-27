package cmd

import (
	"context"
	"encoding/json"

	"ankra/internal/client"
)

// The baseMock stubs of alertSettingsAPIClient. Every one refuses, so a
// test that reaches a call it did not mock fails on it.

func (m baseMock) GetAlertStopSettings(context.Context) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) SetOrganisationAlertStopSetting(context.Context, client.AlertStopSetting) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) SetEnvironmentAlertStopSetting(context.Context, string, client.AlertStopSetting) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) RemoveEnvironmentAlertStopSetting(context.Context, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) GetClusterAlertStopSetting(context.Context, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) SetClusterAlertStopSetting(context.Context, string, client.AlertStopSetting) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) RemoveClusterAlertStopSetting(context.Context, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) ListServiceAlerts(context.Context, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) CreateServiceAlert(context.Context, string, client.ServiceAlertRequest) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) UpdateServiceAlert(context.Context, string, string, client.ServiceAlertRequest) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) DeleteServiceAlert(context.Context, string, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}
