package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// The managed-services commands run here against an in-memory platform
// served over HTTP, through the real client, so each test sees exactly the
// requests a real platform would: which route, which body, which digest.

const (
	fakeServiceClusterID    = "c1a2b3c4-0000-4000-8000-000000000001"
	fakeServiceApplication  = "0a000000-0000-4000-8000-000000000002"
	fakeServiceInstanceID   = "c9b96bb8-0000-4000-8000-000000000003"
	fakeServiceConsumerID   = "0b7c4d19-5f6a-4b8c-9d0e-1f2a3b4c5d6f"
	fakeServicePackageID    = "a5e62beb-cbe7-4340-9986-635e09cf086e"
	fakeServiceReviewID     = "0b7c4d1b-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	fakeServiceRetirementID = "0b7c4d1a-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	fakeServiceOrganisation = "0b7c4d18-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	// fakeMemberProfileID and its version are a stack profile this
	// organisation owns, which init pins a package to.
	fakeMemberProfileID        = "d1a90000-0000-4000-8000-000000000001"
	fakeMemberProfileVersionID = "d1a90000-0000-4000-8000-000000000002"
	// fakeServiceSecretValue is a credential value the fake platform slips
	// into its answers where none belongs. It must never reach any output.
	fakeServiceSecretValue = "hunter2-plaintext-credential"
)

var (
	fakeServiceReviewDigest     = "sha256:" + strings.Repeat("a", 64)
	fakeServiceRetirementDigest = "sha256:" + strings.Repeat("b", 64)
)

type fakeServiceRequest struct {
	method       string
	path         string
	query        string
	body         string
	organisation string
}

type fakeServicesPlatform struct {
	t      *testing.T
	server *httptest.Server
	mutex  sync.Mutex
	calls  []fakeServiceRequest

	// policyMissing makes the policy read answer the platform's 409.
	policyMissing bool
	// pendingPages are the pages the pending-retirement listing answers, in
	// cursor order; nil answers one empty page.
	pendingPages [][]map[string]any
	// retirementStates are the successive states a retirement read answers;
	// the last one repeats.
	retirementStates []string
	retirementReads  int
	// settledOutcome is the outcome a settled retirement carries.
	settledOutcome string
	// settledDataDisposal is the data_disposal beside a retired outcome;
	// empty sends none, as an older platform does.
	settledDataDisposal string
	// reviewChanged makes every setup confirmation answer the platform's
	// conflict, as for a review that expired or whose inputs changed.
	reviewChanged bool
	// consumersUnreadable makes the consumer listing answer a refusal.
	consumersUnreadable bool
	// packageSecrets are the secret inputs the package contract declares.
	packageSecrets []any
	// unbindInUse makes a binding removal answer that a service still uses it.
	unbindInUse bool
	// consumerReadFails makes every single-binding read answer a 502.
	consumerReadFails bool
	// consumerReadConflict, when set, makes every single-binding read
	// answer a 409 with this detail.
	consumerReadConflict string
	// ignoreInstanceFilters answers the instance inventory unfiltered, as a
	// platform from before cluster#4053 that ignores the filter keys would.
	ignoreInstanceFilters bool
	// olderPackageVersion adds postgresql 0.9.0 from the same publisher, so a
	// bare "postgresql" matches two versions.
	olderPackageVersion bool
	// foreignPackagePublisher adds a postgresql package from another
	// publisher, so a bare "postgresql" names two different packages.
	foreignPackagePublisher bool
	// betaPackage adds Ankra's valkey package with its Beta label, as a
	// platform that sends package labels lists and reads it.
	betaPackage bool
	// probeVerdict is the verdict a probe settles with ("" keeps it queued
	// for ever); probeReads counts the probe reads, the first answering
	// queued.
	probeVerdict string
	probeReads   int
	// connectionDelivery replaces the consumer's connection_delivery in
	// every instance read; nil keeps the delivered default.
	connectionDelivery map[string]any
	// extraConsumers are consumers the instance has beside the default one.
	extraConsumers []any
	// instanceReadStatus, when set, is the status the read of the one
	// service answers with, in place of the service.
	instanceReadStatus int
	// instanceDisconnections is the disconnections field the single
	// instance read answers (never the listing, like the platform); nil
	// sends none, as a platform from before disconnections.
	instanceDisconnections map[string]any
	// released marks the instance retired.
	released bool
	// The disconnection lane (managed_services_disconnect_test.go):
	// disconnectionChoiceRequired makes a review ask who gives the
	// conventional names; disconnectionConfirmConflict answers every confirm
	// with the platform's 409; disconnectionConfirmPhase replaces the phase a
	// confirm answers; disconnectionWorkloadsState and
	// disconnectionNetworkReason replace those enum values in every plan.
	disconnectionChoiceRequired  bool
	disconnectionConfirmConflict bool
	disconnectionConfirmPhase    string
	disconnectionWorkloadsState  string
	disconnectionNetworkReason   string
	disconnections               map[string]map[string]any
	disconnectionPrepares        int
	// The credential rotation lane (managed_services_rotate_test.go):
	// rotationMethod is the method every plan names ("" for PostgreSQL's);
	// rotationConfirmConflict answers every confirm with the platform's 409;
	// rotationProgress are the successive state and effect pairs the
	// confirmations answer, the last one repeating.
	rotationMethod          string
	rotationConfirmConflict bool
	rotationProgress        [][2]string
	rotations               map[string]map[string]any
	rotationConfirms        int
	// rotationAskFailures answers that many repeated confirmations with a
	// 502 before answering them.
	rotationAskFailures int
	// The reconfiguration lane (managed_services_reconfigure_test.go):
	// reconfigurationRefusal makes every prepare answer the platform's 422
	// with this detail; reconfigurationConfirmConflict answers every confirm
	// with the platform's 409; reconfigurationConfirmStatus, when set,
	// answers every confirm with that status instead;
	// reconfigurationNoDigest prepares reviews that carry no digest;
	// reconfigurationNoOperation answers a confirm that started no
	// operation; parametersUnchangeable answers the parameters read of a
	// service whose package version has no input for them;
	// settingsUnchangeable answers the settings read the same way.
	reconfigurationRefusal         string
	reconfigurationConfirmConflict bool
	reconfigurationConfirmStatus   int
	reconfigurationNoDigest        bool
	reconfigurationNoOperation     bool
	reconfigurations               map[string]map[string]any
	// The upgrade lane (managed_services_upgrade_test.go): upgradeRefusal
	// makes every prepare answer the platform's 409 with this detail;
	// upgradeConfirmStatus, when set, answers every confirm with that status;
	// upgradeEdit changes a prepared review before it is stored.
	upgradeRefusal         string
	upgradeConfirmStatus   int
	upgradeEdit            func(upgrade map[string]any, plan map[string]any)
	upgrades               map[string]map[string]any
	parametersUnchangeable bool
	settingsUnchangeable   bool
	// The lane that creates a service from another service's backups
	// (managed_services_source_test.go). A prepare that names a source
	// answers a plan that carries it and no consumers. sourceIgnored answers
	// the plan of a platform from before that, which drops the request
	// fields. sourcePlanInstanceID replaces the source the plan names, and
	// sourcePlanMoment the moment it carries (an empty string sends none).
	// reviewHasSource makes the stored review read as one created from the
	// fake instance, with no destinations.
	sourceIgnored        bool
	sourcePlanInstanceID string
	sourcePlanMoment     *string
	reviewHasSource      bool
	// A prepare that names a backup vault answers a plan that names it, and
	// one that names a source and no vault answers the vault that holds the
	// source's backups (fakeServiceArchiveVault). vaultIgnored answers the
	// plan of a platform from before a setup could name its vault, and
	// planVaultName replaces the vault the plan names.
	vaultIgnored  bool
	planVaultName string
	// planBackups is what the prepared plan and the stored review say the
	// install does about the service's backups. Nil sends no block, as a
	// platform from before a plan said it does. confirmBackupsMoved makes a
	// confirm answer the platform's 422 for a review whose answer moved
	// since it was prepared.
	planBackups map[string]any
	// planPublicHostnames is what the prepared plan and the stored review say
	// the setup publishes on the internet; nil when it publishes nothing.
	planPublicHostnames map[string]any
	confirmBackupsMoved bool
	// connectConflict makes connecting an application answer the platform's
	// 409 for a service that changed since it was read.
	connectConflict bool
	// consumerCredential is the credential the first consumer reads with,
	// as a PostgreSQL service's instance answers it. Nil sends none, as a
	// platform from before per-application credentials does.
	consumerCredential map[string]any
}

// fakeServiceSourceStatement is the sentence a plan carries for a service
// created from another service's backups.
const fakeServiceSourceStatement = "This service is created from the archive of the service orders-db. The service orders-db is not changed."

// fakeServiceReviewMovedDetail is the platform's answer to a confirm of a
// review whose plan is no longer what would be installed.
const fakeServiceReviewMovedDetail = "The reviewed setup or its deploy authority has changed or expired; prepare and confirm a new review."

// fakeServiceArchiveVault is the vault that holds the fake source's backups.
const fakeServiceArchiveVault = "archive-backups"

// planBackupVault is the backup vault of a prepared plan, as the platform
// resolves it: the vault the request named, or the one that holds the
// source's backups, each with its statement. Nil when the plan names none.
func (platform *fakeServicesPlatform) planBackupVault(prepared client.ServiceReviewRequest) map[string]any {
	if platform.vaultIgnored {
		return nil
	}
	name := prepared.BackupVault
	hasSource := prepared.SourceInstanceID != "" && !platform.sourceIgnored
	if name == "" && hasSource {
		name = fakeServiceArchiveVault
	}
	if name == "" {
		return nil
	}
	if platform.planVaultName != "" {
		name = platform.planVaultName
	}
	statement := "This service is backed up into the backup vault " + name + "."
	if hasSource {
		statement = "This service is backed up into the backup vault " + name + ", which holds the archive of the service orders-db."
	}
	return map[string]any{"name": name, "statement": statement}
}

// planSource is the source of a plan prepared with one, as the platform
// resolves it: the instance and its name, the moment when one was named, and
// the statement.
func (platform *fakeServicesPlatform) planSource(prepared client.ServiceReviewRequest) map[string]any {
	source := map[string]any{"instance_id": prepared.SourceInstanceID, "instance_name": "orders-db", "statement": fakeServiceSourceStatement}
	if platform.sourcePlanInstanceID != "" {
		source["instance_id"] = platform.sourcePlanInstanceID
	}
	moment := prepared.SourceMoment
	if platform.sourcePlanMoment != nil {
		moment = *platform.sourcePlanMoment
	}
	if moment != "" {
		source["moment"] = moment
	}
	return source
}

// inventoryRow is the instance as the platform lists it. The inventory leaves
// out what the platform reads for one service only: each consumer's
// connection delivery, and the disconnections in progress.
func (platform *fakeServicesPlatform) inventoryRow() map[string]any {
	row := platform.instance()
	listed := make([]any, 0, len(row["consumers"].([]any)))
	for _, entry := range row["consumers"].([]any) {
		consumer := map[string]any{}
		for key, value := range entry.(map[string]any) {
			if key != "connection_delivery" {
				consumer[key] = value
			}
		}
		listed = append(listed, consumer)
	}
	row["consumers"] = listed
	return row
}

// instance is the fake instance as this platform answers a read of one
// service.
func (platform *fakeServicesPlatform) instance() map[string]any {
	instance := fakeServiceInstance()
	if platform.connectionDelivery != nil {
		consumer := instance["consumers"].([]any)[0].(map[string]any)
		consumer["connection_delivery"] = platform.connectionDelivery
	}
	if platform.consumerCredential != nil {
		consumer := instance["consumers"].([]any)[0].(map[string]any)
		consumer["credential"] = platform.consumerCredential
	}
	if len(platform.extraConsumers) > 0 {
		instance["consumers"] = append(instance["consumers"].([]any), platform.extraConsumers...)
	}
	if platform.released {
		instance["released_at"] = "2026-10-20T00:00:00Z"
		instance["deployment_state"] = "released"
	}
	return instance
}

// fakeServiceOrphanConsumerID is a binding whose application was removed:
// it no longer reads by id, but can still be removed at its revision.
const fakeServiceOrphanConsumerID = "0b7c4d19-0d7a-4c55-a6f4-2f1f4a9b1cd0"

var fakeServiceBindingRevisions = map[string]string{fakeServiceConsumerID: "4", fakeServiceOrphanConsumerID: "2"}

func newFakeServicesPlatform(t *testing.T) *fakeServicesPlatform {
	t.Helper()
	platform := &fakeServicesPlatform{t: t, settledOutcome: "retired", probeVerdict: "passed"}
	platform.server = httptest.NewServer(http.HandlerFunc(platform.serve))
	t.Cleanup(platform.server.Close)
	previousInterval := serviceRetirementPollInterval
	serviceRetirementPollInterval = 0
	t.Cleanup(func() { serviceRetirementPollInterval = previousInterval })
	previousProbeInterval := connectionProbePollInterval
	connectionProbePollInterval = 0
	t.Cleanup(func() { connectionProbePollInterval = previousProbeInterval })
	previousRotationInterval := serviceRotationPollInterval
	serviceRotationPollInterval = 0
	t.Cleanup(func() { serviceRotationPollInterval = previousRotationInterval })
	return platform
}

// client is a real API client aimed at the fake platform, built the way the
// CLI builds its own, so the --org override travels in its transport.
func (platform *fakeServicesPlatform) client() *client.Client {
	return client.New("test-token", platform.server.URL)
}

func (platform *fakeServicesPlatform) requests(method string, pathSuffix string) []fakeServiceRequest {
	platform.mutex.Lock()
	defer platform.mutex.Unlock()
	var matched []fakeServiceRequest
	for _, call := range platform.calls {
		if call.method == method && strings.HasSuffix(call.path, pathSuffix) {
			matched = append(matched, call)
		}
	}
	return matched
}

func fakeServiceJSON(t *testing.T, writer http.ResponseWriter, status int, body any) {
	t.Helper()
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	if encodeError := json.NewEncoder(writer).Encode(body); encodeError != nil {
		t.Errorf("encode: %v", encodeError)
	}
}

func fakeServiceInstance() map[string]any {
	return map[string]any{
		"id": fakeServiceInstanceID, "package_version_id": fakeServicePackageID, "cluster_id": fakeServiceClusterID,
		"cluster_name": "prod", "state": "serving",
		"admission_operation_id": "e0000000-0000-4000-8000-000000000009", "name": "orders-db",
		"region": "eu-north-1", "data_boundary": "eu", "generation": 2, "mode": "customer",
		"requested_destinations": []any{map[string]any{"application_id": fakeServiceApplication, "cluster_id": fakeServiceClusterID, "namespace": "orders"}},
		"consumers": []any{map[string]any{"id": fakeServiceConsumerID, "application_id": fakeServiceApplication,
			"cluster_id": fakeServiceClusterID, "namespace": "orders", "application_name": "storefront", "cluster_name": "prod",
			"environment":         map[string]any{"id": "e1000000-0000-4000-8000-000000000020", "name": "production", "role": "production"},
			"connection_delivery": map[string]any{"state": "delivered", "secret_name": "orders-db-connection", "variables": []any{"DATABASE_URL", "ORDERS_DB_DATABASE_URL"}, "reason": ""}}},
		"deployment_operation_id": "e0000000-0000-4000-8000-000000000010", "deployment_state": "verification_pending",
		"readiness": "ready",
		"readiness_check": map[string]any{"observed_at": "2026-10-02T10:00:00Z", "expires_at": "2026-10-02T10:15:00Z",
			"reason": "canary logged in and ran SELECT 1", "last_passed_at": "2026-10-02T10:00:00Z"},
		"created_at": "2026-10-02T09:00:00Z", "released_at": nil, "evidence_updated_at": "2026-10-02T09:05:00Z",
		"connection": map[string]any{
			"namespace": "orders-db",
			"endpoints": []any{map[string]any{"name": "rw", "address": "postgresql-rw.orders-db.svc:5432"},
				map[string]any{"name": "ro", "address": "postgresql-ro.orders-db.svc:5432"}},
			// A value where the contract has none: the CLI must drop it.
			"secret":   map[string]any{"name": "postgresql-app", "keys": []any{"username", "password", "fqdn-uri"}, "password": fakeServiceSecretValue},
			"password": fakeServiceSecretValue,
		},
		"credentials": map[string]any{"password": fakeServiceSecretValue, "uri": "postgresql://app:" + fakeServiceSecretValue + "@x"},
		"health": map[string]any{"state": "serving", "observed_at": "2026-10-02T10:01:00Z", "expires_at": "2026-10-02T10:06:00Z",
			"reason": "primary ready, 1 of 1 instances ready"},
		"retirement": nil,
	}
}

func fakeServiceReview(confirmed bool) map[string]any {
	review := map[string]any{
		"id": fakeServiceReviewID, "package_version_id": fakeServicePackageID, "digest": fakeServiceReviewDigest,
		"created_at": "2026-10-02T09:00:00Z", "execution_id": nil, "confirmed_at": nil,
		"capacity": map[string]any{"state": "unknown", "reason": "The playground's quota could not be read; the service may not fit.",
			"plan_id": "trial", "quota": nil, "committed": nil, "transient": nil, "required": nil},
		"plan": map[string]any{
			"schema_version": 2, "name": "orders-db", "mode": "customer", "region": "eu-north-1", "data_boundary": "eu",
			"service_cluster_id": fakeServiceClusterID, "cluster_id": fakeServiceClusterID,
			"package_digest": "sha256:" + strings.Repeat("c", 64), "expires_at": "2026-10-02T09:10:00Z",
			"parameters":        map[string]any{"instances": 1, "storage_gib": 20, "memory_mib": 512, "cpu_millicores": 250},
			"secret_references": map[string]any{},
			"consumers": []any{map[string]any{"id": fakeServiceConsumerID, "application_id": fakeServiceApplication,
				"cluster_id": fakeServiceClusterID, "namespace": "orders", "binding_kind": "installation",
				"installation_id": "f0000000-0000-4000-8000-000000000011"}},
		},
	}
	if confirmed {
		review["execution_id"] = "e0000000-0000-4000-8000-000000000012"
		review["confirmed_at"] = "2026-10-02T09:01:00Z"
	}
	return review
}

