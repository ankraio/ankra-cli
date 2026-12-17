package client

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

const terminalRecordingTestClusterID = "0b8f2f5e-3c1a-4d2b-9e7f-1a2b3c4d5e6f"

type terminalRecordingRequest struct {
	method string
	path   string
	query  string
	body   map[string]any
}

// newTerminalRecordingTestServer answers every request with status and body
// and records what was sent.
func newTerminalRecordingTestServer(t *testing.T, status int, body string, recorded *terminalRecordingRequest) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		recorded.method, recorded.path, recorded.query = request.Method, request.URL.Path, request.URL.RawQuery
		raw, _ := io.ReadAll(request.Body)
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &recorded.body)
		}
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		_, _ = writer.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return New("test-token", server.URL)
}

func TestGetTerminalRecordingSettingsDecodesTheOverridesAndSendsNoScope(t *testing.T) {
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusOK, `{"recording_mode": "metadata_only", "is_default": false,
        "updated_at": "2026-12-16T10:00:00Z",
        "cluster_overrides": [{"cluster_id": "`+terminalRecordingTestClusterID+`", "cluster_name": "prod",
            "recording_mode": "full", "updated_at": "2026-12-16T11:00:00Z"}]}`, &recorded)
	apiClient.SetSecurityProjectScope(CostProjectScopeAll)
	settings, requestError := apiClient.GetTerminalRecordingSettings()
	if requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	if recorded.method != http.MethodGet || recorded.path != "/api/v1/org/security/terminal-recording" || recorded.query != "" {
		t.Fatalf("request = %+v", recorded)
	}
	if settings.RecordingMode != TerminalRecordingModeMetadataOnly || settings.IsDefault || settings.UpdatedAt == nil {
		t.Fatalf("settings = %+v", settings)
	}
	if len(settings.ClusterOverrides) != 1 || settings.ClusterOverrides[0].ClusterName != "prod" ||
		settings.ClusterOverrides[0].RecordingMode != TerminalRecordingModeFull {
		t.Fatalf("overrides = %+v", settings.ClusterOverrides)
	}
}

func TestGetTerminalRecordingSettingsNormalisesMissingOverrides(t *testing.T) {
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusOK,
		`{"recording_mode": "full", "is_default": true, "updated_at": null, "cluster_overrides": null}`, &recorded)
	settings, requestError := apiClient.GetTerminalRecordingSettings()
	if requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	if settings.ClusterOverrides == nil || !settings.IsDefault || settings.UpdatedAt != nil {
		t.Fatalf("settings = %+v", settings)
	}
}

func TestUpdateTerminalRecordingSettingsPutsTheMode(t *testing.T) {
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusOK,
		`{"recording_mode": "metadata_only", "is_default": false, "updated_at": "2026-12-16T10:00:00Z", "cluster_overrides": []}`, &recorded)
	settings, requestError := apiClient.UpdateTerminalRecordingSettings(TerminalRecordingSettingsUpdate{RecordingMode: TerminalRecordingModeMetadataOnly})
	if requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	if recorded.method != http.MethodPut || recorded.path != "/api/v1/org/security/terminal-recording" {
		t.Fatalf("request = %+v", recorded)
	}
	if recorded.body["recording_mode"] != "metadata_only" || len(recorded.body) != 1 {
		t.Fatalf("body = %v", recorded.body)
	}
	if settings.RecordingMode != TerminalRecordingModeMetadataOnly {
		t.Fatalf("settings = %+v", settings)
	}
}

func TestUpdateTerminalRecordingSettingsForbiddenKeepsTheStatus(t *testing.T) {
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusForbidden,
		`{"detail": "You do not have permission to manage the organisation"}`, &recorded)
	_, requestError := apiClient.UpdateTerminalRecordingSettings(TerminalRecordingSettingsUpdate{RecordingMode: TerminalRecordingModeFull})
	var unexpected *UnexpectedResponseError
	if !errors.As(requestError, &unexpected) || unexpected.StatusCode != http.StatusForbidden {
		t.Fatalf("error = %v, want a 403", requestError)
	}
}

func TestGetTerminalRecordingSettingsForbiddenKeepsTheStatus(t *testing.T) {
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusForbidden, `{"detail": "Forbidden"}`, &recorded)
	_, requestError := apiClient.GetTerminalRecordingSettings()
	var unexpected *UnexpectedResponseError
	if !errors.As(requestError, &unexpected) || unexpected.StatusCode != http.StatusForbidden {
		t.Fatalf("error = %v, want a 403", requestError)
	}
}

