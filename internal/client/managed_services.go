package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// Managed services ("Services"): reviewed, health-checked platform services
// (PostgreSQL, Valkey, OpenSearch, ...) that run on a customer's cluster.
//
// The platform splits them across two route families, both bearer twins of
// the portal's routes:
//
//   - /api/v1/org/service-packages: the catalogue of immutable package
//     versions an organisation may set up.
//   - /api/v1/org/service-admission: cluster placement policies, consumer
//     bindings, the actor-bound setup reviews, the durable instance inventory,
//     the reviewed retirements that remove an instance and the reviewed
//     disconnections that take one application off it
//     (managed_service_disconnections.go).
//
// Setting a service up, retiring one and disconnecting an application from
// one are all two steps on the platform:
// a prepare that stores a plan with a digest and changes nothing, and a
// confirm that carries that digest and is the only effect. The client
// mirrors that split one method per route; it never confirms on its own.
//
// Nothing here carries credential values. An instance's connection names the
// Secret holding the generated credentials and its key names only.

// ServicePageOptions pages a keyset listing: Limit is 1-50 (0 leaves the
// server default of 25), After the previous page's next_cursor.
type ServicePageOptions struct {
	Limit int
	After string
}

func (options ServicePageOptions) query() url.Values {
	values := url.Values{}
	if options.Limit > 0 {
		values.Set("limit", strconv.Itoa(options.Limit))
	}
	if options.After != "" {
		values.Set("after", options.After)
	}
	return values
}

// ServiceInstanceListOptions pages the instance inventory and narrows it
// with the platform's own filters (cluster#4053): ApplicationID keeps the
// instances whose reviewed plan names a consumer of that application,
// ClusterID the instances running on that cluster, State the instances in
// one lifecycle state. An empty filter is not sent.
type ServiceInstanceListOptions struct {
	ServicePageOptions
	ApplicationID string
	ClusterID     string
	State         string
}

func (options ServiceInstanceListOptions) query() url.Values {
	values := options.ServicePageOptions.query()
	if options.ApplicationID != "" {
		values.Set("application_id", options.ApplicationID)
	}
	if options.ClusterID != "" {
		values.Set("cluster_id", options.ClusterID)
	}
	if options.State != "" {
		values.Set("state", options.State)
	}
	return values
}

// ServicePackageSummary is one immutable package version in the catalogue.
// Being listed is not being deployable: setup re-checks access and the
// pinned profile when a review is prepared.
type ServicePackageSummary struct {
	ID          string `json:"id" yaml:"id"`
	PublisherID string `json:"publisher_id" yaml:"publisher_id"`
	Name        string `json:"name" yaml:"name"`
	Version     string `json:"version" yaml:"version"`
	Capability  string `json:"capability" yaml:"capability"`
	Digest      string `json:"digest" yaml:"digest"`
	// FirstParty marks a version Ankra publishes itself, readable by every
	// organisation the rollout admits without a share.
	FirstParty bool `json:"first_party" yaml:"first_party"`
	// Label is the label Ankra shows beside one of its own packages (Beta)
	// and what it means for that package. It is nil when the package carries
	// none, and also from a platform that does not send labels yet, so nil
	// never says a package is not Beta.
	Label     *ServicePackageLabel `json:"label,omitempty" yaml:"label,omitempty"`
	CreatedAt string               `json:"created_at" yaml:"created_at"`
}

// ServicePackageLabel is a label shown beside a package's name and the
// sentence that says what it means for that package.
type ServicePackageLabel struct {
	// Name is the label's stable identifier: beta.
	Name string `json:"name" yaml:"name"`
	// Text is how the label reads beside the name: Beta.
	Text string `json:"text" yaml:"text"`
	// Meaning is what the label means for this package.
	Meaning string `json:"meaning" yaml:"meaning"`
}

// ServicePackagePage is one page of the catalogue.
type ServicePackagePage struct {
	Items      []ServicePackageSummary `json:"items" yaml:"items"`
	NextCursor *string                 `json:"next_cursor" yaml:"next_cursor"`
}

// ServiceProfileReference pins the stack profile version a mode deploys.
type ServiceProfileReference struct {
	ID        string `json:"id" yaml:"id"`
	VersionID string `json:"version_id" yaml:"version_id"`
	Digest    string `json:"digest" yaml:"digest"`
}

// ServicePackageParameter is a bounded integer setting a review may choose.
type ServicePackageParameter struct {
	Name    string `json:"name" yaml:"name"`
	Minimum int64  `json:"minimum" yaml:"minimum"`
	Maximum int64  `json:"maximum" yaml:"maximum"`
	Default int64  `json:"default" yaml:"default"`
	Unit    string `json:"unit" yaml:"unit"`
}

// ServicePackageSecret is a declared secret input: a review supplies a
// credential grant id for it, never a value.
type ServicePackageSecret struct {
	Name  string   `json:"name" yaml:"name"`
	Modes []string `json:"modes" yaml:"modes"`
}

// ServicePackageOutput is what the service publishes to its consumers.
type ServicePackageOutput struct {
	Name string `json:"name" yaml:"name"`
	Kind string `json:"kind" yaml:"kind"`
}

// ServicePackageLifecycle names the registered adapters a package uses.
type ServicePackageLifecycle struct {
	Verify   string `json:"verify" yaml:"verify"`
	Upgrade  string `json:"upgrade" yaml:"upgrade"`
	Recovery string `json:"recovery" yaml:"recovery"`
	Delete   string `json:"delete" yaml:"delete"`
}

// ServicePackageContract is a package version's immutable contract. Profiles
// is keyed by operating mode (hosted, customer, existing); a mode missing
// from it is one the package does not offer.
type ServicePackageContract struct {
	SchemaVersion int                                `json:"schema_version" yaml:"schema_version"`
	Name          string                             `json:"name" yaml:"name"`
	Version       string                             `json:"version" yaml:"version"`
	PublisherID   string                             `json:"publisher_id" yaml:"publisher_id"`
	Capability    string                             `json:"capability" yaml:"capability"`
	Profiles      map[string]ServiceProfileReference `json:"profiles" yaml:"profiles"`
	Parameters    []ServicePackageParameter          `json:"parameters" yaml:"parameters"`
	Secrets       []ServicePackageSecret             `json:"secrets" yaml:"secrets"`
	Outputs       []ServicePackageOutput             `json:"outputs" yaml:"outputs"`
	Lifecycle     ServicePackageLifecycle            `json:"lifecycle" yaml:"lifecycle"`
	// Connection is how consumers reach an instance, declared from schema 2:
	// the wire protocol and where the engine listens and keeps its
	// credentials. Absent from a schema 1 package.
	Connection *ServicePackageConnection `json:"connection,omitempty" yaml:"connection,omitempty"`
}

// ServicePackageConnection is a package's declared connection: the protocol
// its consumers speak, the Services it listens on, its credentials Secret and
// where each of the protocol's connection fields comes from.
type ServicePackageConnection struct {
	Protocol   string                                    `json:"protocol" yaml:"protocol"`
	Endpoints  []ServicePackageConnectionEndpoint        `json:"endpoints" yaml:"endpoints"`
	SecretName string                                    `json:"secret_name" yaml:"secret_name"`
	SecretKeys []string                                  `json:"secret_keys" yaml:"secret_keys"`
	Fields     map[string]ServicePackageConnectionSource `json:"fields" yaml:"fields"`
}

// ServicePackageConnectionEndpoint is one Service of the engine. The first is
// the primary: the one consumers are pointed at and the canary dials.
type ServicePackageConnectionEndpoint struct {
	Name    string `json:"name" yaml:"name"`
	Scheme  string `json:"scheme" yaml:"scheme"`
	Service string `json:"service" yaml:"service"`
	Port    int    `json:"port" yaml:"port"`
}

// ServicePackageConnectionSource is where one connection field comes from:
// kind secret_key (Value is the Secret key), literal (Value is the value),
// primary_host or primary_address (no Value).
type ServicePackageConnectionSource struct {
	Kind  string `json:"kind" yaml:"kind"`
	Value string `json:"value" yaml:"value"`
}