func fakeServiceRetirement(state string) map[string]any {
	retirement := map[string]any{
		"id": fakeServiceRetirementID, "instance_id": fakeServiceInstanceID, "digest": fakeServiceRetirementDigest,
		"state": state, "created_at": "2026-10-02T11:00:00Z", "expires_at": "2026-10-02T11:10:00Z",
		"execution_id": nil, "confirmed_at": nil, "phase": nil, "settled_at": nil, "outcome": nil, "reason": nil,
		"volume_disposal": nil,
		"plan": map[string]any{
			"schema_version": 1, "instance_id": fakeServiceInstanceID, "organisation_id": fakeServiceOrganisation,
			"actor_id": "a0000000-0000-4000-8000-000000000013", "name": "orders-db", "cluster_id": fakeServiceClusterID,
			"generation": 2, "namespace": "orders-db",
			"namespace_contents": map[string]any{
				"observed_at": "2026-10-02T10:59:00Z", "complete": true, "incomplete_reason": nil,
				"items": []any{map[string]any{"resource_type": "deployments", "kind": "Deployment", "name": "debug-shell",
					"created_at": "2026-10-01T00:00:00Z", "owner": nil}},
				"volumes": []any{map[string]any{"claim_name": "postgresql-1", "claim_uid": "u1", "created_by_service": true,
					"storage_class": "local-path", "volume_name": "pvc-123", "reclaim_policy": "Retain"}},
			},
			"stack": map[string]any{"resource_id": "d0000000-0000-4000-8000-000000000014", "name": "orders-db", "state": "deployed",
				"members":       []any{map[string]any{"id": "d0000000-0000-4000-8000-000000000015", "kind": "addon", "name": "postgresql-orders-db", "namespace": "orders-db"}},
				"member_digest": "sha256:" + strings.Repeat("d", 64)},
			"nothing_deployed": false, "owned_draft_id": nil,
			"consumers_to_disconnect": []any{map[string]any{"id": fakeServiceConsumerID, "application_id": fakeServiceApplication,
				"cluster_id": fakeServiceClusterID, "namespace": "orders"}},
			"shared_kept": []any{map[string]any{"stack_name": "cloudnative-pg", "title": "CloudNativePG operator"}},
			"data": map[string]any{"namespace_deleted": true, "volumes_deleted": true, "secrets_deleted": true, "export_offered": false,
				"restore_points": "kept_per_vault_retention",
				"statement":      "The namespace orders-db, its volume claims and Secrets are deleted; no export is offered."},
			"expires_at": "2026-10-02T11:10:00Z",
		},
	}
	switch state {
	case "in_progress":
		retirement["execution_id"] = "e0000000-0000-4000-8000-000000000016"
		retirement["confirmed_at"] = "2026-10-02T11:01:00Z"
		retirement["phase"] = "dispose_data"
	case "settled":
		retirement["execution_id"] = "e0000000-0000-4000-8000-000000000016"
		retirement["confirmed_at"] = "2026-10-02T11:01:00Z"
		retirement["phase"] = "dispose_data"
		retirement["settled_at"] = "2026-10-02T11:02:00Z"
		retirement["volume_disposal"] = map[string]any{"observed_at": "2026-10-02T11:02:00Z", "complete": true,
			"retained_volumes": []any{"pvc-123"},
			"volumes": []any{map[string]any{"claim_name": "postgresql-1", "volume_name": "pvc-123", "state": "retained",
				"reclaim_policy": "Retain", "phase": "Released"}}}
	}
	return retirement
}

func (platform *fakeServicesPlatform) serve(writer http.ResponseWriter, request *http.Request) {
	t := platform.t
	bodyBytes, _ := io.ReadAll(request.Body)
	platform.mutex.Lock()
	platform.calls = append(platform.calls, fakeServiceRequest{request.Method, request.URL.Path, request.URL.RawQuery,
		string(bodyBytes), request.Header.Get("X-Ankra-Organisation-Id")})
	platform.mutex.Unlock()

	admission := "/api/v1/org/service-admission"
	instancePath := admission + "/instances/" + fakeServiceInstanceID
	retirementPath := instancePath + "/retirements/" + fakeServiceRetirementID
	path := request.URL.Path
	switch {
	case request.Method == http.MethodGet && path == "/api/v1/org/organisation":
		fakeServiceJSON(t, writer, http.StatusOK, []any{map[string]any{"organisation_id": fakeServiceOrganisation, "name": "Ankra AB"}})
	case request.Method == http.MethodGet && path == "/api/v1/org/service-packages":
		packages := []any{
			map[string]any{"id": fakeServicePackageID, "publisher_id": "a11b7a00-0000-4000-a000-000000000001", "name": "postgresql",
				"version": "1.0.0", "capability": "database", "digest": "sha256:" + strings.Repeat("c", 64), "first_party": true,
				"created_at": "2026-09-30T14:56:09Z"},
		}
		if platform.olderPackageVersion {
			packages = append(packages, map[string]any{"id": "a5e62beb-0000-4000-8000-000000000090",
				"publisher_id": "a11b7a00-0000-4000-a000-000000000001", "name": "postgresql", "version": "0.9.0",
				"capability": "database", "digest": "sha256:" + strings.Repeat("d", 64), "first_party": true,
				"created_at": "2026-09-01T10:00:00Z"})
		}
		if platform.foreignPackagePublisher {
			packages = append(packages, map[string]any{"id": "a5e62beb-0000-4000-8000-000000000200",
				"publisher_id": "b22c8b00-0000-4000-a000-000000000002", "name": "postgresql", "version": "2.0.0",
				"capability": "database", "digest": "sha256:" + strings.Repeat("f", 64), "first_party": false,
				"created_at": "2026-10-01T10:00:00Z"})
		}
		if platform.betaPackage {
			packages = append(packages, fakeBetaPackageSummary())
		}
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"next_cursor": nil, "items": packages})
	case request.Method == http.MethodGet && path == "/api/v1/org/service-packages/"+fakeBetaPackageID && platform.betaPackage:
		detail := fakeBetaPackageSummary()
		detail["contract"] = map[string]any{"schema_version": 1, "name": "valkey", "version": "1.4.0", "capability": "cache",
			"publisher_id": "a11b7a00-0000-4000-a000-000000000001",
			"profiles": map[string]any{"customer": map[string]any{"id": "c8a9b817-9147-416c-9117-f1bee03c6880",
				"version_id": "4bd1b3a1-d800-4747-afa5-3e0667f17e30", "digest": "sha256:" + strings.Repeat("e", 64)}},
			"parameters": []any{}, "secrets": []any{}, "outputs": []any{},
			"lifecycle": map[string]any{"verify": "stack-profile-verify", "upgrade": "stack-profile-upgrade",
				"recovery": "stack-profile-recovery", "delete": "stack-profile-delete"}}
		fakeServiceJSON(t, writer, http.StatusOK, detail)
	case request.Method == http.MethodGet && path == "/api/v1/org/service-packages/"+fakeServicePackageID:
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"id": fakeServicePackageID, "publisher_id": "a11b7a00-0000-4000-a000-000000000001",
			"name": "postgresql", "version": "1.0.0", "capability": "database", "digest": "sha256:" + strings.Repeat("c", 64),
			"first_party": true, "created_at": "2026-09-30T14:56:09Z",
			"contract": map[string]any{"schema_version": 1, "name": "postgresql", "version": "1.0.0", "capability": "database",
				"publisher_id": "a11b7a00-0000-4000-a000-000000000001",
				"profiles": map[string]any{"customer": map[string]any{"id": "c8a9b817-9147-416c-9117-f1bee03c687f",
					"version_id": "4bd1b3a1-d800-4747-afa5-3e0667f17e2b", "digest": "sha256:" + strings.Repeat("e", 64)}},
				"parameters": []any{
					map[string]any{"name": "instances", "minimum": 1, "maximum": 3, "default": 1, "unit": "instances"},
					map[string]any{"name": "storage_gib", "minimum": 1, "maximum": 1000, "default": 10, "unit": "gib"},
				},
				"secrets": platform.declaredSecrets(), "outputs": []any{map[string]any{"name": "DATABASE_ENDPOINT", "kind": "endpoint"}},
				"lifecycle": map[string]any{"verify": "stack-profile-verify", "upgrade": "stack-profile-upgrade",
					"recovery": "stack-profile-recovery", "delete": "stack-profile-delete"}}})
	case path == admission+"/cluster-policies/"+fakeServiceClusterID:
		if platform.policyMissing && request.Method == http.MethodGet {
			fakeServiceJSON(t, writer, http.StatusConflict, map[string]any{"detail": servicePolicyRequiredDetail})
			return
		}
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"cluster_id": fakeServiceClusterID, "region": "eu-north-1",
			"data_boundary": "eu", "local_only": false, "revision": 3, "source": "organisation_declared", "updated_at": "2026-10-01T00:00:00Z"})
	case request.Method == http.MethodPost && path == admission+"/reviews":
		review := fakeServiceReview(false)
		var prepared client.ServiceReviewRequest
		_ = json.Unmarshal(bodyBytes, &prepared)
		plan := review["plan"].(map[string]any)
		if len(prepared.ConsumerIDs) == 0 {
			plan["consumers"] = []any{}
		}
		if prepared.SourceInstanceID != "" && !platform.sourceIgnored {
			plan["source"] = platform.planSource(prepared)
		}
		if vault := platform.planBackupVault(prepared); vault != nil {
			review["plan"].(map[string]any)["backup_vault"] = vault
		}
		if platform.planPublicHostnames != nil {
			review["plan"].(map[string]any)["public_hostnames"] = platform.planPublicHostnames
		}
		if platform.planBackups != nil {
			review["plan"].(map[string]any)["backups"] = platform.planBackups
		}
		fakeServiceJSON(t, writer, http.StatusOK, review)
	case request.Method == http.MethodGet && path == admission+"/reviews/"+fakeServiceReviewID:
		summary := map[string]any{"id": fakeServiceReviewID, "package_version_id": fakeServicePackageID,
			"cluster_id": fakeServiceClusterID, "name": "orders-db", "region": "eu-north-1", "data_boundary": "eu",
			"digest": fakeServiceReviewDigest, "mode": "customer", "parameters": map[string]any{"instances": 1},
			"secret_inputs": []any{}, "destinations": []any{map[string]any{"application_id": fakeServiceApplication,
				"cluster_id": fakeServiceClusterID, "namespace": "orders"}},
			"state": "pending", "created_at": "2026-10-02T09:00:00Z", "expires_at": "2026-10-02T09:10:00Z",
			"execution_id": nil, "confirmed_at": nil}
		if platform.reviewHasSource {
			summary["destinations"] = []any{}
			summary["source"] = map[string]any{"instance_id": fakeServiceInstanceID, "instance_name": "orders-db",
				"moment": "2026-11-18T09:30:00Z", "statement": fakeServiceSourceStatement}
			summary["backup_vault"] = map[string]any{"name": fakeServiceArchiveVault,
				"statement": "This service is backed up into the backup vault " + fakeServiceArchiveVault +
					", which holds the archive of the service orders-db."}
		}
		if platform.planBackups != nil {
			summary["backups"] = platform.planBackups
		}
		if platform.planPublicHostnames != nil {
			summary["public_hostnames"] = platform.planPublicHostnames
		}
		fakeServiceJSON(t, writer, http.StatusOK, summary)
	case request.Method == http.MethodPost && path == admission+"/reviews/"+fakeServiceReviewID+"/confirm":
		var body struct{ Digest string }
		_ = json.Unmarshal(bodyBytes, &body)
		if platform.confirmBackupsMoved {
			fakeServiceJSON(t, writer, http.StatusUnprocessableEntity, map[string]any{"detail": fakeServiceReviewMovedDetail})
			return
		}
		if body.Digest != fakeServiceReviewDigest || platform.reviewChanged {
			fakeServiceJSON(t, writer, http.StatusConflict, map[string]any{"detail": "Service review has changed"})
			return
		}
		fakeServiceJSON(t, writer, http.StatusOK, fakeServiceReview(true))
	case request.Method == http.MethodGet && path == admission+"/consumers":
		if platform.consumersUnreadable {
			fakeServiceJSON(t, writer, http.StatusForbidden, map[string]any{"detail": "Insufficient permission"})
			return
		}
		if request.URL.Query().Get("application_id") != fakeServiceApplication {
			t.Errorf("consumer listing for an unexpected application: %s", request.URL.RawQuery)
		}
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"next_cursor": nil, "items": []any{
			map[string]any{"id": fakeServiceConsumerID, "application_id": fakeServiceApplication, "cluster_id": fakeServiceClusterID,
				"namespace": "orders", "allow_planned": true, "local_only": false, "revision": 4, "updated_at": "2026-10-01T00:00:00Z"},
		}})
	case request.Method == http.MethodGet && platform.consumerReadFails && strings.HasPrefix(path, admission+"/consumers/"):
		fakeServiceJSON(t, writer, http.StatusBadGateway, map[string]any{"detail": "Bad Gateway"})
	case request.Method == http.MethodGet && platform.consumerReadConflict != "" && strings.HasPrefix(path, admission+"/consumers/"):
		fakeServiceJSON(t, writer, http.StatusConflict, map[string]any{"detail": platform.consumerReadConflict})
	case request.Method == http.MethodGet && path == admission+"/consumers/"+fakeServiceConsumerID:
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"id": fakeServiceConsumerID, "application_id": fakeServiceApplication,
			"organisation_id": fakeServiceOrganisation, "cluster_id": fakeServiceClusterID, "namespace": "orders",
			"region": "eu-north-1", "data_boundary": "eu", "policy_revision": 3, "binding_revision": 4,
			"binding_kind": "installation", "installation_id": "f0000000-0000-4000-8000-000000000011", "local_only": false})
	case request.Method == http.MethodGet && strings.HasPrefix(path, admission+"/consumers/"):
		fakeServiceJSON(t, writer, http.StatusNotFound, map[string]any{"detail": "Service admission resource not found"})
	case request.Method == http.MethodDelete && strings.HasPrefix(path, admission+"/consumers/"):
		current, known := fakeServiceBindingRevisions[strings.TrimPrefix(path, admission+"/consumers/")]
		switch {
		case !known:
			fakeServiceJSON(t, writer, http.StatusNotFound, map[string]any{"detail": "Service admission resource not found"})
		case platform.unbindInUse:
			fakeServiceJSON(t, writer, http.StatusConflict, map[string]any{"detail": "A service still uses this binding; disconnect the application " +
				"from the service (or retire the service) before removing it"})
		case request.URL.Query().Get("expected_revision") != current:
			fakeServiceJSON(t, writer, http.StatusConflict, map[string]any{"detail": "Service configuration changed; refresh and review again"})
		default:
			writer.WriteHeader(http.StatusNoContent)
		}
	case request.Method == http.MethodPost && path == admission+"/consumers":
		var body client.ServiceConsumerRequest
		_ = json.Unmarshal(bodyBytes, &body)
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"id": "0b7c4d19-0d7a-4c55-a6f4-2f1f4a9b1c99",
			"application_id": body.ApplicationID, "organisation_id": fakeServiceOrganisation, "cluster_id": body.ClusterID,
			"namespace": body.Namespace, "region": "eu-north-1", "data_boundary": "eu", "policy_revision": 3, "binding_revision": 1,
			"binding_kind": "planned", "installation_id": nil, "local_only": body.LocalOnly})
	case request.Method == http.MethodGet && path == admission+"/instances":
		// The first page is empty but carries a cursor: rows the caller may
		// not read used the scan budget. Stopping there would miss the
		// service.
		if request.URL.Query().Get("after") == "" {
			fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"items": []any{}, "next_cursor": "00000000-0000-4000-8000-0000000000ff"})
			return
		}
		// The platform's own filters (cluster#4053): the one service serves
		// fakeServiceApplication and runs on fakeServiceClusterID.
		items := []any{platform.inventoryRow()}
		query := request.URL.Query()
		if !platform.ignoreInstanceFilters &&
			((query.Has("application_id") && query.Get("application_id") != fakeServiceApplication) ||
				(query.Has("cluster_id") && query.Get("cluster_id") != fakeServiceClusterID)) {
			items = []any{}
		}
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"items": items, "next_cursor": nil})
	case request.Method == http.MethodGet && path == "/api/v1/org/applications":
		// The application name lookup: a case-insensitive substring search.
		var result []any
		if search := strings.ToLower(request.URL.Query().Get("search")); strings.Contains("storefront", search) {
			result = append(result, map[string]any{"id": fakeServiceApplication, "name": "storefront"})
		}
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"result": result,
			"pagination": map[string]any{"total_pages": 1, "page": 1, "page_size": 100, "total_count": len(result)}})
	case request.Method == http.MethodGet && path == instancePath:
		if platform.instanceReadStatus != 0 {
			fakeServiceJSON(t, writer, platform.instanceReadStatus, map[string]any{"detail": "the service cannot be read right now"})
			return
		}
		instance := platform.instance()
		if platform.instanceDisconnections != nil {
			instance["disconnections"] = platform.instanceDisconnections
		}
		fakeServiceJSON(t, writer, http.StatusOK, instance)
	case request.Method == http.MethodPost && path == instancePath+"/consumers":
		if platform.connectConflict {
			fakeServiceJSON(t, writer, http.StatusConflict, map[string]any{"detail": "Service configuration changed; refresh and review again"})
			return
		}
		fakeServiceJSON(t, writer, http.StatusOK, platform.instance())
	case request.Method == http.MethodPost && path == instancePath+"/disconnections":
		platform.servePrepareDisconnection(writer, bodyBytes)
	case request.Method == http.MethodPost && strings.HasPrefix(path, instancePath+"/disconnections/") && strings.HasSuffix(path, "/confirm"):
		platform.serveConfirmDisconnection(writer, strings.TrimSuffix(strings.TrimPrefix(path, instancePath+"/disconnections/"), "/confirm"), bodyBytes)
	case request.Method == http.MethodPost && path == instancePath+"/credential-rotations":
		platform.servePrepareRotation(writer, bodyBytes)
	case request.Method == http.MethodPost && strings.HasPrefix(path, instancePath+"/credential-rotations/") && strings.HasSuffix(path, "/confirm"):
		platform.serveConfirmRotation(writer, strings.TrimSuffix(strings.TrimPrefix(path, instancePath+"/credential-rotations/"), "/confirm"), bodyBytes)
	case request.Method == http.MethodPost && path == instancePath+"/reconfigurations":
		platform.servePrepareReconfiguration(writer, bodyBytes)
	case request.Method == http.MethodPost && strings.HasPrefix(path, instancePath+"/reconfigurations/") && strings.HasSuffix(path, "/confirm"):
		platform.serveConfirmReconfiguration(writer, strings.TrimSuffix(strings.TrimPrefix(path, instancePath+"/reconfigurations/"), "/confirm"), bodyBytes)
	case request.Method == http.MethodPost && path == instancePath+"/upgrades":
		platform.servePrepareUpgrade(writer, bodyBytes)
	case request.Method == http.MethodPost && strings.HasPrefix(path, instancePath+"/upgrades/") && strings.HasSuffix(path, "/confirm"):
		platform.serveConfirmUpgrade(writer, strings.TrimSuffix(strings.TrimPrefix(path, instancePath+"/upgrades/"), "/confirm"), bodyBytes)
	case request.Method == http.MethodGet && path == instancePath+"/postgresql-parameters":
		platform.servePostgreSQLParameters(writer)
	case request.Method == http.MethodGet && path == instancePath+"/settings":
		platform.serveServiceSettings(writer)
	case request.Method == http.MethodPost && path == instancePath+"/retirements":
		var body client.ServiceRetirementRequest
		_ = json.Unmarshal(bodyBytes, &body)
		if !body.AcknowledgeDataLoss {
			fakeServiceJSON(t, writer, http.StatusUnprocessableEntity, map[string]any{"detail": "Acknowledge the data loss"})
			return
		}
		fakeServiceJSON(t, writer, http.StatusOK, fakeServiceRetirement("pending"))
	case request.Method == http.MethodGet && path == instancePath+"/retirements":
		platform.serveRetirementPage(writer, request)
	case request.Method == http.MethodGet && path == retirementPath:
		state := "pending"
		if len(platform.retirementStates) > 0 {
			index := min(platform.retirementReads, len(platform.retirementStates)-1)
			state = platform.retirementStates[index]
		}
		platform.retirementReads++
		retirement := fakeServiceRetirement(state)
		if state == "settled" {
			retirement["outcome"] = platform.settledOutcome
			switch platform.settledOutcome {
			case "":
				retirement["outcome"] = nil
			case "retired":
				if platform.settledDataDisposal == "" {
					break
				}
				retirement["data_disposal"] = platform.settledDataDisposal
				if platform.settledDataDisposal == "complete" {
					break
				}
				retirement["reason"] = "The persistent volumes pvc-123 still hold the service's data on the storage backend."
				retirement["kept_data"] = map[string]any{"cluster_id": fakeServiceClusterID, "namespace": "orders-db", "observed_at": "2026-10-22T09:00:00Z",
					"retained_volumes": []any{"pvc-123"}, "unconfirmed_volumes": []any{}, "complete": true,
					"next_step": "When Ankra last looked (2026-10-22T09:00:00Z), the persistent volumes pvc-123 still held the service's data.",
					"commands": []any{
						map[string]any{"purpose": "inspect", "volume": "pvc-123", "command": "ankra cluster describe pv pvc-123 --cluster " + fakeServiceClusterID},
						map[string]any{"purpose": "erase", "volume": "pvc-123", "command": "ankra cluster patch pv pvc-123 --cluster " + fakeServiceClusterID +
							` --type merge --patch '{"spec":{"persistentVolumeReclaimPolicy":"Delete"}}'`},
					}}
			default:
				retirement["reason"] = "another workload deploys into orders-db"
			}
		}
		fakeServiceJSON(t, writer, http.StatusOK, retirement)
	case request.Method == http.MethodPost && path == retirementPath+"/confirm":
		var body struct{ Digest string }
		_ = json.Unmarshal(bodyBytes, &body)
		if body.Digest != fakeServiceRetirementDigest {
			fakeServiceJSON(t, writer, http.StatusConflict, map[string]any{"detail": "Service retirement has changed"})
			return
		}
		fakeServiceJSON(t, writer, http.StatusOK, fakeServiceRetirement("in_progress"))
	case request.Method == http.MethodGet && path == "/api/v1/org/helm/registries/dragonfly":
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"registry": map[string]any{"name": "dragonfly", "url": "oci://ghcr.io/dragonflydb/dragonfly/helm"},
			"charts": []any{}, "indexing": false, "pagination": map[string]any{"page": 1, "page_size": 1, "total": 0}})
	case request.Method == http.MethodPost && path == "/api/v1/org/stack-profiles/from-chart":
		var chartRequest struct {
			RegistryName string `json:"registry_name"`
		}
		_ = json.Unmarshal(bodyBytes, &chartRequest)
		if chartRequest.RegistryName != "dragonfly" {
			fakeServiceJSON(t, writer, http.StatusUnprocessableEntity, map[string]any{"detail": "registry_name must name a Helm registry this organisation can use"})
			return
		}
		fakeServiceJSON(t, writer, http.StatusCreated, map[string]any{
			"profile": map[string]any{"id": fakeMemberProfileID, "name": "dragonfly-cache", "category": "managed-service", "tags": []any{}},
			"version": map[string]any{"id": fakeMemberProfileVersionID, "version": 1}, "warnings": []any{}})
	case request.Method == http.MethodGet && path == "/api/v1/org/stack-profiles/"+fakeMemberProfileID+"/demos/demo-ready/connection-proposal":
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{
			"demo_status": "ready", "observable": true, "reason": "", "observed_services": 2, "observed_secrets": 1,
			"note": "These proposals have not been tried.",
			"proposals": []any{map[string]any{"complete": true, "confidence": "high", "unresolved": []any{},
				"reasons": []any{"Port 6379 is Redis's own."},
				"connection": map[string]any{"protocol": "redis", "secret_name": "dragonfly-auth", "secret_keys": []any{"password"},
					"endpoints": []any{map[string]any{"name": "primary", "scheme": "redis", "service": "dragonfly", "port": 6379}},
					"fields": map[string]any{"host": map[string]any{"kind": "primary_host", "value": ""},
						"password": map[string]any{"kind": "secret_key", "value": "password"}}}}}})
	case request.Method == http.MethodGet && path == "/api/v1/org/stack-profiles/"+fakeMemberProfileID+"/demos/demo-dark/connection-proposal":
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"demo_status": "ready", "observable": false,
			"reason": "The staging cluster agent could not list the demo's Secret objects.", "proposals": []any{}})
	case request.Method == http.MethodPost && path == "/api/v1/org/stack-profiles/"+fakeMemberProfileID+"/demos/demo-ready/connection-probes":
		fakeServiceJSON(t, writer, http.StatusAccepted, map[string]any{"probe_id": "probe-1", "status": "queued", "verdict": "unknown",
			"cause": "queued", "reason": "", "requested_at": "2026-10-21T10:00:00Z", "probed_at": nil})
	case request.Method == http.MethodGet && path == "/api/v1/org/stack-profiles/"+fakeMemberProfileID+"/demos/demo-ready/connection-probes/probe-1":
		platform.mutex.Lock()
		platform.probeReads++
		reads, verdict := platform.probeReads, platform.probeVerdict
		platform.mutex.Unlock()
		if reads < 2 || verdict == "" {
			fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"probe_id": "probe-1", "status": "queued", "verdict": "unknown",
				"cause": "queued", "reason": "", "requested_at": "2026-10-21T10:00:00Z", "probed_at": nil})
			return
		}
		reason := map[string]string{"passed": "", "failed": "AUTH failed: WRONGPASS", "unknown": "The demo stopped before the probe ran."}[verdict]
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"probe_id": "probe-1", "status": "probed", "verdict": verdict,
			"cause": verdict, "reason": reason, "requested_at": "2026-10-21T10:00:00Z", "probed_at": "2026-10-21T10:00:30Z"})
	case request.Method == http.MethodGet && path == "/api/v1/org/stack-profiles/"+fakeMemberProfileID+"/demos/demo-ready/collisions":
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"demo_status": "ready", "verdict": "collisions", "reason": "",
			"collisions": []any{map[string]any{"kind": "ClusterRole", "name": "dragonfly-operator",
				"reason": "Its name does not change with the service's namespace, so a second service would claim it too."}},
			"instance_specific_names": []any{}, "checked_kinds": []any{"ClusterRole"}, "unreadable_kinds": []any{}, "note": ""})
	case request.Method == http.MethodGet && path == "/api/v1/org/stack-profiles/"+fakeMemberProfileID+"/demos/demo-clean/collisions":
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"demo_status": "ready", "verdict": "no_collision", "reason": "",
			"collisions": []any{}, "instance_specific_names": []any{}, "checked_kinds": []any{"ClusterRole"}, "unreadable_kinds": []any{}, "note": ""})
	case request.Method == http.MethodGet && path == "/api/v1/org/stack-profiles/"+fakeMemberProfileID+"/demos/demo-dark/collisions":
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"demo_status": "ready", "verdict": "unknown",
			"reason": "The staging cluster agent did not answer the ClusterRole listing.", "collisions": []any{},
			"instance_specific_names": []any{}, "checked_kinds": []any{}, "unreadable_kinds": []any{"ClusterRole"}, "note": ""})
	case request.Method == http.MethodPost && path == "/api/v1/org/stack-profiles/import":
		fakeServiceJSON(t, writer, http.StatusCreated, map[string]any{
			"profile": map[string]any{"id": fakeMemberProfileID, "name": "dragonfly-cache", "category": "managed-service", "tags": []any{}},
			"version": map[string]any{"id": fakeMemberProfileVersionID, "version": 1}, "warnings": []any{}})
	case request.Method == http.MethodGet && path == "/api/v1/org/service-packages/profile-pins/"+fakeMemberProfileID+"/"+fakeMemberProfileVersionID:
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"organisation_id": fakeServiceOrganisation,
			"profile": map[string]any{"id": fakeMemberProfileID, "version_id": fakeMemberProfileVersionID, "digest": "sha256:" + strings.Repeat("9", 64)}})
	case request.Method == http.MethodPost && path == "/api/v1/org/service-packages":
		var document map[string]any
		_ = json.Unmarshal(bodyBytes, &document)
		connection, _ := document["connection"].(map[string]any)
		if connection == nil || connection["secret_name"] == "" {
			fakeServiceJSON(t, writer, http.StatusUnprocessableEntity,
				map[string]any{"detail": "Invalid service package: connection.secret_name: must be a Kubernetes name"})
			return
		}
		fakeServiceJSON(t, writer, http.StatusOK, map[string]any{"id": "a5e62beb-0000-4000-8000-000000000300",
			"publisher_id": fakeServiceOrganisation, "name": document["name"], "version": document["version"],
			"capability": document["capability"], "digest": "sha256:" + strings.Repeat("7", 64), "first_party": false,
			"created_at": "2026-10-19T16:00:00Z", "contract": document})
	default:
		// Display-name lookups (the cluster listing) are best effort; an
		// unknown route answers a bare 404 like an unregistered route.
		writer.WriteHeader(http.StatusNotFound)
	}
}

