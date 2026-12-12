package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"ankra/internal/client"
)

const (
	githubWorkflowsDirectory      = ".github/workflows"
	importedPipelinePath          = ".ankra/pipeline.yaml"
	importGitHubActionsAlias      = "import-github-actions"
	importBranchPrefix            = "ankra/import-"
	githubActionStatusUnsupported = "unsupported"
	githubActionStatusPartial     = "partial"
	ankraPipelineCheckName        = "Ankra pipeline"
	gitLabIntegrationDocsURL      = "https://docs.ankra.ai/integrations/gitlab#connect-gitlab"
)

// The kinds of host a repository's origin remote is on, as the import opens
// the review request there.
const (
	importHostGitHub    = "github"
	importHostGitLab    = "gitlab"
	importHostBitbucket = "bitbucket"
)

// importCommandRunner runs one external command (git, gh or glab) in a
// directory and returns its combined output. It is a variable so a test can
// stand in for the tools without a repository or a login.
var importCommandRunner = func(ctx context.Context, directory string, name string, arguments ...string) (string, error) {
	command := exec.CommandContext(ctx, name, arguments...)
	command.Dir = directory
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	runError := command.Run()
	return strings.TrimSpace(output.String()), runError
}

// importLookPath answers whether a tool (glab) is installed. A variable so a
// test can say it is or is not.
var importLookPath = exec.LookPath

// pipelineImportSource is one CI format the import converts: the platform's
// name for it, the name a person reads, what is looked for at the
// repository's root, and the reader that finds it. A reader answers no files
// and no error when the format is not there.
type pipelineImportSource struct {
	Format    string
	Label     string
	LooksFor  string
	readFiles func(directory string) ([]client.CISourceFile, error)
}

// pipelineImportSources is every format the import converts, in the order
// detection names them.
var pipelineImportSources = []pipelineImportSource{
	{Format: client.CIFormatGitHubActions, Label: "GitHub Actions", LooksFor: ".github/workflows/*.yml or *.yaml",
		readFiles: readGitHubWorkflowFiles},
	{Format: client.CIFormatGitLabCI, Label: "GitLab CI", LooksFor: ".gitlab-ci.yml",
		readFiles: singleCIFileReader(".gitlab-ci.yml")},
	{Format: client.CIFormatBitbucketPipelines, Label: "Bitbucket Pipelines", LooksFor: "bitbucket-pipelines.yml",
		readFiles: singleCIFileReader("bitbucket-pipelines.yml")},
	{Format: client.CIFormatCircleCI, Label: "CircleCI", LooksFor: ".circleci/config.yml",
		readFiles: singleCIFileReader(".circleci/config.yml")},
}

// pipelineImportFormats is the --format vocabulary joined by separator.
func pipelineImportFormats(separator string) string {
	formats := make([]string, 0, len(pipelineImportSources))
	for _, source := range pipelineImportSources {
		formats = append(formats, source.Format)
	}
	return strings.Join(formats, separator)
}

// branch is the branch the import commits on unless --branch names another:
// ankra/import-github-actions, ankra/import-gitlab-ci, ...
func (source pipelineImportSource) branch() string {
	return importBranchPrefix + strings.ReplaceAll(source.Format, "_", "-")
}

// commitMessage is the commit message and the review request's title.
func (source pipelineImportSource) commitMessage() string {
	return "ci: run on Ankra Pipelines, converted from " + source.Label
}

