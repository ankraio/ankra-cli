package cmd

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"ankra/internal/client"
)

const (
	clusterTerminalRecordingPath    = "/api/v1/org/security/clusters/" + testClusterID + "/terminal-recording"
	clusterTerminalRecordingFixture = `{"cluster_id": "` + testClusterID + `", "override": "metadata_only",
        "organisation_recording_mode": "full", "effective_recording_mode": "metadata_only", "source": "cluster",
        "updated_at": "2026-12-16T11:00:00Z"}`
	clusterTerminalRecordingInheritFixture = `{"cluster_id": "` + testClusterID + `", "override": "inherit",
        "organisation_recording_mode": "full", "effective_recording_mode": "full", "source": "default", "updated_at": null}`
)

func TestClusterTerminalRecordingGetPrintsTheOverrideAndWhereTheModeComesFrom(t *testing.T) {
	recorder := newClusterParityServer(t, map[string]string{"GET " + clusterTerminalRecordingPath: clusterTerminalRecordingFixture})
	stdout, _, runError := runClusterParityCommand(t, "cluster", "terminal-recording", "get")
	if runError != nil {
		t.Fatalf("get failed: %v", runError)
	}
	requireOneClusterParityRequest(t, recorder, http.MethodGet, clusterTerminalRecordingPath)
	assertContainsAll(t, stdout, []string{
		"Terminal recording for cluster 'test-cluster':",
		"Sessions get:       metadata_only (no transcript is kept",
		"Comes from:         the cluster's own mode",
		"Cluster override:   metadata_only",
		"Organisation mode:  full",
		"Override changed:",
		"Port-forwards are never recorded.",
	})
}

func TestClusterTerminalRecordingGetOnAnInheritingClusterSaysSo(t *testing.T) {
	newClusterParityServer(t, map[string]string{"GET " + clusterTerminalRecordingPath: clusterTerminalRecordingInheritFixture})
	stdout, _, runError := runClusterParityCommand(t, "cluster", "terminal-recording", "get")
	if runError != nil {
		t.Fatalf("get failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{
		"Sessions get:       full",
		"the platform's default (neither the organisation nor the cluster has set a mode)",
		"Cluster override:   inherit (no mode of its own)",
	})
	if strings.Contains(stdout, "Override changed") {
		t.Errorf("an override never set has no change time:\n%s", stdout)
	}
}

func TestClusterTerminalRecordingGetStructuredOutputIsTheDocument(t *testing.T) {
	newClusterParityServer(t, map[string]string{"GET " + clusterTerminalRecordingPath: clusterTerminalRecordingFixture})
	stdout, _, runError := runClusterParityCommand(t, "cluster", "terminal-recording", "get", "-o", "json")
	if runError != nil {
		t.Fatalf("get failed: %v", runError)
	}
	var decoded client.ClusterTerminalRecording
	if decodeError := json.Unmarshal([]byte(stdout), &decoded); decodeError != nil {
		t.Fatalf("structured output is not JSON: %v\n%s", decodeError, stdout)
	}
	if decoded.EffectiveRecordingMode != client.TerminalRecordingModeMetadataOnly || decoded.Source != "cluster" {
		t.Fatalf("decoded = %+v", decoded)
	}
}

func TestClusterTerminalRecordingSetSendsTheOverride(t *testing.T) {
	recorder := newClusterParityServer(t, map[string]string{"PUT " + clusterTerminalRecordingPath: clusterTerminalRecordingFixture})
	stdout, _, runError := runClusterParityCommand(t, "cluster", "terminal-recording", "set", "metadata_only")
	if runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	request := requireOneClusterParityRequest(t, recorder, http.MethodPut, clusterTerminalRecordingPath)
	if request.body["override"] != "metadata_only" || len(request.body) != 1 {
		t.Fatalf("body = %v", request.body)
	}
	assertContainsAll(t, stdout, []string{"Terminal recording set to metadata_only for cluster 'test-cluster'."})
}

func TestClusterTerminalRecordingSetInheritPutsTheClusterBack(t *testing.T) {
	recorder := newClusterParityServer(t, map[string]string{"PUT " + clusterTerminalRecordingPath: clusterTerminalRecordingInheritFixture})
	stdout, _, runError := runClusterParityCommand(t, "cluster", "terminal-recording", "set", "inherit")
	if runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	request := requireOneClusterParityRequest(t, recorder, http.MethodPut, clusterTerminalRecordingPath)
	if request.body["override"] != "inherit" {
		t.Fatalf("body = %v", request.body)
	}
	assertContainsAll(t, stdout, []string{"Cluster 'test-cluster' now follows the organisation's terminal recording mode."})
}

func TestClusterTerminalRecordingSetRefusesAnUnknownValueBeforeSending(t *testing.T) {
	recorder := newClusterParityServer(t, map[string]string{"PUT " + clusterTerminalRecordingPath: clusterTerminalRecordingFixture})
	for _, arguments := range [][]string{
		{"cluster", "terminal-recording", "set", "none"},
	} {
		_, _, runError := runClusterParityCommand(t, arguments...)
		if runError == nil || exitCodeFor(runError) != exitUsage {
			t.Errorf("%v: error = %v (exit %d), want a usage error", arguments, runError, exitCodeFor(runError))
		}
	}
	if requests := recorder.seen(); len(requests) != 0 {
		t.Fatalf("a refused value was sent: %+v", requests)
	}
}