func (platform *fakeServicesPlatform) declaredSecrets() []any {
	if platform.packageSecrets == nil {
		return []any{}
	}
	return platform.packageSecrets
}

func (platform *fakeServicesPlatform) serveRetirementPage(writer http.ResponseWriter, request *http.Request) {
	pages := platform.pendingPages
	if len(pages) == 0 {
		pages = [][]map[string]any{{}}
	}
	index := 0
	if after := request.URL.Query().Get("after"); after != "" {
		number, parseError := strconv.Atoi(strings.TrimPrefix(after, "cursor-"))
		if parseError != nil || number < 1 || number >= len(pages) {
			fakeServiceJSON(platform.t, writer, http.StatusUnprocessableEntity, map[string]any{"detail": "Invalid service review page"})
			return
		}
		index = number
	}
	items := make([]any, 0, len(pages[index]))
	for _, item := range pages[index] {
		items = append(items, item)
	}
	var next any
	if index+1 < len(pages) {
		next = fmt.Sprintf("cursor-%d", index+1)
	}
	fakeServiceJSON(platform.t, writer, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

// runServicesCommand runs `ankra services <arguments>` against the fake
// platform and returns stdout and stderr separately, so a test can prove
// stdout carries nothing but the document under -o json.
func runServicesCommand(t *testing.T, platform *fakeServicesPlatform, input string, arguments ...string) (string, string, error) {
	t.Helper()
	previousClient := apiClient
	apiClient = adaptMockClient(platform.client())
	t.Cleanup(func() { apiClient = adaptMockClient(previousClient) })
	servicesCommand := newServicesCommand()
	var stdout, stderr bytes.Buffer
	servicesCommand.SetOut(&stdout)
	servicesCommand.SetErr(&stderr)
	servicesCommand.SetIn(strings.NewReader(input))
	servicesCommand.SetArgs(arguments)
	runError := servicesCommand.Execute()
	return stdout.String(), stderr.String(), runError
}

func TestServicesCommandsRegistered(t *testing.T) {
	expected := map[string][]string{
		"": {"list", "get", "setup", "delete", "connect", "disconnect", "rotate-credential", "reconfigure", "upgrade", "settings", "postgresql-parameters", "packages", "policy",
			"consumers", "reviews", "retirements"},
		"packages":    {"list", "get", "init", "publish", "propose", "probe", "collisions"},
		"policy":      {"get", "set"},
		"consumers":   {"list", "get", "bind", "unbind"},
		"reviews":     {"list", "get", "confirm"},
		"retirements": {"list", "get", "confirm"},
	}
	servicesCommand := newServicesCommand()
	for parent, children := range expected {
		group := servicesCommand
		if parent != "" {
			found, _, findError := servicesCommand.Find([]string{parent})
			if findError != nil || found.Name() != parent {
				t.Fatalf("services %s is not registered", parent)
			}
			group = found
		}
		for _, child := range children {
			found, _, findError := group.Find([]string{child})
			if findError != nil || found.Name() != child {
				t.Errorf("services %s %s is not registered", parent, child)
			}
		}
	}
	registered, _, findError := rootCmd.Find([]string{"services"})
	if findError != nil || registered.Name() != "services" {
		t.Fatal("ankra services is not registered on the root command")
	}
}

// Setup prepares a review, shows the plan, and confirms it with exactly the
// digest the prepare answered. Region and data boundary come from the
// cluster's placement policy when not given.
func TestServicesSetupConfirmsTheReviewedDigest(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, _, runError := runServicesCommand(t, platform, "",
		"setup", "orders-db", "--package", "postgresql", "--cluster", fakeServiceClusterID,
		"--consumer", fakeServiceConsumerID, "--param", "storage_gib=20", "--yes")
	if runError != nil {
		t.Fatalf("setup: %v", runError)
	}
	prepares := platform.requests(http.MethodPost, "/service-admission/reviews")
	if len(prepares) != 1 {
		t.Fatalf("expected one prepare, got %d", len(prepares))
	}
	var prepared map[string]any
	if decodeError := json.Unmarshal([]byte(prepares[0].body), &prepared); decodeError != nil {
		t.Fatal(decodeError)
	}
	want := map[string]any{"package_version_id": fakeServicePackageID, "name": "orders-db", "mode": "customer",
		"region": "eu-north-1", "data_boundary": "eu", "cluster_id": fakeServiceClusterID}
	for key, value := range want {
		if prepared[key] != value {
			t.Errorf("prepare %s = %v, want %v", key, prepared[key], value)
		}
	}
	if consumers, _ := prepared["consumer_ids"].([]any); len(consumers) != 1 || consumers[0] != fakeServiceConsumerID {
		t.Errorf("prepare consumer_ids = %v", prepared["consumer_ids"])
	}
	if parameters, _ := prepared["parameters"].(map[string]any); parameters["storage_gib"] != float64(20) {
		t.Errorf("prepare parameters = %v", prepared["parameters"])
	}
	if secretReferences, isObject := prepared["secret_references"].(map[string]any); !isObject || len(secretReferences) != 0 {
		t.Errorf("secret_references must be an empty object, got %v", prepared["secret_references"])
	}

	confirms := platform.requests(http.MethodPost, "/reviews/"+fakeServiceReviewID+"/confirm")
	if len(confirms) != 1 {
		t.Fatalf("expected one confirm, got %d", len(confirms))
	}
	if confirms[0].body != `{"digest":"`+fakeServiceReviewDigest+`"}` {
		t.Errorf("confirm must carry exactly the reviewed digest, got %s", confirms[0].body)
	}
	for _, expected := range []string{"Setup review " + fakeServiceReviewID, "postgresql 1.0.0", "storage_gib=20",
		fakeServiceReviewDigest, "is being set up", "e0000000-0000-4000-8000-000000000012", "ankra services get orders-db"} {
		if !strings.Contains(stdout, expected) {
			t.Errorf("setup output lacks %q:\n%s", expected, stdout)
		}
	}
}

// Nothing confirms on its own: without --yes the prompt decides, and a
// script that answers nothing (stdin at EOF) is declined with exit 4.
func TestServicesSetupNeverConfirmsWithoutAYes(t *testing.T) {
	for _, input := range []string{"", "n\n", "maybe\n"} {
		platform := newFakeServicesPlatform(t)
		_, stderr, runError := runServicesCommand(t, platform, input,
			"setup", "orders-db", "--package", "postgresql", "--cluster", fakeServiceClusterID, "--consumer", fakeServiceConsumerID)
		if !errors.Is(runError, errCancelled) || exitCodeFor(runError) != exitCancelled {
			t.Fatalf("input %q: expected the cancelled exit, got %v", input, runError)
		}
		if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
			t.Fatalf("input %q: a declined setup confirmed: %+v", input, confirms)
		}
		if !strings.Contains(stderr, "ankra services reviews confirm "+fakeServiceReviewID+" --digest "+fakeServiceReviewDigest) {
			t.Errorf("a declined setup must say how to confirm the open review later:\n%s", stderr)
		}
	}

	platform := newFakeServicesPlatform(t)
	if _, _, runError := runServicesCommand(t, platform, "y\n",
		"setup", "orders-db", "--package", "postgresql", "--cluster", fakeServiceClusterID, "--consumer", fakeServiceConsumerID); runError != nil {
		t.Fatalf("a yes at the prompt must confirm: %v", runError)
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 1 {
		t.Fatalf("expected one confirm after a yes, got %d", len(confirms))
	}
}

func TestServicesSetupReviewOnlyConfirmsNothing(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, _, runError := runServicesCommand(t, platform, "",
		"setup", "orders-db", "--package", fakeServicePackageID, "--cluster", fakeServiceClusterID, "--consumer", fakeServiceConsumerID, "--review-only")
	if runError != nil {
		t.Fatal(runError)
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatalf("--review-only confirmed: %+v", confirms)
	}
	if !strings.Contains(stdout, "Nothing was set up") ||
		!strings.Contains(stdout, "ankra services reviews confirm "+fakeServiceReviewID+" --digest "+fakeServiceReviewDigest) {
		t.Errorf("--review-only must print the confirm command:\n%s", stdout)
	}
}

// Under -o json stdout is the confirmed review and nothing else; the plan
// and the hints go to stderr.
func TestServicesSetupStructuredOutputStaysParseable(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, stderr, runError := runServicesCommand(t, platform, "",
		"setup", "orders-db", "--package", "postgresql", "--cluster", fakeServiceClusterID, "--consumer", fakeServiceConsumerID, "--yes", "-o", "json")
	if runError != nil {
		t.Fatal(runError)
	}
	var confirmed client.ServiceReview
	if decodeError := json.Unmarshal([]byte(stdout), &confirmed); decodeError != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", decodeError, stdout)
	}
	if confirmed.ExecutionID == nil || confirmed.Digest != fakeServiceReviewDigest || confirmed.Plan["name"] != "orders-db" {
		t.Errorf("unexpected confirmed review: %+v", confirmed)
	}
	if confirmed.Capacity == nil || confirmed.Capacity.State != "unknown" {
		t.Errorf("-o json must carry the capacity verdict, got %+v", confirmed.Capacity)
	}
	if !strings.Contains(stderr, "Setup review "+fakeServiceReviewID) {
		t.Errorf("the plan must still be shown, on stderr:\n%s", stderr)
	}
}

// runServicesThroughRoot runs `ankra services <subcommand> ...` through the
// real root command - its persistent flags, its pre-run, its SilenceUsage
// (so stdout holds only what the command itself writes) and the
// subcommand's flag parsing as a person types it - with no terminal on stdin.
// The first argument names the subcommand, whose flags are reset around the
// run. It mutates the package-global rootCmd (output, input, arguments and
// flag state), so a test that uses it must not call t.Parallel().
func runServicesThroughRoot(t *testing.T, platform *fakeServicesPlatform, arguments ...string) (string, string, error) {
	t.Helper()
	withTempHome(t)
	setMockClient(t, platform.client())
	if len(arguments) == 0 {
		t.Fatal("runServicesThroughRoot needs the services subcommand to run")
	}
	subcommand, _, findError := rootCmd.Find([]string{"services", arguments[0]})
	if findError != nil || subcommand.Name() != arguments[0] {
		t.Fatalf("services %s is not registered on the root command: %v", arguments[0], findError)
	}
	resetTreeFlags(t, subcommand)
	t.Cleanup(func() { resetTreeFlags(t, subcommand) })
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetIn(strings.NewReader(""))
	rootCmd.SetArgs(append([]string{"services"}, arguments...))
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetIn(nil)
		rootCmd.SetArgs(nil)
	})
	runError := rootCmd.Execute()
	return stdout.String(), stderr.String(), runError
}

