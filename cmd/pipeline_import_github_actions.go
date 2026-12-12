package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	githubWorkflowsDirectory      = ".github/workflows"
	importedPipelinePath          = ".ankra/pipeline.yaml"
	importBranchName              = "ankra/import-github-actions"
	importCommitMessage           = "ci: run on Ankra Pipelines, converted from GitHub Actions"
	githubActionStatusUnsupported = "unsupported"
	githubActionStatusPartial     = "partial"
)

// importCommandRunner runs one external command (git or gh) in a directory and
// returns its combined output. It is a variable so a test can stand in for the
// tools without a repository or a GitHub login.
var importCommandRunner = func(ctx context.Context, directory string, name string, arguments ...string) (string, error) {
	command := exec.CommandContext(ctx, name, arguments...)
	command.Dir = directory
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	runError := command.Run()
	return strings.TrimSpace(output.String()), runError
}

func newPipelineImportGitHubActionsCommand() *cobra.Command {
	importCommand := &cobra.Command{
		Use:   "import-github-actions",
		Short: "Convert every GitHub Actions workflow of this repository into .ankra/pipeline.yaml and open a pull request",
		Long: `Convert the workflows under .github/workflows into one .ankra/pipeline.yaml,
commit it on a branch and open a pull request that carries the report.

The report lists every action the workflows use and how it fares: native (a
checkout, cache, artifact, build or scan stage), toolchain_image (a setup
action becomes the image the job runs in), provided_by_platform (the run does
its work itself), partial, javascript_runner or unsupported (the step becomes a
stage that fails and names what to replace it with), followed by everything
the converter could not carry across.

GITHUB_TOKEN becomes a git credential minted for this repository with the
permissions the workflows asked for and nothing wider, and each ${{ secrets.X }}
becomes a declared secret read from the organisation variable of that name. A
pull request from a fork gets neither.

--javascript-actions makes an action with no equivalent run as its own
JavaScript in a Node image: the stage fetches the action at its pinned
reference when it runs, so pin each to a full commit sha.

Nothing is written when the pipeline cannot be planned. The workflow files stay
in place unless --remove-workflows is given; until they are removed or
disabled, both systems build each commit.`,
		Example: `  ankra pipeline import-github-actions --dry-run
  ankra pipeline import-github-actions
  ankra pipeline import-github-actions --no-pull-request --javascript-actions
  ankra pipeline import-github-actions --remove-workflows --base main`,
		Args: cobra.NoArgs,
		RunE: runPipelineImportGitHubActions,
	}
	flags := importCommand.Flags()
	flags.String("directory", ".", "The repository's root")
	flags.Bool("javascript-actions", false, "Run an action with no equivalent as its own JavaScript in a Node image")
	flags.Bool("dry-run", false, "Convert and print the report, write nothing")
	flags.Bool("no-pull-request", false, "Write .ankra/pipeline.yaml (and, with --remove-workflows, delete the converted workflows) and make no branch, commit or pull request")
	flags.Bool("remove-workflows", false, "Remove the converted workflow files in the same commit")
	flags.Bool("force", false, "Overwrite an existing .ankra/pipeline.yaml")
	flags.String("branch", importBranchName, "The branch the pull request comes from")
	flags.String("base", "", "The branch the pull request targets (default: the repository's default branch)")
	registerStructuredOutputFlags(importCommand)
	return importCommand
}

func newPipelineGitHubActionsCompatibilityCommand() *cobra.Command {
	compatibilityCommand := &cobra.Command{
		Use:   "github-actions-compatibility",
		Short: "List how the most used GitHub Actions marketplace actions convert",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			list, listError := apiClient.GetGitHubActionCompatibility(command.Context())
			if listError != nil {
				return listError
			}
			if rendered, renderError := renderStructured(command, list); rendered || renderError != nil {
				return renderError
			}
			output := command.OutOrStdout()
			for _, row := range list.Actions {
				verified := ""
				if !row.IsVerified {
					verified = " (unverified)"
				}
				if _, writeError := fmt.Fprintf(output, "%-40s %-22s %s%s\n", row.Action, row.Status, row.Detail,
					verified); writeError != nil {
					return writeError
				}
			}
			return nil
		},
	}
	registerStructuredOutputFlags(compatibilityCommand)
	return compatibilityCommand
}

// readGitHubWorkflowFiles reads the .yml and .yaml files directly under
// .github/workflows, in name order.
func readGitHubWorkflowFiles(directory string) ([]client.GitHubWorkflowFile, error) {
	workflowDirectory := filepath.Join(directory, filepath.FromSlash(githubWorkflowsDirectory))
	entries, readError := os.ReadDir(workflowDirectory)
	if readError != nil {
		if errors.Is(readError, os.ErrNotExist) {
			return nil, fmt.Errorf("no %s directory in %s: run this from the repository's root, or pass --directory", githubWorkflowsDirectory, directory)
		}
		return nil, readError
	}
	var files []client.GitHubWorkflowFile
	for _, entry := range entries {
		extension := filepath.Ext(entry.Name())
		if entry.IsDir() || (extension != ".yml" && extension != ".yaml") {
			continue
		}
		content, contentError := os.ReadFile(filepath.Join(workflowDirectory, entry.Name()))
		if contentError != nil {
			return nil, contentError
		}
		files = append(files, client.GitHubWorkflowFile{Path: githubWorkflowsDirectory + "/" + entry.Name(), Content: string(content)})
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s holds no .yml or .yaml workflow", githubWorkflowsDirectory)
	}
	sort.Slice(files, func(left int, right int) bool { return files[left].Path < files[right].Path })
	return files, nil
}

