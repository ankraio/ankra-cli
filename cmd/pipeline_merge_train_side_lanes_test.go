package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestPipelineTrainEnableSendsSideLanesOnlyWhenGiven(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	if mock.settingsRequest.SideLanes != nil {
		t.Fatalf("an enable without --side-lanes keeps the current value, got %s", *mock.settingsRequest.SideLanes)
	}
	sideLanes := 3
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, SideLanes: &sideLanes}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--side-lanes", "3",
		"--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("enable --side-lanes 3: %v", runError)
	}
	if mock.settingsRequest.SideLanes == nil || *mock.settingsRequest.SideLanes != *client.PipelineMergeTrainNumber(3) {
		t.Fatalf("settings request = %+v", mock.settingsRequest)
	}
	if !strings.Contains(output, "Side lanes: 3") || !strings.Contains(output, "up to 3 at once") {
		t.Fatalf("output does not say the setting:\n%s", output)
	}
	noSideLanes := 0
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, SideLanes: &noSideLanes}
	output, runError = runPipelineTrainCommand(t, mock, "enable", "--side-lanes", "0",
		"--repository", testPipelineRepositoryID)
	if runError != nil || mock.settingsRequest.SideLanes == nil ||
		*mock.settingsRequest.SideLanes != *client.PipelineMergeTrainNumber(0) {
		t.Fatalf("enable --side-lanes 0 sends 0, got %v / %+v", runError, mock.settingsRequest)
	}
	if !strings.Contains(output, "Side lanes: off") {
		t.Fatalf("output does not say the side lane is off:\n%s", output)
	}
	if command := newPipelineTrainSettingsCommand("disable", "off", false); command.Flags().Lookup(
		"side-lanes") != nil {
		t.Fatal("disable takes no --side-lanes")
	}
}

func TestPipelineTrainEnableSendsSideLanesInTheRequestBody(t *testing.T) {
	request := client.SetPipelineMergeTrainSettingsRequest{Enabled: true, SideLanes: client.PipelineMergeTrainNumber(3)}
	body, marshalError := json.Marshal(request)
	if marshalError != nil {
		t.Fatalf("marshal: %v", marshalError)
	}
	if !strings.Contains(string(body), `"side_lanes":3`) {
		t.Fatalf("body lacks side_lanes: %s", body)
	}
	body, marshalError = json.Marshal(client.SetPipelineMergeTrainSettingsRequest{Enabled: true})
	if marshalError != nil {
		t.Fatalf("marshal: %v", marshalError)
	}
	if strings.Contains(string(body), "side_lanes") {
		t.Fatalf("a request that names no side lanes sends none: %s", body)
	}
	body, marshalError = json.Marshal(client.SetPipelineMergeTrainSettingsRequest{Enabled: true,
		SideLanes: client.PipelineMergeTrainNumber(0)})
	if marshalError != nil {
		t.Fatalf("marshal: %v", marshalError)
	}
	if !strings.Contains(string(body), `"side_lanes":0`) {
		t.Fatalf("--side-lanes 0 is sent, not dropped: %s", body)
	}
}

func TestPipelineTrainEnableRefusesSideLanesOutOfRange(t *testing.T) {
	for _, refused := range []string{"-1", "9", "many"} {
		mock := &pipelineTrainMock{}
		_, runError := runPipelineTrainCommand(t, mock, "enable", "--side-lanes", refused,
			"--repository", testPipelineRepositoryID)
		if runError == nil || exitCodeFor(runError) != exitUsage ||
			!strings.Contains(runError.Error(), "--side-lanes must be between 0 and 8") {
			t.Fatalf("--side-lanes %s is a usage error, got %v", refused, runError)
		}
		if mock.settingsRequest != nil {
			t.Fatalf("--side-lanes %s sent a request: %+v", refused, mock.settingsRequest)
		}
	}
}

func TestPipelineTrainEnableSaysAnOlderPlatformDidNotStoreSideLanes(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1}}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--side-lanes", "2",
		"--repository", testPipelineRepositoryID)
	if runError == nil || !strings.Contains(runError.Error(), "did not store --side-lanes") {
		t.Fatalf("expected the unstored setting reported, got %v", runError)
	}
	if strings.Contains(output, "Side lanes") {
		t.Fatalf("a platform that sent no value is not described:\n%s", output)
	}
}

func TestPipelineTrainListShowsSideLanes(t *testing.T) {
	sideLanes := 2
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings: client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 4, SideLanes: &sideLanes},
	}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	if !strings.Contains(output, "Side lanes: 2") {
		t.Fatalf("list does not show the side lanes:\n%s", output)
	}
	jsonOutput, jsonError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID,
		"-o", "json")
	if jsonError != nil {
		t.Fatalf("list -o json: %v", jsonError)
	}
	if !strings.Contains(jsonOutput, `"side_lanes": 2`) {
		t.Fatalf("json output lacks side_lanes:\n%s", jsonOutput)
	}

	olderPlatform := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings: client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1},
	}}
	output, runError = runPipelineTrainCommand(t, olderPlatform, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	if strings.Contains(output, "Side lanes") {
		t.Fatalf("a platform that sent no value is not described as off:\n%s", output)
	}
}

func TestPipelineTrainEnableHelpExplainsSideLanes(t *testing.T) {
	command := newPipelineTrainSettingsCommand("enable", "on", true)
	for _, phrase := range []string{"--side-lanes <n>", "suspect_set_aside", "suspect_cleared",
		"side_lane_closed"} {
		if !strings.Contains(command.Long, phrase) {
			t.Fatalf("enable --help misses %q", phrase)
		}
	}
	if !strings.Contains(command.Example, "--side-lanes 3") {
		t.Fatal("enable --help has no --side-lanes example")
	}
}
