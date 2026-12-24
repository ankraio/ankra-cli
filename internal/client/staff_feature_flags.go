package client

// The staff levers on organisation feature flags: the platform's
// /admin/api/feature-flags routes, the ones the admin portal's feature flag
// page calls. Like the other staff routes they admit a signed-in staff
// session and refuse API tokens, so they go through StaffSessionClient.

import (
	"context"
	"net/http"
	neturl "net/url"
)

const staffFeatureFlagsPath = "/admin/api/feature-flags"

// FeatureFlagDefinition is one flag of the platform's registry. The
// timestamps are kept as the platform renders them.
type FeatureFlagDefinition struct {
	Key            string `json:"key"`
	Description    string `json:"description"`
	DefaultEnabled bool   `json:"default_enabled"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

// FeatureFlagRegistry is the platform's flag registry.
type FeatureFlagRegistry struct {
	RawDocument
	Items []FeatureFlagDefinition `json:"items"`
}

// FeatureFlagAssignment is one organisation's explicit value for a flag,
// which overrides the flag's default.
type FeatureFlagAssignment struct {
	OrganisationID   string  `json:"organisation_id"`
	OrganisationName *string `json:"organisation_name"`
	FlagKey          string  `json:"flag_key"`
	Enabled          bool    `json:"enabled"`
	UpdatedAt        string  `json:"updated_at"`
}

// FeatureFlagAssignments is a listing of assignments.
type FeatureFlagAssignments struct {
	RawDocument
	Items []FeatureFlagAssignment `json:"items"`
}

// FeatureFlagAssignmentSet is the platform's answer to setting an
// assignment.
type FeatureFlagAssignmentSet struct {
	RawDocument
	Assignment FeatureFlagAssignment `json:"assignment"`
}

// FeatureFlagAssignmentClear is the platform's answer to clearing an
// assignment; Success is false when the organisation had none.
type FeatureFlagAssignmentClear struct {
	RawDocument
	Success bool `json:"success"`
}

// ListFeatureFlags reads the platform's flag registry.
func (c *StaffSessionClient) ListFeatureFlags(ctx context.Context) (*FeatureFlagRegistry, error) {
	var registry FeatureFlagRegistry
	if requestError := c.send(ctx, http.MethodGet, staffFeatureFlagsPath, nil, &registry); requestError != nil {
		return nil, requestError
	}
	return &registry, nil
}

// ListFeatureFlagAssignments lists assignments, narrowed to one
// organisation and one flag when organisationID or flagKey is not empty.
func (c *StaffSessionClient) ListFeatureFlagAssignments(ctx context.Context, organisationID string, flagKey string) (*FeatureFlagAssignments, error) {
	query := neturl.Values{}
	if organisationID != "" {
		query.Set("organisation_id", organisationID)
	}
	if flagKey != "" {
		query.Set("flag_key", flagKey)
	}
	path := staffFeatureFlagsPath + "/assignments"
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var assignments FeatureFlagAssignments
	if requestError := c.send(ctx, http.MethodGet, path, nil, &assignments); requestError != nil {
		return nil, requestError
	}
	return &assignments, nil
}

// SetFeatureFlagAssignment sets the flag to enabled for the organisation.
// reason is recorded, with the staff member the session belongs to, on the
// organisation's audit log row the change writes.
func (c *StaffSessionClient) SetFeatureFlagAssignment(ctx context.Context, organisationID string, flagKey string, enabled bool, reason string) (*FeatureFlagAssignmentSet, error) {
	body := map[string]any{"organisation_id": organisationID, "flag_key": flagKey, "enabled": enabled, "reason": reason}
	var assignment FeatureFlagAssignmentSet
	if requestError := c.send(ctx, http.MethodPost, staffFeatureFlagsPath+"/assignments", body, &assignment); requestError != nil {
		return nil, requestError
	}
	return &assignment, nil
}

// ClearFeatureFlagAssignment removes the organisation's assignment, so the
// flag follows its default again. reason is recorded like
// SetFeatureFlagAssignment's.
func (c *StaffSessionClient) ClearFeatureFlagAssignment(ctx context.Context, organisationID string, flagKey string, reason string) (*FeatureFlagAssignmentClear, error) {
	path := staffFeatureFlagsPath + "/assignments/" + neturl.PathEscape(organisationID) + "/" + neturl.PathEscape(flagKey)
	var cleared FeatureFlagAssignmentClear
	if requestError := c.send(ctx, http.MethodDelete, path, map[string]any{"reason": reason}, &cleared); requestError != nil {
		return nil, requestError
	}
	return &cleared, nil
}
