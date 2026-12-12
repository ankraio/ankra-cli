package cmd

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ankra/internal/client"
)

type githubImportMock struct {
	conversion        *client.GitHubWorkflowConversion
	convertError      error
	files             []client.GitHubWorkflowFile
	javaScriptActions bool
	calls             int
}

func (mock *githubImportMock) ConvertGitHubWorkflows(_ context.Context, files []client.GitHubWorkflowFile,
	javaScriptActions bool) (*client.GitHubWorkflowConversion, error) {
	mock.calls++
	mock.files, mock.javaScriptActions = files, javaScriptActions
	return mock.conversion, mock.convertError
}

func okConversion() *client.GitHubWorkflowConversion {
	return &client.GitHubWorkflowConversion{
		Path:         ".ankra/pipeline.yaml",
		PipelineYAML: "kind: Pipeline\n",
		Validation:   client.GitHubConversionValidation{Severity: "ok"},
		Actions: []client.GitHubActionUsage{
			{Reference: "actions/checkout@v4", Status: "native", Detail: "a checkout stage"},
			{Reference: "some/unknown@v1", Status: "unsupported", Detail: "no equivalent"},
		},
		Notes:   []client.GitHubConversionNote{{Source: "w.yml", Message: "runs-on was not converted"}},
		Summary: client.GitHubConversionSummary{Actions: 2, ByStatus: map[string]int{"native": 1, "unsupported": 1}},
	}
}

func repositoryWithWorkflows(t *testing.T, names ...string) string {
	t.Helper()
	directory := t.TempDir()
	workflows := filepath.Join(directory, ".github", "workflows")
	if makeError := os.MkdirAll(workflows, 0o755); makeError != nil {
		t.Fatal(makeError)
	}
	for _, name := range names {
		if writeError := os.WriteFile(filepath.Join(workflows, name), []byte("on: push\n"), 0o644); writeError != nil {
			t.Fatal(writeError)
		}
	}
	return directory
}

type recordedCommand struct {
	name      string
	arguments []string
}

func stubImportRunner(t *testing.T, failing string) *[]recordedCommand {
	t.Helper()
	var recorded []recordedCommand
	previous := importCommandRunner
	importCommandRunner = func(_ context.Context, _ string, name string, arguments ...string) (string, error) {
		recorded = append(recorded, recordedCommand{name, arguments})
		if failing != "" && name+" "+strings.Join(arguments, " ") == failing {
			return "refused", errors.New("exit status 1")
		}
		if name == "gh" {
			return "https://github.com/acme/shop/pull/7", nil
		}
		return "", nil
	}
	t.Cleanup(func() { importCommandRunner = previous })
	return &recorded
}

func runImport(t *testing.T, mock *githubImportMock, arguments ...string) (string, string, error) {
	t.Helper()
	previous := apiClient
	apiClient = adaptMockClient(mock)
	t.Cleanup(func() { apiClient = previous })
	command := newPipelineImportGitHubActionsCommand()
	var output, errorOutput bytes.Buffer
	command.SetOut(&output)
	command.SetErr(&errorOutput)
	command.SetArgs(arguments)
	executeError := command.ExecuteContext(context.Background())
	return output.String(), errorOutput.String(), executeError
}

