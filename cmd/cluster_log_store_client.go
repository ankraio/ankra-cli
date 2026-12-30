package cmd

import (
	"context"
	"encoding/json"

	"ankra/internal/client"
)

// logStoreAPIClient is the part of APIClient behind 'ankra cluster log-store'.
type logStoreAPIClient interface {
	QueryClusterLogStore(ctx context.Context, clusterID string, request client.LogStoreRequest) (json.RawMessage, error)
	CountClusterLogStoreFields(ctx context.Context, clusterID string, request client.LogStoreRequest) (json.RawMessage, error)
	ReadClusterLogStorePatterns(ctx context.Context, clusterID string, request client.LogStoreRequest) (json.RawMessage, error)
	CountClusterLogStoreVolume(ctx context.Context, clusterID string, request client.LogStoreRequest) (json.RawMessage, error)
}