type importGitHubActionsResult struct {
	Conversion     *client.GitHubWorkflowConversion `json:"conversion" yaml:"conversion"`
	PipelinePath   string                           `json:"pipeline_path,omitempty" yaml:"pipeline_path,omitempty"`
	Branch         string                           `json:"branch,omitempty" yaml:"branch,omitempty"`
	PullRequestURL string                           `json:"pull_request_url,omitempty" yaml:"pull_request_url,omitempty"`
	RemovedPaths   []string                         `json:"removed_paths,omitempty" yaml:"removed_paths,omitempty"`
	NextStep       string                           `json:"next_step,omitempty" yaml:"next_step,omitempty"`
	WasDryRun      bool                             `json:"dry_run" yaml:"dry_run"`
}

func runPipelineImportGitHubActions(command *cobra.Command, _ []string) error {
	if _, formatError := structuredFormatFromFlags(command); formatError != nil {
		return formatError
	}
	flags := command.Flags()
	directory, _ := flags.GetString("directory")
	javaScriptActions, _ := flags.GetBool("javascript-actions")
	isDryRun, _ := flags.GetBool("dry-run")
	skipsPullRequest, _ := flags.GetBool("no-pull-request")
	removesWorkflows, _ := flags.GetBool("remove-workflows")
	isForced, _ := flags.GetBool("force")
	branch, _ := flags.GetString("branch")
	base, _ := flags.GetString("base")

	files, filesError := readGitHubWorkflowFiles(directory)
	if filesError != nil {
		return filesError
	}
	conversion, convertError := apiClient.ConvertGitHubWorkflows(command.Context(), files, javaScriptActions)
	if convertError != nil {
		return convertError
	}
	result := importGitHubActionsResult{Conversion: conversion, WasDryRun: isDryRun}
	report := renderGitHubImportReport(conversion)

	if conversion.Validation.Severity == "fatal" {
		if _, writeError := fmt.Fprint(command.ErrOrStderr(), report); writeError != nil {
			return writeError
		}
		return fmt.Errorf("the converted pipeline cannot be planned (%s); nothing was written",
			strings.Join(conversion.Validation.Violations, "; "))
	}
	if !isDryRun {
		pipelineFile := filepath.Join(directory, filepath.FromSlash(importedPipelinePath))
		if _, statError := os.Stat(pipelineFile); statError == nil && !isForced {
			return fmt.Errorf("%s already exists; pass --force to overwrite it", importedPipelinePath)
		}
		if !skipsPullRequest {
			if branchError := createImportBranch(command.Context(), directory, branch); branchError != nil {
				return branchError
			}
		}
		if makeError := os.MkdirAll(filepath.Dir(pipelineFile), 0o755); makeError != nil {
			return makeError
		}
		if writeError := os.WriteFile(pipelineFile, []byte(conversion.PipelineYAML), 0o644); writeError != nil {
			return writeError
		}
		result.PipelinePath = importedPipelinePath
		if removesWorkflows {
			for _, file := range files {
				result.RemovedPaths = append(result.RemovedPaths, file.Path)
			}
		}
		if !skipsPullRequest {
			pullRequestURL, pullRequestError := openImportPullRequest(command.Context(), directory, branch, base,
				report, result.RemovedPaths)
			result.Branch = branch
			if pullRequestError != nil {
				return pullRequestError
			}
			result.PullRequestURL = pullRequestURL
		} else {
			removeError := removeImportedWorkflows(directory, result.RemovedPaths)
			if removeError != nil {
				return removeError
			}
		}
		result.NextStep = "Review the report, create any organisation variable it names, then merge the pull request: the next push runs on Ankra Pipelines."
	}

	if rendered, renderError := renderStructured(command, result); rendered || renderError != nil {
		return renderError
	}
	return renderGitHubImportResult(command.OutOrStdout(), report, result)
}

func removeImportedWorkflows(directory string, removedPaths []string) error {
	for _, removed := range removedPaths {
		if removeError := os.Remove(filepath.Join(directory, filepath.FromSlash(removed))); removeError != nil &&
			!errors.Is(removeError, os.ErrNotExist) {
			return removeError
		}
	}
	return nil
}

