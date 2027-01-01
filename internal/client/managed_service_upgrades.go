package client

import (
	"context"
	"errors"
	"net/http"
)

// Upgrading a running managed service to another version of its package
// (cluster ankra-t5jf5.34.4.12.15). Like a reconfiguration it is two steps:
// prepare a review that changes nothing, then confirm it by its digest.

// The states of an upgrade review.
const (
	ServiceUpgradePending   = "pending"
	ServiceUpgradeExpired   = "expired"
	ServiceUpgradeConfirmed = "confirmed"
)

// How a rollout moves the running instances.
const (
	ServiceUpgradeRestartRolling        = "rolling"
	ServiceUpgradeRestartSingleInstance = "single_instance"
	ServiceUpgradeRestartUnknown        = "unknown"
)

// ServiceUpgradeRequest asks for an upgrade review. ExpectedGeneration is the
// generation that was read; an upgrade of any other is refused.
// TargetVersionID is a version of the service's own package, or nil for the
// newest one the organisation can use.
type ServiceUpgradeRequest struct {
	ExpectedGeneration int64   `json:"expected_generation"`
	TargetVersionID    *string `json:"target_version_id,omitempty"`
}

// ServiceUpgradeVersion is one side of an upgrade: the package version, the
// profile version it deploys and the engine image that runs. Engine and
// EngineVersion are empty on a review prepared before reviews named them.
type ServiceUpgradeVersion struct {
	PackageVersionID  string `json:"package_version_id" yaml:"package_version_id"`
	PackageVersion    string `json:"package_version" yaml:"package_version"`
	PackageDigest     string `json:"package_digest" yaml:"package_digest"`
	ProfileVersionID  string `json:"profile_version_id" yaml:"profile_version_id"`
	ProfileVersion    int64  `json:"profile_version" yaml:"profile_version"`
	ProfileDigest     string `json:"profile_digest" yaml:"profile_digest"`
	Engine            string `json:"engine,omitempty" yaml:"engine,omitempty"`
	EngineVersion     string `json:"engine_version,omitempty" yaml:"engine_version,omitempty"`
	Image             string `json:"image" yaml:"image"`
	PostgreSQLMajor   int64  `json:"postgresql_major,omitempty" yaml:"postgresql_major,omitempty"`
	PostgreSQLVersion string `json:"postgresql_version,omitempty" yaml:"postgresql_version,omitempty"`
	ChartVersion      string `json:"chart_version" yaml:"chart_version"`
}

// ServiceUpgradeChangelogEntry is what one profile version says it changed;
// nil for a version published without a changelog.
type ServiceUpgradeChangelogEntry struct {
	ProfileVersion int64   `json:"profile_version" yaml:"profile_version"`
	Changelog      *string `json:"changelog" yaml:"changelog"`
}

// ServiceUpgradeDisruption is what the rollout does to the running instances.
type ServiceUpgradeDisruption struct {
	Instances int64  `json:"instances" yaml:"instances"`
	Tier      string `json:"tier" yaml:"tier"`
	Restart   string `json:"restart" yaml:"restart"`
	Summary   string `json:"summary" yaml:"summary"`
}

// ServiceUpgradeConsumer is an application environment connected to the
// service; it keeps its address and credentials.
type ServiceUpgradeConsumer struct {
	ID            string `json:"id" yaml:"id"`
	ApplicationID string `json:"application_id" yaml:"application_id"`
	ClusterID     string `json:"cluster_id" yaml:"cluster_id"`
	Namespace     string `json:"namespace" yaml:"namespace"`
}

// ServiceUpgradeBackups is the backup policy the service's stack declares.
// Policy is declared, absent or unreadable; the rest is read only from a
// declared one.
type ServiceUpgradeBackups struct {
	Policy   string `json:"policy" yaml:"policy"`
	Enabled  bool   `json:"enabled" yaml:"enabled"`
	Vault    string `json:"vault" yaml:"vault"`
	Schedule string `json:"schedule" yaml:"schedule"`
}

// ServiceUpgradeProtection is the backup decision of an upgrade that gives a
// service backups it did not have: whether it is backed up from the update
// on, and into which vault. Every other upgrade carries none.
type ServiceUpgradeProtection struct {
	Outcome string `json:"outcome" yaml:"outcome"`
	Reason  string `json:"reason" yaml:"reason"`
	Vault   string `json:"vault" yaml:"vault"`
}

// ServiceUpgradeBackupObservation is what the platform last saw of the
// stack's backups. State is protected, unprotected or unknown.
type ServiceUpgradeBackupObservation struct {
	State                      string  `json:"state" yaml:"state"`
	Reason                     string  `json:"reason" yaml:"reason"`
	LastCompleteRestorePointAt *string `json:"last_complete_restore_point_at" yaml:"last_complete_restore_point_at"`
	Stale                      bool    `json:"stale" yaml:"stale"`
	NotCapturing               bool    `json:"not_capturing" yaml:"not_capturing"`
}

