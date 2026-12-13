package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestPipelineTrainEnableSendsBuildFailureAttributionOnlyWhenGiven(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	if mock.settingsRequest.BuildFailureAttribution != nil {
		t.Fatalf("an enable without --build-failure-attribution keeps the current value, got %q",
			*mock.settingsRequest.BuildFailureAttribution)
	}
	for mode, said := range map[string]string{
		"shadow": "Build failure attribution: shadow",
		"on":     "leaves the train (breaks_build_against_main)",
		"off":    "Build failure attribution: off",
	} {
		mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, BuildFailureAttribution: mode}
		output, runError := runPipelineTrainCommand(t, mock, "enable", "--build-failure-attribution", strings.ToUpper(mode),
			"--repository", testPipelineRepositoryID)
		if runError != nil {
			t.Fatalf("enable --build-failure-attribution %s: %v", mode, runError)
		}
		if mock.settingsRequest.BuildFailureAttribution == nil || *mock.settingsRequest.BuildFailureAttribution != mode {
			t.Fatalf("settings request = %+v", mock.settingsRequest)
		}
		if !strings.Contains(output, said) {
			t.Fatalf("output for %s does not say the setting:\n%s", mode, output)
		}
	}
	if command := newPipelineTrainSettingsCommand("disable", "off", false); command.Flags().Lookup(
		"build-failure-attribution") != nil {
		t.Fatal("disable takes no --build-failure-attribution")
	}
}

func TestPipelineTrainEnableSendsBuildFailureAttributionInTheRequestBody(t *testing.T) {
	mode := client.PipelineMergeTrainBuildFailureAttributionShadow
	body, marshalError := json.Marshal(client.SetPipelineMergeTrainSettingsRequest{Enabled: true,
		BuildFailureAttribution: &mode})
	if marshalError != nil {
		t.Fatalf("marshal: %v", marshalError)
	}
	if !strings.Contains(string(body), `"build_failure_attribution":"shadow"`) {
		t.Fatalf("body lacks build_failure_attribution: %s", body)
	}
	body, marshalError = json.Marshal(client.SetPipelineMergeTrainSettingsRequest{Enabled: true})
	if marshalError != nil {
		t.Fatalf("marshal: %v", marshalError)
	}
	if strings.Contains(string(body), "build_failure_attribution") {
		t.Fatalf("a request that names no mode sends none: %s", body)
	}
}

func TestPipelineTrainEnableRefusesAnUnknownBuildFailureAttributionMode(t *testing.T) {
	mock := &pipelineTrainMock{}
	_, runError := runPipelineTrainCommand(t, mock, "enable", "--build-failure-attribution", "auto",
		"--repository", testPipelineRepositoryID)
	if runError == nil || exitCodeFor(runError) != exitUsage ||
		!strings.Contains(runError.Error(), "--build-failure-attribution must be off, shadow, on") {
		t.Fatalf("--build-failure-attribution auto is a usage error, got %v", runError)
	}
	if mock.settingsRequest != nil {
		t.Fatalf("--build-failure-attribution auto sent a request: %+v", mock.settingsRequest)
	}
}

func TestPipelineTrainEnableSaysAnOlderPlatformDidNotStoreBuildFailureAttribution(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1}}
	_, runError := runPipelineTrainCommand(t, mock, "enable", "--build-failure-attribution", "on",
		"--repository", testPipelineRepositoryID)
	if runError == nil || !strings.Contains(runError.Error(), "did not store --build-failure-attribution on") {
		t.Fatalf("an older platform is reported, got %v", runError)
	}
}

func TestPipelineTrainListOmitsBuildFailureAttributionAtTheDefault(t *testing.T) {
	settings := client.PipelineMergeTrainSettings{BuildFailureAttribution: client.PipelineMergeTrainBuildFailureAttributionOff}
	if sentence := pipelineTrainBuildFailureAttributionSentence(settings, false); sentence != "" {
		t.Fatalf("off, unnamed, says nothing; got %q", sentence)
	}
	if sentence := pipelineTrainBuildFailureAttributionSentence(client.PipelineMergeTrainSettings{}, true); sentence != "" {
		t.Fatalf("a platform that predates the setting says nothing; got %q", sentence)
	}
}