func TestImportGitHubActionsWritesThePipelineCommitsAndOpensAPullRequest(t *testing.T) {
	directory := repositoryWithWorkflows(t, "ci.yml", "release.yaml", "notes.md")
	recorded := stubImportRunner(t, "")
	mock := &githubImportMock{conversion: okConversion()}
	output, _, executeError := runImport(t, mock, "--directory", directory, "--base", "main")
	if executeError != nil {
		t.Fatalf("import error = %v", executeError)
	}
	if len(mock.files) != 2 || mock.files[0].Path != ".github/workflows/ci.yml" || mock.files[1].Path != ".github/workflows/release.yaml" {
		t.Fatalf("every workflow and only workflows must be sent, got %+v", mock.files)
	}
	written, readError := os.ReadFile(filepath.Join(directory, ".ankra", "pipeline.yaml"))
	if readError != nil || string(written) != "kind: Pipeline\n" {
		t.Fatalf("pipeline file = %q, %v", written, readError)
	}
	var sequence []string
	for _, command := range *recorded {
		sequence = append(sequence, command.name+" "+command.arguments[0])
	}
	expected := "git rev-parse,git checkout,git add,git commit,git push,gh pr"
	if strings.Join(sequence, ",") != expected {
		t.Fatalf("commands = %v, want %s", sequence, expected)
	}
	commitArguments := strings.Join((*recorded)[3].arguments, " ")
	if !strings.HasSuffix(commitArguments, " -- .ankra/pipeline.yaml") {
		t.Fatalf("the commit must name only the pipeline and the removed workflows, got %q", commitArguments)
	}
	pullRequest := (*recorded)[len(*recorded)-1].arguments
	if !strings.Contains(strings.Join(pullRequest, " "), "--base main") || !strings.Contains(strings.Join(pullRequest, "\x00"), "some/unknown@v1") {
		t.Fatalf("the pull request must target the base and carry the report: %v", pullRequest)
	}
	for _, expectedText := range []string{"Pull request: https://github.com/acme/shop/pull/7", "1 native, 1 unsupported",
		"1 action(s) need attention", "runs-on was not converted"} {
		if !strings.Contains(output, expectedText) {
			t.Errorf("output lacks %q:\n%s", expectedText, output)
		}
	}
}

func TestImportGitHubActionsDryRunWritesNothingAndRunsNothing(t *testing.T) {
	directory := repositoryWithWorkflows(t, "ci.yml")
	recorded := stubImportRunner(t, "")
	output, _, executeError := runImport(t, &githubImportMock{conversion: okConversion()}, "--directory", directory, "--dry-run")
	if executeError != nil {
		t.Fatal(executeError)
	}
	if _, statError := os.Stat(filepath.Join(directory, ".ankra")); statError == nil {
		t.Fatal("a dry run wrote .ankra")
	}
	if len(*recorded) != 0 || !strings.Contains(output, "Dry run: nothing was written") {
		t.Fatalf("commands %v, output %s", *recorded, output)
	}
}

func TestImportGitHubActionsNoPullRequestOnlyWritesTheFileAndCanRemoveWorkflows(t *testing.T) {
	directory := repositoryWithWorkflows(t, "ci.yml")
	recorded := stubImportRunner(t, "")
	_, _, executeError := runImport(t, &githubImportMock{conversion: okConversion()}, "--directory", directory,
		"--no-pull-request", "--remove-workflows", "--javascript-actions")
	if executeError != nil {
		t.Fatal(executeError)
	}
	if len(*recorded) != 0 {
		t.Fatalf("no git or gh command may run: %v", *recorded)
	}
	if _, statError := os.Stat(filepath.Join(directory, ".github", "workflows", "ci.yml")); statError == nil {
		t.Fatal("--remove-workflows left the workflow in place")
	}
}

func TestImportGitHubActionsPassesTheJavaScriptOptIn(t *testing.T) {
	directory := repositoryWithWorkflows(t, "ci.yml")
	mock := &githubImportMock{conversion: okConversion()}
	if _, _, executeError := runImport(t, mock, "--directory", directory, "--dry-run"); executeError != nil || mock.javaScriptActions {
		t.Fatalf("the runner must be off by default: %v %v", executeError, mock.javaScriptActions)
	}
	if _, _, executeError := runImport(t, mock, "--directory", directory, "--dry-run", "--javascript-actions"); executeError != nil || !mock.javaScriptActions {
		t.Fatalf("the opt-in was not sent: %v %v", executeError, mock.javaScriptActions)
	}
}

func TestImportGitHubActionsRefusesWhatCannotBePlannedAndWritesNothing(t *testing.T) {
	directory := repositoryWithWorkflows(t, "ci.yml")
	conversion := okConversion()
	conversion.Validation = client.GitHubConversionValidation{Severity: "fatal", Violations: []string{"stage x needs y"}}
	recorded := stubImportRunner(t, "")
	_, errorOutput, executeError := runImport(t, &githubImportMock{conversion: conversion}, "--directory", directory)
	if executeError == nil || !strings.Contains(executeError.Error(), "stage x needs y") {
		t.Fatalf("error = %v", executeError)
	}
	if _, statError := os.Stat(filepath.Join(directory, ".ankra")); statError == nil || len(*recorded) != 0 {
		t.Fatalf("a pipeline that cannot be planned must not be written or committed: %v", *recorded)
	}
	if !strings.Contains(errorOutput, "need attention") {
		t.Errorf("the report must still be printed:\n%s", errorOutput)
	}
}

