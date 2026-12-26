package cmd

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	terminalRecordingPath           = "/api/v1/org/security/terminal-recording"
	terminalRecordingDefaultFixture = `{"recording_mode": "full", "is_default": true, "updated_at": null, "cluster_overrides": []}`
	terminalRecordingFixture        = `{"recording_mode": "metadata_only", "is_default": false, "updated_at": "2026-12-16T10:00:00Z",
        "cluster_overrides": [{"cluster_id": "` + testClusterID + `", "cluster_name": "prod", "recording_mode": "full",
            "updated_at": "2026-12-16T11:00:00Z"}]}`
)

func TestSecurityTerminalRecordingGetPrintsTheModeAndTheOverrides(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{"GET " + terminalRecordingPath: terminalRecordingFixture})
	stdout, _, runError := runOrganisationParityCommand(t, "", "security", "terminal-recording", "get")
	if runError != nil {
		t.Fatalf("get failed: %v", runError)
	}
	if request := recorder.last(t); request.method != http.MethodGet || request.path != terminalRecordingPath || request.query != "" {
		t.Fatalf("request = %+v", request)
	}
	assertContainsAll(t, stdout, []string{
		"Terminal recording: metadata_only",
		"no transcript is kept",
		"Set by the organisation, last changed",
		"Port-forwards are never recorded.",
		"1 cluster has a mode of its own:",
		"prod", "full", testClusterID,
	})
}

func TestSecurityTerminalRecordingGetSaysWhenItIsTheDefault(t *testing.T) {
	newOrganisationParityServer(t, map[string]string{"GET " + terminalRecordingPath: terminalRecordingDefaultFixture})
	stdout, _, runError := runOrganisationParityCommand(t, "", "security", "terminal-recording", "get")
	if runError != nil {
		t.Fatalf("get failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{
		"Terminal recording: full",
		"what was typed and what was printed",
		"This is the platform's default",
		"No cluster overrides it: every cluster follows the organisation's mode.",
	})
}

func TestSecurityTerminalRecordingGetStructuredOutputIsTheDocument(t *testing.T) {
	newOrganisationParityServer(t, map[string]string{"GET " + terminalRecordingPath: terminalRecordingFixture})
	stdout, _, runError := runOrganisationParityCommand(t, "", "security", "terminal-recording", "get", "-o", "json")
	if runError != nil {
		t.Fatalf("get failed: %v", runError)
	}
	var decoded client.TerminalRecordingSettings
	if decodeError := json.Unmarshal([]byte(stdout), &decoded); decodeError != nil {
		t.Fatalf("structured output is not JSON: %v\n%s", decodeError, stdout)
	}
	if decoded.RecordingMode != client.TerminalRecordingModeMetadataOnly || len(decoded.ClusterOverrides) != 1 {
		t.Fatalf("decoded = %+v", decoded)
	}
}

func TestSecurityTerminalRecordingSetSendsTheMode(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{"PUT " + terminalRecordingPath: terminalRecordingFixture})
	stdout, _, runError := runOrganisationParityCommand(t, "", "security", "terminal-recording", "set", "metadata_only")
	if runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	request := recorder.last(t)
	if request.method != http.MethodPut || request.path != terminalRecordingPath ||
		request.body["recording_mode"] != "metadata_only" || len(request.body) != 1 {
		t.Fatalf("request = %+v", request)
	}
	assertContainsAll(t, stdout, []string{"Terminal recording set to metadata_only for the organisation.", "1 cluster has a mode of its own"})
}

func TestSecurityTerminalRecordingSetRefusesAnUnknownModeBeforeSending(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{"PUT " + terminalRecordingPath: terminalRecordingFixture})
	for _, arguments := range [][]string{
		{"security", "terminal-recording", "set", "off"},
		{"security", "terminal-recording", "set", "inherit"},
	} {
		_, _, runError := runOrganisationParityCommand(t, "", arguments...)
		if runError == nil || exitCodeFor(runError) != exitUsage {
			t.Errorf("%v: error = %v (exit %d), want a usage error", arguments, runError, exitCodeFor(runError))
		}
	}
	if requests := recorder.seen(); len(requests) != 0 {
		t.Fatalf("a refused mode was sent: %+v", requests)
	}
}

func TestSecurityTerminalRecordingSetReportsADisagreement(t *testing.T) {
	newOrganisationParityServer(t, map[string]string{"PUT " + terminalRecordingPath: terminalRecordingDefaultFixture})
	_, _, runError := runOrganisationParityCommand(t, "", "security", "terminal-recording", "set", "metadata_only")
	if runError == nil || exitCodeFor(runError) != exitError || !strings.Contains(runError.Error(), `not "metadata_only" as requested`) {
		t.Fatalf("a stored mode that disagrees must exit 1, got %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestSecurityTerminalRecordingRefusalsMapToExitCodes(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{
		"PUT " + terminalRecordingPath: `{"detail": "You do not have permission to manage the organisation"}`,
	})
	recorder.statuses["PUT "+terminalRecordingPath] = http.StatusForbidden
	_, _, runError := runOrganisationParityCommand(t, "", "security", "terminal-recording", "set", "full")
	if runError == nil || exitCodeFor(runError) != exitForbidden {
		t.Fatalf("a 403 must exit %d, got %v (exit %d)", exitForbidden, runError, exitCodeFor(runError))
	}
	_, _, runError = runOrganisationParityCommand(t, "", "security", "terminal-recording", "get")
	if runError == nil || exitCodeFor(runError) != exitError || !strings.Contains(runError.Error(), "does not serve the terminal recording setting yet") {
		t.Fatalf("the router's own 404 is a platform without the route (exit 1), got %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestSecurityTerminalRecordingTakesNoProjectScope(t *testing.T) {
	for _, command := range []*cobra.Command{securityTerminalRecordingGetCmd, securityTerminalRecordingSetCmd} {
		if command.Flags().Lookup(securityAllProjectsFlag) != nil {
			t.Errorf("%s takes --all-projects, but the setting is the organisation's", command.CommandPath())
		}
	}
}

func TestSecurityTerminalRecordingHelpSaysWhatEachModeKeepsAndWhoMayChangeIt(t *testing.T) {
	for _, long := range []string{securityTerminalRecordingCmd.Long, securityTerminalRecordingSetCmd.Long} {
		assertContainsAll(t, long, []string{
			"full", "metadata_only", "4 MiB per", "90 days", "Port-forwards are never recorded",
			"manage permission", "audit log",
		})
	}
}
