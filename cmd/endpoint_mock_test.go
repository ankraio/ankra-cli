package cmd

import (
	"context"

	"ankra/internal/client"
)

func (m baseMock) ProbeEndpoint(ctx context.Context, probe client.EndpointProbeRequest) (*client.EndpointProbe, error) {
	return nil, nil
}

func (m baseMock) TraceRequestPath(ctx context.Context, trace client.RequestPathTraceRequest) (*client.RequestPathTrace, error) {
	return nil, nil
}
