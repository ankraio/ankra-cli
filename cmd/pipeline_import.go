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
// directory, with environment added to the process's own, and answers what
// it printed on standard output and on standard error. It is a variable so a
// test can stand in for gh, glab and origin's URL.
var importCommandRunner = func(ctx context.Context, directory string, environment []string, name string,
	arguments ...string) (string, string, error) {
	command := exec.CommandContext(ctx, name, arguments...)
	command.Dir = directory
	if len(environment) > 0 {
		command.Env = append(os.Environ(), environment...)
	}
	var standardOutput, standardError bytes.Buffer
	command.Stdout, command.Stderr = &standardOutput, &standardError
	runError := command.Run()
	return standardOutput.String(), standardError.String(), runError
}

// importLookPath answers whether a tool (gh, glab) is installed. A variable
// so a test can say it is or is not.
var importLookPath = exec.LookPath

// importGit runs git in the checkout and answers its trimmed standard output.
// A failure names the command and what git printed.
func importGit(ctx context.Context, directory string, environment []string, arguments ...string) (string, error) {
	output, errorOutput, runError := importCommandRunner(ctx, directory, environment, "git", arguments...)
	if runError != nil {
		return "", fmt.Errorf("git %s failed: %w: %s", strings.Join(arguments, " "), runError,
			importFirstLine(errorOutput, output))
	}
	return strings.TrimSpace(output), nil
}

