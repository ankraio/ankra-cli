package cmd

import (
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestPipelineTrainEnableSendsFrontCarPriorityOnlyWhenGiven(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	if mock.settingsRequest.FrontCarPriority != nil {
		t.Fatalf("an enable without the flag keeps the current value, got %q", *mock.settingsRequest.FrontCarPriority)
	}
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, FrontCarPriority: "on"}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--front-car-priority", " On ",
		"--repository", testPipelineRepositoryID)
	if runError != nil || mock.settingsRequest.FrontCarPriority == nil || *mock.settingsRequest.FrontCarPriority != "on" {
		t.Fatalf("enable --front-car-priority on sends on, got %v / %+v", runError, mock.settingsRequest)
	}
	if !strings.Contains(output, "Front car priority: on; the car that can merge next may run more steps at once") {
		t.Fatalf("the stored setting is described:\n%s", output)
	}
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, FrontCarPriority: "off"}
	output, runError = runPipelineTrainCommand(t, mock, "enable", "--front-car-priority", "off",
		"--repository", testPipelineRepositoryID)
	if runError != nil || *mock.settingsRequest.FrontCarPriority != "off" ||
		!strings.Contains(output, "Front car priority: off; every car is held to the same step cap") {
		t.Fatalf("enable --front-car-priority off: %v\n%s", runError, output)
	}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--front-car-priority", "yes",
		"--repository", testPipelineRepositoryID); runError == nil || exitCodeFor(runError) != exitUsage {
		t.Fatalf("a value that is neither on nor off is a usage error, got %v", runError)
	}
	if command := newPipelineTrainSettingsCommand("disable", "off", false); command.Flags().Lookup(
		"front-car-priority") != nil {
		t.Fatal("disable takes no --front-car-priority")
	}
}

func TestPipelineTrainEnableSaysAnOlderPlatformDidNotStoreFrontCarPriority(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1}}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--front-car-priority", "on",
		"--repository", testPipelineRepositoryID)
	if runError == nil || !strings.Contains(runError.Error(), "did not store --front-car-priority") {
		t.Fatalf("expected the unstored setting reported, got %v", runError)
	}
	if strings.Contains(output, "Front car priority") {
		t.Fatalf("a platform that sent no value is not described:\n%s", output)
	}
}

func TestPipelineTrainListSaysWhichCarIsFrontItsStepCapAndWhy(t *testing.T) {
	reason := "Front car priority: run #27272 (pull request #7901) can merge next, so its ready steps are " +
		"dispatched before those of the cars behind it. It may run 16 steps at once instead of 4: the least of 16, " +
		"a quarter of the pool's 158 slots (39) and its 34 running and ready steps."
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings: client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, FrontCarPriority: "on"},
		FrontCar: &client.PipelineMergeTrainFrontCar{PipelineRunID: "run-1", RunNumber: 27272,
			PullRequestNumber: 7901, StepCap: 16, IsStepCapRaised: true, Reason: reason},
	}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	for _, expected := range []string{"Front car priority: on;", "Front car: run #27272 (pull request #7901), step cap 16. " + reason} {
		if !strings.Contains(output, expected) {
			t.Fatalf("the list must say %q:\n%s", expected, output)
		}
	}
	jsonOutput, jsonError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID,
		"-o", "json")
	if jsonError != nil || !strings.Contains(jsonOutput, `"front_car_priority": "on"`) ||
		!strings.Contains(jsonOutput, `"step_cap": 16`) || !strings.Contains(jsonOutput, `"is_step_cap_raised": true`) {
		t.Fatalf("the structured list carries the setting and the front car: %v\n%s", jsonError, jsonOutput)
	}

	mock.train = &client.PipelineMergeTrain{Settings: client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2}}
	output, runError = runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil || strings.Contains(output, "Front car") {
		t.Fatalf("a platform that predates front car priority is not described: %v\n%s", runError, output)
	}
	if sentence := pipelineTrainFrontCarSentence(&client.PipelineMergeTrainFrontCar{RunNumber: 9, PullRequestNumber: 3,
		StepCap: 4}); sentence != "Front car: run #9 (pull request #3), step cap 4." {
		t.Fatalf("a front car with no reason is one sentence, got %q", sentence)
	}
}
