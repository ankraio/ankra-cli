package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// Registry storage: how much the organisation's registry projects hold
// against their storage limit, which repositories hold it, and the image
// retention policy that frees it (/api/v1/org/registry-storage). The
// registry enforces the limit per project; a push that would cross it is
// refused, so a full project stops every build from publishing.

// RegistryStorageNoLimit is the limit_bytes value of a project without a
// storage limit.
const RegistryStorageNoLimit int64 = -1

// The usage_status vocabulary.
const (
	RegistryStorageUsageComplete       = "complete"
	RegistryStorageUsagePartial        = "partial"
	RegistryStorageUsageUnknown        = "unknown"
	RegistryStorageUsageNotProvisioned = "not_provisioned"
)

// RegistryStorageLimitKind is the limit-request kind that asks for more
// registry storage; its requested_value is in GiB.
const RegistryStorageLimitKind = "registry_storage"

// RegistryStorage is the organisation's storage limit and usage.
type RegistryStorage struct {
	OrganisationID string `json:"organisation_id" yaml:"organisation_id"`
	// LimitBytes is the limit in force per registry project;
	// RegistryStorageNoLimit when there is none.
	LimitBytes        int64 `json:"limit_bytes" yaml:"limit_bytes"`
	DefaultLimitBytes int64 `json:"default_limit_bytes" yaml:"default_limit_bytes"`
	// Source is default (the platform default) or organisation (Ankra set
	// it for this organisation: a purchase or an approved request).
	Source    string  `json:"source" yaml:"source"`
	Reason    *string `json:"reason" yaml:"reason"`
	UpdatedBy *string `json:"updated_by" yaml:"updated_by"`
	UpdatedAt *string `json:"updated_at" yaml:"updated_at"`
	// UsedBytes is nil when the usage could not be read: unknown, never 0.
	UsedBytes *int64 `json:"used_bytes" yaml:"used_bytes"`
	// UsageStatus is complete, partial (UsedBytes is a lower bound),
	// unknown, or not_provisioned (no registry project yet).
	UsageStatus string                   `json:"usage_status" yaml:"usage_status"`
	Projects    []RegistryStorageProject `json:"projects" yaml:"projects"`
	// AddonBlocks is how many paid storage blocks the organisation holds,
	// and BaseLimitBytes the limit without them (LimitBytes is base plus
	// blocks). Both are absent from a platform without paid storage.
	AddonBlocks    *int   `json:"addon_blocks,omitempty" yaml:"addon_blocks,omitempty"`
	BaseLimitBytes *int64 `json:"base_limit_bytes,omitempty" yaml:"base_limit_bytes,omitempty"`
}

// Why nothing pays for an organisation's registry storage. Only
// RegistryStorageUnpaidCreditRanOut ends by adding credit.
const (
	RegistryStorageUnpaidCreditRanOut = "credit_ran_out"
	RegistryStorageUnpaidCreditOnHold = "credit_on_hold"
	RegistryStorageUnpaidNotBilled    = "not_billed"
)

// RegistryStorageAddon is the organisation's paid registry storage: blocks
// of BlockGiB bought self-serve at PriceCentsPerBlockMonth each, on top of
// the base limit.
type RegistryStorageAddon struct {
	// Available is false when paid storage is paused, the base limit is
	// unlimited, or the organisation has no billing account;
	// UnavailableReason says which.
	Available               bool    `json:"available" yaml:"available"`
	UnavailableReason       *string `json:"unavailable_reason" yaml:"unavailable_reason"`
	BlockGiB                int64   `json:"block_gib" yaml:"block_gib"`
	PriceCentsPerBlockMonth int64   `json:"price_cents_per_block_month" yaml:"price_cents_per_block_month"`
	Currency                string  `json:"currency" yaml:"currency"`
	MaxBlocks               int     `json:"max_blocks" yaml:"max_blocks"`
	Blocks                  int     `json:"blocks" yaml:"blocks"`
	// PausedBlocks are blocks that stopped counting because nothing pays for
	// them. They cost nothing and come back once they are paid for again. 0
	// on a platform from before prepaid storage.
	PausedBlocks int `json:"paused_blocks" yaml:"paused_blocks"`
	// UnpaidReason is why nothing pays for the blocks held or paused, one of
	// the RegistryStorageUnpaid values, and nil while they are paid for. It
	// came with PausedBlocks, so nil beside paused blocks means they are
	// paid for again and about to come back.
	UnpaidReason *string `json:"unpaid_reason" yaml:"unpaid_reason"`
	// PausesAt is when the blocks held are paused unless they are paid for
	// by then, and nil when no pause is due.
	PausesAt *string `json:"pauses_at" yaml:"pauses_at"`
	// PaidFrom is "invoice" or "credit", and nil when the platform does not
	// say.
	PaidFrom            *string `json:"paid_from" yaml:"paid_from"`
	BaseLimitBytes      int64   `json:"base_limit_bytes" yaml:"base_limit_bytes"`
	EffectiveLimitBytes int64   `json:"effective_limit_bytes" yaml:"effective_limit_bytes"`
	MonthlyCents        int64   `json:"monthly_cents" yaml:"monthly_cents"`
	// BillingReady is false, with BillingBlocker saying why in a sentence,
	// when billing would refuse a purchase (an overdue invoice, no payment
	// method or billing account).
	BillingReady   bool    `json:"billing_ready" yaml:"billing_ready"`
	BillingBlocker *string `json:"billing_blocker" yaml:"billing_blocker"`
	UpdatedBy      *string `json:"updated_by" yaml:"updated_by"`
	UpdatedAt      *string `json:"updated_at" yaml:"updated_at"`
	// Version is opaque: it is sent back as the expected version of a
	// change, never parsed.
	Version string `json:"version,omitempty" yaml:"version,omitempty"`
}