func TestClusterTerminalRecordingSetReportsADisagreement(t *testing.T) {
	newClusterParityServer(t, map[string]string{"PUT " + clusterTerminalRecordingPath: clusterTerminalRecordingInheritFixture})
	_, _, runError := runClusterParityCommand(t, "cluster", "terminal-recording", "set", "full")
	if runError == nil || exitCodeFor(runError) != exitError || !strings.Contains(runError.Error(), `not "full" as requested`) {
		t.Fatalf("a stored override that disagrees must exit 1, got %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestClusterTerminalRecordingRefusalsMapToExitCodes(t *testing.T) {
	recorder := newClusterParityServer(t, map[string]string{
		"PUT " + clusterTerminalRecordingPath: `{"detail": "You do not have permission to manage the organisation"}`,
		"GET " + clusterTerminalRecordingPath: `{"detail": "Cluster not found"}`,
	})
	recorder.statuses["PUT "+clusterTerminalRecordingPath] = http.StatusForbidden
	recorder.statuses["GET "+clusterTerminalRecordingPath] = http.StatusNotFound
	_, _, runError := runClusterParityCommand(t, "cluster", "terminal-recording", "set", "full")
	if runError == nil || exitCodeFor(runError) != exitForbidden {
		t.Fatalf("a 403 must exit %d, got %v (exit %d)", exitForbidden, runError, exitCodeFor(runError))
	}
	_, _, runError = runClusterParityCommand(t, "cluster", "terminal-recording", "get")
	if runError == nil || exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "Cluster not found") {
		t.Fatalf("the platform's own not-found must exit %d, got %v (exit %d)", exitNotFound, runError, exitCodeFor(runError))
	}
	recorder.mutex.Lock()
	delete(recorder.responses, "GET "+clusterTerminalRecordingPath)
	recorder.mutex.Unlock()
	_, _, runError = runClusterParityCommand(t, "cluster", "terminal-recording", "get")
	if runError == nil || exitCodeFor(runError) != exitError || !strings.Contains(runError.Error(), "does not serve this route yet") {
		t.Fatalf("the router's own 404 is a platform without the route (exit 1), got %v (exit %d)", runError, exitCodeFor(runError))
	}
}

// Recording-mode facts on a recorded session, and a metadata_only session
// with --transcript says no transcript was kept by the setting, distinct
// from a pruned one, and fetches nothing.
func TestOrgTerminalSessionSaysAMetadataOnlySessionKeptNoTranscript(t *testing.T) {
	mode, source, via := client.TerminalRecordingModeMetadataOnly, "organisation", "kube_gateway"
	mock := &terminalMock{session: &client.TerminalSession{
		ID: "0b7c4d0c-5f6a-4b8c-9d0e-1f2a3b4c5d6f", UserEmail: "ops@example.com",
		Namespace: "payments", PodName: "api-6d8f9c7b5-x2kq9", ContainerName: "api", Shell: "/bin/sh",
		StartedAt: "2026-12-16T09:00:00Z", RecordingMode: &mode, RecordingModeSource: &source, Via: &via,
	}}
	setMockClient(t, mock)
	t.Cleanup(func() {
		_ = orgTerminalSessionCmd.Flags().Set("transcript", "false")
		_ = orgTerminalSessionCmd.Flags().Set("show-input", "false")
	})

	output, runError := executeCommand("org", "terminal-session", "0b7c4d0c-5f6a-4b8c-9d0e-1f2a3b4c5d6f", "--transcript")
	if runError != nil {
		t.Fatalf("unexpected error: %v", runError)
	}
	assertContainsAll(t, output, []string{
		"Opened via: kubectl exec or attach through the Ankra kube gateway (kube_gateway)",
		"Recording:  metadata_only (the organisation's setting)",
		"Recorded:   no transcript kept",
		"No transcript was kept: the organisation's terminal recording setting was metadata_only",
	})
	if strings.Contains(output, "pruned") || strings.Contains(output, "--- recorded output ---") || mock.transcriptCalls != 0 {
		t.Errorf("a metadata_only session must not be fetched, replayed or called pruned (calls=%d):\n%s", mock.transcriptCalls, output)
	}
}

func TestOrgTerminalSessionNamesAClusterOverrideAsTheReason(t *testing.T) {
	mode, source := client.TerminalRecordingModeMetadataOnly, "cluster"
	session := &client.TerminalSession{RecordingMode: &mode, RecordingModeSource: &source}
	if reason := metadataOnlySessionReason(session); !strings.Contains(reason, "the cluster's terminal recording setting") {
		t.Fatalf("reason = %q", reason)
	}
	unreadable := "settings_unreadable"
	session.RecordingModeSource = &unreadable
	if reason := metadataOnlySessionReason(session); !strings.Contains(reason, "could not read the terminal recording settings") {
		t.Fatalf("reason = %q", reason)
	}
}

func TestOrgTerminalSessionFromBeforeTheSettingPrintsNoRecordingLine(t *testing.T) {
	mock := &terminalMock{session: &client.TerminalSession{ID: "s1", RecordedBytes: 12}}
	setMockClient(t, mock)
	output, runError := executeCommand("org", "terminal-session", "s1")
	if runError != nil {
		t.Fatalf("unexpected error: %v", runError)
	}
	if strings.Contains(output, "Recording:") || strings.Contains(output, "Opened via:") || !strings.Contains(output, "Recorded:   12 bytes") {
		t.Fatalf("an older session reads as before:\n%s", output)
	}
}