// ankra-hw4ccr: a live canary reported that `ankra services setup <name> ...
// --yes -o json` (v0.33.0) prepared its review and left it pending, while the
// same command without -o json confirmed. Every spelling of that invocation,
// typed through the root command with no terminal attached, must confirm the
// reviewed digest exactly once and print the confirmed review - and a
// confirm the platform refuses must exit non-zero with nothing on stdout, so
// a caller piping the JSON can never read an unconfirmed review as success.
func TestServicesSetupYesWithJSONConfirmsThroughTheRootCommand(t *testing.T) {
	base := []string{"setup", "orders-db", "--package", "postgresql", "--cluster", fakeServiceClusterID, "--consumer", fakeServiceConsumerID}
	spellings := map[string][]string{
		"--yes -o json":         {"--yes", "-o", "json"},
		"-o json --yes":         {"-o", "json", "--yes"},
		"-y --output=json":      {"-y", "--output=json"},
		"-o=json -y":            {"-o=json", "-y"},
		"--output yaml --yes":   {"--output", "yaml", "--yes"},
		"--yes=true -ojson":     {"--yes=true", "-ojson"},
		"flags before the name": nil,
	}
	for name, flags := range spellings {
		t.Run(name, func(t *testing.T) {
			platform := newFakeServicesPlatform(t)
			arguments := append(append([]string{}, base...), flags...)
			if flags == nil {
				arguments = []string{"setup", "--yes", "-o", "json", "--package", "postgresql", "--cluster", fakeServiceClusterID,
					"--consumer", fakeServiceConsumerID, "orders-db"}
			}
			stdout, stderr, runError := runServicesThroughRoot(t, platform, arguments...)
			if runError != nil {
				t.Fatalf("setup %v: %v\nstderr:\n%s", arguments, runError, stderr)
			}
			confirms := platform.requests(http.MethodPost, "/reviews/"+fakeServiceReviewID+"/confirm")
			if len(confirms) != 1 || confirms[0].body != `{"digest":"`+fakeServiceReviewDigest+`"}` {
				t.Fatalf("setup %v must confirm the reviewed digest exactly once, got %+v", arguments, confirms)
			}
			if strings.Contains(stderr, "[y/N]") {
				t.Errorf("--yes must not prompt:\n%s", stderr)
			}
			if strings.Contains(stdout, "Setup review") || strings.Contains(stdout, "is being set up") {
				t.Errorf("stdout must hold only the structured document:\n%s", stdout)
			}
			if !strings.Contains(stdout, "e0000000-0000-4000-8000-000000000012") {
				t.Errorf("stdout must carry the confirmed review's execution id:\n%s", stdout)
			}
		})
	}

	t.Run("a refused confirm exits non-zero with nothing on stdout", func(t *testing.T) {
		platform := newFakeServicesPlatform(t)
		platform.reviewChanged = true
		stdout, stderr, runError := runServicesThroughRoot(t, platform, append(append([]string{}, base...), "--yes", "-o", "json")...)
		if runError == nil || exitCodeFor(runError) == 0 {
			t.Fatalf("a refused confirm must fail the command, got %v", runError)
		}
		if !strings.Contains(runError.Error(), "nothing was set up") {
			t.Errorf("the error must say nothing was set up, got %v", runError)
		}
		if confirms := platform.requests(http.MethodPost, "/reviews/"+fakeServiceReviewID+"/confirm"); len(confirms) != 1 {
			t.Errorf("expected the one confirm attempt, got %d", len(confirms))
		}
		if strings.TrimSpace(stdout) != "" {
			t.Errorf("a refused confirm must print no document a pipe could read as the setup:\n%s", stdout)
		}
		if !strings.Contains(stderr, "Setup review "+fakeServiceReviewID) {
			t.Errorf("the plan still goes to stderr:\n%s", stderr)
		}
	})
}

// Contract checks refuse before a review is stored, and a cluster without a
// placement policy is named as such.
func TestServicesSetupRefusesBeforePreparing(t *testing.T) {
	cases := []struct {
		name      string
		arguments []string
		policy    bool
		exitCode  int
		message   string
	}{
		{"existing without consumer", []string{"--package", "postgresql", "--mode", "existing"}, true, exitUsage, "at least one --consumer"},
		{"bad name", []string{"Orders_DB", "--package", "postgresql", "--consumer", fakeServiceConsumerID}, true, exitUsage, "lower-case"},
		{"unknown parameter", []string{"--package", "postgresql", "--consumer", fakeServiceConsumerID, "--param", "replicas=2"}, true, exitUsage, "no parameter"},
		{"out of bounds", []string{"--package", "postgresql", "--consumer", fakeServiceConsumerID, "--param", "instances=9"}, true, exitUsage, "outside 1-3"},
		{"mode not offered", []string{"--package", "postgresql", "--consumer", fakeServiceConsumerID, "--mode", "existing"}, true, exitUsage, "does not run in existing mode"},
		{"hosted", []string{"--package", "postgresql", "--consumer", fakeServiceConsumerID, "--mode", "hosted"}, true, exitUsage, "hosted"},
		{"secret value", []string{"--package", "postgresql", "--consumer", fakeServiceConsumerID, "--secret-reference", "password=s3cret"}, true, exitUsage, "not a value"},
		{"undeclared secret input", []string{"--package", "postgresql", "--consumer", fakeServiceConsumerID,
			"--secret-reference", "password=9e000000-0000-4000-8000-000000000017"}, true, exitUsage, "no secret input"},
		{"unknown package", []string{"--package", "mysql", "--consumer", fakeServiceConsumerID}, true, exitNotFound, "no service package"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			platform := newFakeServicesPlatform(t)
			platform.policyMissing = !testCase.policy
			arguments := []string{"setup"}
			if !strings.HasPrefix(testCase.arguments[0], "--") {
				arguments = append(arguments, testCase.arguments...)
			} else {
				arguments = append(append(arguments, "orders-db"), testCase.arguments...)
			}
			arguments = append(arguments, "--cluster", fakeServiceClusterID, "--yes")
			_, _, runError := runServicesCommand(t, platform, "", arguments...)
			if runError == nil || exitCodeFor(runError) != testCase.exitCode || !strings.Contains(runError.Error(), testCase.message) {
				t.Fatalf("expected exit %d mentioning %q, got %v (exit %d)", testCase.exitCode, testCase.message, runError, exitCodeFor(runError))
			}
			if prepares := platform.requests(http.MethodPost, "/reviews"); len(prepares) != 0 {
				t.Errorf("a refused setup stored a review")
			}
		})
	}
}

// A placement policy is optional: setup on a cluster that declares none
// prepares the review in the platform's default location instead of refusing.
// The platform admits no other location there, so a --region or
// --data-boundary on such a cluster is refused before anything is prepared.
func TestServicesSetupWithoutAPolicyUsesTheDefaultLocation(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.policyMissing = true
	if _, _, runError := runServicesCommand(t, platform, "", "setup", "orders-db", "--package", "postgresql",
		"--cluster", fakeServiceClusterID, "--consumer", fakeServiceConsumerID, "--yes"); runError != nil {
		t.Fatalf("setup on a cluster with no policy: %v", runError)
	}
	prepares := platform.requests(http.MethodPost, "/service-admission/reviews")
	if len(prepares) != 1 {
		t.Fatalf("expected one prepare, got %d", len(prepares))
	}
	var prepared map[string]any
	if decodeError := json.Unmarshal([]byte(prepares[0].body), &prepared); decodeError != nil {
		t.Fatal(decodeError)
	}
	if prepared["region"] != servicesUndeclaredLocation || prepared["data_boundary"] != servicesUndeclaredLocation {
		t.Errorf("prepare placed it in %v/%v, want the default location", prepared["region"], prepared["data_boundary"])
	}
	for _, flags := range [][]string{
		{"--region", "eu-west-1"},
		{"--data-boundary", "eu"},
		{"--region", "eu-west-1", "--data-boundary", "eu"},
	} {
		t.Run(strings.Join(flags, " "), func(t *testing.T) {
			platform := newFakeServicesPlatform(t)
			platform.policyMissing = true
			arguments := append([]string{"setup", "orders-db", "--package", "postgresql", "--cluster", fakeServiceClusterID,
				"--consumer", fakeServiceConsumerID, "--yes"}, flags...)
			_, _, runError := runServicesCommand(t, platform, "", arguments...)
			if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "declares no placement policy") {
				t.Fatalf("expected a usage refusal, got %v (exit %d)", runError, exitCodeFor(runError))
			}
			if prepares := platform.requests(http.MethodPost, "/reviews"); len(prepares) != 0 {
				t.Errorf("a refused setup stored a review")
			}
		})
	}
}

// reviews confirm shows the stored review and confirms its digest; a digest
// that is not the review's is refused without confirming.
func TestServicesReviewsConfirm(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	_, _, runError := runServicesCommand(t, platform, "", "reviews", "confirm", fakeServiceReviewID, "--digest", "sha256:"+strings.Repeat("f", 64), "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "not the plan you reviewed") {
		t.Fatalf("expected a digest mismatch refusal, got %v", runError)
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatalf("a mismatched digest was confirmed")
	}

	stdout, _, runError := runServicesCommand(t, platform, "y\n", "reviews", "confirm", fakeServiceReviewID, "--digest", fakeServiceReviewDigest)
	if runError != nil {
		t.Fatal(runError)
	}
	confirms := platform.requests(http.MethodPost, "/confirm")
	if len(confirms) != 1 || !strings.Contains(confirms[0].body, fakeServiceReviewDigest) {
		t.Fatalf("expected one confirm with the reviewed digest, got %+v", confirms)
	}
	if !strings.Contains(stdout, "is being set up") {
		t.Errorf("unexpected output:\n%s", stdout)
	}
}

// get follows the inventory's cursor past an empty first page to find the
// service by name, and shows health, readiness and connection - with the
// Secret's name and keys, never a credential value, in any output format.
func TestServicesGetShowsConnectionButNeverSecretValues(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, stderr, runError := runServicesCommand(t, platform, "", "get", "orders-db")
	if runError != nil {
		t.Fatal(runError)
	}
	for _, expected := range []string{"Deployment:  deployed - the deployment finished and a readiness check connected",
		"Health:      serving", "Readiness:   ready - canary logged in", "application storefront, cluster prod, namespace orders",
		"postgresql-rw.orders-db.svc:5432", "Secret:    postgresql-app (keys: username, password, fqdn-uri)",
		"ankra cluster get secrets postgresql-app -n orders-db", fakeServiceConsumerID,
		"Delivery: delivered, Secret orders-db-connection", "Variables: DATABASE_URL, ORDERS_DB_DATABASE_URL"} {
		if !strings.Contains(stdout, expected) {
			t.Errorf("get output lacks %q:\n%s", expected, stdout)
		}
	}
	if strings.Contains(stdout+stderr, fakeServiceSecretValue) {
		t.Fatalf("a credential value reached the output:\n%s%s", stdout, stderr)
	}
	// The fake serves no cluster listing: the ids shown for want of names
	// are said to be that, once, on stderr.
	if strings.Count(stderr, "Note: cluster names could not be read") != 1 {
		t.Errorf("a failed cluster name lookup must be noted once on stderr:\n%s", stderr)
	}
	if pages := platform.requests(http.MethodGet, "/service-admission/instances"); len(pages) != 2 {
		t.Errorf("the name lookup must follow next_cursor past the empty first page, read %d pages", len(pages))
	}

	for _, format := range []string{"json", "yaml"} {
		stdout, stderr, runError = runServicesCommand(t, platform, "", "get", fakeServiceInstanceID, "-o", format)
		if runError != nil {
			t.Fatal(runError)
		}
		if strings.Contains(stdout+stderr, fakeServiceSecretValue) {
			t.Fatalf("-o %s: a credential value reached the output:\n%s", format, stdout)
		}
		if !strings.Contains(stdout, "postgresql-app") {
			t.Errorf("-o %s must still carry the Secret's name:\n%s", format, stdout)
		}
		if !strings.Contains(stdout, "connection_delivery") || !strings.Contains(stdout, "orders-db-connection") {
			t.Errorf("-o %s must carry each consumer's connection delivery:\n%s", format, stdout)
		}
	}

	stdout, stderr, runError = runServicesCommand(t, platform, "", "list", "-o", "json")
	if runError != nil {
		t.Fatal(runError)
	}
	if strings.Contains(stdout+stderr, fakeServiceSecretValue) {
		t.Fatalf("list: a credential value reached the output:\n%s", stdout)
	}
	var listed []client.ServiceInstance
	if decodeError := json.Unmarshal([]byte(stdout), &listed); decodeError != nil || len(listed) != 1 || listed[0].Name != "orders-db" {
		t.Fatalf("list -o json: %v %+v", decodeError, listed)
	}
}

// list --application resolves a name the way every per-application command
// does and hands the platform the id on every page of the walk: a filter on
// the first page only would let the rest of the walk list the whole
// organisation. The table says which of the application's environments each
// service serves, and names the cluster from the instance read without a
// cluster listing.
func TestServicesListByApplicationFiltersOnThePlatform(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, stderr, runError := runServicesCommand(t, platform, "", "list", "--application", "storefront")
	if runError != nil {
		t.Fatalf("services list --application: %v\n%s", runError, stderr)
	}
	pages := platform.requests(http.MethodGet, "/service-admission/instances")
	if len(pages) != 2 {
		t.Fatalf("the walk must follow next_cursor past the empty first page, read %d pages", len(pages))
	}
	for _, page := range pages {
		query, _ := url.ParseQuery(page.query)
		if query.Get("application_id") != fakeServiceApplication {
			t.Errorf("every page must carry the application filter, got %q", page.query)
		}
	}
	output := stripANSICodes(stdout)
	if header := strings.SplitN(output, "\n", 3)[1]; !strings.Contains(header, "USED BY") {
		t.Errorf("--application adds a Used by column: %q", header)
	}
	row := ""
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "orders-db") {
			row = line
		}
	}
	for _, expected := range []string{"prod", "production", fakeServiceInstanceID} {
		if !strings.Contains(row, expected) {
			t.Errorf("the row should contain %q: %q", expected, row)
		}
	}
	if strings.Contains(stderr, "cluster names could not be read") {
		t.Errorf("the instance read names its cluster; no cluster listing is needed:\n%s", stderr)
	}
}

// A service consumer whose application is not deployed in its namespace yet
// has no environment: Used by names the namespace instead.
func TestServiceUsedByNamesTheNamespaceWithoutAnEnvironment(t *testing.T) {
	instance := client.ServiceInstance{Consumers: []client.ServiceInstanceConsumer{
		{ApplicationID: fakeServiceApplication, Namespace: "orders",
			Environment: &client.ServiceConsumerEnvironment{Name: "production", Role: "production"}},
		{ApplicationID: fakeServiceApplication, Namespace: "orders-staging"},
		{ApplicationID: "0a000000-0000-4000-8000-0000000000ff", Namespace: "other",
			Environment: &client.ServiceConsumerEnvironment{Name: "elsewhere"}},
	}}
	if got := serviceUsedBy(instance, fakeServiceApplication); got != "production, namespace orders-staging" {
		t.Errorf("serviceUsedBy = %q", got)
	}
	if got := serviceUsedBy(client.ServiceInstance{}, fakeServiceApplication); got != "-" {
		t.Errorf("no consumer of the application reads -, got %q", got)
	}
}

// A service whose shared user is off names its Secret without keys: get says
// there is no shared login instead of printing the command that would show one
// the server refuses.
func TestServicesGetSaysWhenAServiceHasNoSharedLogin(t *testing.T) {
	var out bytes.Buffer
	printServiceInstance(&out, &serviceNames{clustersLoaded: true, packagesLoaded: true, applicationsLoaded: true}, client.ServiceInstance{Name: "events", Connection: &client.ServiceConnection{Namespace: "events",
		Endpoints: []client.ServiceEndpoint{{Name: "client", Address: "nats://nats.events.svc.cluster.local:4222"}},
		Secret:    client.ServiceSecretReference{Name: "nats-credentials", Keys: []string{}}}})
	if !strings.Contains(out.String(), "Secret:    none to read: the service has no shared login") ||
		!strings.Contains(out.String(), "nats://nats.events.svc.cluster.local:4222") {
		t.Errorf("the output does not say the service has no shared login:\n%s", out.String())
	}
	if strings.Contains(out.String(), "--reveal") || strings.Contains(out.String(), "nats-credentials") {
		t.Errorf("the output still points at the shared login:\n%s", out.String())
	}
}

// A consumer's delivery prints under it with the platform's reason, and a
// consumer the platform reported none for (a platform from before delivery)
// prints nothing rather than claiming it is connected or not.
func TestServiceConnectionDeliveryPrintsTheStateAndReason(t *testing.T) {
	var out bytes.Buffer
	printServiceConnectionDelivery(&out, &client.ServiceConnectionDelivery{State: "pending", SecretName: "orders-db-connection",
		Variables: []string{"DATABASE_URL"}, Reason: "Delivered the next time the application deploys to this environment."})
	for _, expected := range []string{"Delivery: pending, Secret orders-db-connection - Delivered the next time", "Variables: DATABASE_URL"} {
		if !strings.Contains(out.String(), expected) {
			t.Errorf("delivery output lacks %q:\n%s", expected, out.String())
		}
	}
	out.Reset()
	printServiceConnectionDelivery(&out, &client.ServiceConnectionDelivery{State: "unsupported", Variables: []string{},
		Reason: "This application runs on another cluster than the service."})
	if got := out.String(); got != "      Delivery: unsupported - This application runs on another cluster than the service.\n" {
		t.Errorf("an unsupported delivery names no Secret and no variables, got %q", got)
	}
	out.Reset()
	printServiceConnectionDelivery(&out, nil)
	if out.Len() != 0 {
		t.Errorf("no reported delivery prints nothing, got %q", out.String())
	}
}

