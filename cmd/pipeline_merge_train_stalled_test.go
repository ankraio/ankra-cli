package cmd

import (
	"strings"
	"testing"

	"ankra/internal/client"
)

func stalledTrainText(value string) *string { return &value }

// TestPipelineTrainListOpensWithTheStalledLine pins the first line of a
// stalled train: how many pull requests it holds, since when it has merged
// nothing, and the platform's reason, ahead of everything else.
func TestPipelineTrainListOpensWithTheStalledLine(t *testing.T) {
	threshold := 112
	reason := "The front car (#7847, #7852, #7863 and #7837) is testing its 4th car on run #27093, started " +
		"1h51m ago: 50 of 57 steps have finished. "
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings: client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 5},
		Entries: []client.PipelineMergeTrainEntry{
			{ID: "entry-1", PullRequestNumber: 7847, Status: "testing"},
			{ID: "entry-2", PullRequestNumber: 7852, Status: "queued"},
		},
		LastMergedAt:          stalledTrainText("2026-12-12T19:32:26.123456Z"),
		StalledSince:          stalledTrainText("2026-12-12T19:32:26.123456Z"),
		StallReason:           &reason,
		StallThresholdMinutes: &threshold,
	}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	want := "STALLED: the train holds 2 pull requests and has merged nothing since 2026-12-12 19:32 UTC. The front " +
		"car (#7847, #7852, #7863 and #7837) is testing its 4th car on run #27093, started 1h51m ago: 50 of 57 " +
		"steps have finished.\nMerge train: on"
	if !strings.HasPrefix(output, want) {
		t.Fatalf("a stalled train opens with the stalled line and its reason, got:\n%s", output)
	}

	for _, format := range []string{"json", "yaml"} {
		structured, structuredError := runPipelineTrainCommand(t, mock, "list", "--repository",
			testPipelineRepositoryID, "-o", format)
		if structuredError != nil {
			t.Fatalf("list -o %s: %v", format, structuredError)
		}
		for _, field := range []string{"last_merged_at", "stalled_since", "stall_reason", "stall_threshold_minutes"} {
			if !strings.Contains(structured, field) {
				t.Fatalf("-o %s lacks %s:\n%s", format, field, structured)
			}
		}
	}
}

// TestPipelineTrainListSaysNothingOfAStallWhenThereIsNone covers a train
// that is merging, a platform that predates the stall reading, a stalled
// train of one pull request with no reason, and a time this build cannot
// read, which is printed as the platform sent it.
func TestPipelineTrainListSaysNothingOfAStallWhenThereIsNone(t *testing.T) {
	moving := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings:     client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2},
		Entries:      []client.PipelineMergeTrainEntry{{ID: "entry-1", PullRequestNumber: 12, Status: "testing"}},
		LastMergedAt: stalledTrainText("2026-12-13T02:10:00Z"),
	}}
	for name, mock := range map[string]*pipelineTrainMock{
		"a train that is merging":     moving,
		"a platform that predates it": {train: &client.PipelineMergeTrain{Settings: client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2}}},
		"an empty stalled_since":      {train: &client.PipelineMergeTrain{StalledSince: stalledTrainText("")}},
		"a blank stalled_since":       {train: &client.PipelineMergeTrain{StalledSince: stalledTrainText("  ")}},
	} {
		output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
		if runError != nil {
			t.Fatalf("%s: list: %v", name, runError)
		}
		if strings.Contains(output, "STALLED") || !strings.HasPrefix(output, "Merge train:") {
			t.Fatalf("%s prints no stalled line, got:\n%s", name, output)
		}
	}
	structured, structuredError := runPipelineTrainCommand(t, moving, "list", "--repository",
		testPipelineRepositoryID, "-o", "json")
	if structuredError != nil || strings.Contains(structured, "stalled_since") ||
		!strings.Contains(structured, `"last_merged_at": "2026-12-13T02:10:00Z"`) {
		t.Fatalf("-o json of a moving train carries its last merge and no stall: %v\n%s", structuredError, structured)
	}

	blank := "  "
	bare := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings:     client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1},
		Entries:      []client.PipelineMergeTrainEntry{{ID: "entry-1", PullRequestNumber: 12, Status: "queued"}},
		StalledSince: stalledTrainText("yesterday evening"),
		StallReason:  &blank,
	}}
	output, runError := runPipelineTrainCommand(t, bare, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	if !strings.HasPrefix(output, "STALLED: the train holds 1 pull request and has merged nothing since yesterday "+
		"evening.\nMerge train: on") {
		t.Fatalf("a stall with no reason and an unreadable time is still said, as sent, got:\n%s", output)
	}
}
