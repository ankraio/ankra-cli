package cmd

import (
	"context"

	"ankra/internal/client"
)

func (m baseMock) PreviewUpgradePlan(ctx context.Context, kind string, clusterID string, targetVersion string, start client.UpgradePlanStart) (*client.UpgradePlanPreview, error) {
	return nil, nil
}

func (m baseMock) ListUpgradePlans(ctx context.Context, kind string, clusterID string, limit int) (*client.UpgradePlanList, error) {
	return nil, nil
}

func (m baseMock) GetUpgradePlan(ctx context.Context, kind string, clusterID string, planID string) (*client.UpgradePlan, error) {
	return nil, nil
}

func (m baseMock) CreateUpgradePlan(ctx context.Context, kind string, clusterID string, request client.CreateUpgradePlanRequest) (*client.UpgradePlan, error) {
	return nil, nil
}

func (m baseMock) PauseUpgradePlan(ctx context.Context, kind string, clusterID string, planID string) (*client.UpgradePlan, error) {
	return nil, nil
}

func (m baseMock) ResumeUpgradePlan(ctx context.Context, kind string, clusterID string, planID string, request client.ResumeUpgradePlanRequest) (*client.UpgradePlan, error) {
	return nil, nil
}

func (m baseMock) CancelUpgradePlan(ctx context.Context, kind string, clusterID string, planID string) (*client.UpgradePlan, error) {
	return nil, nil
}

func (m baseMock) GetKubernetesUpgradePolicy(ctx context.Context, kind string, clusterID string) (*client.KubernetesUpgradePolicy, error) {
	return nil, nil
}

func (m baseMock) UpdateKubernetesUpgradePolicy(ctx context.Context, kind string, clusterID string, change client.KubernetesUpgradePolicyChange) (*client.KubernetesUpgradePolicy, error) {
	return nil, nil
}

func (m baseMock) GetStateRestorePlan(ctx context.Context, kind string, clusterID string, snapshotID string) (*client.StateRestorePlan, error) {
	return nil, nil
}

func (m baseMock) GetStateRestore(ctx context.Context, kind string, clusterID string, restoreID string) (*client.StateRestore, error) {
	return nil, nil
}

func (m baseMock) HardenBastion(ctx context.Context, kind string, clusterID string, request client.BastionHardenRequest) (*client.BastionHardenResult, error) {
	return nil, nil
}

func (m baseMock) GetNamespaceStackMap(ctx context.Context, clusterID string, mapQuery client.NamespaceStackMapQuery) (*client.NamespaceStackMap, error) {
	return nil, nil
}

func (m baseMock) CreateNamespaceStackProfiles(ctx context.Context, clusterID string, profilesRequest client.NamespaceStackProfilesRequest) (*client.NamespaceStackProfiles, error) {
	return nil, nil
}
