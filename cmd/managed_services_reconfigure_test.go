package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"ankra/internal/client"
)

// `ankra services reconfigure` and `ankra services postgresql-parameters`
// run here against the in-memory platform of managed_services_test.go,
// through the real client, so every test sees the exact requests a real
// platform would receive.

// The platform's own sentences, which the CLI must print as sent.
const (
	fakeReconfigurationMemoryEffect     = "Each instance restarts with 2048 MiB of memory, one at a time."
	fakeReconfigurationParametersEffect = "PostgreSQL restarts every instance to apply shared_buffers."
	fakeReconfigurationCapacityReason   = "The playground's quota could not be read."
	fakeParametersUnchangeable          = "The service's profile version has no postgresql_parameters input, so this service cannot change its " +
		"PostgreSQL parameters; update the service to a newer version of the package first."
	fakeParameterNotOfferedReason = "CloudNativePG sets it."
)

// servePrepareReconfiguration answers a reconfiguration prepare the way the
// platform does: a review with a fresh id, digest and expiry whose plan
// carries what the request asked for, refusing a request without the
// generation or with nothing to change.
func (platform *fakeServicesPlatform) servePrepareReconfiguration(writer http.ResponseWriter, bodyBytes []byte) {
	t := platform.t
	var body client.ServiceReconfigurationRequest
	if decodeError := json.Unmarshal(bodyBytes, &body); decodeError != nil || body.ExpectedGeneration < 1 ||
		(len(body.Parameters) == 0 && len(body.Settings) == 0 && len(body.PostgreSQLParameters) == 0) {
		fakeServiceJSON(t, writer, http.StatusUnprocessableEntity, map[string]any{"detail": "Invalid service admission request"})
		return
	}
	if platform.reconfigurationRefusal != "" {
		fakeServiceJSON(t, writer, http.StatusUnprocessableEntity, map[string]any{"detail": platform.reconfigurationRefusal})
		return
	}
	platform.mutex.Lock()
	defer platform.mutex.Unlock()
	if platform.reconfigurations == nil {
		platform.reconfigurations = map[string]map[string]any{}
	}
	id := fmt.Sprintf("e0000000-0000-4000-8000-%012d", len(platform.reconfigurations)+1)
	changes := []any{}
	effects := []any{}
	for name, value := range body.Parameters {
		changes = append(changes, map[string]any{"parameter": name, "from": 1024, "to": value, "unit": "MiB"})
		effects = append(effects, fakeReconfigurationMemoryEffect)
	}
	plan := map[string]any{"schema_version": 1, "instance_id": fakeServiceInstanceID, "organisation_id": "o", "actor_id": "a",
		"name": "orders-db", "cluster_id": fakeServiceClusterID, "generation": body.ExpectedGeneration, "stack_resource_id": "s",
		"stack_name": "orders-db", "current": map[string]any{"memory_mib": 1024}, "target": map[string]any{"memory_mib": 2048},
		"changes": changes, "variables": []any{map[string]any{"name": "memory", "from": "1Gi", "to": "2Gi"}}, "storage_classes": []any{},
		"effects": effects, "expires_at": "2026-12-12T10:10:00Z"}
	if len(body.Settings) > 0 {
		plan["settings"] = fakeServiceSettingsChange(body.Settings)
		plan["effects"] = append(effects, fakeSettingsEffect)
	}
	if len(body.PostgreSQLParameters) > 0 {
		parameterChanges := []any{}
		for name, value := range body.PostgreSQLParameters {
			parameterChanges = append(parameterChanges, map[string]any{"name": name, "from": nil, "to": value, "default": "128MB", "restart": true})
		}
		plan["postgresql"] = map[string]any{"postgresql_major": 18, "current": map[string]any{}, "target": map[string]any{},
			"changes": parameterChanges, "restart": true, "loaded": []any{map[string]any{"name": "pg_stat_statements", "is_extension": true}},
			"unloaded": []any{}, "shared_memory_from_mib": 129, "shared_memory_to_mib": 513, "working_memory_mib": 3200}
		plan["effects"] = append(effects, fakeReconfigurationParametersEffect)
	}
	reconfiguration := map[string]any{"id": id, "instance_id": fakeServiceInstanceID, "plan": plan,
		"digest": "sha256:" + strings.Repeat("e", 63) + fmt.Sprint(len(platform.reconfigurations)), "state": "pending",
		"created_at": "2026-12-12T10:00:00Z", "expires_at": "2026-12-12T10:10:00Z", "confirmed_at": nil, "operation_id": nil,
		"capacity": map[string]any{"state": "unknown", "reason": fakeReconfigurationCapacityReason, "plan_id": "pg-small"}}
	if platform.reconfigurationNoDigest {
		reconfiguration["digest"] = ""
	}
	platform.reconfigurations[id] = reconfiguration
	fakeServiceJSON(t, writer, http.StatusOK, reconfiguration)
}