// The pickup prints under the delivery with what it means, a pickup this CLI
// does not know (a newer platform) prints as sent without failing, and the
// variables another source also defines print when there are any.
func TestServiceConnectionDeliveryPrintsPickupAndNameCollisions(t *testing.T) {
	var out bytes.Buffer
	printServiceConnectionDelivery(&out, &client.ServiceConnectionDelivery{State: "pending", SecretName: "orders-db-connection",
		Variables: []string{"DATABASE_URL"}, Pickup: "delivering", Reason: "The service is ready."})
	expected := "      Delivery: pending, Secret orders-db-connection - The service is ready.\n" +
		"      Pickup:   delivering (Ankra is writing the connection into the namespace; nothing is redeployed or restarted)\n" +
		"      Variables: DATABASE_URL\n"
	if got := out.String(); got != expected {
		t.Errorf("a known pickup prints with its meaning:\n got %q\nwant %q", got, expected)
	}

	out.Reset()
	printServiceConnectionDelivery(&out, &client.ServiceConnectionDelivery{State: "delivered", SecretName: "orders-db-connection",
		Variables: []string{"DATABASE_URL"}, Pickup: "warming_up"})
	if got := out.String(); !strings.Contains(got, "      Pickup:   warming_up\n") {
		t.Errorf("an unknown pickup prints as the platform sent it, without a meaning:\n%s", got)
	}

	out.Reset()
	printServiceConnectionDelivery(&out, &client.ServiceConnectionDelivery{State: "delivered", SecretName: "orders-db-connection",
		Variables: []string{"DATABASE_URL"}})
	if got := out.String(); strings.Contains(got, "Pickup") || strings.Contains(got, "Defined twice") {
		t.Errorf("no pickup and no collisions print no such lines:\n%s", got)
	}

	out.Reset()
	printServiceConnectionDelivery(&out, &client.ServiceConnectionDelivery{State: "pending", SecretName: "orders-db-connection",
		Variables: []string{"DATABASE_URL", "PGHOST"}, Pickup: "redeploy_needed", NameCollisions: []string{"DATABASE_URL", "PGHOST"}})
	if got := out.String(); !strings.Contains(got, "      Defined twice: DATABASE_URL, PGHOST (") {
		t.Errorf("name collisions print under the delivery:\n%s", got)
	}
	// A deploy does not always connect the workloads (a Job, a CronJob, a
	// workload marked deploy-overrides: none, a name defined twice), so the
	// meaning says usually and points at the reason, never that it will.
	if got := out.String(); !strings.Contains(got,
		"      Pickup:   redeploy_needed (left to a deploy, which usually connects the workloads to it; the reason says what is needed)\n") {
		t.Errorf("redeploy_needed must say a deploy usually connects it:\n%s", got)
	}
}

// ankra services get carries pickup and name_collisions through every output
// format, a pickup the CLI does not know included, and leaves both out of
// -o json when the platform sent neither.
func TestServicesGetCarriesPickupAndNameCollisions(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.connectionDelivery = map[string]any{"state": "pending", "secret_name": "orders-db-connection",
		"variables": []any{"DATABASE_URL"}, "reason": "Defined twice.", "pickup": "warming_up",
		"name_collisions": []any{"DATABASE_URL"}}
	stdout, _, runError := runServicesCommand(t, platform, "", "get", "orders-db")
	if runError != nil {
		t.Fatalf("an unknown pickup must not fail the command: %v", runError)
	}
	for _, expected := range []string{"Delivery: pending, Secret orders-db-connection - Defined twice.", "Pickup:   warming_up\n",
		"Defined twice: DATABASE_URL ("} {
		if !strings.Contains(stdout, expected) {
			t.Errorf("get output lacks %q:\n%s", expected, stdout)
		}
	}
	for _, format := range []string{"json", "yaml"} {
		stdout, _, runError = runServicesCommand(t, platform, "", "get", fakeServiceInstanceID, "-o", format)
		if runError != nil {
			t.Fatal(runError)
		}
		for _, expected := range []string{"pickup", "warming_up", "name_collisions"} {
			if !strings.Contains(stdout, expected) {
				t.Errorf("-o %s lacks %q:\n%s", format, expected, stdout)
			}
		}
	}

	platform.connectionDelivery = nil
	stdout, _, runError = runServicesCommand(t, platform, "", "get", fakeServiceInstanceID, "-o", "json")
	if runError != nil {
		t.Fatal(runError)
	}
	var instance map[string]any
	if decodeError := json.Unmarshal([]byte(stdout), &instance); decodeError != nil {
		t.Fatal(decodeError)
	}
	delivery := instance["consumers"].([]any)[0].(map[string]any)["connection_delivery"].(map[string]any)
	for _, absent := range []string{"pickup", "name_collisions"} {
		if _, present := delivery[absent]; present {
			t.Errorf("-o json invents %s the platform did not send: %v", absent, delivery)
		}
	}
}

// A service named by its name prints what the same service named by its id
// prints, in every output format. The inventory a name resolves through
// leaves out how each consumer receives the connection and the
// disconnections in progress, and 'services connect' and 'services
// disconnect' both end by telling the reader to follow those with 'services
// get <name>'. So the named service is read once more, by its id.
func TestServicesGetByNameShowsWhatAReadByIDShows(t *testing.T) {
	for _, format := range []string{"", "json", "yaml"} {
		platform := newFakeServicesPlatform(t)
		platform.connectionDelivery = map[string]any{"state": "delivered", "secret_name": "orders-db-connection",
			"variables": []any{"DATABASE_URL"}, "reason": "No running workload references orders-db-connection.",
			"pickup": "redeploy_needed"}
		platform.instanceDisconnections = map[string]any{"state": "known", "items": []any{map[string]any{
			"id": "d15c0000-0000-4000-8000-0000000000aa", "consumer_id": "0b7c4d19-0d7a-4c55-a6f4-2f1f4a9b1cff",
			"application_id": fakeServiceApplication, "cluster_id": fakeServiceClusterID, "namespace": "orders-old",
			"phase": "draining", "requested_at": "2026-11-01T09:00:00Z", "phase_changed_at": "2026-11-01T09:00:00Z",
			"keeps_connection_secret": true}}}
		byName, byID := []string{"get", "orders-db"}, []string{"get", fakeServiceInstanceID}
		if format != "" {
			byName, byID = append(byName, "-o", format), append(byID, "-o", format)
		}
		named, _, namedError := runServicesCommand(t, platform, "", byName...)
		if namedError != nil {
			t.Fatalf("format %q: get by name: %v", format, namedError)
		}
		if reads := platform.requests(http.MethodGet, "/instances/"+fakeServiceInstanceID); len(reads) != 1 {
			t.Errorf("format %q: a service named by name must be read once by id, got %d reads", format, len(reads))
		}
		identified, _, identifiedError := runServicesCommand(t, platform, "", byID...)
		if identifiedError != nil {
			t.Fatalf("format %q: get by id: %v", format, identifiedError)
		}
		if reads := platform.requests(http.MethodGet, "/instances/"+fakeServiceInstanceID); len(reads) != 2 {
			t.Errorf("format %q: a service named by id is read once, got %d reads over both commands", format, len(reads))
		}
		if named != identified {
			t.Errorf("format %q: named by name and by id must print the same record.\nby name:\n%s\nby id:\n%s", format, named, identified)
		}
		for _, expected := range []string{"redeploy_needed", "orders-db-connection", "draining", "orders-old"} {
			if !strings.Contains(named, expected) {
				t.Errorf("format %q: get by name lacks %q:\n%s", format, expected, named)
			}
		}
	}
}

// A read of the one service that fails after its name was found is the
// command's failure: the inventory row alone would print a service without
// its deliveries and say nothing about what it left out.
func TestServicesGetByNameFailsWhenTheServiceCannotBeRead(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.instanceReadStatus = http.StatusServiceUnavailable
	stdout, _, runError := runServicesCommand(t, platform, "", "get", "orders-db")
	if runError == nil {
		t.Fatalf("a failed read of the service must fail the command, printed:\n%s", stdout)
	}
	if strings.Contains(stdout, "Consumers:") {
		t.Errorf("no partial record may be printed when the service could not be read:\n%s", stdout)
	}
}

// An application no service serves answers an empty listing, which says so
// and where to add one, and exits 0. -o json is an empty list.
func TestServicesListByApplicationSaysWhenNoneServeIt(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	const otherApplication = "0a000000-0000-4000-8000-0000000000ff"
	stdout, _, runError := runServicesCommand(t, platform, "", "list", "--application", otherApplication)
	if runError != nil {
		t.Fatalf("services list --application: %v", runError)
	}
	if !strings.Contains(stdout, "No managed services serve application "+otherApplication) ||
		!strings.Contains(stdout, "ankra services setup") {
		t.Errorf("an empty listing should say so and where to add one:\n%s", stdout)
	}
	stdout, _, runError = runServicesCommand(t, platform, "", "list", "--application", otherApplication, "-o", "json")
	if runError != nil {
		t.Fatalf("services list --application -o json: %v", runError)
	}
	if strings.TrimSpace(stdout) != "[]" {
		t.Errorf("-o json of an empty listing is [], got %q", stdout)
	}
}

// A platform that ignores the application filter answers every service;
// the command keeps only those whose plan serves the application, rather
// than listing the whole organisation as if it did.
func TestServicesListByApplicationChecksTheFilterItself(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.ignoreInstanceFilters = true
	const otherApplication = "0a000000-0000-4000-8000-0000000000ff"
	stdout, _, runError := runServicesCommand(t, platform, "", "list", "--application", otherApplication)
	if runError != nil {
		t.Fatalf("services list --application: %v", runError)
	}
	if strings.Contains(stdout, "orders-db") || !strings.Contains(stdout, "No managed services serve application "+otherApplication) {
		t.Errorf("a service that does not serve the application must not be listed:\n%s", stdout)
	}
	stdout, _, runError = runServicesCommand(t, platform, "", "list", "--application", fakeServiceApplication)
	if runError != nil || !strings.Contains(stdout, "orders-db") {
		t.Errorf("the service that serves the application stays listed: %v\n%s", runError, stdout)
	}
}

// An application reference that names nothing is refused before the
// inventory is read: an unknown name exits 3, an empty one exits 2.
func TestServicesListByApplicationRefusesAnUnknownApplication(t *testing.T) {
	cases := []struct {
		reference string
		wantExit  int
		wantText  string
	}{
		{"checkout", exitNotFound, `no application named "checkout"`},
		{"  ", exitUsage, "an application id or name is required"},
	}
	for _, testCase := range cases {
		platform := newFakeServicesPlatform(t)
		_, _, runError := runServicesCommand(t, platform, "", "list", "--application", testCase.reference)
		if runError == nil {
			t.Fatalf("--application %q: expected an error", testCase.reference)
		}
		if got := exitCodeFor(runError); got != testCase.wantExit || !strings.Contains(runError.Error(), testCase.wantText) {
			t.Errorf("--application %q: exit %d %q, want exit %d with %q", testCase.reference, got, runError.Error(), testCase.wantExit, testCase.wantText)
		}
		if pages := platform.requests(http.MethodGet, "/service-admission/instances"); len(pages) != 0 {
			t.Errorf("--application %q: the inventory must not be read", testCase.reference)
		}
	}
}

// --cluster travels to the platform as its cluster filter, on every page.
func TestServicesListByClusterFiltersOnThePlatform(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	if _, _, runError := runServicesCommand(t, platform, "", "list", "--cluster", fakeServiceClusterID); runError != nil {
		t.Fatalf("services list --cluster: %v", runError)
	}
	pages := platform.requests(http.MethodGet, "/service-admission/instances")
	if len(pages) != 2 {
		t.Fatalf("expected the two-page walk, read %d pages", len(pages))
	}
	for _, page := range pages {
		query, _ := url.ParseQuery(page.query)
		if query.Get("cluster_id") != fakeServiceClusterID || query.Has("application_id") {
			t.Errorf("every page must carry the cluster filter and nothing else, got %q", page.query)
		}
	}
}

// Retiring deletes data: without --acknowledge-data-loss neither delete nor
// retirements confirm prepares or confirms anything.
func TestServicesRetirementRequiresTheAcknowledgement(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	for _, arguments := range [][]string{
		{"delete", "orders-db", "--yes"},
		{"retirements", "confirm", "orders-db", fakeServiceRetirementID, "--digest", fakeServiceRetirementDigest, "--yes"},
	} {
		_, _, runError := runServicesCommand(t, platform, "y\n", arguments...)
		if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--acknowledge-data-loss") {
			t.Fatalf("%v: expected a usage refusal naming --acknowledge-data-loss, got %v", arguments, runError)
		}
	}
	_, _, runError := runServicesCommand(t, platform, "", "delete", "orders-db", "--acknowledge-data-loss", "--yes", "--wait", "--timeout", "0s")
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--timeout") {
		t.Fatalf("a --wait that cannot wait must be a usage error, got %v", runError)
	}
	if prepares := platform.requests(http.MethodPost, "/retirements"); len(prepares) != 0 {
		t.Errorf("an unacknowledged retirement was prepared")
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Errorf("an unacknowledged retirement was confirmed")
	}
}

// delete prepares the retirement for the generation and consumers it read,
// with the acknowledgement, shows the plan, and confirms its digest.
func TestServicesDeletePreparesAndConfirmsTheRetirement(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, _, runError := runServicesCommand(t, platform, "", "delete", "orders-db", "--acknowledge-data-loss", "--yes")
	if runError != nil {
		t.Fatal(runError)
	}
	prepares := platform.requests(http.MethodPost, "/retirements")
	if len(prepares) != 1 {
		t.Fatalf("expected one prepare, got %d", len(prepares))
	}
	if prepares[0].body != `{"expected_generation":2,"disconnect_consumer_ids":["`+fakeServiceConsumerID+`"],"acknowledge_data_loss":true}` {
		t.Errorf("unexpected prepare body %s", prepares[0].body)
	}
	confirms := platform.requests(http.MethodPost, "/retirements/"+fakeServiceRetirementID+"/confirm")
	if len(confirms) != 1 || confirms[0].body != `{"digest":"`+fakeServiceRetirementDigest+`"}` {
		t.Fatalf("expected one confirm with the reviewed digest, got %+v", confirms)
	}
	for _, expected := range []string{"Stack orders-db", "addon postgresql-orders-db", "Namespace orders-db, with everything in it",
		"deployments/debug-shell", "postgresql-1  created by the service, storage class local-path, volume pvc-123, reclaim Retain",
		"cloudnative-pg (CloudNativePG operator)", "no export is offered", fakeServiceRetirementDigest, "is being retired"} {
		if !strings.Contains(stdout, expected) {
			t.Errorf("delete output lacks %q:\n%s", expected, stdout)
		}
	}
}

func TestServicesDeleteDeclinedRemovesNothing(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	_, stderr, runError := runServicesCommand(t, platform, "n\n", "delete", "orders-db", "--acknowledge-data-loss")
	if !errors.Is(runError, errCancelled) {
		t.Fatalf("expected cancelled, got %v", runError)
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatalf("a declined retirement was confirmed")
	}
	if !strings.Contains(stderr, "ankra services retirements confirm "+fakeServiceInstanceID+" "+fakeServiceRetirementID) {
		t.Errorf("a declined delete must say how to confirm the open review later:\n%s", stderr)
	}
}

