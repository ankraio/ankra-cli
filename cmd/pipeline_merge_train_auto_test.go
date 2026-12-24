package cmd

import (
	"strings"
	"testing"

	"ankra/internal/client"
)

func pipelineTrainAutoSettings() *client.PipelineMergeTrainSettings {
	isAuto := true
	sideLanes := 2
	maxCarsReason := "8: 2 of the last 30 pull requests to leave the train failed on their own work"
	sideLanesReason := "2: 3 suspects set aside, 3 of 16 run slots free with one kept for the train's car"
	return &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 8, MaxCarsAuto: &isAuto,
		MaxCarsReason: &maxCarsReason, SideLanes: &sideLanes, SideLanesAuto: &isAuto,
		SideLanesReason: &sideLanesReason}
}

func TestPipelineTrainEnableSendsAutoForMaxCarsAndSideLanes(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: pipelineTrainAutoSettings()}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--max-cars", "auto", "--side-lanes", "AUTO",
		"--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("enable --max-cars auto --side-lanes auto: %v", runError)
	}
	if mock.settingsRequest.MaxCars == nil || !mock.settingsRequest.MaxCars.IsAuto {
		t.Fatalf("--max-cars auto sends auto, got %+v", mock.settingsRequest.MaxCars)
	}
	if mock.settingsRequest.SideLanes == nil || !mock.settingsRequest.SideLanes.IsAuto {
		t.Fatalf("--side-lanes auto sends auto, got %+v", mock.settingsRequest.SideLanes)
	}
	for _, want := range []string{
		"testing 8 car(s) at once (auto: 2 of the last 30 pull requests to leave the train failed on " +
			"their own work).",
		"Side lanes: 2 (auto: 3 suspects set aside, 3 of 16 run slots free with one kept for the train's car);",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("output lacks %q:\n%s", want, output)
		}
	}
}

func TestPipelineTrainEnableNeverWritesBackAnEffectiveNumber(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: pipelineTrainAutoSettings()}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit", "on",
		"--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable --auto-admit on: %v", runError)
	}
	if mock.settingsRequest.MaxCars != nil || mock.settingsRequest.SideLanes != nil {
		t.Fatalf("a setting in auto stays in auto when its flag is not named, got max cars %v, side lanes %v",
			mock.settingsRequest.MaxCars, mock.settingsRequest.SideLanes)
	}
}

func TestPipelineTrainEnableSendsANumberThatTakesASettingOutOfAuto(t *testing.T) {
	isNotAuto := false
	sideLanes := 1
	mock := &pipelineTrainMock{settingsAnswer: &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 5,
		MaxCarsAuto: &isNotAuto, SideLanes: &sideLanes, SideLanesAuto: &isNotAuto}}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--max-cars", " 5 ", "--side-lanes", "1",
		"--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable --max-cars 5 --side-lanes 1: %v", runError)
	}
	if mock.settingsRequest.MaxCars == nil || *mock.settingsRequest.MaxCars != *client.PipelineMergeTrainNumber(5) {
		t.Fatalf("--max-cars 5 sends 5, got %v", mock.settingsRequest.MaxCars)
	}
	if mock.settingsRequest.SideLanes == nil ||
		*mock.settingsRequest.SideLanes != *client.PipelineMergeTrainNumber(1) {
		t.Fatalf("--side-lanes 1 sends 1, got %v", mock.settingsRequest.SideLanes)
	}
}

func TestPipelineTrainEnableRefusesMaxCarsOutOfRange(t *testing.T) {
	for _, refused := range []string{"0", "17", "-1", "automatic", ""} {
		mock := &pipelineTrainMock{}
		_, runError := runPipelineTrainCommand(t, mock, "enable", "--max-cars", refused,
			"--repository", testPipelineRepositoryID)
		if runError == nil || exitCodeFor(runError) != exitUsage ||
			!strings.Contains(runError.Error(), "--max-cars must be between 1 and 16 or auto") {
			t.Fatalf("--max-cars %q is a usage error, got %v", refused, runError)
		}
		if mock.settingsRequest != nil {
			t.Fatalf("--max-cars %q sent a request: %+v", refused, mock.settingsRequest)
		}
	}
}