// importFirstLine is the first line with text among outputs, for an error
// that names what a tool said.
func importFirstLine(outputs ...string) string {
	for _, output := range outputs {
		for _, line := range strings.Split(output, "\n") {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

// importTree is where the import reads a CI configuration from: the
// checkout's working tree, or the commit a pull request is built on.
type importTree interface {
	// readFile answers a file's content, or an error that is os.ErrNotExist
	// when there is no such file.
	readFile(repositoryPath string) ([]byte, error)
	// listFiles answers the names of the files directly in a directory, and
	// none when there is no such directory.
	listFiles(repositoryPath string) ([]string, error)
	// where names the tree in a message: "in <directory>" or "on origin/main".
	where() string
	// missingHint says what to do when the tree holds no CI configuration.
	missingHint() string
}

// importDirectoryTree is a directory on disk: the working tree.
type importDirectoryTree struct {
	root string
}

func (tree importDirectoryTree) readFile(repositoryPath string) ([]byte, error) {
	return os.ReadFile(filepath.Join(tree.root, filepath.FromSlash(repositoryPath)))
}

func (tree importDirectoryTree) listFiles(repositoryPath string) ([]string, error) {
	entries, readError := os.ReadDir(filepath.Join(tree.root, filepath.FromSlash(repositoryPath)))
	if readError != nil {
		if errors.Is(readError, os.ErrNotExist) {
			return nil, nil
		}
		return nil, readError
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

func (tree importDirectoryTree) where() string {
	return "in " + tree.root
}

func (tree importDirectoryTree) missingHint() string {
	return "run this from the repository's root, or pass --directory"
}

// importCommitTree reads files as a commit holds them, without checking the
// commit out: the base branch the pull request is built on.
type importCommitTree struct {
	ctx       context.Context
	directory string
	commit    string
	// name is the branch the commit was fetched as, "origin/main".
	name string
}

// importTreeEntry is one line of git ls-tree.
type importTreeEntry struct {
	mode   string
	kind   string
	object string
	path   string
}

// isFile is a regular file: a symbolic link's blob holds its target, not
// the file it names.
func (entry importTreeEntry) isFile() bool {
	return entry.kind == "blob" && entry.mode != "120000"
}

func (tree importCommitTree) entries(pathspec string) ([]importTreeEntry, error) {
	output, errorOutput, runError := importCommandRunner(tree.ctx, tree.directory, nil, "git", "ls-tree", "-z",
		"--full-tree", tree.commit, "--", pathspec)
	if runError != nil {
		return nil, fmt.Errorf("git ls-tree %s -- %s failed: %w: %s", tree.name, pathspec, runError,
			importFirstLine(errorOutput))
	}
	var entries []importTreeEntry
	for _, record := range strings.Split(output, "\x00") {
		header, entryPath, hasPath := strings.Cut(record, "\t")
		fields := strings.Fields(header)
		if !hasPath || len(fields) != 3 {
			continue
		}
		entries = append(entries, importTreeEntry{mode: fields[0], kind: fields[1], object: fields[2], path: entryPath})
	}
	return entries, nil
}

func (tree importCommitTree) readFile(repositoryPath string) ([]byte, error) {
	entries, listError := tree.entries(repositoryPath)
	if listError != nil {
		return nil, listError
	}
	for _, entry := range entries {
		if entry.path != repositoryPath || !entry.isFile() {
			continue
		}
		content, errorOutput, readError := importCommandRunner(tree.ctx, tree.directory, nil, "git", "cat-file", "blob",
			entry.object)
		if readError != nil {
			return nil, fmt.Errorf("git cat-file blob %s:%s failed: %w: %s", tree.name, repositoryPath, readError,
				importFirstLine(errorOutput))
		}
		return []byte(content), nil
	}
	return nil, fmt.Errorf("%s has no %s: %w", tree.name, repositoryPath, os.ErrNotExist)
}

func (tree importCommitTree) listFiles(repositoryPath string) ([]string, error) {
	entries, listError := tree.entries(repositoryPath + "/")
	if listError != nil {
		return nil, listError
	}
	var names []string
	for _, entry := range entries {
		if entry.isFile() {
			names = append(names, entry.path[strings.LastIndex(entry.path, "/")+1:])
		}
	}
	return names, nil
}

func (tree importCommitTree) where() string {
	return "on " + tree.name
}

func (tree importCommitTree) missingHint() string {
	return "the import builds on " + tree.name + ", so push the configuration there first, or name another branch with --base"
}

// pipelineImportSource is one CI format the import converts: the platform's
// name for it, the name a person reads, what is looked for at the
// repository's root, and the reader that finds it. A reader answers no files
// and no error when the format is not there.
type pipelineImportSource struct {
	Format    string
	Label     string
	LooksFor  string
	readFiles func(tree importTree) ([]client.CISourceFile, error)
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
push it to origin on a branch of its own and open a pull request (a merge
request on GitLab) whose description is the conversion report.

It converts GitHub Actions (.github/workflows/*.yml and *.yaml), GitLab CI
(.gitlab-ci.yml), Bitbucket Pipelines (bitbucket-pipelines.yml) and CircleCI
(.circleci/config.yml), looked for at the repository's root. When exactly one
is there it is the one converted; when several are, --format chooses, and
--format always wins. Called as import-github-actions, the command converts
GitHub Actions.

The pull request is built on origin's default branch, or on --base, fetched
first: the import converts the CI files as that branch holds them and makes
one commit on top of it, written to git's object store and pushed as the new
branch. The checkout's HEAD, branch, index and working tree are never
changed, and nothing but that commit is pushed. When the checkout's own CI
files differ from the branch's, the output names them. A branch of that name
already on origin is refused.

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

After the push, and before the pull request opens, the import gets the pull
request a run of its own, the way Ankra's own application migration does: a
repository with no definition of record plans nothing for a pull request that
only adds the file. It connects the repository to Ankra Pipelines when it is
not connected and exactly one organisation Git credential matches it (the
same provider; on GitHub the account that owns the repository, on GitLab the
same host); otherwise it prints the exact 'ankra pipeline repositories
connect' command. A project in a GitLab subgroup cannot be connected yet. It
then records the converted pipeline as the repository's definition, but only
when the repository has none or one Ankra generated: a committed definition,
or the pipeline of an application's repository, is never replaced. A
definition that declares protected sections (services, secrets, permissions,
a wider network, ...) waits for an administrator's approval before a run uses
them; the command names it, and --approve approves it in the same command (an
administrator's own login: a service or agent token is refused, and the
refusal is printed as the platform words it). When --approve cannot approve,
no pull request is opened and the command says how to finish by hand.

The review request opens where the origin remote is: on GitHub with gh and on
GitLab with glab, each when it is installed; otherwise the command prints the
page to open it on (GitHub, GitLab, Bitbucket Cloud) or says to open it on
the host. When a step after the push fails, the output names what the import
left (the branch, the connection, the recorded definition, the approval) and
how to undo each.

--dry-run fetches the base branch and converts it, and writes, pushes and
records nothing. --no-pull-request converts the working tree's files, writes
.ankra/pipeline.yaml there and records nothing; with --remove-workflows it
deletes only CI files git has committed unchanged.

Nothing is written when the pipeline cannot be planned. The CI files stay in
place unless --remove-workflows is given; until they are removed or disabled,
both systems build each commit.

-o json and -o yaml carry the conversion and its report, base and
base_commit (what the pull request is built on), local_differences, the
branch, commit and pushed, host (the origin's host name), provider (github,
gitlab or bitbucket_cloud; empty for another host), review_url (the pull or
merge request opened, or the page to open one on), review_opened,
pipelines_connection (connected, not_connected or unknown), repository_id,
connected_now, definition_recorded, definition_id, protected_sections,
needs_approval, approved, approval_error and next_steps; and, when a step
fails part way, error and undo. Every field that became true is there even
when the command fails.`,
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
	flags.Bool("dry-run", false, "Fetch the base branch, convert it and print the report; write, push and record nothing")
	flags.Bool("no-pull-request", false,
		"Convert the working tree's CI files and write .ankra/pipeline.yaml there (with --remove-workflows, delete the converted files git has committed unchanged); no branch, commit, push or pull request")
	flags.Bool("remove-workflows", false, "Remove the converted CI files in the same commit")
	flags.Bool("force", false, "Replace an existing .ankra/pipeline.yaml")
	flags.String("branch", "", "The branch the pull request comes from, created on origin (default: "+importBranchPrefix+
		"<format>, e.g. ankra/import-gitlab-ci)")
	flags.String("base", "", "The branch the pull request targets and is built on (default: origin's default branch)")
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
func readGitHubWorkflowFiles(tree importTree) ([]client.CISourceFile, error) {
	names, listError := tree.listFiles(githubWorkflowsDirectory)
	if listError != nil {
		return nil, listError
	}
	var files []client.CISourceFile
	for _, name := range names {
		extension := filepath.Ext(name)
		if extension != ".yml" && extension != ".yaml" {
			continue
		}
		repositoryPath := githubWorkflowsDirectory + "/" + name
		content, contentError := tree.readFile(repositoryPath)
		if contentError != nil {
			return nil, contentError
		}
		files = append(files, client.CISourceFile{Path: repositoryPath, Content: string(content)})
	}
	sort.Slice(files, func(left int, right int) bool { return files[left].Path < files[right].Path })
	return files, nil
}

// singleCIFileReader reads a format whose whole configuration is one file at
// a fixed path. A missing file answers no files.
func singleCIFileReader(repositoryPath string) func(tree importTree) ([]client.CISourceFile, error) {
	return func(tree importTree) ([]client.CISourceFile, error) {
		content, readError := tree.readFile(repositoryPath)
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
// format --format names (requested), or else the only one the tree holds.
// None is exit 3 and naming what was looked for; several is exit 2 and asks
// for --format.
func detectPipelineImportSource(tree importTree, requested string) (pipelineImportSource, []client.CISourceFile, error) {
	if requested != "" {
		for _, source := range pipelineImportSources {
			if source.Format != requested {
				continue
			}
			files, readError := source.readFiles(tree)
			if readError != nil {
				return pipelineImportSource{}, nil, readError
			}
			if len(files) == 0 {
				return pipelineImportSource{}, nil, withExitCode(exitNotFound, fmt.Errorf(
					"found no %s configuration %s: looked for %s; %s", source.Label, tree.where(), source.LooksFor,
					tree.missingHint()))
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
		files, readError := source.readFiles(tree)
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
			"found no CI configuration to convert %s: looked for %s; %s", tree.where(), strings.Join(lookedFor, ", "),
			tree.missingHint()))
	case 1:
		return foundSources[0], foundFiles[0], nil
	}
	found := make([]string, 0, len(foundSources))
	for _, source := range foundSources {
		found = append(found, source.Label+" ("+source.LooksFor+")")
	}
	return pipelineImportSource{}, nil, withExitCode(exitUsage, fmt.Errorf(
		"found more than one CI configuration %s: %s; choose the one to convert with --format %s",
		tree.where(), strings.Join(found, ", "), pipelineImportFormats("|")))
}

// pipelineImportResult is what the import did, and what -o json|yaml prints.
// Every field that became true is set even when the command fails part way,
// so whoever reads it knows what is left to undo.
type pipelineImportResult struct {
	Format              string               `json:"format" yaml:"format"`
	SourcePaths         []string             `json:"source_paths" yaml:"source_paths"`
	Base                string               `json:"base,omitempty" yaml:"base,omitempty"`
	BaseCommit          string               `json:"base_commit,omitempty" yaml:"base_commit,omitempty"`
	LocalDifferences    []string             `json:"local_differences,omitempty" yaml:"local_differences,omitempty"`
	SourceNote          string               `json:"source_note,omitempty" yaml:"source_note,omitempty"`
	Conversion          *client.CIConversion `json:"conversion" yaml:"conversion"`
	Report              string               `json:"report" yaml:"report"`
	PipelinePath        string               `json:"pipeline_path,omitempty" yaml:"pipeline_path,omitempty"`
	Branch              string               `json:"branch,omitempty" yaml:"branch,omitempty"`
	Commit              string               `json:"commit,omitempty" yaml:"commit,omitempty"`
	Pushed              bool                 `json:"pushed" yaml:"pushed"`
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
	Undo                []string             `json:"undo,omitempty" yaml:"undo,omitempty"`
	Error               string               `json:"error,omitempty" yaml:"error,omitempty"`
	WasDryRun           bool                 `json:"dry_run" yaml:"dry_run"`

	reviewLabel      string
	replacesPipeline bool
}

// pipelineImportOptions are the import's flags, read once.
type pipelineImportOptions struct {
	directory         string
	requestedFormat   string
	javaScriptActions bool
	isDryRun          bool
	skipsPullRequest  bool
	removesWorkflows  bool
	isForced          bool
	branch            string
	base              string
	approves          bool
}

func readPipelineImportOptions(command *cobra.Command) pipelineImportOptions {
	flags := command.Flags()
	var options pipelineImportOptions
	options.directory, _ = flags.GetString("directory")
	options.requestedFormat, _ = flags.GetString("format")
	options.javaScriptActions, _ = flags.GetBool("javascript-actions")
	options.isDryRun, _ = flags.GetBool("dry-run")
	options.skipsPullRequest, _ = flags.GetBool("no-pull-request")
	options.removesWorkflows, _ = flags.GetBool("remove-workflows")
	options.isForced, _ = flags.GetBool("force")
	options.branch, _ = flags.GetString("branch")
	options.base, _ = flags.GetString("base")
	options.approves, _ = flags.GetBool("approve")
	options.requestedFormat = strings.TrimSpace(options.requestedFormat)
	if options.requestedFormat == "" && command.CalledAs() == importGitHubActionsAlias {
		options.requestedFormat = client.CIFormatGitHubActions
	}
	options.branch, options.base = strings.TrimSpace(options.branch), strings.TrimSpace(options.base)
	return options
}

func runPipelineImport(command *cobra.Command, _ []string) error {
	if _, formatError := structuredFormatFromFlags(command); formatError != nil {
		return formatError
	}
	options := readPipelineImportOptions(command)
	if options.approves && (options.isDryRun || options.skipsPullRequest) {
		return withExitCode(exitUsage, errors.New(
			"--approve approves the definition the import records, and --dry-run and --no-pull-request record none"))
	}
	run := &pipelineImportRun{ctx: command.Context(), command: command, options: options}
	return run.execute()
}

// pipelineImportRun is one run of the import: what it read, converted and
// did, in the order it did it.
type pipelineImportRun struct {
	ctx       context.Context
	command   *cobra.Command
	options   pipelineImportOptions
	checkout  *importCheckout
	source    pipelineImportSource
	pipelines importPipelines
	result    pipelineImportResult
}

func (run *pipelineImportRun) execute() error {
	options := run.options
	var tree importTree = importDirectoryTree{root: options.directory}
	sourceNote := ""
	if !options.skipsPullRequest {
		checkout, checkoutError := prepareImportCheckout(run.ctx, options)
		var noBase *importNoBaseError
		switch {
		case checkoutError == nil:
			run.checkout = checkout
			tree = checkout.baseTree(run.ctx)
		case options.isDryRun && errors.As(checkoutError, &noBase):
			sourceNote = "Converted the files in " + options.directory + ": " + noBase.reason +
				", so there is no base branch to read them from."
		default:
			return checkoutError
		}
	}
	source, files, detectError := detectPipelineImportSource(tree, options.requestedFormat)
	if detectError != nil {
		return run.explainMissingFromBase(detectError)
	}
	run.source = source
	if options.javaScriptActions && source.Format != client.CIFormatGitHubActions {
		return withExitCode(exitUsage, fmt.Errorf(
			"--javascript-actions runs GitHub actions as JavaScript, and this converts %s (%s); drop the flag",
			source.Label, source.LooksFor))
	}
	branch := options.branch
	if branch == "" {
		branch = source.branch()
	}
	sourcePaths := make([]string, 0, len(files))
	for _, file := range files {
		sourcePaths = append(sourcePaths, file.Path)
	}
	run.result = pipelineImportResult{Format: source.Format, SourcePaths: sourcePaths, SourceNote: sourceNote,
		WasDryRun: options.isDryRun}
	if run.checkout != nil {
		run.result.Base, run.result.BaseCommit = run.checkout.base, run.checkout.baseCommit
		run.result.Host, run.result.Provider = run.checkout.remote.Host, run.checkout.remote.provider()
		run.result.LocalDifferences = importLocalDifferences(source, files, options.directory)
		if len(run.result.LocalDifferences) > 0 {
			run.result.SourceNote = fmt.Sprintf("This checkout's %s files differ from origin/%s's (%s): the %s converts "+
				"origin/%s's, so push those changes first if they belong in it.", source.Label, run.checkout.base,
				strings.Join(run.result.LocalDifferences, ", "), run.checkout.remote.reviewNoun(), run.checkout.base)
		}
	}

	conversion, convertError := apiClient.ConvertCIConfiguration(run.ctx, client.CIConversionRequest{
		Format:            source.Format,
		Files:             files,
		JavaScriptActions: options.javaScriptActions,
	})
	if convertError != nil {
		return pipelineImportConvertError(convertError)
	}
	report := renderPipelineImportReport(source, files, conversion)
	run.result.Conversion, run.result.Report = conversion, report
	if conversion.Validation.Severity == "fatal" {
		if _, writeError := fmt.Fprint(run.command.ErrOrStderr(), report); writeError != nil {
			return writeError
		}
		return fmt.Errorf("the converted pipeline cannot be planned (%s); nothing was written",
			strings.Join(conversion.Validation.Violations, "; "))
	}
	switch {
	case options.isDryRun:
		if run.checkout != nil {
			run.result.Branch = branch
		}
		return run.render()
	case options.skipsPullRequest:
		return run.writeInWorkingTree(conversion)
	}
	return run.openPullRequest(conversion, branch, report)
}

// explainMissingFromBase adds, to a base branch that holds no CI
// configuration, that the working tree does: the configuration is not pushed.
func (run *pipelineImportRun) explainMissingFromBase(detectError error) error {
	if run.checkout == nil || exitCodeFor(detectError) != exitNotFound {
		return detectError
	}
	_, localFiles, localError := detectPipelineImportSource(importDirectoryTree{root: run.options.directory},
		run.options.requestedFormat)
	if localError != nil || len(localFiles) == 0 {
		return detectError
	}
	paths := make([]string, 0, len(localFiles))
	for _, file := range localFiles {
		paths = append(paths, file.Path)
	}
	return withExitCode(exitNotFound, fmt.Errorf("%w (this checkout has %s, which origin/%s does not)", detectError,
		strings.Join(paths, ", "), run.checkout.base))
}

// writeInWorkingTree is --no-pull-request: the working tree's files,
// converted, written next to them, and nothing recorded.
func (run *pipelineImportRun) writeInWorkingTree(conversion *client.CIConversion) error {
	options := run.options
	pipelineFile := filepath.Join(options.directory, filepath.FromSlash(importedPipelinePath))
	if _, statError := os.Stat(pipelineFile); statError == nil && !options.isForced {
		return withExitCode(exitBlocked, fmt.Errorf("%s already exists; pass --force to overwrite it", importedPipelinePath))
	}
	if options.removesWorkflows {
		if removableError := importCheckRemovable(run.ctx, options.directory, run.result.SourcePaths); removableError != nil {
			return removableError
		}
	}
	// Read only for the next steps: a directory that is not a checkout, or
	// has no origin, leaves the connection unknown.
	remoteURL, _ := importGit(run.ctx, options.directory, nil, "remote", "get-url", "origin")
	remote, remoteError := parseImportRemote(remoteURL)
	run.result.Host, run.result.Provider = remote.Host, remote.provider()
	if makeError := os.MkdirAll(filepath.Dir(pipelineFile), 0o755); makeError != nil {
		return makeError
	}
	if writeError := os.WriteFile(pipelineFile, []byte(conversion.PipelineYAML), 0o644); writeError != nil {
		return writeError
	}
	run.result.PipelinePath = importedPipelinePath
	if options.removesWorkflows {
		for _, removed := range run.result.SourcePaths {
			if removeError := os.Remove(filepath.Join(options.directory, filepath.FromSlash(removed))); removeError != nil {
				return run.fail(removeError)
			}
			run.result.RemovedPaths = append(run.result.RemovedPaths, removed)
		}
	}
	run.pipelines = resolveImportPipelines(run.ctx, importPipelinesRequest{
		remote: remote, remoteError: remoteError, defaultBranch: importDefaultBranch(run.ctx, options.directory, false),
	})
	run.applyPipelines()
	run.result.NextSteps = run.nextSteps()
	return run.render()
}

// openPullRequest builds the import's commit on the base branch, pushes it,
// then gets the pull request a run on Ankra Pipelines, then opens it: an
// order in which nothing on Ankra Pipelines changes unless the branch is
// already on origin, and no review request opens before its run is set up.
func (run *pipelineImportRun) openPullRequest(conversion *client.CIConversion, branch string, report string) error {
	options, checkout := run.options, run.checkout
	noun := checkout.remote.reviewNoun()
	_, existingError := checkout.baseTree(run.ctx).readFile(importedPipelinePath)
	pipelineFileExisted := existingError == nil
	if existingError != nil && !errors.Is(existingError, os.ErrNotExist) {
		return existingError
	}
	if pipelineFileExisted && !options.isForced {
		return withExitCode(exitBlocked, fmt.Errorf("origin/%s already has a %s; pass --force to replace it in the %s",
			checkout.base, importedPipelinePath, noun))
	}
	branchExists, branchError := importRemoteBranchExists(run.ctx, options.directory, branch)
	if branchError != nil {
		return branchError
	}
	if branchExists {
		return withExitCode(exitBlocked, fmt.Errorf(
			"origin already has a branch %s; name another with --branch, or delete that one first", branch))
	}
	var removedPaths []string
	if options.removesWorkflows {
		removedPaths = run.result.SourcePaths
	}
	commit, commitError := buildImportCommit(run.ctx, options.directory, checkout.baseCommit, conversion.PipelineYAML,
		run.source.commitMessage(), removedPaths)
	if commitError != nil {
		return commitError
	}
	run.result.PipelinePath, run.result.RemovedPaths = importedPipelinePath, removedPaths
	run.result.Branch, run.result.Commit, run.result.replacesPipeline = branch, commit, pipelineFileExisted

	// 1. The push. Until it lands nothing has changed anywhere but in this
	// checkout's object store.
	pushOutput, pushError := pushImportCommit(run.ctx, options.directory, commit, branch)
	if pushError != nil {
		return run.fail(fmt.Errorf("%w; nothing was pushed, connected or recorded", pushError))
	}
	run.result.Pushed = true

	// 2. Ankra Pipelines: connect, record, approve.
	run.pipelines = resolveImportPipelines(run.ctx, importPipelinesRequest{
		remote: checkout.remote, remoteError: checkout.remoteError, defaultBranch: checkout.defaultBranch,
		base: checkout.base, mayChange: true, pipelineFileExisted: pipelineFileExisted,
		pipelineYAML: conversion.PipelineYAML, approve: options.approves,
	})
	run.applyPipelines()
	if run.pipelines.approvalError != nil {
		// --approve asked for an approval it did not get: stop before the one
		// step left, which tells people about the pull request.
		page := importReviewPage(checkout, branch, pushOutput)
		run.result.ReviewURL = page
		run.result.ReviewNote = "No " + noun + " was opened, because --approve did not approve the pipeline's protected sections."
		where := "open it on the repository's host"
		if page != "" {
			where = "open it at " + page
		}
		if run.pipelines.definitionID == "" {
			return run.fail(fmt.Errorf("%w, so no %s was opened: %s, and approve the definition its run names with "+
				"'ankra pipeline definitions approve <definition-id>'", run.pipelines.approvalError, noun, where))
		}
		return run.fail(fmt.Errorf("%w, so no %s was opened: once an administrator has run "+
			"'ankra pipeline definitions approve %s', %s", run.pipelines.approvalError, noun, run.pipelines.definitionID, where))
	}

	// 3. The review request.
	review, reviewError := openImportReview(run.ctx, checkout, branch, run.source.commitMessage(), report, pushOutput)
	run.result.ReviewURL, run.result.ReviewOpened, run.result.ReviewNote = review.URL, review.Opened, review.Note
	run.result.reviewLabel = review.Label
	if reviewError != nil {
		return run.fail(reviewError)
	}
	run.result.NextSteps = run.nextSteps()
	return run.render()
}

// applyPipelines copies what the import found and did on Ankra Pipelines into
// the result.
func (run *pipelineImportRun) applyPipelines() {
	pipelines := run.pipelines
	run.result.PipelinesConnection, run.result.ConnectedNow = pipelines.connection, pipelines.connectedNow
	if pipelines.repository != nil {
		run.result.RepositoryID = pipelines.repository.ID
	}
	run.result.DefinitionRecorded, run.result.DefinitionID = pipelines.recorded, pipelines.definitionID
	run.result.ProtectedSections, run.result.NeedsApproval = pipelines.protectedSections, pipelines.needsApproval
	run.result.Approved = pipelines.approved
	if pipelines.approvalError != nil {
		run.result.ApprovalError = pipelines.approvalError.Error()
	}
}

func (run *pipelineImportRun) nextSteps() []string {
	return pipelineImportNextSteps(run.source, run.result.Conversion, run.pipelines, run.result.SourcePaths,
		run.options.removesWorkflows, run.result.ReviewOpened)
}

// fail prints what the import did before failure stopped it, how to undo
// each part, and answers failure for the exit code.
func (run *pipelineImportRun) fail(failure error) error {
	run.result.Error = failure.Error()
	if run.result.Pushed {
		run.result.NextSteps = run.nextSteps()
	}
	run.result.Undo = importUndoSteps(run.result, run.pipelines)
	if renderError := run.render(); renderError != nil {
		return renderError
	}
	return failure
}

func (run *pipelineImportRun) render() error {
	if rendered, renderError := renderStructured(run.command, run.result); rendered || renderError != nil {
		return renderError
	}
	return renderPipelineImportResult(run.command.OutOrStdout(), run.result)
}

// importNoBaseError is a directory the pull request cannot be built from: not
// a git checkout, or one with no origin. A dry run converts the working tree
// instead.
type importNoBaseError struct {
	reason string
}

func (noBase *importNoBaseError) Error() string {
	return noBase.reason + "; use --no-pull-request to only write the pipeline"
}

// importCheckout is the git checkout the import builds its pull request from,
// read without changing it: origin, origin's default branch, and the base
// commit the pull request's one commit goes on.
type importCheckout struct {
	directory     string
	remote        importRemote
	remoteError   error
	defaultBranch string
	base          string
	baseCommit    string
}

func (checkout *importCheckout) baseTree(ctx context.Context) importCommitTree {
	return importCommitTree{ctx: ctx, directory: checkout.directory, commit: checkout.baseCommit,
		name: "origin/" + checkout.base}
}

// prepareImportCheckout checks the directory is the root of a checkout with
// an origin, validates --branch, finds the base branch (--base, or origin's
// default branch) and fetches it. It changes nothing but what a fetch writes.
func prepareImportCheckout(ctx context.Context, options pipelineImportOptions) (*importCheckout, error) {
	directory := options.directory
	prefix, prefixError := importGit(ctx, directory, nil, "rev-parse", "--show-prefix")
	if prefixError != nil {
		return nil, &importNoBaseError{reason: directory + " is not a git repository"}
	}
	if prefix != "" {
		return nil, withExitCode(exitUsage, fmt.Errorf(
			"%s is not the repository's root (it is %s in it); run this from the root, or pass --directory with it",
			directory, strings.TrimSuffix(prefix, "/")))
	}
	remoteURL, remoteError := importGit(ctx, directory, nil, "remote", "get-url", "origin")
	if remoteError != nil || remoteURL == "" {
		return nil, &importNoBaseError{reason: directory + " has no origin remote to push the branch to"}
	}
	checkout := &importCheckout{directory: directory}
	checkout.remote, checkout.remoteError = parseImportRemote(remoteURL)
	if options.branch != "" {
		if branchError := validateImportBranch(ctx, directory, "--branch", options.branch); branchError != nil {
			return nil, branchError
		}
	}
	checkout.defaultBranch = importDefaultBranch(ctx, directory, true)
	checkout.base = options.base
	if checkout.base == "" {
		checkout.base = checkout.defaultBranch
	}
	if checkout.base == "" {
		return nil, withExitCode(exitUsage, errors.New("could not tell origin's default branch (origin/HEAD is not set, "+
			"and origin did not name its HEAD); name the branch the pull request targets with --base"))
	}
	if baseError := validateImportBranch(ctx, directory, "--base", checkout.base); baseError != nil {
		return nil, baseError
	}
	if _, fetchError := importGit(ctx, directory, nil, "fetch", "--quiet", "--no-tags", "origin",
		"refs/heads/"+checkout.base); fetchError != nil {
		return nil, fmt.Errorf("could not fetch %s from origin to build the %s on: %w", checkout.base,
			checkout.remote.reviewNoun(), fetchError)
	}
	baseCommit, revisionError := importGit(ctx, directory, nil, "rev-parse", "--verify", "--quiet", "FETCH_HEAD^{commit}")
	if revisionError != nil || baseCommit == "" {
		return nil, fmt.Errorf("could not read the commit origin/%s is at after fetching it: %v", checkout.base,
			revisionError)
	}
	checkout.baseCommit = baseCommit
	return checkout, nil
}

// validateImportBranch refuses a branch name git would not take as one, and
// one that starts with "+" or "-", which a push or a fetch could read as a
// force or an option.
func validateImportBranch(ctx context.Context, directory string, flag string, name string) error {
	if strings.HasPrefix(name, "+") || strings.HasPrefix(name, "-") {
		return withExitCode(exitUsage, fmt.Errorf("%s %q is refused: a branch the import pushes or builds on may not start with %q",
			flag, name, name[:1]))
	}
	normalised, checkError := importGit(ctx, directory, nil, "check-ref-format", "--branch", name)
	if checkError != nil || normalised != name {
		return withExitCode(exitUsage, fmt.Errorf("%s %q is not a branch name git accepts", flag, name))
	}
	return nil
}

// importDefaultBranch answers origin's default branch: what origin/HEAD
// points at and, when the checkout does not know and askRemote allows it,
// what origin itself names as its HEAD. "" when neither says.
func importDefaultBranch(ctx context.Context, directory string, askRemote bool) string {
	if output, symbolicError := importGit(ctx, directory, nil, "symbolic-ref", "--quiet", "--short",
		"refs/remotes/origin/HEAD"); symbolicError == nil && output != "" {
		return strings.TrimPrefix(output, "origin/")
	}
	if !askRemote {
		return ""
	}
	listing, listError := importGit(ctx, directory, nil, "ls-remote", "--symref", "origin", "HEAD")
	if listError != nil {
		return ""
	}
	for _, line := range strings.Split(listing, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[0] == "ref:" && fields[2] == "HEAD" && strings.HasPrefix(fields[1], "refs/heads/") {
			return strings.TrimPrefix(fields[1], "refs/heads/")
		}
	}
	return ""
}

// importLocalDifferences names the source's files that the working tree holds
// differently from the base branch: edited, added or removed and not pushed.
func importLocalDifferences(source pipelineImportSource, baseFiles []client.CISourceFile, directory string) []string {
	localFiles, readError := source.readFiles(importDirectoryTree{root: directory})
	if readError != nil {
		return nil
	}
	local := map[string]string{}
	for _, file := range localFiles {
		local[file.Path] = file.Content
	}
	var differing []string
	for _, file := range baseFiles {
		if content, isLocal := local[file.Path]; !isLocal || content != file.Content {
			differing = append(differing, file.Path)
		}
		delete(local, file.Path)
	}
	for localPath := range local {
		differing = append(differing, localPath)
	}
	sort.Strings(differing)
	return differing
}

// importCheckRemovable refuses --remove-workflows without a pull request when
// a converted file is not committed, or holds changes HEAD does not have:
// deleting it would lose work git cannot give back, which git rm refuses too.
func importCheckRemovable(ctx context.Context, directory string, paths []string) error {
	const refusal = "--remove-workflows deletes only CI files git has committed unchanged, and %s; " +
		"commit or stash them first, or drop --remove-workflows; nothing was written"
	if _, headError := importGit(ctx, directory, nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); headError != nil {
		return withExitCode(exitBlocked, fmt.Errorf(refusal, directory+" is not a git checkout with a commit"))
	}
	var problems []string
	for _, removed := range paths {
		committed, committedError := importGit(ctx, directory, nil, "rev-parse", "--verify", "--quiet", "HEAD:./"+removed)
		if committedError != nil {
			problems = append(problems, removed+" is not committed")
			continue
		}
		current, currentError := importGit(ctx, directory, nil, "hash-object", "--", removed)
		if currentError != nil || current != committed {
			problems = append(problems, removed+" has changes that are not committed")
		}
	}
	if len(problems) > 0 {
		return withExitCode(exitBlocked, fmt.Errorf(refusal, strings.Join(problems, ", ")))
	}
	return nil
}

// importRemoteBranchExists answers whether origin already has the branch.
func importRemoteBranchExists(ctx context.Context, directory string, branch string) (bool, error) {
	reference := "refs/heads/" + branch
	listing, listError := importGit(ctx, directory, nil, "ls-remote", "origin", reference)
	if listError != nil {
		return false, fmt.Errorf("could not read origin's branches: %w", listError)
	}
	for _, line := range strings.Split(listing, "\n") {
		if fields := strings.Fields(line); len(fields) == 2 && fields[1] == reference {
			return true, nil
		}
	}
	return false, nil
}

// buildImportCommit makes the import's one commit on top of the base commit:
// the base's tree with .ankra/pipeline.yaml added (or replaced) and the
// removed CI files dropped. It writes git objects through an index file of
// its own, so no branch, HEAD, index or working tree file of the checkout
// changes, and the commit is reachable from nothing until it is pushed. It
// signs the commit when the checkout signs its commits (commit.gpgSign).
func buildImportCommit(ctx context.Context, directory string, baseCommit string, pipelineYAML string, message string,
	removedPaths []string) (string, error) {
	scratch, scratchError := os.MkdirTemp("", "ankra-import-")
	if scratchError != nil {
		return "", scratchError
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	pipelineFile := filepath.Join(scratch, "pipeline.yaml")
	if writeError := os.WriteFile(pipelineFile, []byte(pipelineYAML), 0o600); writeError != nil {
		return "", writeError
	}
	blob, blobError := importGit(ctx, directory, nil, "hash-object", "-w", "--no-filters", "--", pipelineFile)
	if blobError != nil {
		return "", blobError
	}
	index := []string{"GIT_INDEX_FILE=" + filepath.Join(scratch, "index")}
	if _, readError := importGit(ctx, directory, index, "read-tree", baseCommit); readError != nil {
		return "", readError
	}
	if _, addError := importGit(ctx, directory, index, "update-index", "--add", "--cacheinfo",
		"100644,"+blob+","+importedPipelinePath); addError != nil {
		return "", addError
	}
	if len(removedPaths) > 0 {
		if _, removeError := importGit(ctx, directory, index,
			append([]string{"update-index", "--force-remove", "--"}, removedPaths...)...); removeError != nil {
			return "", removeError
		}
	}
	tree, treeError := importGit(ctx, directory, index, "write-tree")
	if treeError != nil {
		return "", treeError
	}
	commitArguments := []string{"commit-tree", tree, "-p", baseCommit, "-m", message}
	if signs, _ := importGit(ctx, directory, nil, "config", "--bool", "--get", "commit.gpgsign"); signs == "true" {
		commitArguments = append(commitArguments, "-S")
	}
	commit, commitError := importGit(ctx, directory, nil, commitArguments...)
	if commitError != nil {
		return "", fmt.Errorf("%w (git needs user.name and user.email to make the commit)", commitError)
	}
	return commit, nil
}

// pushImportCommit pushes the import's commit as a new branch on origin. The
// refspec names the commit and the branch in full, so it pushes nothing else
// and can never force. The answer is what the push printed: GitLab and
// Bitbucket print the page that opens the review request on remote: lines.
func pushImportCommit(ctx context.Context, directory string, commit string, branch string) (string, error) {
	refspec := commit + ":refs/heads/" + branch
	output, errorOutput, pushError := importCommandRunner(ctx, directory, nil, "git", "push", "origin", refspec)
	printed := strings.TrimSpace(output + "\n" + errorOutput)
	if pushError != nil {
		return printed, fmt.Errorf("git push origin %s failed: %w: %s", refspec, pushError, importFirstLine(errorOutput, output))
	}
	return printed, nil
}

// importUndoSteps names, one line each, what the import left behind when it
// failed part way, and the command that undoes each.
func importUndoSteps(result pipelineImportResult, pipelines importPipelines) []string {
	var undo []string
	if result.Pushed && !result.ReviewOpened {
		undo = append(undo, "The branch "+result.Branch+" is pushed to origin: delete it with 'git push origin --delete "+
			result.Branch+"'.")
	}
	if pipelines.repository == nil {
		return undo
	}
	repositoryID := pipelines.repository.ID
	if pipelines.connectedNow {
		undo = append(undo, "The import connected the repository to Ankra Pipelines as "+repositoryID+
			": disconnect it with 'ankra pipeline repositories disconnect "+repositoryID+"'.")
	}
	switch {
	case pipelines.recorded && pipelines.connectedNow:
		undo = append(undo, "The converted pipeline is recorded as its definition, which disconnecting the repository stops.")
	case pipelines.recorded:
		undo = append(undo, "The converted pipeline is recorded as repository "+repositoryID+"'s definition: "+
			importRecordedDefinitionUndo(pipelines)+".")
	}
	if pipelines.approved {
		undo = append(undo, "The definition's protected sections are approved: no command withdraws an approval, and "+
			"disconnecting the repository stops every run that would use them.")
	}
	return undo
}

func renderPipelineImportResult(output io.Writer, result pipelineImportResult) error {
	noun := "pull request"
	if result.Provider == repositoryProviderGitLab {
		noun = "merge request"
	}
	label := result.reviewLabel
	if label == "" {
		label = strings.ToUpper(noun[:1]) + noun[1:]
	}
	lines := []string{strings.TrimRight(result.Report, "\n"), ""}
	switch {
	case result.WasDryRun && result.Base != "":
		lines = append(lines, fmt.Sprintf("Dry run: nothing was written, pushed or recorded. The %s would add %s to "+
			"origin/%s from the branch %s.", noun, importedPipelinePath, result.Base, result.Branch))
	case result.WasDryRun:
		lines = append(lines, "Dry run: nothing was written. The pipeline would be "+importedPipelinePath+".")
	case result.Branch == "":
		wrote := "Wrote " + result.PipelinePath + "."
		if len(result.RemovedPaths) > 0 {
			wrote += " Removed " + strings.Join(result.RemovedPaths, ", ") + "."
		}
		lines = append(lines, wrote)
	case !result.Pushed:
		lines = append(lines, "Nothing was pushed, connected or recorded.")
	default:
		lines = append(lines, importPushedLine(result))
		switch {
		case result.ReviewOpened:
			lines = append(lines, label+": "+result.ReviewURL)
		case result.ReviewURL != "":
			lines = append(lines, strings.TrimSpace(result.ReviewNote+" Open the "+noun+" at "+result.ReviewURL+
				", with the conversion report as its description."))
		case result.ReviewNote != "":
			lines = append(lines, result.ReviewNote)
		}
	}
	if result.SourceNote != "" {
		lines = append(lines, result.SourceNote)
	}
	if len(result.NextSteps) > 0 {
		lines = append(lines, "", "Next steps")
		for _, step := range result.NextSteps {
			lines = append(lines, "  - "+step)
		}
	}
	if result.Error != "" && len(result.Undo) > 0 {
		lines = append(lines, "", "Left in place, and how to undo it")
		for _, step := range result.Undo {
			lines = append(lines, "  - "+step)
		}
	}
	_, writeError := fmt.Fprintln(output, strings.Join(lines, "\n"))
	return writeError
}

// importPushedLine says what the pushed branch holds and that the checkout is
// as it was.
func importPushedLine(result pipelineImportResult) string {
	change := "adds " + importedPipelinePath
	if result.replacesPipeline {
		change = "replaces " + importedPipelinePath
	}
	switch removed := len(result.RemovedPaths); {
	case removed == 1:
		change += " and removes " + result.RemovedPaths[0]
	case removed > 1:
		change += fmt.Sprintf(" and removes %d CI files", removed)
	}
	baseCommit := result.BaseCommit
	if len(baseCommit) > 12 {
		baseCommit = baseCommit[:12]
	}
	return fmt.Sprintf("Pushed the branch %s to origin: one commit on origin/%s (%s) that %s. This checkout is unchanged.",
		result.Branch, result.Base, baseCommit, change)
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

// importReviewPage is the page that opens the review request from branch: the
// one GitLab's push printed when it printed one, else built from the remote.
// "" when origin names no repository on a known host.
func importReviewPage(checkout *importCheckout, branch string, pushOutput string) string {
	if checkout.remoteError != nil {
		return ""
	}
	switch checkout.remote.Kind {
	case importHostGitHub:
		return gitHubNewPullRequestURL(checkout.remote, branch)
	case importHostGitLab:
		if printed := gitLabPushMergeRequestURL.FindString(pushOutput); printed != "" {
			return printed
		}
		return gitLabNewMergeRequestURL(checkout.remote, branch)
	case importHostBitbucket:
		return bitbucketNewPullRequestURL(checkout.remote, branch)
	}
	return ""
}

// importReview is the review request the import opened, or the page to open
// it on and why it was not opened.
type importReview struct {
	URL    string
	Opened bool
	Note   string
	Label  string
}

// openImportReview opens the review request on the origin's host, from the
// pushed branch into the branch it was built on, naming the repository
// explicitly: gh on GitHub, glab on GitLab. A tool that is not installed
// leaves the page to open it on; one that fails is an error that names that
// page too.
func openImportReview(ctx context.Context, checkout *importCheckout, branch string, title string, report string,
	pushOutput string) (importReview, error) {
	remote := checkout.remote
	noun := remote.reviewNoun()
	review := importReview{Label: strings.ToUpper(noun[:1]) + noun[1:], URL: importReviewPage(checkout, branch, pushOutput)}
	if checkout.remoteError != nil {
		review.Note = "No " + noun + " was opened, because " + importRemoteProblem(remote, checkout.remoteError) +
			": open it on the repository's host, with the conversion report as its description."
		return review, nil
	}
	var tool string
	var arguments []string
	switch remote.Kind {
	case importHostGitHub:
		tool = "gh"
		arguments = []string{"pr", "create", "--repo", remote.Repository.FullName(), "--head", branch,
			"--base", checkout.base, "--title", title, "--body", report}
	case importHostGitLab:
		tool = "glab"
		arguments = []string{"mr", "create", "--repo", "https://" + remote.webHost() + "/" + remote.Repository.FullName(),
			"--source-branch", branch, "--target-branch", checkout.base, "--title", title, "--description", report, "--yes"}
	default:
		return review, nil
	}
	if _, lookError := importLookPath(tool); lookError != nil {
		review.Note = tool + " is not installed, so no " + noun + " was opened."
		return review, nil
	}
	output, errorOutput, toolError := importCommandRunner(ctx, checkout.directory, nil, tool, arguments...)
	if toolError != nil {
		failed := fmt.Sprintf("%s %s %s failed (%v: %s)", tool, arguments[0], arguments[1], toolError,
			importFirstLine(errorOutput, output))
		review.Note = failed + ", so no " + noun + " was opened."
		return review, fmt.Errorf("%s; the branch %s is pushed: open the %s at %s, with the conversion report as its description",
			failed, branch, noun, review.URL)
	}
	opened := ""
	if remote.Kind == importHostGitLab {
		opened = gitLabMergeRequestURLPattern.FindString(output + "\n" + errorOutput)
	}
	if opened == "" {
		if matches := anyURLPattern.FindAllString(output, -1); len(matches) > 0 {
			opened = matches[len(matches)-1]
		}
	}
	return importReview{Label: review.Label, URL: opened, Opened: true}, nil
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
// Pipelines: after the branch is pushed and before the review request opens.
type importPipelinesRequest struct {
	remote      importRemote
	remoteError error
	// defaultBranch is origin's default branch, "" when it could not be read:
	// the import then connects nothing.
	defaultBranch string
	// base is the branch the pull request is built on.
	base string
	// mayChange is false for --no-pull-request: the repository is looked up,
	// never connected, and nothing is recorded.
	mayChange bool
	// pipelineFileExisted is a .ankra/pipeline.yaml the base branch already
	// commits (replaced with --force): the repository commits its own
	// definition.
	pipelineFileExisted bool
	pipelineYAML        string
	approve             bool
}

// importPipelines is what the import found and did on Ankra Pipelines.
type importPipelines struct {
	connection   string
	repository   *client.PipelineRepository
	connectedNow bool
	// repositoryIsFresh is a repository read by id (or just connected), not
	// taken from the listing: record re-reads one that is not.
	repositoryIsFresh bool
	// connectionSaid is a connection a step line already names.
	connectionSaid    bool
	recorded          bool
	replacedGenerated bool
	definitionID      string
	protectedSections []string
	needsApproval     bool
	approveRequested  bool
	approved          bool
	approvalError     error
	// steps are the connection's next-step lines; recordNote says why the
	// pipeline was not recorded when it was not.
	steps      []string
	recordNote string
	// reviewNoun is "merge request" on GitLab, "pull request" elsewhere.
	reviewNoun string
	hostKind   string
}

// importCredentialList lists the organisation's Git credentials of one
// provider once, for the connect and for the host check.
type importCredentialList struct {
	provider    string
	isListed    bool
	credentials []client.Credential
	listError   error
}

func (list *importCredentialList) get() ([]client.Credential, error) {
	if !list.isListed {
		provider := list.provider
		list.credentials, list.listError = apiClient.ListCredentials(&provider)
		list.isListed = true
	}
	return list.credentials, list.listError
}

// importCredentialHost is the host a Git credential reaches: fixed for GitHub
// and Bitbucket Cloud, a GitLab credential's gitlab_url otherwise. known is
// false when the platform does not say, as its credential listing does not
// for GitLab today.
func importCredentialHost(credential client.Credential) (string, bool) {
	switch strings.ToLower(credential.Provider) {
	case repositoryProviderGitHub:
		return "github.com", true
	case repositoryProviderBitbucket:
		return "bitbucket.org", true
	case repositoryProviderGitLab:
		if credential.GitLabURL == nil || strings.TrimSpace(*credential.GitLabURL) == "" {
			return "", false
		}
		instanceURL := strings.TrimSpace(*credential.GitLabURL)
		if !strings.Contains(instanceURL, "://") {
			instanceURL = "https://" + instanceURL
		}
		parsed, parseError := url.Parse(instanceURL)
		if parseError != nil || parsed.Hostname() == "" {
			return "", false
		}
		return strings.ToLower(parsed.Hostname()), true
	}
	return "", false
}

// importRepositoryHostProblem says why a connected repository with the
// remote's provider, owner and name cannot be taken for the remote's: on
// GitLab the same path may be a project on another GitLab, and only the
// repository's credential says which. "" when it is the remote's.
func importRepositoryHostProblem(remote importRemote, repository *client.PipelineRepository,
	credentials *importCredentialList) string {
	if remote.Kind != importHostGitLab {
		return ""
	}
	fullName := remote.Repository.FullName()
	listed, listError := credentials.get()
	if listError != nil {
		return fmt.Sprintf("%s matches the connected repository %s, but listing the organisation's GitLab credentials failed (%v), "+
			"so the import cannot tell it is this project on %s and records nothing; check it with 'ankra pipeline repositories get %s'.",
			fullName, repository.ID, listError, remote.webHost(), repository.ID)
	}
	for _, credential := range listed {
		if credential.Name != repository.CredentialName {
			continue
		}
		host, isKnown := importCredentialHost(credential)
		switch {
		case !isKnown:
		case host == remote.webHost():
			return ""
		default:
			return fmt.Sprintf("%s is on %s, and the connected repository %s with that path uses a credential for %s, so the import "+
				"records nothing for it; check it with 'ankra pipeline repositories get %s'.", fullName, remote.webHost(),
				repository.ID, host, repository.ID)
		}
	}
	return fmt.Sprintf("%s matches the connected repository %s, but this Ankra platform does not say which GitLab host its credential "+
		"%s is for, so the import cannot tell it is this project on %s and records nothing; check it with "+
		"'ankra pipeline repositories get %s'.", fullName, repository.ID, repository.CredentialName, remote.webHost(), repository.ID)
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
	outcome := importPipelines{connection: pipelinesUnknown, reviewNoun: remote.reviewNoun(), hostKind: remote.Kind,
		approveRequested: request.approve}
	if request.remoteError != nil || remote.Kind == "" {
		outcome.steps = append(outcome.steps, "Could not tell whether this repository is connected to Ankra Pipelines ("+
			importRemoteProblem(remote, request.remoteError)+"); check with 'ankra pipeline repositories list'.")
		return outcome
	}
	fullName := remote.Repository.FullName()
	if remote.Kind == importHostGitLab && strings.Contains(remote.Repository.Owner, "/") {
		outcome.connection = pipelinesNotConnected
		outcome.steps = append(outcome.steps, fmt.Sprintf(
			"%s is in a GitLab subgroup, and Ankra Pipelines cannot connect a subgroup's projects yet, so the %s gets no Ankra run.",
			fullName, outcome.reviewNoun))
		return outcome
	}
	credentials := &importCredentialList{provider: remote.provider()}
	repository, isConnected, lookupError := findPipelineRepository(ctx, remote.Repository)
	switch {
	case lookupError != nil:
		outcome.steps = append(outcome.steps, fmt.Sprintf(
			"Could not tell whether %s is connected to Ankra Pipelines (%v); check with 'ankra pipeline repositories list'.",
			fullName, lookupError))
		outcome.addGitLabWebhookStep(remote)
		return outcome
	case isConnected:
		if hostProblem := importRepositoryHostProblem(remote, repository, credentials); hostProblem != "" {
			outcome.steps = append(outcome.steps, hostProblem)
			return outcome
		}
		outcome.connection, outcome.repository = pipelinesConnected, repository
	case !request.mayChange:
		outcome.connection = pipelinesNotConnected
		outcome.steps = append(outcome.steps, fullName+" is not connected to Ankra Pipelines yet; connect it: "+
			importConnectCommand(remote, request.defaultBranch))
		outcome.addGitLabWebhookStep(remote)
		return outcome
	default:
		connection := connectImportRepository(ctx, remote, request.defaultBranch, credentials)
		outcome.steps = append(outcome.steps, connection.step)
		outcome.addGitLabWebhookStep(remote)
		outcome.connection = connection.state
		if connection.repository == nil {
			return outcome
		}
		outcome.repository, outcome.connectedNow = connection.repository, connection.connectedNow
		outcome.repositoryIsFresh, outcome.connectionSaid = true, true
	}
	if outcome.repository.WorkspacesOnly != nil && *outcome.repository.WorkspacesOnly {
		outcome.steps = append(outcome.steps, fmt.Sprintf(
			"%s is connected for Ankra Workspaces only, so nothing runs it: ankra pipeline repositories set-mode %s pipelines",
			fullName, outcome.repository.ID))
		return outcome
	}
	if !outcome.connectionSaid {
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
// repository; the credential is the one thing it cannot fill in, and the
// default branch another when origin's could not be read.
func importConnectCommand(remote importRemote, defaultBranch string) string {
	if defaultBranch == "" {
		defaultBranch = "<default-branch>"
	}
	return fmt.Sprintf("ankra pipeline repositories connect --provider %s --owner %s --name %s --credential <org-git-credential> --default-branch %s",
		remote.Kind, remote.Repository.Owner, remote.Repository.Name, defaultBranch)
}

// importConnection is what connecting the remote's repository came to.
type importConnection struct {
	repository   *client.PipelineRepository
	connectedNow bool
	state        string
	step         string
}

// connectImportRepository connects the remote's repository when exactly one
// organisation Git credential matches it: the same provider and, on GitHub,
// the account the repository belongs to, on GitLab the same host. It connects
// nothing when origin's default branch could not be read, when the credentials
// do not say their host, or when the connect fails, and answers the line with
// the command to run. A repository connected meanwhile is read back by id, so
// what it is (an application's, Workspaces only, another host's) is known
// before anything is recorded for it.
func connectImportRepository(ctx context.Context, remote importRemote, defaultBranch string,
	credentials *importCredentialList) importConnection {
	fullName := remote.Repository.FullName()
	command := importConnectCommand(remote, defaultBranch)
	refused := func(format string, arguments ...any) importConnection {
		return importConnection{state: pipelinesNotConnected, step: fmt.Sprintf(format, arguments...)}
	}
	if defaultBranch == "" {
		return refused("%s is not connected to Ankra Pipelines, and origin's default branch could not be read, so the import "+
			"did not connect it; connect it: %s", fullName, command)
	}
	listed, listError := credentials.get()
	if listError != nil {
		return refused("%s is not connected to Ankra Pipelines, and listing the organisation's Git credentials failed (%v); "+
			"connect it: %s", fullName, listError, command)
	}
	var matching []client.Credential
	unknownHost := false
	for _, credential := range listed {
		if !strings.EqualFold(credential.Provider, remote.provider()) {
			continue
		}
		if remote.Kind == importHostGitHub &&
			(credential.AccountLogin == nil || !strings.EqualFold(*credential.AccountLogin, remote.Repository.Owner)) {
			continue
		}
		host, isKnown := importCredentialHost(credential)
		if !isKnown {
			unknownHost = true
			continue
		}
		if host == remote.webHost() {
			matching = append(matching, credential)
		}
	}
	if unknownHost {
		return refused("%s is not connected to Ankra Pipelines, and this Ankra platform does not say which GitLab host each "+
			"GitLab credential is for, so the import does not choose one; connect it: %s", fullName, command)
	}
	switch len(matching) {
	case 0:
		return refused("%s is not connected to Ankra Pipelines and no Git credential of this organisation matches it; add one, "+
			"then connect it: %s", fullName, command)
	case 1:
	default:
		names := make([]string, 0, len(matching))
		for _, credential := range matching {
			names = append(names, credential.Name)
		}
		return refused("%s is not connected to Ankra Pipelines and %d credentials match it (%s); connect it with the one to use: %s",
			fullName, len(matching), strings.Join(names, ", "), command)
	}
	credentialName := matching[0].Name
	connected, connectError := apiClient.ConnectPipelineRepository(ctx, client.ConnectPipelineRepositoryRequest{
		Provider:       remote.provider(),
		Owner:          remote.Repository.Owner,
		Name:           remote.Repository.Name,
		CredentialName: credentialName,
		DefaultBranch:  defaultBranch,
	})
	var alreadyConnected *client.PipelineRepositoryAlreadyConnectedError
	switch {
	case errors.As(connectError, &alreadyConnected):
		repository, readError := apiClient.GetPipelineRepository(ctx, alreadyConnected.RepositoryID)
		if readError != nil {
			return importConnection{state: pipelinesUnknown, step: fmt.Sprintf("%s is already connected to Ankra Pipelines "+
				"(repository %s), and reading it failed (%v), so the import records nothing for it.", fullName,
				alreadyConnected.RepositoryID, readError)}
		}
		if hostProblem := importRepositoryHostProblem(remote, repository, credentials); hostProblem != "" {
			return importConnection{state: pipelinesUnknown, step: hostProblem}
		}
		return importConnection{repository: repository, state: pipelinesConnected,
			step: fmt.Sprintf("%s is connected to Ankra Pipelines (repository %s).", fullName, repository.ID)}
	case connectError != nil:
		return refused("Connecting %s to Ankra Pipelines with the credential %s failed (%v); connect it: %s",
			fullName, credentialName, connectError, command)
	}
	repository := connected.PipelineRepository
	return importConnection{repository: &repository, connectedNow: true, state: pipelinesConnected,
		step: fmt.Sprintf("Connected %s to Ankra Pipelines with the credential %s (repository %s).", fullName,
			credentialName, repository.ID)}
}

// record stores the converted pipeline as the repository's definition when
// the repository has none or one Ankra generated, then reads what it
// declares that needs an administrator, and approves it with --approve. A
// definition the repository commits is never replaced, and neither is the
// pipeline of an application's repository, which keeps building and
// deploying the application until the pull request merges. A repository
// taken from the listing is read again by id first.
func (outcome *importPipelines) record(ctx context.Context, request importPipelinesRequest, fullName string) {
	noun := outcome.reviewNoun
	if request.pipelineFileExisted {
		outcome.recordNote = "Did not record the pipeline as the repository's definition: origin/" + request.base +
			" already commits a " + importedPipelinePath + ", which the import never replaces on Ankra Pipelines; " +
			"merging the " + noun + " makes the converted file the definition."
		return
	}
	if !outcome.repositoryIsFresh {
		repository, readError := apiClient.GetPipelineRepository(ctx, outcome.repository.ID)
		if readError != nil {
			outcome.recordNote = fmt.Sprintf("Did not record the pipeline as %s's definition: reading repository %s failed (%v), "+
				"so the %s may get no run before it merges.", fullName, outcome.repository.ID, readError, noun)
			return
		}
		outcome.repository, outcome.repositoryIsFresh = repository, true
	}
	repository := outcome.repository
	if repository.ApplicationID != nil && *repository.ApplicationID != "" {
		outcome.recordNote = fmt.Sprintf("Did not record the pipeline as %s's definition: the repository belongs to an application, "+
			"whose own pipeline stays the definition until the %s merges.", fullName, noun)
		return
	}
	if repository.WorkspacesOnly != nil && *repository.WorkspacesOnly {
		outcome.recordNote = fmt.Sprintf("Did not record the pipeline as %s's definition: the repository is connected for Ankra "+
			"Workspaces only (ankra pipeline repositories set-mode %s pipelines).", fullName, repository.ID)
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
	outcome.replacedGenerated = getError == nil && current != nil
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
			"name the definition it stored")
		return
	}
	if _, approveError := apiClient.ApprovePipelineDefinition(ctx, outcome.definitionID); approveError != nil {
		outcome.approvalError = approveError
		return
	}
	outcome.approved = true
}

// importRecordedDefinitionUndo is how to stop a definition the import
// recorded from planning runs: there is no command that removes one.
func importRecordedDefinitionUndo(pipelines importPipelines) string {
	repositoryID := pipelines.repository.ID
	switch {
	case pipelines.connectedNow:
		return "disconnect the repository the import connected: ankra pipeline repositories disconnect " + repositoryID
	case pipelines.replacedGenerated:
		return "record the definition Ankra generated before in its place with 'ankra pipeline definition put --repository " +
			repositoryID + " <file>' (no command removes a recorded definition)"
	}
	return "stop it with 'ankra pipeline repositories disconnect " + repositoryID +
		"', which stops every run of the repository (no command removes a recorded definition)"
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

// pipelineImportNextSteps says, one line each, what stands between the
// converted pipeline and its first run: the connection to Ankra Pipelines and
// what the import recorded there, the approval a protected section needs,
// where to watch the pull request's run, what the recorded definition also
// plans, the required check, the organisation variables the secrets are read
// from, and the old CI still building.
func pipelineImportNextSteps(source pipelineImportSource, conversion *client.CIConversion, pipelines importPipelines,
	sourcePaths []string, removedSource bool, reviewOpened bool) []string {
	steps := append([]string{}, pipelines.steps...)
	noun := pipelines.reviewNoun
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
				"with 'ankra pipeline definitions approve <definition-id>', the id the "+noun+"'s run names.")
		case pipelines.approveRequested:
			steps = append(steps, "--approve had nothing to approve: the pipeline declares no protected sections.")
		}
		when := "gets its run now"
		if !reviewOpened {
			when = "gets its run once it is opened"
		}
		steps = append(steps, "Recorded the pipeline as the repository's definition, so the "+noun+" "+when+
			"; watch it with: ankra pipeline list --repository "+pipelines.repository.ID)
		steps = append(steps, importOtherBranchesLine(pipelines))
		steps = append(steps, "Merging the "+noun+" makes the committed "+importedPipelinePath+" the definition of record.")
	} else {
		if pipelines.recordNote != "" {
			steps = append(steps, pipelines.recordNote)
		}
		if pipelines.approveRequested {
			steps = append(steps, "--approve approved nothing: the import recorded no definition.")
		}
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

// importOtherBranchesLine says what else the recorded definition plans, and
// how to stop it when the pull request is closed unmerged. On GitHub a run
// plans from the file at its own head, so the recorded definition plans the
// pushes to branches that have no file yet; GitLab and Bitbucket runs plan
// from the recorded definition always (cluster enginekit/pipelinerun
// DefinitionRecordSource*).
func importOtherBranchesLine(pipelines importPipelines) string {
	noun := pipelines.reviewNoun
	lead := "Until the " + noun + " merges, a push to a branch with no " + importedPipelinePath +
		" is planned from the recorded definition too"
	switch pipelines.hostKind {
	case importHostGitLab:
		lead = "GitLab runs are planned from the recorded definition, not the branch's own file, so from now on a push to any branch " +
			"is planned from the converted pipeline"
	case importHostBitbucket:
		lead = "Bitbucket runs are planned from the recorded definition, not the branch's own file, so from now on a push to any branch " +
			"is planned from the converted pipeline"
	}
	return lead + "; if the " + noun + " is closed unmerged, " + importRecordedDefinitionUndo(pipelines) + "."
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