// A retirement the caller prepared earlier whose answer was lost is found by
// walking the pending listing to its end - past an empty page that still
// carries a cursor - and resumed instead of preparing another.
func TestServicesDeleteResumesAPendingRetirementAcrossPages(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.pendingPages = [][]map[string]any{{}, {fakeServiceRetirement("pending")}}
	stdout, _, runError := runServicesCommand(t, platform, "", "delete", "orders-db", "--acknowledge-data-loss", "--yes")
	if runError != nil {
		t.Fatal(runError)
	}
	listings := platform.requests(http.MethodGet, "/retirements")
	if len(listings) != 2 || !strings.Contains(listings[0].query, "state=pending") || !strings.Contains(listings[1].query, "after=cursor-1") {
		t.Fatalf("expected the pending listing to follow next_cursor, got %+v", listings)
	}
	if prepares := platform.requests(http.MethodPost, "/retirements"); len(prepares) != 0 {
		t.Fatalf("a pending retirement was found, yet another was prepared")
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 1 {
		t.Fatalf("expected the resumed retirement to be confirmed once, got %d", len(confirms))
	}
	if !strings.Contains(stdout, "Resuming the retirement review you prepared") {
		t.Errorf("a resumed review must say so:\n%s", stdout)
	}

	platform = newFakeServicesPlatform(t)
	platform.pendingPages = [][]map[string]any{{}, {fakeServiceRetirement("pending")}}
	if _, _, runError = runServicesCommand(t, platform, "", "delete", "orders-db", "--acknowledge-data-loss", "--new-review", "--review-only"); runError != nil {
		t.Fatal(runError)
	}
	if prepares := platform.requests(http.MethodPost, "/retirements"); len(prepares) != 1 {
		t.Fatalf("--new-review must prepare a fresh retirement, got %d prepares", len(prepares))
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatalf("--review-only confirmed a retirement")
	}
}

func TestServicesRetirementsListFollowsTheCursor(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	second := fakeServiceRetirement("pending")
	second["id"] = "0b7c4d1a-5b2e-4c9d-8e1f-0a2b3c4d5e70"
	platform.pendingPages = [][]map[string]any{{fakeServiceRetirement("pending")}, {}, {second}}
	stdout, _, runError := runServicesCommand(t, platform, "", "retirements", "list", "orders-db", "--state", "pending", "-o", "json")
	if runError != nil {
		t.Fatal(runError)
	}
	var listed []client.ServiceRetirement
	if decodeError := json.Unmarshal([]byte(stdout), &listed); decodeError != nil {
		t.Fatalf("%v\n%s", decodeError, stdout)
	}
	if len(listed) != 2 || listed[1].ID != "0b7c4d1a-5b2e-4c9d-8e1f-0a2b3c4d5e70" {
		t.Fatalf("expected both pages' retirements, got %+v", listed)
	}
	if listings := platform.requests(http.MethodGet, "/retirements"); len(listings) != 3 {
		t.Errorf("expected three pages read, got %d", len(listings))
	}
}

// --wait follows a confirmed retirement until it settles and names every
// volume still holding the service's data.
func TestServicesDeleteWaitsForTheRetirementToSettle(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.retirementStates = []string{"in_progress", "in_progress", "settled"}
	stdout, stderr, runError := runServicesCommand(t, platform, "", "delete", "orders-db", "--acknowledge-data-loss", "--yes", "--wait")
	if runError != nil {
		t.Fatal(runError)
	}
	if !strings.Contains(stdout, "settled") || !strings.Contains(stdout, "STILL HOLDING DATA: pvc-123") {
		t.Errorf("a settled retirement must name the retained volume:\n%s", stdout)
	}
	if !strings.Contains(stderr, "in_progress (dispose_data)") {
		t.Errorf("--wait must report progress on stderr:\n%s", stderr)
	}

	platform = newFakeServicesPlatform(t)
	platform.retirementStates = []string{"settled"}
	platform.settledOutcome = "disposal_unknown"
	_, _, runError = runServicesCommand(t, platform, "", "delete", "orders-db", "--acknowledge-data-loss", "--yes", "--wait")
	if runError == nil || !strings.Contains(runError.Error(), "disposal_unknown") || exitCodeFor(runError) != exitError {
		t.Fatalf("a retirement that did not settle retired must fail, got %v", runError)
	}

	// Released, but the data remains (cluster ankra-otrxtu.2): outcome stays
	// "retired", so the retirement succeeded and exits 0 as released scripts
	// expect, but data_disposal is never read as a plain retirement: the
	// volumes, when Ankra looked and the Ankra CLI commands are printed.
	platform = newFakeServicesPlatform(t)
	platform.retirementStates = []string{"settled"}
	platform.settledDataDisposal = "data_kept"
	stdout, _, runError = runServicesCommand(t, platform, "", "delete", "orders-db", "--acknowledge-data-loss", "--yes", "--wait")
	if runError != nil {
		t.Fatalf("a retirement that released the name must succeed even when its data remains, got %v", runError)
	}
	for _, expected := range []string{"DATA KEPT", "when Ankra looked (2026-10-22T09:00:00Z)", "Held data when Ankra looked (2026-10-22T09:00:00Z) (it does not check again): pvc-123",
		"Cluster " + fakeServiceClusterID + ", namespace orders-db", "status.phase is Released", "The name is released, but the service's data may remain",
		"ankra cluster describe pv pvc-123 --cluster " + fakeServiceClusterID, "persistentVolumeReclaimPolicy"} {
		if !strings.Contains(stdout, expected) {
			t.Errorf("a retirement that kept the data must print %q:\n%s", expected, stdout)
		}
	}
	if strings.Contains(stdout, "kubectl") {
		t.Errorf("the next step must use the Ankra CLI, never kubectl:\n%s", stdout)
	}

	// Settled with no outcome is not a success.
	platform = newFakeServicesPlatform(t)
	platform.retirementStates = []string{"settled"}
	platform.settledOutcome = ""
	_, _, runError = runServicesCommand(t, platform, "", "delete", "orders-db", "--acknowledge-data-loss", "--yes", "--wait")
	if runError == nil || !strings.Contains(runError.Error(), "without an outcome") {
		t.Fatalf("a retirement settled without an outcome must fail, got %v", runError)
	}

	// An outcome this CLI does not know claims nothing about the name.
	platform = newFakeServicesPlatform(t)
	platform.retirementStates = []string{"settled"}
	platform.settledOutcome = "retired_somehow_else"
	_, _, runError = runServicesCommand(t, platform, "", "delete", "orders-db", "--acknowledge-data-loss", "--yes", "--wait")
	if runError == nil || !strings.Contains(runError.Error(), "does not recognise") || strings.Contains(runError.Error(), "stay in place") {
		t.Fatalf("an unknown outcome must not be reported as keeping the name, got %v", runError)
	}
}

// An outcome that says the data may remain is said even when the details
// could not be read, and nothing is said for any other outcome.
func TestServiceKeptDataIsSaidForEveryOutcomeThatMayLeaveData(t *testing.T) {
	var out strings.Builder
	unconfirmed, kept, complete := "unconfirmed", "data_kept", "complete"
	printServiceKeptData(&out, "retired", &unconfirmed, nil, "")
	if !strings.Contains(out.String(), "DATA NOT CONFIRMED GONE") || !strings.Contains(out.String(), "Check the service's cluster") {
		t.Fatalf("unreadable details: %q", out.String())
	}
	// A partial list is never printed as the whole answer, and no command
	// is offered for a cluster nobody could read.
	out.Reset()
	printServiceKeptData(&out, "retired", &unconfirmed, &client.ServiceRetirementKeptData{Namespace: "orders-db", Complete: false}, "")
	if !strings.Contains(out.String(), "could not name every volume") || !strings.Contains(out.String(), "Cluster not known") ||
		!strings.Contains(out.String(), "No command is offered") {
		t.Fatalf("partial details: %q", out.String())
	}
	// A disposal this CLI does not know is never read as the data gone.
	out.Reset()
	partially := "partially_kept"
	printServiceKeptData(&out, "retired", &partially, nil, "")
	if !strings.Contains(out.String(), "DATA NOT CONFIRMED GONE") {
		t.Fatalf("unknown disposal: %q", out.String())
	}
	// Nothing is said for a complete disposal, an older platform that sends
	// none, or any outcome that kept the name.
	for _, testCase := range []struct {
		outcome  string
		disposal *string
	}{{"retired", &complete}, {"retired", nil}, {"disposal_unknown", &kept}, {"removal_failed", &kept}, {"refused", &kept}, {"interrupted", &kept}} {
		out.Reset()
		printServiceKeptData(&out, testCase.outcome, testCase.disposal, &client.ServiceRetirementKeptData{RetainedVolumes: []string{"pvc-123"}}, "")
		if out.Len() != 0 {
			t.Errorf("%s printed kept data: %q", testCase.outcome, out.String())
		}
	}
	if !client.ServiceRetirementReleasedName("retired") || client.ServiceRetirementReleasedName("disposal_unknown") {
		t.Error("released-name outcomes")
	}
}

// retirements confirm needs the acknowledgement too, refuses a digest that is
// not the review's, and otherwise confirms the stored digest.
func TestServicesRetirementsConfirm(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	_, _, runError := runServicesCommand(t, platform, "", "retirements", "confirm", "orders-db", fakeServiceRetirementID,
		"--acknowledge-data-loss", "--digest", "sha256:"+strings.Repeat("0", 64), "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "not the plan you reviewed") {
		t.Fatalf("expected a digest mismatch refusal, got %v", runError)
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatal("a mismatched digest was confirmed")
	}
	stdout, _, runError := runServicesCommand(t, platform, "y\n", "retirements", "confirm", "orders-db", fakeServiceRetirementID,
		"--acknowledge-data-loss", "--digest", fakeServiceRetirementDigest)
	if runError != nil {
		t.Fatal(runError)
	}
	confirms := platform.requests(http.MethodPost, "/confirm")
	if len(confirms) != 1 || !strings.Contains(confirms[0].body, fakeServiceRetirementDigest) {
		t.Fatalf("expected one confirm with the reviewed digest, got %+v", confirms)
	}
	if !strings.Contains(stdout, "is being retired") {
		t.Errorf("unexpected output:\n%s", stdout)
	}
}

func TestServicesPolicySetNeedsTheRevisionToReplace(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	_, _, runError := runServicesCommand(t, platform, "", "policy", "set", "--cluster", fakeServiceClusterID,
		"--region", "eu-west-1", "--data-boundary", "eu")
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--revision 3") {
		t.Fatalf("replacing a policy without --revision must be refused naming it, got %v", runError)
	}
	if puts := platform.requests(http.MethodPut, "/cluster-policies/"+fakeServiceClusterID); len(puts) != 0 {
		t.Fatal("a policy was replaced without its revision")
	}
	if _, _, runError = runServicesCommand(t, platform, "", "policy", "set", "--cluster", fakeServiceClusterID,
		"--region", "eu-west-1", "--data-boundary", "eu", "--revision", "3"); runError != nil {
		t.Fatal(runError)
	}
	puts := platform.requests(http.MethodPut, "/cluster-policies/"+fakeServiceClusterID)
	if len(puts) != 1 || puts[0].body != `{"expected_revision":3,"region":"eu-west-1","data_boundary":"eu","local_only":false}` {
		t.Fatalf("unexpected policy write %+v", puts)
	}

	platform = newFakeServicesPlatform(t)
	platform.policyMissing = true
	_, _, runError = runServicesCommand(t, platform, "", "policy", "get", "--cluster", fakeServiceClusterID)
	if runError == nil || exitCodeFor(runError) != exitNotFound {
		t.Fatalf("a missing policy reads as not found, got %v", runError)
	}
	if _, _, runError = runServicesCommand(t, platform, "", "policy", "set", "--cluster", fakeServiceClusterID,
		"--region", "eu-north-1", "--data-boundary", "eu"); runError != nil {
		t.Fatalf("creating a policy needs no revision: %v", runError)
	}
}

// The global --org flag scopes these commands like every other: the
// override header rides every managed-services request.
func TestServicesHonourTheOrgFlag(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	withTempHome(t)
	setMockClient(t, platform.client())
	servicesCommand, _, findError := rootCmd.Find([]string{"services", "packages", "list"})
	if findError != nil {
		t.Fatal(findError)
	}
	t.Cleanup(func() {
		resetServicesFlags(rootCmd)
		resetServicesFlags(servicesCommand)
	})
	var stdout bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stdout)
	rootCmd.SetIn(strings.NewReader(""))
	rootCmd.SetArgs([]string{"services", "packages", "list", "--org", fakeServiceOrganisation, "-o", "json"})
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetIn(nil)
		rootCmd.SetArgs(nil)
	})
	if runError := rootCmd.Execute(); runError != nil {
		t.Fatalf("%v\n%s", runError, stdout.String())
	}
	catalogue := platform.requests(http.MethodGet, "/api/v1/org/service-packages")
	if len(catalogue) == 0 {
		t.Fatal("the catalogue was not read")
	}
	for _, request := range catalogue {
		if request.organisation != fakeServiceOrganisation {
			t.Errorf("expected X-Ankra-Organisation-Id %s, got %q", fakeServiceOrganisation, request.organisation)
		}
	}
}

func resetServicesFlags(command *cobra.Command) {
	command.Flags().VisitAll(resetFlagToDefault)
	command.PersistentFlags().VisitAll(resetFlagToDefault)
}

func TestCollectServicePagesStopsOnARepeatedCursor(t *testing.T) {
	cursor := "same"
	calls := 0
	_, collectError := collectServicePages(func(string) ([]int, *string, error) {
		calls++
		return []int{calls}, &cursor, nil
	})
	if collectError == nil || !strings.Contains(collectError.Error(), "twice") || calls != 2 {
		t.Fatalf("expected a repeated cursor to stop the walk after two pages, got %v after %d", collectError, calls)
	}
}

func TestResolveServiceInstanceRefusesAnAmbiguousName(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	previousClient := apiClient
	twin := fakeServiceInstance()
	twin["id"] = "c9b96bb8-0000-4000-8000-0000000000aa"
	twin["cluster_id"] = "c1a2b3c4-0000-4000-8000-0000000000bb"
	apiClient = adaptMockClient(&twinInstancesClient{Client: platform.client(), items: []map[string]any{fakeServiceInstance(), twin}})
	t.Cleanup(func() { apiClient = adaptMockClient(previousClient) })
	command := newServicesGetCommand()
	_, resolveError := resolveServiceInstance(command, "orders-db")
	if resolveError == nil || exitCodeFor(resolveError) != exitUsage || !strings.Contains(resolveError.Error(), "--cluster") {
		t.Fatalf("expected an ambiguity refusal naming --cluster, got %v", resolveError)
	}
}

// A command that names no service says so before --cluster is read, so a
// cluster that does not resolve never hides the missing name.
func TestResolveServiceInstanceRefusesABlankReferenceBeforeReadingTheCluster(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	previousClient := apiClient
	apiClient = platform.client()
	t.Cleanup(func() { apiClient = previousClient })
	command := newServicesGetCommand()
	if flagError := command.Flags().Set("cluster", "no-such-cluster"); flagError != nil {
		t.Fatal(flagError)
	}
	_, resolveError := resolveServiceInstance(command, "  ")
	if resolveError == nil || exitCodeFor(resolveError) != exitUsage || !strings.Contains(resolveError.Error(), "a service name or id is required") {
		t.Fatalf("expected the blank reference refused before the cluster is read, got %v", resolveError)
	}
}

// twinInstancesClient answers the inventory with a fixed page.
type twinInstancesClient struct {
	*client.Client
	items []map[string]any
}

func (twins *twinInstancesClient) ListServiceInstances(_ context.Context, _ client.ServiceInstanceListOptions) (*client.ServiceInstancePage, error) {
	encoded, _ := json.Marshal(map[string]any{"items": twins.items, "next_cursor": nil})
	var page client.ServiceInstancePage
	return &page, json.Unmarshal(encoded, &page)
}

// A confirmation the platform refuses as a conflict (the review expired, or
// what it was resolved from changed) says that nothing was set up and how to
// review the current plan.
func TestServicesSetupExplainsAConfirmConflict(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.reviewChanged = true
	_, _, runError := runServicesCommand(t, platform, "",
		"setup", "orders-db", "--package", "postgresql", "--cluster", fakeServiceClusterID, "--consumer", fakeServiceConsumerID, "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "Service review has changed") ||
		!strings.Contains(runError.Error(), "nothing was set up") || !strings.Contains(runError.Error(), "ankra services setup orders-db") {
		t.Fatalf("expected the platform's conflict with the way forward, got %v", runError)
	}
	_, _, runError = runServicesCommand(t, platform, "", "reviews", "confirm", fakeServiceReviewID, "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "nothing was set up") {
		t.Fatalf("reviews confirm must explain the conflict too, got %v", runError)
	}
}

// bind names an existing binding of the same namespace instead of letting
// the platform answer a bare conflict, and creates a new one otherwise.
func TestServicesConsumersBindNamesAnExistingBinding(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	_, _, runError := runServicesCommand(t, platform, "", "consumers", "bind",
		"--application", fakeServiceApplication, "--cluster", fakeServiceClusterID, "--namespace", "orders")
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), fakeServiceConsumerID) ||
		!strings.Contains(runError.Error(), "--revision 4") {
		t.Fatalf("expected a refusal naming the existing binding and its revision, got %v", runError)
	}
	if binds := platform.requests(http.MethodPost, "/service-admission/consumers"); len(binds) != 0 {
		t.Fatal("an existing binding was bound again")
	}

	stdout, _, runError := runServicesCommand(t, platform, "", "consumers", "bind",
		"--application", fakeServiceApplication, "--cluster", fakeServiceClusterID, "--namespace", "billing", "--allow-planned")
	if runError != nil {
		t.Fatal(runError)
	}
	binds := platform.requests(http.MethodPost, "/service-admission/consumers")
	if len(binds) != 1 || binds[0].body != `{"application_id":"`+fakeServiceApplication+`","cluster_id":"`+fakeServiceClusterID+
		`","namespace":"billing","allow_planned":true,"local_only":false,"expected_revision":0}` {
		t.Fatalf("unexpected bind requests %+v", binds)
	}
	if !strings.Contains(stdout, "--consumer 0b7c4d19-0d7a-4c55-a6f4-2f1f4a9b1c99") {
		t.Errorf("bind must print the consumer id setup takes:\n%s", stdout)
	}

	if _, _, runError = runServicesCommand(t, platform, "", "consumers", "bind",
		"--application", fakeServiceApplication, "--cluster", fakeServiceClusterID, "--namespace", "orders", "--revision", "4", "--local-only"); runError != nil {
		t.Fatalf("changing an existing binding with its revision must go through: %v", runError)
	}
	// The change names only --local-only: the binding's allow_planned (true)
	// is kept rather than reset to the flag's default.
	binds = platform.requests(http.MethodPost, "/service-admission/consumers")
	if len(binds) != 2 || binds[1].body != `{"application_id":"`+fakeServiceApplication+`","cluster_id":"`+fakeServiceClusterID+
		`","namespace":"orders","allow_planned":true,"local_only":true,"expected_revision":4}` {
		t.Fatalf("a change must keep settings it does not name, got %+v", binds)
	}
}

// --wait waits only on a running retirement: one that is not running is
// reported at once, and one still running when the budget ends exits with
// the wait code.
func TestServicesRetirementWaitStopsOnStatesItCannotWaitOut(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.retirementStates = []string{"expired"}
	_, _, runError := runServicesCommand(t, platform, "", "delete", "orders-db", "--acknowledge-data-loss", "--yes", "--wait")
	if runError == nil || exitCodeFor(runError) != exitError || !strings.Contains(runError.Error(), "not running") {
		t.Fatalf("a retirement that is not running must be reported at once, got %v", runError)
	}
	if platform.retirementReads != 1 {
		t.Errorf("expected one read, got %d", platform.retirementReads)
	}

	platform = newFakeServicesPlatform(t)
	platform.retirementStates = []string{"in_progress"}
	_, _, runError = runServicesCommand(t, platform, "", "delete", "orders-db", "--acknowledge-data-loss", "--yes", "--wait", "--timeout", "30ms")
	if runError == nil || exitCodeFor(runError) != exitWaitTimeout || !strings.Contains(runError.Error(), "still in_progress") {
		t.Fatalf("a retirement still running at the deadline must exit with the wait code, got %v", runError)
	}
}

// retirements confirm confirms only a review the platform says is pending.
func TestServicesRetirementsConfirmOnlyConfirmsAPendingReview(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.retirementStates = []string{"withdrawn"}
	_, _, runError := runServicesCommand(t, platform, "", "retirements", "confirm", "orders-db", fakeServiceRetirementID,
		"--acknowledge-data-loss", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "only a pending retirement review can be confirmed") {
		t.Fatalf("expected a refusal for a state that is not pending, got %v", runError)
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatal("a retirement that is not pending was confirmed")
	}
}

// A binding listing that cannot be read does not block the bind, but says
// that the duplicate check was skipped.
func TestServicesConsumersBindNotesASkippedDuplicateCheck(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.consumersUnreadable = true
	_, stderr, runError := runServicesCommand(t, platform, "", "consumers", "bind",
		"--application", fakeServiceApplication, "--cluster", fakeServiceClusterID, "--namespace", "orders")
	if runError != nil {
		t.Fatal(runError)
	}
	if binds := platform.requests(http.MethodPost, "/service-admission/consumers"); len(binds) != 1 {
		t.Fatalf("the bind must still be sent, got %d", len(binds))
	}
	if !strings.Contains(stderr, "is already bound was not checked") {
		t.Errorf("a skipped duplicate check must be said on stderr:\n%s", stderr)
	}
}

// An id-shaped reference the platform does not know is searched as a name
// too (service names may look like ids), and the answer names both.
func TestServicesGetUnknownIDSaysIDOrName(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	_, _, runError := runServicesCommand(t, platform, "", "get", "abcdef12-0000-4000-8000-000000000099")
	if runError == nil || exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "no service with the id or name") {
		t.Fatalf("expected a not-found naming id or name, got %v", runError)
	}
	if reads := platform.requests(http.MethodGet, "/instances/abcdef12-0000-4000-8000-000000000099"); len(reads) != 1 {
		t.Errorf("the id must be read as an id first, got %d reads", len(reads))
	}
}

