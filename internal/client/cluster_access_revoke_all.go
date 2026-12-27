package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// ClusterAccessRevocation counts what a revoke-all ended. Grants that come
// from an organisation role are kept, with the platform's reason.
type ClusterAccessRevocation struct {
	RevokedTokens            int     `json:"revoked_tokens" yaml:"revoked_tokens"`
	DeletedGrants            int     `json:"deleted_grants" yaml:"deleted_grants"`
	RetainedRoleGrants       int     `json:"retained_role_grants" yaml:"retained_role_grants"`
	RetainedRoleGrantsReason *string `json:"retained_role_grants_reason" yaml:"retained_role_grants_reason"`
}

// RevokeAllClusterAccess ends every kubectl token and deletes every manual
// grant of a cluster (POST /api/v1/clusters/{cluster_id}/access/revoke-all).
func (c *Client) RevokeAllClusterAccess(ctx context.Context, clusterID string) (*ClusterAccessRevocation, error) {
	requestURL := fmt.Sprintf("%s/api/v1/clusters/%s/access/revoke-all", c.BaseURL, url.PathEscape(clusterID))
	request, requestError := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, nil)
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	statusCode, body, exchangeError := c.exchangeAuthenticated(c.HTTP, request)
	if exchangeError != nil {
		return nil, exchangeError
	}
	if statusCode == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	if statusCode != http.StatusOK {
		return nil, accessResponseError("revoke all cluster access", statusCode, body)
	}
	var revocation ClusterAccessRevocation
	if decodeError := parseJSON(body, &revocation); decodeError != nil {
		return nil, decodeError
	}
	return &revocation, nil
}
