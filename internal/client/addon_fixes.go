package client

import (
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

// The three levels of a column, an override or a decision.
const (
	AddonFixLevelYouRunIt    = "you_run_it"
	AddonFixLevelTogether    = "together"
	AddonFixLevelAnkraRunsIt = "ankra_runs_it"
)

// AddonFixMaintenanceWindow is when automatic upgrades may start: weekdays
// (sun to sat), a start hour in UTC and a length in hours.
type AddonFixMaintenanceWindow struct {
	Days          []string `json:"days"`
	StartHourUTC  int      `json:"start_hour_utc"`
	DurationHours int      `json:"duration_hours"`
}

// AddonFixPolicy is the setting's six fields, the body PUT replaces whole.
// A nil MaintenanceWindow is sent as null: any hour.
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

// AddonFixSetting is GET and PUT /api/v1/org/security/addon-autofix-policy:
// the stored setting, or the defaults with IsDefault when the organisation
// stored none, the defaults beside them, and what each column gives.
type AddonFixSetting struct {
	AddonFixPolicy
	IsDefault bool              `json:"is_default"`
	UpdatedAt *string           `json:"updated_at"`
	UpdatedBy *string           `json:"updated_by"`
	Defaults  AddonFixPolicy    `json:"defaults"`
	Effective AddonFixEffective `json:"effective"`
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
	ID        string  `json:"id"`
	ClusterID *string `json:"cluster_id"`
	ChartName string  `json:"chart_name"`
	Reason    *string `json:"reason"`
	CreatedAt string  `json:"created_at"`
	CreatedBy *string `json:"created_by"`
}

// AddonFixCluster is one cluster's side of the setting: GET, PUT and DELETE
// /api/v1/org/security/addon-autofix-policy/clusters/{cluster_id}.
type AddonFixCluster struct {
	ClusterID string                  `json:"cluster_id"`
	Override  *AddonFixOverride       `json:"override"`
	Effective AddonFixClusterDecision `json:"effective"`
	Holds     []AddonFixHold          `json:"holds"`
}

// AddonFixHoldsResponse lists holds.
type AddonFixHoldsResponse struct {
	Holds []AddonFixHold `json:"holds"`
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
	AddonName        string              `json:"addon_name"`
	FromChartVersion string              `json:"from_chart_version"`
	ToChartVersion   string              `json:"to_chart_version"`
	Outcome          string              `json:"outcome"`
	ReasonCode       string              `json:"reason_code"`
	Reason           string              `json:"reason"`
	Summary          string              `json:"summary"`
	WaitsFor         *string             `json:"waits_for"`
	Clears           AddonFixTrialClears `json:"clears"`
	EvaluatedAt      string              `json:"evaluated_at"`
	DecidedAt        *string             `json:"decided_at"`
}

// AddonFixTrial is GET /api/v1/org/security/addon-autofix-shadow: what the
// automatic lane would have done between FromDay and ToDay. TrialClusterIDs
// are the clusters it judges now; empty lists on another cluster mean it does
// not judge that cluster, not that nothing waits.
type AddonFixTrial struct {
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
	if requestError := c.getJSON(securityURL(c.BaseURL, addonFixPolicyPath, neturl.Values{}), &setting); requestError != nil {
		return nil, fmt.Errorf("add-on fix setting request failed: %w", requestError)
	}
	return &setting, nil
}

// addonFixSettingUpdate is the PUT body: the whole setting and the person's
// reason, sent when not empty.
type addonFixSettingUpdate struct {
	AddonFixPolicy
	Reason string `json:"reason,omitempty"`
}

// UpdateAddonFixSetting replaces the organisation's setting
// (security.manage; raising a column to ankra_runs_it, or loosening a limit
// while Ankra runs it, also needs an organisation owner or admin). The
// reason is kept in the audit log; the platform requires one when a column
// is raised to ankra_runs_it (AddonAutofixReasonRequiredErrorCode).
func (c *Client) UpdateAddonFixSetting(policy AddonFixPolicy, reason string) (*AddonFixSetting, error) {
	var setting AddonFixSetting
	if requestError := c.sendJSON(http.MethodPut, securityURL(c.BaseURL, addonFixPolicyPath, neturl.Values{}),
		addonFixSettingUpdate{AddonFixPolicy: policy, Reason: strings.TrimSpace(reason)}, &setting); requestError != nil {
		return nil, requestError
	}
	return &setting, nil
}

// GetAddonFixCluster reads one cluster's side of the setting (security.read).
func (c *Client) GetAddonFixCluster(clusterID string) (*AddonFixCluster, error) {
	var cluster AddonFixCluster
	if requestError := c.getJSON(securityURL(c.BaseURL, addonFixClusterPath(clusterID), neturl.Values{}), &cluster); requestError != nil {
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
	if requestError := c.getJSON(securityURL(c.BaseURL, addonFixPolicyPath+"/holds", query), &holds); requestError != nil {
		return nil, fmt.Errorf("add-on hold list request failed: %w", requestError)
	}
	if holds.Holds == nil {
		holds.Holds = []AddonFixHold{}
	}
	return &holds, nil
}

// CreateAddonFixHold holds a chart (security.manage). A chart already held
// in the same scope answers the hold already there.
func (c *Client) CreateAddonFixHold(create AddonFixHoldCreate) (*AddonFixHold, error) {
	var hold AddonFixHold
	if requestError := c.sendJSON(http.MethodPost, securityURL(c.BaseURL, addonFixPolicyPath+"/holds", neturl.Values{}),
		create, &hold); requestError != nil {
		return nil, requestError
	}
	return &hold, nil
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
	if requestError := c.getJSON(securityURL(c.BaseURL, "/addon-autofix-shadow", query), &trial); requestError != nil {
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
