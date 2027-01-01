package client

import (
	"context"
	"errors"
	"net/http"
)

// Changing a running managed service through a reviewed reconfiguration
// (cluster ankra-otrxtu.46.3, ankra-otrxtu.49 and ankra-otrxtu.53): its size
// settings (the ones ServiceInstanceCapabilities.Resize lists for it), its
// engine's own settings, a PostgreSQL service's server parameters, or several
// of them in one review. It is two steps on the platform,
// like a rotation or a disconnection: a prepare that resolves and stores a
// plan with a digest and a ten-minute expiry and changes nothing, and a
// confirm that carries that digest and is the only effect, one write to the
// service's stack whose deploy applies the change. Confirming again with the
// same digest answers the reconfiguration as it is and writes nothing.
//
// Every statement in a plan (its effects, a capacity reason) is the
// platform's own sentence, and a refusal is the platform's error text: the
// CLI prints them as sent. Enumerations (state, capacity state, a
// parameter's type and context) are plain strings, so a value a newer
// platform adds decodes and prints as sent.

// The states ServiceReconfiguration.State takes.
const (
	ServiceReconfigurationPending   = "pending"
	ServiceReconfigurationExpired   = "expired"
	ServiceReconfigurationConfirmed = "confirmed"
)

// ServiceReconfigurationRequest is what a person states when preparing a
// reconfiguration: the generation of the service they read, and the new value
// of each size setting, each of the engine's own settings and each PostgreSQL
// server parameter they change. A setting or parameter left out keeps its
// value. A nil setting is sent as null: it returns to the default of the
// version the service runs. A nil PostgreSQL parameter value is sent as null
// too: the service stops setting it, so PostgreSQL's default applies again.
// The platform requires at least one of the three maps.
type ServiceReconfigurationRequest struct {
	ExpectedGeneration   int64              `json:"expected_generation"`
	Parameters           map[string]int64   `json:"parameters,omitempty"`
	Settings             map[string]*string `json:"settings,omitempty"`
	PostgreSQLParameters map[string]*string `json:"postgresql_parameters,omitempty"`
}

// ServiceReconfigurationChange is one size setting that moves.
type ServiceReconfigurationChange struct {
	Parameter string `json:"parameter" yaml:"parameter"`
	From      int64  `json:"from" yaml:"from"`
	To        int64  `json:"to" yaml:"to"`
	Unit      string `json:"unit" yaml:"unit"`
}

// ServiceReconfigurationVariable is one stack variable the confirmation sets.
// From is nil when the stack holds no value for it.
type ServiceReconfigurationVariable struct {
	Name string  `json:"name" yaml:"name"`
	From *string `json:"from" yaml:"from"`
	To   string  `json:"to" yaml:"to"`
}

// ServiceSettingChange is one of the engine's own settings that moves.
type ServiceSettingChange struct {
	Name string `json:"name" yaml:"name"`
	// EngineName is what the engine's own documentation calls the setting.
	EngineName string `json:"engine_name" yaml:"engine_name"`
	Title      string `json:"title" yaml:"title"`
	From       string `json:"from" yaml:"from"`
	To         string `json:"to" yaml:"to"`
	// ToDefault: To is the default of the version the service runs.
	ToDefault bool `json:"to_default" yaml:"to_default"`
}

// ServiceSettingsChange is what a reconfiguration changes of the engine's own
// settings. Current and Target hold every setting the service can change.
// Changing any of them restarts each of the service's pods once.
type ServiceSettingsChange struct {
	Current map[string]string      `json:"current" yaml:"current"`
	Target  map[string]string      `json:"target" yaml:"target"`
	Changes []ServiceSettingChange `json:"changes" yaml:"changes"`
}

// ServicePostgreSQLParameterChange is one PostgreSQL server parameter that
// moves. From and To are nil where the service runs the default.
type ServicePostgreSQLParameterChange struct {
	Name    string  `json:"name" yaml:"name"`
	From    *string `json:"from" yaml:"from"`
	To      *string `json:"to" yaml:"to"`
	Default string  `json:"default" yaml:"default"`
	// Restart: PostgreSQL reads the parameter only when it starts, so the
	// change restarts the instances.
	Restart bool `json:"restart" yaml:"restart"`
}

// ServicePostgreSQLLibrary is a library PostgreSQL loads (or stops loading)
// because a parameter named after it is set. IsExtension: CloudNativePG also
// creates the extension of the same name in every database while the library
// is loaded, and drops it after.
type ServicePostgreSQLLibrary struct {
	Name        string `json:"name" yaml:"name"`
	IsExtension bool   `json:"is_extension" yaml:"is_extension"`
}

