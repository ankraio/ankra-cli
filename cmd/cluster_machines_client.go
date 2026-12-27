package cmd

import (
	"context"

	"ankra/internal/client"
)

// clusterMachinesAPIClient is the part of APIClient behind the cluster
// machines commands.
type clusterMachinesAPIClient interface {
	GetMachineInventory(ctx context.Context, kind string, clusterID string) (*client.MachineRunResult, error)
	RetireGoneMachines(ctx context.Context, kind string, clusterID string, resourceIDs []string) (*client.MachineRunResult, error)
}
