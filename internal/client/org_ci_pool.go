package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	neturl "net/url"
	"time"
)

// OrganisationCIPoolMember is one cluster in the organisation's CI cluster
// pool (GET /api/v1/org/ci-settings/pool).
//
// IsPrimary says the cluster is the organisation's declared pipeline cluster
// (ci_cluster_id), which is always a member. IsListed says it has a pool row
// of its own; the primary is a member without one, at weight 100 and priority
// 0. CreatedAt is nil for a member with no row.
//
// Priority is the member's tier: a run goes to the highest priority that has
// a member with a CI worker free, and Weight scales a member's load against
// the members of its own priority. It is nil from a platform that predates
// priorities, which keeps it out of structured output rather than reading as
// priority 0.
//
// Opportunistic says the member is expected to come and go (a laptop, spot
// capacity): while the organisation's ci_pool_member_away is on it takes only
// the work no other member has room for, and never default-branch work. It
// is nil from a platform that predates the flag, which is not "false".
type OrganisationCIPoolMember struct {
	ClusterID     string     `json:"cluster_id" yaml:"cluster_id"`
	ClusterName   string     `json:"cluster_name" yaml:"cluster_name"`
	Weight        int        `json:"weight" yaml:"weight"`
	Priority      *int       `json:"priority,omitempty" yaml:"priority,omitempty"`
	Opportunistic *bool      `json:"opportunistic,omitempty" yaml:"opportunistic,omitempty"`
	IsPrimary     bool       `json:"is_primary" yaml:"is_primary"`
	IsListed      bool       `json:"is_listed" yaml:"is_listed"`
	CreatedAt     *time.Time `json:"created_at" yaml:"created_at"`
}

// OrganisationCIPool is the organisation's CI cluster pool: the clusters its
// pipeline runs are spread across. IsPooled says it lists at least one
// member; when false every run goes to the declared pipeline cluster, exactly
// as before pools existed.
type OrganisationCIPool struct {
	IsPooled bool                       `json:"is_pooled" yaml:"is_pooled"`
	Members  []OrganisationCIPoolMember `json:"members" yaml:"members"`
}

// ErrCIPoolUnavailable is a platform that does not serve the CI pool routes:
// it predates them and answers a bare 404.
var ErrCIPoolUnavailable = errors.New("the platform does not support CI cluster pools yet")

// ErrCIPoolPriorityUnsupported is a platform that answered a member write
// naming a priority with a pool whose members carry none: it predates
// priorities, so it stored the rest of the write and ignored the priority.
var ErrCIPoolPriorityUnsupported = errors.New("the platform does not support CI pool priorities yet: " +
	"the member was written without the priority")

// ErrCIPoolOpportunisticUnsupported is a platform that answered a member
// write naming the opportunistic flag with a pool whose members carry none:
// it predates the flag, so it stored the rest of the write and ignored it.
var ErrCIPoolOpportunisticUnsupported = errors.New("the platform does not support opportunistic CI pool " +
	"members yet: the member was written without the flag")

// ciPoolPath is the CI pool's collection path; a member is addressed below it
// by cluster id.
const ciPoolPath = "/api/v1/org/ci-settings/pool"

// GetOrganisationCIPool reads the organisation's CI cluster pool. Readable by
// any organisation member.
func (c *Client) GetOrganisationCIPool(ctx context.Context) (*OrganisationCIPool, error) {
	body, requestError := c.doCISettingsRequestAt(ctx, http.MethodGet, ciPoolPath, nil)
	if requestError != nil {
		return nil, ciPoolError(requestError)
	}
	return decodeOrganisationCIPool(body)
}

// SetOrganisationCIPoolMember lists a cluster in the organisation's CI pool,
// or changes its weight, priority or opportunistic flag, and answers the pool
// as stored. A nil weight keeps a listed member's weight and gives a new
// member the platform's default (100); a nil priority does the same with the
// priority (default 0), and a nil opportunistic keeps a listed member's flag
// and makes a new member an ordinary one. Only what is not nil is sent. A
// write naming a priority that the platform answers without one is
// ErrCIPoolPriorityUnsupported, and one naming the opportunistic flag that
// the platform answers without it is ErrCIPoolOpportunisticUnsupported.
// Requires organisation admin.
func (c *Client) SetOrganisationCIPoolMember(ctx context.Context, clusterID string,
	weight *int, priority *int, opportunistic *bool) (*OrganisationCIPool, error) {
	fields := map[string]any{}
	if weight != nil {
		fields["weight"] = *weight
	}
	if priority != nil {
		fields["priority"] = *priority
	}
	if opportunistic != nil {
		fields["opportunistic"] = *opportunistic
	}
	var encoded []byte
	if len(fields) > 0 {
		body, marshalError := json.Marshal(fields)
		if marshalError != nil {
			return nil, fmt.Errorf("encode request: %w", marshalError)
		}
		encoded = body
	}
	body, requestError := c.doCISettingsRequestAt(ctx, http.MethodPut,
		ciPoolPath+"/"+neturl.PathEscape(clusterID), encoded)
	if requestError != nil {
		return nil, ciPoolError(requestError)
	}
	pool, decodeError := decodeOrganisationCIPool(body)
	if decodeError != nil {
		return nil, decodeError
	}
	if priority != nil && !pool.carriesPriorities() {
		return nil, ErrCIPoolPriorityUnsupported
	}
	if opportunistic != nil && !pool.carriesOpportunisticFlags() {
		return nil, ErrCIPoolOpportunisticUnsupported
	}
	return pool, nil
}

// carriesPriorities says the platform answered the pool with each member's
// priority, which only a platform that stores priorities does.
func (pool *OrganisationCIPool) carriesPriorities() bool {
	for _, member := range pool.Members {
		if member.Priority != nil {
			return true
		}
	}
	return false
}

// carriesOpportunisticFlags says the platform answered the pool with each
// member's opportunistic flag, which only a platform that stores it does.
func (pool *OrganisationCIPool) carriesOpportunisticFlags() bool {
	for _, member := range pool.Members {
		if member.Opportunistic != nil {
			return true
		}
	}
	return false
}

// RemoveOrganisationCIPoolMember unlists a cluster from the organisation's CI
// pool and answers the pool that remains. Runs already pinned to it finish
// there. Requires organisation admin.
func (c *Client) RemoveOrganisationCIPoolMember(ctx context.Context, clusterID string) (*OrganisationCIPool, error) {
	body, requestError := c.doCISettingsRequestAt(ctx, http.MethodDelete,
		ciPoolPath+"/"+neturl.PathEscape(clusterID), nil)
	if requestError != nil {
		return nil, ciPoolError(requestError)
	}
	return decodeOrganisationCIPool(body)
}

// ciPoolError maps a bare router 404 - a platform without the pool routes -
// onto ErrCIPoolUnavailable, and leaves every other error, the platform's own
// not-found sentences included, as it was.
func ciPoolError(requestError error) error {
	var unexpected *UnexpectedResponseError
	if errors.As(requestError, &unexpected) && unexpected.StatusCode == http.StatusNotFound &&
		unexpected.Detail == "" {
		return ErrCIPoolUnavailable
	}
	return requestError
}

func decodeOrganisationCIPool(body []byte) (*OrganisationCIPool, error) {
	var pool OrganisationCIPool
	if unmarshalError := json.Unmarshal(body, &pool); unmarshalError != nil {
		return nil, fmt.Errorf("parse response: %w", unmarshalError)
	}
	if pool.Members == nil {
		pool.Members = []OrganisationCIPoolMember{}
	}
	return &pool, nil
}
