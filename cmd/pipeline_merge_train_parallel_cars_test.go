package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestPipelineTrainEnableSendsParallelCarsOnlyWhenGiven(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	if mock.settingsRequest.ParallelCars != nil || mock.settingsRequest.ParallelCarsCeiling != nil {
		t.Fatalf("an enable without the flags keeps the current values, got %+v", mock.settingsRequest)
	}
	two := 2
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, ParallelCars: &two}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--parallel-cars", "2",
		"--repository", testPipelineRepositoryID)
	if runError != nil || mock.settingsRequest.ParallelCars != 2 {
		t.Fatalf("enable --parallel-cars 2 sends 2, got %v / %+v", runError, mock.settingsRequest)
	}
	if !strings.Contains(output, "Parallel cars: 2; up to 2 batches") {
		t.Fatalf("output does not say the setting:\n%s", output)
	}
}

func TestPipelineTrainEnableSendsParallelCarsAutoWithItsCeiling(t *testing.T) {
	isAuto, ceiling, one := true, 6, 1
	mock := &pipelineTrainMock{settingsAnswer: &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2,
		ParallelCars: &one, ParallelCarsAuto: &isAuto, ParallelCarsCeiling: &ceiling,
		ParallelCarsDecision: &client.PipelineMergeTrainParallelCarsDecision{ParallelCars: 4,
			Reason: "4: 1 in flight; 53 of 92 step slots free"}}}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--parallel-cars", "AUTO",
		"--parallel-cars-ceiling", "6", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("enable --parallel-cars auto: %v", runError)
	}
	body, marshalError := json.Marshal(mock.settingsRequest)
	if marshalError != nil {
		t.Fatalf("marshal: %v", marshalError)
	}
	if !strings.Contains(string(body), `"parallel_cars":"auto"`) ||
		!strings.Contains(string(body), `"parallel_cars_ceiling":6`) {
		t.Fatalf("the body carries auto and the ceiling: %s", body)
	}
	if !strings.Contains(output, "Parallel cars: auto, up to 6 batches at once as free CI allows; now 4 (4: 1 in flight") {
		t.Fatalf("output does not say the decision:\n%s", output)
	}
	mock.settingsAnswer.ParallelCarsDecision = nil
	output, _ = runPipelineTrainCommand(t, mock, "enable", "--parallel-cars", "auto",
		"--repository", testPipelineRepositoryID)
	if !strings.Contains(output, "not decided yet") {
		t.Fatalf("a train in auto before its first pass says so:\n%s", output)
	}
}

func TestPipelineTrainEnableRefusesParallelCarsOutOfRange(t *testing.T) {
	for _, refused := range [][]string{{"--parallel-cars", "0"}, {"--parallel-cars", "5"},
		{"--parallel-cars", "many"}, {"--parallel-cars-ceiling", "0"}, {"--parallel-cars-ceiling", "9"}} {
		mock := &pipelineTrainMock{}
		_, runError := runPipelineTrainCommand(t, mock, append([]string{"enable"},
			append(refused, "--repository", testPipelineRepositoryID)...)...)
		if runError == nil || exitCodeFor(runError) != exitUsage {
			t.Fatalf("%v is a usage error, got %v", refused, runError)
		}
		if mock.settingsRequest != nil {
			t.Fatalf("%v sent a request: %+v", refused, mock.settingsRequest)
		}
	}
}

func TestPipelineTrainEnableSaysAnOlderPlatformDidNotStoreParallelCarsAuto(t *testing.T) {
	two := 2
	mock := &pipelineTrainMock{settingsAnswer: &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1,
		ParallelCars: &two}}
	_, runError := runPipelineTrainCommand(t, mock, "enable", "--parallel-cars", "auto",
		"--repository", testPipelineRepositoryID)
	if runError == nil || !strings.Contains(runError.Error(), "predates parallel cars in auto") {
		t.Fatalf("expected the unstored auto reported, got %v", runError)
	}
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1}
	_, runError = runPipelineTrainCommand(t, mock, "enable", "--parallel-cars", "2",
		"--repository", testPipelineRepositoryID)
	if runError == nil || !strings.Contains(runError.Error(), "did not store --parallel-cars") {
		t.Fatalf("expected the unstored number reported, got %v", runError)
	}
	if command := newPipelineTrainSettingsCommand("disable", "off", false); command.Flags().Lookup(
		"parallel-cars") != nil {
		t.Fatal("disable takes no --parallel-cars")
	}
}