// ServicePostgreSQLParametersChange is what a reconfiguration changes of the
// server parameters a PostgreSQL service sets, as the catalogue of the
// PostgreSQL major version it runs checked it. Every value is the canonical
// form PostgreSQL writes (16MB, not 16384kB).
type ServicePostgreSQLParametersChange struct {
	PostgreSQLMajor int64                              `json:"postgresql_major" yaml:"postgresql_major"`
	Current         map[string]string                  `json:"current" yaml:"current"`
	Target          map[string]string                  `json:"target" yaml:"target"`
	Changes         []ServicePostgreSQLParameterChange `json:"changes" yaml:"changes"`
	// Restart: the change restarts the instances, for a parameter PostgreSQL
	// reads only at start or a library it loads or unloads; otherwise
	// PostgreSQL reloads its configuration and no instance restarts.
	Restart  bool                       `json:"restart" yaml:"restart"`
	Loaded   []ServicePostgreSQLLibrary `json:"loaded" yaml:"loaded"`
	Unloaded []ServicePostgreSQLLibrary `json:"unloaded" yaml:"unloaded"`
	// SharedMemoryFromMiB and SharedMemoryToMiB estimate the shared memory
	// PostgreSQL reserves at start with the current and the target
	// parameters.
	SharedMemoryFromMiB int64 `json:"shared_memory_from_mib" yaml:"shared_memory_from_mib"`
	SharedMemoryToMiB   int64 `json:"shared_memory_to_mib" yaml:"shared_memory_to_mib"`
	// WorkingMemoryMiB is, when max_connections connections each using
	// work_mem once could outgrow the memory left beside the shared memory,
	// that total; 0 otherwise.
	WorkingMemoryMiB int64 `json:"working_memory_mib" yaml:"working_memory_mib"`
}

// ServiceReconfigurationPlan is the reviewed statement of what a
// reconfiguration changes and what that does to the running service. Every
// field is resolved by the platform, and the digest covers all of it.
type ServiceReconfigurationPlan struct {
	SchemaVersion   int    `json:"schema_version" yaml:"schema_version"`
	InstanceID      string `json:"instance_id" yaml:"instance_id"`
	OrganisationID  string `json:"organisation_id" yaml:"organisation_id"`
	ActorID         string `json:"actor_id" yaml:"actor_id"`
	Name            string `json:"name" yaml:"name"`
	ClusterID       string `json:"cluster_id" yaml:"cluster_id"`
	Generation      int64  `json:"generation" yaml:"generation"`
	StackResourceID string `json:"stack_resource_id" yaml:"stack_resource_id"`
	StackName       string `json:"stack_name" yaml:"stack_name"`
	// Current is what the service runs with now, Target what it runs with
	// once confirmed, by size setting.
	Current map[string]int64               `json:"current" yaml:"current"`
	Target  map[string]int64               `json:"target" yaml:"target"`
	Changes []ServiceReconfigurationChange `json:"changes" yaml:"changes"`
	// Settings is nil unless the reconfiguration changes the engine's own
	// settings.
	Settings *ServiceSettingsChange `json:"settings,omitempty" yaml:"settings,omitempty"`
	// PostgreSQL is nil unless the reconfiguration changes a PostgreSQL
	// service's server parameters.
	PostgreSQL *ServicePostgreSQLParametersChange `json:"postgresql,omitempty" yaml:"postgresql,omitempty"`
	Variables  []ServiceReconfigurationVariable   `json:"variables" yaml:"variables"`
	// StorageClasses are the StorageClasses of the service's volume claims
	// when the storage grows, each allowing volume expansion.
	StorageClasses []string `json:"storage_classes" yaml:"storage_classes"`
	// Effects say in the platform's words what happens to the running
	// service.
	Effects   []string `json:"effects" yaml:"effects"`
	ExpiresAt string   `json:"expires_at" yaml:"expires_at"`
}

// ServiceReconfiguration is one reconfiguration as its preparing person sees
// it. OperationID is the operation the confirmation's stack write started:
// nil before confirmation, and after one that started none (the platform
// applies the change once the cluster can take an operation). Capacity is the
// playground quota assessment made when it was prepared or confirmed; nil on
// a read and from a platform that does not send it.
type ServiceReconfiguration struct {
	ID          string                     `json:"id" yaml:"id"`
	InstanceID  string                     `json:"instance_id" yaml:"instance_id"`
	Plan        ServiceReconfigurationPlan `json:"plan" yaml:"plan"`
	Digest      string                     `json:"digest" yaml:"digest"`
	State       string                     `json:"state" yaml:"state"`
	CreatedAt   string                     `json:"created_at" yaml:"created_at"`
	ExpiresAt   string                     `json:"expires_at" yaml:"expires_at"`
	ConfirmedAt *string                    `json:"confirmed_at" yaml:"confirmed_at"`
	OperationID *string                    `json:"operation_id" yaml:"operation_id"`
	Capacity    *ServiceCapacity           `json:"capacity" yaml:"capacity"`
}