func TestImportGitHubActionsRefusalsAndFailures(t *testing.T) {
	t.Run("no workflows directory", func(t *testing.T) {
		_, _, executeError := runImport(t, &githubImportMock{}, "--directory", t.TempDir())
		if executeError == nil || !strings.Contains(executeError.Error(), "no .github/workflows directory") {
			t.Fatalf("error = %v", executeError)
		}
	})
	t.Run("an empty workflows directory", func(t *testing.T) {
		_, _, executeError := runImport(t, &githubImportMock{}, "--directory", repositoryWithWorkflows(t, "readme.md"))
		if executeError == nil || !strings.Contains(executeError.Error(), "holds no .yml or .yaml workflow") {
			t.Fatalf("error = %v", executeError)
		}
	})
	t.Run("an existing pipeline is not overwritten", func(t *testing.T) {
		directory := repositoryWithWorkflows(t, "ci.yml")
		if makeError := os.MkdirAll(filepath.Join(directory, ".ankra"), 0o755); makeError != nil {
			t.Fatal(makeError)
		}
		existing := filepath.Join(directory, ".ankra", "pipeline.yaml")
		if writeError := os.WriteFile(existing, []byte("mine"), 0o644); writeError != nil {
			t.Fatal(writeError)
		}
		_, _, executeError := runImport(t, &githubImportMock{conversion: okConversion()}, "--directory", directory)
		content, _ := os.ReadFile(existing)
		if executeError == nil || !strings.Contains(executeError.Error(), "--force") || string(content) != "mine" {
			t.Fatalf("error = %v, content = %q", executeError, content)
		}
	})
	t.Run("the platform refuses", func(t *testing.T) {
		_, _, executeError := runImport(t, &githubImportMock{convertError: client.ErrUnauthorized},
			"--directory", repositoryWithWorkflows(t, "ci.yml"))
		if !errors.Is(executeError, client.ErrUnauthorized) {
			t.Fatalf("error = %v", executeError)
		}
	})
	t.Run("a branch that cannot be created leaves the working tree untouched", func(t *testing.T) {
		stubImportRunner(t, "git checkout -b ankra/import-github-actions")
		directory := repositoryWithWorkflows(t, "ci.yml")
		_, _, executeError := runImport(t, &githubImportMock{conversion: okConversion()}, "--directory", directory)
		if executeError == nil || !strings.Contains(executeError.Error(), "git checkout") {
			t.Fatalf("error = %v", executeError)
		}
		if _, statError := os.Stat(filepath.Join(directory, ".ankra", "pipeline.yaml")); statError == nil {
			t.Fatal("the pipeline file was written before the branch existed")
		}
	})
	t.Run("a failed push is reported with the command", func(t *testing.T) {
		stubImportRunner(t, "git push -q -u origin ankra/import-github-actions")
		_, _, executeError := runImport(t, &githubImportMock{conversion: okConversion()},
			"--directory", repositoryWithWorkflows(t, "ci.yml"))
		if executeError == nil || !strings.Contains(executeError.Error(), "git push") {
			t.Fatalf("error = %v", executeError)
		}
	})
	t.Run("a failed pull request still names the pushed branch", func(t *testing.T) {
		stubImportRunner(t, "gh pr create --title "+importCommitMessage+" --body "+renderGitHubImportReport(okConversion())+
			" --head ankra/import-github-actions")
		_, _, executeError := runImport(t, &githubImportMock{conversion: okConversion()},
			"--directory", repositoryWithWorkflows(t, "ci.yml"))
		if executeError == nil || !strings.Contains(executeError.Error(), "is pushed but the pull request was not opened") {
			t.Fatalf("error = %v", executeError)
		}
	})
}

func TestImportGitHubActionsIsRegistered(t *testing.T) {
	pipelineCommand := newPipelineCommand()
	for _, name := range []string{"import-github-actions", "github-actions-compatibility"} {
		if findSubcommandOrNil(pipelineCommand, name) == nil {
			t.Errorf("pipeline subcommand %q is not registered", name)
		}
	}
}
