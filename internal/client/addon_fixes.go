package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
)

// Security fixes for add-ons: who upgrades an add-on to the release that
// clears its vulnerabilities, per column (production clusters, and every
// cluster not confirmed as non-production; and confirmed non-production
// clusters), a cluster's stricter-only override, the holds that keep a chart
// from being upgraded automatically, and the trial records of what the
// automatic lane would have done. The setting is the organisation's, so no
// read or write sends a project scope.
//
// Every answer embeds RawDocument and is read through sendJSON, so -o json
// prints the platform's document as it came, not the subset these structs
// declare.

// The three levels of a column, an override or a decision.
const (
	AddonFixLevelYouRunIt    = "you_run_it"
	AddonFixLevelTogether    = "together"
	AddonFixLevelAnkraRunsIt = "ankra_runs_it"
)

// AddonFixSeverityFloors are the severity floors the platform takes: the
// severity_floor enum of AddonAutofixPolicy in the platform's openapi.json,
// where high is the only one today.
var AddonFixSeverityFloors = []string{"high"}

// The bounds of the limits, from the minimum and maximum the same schema
// gives each field, and of the maintenance window and a reason, from the
// platform's own checks (a window opens at an hour 0-23 for 1-12 hours; a
// reason for a change that lets Ankra act on its own is one line of at most
// 500 characters, a hold's reason at most 1000).
const (
	AddonFixMinRehearsalHours   = 24
	AddonFixMaxRehearsalHours   = 720
	AddonFixMinUpgradesPerDay   = 1
	AddonFixMaxUpgradesPerDay   = 10
	AddonFixMaxWindowStartHour  = 23
	AddonFixMinWindowHours      = 1
	AddonFixMaxWindowHours      = 12
	AddonFixMaxReasonLength     = 500
	AddonFixMaxHoldReasonLength = 1000
)

// AddonFixWeekdays are the window's day names, Sunday first.
var AddonFixWeekdays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// AddonFixMaintenanceWindow is when automatic upgrades may start: weekdays
// (sun to sat), a start hour in UTC and a length in hours.
type AddonFixMaintenanceWindow struct {
	Days          []string `json:"days"`
	StartHourUTC  int      `json:"start_hour_utc"`
	DurationHours int      `json:"duration_hours"`
}

// AddonFixPolicy is the setting's six fields. A nil MaintenanceWindow is any
// hour.
type AddonFixPolicy struct {
	ProductionLevel             string                     `json:"production_level"`
	NonProductionLevel          string                     `json:"non_production_level"`
	MaintenanceWindow           *AddonFixMaintenanceWindow `json:"maintenance_window"`
	SeverityFloor               string                     `json:"severity_floor"`
	ProductionRehearsalHours    int                        `json:"production_rehearsal_hours"`
	MaxUpgradesPerClusterPerDay int                        `json:"max_upgrades_per_cluster_per_day"`
}

// AddonFixEffectiveLevel is what one column gives a cluster with no override
// and no hold, and the rule that decided it.
type AddonFixEffectiveLevel struct {
	Level string `json:"level"`
	Rule  string `json:"rule"`
}

// AddonFixEffective is the effective level of each column.
type AddonFixEffective struct {
	Production    AddonFixEffectiveLevel `json:"production"`
	NonProduction AddonFixEffectiveLevel `json:"non_production"`
}

// AddonFixSetting is GET and PATCH /api/v1/org/security/addon-autofix-policy:
// the stored setting, or the defaults with IsDefault when the organisation
// stored none, the defaults beside them, and what each column gives.
type AddonFixSetting struct {
	RawDocument `json:"-" yaml:"-"`
	AddonFixPolicy
	IsDefault bool              `json:"is_default"`
	UpdatedAt *string           `json:"updated_at"`
	UpdatedBy *string           `json:"updated_by"`
	Defaults  AddonFixPolicy    `json:"defaults"`
	Effective AddonFixEffective `json:"effective"`
}

// AddonFixSettingPatch is a change to the named fields of the setting; a nil
// field stays as stored. ClearMaintenanceWindow sends the window as null
// (any hour). Reason is the person's one line, sent when not empty: the
// platform requires it when the change raises a column to ankra_runs_it, and
// keeps it in the audit log.
type AddonFixSettingPatch struct {
	ProductionLevel             *string
	NonProductionLevel          *string
	MaintenanceWindow           *AddonFixMaintenanceWindow
	ClearMaintenanceWindow      bool
	SeverityFloor               *string
	ProductionRehearsalHours    *int
	MaxUpgradesPerClusterPerDay *int
	Reason                      string
}

