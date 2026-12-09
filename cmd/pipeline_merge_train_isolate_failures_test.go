package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestPipelineTrainEnableSendsIsolateFailuresOnlyWhenGiven(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	if mock.settingsRequest.IsolateFailures != nil {
		t.Fatalf("an enable without --isolate-failures keeps the current value, got %q",
			*mock.settingsRequest.IsolateFailures)
	}
	for mode, said := range map[string]string{
		"shadow": "Isolate failures: shadow",
		"on":     "is tested alone on the base branch head",
		"off":    "Isolate failures: off",
	} {
		mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, IsolateFailures: mode}
		output, runError := runPipelineTrainCommand(t, mock, "enable", "--isolate-failures", strings.ToUpper(mode),
			"--repository", testPipelineRepositoryID)
		if runError != nil {
			t.Fatalf("enable --isolate-failures %s: %v", mode, runError)
		}
		if mock.settingsRequest.IsolateFailures == nil || *mock.settingsRequest.IsolateFailures != mode {
			t.Fatalf("settings request = %+v", mock.settingsRequest)
		}
		if !strings.Contains(output, said) {
			t.Fatalf("output for %s does not say the setting:\n%s", mode, output)
		}
	}
	if command := newPipelineTrainSettingsCommand("disable", "off", false); command.Flags().Lookup(
		"isolate-failures") != nil {
		t.Fatal("disable takes no --isolate-failures")
	}
}

func TestPipelineTrainEnableSendsIsolateFailuresInTheRequestBody(t *testing.T) {
	mode := client.PipelineMergeTrainIsolateFailuresShadow
	body, marshalError := json.Marshal(client.SetPipelineMergeTrainSettingsRequest{Enabled: true,
		IsolateFailures: &mode})
	if marshalError != nil {
		t.Fatalf("marshal: %v", marshalError)
	}
	if !strings.Contains(string(body), `"isolate_failures":"shadow"`) {
		t.Fatalf("body lacks isolate_failures: %s", body)
	}
	body, marshalError = json.Marshal(client.SetPipelineMergeTrainSettingsRequest{Enabled: true})
	if marshalError != nil {
		t.Fatalf("marshal: %v", marshalError)
	}
	if strings.Contains(string(body), "isolate_failures") {
		t.Fatalf("a request that names no mode sends none: %s", body)
	}
}

func TestPipelineTrainEnableRefusesAnUnknownIsolateFailuresMode(t *testing.T) {
	mock := &pipelineTrainMock{}
	_, runError := runPipelineTrainCommand(t, mock, "enable", "--isolate-failures", "auto",
		"--repository", testPipelineRepositoryID)
	if runError == nil || exitCodeFor(runError) != exitUsage ||
		!strings.Contains(runError.Error(), "--isolate-failures must be off, shadow, on") {
		t.Fatalf("--isolate-failures auto is a usage error, got %v", runError)
	}
	if mock.settingsRequest != nil {
		t.Fatalf("--isolate-failures auto sent a request: %+v", mock.settingsRequest)
	}
}

func TestPipelineTrainEnableSaysAnOlderPlatformDidNotStoreIsolateFailures(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1}}
	_, runError := runPipelineTrainCommand(t, mock, "enable", "--isolate-failures", "on",
		"--repository", testPipelineRepositoryID)
	if runError == nil || !strings.Contains(runError.Error(), "did not store --isolate-failures on") {
		t.Fatalf("an older platform is reported, got %v", runError)
	}
}

func TestPipelineTrainListOmitsIsolateFailuresAtTheDefault(t *testing.T) {
	settings := client.PipelineMergeTrainSettings{IsolateFailures: client.PipelineMergeTrainIsolateFailuresOff}
	if sentence := pipelineTrainIsolateFailuresSentence(settings, false); sentence != "" {
		t.Fatalf("off, unnamed, says nothing; got %q", sentence)
	}
	if sentence := pipelineTrainIsolateFailuresSentence(client.PipelineMergeTrainSettings{}, true); sentence != "" {
		t.Fatalf("a platform that predates the setting says nothing; got %q", sentence)
	}
}