func TestGetClusterTerminalRecordingDecodesTheEffectiveMode(t *testing.T) {
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusOK, `{"cluster_id": "`+terminalRecordingTestClusterID+`",
        "override": "metadata_only", "organisation_recording_mode": "full", "effective_recording_mode": "metadata_only",
        "source": "cluster", "updated_at": "2026-12-16T11:00:00Z"}`, &recorded)
	recording, requestError := apiClient.GetClusterTerminalRecording(" " + terminalRecordingTestClusterID + " ")
	if requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	if recorded.method != http.MethodGet || recorded.path != "/api/v1/org/security/clusters/"+terminalRecordingTestClusterID+"/terminal-recording" {
		t.Fatalf("request = %+v", recorded)
	}
	if recording.Override != TerminalRecordingModeMetadataOnly || recording.OrganisationRecordingMode != TerminalRecordingModeFull ||
		recording.EffectiveRecordingMode != TerminalRecordingModeMetadataOnly || recording.Source != "cluster" || recording.UpdatedAt == nil {
		t.Fatalf("recording = %+v", recording)
	}
}

func TestUpdateClusterTerminalRecordingPutsTheOverride(t *testing.T) {
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusOK, `{"cluster_id": "`+terminalRecordingTestClusterID+`",
        "override": "inherit", "organisation_recording_mode": "full", "effective_recording_mode": "full",
        "source": "default", "updated_at": null}`, &recorded)
	recording, requestError := apiClient.UpdateClusterTerminalRecording(terminalRecordingTestClusterID,
		ClusterTerminalRecordingUpdate{Override: TerminalRecordingOverrideInherit})
	if requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	if recorded.method != http.MethodPut || recorded.path != "/api/v1/org/security/clusters/"+terminalRecordingTestClusterID+"/terminal-recording" {
		t.Fatalf("request = %+v", recorded)
	}
	if recorded.body["override"] != "inherit" || len(recorded.body) != 1 {
		t.Fatalf("body = %v", recorded.body)
	}
	if recording.Override != TerminalRecordingOverrideInherit || recording.UpdatedAt != nil {
		t.Fatalf("recording = %+v", recording)
	}
}

func TestClusterTerminalRecordingNotFoundKeepsTheDetail(t *testing.T) {
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusNotFound, `{"detail": "Cluster not found"}`, &recorded)
	for name, call := range map[string]func() error{
		"get": func() error {
			_, requestError := apiClient.GetClusterTerminalRecording(terminalRecordingTestClusterID)
			return requestError
		},
		"put": func() error {
			_, requestError := apiClient.UpdateClusterTerminalRecording(terminalRecordingTestClusterID,
				ClusterTerminalRecordingUpdate{Override: TerminalRecordingModeFull})
			return requestError
		},
	} {
		requestError := call()
		var unexpected *UnexpectedResponseError
		if !errors.As(requestError, &unexpected) || unexpected.StatusCode != http.StatusNotFound || unexpected.Detail != "Cluster not found" {
			t.Errorf("%s: error = %v, want the platform's 404", name, requestError)
		}
	}
}

func TestClusterTerminalRecordingForbiddenKeepsTheStatus(t *testing.T) {
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusForbidden, `{"detail": "Forbidden"}`, &recorded)
	_, requestError := apiClient.UpdateClusterTerminalRecording(terminalRecordingTestClusterID,
		ClusterTerminalRecordingUpdate{Override: TerminalRecordingModeMetadataOnly})
	var unexpected *UnexpectedResponseError
	if !errors.As(requestError, &unexpected) || unexpected.StatusCode != http.StatusForbidden {
		t.Fatalf("error = %v, want a 403", requestError)
	}
}

func TestTerminalSessionDecodesTheRecordingMode(t *testing.T) {
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusOK, `{"id": "s1", "recording_mode": "metadata_only",
        "recording_mode_source": "organisation", "via": "kube_gateway", "recorded_bytes": 0}`, &recorded)
	session, requestError := apiClient.GetTerminalSession("s1")
	if requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	if !session.IsMetadataOnly() || session.RecordingModeSource == nil || *session.RecordingModeSource != "organisation" ||
		session.Via == nil || *session.Via != "kube_gateway" {
		t.Fatalf("session = %+v", session)
	}
	older := TerminalSession{}
	if older.IsMetadataOnly() {
		t.Fatal("a session from before the setting has no mode and is not metadata only")
	}
}