// body is the PATCH document: only the fields the patch names (a merge
// patch, so null is sent only to clear the window), and the reason.
func (patch AddonFixSettingPatch) body() map[string]any {
	body := map[string]any{}
	for key, value := range map[string]*string{
		"production_level":     patch.ProductionLevel,
		"non_production_level": patch.NonProductionLevel,
		"severity_floor":       patch.SeverityFloor,
	} {
		if value != nil {
			body[key] = *value
		}
	}
	for key, value := range map[string]*int{
		"production_rehearsal_hours":       patch.ProductionRehearsalHours,
		"max_upgrades_per_cluster_per_day": patch.MaxUpgradesPerClusterPerDay,
	} {
		if value != nil {
			body[key] = *value
		}
	}
	switch {
	case patch.MaintenanceWindow != nil:
		body["maintenance_window"] = patch.MaintenanceWindow
	case patch.ClearMaintenanceWindow:
		body["maintenance_window"] = nil
	}
	if reason := strings.TrimSpace(patch.Reason); reason != "" {
		body["reason"] = reason
	}
	return body
}

// AddonFixOverride is a cluster's stored level, as it asked for it.
type AddonFixOverride struct {
	Level     string  `json:"level"`
	UpdatedAt string  `json:"updated_at"`
	UpdatedBy *string `json:"updated_by"`
}

// AddonFixClusterDecision is the level a cluster's add-ons get before holds,
// the rule that decided it, the column the cluster reads and what its
// purpose was read as, and whether an override that asked for more than the
// column gives was clamped.
type AddonFixClusterDecision struct {
	Level             string  `json:"level"`
	Rule              string  `json:"rule"`
	Class             string  `json:"class"`
	Purpose           string  `json:"purpose"`
	ClassLevel        string  `json:"class_level"`
	ClusterOverride   *string `json:"cluster_override"`
	IsOverrideClamped bool    `json:"is_override_clamped"`
}

// AddonFixHold keeps a chart from being upgraded automatically, across the
// organisation (ClusterID nil) or on one cluster.
type AddonFixHold struct {
	RawDocument `json:"-" yaml:"-"`
	ID          string  `json:"id"`
	ClusterID   *string `json:"cluster_id"`
	ChartName   string  `json:"chart_name"`
	Reason      *string `json:"reason"`
	CreatedAt   string  `json:"created_at"`
	CreatedBy   *string `json:"created_by"`
}

// AddonFixHoldResult is the answer to a hold: the hold, and whether this
// request created it (201) or the chart was already held in that scope
// (200, the hold already there).
type AddonFixHoldResult struct {
	AddonFixHold
	IsCreated bool `json:"-" yaml:"-"`
}

// AddonFixCluster is one cluster's side of the setting: GET, PUT and DELETE
// /api/v1/org/security/addon-autofix-policy/clusters/{cluster_id}.
type AddonFixCluster struct {
	RawDocument `json:"-" yaml:"-"`
	ClusterID   string                  `json:"cluster_id"`
	Override    *AddonFixOverride       `json:"override"`
	Effective   AddonFixClusterDecision `json:"effective"`
	Holds       []AddonFixHold          `json:"holds"`
}

// AddonFixHoldsResponse lists holds.
type AddonFixHoldsResponse struct {
	RawDocument `json:"-" yaml:"-"`
	Holds       []AddonFixHold `json:"holds"`
}

// AddonFixTrialClears is what a record's release clears.
type AddonFixTrialClears struct {
	Findings       int  `json:"findings"`
	Critical       int  `json:"critical"`
	High           int  `json:"high"`
	KnownExploited int  `json:"known_exploited"`
	IsComplete     bool `json:"is_complete"`
}

// AddonFixTrialRecord is one day's answer of the automatic lane for one move.
type AddonFixTrialRecord struct {
	ID               string              `json:"id"`
	Day              string              `json:"day"`
	ClusterID        string              `json:"cluster_id"`
	ClusterName      string              `json:"cluster_name"`
	ClusterClass     string              `json:"cluster_class"`
	AddonResourceID  string              `json:"addon_resource_id"`
	AddonName        string              `json:"addon_name"`
	ChartName        string              `json:"chart_name"`
	FromChartVersion string              `json:"from_chart_version"`
	ToChartVersion   string              `json:"to_chart_version"`
	Outcome          string              `json:"outcome"`
	ReasonCode       string              `json:"reason_code"`
	Reason           string              `json:"reason"`
	Summary          string              `json:"summary"`
	WaitsFor         *string             `json:"waits_for"`
	RunsAt           *string             `json:"runs_at"`
	Clears           AddonFixTrialClears `json:"clears"`
	FindingIDs       []string            `json:"finding_ids"`
	FirstRecordedAt  string              `json:"first_recorded_at"`
	EvaluatedAt      string              `json:"evaluated_at"`
	DecidedAt        *string             `json:"decided_at"`
}

