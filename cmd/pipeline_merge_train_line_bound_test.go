package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

// pipelineTrainStoredLineBound answers a settings write as a platform that has
// the changed-line bound: the exclusion lists, and the line bound when one is
// stored.
func pipelineTrainStoredLineBound(maxChangedLines *int) *client.PipelineMergeTrainSettings {
	settings := pipelineTrainNothingExcluded()
	settings.AutoAdmitMaxChangedLines = maxChangedLines
	return settings
}

func TestPipelineTrainEnableSendsTheLineBoundOnlyWhenNamed(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: pipelineTrainNothingExcluded()}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	if mock.settingsRequest.AutoAdmitMaxChangedLines != nil {
		t.Fatalf("an enable naming no line bound keeps it, got %+v", mock.settingsRequest)
	}

	stored := 1500
	mock.settingsAnswer = pipelineTrainStoredLineBound(&stored)
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-max-changed-lines", "1500",
		"--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable with a line bound: %v", runError)
	}
	request := mock.settingsRequest
	if request.AutoAdmitMaxChangedLines == nil || *request.AutoAdmitMaxChangedLines == nil ||
		**request.AutoAdmitMaxChangedLines != 1500 {
		t.Fatalf("line bound sent %v, want 1500", request.AutoAdmitMaxChangedLines)
	}
	if request.AutoAdmitMaxChangedFiles != nil || request.AutoAdmitExcludedPaths != nil ||
		request.AutoAdmitExcludedLabels != nil || request.AutoAdmitStaleGreen != nil || request.AutoAdmit != nil {
		t.Fatalf("--auto-admit-max-changed-lines sent something it did not name: %+v", request)
	}

	mock.settingsAnswer = pipelineTrainNothingExcluded()
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-max-changed-lines-none",
		"--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable --auto-admit-max-changed-lines-none: %v", runError)
	}
	encoded, encodeError := json.Marshal(mock.settingsRequest)
	if encodeError != nil {
		t.Fatalf("encode: %v", encodeError)
	}
	if string(encoded) != `{"enabled":true,"auto_admit_max_changed_lines":null}` {
		t.Fatalf("the platform refuses 0, so removing the line bound is null and nothing else: %s", encoded)
	}
}

func TestPipelineTrainEnableRefusesABadLineBoundAndSendsNothing(t *testing.T) {
	cases := map[string][]string{
		"a line bound of 0":            {"--auto-admit-max-changed-lines", "0"},
		"a line bound below 0":         {"--auto-admit-max-changed-lines=-1"},
		"a line bound above the limit": {"--auto-admit-max-changed-lines", "10000001"},
		"a line bound and none":        {"--auto-admit-max-changed-lines", "1500", "--auto-admit-max-changed-lines-none"},
	}
	for name, flags := range cases {
		t.Run(name, func(t *testing.T) {
			mock := &pipelineTrainMock{}
			arguments := append([]string{"enable", "--repository", testPipelineRepositoryID}, flags...)
			_, runError := runPipelineTrainCommand(t, mock, arguments...)
			if runError == nil || exitCodeFor(runError) != exitUsage {
				t.Fatalf("want a usage error, got %v", runError)
			}
			if mock.settingsRequest != nil {
				t.Fatalf("sent %+v", mock.settingsRequest)
			}
		})
	}
	_, runError := runPipelineTrainCommand(t, &pipelineTrainMock{}, "enable", "--repository",
		testPipelineRepositoryID, "--auto-admit-max-changed-lines", "0")
	if runError == nil || !strings.Contains(runError.Error(), "--auto-admit-max-changed-lines-none") {
		t.Fatalf("the refusal does not name the way to remove the bound: %v", runError)
	}
}

