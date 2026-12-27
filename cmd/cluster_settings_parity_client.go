package cmd

import (
	"context"
	"net/url"

	"ankra/internal/client"
)

// clusterSettingsParityAPIClient is the part of APIClient behind the cluster
// settings commands: labels, archive, ArgoCD, AI insights and the
// repositories Ankra AI reads for a cluster.
type clusterSettingsParityAPIClient interface {
	GetClusterLabels(ctx context.Context, clusterID string) (*client.ClusterLabels, error)
	UpdateClusterLabels(ctx context.Context, clusterID string, change client.ClusterLabelsChange) (*client.ClusterLabels, error)

	SetClusterArchived(ctx context.Context, clusterID string, archived bool) (*client.ClusterArchive, error)

	GetArgocdPreflight(ctx context.Context, clusterID string) (*client.ArgocdPreflight, error)
	StartArgocdScan(ctx context.Context, clusterID string) (*client.ArgocdScan, error)
	DecommissionArgocd(ctx context.Context, clusterID string, allowWarnings bool) (*client.ArgocdDecommission, error)
	SetClusterDeploymentEngine(ctx context.Context, clusterID string, engine string) (*client.ClusterDeploymentEngine, error)

	ListClusterAIInsights(ctx context.Context, clusterID string, query url.Values) (*client.ClusterAIInsightList, error)
	UpdateClusterAIInsights(ctx context.Context, clusterID string, update client.ClusterAIInsightsUpdate) (*client.ClusterAIInsightsSettings, error)

	ListClusterContextRepositories(ctx context.Context, clusterID string) (*client.ClusterContextRepositoryList, error)
	AddClusterContextRepository(ctx context.Context, clusterID string, request client.AddClusterContextRepositoryRequest) (*client.ClusterContextRepository, error)
	UpdateClusterContextRepository(ctx context.Context, clusterID string, repositoryID string, change client.ClusterContextRepositoryChange) (*client.ClusterContextRepository, error)
	RemoveClusterContextRepository(ctx context.Context, clusterID string, repositoryID string) error
}
