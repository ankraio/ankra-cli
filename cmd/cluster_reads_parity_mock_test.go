package cmd

import (
	"context"

	"ankra/internal/client"
)

func (m baseMock) GetClusterOverview(ctx context.Context, clusterID string) (*client.ClusterOverview, error) {
	return nil, nil
}

func (m baseMock) GetClusterArchitecture(ctx context.Context, clusterID string, applicationID string, environmentID string) (*client.ClusterArchitecture, error) {
	return nil, nil
}

func (m baseMock) GetAutoscalerScaleDown(ctx context.Context, clusterID string, groupName string, nodeName string) (*client.AutoscalerScaleDown, error) {
	return nil, nil
}

func (m baseMock) TestClusterMetricsSource(ctx context.Context, clusterID string, test client.ObservabilitySourceTest) (*client.ObservabilitySourceProbe, error) {
	return nil, nil
}

func (m baseMock) RemoveClusterMetricsSource(ctx context.Context, clusterID string) (*client.ObservabilityRemoval, error) {
	return nil, nil
}

func (m baseMock) DeleteClusterMetricsCredential(ctx context.Context, clusterID string, credentialName string) (*client.ObservabilityRemoval, error) {
	return nil, nil
}

func (m baseMock) GetClusterLogSource(ctx context.Context, clusterID string) (*client.ClusterLogSource, error) {
	return nil, nil
}

func (m baseMock) TestClusterLogSource(ctx context.Context, clusterID string, test client.ObservabilitySourceTest) (*client.ObservabilitySourceProbe, error) {
	return nil, nil
}

func (m baseMock) RemoveClusterLogSource(ctx context.Context, clusterID string) (*client.ObservabilityRemoval, error) {
	return nil, nil
}

func (m baseMock) DeleteClusterLogCredential(ctx context.Context, clusterID string, credentialName string) (*client.ObservabilityRemoval, error) {
	return nil, nil
}

func (m baseMock) GetDetectedClusterLogSource(ctx context.Context, clusterID string) (*client.DetectedLogSource, error) {
	return nil, nil
}

func (m baseMock) ConnectDetectedClusterLogSource(ctx context.Context, clusterID string, fingerprint string) (*client.ConnectedLogSource, error) {
	return nil, nil
}

func (m baseMock) GetExternalLogViewer(ctx context.Context, clusterID string) (*client.ExternalLogViewer, error) {
	return nil, nil
}

func (m baseMock) SetExternalLogViewer(ctx context.Context, clusterID string, viewer client.ExternalLogViewer) (*client.ExternalLogViewer, error) {
	return nil, nil
}

func (m baseMock) RemoveExternalLogViewer(ctx context.Context, clusterID string) (*client.ObservabilityRemoval, error) {
	return nil, nil
}

func (m baseMock) GetGithubCredentialUsages(ctx context.Context, credentialID string) (*client.GithubCredentialUsages, error) {
	return nil, nil
}

func (m baseMock) ListGithubCredentialActivity(ctx context.Context, credentialID string, page client.GithubCredentialActivityQuery) (*client.GithubCredentialActivity, error) {
	return nil, nil
}

func (m baseMock) VerifyGithubCredential(ctx context.Context, credentialID string) (*client.GithubCredentialVerification, error) {
	return nil, nil
}

func (m baseMock) PlanGithubCredentialReplacement(ctx context.Context, credentialID string, targetCredentialID string) (*client.GithubCredentialReplacementPlan, error) {
	return nil, nil
}

func (m baseMock) SyncGithubCredential(ctx context.Context, credentialName string) (*client.GithubCredentialSync, error) {
	return nil, nil
}

func (m baseMock) DeleteGithubCredential(ctx context.Context, credentialID string, replacementCredentialID string) (*client.GithubCredentialDeletion, error) {
	return nil, nil
}
