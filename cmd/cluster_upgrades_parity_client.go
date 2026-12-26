package cmd

import (
	"context"

	"ankra/internal/client"
)

// clusterUpgradesParityAPIClient is the part of APIClient behind the upgrade
// plan and policy commands, the state restore reads, bastion hardening, and
// the namespace map and profile commands.
type clusterUpgradesParityAPIClient interface {
	PreviewUpgradePlan(ctx context.Context, kind string, clusterID string, targetVersion string, start client.UpgradePlanStart) (*client.UpgradePlanPreview, error)
	ListUpgradePlans(ctx context.Context, kind string, clusterID string, limit int) (*client.UpgradePlanList, error)
	GetUpgradePlan(ctx context.Context, kind string, clusterID string, planID string) (*client.UpgradePlan, error)
	CreateUpgradePlan(ctx context.Context, kind string, clusterID string, request client.CreateUpgradePlanRequest) (*client.UpgradePlan, error)
	PauseUpgradePlan(ctx context.Context, kind string, clusterID string, planID string) (*client.UpgradePlan, error)
	ResumeUpgradePlan(ctx context.Context, kind string, clusterID string, planID string, request client.ResumeUpgradePlanRequest) (*client.UpgradePlan, error)
	CancelUpgradePlan(ctx context.Context, kind string, clusterID string, planID string) (*client.UpgradePlan, error)

	GetKubernetesUpgradePolicy(ctx context.Context, kind string, clusterID string) (*client.KubernetesUpgradePolicy, error)
	UpdateKubernetesUpgradePolicy(ctx context.Context, kind string, clusterID string, change client.KubernetesUpgradePolicyChange) (*client.KubernetesUpgradePolicy, error)

	GetStateRestorePlan(ctx context.Context, kind string, clusterID string, snapshotID string) (*client.StateRestorePlan, error)
	GetStateRestore(ctx context.Context, kind string, clusterID string, restoreID string) (*client.StateRestore, error)

	HardenBastion(ctx context.Context, kind string, clusterID string, request client.BastionHardenRequest) (*client.BastionHardenResult, error)

	GetNamespaceStackMap(ctx context.Context, clusterID string, mapQuery client.NamespaceStackMapQuery) (*client.NamespaceStackMap, error)
	CreateNamespaceStackProfiles(ctx context.Context, clusterID string, profilesRequest client.NamespaceStackProfilesRequest) (*client.NamespaceStackProfiles, error)
}
