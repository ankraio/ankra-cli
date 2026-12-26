package cmd

import (
	"context"

	"ankra/internal/client"
)

func (m baseMock) ListClusterGroups(ctx context.Context) (*client.ClusterGroupList, error) {
	return nil, nil
}

func (m baseMock) CreateClusterGroup(ctx context.Context, request client.CreateClusterGroupRequest) (*client.ClusterGroup, error) {
	return nil, nil
}

func (m baseMock) DeleteClusterGroup(ctx context.Context, groupID string) error {
	return nil
}

func (m baseMock) SetClusterGroupMembers(ctx context.Context, groupID string, clusterIDs []string) error {
	return nil
}

func (m baseMock) SetClusterGroupSelector(ctx context.Context, groupID string, selector map[string]string) error {
	return nil
}

func (m baseMock) GetClusterGroupMembership(ctx context.Context, groupID string) (*client.ClusterGroupMembership, error) {
	return nil, nil
}

func (m baseMock) ListHeldPlatformUpdates(ctx context.Context, clusterID string, page int, pageSize int) (*client.HeldPlatformUpdateList, error) {
	return nil, nil
}

func (m baseMock) RevokeAllClusterAccess(ctx context.Context, clusterID string) (*client.ClusterAccessRevocation, error) {
	return nil, nil
}

func (m baseMock) GetClusterCreationEstimate(ctx context.Context, shape client.ClusterCreationShape) (*client.ClusterCreationEstimate, error) {
	return nil, nil
}