// RegistryStorageAddonUpdateResult is the answer to changing the blocks
// held. A false HarborApplied is not a failure: the new limit is saved and
// applied to the registry automatically within about five minutes.
type RegistryStorageAddonUpdateResult struct {
	Addon            RegistryStorageAddon `json:"addon" yaml:"addon"`
	Storage          RegistryStorage      `json:"storage" yaml:"storage"`
	HarborApplied    bool                 `json:"harbor_applied" yaml:"harbor_applied"`
	HarborApplyError *string              `json:"harbor_apply_error" yaml:"harbor_apply_error"`
}

type registryStorageAddonUpdateBody struct {
	Blocks          int    `json:"blocks"`
	ExpectedVersion string `json:"expected_version,omitempty"`
}

// RegistryStorageProject is one registry project's usage.
type RegistryStorageProject struct {
	// Name is how the project is addressed: default or an extra project's
	// name. Project is its name on the registry.
	Name       string `json:"name" yaml:"name"`
	Project    string `json:"project" yaml:"project"`
	LimitBytes *int64 `json:"limit_bytes" yaml:"limit_bytes"`
	UsedBytes  *int64 `json:"used_bytes" yaml:"used_bytes"`
	// Status is ok or unknown.
	Status string `json:"status" yaml:"status"`
}

// RegistryStorageRepositories is the per-repository breakdown, largest
// first.
type RegistryStorageRepositories struct {
	Status       string                      `json:"status" yaml:"status"`
	Repositories []RegistryStorageRepository `json:"repositories" yaml:"repositories"`
	// SizesAreApproximate: layers shared between images are counted for
	// each image, so sizes rank repositories and do not add up to the usage.
	SizesAreApproximate bool `json:"sizes_are_approximate" yaml:"sizes_are_approximate"`
}

// RegistryStorageRepository is one repository's share of the storage.
type RegistryStorageRepository struct {
	Name          string `json:"name" yaml:"name"`
	Project       string `json:"project" yaml:"project"`
	ArtifactCount int64  `json:"artifact_count" yaml:"artifact_count"`
	SizeBytes     int64  `json:"size_bytes" yaml:"size_bytes"`
	LastPushedAt  string `json:"last_pushed_at" yaml:"last_pushed_at"`
	// Truncated reports that SizeBytes is a lower bound.
	Truncated bool `json:"truncated" yaml:"truncated"`
	// Unreadable reports that the repository's images could not be read:
	// its size is unknown, never 0, and the list's status is partial.
	Unreadable bool `json:"unreadable" yaml:"unreadable"`
	// RetentionRuleID is the rule governing the repository; nil when the
	// organisation's default policy does.
	RetentionRuleID *string `json:"retention_rule_id" yaml:"retention_rule_id"`
}

// RegistryRetentionPolicy keeps an image pushed within KeepDays (0 turns
// that part off) or among the KeepLatest newest of its repository.
type RegistryRetentionPolicy struct {
	KeepDays   int `json:"keep_days" yaml:"keep_days"`
	KeepLatest int `json:"keep_latest" yaml:"keep_latest"`
}

