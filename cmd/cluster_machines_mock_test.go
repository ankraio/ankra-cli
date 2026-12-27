package cmd

import (
	"context"

	"ankra/internal/client"
)

func (m baseMock) GetMachineInventory(ctx context.Context, kind string, clusterID string) (*client.MachineRunResult, error) {
	return nil, nil
}

func (m baseMock) RetireGoneMachines(ctx context.Context, kind string, clusterID string, resourceIDs []string) (*client.MachineRunResult, error) {
	return nil, nil
}
