package cmd

import (
	"context"

	"ankra/internal/client"
)

// endpointAPIClient is the part of APIClient behind the endpoint commands.
type endpointAPIClient interface {
	ProbeEndpoint(ctx context.Context, probe client.EndpointProbeRequest) (*client.EndpointProbe, error)
	TraceRequestPath(ctx context.Context, trace client.RequestPathTraceRequest) (*client.RequestPathTrace, error)
}