// serveConfirmReconfiguration answers a confirmation with the
// reconfiguration confirmed and the operation its stack write started,
// refusing a digest that is not the reviewed one.
func (platform *fakeServicesPlatform) serveConfirmReconfiguration(writer http.ResponseWriter, id string, bodyBytes []byte) {
	t := platform.t
	var body struct{ Digest string }
	_ = json.Unmarshal(bodyBytes, &body)
	platform.mutex.Lock()
	defer platform.mutex.Unlock()
	stored, known := platform.reconfigurations[id]
	switch {
	case !known:
		fakeServiceJSON(t, writer, http.StatusNotFound, map[string]any{"detail": "Service reconfiguration not found"})
		return
	case platform.reconfigurationConfirmConflict || body.Digest != stored["digest"]:
		fakeServiceJSON(t, writer, http.StatusConflict, map[string]any{"detail": "Service reconfiguration has changed; review the reconfiguration again"})
		return
	case platform.reconfigurationConfirmStatus != 0:
		fakeServiceJSON(t, writer, platform.reconfigurationConfirmStatus, map[string]any{"detail": "the confirmation was not answered"})
		return
	}
	confirmed := map[string]any{}
	for key, value := range stored {
		confirmed[key] = value
	}
	confirmed["state"], confirmed["confirmed_at"], confirmed["operation_id"] = "confirmed", "2026-12-12T10:01:00Z", "f0000000-0000-4000-8000-000000000042"
	if platform.reconfigurationNoOperation {
		confirmed["operation_id"] = nil
	}
	fakeServiceJSON(t, writer, http.StatusOK, confirmed)
}

// servePostgreSQLParameters answers the parameters read of a PostgreSQL 18
// service: shared_buffers it sets, random_page_cost (no maximum) and
// log_connections it does not, one set outside Services and one not
// offered.
func (platform *fakeServicesPlatform) servePostgreSQLParameters(writer http.ResponseWriter) {
	document := map[string]any{"instance_id": fakeServiceInstanceID, "name": "orders-db", "generation": 2, "postgresql_major": 18,
		"catalogue_version": "18.6", "memory_mib": 512, "storage_gib": 10, "shared_memory_mib": 145, "changeable": true,
		"parameters": []any{
			map[string]any{"name": "shared_buffers", "group": "Memory", "type": "integer", "unit": "8kB", "minimum": "128kB", "maximum": "8GB",
				"default": "128MB", "restart": true, "context": "postmaster", "description": "Sets the number of shared memory buffers used by the server.",
				"value": "256MB", "effective": "256MB"},
			map[string]any{"name": "random_page_cost", "group": "Query planning", "type": "real", "minimum": "0", "default": "4", "restart": false,
				"context": "user", "description": "Sets the planner's estimate of the cost of a nonsequentially fetched disk page.",
				"note": "Lower it on solid-state storage.", "value": nil, "effective": "4"},
			map[string]any{"name": "log_connections", "group": "Logging", "type": "boolean", "values": []any{"on", "off"}, "default": "off",
				"restart": false, "context": "superuser-backend", "description": "Logs each successful connection.", "value": nil, "effective": "off"},
			map[string]any{"name": "auto_explain.log_min_duration", "group": "Slow query plans (auto_explain)", "type": "integer", "unit": "ms",
				"minimum": "-1", "default": "-1", "restart": false, "context": "superuser", "library": "auto_explain",
				"description": "Sets the minimum execution time above which plans will be logged.", "value": nil, "effective": "-1"},
		},
		"unlisted": map[string]any{"legacy_setting": "on"}, "not_offered": []any{map[string]any{"name": "port", "reason": fakeParameterNotOfferedReason}}}
	if platform.parametersUnchangeable {
		document["changeable"], document["unchangeable_reason"] = false, fakeParametersUnchangeable
	}
	fakeServiceJSON(platform.t, writer, http.StatusOK, document)
}

