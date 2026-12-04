package client

// GET /api/v1/clusters/{kind}/{cluster_id}/state-snapshots (ankra-hn630j.3):
// every etcd state snapshot of a cluster Ankra provisions, newest first, at
// most limit of them, with what took each one, whether its capture was read
// back from the vault, and whether a start restores it by name.

import (
	"context"
	"fmt"
	"net/http"
)

// The platform's bounds on ?limit=. A list request without a limit gets the
// platform's default of 50.
const (
	StateSnapshotListMinimumLimit = 1
	StateSnapshotListMaximumLimit = 200
)

// StateSnapshotVault says where a listed snapshot's ciphertext is kept, as far
// as the caller may know it. ID and Name are set only when Ownership is
// "organisation"; the other values ("another_project", "ankra_managed",
// "another_organisation", "deleted", or one a newer platform adds) carry the
// ownership alone.
type StateSnapshotVault struct {
	ID        *string `json:"id" yaml:"id"`
	Name      *string `json:"name" yaml:"name"`
	Ownership string  `json:"ownership" yaml:"ownership"`
}

// StateSnapshot is one listed snapshot. Trigger, Status and Verification are
// kept as the platform sent them, so a value a newer platform adds is shown
// as it is rather than refused. Timestamps are RFC 3339 strings.
type StateSnapshot struct {
	ID string `json:"id" yaml:"id"`
	// Trigger is what asked for the capture: stop, power_schedule,
	// scheduled, pre_upgrade or rehearsal_seed today.
	Trigger string `json:"trigger" yaml:"trigger"`
	// TriggerDescription is the trigger in words a person reads.
	TriggerDescription string `json:"trigger_description" yaml:"trigger_description"`
	// Status is capturing, captured, restoring, restored, failed,
	// superseded or expired today.
	Status       string  `json:"status" yaml:"status"`
	Distribution string  `json:"distribution" yaml:"distribution"`
	KubeVersion  *string `json:"kube_version" yaml:"kube_version"`
	// TargetKubeVersion is the version a pre_upgrade capture's hop upgrades
	// to; nil on every other trigger.
	TargetKubeVersion *string `json:"target_kube_version" yaml:"target_kube_version"`
	// Verification is verified (read back from the vault before it was
	// marked captured), not_read_back, in_progress, failed or unknown today.
	Verification string  `json:"verification" yaml:"verification"`
	CreatedAt    string  `json:"created_at" yaml:"created_at"`
	CapturedAt   *string `json:"captured_at" yaml:"captured_at"`
	RestoredAt   *string `json:"restored_at" yaml:"restored_at"`
	ExpiresAt    *string `json:"expires_at" yaml:"expires_at"`
	SizeBytes    *int64  `json:"size_bytes" yaml:"size_bytes"`
	// Restorable reports whether a start of the cluster accepts the snapshot
	// as --restore-snapshot-id. The start can still refuse one the cluster's
	// own state rules out.
	Restorable bool `json:"restorable" yaml:"restorable"`
	// NotRestorableReason says why Restorable is false; nil when it is true.
	NotRestorableReason *string `json:"not_restorable_reason" yaml:"not_restorable_reason"`
	// ExecutionID is the execution that took the capture.
	ExecutionID *string `json:"execution_id" yaml:"execution_id"`
	// Vault is where the ciphertext is kept; nil when the capture never
	// reached a vault.
	Vault *StateSnapshotVault `json:"vault" yaml:"vault"`
}

// StateSnapshotList answers the list route. Truncated is true when the
// cluster has more snapshots than Limit, so a short list is the whole one
// only when it is false.
type StateSnapshotList struct {
	RawDocument `json:"-" yaml:"-"`
	ClusterID   string          `json:"cluster_id" yaml:"cluster_id"`
	Snapshots   []StateSnapshot `json:"snapshots" yaml:"snapshots"`
	Limit       int             `json:"limit" yaml:"limit"`
	Truncated   bool            `json:"truncated" yaml:"truncated"`
}

// ListStateSnapshots reads a provider cluster's state snapshots, newest
// first. kind is the provider segment of the route (hetzner, ovh, ...); a
// limit of 0 leaves the platform's default.
func (c *Client) ListStateSnapshots(ctx context.Context, kind, clusterID string, limit int) (*StateSnapshotList, error) {
	endpoint := c.providerClusterURL(kind, clusterID, "state-snapshots")
	if limit != 0 {
		endpoint += fmt.Sprintf("?limit=%d", limit)
	}
	var list StateSnapshotList
	if getError := c.sendJSONContext(ctx, http.MethodGet, endpoint, nil, &list); getError != nil {
		return nil, getError
	}
	return &list, nil
}
