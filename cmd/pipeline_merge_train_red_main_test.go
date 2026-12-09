package cmd

import (
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestPipelineTrainEnableSendsRedMainModeOnlyWhenGiven(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	if mock.settingsRequest.RedMainMode != nil {
		t.Fatalf("an enable without --red-main-mode keeps the current value, got %v", *mock.settingsRequest.RedMainMode)
	}
	isOn := true
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, RedMainMode: &isOn}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--red-main-mode", " On ",
		"--repository", testPipelineRepositoryID)
	if runError != nil || mock.settingsRequest.RedMainMode == nil || !*mock.settingsRequest.RedMainMode {
		t.Fatalf("enable --red-main-mode on sends true, got %v / %+v", runError, mock.settingsRequest)
	}
	if !strings.Contains(output, "Red main mode: on") {
		t.Fatalf("output does not say the setting:\n%s", output)
	}
	isOff := false
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, RedMainMode: &isOff}
	output, runError = runPipelineTrainCommand(t, mock, "enable", "--red-main-mode", "off",
		"--repository", testPipelineRepositoryID)
	if runError != nil || mock.settingsRequest.RedMainMode == nil || *mock.settingsRequest.RedMainMode ||
		!strings.Contains(output, "Red main mode: off") {
		t.Fatalf("enable --red-main-mode off sends false and says so, got %v / %+v:\n%s", runError,
			mock.settingsRequest, output)
	}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--red-main-mode", "yes",
		"--repository", testPipelineRepositoryID); runError == nil || exitCodeFor(runError) != exitUsage {
		t.Fatalf("a value other than on or off is a usage error, got %v", runError)
	}
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--red-main-mode", "on",
		"--repository", testPipelineRepositoryID); runError == nil ||
		!strings.Contains(runError.Error(), "did not store --red-main-mode") {
		t.Fatalf("a platform that predates red main mode is reported, got %v", runError)
	}
	if command := newPipelineTrainSettingsCommand("enable", "on", true); !strings.Contains(command.Long,
		"--red-main-mode on|off") {
		t.Fatal("enable --help does not explain --red-main-mode")
	}
}

func TestPipelineTrainListSaysMainIsRedOnlyWhileItIs(t *testing.T) {
	summary := "main is red since 2026-12-08T20:25:00Z on cluster-api-parity:shard=2, first failing at #7560; " +
		"2 entries waiting; fix candidate #7664"
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings: client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1},
		Main:     &client.PipelineMergeTrainMain{IsRed: true, Summary: &summary, WaitingForMain: 2}}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil || !strings.Contains(output, "Main is red: "+summary+".") {
		t.Fatalf("list says main is red with the platform's summary, got %v:\n%s", runError, output)
	}
	mock.train.Main = &client.PipelineMergeTrainMain{IsRed: true, FailingSteps: []string{"lint", "build"},
		WaitingForMain: 1}
	if output, _ = runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID); !strings.Contains(
		output, "Main is red on lint, build; 1 entries waiting.") {
		t.Fatalf("without a summary, list names the steps:\n%s", output)
	}
	for _, main := range []*client.PipelineMergeTrainMain{nil, {IsRed: false}} {
		mock.train.Main = main
		if output, _ = runPipelineTrainCommand(t, mock, "list", "--repository",
			testPipelineRepositoryID); strings.Contains(output, "Main is red") {
			t.Fatalf("a green main, or a platform that predates the mode, says nothing:\n%s", output)
		}
	}
}