// TestServicesReconfigureShowsTheReviewAndConfirmsNothingWithReviewOnly
// proves the review: it is prepared with the generation the single read
// answered and exactly the changes the flags name (a reset sent as null),
// every size change, parameter change and effect is shown, nothing is
// confirmed, and under -o json stdout carries the review document alone.
func TestServicesReconfigureShowsTheReviewAndConfirmsNothingWithReviewOnly(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, stderr, runError := runServicesCommand(t, platform, "", "reconfigure", "orders-db", "--size", "memory_mib=2048",
		"--postgresql-parameter", "shared_buffers=512MB", "--reset-postgresql-parameter", "work_mem", "--review-only")
	if runError != nil {
		t.Fatalf("reconfigure --review-only: %v\n%s", runError, stderr)
	}
	prepares := platform.requests(http.MethodPost, "/reconfigurations")
	want := `{"expected_generation":2,"parameters":{"memory_mib":2048},"postgresql_parameters":{"shared_buffers":"512MB","work_mem":null}}`
	if len(prepares) != 1 || prepares[0].body != want {
		t.Fatalf("prepares = %+v, want one with %s", prepares, want)
	}
	for _, phrase := range []string{"Reconfiguration review e0000000-0000-4000-8000-000000000001 of service \"orders-db\" (generation 2)",
		"memory_mib", "1024 MiB -> 2048 MiB", "PostgreSQL 18 parameters:", "default (128MB) -> 512MB", "(read at start)",
		"restarting every instance", "pg_stat_statements (and creates its extension in every database)",
		"about 129 MiB -> about 513 MiB", "come to 3200 MiB", fakeReconfigurationMemoryEffect, fakeReconfigurationParametersEffect,
		"unknown: " + fakeReconfigurationCapacityReason, fmt.Sprintf("  %-17s %s", "Sets on stack:", "memory"), "Digest:", "Nothing changed"} {
		if !strings.Contains(stdout, phrase) {
			t.Fatalf("the review does not show %q:\n%s", phrase, stdout)
		}
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatalf("--review-only confirmed: %+v", confirms)
	}
	stdout, stderr, runError = runServicesCommand(t, platform, "", "reconfigure", "orders-db", "--size", "memory_mib=2048", "--review-only", "-o", "json")
	if runError != nil {
		t.Fatal(runError)
	}
	var document client.ServiceReconfiguration
	if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil || len(document.Plan.Changes) != 1 || document.Plan.PostgreSQL != nil {
		t.Fatalf("stdout under -o json is not the review alone (%v):\n%s", decodeError, stdout)
	}
	if !strings.Contains(stderr, fakeReconfigurationMemoryEffect) {
		t.Fatalf("the human review goes to stderr under -o json:\n%s", stderr)
	}
}

