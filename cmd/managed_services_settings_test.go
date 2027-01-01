package cmd

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"ankra/internal/client"
)

// `ankra services settings` and `ankra services reconfigure --setting` run
// here against the in-memory platform of managed_services_test.go, through
// the real client.

// The platform's own sentences, which the CLI must print as sent.
const (
	fakeSettingsEffect       = "Each NATS server restarts once, one at a time, to read its new settings."
	fakeSettingDescription   = "When JetStream writes messages to the disk."
	fakeSettingsUnchangeable = "The version this service runs has no settings to change; update the service to a newer version of the package to change NATS's settings."
)

// fakeServiceSettingsChange is the plan's settings for the changes a request
// names: a null returns the setting to its default, 2m.
func fakeServiceSettingsChange(requested map[string]*string) map[string]any {
	changes := []any{}
	for name, value := range requested {
		change := map[string]any{"name": name, "engine_name": name, "title": "Write messages to the disk", "from": "30s", "to": "2m", "to_default": true}
		if value != nil {
			change["to"], change["to_default"] = *value, false
		}
		changes = append(changes, change)
	}
	return map[string]any{"current": map[string]any{}, "target": map[string]any{}, "changes": changes}
}

// serveServiceSettings answers the settings read of a service with one
// setting of each kind.
func (platform *fakeServicesPlatform) serveServiceSettings(writer http.ResponseWriter) {
	document := map[string]any{"instance_id": fakeServiceInstanceID, "name": "orders-db", "engine": "NATS", "generation": 2, "changeable": true,
		"needs_newer_version": false, "settings": []any{
			map[string]any{"name": "sync_interval", "engine_name": "jetstream.sync_interval", "title": "Write messages to the disk",
				"description": fakeSettingDescription, "kind": "choice", "value": "30s", "default": "2m", "is_default": false,
				"options": []any{
					map[string]any{"value": "always", "title": "Before confirming", "description": "A confirmed message survives a power cut."},
					map[string]any{"value": "30s", "title": "30s", "description": "Up to 30 seconds can be lost."},
					map[string]any{"value": "2m", "title": "2m", "description": ""},
				}, "minimum": nil, "maximum": nil, "unit": "", "pattern": nil},
			map[string]any{"name": "max_request_mib", "engine_name": "max_request", "title": "Largest request", "description": "The largest request.",
				"kind": "number", "value": "10", "default": "10", "is_default": true, "options": []any{}, "minimum": 1, "maximum": 64, "unit": "MiB", "pattern": nil},
			map[string]any{"name": "allowed_origins", "engine_name": "origins", "title": "Websites", "description": "Which websites.",
				"kind": "text", "value": "", "default": "*", "is_default": false, "options": []any{}, "minimum": nil, "maximum": nil, "unit": "", "pattern": "^.*$"},
		}}
	if platform.settingsUnchangeable {
		document["changeable"], document["unchangeable_reason"], document["needs_newer_version"] = false, fakeSettingsUnchangeable, true
		document["settings"] = []any{}
	}
	fakeServiceJSON(platform.t, writer, http.StatusOK, document)
}

// TestServicesSettingsListsEverySetting proves the list: each setting with
// the value it runs with, its default and what it takes, an empty value said
// rather than left blank, and how to change one; -o json is the document
// alone; a service with no settings gives the platform's reason.
func TestServicesSettingsListsEverySetting(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, stderr, runError := runServicesCommand(t, platform, "", "settings", "orders-db")
	if runError != nil {
		t.Fatalf("settings: %v\n%s", runError, stderr)
	}
	for _, phrase := range []string{"NATS settings of service \"orders-db\" (generation 2)", "always|30s|2m", "1 to 64 MiB", "(empty)",
		"Write messages to the disk", "ankra services settings orders-db sync_interval",
		"ankra services reconfigure orders-db --setting sync_interval=<value>"} {
		if !strings.Contains(stdout, phrase) {
			t.Fatalf("the list does not show %q:\n%s", phrase, stdout)
		}
	}
	stdout, _, runError = runServicesCommand(t, platform, "", "settings", "orders-db", "-o", "json")
	var document client.ServiceSettings
	if runError != nil || json.Unmarshal([]byte(stdout), &document) != nil || len(document.Settings) != 3 || document.Settings[1].Minimum == nil {
		t.Fatalf("-o json = %v\n%s", runError, stdout)
	}
	platform.settingsUnchangeable = true
	stdout, _, runError = runServicesCommand(t, platform, "", "settings", "orders-db")
	if runError != nil || !strings.Contains(stdout, "They cannot be changed: "+fakeSettingsUnchangeable) || strings.Contains(stdout, "--setting") {
		t.Fatalf("a service with no settings = %v\n%s", runError, stdout)
	}
	_, _, runError = runServicesCommand(t, platform, "", "settings", "orders-db", "sync_interval")
	if exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), fakeSettingsUnchangeable) {
		t.Fatalf("a setting of a service with none = %v", runError)
	}
}

