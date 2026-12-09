package cmd

import (
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestPipelineTrainEnableSendsTreeVerifiedCarsOnlyWhenGiven(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	if mock.settingsRequest.TreeVerifiedCars != nil {
		t.Fatalf("an enable without --tree-verified-cars keeps the current value, got %v",
			*mock.settingsRequest.TreeVerifiedCars)
	}
	isOn := true
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, TreeVerifiedCars: &isOn}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--tree-verified-cars", " On ",
		"--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("enable --tree-verified-cars on: %v", runError)
	}
	if mock.settingsRequest.TreeVerifiedCars == nil || !*mock.settingsRequest.TreeVerifiedCars {
		t.Fatalf("settings request = %+v", mock.settingsRequest)
	}
	if !strings.Contains(output, "Tree-verified cars: on") {
		t.Fatalf("output does not say the setting:\n%s", output)
	}
	isOff := false
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2, TreeVerifiedCars: &isOff}
	output, runError = runPipelineTrainCommand(t, mock, "enable", "--tree-verified-cars", "off",
		"--repository", testPipelineRepositoryID)
	if runError != nil || mock.settingsRequest.TreeVerifiedCars == nil || *mock.settingsRequest.TreeVerifiedCars {
		t.Fatalf("enable --tree-verified-cars off sends false, got %v / %+v", runError, mock.settingsRequest)
	}
	if !strings.Contains(output, "Tree-verified cars: off") {
		t.Fatalf("output does not say the setting is off:\n%s", output)
	}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--tree-verified-cars", "yes",
		"--repository", testPipelineRepositoryID); runError == nil || exitCodeFor(runError) != exitUsage {
		t.Fatalf("a value other than on or off is a usage error, got %v", runError)
	}
	if command := newPipelineTrainSettingsCommand("disable", "off", false); command.Flags().Lookup(
		"tree-verified-cars") != nil {
		t.Fatal("disable takes no --tree-verified-cars")
	}
}

func TestPipelineTrainEnableSaysAnOlderPlatformDidNotStoreTreeVerifiedCars(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1}}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--tree-verified-cars", "on",
		"--repository", testPipelineRepositoryID)
	if runError == nil || !strings.Contains(runError.Error(), "did not store --tree-verified-cars") {
		t.Fatalf("expected the unstored setting reported, got %v", runError)
	}
	if strings.Contains(output, "Tree-verified cars") {
		t.Fatalf("a platform that sent no value is not described:\n%s", output)
	}
}

func TestPipelineTrainInfrastructureRecoverySentenceNamesThePacedRebuildAndTheHold(t *testing.T) {
	isOn := true
	sentence := pipelineTrainInfrastructureRecoverySentence(client.PipelineMergeTrainSettings{
		InfrastructureRecovery: &isOn})
	for _, phrase := range []string{"waiting_for_head_check", "every 10 minutes for up to 12 hours",
		"no new car is built"} {
		if !strings.Contains(sentence, phrase) {
			t.Fatalf("the recovery sentence misses %q: %s", phrase, sentence)
		}
	}
	command := newPipelineTrainSettingsCommand("enable", "on", true)
	for _, phrase := range []string{"run_untested", "Waiting for the CI pool", "--tree-verified-cars on|off"} {
		if !strings.Contains(command.Long, phrase) {
			t.Fatalf("enable --help misses %q", phrase)
		}
	}
}