// Every secret input the chosen mode uses must be supplied, and only those.
func TestServicesSetupChecksRequiredSecretInputs(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.packageSecrets = []any{
		map[string]any{"name": "admin_password", "modes": []any{"customer"}},
		map[string]any{"name": "hosted_token", "modes": []any{"hosted"}},
	}
	base := []string{"setup", "orders-db", "--package", "postgresql", "--cluster", fakeServiceClusterID, "--consumer", fakeServiceConsumerID, "--yes"}
	_, _, runError := runServicesCommand(t, platform, "", base...)
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--secret-reference admin_password=") {
		t.Fatalf("a missing required secret input must be refused naming it, got %v", runError)
	}
	_, _, runError = runServicesCommand(t, platform, "", append(base,
		"--secret-reference", "admin_password=9e000000-0000-4000-8000-000000000017",
		"--secret-reference", "hosted_token=9e000000-0000-4000-8000-000000000018")...)
	if runError == nil || !strings.Contains(runError.Error(), "not used in customer mode") {
		t.Fatalf("a secret input the mode does not use must be refused, got %v", runError)
	}
	if prepares := platform.requests(http.MethodPost, "/reviews"); len(prepares) != 0 {
		t.Fatal("a refused setup stored a review")
	}
	if _, _, runError = runServicesCommand(t, platform, "", append(base,
		"--secret-reference", "admin_password=9e000000-0000-4000-8000-000000000017")...); runError != nil {
		t.Fatalf("a setup that supplies the mode's secret inputs must go through: %v", runError)
	}
	prepares := platform.requests(http.MethodPost, "/reviews")
	if len(prepares) != 1 || !strings.Contains(prepares[0].body, `"secret_references":{"admin_password":"9e000000-0000-4000-8000-000000000017"}`) {
		t.Fatalf("unexpected prepare %+v", prepares)
	}
}

// A change to a binding whose current settings cannot be read is refused
// unless both settings are named, since one left out would be reset.
func TestServicesConsumersBindRefusesABlindChange(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.consumersUnreadable = true
	_, _, runError := runServicesCommand(t, platform, "", "consumers", "bind",
		"--application", fakeServiceApplication, "--cluster", fakeServiceClusterID, "--namespace", "orders", "--revision", "4", "--local-only")
	if runError == nil || !strings.Contains(runError.Error(), "pass both --allow-planned") {
		t.Fatalf("expected a refusal asking for both settings, got %v", runError)
	}
	if binds := platform.requests(http.MethodPost, "/service-admission/consumers"); len(binds) != 0 {
		t.Fatal("a blind change was sent")
	}
	if _, _, runError = runServicesCommand(t, platform, "", "consumers", "bind",
		"--application", fakeServiceApplication, "--cluster", fakeServiceClusterID, "--namespace", "orders", "--revision", "4",
		"--local-only", "--allow-planned=false"); runError != nil {
		t.Fatalf("a change naming both settings must go through: %v", runError)
	}
}

// --cluster holds for a service named by id as it does for a name.
func TestServicesGetByIDHonoursCluster(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	_, _, runError := runServicesCommand(t, platform, "", "get", fakeServiceInstanceID, "--cluster", "c1a2b3c4-0000-4000-8000-0000000000bb")
	if runError == nil || exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "runs on cluster "+fakeServiceClusterID) {
		t.Fatalf("a service on another cluster must not be returned, got %v", runError)
	}
	if _, _, runError = runServicesCommand(t, platform, "", "get", fakeServiceInstanceID, "--cluster", fakeServiceClusterID); runError != nil {
		t.Fatalf("the matching cluster must resolve: %v", runError)
	}
}

// unbind reads the binding's current revision, asks first, and removes the
// binding at that revision; a decline removes nothing.
func TestServicesConsumersUnbindRemovesAtTheCurrentRevision(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	_, _, runError := runServicesCommand(t, platform, "n\n", "consumers", "unbind", fakeServiceConsumerID)
	if !errors.Is(runError, errCancelled) {
		t.Fatalf("expected a declined unbind to cancel, got %v", runError)
	}
	if deletes := platform.requests(http.MethodDelete, "/consumers/"+fakeServiceConsumerID); len(deletes) != 0 {
		t.Fatal("a declined unbind removed the binding")
	}

	stdout, stderr, runError := runServicesCommand(t, platform, "y\n", "consumers", "unbind", fakeServiceConsumerID)
	if runError != nil {
		t.Fatal(runError)
	}
	deletes := platform.requests(http.MethodDelete, "/consumers/"+fakeServiceConsumerID)
	if len(deletes) != 1 || deletes[0].query != "expected_revision=4" {
		t.Fatalf("expected one removal at the read revision 4, got %+v", deletes)
	}
	if !strings.Contains(stderr, "namespace orders") || !strings.Contains(stderr, "revision 4") {
		t.Errorf("the prompt must say what is removed and at which revision:\n%s", stderr)
	}
	if !strings.Contains(stdout, "Consumer binding "+fakeServiceConsumerID+" removed.") {
		t.Errorf("unexpected output:\n%s", stdout)
	}

	stdout, _, runError = runServicesCommand(t, platform, "", "consumers", "unbind", fakeServiceConsumerID, "--yes", "-o", "json")
	if runError != nil {
		t.Fatal(runError)
	}
	var removed map[string]any
	if decodeError := json.Unmarshal([]byte(stdout), &removed); decodeError != nil || removed["removed"] != true || removed["revision"] != float64(4) {
		t.Fatalf("-o json must be the removal record: %v %s", decodeError, stdout)
	}
}