func renderGitHubImportResult(output io.Writer, report string, result importGitHubActionsResult) error {
	if _, writeError := fmt.Fprint(output, report); writeError != nil {
		return writeError
	}
	lines := []string{}
	switch {
	case result.WasDryRun:
		lines = append(lines, "Dry run: nothing was written. The pipeline would be "+result.Conversion.Path+".")
	case result.PullRequestURL != "":
		lines = append(lines, "Wrote "+result.PipelinePath+" on branch "+result.Branch+".",
			"Pull request: "+result.PullRequestURL)
	default:
		lines = append(lines, "Wrote "+result.PipelinePath+".")
	}
	if result.NextStep != "" {
		lines = append(lines, result.NextStep)
	}
	_, writeError := fmt.Fprintln(output, strings.Join(lines, "\n"))
	return writeError
}

// renderGitHubImportReport is the report a person reads, and the body of the
// pull request: the verdict, each action's status, then every note.
func renderGitHubImportReport(conversion *client.GitHubWorkflowConversion) string {
	var report strings.Builder
	statuses := make([]string, 0, len(conversion.Summary.ByStatus))
	for status := range conversion.Summary.ByStatus {
		statuses = append(statuses, status)
	}
	sort.Strings(statuses)
	counts := make([]string, 0, len(statuses))
	for _, status := range statuses {
		counts = append(counts, fmt.Sprintf("%d %s", conversion.Summary.ByStatus[status], status))
	}
	fmt.Fprintf(&report, "Converted %d action(s) into %s", conversion.Summary.Actions, conversion.Path)
	if len(counts) > 0 {
		fmt.Fprintf(&report, ": %s", strings.Join(counts, ", "))
	}
	fmt.Fprintf(&report, ". Validation: %s.\n", conversion.Validation.Severity)
	if len(conversion.Actions) > 0 {
		report.WriteString("\nActions\n")
		for _, action := range conversion.Actions {
			fmt.Fprintf(&report, "  %-22s %-44s %s\n", action.Status, action.Reference, action.Detail)
		}
	}
	needsAttention := conversion.Summary.ByStatus[githubActionStatusUnsupported] +
		conversion.Summary.ByStatus[githubActionStatusPartial]
	if needsAttention > 0 {
		fmt.Fprintf(&report, "\n%d action(s) need attention: an unsupported step became a stage that fails until it is replaced.\n",
			needsAttention)
	}
	if len(conversion.Validation.Violations) > 0 {
		report.WriteString("\nValidation findings\n")
		for _, violation := range conversion.Validation.Violations {
			fmt.Fprintf(&report, "  - %s\n", violation)
		}
	}
	if len(conversion.Notes) > 0 {
		report.WriteString("\nNot carried across\n")
		for _, note := range conversion.Notes {
			fmt.Fprintf(&report, "  - %s: %s\n", note.Source, note.Message)
		}
	}
	return report.String()
}

// runImportCommand runs one command of the import in the repository and names
// it in the error when it fails.
func runImportCommand(ctx context.Context, directory string, name string, arguments ...string) (string, error) {
	output, runError := importCommandRunner(ctx, directory, name, arguments...)
	if runError != nil {
		return output, fmt.Errorf("%s %s failed: %w: %s", name, strings.Join(arguments, " "), runError, output)
	}
	return output, nil
}

// createImportBranch switches to the branch the import commits on. It runs
// before the pipeline file is written, so a branch that already exists or a
// checkout that fails leaves the working tree untouched.
func createImportBranch(ctx context.Context, directory string, branch string) error {
	if _, checkError := runImportCommand(ctx, directory, "git", "rev-parse", "--is-inside-work-tree"); checkError != nil {
		return fmt.Errorf("%s is not a git repository; use --no-pull-request to only write the pipeline", directory)
	}
	_, branchError := runImportCommand(ctx, directory, "git", "checkout", "-b", branch)
	return branchError
}

func openImportPullRequest(ctx context.Context, directory string, branch string, base string, report string,
	removedPaths []string) (string, error) {
	run := func(name string, arguments ...string) (string, error) {
		return runImportCommand(ctx, directory, name, arguments...)
	}
	if _, addError := run("git", "add", importedPipelinePath); addError != nil {
		return "", addError
	}
	if len(removedPaths) > 0 {
		if _, removeError := run("git", append([]string{"rm", "-q", "--"}, removedPaths...)...); removeError != nil {
			return "", removeError
		}
	}
	commitArguments := append([]string{"commit", "-q", "-m", importCommitMessage, "--", importedPipelinePath}, removedPaths...)
	if _, commitError := run("git", commitArguments...); commitError != nil {
		return "", commitError
	}
	if _, pushError := run("git", "push", "-q", "-u", "origin", branch); pushError != nil {
		return "", pushError
	}
	arguments := []string{"pr", "create", "--title", importCommitMessage, "--body", report, "--head", branch}
	if base != "" {
		arguments = append(arguments, "--base", base)
	}
	output, pullRequestError := importCommandRunner(ctx, directory, "gh", arguments...)
	if pullRequestError != nil {
		return "", fmt.Errorf("the branch %s is pushed but the pull request was not opened (%v: %s); open one from it with the report above",
			branch, pullRequestError, output)
	}
	lines := strings.Split(output, "\n")
	return strings.TrimSpace(lines[len(lines)-1]), nil
}
