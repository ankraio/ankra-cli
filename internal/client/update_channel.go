package client

import (
	"net/http"
)

// The Kubernetes update channels a cluster Ankra builds can be on.
const (
	UpdateChannelStable    = "stable"
	UpdateChannelFast      = "fast"
	UpdateChannelCandidate = "candidate"
)

// UpdateChannels lists the channels from the most to the least
// conservative.
var UpdateChannels = []string{UpdateChannelStable, UpdateChannelFast, UpdateChannelCandidate}

// UpdateChannelOption is one channel and what it recommends.
type UpdateChannelOption struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// UpdateChannelResult is a cluster's update channel after it was set.
type UpdateChannelResult struct {
	RawDocument `json:"-" yaml:"-"`
	ClusterID   string                `json:"cluster_id"`
	Channel     string                `json:"channel"`
	Channels    []UpdateChannelOption `json:"channels"`
}

// UpgradeRecommendationVersion is one catalogue version newer than the
// cluster, and why the channel does or does not recommend it.
type UpgradeRecommendationVersion struct {
	Version        string  `json:"version"`
	Minor          string  `json:"minor"`
	PublishedAt    *string `json:"published_at"`
	IsEligible     bool    `json:"is_eligible"`
	Reason         string  `json:"reason"`
	FleetSucceeded int     `json:"fleet_succeeded"`
	FleetFailed    int     `json:"fleet_failed"`
}

// UpgradePathHop is one hop of the recommended path. Only the first hop
// carries a preflight; a later hop's live checks run when it starts.
type UpgradePathHop struct {
	Index              int                     `json:"index"`
	Version            string                  `json:"version"`
	Preflight          *UpgradePreflightReport `json:"preflight"`
	LiveChecksDeferred bool                    `json:"live_checks_deferred"`
}

// UpgradePathRefusal is why an upgrade to the recommended version would be
// refused now.
type UpgradePathRefusal struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

// UpgradePath is how the cluster reaches the recommended version.
type UpgradePath struct {
	FromVersion   string                   `json:"from_version"`
	TargetVersion string                   `json:"target_version"`
	Hops          []UpgradePathHop         `json:"hops"`
	RemovedAPIs   *UpgradePreflightFinding `json:"removed_apis"`
	Refusal       *UpgradePathRefusal      `json:"refusal"`
}

// UpgradeRecommendation is the upgrade a cluster's update channel
// recommends.
type UpgradeRecommendation struct {
	RawDocument             `json:"-" yaml:"-"`
	ClusterID               string                         `json:"cluster_id"`
	Channel                 string                         `json:"channel"`
	Channels                []UpdateChannelOption          `json:"channels"`
	Distribution            string                         `json:"distribution"`
	CurrentVersion          string                         `json:"current_version"`
	IsCurrentMinorSupported bool                           `json:"is_current_minor_supported"`
	DefaultMinor            string                         `json:"default_minor"`
	RecommendedVersion      *string                        `json:"recommended_version"`
	IsUpToDate              bool                           `json:"is_up_to_date"`
	Reason                  string                         `json:"reason"`
	Versions                []UpgradeRecommendationVersion `json:"versions"`
	Path                    *UpgradePath                   `json:"path"`
	FleetLookbackDays       int                            `json:"fleet_lookback_days"`
}

// SetUpdateChannel stores the Kubernetes update channel of a self-managed
// cluster of the given kind. It starts no upgrade.
func (c *Client) SetUpdateChannel(kind, clusterID, channel string) (*UpdateChannelResult, error) {
	var result UpdateChannelResult
	payload := map[string]string{"channel": channel}
	if requestError := c.sendJSON(http.MethodPut, c.providerClusterURL(kind, clusterID, "update-channel"),
		payload, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// GetUpgradeRecommendation reads the upgrade a self-managed cluster's
// update channel recommends, with the path to it. Nothing on the cluster
// changes.
func (c *Client) GetUpgradeRecommendation(kind, clusterID string) (*UpgradeRecommendation, error) {
	var recommendation UpgradeRecommendation
	if requestError := c.sendJSON(http.MethodGet, c.providerClusterURL(kind, clusterID, "upgrade-recommendation"),
		nil, &recommendation); requestError != nil {
		return nil, requestError
	}
	return &recommendation, nil
}
