package cmd

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"ankra/internal/client"
)

// --workers auto sends the auto worker mode and no count: the platform derives
// the count, and a count beside it is refused there.
func TestClusterAgentCISetWorkersAutoSendsTheModeAndNoCount(t *testing.T) {
	settings := newAgentCISettings()
	auto := client.AgentCIWorkerModeAuto
	settings.CIWorkerMode = &auto
	mock := &agentCIMock{settings: settings}

	output, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--workers", "AUTO")
	if runError != nil {
		t.Fatalf("expected success, got %v", runError)
	}
	if mock.lastUpdate.CIWorkerMode == nil || *mock.lastUpdate.CIWorkerMode != client.AgentCIWorkerModeAuto ||
		mock.lastUpdate.CIWorkerCount != nil {
		t.Fatalf("sent mode %v count %v, want auto and no count", mock.lastUpdate.CIWorkerMode,
			mock.lastUpdate.CIWorkerCount)
	}
	body, marshalError := json.Marshal(mock.lastUpdate)
	if marshalError != nil || string(body) != `{"ci_worker_mode":"auto"}` {
		t.Fatalf("request body = %s, %v, want only ci_worker_mode", body, marshalError)
	}
	if !strings.Contains(output, agentCIAutoWorkersSentence) || !strings.Contains(output, "2 (auto)") {
		t.Fatalf("output does not say the workers are now auto:\n%s", output)
	}
}

// A number stays a fixed count, sent as the count with no mode, which the
// platform stores as fixed.
func TestClusterAgentCISetWorkersNumberSendsTheCount(t *testing.T) {
	mock := &agentCIMock{settings: newAgentCISettings()}

	if _, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--workers", "96"); runError != nil {
		t.Fatalf("expected success, got %v", runError)
	}
	if mock.lastUpdate.CIWorkerCount == nil || *mock.lastUpdate.CIWorkerCount != 96 ||
		mock.lastUpdate.CIWorkerMode != nil {
		t.Fatalf("sent count %v mode %v, want 96 and no mode", mock.lastUpdate.CIWorkerCount,
			mock.lastUpdate.CIWorkerMode)
	}
}

func TestClusterAgentCISetWorkersRefusesAnythingElse(t *testing.T) {
	for _, value := range []string{"many", "-1", "12.5"} {
		mock := &agentCIMock{settings: newAgentCISettings()}
		_, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--workers", value)
		if runError == nil || exitCodeFor(runError) != exitUsage {
			t.Fatalf("--workers %s = %v, want a usage error", value, runError)
		}
		if mock.updateCalls != 0 {
			t.Fatalf("--workers %s sent an update", value)
		}
	}
}

// A platform older than auto workers stores whatever else was named and
// answers without the mode; the set must not exit 0 as if auto were on.
func TestClusterAgentCISetWorkersAutoOnAnOlderPlatformIsAnError(t *testing.T) {
	mock := &agentCIMock{settings: newAgentCISettings()}

	_, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--workers", "auto",
		"--storage-class", "fast")
	if runError == nil || !strings.Contains(runError.Error(), "--workers auto is not available yet") ||
		!strings.Contains(runError.Error(), "the other settings shown were stored") {
		t.Fatalf("expected the unstored mode to be an error, got %v", runError)
	}
}

// A platform without the auto worker mode drops the member and refuses the
// body left over as naming no setting. --workers auto alone must say the mode
// is not available yet, not print that validation error.
func TestClusterAgentCISetWorkersAutoRefusedByThePlatformSaysItIsNotAvailable(t *testing.T) {
	for _, statusCode := range []int{http.StatusUnprocessableEntity, http.StatusBadRequest} {
		mock := &agentCIMock{settings: newAgentCISettings(),
			updateError: client.NewUnexpectedResponseError(statusCode, "at least one CI setting must be named")}
		_, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--workers", "auto")
		if runError == nil || exitCodeFor(runError) != exitError {
			t.Fatalf("status %d: error = %v, want a runtime error", statusCode, runError)
		}
		if !strings.Contains(runError.Error(), "--workers auto is not available yet") ||
			!strings.Contains(runError.Error(), "nothing was changed") ||
			!strings.Contains(runError.Error(), "the platform answered: at least one CI setting must be named") {
			t.Fatalf("status %d: error = %v, want the not-available sentence and the platform's answer",
				statusCode, runError)
		}
	}
}

// A platform that has the mode may refuse it for its own reason; that refusal
// is not read as the mode missing.
func TestClusterAgentCISetWorkersAutoRefusedForAnotherReasonKeepsThePlatformRefusal(t *testing.T) {
	mock := &agentCIMock{settings: newAgentCISettings(),
		updateError: client.NewUnexpectedResponseError(http.StatusUnprocessableEntity,
			"auto workers need an agent that supports live resize")}
	_, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--workers", "auto")
	if runError == nil || strings.Contains(runError.Error(), "not available yet") ||
		!strings.Contains(runError.Error(), "auto workers need an agent that supports live resize") {
		t.Fatalf("error = %v, want the platform's own refusal", runError)
	}
}

// A refusal of a write that named other settings too may be about those, so
// it is returned as the platform gave it.
func TestClusterAgentCISetWorkersAutoBesideOtherSettingsKeepsThePlatformRefusal(t *testing.T) {
	mock := &agentCIMock{settings: newAgentCISettings(),
		updateError: client.NewUnexpectedResponseError(http.StatusUnprocessableEntity, "ci_storage_class is invalid")}
	_, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--workers", "auto",
		"--storage-class", "Not_Valid")
	if runError == nil || !strings.Contains(runError.Error(), "ci_storage_class is invalid") {
		t.Fatalf("error = %v, want the platform's refusal", runError)
	}
}

func TestClusterAgentCIGetShowsWhatAnAutoCountWasWorkedOutFrom(t *testing.T) {
	settings := newAgentCISettings()
	settings.CIWorkerCount = 101
	auto := client.AgentCIWorkerModeAuto
	settings.CIWorkerMode = &auto
	settings.CIAutoWorkers = &client.AgentCIAutoWorkers{WorkerCount: 101, StepCPUMillicores: 2600,
		StepMemoryBytes: 5 << 30, IsStepRequestMeasured: true, Nodes: 17, GrowthNodes: 4,
		LimitedBy: "cpu", DerivedAt: "2026-12-06T01:00:00Z"}
	mock := &agentCIMock{settings: settings}

	output, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "get")
	if runError != nil {
		t.Fatalf("expected success, got %v", runError)
	}
	for _, expected := range []string{"101 (auto)", "limited by cpu", "17 CI nodes + 4 the autoscaler may add",
		"2.6 CPU / 5.0 GiB a step (measured)"} {
		if !strings.Contains(output, expected) {
			t.Errorf("get output is missing %q:\n%s", expected, output)
		}
	}

	settings.CIAutoWorkers = nil
	output, runError = runAgentCICommand(t, mock, "cluster", "agent", "ci", "get")
	if runError != nil || !strings.Contains(output, "not worked out yet") {
		t.Fatalf("an auto cluster nothing was derived for yet = %v:\n%s", runError, output)
	}

	fixed := client.AgentCIWorkerModeFixed
	settings.CIWorkerMode = &fixed
	output, runError = runAgentCICommand(t, mock, "cluster", "agent", "ci", "get")
	if runError != nil || strings.Contains(output, "Auto workers") || strings.Contains(output, "(auto)") {
		t.Fatalf("a fixed cluster shows auto details = %v:\n%s", runError, output)
	}
}