// ServiceProfilePin is the exact profile version a package pins: its ids and
// content digest, and the organisation that owns it (the package's
// publisher).
type ServiceProfilePin struct {
	Profile        ServiceProfileReference `json:"profile" yaml:"profile"`
	OrganisationID string                  `json:"organisation_id" yaml:"organisation_id"`
}

// ServicePackageDetail is one package version with its contract.
type ServicePackageDetail struct {
	ServicePackageSummary `yaml:",inline"`
	Contract              ServicePackageContract `json:"contract" yaml:"contract"`
}

// ServiceClusterPolicy is the organisation's declaration of where a cluster
// is and which data boundary it serves. It is a declaration, not verified
// location evidence, and setup refuses a cluster without one.
type ServiceClusterPolicy struct {
	ClusterID    string `json:"cluster_id" yaml:"cluster_id"`
	Region       string `json:"region" yaml:"region"`
	DataBoundary string `json:"data_boundary" yaml:"data_boundary"`
	LocalOnly    bool   `json:"local_only" yaml:"local_only"`
	Revision     int64  `json:"revision" yaml:"revision"`
	Source       string `json:"source" yaml:"source"`
	UpdatedAt    string `json:"updated_at" yaml:"updated_at"`
}

// ServiceClusterPolicyRequest declares or replaces a cluster's policy.
// ExpectedRevision 0 creates; replacing one names the revision reviewed.
type ServiceClusterPolicyRequest struct {
	ExpectedRevision int64  `json:"expected_revision"`
	Region           string `json:"region"`
	DataBoundary     string `json:"data_boundary"`
	LocalOnly        bool   `json:"local_only"`
}

// ServiceConsumerBinding is a stored binding of an application namespace as
// a service consumer, as last saved.
type ServiceConsumerBinding struct {
	ID            string `json:"id" yaml:"id"`
	ApplicationID string `json:"application_id" yaml:"application_id"`
	ClusterID     string `json:"cluster_id" yaml:"cluster_id"`
	Namespace     string `json:"namespace" yaml:"namespace"`
	AllowPlanned  bool   `json:"allow_planned" yaml:"allow_planned"`
	LocalOnly     bool   `json:"local_only" yaml:"local_only"`
	Revision      int64  `json:"revision" yaml:"revision"`
	UpdatedAt     string `json:"updated_at" yaml:"updated_at"`
}

// ServiceConsumerPage is one page of an application's consumer bindings. A
// page may hold fewer rows than its limit, or none, while NextCursor is set.
type ServiceConsumerPage struct {
	Items      []ServiceConsumerBinding `json:"items" yaml:"items"`
	NextCursor *string                  `json:"next_cursor" yaml:"next_cursor"`
}

// ServiceConsumerRequest binds an application namespace as a consumer.
// ExpectedRevision 0 creates; updating one names its current revision.
type ServiceConsumerRequest struct {
	ApplicationID    string `json:"application_id"`
	ClusterID        string `json:"cluster_id"`
	Namespace        string `json:"namespace"`
	AllowPlanned     bool   `json:"allow_planned"`
	LocalOnly        bool   `json:"local_only"`
	ExpectedRevision int64  `json:"expected_revision"`
}

// ServiceConsumer is a binding resolved against the cluster policy and the
// application's installation. InstallationID is null for a planned binding.
type ServiceConsumer struct {
	ID              string  `json:"id" yaml:"id"`
	ApplicationID   string  `json:"application_id" yaml:"application_id"`
	OrganisationID  string  `json:"organisation_id" yaml:"organisation_id"`
	ClusterID       string  `json:"cluster_id" yaml:"cluster_id"`
	Namespace       string  `json:"namespace" yaml:"namespace"`
	Region          string  `json:"region" yaml:"region"`
	DataBoundary    string  `json:"data_boundary" yaml:"data_boundary"`
	PolicyRevision  int64   `json:"policy_revision" yaml:"policy_revision"`
	BindingRevision int64   `json:"binding_revision" yaml:"binding_revision"`
	BindingKind     string  `json:"binding_kind" yaml:"binding_kind"`
	InstallationID  *string `json:"installation_id" yaml:"installation_id"`
	LocalOnly       bool    `json:"local_only" yaml:"local_only"`
}

// ServiceReviewRequest is what a setup review is prepared from. Every field
// down to SecretReferences is required by the platform: Parameters and
// SecretReferences are sent as empty objects, never null. The fields after
// it are optional and left out of the request when empty, so a setup that
// names none of them sends what it sent before they existed.
type ServiceReviewRequest struct {
	PackageVersionID string            `json:"package_version_id"`
	Name             string            `json:"name"`
	Mode             string            `json:"mode"`
	Region           string            `json:"region"`
	DataBoundary     string            `json:"data_boundary"`
	ClusterID        string            `json:"cluster_id"`
	ConsumerIDs      []string          `json:"consumer_ids"`
	Parameters       map[string]int64  `json:"parameters"`
	SecretReferences map[string]string `json:"secret_references"`
	// SourceInstanceID creates the service from the archive of that
	// PostgreSQL service instead of empty. SourceMoment, in RFC 3339,
	// restores to that moment; without it the newest point its backups reach.
	SourceInstanceID string `json:"source_instance_id,omitempty"`
	SourceMoment     string `json:"source_moment,omitempty"`
	// BackupVault names the backup vault the service is backed up into, by
	// its name. Left out, the platform uses the organisation's single
	// verified vault, or, with a source, the vault that holds its backups.
	BackupVault string `json:"backup_vault,omitempty"`
}

// ServiceInstanceConsumerRequest connects one bound application environment
// to a running service, at the generation of the service the caller read.
type ServiceInstanceConsumerRequest struct {
	ConsumerID         string `json:"consumer_id"`
	ExpectedGeneration int64  `json:"expected_generation"`
	// Credential is the credential the application connects with:
	// ServiceCredentialOwner or ServiceCredentialSharedRole. Empty leaves the
	// choice to the platform, which gives a database role of the
	// application's own where the service can carry one and the service's
	// owner credential where it cannot; the answer's consumer says which.
	Credential string `json:"credential,omitempty"`
	// Account is where the application's NATS user lives: ServiceAccountShared
	// or ServiceAccountOwn. Empty is shared for an application that is not
	// connected yet, and leaves a connected one where it is. Only a NATS
	// service on package 1.4.0 or later takes it.
	Account string `json:"account,omitempty"`
	// ManagesStreams says whether the application's NATS user may update,
	// delete and purge streams. Nil is true for an application that is not
	// connected yet, and leaves a connected one as it is. Only a NATS service
	// on package 1.4.0 or later takes it.
	ManagesStreams *bool `json:"manages_streams,omitempty"`
}

// The accounts a NATS consumer's user can live in, as a connect asks for them.
const (
	// ServiceAccountShared is the account every application of the service
	// shares: they exchange messages and reach each other's streams.
	ServiceAccountShared = "shared"
	// ServiceAccountOwn is an account of the application's own, whose subjects
	// and streams no other application reaches.
	ServiceAccountOwn = "own"
)

// The credentials a consumer connects with, as ServiceConsumerCredential.Mode
// answers them and a connect asks for the first two.
const (
	// ServiceCredentialOwner is the service's owner credential, shared by
	// every application on it: disconnecting one cannot revoke it.
	ServiceCredentialOwner = "owner"
	// ServiceCredentialSharedRole is a database role of the application's
	// own that acts as the database owner in the shared database:
	// disconnecting the application stops it logging in and removes it.
	ServiceCredentialSharedRole = "shared_role"
	// ServiceCredentialUnknown says the platform could not read which
	// credential the consumer connects with; it is not an answer either way.
	ServiceCredentialUnknown = "unknown"
)