// A binding whose application was removed no longer reads by id: without
// --revision the command says how to find it; with --revision it is removed.
func TestServicesConsumersUnbindAnOrphanedBinding(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	_, _, runError := runServicesCommand(t, platform, "", "consumers", "unbind", fakeServiceOrphanConsumerID, "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "--revision") ||
		!strings.Contains(runError.Error(), "ankra services consumers list --application") {
		t.Fatalf("an unreadable binding must point at --revision and the listing, got %v", runError)
	}
	if deletes := platform.requests(http.MethodDelete, "/consumers/"); len(deletes) != 0 {
		t.Fatal("a binding was removed at a guessed revision")
	}
	if _, _, runError = runServicesCommand(t, platform, "", "consumers", "unbind", fakeServiceOrphanConsumerID, "--revision", "2", "--yes"); runError != nil {
		t.Fatalf("an orphaned binding must be removable at its revision: %v", runError)
	}
	deletes := platform.requests(http.MethodDelete, "/consumers/"+fakeServiceOrphanConsumerID)
	if len(deletes) != 1 || deletes[0].query != "expected_revision=2" {
		t.Fatalf("unexpected removals %+v", deletes)
	}
}

// A binding whose application was removed from a cluster that lives on stays
// listed, and its read answers a conflict, the deployment binding being
// unavailable, where a binding whose application is gone answers not found.
// It is removable the same way: without --revision the command says how to
// find the revision, with --revision the binding is removed at it.
func TestServicesConsumersUnbindABindingWhoseDeploymentWasRemoved(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.consumerReadConflict = "Application deployment binding is unavailable"
	_, _, runError := runServicesCommand(t, platform, "", "consumers", "unbind", fakeServiceOrphanConsumerID, "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "Application deployment binding is unavailable") ||
		!strings.Contains(runError.Error(), "--revision") ||
		!strings.Contains(runError.Error(), "ankra services consumers list --application") {
		t.Fatalf("an unavailable binding must relay the platform's answer and point at --revision and the listing, got %v", runError)
	}
	if deletes := platform.requests(http.MethodDelete, "/consumers/"); len(deletes) != 0 {
		t.Fatal("a binding was removed at a guessed revision")
	}
	if _, _, runError = runServicesCommand(t, platform, "", "consumers", "unbind", fakeServiceOrphanConsumerID, "--revision", "2", "--yes"); runError != nil {
		t.Fatalf("a binding whose deployment was removed must be removable at its revision: %v", runError)
	}
	deletes := platform.requests(http.MethodDelete, "/consumers/"+fakeServiceOrphanConsumerID)
	if len(deletes) != 1 || deletes[0].query != "expected_revision=2" {
		t.Fatalf("unexpected removals %+v", deletes)
	}
}

// A conflict that is not the unavailable binding says nothing about the
// binding, so --revision does not remove it unread.
func TestServicesConsumersUnbindFailsClosedOnAnotherConflict(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.consumerReadConflict = "Service configuration changed; refresh and review again"
	_, _, runError := runServicesCommand(t, platform, "", "consumers", "unbind", fakeServiceConsumerID, "--revision", "4", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "Service configuration changed") {
		t.Fatalf("another conflict on the binding read must refuse the removal with the platform's answer, got %v", runError)
	}
	if deletes := platform.requests(http.MethodDelete, "/consumers/"); len(deletes) != 0 {
		t.Fatalf("a binding was removed although its read said nothing about it: %+v", deletes)
	}
}

// A binding read that failed for any reason other than not found says
// nothing about the binding, so --revision does not remove it unread
// (ankra-kpq4ae audit).
func TestServicesConsumersUnbindFailsClosedWhenTheReadFails(t *testing.T) {
	withFastClientRetries(t)
	platform := newFakeServicesPlatform(t)
	platform.consumerReadFails = true
	_, _, runError := runServicesCommand(t, platform, "", "consumers", "unbind", fakeServiceConsumerID, "--revision", "4", "--yes")
	if runError == nil {
		t.Fatal("a failed binding read must refuse the removal")
	}
	if deletes := platform.requests(http.MethodDelete, "/consumers/"); len(deletes) != 0 {
		t.Fatalf("a binding was removed although it could not be read: %+v", deletes)
	}
}

// The platform's refusals reach the user verbatim with the way forward: a
// binding a service uses names that service and the commands that disconnect
// the application from it or retire it; a stale revision says how to read
// the current one.
func TestServicesConsumersUnbindRelaysRefusals(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.unbindInUse = true
	_, _, runError := runServicesCommand(t, platform, "", "consumers", "unbind", fakeServiceConsumerID, "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "A service still uses this binding; disconnect the application from the service") ||
		!strings.Contains(runError.Error(), "orders-db ("+fakeServiceInstanceID+")") ||
		!strings.Contains(runError.Error(), "ankra services disconnect "+fakeServiceInstanceID+" --consumer "+fakeServiceConsumerID) ||
		!strings.Contains(runError.Error(), "ankra services delete "+fakeServiceInstanceID) {
		t.Fatalf("expected the in-use refusal verbatim, naming the service and both ways forward, got %v", runError)
	}

	platform = newFakeServicesPlatform(t)
	_, _, runError = runServicesCommand(t, platform, "", "consumers", "unbind", fakeServiceConsumerID, "--revision", "3", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "Service configuration changed") ||
		!strings.Contains(runError.Error(), "without --revision") {
		t.Fatalf("expected the stale-revision refusal with how to read the current one, got %v", runError)
	}
	for _, arguments := range [][]string{{"not-an-id"}, {fakeServiceConsumerID, "--revision", "0"}} {
		_, _, runError = runServicesCommand(t, platform, "", append([]string{"consumers", "unbind"}, append(arguments, "--yes")...)...)
		if runError == nil || exitCodeFor(runError) != exitUsage {
			t.Errorf("%v: expected a usage refusal, got %v", arguments, runError)
		}
	}
}

// endlessClusterPages answers every cluster page full, as an organisation
// with more clusters than the name lookup reads would.
type endlessClusterPages struct{}

func (m *endlessClusterPages) ListClusters(page int, pageSize int) (*client.ClusterListResponse, error) {
	clusters := make([]client.ClusterListItem, pageSize)
	for index := range clusters {
		clusters[index] = client.ClusterListItem{ID: fmt.Sprintf("cluster-%d-%d", page, index), Name: fmt.Sprintf("name-%d-%d", page, index)}
	}
	return &client.ClusterListResponse{Result: clusters}, nil
}

// A cluster lookup that stops at its page cap says so on stderr, so an id
// shown for want of a name is not read as a cluster that is gone; a lookup
// that read every cluster says nothing.
func TestServiceNamesSaysWhenTheClusterLookupStopsAtItsCap(t *testing.T) {
	previousClient := apiClient
	t.Cleanup(func() { apiClient = adaptMockClient(previousClient) })

	apiClient = adaptMockClient(&endlessClusterPages{})
	command := &cobra.Command{}
	command.SetContext(context.Background())
	var notes bytes.Buffer
	command.SetErr(&notes)
	names := newServiceNames(command)
	if shown := names.cluster("beyond-the-cap"); shown != "beyond-the-cap" {
		t.Fatalf("an unread cluster shown as %q, expected its id", shown)
	}
	if shown := names.cluster("cluster-3-7"); shown != "name-3-7" {
		t.Fatalf("a read cluster shown as %q", shown)
	}
	if !strings.Contains(notes.String(), "only the first 2000 clusters were read for names") || strings.Count(notes.String(), "Note:") != 1 {
		t.Fatalf("notes %q", notes.String())
	}

	apiClient = adaptMockClient(&clusterListMock{clusters: []client.ClusterListItem{{ID: "only", Name: "the-only-one"}}})
	notes.Reset()
	complete := newServiceNames(command)
	if shown := complete.cluster("only"); shown != "the-only-one" || notes.Len() != 0 {
		t.Fatalf("a complete lookup: %q, notes %q", shown, notes.String())
	}
}

// The review summary shows the capacity verdict for every state the
// platform answers a prepare with, and says nothing when the platform sends
// none (ankra-t5jf5.34.7.10.1).
func TestServicesSetupShowsTheCapacityVerdict(t *testing.T) {
	review := client.ServiceReview{ID: fakeServiceReviewID, Digest: fakeServiceReviewDigest,
		Plan: fakeServiceReview(false)["plan"].(map[string]any)}
	for _, testCase := range []struct {
		capacity *client.ServiceCapacity
		want     string
	}{
		{&client.ServiceCapacity{State: "fits", Reason: "The service fits the playground's 3 CPU quota."},
			"Capacity:       fits - The service fits the playground's 3 CPU quota."},
		{&client.ServiceCapacity{State: "unknown", Reason: "The quota could not be read."},
			"Capacity:       unknown (the install may still hit the cluster's quota) - The quota could not be read."},
		{&client.ServiceCapacity{State: "unchecked", Reason: "The platform sets no quota for this cluster."},
			"Capacity:       unchecked - The platform sets no quota for this cluster."},
	} {
		review.Capacity = testCase.capacity
		var out bytes.Buffer
		printServiceReviewPlan(&out, &serviceNames{clustersLoaded: true, clusters: map[string]string{}}, "postgresql 1.1.0", review)
		if !strings.Contains(out.String(), testCase.want) {
			t.Errorf("%s: summary lacks %q:\n%s", testCase.capacity.State, testCase.want, out.String())
		}
	}
	review.Capacity = nil
	var out bytes.Buffer
	printServiceReviewPlan(&out, &serviceNames{clustersLoaded: true, clusters: map[string]string{}}, "postgresql 1.1.0", review)
	if strings.Contains(out.String(), "Capacity:") {
		t.Errorf("a platform that sends no verdict must not be shown one:\n%s", out.String())
	}
}

// The deployment column reads the way the portal reads it (ankra-frontend's
// deploymentView): verification_pending is "deployed" once a readiness check
// passed and "running" while the workload is observed serving and no check
// found it failing or unreachable; anything else is the platform's own state.
func TestServiceDeploymentViewMirrorsThePortal(t *testing.T) {
	serving := &client.ServiceHealth{State: "serving"}
	progressing := &client.ServiceHealth{State: "progressing"}
	cases := []struct {
		name      string
		state     string
		readiness string
		health    *client.ServiceHealth
		expected  string
	}{
		{"ready check passed", "verification_pending", "ready", progressing, "deployed"},
		{"ready check passed and serving", "verification_pending", "ready", serving, "deployed"},
		{"serving, no check covers it", "verification_pending", "unverified", serving, "running"},
		{"serving, check still verifying", "verification_pending", "verifying", serving, "running"},
		{"serving but the check failed", "verification_pending", "degraded", serving, "verification_pending"},
		{"serving but the check is stale", "verification_pending", "stale", serving, "verification_pending"},
		{"not serving yet", "verification_pending", "unverified", progressing, "verification_pending"},
		{"health never observed", "verification_pending", "unverified", nil, "verification_pending"},
		{"still deploying", "deploying", "verifying", serving, "deploying"},
		{"failed", "deployment_failed", "unverified", serving, "deployment_failed"},
	}
	for _, testCase := range cases {
		instance := client.ServiceInstance{DeploymentState: testCase.state, Readiness: testCase.readiness, Health: testCase.health}
		if view := serviceDeploymentView(instance); view != testCase.expected {
			t.Errorf("%s: view = %q, want %q", testCase.name, view, testCase.expected)
		}
	}
	retired := "retired"
	for disposal, expected := range map[string]string{"": "released", "complete": "released", "data_kept": "released, data may remain",
		"unconfirmed": "released, data may remain"} {
		retirement := &client.ServiceInstanceRetirement{State: "settled", Outcome: &retired}
		if disposal != "" {
			retirement.DataDisposal = &disposal
		}
		if view := serviceDeploymentView(client.ServiceInstance{DeploymentState: "released", Retirement: retirement}); view != expected {
			t.Errorf("released with data disposal %q: view = %q, want %q", disposal, view, expected)
		}
	}
}

type serviceFailureStepsMock struct {
	status         string
	executionError *string
	steps          []client.ExecutionStep
	stepsErr       error
	requested      string
}

func (m *serviceFailureStepsMock) GetExecution(executionID string) (client.ExecutionDetail, error) {
	m.requested = executionID
	status := m.status
	if status == "" {
		status = "failed"
	}
	return client.ExecutionDetail{
		Execution: client.ExecutionSummary{ID: executionID, Status: status, ErrorExcerpt: m.executionError},
		Steps:     m.steps,
	}, m.stepsErr
}

// A failed deployment says why and what to do next: the failing step's own
// error, then the commands that show every step, retry, or retire. A step
// listing that cannot be read is said to be unreadable, never left out.
func TestServicesGetExplainsAFailedDeployment(t *testing.T) {
	operationID := "e0000000-0000-4000-8000-000000000010"
	excerpt := "Install Helm release opensearch: StatefulSet/audit-search/opensearch not ready:\n context deadline exceeded"
	instance := client.ServiceInstance{Name: "audit-search", DeploymentState: "deployment_failed", DeploymentOperationID: &operationID}

	mock := &serviceFailureStepsMock{steps: []client.ExecutionStep{
		{Name: "render", Status: "completed"},
		{Name: "install", Status: "failed", ErrorExcerpt: &excerpt},
	}}
	previousClient := apiClient
	apiClient = adaptMockClient(mock)
	t.Cleanup(func() { apiClient = adaptMockClient(previousClient) })

	var out bytes.Buffer
	printServiceDeploymentFailure(&out, instance)
	if mock.requested != operationID {
		t.Fatalf("read steps of %q, want the deployment operation %q", mock.requested, operationID)
	}
	for _, expected := range []string{
		"Failure:     step install (failed): Install Helm release opensearch: StatefulSet/audit-search/opensearch not ready: context deadline exceeded",
		"ankra cluster operations steps " + operationID,
		"ankra cluster operations retry " + operationID,
		"ankra services delete audit-search",
	} {
		if !strings.Contains(out.String(), expected) {
			t.Errorf("failure output lacks %q:\n%s", expected, out.String())
		}
	}
	if strings.Contains(out.String(), "step render") {
		t.Errorf("a step without an error must not be printed as a failure:\n%s", out.String())
	}

	mock.steps, mock.stepsErr = nil, errors.New("503 service unavailable")
	out.Reset()
	printServiceDeploymentFailure(&out, instance)
	if !strings.Contains(out.String(), "the failing step could not be read (503 service unavailable)") ||
		!strings.Contains(out.String(), "ankra cluster operations steps "+operationID) {
		t.Errorf("an unreadable step listing must be named and still offer the next command:\n%s", out.String())
	}
}

// fakeBetaPackageID is Ankra's valkey package, the one the fake platform
// labels Beta when betaPackage is set.
const fakeBetaPackageID = "a5e62beb-0000-4000-8000-000000000300"

// fakeBetaPackageMeaning is the sentence the platform sends with valkey's
// Beta label.
const fakeBetaPackageMeaning = "Beta means Ankra sets up Valkey, connects your applications and checks its health, " +
	"but cannot yet resize, upgrade or back it up as a service, or change its password."

func fakeBetaPackageSummary() map[string]any {
	return map[string]any{"id": fakeBetaPackageID, "publisher_id": "a11b7a00-0000-4000-a000-000000000001", "name": "valkey",
		"version": "1.4.0", "capability": "cache", "digest": "sha256:" + strings.Repeat("a", 64), "first_party": true,
		"label":      map[string]any{"name": "beta", "text": "Beta", "meaning": fakeBetaPackageMeaning},
		"created_at": "2026-12-11T10:00:00Z"}
}

// The catalogue names a package's label where the platform sends one: the
// list shows it in its own column and get prints it with what it means. A
// platform that sends no label (postgresql here, and every package before the
// platform sends labels) leaves the column empty and prints no Label line,
// rather than claiming the package is not Beta.
func TestServicesPackagesShowTheLabelThePlatformSends(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, _, runError := runServicesCommand(t, platform, "", "packages", "list")
	if runError != nil {
		t.Fatal(runError)
	}
	if !strings.Contains(stdout, "LABEL") || strings.Contains(stdout, "Beta") {
		t.Fatalf("an unlabelled catalogue shows the column and no label:\n%s", stdout)
	}

	platform.betaPackage = true
	stdout, _, runError = runServicesCommand(t, platform, "", "packages", "list")
	if runError != nil {
		t.Fatal(runError)
	}
	for _, line := range strings.Split(stdout, "\n") {
		if strings.Contains(line, "valkey") && !strings.Contains(line, "Beta") {
			t.Errorf("valkey's row must show Beta: %q", line)
		}
		if strings.Contains(line, "postgresql") && strings.Contains(line, "Beta") {
			t.Errorf("postgresql's row carries no label: %q", line)
		}
	}
	stdout, _, runError = runServicesCommand(t, platform, "", "packages", "list", "-o", "json")
	if runError != nil {
		t.Fatal(runError)
	}
	var listed []client.ServicePackageSummary
	if decodeError := json.Unmarshal([]byte(stdout), &listed); decodeError != nil {
		t.Fatalf("%v\n%s", decodeError, stdout)
	}
	for _, servicePackage := range listed {
		if (servicePackage.Name == "valkey") != (servicePackage.Label != nil && servicePackage.Label.Name == "beta") {
			t.Errorf("%s carries label %+v in the JSON output", servicePackage.Name, servicePackage.Label)
		}
	}

	stdout, _, runError = runServicesCommand(t, platform, "", "packages", "get", "valkey")
	if runError != nil {
		t.Fatal(runError)
	}
	if !strings.Contains(stdout, "  Label:       Beta\n               "+fakeBetaPackageMeaning+"\n") {
		t.Errorf("get must print the label with what it means:\n%s", stdout)
	}
	stdout, _, runError = runServicesCommand(t, platform, "", "packages", "get", "postgresql")
	if runError != nil {
		t.Fatal(runError)
	}
	if strings.Contains(stdout, "Label:") {
		t.Errorf("a package with no label prints no Label line:\n%s", stdout)
	}
}

// A bare package name picks the newest version when one publisher publishes
// it, and says so on stderr so -o output stays parseable; a name two
// publishers share is still refused rather than guessed.
func TestServicesPackageBareNameResolvesTheNewestVersion(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.olderPackageVersion = true
	stdout, stderr, runError := runServicesCommand(t, platform, "", "packages", "get", "postgresql", "-o", "json")
	if runError != nil {
		t.Fatal(runError)
	}
	var detail client.ServicePackageDetail
	if decodeError := json.Unmarshal([]byte(stdout), &detail); decodeError != nil || detail.Version != "1.0.0" {
		t.Fatalf("packages get postgresql = %v %+v, want 1.0.0 as parseable JSON", decodeError, detail)
	}
	if !strings.Contains(stderr, "Using postgresql 1.0.0, the newest version") {
		t.Errorf("the picked version must be named on stderr:\n%s", stderr)
	}

	platform.foreignPackagePublisher = true
	_, _, runError = runServicesCommand(t, platform, "", "packages", "get", "postgresql")
	if runError == nil || !strings.Contains(runError.Error(), "packages match") {
		t.Fatalf("a name two publishers share must be refused, got %v", runError)
	}
}

// The setup review names the consumer's application, not only its id.
func TestServicesSetupReviewNamesTheApplication(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, _, runError := runServicesCommand(t, platform, "", "setup", "orders-db", "--package", "postgresql",
		"--cluster", fakeServiceClusterID, "--consumer", fakeServiceConsumerID, "--review-only")
	if runError != nil {
		t.Fatal(runError)
	}
	if !strings.Contains(stdout, "application storefront") {
		t.Errorf("the review must name the consumer's application:\n%s", stdout)
	}
}

// A long failure excerpt is cut on a character boundary, never inside a
// multi-byte character.
func TestServicesFailureExcerptKeepsValidUTF8(t *testing.T) {
	operationID := "e0000000-0000-4000-8000-000000000011"
	excerpt := strings.Repeat("é", serviceDeploymentFailureExcerptLimit+50)
	instance := client.ServiceInstance{Name: "svc", DeploymentState: "deployment_failed", DeploymentOperationID: &operationID}
	previousClient := apiClient
	apiClient = adaptMockClient(&serviceFailureStepsMock{steps: []client.ExecutionStep{{Name: "install", Status: "failed", ErrorExcerpt: &excerpt}}})
	t.Cleanup(func() { apiClient = adaptMockClient(previousClient) })

	var out bytes.Buffer
	printServiceDeploymentFailure(&out, instance)
	if !utf8.ValidString(out.String()) {
		t.Fatalf("the truncated excerpt is not valid UTF-8:\n%q", out.String())
	}
	if !strings.Contains(out.String(), strings.Repeat("é", serviceDeploymentFailureExcerptLimit)+"...") {
		t.Errorf("the excerpt must keep %d characters and mark the cut", serviceDeploymentFailureExcerptLimit)
	}
}

// A timed-out deployment is not retryable on the platform (only failed,
// cancelled and critical executions are), so the CLI must not suggest a retry
// that answers 409; it says to retire and set up again. With no step error,
// the operation's own error is shown, and with no operation at all the next
// step is still named.
func TestServicesFailureSuggestsOnlyARetryThePlatformAccepts(t *testing.T) {
	operationID := "e0000000-0000-4000-8000-000000000012"
	executionError := "Execution timed out after 600s"
	instance := client.ServiceInstance{Name: "audit-search", DeploymentState: "deployment_failed", DeploymentOperationID: &operationID}
	mock := &serviceFailureStepsMock{status: "timeout", executionError: &executionError,
		steps: []client.ExecutionStep{{Name: "install", Status: "timeout"}}}
	previousClient := apiClient
	apiClient = adaptMockClient(mock)
	t.Cleanup(func() { apiClient = adaptMockClient(previousClient) })

	var out bytes.Buffer
	printServiceDeploymentFailure(&out, instance)
	if strings.Contains(out.String(), "operations retry") {
		t.Errorf("a timed-out operation must not be offered a retry the platform refuses:\n%s", out.String())
	}
	for _, expected := range []string{"Failure:     operation timeout: Execution timed out after 600s",
		"a timeout operation cannot be retried", "ankra services delete audit-search"} {
		if !strings.Contains(out.String(), expected) {
			t.Errorf("output lacks %q:\n%s", expected, out.String())
		}
	}

	mock.status, mock.executionError = "cancelled", nil
	out.Reset()
	printServiceDeploymentFailure(&out, instance)
	if !strings.Contains(out.String(), "the operation ended cancelled and recorded no error message") ||
		!strings.Contains(out.String(), "ankra cluster operations retry "+operationID) {
		t.Errorf("a cancelled operation with no error must say so and offer the retry:\n%s", out.String())
	}

	out.Reset()
	printServiceDeploymentFailure(&out, client.ServiceInstance{Name: "orphan", DeploymentState: "deployment_failed"})
	if !strings.Contains(out.String(), "recorded no deployment operation") || !strings.Contains(out.String(), "ankra services delete orphan") {
		t.Errorf("a failure without an operation must still name the next step:\n%s", out.String())
	}
}

// A retirement of a service whose cluster was deleted removes nothing: the
// review says so in one line instead of an empty "Removes:" heading, and the
// service read marks the cluster deleted and names the way out.
func TestServicesOnADeletedClusterSayWhatRetirementDoes(t *testing.T) {
	names := &serviceNames{clustersLoaded: true, clusters: map[string]string{}, packagesLoaded: true, packages: map[string]string{},
		applicationsLoaded: true, applications: map[string]string{}}
	var out bytes.Buffer
	printServiceRetirementPlan(&out, names, client.ServiceRetirement{ID: "r1", State: "pending", ExpiresAt: "2026-10-14T08:00:00Z",
		Plan: client.ServiceRetirementPlan{Name: "canary-pg", ClusterID: fakeServiceClusterID, Generation: 1, ClusterDeleted: true}})
	if !strings.Contains(out.String(), "Removes:   nothing - the service cluster was deleted") {
		t.Errorf("a deleted-cluster review must say it removes nothing:\n%s", out.String())
	}
	if strings.Contains(out.String(), "Removes:\n") {
		t.Errorf("an empty Removes heading must never print:\n%s", out.String())
	}

	out.Reset()
	printServiceInstance(&out, names, client.ServiceInstance{ID: fakeServiceInstanceID, Name: "canary-pg", ClusterID: fakeServiceClusterID,
		ClusterDeleted: true, DeploymentState: "verification_pending", Readiness: "stale"})
	if !strings.Contains(out.String(), fakeServiceClusterID+", deleted; retire the service with 'ankra services delete canary-pg'") {
		t.Errorf("get must mark the cluster deleted and name the way out:\n%s", out.String())
	}
	if name := serviceClusterName(names, client.ServiceInstance{ClusterID: fakeServiceClusterID, ClusterName: "playground", ClusterDeleted: true}); name != "playground (deleted)" {
		t.Errorf("list cluster column = %q, want %q", name, "playground (deleted)")
	}
	out.Reset()
	printServiceInstance(&out, names, client.ServiceInstance{ID: fakeServiceInstanceID, Name: "canary-pg", ClusterID: fakeServiceClusterID,
		ClusterName: "playground", ClusterDeleted: true, DeploymentState: "verification_pending", Readiness: "stale"})
	if !strings.Contains(out.String(), "Cluster:     playground ("+fakeServiceClusterID+"), deleted;") {
		t.Errorf("get must name a deleted cluster it still knows the name of:\n%s", out.String())
	}
}

func TestServicesGetSaysWhichDayTwoActionsThePlatformServes(t *testing.T) {
	names := &serviceNames{clustersLoaded: true, clusters: map[string]string{}, packagesLoaded: true, packages: map[string]string{},
		applicationsLoaded: true, applications: map[string]string{}}
	instance := client.ServiceInstance{ID: fakeServiceInstanceID, Name: "orders-db", ClusterID: fakeServiceClusterID,
		DeploymentState: "deployed", Readiness: "ready"}
	released := "2026-12-01T10:00:00Z"
	settled := "2026-12-01T10:00:00Z"
	postgreSQL := &client.ServiceInstanceCapabilities{Resize: []string{"instances"}, Upgrade: true}
	for _, testCase := range []struct {
		name         string
		capabilities *client.ServiceInstanceCapabilities
		releasedAt   *string
		retirement   *client.ServiceInstanceRetirement
		want         string
	}{
		{name: "an older platform", capabilities: nil, want: ""},
		{name: "a retired service", capabilities: postgreSQL, releasedAt: &released, want: ""},
		{name: "a service being retired", capabilities: postgreSQL, retirement: &client.ServiceInstanceRetirement{State: "in_progress"},
			want: "  Day 2:       none while the service is being retired\n"},
		{name: "a service with a retirement prepared and not confirmed", capabilities: postgreSQL,
			retirement: &client.ServiceInstanceRetirement{State: "pending"},
			want:       "  Day 2:       resize (instances), upgrade\n"},
		{name: "a service whose retirement settled without retiring it", capabilities: postgreSQL,
			retirement: &client.ServiceInstanceRetirement{State: "settled", SettledAt: &settled},
			want:       "  Day 2:       resize (instances), upgrade\n"},
		{name: "an action from a newer platform", capabilities: &client.ServiceInstanceCapabilities{Resize: []string{},
			Other: map[string]json.RawMessage{"restore": json.RawMessage(`true`), "failover": json.RawMessage(`false`),
				"scale_out": json.RawMessage(`["replicas"]`), "maintenance": json.RawMessage(`null`),
				"window": json.RawMessage(`{ "day" : "sunday", "notes": "` + strings.Repeat("x", 80) + `" }`)}},
			want: "  Day 2:       restore, scale_out (replicas), window ({\"day\":\"sunday\",\"notes\":\"xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx...)\n"},
		{name: "an engine with nothing served", capabilities: &client.ServiceInstanceCapabilities{Resize: []string{}},
			want: "  Day 2:       none served for this engine and mode yet\n"},
		{name: "PostgreSQL in customer mode", capabilities: &client.ServiceInstanceCapabilities{
			Resize: []string{"instances", "storage_gib"}, StorageGrow: true, Upgrade: true, Rollback: true, Rotation: true, Backups: true},
			want: "  Day 2:       resize (instances, storage_gib), storage growth, upgrade, rollback of a failed upgrade, owner credential rotation, backups\n"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			instance.Capabilities = testCase.capabilities
			instance.ReleasedAt = testCase.releasedAt
			instance.Retirement = testCase.retirement
			var out bytes.Buffer
			printServiceInstance(&out, names, instance)
			if testCase.want == "" {
				if strings.Contains(out.String(), "Day 2:") {
					t.Errorf("%s must print no Day 2 line:\n%s", testCase.name, out.String())
				}
				return
			}
			if !strings.Contains(out.String(), testCase.want) {
				t.Errorf("get must print %q:\n%s", testCase.want, out.String())
			}
		})
	}
}

// TestServiceCapabilitiesCarryAMemberFromANewerPlatformThroughStructuredOutput
// pins that -o json and -o yaml carry a capability this CLI does not know, as
// the platform sent it, and that a platform sending only the known members
// keeps their order.
func TestServiceCapabilitiesCarryAMemberFromANewerPlatformThroughStructuredOutput(t *testing.T) {
	var newer client.ServiceInstanceCapabilities
	if err := json.Unmarshal([]byte(`{"resize":["instances"],"storage_grow":false,"upgrade":true,"rollback":true,"rotation":false,"backups":false,"restore":{"points":3}}`), &newer); err != nil {
		t.Fatal(err)
	}
	if !newer.Upgrade || len(newer.Resize) != 1 || string(newer.Other["restore"]) != `{"points":3}` || len(newer.Other) != 1 {
		t.Fatalf("decoded %+v", newer)
	}
	encoded, err := json.Marshal(newer)
	if err != nil {
		t.Fatal(err)
	}
	var members map[string]interface{}
	if err := json.Unmarshal(encoded, &members); err != nil {
		t.Fatal(err)
	}
	if len(members) != 7 || members["upgrade"] != true || fmt.Sprint(members["restore"]) != "map[points:3]" {
		t.Fatalf("-o json carries %s", encoded)
	}
	var yamlOut bytes.Buffer
	if _, err := encodeStructuredCounting(&yamlOut, outputYAML, newer); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(yamlOut.String(), "restore:\n") || !strings.Contains(yamlOut.String(), "points: 3") || !strings.Contains(yamlOut.String(), "upgrade: true") {
		t.Fatalf("-o yaml carries:\n%s", yamlOut.String())
	}
	var known client.ServiceInstanceCapabilities
	if err := json.Unmarshal([]byte(`{"resize":[],"storage_grow":false,"upgrade":false,"rollback":false,"rotation":false,"backups":true}`), &known); err != nil {
		t.Fatal(err)
	}
	if known.Other != nil {
		t.Fatalf("a platform sending only the known members leaves %v", known.Other)
	}
	if encoded, err := json.Marshal(known); err != nil ||
		string(encoded) != `{"resize":[],"storage_grow":false,"upgrade":false,"rollback":false,"rotation":false,"backups":true}` {
		t.Fatalf("-o json of the known members: %s %v", encoded, err)
	}
}

// TestServicePackageLabelTextNeverHidesALabelThePlatformSent pins what a
// package shows for its label: the text when the platform sends one, the name
// when it sends no text, and nothing only when there is no label at all.
func TestServicePackageLabelTextNeverHidesALabelThePlatformSent(t *testing.T) {
	cases := []struct {
		label *client.ServicePackageLabel
		want  string
	}{
		{label: nil, want: ""},
		{label: &client.ServicePackageLabel{Name: "beta", Text: "Beta", Meaning: fakeBetaPackageMeaning}, want: "Beta"},
		{label: &client.ServicePackageLabel{Name: "beta"}, want: "beta"},
	}
	for _, testCase := range cases {
		if got := servicePackageLabelText(testCase.label); got != testCase.want {
			t.Fatalf("servicePackageLabelText(%+v) = %q, want %q", testCase.label, got, testCase.want)
		}
	}
}