// The kinds ServiceSetting.Kind takes.
const (
	ServiceSettingChoice = "choice"
	ServiceSettingNumber = "number"
	ServiceSettingText   = "text"
)

// ServiceSetting is one of the engine's own settings a managed service can
// change, with the value it runs with.
type ServiceSetting struct {
	Name string `json:"name" yaml:"name"`
	// EngineName is what the engine's own documentation calls the setting.
	EngineName  string `json:"engine_name" yaml:"engine_name"`
	Title       string `json:"title" yaml:"title"`
	Description string `json:"description" yaml:"description"`
	// Kind is choice (one of Options), number (between Minimum and Maximum,
	// in Unit) or text (what Pattern matches).
	Kind    string `json:"kind" yaml:"kind"`
	Value   string `json:"value" yaml:"value"`
	Default string `json:"default" yaml:"default"`
	// IsDefault: the service runs the setting at its default.
	IsDefault bool                   `json:"is_default" yaml:"is_default"`
	Options   []ServiceSettingOption `json:"options" yaml:"options"`
	Minimum   *int64                 `json:"minimum" yaml:"minimum"`
	Maximum   *int64                 `json:"maximum" yaml:"maximum"`
	Unit      string                 `json:"unit" yaml:"unit"`
	Pattern   *string                `json:"pattern" yaml:"pattern"`
}

// ServiceSettingOption is one value a choice takes.
type ServiceSettingOption struct {
	Value       string `json:"value" yaml:"value"`
	Title       string `json:"title" yaml:"title"`
	Description string `json:"description" yaml:"description"`
}

// ServiceSettings is every setting of its own engine a managed service can
// change. Changeable is false, with UnchangeableReason, when Ankra offers no
// settings for the engine or the version the service runs has none yet;
// NeedsNewerVersion says it is the second, so an upgrade brings them.
type ServiceSettings struct {
	InstanceID         string           `json:"instance_id" yaml:"instance_id"`
	Name               string           `json:"name" yaml:"name"`
	Engine             string           `json:"engine" yaml:"engine"`
	Generation         int64            `json:"generation" yaml:"generation"`
	Changeable         bool             `json:"changeable" yaml:"changeable"`
	UnchangeableReason string           `json:"unchangeable_reason,omitempty" yaml:"unchangeable_reason,omitempty"`
	NeedsNewerVersion  bool             `json:"needs_newer_version" yaml:"needs_newer_version"`
	Settings           []ServiceSetting `json:"settings" yaml:"settings"`
}

// ServicePostgreSQLParameter is one server parameter a PostgreSQL service may
// set, as the catalogue of the PostgreSQL major version it runs describes it,
// with the value the service sets.
type ServicePostgreSQLParameter struct {
	Name  string `json:"name" yaml:"name"`
	Group string `json:"group" yaml:"group"`
	// Type is integer, real, boolean, enum or list (comma-separated values,
	// each optionally prefixed with - to exclude it).
	Type string `json:"type" yaml:"type"`
	// Unit is the unit a bare number is read in; empty when it has none.
	Unit string `json:"unit,omitempty" yaml:"unit,omitempty"`
	// Minimum and Maximum are empty on a side the parameter has no bound on.
	Minimum string   `json:"minimum,omitempty" yaml:"minimum,omitempty"`
	Maximum string   `json:"maximum,omitempty" yaml:"maximum,omitempty"`
	Values  []string `json:"values,omitempty" yaml:"values,omitempty"`
	Default string   `json:"default" yaml:"default"`
	// Restart: changing the parameter restarts the instances.
	Restart bool `json:"restart" yaml:"restart"`
	// Context is when PostgreSQL reads it (pg_settings.context): postmaster
	// at start, sighup on a reload, backend and superuser-backend when a
	// connection opens, superuser and user also per role or database.
	Context string `json:"context" yaml:"context"`
	// Library is the library PostgreSQL loads while the service sets any of
	// its parameters; empty for a core parameter.
	Library     string `json:"library,omitempty" yaml:"library,omitempty"`
	Description string `json:"description" yaml:"description"`
	Note        string `json:"note,omitempty" yaml:"note,omitempty"`
	// Value is the value the service sets; nil when it runs the default.
	Value *string `json:"value" yaml:"value"`
	// Effective is the value PostgreSQL runs with: the service's, or the
	// default.
	Effective string `json:"effective" yaml:"effective"`
}

// ServicePostgreSQLNotOffered is a parameter a managed service may not set,
// with the platform's reason.
type ServicePostgreSQLNotOffered struct {
	Name   string `json:"name" yaml:"name"`
	Reason string `json:"reason" yaml:"reason"`
}