// TestServicesReconfigureConfirmsOnlyWithAYes proves the confirmation:
// without a terminal and without --yes nothing is confirmed and it exits 4;
// a declined prompt exits 4 and says the instances restart; --yes confirms
// the reviewed digest once and names the operation to follow; a 409 says
// nothing changed, and so does a refused prepare, in the platform's words.
func TestServicesReconfigureConfirmsOnlyWithAYes(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	_, _, runError := runServicesCommand(t, platform, "", "reconfigure", "orders-db", "--postgresql-parameter", "shared_buffers=512MB")
	if exitCodeFor(runError) != exitCancelled || !strings.Contains(runError.Error(), "needs a yes") {
		t.Fatalf("no terminal and no --yes = %v", runError)
	}
	interactivePrompt(t)
	_, stderr, runError := runServicesCommand(t, platform, "n\n", "reconfigure", "orders-db", "--postgresql-parameter", "shared_buffers=512MB")
	if !errors.Is(runError, errCancelled) || !strings.Contains(stderr, "Its PostgreSQL instances restart.") ||
		!strings.Contains(stderr, "Nothing changed: the service stays as it is.") {
		t.Fatalf("a declined prompt = %v\n%s", runError, stderr)
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatalf("nothing is confirmed without a yes: %+v", confirms)
	}
	stdout, _, runError := runServicesCommand(t, platform, "", "reconfigure", "orders-db", "--size", "memory_mib=2048", "--yes")
	if runError != nil {
		t.Fatal(runError)
	}
	confirms := platform.requests(http.MethodPost, "/confirm")
	if len(confirms) != 1 || !strings.Contains(confirms[0].body, `"digest":"sha256:eee`) {
		t.Fatalf("confirms = %+v", confirms)
	}
	if !strings.Contains(stdout, "is confirmed") || !strings.Contains(stdout, "ankra cluster operations list f0000000-0000-4000-8000-000000000042 --watch") {
		t.Fatalf("the receipt:\n%s", stdout)
	}
	platform.reconfigurationNoOperation = true
	stdout, _, runError = runServicesCommand(t, platform, "", "reconfigure", "orders-db", "--size", "memory_mib=2048", "--yes")
	if runError != nil || !strings.Contains(stdout, "once the cluster can take an operation") {
		t.Fatalf("a confirmation that started no operation = %v\n%s", runError, stdout)
	}
	platform.reconfigurationConfirmConflict = true
	_, _, runError = runServicesCommand(t, platform, "", "reconfigure", "orders-db", "--size", "memory_mib=2048", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "nothing changed") || !strings.Contains(runError.Error(), "review the reconfiguration again") {
		t.Fatalf("a refused confirmation = %v", runError)
	}
	// The confirmation writes the stack before it answers: a server error
	// may follow a write, so it is never reported as nothing changed, while
	// any other refusal is.
	platform.reconfigurationConfirmConflict = false
	for status, wantPart := range map[int]string{http.StatusBadGateway: "may have been written", http.StatusGatewayTimeout: "may have been written",
		http.StatusUnprocessableEntity: "nothing changed"} {
		platform.reconfigurationConfirmStatus = status
		_, _, runError = runServicesCommand(t, platform, "", "reconfigure", "orders-db", "--size", "memory_mib=2048", "--yes")
		if runError == nil || !strings.Contains(runError.Error(), wantPart) ||
			(wantPart == "may have been written" && strings.Contains(runError.Error(), "nothing changed")) {
			t.Fatalf("a confirmation answered %d = %v; want %q", status, runError, wantPart)
		}
	}
	platform.reconfigurationConfirmStatus = 0
	platform.reconfigurationNoDigest = true
	before := len(platform.requests(http.MethodPost, "/confirm"))
	_, _, runError = runServicesCommand(t, platform, "", "reconfigure", "orders-db", "--size", "memory_mib=2048", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "carries no digest") || !strings.Contains(runError.Error(), "nothing changed") ||
		len(platform.requests(http.MethodPost, "/confirm")) != before {
		t.Fatalf("a review without a digest = %v; it must confirm nothing", runError)
	}
	platform.reconfigurationNoDigest = false
	refusing := newFakeServicesPlatform(t)
	refusing.reconfigurationRefusal = "work_mem must be between 64kB and 2GB; 1kB is outside."
	_, _, runError = runServicesCommand(t, refusing, "", "reconfigure", "orders-db", "--postgresql-parameter", "work_mem=1kB", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), refusing.reconfigurationRefusal) || !strings.Contains(runError.Error(), "nothing changed") {
		t.Fatalf("a refused prepare = %v", runError)
	}
	if confirms := refusing.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatalf("a refused prepare confirmed: %+v", confirms)
	}
}

// TestServicesResizeIsReconfigure proves the alias prepares the same review.
func TestServicesResizeIsReconfigure(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	if _, stderr, runError := runServicesCommand(t, platform, "", "resize", "orders-db", "--size", "replicas=3", "--review-only"); runError != nil {
		t.Fatalf("resize: %v\n%s", runError, stderr)
	}
	if prepares := platform.requests(http.MethodPost, "/reconfigurations"); len(prepares) != 1 ||
		prepares[0].body != `{"expected_generation":2,"parameters":{"replicas":3}}` {
		t.Fatalf("prepares = %+v", prepares)
	}
}