func TestPipelineTrainEnableAcceptsTheLineBoundsThePlatformAccepts(t *testing.T) {
	for _, value := range []string{"1", "10000000"} {
		stored := 1
		mock := &pipelineTrainMock{settingsAnswer: pipelineTrainStoredLineBound(&stored)}
		if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID,
			"--auto-admit-max-changed-lines", value); runError != nil {
			t.Fatalf("--auto-admit-max-changed-lines %s: %v", value, runError)
		}
	}
}

func TestPipelineTrainEnableSaysTheLineBoundItStored(t *testing.T) {
	stored := 1500
	mock := &pipelineTrainMock{settingsAnswer: pipelineTrainStoredLineBound(&stored)}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-max-changed-lines", "1500",
		"--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	if !strings.Contains(output, "Changed lines bound: 1500; auto-admit never adds a pull request whose "+
		"additions plus deletions are more.") {
		t.Fatalf("output lacks the stored line bound:\n%s", output)
	}

	mock.settingsAnswer = pipelineTrainNothingExcluded()
	removed, removeError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-max-changed-lines-none",
		"--repository", testPipelineRepositoryID)
	if removeError != nil {
		t.Fatalf("enable --auto-admit-max-changed-lines-none: %v", removeError)
	}
	if !strings.Contains(removed, "Changed lines bound: none") {
		t.Fatalf("a write that removed the bound says so:\n%s", removed)
	}

	quiet, quietError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID)
	if quietError != nil {
		t.Fatalf("enable: %v", quietError)
	}
	if strings.Contains(quiet, "Changed lines bound") {
		t.Fatalf("an enable naming no line bound says nothing of it:\n%s", quiet)
	}
}

func TestPipelineTrainEnableFailsWhenThePlatformDidNotStoreTheLineBound(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: pipelineTrainNothingExcluded()}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-max-changed-lines", "1500",
		"--repository", testPipelineRepositoryID)
	if runError == nil || !strings.Contains(runError.Error(), "did not store --auto-admit-max-changed-lines 1500") {
		t.Fatalf("a platform that answers the exclusions without the line bound predates it, got %v", runError)
	}
	if exitCodeFor(runError) != exitError {
		t.Fatalf("exit code = %d, want %d", exitCodeFor(runError), exitError)
	}
	if strings.Contains(output, "Changed lines bound") {
		t.Fatalf("output describes a line bound the platform never stored:\n%s", output)
	}
}

func TestPipelineTrainListShowsTheLineBound(t *testing.T) {
	stored := 1500
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{Settings: *pipelineTrainStoredLineBound(&stored)}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	if !strings.Contains(output, "Changed lines bound: 1500") {
		t.Fatalf("output lacks the line bound:\n%s", output)
	}
	jsonOutput, jsonError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID,
		"-o", "json")
	if jsonError != nil {
		t.Fatalf("list -o json: %v", jsonError)
	}
	var document struct {
		Settings map[string]any `json:"settings"`
	}
	if decodeError := json.Unmarshal([]byte(jsonOutput), &document); decodeError != nil {
		t.Fatalf("list -o json is not parseable: %v\n%s", decodeError, jsonOutput)
	}
	if document.Settings["auto_admit_max_changed_lines"] != float64(1500) {
		t.Fatalf("settings = %v", document.Settings)
	}
}

func TestPipelineTrainLineBoundFlagsAreOnEnableOnly(t *testing.T) {
	enable := newPipelineTrainSettingsCommand("enable", "on", true)
	for _, want := range []string{"--auto-admit-max-changed-lines <n>", "--auto-admit-max-changed-lines-none"} {
		if !strings.Contains(enable.Long, want) {
			t.Errorf("enable help lacks %q", want)
		}
	}
	disable := newPipelineTrainSettingsCommand("disable", "off", false)
	for _, name := range []string{"auto-admit-max-changed-lines", "auto-admit-max-changed-lines-none"} {
		if enable.Flags().Lookup(name) == nil {
			t.Errorf("enable has no --%s", name)
		}
		if disable.Flags().Lookup(name) != nil {
			t.Errorf("disable takes no --%s", name)
		}
	}
}