// ServiceUpgradePlan is the reviewed upgrade. Rollback is true when it moves
// a service whose last upgrade failed to roll back to the version before it.
type ServiceUpgradePlan struct {
	SchemaVersion        int                            `json:"schema_version" yaml:"schema_version"`
	InstanceID           string                         `json:"instance_id" yaml:"instance_id"`
	OrganisationID       string                         `json:"organisation_id" yaml:"organisation_id"`
	ActorID              string                         `json:"actor_id" yaml:"actor_id"`
	Name                 string                         `json:"name" yaml:"name"`
	ClusterID            string                         `json:"cluster_id" yaml:"cluster_id"`
	Generation           int64                          `json:"generation" yaml:"generation"`
	StackResourceID      string                         `json:"stack_resource_id" yaml:"stack_resource_id"`
	StackName            string                         `json:"stack_name" yaml:"stack_name"`
	ProfileID            string                         `json:"profile_id" yaml:"profile_id"`
	From                 ServiceUpgradeVersion          `json:"from" yaml:"from"`
	To                   ServiceUpgradeVersion          `json:"to" yaml:"to"`
	Rollback             bool                           `json:"rollback" yaml:"rollback"`
	Changelog            []ServiceUpgradeChangelogEntry `json:"changelog" yaml:"changelog"`
	Disruption           ServiceUpgradeDisruption       `json:"disruption" yaml:"disruption"`
	Consumers            []ServiceUpgradeConsumer       `json:"consumers" yaml:"consumers"`
	Backups              ServiceUpgradeBackups          `json:"backups" yaml:"backups"`
	Protection           *ServiceUpgradeProtection      `json:"protection,omitempty" yaml:"protection,omitempty"`
	RecordedInputsDigest string                         `json:"recorded_inputs_digest" yaml:"recorded_inputs_digest"`
	Effects              []string                       `json:"effects" yaml:"effects"`
	ExpiresAt            string                         `json:"expires_at" yaml:"expires_at"`
}

// ServiceUpgrade is an upgrade review and, once confirmed, its outcome.
// OperationID is the operation the confirmation's stack write started; nil
// before confirmation and when it started none. Warnings are what the
// confirmed rollout reported.
type ServiceUpgrade struct {
	ID                string                           `json:"id" yaml:"id"`
	InstanceID        string                           `json:"instance_id" yaml:"instance_id"`
	Plan              ServiceUpgradePlan               `json:"plan" yaml:"plan"`
	Digest            string                           `json:"digest" yaml:"digest"`
	State             string                           `json:"state" yaml:"state"`
	CreatedAt         string                           `json:"created_at" yaml:"created_at"`
	ExpiresAt         string                           `json:"expires_at" yaml:"expires_at"`
	ConfirmedAt       *string                          `json:"confirmed_at" yaml:"confirmed_at"`
	OperationID       *string                          `json:"operation_id" yaml:"operation_id"`
	BackupObservation *ServiceUpgradeBackupObservation `json:"backup_observation" yaml:"backup_observation"`
	Warnings          []string                         `json:"warnings" yaml:"warnings"`
}

// PrepareServiceUpgrade prepares an upgrade review of a service. Nothing
// changes; the review is open for ten minutes.
func (c *Client) PrepareServiceUpgrade(ctx context.Context, instanceID string, request ServiceUpgradeRequest) (*ServiceUpgrade, error) {
	if request.ExpectedGeneration < 1 {
		return nil, errors.New("upgrading a service needs the service generation that was read (1 or higher)")
	}
	var upgrade ServiceUpgrade
	address := c.servicesURL("/api/v1/org/service-admission/instances/%s/upgrades", nil, instanceID)
	if requestError := c.sendJSONContext(ctx, http.MethodPost, address, request, &upgrade); requestError != nil {
		return nil, requestError
	}
	return &upgrade, nil
}

// ConfirmServiceUpgrade confirms an upgrade review by the digest the person
// reviewed, which is the call that changes the service. It writes the
// service's stack, a git commit and push on the request path, so it rides the
// slow-write client and is bounded by ctx rather than the shared
// response-header timeout.
func (c *Client) ConfirmServiceUpgrade(ctx context.Context, instanceID string, upgradeID string, digest string) (*ServiceUpgrade, error) {
	if digest == "" {
		return nil, errors.New("confirming an upgrade needs the digest that was reviewed")
	}
	var upgrade ServiceUpgrade
	address := c.servicesURL("/api/v1/org/service-admission/instances/%s/upgrades/%s/confirm", nil, instanceID, upgradeID)
	if requestError := c.sendJSONSlow(ctx, http.MethodPost, address, serviceConfirmRequest{Digest: digest}, &upgrade); requestError != nil {
		return nil, requestError
	}
	return &upgrade, nil
}