// RegistryRetentionRule replaces the default policy for the repositories
// its pattern matches.
type RegistryRetentionRule struct {
	ID                string  `json:"id" yaml:"id"`
	RepositoryPattern string  `json:"repository_pattern" yaml:"repository_pattern"`
	ApplicationID     *string `json:"application_id" yaml:"application_id"`
	KeepDays          int     `json:"keep_days" yaml:"keep_days"`
	KeepLatest        int     `json:"keep_latest" yaml:"keep_latest"`
	UpdatedBy         *string `json:"updated_by" yaml:"updated_by"`
	UpdatedAt         *string `json:"updated_at" yaml:"updated_at"`
}

// RegistryRetention is the organisation's image retention policy.
type RegistryRetention struct {
	OrganisationID  string                  `json:"organisation_id" yaml:"organisation_id"`
	Default         RegistryRetentionPolicy `json:"default" yaml:"default"`
	PlatformDefault RegistryRetentionPolicy `json:"platform_default" yaml:"platform_default"`
	// Source is default (the platform's policy) or organisation.
	Source    string                  `json:"source" yaml:"source"`
	UpdatedBy *string                 `json:"updated_by" yaml:"updated_by"`
	UpdatedAt *string                 `json:"updated_at" yaml:"updated_at"`
	Rules     []RegistryRetentionRule `json:"rules" yaml:"rules"`
	// RecentlyPulledDays: an organisation-set policy also keeps anything
	// pulled within this many days; 0 on the platform default.
	RecentlyPulledDays int    `json:"recently_pulled_days" yaml:"recently_pulled_days"`
	RunsDailyAt        string `json:"runs_daily_at" yaml:"runs_daily_at"`
	SpaceFreedAt       string `json:"space_freed_at" yaml:"space_freed_at"`
	// Version identifies the stored policy and rule list. It is opaque:
	// it is only ever sent back as RegistryRetentionUpdate.ExpectedVersion,
	// never parsed. Empty from a platform that predates it.
	Version string `json:"version,omitempty" yaml:"version,omitempty"`
	// RuleSlots is how many of the registry's retention rule slots the
	// policy takes; nil from a platform that predates it.
	RuleSlots *RegistryRetentionRuleSlots `json:"rule_slots,omitempty" yaml:"rule_slots,omitempty"`
}

// RegistryRetentionRuleSlots counts the registry's retention rules. The
// registry runs at most Limit rules per project; rules with the same
// keep_days, or the same keep_latest, share one. Past the limit the newest
// retention is not applied until rules are reduced.
type RegistryRetentionRuleSlots struct {
	Used  int `json:"used" yaml:"used"`
	Limit int `json:"limit" yaml:"limit"`
}

// RegistryRetentionChangedStatus is the status a retention write answers
// when ExpectedVersion no longer matches what is stored: someone changed the
// retention since it was read, and nothing was written.
const RegistryRetentionChangedStatus = http.StatusConflict

// IsRegistryRetentionChanged reports whether a retention write was refused
// because the retention changed since it was read.
func IsRegistryRetentionChanged(err error) bool {
	var unexpected *UnexpectedResponseError
	return errors.As(err, &unexpected) && unexpected.StatusCode == RegistryRetentionChangedStatus
}

// RegistryRetentionRuleInput is one rule as it is written.
type RegistryRetentionRuleInput struct {
	RepositoryPattern string  `json:"repository_pattern"`
	ApplicationID     *string `json:"application_id,omitempty"`
	KeepDays          int     `json:"keep_days"`
	KeepLatest        int     `json:"keep_latest"`
}

// RegistryRetentionUpdate is a partial write of the retention policy. A
// part whose Set flag is false is not sent, and the platform keeps it.
// DefaultSet with a nil Default sends null: back to the platform default.
// RulesSet sends the whole rule list, replacing the stored one; an empty
// list removes every rule.
//
// ExpectedVersion, when set, is the Version the change was computed from:
// the platform refuses the write (409) if the retention has changed since.
// Empty sends no check.
type RegistryRetentionUpdate struct {
	DefaultSet      bool
	Default         *RegistryRetentionPolicy
	RulesSet        bool
	Rules           []RegistryRetentionRuleInput
	ExpectedVersion string
}

// MarshalJSON sends only the parts that were set.
func (update RegistryRetentionUpdate) MarshalJSON() ([]byte, error) {
	body := map[string]any{}
	if update.DefaultSet {
		body["default"] = update.Default
	}
	if update.RulesSet {
		rules := update.Rules
		if rules == nil {
			rules = []RegistryRetentionRuleInput{}
		}
		body["rules"] = rules
	}
	if update.ExpectedVersion != "" {
		body["expected_version"] = update.ExpectedVersion
	}
	return json.Marshal(body)
}