// ServiceConsumerCredential is the credential one consumer of a PostgreSQL or
// object storage service connects with, as the platform recorded it: names,
// never a value. Mode is one of the ServiceCredential values or
// own_database, kept as the platform sent it so a mode added later decodes
// and prints as is. State says how far a login of its own is: provisioning
// (being created; nothing delivers it yet), ready or revoking. Description
// says in the platform's words what the credential means for the
// application, and Waiting what a login still being created waits for.
type ServiceConsumerCredential struct {
	Mode        string `json:"mode" yaml:"mode"`
	State       string `json:"state,omitempty" yaml:"state,omitempty"`
	RoleName    string `json:"role_name,omitempty" yaml:"role_name,omitempty"`
	SecretName  string `json:"secret_name,omitempty" yaml:"secret_name,omitempty"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
	Waiting     string `json:"waiting,omitempty" yaml:"waiting,omitempty"`
}

// ServiceReview is a stored setup review: the server-resolved plan exactly
// as its digest was taken, and once confirmed the execution receipt. The
// plan is kept as the platform sent it, so the document shown is the one the
// digest covers; it never carries credential values.
type ServiceReview struct {
	ID               string         `json:"id" yaml:"id"`
	PackageVersionID string         `json:"package_version_id" yaml:"package_version_id"`
	Plan             map[string]any `json:"plan" yaml:"plan"`
	Digest           string         `json:"digest" yaml:"digest"`
	CreatedAt        string         `json:"created_at" yaml:"created_at"`
	ExecutionID      *string        `json:"execution_id" yaml:"execution_id"`
	ConfirmedAt      *string        `json:"confirmed_at" yaml:"confirmed_at"`
	// Capacity is whether the service cluster can admit the service, as the
	// prepare or confirm assessed it. Nil on a platform that predates the
	// assessment, and on a confirm that answered an existing receipt.
	Capacity *ServiceCapacity `json:"capacity" yaml:"capacity"`
}

// ServiceCapacity is the platform's capacity verdict for a setup: "fits",
// "short" (the review is refused, with this reason), "unknown" (the estimate
// could not be completed, so the install may still hit the cluster's quota)
// or "unchecked" (the platform sets no quota for this cluster). Only
// playgrounds are checked. The figures are null when the decision did not
// reach them.
type ServiceCapacity struct {
	State     string                    `json:"state" yaml:"state"`
	Reason    string                    `json:"reason" yaml:"reason"`
	PlanID    string                    `json:"plan_id" yaml:"plan_id"`
	Quota     *ServiceCapacityResources `json:"quota" yaml:"quota"`
	Committed *ServiceCapacityResources `json:"committed" yaml:"committed"`
	Transient *ServiceCapacityResources `json:"transient" yaml:"transient"`
	Required  *ServiceCapacityResources `json:"required" yaml:"required"`
}

// ServiceCapacityResources are the CPU and memory figures a capacity verdict
// was made from.
type ServiceCapacityResources struct {
	LimitsCPUMillicores   int64 `json:"limits_cpu_millicores" yaml:"limits_cpu_millicores"`
	LimitsMemoryMiB       int64 `json:"limits_memory_mib" yaml:"limits_memory_mib"`
	RequestsCPUMillicores int64 `json:"requests_cpu_millicores" yaml:"requests_cpu_millicores"`
	RequestsMemoryMiB     int64 `json:"requests_memory_mib" yaml:"requests_memory_mib"`
}

// ServiceDestination is a requested consumer destination: reviewed intent,
// not proof of a live connection.
type ServiceDestination struct {
	ApplicationID string `json:"application_id" yaml:"application_id"`
	ClusterID     string `json:"cluster_id" yaml:"cluster_id"`
	Namespace     string `json:"namespace" yaml:"namespace"`
}

// ServiceReviewSummary is the history projection of a review: the
// selection, destinations, digest and state, never secret references.
// State pending only means the ten-minute window has not passed.
type ServiceReviewSummary struct {
	ID               string               `json:"id" yaml:"id"`
	PackageVersionID string               `json:"package_version_id" yaml:"package_version_id"`
	ClusterID        string               `json:"cluster_id" yaml:"cluster_id"`
	Name             string               `json:"name" yaml:"name"`
	Region           string               `json:"region" yaml:"region"`
	DataBoundary     string               `json:"data_boundary" yaml:"data_boundary"`
	Digest           string               `json:"digest" yaml:"digest"`
	Mode             string               `json:"mode" yaml:"mode"`
	Parameters       map[string]int64     `json:"parameters" yaml:"parameters"`
	SecretInputs     []string             `json:"secret_inputs" yaml:"secret_inputs"`
	Destinations     []ServiceDestination `json:"destinations" yaml:"destinations"`
	State            string               `json:"state" yaml:"state"`
	CreatedAt        string               `json:"created_at" yaml:"created_at"`
	ExpiresAt        string               `json:"expires_at" yaml:"expires_at"`
	ExecutionID      *string              `json:"execution_id" yaml:"execution_id"`
	ConfirmedAt      *string              `json:"confirmed_at" yaml:"confirmed_at"`
	// Source is the service this one is created from. Absent for a service
	// that starts empty, and on a platform that does not report it.
	Source *ServiceReviewSource `json:"source,omitempty" yaml:"source,omitempty"`
	// BackupVault is the backup vault the reviewed plan names. Absent when
	// the plan names none, and on a platform that does not report it.
	BackupVault *ServiceReviewBackupVault `json:"backup_vault,omitempty" yaml:"backup_vault,omitempty"`
	// Backups is what the reviewed plan says the install does about the
	// service's backups. Absent when the plan says nothing: a package that
	// keeps no backups, an organisation whose backups are not enabled, and
	// a platform that does not report it.
	Backups *ServiceReviewBackups `json:"backups,omitempty" yaml:"backups,omitempty"`
	// PublicHostnames is what the reviewed setup publishes on the internet.
	// Absent when the plan publishes nothing, and on a platform that does
	// not report it.
	PublicHostnames *ServiceReviewPublicHostnames `json:"public_hostnames,omitempty" yaml:"public_hostnames,omitempty"`
}

// The states a reviewed plan gives a service's backups.
const (
	// ServiceBackupsOn: the service is backed up into the plan's vault.
	ServiceBackupsOn = "backed_up"
	// ServiceBackupsOff: the service is set up without backups.
	ServiceBackupsOff = "not_backed_up"
)

// ServiceReviewBackups is what a reviewed setup does about the service's
// backups: backed up into Vault, or not backed up for Reason (no_vault,
// many_vaults or playground), and the sentence the platform asks the person
// to approve. The platform decides it; the CLI only shows it.
type ServiceReviewBackups struct {
	State     string `json:"state" yaml:"state"`
	Reason    string `json:"reason,omitempty" yaml:"reason,omitempty"`
	Vault     string `json:"vault,omitempty" yaml:"vault,omitempty"`
	Statement string `json:"statement" yaml:"statement"`
}

// ServiceReviewPublicHostnames is every name a reviewed setup publishes on the
// internet, and the sentence the platform asks the person to approve.
type ServiceReviewPublicHostnames struct {
	Hostnames []string `json:"hostnames" yaml:"hostnames"`
	Statement string   `json:"statement" yaml:"statement"`
}

// ServiceReviewBackupVault is the backup vault a reviewed setup is backed up
// into: its name, and the sentence the platform asks the person to approve.
type ServiceReviewBackupVault struct {
	Name      string `json:"name" yaml:"name"`
	Statement string `json:"statement" yaml:"statement"`
}

// ServiceReviewSource is the service a reviewed setup is created from: which
// one, as of which moment in RFC 3339 (nil for the newest point its backups
// reach), and the sentence the platform asks the person to approve.
type ServiceReviewSource struct {
	InstanceID   string  `json:"instance_id" yaml:"instance_id"`
	InstanceName string  `json:"instance_name" yaml:"instance_name"`
	Moment       *string `json:"moment,omitempty" yaml:"moment,omitempty"`
	Statement    string  `json:"statement" yaml:"statement"`
}

// ServiceReviewPage is one page of the caller's own reviews, newest first. A
// short or empty page may still carry NextCursor; follow it until null.
type ServiceReviewPage struct {
	Items      []ServiceReviewSummary `json:"items" yaml:"items"`
	NextCursor *string                `json:"next_cursor" yaml:"next_cursor"`
}

// ServiceInstanceConsumer is one of an instance's reviewed consumers: the
// set a retirement names in disconnect_consumer_ids.
type ServiceInstanceConsumer struct {
	ID            string `json:"id" yaml:"id"`
	ApplicationID string `json:"application_id" yaml:"application_id"`
	ClusterID     string `json:"cluster_id" yaml:"cluster_id"`
	Namespace     string `json:"namespace" yaml:"namespace"`
	// Display names and the application environment, as the instance reads
	// answer them (cluster#4053). A retirement plan's consumers carry none
	// of them, so they are left out where the platform sent none rather
	// than shown empty; the ids stay the identity.
	ApplicationName *string                     `json:"application_name,omitempty" yaml:"application_name,omitempty"`
	ClusterName     string                      `json:"cluster_name,omitempty" yaml:"cluster_name,omitempty"`
	Environment     *ServiceConsumerEnvironment `json:"environment,omitempty" yaml:"environment,omitempty"`
	// ConnectionDelivery is how this consumer receives the service's
	// connection (cluster#4539). The instance read answers it for a live
	// service's consumers; a retirement plan, a released service and a
	// platform from before delivery carry none.
	ConnectionDelivery *ServiceConnectionDelivery `json:"connection_delivery,omitempty" yaml:"connection_delivery,omitempty"`
	// Credential is which credential the consumer connects with, for a
	// PostgreSQL or object storage service. Other engines, a retirement plan
	// and a platform from before per-application credentials carry none,
	// which says nothing either way.
	Credential *ServiceConsumerCredential `json:"credential,omitempty" yaml:"credential,omitempty"`
}

// ServiceConnectionDelivery is how one consumer receives the service's
// connection: a Secret the platform writes into the consumer's namespace,
// copied inside the cluster, and the environment variables it carries. State
// is delivered (the Secret is observed there), pending (not delivered yet;
// Pickup says what it waits for), unsupported (the platform does not deliver it, for
// example to another cluster; Reason says why) or unknown (the delivery could
// not be read, which is not an answer that it is missing). Values are never
// carried.
type ServiceConnectionDelivery struct {
	State      string   `json:"state" yaml:"state"`
	SecretName string   `json:"secret_name" yaml:"secret_name"`
	Variables  []string `json:"variables" yaml:"variables"`
	Reason     string   `json:"reason" yaml:"reason"`
	// Pickup says how far a consumer on the service's cluster is from
	// running with the connection (cluster#5248): one of the
	// ServiceConnectionPickup values. It is kept as the platform sent it, so
	// a value added later decodes and prints as is. Empty when the platform
	// did not read it (an unsupported or unknown delivery, observations it
	// could not read, or a platform from before pickup), which never means
	// nothing is needed.
	Pickup string `json:"pickup,omitempty" yaml:"pickup,omitempty"`
	// NameCollisions are the connection's variables that another source of
	// the application's workloads also defines or may define (its own
	// secrets, or an envFrom Secret or ConfigMap its pods read). Ankra does
	// not deliver such a connection outside a deploy. Absent when there are
	// none or the platform could not read them.
	NameCollisions []string `json:"name_collisions,omitempty" yaml:"name_collisions,omitempty"`
}

// The pickup values the platform answers today (cluster openapi.json,
// connection_delivery.pickup). The set may grow: a value not listed here is
// still carried and shown as the platform sent it.
const (
	// ServiceConnectionPickupWaitingForService: the service is being set up
	// or has not generated its credentials; Ankra delivers the connection
	// once it has.
	ServiceConnectionPickupWaitingForService = "waiting_for_service"
	// ServiceConnectionPickupDelivering: no running pod references the
	// connection and Ankra is writing it into the namespace, without a
	// redeploy or restart.
	ServiceConnectionPickupDelivering = "delivering"
	// ServiceConnectionPickupHolderGone: delivery waits for a person to
	// choose which service provides the conventional names.
	ServiceConnectionPickupHolderGone = "holder_gone"
	// ServiceConnectionPickupRedeployNeeded: the Secret is there but no
	// running workload reads it, or Ankra leaves writing it to a deploy.
	// A deploy usually connects the workloads, but not a Job, a CronJob or
	// a workload marked ankra.io/deploy-overrides: none, and not while a
	// name is defined twice; Reason says what is needed.
	ServiceConnectionPickupRedeployNeeded = "redeploy_needed"
	// ServiceConnectionPickupRestartNeeded: running pods started before the
	// Secret existed and lack its variables until they restart; Ankra never
	// restarts them by itself.
	ServiceConnectionPickupRestartNeeded = "restart_needed"
	// ServiceConnectionPickupInUse: every running pod that reads the Secret
	// started after it existed.
	ServiceConnectionPickupInUse = "in_use"
)

// ServiceConsumerEnvironment is the application environment whose
// deployment runs in a consumer's namespace. An instance consumer has none
// while the application is not deployed there yet (a planned binding), or
// when its deployment there is not assigned to an environment.
type ServiceConsumerEnvironment struct {
	ID   string `json:"id" yaml:"id"`
	Name string `json:"name" yaml:"name"`
	Role string `json:"role" yaml:"role"`
}

// ServiceReadinessCheck is the canary evidence behind an instance's
// readiness, folded against the database clock at read time.
type ServiceReadinessCheck struct {
	ObservedAt   string  `json:"observed_at" yaml:"observed_at"`
	ExpiresAt    string  `json:"expires_at" yaml:"expires_at"`
	Reason       string  `json:"reason" yaml:"reason"`
	LastPassedAt *string `json:"last_passed_at" yaml:"last_passed_at"`
}

// ServiceEndpoint is one address the service is reached at in its cluster.
type ServiceEndpoint struct {
	Name    string `json:"name" yaml:"name"`
	Address string `json:"address" yaml:"address"`
}

// ServiceSecretReference names the Secret in the instance namespace that
// holds the generated credentials, and its keys. The values stay in the
// cluster: the platform never returns them, and this type has nowhere to
// hold one.
type ServiceSecretReference struct {
	Name string   `json:"name" yaml:"name"`
	Keys []string `json:"keys" yaml:"keys"`
}

// ServiceConnection is where a first-party engine instance is reached.
type ServiceConnection struct {
	Namespace string                 `json:"namespace" yaml:"namespace"`
	Endpoints []ServiceEndpoint      `json:"endpoints" yaml:"endpoints"`
	Secret    ServiceSecretReference `json:"secret" yaml:"secret"`
}

// ServiceWebAccess is where people open the web application a service runs,
// and the Secret in the service's namespace that holds the login it was set up
// with. A password changed in the application is not written back to it.
type ServiceWebAccess struct {
	URL    string                 `json:"url" yaml:"url"`
	Secret ServiceSecretReference `json:"secret" yaml:"secret"`
	// RestoredFrom names the service this one was created from the backups of,
	// whose accounts and passwords it has. Nil for one that started empty, and
	// from a platform that does not say.
	RestoredFrom *string `json:"restored_from,omitempty" yaml:"restored_from,omitempty"`
}

// ServiceHealth is what the platform last observed of the instance from the
// service cluster's synced state: serving, progressing, degraded or unknown.
type ServiceHealth struct {
	State      string `json:"state" yaml:"state"`
	ObservedAt string `json:"observed_at" yaml:"observed_at"`
	ExpiresAt  string `json:"expires_at" yaml:"expires_at"`
	Reason     string `json:"reason" yaml:"reason"`
}

// ServiceInstanceRetirement is the latest confirmed retirement's progress.
type ServiceInstanceRetirement struct {
	ID          string  `json:"id" yaml:"id"`
	State       string  `json:"state" yaml:"state"`
	Phase       *string `json:"phase" yaml:"phase"`
	ExecutionID string  `json:"execution_id" yaml:"execution_id"`
	RequestedAt string  `json:"requested_at" yaml:"requested_at"`
	SettledAt   *string `json:"settled_at" yaml:"settled_at"`
	Outcome     *string `json:"outcome" yaml:"outcome"`
	Reason      *string `json:"reason" yaml:"reason"`
	// DataDisposal says what became of the service's data once the outcome
	// is retired (cluster ankra-otrxtu.2): complete, data_kept or
	// unconfirmed. Absent on older platforms.
	DataDisposal *string `json:"data_disposal,omitempty" yaml:"data_disposal,omitempty"`
	// KeptData is set when DataDisposal is data_kept or unconfirmed.
	KeptData *ServiceRetirementKeptData `json:"kept_data,omitempty" yaml:"kept_data,omitempty"`
}

// ServiceRetirementRetired is the only outcome that released the service's
// name.
const ServiceRetirementRetired = "retired"

// The values DataDisposal takes beside a retired outcome (cluster
// ankra-otrxtu.2): the data is gone, a volume was observed still holding it,
// or Ankra could not confirm it gone.
const (
	ServiceDataComplete    = "complete"
	ServiceDataKept        = "data_kept"
	ServiceDataUnconfirmed = "unconfirmed"
)

// The outcomes of a retirement that left the service and its name in place.
const (
	ServiceRetirementRemovalFailed   = "removal_failed"
	ServiceRetirementDisposalUnknown = "disposal_unknown"
	ServiceRetirementRefused         = "refused"
	ServiceRetirementInterrupted     = "interrupted"
)

// ServiceRetirementReleasedName reports whether a retirement outcome released
// the service's name, with or without data left behind.
func ServiceRetirementReleasedName(outcome string) bool {
	return outcome == ServiceRetirementRetired
}

// ServiceRetirementKeepsName reports whether a retirement outcome is one the
// platform documents as leaving the service and its name in place. An
// outcome this CLI does not know is neither released nor kept.
func ServiceRetirementKeepsName(outcome string) bool {
	switch outcome {
	case ServiceRetirementRemovalFailed, ServiceRetirementDisposalUnknown, ServiceRetirementRefused, ServiceRetirementInterrupted:
		return true
	}
	return false
}

// ServiceRetirementDataMayRemain reports whether a retirement released the
// name while the service's data may remain. A data disposal this CLI does not
// know is never read as the data being gone; an older platform that sends
// none says nothing either way.
func ServiceRetirementDataMayRemain(outcome string, dataDisposal *string) bool {
	return outcome == ServiceRetirementRetired && dataDisposal != nil && *dataDisposal != ServiceDataComplete
}

// ServiceRetirementKeptData is what a retirement that released the name left
// of the service's data, or could not rule out: the volumes, the cluster they
// are on, the next step in words and the Ankra CLI commands for it.
type ServiceRetirementKeptData struct {
	ClusterID *string `json:"cluster_id" yaml:"cluster_id"`
	Namespace string  `json:"namespace" yaml:"namespace"`
	// ObservedAt is when Ankra read the volumes, once; null when it never
	// did. Everything here is what it saw then.
	ObservedAt         *string                        `json:"observed_at" yaml:"observed_at"`
	RetainedVolumes    []string                       `json:"retained_volumes" yaml:"retained_volumes"`
	UnconfirmedVolumes []string                       `json:"unconfirmed_volumes" yaml:"unconfirmed_volumes"`
	Complete           bool                           `json:"complete" yaml:"complete"`
	NextStep           string                         `json:"next_step" yaml:"next_step"`
	Commands           []ServiceRetirementDataCommand `json:"commands" yaml:"commands"`
}

// ServiceRetirementDataCommand is one Ankra CLI command of the next step:
// inspect or erase one volume, or find the cluster's volumes.
type ServiceRetirementDataCommand struct {
	Purpose string  `json:"purpose" yaml:"purpose"`
	Volume  *string `json:"volume" yaml:"volume"`
	Command string  `json:"command" yaml:"command"`
}

// ServiceInstance is one service in the organisation's durable inventory.
// DeploymentState is recorded operation progress; Health and Readiness are
// the observed state, each with its own evidence.
type ServiceInstance struct {
	ID               string `json:"id" yaml:"id"`
	PackageVersionID string `json:"package_version_id" yaml:"package_version_id"`
	ClusterID        string `json:"cluster_id" yaml:"cluster_id"`
	// ClusterName is the service cluster's name as it reads now, for
	// display (cluster#4053); ClusterID is the identity.
	ClusterName string `json:"cluster_name,omitempty" yaml:"cluster_name,omitempty"`
	// ClusterDeleted is set when the platform recorded the service's cluster
	// deleted; such a service can only be retired, which releases its name.
	ClusterDeleted        bool                       `json:"cluster_deleted,omitempty" yaml:"cluster_deleted,omitempty"`
	AdmissionOperationID  string                     `json:"admission_operation_id" yaml:"admission_operation_id"`
	Name                  string                     `json:"name" yaml:"name"`
	Region                string                     `json:"region" yaml:"region"`
	DataBoundary          string                     `json:"data_boundary" yaml:"data_boundary"`
	Generation            int64                      `json:"generation" yaml:"generation"`
	Mode                  string                     `json:"mode" yaml:"mode"`
	RequestedDestinations []ServiceDestination       `json:"requested_destinations" yaml:"requested_destinations"`
	Consumers             []ServiceInstanceConsumer  `json:"consumers" yaml:"consumers"`
	DeploymentOperationID *string                    `json:"deployment_operation_id" yaml:"deployment_operation_id"`
	DeploymentState       string                     `json:"deployment_state" yaml:"deployment_state"`
	Readiness             string                     `json:"readiness" yaml:"readiness"`
	ReadinessCheck        *ServiceReadinessCheck     `json:"readiness_check" yaml:"readiness_check"`
	CreatedAt             string                     `json:"created_at" yaml:"created_at"`
	ReleasedAt            *string                    `json:"released_at" yaml:"released_at"`
	EvidenceUpdatedAt     *string                    `json:"evidence_updated_at" yaml:"evidence_updated_at"`
	Connection            *ServiceConnection         `json:"connection" yaml:"connection"`
	Health                *ServiceHealth             `json:"health" yaml:"health"`
	Retirement            *ServiceInstanceRetirement `json:"retirement" yaml:"retirement"`
	// WebAccess is nil for a service without a web application of its own, for
	// a retired one, and from a platform that predates the field.
	WebAccess *ServiceWebAccess `json:"web_access,omitempty" yaml:"web_access,omitempty"`
	// Capabilities are the day-2 actions the platform serves for the service
	// (ankra-otrxtu.46.6); nil from a platform that predates them.
	Capabilities *ServiceInstanceCapabilities `json:"capabilities,omitempty" yaml:"capabilities,omitempty"`
	// Disconnections are the application environments a confirmed
	// disconnection is taking off the service and has not finished with; they
	// are no longer among Consumers. Only the single-instance read answers
	// it; a listing and a platform from before disconnections carry none.
	Disconnections *ServiceInstanceDisconnections `json:"disconnections,omitempty" yaml:"disconnections,omitempty"`
}

// ServiceInstanceCapabilities are the day-2 actions the platform serves for
// a service: what its engine and the mode it was set up in allow, not whether
// its state allows one now. A released or retiring service, or one with
// another review open, is refused by the action itself.
type ServiceInstanceCapabilities struct {
	// Resize are the settings a resize review may change, in plan order;
	// empty when no review resizes the service.
	Resize []string `json:"resize" yaml:"resize"`
	// StorageGrow says storage_gib may grow in place; it never shrinks.
	StorageGrow bool `json:"storage_grow" yaml:"storage_grow"`
	// Upgrade says an upgrade review may move the service to another
	// package version.
	Upgrade bool `json:"upgrade" yaml:"upgrade"`
	// Rollback says a service whose upgrade roll failed may be moved back
	// to the version that upgrade left.
	Rollback bool `json:"rollback" yaml:"rollback"`
	// Rotation says Ankra rotates the service's shared owner credential.
	Rotation bool `json:"rotation" yaml:"rotation"`
	// Backups says the service's pinned profile version declares protection,
	// so its setup was backed up into the organisation's verified backup
	// vault unless that setup said why not.
	Backups bool `json:"backups" yaml:"backups"`
	// Other are the members a newer platform sends that this CLI does not
	// know, as sent: a day-2 action added after this CLI was built is carried
	// through -o json and -o yaml and named by services get, not dropped.
	Other map[string]json.RawMessage `json:"-" yaml:"-"`
}

// serviceInstanceCapabilitiesMembers are the members ServiceInstanceCapabilities
// decodes into its own fields; every other member is kept in Other.
var serviceInstanceCapabilitiesMembers = []string{"resize", "storage_grow", "upgrade", "rollback", "rotation", "backups"}

// serviceInstanceCapabilitiesFields is ServiceInstanceCapabilities without its
// methods, so decoding and encoding its own fields do not recurse.
type serviceInstanceCapabilitiesFields ServiceInstanceCapabilities

// UnmarshalJSON decodes the known members into their fields and keeps every
// other member in Other, as sent.
func (capabilities *ServiceInstanceCapabilities) UnmarshalJSON(data []byte) error {
	var fields serviceInstanceCapabilitiesFields
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(data, &members); err != nil {
		return err
	}
	for _, known := range serviceInstanceCapabilitiesMembers {
		delete(members, known)
	}
	fields.Other = nil
	if len(members) > 0 {
		fields.Other = members
	}
	*capabilities = ServiceInstanceCapabilities(fields)
	return nil
}

// MarshalJSON encodes the known fields in their order and, when a newer
// platform sent members this CLI does not know, those too, as sent.
func (capabilities ServiceInstanceCapabilities) MarshalJSON() ([]byte, error) {
	if len(capabilities.Other) == 0 {
		return json.Marshal(serviceInstanceCapabilitiesFields(capabilities))
	}
	members, err := capabilities.allMembers()
	if err != nil {
		return nil, err
	}
	return json.Marshal(members)
}

// MarshalYAML is MarshalJSON for -o yaml.
func (capabilities ServiceInstanceCapabilities) MarshalYAML() (interface{}, error) {
	if len(capabilities.Other) == 0 {
		return serviceInstanceCapabilitiesFields(capabilities), nil
	}
	return capabilities.allMembers()
}

// allMembers is every member the platform sent, the known ones from their
// fields and the others decoded as sent.
func (capabilities ServiceInstanceCapabilities) allMembers() (map[string]interface{}, error) {
	members := map[string]interface{}{"resize": capabilities.Resize, "storage_grow": capabilities.StorageGrow,
		"upgrade": capabilities.Upgrade, "rollback": capabilities.Rollback, "rotation": capabilities.Rotation, "backups": capabilities.Backups}
	if capabilities.Resize == nil {
		members["resize"] = []string{}
	}
	for name, raw := range capabilities.Other {
		var value interface{}
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, fmt.Errorf("capability %q: %w", name, err)
		}
		members[name] = value
	}
	return members, nil
}

// ServiceInstancePage is one page of the inventory, ascending by id. An empty
// page can carry NextCursor when hidden rows used the scan budget.
type ServiceInstancePage struct {
	Items      []ServiceInstance `json:"items" yaml:"items"`
	NextCursor *string           `json:"next_cursor" yaml:"next_cursor"`
}

// ServiceRetirementRequest prepares a retirement review. Every field is
// required: DisconnectConsumerIDs is exactly the instance's consumers (sent
// as an empty list, never null), and AcknowledgeDataLoss must be true.
type ServiceRetirementRequest struct {
	ExpectedGeneration    int64    `json:"expected_generation"`
	DisconnectConsumerIDs []string `json:"disconnect_consumer_ids"`
	AcknowledgeDataLoss   bool     `json:"acknowledge_data_loss"`
}

// ServiceNamespaceObjectOwner is the controller that created an object when
// that owner is a kind the platform's index does not hold.
type ServiceNamespaceObjectOwner struct {
	Kind string `json:"kind" yaml:"kind"`
	Name string `json:"name" yaml:"name"`
}

// ServiceNamespaceObject is an object in the service namespace that the
// service's own releases did not create; it is deleted with the namespace.
type ServiceNamespaceObject struct {
	ResourceType string                       `json:"resource_type" yaml:"resource_type"`
	Kind         *string                      `json:"kind" yaml:"kind"`
	Name         string                       `json:"name" yaml:"name"`
	CreatedAt    *string                      `json:"created_at" yaml:"created_at"`
	Owner        *ServiceNamespaceObjectOwner `json:"owner" yaml:"owner"`
}

// ServiceNamespaceVolume is a volume claim in the service namespace, with
// the reclaim policy that decides what happens to its data.
type ServiceNamespaceVolume struct {
	ClaimName        string  `json:"claim_name" yaml:"claim_name"`
	ClaimUID         *string `json:"claim_uid" yaml:"claim_uid"`
	CreatedByService bool    `json:"created_by_service" yaml:"created_by_service"`
	StorageClass     *string `json:"storage_class" yaml:"storage_class"`
	VolumeName       *string `json:"volume_name" yaml:"volume_name"`
	ReclaimPolicy    *string `json:"reclaim_policy" yaml:"reclaim_policy"`
}

// ServiceNamespaceContents is what the platform's resource index held in the
// namespace when the plan was resolved. Items and Volumes are nil when the
// index was never synced: an absent list is "not known", never "nothing".
type ServiceNamespaceContents struct {
	ObservedAt       *string                  `json:"observed_at" yaml:"observed_at"`
	Complete         bool                     `json:"complete" yaml:"complete"`
	IncompleteReason *string                  `json:"incomplete_reason" yaml:"incomplete_reason"`
	Items            []ServiceNamespaceObject `json:"items" yaml:"items"`
	Volumes          []ServiceNamespaceVolume `json:"volumes" yaml:"volumes"`
}

// ServiceRetirementStackMember is one stack member the retirement removes.
type ServiceRetirementStackMember struct {
	ID        string  `json:"id" yaml:"id"`
	Kind      string  `json:"kind" yaml:"kind"`
	Name      string  `json:"name" yaml:"name"`
	Namespace *string `json:"namespace" yaml:"namespace"`
}

// ServiceRetirementStack is the stack Services installed for the instance.
type ServiceRetirementStack struct {
	ResourceID   string                         `json:"resource_id" yaml:"resource_id"`
	Name         string                         `json:"name" yaml:"name"`
	State        string                         `json:"state" yaml:"state"`
	Members      []ServiceRetirementStackMember `json:"members" yaml:"members"`
	MemberDigest string                         `json:"member_digest" yaml:"member_digest"`
}

// ServiceSharedStack is a shared, cluster-wide stack the service needed (the
// CloudNativePG operator, for one). A retirement never removes it.
type ServiceSharedStack struct {
	StackName string `json:"stack_name" yaml:"stack_name"`
	Title     string `json:"title" yaml:"title"`
}

// ServiceRetirementData states what the retirement does to the data.
type ServiceRetirementData struct {
	NamespaceDeleted bool   `json:"namespace_deleted" yaml:"namespace_deleted"`
	VolumesDeleted   bool   `json:"volumes_deleted" yaml:"volumes_deleted"`
	SecretsDeleted   bool   `json:"secrets_deleted" yaml:"secrets_deleted"`
	ExportOffered    bool   `json:"export_offered" yaml:"export_offered"`
	RestorePoints    string `json:"restore_points" yaml:"restore_points"`
	Statement        string `json:"statement" yaml:"statement"`
}

// ServiceRetirementPlan is what retiring the instance removes and keeps,
// resolved by the platform; nothing in it is supplied by the client.
type ServiceRetirementPlan struct {
	SchemaVersion     int                       `json:"schema_version" yaml:"schema_version"`
	InstanceID        string                    `json:"instance_id" yaml:"instance_id"`
	OrganisationID    string                    `json:"organisation_id" yaml:"organisation_id"`
	ActorID           string                    `json:"actor_id" yaml:"actor_id"`
	Name              string                    `json:"name" yaml:"name"`
	ClusterID         string                    `json:"cluster_id" yaml:"cluster_id"`
	Generation        int64                     `json:"generation" yaml:"generation"`
	Namespace         *string                   `json:"namespace" yaml:"namespace"`
	NamespaceContents *ServiceNamespaceContents `json:"namespace_contents,omitempty" yaml:"namespace_contents,omitempty"`
	Stack             *ServiceRetirementStack   `json:"stack" yaml:"stack"`
	NothingDeployed   bool                      `json:"nothing_deployed" yaml:"nothing_deployed"`
	// ClusterDeleted is set when the platform recorded the service cluster
	// deleted: the stack, namespace and data went with it, so the retirement
	// removes nothing and only releases the name.
	ClusterDeleted        bool                      `json:"cluster_deleted,omitempty" yaml:"cluster_deleted,omitempty"`
	OwnedDraftID          *string                   `json:"owned_draft_id" yaml:"owned_draft_id"`
	ConsumersToDisconnect []ServiceInstanceConsumer `json:"consumers_to_disconnect" yaml:"consumers_to_disconnect"`
	SharedKept            []ServiceSharedStack      `json:"shared_kept" yaml:"shared_kept"`
	Data                  ServiceRetirementData     `json:"data" yaml:"data"`
	ExpiresAt             string                    `json:"expires_at" yaml:"expires_at"`
}

// ServiceVolumeOutcome is what the retirement lane observed of one reviewed
// volume after the namespace was gone.
type ServiceVolumeOutcome struct {
	ClaimName     string  `json:"claim_name" yaml:"claim_name"`
	VolumeName    *string `json:"volume_name" yaml:"volume_name"`
	State         string  `json:"state" yaml:"state"`
	ReclaimPolicy *string `json:"reclaim_policy" yaml:"reclaim_policy"`
	Phase         *string `json:"phase" yaml:"phase"`
}

// ServiceVolumeDisposal is recorded once a retirement settles: RetainedVolumes
// still hold the service's data until someone removes them.
type ServiceVolumeDisposal struct {
	ObservedAt      string                 `json:"observed_at" yaml:"observed_at"`
	Volumes         []ServiceVolumeOutcome `json:"volumes" yaml:"volumes"`
	RetainedVolumes []string               `json:"retained_volumes" yaml:"retained_volumes"`
	Complete        bool                   `json:"complete" yaml:"complete"`
}

// ServiceRetirement is a retirement review and, once confirmed, its
// progress. State pending and expired describe an unconfirmed review's
// window; in_progress and settled a confirmed retirement.
type ServiceRetirement struct {
	ID             string                 `json:"id" yaml:"id"`
	InstanceID     string                 `json:"instance_id" yaml:"instance_id"`
	Plan           ServiceRetirementPlan  `json:"plan" yaml:"plan"`
	Digest         string                 `json:"digest" yaml:"digest"`
	State          string                 `json:"state" yaml:"state"`
	CreatedAt      string                 `json:"created_at" yaml:"created_at"`
	ExpiresAt      string                 `json:"expires_at" yaml:"expires_at"`
	ExecutionID    *string                `json:"execution_id" yaml:"execution_id"`
	ConfirmedAt    *string                `json:"confirmed_at" yaml:"confirmed_at"`
	Phase          *string                `json:"phase" yaml:"phase"`
	SettledAt      *string                `json:"settled_at" yaml:"settled_at"`
	Outcome        *string                `json:"outcome" yaml:"outcome"`
	Reason         *string                `json:"reason" yaml:"reason"`
	VolumeDisposal *ServiceVolumeDisposal `json:"volume_disposal" yaml:"volume_disposal"`
	// DataDisposal says what became of the service's data once the outcome
	// is retired: complete, data_kept or unconfirmed.
	DataDisposal *string `json:"data_disposal,omitempty" yaml:"data_disposal,omitempty"`
	// KeptData is set when DataDisposal is data_kept or unconfirmed.
	KeptData *ServiceRetirementKeptData `json:"kept_data,omitempty" yaml:"kept_data,omitempty"`
}

// ServiceRetirementPage is one page of the caller's own retirements of an
// instance, newest first. NextCursor is null exactly when no more match.
type ServiceRetirementPage struct {
	Items      []ServiceRetirement `json:"items" yaml:"items"`
	NextCursor *string             `json:"next_cursor" yaml:"next_cursor"`
}

// ServiceRetirementListOptions filters and pages the retirement listing.
// State is one of pending, expired, in_progress or settled; empty lists all.
type ServiceRetirementListOptions struct {
	ServicePageOptions
	State string
}

// serviceConfirmRequest carries the digest the person reviewed; the
// platform trusts nothing else in a confirmation.
type serviceConfirmRequest struct {
	Digest string `json:"digest"`
}

// servicesURL builds a managed-services route from its literal path, so
// every route stays one string the route census can check (see
// cluster_routes_test.go). Each %s is a path segment and is escaped.
func (c *Client) servicesURL(pathFormat string, query url.Values, segments ...string) string {
	escaped := make([]any, len(segments))
	for index, segment := range segments {
		escaped[index] = url.PathEscape(segment)
	}
	address := c.BaseURL + fmt.Sprintf(pathFormat, escaped...)
	if encoded := query.Encode(); encoded != "" {
		address += "?" + encoded
	}
	return address
}

// ListServicePackages reads one page of the service catalogue.
func (c *Client) ListServicePackages(ctx context.Context, options ServicePageOptions) (*ServicePackagePage, error) {
	var page ServicePackagePage
	address := c.servicesURL("/api/v1/org/service-packages", options.query())
	if requestError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &page); requestError != nil {
		return nil, requestError
	}
	return &page, nil
}

// GetServicePackage reads one package version and its contract.
func (c *Client) GetServicePackage(ctx context.Context, versionID string) (*ServicePackageDetail, error) {
	var detail ServicePackageDetail
	address := c.servicesURL("/api/v1/org/service-packages/%s", nil, versionID)
	if requestError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &detail); requestError != nil {
		return nil, requestError
	}
	return &detail, nil
}

// GetServiceProfilePin reads the pin a package needs for one version of a
// stack profile this organisation owns.
func (c *Client) GetServiceProfilePin(ctx context.Context, profileID string, versionID string) (*ServiceProfilePin, error) {
	var pin ServiceProfilePin
	address := c.servicesURL("/api/v1/org/service-packages/profile-pins/%s/%s", nil, profileID, versionID)
	if requestError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &pin); requestError != nil {
		return nil, requestError
	}
	return &pin, nil
}

// PublishServicePackage publishes a package version from its contract
// document, sent exactly as written so the platform validates what the
// author wrote. Publishing the same name and version again with the same
// content returns the stored version; different content is refused.
func (c *Client) PublishServicePackage(ctx context.Context, document json.RawMessage) (*ServicePackageDetail, error) {
	var detail ServicePackageDetail
	address := c.servicesURL("/api/v1/org/service-packages", nil)
	if requestError := c.sendJSONContext(ctx, http.MethodPost, address, document, &detail); requestError != nil {
		return nil, requestError
	}
	return &detail, nil
}

// GetServiceClusterPolicy reads a cluster's service placement policy.
func (c *Client) GetServiceClusterPolicy(ctx context.Context, clusterID string) (*ServiceClusterPolicy, error) {
	var policy ServiceClusterPolicy
	address := c.servicesURL("/api/v1/org/service-admission/cluster-policies/%s", nil, clusterID)
	if requestError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &policy); requestError != nil {
		return nil, requestError
	}
	return &policy, nil
}

// SetServiceClusterPolicy declares or replaces a cluster's placement policy.
func (c *Client) SetServiceClusterPolicy(ctx context.Context, clusterID string, request ServiceClusterPolicyRequest) (*ServiceClusterPolicy, error) {
	var policy ServiceClusterPolicy
	address := c.servicesURL("/api/v1/org/service-admission/cluster-policies/%s", nil, clusterID)
	if requestError := c.sendJSONContext(ctx, http.MethodPut, address, request, &policy); requestError != nil {
		return nil, requestError
	}
	return &policy, nil
}

// ListServiceConsumers reads one page of an application's consumer bindings.
func (c *Client) ListServiceConsumers(ctx context.Context, applicationID string, options ServicePageOptions) (*ServiceConsumerPage, error) {
	query := options.query()
	query.Set("application_id", applicationID)
	var page ServiceConsumerPage
	address := c.servicesURL("/api/v1/org/service-admission/consumers", query)
	if requestError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &page); requestError != nil {
		return nil, requestError
	}
	return &page, nil
}

// GetServiceConsumer reads one consumer binding, resolved.
func (c *Client) GetServiceConsumer(ctx context.Context, consumerID string) (*ServiceConsumer, error) {
	var consumer ServiceConsumer
	address := c.servicesURL("/api/v1/org/service-admission/consumers/%s", nil, consumerID)
	if requestError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &consumer); requestError != nil {
		return nil, requestError
	}
	return &consumer, nil
}

// BindServiceConsumer binds an application namespace as a service consumer.
func (c *Client) BindServiceConsumer(ctx context.Context, request ServiceConsumerRequest) (*ServiceConsumer, error) {
	var consumer ServiceConsumer
	address := c.servicesURL("/api/v1/org/service-admission/consumers", nil)
	if requestError := c.sendJSONContext(ctx, http.MethodPost, address, request, &consumer); requestError != nil {
		return nil, requestError
	}
	return &consumer, nil
}

// UnbindServiceConsumer removes a consumer binding at the revision the
// caller last read. The platform keeps (409) a binding a service that has
// not been released was planned with, and refuses a stale revision (409).
// A binding whose application or cluster has since been removed can still
// be removed, although it may no longer be readable by id.
func (c *Client) UnbindServiceConsumer(ctx context.Context, consumerID string, expectedRevision int64) error {
	if expectedRevision < 1 {
		return errors.New("removing a consumer binding needs its current revision (1 or higher)")
	}
	query := url.Values{}
	query.Set("expected_revision", strconv.FormatInt(expectedRevision, 10))
	address := c.servicesURL("/api/v1/org/service-admission/consumers/%s", query, consumerID)
	return c.sendJSONContext(ctx, http.MethodDelete, address, nil, nil)
}

// PrepareServiceReview stores an actor-bound setup plan with a digest and a
// ten-minute expiry. Nothing is deployed; it is not idempotent, since every
// call stores another review against the caller's open quota.
func (c *Client) PrepareServiceReview(ctx context.Context, request ServiceReviewRequest) (*ServiceReview, error) {
	if request.ConsumerIDs == nil {
		request.ConsumerIDs = []string{}
	}
	if request.Parameters == nil {
		request.Parameters = map[string]int64{}
	}
	if request.SecretReferences == nil {
		request.SecretReferences = map[string]string{}
	}
	var review ServiceReview
	address := c.servicesURL("/api/v1/org/service-admission/reviews", nil)
	if requestError := c.sendJSONContext(ctx, http.MethodPost, address, request, &review); requestError != nil {
		return nil, requestError
	}
	return &review, nil
}

// ListServiceReviews reads one page of the caller's own setup reviews.
func (c *Client) ListServiceReviews(ctx context.Context, options ServicePageOptions) (*ServiceReviewPage, error) {
	var page ServiceReviewPage
	address := c.servicesURL("/api/v1/org/service-admission/reviews", options.query())
	if requestError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &page); requestError != nil {
		return nil, requestError
	}
	return &page, nil
}

// GetServiceReview reads one of the caller's own setup reviews.
func (c *Client) GetServiceReview(ctx context.Context, reviewID string) (*ServiceReviewSummary, error) {
	var review ServiceReviewSummary
	address := c.servicesURL("/api/v1/org/service-admission/reviews/%s", nil, reviewID)
	if requestError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &review); requestError != nil {
		return nil, requestError
	}
	return &review, nil
}

// ConfirmServiceReview confirms a setup review by the digest the person
// reviewed. This is the call that sets the service up; a retry returns the
// same receipt.
func (c *Client) ConfirmServiceReview(ctx context.Context, reviewID string, digest string) (*ServiceReview, error) {
	if digest == "" {
		return nil, errors.New("confirming a service review needs the digest that was reviewed")
	}
	var review ServiceReview
	address := c.servicesURL("/api/v1/org/service-admission/reviews/%s/confirm", nil, reviewID)
	if requestError := c.sendJSONContext(ctx, http.MethodPost, address, serviceConfirmRequest{Digest: digest}, &review); requestError != nil {
		return nil, requestError
	}
	return &review, nil
}

// ListServiceInstances reads one page of the organisation's service inventory.
func (c *Client) ListServiceInstances(ctx context.Context, options ServiceInstanceListOptions) (*ServiceInstancePage, error) {
	var page ServiceInstancePage
	address := c.servicesURL("/api/v1/org/service-admission/instances", options.query())
	if requestError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &page); requestError != nil {
		return nil, requestError
	}
	return &page, nil
}

// GetServiceInstance reads one service with its health, readiness and
// connection.
func (c *Client) GetServiceInstance(ctx context.Context, instanceID string) (*ServiceInstance, error) {
	var instance ServiceInstance
	address := c.servicesURL("/api/v1/org/service-admission/instances/%s", nil, instanceID)
	if requestError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &instance); requestError != nil {
		return nil, requestError
	}
	return &instance, nil
}

// ConnectServiceConsumer adds one bound application environment to the
// consumers of a running service and answers the service as it reads
// afterwards. The platform refuses (409) any other generation than the one
// named, and a service that is installing, being retired or retired.
func (c *Client) ConnectServiceConsumer(ctx context.Context, instanceID string, request ServiceInstanceConsumerRequest) (*ServiceInstance, error) {
	if request.ConsumerID == "" {
		return nil, errors.New("connecting an application to a service needs the consumer binding to connect")
	}
	if request.ExpectedGeneration < 1 {
		return nil, errors.New("connecting an application to a service needs the service's current generation (1 or higher)")
	}
	var instance ServiceInstance
	address := c.servicesURL("/api/v1/org/service-admission/instances/%s/consumers", nil, instanceID)
	if requestError := c.sendJSONContext(ctx, http.MethodPost, address, request, &instance); requestError != nil {
		return nil, requestError
	}
	return &instance, nil
}

// PrepareServiceRetirement stores a retirement review of the instance: what
// retiring it removes and keeps, with a digest and a ten-minute expiry.
// Nothing on the cluster changes. Like setup, it is not idempotent.
func (c *Client) PrepareServiceRetirement(ctx context.Context, instanceID string, request ServiceRetirementRequest) (*ServiceRetirement, error) {
	if !request.AcknowledgeDataLoss {
		return nil, errors.New("retiring a service deletes its data; the retirement must acknowledge the data loss")
	}
	if request.DisconnectConsumerIDs == nil {
		request.DisconnectConsumerIDs = []string{}
	}
	var retirement ServiceRetirement
	address := c.servicesURL("/api/v1/org/service-admission/instances/%s/retirements", nil, instanceID)
	if requestError := c.sendJSONContext(ctx, http.MethodPost, address, request, &retirement); requestError != nil {
		return nil, requestError
	}
	return &retirement, nil
}

// ListServiceRetirements reads one page of the caller's own retirements of
// the instance. A client whose prepare answer was lost finds it here with
// State "pending" instead of preparing again.
func (c *Client) ListServiceRetirements(ctx context.Context, instanceID string, options ServiceRetirementListOptions) (*ServiceRetirementPage, error) {
	query := options.query()
	if options.State != "" {
		query.Set("state", options.State)
	}
	var page ServiceRetirementPage
	address := c.servicesURL("/api/v1/org/service-admission/instances/%s/retirements", query, instanceID)
	if requestError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &page); requestError != nil {
		return nil, requestError
	}
	return &page, nil
}

// GetServiceRetirement reads one of the caller's retirements with its
// progress, and volume_disposal once it settled.
func (c *Client) GetServiceRetirement(ctx context.Context, instanceID string, retirementID string) (*ServiceRetirement, error) {
	var retirement ServiceRetirement
	address := c.servicesURL("/api/v1/org/service-admission/instances/%s/retirements/%s", nil, instanceID, retirementID)
	if requestError := c.sendJSONContext(ctx, http.MethodGet, address, nil, &retirement); requestError != nil {
		return nil, requestError
	}
	return &retirement, nil
}

// ConfirmServiceRetirement confirms a retirement review by its digest. This
// is the call that removes the service and deletes its data.
func (c *Client) ConfirmServiceRetirement(ctx context.Context, instanceID string, retirementID string, digest string) (*ServiceRetirement, error) {
	if digest == "" {
		return nil, errors.New("confirming a service retirement needs the digest that was reviewed")
	}
	var retirement ServiceRetirement
	address := c.servicesURL("/api/v1/org/service-admission/instances/%s/retirements/%s/confirm", nil, instanceID, retirementID)
	if requestError := c.sendJSONContext(ctx, http.MethodPost, address, serviceConfirmRequest{Digest: digest}, &retirement); requestError != nil {
		return nil, requestError
	}
	return &retirement, nil
}
