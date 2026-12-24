package client

import (
	"fmt"
	neturl "net/url"
	"strings"
)

// Terminal recording: how much of a pod-terminal session, and of a kubectl
// exec or attach through the Ankra kube gateway, the platform keeps. The
// organisation sets a mode and a cluster may override it. Both are under the
// Security Center's routes but belong to the organisation, so no read or
// write sends a project scope.

const (
	// TerminalRecordingModeFull keeps the session row, its audit row and the
	// transcript: typed input and printed output.
	TerminalRecordingModeFull = "full"
	// TerminalRecordingModeMetadataOnly keeps the session row and its audit
	// row (who, when, cluster, namespace, pod, container, shell, command)
	// and no transcript bytes.
	TerminalRecordingModeMetadataOnly = "metadata_only"
	// TerminalRecordingOverrideInherit removes a cluster's own mode, so the
	// cluster follows the organisation's again.
	TerminalRecordingOverrideInherit = "inherit"
)

// TerminalRecordingClusterOverride is one cluster with a mode of its own.
type TerminalRecordingClusterOverride struct {
	ClusterID     string `json:"cluster_id"`
	ClusterName   string `json:"cluster_name"`
	RecordingMode string `json:"recording_mode"`
	UpdatedAt     string `json:"updated_at"`
}

// TerminalRecordingSettings is GET and PUT
// /api/v1/org/security/terminal-recording: the organisation's mode, whether
// it is still the platform's default (IsDefault, with UpdatedAt nil until
// someone sets it), and every cluster that overrides it.
type TerminalRecordingSettings struct {
	RecordingMode    string                             `json:"recording_mode"`
	IsDefault        bool                               `json:"is_default"`
	UpdatedAt        *string                            `json:"updated_at"`
	ClusterOverrides []TerminalRecordingClusterOverride `json:"cluster_overrides"`
}

// TerminalRecordingSettingsUpdate is the organisation PUT body.
type TerminalRecordingSettingsUpdate struct {
	RecordingMode string `json:"recording_mode"`
}

// ClusterTerminalRecording is GET and PUT
// /api/v1/org/security/clusters/{cluster_id}/terminal-recording: the
// cluster's override (inherit when it has none), the organisation's mode,
// the mode its sessions get, and where that comes from (default,
// organisation or cluster).
type ClusterTerminalRecording struct {
	ClusterID                 string  `json:"cluster_id"`
	Override                  string  `json:"override"`
	OrganisationRecordingMode string  `json:"organisation_recording_mode"`
	EffectiveRecordingMode    string  `json:"effective_recording_mode"`
	Source                    string  `json:"source"`
	UpdatedAt                 *string `json:"updated_at"`
}

// ClusterTerminalRecordingUpdate is the cluster PUT body.
type ClusterTerminalRecordingUpdate struct {
	Override string `json:"override"`
}

func clusterTerminalRecordingURL(base string, clusterID string) string {
	return securityURL(base, "/clusters/"+neturl.PathEscape(strings.TrimSpace(clusterID))+"/terminal-recording", neturl.Values{})
}

// GetTerminalRecordingSettings reads the organisation's terminal recording
// mode and the clusters that override it (security.read).
func (c *Client) GetTerminalRecordingSettings() (*TerminalRecordingSettings, error) {
	var settings TerminalRecordingSettings
	if requestError := c.getJSON(securityURL(c.BaseURL, "/terminal-recording", neturl.Values{}), &settings); requestError != nil {
		return nil, fmt.Errorf("terminal recording settings request failed: %w", requestError)
	}
	if settings.ClusterOverrides == nil {
		settings.ClusterOverrides = []TerminalRecordingClusterOverride{}
	}
	return &settings, nil
}

// UpdateTerminalRecordingSettings stores the organisation's terminal
// recording mode (organisation.manage).
func (c *Client) UpdateTerminalRecordingSettings(update TerminalRecordingSettingsUpdate) (*TerminalRecordingSettings, error) {
	var settings TerminalRecordingSettings
	if requestError := c.putCSRFJSON(securityURL(c.BaseURL, "/terminal-recording", neturl.Values{}), update, &settings,
		"update terminal recording settings"); requestError != nil {
		return nil, requestError
	}
	if settings.ClusterOverrides == nil {
		settings.ClusterOverrides = []TerminalRecordingClusterOverride{}
	}
	return &settings, nil
}

// GetClusterTerminalRecording reads one cluster's terminal recording
// override and the mode its sessions get (security.read).
func (c *Client) GetClusterTerminalRecording(clusterID string) (*ClusterTerminalRecording, error) {
	var recording ClusterTerminalRecording
	if requestError := c.getJSON(clusterTerminalRecordingURL(c.BaseURL, clusterID), &recording); requestError != nil {
		return nil, fmt.Errorf("cluster terminal recording request failed: %w", requestError)
	}
	return &recording, nil
}

// UpdateClusterTerminalRecording stores one cluster's override: full,
// metadata_only, or inherit to follow the organisation again
// (organisation.manage).
func (c *Client) UpdateClusterTerminalRecording(clusterID string, update ClusterTerminalRecordingUpdate) (*ClusterTerminalRecording, error) {
	var recording ClusterTerminalRecording
	if requestError := c.putCSRFJSON(clusterTerminalRecordingURL(c.BaseURL, clusterID), update, &recording,
		"update cluster terminal recording"); requestError != nil {
		return nil, requestError
	}
	return &recording, nil
}