// TestServicesSettingsShowsOneSetting proves a named setting is shown in
// full, the engine's own name or another case says how it is written, and an
// unknown name exits 3.
func TestServicesSettingsShowsOneSetting(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, _, runError := runServicesCommand(t, platform, "", "settings", "orders-db", "sync_interval")
	if runError != nil {
		t.Fatal(runError)
	}
	for _, phrase := range []string{"sync_interval (NATS, service \"orders-db\")", "jetstream.sync_interval", fakeSettingDescription,
		"Before confirming. A confirmed message survives a power cut.", "Up to 30 seconds can be lost."} {
		if !strings.Contains(stdout, phrase) {
			t.Fatalf("the setting does not show %q:\n%s", phrase, stdout)
		}
	}
	if strings.Contains(stdout, "30s. Up to") {
		t.Fatalf("a value is repeated as its own title:\n%s", stdout)
	}
	stdout, _, runError = runServicesCommand(t, platform, "", "settings", "orders-db", "max_request_mib")
	if runError != nil || !strings.Contains(stdout, "10 (the default)") || !strings.Contains(stdout, "1 to 64 MiB") {
		t.Fatalf("a number at its default = %v\n%s", runError, stdout)
	}
	for _, name := range []string{"Sync_Interval", "jetstream.sync_interval"} {
		_, _, runError = runServicesCommand(t, platform, "", "settings", "orders-db", name)
		if exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "written sync_interval") {
			t.Fatalf("%s = %v", name, runError)
		}
	}
	_, _, runError = runServicesCommand(t, platform, "", "settings", "orders-db", "no_such_setting")
	if exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "lists every one") {
		t.Fatalf("an unknown name = %v", runError)
	}
}

// TestServicesReconfigureChangesSettings proves --setting and --reset-setting:
// the prepare carries exactly what they name (a reset sent as null, a value
// with its own = and commas kept whole), the review shows each move and the
// platform's effects, and the prompt says the pods restart.
func TestServicesReconfigureChangesSettings(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, stderr, runError := runServicesCommand(t, platform, "", "reconfigure", "orders-db", "--setting", "sync_interval=always",
		"--setting", "allowed_origins=https://a.example,https://b.example?x=1", "--reset-setting", "max_request_mib", "--size", "memory_mib=2048", "--review-only")
	if runError != nil {
		t.Fatalf("reconfigure --setting: %v\n%s", runError, stderr)
	}
	prepares := platform.requests(http.MethodPost, "/reconfigurations")
	want := `{"expected_generation":2,"parameters":{"memory_mib":2048},"settings":{"allowed_origins":"https://a.example,https://b.example?x=1",` +
		`"max_request_mib":null,"sync_interval":"always"}}`
	if len(prepares) != 1 || prepares[0].body != want {
		t.Fatalf("prepares = %+v, want one with %s", prepares, want)
	}
	for _, phrase := range []string{"  Settings:", "30s -> always", "30s -> 2m (the default)", fakeSettingsEffect, "Nothing changed"} {
		if !strings.Contains(stdout, phrase) {
			t.Fatalf("the review does not show %q:\n%s", phrase, stdout)
		}
	}
	interactivePrompt(t)
	_, stderr, runError = runServicesCommand(t, platform, "n\n", "reconfigure", "orders-db", "--setting", "sync_interval=always")
	if !errors.Is(runError, errCancelled) || !strings.Contains(stderr, "Each of its pods restarts once.") {
		t.Fatalf("a declined prompt = %v\n%s", runError, stderr)
	}
	_, stderr, runError = runServicesCommand(t, platform, "n\n", "reconfigure", "orders-db", "--size", "memory_mib=2048")
	if !errors.Is(runError, errCancelled) || strings.Contains(stderr, "pods restarts once") {
		t.Fatalf("a resize alone says its settings restart the pods = %v\n%s", runError, stderr)
	}
}
