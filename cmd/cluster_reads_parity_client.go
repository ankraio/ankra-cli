package cmd

import (
	"context"

	"ankra/internal/client"
)

// clusterReadsParityAPIClient is the part of APIClient behind the cluster
// overview and architecture map, the autoscaler scale-down explanation, the
// metrics and log source commands, the log viewer link and the GitHub
// credential commands.
type clusterReadsParityAPIClient interface {
	GetClusterOverview(ctx context.Context, clusterID string) (*client.ClusterOverview, error)
	GetClusterArchitecture(ctx context.Context, clusterID string, applicationID string, environmentID string) (*client.ClusterArchitecture, error)
	GetAutoscalerScaleDown(ctx context.Context, clusterID string, groupName string, nodeName string) (*client.AutoscalerScaleDown, error)

	TestClusterMetricsSource(ctx context.Context, clusterID string, test client.ObservabilitySourceTest) (*client.ObservabilitySourceProbe, error)
	RemoveClusterMetricsSource(ctx context.Context, clusterID string) (*client.ObservabilityRemoval, error)
	DeleteClusterMetricsCredential(ctx context.Context, clusterID string, credentialName string) (*client.ObservabilityRemoval, error)

	GetClusterLogSource(ctx context.Context, clusterID string) (*client.ClusterLogSource, error)
	TestClusterLogSource(ctx context.Context, clusterID string, test client.ObservabilitySourceTest) (*client.ObservabilitySourceProbe, error)
	RemoveClusterLogSource(ctx context.Context, clusterID string) (*client.ObservabilityRemoval, error)
	DeleteClusterLogCredential(ctx context.Context, clusterID string, credentialName string) (*client.ObservabilityRemoval, error)
	GetDetectedClusterLogSource(ctx context.Context, clusterID string) (*client.DetectedLogSource, error)
	ConnectDetectedClusterLogSource(ctx context.Context, clusterID string, fingerprint string) (*client.ConnectedLogSource, error)

	GetExternalLogViewer(ctx context.Context, clusterID string) (*client.ExternalLogViewer, error)
	SetExternalLogViewer(ctx context.Context, clusterID string, viewer client.ExternalLogViewer) (*client.ExternalLogViewer, error)
	RemoveExternalLogViewer(ctx context.Context, clusterID string) (*client.ObservabilityRemoval, error)

	GetGithubCredentialUsages(ctx context.Context, credentialID string) (*client.GithubCredentialUsages, error)
	ListGithubCredentialActivity(ctx context.Context, credentialID string, page client.GithubCredentialActivityQuery) (*client.GithubCredentialActivity, error)
	VerifyGithubCredential(ctx context.Context, credentialID string) (*client.GithubCredentialVerification, error)
	PlanGithubCredentialReplacement(ctx context.Context, credentialID string, targetCredentialID string) (*client.GithubCredentialReplacementPlan, error)
	SyncGithubCredential(ctx context.Context, credentialName string) (*client.GithubCredentialSync, error)
	DeleteGithubCredential(ctx context.Context, credentialID string, replacementCredentialID string) (*client.GithubCredentialDeletion, error)
}