func newPipelineImportCommand() *cobra.Command {
	importCommand := &cobra.Command{
		Use:     "import",
		Aliases: []string{importGitHubActionsAlias},
		Short:   "Convert this repository's CI (GitHub Actions, GitLab CI, Bitbucket Pipelines or CircleCI) into .ankra/pipeline.yaml and open a pull request",
		Long: `Convert the repository's existing CI configuration into one .ankra/pipeline.yaml,
commit it on a branch, push it and open a pull request (a merge request on
GitLab) whose description is the conversion report.

It converts GitHub Actions (.github/workflows/*.yml and *.yaml), GitLab CI
(.gitlab-ci.yml), Bitbucket Pipelines (bitbucket-pipelines.yml) and CircleCI
(.circleci/config.yml), looked for at the repository's root. When exactly one
is there it is the one converted; when several are, --format chooses, and
--format always wins. Called as import-github-actions, the command converts
GitHub Actions.

The report says how each GitHub action fares (native, toolchain_image,
provided_by_platform, partial, javascript_runner or unsupported: an
unsupported step becomes a stage that fails and names what to replace it
with), then everything the converter could not carry across. GITHUB_TOKEN
becomes a git credential minted for the repository with the permissions the
workflows asked for, and each ${{ secrets.X }} becomes a declared secret read
from the organisation variable of that name. --javascript-actions (GitHub
Actions only) runs an action with no equivalent as its own JavaScript in a
Node image, fetched at its pinned reference when the stage runs, so pin each
to a full commit sha.

Before it pushes, the import gets the pull request a run of its own, the way
Ankra's own application migration does: a repository with no definition of
record plans nothing for a pull request that only adds the file. It connects
the repository to Ankra Pipelines when it is not connected and exactly one
organisation Git credential matches it (same provider, and on GitHub the
account that owns the repository); otherwise it prints the exact
'ankra pipeline repositories connect' command. It then records the converted
pipeline as the repository's definition, but only when the repository has
none or one Ankra generated: a committed definition, or the pipeline of an
application's repository, is never replaced. A definition that declares
protected sections (services, secrets, permissions, a wider network, ...)
waits for an administrator's approval before a run uses them; the command
names it, and --approve approves it in the same command (an administrator's
own login: a service or agent token is refused, and the refusal is printed
as the platform words it). --dry-run and --no-pull-request record nothing.

The review request opens where the origin remote is: on GitHub with gh, on
GitLab with glab when it is installed, and otherwise the branch is pushed and
the command prints the page to open it on (GitLab, Bitbucket Cloud) or says
to open it on the host.

Nothing is written when the pipeline cannot be planned. The CI files stay in
place unless --remove-workflows is given; until they are removed or disabled,
both systems build each commit.

-o json and -o yaml carry the conversion, the branch, host (the origin's host
name), provider (github, gitlab or bitbucket_cloud; empty for another host),
review_url (the pull or merge request opened, or the page to open one on),
review_opened, pipelines_connection (connected, not_connected or unknown),
repository_id, connected_now, definition_recorded, definition_id,
protected_sections, needs_approval, approved, approval_error and next_steps.`,
		Example: `  ankra pipeline import --dry-run
  ankra pipeline import
  ankra pipeline import --format gitlab_ci --remove-workflows
  ankra pipeline import --no-pull-request --format github_actions --javascript-actions
  ankra pipeline import --approve
  ankra pipeline import --base main -o json`,
		Args: cobra.NoArgs,
		RunE: runPipelineImport,
	}
	flags := importCommand.Flags()
	flags.String("directory", ".", "The repository's root")
	flags.String("format", "", "The CI to convert: "+pipelineImportFormats(", ")+
		" (default: the one the repository holds)")
	flags.Bool("javascript-actions", false,
		"GitHub Actions only: run an action with no equivalent as its own JavaScript in a Node image")
	flags.Bool("dry-run", false, "Convert and print the report, write nothing")
	flags.Bool("no-pull-request", false,
		"Write .ankra/pipeline.yaml (and, with --remove-workflows, delete the converted files) and make no branch, commit, push or pull request")
	flags.Bool("remove-workflows", false, "Remove the converted CI files in the same commit")
	flags.Bool("force", false, "Overwrite an existing .ankra/pipeline.yaml")
	flags.String("branch", "", "The branch the pull request comes from (default: "+importBranchPrefix+
		"<format>, e.g. ankra/import-gitlab-ci)")
	flags.String("base", "", "The branch the pull request targets (default: the repository's default branch)")
	flags.Bool("approve", false,
		"Approve the recorded definition's protected sections (services, secrets, ...) as trusted authority; needs an administrator's own login, not a service token")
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
// .github/workflows, in name order. No directory, or one without a workflow,
// answers no files.
func readGitHubWorkflowFiles(directory string) ([]client.CISourceFile, error) {
	workflowDirectory := filepath.Join(directory, filepath.FromSlash(githubWorkflowsDirectory))
	entries, readError := os.ReadDir(workflowDirectory)
	if readError != nil {
		if errors.Is(readError, os.ErrNotExist) {
			return nil, nil
		}
		return nil, readError
	}
	var files []client.CISourceFile
	for _, entry := range entries {
		extension := filepath.Ext(entry.Name())
		if entry.IsDir() || (extension != ".yml" && extension != ".yaml") {
			continue
		}
		content, contentError := os.ReadFile(filepath.Join(workflowDirectory, entry.Name()))
		if contentError != nil {
			return nil, contentError
		}
		files = append(files, client.CISourceFile{Path: githubWorkflowsDirectory + "/" + entry.Name(), Content: string(content)})
	}
	sort.Slice(files, func(left int, right int) bool { return files[left].Path < files[right].Path })
	return files, nil
}

// singleCIFileReader reads a format whose whole configuration is one file at
// a fixed path. A missing file answers no files.
func singleCIFileReader(repositoryPath string) func(directory string) ([]client.CISourceFile, error) {
	return func(directory string) ([]client.CISourceFile, error) {
		content, readError := os.ReadFile(filepath.Join(directory, filepath.FromSlash(repositoryPath)))
		if readError != nil {
			if errors.Is(readError, os.ErrNotExist) {
				return nil, nil
			}
			return nil, readError
		}
		return []client.CISourceFile{{Path: repositoryPath, Content: string(content)}}, nil
	}
}

// detectPipelineImportSource finds the CI configuration to convert: the
// format --format names (requested), or else the only one the repository
// holds. None is exit 3 and naming what was looked for; several is exit 2 and
// asks for --format.
func detectPipelineImportSource(directory string, requested string) (pipelineImportSource, []client.CISourceFile, error) {
	if requested != "" {
		for _, source := range pipelineImportSources {
			if source.Format != requested {
				continue
			}
			files, readError := source.readFiles(directory)
			if readError != nil {
				return pipelineImportSource{}, nil, readError
			}
			if len(files) == 0 {
				return pipelineImportSource{}, nil, withExitCode(exitNotFound, fmt.Errorf(
					"found no %s configuration in %s: looked for %s; run this from the repository's root, or pass --directory",
					source.Label, directory, source.LooksFor))
			}
			return source, files, nil
		}
		return pipelineImportSource{}, nil, withExitCode(exitUsage, fmt.Errorf(
			"--format %q is not a format this converts; use one of %s", requested, pipelineImportFormats(", ")))
	}
	var foundSources []pipelineImportSource
	var foundFiles [][]client.CISourceFile
	lookedFor := make([]string, 0, len(pipelineImportSources))
	for _, source := range pipelineImportSources {
		lookedFor = append(lookedFor, source.LooksFor)
		files, readError := source.readFiles(directory)
		if readError != nil {
			return pipelineImportSource{}, nil, readError
		}
		if len(files) > 0 {
			foundSources = append(foundSources, source)
			foundFiles = append(foundFiles, files)
		}
	}
	switch len(foundSources) {
	case 0:
		return pipelineImportSource{}, nil, withExitCode(exitNotFound, fmt.Errorf(
			"found no CI configuration to convert in %s: looked for %s; run this from the repository's root, or pass --directory",
			directory, strings.Join(lookedFor, ", ")))
	case 1:
		return foundSources[0], foundFiles[0], nil
	}
	found := make([]string, 0, len(foundSources))
	for _, source := range foundSources {
		found = append(found, source.Label+" ("+source.LooksFor+")")
	}
	return pipelineImportSource{}, nil, withExitCode(exitUsage, fmt.Errorf(
		"%s holds more than one CI configuration: %s; choose the one to convert with --format %s",
		directory, strings.Join(found, ", "), pipelineImportFormats("|")))
}

// pipelineImportResult is what the import did, and what -o json|yaml prints.
type pipelineImportResult struct {
	Format              string               `json:"format" yaml:"format"`
	SourcePaths         []string             `json:"source_paths" yaml:"source_paths"`
	Conversion          *client.CIConversion `json:"conversion" yaml:"conversion"`
	PipelinePath        string               `json:"pipeline_path,omitempty" yaml:"pipeline_path,omitempty"`
	Branch              string               `json:"branch,omitempty" yaml:"branch,omitempty"`
	Host                string               `json:"host,omitempty" yaml:"host,omitempty"`
	Provider            string               `json:"provider,omitempty" yaml:"provider,omitempty"`
	ReviewURL           string               `json:"review_url,omitempty" yaml:"review_url,omitempty"`
	ReviewOpened        bool                 `json:"review_opened" yaml:"review_opened"`
	ReviewNote          string               `json:"review_note,omitempty" yaml:"review_note,omitempty"`
	RemovedPaths        []string             `json:"removed_paths,omitempty" yaml:"removed_paths,omitempty"`
	PipelinesConnection string               `json:"pipelines_connection,omitempty" yaml:"pipelines_connection,omitempty"`
	RepositoryID        string               `json:"repository_id,omitempty" yaml:"repository_id,omitempty"`
	ConnectedNow        bool                 `json:"connected_now" yaml:"connected_now"`
	DefinitionRecorded  bool                 `json:"definition_recorded" yaml:"definition_recorded"`
	DefinitionID        string               `json:"definition_id,omitempty" yaml:"definition_id,omitempty"`
	ProtectedSections   []string             `json:"protected_sections,omitempty" yaml:"protected_sections,omitempty"`
	NeedsApproval       bool                 `json:"needs_approval" yaml:"needs_approval"`
	Approved            bool                 `json:"approved" yaml:"approved"`
	ApprovalError       string               `json:"approval_error,omitempty" yaml:"approval_error,omitempty"`
	NextSteps           []string             `json:"next_steps,omitempty" yaml:"next_steps,omitempty"`
	WasDryRun           bool                 `json:"dry_run" yaml:"dry_run"`

	reviewLabel string
}

func runPipelineImport(command *cobra.Command, _ []string) error {
	if _, formatError := structuredFormatFromFlags(command); formatError != nil {
		return formatError
	}
	flags := command.Flags()
	directory, _ := flags.GetString("directory")
	requestedFormat, _ := flags.GetString("format")
	javaScriptActions, _ := flags.GetBool("javascript-actions")
	isDryRun, _ := flags.GetBool("dry-run")
	skipsPullRequest, _ := flags.GetBool("no-pull-request")
	removesWorkflows, _ := flags.GetBool("remove-workflows")
	isForced, _ := flags.GetBool("force")
	branch, _ := flags.GetString("branch")
	base, _ := flags.GetString("base")
	approves, _ := flags.GetBool("approve")
	if approves && (isDryRun || skipsPullRequest) {
		return withExitCode(exitUsage, errors.New(
			"--approve approves the definition the import records, and --dry-run and --no-pull-request record none"))
	}
	var pipelines importPipelines

	requestedFormat = strings.TrimSpace(requestedFormat)
	if requestedFormat == "" && command.CalledAs() == importGitHubActionsAlias {
		requestedFormat = client.CIFormatGitHubActions
	}
	source, files, detectError := detectPipelineImportSource(directory, requestedFormat)
	if detectError != nil {
		return detectError
	}
	if javaScriptActions && source.Format != client.CIFormatGitHubActions {
		return withExitCode(exitUsage, fmt.Errorf(
			"--javascript-actions runs GitHub actions as JavaScript, and this converts %s (%s); drop the flag",
			source.Label, source.LooksFor))
	}
	if strings.TrimSpace(branch) == "" {
		branch = source.branch()
	}
	sourcePaths := make([]string, 0, len(files))
	for _, file := range files {
		sourcePaths = append(sourcePaths, file.Path)
	}

	conversion, convertError := apiClient.ConvertCIConfiguration(command.Context(), client.CIConversionRequest{
		Format:            source.Format,
		Files:             files,
		JavaScriptActions: javaScriptActions,
	})
	if convertError != nil {
		return pipelineImportConvertError(convertError)
	}
	result := pipelineImportResult{Format: source.Format, SourcePaths: sourcePaths, Conversion: conversion,
		WasDryRun: isDryRun}
	report := renderPipelineImportReport(source, files, conversion)

	if conversion.Validation.Severity == "fatal" {
		if _, writeError := fmt.Fprint(command.ErrOrStderr(), report); writeError != nil {
			return writeError
		}
		return fmt.Errorf("the converted pipeline cannot be planned (%s); nothing was written",
			strings.Join(conversion.Validation.Violations, "; "))
	}
	if !isDryRun {
		pipelineFile := filepath.Join(directory, filepath.FromSlash(importedPipelinePath))
		_, statError := os.Stat(pipelineFile)
		pipelineFileExisted := statError == nil
		if pipelineFileExisted && !isForced {
			return fmt.Errorf("%s already exists; pass --force to overwrite it", importedPipelinePath)
		}
		remoteURL := ""
		if !skipsPullRequest {
			prepared, branchError := prepareImportBranch(command.Context(), directory, branch)
			if branchError != nil {
				return branchError
			}
			remoteURL = prepared
		} else if output, readError := importCommandRunner(command.Context(), directory, "git", "remote", "get-url",
			"origin"); readError == nil {
			// Read only for the next steps: a directory that is not a
			// checkout, or has no origin, leaves the connection unknown.
			remoteURL = output
		}
		if makeError := os.MkdirAll(filepath.Dir(pipelineFile), 0o755); makeError != nil {
			return makeError
		}
		if writeError := os.WriteFile(pipelineFile, []byte(conversion.PipelineYAML), 0o644); writeError != nil {
			return writeError
		}
		result.PipelinePath = importedPipelinePath
		if removesWorkflows {
			result.RemovedPaths = append(result.RemovedPaths, sourcePaths...)
		}
		remote, remoteError := parseImportRemote(remoteURL)
		result.Host, result.Provider = remote.Host, remote.provider()
		defaultBranch := importDefaultBranch(command.Context(), directory)
		targetBranch := base
		if targetBranch == "" {
			targetBranch = defaultBranch
		}
		if defaultBranch == "" {
			defaultBranch = base
		}
		// Before the push: the pull request's webhook plans its run from the
		// definition recorded here.
		pipelines = resolveImportPipelines(command.Context(), importPipelinesRequest{
			remote: remote, remoteError: remoteError, defaultBranch: defaultBranch, mayChange: !skipsPullRequest,
			pipelineFileExisted: pipelineFileExisted, pipelineYAML: conversion.PipelineYAML, approve: approves,
		})
		result.PipelinesConnection, result.ConnectedNow = pipelines.connection, pipelines.connectedNow
		if pipelines.repository != nil {
			result.RepositoryID = pipelines.repository.ID
		}
		result.DefinitionRecorded, result.DefinitionID = pipelines.recorded, pipelines.definitionID
		result.ProtectedSections, result.NeedsApproval = pipelines.protectedSections, pipelines.needsApproval
		result.Approved = pipelines.approved
		if pipelines.approvalError != nil {
			result.ApprovalError = pipelines.approvalError.Error()
		}
		if !skipsPullRequest {
			review, reviewError := commitAndOpenImportReview(command.Context(), directory, source, branch, base,
				targetBranch, report, result.RemovedPaths, remote, remoteError)
			result.Branch = branch
			if reviewError != nil && pipelines.recorded {
				return fmt.Errorf("%w; the converted pipeline is already recorded as the repository's definition on Ankra Pipelines, "+
					"so push %s and open its %s by hand", reviewError, branch, remote.reviewNoun())
			}
			if reviewError != nil {
				return reviewError
			}
			result.ReviewURL, result.ReviewOpened, result.ReviewNote = review.URL, review.Opened, review.Note
			result.reviewLabel = review.Label
		} else if removeError := removeImportedWorkflows(directory, result.RemovedPaths); removeError != nil {
			return removeError
		}
		result.NextSteps = pipelineImportNextSteps(source, conversion, pipelines, sourcePaths, removesWorkflows,
			result.ReviewOpened)
	}

	if rendered, renderError := renderStructured(command, result); rendered || renderError != nil {
		if renderError != nil {
			return renderError
		}
		return pipelines.approvalError
	}
	if renderError := renderPipelineImportResult(command.OutOrStdout(), report, result); renderError != nil {
		return renderError
	}
	// The import itself is done; an approval --approve asked for and the
	// platform refused is still a failure, in the platform's own words.
	return pipelines.approvalError
}

// pipelineImportConvertError names a platform that has no convert route yet
// rather than printing its bare 404.
func pipelineImportConvertError(convertError error) error {
	var unexpected *client.UnexpectedResponseError
	if errors.As(convertError, &unexpected) && unexpected.StatusCode == http.StatusNotFound && unexpected.Detail == "" {
		return withExitCode(exitError, fmt.Errorf(
			"this Ankra platform does not convert CI configurations yet (its convert route answered 404); nothing was written: %w",
			convertError))
	}
	return convertError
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

func renderPipelineImportResult(output io.Writer, report string, result pipelineImportResult) error {
	if _, writeError := fmt.Fprint(output, report); writeError != nil {
		return writeError
	}
	lines := []string{""}
	switch {
	case result.WasDryRun:
		lines = append(lines, "Dry run: nothing was written. The pipeline would be "+importedPipelinePath+".")
	case result.Branch == "":
		lines = append(lines, "Wrote "+result.PipelinePath+".")
	default:
		lines = append(lines, "Wrote "+result.PipelinePath+" on branch "+result.Branch+" and pushed it.")
		label := result.reviewLabel
		switch {
		case label != "":
		case result.Provider == repositoryProviderGitLab:
			label = "Merge request"
		default:
			label = "Pull request"
		}
		switch {
		case result.ReviewOpened:
			lines = append(lines, label+": "+result.ReviewURL)
		case result.ReviewURL != "":
			lines = append(lines, strings.TrimSpace(result.ReviewNote+" Open the "+strings.ToLower(label)+" at "+
				result.ReviewURL+", with the report above as its description."))
		default:
			lines = append(lines, result.ReviewNote)
		}
	}
	if len(result.NextSteps) > 0 {
		lines = append(lines, "", "Next steps")
		for _, step := range result.NextSteps {
			lines = append(lines, "  - "+step)
		}
	}
	_, writeError := fmt.Fprintln(output, strings.Join(lines, "\n"))
	return writeError
}

// renderPipelineImportReport is the report a person reads, and the body of
// the pull request: the verdict, each GitHub action's status, then every note.
func renderPipelineImportReport(source pipelineImportSource, files []client.CISourceFile,
	conversion *client.CIConversion) string {
	var report strings.Builder
	sourceDescription := ""
	switch {
	case len(files) == 1:
		sourceDescription = files[0].Path
	case source.Format == client.CIFormatGitHubActions:
		sourceDescription = fmt.Sprintf("%d workflows in %s", len(files), githubWorkflowsDirectory)
	default:
		sourceDescription = fmt.Sprintf("%d files", len(files))
	}
	pipelinePath := conversion.Path
	if pipelinePath == "" {
		pipelinePath = importedPipelinePath
	}
	fmt.Fprintf(&report, "Converted %s (%s) into %s.", source.Label, sourceDescription, pipelinePath)
	if conversion.Summary.Actions > 0 {
		statuses := make([]string, 0, len(conversion.Summary.ByStatus))
		for status := range conversion.Summary.ByStatus {
			statuses = append(statuses, status)
		}
		sort.Strings(statuses)
		counts := make([]string, 0, len(statuses))
		for _, status := range statuses {
			counts = append(counts, fmt.Sprintf("%d %s", conversion.Summary.ByStatus[status], status))
		}
		fmt.Fprintf(&report, " %d action(s)", conversion.Summary.Actions)
		if len(counts) > 0 {
			fmt.Fprintf(&report, ": %s", strings.Join(counts, ", "))
		}
		report.WriteString(".")
	}
	fmt.Fprintf(&report, " Validation: %s.\n", conversion.Validation.Severity)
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

// prepareImportBranch checks the directory is a checkout with an origin to
// push to, switches to the branch the import commits on, and answers the
// origin's URL. It runs before the pipeline file is written, so a refusal
// leaves the working tree untouched.
func prepareImportBranch(ctx context.Context, directory string, branch string) (string, error) {
	if _, checkError := runImportCommand(ctx, directory, "git", "rev-parse", "--is-inside-work-tree"); checkError != nil {
		return "", fmt.Errorf("%s is not a git repository; use --no-pull-request to only write the pipeline", directory)
	}
	remoteURL, remoteError := runImportCommand(ctx, directory, "git", "remote", "get-url", "origin")
	if remoteError != nil || strings.TrimSpace(remoteURL) == "" {
		return "", fmt.Errorf("%s has no origin remote to push the branch to; use --no-pull-request to only write the pipeline",
			directory)
	}
	if _, branchError := runImportCommand(ctx, directory, "git", "checkout", "-b", branch); branchError != nil {
		return "", branchError
	}
	return strings.TrimSpace(remoteURL), nil
}

// importDefaultBranch answers the branch origin/HEAD points at, or "" when
// the checkout does not know it.
func importDefaultBranch(ctx context.Context, directory string) string {
	output, runError := importCommandRunner(ctx, directory, "git", "symbolic-ref", "--quiet", "--short",
		"refs/remotes/origin/HEAD")
	if runError != nil {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(output), "origin/")
}

// importRemote is the origin remote as the import reads it: the host, the
// kind of host (github, gitlab, bitbucket, or "" for any other) and, on a
// known host, the repository.
type importRemote struct {
	Host       string
	Kind       string
	Repository repositoryRemote
}

// provider is the platform's provider name for the remote's repository
// (github, gitlab, bitbucket_cloud), or "" for another host.
func (remote importRemote) provider() string {
	return remote.Repository.Provider
}

// reviewNoun is what the host calls the review request: a merge request on
// GitLab, a pull request everywhere else.
func (remote importRemote) reviewNoun() string {
	if remote.Kind == importHostGitLab {
		return "merge request"
	}
	return "pull request"
}

// webHost is the host the remote's web pages are on: an SSH-only alias such
// as ssh.github.com or altssh.gitlab.com is served from the main host.
func (remote importRemote) webHost() string {
	switch remote.Host {
	case "ssh.github.com", "www.github.com":
		return "github.com"
	case "altssh.gitlab.com", "www.gitlab.com":
		return "gitlab.com"
	case "altssh.bitbucket.org", "www.bitbucket.org":
		return "bitbucket.org"
	}
	return remote.Host
}

// importHostKind classifies a remote host: github.com, gitlab.com or a
// self-managed GitLab whose host name contains "gitlab", and bitbucket.org.
func importHostKind(host string) string {
	switch {
	case repositoryProviderForHost(host) == repositoryProviderGitHub:
		return importHostGitHub
	case strings.Contains(host, "gitlab"):
		return importHostGitLab
	case repositoryProviderForHost(host) == repositoryProviderBitbucket:
		return importHostBitbucket
	}
	return ""
}

// parseImportRemote reads an origin URL (https, ssh or scp-like). The host is
// answered whenever it can be read; the repository only on a known host
// whose path names one.
func parseImportRemote(remoteURL string) (importRemote, error) {
	host, repositoryPath, splitError := splitRemoteURL(remoteURL)
	if splitError != nil {
		return importRemote{}, splitError
	}
	remote := importRemote{Host: strings.ToLower(host), Kind: importHostKind(strings.ToLower(host))}
	providers := map[string]string{importHostGitHub: repositoryProviderGitHub, importHostGitLab: repositoryProviderGitLab,
		importHostBitbucket: repositoryProviderBitbucket}
	provider, isKnown := providers[remote.Kind]
	if !isKnown {
		return remote, errRemoteHostUnsupported
	}
	repository, pathError := repositoryRemoteFromPath(remote.Host, provider, repositoryPath)
	if pathError != nil {
		remote.Kind = ""
		return remote, pathError
	}
	remote.Repository = repository
	return remote, nil
}

// gitHubNewPullRequestURL is the page that opens a pull request from branch.
func gitHubNewPullRequestURL(remote importRemote, branch string) string {
	return "https://" + remote.webHost() + "/" + remote.Repository.FullName() + "/pull/new/" + branch
}

// gitLabNewMergeRequestURL is the page that opens a merge request from branch,
// the one GitLab's own push output prints.
func gitLabNewMergeRequestURL(remote importRemote, branch string) string {
	return "https://" + remote.webHost() + "/" + remote.Repository.FullName() +
		"/-/merge_requests/new?merge_request%5Bsource_branch%5D=" + url.QueryEscape(branch)
}

// bitbucketNewPullRequestURL is the page that opens a pull request from branch.
func bitbucketNewPullRequestURL(remote importRemote, branch string) string {
	return "https://" + remote.webHost() + "/" + remote.Repository.FullName() + "/pull-requests/new?source=" +
		url.QueryEscape(branch) + "&t=1"
}

var (
	gitLabMergeRequestURLPattern = regexp.MustCompile(`https?://\S+/-/merge_requests/\d+`)
	gitLabPushMergeRequestURL    = regexp.MustCompile(`https?://\S+/-/merge_requests/new\?\S+`)
	anyURLPattern                = regexp.MustCompile(`https?://\S+`)
)

// importReview is the review request the import opened, or the page to open
// it on and why it was not opened.
type importReview struct {
	URL    string
	Opened bool
	Note   string
	Label  string
}

// commitAndOpenImportReview commits the pipeline (and the removed CI files),
// pushes the branch, and opens the review request on the origin's host.
//
// base is the --base the person gave (gh picks the default branch itself);
// targetBranch is base or, without it, origin's default branch, which glab
// is given when it is known.
func commitAndOpenImportReview(ctx context.Context, directory string, source pipelineImportSource, branch string,
	base string, targetBranch string, report string, removedPaths []string, remote importRemote,
	remoteError error) (importReview, error) {
	run := func(name string, arguments ...string) (string, error) {
		return runImportCommand(ctx, directory, name, arguments...)
	}
	if _, addError := run("git", "add", importedPipelinePath); addError != nil {
		return importReview{}, addError
	}
	if len(removedPaths) > 0 {
		if _, removeError := run("git", append([]string{"rm", "-q", "--"}, removedPaths...)...); removeError != nil {
			return importReview{}, removeError
		}
	}
	title := source.commitMessage()
	commitArguments := append([]string{"commit", "-q", "-m", title, "--", importedPipelinePath}, removedPaths...)
	if _, commitError := run("git", commitArguments...); commitError != nil {
		return importReview{}, commitError
	}
	// Not -q: GitLab and Bitbucket print the page that opens the review
	// request on remote: lines.
	pushOutput, pushError := run("git", "push", "-u", "origin", branch)
	if pushError != nil {
		return importReview{}, pushError
	}
	if remoteError != nil {
		noun := remote.reviewNoun()
		return importReview{Label: strings.ToUpper(noun[:1]) + noun[1:], Note: "No " + noun + " was opened, because " +
			importRemoteProblem(remote, remoteError) + ": open it on the repository's host, with the report above as its description."}, nil
	}
	switch remote.Kind {
	case importHostGitHub:
		return openGitHubImportPullRequest(ctx, directory, remote, branch, base, title, report)
	case importHostGitLab:
		return openGitLabImportMergeRequest(ctx, directory, remote, branch, targetBranch, title, report, pushOutput), nil
	default:
		return importReview{Label: "Pull request", URL: bitbucketNewPullRequestURL(remote, branch)}, nil
	}
}

func openGitHubImportPullRequest(ctx context.Context, directory string, remote importRemote, branch string,
	base string, title string, report string) (importReview, error) {
	arguments := []string{"pr", "create", "--title", title, "--body", report, "--head", branch}
	if base != "" {
		arguments = append(arguments, "--base", base)
	}
	output, pullRequestError := importCommandRunner(ctx, directory, "gh", arguments...)
	if pullRequestError != nil {
		return importReview{}, fmt.Errorf(
			"the branch %s is pushed but the pull request was not opened (%v: %s); open it at %s with the report above",
			branch, pullRequestError, output, gitHubNewPullRequestURL(remote, branch))
	}
	pullRequestURL := ""
	if matches := anyURLPattern.FindAllString(output, -1); len(matches) > 0 {
		pullRequestURL = matches[len(matches)-1]
	}
	return importReview{Label: "Pull request", URL: pullRequestURL, Opened: true}, nil
}

// openGitLabImportMergeRequest opens the merge request with glab. Without
// glab, or when it fails, the pushed branch still stands: the answer is the
// page that opens the merge request, as GitLab's push printed it or as built
// from the remote, never an error.
func openGitLabImportMergeRequest(ctx context.Context, directory string, remote importRemote, branch string,
	targetBranch string, title string, report string, pushOutput string) importReview {
	review := importReview{Label: "Merge request", URL: gitLabNewMergeRequestURL(remote, branch)}
	if printed := gitLabPushMergeRequestURL.FindString(pushOutput); printed != "" {
		review.URL = printed
	}
	if _, lookError := importLookPath("glab"); lookError != nil {
		review.Note = "glab is not installed, so no merge request was opened."
		return review
	}
	arguments := []string{"mr", "create", "--source-branch", branch}
	if targetBranch != "" {
		arguments = append(arguments, "--target-branch", targetBranch)
	}
	arguments = append(arguments, "--title", title, "--description", report, "--yes")
	output, glabError := importCommandRunner(ctx, directory, "glab", arguments...)
	if glabError != nil {
		detail := strings.TrimSpace(strings.SplitN(output, "\n", 2)[0])
		review.Note = fmt.Sprintf("glab mr create failed (%v: %s), so no merge request was opened.", glabError, detail)
		return review
	}
	opened := gitLabMergeRequestURLPattern.FindString(output)
	if opened == "" {
		if matches := anyURLPattern.FindAllString(output, -1); len(matches) > 0 {
			opened = matches[len(matches)-1]
		}
	}
	return importReview{Label: "Merge request", URL: opened, Opened: true}
}

// The answers to whether the repository is connected to Ankra Pipelines.
const (
	pipelinesConnected    = "connected"
	pipelinesNotConnected = "not_connected"
	pipelinesUnknown      = "unknown"
)

// importSecretVariablePattern finds the organisation variable a conversion
// note says a secret is read from.
var importSecretVariablePattern = regexp.MustCompile(`organi[sz]ation variable "([^"]+)"`)

// emptyProtectedHash is the protected hash of a pipeline that declares no
// authority: the platform hashes one line per protected value and skips the
// empty ones (enginekit/pipelinepolicy Canonical), so declaring nothing hashes
// the empty string. A stored definition whose protected_hash differs needs an
// administrator's approval before a run uses what it declares.
const emptyProtectedHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// pipelineDefinitionSourceGenerated is the source of a definition Ankra
// stores server-side (cluster enginekit/pipelinerun SourceGenerated), the one
// kind the import may replace.
const pipelineDefinitionSourceGenerated = "generated"

// importPipelinesRequest is what the import knows when it turns to Ankra
// Pipelines, after the pipeline file is written and before the branch is
// pushed.
type importPipelinesRequest struct {
	remote        importRemote
	remoteError   error
	defaultBranch string
	// mayChange is false for --no-pull-request: the repository is looked up,
	// never connected, and nothing is recorded.
	mayChange bool
	// pipelineFileExisted is a .ankra/pipeline.yaml the checkout already had
	// (overwritten with --force): the repository commits its own definition.
	pipelineFileExisted bool
	pipelineYAML        string
	approve             bool
}

// importPipelines is what the import found and did on Ankra Pipelines.
type importPipelines struct {
	connection        string
	repository        *client.PipelineRepository
	connectedNow      bool
	recorded          bool
	definitionID      string
	protectedSections []string
	needsApproval     bool
	approved          bool
	approvalError     error
	// steps are the connection's next-step lines; recordNote says why the
	// pipeline was not recorded when it was not.
	steps      []string
	recordNote string
	// reviewNoun is "merge request" on GitLab, "pull request" elsewhere.
	reviewNoun string
}

// resolveImportPipelines finds the repository's pipeline repository and, when
// the import may change things, gets its pull request a run before it merges
// the way the platform's own application migration does: it connects the
// repository when exactly one organisation Git credential matches it, records
// the converted pipeline as the repository's definition (only when it has
// none, or one Ankra generated), and approves the definition's protected
// sections when --approve asks. A trigger on a repository with no definition
// plans nothing, so without the record the pull request that adds the file
// shows no run until it merges. A lookup that fails never reads as "not
// connected".
func resolveImportPipelines(ctx context.Context, request importPipelinesRequest) importPipelines {
	remote := request.remote
	outcome := importPipelines{connection: pipelinesUnknown, reviewNoun: remote.reviewNoun()}
	if request.remoteError != nil || remote.Kind == "" {
		outcome.steps = append(outcome.steps, "Could not tell whether this repository is connected to Ankra Pipelines ("+
			importRemoteProblem(remote, request.remoteError)+"); check with 'ankra pipeline repositories list'.")
		return outcome
	}
	fullName := remote.Repository.FullName()
	repository, isConnected, lookupError := findPipelineRepository(ctx, remote.Repository)
	switch {
	case lookupError != nil:
		outcome.steps = append(outcome.steps, fmt.Sprintf(
			"Could not tell whether %s is connected to Ankra Pipelines (%v); check with 'ankra pipeline repositories list'.",
			fullName, lookupError))
		outcome.addGitLabWebhookStep(remote)
		return outcome
	case isConnected:
		outcome.connection, outcome.repository = pipelinesConnected, repository
	case !request.mayChange:
		outcome.connection = pipelinesNotConnected
		outcome.steps = append(outcome.steps, fullName+" is not connected to Ankra Pipelines yet; connect it: "+
			importConnectCommand(remote, request.defaultBranch))
		outcome.addGitLabWebhookStep(remote)
		return outcome
	default:
		connected, connectStep := connectImportRepository(ctx, remote, request.defaultBranch)
		outcome.steps = append(outcome.steps, connectStep)
		outcome.addGitLabWebhookStep(remote)
		if connected == nil {
			outcome.connection = pipelinesNotConnected
			return outcome
		}
		outcome.connection, outcome.repository, outcome.connectedNow = pipelinesConnected, connected, true
	}
	if outcome.repository.WorkspacesOnly != nil && *outcome.repository.WorkspacesOnly {
		outcome.steps = append(outcome.steps, fmt.Sprintf(
			"%s is connected for Ankra Workspaces only, so nothing runs it: ankra pipeline repositories set-mode %s pipelines",
			fullName, outcome.repository.ID))
		return outcome
	}
	if !outcome.connectedNow {
		outcome.steps = append(outcome.steps, fmt.Sprintf("%s is connected to Ankra Pipelines (repository %s).",
			fullName, outcome.repository.ID))
	}
	if request.mayChange {
		outcome.record(ctx, request, fullName)
	}
	return outcome
}

// addGitLabWebhookStep says a GitLab project the import did not find already
// connected needs the Ankra webhook: GitLab connects with a token, and the
// hook that delivers pushes and merge requests is registered by hand.
func (outcome *importPipelines) addGitLabWebhookStep(remote importRemote) {
	if remote.Kind == importHostGitLab {
		outcome.steps = append(outcome.steps,
			"The GitLab project needs the Ankra webhook before a push or merge request starts a run: "+gitLabIntegrationDocsURL)
	}
}

// importConnectCommand is the exact command that connects the remote's
// repository; the credential is the one thing it cannot fill in.
func importConnectCommand(remote importRemote, defaultBranch string) string {
	command := fmt.Sprintf("ankra pipeline repositories connect --provider %s --owner %s --name %s --credential <org-git-credential>",
		remote.Kind, remote.Repository.Owner, remote.Repository.Name)
	if defaultBranch != "" {
		command += " --default-branch " + defaultBranch
	}
	return command
}

// connectImportRepository connects the remote's repository when exactly one
// organisation Git credential matches it: the same provider and, on GitHub,
// the account the repository belongs to. Otherwise, or when the connect
// fails, it answers no repository and the line with the command to run.
func connectImportRepository(ctx context.Context, remote importRemote,
	defaultBranch string) (*client.PipelineRepository, string) {
	fullName := remote.Repository.FullName()
	command := importConnectCommand(remote, defaultBranch)
	provider := remote.provider()
	credentials, listError := apiClient.ListCredentials(&provider)
	if listError != nil {
		return nil, fmt.Sprintf("%s is not connected to Ankra Pipelines, and listing the organisation's Git credentials failed (%v); connect it: %s",
			fullName, listError, command)
	}
	var matching []client.Credential
	for _, credential := range credentials {
		if !strings.EqualFold(credential.Provider, provider) {
			continue
		}
		if remote.Kind == importHostGitHub &&
			(credential.AccountLogin == nil || !strings.EqualFold(*credential.AccountLogin, remote.Repository.Owner)) {
			continue
		}
		matching = append(matching, credential)
	}
	switch len(matching) {
	case 0:
		return nil, fmt.Sprintf("%s is not connected to Ankra Pipelines and no Git credential of this organisation matches it; add one, then connect it: %s",
			fullName, command)
	case 1:
	default:
		names := make([]string, 0, len(matching))
		for _, credential := range matching {
			names = append(names, credential.Name)
		}
		return nil, fmt.Sprintf("%s is not connected to Ankra Pipelines and %d credentials match it (%s); connect it with the one to use: %s",
			fullName, len(matching), strings.Join(names, ", "), command)
	}
	credentialName := matching[0].Name
	connected, connectError := apiClient.ConnectPipelineRepository(ctx, client.ConnectPipelineRepositoryRequest{
		Provider:       provider,
		Owner:          remote.Repository.Owner,
		Name:           remote.Repository.Name,
		CredentialName: credentialName,
		DefaultBranch:  defaultBranch,
	})
	if connectError != nil {
		var alreadyConnected *client.PipelineRepositoryAlreadyConnectedError
		if errors.As(connectError, &alreadyConnected) {
			return &client.PipelineRepository{ID: alreadyConnected.RepositoryID, Provider: provider,
					Owner: remote.Repository.Owner, Name: remote.Repository.Name},
				fmt.Sprintf("%s is connected to Ankra Pipelines (repository %s).", fullName, alreadyConnected.RepositoryID)
		}
		return nil, fmt.Sprintf("Connecting %s to Ankra Pipelines with the credential %s failed (%v); connect it: %s",
			fullName, credentialName, connectError, command)
	}
	repository := connected.PipelineRepository
	return &repository, fmt.Sprintf("Connected %s to Ankra Pipelines with the credential %s (repository %s).",
		fullName, credentialName, repository.ID)
}

// record stores the converted pipeline as the repository's definition when
// the repository has none or one Ankra generated, then reads what it
// declares that needs an administrator, and approves it with --approve. A
// definition the repository commits is never replaced, and neither is the
// pipeline of an application's repository, which keeps building and
// deploying the application until the pull request merges.
func (outcome *importPipelines) record(ctx context.Context, request importPipelinesRequest, fullName string) {
	repository := outcome.repository
	noun := outcome.reviewNoun
	if request.pipelineFileExisted {
		outcome.recordNote = "Did not record the pipeline as the repository's definition: the checkout already had a " +
			importedPipelinePath + ", a definition the repository commits, which the import never replaces; " +
			"merging the " + noun + " makes the converted file the definition."
		return
	}
	if repository.ApplicationID != nil && *repository.ApplicationID != "" {
		outcome.recordNote = fmt.Sprintf("Did not record the pipeline as %s's definition: the repository belongs to an application, "+
			"whose own pipeline stays the definition until the %s merges.", fullName, noun)
		return
	}
	selector := client.PipelineSelector{RepositoryID: repository.ID}
	current, getError := apiClient.GetPipelineDefinition(ctx, selector)
	switch {
	case getError != nil && !pipelineDefinitionIsAbsent(getError):
		outcome.recordNote = fmt.Sprintf("Did not record the pipeline as %s's definition: reading its current one failed (%v), "+
			"so the %s may get no run before it merges.", fullName, getError, noun)
		return
	case getError == nil && current != nil && current.Source != pipelineDefinitionSourceGenerated:
		outcome.recordNote = fmt.Sprintf("Did not record the pipeline as %s's definition: its definition comes from %s, which the import "+
			"never replaces; merging the %s makes the converted file the definition.", fullName,
			importDefinitionSourceDescription(current.Source), noun)
		return
	}
	stored, putError := apiClient.PutPipelineDefinition(ctx, selector, request.pipelineYAML)
	if putError != nil {
		outcome.recordNote = fmt.Sprintf("Recording the pipeline as %s's definition failed (%v), so the %s may get no run before it merges.",
			fullName, putError, noun)
		return
	}
	outcome.recorded = true
	outcome.definitionID = stored.StoredDefinitionID()
	if stored.ProtectedHash == nil || *stored.ProtectedHash == "" || *stored.ProtectedHash == emptyProtectedHash {
		return
	}
	outcome.needsApproval = true
	outcome.protectedSections = importProtectedSections(request.pipelineYAML)
	if !request.approve {
		return
	}
	if outcome.definitionID == "" {
		outcome.approvalError = errors.New("--approve did not approve the pipeline's protected sections: this Ankra platform does not " +
			"name the definition it stored, so approve it from the " + noun + "'s run with 'ankra pipeline definitions approve <definition-id>'")
		return
	}
	if _, approveError := apiClient.ApprovePipelineDefinition(ctx, outcome.definitionID); approveError != nil {
		outcome.approvalError = approveError
		return
	}
	outcome.approved = true
}

// pipelineDefinitionIsAbsent reports a repository with no definition of
// record: the platform answers 404 with "Pipeline definition not found"
// (cluster enginekit/pipelinerun ErrDefinitionNotFound), which the pipeline
// client returns as that detail.
func pipelineDefinitionIsAbsent(getError error) bool {
	var unexpected *client.UnexpectedResponseError
	if errors.As(getError, &unexpected) && unexpected.StatusCode == http.StatusNotFound {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(getError.Error()), "Pipeline definition not found")
}

// importDefinitionSourceDescription names where a definition came from.
func importDefinitionSourceDescription(source string) string {
	switch source {
	case "repository":
		return "its committed " + importedPipelinePath
	case "default":
		return "the default pipeline Ankra renders for it"
	}
	return "a source the import does not replace (" + source + ")"
}

// importProtectedOrder is the order protected sections are named in: the
// pipeline's own grants first, then what stages declare.
var importProtectedOrder = []string{"permissions", "secrets", "credentials", "services", "environments", "fork_policy",
	"network", "runs_on", "resources", "timeout", "cache", "with"}

// importProtectedSections names the authority-bearing sections the converted
// pipeline declares, the parts an administrator approves (cluster
// enginekit/pipelinepolicy ProtectedSections): the pipeline's permissions,
// secrets, credentials, services and environments, a pull request fork
// policy, a network tier above egress-https, and a stage's runs_on,
// resources, timeout, cache and with: settings. It reads the YAML, so it
// names what is there; the platform's protected hash is what decides that
// approval is needed at all.
func importProtectedSections(pipelineYAML string) []string {
	var document map[string]any
	if yaml.Unmarshal([]byte(pipelineYAML), &document) != nil {
		return nil
	}
	found := map[string]bool{}
	isSet := func(value any) bool {
		switch typed := value.(type) {
		case nil:
			return false
		case string:
			return strings.TrimSpace(typed) != ""
		case []any:
			return len(typed) > 0
		case map[string]any:
			return len(typed) > 0
		}
		return true
	}
	isWideNetwork := func(value any) bool {
		tier, isString := value.(string)
		return isString && tier != "" && tier != "none" && tier != "egress-https"
	}
	for _, key := range []string{"permissions", "secrets", "credentials", "services", "environments"} {
		if isSet(document[key]) {
			found[key] = true
		}
	}
	if defaults, isMap := document["defaults"].(map[string]any); isMap && isWideNetwork(defaults["network"]) {
		found["network"] = true
	}
	if triggers, isMap := document["on"].(map[string]any); isMap {
		if pullRequest, isMap := triggers["pull_request"].(map[string]any); isMap && isSet(pullRequest["fork_policy"]) {
			found["fork_policy"] = true
		}
	}
	for _, list := range []string{"stages", "on_failure", "finally"} {
		stages, _ := document[list].([]any)
		for _, item := range stages {
			stage, isMap := item.(map[string]any)
			if !isMap {
				continue
			}
			for _, key := range []string{"services", "secrets", "runs_on", "resources", "timeout", "cache", "with"} {
				if isSet(stage[key]) {
					found[key] = true
				}
			}
			if isWideNetwork(stage["network"]) {
				found["network"] = true
			}
		}
	}
	var sections []string
	for _, section := range importProtectedOrder {
		if found[section] {
			sections = append(sections, section)
		}
	}
	return sections
}

// pipelineImportNextSteps says, one line each, what stands between the
// written pipeline and its first run: the connection to Ankra Pipelines and
// what the import recorded there, the approval a protected section needs,
// where to watch the pull request's run, the required check, the
// organisation variables the secrets are read from, and the old CI still
// building.
func pipelineImportNextSteps(source pipelineImportSource, conversion *client.CIConversion, pipelines importPipelines,
	sourcePaths []string, removedSource bool, reviewOpened bool) []string {
	steps := append([]string{}, pipelines.steps...)
	if pipelines.recorded {
		sections := "protected sections"
		if len(pipelines.protectedSections) > 0 {
			sections += " (" + strings.Join(pipelines.protectedSections, ", ") + ")"
		}
		switch {
		case pipelines.approved:
			steps = append(steps, "Approved the pipeline's "+sections+" as trusted authority.")
		case pipelines.needsApproval && pipelines.definitionID != "":
			steps = append(steps, "The pipeline declares "+sections+": its runs wait as 'needs approval' until an administrator approves them: "+
				"ankra pipeline definitions approve "+pipelines.definitionID)
		case pipelines.needsApproval:
			steps = append(steps, "The pipeline declares "+sections+": its runs wait as 'needs approval' until an administrator approves them "+
				"with 'ankra pipeline definitions approve <definition-id>', the id the "+pipelines.reviewNoun+"'s run names.")
		}
		when := "gets its run now"
		if !reviewOpened {
			when = "gets its run once it is opened"
		}
		steps = append(steps, "Recorded the pipeline as the repository's definition, so the "+pipelines.reviewNoun+" "+when+
			"; watch it with: ankra pipeline list --repository "+pipelines.repository.ID)
		steps = append(steps, "Merging the "+pipelines.reviewNoun+" makes the committed "+importedPipelinePath+" the definition of record.")
	} else if pipelines.recordNote != "" {
		steps = append(steps, pipelines.recordNote)
	}
	steps = append(steps, fmt.Sprintf("Make the '%s' check the required one in branch protection, in place of the %s checks.",
		ankraPipelineCheckName, source.Label))
	seen := map[string]bool{}
	var variables []string
	for _, note := range conversion.Notes {
		for _, match := range importSecretVariablePattern.FindAllStringSubmatch(note.Message, -1) {
			if !seen[match[1]] {
				seen[match[1]] = true
				variables = append(variables, match[1])
			}
		}
	}
	if len(variables) > 0 {
		sort.Strings(variables)
		steps = append(steps, "Create the organisation variables the pipeline reads secrets from before its first run: "+
			strings.Join(variables, ", ")+" (ankra org variables set <NAME> - --secret < value-file).")
	}
	if !removedSource {
		what, pronoun := strings.Join(sourcePaths, ", ")+" is", "it"
		if len(sourcePaths) > 1 {
			what = fmt.Sprintf("the %d files it read (%s) are", len(sourcePaths), strings.Join(sourcePaths, ", "))
			pronoun = "them"
		}
		steps = append(steps, fmt.Sprintf("%s keeps building every commit until %s removed; delete %s once the '%s' check passes.",
			source.Label, what, pronoun, ankraPipelineCheckName))
	}
	return steps
}

// importRemoteProblem says why the origin remote names no repository the
// import can act on.
func importRemoteProblem(remote importRemote, remoteError error) string {
	switch {
	case remote.Host == "":
		return "there is no origin remote URL to read the repository from"
	case errors.Is(remoteError, errRemoteHostUnsupported):
		return "origin is on " + remote.Host + ", not GitHub, GitLab or Bitbucket Cloud"
	case remoteError != nil:
		return "origin on " + remote.Host + " does not name a repository (" + remoteError.Error() + ")"
	}
	return "origin names no repository"
}
