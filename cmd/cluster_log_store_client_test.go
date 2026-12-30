package cmd

import (
	"context"
	"encoding/json"

	"ankra/internal/client"
)

// The baseMock stubs of logStoreAPIClient. Every one refuses, so a
// test that reaches a call it did not mock fails on it.

func (m baseMock) QueryClusterLogStore(context.Context, string, client.LogStoreRequest) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) CountClusterLogStoreFields(context.Context, string, client.LogStoreRequest) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) ReadClusterLogStorePatterns(context.Context, string, client.LogStoreRequest) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) CountClusterLogStoreVolume(context.Context, string, client.LogStoreRequest) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}