func TestPipelineTrainEnableSaysAnOlderPlatformDidNotStoreAuto(t *testing.T) {
	sideLanes := 2
	mock := &pipelineTrainMock{settingsAnswer: &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1,
		SideLanes: &sideLanes}}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--max-cars", "auto", "--side-lanes", "auto",
		"--repository", testPipelineRepositoryID)
	if runError == nil || !strings.Contains(runError.Error(), "did not store --max-cars auto: it predates auto") ||
		!strings.Contains(runError.Error(), "did not store --side-lanes auto: it predates auto") {
		t.Fatalf("expected both unstored auto settings reported, got %v", runError)
	}
	if strings.Contains(output, "(auto") {
		t.Fatalf("a platform that sent no auto flag is not described as auto:\n%s", output)
	}

	isNotAuto := false
	mock.settingsAnswer = &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1, MaxCarsAuto: &isNotAuto}
	_, runError = runPipelineTrainCommand(t, mock, "enable", "--max-cars", "auto",
		"--repository", testPipelineRepositoryID)
	if runError == nil || !strings.Contains(runError.Error(), "did not store --max-cars auto;") {
		t.Fatalf("an auto that read back as a number is reported, got %v", runError)
	}
}

func TestPipelineTrainListShowsTheEffectiveValueAndItsReason(t *testing.T) {
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{Settings: *pipelineTrainAutoSettings()}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	for _, want := range []string{
		"Merge train: on, 8 car(s) tested at once (auto: 2 of the last 30 pull requests",
		"Side lanes: 2 (auto: 3 suspects set aside",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("list lacks %q:\n%s", want, output)
		}
	}
	jsonOutput, jsonError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID,
		"-o", "json")
	if jsonError != nil {
		t.Fatalf("list -o json: %v", jsonError)
	}
	for _, want := range []string{`"max_cars": 8`, `"max_cars_auto": true`, `"max_cars_reason": "8: 2 of`,
		`"side_lanes_auto": true`, `"side_lanes_reason": "2: 3 suspects`} {
		if !strings.Contains(jsonOutput, want) {
			t.Fatalf("json output lacks %s:\n%s", want, jsonOutput)
		}
	}

	isNotAuto := false
	numbered := &pipelineTrainMock{train: &client.PipelineMergeTrain{Settings: client.PipelineMergeTrainSettings{
		Enabled: true, MaxCars: 3, MaxCarsAuto: &isNotAuto}}}
	output, runError = runPipelineTrainCommand(t, numbered, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	if !strings.Contains(output, "Merge train: on, 3 car(s) tested at once.") {
		t.Fatalf("a number is shown without auto:\n%s", output)
	}
}

func TestPipelineTrainAutoSuffixWithoutAReason(t *testing.T) {
	isAuto := true
	blank := "  "
	onlyTheNumber := "3:"
	otherNumber := "5: a reason about another number."
	if suffix := pipelineTrainAutoSuffix(3, &isAuto, nil); suffix != " (auto)" {
		t.Fatalf("auto without a reason = %q", suffix)
	}
	if suffix := pipelineTrainAutoSuffix(3, &isAuto, &blank); suffix != " (auto)" {
		t.Fatalf("auto with a blank reason = %q", suffix)
	}
	if suffix := pipelineTrainAutoSuffix(3, &isAuto, &onlyTheNumber); suffix != " (auto)" {
		t.Fatalf("auto with a reason that is only the number = %q", suffix)
	}
	if suffix := pipelineTrainAutoSuffix(3, &isAuto, &otherNumber); suffix != " (auto: 5: a reason about another number)" {
		t.Fatalf("a reason that opens with another number keeps it, got %q", suffix)
	}
	if suffix := pipelineTrainAutoSuffix(3, nil, nil); suffix != "" {
		t.Fatalf("a platform without auto = %q", suffix)
	}
}

func TestPipelineTrainEnableHelpExplainsAuto(t *testing.T) {
	command := newPipelineTrainSettingsCommand("enable", "on", true)
	for _, phrase := range []string{"--max-cars <n>|auto", "--side-lanes auto", "(auto: <reason>)"} {
		if !strings.Contains(command.Long, phrase) {
			t.Fatalf("enable --help misses %q", phrase)
		}
	}
	if !strings.Contains(command.Example, "--max-cars auto --side-lanes auto") {
		t.Fatal("enable --help has no auto example")
	}
}
