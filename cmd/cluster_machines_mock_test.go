package cmd

import (
	"context"
	"errors"

	"ankra/internal/client"
)

func (m baseMock) GetMachineInventory(ctx context.Context, kind string, clusterID string) (*client.MachineRunResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RetireGoneMachines(ctx context.Context, kind string, clusterID string, resourceIDs []string) (*client.MachineRunResult, error) {
	return nil, errors.New("not implemented")
}