// RegistryRetentionUpdateResult is the answer to a policy write. A false
// HarborApplied is not a failure: the policy is saved and the registry
// picks it up automatically within about five minutes.
type RegistryRetentionUpdateResult struct {
	Retention        RegistryRetention `json:"retention" yaml:"retention"`
	HarborApplied    bool              `json:"harbor_applied" yaml:"harbor_applied"`
	HarborApplyError *string           `json:"harbor_apply_error" yaml:"harbor_apply_error"`
}

// RegistryRetentionRun is the answer to starting a cleanup now.
type RegistryRetentionRun struct {
	Projects     []RegistryRetentionRunProject `json:"projects" yaml:"projects"`
	SpaceFreedAt string                        `json:"space_freed_at" yaml:"space_freed_at"`
}

// RegistryRetentionRunProject is whether the cleanup started on one
// registry project, and why not when it did not.
type RegistryRetentionRunProject struct {
	Project string  `json:"project" yaml:"project"`
	Started bool    `json:"started" yaml:"started"`
	Reason  *string `json:"reason" yaml:"reason"`
	// RunID is the run GetRegistryRetentionRun reports the outcome of. It is
	// nil when nothing started, when the registry did not name the run, and
	// from a platform that predates it.
	RunID *string `json:"run_id,omitempty" yaml:"run_id,omitempty"`
}

// What the latest cleanup of a registry project came to. None is a
// successful read that found no run; unknown is a read that failed.
const (
	RegistryRetentionRunNone     = "none"
	RegistryRetentionRunRunning  = "running"
	RegistryRetentionRunFinished = "finished"
	RegistryRetentionRunFailed   = "failed"
	RegistryRetentionRunUnknown  = "unknown"
)

// Who started a cleanup.
const (
	RegistryRetentionTriggerManual   = "manual"
	RegistryRetentionTriggerSchedule = "schedule"
)

// RegistryRetentionRunOutcomes is the latest cleanup of every registry
// project the organisation has.
type RegistryRetentionRunOutcomes struct {
	Projects []RegistryRetentionRunOutcome `json:"projects" yaml:"projects"`
}

// RegistryRetentionRunOutcome is the latest cleanup of one registry project.
// The counts are nil until the run has ended. On a failed run they cover the
// repositories that were done, so ImagesRemoved is the least it removed.
type RegistryRetentionRunOutcome struct {
	Project            string  `json:"project" yaml:"project"`
	State              string  `json:"state" yaml:"state"`
	RunID              *string `json:"run_id" yaml:"run_id"`
	Trigger            *string `json:"trigger" yaml:"trigger"`
	StartedAt          *string `json:"started_at" yaml:"started_at"`
	FinishedAt         *string `json:"finished_at" yaml:"finished_at"`
	ImagesRemoved      *int64  `json:"images_removed" yaml:"images_removed"`
	ImagesKept         *int64  `json:"images_kept" yaml:"images_kept"`
	RepositoriesFailed *int64  `json:"repositories_failed" yaml:"repositories_failed"`
	// Reason says why there is no outcome.
	Reason *string `json:"reason" yaml:"reason"`
}

const (
	registryStorageAPIPath             = "/api/v1/org/registry-storage"
	registryStorageRepositoriesAPIPath = registryStorageAPIPath + "/repositories"
	registryStorageRetentionAPIPath    = registryStorageAPIPath + "/retention"
	registryStorageRetentionRunAPIPath = registryStorageRetentionAPIPath + "/run"
)

const registryStorageRequestFailedOperation = "registry storage request failed"

// registryStorageAddonAPIPath is written out in full, so the route census
// check sees it.
const registryStorageAddonAPIPath = "/api/v1/org/registry-storage/addon"

// GetRegistryStorageAddon reads the organisation's paid storage. A platform
// without paid storage answers 404 with no detail.
func (c *Client) GetRegistryStorageAddon(ctx context.Context) (*RegistryStorageAddon, error) {
	var addon RegistryStorageAddon
	if requestError := c.registryStorageRequest(ctx, http.MethodGet, registryStorageAddonAPIPath, nil, &addon,
		http.StatusOK); requestError != nil {
		return nil, requestError
	}
	return &addon, nil
}