// AddonFixTrial is GET /api/v1/org/security/addon-autofix-shadow: what the
// automatic lane would have done between FromDay and ToDay. TrialClusterIDs
// are the clusters it judges now; empty lists on another cluster mean it does
// not judge that cluster, not that nothing waits. LastJudgedAt is when it
// last finished judging the organisation, nil when it never has: a wait it
// still holds carries an EvaluatedAt at or after it.
type AddonFixTrial struct {
	RawDocument          `json:"-" yaml:"-"`
	FromDay              string                `json:"from_day"`
	ToDay                string                `json:"to_day"`
	ClusterID            *string               `json:"cluster_id"`
	RecordingSince       *string               `json:"recording_since"`
	LastJudgedAt         *string               `json:"last_judged_at"`
	TrialClusterIDs      []string              `json:"trial_cluster_ids"`
	WouldUpgrade         []AddonFixTrialRecord `json:"would_upgrade"`
	WouldUpgradeIsCapped bool                  `json:"would_upgrade_is_capped"`
	WouldWait            []AddonFixTrialRecord `json:"would_wait"`
	WouldWaitIsCapped    bool                  `json:"would_wait_is_capped"`
}

// AddonFixTrialOptions narrows the trial read: the last day (YYYY-MM-DD,
// today when empty), how many days up to it (1 when zero), one cluster.
type AddonFixTrialOptions struct {
	Day       string
	Days      int
	ClusterID string
}

// AddonFixOverrideUpdate is the cluster PUT body. Reason is sent when not
// empty: the platform needs one when the level leaves the cluster at
// ankra_runs_it where it was not.
type AddonFixOverrideUpdate struct {
	Level  string `json:"level"`
	Reason string `json:"reason,omitempty"`
}