// ServicePostgreSQLParameters is every server parameter a running PostgreSQL
// service may set, read from the catalogue of the major version it runs.
// Changeable is false, with UnchangeableReason, when no reconfiguration can
// change them. Unlisted are parameters its stack sets outside Services that
// the catalogue does not offer: a reconfiguration can only remove them.
type ServicePostgreSQLParameters struct {
	InstanceID         string                        `json:"instance_id" yaml:"instance_id"`
	Name               string                        `json:"name" yaml:"name"`
	Generation         int64                         `json:"generation" yaml:"generation"`
	PostgreSQLMajor    int64                         `json:"postgresql_major" yaml:"postgresql_major"`
	CatalogueVersion   string                        `json:"catalogue_version" yaml:"catalogue_version"`
	MemoryMiB          int64                         `json:"memory_mib" yaml:"memory_mib"`
	StorageGiB         int64                         `json:"storage_gib" yaml:"storage_gib"`
	SharedMemoryMiB    int64                         `json:"shared_memory_mib" yaml:"shared_memory_mib"`
	Changeable         bool                          `json:"changeable" yaml:"changeable"`
	UnchangeableReason string                        `json:"unchangeable_reason,omitempty" yaml:"unchangeable_reason,omitempty"`
	Parameters         []ServicePostgreSQLParameter  `json:"parameters" yaml:"parameters"`
	Unlisted           map[string]string             `json:"unlisted" yaml:"unlisted"`
	NotOffered         []ServicePostgreSQLNotOffered `json:"not_offered" yaml:"not_offered"`
}

// PrepareServiceReconfiguration prepares a reconfiguration review of a
// service. Nothing changes; the review is open for ten minutes.
func (c *Client) PrepareServiceReconfiguration(ctx context.Context, instanceID string, request ServiceReconfigurationRequest) (*ServiceReconfiguration, error) {
	if request.ExpectedGeneration < 1 {
		return nil, errors.New("reconfiguring a service needs the service generation that was read (1 or higher)")
	}
	if len(request.Parameters) == 0 && len(request.Settings) == 0 && len(request.PostgreSQLParameters) == 0 {
		return nil, errors.New("reconfiguring a service needs at least one size setting, engine setting or PostgreSQL parameter to change")
	}
	var reconfiguration ServiceReconfiguration
	address := c.servicesURL("/api/v1/org/service-admission/instances/%s/reconfigurations", nil, instanceID)
	if requestError := c.sendJSONContext(ctx, http.MethodPost, address, request, &reconfiguration); requestError != nil {
		return nil, requestError
	}
	return &reconfiguration, nil
}

// ConfirmServiceReconfiguration confirms a reconfiguration review by the
// digest the person reviewed. The first confirmation is the call that changes
// the service; one repeated with the same digest answers the reconfiguration
// as it is and writes nothing. The confirmation writes the service's stack,
// a git commit and push on the request path, so it rides the slow-write
// client and is bounded by ctx rather than the shared response-header
// timeout.
func (c *Client) ConfirmServiceReconfiguration(ctx context.Context, instanceID string, reconfigurationID string, digest string) (*ServiceReconfiguration, error) {
	if digest == "" {
		return nil, errors.New("confirming a reconfiguration needs the digest that was reviewed")
	}
	var reconfiguration ServiceReconfiguration
	address := c.servicesURL("/api/v1/org/service-admission/instances/%s/reconfigurations/%s/confirm", nil, instanceID, reconfigurationID)
	if requestError := c.sendJSONSlow(ctx, http.MethodPost, address, serviceConfirmRequest{Digest: digest}, &reconfiguration); requestError != nil {
		return nil, requestError
	}
	return &reconfiguration, nil
}

// GetServiceSettings reads every setting of its own engine a managed service
// can change, with the value it runs with. Nothing changes.
func (c *Client) GetServiceSettings(ctx context.Context, instanceID string) (*ServiceSettings, error) {
	var settings ServiceSettings
	address := c.servicesURL("/api/v1/org/service-admission/instances/%s/settings", nil, instanceID)
	if requestError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &settings); requestError != nil {
		return nil, requestError
	}
	return &settings, nil
}

// GetServicePostgreSQLParameters reads every server parameter a running
// PostgreSQL service may set, with the value it sets.
func (c *Client) GetServicePostgreSQLParameters(ctx context.Context, instanceID string) (*ServicePostgreSQLParameters, error) {
	var parameters ServicePostgreSQLParameters
	address := c.servicesURL("/api/v1/org/service-admission/instances/%s/postgresql-parameters", nil, instanceID)
	if requestError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &parameters); requestError != nil {
		return nil, requestError
	}
	return &parameters, nil
}
