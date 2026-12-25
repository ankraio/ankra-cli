package client

import (
	"fmt"
	"net/http"
	neturl "net/url"
)

// DisasterRecoveryReadiness is what the platform measured about a pair when it
// was read. RecoveryPointSeconds is the age of the data the standby holds:
// how much a failover now would lose. It is nil while the standby holds no
// restored data or the pair has failed over.
type DisasterRecoveryReadiness struct {
	SyncStatus                  string   `json:"sync_status"`
	SyncError                   string   `json:"sync_error,omitempty"`
	StandbyDataAsOf             *string  `json:"standby_data_as_of"`
	RecoveryPointSeconds        *int64   `json:"recovery_point_seconds"`
	LatestPrimaryRestorePointAt *string  `json:"latest_primary_restore_point_at"`
	LastRecoveryTimeSeconds     *int64   `json:"last_recovery_time_seconds"`
	IsFailoverReady             bool     `json:"is_failover_ready"`
	FailoverBlockers            []string `json:"failover_blockers"`
}

// DisasterRecoveryPair is a stack on a primary cluster and its warm standby
// on a second cluster. ActiveSide is "standby" once the pair has failed over.
type DisasterRecoveryPair struct {
	ID                          string                    `json:"id"`
	OrganisationID              string                    `json:"organisation_id"`
	PrimaryClusterID            string                    `json:"primary_cluster_id"`
	StandbyClusterID            string                    `json:"standby_cluster_id"`
	StackName                   string                    `json:"stack_name"`
	ActiveSide                  string                    `json:"active_side"`
	DNSRecordID                 *string                   `json:"dns_record_id"`
	PrimaryDNSTarget            string                    `json:"primary_dns_target"`
	StandbyDNSTarget            string                    `json:"standby_dns_target"`
	HealthCheckURL              string                    `json:"health_check_url"`
	HealthCheckFailureThreshold int                       `json:"health_check_failure_threshold"`
	AutomaticFailoverEnabled    bool                      `json:"automatic_failover_enabled"`
	LastSyncRunID               *string                   `json:"last_sync_run_id"`
	LastSyncRestorePointID      *string                   `json:"last_sync_restore_point_id"`
	LastSyncRequestedAt         *string                   `json:"last_sync_requested_at"`
	FailedOverAt                *string                   `json:"failed_over_at"`
	CreatedAt                   string                    `json:"created_at"`
	UpdatedAt                   string                    `json:"updated_at"`
	Readiness                   DisasterRecoveryReadiness `json:"readiness"`
}

// DisasterRecoveryPairList wraps the organisation's pair listing.
type DisasterRecoveryPairList struct {
	Pairs []DisasterRecoveryPair `json:"pairs"`
}

// CreateDisasterRecoveryPairRequest is a new pair. DNSRecordID and
// StandbyDNSTarget travel together: the record a failover moves, and what it
// points at afterwards.
type CreateDisasterRecoveryPairRequest struct {
	PrimaryClusterID            string `json:"primary_cluster_id"`
	StandbyClusterID            string `json:"standby_cluster_id"`
	StackName                   string `json:"stack_name"`
	DNSRecordID                 string `json:"dns_record_id,omitempty"`
	StandbyDNSTarget            string `json:"standby_dns_target,omitempty"`
	HealthCheckURL              string `json:"health_check_url,omitempty"`
	HealthCheckFailureThreshold *int   `json:"health_check_failure_threshold,omitempty"`
}

// DisasterRecoverySync is a started sync: the clone run carrying the data
// onto the standby and the restore point it restores.
type DisasterRecoverySync struct {
	Pair           DisasterRecoveryPair `json:"pair"`
	RunID          string               `json:"run_id"`
	RestorePointID string               `json:"restore_point_id"`
	DataWarnings   []string             `json:"data_warnings"`
}

// DisasterRecoveryFailoverRequest is a manual failover. Confirm repeats the
// pair's stack name.
type DisasterRecoveryFailoverRequest struct {
	Confirm string `json:"confirm"`
	Reason  string `json:"reason,omitempty"`
}

