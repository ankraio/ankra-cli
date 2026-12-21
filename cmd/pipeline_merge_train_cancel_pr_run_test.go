package cmd

import (
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestPipelineTrainEnableSendsCancelPullRequestRunOnlyWhenGiven(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	if mock.settingsRequest.CancelPullRequestRun != nil {
		t.Fatalf("an enable without the flag keeps the current value, got %q", *mock.settingsRequest.CancelPullRequestRun)
	}
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2,
		CancelPullRequestRunWhenCarTests: "on"}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--cancel-pr-run-when-car-tests", " On ",
		"--repository", testPipelineRepositoryID)
	if runError != nil || mock.settingsRequest.CancelPullRequestRun == nil ||
		*mock.settingsRequest.CancelPullRequestRun != "on" {
		t.Fatalf("enable --cancel-pr-run-when-car-tests on sends on, got %v / %+v", runError, mock.settingsRequest)
	}
	if !strings.Contains(output, "Cancel pull request run when car tests: on") {
		t.Fatalf("output does not say the setting:\n%s", output)
	}
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2,
		CancelPullRequestRunWhenCarTests: "off"}
	output, runError = runPipelineTrainCommand(t, mock, "enable", "--cancel-pr-run-when-car-tests", "off",
		"--repository", testPipelineRepositoryID)
	if runError != nil || *mock.settingsRequest.CancelPullRequestRun != "off" ||
		!strings.Contains(output, "Cancel pull request run when car tests: off") {
		t.Fatalf("enable --cancel-pr-run-when-car-tests off: %v\n%s", runError, output)
	}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--cancel-pr-run-when-car-tests", "yes",
		"--repository", testPipelineRepositoryID); runError == nil || exitCodeFor(runError) != exitUsage {
		t.Fatalf("a value other than on or off is a usage error, got %v", runError)
	}
	if command := newPipelineTrainSettingsCommand("disable", "off", false); command.Flags().Lookup(
		"cancel-pr-run-when-car-tests") != nil {
		t.Fatal("disable takes no --cancel-pr-run-when-car-tests")
	}
}

func TestPipelineTrainEnableSaysAnOlderPlatformDidNotStoreCancelPullRequestRun(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1}}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--cancel-pr-run-when-car-tests", "on",
		"--repository", testPipelineRepositoryID)
	if runError == nil || !strings.Contains(runError.Error(), "did not store --cancel-pr-run-when-car-tests") {
		t.Fatalf("expected the unstored setting reported, got %v", runError)
	}
	if strings.Contains(output, "Cancel pull request run when car tests") {
		t.Fatalf("a platform that sent no value is not described:\n%s", output)
	}
}

func TestPipelineTrainListShowsTheRunsStoodDownForCars(t *testing.T) {
	stoodDown := 1
	lastDay := 4
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings: client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2,
			CancelPullRequestRunWhenCarTests: "on"},
		Entries: []client.PipelineMergeTrainEntry{
			{ID: "e1", PullRequestNumber: 12, Status: "testing", PullRequestRunsStoodDown: &stoodDown},
			{ID: "e2", PullRequestNumber: 13, Status: "testing"},
		},
		PullRequestRunsStoodDownLastDay: &lastDay}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	if !strings.Contains(output, "Pull request runs stood down for cars in the last 24 hours: 4.") ||
		strings.Count(output, "own run stood down") != 1 {
		t.Fatalf("list shows the count and marks only the entry whose run was stood down:\n%s", output)
	}
	jsonOutput, jsonError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID,
		"-o", "json")
	if jsonError != nil || !strings.Contains(jsonOutput, `"pull_request_runs_stood_down_last_day": 4`) ||
		!strings.Contains(jsonOutput, `"cancel_pull_request_run_when_car_tests": "on"`) {
		t.Fatalf("-o json carries the fields: %v\n%s", jsonError, jsonOutput)
	}
}

func TestPipelineTrainStoodDownSentenceIsQuietOnAnOlderPlatformOrWithTheSettingOff(t *testing.T) {
	zero := 0
	if sentence := pipelineTrainStoodDownSentence(&client.PipelineMergeTrain{}); sentence != "" {
		t.Fatalf("a platform that sent no count says nothing, got %q", sentence)
	}
	off := &client.PipelineMergeTrain{PullRequestRunsStoodDownLastDay: &zero,
		Settings: client.PipelineMergeTrainSettings{CancelPullRequestRunWhenCarTests: "off"}}
	if sentence := pipelineTrainStoodDownSentence(off); sentence != "" {
		t.Fatalf("nothing stood down with the setting off says nothing, got %q", sentence)
	}
}