// AddonFixHoldCreate is the hold POST body.
type AddonFixHoldCreate struct {
	ChartName string `json:"chart_name"`
	ClusterID string `json:"cluster_id,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// addonFixRemoval is the body every removal carries: the reason is required.
type addonFixRemoval struct {
	Reason string `json:"reason"`
}

const addonFixPolicyPath = "/addon-autofix-policy"

func addonFixClusterPath(clusterID string) string {
	return addonFixPolicyPath + "/clusters/" + neturl.PathEscape(strings.TrimSpace(clusterID))
}

// GetAddonFixSetting reads the organisation's setting (security.read).
func (c *Client) GetAddonFixSetting() (*AddonFixSetting, error) {
	var setting AddonFixSetting
	if requestError := c.sendJSON(http.MethodGet, securityURL(c.BaseURL, addonFixPolicyPath, neturl.Values{}),
		nil, &setting); requestError != nil {
		return nil, fmt.Errorf("add-on fix setting request failed: %w", requestError)
	}
	return &setting, nil
}

// PatchAddonFixSetting changes only the fields the patch names, under the
// organisation's lock on the platform, so a field someone else changed since
// it was read is not written back (security.manage; raising a column to
// ankra_runs_it, or loosening a limit while Ankra runs it, also needs an
// organisation owner or admin). A raise without a reason is refused with
// AddonAutofixReasonRequiredErrorCode. A platform without the PATCH route
// answers 405 (or the router's 404).
func (c *Client) PatchAddonFixSetting(patch AddonFixSettingPatch) (*AddonFixSetting, error) {
	var setting AddonFixSetting
	if requestError := c.sendJSON(http.MethodPatch, securityURL(c.BaseURL, addonFixPolicyPath, neturl.Values{}),
		patch.body(), &setting); requestError != nil {
		return nil, requestError
	}
	return &setting, nil
}

// GetAddonFixCluster reads one cluster's side of the setting (security.read).
func (c *Client) GetAddonFixCluster(clusterID string) (*AddonFixCluster, error) {
	var cluster AddonFixCluster
	if requestError := c.sendJSON(http.MethodGet, securityURL(c.BaseURL, addonFixClusterPath(clusterID), neturl.Values{}),
		nil, &cluster); requestError != nil {
		return nil, fmt.Errorf("cluster add-on fix setting request failed: %w", requestError)
	}
	return &cluster, nil
}

// SetAddonFixClusterOverride stores one cluster's level (security.manage).
func (c *Client) SetAddonFixClusterOverride(clusterID string, update AddonFixOverrideUpdate) (*AddonFixCluster, error) {
	var cluster AddonFixCluster
	if requestError := c.sendJSON(http.MethodPut, securityURL(c.BaseURL, addonFixClusterPath(clusterID), neturl.Values{}),
		update, &cluster); requestError != nil {
		return nil, requestError
	}
	return &cluster, nil
}

// RemoveAddonFixClusterOverride drops one cluster's override with the
// person's reason (security.manage; an owner or admin while the cluster
// then resolves to ankra_runs_it).
func (c *Client) RemoveAddonFixClusterOverride(clusterID string, reason string) (*AddonFixCluster, error) {
	var cluster AddonFixCluster
	if requestError := c.sendJSON(http.MethodDelete, securityURL(c.BaseURL, addonFixClusterPath(clusterID), neturl.Values{}),
		addonFixRemoval{Reason: reason}, &cluster); requestError != nil {
		return nil, requestError
	}
	return &cluster, nil
}

// ListAddonFixHolds lists the holds, all of them or the ones covering one
// cluster (security.read).
func (c *Client) ListAddonFixHolds(clusterID string) (*AddonFixHoldsResponse, error) {
	query := neturl.Values{}
	if strings.TrimSpace(clusterID) != "" {
		query.Set("cluster_id", strings.TrimSpace(clusterID))
	}
	var holds AddonFixHoldsResponse
	if requestError := c.sendJSON(http.MethodGet, securityURL(c.BaseURL, addonFixPolicyPath+"/holds", query),
		nil, &holds); requestError != nil {
		return nil, fmt.Errorf("add-on hold list request failed: %w", requestError)
	}
	if holds.Holds == nil {
		holds.Holds = []AddonFixHold{}
	}
	return &holds, nil
}

// CreateAddonFixHold holds a chart (security.manage). A chart already held
// in the same scope answers 200 with the hold already there, a new hold
// 201; IsCreated tells them apart.
func (c *Client) CreateAddonFixHold(create AddonFixHoldCreate) (*AddonFixHoldResult, error) {
	payload, marshalError := json.Marshal(create)
	if marshalError != nil {
		return nil, fmt.Errorf("marshal request: %w", marshalError)
	}
	response, body, sendError := c.sendOrgRouteRequest(context.Background(), http.MethodPost,
		securityURL(c.BaseURL, addonFixPolicyPath+"/holds", neturl.Values{}), payload)
	if sendError != nil {
		return nil, sendError
	}
	if responseError := errorFromResponse(response.StatusCode, body); responseError != nil {
		return nil, responseError
	}
	result := AddonFixHoldResult{IsCreated: response.StatusCode == http.StatusCreated}
	if decodeError := decodeKeepingRawDocument(body, &result.AddonFixHold); decodeError != nil {
		return nil, fmt.Errorf("parse response: %w", decodeError)
	}
	return &result, nil
}

// RemoveAddonFixHold removes a hold with the person's reason
// (security.manage; an owner or admin while the chart would then be
// upgraded by Ankra on its own).
func (c *Client) RemoveAddonFixHold(holdID string, reason string) (*AddonFixHold, error) {
	var hold AddonFixHold
	path := addonFixPolicyPath + "/holds/" + neturl.PathEscape(strings.TrimSpace(holdID))
	if requestError := c.sendJSON(http.MethodDelete, securityURL(c.BaseURL, path, neturl.Values{}),
		addonFixRemoval{Reason: reason}, &hold); requestError != nil {
		return nil, requestError
	}
	return &hold, nil
}

// GetAddonFixTrial reads the trial records (security.read).
func (c *Client) GetAddonFixTrial(options AddonFixTrialOptions) (*AddonFixTrial, error) {
	query := neturl.Values{}
	if options.Day != "" {
		query.Set("day", options.Day)
	}
	if options.Days > 0 {
		query.Set("days", strconv.Itoa(options.Days))
	}
	if strings.TrimSpace(options.ClusterID) != "" {
		query.Set("cluster_id", strings.TrimSpace(options.ClusterID))
	}
	var trial AddonFixTrial
	if requestError := c.sendJSON(http.MethodGet, securityURL(c.BaseURL, "/addon-autofix-shadow", query),
		nil, &trial); requestError != nil {
		return nil, fmt.Errorf("add-on fix trial request failed: %w", requestError)
	}
	for _, list := range []*[]AddonFixTrialRecord{&trial.WouldUpgrade, &trial.WouldWait} {
		if *list == nil {
			*list = []AddonFixTrialRecord{}
		}
	}
	if trial.TrialClusterIDs == nil {
		trial.TrialClusterIDs = []string{}
	}
	return &trial, nil
}
