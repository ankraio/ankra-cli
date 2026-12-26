package cmd

import (
	"context"

	"ankra/internal/client"
)

// clusterAccessParityAPIClient is the part of APIClient behind the cluster
// group commands, the held update listing, `ankra cluster access revoke-all`
// and the setup time line a create prints.
type clusterAccessParityAPIClient interface {
	ListClusterGroups(ctx context.Context) (*client.ClusterGroupList, error)
	CreateClusterGroup(ctx context.Context, request client.CreateClusterGroupRequest) (*client.ClusterGroup, error)
	DeleteClusterGroup(ctx context.Context, groupID string) error
	SetClusterGroupMembers(ctx context.Context, groupID string, clusterIDs []string) error
	SetClusterGroupSelector(ctx context.Context, groupID string, selector map[string]string) error
	GetClusterGroupMembership(ctx context.Context, groupID string) (*client.ClusterGroupMembership, error)

	ListHeldPlatformUpdates(ctx context.Context, clusterID string, page int, pageSize int) (*client.HeldPlatformUpdateList, error)

	RevokeAllClusterAccess(ctx context.Context, clusterID string) (*client.ClusterAccessRevocation, error)

	GetClusterCreationEstimate(ctx context.Context, shape client.ClusterCreationShape) (*client.ClusterCreationEstimate, error)
}
