package cmd

import (
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestPipelineTrainEnableSendsBatchWhenCongestedOnlyWhenGiven(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	if mock.settingsRequest.BatchWhenCongested != nil {
		t.Fatalf("an enable without the flag keeps the current value, got %q", *mock.settingsRequest.BatchWhenCongested)
	}
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, BatchWhenCongested: "on"}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--batch-when-congested", " On ",
		"--repository", testPipelineRepositoryID)
	if runError != nil || mock.settingsRequest.BatchWhenCongested == nil || *mock.settingsRequest.BatchWhenCongested != "on" {
		t.Fatalf("enable --batch-when-congested on sends on, got %v / %+v", runError, mock.settingsRequest)
	}
	if !strings.Contains(output, "Batch when congested: on") {
		t.Fatalf("output does not say the setting:\n%s", output)
	}
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, BatchWhenCongested: "off"}
	output, runError = runPipelineTrainCommand(t, mock, "enable", "--batch-when-congested", "off",
		"--repository", testPipelineRepositoryID)
	if runError != nil || *mock.settingsRequest.BatchWhenCongested != "off" ||
		!strings.Contains(output, "Batch when congested: off") {
		t.Fatalf("enable --batch-when-congested off: %v\n%s", runError, output)
	}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--batch-when-congested", "yes",
		"--repository", testPipelineRepositoryID); runError == nil || exitCodeFor(runError) != exitUsage {
		t.Fatalf("a value other than on or off is a usage error, got %v", runError)
	}
	if command := newPipelineTrainSettingsCommand("disable", "off", false); command.Flags().Lookup(
		"batch-when-congested") != nil {
		t.Fatal("disable takes no --batch-when-congested")
	}
}

func TestPipelineTrainEnableSaysAnOlderPlatformDidNotStoreBatchWhenCongested(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1}}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--batch-when-congested", "on",
		"--repository", testPipelineRepositoryID)
	if runError == nil || !strings.Contains(runError.Error(), "did not store --batch-when-congested") {
		t.Fatalf("expected the unstored setting reported, got %v", runError)
	}
	if strings.Contains(output, "Batch when congested") {
		t.Fatalf("a platform that sent no value is not described:\n%s", output)
	}
}

func TestPipelineTrainListShowsBatchWhenCongestedAndEntriesBoardedWithoutTheirOwnRun(t *testing.T) {
	reason := "boarded while 66 runs were queued in CI, before its own run #7 passed: its car run is its test"
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings: client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, BatchWhenCongested: "on"},
		Entries: []client.PipelineMergeTrainEntry{
			{ID: "e1", PullRequestNumber: 12, Status: "testing", BoardedWithoutOwnRun: &reason},
			{ID: "e2", PullRequestNumber: 13, Status: "queued"},
		}}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	if !strings.Contains(output, "Batch when congested: on") ||
		strings.Count(output, "boarded without its own run") != 1 {
		t.Fatalf("list shows the setting and marks only the batched entry:\n%s", output)
	}
	jsonOutput, jsonError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID,
		"-o", "json")
	if jsonError != nil || !strings.Contains(jsonOutput, `"batch_when_congested": "on"`) ||
		!strings.Contains(jsonOutput, `"boarded_without_own_run"`) {
		t.Fatalf("-o json carries both fields: %v\n%s", jsonError, jsonOutput)
	}
}

// A queued entry with a reason that also boarded without its own run keeps
// both: the reason alone would hide that its car run is its only test.
func TestPipelineTrainStatusLabelKeepsTheBoardedMarkerBesideAQueuedReason(t *testing.T) {
	boarded := "boarded while 40 runs were queued in CI"
	reason := "waiting_for_capacity"
	for name, testCase := range map[string]struct {
		entry client.PipelineMergeTrainEntry
		want  string
	}{
		"queued with a reason, boarded": {
			entry: client.PipelineMergeTrainEntry{Status: "queued", Reason: &reason, BoardedWithoutOwnRun: &boarded},
			want:  "queued (waiting_for_capacity; boarded without its own run)",
		},
		"queued with a reason only": {
			entry: client.PipelineMergeTrainEntry{Status: "queued", Reason: &reason},
			want:  "queued (waiting_for_capacity)",
		},
		"testing, boarded": {
			entry: client.PipelineMergeTrainEntry{Status: "testing", BoardedWithoutOwnRun: &boarded},
			want:  "testing (boarded without its own run)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if label := pipelineTrainStatusLabel(testCase.entry); label != testCase.want {
				t.Errorf("label = %q, want %q", label, testCase.want)
			}
		})
	}
}