// DisasterRecoveryFailover is one failover with the recovery point and
// recovery time it achieved.
type DisasterRecoveryFailover struct {
	ID                   string  `json:"id"`
	PairID               string  `json:"pair_id"`
	TriggerKind          string  `json:"trigger_kind"`
	Status               string  `json:"status"`
	FromClusterID        string  `json:"from_cluster_id"`
	ToClusterID          string  `json:"to_cluster_id"`
	RestorePointID       *string `json:"restore_point_id"`
	DataAsOf             *string `json:"data_as_of"`
	RecoveryPointSeconds *int64  `json:"recovery_point_seconds"`
	RecoveryTimeSeconds  *int64  `json:"recovery_time_seconds"`
	DNSMoved             bool    `json:"dns_moved"`
	Reason               string  `json:"reason"`
	ErrorExcerpt         *string `json:"error_excerpt"`
	RequestedAt          string  `json:"requested_at"`
	CompletedAt          *string `json:"completed_at"`
}

// DisasterRecoveryFailoverList wraps a pair's failover history.
type DisasterRecoveryFailoverList struct {
	Failovers []DisasterRecoveryFailover `json:"failovers"`
}

func (c *Client) disasterRecoveryPairsURL() string {
	return fmt.Sprintf("%s/api/v1/org/disaster-recovery/pairs", c.BaseURL)
}

func (c *Client) disasterRecoveryPairURL(pairID string) string {
	return c.disasterRecoveryPairsURL() + "/" + neturl.PathEscape(pairID)
}

// ListDisasterRecoveryPairs returns the organisation's pairs, optionally only
// those with clusterID as primary or standby.
// GET /api/v1/org/disaster-recovery/pairs
func (c *Client) ListDisasterRecoveryPairs(clusterID string) (*DisasterRecoveryPairList, error) {
	url := c.disasterRecoveryPairsURL()
	if clusterID != "" {
		url += "?cluster_id=" + neturl.QueryEscape(clusterID)
	}
	var result DisasterRecoveryPairList
	if requestError := c.sendJSON(http.MethodGet, url, nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// GetDisasterRecoveryPair returns one pair with its measured readiness.
// GET /api/v1/org/disaster-recovery/pairs/{pair_id}
func (c *Client) GetDisasterRecoveryPair(pairID string) (*DisasterRecoveryPair, error) {
	var result DisasterRecoveryPair
	if requestError := c.sendJSON(http.MethodGet, c.disasterRecoveryPairURL(pairID), nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// CreateDisasterRecoveryPair records a new pair.
// POST /api/v1/org/disaster-recovery/pairs
func (c *Client) CreateDisasterRecoveryPair(request CreateDisasterRecoveryPairRequest) (*DisasterRecoveryPair, error) {
	var result DisasterRecoveryPair
	if requestError := c.sendJSON(http.MethodPost, c.disasterRecoveryPairsURL(), request, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// DeleteDisasterRecoveryPair retires a pair; the standby, its data and the
// DNS record are left as they are.
// DELETE /api/v1/org/disaster-recovery/pairs/{pair_id}
func (c *Client) DeleteDisasterRecoveryPair(pairID string) error {
	return c.sendJSON(http.MethodDelete, c.disasterRecoveryPairURL(pairID), nil, nil)
}

// SyncDisasterRecoveryStandby seeds the pair's standby from the primary
// stack's latest complete restore point.
// POST /api/v1/org/disaster-recovery/pairs/{pair_id}/sync
func (c *Client) SyncDisasterRecoveryStandby(pairID string) (*DisasterRecoverySync, error) {
	var result DisasterRecoverySync
	if requestError := c.sendJSON(http.MethodPost, c.disasterRecoveryPairURL(pairID)+"/sync", nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// FailOverDisasterRecoveryPair moves the pair's traffic to its standby.
// POST /api/v1/org/disaster-recovery/pairs/{pair_id}/failover
func (c *Client) FailOverDisasterRecoveryPair(pairID string, request DisasterRecoveryFailoverRequest) (*DisasterRecoveryFailover, error) {
	var result DisasterRecoveryFailover
	if requestError := c.sendJSON(http.MethodPost, c.disasterRecoveryPairURL(pairID)+"/failover", request, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// ListDisasterRecoveryFailovers returns a pair's failovers, newest first.
// GET /api/v1/org/disaster-recovery/pairs/{pair_id}/failovers
func (c *Client) ListDisasterRecoveryFailovers(pairID string) (*DisasterRecoveryFailoverList, error) {
	var result DisasterRecoveryFailoverList
	if requestError := c.sendJSON(http.MethodGet, c.disasterRecoveryPairURL(pairID)+"/failovers", nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}
