package cmd

import (
	"context"
	"net/url"

	"ankra/internal/client"
)

func (m baseMock) GetClusterLabels(ctx context.Context, clusterID string) (*client.ClusterLabels, error) {
	return nil, nil
}

func (m baseMock) UpdateClusterLabels(ctx context.Context, clusterID string, change client.ClusterLabelsChange) (*client.ClusterLabels, error) {
	return nil, nil
}

func (m baseMock) SetClusterArchived(ctx context.Context, clusterID string, archived bool) (*client.ClusterArchive, error) {
	return nil, nil
}

func (m baseMock) GetArgocdPreflight(ctx context.Context, clusterID string) (*client.ArgocdPreflight, error) {
	return nil, nil
}

func (m baseMock) StartArgocdScan(ctx context.Context, clusterID string) (*client.ArgocdScan, error) {
	return nil, nil
}

func (m baseMock) DecommissionArgocd(ctx context.Context, clusterID string, allowWarnings bool) (*client.ArgocdDecommission, error) {
	return nil, nil
}

func (m baseMock) SetClusterDeploymentEngine(ctx context.Context, clusterID string, engine string) (*client.ClusterDeploymentEngine, error) {
	return nil, nil
}

func (m baseMock) ListClusterAIInsights(ctx context.Context, clusterID string, query url.Values) (*client.ClusterAIInsightList, error) {
	return nil, nil
}

func (m baseMock) UpdateClusterAIInsights(ctx context.Context, clusterID string, update client.ClusterAIInsightsUpdate) (*client.ClusterAIInsightsSettings, error) {
	return nil, nil
}

func (m baseMock) ListClusterContextRepositories(ctx context.Context, clusterID string) (*client.ClusterContextRepositoryList, error) {
	return nil, nil
}

func (m baseMock) AddClusterContextRepository(ctx context.Context, clusterID string, request client.AddClusterContextRepositoryRequest) (*client.ClusterContextRepository, error) {
	return nil, nil
}

func (m baseMock) UpdateClusterContextRepository(ctx context.Context, clusterID string, repositoryID string, change client.ClusterContextRepositoryChange) (*client.ClusterContextRepository, error) {
	return nil, nil
}

func (m baseMock) RemoveClusterContextRepository(ctx context.Context, clusterID string, repositoryID string) error {
	return nil
}
