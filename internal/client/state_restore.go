package client

import (
	"context"
	"net/http"
	"net/url"
)

// StateRestorePlan is what restoring a state snapshot onto the running
// cluster would do. VolumesOrphaned is nil when the platform cannot tell.
type StateRestorePlan struct {
	RawDocument `json:"-" yaml:"-"`

	ClusterName string `json:"cluster_name"`
	Restorable  bool   `json:"restorable"`
	Refusals    []struct {
		Message string `json:"message"`
	} `json:"refusals"`
	DataLossFrom     string   `json:"data_loss_from"`
	ChangesLostHours int      `json:"changes_lost_hours"`
	Summary          string   `json:"summary"`
	Statements       []string `json:"statements"`
	Servers          []struct {
		Node    string  `json:"node"`
		Release *string `json:"release"`
	} `json:"servers"`
	DowntimeEstimateSeconds int64 `json:"downtime_estimate_seconds"`
	VolumesOrphaned         *[]struct {
		Name  string  `json:"name"`
		Claim *string `json:"claim"`
	} `json:"volumes_orphaned"`
	VolumesOrphanedCount         *int    `json:"volumes_orphaned_count"`
	VolumesOrphanedUnknownReason *string `json:"volumes_orphaned_unknown_reason"`
}

// StateRestore is one restore of a cluster's state.
type StateRestore struct {
	RawDocument `json:"-" yaml:"-"`

	ID             string  `json:"id"`
	SnapshotID     string  `json:"snapshot_id"`
	UndoSnapshotID *string `json:"undo_snapshot_id"`
	OperationID    *string `json:"operation_id"`
	Status         string  `json:"status"`
	Phase          string  `json:"phase"`
	DataLossFrom   string  `json:"data_loss_from"`
	DataLossTo     *string `json:"data_loss_to"`
	NodesRemoved   []struct {
		Name   string `json:"name"`
		Reason string `json:"reason"`
	} `json:"nodes_removed"`
	NodesListed []struct {
		Name   string `json:"name"`
		Reason string `json:"reason"`
	} `json:"nodes_listed"`
	BlockedUntil  *string `json:"blocked_until"`
	FailureReason *string `json:"failure_reason"`
	StartedAt     string  `json:"started_at"`
	FinishedAt    *string `json:"finished_at"`
}

// GetStateRestorePlan reads what restoring a state snapshot would do. It
// changes nothing.
func (c *Client) GetStateRestorePlan(ctx context.Context, kind string, clusterID string, snapshotID string) (*StateRestorePlan, error) {
	var plan StateRestorePlan
	requestURL := c.providerClusterURL(kind, clusterID, "state-snapshots/"+url.PathEscape(snapshotID)+"/restore-plan")
	if getError := c.sendJSONSlow(ctx, http.MethodGet, requestURL, nil, &plan); getError != nil {
		return nil, getError
	}
	return &plan, nil
}

// GetStateRestore reads one state restore.
func (c *Client) GetStateRestore(ctx context.Context, kind string, clusterID string, restoreID string) (*StateRestore, error) {
	var restore StateRestore
	requestURL := c.providerClusterURL(kind, clusterID, "state-restores/"+url.PathEscape(restoreID))
	if getError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &restore); getError != nil {
		return nil, getError
	}
	return &restore, nil
}
