package cmd

import (
	"context"
	"encoding/json"

	"ankra/internal/client"
)

// The baseMock stubs of deployFileInstallAPIClient. Every one refuses, so a
// test that reaches a call it did not mock fails on it.

func (m baseMock) ImportDeployFileInstall(context.Context, client.DeployFileImportRequest) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) GetStackProfileDocument(context.Context, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}