// TestServicesReconfigureRefusesFlagsBeforePreparing proves every usage
// refusal exits 2 and prepares nothing.
func TestServicesReconfigureRefusesFlagsBeforePreparing(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	for _, testCase := range []struct {
		arguments []string
		wantPart  string
	}{
		{nil, "name at least one change"},
		{[]string{"--size", "memory_mib"}, "takes name=value"},
		{[]string{"--size", "Memory=1"}, "takes name=value"},
		{[]string{"--size", "memory_mib=2G"}, "takes a whole number"},
		{[]string{"--size", "memory_mib=1", "--size", "memory_mib=2"}, "names memory_mib twice"},
		{[]string{"--postgresql-parameter", "work_mem"}, "takes name=value"},
		{[]string{"--postgresql-parameter", "work_mem="}, "--reset-postgresql-parameter work_mem"},
		{[]string{"--postgresql-parameter", "work_mem=16MB", "--reset-postgresql-parameter", "work_mem"}, "named twice"},
		{[]string{"--reset-postgresql-parameter", "work_mem=1"}, "takes a parameter name"},
		{[]string{"--setting", "sync_interval"}, "takes name=value, such as sync_interval=always"},
		{[]string{"--setting", "sync_interval="}, "to return it to its default, use --reset-setting sync_interval"},
		{[]string{"--setting", "sync_interval=always", "--reset-setting", "sync_interval"}, "the setting sync_interval is named twice"},
		{[]string{"--setting", "sync_interval=always", "--setting", "sync_interval=30s"}, "the setting sync_interval is named twice"},
		{[]string{"--reset-setting", "sync_interval=always"}, "takes a setting name"},
		{[]string{"--size", "memory_mib=1", "--review-only", "--yes"}, "cannot be combined with --yes"},
	} {
		_, _, runError := runServicesCommand(t, platform, "", append([]string{"reconfigure", "orders-db"}, testCase.arguments...)...)
		if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), testCase.wantPart) {
			t.Errorf("%v = %v, want exit 2 saying %q", testCase.arguments, runError, testCase.wantPart)
		}
	}
	if prepares := platform.requests(http.MethodPost, "/reconfigurations"); len(prepares) != 0 {
		t.Fatalf("a usage refusal prepared a review: %+v", prepares)
	}
}

// TestServicesPostgreSQLParametersListsEachGroup proves the list: each
// group's parameters with the value the service sets ("-" for the default),
// the default, what it accepts (a parameter without a maximum says "at
// least") and when it applies, then the parameters set outside Services and
// those not offered; --set-only keeps the ones the service sets; -o json is
// the document alone.
func TestServicesPostgreSQLParametersListsEachGroup(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, stderr, runError := runServicesCommand(t, platform, "", "postgresql-parameters", "orders-db")
	if runError != nil {
		t.Fatalf("postgresql-parameters: %v\n%s", runError, stderr)
	}
	for _, phrase := range []string{"PostgreSQL 18 parameters of service \"orders-db\" (generation 2; catalogue of PostgreSQL 18.6)",
		"512 MiB of memory and 10 GiB of storage", "about 145 MiB of shared memory", "\nMemory\n", "\nQuery planning\n", "\nLogging\n",
		"128kB to 8GB (a bare number is 8kB)", "at least 0", "on|off", "restart", "new connections", "reload",
		"restart (loads auto_explain)", "legacy_setting = on", "Not offered on a managed service (name one to see why): port"} {
		if !strings.Contains(stdout, phrase) {
			t.Fatalf("the list does not show %q:\n%s", phrase, stdout)
		}
	}
	for _, line := range strings.Split(stdout, "\n") {
		if strings.Contains(line, "random_page_cost") && !strings.Contains(line, " - ") {
			t.Fatalf("a parameter the service does not set shows a value: %q", line)
		}
	}
	stdout, _, runError = runServicesCommand(t, platform, "", "postgresql-parameters", "orders-db", "--set-only")
	if runError != nil || !strings.Contains(stdout, "shared_buffers") || strings.Contains(stdout, "random_page_cost") || strings.Contains(stdout, "Not offered") {
		t.Fatalf("--set-only = %v\n%s", runError, stdout)
	}
	stdout, _, runError = runServicesCommand(t, platform, "", "postgresql-parameters", "orders-db", "-o", "json")
	var document client.ServicePostgreSQLParameters
	if runError != nil || json.Unmarshal([]byte(stdout), &document) != nil || len(document.Parameters) != 4 || document.Parameters[1].Maximum != "" {
		t.Fatalf("-o json = %v\n%s", runError, stdout)
	}
	platform.parametersUnchangeable = true
	stdout, _, runError = runServicesCommand(t, platform, "", "postgresql-parameters", "orders-db")
	if runError != nil || !strings.Contains(stdout, "They cannot be changed: "+fakeParametersUnchangeable) {
		t.Fatalf("an unchangeable service = %v\n%s", runError, stdout)
	}
}