// UpdateRegistryStorageAddon sets how many paid storage blocks the
// organisation holds. expectedVersion, when not empty, is the Version the
// change was computed from: the platform refuses it (409) if the add-on
// changed since. The platform refuses a purchase billing would not accept
// (402) and a count above the self-serve maximum or below what the registry
// already holds (422), each with a sentence saying so.
func (c *Client) UpdateRegistryStorageAddon(ctx context.Context, blocks int, expectedVersion string) (*RegistryStorageAddonUpdateResult, error) {
	encoded, marshalError := json.Marshal(registryStorageAddonUpdateBody{Blocks: blocks, ExpectedVersion: expectedVersion})
	if marshalError != nil {
		return nil, fmt.Errorf("encode request: %w", marshalError)
	}
	var result RegistryStorageAddonUpdateResult
	if requestError := c.registryStorageRequest(ctx, http.MethodPut, registryStorageAddonAPIPath, encoded, &result,
		http.StatusOK); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// GetRegistryStorage reads the organisation's storage limit and usage.
func (c *Client) GetRegistryStorage(ctx context.Context) (*RegistryStorage, error) {
	var storage RegistryStorage
	if requestError := c.registryStorageRequest(ctx, http.MethodGet, registryStorageAPIPath, nil, &storage,
		http.StatusOK); requestError != nil {
		return nil, requestError
	}
	return &storage, nil
}

// ListRegistryStorageRepositories reads which repositories hold the
// storage, largest first. It walks the registry and is slower than the
// usage read.
func (c *Client) ListRegistryStorageRepositories(ctx context.Context) (*RegistryStorageRepositories, error) {
	var repositories RegistryStorageRepositories
	if requestError := c.registryStorageRequest(ctx, http.MethodGet, registryStorageRepositoriesAPIPath, nil,
		&repositories, http.StatusOK); requestError != nil {
		return nil, requestError
	}
	return &repositories, nil
}

// GetRegistryRetention reads the image retention policy.
func (c *Client) GetRegistryRetention(ctx context.Context) (*RegistryRetention, error) {
	var retention RegistryRetention
	if requestError := c.registryStorageRequest(ctx, http.MethodGet, registryStorageRetentionAPIPath, nil,
		&retention, http.StatusOK); requestError != nil {
		return nil, requestError
	}
	return &retention, nil
}

// UpdateRegistryRetention writes the parts of the retention policy the
// update sets.
func (c *Client) UpdateRegistryRetention(ctx context.Context, update RegistryRetentionUpdate) (*RegistryRetentionUpdateResult, error) {
	if !update.DefaultSet && !update.RulesSet {
		return nil, fmt.Errorf("a retention update must set the default policy, the rules, or both")
	}
	encoded, marshalError := json.Marshal(update)
	if marshalError != nil {
		return nil, fmt.Errorf("encode request: %w", marshalError)
	}
	var result RegistryRetentionUpdateResult
	if requestError := c.registryStorageRequest(ctx, http.MethodPut, registryStorageRetentionAPIPath, encoded,
		&result, http.StatusOK); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// RunRegistryRetention starts the retention cleanup now instead of at its
// daily time. GetRegistryRetentionRun says what it came to.
func (c *Client) RunRegistryRetention(ctx context.Context) (*RegistryRetentionRun, error) {
	var run RegistryRetentionRun
	if requestError := c.registryStorageRequest(ctx, http.MethodPost, registryStorageRetentionRunAPIPath, nil,
		&run, http.StatusAccepted, http.StatusOK); requestError != nil {
		return nil, requestError
	}
	return &run, nil
}

// GetRegistryRetentionRun reads what the latest cleanup of every registry
// project removed and kept, whether a person or the daily schedule started it.
func (c *Client) GetRegistryRetentionRun(ctx context.Context) (*RegistryRetentionRunOutcomes, error) {
	var outcomes RegistryRetentionRunOutcomes
	if requestError := c.registryStorageRequest(ctx, http.MethodGet, registryStorageRetentionRunAPIPath, nil,
		&outcomes, http.StatusOK); requestError != nil {
		return nil, requestError
	}
	return &outcomes, nil
}

func (c *Client) registryStorageRequest(ctx context.Context, method string, path string, body []byte, target any,
	successStatuses ...int) error {
	responseBody, requestError := c.doRegistryRequest(ctx, registryStorageRequestFailedOperation, method, path, body,
		successStatuses...)
	if requestError != nil {
		return requestError
	}
	// Every success answer on this lane carries a document. An empty one
	// would decode as a zero value - a usage status of "", a policy keeping
	// nothing - that reads like a real answer, so it is an error instead.
	if len(bytes.TrimSpace(responseBody)) == 0 {
		return fmt.Errorf("%s: the platform answered %s %s with an empty body", registryStorageRequestFailedOperation, method, path)
	}
	if unmarshalError := json.Unmarshal(responseBody, target); unmarshalError != nil {
		return fmt.Errorf("parse response: %w", unmarshalError)
	}
	return nil
}