// TestServicesPostgreSQLParametersShowsOneParameter proves a named parameter
// is shown in full, a parameter not offered shows the platform's reason, a
// name that differs only in case says how it is written, and an unknown name
// exits 3.
func TestServicesPostgreSQLParametersShowsOneParameter(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, _, runError := runServicesCommand(t, platform, "", "postgresql-parameters", "orders-db", "random_page_cost")
	if runError != nil {
		t.Fatal(runError)
	}
	for _, phrase := range []string{"random_page_cost (PostgreSQL 18, service \"orders-db\")", fmt.Sprintf("  %-17s %s", "Allowed:", "at least 0"),
		"nothing; it runs the default", "a role or a database can also set it for itself", "Lower it on solid-state storage."} {
		if !strings.Contains(stdout, phrase) {
			t.Fatalf("the parameter does not show %q:\n%s", phrase, stdout)
		}
	}
	stdout, _, runError = runServicesCommand(t, platform, "", "postgresql-parameters", "orders-db", "auto_explain.log_min_duration")
	if runError != nil || !strings.Contains(stdout, "setting it loads auto_explain, which restarts every instance") ||
		strings.Contains(stdout, "no instance restarts") {
		t.Fatalf("a parameter of a library the service does not load = %v\n%s", runError, stdout)
	}
	stdout, _, runError = runServicesCommand(t, platform, "", "postgresql-parameters", "orders-db", "port")
	if runError != nil || !strings.Contains(stdout, "port cannot be set on a managed PostgreSQL service: "+fakeParameterNotOfferedReason) {
		t.Fatalf("a parameter not offered = %v\n%s", runError, stdout)
	}
	_, _, runError = runServicesCommand(t, platform, "", "postgresql-parameters", "orders-db", "Shared_Buffers")
	if exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "written shared_buffers") {
		t.Fatalf("a name in another case = %v", runError)
	}
	_, _, runError = runServicesCommand(t, platform, "", "postgresql-parameters", "orders-db", "no_such_parameter")
	if exitCodeFor(runError) != exitNotFound {
		t.Fatalf("an unknown name = %v", runError)
	}
	_, _, runError = runServicesCommand(t, platform, "", "postgresql-parameters", "orders-db", "port", "--set-only")
	if exitCodeFor(runError) != exitUsage {
		t.Fatalf("--set-only with a name = %v", runError)
	}
}

// TestServicePostgreSQLAppliesRestartsOnlyToLoadALibrary proves a parameter
// of a library restarts every instance while the service does not load that
// library yet, and takes its own context once it does: the platform loads a
// library when the first of its parameters is set.
func TestServicePostgreSQLAppliesRestartsOnlyToLoadALibrary(t *testing.T) {
	logged := "-1"
	parameter := client.ServicePostgreSQLParameter{Name: "auto_explain.log_analyze", Context: "superuser", Library: "auto_explain"}
	if applies := servicePostgreSQLApplies(parameter, map[string]bool{}); applies != "restart (loads auto_explain)" {
		t.Fatalf("not loaded: %q", applies)
	}
	parameters := client.ServicePostgreSQLParameters{Parameters: []client.ServicePostgreSQLParameter{parameter,
		{Name: "auto_explain.log_min_duration", Context: "superuser", Library: "auto_explain", Value: &logged}}}
	if applies := servicePostgreSQLApplies(parameter, servicePostgreSQLLoaded(parameters)); applies != "reload" {
		t.Fatalf("loaded by another of its parameters: %q", applies)
	}
	startOnly := client.ServicePostgreSQLParameter{Name: "pg_stat_statements.max", Context: "postmaster", Restart: true, Library: "pg_stat_statements"}
	if applies := servicePostgreSQLApplies(startOnly, map[string]bool{"pg_stat_statements": true}); applies != "restart" {
		t.Fatalf("read only at start: %q", applies)
	}
}
