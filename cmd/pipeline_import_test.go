package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

type pipelineImportMock struct {
	conversion   *client.CIConversion
	convertError error
	request      client.CIConversionRequest
	convertCalls int
	repositories []client.PipelineRepository
	listError    error
	listOptions  []client.ListPipelineRepositoriesOptions

	credentials         []client.Credential
	credentialsError    error
	credentialsCalls    int
	connectResult       *client.ConnectPipelineRepositoryResult
	connectError        error
	connectRequests     []client.ConnectPipelineRepositoryRequest
	repositoriesByID    map[string]client.PipelineRepository
	repositoryReadError error
	repositoryReads     []string
	currentDefinition   *client.PipelineDefinition
	currentError        error
	getCalls            int
	stored              *client.PipelineDefinition
	putError            error
	puts                []string
	putSelectors        []client.PipelineSelector
	approveError        error
	approvals           []string
	// events is shared with importTools: the order of the push, the platform
	// writes and the review request.
	events *[]string
}

func (mock *pipelineImportMock) event(name string) {
	if mock.events != nil {
		*mock.events = append(*mock.events, name)
	}
}

func (mock *pipelineImportMock) ListCredentials(_ *string) ([]client.Credential, error) {
	mock.credentialsCalls++
	return mock.credentials, mock.credentialsError
}

func (mock *pipelineImportMock) ConnectPipelineRepository(_ context.Context,
	request client.ConnectPipelineRepositoryRequest) (*client.ConnectPipelineRepositoryResult, error) {
	mock.connectRequests = append(mock.connectRequests, request)
	mock.event("connect")
	if mock.connectError != nil {
		return nil, mock.connectError
	}
	if mock.connectResult != nil {
		return mock.connectResult, nil
	}
	return &client.ConnectPipelineRepositoryResult{PipelineRepository: client.PipelineRepository{ID: "new-repo",
		Provider: request.Provider, Owner: request.Owner, Name: request.Name, CredentialName: request.CredentialName}}, nil
}

func (mock *pipelineImportMock) GetPipelineRepository(_ context.Context, repositoryID string) (*client.PipelineRepository, error) {
	mock.repositoryReads = append(mock.repositoryReads, repositoryID)
	if mock.repositoryReadError != nil {
		return nil, mock.repositoryReadError
	}
	if repository, isKnown := mock.repositoriesByID[repositoryID]; isKnown {
		return &repository, nil
	}
	for _, repository := range mock.repositories {
		if repository.ID == repositoryID {
			return &repository, nil
		}
	}
	return nil, errors.New("pipeline repository not found")
}

func (mock *pipelineImportMock) GetPipelineDefinition(_ context.Context,
	_ client.PipelineSelector) (*client.PipelineDefinition, error) {
	mock.getCalls++
	if mock.currentError != nil {
		return nil, mock.currentError
	}
	if mock.currentDefinition == nil {
		return nil, errors.New("pipeline definition not found")
	}
	return mock.currentDefinition, nil
}

func (mock *pipelineImportMock) PutPipelineDefinition(_ context.Context, selector client.PipelineSelector,
	specYAML string) (*client.PipelineDefinition, error) {
	mock.puts = append(mock.puts, specYAML)
	mock.putSelectors = append(mock.putSelectors, selector)
	mock.event("put")
	if mock.putError != nil {
		return nil, mock.putError
	}
	if mock.stored != nil {
		return mock.stored, nil
	}
	empty := emptyProtectedHash
	return &client.PipelineDefinition{ID: "def-1", Source: "generated", ProtectedHash: &empty}, nil
}

func (mock *pipelineImportMock) ApprovePipelineDefinition(_ context.Context,
	definitionID string) (*client.PipelineDefinitionApproval, error) {
	mock.approvals = append(mock.approvals, definitionID)
	mock.event("approve")
	if mock.approveError != nil {
		return nil, mock.approveError
	}
	return &client.PipelineDefinitionApproval{DefinitionID: definitionID, ProtectedHash: "abc", ApprovedHash: "abc"}, nil
}

func (mock *pipelineImportMock) platformCalls() int {
	return mock.credentialsCalls + len(mock.connectRequests) + len(mock.repositoryReads) + mock.getCalls +
		len(mock.puts) + len(mock.approvals)
}

func (mock *pipelineImportMock) ConvertCIConfiguration(_ context.Context,
	request client.CIConversionRequest) (*client.CIConversion, error) {
	mock.convertCalls++
	mock.request = request
	return mock.conversion, mock.convertError
}

func (mock *pipelineImportMock) ListPipelineRepositories(_ context.Context,
	options client.ListPipelineRepositoriesOptions) (*client.PipelineRepositoryList, error) {
	mock.listOptions = append(mock.listOptions, options)
	if mock.listError != nil {
		return nil, mock.listError
	}
	return &client.PipelineRepositoryList{Repositories: mock.repositories}, nil
}

func importConversion(format string) *client.CIConversion {
	conversion := &client.CIConversion{
		Format:       format,
		Path:         ".ankra/pipeline.yaml",
		PipelineYAML: "kind: Pipeline\n",
		Validation:   client.CIConversionValidation{Severity: "ok"},
		Notes:        []client.CIConversionNote{{Source: "ci", Message: "runs-on was not converted"}},
		Summary:      client.CIConversionSummary{ByStatus: map[string]int{}},
	}
	if format == client.CIFormatGitHubActions {
		conversion.Actions = []client.CIActionUsage{
			{Reference: "actions/checkout@v4", Status: "native", Detail: "a checkout stage"},
			{Reference: "some/unknown@v1", Status: "unsupported", Detail: "no equivalent"},
		}
		conversion.Summary = client.CIConversionSummary{Actions: 2, ByStatus: map[string]int{"native": 1, "unsupported": 1}}
	}
	return conversion
}

// The files each format's detection finds.
var importFormatFiles = map[string][]string{
	client.CIFormatGitHubActions:      {".github/workflows/ci.yml", ".github/workflows/release.yaml"},
	client.CIFormatGitLabCI:           {".gitlab-ci.yml"},
	client.CIFormatBitbucketPipelines: {"bitbucket-pipelines.yml"},
	client.CIFormatCircleCI:           {".circleci/config.yml"},
}

// writeImportFiles writes each file with a line naming it.
func writeImportFiles(t *testing.T, directory string, paths ...string) {
	t.Helper()
	for _, filePath := range paths {
		full := filepath.Join(directory, filepath.FromSlash(filePath))
		if makeError := os.MkdirAll(filepath.Dir(full), 0o755); makeError != nil {
			t.Fatal(makeError)
		}
		if writeError := os.WriteFile(full, []byte("# "+filePath+"\n"), 0o644); writeError != nil {
			t.Fatal(writeError)
		}
	}
}

// repositoryWithFiles is a directory that is not a git checkout.
func repositoryWithFiles(t *testing.T, paths ...string) string {
	t.Helper()
	isolateImportGit(t)
	directory := t.TempDir()
	writeImportFiles(t, directory, paths...)
	return directory
}

// realImportCommandRunner is the runner the command ships with: the stub
// hands git to it.
var realImportCommandRunner = importCommandRunner

// isolateImportGit keeps git from the machine's own configuration and gives
// it an identity, so the tests' commits are the same anywhere, and stops git
// from finding a repository above a test's directory.
func isolateImportGit(t *testing.T) {
	t.Helper()
	if _, lookError := exec.LookPath("git"); lookError != nil {
		t.Fatalf("the import tests run real git: %v", lookError)
	}
	configuration := filepath.Join(t.TempDir(), "gitconfig")
	if writeError := os.WriteFile(configuration, nil, 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	for name, value := range map[string]string{
		"GIT_CONFIG_GLOBAL":       configuration,
		"GIT_CONFIG_NOSYSTEM":     "1",
		"GIT_AUTHOR_NAME":         "Import Test",
		"GIT_AUTHOR_EMAIL":        "import@example.com",
		"GIT_COMMITTER_NAME":      "Import Test",
		"GIT_COMMITTER_EMAIL":     "import@example.com",
		"GIT_TERMINAL_PROMPT":     "0",
		"GIT_CEILING_DIRECTORIES": filepath.Dir(filepath.Dir(configuration)),
		// No glab configuration of the machine's decides what a host is.
		"GLAB_CONFIG_DIR": filepath.Dir(configuration),
	} {
		t.Setenv(name, value)
	}
}

func runImportTestGit(t *testing.T, directory string, arguments ...string) string {
	t.Helper()
	command := exec.Command("git", arguments...)
	command.Dir = directory
	output, runError := command.CombinedOutput()
	if runError != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(arguments, " "), runError, output)
	}
	return strings.TrimSpace(string(output))
}

// importGitFixture is a real checkout whose origin is a bare repository on
// disk: main holds README.md and the files, pushed, with origin/HEAD set.
type importGitFixture struct {
	checkout string
	origin   string
}

func newImportGitFixture(t *testing.T, paths ...string) *importGitFixture {
	t.Helper()
	isolateImportGit(t)
	root := t.TempDir()
	fixture := &importGitFixture{checkout: filepath.Join(root, "checkout"), origin: filepath.Join(root, "origin.git")}
	runImportTestGit(t, root, "init", "--quiet", "--bare", "--initial-branch=main", fixture.origin)
	runImportTestGit(t, root, "init", "--quiet", "--initial-branch=main", fixture.checkout)
	writeImportFiles(t, fixture.checkout, append([]string{"README.md"}, paths...)...)
	runImportTestGit(t, fixture.checkout, "add", "--all")
	runImportTestGit(t, fixture.checkout, "commit", "--quiet", "-m", "initial")
	runImportTestGit(t, fixture.checkout, "remote", "add", "origin", fixture.origin)
	runImportTestGit(t, fixture.checkout, "push", "--quiet", "origin", "main")
	runImportTestGit(t, fixture.checkout, "fetch", "--quiet", "origin")
	runImportTestGit(t, fixture.checkout, "remote", "set-head", "origin", "main")
	return fixture
}

func (fixture *importGitFixture) git(t *testing.T, arguments ...string) string {
	t.Helper()
	return runImportTestGit(t, fixture.checkout, arguments...)
}

// originRevision is what a reference names on origin, "" when it names nothing.
func (fixture *importGitFixture) originRevision(t *testing.T, reference string) string {
	t.Helper()
	command := exec.Command("git", "rev-parse", "--verify", "--quiet", reference+"^{commit}")
	command.Dir = fixture.origin
	output, _ := command.Output()
	return strings.TrimSpace(string(output))
}

// originFile is a file as a reference on origin holds it; found is false when
// it holds none.
func (fixture *importGitFixture) originFile(t *testing.T, reference string, filePath string) (string, bool) {
	t.Helper()
	command := exec.Command("git", "show", reference+":"+filePath)
	command.Dir = fixture.origin
	output, showError := command.Output()
	return string(output), showError == nil
}

// originRefs lists every reference origin has, tags included, so a pushed
// tag shows.
func (fixture *importGitFixture) originRefs(t *testing.T) string {
	t.Helper()
	return runImportTestGit(t, fixture.origin, "for-each-ref", "--format=%(refname)")
}

// state is everything about the checkout the import must leave alone: HEAD,
// the branch it is on, its references (branches, tags, the stash, and no
// reference of the import's own left behind), the index, the working tree,
// its configuration and its hooks. Remote-tracking branches are left out: a
// push records on them what it pushed, as any push does.
func (fixture *importGitFixture) state(t *testing.T) string {
	t.Helper()
	branch := ""
	command := exec.Command("git", "symbolic-ref", "--quiet", "HEAD")
	command.Dir = fixture.checkout
	if output, symbolicError := command.Output(); symbolicError == nil {
		branch = strings.TrimSpace(string(output))
	}
	var references []string
	for _, line := range strings.Split(fixture.git(t, "for-each-ref", "--format=%(refname) %(objectname)"), "\n") {
		if !strings.HasPrefix(line, "refs/remotes/") {
			references = append(references, line)
		}
	}
	configuration, configurationError := os.ReadFile(filepath.Join(fixture.checkout, ".git", "config"))
	if configurationError != nil {
		t.Fatal(configurationError)
	}
	hooks, hooksError := os.ReadDir(filepath.Join(fixture.checkout, ".git", "hooks"))
	if hooksError != nil {
		t.Fatal(hooksError)
	}
	var hookLines []string
	for _, hook := range hooks {
		content, _ := os.ReadFile(filepath.Join(fixture.checkout, ".git", "hooks", hook.Name()))
		hookLines = append(hookLines, fmt.Sprintf("%s %d", hook.Name(), len(content)))
	}
	return strings.Join([]string{
		"HEAD " + fixture.git(t, "rev-parse", "HEAD"),
		"on " + branch,
		"references\n" + strings.Join(references, "\n"),
		"staged\n" + fixture.git(t, "diff", "--cached"),
		"status\n" + fixture.git(t, "status", "--porcelain=v1", "--untracked-files=all"),
		"working tree\n" + fixture.git(t, "diff"),
		"config\n" + string(configuration),
		"hooks\n" + strings.Join(hookLines, "\n"),
	}, "\n")
}

type importToolCall struct {
	name      string
	arguments []string
}

func (call importToolCall) String() string {
	return call.name + " " + strings.Join(call.arguments, " ")
}

// importTools hands git to the real git and stands in for gh, glab and
// origin's URL: origin is a bare repository on disk, and remoteURL is the
// host the import is told it is on.
type importTools struct {
	remoteURL string
	// pushURL is what origin pushes to, when not remoteURL: one URL a line.
	pushURL string
	// beforePush runs just before the import's push, as something else
	// changing origin meanwhile would; afterFetch just after its fetch.
	beforePush func()
	afterFetch func()
	// pushOutput is added to what a push prints, as GitLab's remote: lines.
	pushOutput string
	ghOutput   string
	glabOutput string
	failing    []string
	// installed is nil when gh and glab are both installed.
	installed []string
	calls     []importToolCall
	events    *[]string
}

func stubImportTools(t *testing.T, tools *importTools) *importTools {
	t.Helper()
	isolateImportGit(t)
	previousRunner, previousLookPath := importCommandRunner, importLookPath
	importCommandRunner = func(ctx context.Context, directory string, environment []string, name string,
		arguments ...string) (string, string, error) {
		call := importToolCall{name, arguments}
		tools.calls = append(tools.calls, call)
		full := call.String()
		for _, failing := range tools.failing {
			if strings.HasPrefix(full, failing) {
				return "", "refused by the stub", errors.New("exit status 1")
			}
		}
		record := func(event string) {
			if tools.events != nil {
				*tools.events = append(*tools.events, event)
			}
		}
		switch {
		case full == "git remote get-url origin" && tools.remoteURL != "":
			return tools.remoteURL + "\n", "", nil
		case full == "git remote get-url --push --all origin" && tools.pushURL != "":
			return tools.pushURL + "\n", "", nil
		case full == "git remote get-url --push --all origin" && tools.remoteURL != "":
			return tools.remoteURL + "\n", "", nil
		case name == "git":
			if arguments[0] == "push" && tools.beforePush != nil {
				tools.beforePush()
			}
			output, errorOutput, runError := realImportCommandRunner(ctx, directory, environment, name, arguments...)
			if arguments[0] == "push" && runError == nil {
				record("push")
				errorOutput += tools.pushOutput
			}
			if arguments[0] == "fetch" && tools.afterFetch != nil {
				tools.afterFetch()
			}
			return output, errorOutput, runError
		case name == "gh":
			record("gh")
			if tools.ghOutput != "" {
				return tools.ghOutput, "", nil
			}
			return "https://github.com/acme/shop/pull/7\n", "", nil
		case name == "glab":
			record("glab")
			if tools.glabOutput != "" {
				return tools.glabOutput, "", nil
			}
			return "https://gitlab.com/acme/shop/-/merge_requests/1\n", "", nil
		}
		return "", "", fmt.Errorf("the stub does not run %s", name)
	}
	importLookPath = func(file string) (string, error) {
		installed := tools.installed
		if installed == nil {
			installed = []string{"gh", "glab"}
		}
		for _, tool := range installed {
			if tool == file {
				return "/usr/local/bin/" + file, nil
			}
		}
		return "", exec.ErrNotFound
	}
	t.Cleanup(func() { importCommandRunner, importLookPath = previousRunner, previousLookPath })
	return tools
}

// writingCalls are the calls that change something: a commit object, a push,
// a review request.
func (tools *importTools) writingCalls() []string {
	var calls []string
	for _, call := range tools.calls {
		if call.name != "git" {
			calls = append(calls, call.String())
			continue
		}
		switch call.arguments[0] {
		case "push", "commit-tree", "update-index", "read-tree", "write-tree", "commit", "checkout",
			"switch", "add", "rm", "reset", "stash", "branch":
			calls = append(calls, call.String())
		case "hash-object":
			// Without -w it only computes a hash.
			for _, argument := range call.arguments {
				if argument == "-w" {
					calls = append(calls, call.String())
					break
				}
			}
		}
	}
	return calls
}

func (tools *importTools) find(prefix string) (importToolCall, bool) {
	for _, call := range tools.calls {
		if strings.HasPrefix(call.String(), prefix) {
			return call, true
		}
	}
	return importToolCall{}, false
}

// runPipelineImportAs runs `pipeline <name> arguments...`, so the alias is
// exercised the way a person types it.
func runPipelineImportAs(t *testing.T, mock *pipelineImportMock, name string, arguments ...string) (string, string, error) {
	t.Helper()
	previous := apiClient
	apiClient = adaptMockClient(mock)
	t.Cleanup(func() { apiClient = previous })
	parent := &cobra.Command{Use: "pipeline", SilenceUsage: true, SilenceErrors: true}
	parent.AddCommand(newPipelineImportCommand())
	var output, errorOutput bytes.Buffer
	parent.SetOut(&output)
	parent.SetErr(&errorOutput)
	parent.SetArgs(append([]string{name}, arguments...))
	executeError := parent.ExecuteContext(context.Background())
	return output.String(), errorOutput.String(), executeError
}

func runPipelineImportTest(t *testing.T, mock *pipelineImportMock, arguments ...string) (string, string, error) {
	t.Helper()
	return runPipelineImportAs(t, mock, "import", arguments...)
}

func decodeImportResult(t *testing.T, output string) map[string]any {
	t.Helper()
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("-o json is not JSON: %v\n%s", decodeError, output)
	}
	return decoded
}

// importEventIndex is where an event happened, -1 when it did not.
func importEventIndex(events []string, name string) int {
	for index, event := range events {
		if event == name {
			return index
		}
	}
	return -1
}

func TestPipelineImportDetectsTheFormat(t *testing.T) {
	cases := []struct {
		name       string
		files      []string
		format     string
		alias      bool
		wantFormat string
		wantPaths  []string
		wantExit   int
		wantError  string
	}{
		{name: "github actions alone", files: importFormatFiles[client.CIFormatGitHubActions],
			wantFormat: client.CIFormatGitHubActions, wantPaths: importFormatFiles[client.CIFormatGitHubActions]},
		{name: "only yaml files count as workflows", files: []string{".github/workflows/ci.yml", ".github/workflows/notes.md"},
			wantFormat: client.CIFormatGitHubActions, wantPaths: []string{".github/workflows/ci.yml"}},
		{name: "gitlab ci alone", files: []string{".gitlab-ci.yml"},
			wantFormat: client.CIFormatGitLabCI, wantPaths: []string{".gitlab-ci.yml"}},
		{name: "bitbucket pipelines alone", files: []string{"bitbucket-pipelines.yml"},
			wantFormat: client.CIFormatBitbucketPipelines, wantPaths: []string{"bitbucket-pipelines.yml"}},
		{name: "circleci alone", files: []string{".circleci/config.yml"},
			wantFormat: client.CIFormatCircleCI, wantPaths: []string{".circleci/config.yml"}},
		{name: "a workflows directory with no workflow is not github actions", files: []string{".github/workflows/README.md", ".gitlab-ci.yml"},
			wantFormat: client.CIFormatGitLabCI, wantPaths: []string{".gitlab-ci.yml"}},
		{name: "nothing to convert names everything looked for", files: []string{"README.md"},
			wantExit: exitNotFound, wantError: ".github/workflows/*.yml or *.yaml, .gitlab-ci.yml, bitbucket-pipelines.yml, .circleci/config.yml"},
		{name: "several asks for --format", files: []string{".gitlab-ci.yml", ".circleci/config.yml"},
			wantExit: exitUsage, wantError: "--format github_actions|gitlab_ci|bitbucket_pipelines|circleci"},
		{name: "--format wins over several", files: []string{".gitlab-ci.yml", ".circleci/config.yml", ".github/workflows/ci.yml"},
			format: client.CIFormatCircleCI, wantFormat: client.CIFormatCircleCI, wantPaths: []string{".circleci/config.yml"}},
		{name: "--format naming what is not there", files: []string{".gitlab-ci.yml"}, format: client.CIFormatBitbucketPipelines,
			wantExit: exitNotFound, wantError: "found no Bitbucket Pipelines configuration"},
		{name: "an unknown --format", files: []string{".gitlab-ci.yml"}, format: "jenkins",
			wantExit: exitUsage, wantError: `--format "jenkins" is not a format this converts`},
		{name: "the github actions alias converts github actions among several", alias: true,
			files: []string{".gitlab-ci.yml", ".github/workflows/ci.yml"}, wantFormat: client.CIFormatGitHubActions,
			wantPaths: []string{".github/workflows/ci.yml"}},
		{name: "--format wins over the alias", alias: true, format: client.CIFormatGitLabCI,
			files: []string{".gitlab-ci.yml", ".github/workflows/ci.yml"}, wantFormat: client.CIFormatGitLabCI,
			wantPaths: []string{".gitlab-ci.yml"}},
	}
	for _, tc := range cases {
		for _, inCheckout := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s (checkout %v)", tc.name, inCheckout), func(t *testing.T) {
				var directory string
				if inCheckout {
					directory = newImportGitFixture(t, tc.files...).checkout
				} else {
					directory = repositoryWithFiles(t, tc.files...)
				}
				tools := stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
				mock := &pipelineImportMock{conversion: importConversion(tc.wantFormat)}
				arguments := []string{"--directory", directory, "--dry-run"}
				if tc.format != "" {
					arguments = append(arguments, "--format", tc.format)
				}
				name := "import"
				if tc.alias {
					name = importGitHubActionsAlias
				}
				_, _, executeError := runPipelineImportAs(t, mock, name, arguments...)
				if tc.wantError != "" {
					if executeError == nil || !strings.Contains(executeError.Error(), tc.wantError) {
						t.Fatalf("error = %v, want it to contain %q", executeError, tc.wantError)
					}
					if exitCodeFor(executeError) != tc.wantExit {
						t.Fatalf("exit code = %d, want %d", exitCodeFor(executeError), tc.wantExit)
					}
					if mock.convertCalls != 0 {
						t.Fatal("nothing may be sent when detection refuses")
					}
					return
				}
				if executeError != nil {
					t.Fatalf("import error = %v", executeError)
				}
				if mock.request.Format != tc.wantFormat {
					t.Fatalf("format sent = %q, want %q", mock.request.Format, tc.wantFormat)
				}
				var paths []string
				for _, file := range mock.request.Files {
					paths = append(paths, file.Path)
					if !strings.Contains(file.Content, file.Path) {
						t.Errorf("the content of %s was not sent: %q", file.Path, file.Content)
					}
				}
				if strings.Join(paths, ",") != strings.Join(tc.wantPaths, ",") {
					t.Fatalf("paths sent = %v, want %v", paths, tc.wantPaths)
				}
				if calls := tools.writingCalls(); len(calls) != 0 {
					t.Fatalf("a dry run writes nothing: %v", calls)
				}
				if mock.platformCalls() != 0 {
					t.Fatalf("a dry run makes only the convert call: %d others", mock.platformCalls())
				}
			})
		}
	}
}

func TestPipelineImportDryRunWritesNothingForEveryFormat(t *testing.T) {
	for format, files := range importFormatFiles {
		t.Run(format+" outside a checkout", func(t *testing.T) {
			directory := repositoryWithFiles(t, files...)
			tools := stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
			output, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(format)},
				"--directory", directory, "--dry-run", "--remove-workflows")
			if executeError != nil {
				t.Fatal(executeError)
			}
			if _, statError := os.Stat(filepath.Join(directory, ".ankra")); statError == nil {
				t.Fatal("a dry run wrote .ankra")
			}
			for _, file := range files {
				if _, statError := os.Stat(filepath.Join(directory, filepath.FromSlash(file))); statError != nil {
					t.Fatalf("a dry run removed %s", file)
				}
			}
			if len(tools.writingCalls()) != 0 || !strings.Contains(output, "Dry run: nothing was written") ||
				!strings.Contains(output, "is not a git repository, so there is no base branch to read them from") {
				t.Fatalf("calls %v, output %s", tools.writingCalls(), output)
			}
		})
		t.Run(format+" in a checkout", func(t *testing.T) {
			fixture := newImportGitFixture(t, files...)
			before := fixture.state(t)
			tools := stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
			mock := &pipelineImportMock{conversion: importConversion(format)}
			output, _, executeError := runPipelineImportTest(t, mock, "--directory", fixture.checkout, "--dry-run",
				"--remove-workflows")
			if executeError != nil {
				t.Fatal(executeError)
			}
			if after := fixture.state(t); after != before {
				t.Fatalf("a dry run changed the checkout:\n%s\nwas\n%s", after, before)
			}
			if fixture.originRefs(t) != "refs/heads/main" {
				t.Fatalf("a dry run pushed: %s", fixture.originRefs(t))
			}
			if calls := tools.writingCalls(); len(calls) != 0 {
				t.Fatalf("a dry run writes nothing: %v", calls)
			}
			if mock.convertCalls != 1 || mock.platformCalls() != 0 {
				t.Fatalf("a dry run makes only the convert call: convert %d, others %d", mock.convertCalls, mock.platformCalls())
			}
			if !strings.Contains(output, "Dry run: nothing was written, pushed or recorded. The pull request would add "+
				".ankra/pipeline.yaml to origin/main from the branch ankra/import-") {
				t.Fatalf("output:\n%s", output)
			}
		})
	}
}

func TestPipelineImportJavaScriptActionsIsGitHubActionsOnly(t *testing.T) {
	mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)}
	stubImportTools(t, &importTools{})
	directory := repositoryWithFiles(t, ".github/workflows/ci.yml")
	if _, _, executeError := runPipelineImportTest(t, mock, "--directory", directory, "--dry-run"); executeError != nil ||
		mock.request.JavaScriptActions {
		t.Fatalf("the runner must be off by default: %v %v", executeError, mock.request.JavaScriptActions)
	}
	if _, _, executeError := runPipelineImportTest(t, mock, "--directory", directory, "--dry-run",
		"--javascript-actions"); executeError != nil || !mock.request.JavaScriptActions {
		t.Fatalf("the opt-in was not sent: %v %v", executeError, mock.request.JavaScriptActions)
	}
	for _, format := range []string{client.CIFormatGitLabCI, client.CIFormatBitbucketPipelines, client.CIFormatCircleCI} {
		refused := &pipelineImportMock{conversion: importConversion(format)}
		_, _, executeError := runPipelineImportTest(t, refused, "--directory",
			repositoryWithFiles(t, importFormatFiles[format]...), "--dry-run", "--javascript-actions")
		if executeError == nil || !strings.Contains(executeError.Error(), "--javascript-actions runs GitHub actions") ||
			exitCodeFor(executeError) != exitUsage || refused.convertCalls != 0 {
			t.Fatalf("%s: error = %v (exit %d), calls %d", format, executeError, exitCodeFor(executeError), refused.convertCalls)
		}
	}
}

func TestPipelineImportOpensTheReviewRequestOnTheOriginsHost(t *testing.T) {
	const gitLabPushOutput = "remote:\nremote: To create a merge request for ankra/import-gitlab-ci, visit:\n" +
		"remote:   https://gitlab.com/acme/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci\nremote:"
	cases := []struct {
		name         string
		format       string
		tools        importTools
		base         string
		wantTool     string
		wantArgs     []string
		wantURL      string
		wantOpened   bool
		wantHost     string
		wantProvider string
		wantText     []string
		wantError    string
	}{
		{name: "github opens the pull request with gh in the named repository", format: client.CIFormatGitHubActions,
			tools:    importTools{remoteURL: "git@github.com:acme/shop.git"},
			wantTool: "gh pr create", wantArgs: []string{"--repo", "github.com/acme/shop", "--title", "ci: run on Ankra Pipelines, converted from GitHub Actions",
				"--head", "ankra/import-github-actions", "--base", "main"},
			wantURL: "https://github.com/acme/shop/pull/7", wantOpened: true, wantHost: "github.com", wantProvider: "github",
			wantText: []string{"Pull request: https://github.com/acme/shop/pull/7"}},
		{name: "github without gh prints the page to open it on", format: client.CIFormatGitHubActions,
			tools:   importTools{remoteURL: "git@github.com:acme/shop.git", installed: []string{}},
			wantURL: "https://github.com/acme/shop/pull/new/ankra/import-github-actions", wantHost: "github.com", wantProvider: "github",
			wantText: []string{"gh is not installed, so no pull request was opened. Open the pull request at " +
				"https://github.com/acme/shop/pull/new/ankra/import-github-actions, with the conversion report as its description."}},
		{name: "gitlab with glab opens the merge request in the named project", format: client.CIFormatGitLabCI,
			tools: importTools{remoteURL: "https://gitlab.com/acme/platform/shop.git",
				glabOutput: "Creating merge request for ankra/import-gitlab-ci into main in acme/platform/shop\n\n" +
					"!12 ci: run on Ankra Pipelines, converted from GitLab CI (ankra/import-gitlab-ci)\n" +
					" https://gitlab.com/acme/platform/shop/-/merge_requests/12\n"},
			wantTool: "glab mr create", wantArgs: []string{"--repo", "https://gitlab.com/acme/platform/shop",
				"--source-branch", "ankra/import-gitlab-ci", "--target-branch", "main",
				"--title", "ci: run on Ankra Pipelines, converted from GitLab CI", "--yes"},
			wantURL: "https://gitlab.com/acme/platform/shop/-/merge_requests/12", wantOpened: true, wantHost: "gitlab.com",
			wantProvider: "gitlab", wantText: []string{"Merge request: https://gitlab.com/acme/platform/shop/-/merge_requests/12"}},
		{name: "gitlab with glab targets --base, the branch it built on", format: client.CIFormatGitLabCI, base: "release",
			tools: importTools{remoteURL: "git@gitlab.example.com:acme/shop.git",
				glabOutput: "https://gitlab.example.com/acme/shop/-/merge_requests/3"},
			wantTool: "glab mr create", wantArgs: []string{"--repo", "https://gitlab.example.com/acme/shop", "--target-branch", "release"},
			wantURL: "https://gitlab.example.com/acme/shop/-/merge_requests/3", wantOpened: true, wantHost: "gitlab.example.com",
			wantProvider: "gitlab"},
		{name: "gitlab without glab prints the page GitLab's push printed", format: client.CIFormatGitLabCI,
			tools:    importTools{remoteURL: "git@gitlab.com:acme/shop.git", pushOutput: gitLabPushOutput, installed: []string{}},
			wantURL:  "https://gitlab.com/acme/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci",
			wantHost: "gitlab.com", wantProvider: "gitlab",
			wantText: []string{"glab is not installed, so no merge request was opened. Open the merge request at https://gitlab.com/acme/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci, with the conversion report as its description."}},
		{name: "gitlab without glab builds the page when the push printed none", format: client.CIFormatGitLabCI,
			tools:    importTools{remoteURL: "ssh://git@code-gitlab.corp.example:2222/platform/team/shop.git", installed: []string{}},
			wantURL:  "https://code-gitlab.corp.example/platform/team/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci",
			wantHost: "code-gitlab.corp.example", wantProvider: "gitlab", wantText: []string{"glab is not installed"}},
		{name: "a failing glab is an error that still names the page to open", format: client.CIFormatGitLabCI,
			tools:    importTools{remoteURL: "git@gitlab.com:acme/shop.git", failing: []string{"glab mr create"}},
			wantTool: "glab mr create",
			wantURL:  "https://gitlab.com/acme/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci",
			wantHost: "gitlab.com", wantProvider: "gitlab",
			wantText:  []string{"glab mr create failed (exit status 1: refused by the stub), so no merge request was opened.", "git push origin --delete ankra/import-gitlab-ci"},
			wantError: "glab mr create failed (exit status 1: refused by the stub); the branch ankra/import-gitlab-ci is pushed: open the merge request at https://gitlab.com/acme/shop/-/merge_requests/new"},
		{name: "bitbucket prints the page that opens the pull request", format: client.CIFormatBitbucketPipelines,
			tools:    importTools{remoteURL: "git@bitbucket.org:acme/shop.git"},
			wantURL:  "https://bitbucket.org/acme/shop/pull-requests/new?source=ankra%2Fimport-bitbucket-pipelines&t=1",
			wantHost: "bitbucket.org", wantProvider: "bitbucket_cloud",
			wantText: []string{"Open the pull request at https://bitbucket.org/acme/shop/pull-requests/new?source=ankra%2Fimport-bitbucket-pipelines&t=1"}},
		{name: "another host is told to open it there", format: client.CIFormatCircleCI,
			tools:    importTools{remoteURL: "https://git.example.com/acme/shop.git"},
			wantHost: "git.example.com",
			wantText: []string{"No pull request was opened, because origin is on git.example.com, which the import does not " +
				"recognise as GitHub, GitLab or Bitbucket Cloud (a self-managed GitLab is recognised when its host name contains " +
				"\"gitlab\", when glab is configured for it, or with --provider gitlab): open it on the repository's host, " +
				"with the conversion report as its description."}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, structured := range []bool{false, true} {
				fixture := newImportGitFixture(t, importFormatFiles[tc.format]...)
				if tc.base != "" {
					fixture.git(t, "push", "--quiet", "origin", "main:refs/heads/"+tc.base)
				}
				toolsCase := tc.tools
				tools := stubImportTools(t, &toolsCase)
				arguments := []string{"--directory", fixture.checkout}
				if tc.base != "" {
					arguments = append(arguments, "--base", tc.base)
				}
				if structured {
					arguments = append(arguments, "-o", "json")
				}
				mock := &pipelineImportMock{conversion: importConversion(tc.format)}
				output, _, executeError := runPipelineImportTest(t, mock, arguments...)
				switch {
				case tc.wantError == "" && executeError != nil:
					t.Fatalf("import error = %v", executeError)
				case tc.wantError != "" && (executeError == nil || !strings.Contains(executeError.Error(), tc.wantError)):
					t.Fatalf("import error = %v, want %q", executeError, tc.wantError)
				}
				branch := "ankra/import-" + strings.ReplaceAll(tc.format, "_", "-")
				base := tc.base
				if base == "" {
					base = "main"
				}
				content, onBranch := fixture.originFile(t, "refs/heads/"+branch, ".ankra/pipeline.yaml")
				if !onBranch || content != "kind: Pipeline\n" {
					t.Fatalf("origin's %s holds %q (%v)", branch, content, onBranch)
				}
				if parent := fixture.originRevision(t, "refs/heads/"+branch+"^"); parent != fixture.originRevision(t, "refs/heads/"+base) {
					t.Fatalf("the commit's parent is %s, want origin/%s", parent, base)
				}
				if _, statError := os.Stat(filepath.Join(fixture.checkout, ".ankra")); statError == nil {
					t.Fatal("the checkout's working tree was written to")
				}
				push, pushed := tools.find("git push")
				last := len(push.arguments) - 1
				if !pushed || last < 2 || push.arguments[last-1] != "origin" ||
					!strings.HasSuffix(push.arguments[last], ":refs/heads/"+branch) || strings.HasPrefix(push.arguments[last], "+") ||
					!strings.Contains(push.String(), " --no-follow-tags ") ||
					!strings.Contains(push.String(), " --force-with-lease=refs/heads/"+branch+": ") {
					t.Fatalf("the push must name the commit and the branch in full, send no tag and refuse a branch "+
						"origin already has: %v", push)
				}
				if tc.wantTool != "" {
					call, called := tools.find(tc.wantTool)
					if !called {
						t.Fatalf("%s was not run: %v", tc.wantTool, tools.calls)
					}
					joined := "\x00" + strings.Join(call.arguments, "\x00") + "\x00"
					for index := 0; index+1 < len(tc.wantArgs); index += 2 {
						if !strings.Contains(joined, "\x00"+tc.wantArgs[index]+"\x00"+tc.wantArgs[index+1]+"\x00") {
							t.Errorf("%s lacks %s %s: %q", tc.wantTool, tc.wantArgs[index], tc.wantArgs[index+1], call.arguments)
						}
					}
					if len(tc.wantArgs)%2 == 1 && !strings.Contains(joined, "\x00"+tc.wantArgs[len(tc.wantArgs)-1]+"\x00") {
						t.Errorf("%s lacks %s: %q", tc.wantTool, tc.wantArgs[len(tc.wantArgs)-1], call.arguments)
					}
					if !strings.Contains(joined, "Not carried across") {
						t.Errorf("the review request's description must be the report: %q", call.arguments)
					}
				}
				for _, tool := range []string{"gh", "glab"} {
					if _, called := tools.find(tool + " "); called && !strings.HasPrefix(tc.wantTool, tool+" ") {
						t.Errorf("%s must not run for %s: %v", tool, tc.tools.remoteURL, tools.calls)
					}
				}
				if strings.Contains(output, "report above") {
					t.Errorf("no output may point at a report above it:\n%s", output)
				}
				if tc.wantProvider == "gitlab" && strings.Contains(strings.ToLower(output), "pull request") {
					t.Errorf("GitLab calls it a merge request, but the output says pull request:\n%s", output)
				}
				if !structured {
					for _, expectedText := range tc.wantText {
						if !strings.Contains(output, expectedText) {
							t.Errorf("output lacks %q:\n%s", expectedText, output)
						}
					}
					continue
				}
				decoded := decodeImportResult(t, output)
				if decoded["review_url"] != nil && decoded["review_url"] != tc.wantURL || decoded["review_url"] == nil && tc.wantURL != "" {
					t.Errorf("review_url = %v, want %q", decoded["review_url"], tc.wantURL)
				}
				if decoded["review_opened"] != tc.wantOpened || decoded["pushed"] != true {
					t.Errorf("review_opened = %v, want %v; pushed = %v", decoded["review_opened"], tc.wantOpened, decoded["pushed"])
				}
				if decoded["host"] != tc.wantHost {
					t.Errorf("host = %v, want %q", decoded["host"], tc.wantHost)
				}
				if provider, _ := decoded["provider"].(string); provider != tc.wantProvider {
					t.Errorf("provider = %q, want %q", provider, tc.wantProvider)
				}
				if decoded["format"] != tc.format || decoded["branch"] != branch || decoded["base"] != base ||
					decoded["commit"] != fixture.originRevision(t, "refs/heads/"+branch) {
					t.Errorf("format = %v, branch = %v, base = %v, commit = %v", decoded["format"], decoded["branch"],
						decoded["base"], decoded["commit"])
				}
				if !strings.Contains(fmt.Sprint(decoded["report"]), "Not carried across") {
					t.Errorf("report = %v", decoded["report"])
				}
				if tc.wantError != "" && (decoded["error"] == nil || decoded["undo"] == nil) {
					t.Errorf("a failure part way names the error and the undo: %v, %v", decoded["error"], decoded["undo"])
				}
			}
		})
	}
}

func TestPipelineImportCommitsUnderTheSourcesName(t *testing.T) {
	fixture := newImportGitFixture(t, ".gitlab-ci.yml")
	stubImportTools(t, &importTools{remoteURL: "git@gitlab.com:acme/shop.git"})
	if _, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitLabCI)},
		"--directory", fixture.checkout, "--branch", "ci/ankra"); executeError != nil {
		t.Fatal(executeError)
	}
	if message := runImportTestGit(t, fixture.origin, "log", "-1", "--format=%s", "refs/heads/ci/ankra"); message !=
		"ci: run on Ankra Pipelines, converted from GitLab CI" {
		t.Fatalf("commit message = %q", message)
	}
	changed := runImportTestGit(t, fixture.origin, "diff", "--name-status", "refs/heads/main", "refs/heads/ci/ankra")
	if changed != "A\t.ankra/pipeline.yaml" {
		t.Fatalf("the commit must add the pipeline and nothing else:\n%s", changed)
	}
	if count := runImportTestGit(t, fixture.origin, "rev-list", "--count", "refs/heads/main..refs/heads/ci/ankra"); count != "1" {
		t.Fatalf("the branch must be one commit on main, it is %s", count)
	}
}

func TestPipelineImportRemoveWorkflowsRemovesTheConvertedFilesOfEveryFormat(t *testing.T) {
	for format, files := range importFormatFiles {
		t.Run(format+" in the commit", func(t *testing.T) {
			fixture := newImportGitFixture(t, files...)
			stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
			if _, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(format)},
				"--directory", fixture.checkout, "--remove-workflows"); executeError != nil {
				t.Fatal(executeError)
			}
			branch := "refs/heads/ankra/import-" + strings.ReplaceAll(format, "_", "-")
			changed := runImportTestGit(t, fixture.origin, "diff", "--name-status", "refs/heads/main", branch)
			want := []string{"A\t.ankra/pipeline.yaml"}
			for _, file := range files {
				want = append(want, "D\t"+file)
			}
			if got := strings.Split(changed, "\n"); len(got) != len(want) {
				t.Fatalf("the commit = %v, want %v", got, want)
			}
			for _, line := range want {
				if !strings.Contains(changed, line) {
					t.Fatalf("the commit lacks %q:\n%s", line, changed)
				}
			}
			for _, file := range files {
				if _, statError := os.Stat(filepath.Join(fixture.checkout, filepath.FromSlash(file))); statError != nil {
					t.Fatalf("the checkout's %s must stay: the removal is in the pushed commit only", file)
				}
			}
		})
		t.Run(format+" without a pull request", func(t *testing.T) {
			fixture := newImportGitFixture(t, files...)
			tools := stubImportTools(t, &importTools{})
			if _, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(format)},
				"--directory", fixture.checkout, "--remove-workflows", "--no-pull-request"); executeError != nil {
				t.Fatal(executeError)
			}
			if calls := tools.writingCalls(); len(calls) != 0 {
				t.Fatalf("--no-pull-request makes no commit, push or review request: %v", calls)
			}
			for _, file := range files {
				if _, statError := os.Stat(filepath.Join(fixture.checkout, filepath.FromSlash(file))); statError == nil {
					t.Fatalf("--remove-workflows left %s in place", file)
				}
			}
			if _, statError := os.Stat(filepath.Join(fixture.checkout, "README.md")); statError != nil {
				t.Fatal("--remove-workflows removed a file it did not convert")
			}
		})
	}
}

func TestPipelineImportRemoveWorkflowsWithoutAPullRequestKeepsUncommittedWork(t *testing.T) {
	cases := []struct {
		name      string
		prepare   func(t *testing.T, fixture *importGitFixture) string
		wantError string
	}{
		{name: "an edited workflow", prepare: func(t *testing.T, fixture *importGitFixture) string {
			if writeError := os.WriteFile(filepath.Join(fixture.checkout, ".github", "workflows", "ci.yml"), []byte("edited\n"), 0o644); writeError != nil {
				t.Fatal(writeError)
			}
			return fixture.checkout
		}, wantError: ".github/workflows/ci.yml has changes that are not committed"},
		{name: "a workflow never committed", prepare: func(t *testing.T, fixture *importGitFixture) string {
			writeImportFiles(t, fixture.checkout, ".github/workflows/new.yml")
			return fixture.checkout
		}, wantError: ".github/workflows/new.yml is not committed"},
		{name: "a directory git does not track", prepare: func(t *testing.T, _ *importGitFixture) string {
			return repositoryWithFiles(t, ".github/workflows/ci.yml")
		}, wantError: "is not a git checkout with a commit"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
			directory := tc.prepare(t, fixture)
			stubImportTools(t, &importTools{})
			var before []string
			for _, name := range []string{"ci.yml", "new.yml"} {
				content, _ := os.ReadFile(filepath.Join(directory, ".github", "workflows", name))
				before = append(before, string(content))
			}
			_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
				"--directory", directory, "--remove-workflows", "--no-pull-request")
			if executeError == nil || !strings.Contains(executeError.Error(), tc.wantError) || exitCodeFor(executeError) != exitBlocked {
				t.Fatalf("error = %v (exit %d), want %q and exit %d", executeError, exitCodeFor(executeError), tc.wantError, exitBlocked)
			}
			for index, name := range []string{"ci.yml", "new.yml"} {
				content, _ := os.ReadFile(filepath.Join(directory, ".github", "workflows", name))
				if string(content) != before[index] {
					t.Fatalf("%s was changed or removed", name)
				}
			}
			if _, statError := os.Stat(filepath.Join(directory, ".ankra")); statError == nil {
				t.Fatal("a refusal must write nothing")
			}
		})
	}
}

// The import builds its commit off origin's base branch and never touches
// the checkout: not its HEAD, branch, index or working tree, and nothing but
// its own commit is pushed.
func TestPipelineImportLeavesTheCheckoutAlone(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(t *testing.T, fixture *importGitFixture)
	}{
		{name: "a dirty tree, a staged change and an unpushed commit on a feature branch", prepare: func(t *testing.T, fixture *importGitFixture) {
			fixture.git(t, "switch", "--quiet", "-c", "feature")
			writeImportFiles(t, fixture.checkout, "unpushed.txt")
			fixture.git(t, "add", "unpushed.txt")
			fixture.git(t, "commit", "--quiet", "-m", "unpushed work")
			if writeError := os.WriteFile(filepath.Join(fixture.checkout, "README.md"), []byte("edited\n"), 0o644); writeError != nil {
				t.Fatal(writeError)
			}
			writeImportFiles(t, fixture.checkout, "staged.txt", "untracked.txt")
			fixture.git(t, "add", "staged.txt")
		}},
		{name: "a detached HEAD", prepare: func(t *testing.T, fixture *importGitFixture) {
			writeImportFiles(t, fixture.checkout, "local.txt")
			fixture.git(t, "add", "local.txt")
			fixture.git(t, "commit", "--quiet", "-m", "local")
			fixture.git(t, "switch", "--quiet", "--detach")
		}},
		{name: "a local branch named like the import's", prepare: func(t *testing.T, fixture *importGitFixture) {
			writeImportFiles(t, fixture.checkout, "local.txt")
			fixture.git(t, "add", "local.txt")
			fixture.git(t, "commit", "--quiet", "-m", "local")
			fixture.git(t, "branch", "ankra/import-github-actions")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
			tc.prepare(t, fixture)
			localHead := fixture.git(t, "rev-parse", "HEAD")
			before := fixture.state(t)
			originMain := fixture.originRevision(t, "refs/heads/main")
			stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
			if _, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
				"--directory", fixture.checkout, "--remove-workflows"); executeError != nil {
				t.Fatal(executeError)
			}
			if after := fixture.state(t); after != before {
				t.Fatalf("the checkout changed:\n%s\nwas\n%s", after, before)
			}
			if fixture.originRevision(t, "refs/heads/main") != originMain {
				t.Fatal("origin's main moved")
			}
			if branches := fixture.originRefs(t); branches != "refs/heads/ankra/import-github-actions\nrefs/heads/main" {
				t.Fatalf("origin's branches = %s, want main and the import's only", branches)
			}
			if parent := fixture.originRevision(t, "refs/heads/ankra/import-github-actions^"); parent != originMain {
				t.Fatalf("the import's commit sits on %s, want origin's main %s", parent, originMain)
			}
			if localHead != originMain {
				command := exec.Command("git", "cat-file", "-e", localHead+"^{commit}")
				command.Dir = fixture.origin
				if command.Run() == nil {
					t.Fatal("a local commit reached origin")
				}
			}
		})
	}
}

func TestPipelineImportConvertsTheBaseBranchsFiles(t *testing.T) {
	fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
	if writeError := os.WriteFile(filepath.Join(fixture.checkout, ".github", "workflows", "ci.yml"), []byte("edited locally\n"), 0o644); writeError != nil {
		t.Fatal(writeError)
	}
	writeImportFiles(t, fixture.checkout, ".github/workflows/local.yml")
	for _, arguments := range [][]string{{"--dry-run"}, {}, {"-o", "json", "--branch", "ankra/second"}} {
		stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
		mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)}
		output, _, executeError := runPipelineImportTest(t, mock, append([]string{"--directory", fixture.checkout}, arguments...)...)
		if executeError != nil {
			t.Fatalf("%v: %v", arguments, executeError)
		}
		if len(mock.request.Files) != 1 || mock.request.Files[0].Path != ".github/workflows/ci.yml" ||
			mock.request.Files[0].Content != "# .github/workflows/ci.yml\n" {
			t.Fatalf("%v: the import must convert origin/main's files, it sent %+v", arguments, mock.request.Files)
		}
		const differences = "This checkout's GitHub Actions files differ from origin/main's (.github/workflows/ci.yml, " +
			".github/workflows/local.yml): the pull request converts origin/main's"
		if len(arguments) > 0 && arguments[0] == "-o" {
			decoded := decodeImportResult(t, output)
			if fmt.Sprint(decoded["local_differences"]) != "[.github/workflows/ci.yml .github/workflows/local.yml]" ||
				!strings.Contains(fmt.Sprint(decoded["source_note"]), differences) {
				t.Fatalf("local_differences = %v, source_note = %v", decoded["local_differences"], decoded["source_note"])
			}
		} else if !strings.Contains(output, differences) {
			t.Fatalf("%v: output lacks the local differences:\n%s", arguments, output)
		}
	}
	t.Run("a configuration that is only local is named", func(t *testing.T) {
		fixture := newImportGitFixture(t)
		writeImportFiles(t, fixture.checkout, ".gitlab-ci.yml")
		stubImportTools(t, &importTools{remoteURL: "git@gitlab.com:acme/shop.git"})
		mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitLabCI)}
		_, _, executeError := runPipelineImportTest(t, mock, "--directory", fixture.checkout)
		if executeError == nil || exitCodeFor(executeError) != exitNotFound ||
			!strings.Contains(executeError.Error(), "found no CI configuration to convert on origin/main") ||
			!strings.Contains(executeError.Error(), "this checkout has .gitlab-ci.yml, which origin/main does not") || mock.convertCalls != 0 {
			t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
		}
	})
}

func TestPipelineImportRefusesBranchesItWouldNotPushSafely(t *testing.T) {
	cases := []struct {
		name      string
		arguments []string
		prepare   func(t *testing.T, fixture *importGitFixture)
		wantExit  int
		wantError string
		converts  bool
	}{
		{name: "a branch starting with + would force", arguments: []string{"--branch", "+main"}, wantExit: exitUsage,
			wantError: `--branch "+main" is refused: a branch the import pushes or builds on may not start with "+"`},
		{name: "a branch starting with - would be an option", arguments: []string{"--branch", "-f"}, wantExit: exitUsage,
			wantError: `--branch "-f" is refused`},
		{name: "a branch name git refuses", arguments: []string{"--branch", "bad..name"}, wantExit: exitUsage,
			wantError: `--branch "bad..name" is not a branch name git accepts`},
		{name: "a base starting with +", arguments: []string{"--base", "+main"}, wantExit: exitUsage,
			wantError: `--base "+main" is refused`},
		{name: "a branch origin already has", converts: true, wantExit: exitBlocked,
			prepare: func(t *testing.T, fixture *importGitFixture) {
				fixture.git(t, "push", "--quiet", "origin", "main:refs/heads/ankra/import-github-actions")
			},
			wantError: "origin already has a branch ankra/import-github-actions; name another with --branch"},
		{name: "a pipeline origin's base already commits", converts: true, wantExit: exitBlocked,
			prepare: func(t *testing.T, fixture *importGitFixture) {
				writeImportFiles(t, fixture.checkout, ".ankra/pipeline.yaml")
				fixture.git(t, "add", ".ankra/pipeline.yaml")
				fixture.git(t, "commit", "--quiet", "-m", "pipeline")
				fixture.git(t, "push", "--quiet", "origin", "main")
			},
			wantError: "origin/main already has a .ankra/pipeline.yaml; pass --force to replace it in the pull request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
			if tc.prepare != nil {
				tc.prepare(t, fixture)
			}
			branchesBefore := fixture.originRefs(t)
			tools := stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
			mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions),
				repositories: []client.PipelineRepository{{ID: "r1", Provider: "github", Owner: "acme", Name: "shop"}}}
			_, _, executeError := runPipelineImportTest(t, mock, append([]string{"--directory", fixture.checkout}, tc.arguments...)...)
			if executeError == nil || !strings.Contains(executeError.Error(), tc.wantError) || exitCodeFor(executeError) != tc.wantExit {
				t.Fatalf("error = %v (exit %d), want %q (exit %d)", executeError, exitCodeFor(executeError), tc.wantError, tc.wantExit)
			}
			if (mock.convertCalls == 1) != tc.converts {
				t.Errorf("convert calls = %d", mock.convertCalls)
			}
			if mock.platformCalls() != 0 {
				t.Errorf("a refusal records nothing: %d platform calls", mock.platformCalls())
			}
			if _, pushed := tools.find("git push"); pushed || fixture.originRefs(t) != branchesBefore {
				t.Fatalf("a refusal pushes nothing: %v", fixture.originRefs(t))
			}
		})
	}
}

func TestPipelineImportFindsTheDefaultBranch(t *testing.T) {
	gitHubOwner := "acme"
	credentials := []client.Credential{{Name: "gh-acme", Provider: "github", AccountLogin: &gitHubOwner}}
	t.Run("origin names its HEAD when origin/HEAD is not set", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		runImportTestGit(t, fixture.origin, "symbolic-ref", "HEAD", "refs/heads/trunk")
		fixture.git(t, "push", "--quiet", "origin", "main:refs/heads/trunk")
		fixture.git(t, "remote", "set-head", "origin", "--delete")
		stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
		mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions), credentials: credentials}
		if _, _, executeError := runPipelineImportTest(t, mock, "--directory", fixture.checkout); executeError != nil {
			t.Fatal(executeError)
		}
		if len(mock.connectRequests) != 1 || mock.connectRequests[0].DefaultBranch != "trunk" {
			t.Fatalf("connect = %+v, want origin's default branch trunk", mock.connectRequests)
		}
		if fixture.originRevision(t, "refs/heads/ankra/import-github-actions^") != fixture.originRevision(t, "refs/heads/trunk") {
			t.Fatal("the pull request must be built on trunk")
		}
	})
	t.Run("unknown everywhere asks for --base", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		runImportTestGit(t, fixture.origin, "symbolic-ref", "HEAD", "refs/heads/nothing")
		fixture.git(t, "remote", "set-head", "origin", "--delete")
		stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
		mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions), credentials: credentials}
		_, _, executeError := runPipelineImportTest(t, mock, "--directory", fixture.checkout)
		if executeError == nil || exitCodeFor(executeError) != exitUsage || !strings.Contains(executeError.Error(), "--base") ||
			mock.convertCalls != 0 {
			t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
		}
		output, _, executeError := runPipelineImportTest(t, mock, "--directory", fixture.checkout, "--base", "main", "-o", "json")
		if executeError != nil {
			t.Fatal(executeError)
		}
		decoded := decodeImportResult(t, output)
		if len(mock.connectRequests) != 0 || mock.credentialsCalls != 0 || decoded["base"] != "main" ||
			decoded["pipelines_connection"] != pipelinesNotConnected {
			t.Fatalf("--base is the pull request's base only, never the default branch to connect with: connects %+v, %v",
				mock.connectRequests, decoded)
		}
		if steps := fmt.Sprint(decoded["next_steps"]); !strings.Contains(steps, "origin's default branch could not be read, so the import did not connect it; "+
			"connect it: ankra pipeline repositories connect --provider github --owner acme --name shop --credential <org-git-credential> --default-branch <default-branch>") {
			t.Fatalf("next steps = %s", steps)
		}
	})
}

func TestPipelineImportNextSteps(t *testing.T) {
	secretNote := client.CIConversionNote{Source: ".github/workflows/ci.yml",
		Message: `workflow secret NPM_TOKEN is read from the organisation variable "NPM_TOKEN" and delivered to the stages that used it as $NPM_TOKEN; create that variable before the first run, or the run refuses the step naming it`}
	isWorkspacesOnly := true
	cases := []struct {
		name           string
		format         string
		remoteURL      string
		repositories   []client.PipelineRepository
		listError      error
		noPullRequest  bool
		notes          []client.CIConversionNote
		wantConnection string
		wantSteps      []string
		refusedSteps   []string
		wantListFilter string
	}{
		{name: "connected", format: client.CIFormatGitHubActions, remoteURL: "git@github.com:Acme/Shop.git",
			repositories:   []client.PipelineRepository{{ID: "r1", Provider: "github", Owner: "acme", Name: "shop"}},
			wantConnection: pipelinesConnected, wantListFilter: "github",
			wantSteps:    []string{"Acme/Shop is connected to Ankra Pipelines", "Make the 'Ankra pipeline' check the required one in branch protection, in place of the GitHub Actions checks."},
			refusedSteps: []string{"repositories connect", "webhook"}},
		{name: "connected for workspaces only", format: client.CIFormatGitHubActions, remoteURL: "git@github.com:acme/shop.git",
			repositories:   []client.PipelineRepository{{ID: "r1", Provider: "github", Owner: "acme", Name: "shop", WorkspacesOnly: &isWorkspacesOnly}},
			wantConnection: pipelinesConnected,
			wantSteps:      []string{"ankra pipeline repositories set-mode r1 pipelines"}},
		{name: "not connected on GitLab names the connect command and the webhook", format: client.CIFormatGitLabCI,
			remoteURL:      "git@gitlab.com:acme/shop.git",
			repositories:   []client.PipelineRepository{{ID: "r9", Provider: "gitlab", Owner: "acme", Name: "other"}},
			wantConnection: pipelinesNotConnected, wantListFilter: "gitlab",
			wantSteps: []string{
				"acme/shop is not connected to Ankra Pipelines and no Git credential of this organisation matches it; add one, then connect it: ankra pipeline repositories connect --provider gitlab --owner acme --name shop --credential <org-git-credential> --default-branch main",
				"https://docs.ankra.ai/integrations/gitlab",
				".gitlab-ci.yml is removed",
			}},
		{name: "a GitLab subgroup's project cannot be connected yet", format: client.CIFormatGitLabCI,
			remoteURL: "git@gitlab.com:acme/platform/shop.git", wantConnection: pipelinesNotConnected,
			wantSteps: []string{"acme/platform/shop is in a GitLab subgroup, and Ankra Pipelines cannot connect a subgroup's projects yet, " +
				"so the merge request gets no Ankra run."},
			refusedSteps: []string{"repositories connect", "webhook"}},
		{name: "not connected on Bitbucket uses the flag's spelling", format: client.CIFormatBitbucketPipelines,
			remoteURL: "https://bitbucket.org/acme/shop.git", wantConnection: pipelinesNotConnected, wantListFilter: "bitbucket_cloud",
			wantSteps:    []string{"ankra pipeline repositories connect --provider bitbucket --owner acme --name shop"},
			refusedSteps: []string{"webhook"}},
		{name: "a failed lookup never says not connected", format: client.CIFormatGitLabCI, remoteURL: "git@gitlab.com:acme/shop.git",
			listError: errors.New("connection reset"), wantConnection: pipelinesUnknown,
			wantSteps:    []string{"Could not tell whether acme/shop is connected to Ankra Pipelines (connection reset)", "webhook"},
			refusedSteps: []string{"not connected", "repositories connect"}},
		{name: "another host cannot be told", format: client.CIFormatCircleCI, remoteURL: "https://git.example.com/acme/shop.git",
			wantConnection: pipelinesUnknown,
			wantSteps: []string{"Could not tell whether this repository is connected to Ankra Pipelines (origin is on git.example.com, " +
				"which the import does not recognise"},
			refusedSteps: []string{"not connected"}},
		{name: "no origin without a pull request cannot be told", format: client.CIFormatGitHubActions, noPullRequest: true,
			wantConnection: pipelinesUnknown,
			wantSteps:      []string{"Could not tell whether this repository is connected to Ankra Pipelines (there is no origin remote URL"}},
		{name: "the organisation variables the secrets are read from", format: client.CIFormatGitHubActions,
			remoteURL: "git@github.com:acme/shop.git", notes: []client.CIConversionNote{secretNote, secretNote},
			wantConnection: pipelinesNotConnected,
			wantSteps:      []string{"Create the organisation variables the pipeline reads secrets from before its first run: NPM_TOKEN (ankra org variables set"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var directory string
			if tc.noPullRequest {
				directory = repositoryWithFiles(t, importFormatFiles[tc.format]...)
			} else {
				directory = newImportGitFixture(t, importFormatFiles[tc.format]...).checkout
			}
			stubImportTools(t, &importTools{remoteURL: tc.remoteURL})
			conversion := importConversion(tc.format)
			if tc.notes != nil {
				conversion.Notes = tc.notes
			}
			mock := &pipelineImportMock{conversion: conversion, repositories: tc.repositories, listError: tc.listError}
			arguments := []string{"--directory", directory, "-o", "json"}
			if tc.noPullRequest {
				arguments = append(arguments, "--no-pull-request")
			}
			output, _, executeError := runPipelineImportTest(t, mock, arguments...)
			if executeError != nil {
				t.Fatalf("import error = %v", executeError)
			}
			decoded := decodeImportResult(t, output)
			if decoded["pipelines_connection"] != tc.wantConnection {
				t.Errorf("pipelines_connection = %v, want %s", decoded["pipelines_connection"], tc.wantConnection)
			}
			stepList, _ := decoded["next_steps"].([]any)
			var steps []string
			for _, step := range stepList {
				steps = append(steps, step.(string))
				if strings.Contains(step.(string), "\n") {
					t.Errorf("a next step is one line: %q", step)
				}
			}
			joined := strings.Join(steps, "\n")
			for _, want := range tc.wantSteps {
				if !strings.Contains(joined, want) {
					t.Errorf("next steps lack %q:\n%s", want, joined)
				}
			}
			for _, refused := range tc.refusedSteps {
				if strings.Contains(joined, refused) {
					t.Errorf("next steps must not say %q:\n%s", refused, joined)
				}
			}
			if strings.Count(joined, "NPM_TOKEN") > 1 {
				t.Errorf("a variable is named once:\n%s", joined)
			}
			if tc.wantListFilter != "" && (len(mock.listOptions) == 0 || mock.listOptions[0].Provider != tc.wantListFilter) {
				t.Errorf("the lookup must filter on %s: %+v", tc.wantListFilter, mock.listOptions)
			}
		})
	}
}

func TestPipelineImportGetsThePullRequestARun(t *testing.T) {
	protectedHash := "9f2c" + strings.Repeat("0", 60)
	emptyHash := emptyProtectedHash
	gitHubOwner := "Acme"
	otherOwner := "someone-else"
	applicationID := "app-1"
	isWorkspacesOnly := true
	gitLabCom := "https://gitlab.com"
	gitLabSelf := "https://gitlab.acme.io"
	connected := []client.PipelineRepository{{ID: "r1", Provider: "github", Owner: "acme", Name: "shop"}}
	gitLabConnected := []client.PipelineRepository{{ID: "g1", Provider: "gitlab", Owner: "acme", Name: "shop", CredentialName: "gl-token"}}
	gitLabComCredential := []client.Credential{{Name: "gl-token", Provider: "gitlab", GitLabURL: &gitLabCom}}
	const protectedYAML = "kind: Pipeline\nsecrets: [NPM_TOKEN]\nstages:\n  - name: test\n    run: make test\n    services:\n      - image: postgres:16\n"
	cases := []struct {
		name            string
		format          string
		remoteURL       string
		pipelineYAML    string
		preexisting     bool
		arguments       []string
		mock            pipelineImportMock
		wantError       string
		wantConnect     *client.ConnectPipelineRepositoryRequest
		wantPutTo       string
		wantApproved    []string
		wantJSON        map[string]any
		wantSteps       []string
		refusedSteps    []string
		wantGetCalls    int
		wantCredentials int
		wantNoReview    bool
	}{
		{name: "connected with no definition records the pipeline after the push, before the pull request",
			mock: pipelineImportMock{repositories: connected}, wantPutTo: "r1", wantGetCalls: 1,
			wantJSON: map[string]any{"repository_id": "r1", "connected_now": false, "definition_recorded": true,
				"definition_id": "def-1", "needs_approval": false, "approved": false, "pushed": true},
			wantSteps: []string{"acme/shop is connected to Ankra Pipelines (repository r1).",
				"Recorded the pipeline as the repository's definition, so the pull request gets its run now; watch it with: ankra pipeline list --repository r1",
				"Until the pull request merges, a push to a branch with no .ankra/pipeline.yaml is planned from the recorded definition too; " +
					"if the pull request is closed unmerged, stop it with 'ankra pipeline repositories disconnect r1', which stops every run of the repository (no command removes a recorded definition; " +
					"disconnect refuses while a run of the repository is queued or running: cancel it first with 'ankra pipeline cancel <run-id> --repository r1'",
				"Merging the pull request makes the committed .ankra/pipeline.yaml the definition of record."},
			refusedSteps: []string{"needs approval", "repositories connect"}},
		{name: "a generated definition is replaced, and its undo puts one back",
			mock: pipelineImportMock{repositories: connected,
				currentDefinition: &client.PipelineDefinition{Source: "generated", SpecYAML: "kind: Pipeline\nstages: []\n"}},
			wantPutTo: "r1", wantGetCalls: 1, wantJSON: map[string]any{"definition_recorded": true},
			wantSteps: []string{"if the pull request is closed unmerged, put back the definition Ankra generated before, kept in "}},
		{name: "a generated definition the platform does not return is not replaced",
			mock: pipelineImportMock{repositories: connected,
				currentDefinition: &client.PipelineDefinition{Source: "generated"}},
			wantGetCalls: 1, wantJSON: map[string]any{"definition_recorded": false},
			wantSteps: []string{"Did not record the pipeline as acme/shop's definition: it would replace the one Ankra generated, " +
				"and this Ankra platform did not return the generated definition's YAML to keep a copy of, so there would be nothing to put back"}},
		{name: "a committed definition is never replaced",
			mock: pipelineImportMock{repositories: connected,
				currentDefinition: &client.PipelineDefinition{Source: "repository"}},
			wantGetCalls: 1, wantJSON: map[string]any{"definition_recorded": false, "repository_id": "r1"},
			wantSteps:    []string{"Did not record the pipeline as acme/shop's definition: its definition comes from its committed .ankra/pipeline.yaml, which the import never replaces; merging the pull request makes the converted file the definition."},
			refusedSteps: []string{"Recorded the pipeline", "pipeline list --repository"}},
		{name: "a pipeline the base branch commits, replaced with --force, is not recorded",
			preexisting: true, arguments: []string{"--force"}, mock: pipelineImportMock{repositories: connected},
			wantJSON:     map[string]any{"definition_recorded": false},
			wantSteps:    []string{"origin/main already commits a .ankra/pipeline.yaml, which the import never replaces on Ankra Pipelines"},
			refusedSteps: []string{"Recorded the pipeline"}},
		{name: "an application's repository keeps the application's pipeline",
			mock: pipelineImportMock{repositories: []client.PipelineRepository{{ID: "r1", Provider: "github", Owner: "acme",
				Name: "shop", ApplicationID: &applicationID}}},
			wantJSON:  map[string]any{"definition_recorded": false},
			wantSteps: []string{"the repository belongs to an application"}},
		{name: "a repository the listing shows plain but that is an application's when read again is not recorded",
			mock: pipelineImportMock{repositories: connected, repositoriesByID: map[string]client.PipelineRepository{
				"r1": {ID: "r1", Provider: "github", Owner: "acme", Name: "shop", ApplicationID: &applicationID}}},
			wantJSON:  map[string]any{"definition_recorded": false},
			wantSteps: []string{"the repository belongs to an application"}},
		{name: "a repository connected for workspaces only records nothing",
			mock: pipelineImportMock{repositories: []client.PipelineRepository{{ID: "r1", Provider: "github", Owner: "acme",
				Name: "shop", WorkspacesOnly: &isWorkspacesOnly}}},
			wantJSON:     map[string]any{"definition_recorded": false, "pipelines_connection": "connected"},
			wantSteps:    []string{"ankra pipeline repositories set-mode r1 pipelines"},
			refusedSteps: []string{"Recorded the pipeline"}},
		{name: "a failed record is said, and the import still opens the pull request",
			mock:      pipelineImportMock{repositories: connected, putError: errors.New("the pipeline cannot be planned")},
			wantPutTo: "r1", wantGetCalls: 1, wantJSON: map[string]any{"definition_recorded": false, "review_opened": true},
			wantSteps: []string{"Recording the pipeline as acme/shop's definition failed (the pipeline cannot be planned), so the pull request may get no run before it merges."}},
		{name: "not connected and exactly one GitHub credential of the owner connects it",
			remoteURL: "git@github.com:Acme/shop.git",
			mock: pipelineImportMock{credentials: []client.Credential{
				{Name: "gh-acme", Provider: "github", AccountLogin: &gitHubOwner},
				{Name: "gh-other", Provider: "github", AccountLogin: &otherOwner},
				{Name: "gl", Provider: "gitlab"},
			}},
			wantCredentials: 1,
			wantConnect: &client.ConnectPipelineRepositoryRequest{Provider: "github", Owner: "Acme", Name: "shop",
				CredentialName: "gh-acme", DefaultBranch: "main"},
			wantPutTo: "new-repo", wantGetCalls: 1,
			wantJSON: map[string]any{"pipelines_connection": "connected", "connected_now": true, "repository_id": "new-repo",
				"definition_recorded": true},
			wantSteps: []string{"Connected Acme/shop to Ankra Pipelines with the credential gh-acme (repository new-repo).",
				"watch it with: ankra pipeline list --repository new-repo",
				"if the pull request is closed unmerged, disconnect the repository the import connected: ankra pipeline repositories disconnect new-repo " +
					"(disconnect refuses while a run of the repository is queued or running"}},
		{name: "two credentials of the owner leave the connect to a person",
			mock: pipelineImportMock{credentials: []client.Credential{
				{Name: "gh-a", Provider: "github", AccountLogin: &gitHubOwner},
				{Name: "gh-b", Provider: "github", AccountLogin: &gitHubOwner},
			}},
			wantCredentials: 1,
			wantJSON:        map[string]any{"pipelines_connection": "not_connected", "definition_recorded": false},
			wantSteps: []string{"acme/shop is not connected to Ankra Pipelines and 2 credentials match it (gh-a, gh-b); connect it with the one to use: " +
				"ankra pipeline repositories connect --provider github --owner acme --name shop --credential <org-git-credential> --default-branch main"},
			refusedSteps: []string{"Recorded the pipeline", "pipeline list --repository"}},
		{name: "a GitHub credential of another account does not match",
			mock:            pipelineImportMock{credentials: []client.Credential{{Name: "gh-other", Provider: "github", AccountLogin: &otherOwner}}},
			wantCredentials: 1,
			wantJSON:        map[string]any{"pipelines_connection": "not_connected"},
			wantSteps:       []string{"no Git credential of this organisation matches it; add one, then connect it: ankra pipeline repositories connect --provider github"}},
		{name: "GitLab connects with the one GitLab credential for the remote's host",
			format: client.CIFormatGitLabCI, remoteURL: "git@gitlab.com:acme/shop.git",
			mock: pipelineImportMock{credentials: []client.Credential{{Name: "gl-token", Provider: "gitlab", GitLabURL: &gitLabCom},
				{Name: "gl-self", Provider: "gitlab", GitLabURL: &gitLabSelf}}},
			wantCredentials: 1,
			wantConnect: &client.ConnectPipelineRepositoryRequest{Provider: "gitlab", Owner: "acme", Name: "shop",
				CredentialName: "gl-token", DefaultBranch: "main"},
			wantPutTo: "new-repo", wantGetCalls: 1,
			wantSteps: []string{"Connected acme/shop to Ankra Pipelines with the credential gl-token",
				"The GitLab project needs the Ankra webhook",
				"Recorded the pipeline as the repository's definition, so the merge request gets its run now",
				"GitLab runs are planned from the recorded definition, not the branch's own file, so from now on a push to any branch is planned from the converted pipeline; " +
					"if the merge request is closed unmerged, disconnect the repository the import connected: ankra pipeline repositories disconnect new-repo (",
				"Merging the merge request makes the committed .ankra/pipeline.yaml the definition of record."},
			refusedSteps: []string{"pull request", "Pull request"}},
		{name: "a self-managed GitLab connects with the credential for its host",
			format: client.CIFormatGitLabCI, remoteURL: "git@gitlab.acme.io:acme/shop.git",
			mock: pipelineImportMock{credentials: []client.Credential{{Name: "gl-token", Provider: "gitlab", GitLabURL: &gitLabCom},
				{Name: "gl-self", Provider: "gitlab", GitLabURL: &gitLabSelf}}},
			wantCredentials: 1,
			wantConnect: &client.ConnectPipelineRepositoryRequest{Provider: "gitlab", Owner: "acme", Name: "shop",
				CredentialName: "gl-self", DefaultBranch: "main"},
			wantPutTo: "new-repo", wantGetCalls: 1},
		{name: "GitLab credentials that do not say their host connect nothing",
			format: client.CIFormatGitLabCI, remoteURL: "git@gitlab.com:acme/shop.git",
			mock:            pipelineImportMock{credentials: []client.Credential{{Name: "gl-token", Provider: "gitlab"}}},
			wantCredentials: 1,
			wantJSON:        map[string]any{"pipelines_connection": "not_connected", "definition_recorded": false},
			wantSteps: []string{"acme/shop is not connected to Ankra Pipelines, and this Ankra platform does not say which GitLab host each " +
				"GitLab credential is for, so the import does not choose one; connect it: ankra pipeline repositories connect --provider gitlab"}},
		{name: "a connected GitLab repository whose credential does not say its host records nothing",
			format: client.CIFormatGitLabCI, remoteURL: "git@gitlab.com:acme/shop.git",
			mock:            pipelineImportMock{repositories: gitLabConnected, credentials: []client.Credential{{Name: "gl-token", Provider: "gitlab"}}},
			wantCredentials: 1,
			wantJSON:        map[string]any{"pipelines_connection": "unknown", "definition_recorded": false},
			wantSteps: []string{"acme/shop matches the connected repository g1, but this Ankra platform does not say which GitLab host its credential " +
				"gl-token is for, so the import cannot tell it is this project on gitlab.com and records nothing"}},
		{name: "a connected GitLab repository on another host records nothing",
			format: client.CIFormatGitLabCI, remoteURL: "git@gitlab.acme.io:acme/shop.git",
			mock:            pipelineImportMock{repositories: gitLabConnected, credentials: gitLabComCredential},
			wantCredentials: 1,
			wantJSON:        map[string]any{"pipelines_connection": "unknown", "definition_recorded": false},
			wantSteps: []string{"acme/shop is on gitlab.acme.io, and the connected repository g1 with that path uses a credential for gitlab.com, " +
				"so the import records nothing for it"}},
		{name: "GitLab's notes say merge request",
			format: client.CIFormatGitLabCI, remoteURL: "git@gitlab.com:acme/shop.git",
			mock: pipelineImportMock{repositories: gitLabConnected, credentials: gitLabComCredential,
				currentDefinition: &client.PipelineDefinition{Source: "repository"}},
			wantGetCalls: 1, wantCredentials: 1,
			wantSteps:    []string{"which the import never replaces; merging the merge request makes the converted file the definition."},
			refusedSteps: []string{"pull request", "Pull request"}},
		{name: "GitLab's approval lines say merge request, and no merge request opens when --approve cannot approve",
			format: client.CIFormatGitLabCI, remoteURL: "git@gitlab.com:acme/shop.git",
			pipelineYAML: protectedYAML, arguments: []string{"--approve"},
			mock: pipelineImportMock{repositories: gitLabConnected, credentials: gitLabComCredential,
				stored: &client.PipelineDefinition{Source: "generated", ProtectedHash: &protectedHash}},
			wantPutTo: "g1", wantGetCalls: 1, wantCredentials: 1, wantNoReview: true,
			wantError: "this Ankra platform does not name the definition it stored, so no merge request was opened: open it at " +
				"https://gitlab.com/acme/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci, and approve " +
				"the definition its run names with 'ankra pipeline definitions approve <definition-id>'",
			wantSteps: []string{"with 'ankra pipeline definitions approve <definition-id>', the id the merge request's run names.",
				"so the merge request gets its run once it is opened"},
			refusedSteps: []string{"pull request", "Pull request"}},
		{name: "Bitbucket matches the one Bitbucket Cloud credential by provider",
			format: client.CIFormatBitbucketPipelines, remoteURL: "git@bitbucket.org:acme/shop.git",
			mock: pipelineImportMock{credentials: []client.Credential{{Name: "bb-a", Provider: "bitbucket_cloud"},
				{Name: "gh", Provider: "github", AccountLogin: &gitHubOwner}}},
			wantCredentials: 1,
			wantConnect: &client.ConnectPipelineRepositoryRequest{Provider: "bitbucket_cloud", Owner: "acme", Name: "shop",
				CredentialName: "bb-a", DefaultBranch: "main"},
			wantPutTo: "new-repo", wantGetCalls: 1,
			wantSteps: []string{"Bitbucket runs are planned from the recorded definition, not the branch's own file"}},
		{name: "a repository connected meanwhile is read again and used",
			mock: pipelineImportMock{credentials: []client.Credential{{Name: "gh-acme", Provider: "github", AccountLogin: &gitHubOwner}},
				connectError:     &client.PipelineRepositoryAlreadyConnectedError{Detail: "already connected", RepositoryID: "r7"},
				repositoriesByID: map[string]client.PipelineRepository{"r7": {ID: "r7", Provider: "github", Owner: "acme", Name: "shop"}}},
			wantCredentials: 1, wantConnect: &client.ConnectPipelineRepositoryRequest{Provider: "github", Owner: "acme",
				Name: "shop", CredentialName: "gh-acme", DefaultBranch: "main"},
			wantPutTo: "r7", wantGetCalls: 1, wantJSON: map[string]any{"repository_id": "r7", "connected_now": false}},
		{name: "a repository connected meanwhile that is an application's is not recorded",
			mock: pipelineImportMock{credentials: []client.Credential{{Name: "gh-acme", Provider: "github", AccountLogin: &gitHubOwner}},
				connectError: &client.PipelineRepositoryAlreadyConnectedError{Detail: "already connected", RepositoryID: "r7"},
				repositoriesByID: map[string]client.PipelineRepository{"r7": {ID: "r7", Provider: "github", Owner: "acme", Name: "shop",
					ApplicationID: &applicationID}}},
			wantCredentials: 1, wantConnect: &client.ConnectPipelineRepositoryRequest{Provider: "github", Owner: "acme",
				Name: "shop", CredentialName: "gh-acme", DefaultBranch: "main"},
			wantJSON:  map[string]any{"repository_id": "r7", "connected_now": false, "definition_recorded": false},
			wantSteps: []string{"the repository belongs to an application"}},
		{name: "a failed connect names the command", mock: pipelineImportMock{
			credentials:  []client.Credential{{Name: "gh-acme", Provider: "github", AccountLogin: &gitHubOwner}},
			connectError: errors.New("the credential cannot read acme/shop")},
			wantCredentials: 1, wantConnect: &client.ConnectPipelineRepositoryRequest{Provider: "github", Owner: "acme",
				Name: "shop", CredentialName: "gh-acme", DefaultBranch: "main"},
			wantJSON: map[string]any{"pipelines_connection": "not_connected", "definition_recorded": false},
			wantSteps: []string{"Connecting acme/shop to Ankra Pipelines with the credential gh-acme failed (the credential cannot read acme/shop); " +
				"connect it: ankra pipeline repositories connect"}},
		{name: "protected sections are named with the approval command",
			pipelineYAML: protectedYAML,
			mock: pipelineImportMock{repositories: connected,
				stored: &client.PipelineDefinition{ID: "def-9", Source: "generated", ProtectedHash: &protectedHash}},
			wantPutTo: "r1", wantGetCalls: 1,
			wantJSON: map[string]any{"needs_approval": true, "approved": false, "definition_id": "def-9",
				"protected_sections": []any{"secrets", "services"}},
			wantSteps: []string{"The pipeline declares protected sections (secrets, services): its runs wait as 'needs approval' until an administrator approves them: ankra pipeline definitions approve def-9"}},
		{name: "definition_id names the definition to approve",
			pipelineYAML: protectedYAML,
			mock: pipelineImportMock{repositories: connected,
				stored: &client.PipelineDefinition{DefinitionID: "def-10", Source: "generated", ProtectedHash: &protectedHash}},
			wantPutTo: "r1", wantGetCalls: 1,
			wantJSON:  map[string]any{"definition_id": "def-10", "needs_approval": true},
			wantSteps: []string{"ankra pipeline definitions approve def-10"}},
		{name: "definition_id wins over id, and --approve approves it",
			pipelineYAML: protectedYAML, arguments: []string{"--approve"},
			mock: pipelineImportMock{repositories: connected,
				stored: &client.PipelineDefinition{DefinitionID: "def-10", ID: "def-9", Source: "generated", ProtectedHash: &protectedHash}},
			wantPutTo: "r1", wantGetCalls: 1, wantApproved: []string{"def-10"},
			wantJSON: map[string]any{"definition_id": "def-10", "approved": true}},
		{name: "an empty protected hash needs no approval",
			pipelineYAML: protectedYAML, arguments: []string{"--approve"},
			mock: pipelineImportMock{repositories: connected,
				stored: &client.PipelineDefinition{ID: "def-9", Source: "generated", ProtectedHash: &emptyHash}},
			wantPutTo: "r1", wantGetCalls: 1, wantJSON: map[string]any{"needs_approval": false, "approved": false},
			wantSteps:    []string{"--approve had nothing to approve: the pipeline declares no protected sections."},
			refusedSteps: []string{"needs approval", "definitions approve"}},
		{name: "--approve approves the protected sections after the push and before the pull request opens",
			pipelineYAML: protectedYAML, arguments: []string{"--approve"},
			mock: pipelineImportMock{repositories: connected,
				stored: &client.PipelineDefinition{ID: "def-9", Source: "generated", ProtectedHash: &protectedHash}},
			wantPutTo: "r1", wantGetCalls: 1, wantApproved: []string{"def-9"},
			wantJSON:     map[string]any{"needs_approval": true, "approved": true, "review_opened": true},
			wantSteps:    []string{"Approved the pipeline's protected sections (secrets, services) as trusted authority."},
			refusedSteps: []string{"definitions approve"}},
		{name: "--approve with nothing recorded says so",
			arguments: []string{"--approve"},
			mock: pipelineImportMock{repositories: connected,
				currentDefinition: &client.PipelineDefinition{Source: "repository"}},
			wantGetCalls: 1, wantJSON: map[string]any{"definition_recorded": false, "approved": false},
			wantSteps: []string{"--approve approved nothing: the import recorded no definition."}},
		{name: "--approve refused by the platform opens no pull request and names what is left",
			pipelineYAML: protectedYAML, arguments: []string{"--approve"},
			mock: pipelineImportMock{repositories: connected,
				stored:       &client.PipelineDefinition{ID: "def-9", Source: "generated", ProtectedHash: &protectedHash},
				approveError: errors.New("approving a pipeline definition needs a person's own login, not a service account")},
			wantPutTo: "r1", wantGetCalls: 1, wantApproved: []string{"def-9"}, wantNoReview: true,
			wantError: "approving a pipeline definition needs a person's own login, not a service account, so no pull request was opened: " +
				"once an administrator has run 'ankra pipeline definitions approve def-9', open it at https://github.com/acme/shop/pull/new/ankra/import-github-actions",
			wantJSON: map[string]any{"approved": false, "review_opened": false, "pushed": true, "definition_recorded": true,
				"approval_error": "approving a pipeline definition needs a person's own login, not a service account",
				"review_url":     "https://github.com/acme/shop/pull/new/ankra/import-github-actions"},
			wantSteps: []string{"ankra pipeline definitions approve def-9",
				"The branch ankra/import-github-actions is pushed to origin: delete it with 'git push origin --delete ankra/import-github-actions'.",
				"The converted pipeline is recorded as repository r1's definition: stop it with 'ankra pipeline repositories disconnect r1'"}},
		{name: "--approve cannot approve a definition the platform does not name, so no pull request opens",
			pipelineYAML: protectedYAML, arguments: []string{"--approve"},
			mock: pipelineImportMock{repositories: connected,
				stored: &client.PipelineDefinition{Source: "generated", ProtectedHash: &protectedHash}},
			wantPutTo: "r1", wantGetCalls: 1, wantNoReview: true,
			wantError: "this Ankra platform does not name the definition it stored, so no pull request was opened",
			wantJSON:  map[string]any{"approved": false, "needs_approval": true, "review_opened": false, "pushed": true},
			wantSteps: []string{"with 'ankra pipeline definitions approve <definition-id>', the id the pull request's run names."}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			format := tc.format
			if format == "" {
				format = client.CIFormatGitHubActions
			}
			remoteURL := tc.remoteURL
			if remoteURL == "" {
				remoteURL = "git@github.com:acme/shop.git"
			}
			files := importFormatFiles[format]
			if tc.preexisting {
				files = append(append([]string{}, files...), ".ankra/pipeline.yaml")
			}
			for _, structured := range []bool{false, true} {
				fixture := newImportGitFixture(t, files...)
				var events []string
				tools := stubImportTools(t, &importTools{remoteURL: remoteURL, events: &events})
				mock := tc.mock
				mock.events = &events
				mock.conversion = importConversion(format)
				if tc.pipelineYAML != "" {
					mock.conversion.PipelineYAML = tc.pipelineYAML
				}
				arguments := append([]string{"--directory", fixture.checkout}, tc.arguments...)
				if structured {
					arguments = append(arguments, "-o", "json")
				}
				output, _, executeError := runPipelineImportTest(t, &mock, arguments...)
				switch {
				case tc.wantError == "" && executeError != nil:
					t.Fatalf("import error = %v", executeError)
				case tc.wantError != "" && (executeError == nil || !strings.Contains(executeError.Error(), tc.wantError)):
					t.Fatalf("import error = %v, want %q", executeError, tc.wantError)
				}
				push := importEventIndex(events, "push")
				if push != 0 {
					t.Fatalf("the push comes first, before anything on Ankra Pipelines: %v", events)
				}
				review := importEventIndex(events, "gh")
				if review < 0 {
					review = importEventIndex(events, "glab")
				}
				if tc.wantNoReview && review >= 0 {
					t.Fatalf("no review request may open: %v", events)
				}
				for _, write := range []string{"connect", "put", "approve"} {
					if index := importEventIndex(events, write); index >= 0 && review >= 0 && index > review {
						t.Fatalf("%s must happen before the review request opens: %v", write, events)
					}
				}
				if tc.wantPutTo == "" && len(mock.puts) != 0 {
					t.Fatalf("nothing may be recorded: %v", mock.putSelectors)
				}
				if tc.wantPutTo != "" {
					if len(mock.puts) != 1 || mock.putSelectors[0].RepositoryID != tc.wantPutTo ||
						mock.puts[0] != mock.conversion.PipelineYAML {
						t.Fatalf("puts = %v to %+v, want the converted pipeline to %s", mock.puts, mock.putSelectors, tc.wantPutTo)
					}
				}
				if mock.getCalls != tc.wantGetCalls {
					t.Errorf("definition reads = %d, want %d", mock.getCalls, tc.wantGetCalls)
				}
				if mock.credentialsCalls != tc.wantCredentials {
					t.Errorf("credential listings = %d, want %d", mock.credentialsCalls, tc.wantCredentials)
				}
				switch {
				case tc.wantConnect == nil && len(mock.connectRequests) != 0:
					t.Errorf("nothing may be connected: %+v", mock.connectRequests)
				case tc.wantConnect != nil && (len(mock.connectRequests) != 1 || mock.connectRequests[0] != *tc.wantConnect):
					t.Errorf("connect = %+v, want %+v", mock.connectRequests, *tc.wantConnect)
				}
				if strings.Join(mock.approvals, ",") != strings.Join(tc.wantApproved, ",") {
					t.Errorf("approvals = %v, want %v", mock.approvals, tc.wantApproved)
				}
				if _, called := tools.find("gh "); called && tc.wantNoReview {
					t.Errorf("gh ran: %v", tools.calls)
				}
				var steps string
				if structured {
					decoded := decodeImportResult(t, output)
					for key, want := range tc.wantJSON {
						if got := decoded[key]; fmt.Sprint(got) != fmt.Sprint(want) {
							t.Errorf("%s = %v, want %v", key, got, want)
						}
					}
					for _, list := range []string{"next_steps", "undo"} {
						stepList, _ := decoded[list].([]any)
						for _, step := range stepList {
							steps += step.(string) + "\n"
						}
					}
				} else {
					steps = output
				}
				for _, want := range tc.wantSteps {
					if !strings.Contains(steps, want) {
						t.Errorf("structured=%v: next steps lack %q:\n%s", structured, want, steps)
					}
				}
				for _, refused := range tc.refusedSteps {
					if strings.Contains(steps, refused) {
						t.Errorf("structured=%v: next steps must not say %q:\n%s", structured, refused, steps)
					}
				}
			}
		})
	}
}

func TestPipelineImportRecordsNothingWithoutAPullRequest(t *testing.T) {
	gitHubOwner := "acme"
	for _, arguments := range [][]string{{"--dry-run"}, {"--no-pull-request"}} {
		t.Run(arguments[0], func(t *testing.T) {
			fixture := newImportGitFixture(t, importFormatFiles[client.CIFormatGitHubActions]...)
			tools := stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
			mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions),
				credentials: []client.Credential{{Name: "gh-acme", Provider: "github", AccountLogin: &gitHubOwner}}}
			output, _, executeError := runPipelineImportTest(t, mock, append([]string{"--directory", fixture.checkout, "-o", "json"},
				arguments...)...)
			if executeError != nil {
				t.Fatal(executeError)
			}
			if calls := mock.platformCalls(); calls != 0 {
				t.Fatalf("%s must connect, read, record and approve nothing: %d platform calls (credentials %d, connects %v, puts %d)",
					arguments[0], calls, mock.credentialsCalls, mock.connectRequests, len(mock.puts))
			}
			if calls := tools.writingCalls(); len(calls) != 0 {
				t.Fatalf("%s commits and pushes nothing: %v", arguments[0], calls)
			}
			decoded := decodeImportResult(t, output)
			if decoded["definition_recorded"] != false || decoded["connected_now"] != false || decoded["pushed"] != false {
				t.Fatalf("definition_recorded = %v, connected_now = %v, pushed = %v", decoded["definition_recorded"],
					decoded["connected_now"], decoded["pushed"])
			}
			if arguments[0] == "--no-pull-request" {
				if decoded["pipelines_connection"] != pipelinesNotConnected {
					t.Errorf("pipelines_connection = %v", decoded["pipelines_connection"])
				}
				steps := fmt.Sprint(decoded["next_steps"])
				if !strings.Contains(steps, "acme/shop is not connected to Ankra Pipelines yet; connect it: ankra pipeline repositories connect") {
					t.Errorf("next steps = %s", steps)
				}
			}
		})
	}
	t.Run("--approve with either is a usage error", func(t *testing.T) {
		for _, flag := range []string{"--dry-run", "--no-pull-request"} {
			directory := repositoryWithFiles(t, importFormatFiles[client.CIFormatGitHubActions]...)
			stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
			mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)}
			_, _, executeError := runPipelineImportTest(t, mock, "--directory", directory, "--approve", flag)
			if executeError == nil || exitCodeFor(executeError) != exitUsage {
				t.Fatalf("%s --approve = %v, want a usage error", flag, executeError)
			}
			if mock.convertCalls != 0 {
				t.Fatalf("%s --approve must refuse before converting", flag)
			}
		}
	})
}

func TestPipelineImportNamesTheProtectedSections(t *testing.T) {
	cases := []struct {
		yaml string
		want string
	}{
		{"kind: Pipeline\nstages:\n  - name: test\n    run: make\n", ""},
		{"permissions:\n  contents: write\nsecrets: [A]\ncredentials: [c]\nservices: []\nenvironments:\n  prod: {}\n", "permissions,secrets,credentials,environments"},
		{"defaults:\n  network: egress-https\nstages:\n  - name: a\n    network: egress-https\n", ""},
		{"defaults:\n  network: egress-all\n", "network"},
		{"on:\n  pull_request:\n    fork_policy: run\n", "fork_policy"},
		{"stages:\n  - name: a\n    runs_on: gpu\n    resources: {cpu: 4}\n    timeout: 2h\n    cache: [x]\n    with: {a: b}\n    network: egress-all\nfinally:\n  - name: b\n    services: [{image: redis}]\n    secrets: [S]\n",
			"secrets,services,network,runs_on,resources,timeout,cache,with"},
		{"not yaml: [", ""},
	}
	for _, tc := range cases {
		if got := strings.Join(importProtectedSections(tc.yaml), ","); got != tc.want {
			t.Errorf("importProtectedSections(%q) = %q, want %q", tc.yaml, got, tc.want)
		}
	}
}

func TestPipelineImportURLBuilders(t *testing.T) {
	isolateImportGit(t)
	cases := []struct {
		remoteURL     string
		branch        string
		wantKind      string
		wantGitLab    string
		wantBitbucket string
		wantGitHub    string
	}{
		{remoteURL: "git@gitlab.com:acme/platform/backend/shop.git", branch: "ankra/import-gitlab-ci", wantKind: importHostGitLab,
			wantGitLab: "https://gitlab.com/acme/platform/backend/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci"},
		{remoteURL: "https://gitlab.com/acme/shop.git", branch: "feature", wantKind: importHostGitLab,
			wantGitLab: "https://gitlab.com/acme/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=feature"},
		{remoteURL: "ssh://git@altssh.gitlab.com:443/acme/group/shop.git", branch: "b", wantKind: importHostGitLab,
			wantGitLab: "https://gitlab.com/acme/group/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=b"},
		{remoteURL: "https://gitlab.internal.example/team/sub/shop", branch: "b", wantKind: importHostGitLab,
			wantGitLab: "https://gitlab.internal.example/team/sub/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=b"},
		{remoteURL: "git@bitbucket.org:acme/shop.git", branch: "ankra/import-circleci", wantKind: importHostBitbucket,
			wantBitbucket: "https://bitbucket.org/acme/shop/pull-requests/new?source=ankra%2Fimport-circleci&t=1"},
		{remoteURL: "https://jane@bitbucket.org/acme/shop.git", branch: "b", wantKind: importHostBitbucket,
			wantBitbucket: "https://bitbucket.org/acme/shop/pull-requests/new?source=b&t=1"},
		{remoteURL: "ssh://git@ssh.github.com:443/acme/shop.git", branch: "ankra/import-github-actions", wantKind: importHostGitHub,
			wantGitHub: "https://github.com/acme/shop/pull/new/ankra/import-github-actions"},
		{remoteURL: "https://github.com/acme/shop", branch: "b", wantKind: importHostGitHub,
			wantGitHub: "https://github.com/acme/shop/pull/new/b"},
		{remoteURL: "https://git.example.com/acme/shop.git", wantKind: ""},
	}
	for _, tc := range cases {
		t.Run(tc.remoteURL, func(t *testing.T) {
			remote, parseError := parseImportRemote(tc.remoteURL)
			if remote.Kind != tc.wantKind {
				t.Fatalf("kind = %q (%v), want %q", remote.Kind, parseError, tc.wantKind)
			}
			if tc.wantKind == "" {
				if !errors.Is(parseError, errRemoteHostUnsupported) || remote.Host != "git.example.com" {
					t.Fatalf("another host must be named and refused: %+v, %v", remote, parseError)
				}
				return
			}
			if parseError != nil {
				t.Fatalf("parse error = %v", parseError)
			}
			if tc.wantGitLab != "" && gitLabNewMergeRequestURL(remote, tc.branch) != tc.wantGitLab {
				t.Errorf("gitlab = %s, want %s", gitLabNewMergeRequestURL(remote, tc.branch), tc.wantGitLab)
			}
			if tc.wantBitbucket != "" && bitbucketNewPullRequestURL(remote, tc.branch) != tc.wantBitbucket {
				t.Errorf("bitbucket = %s, want %s", bitbucketNewPullRequestURL(remote, tc.branch), tc.wantBitbucket)
			}
			if tc.wantGitHub != "" && gitHubNewPullRequestURL(remote, tc.branch) != tc.wantGitHub {
				t.Errorf("github = %s, want %s", gitHubNewPullRequestURL(remote, tc.branch), tc.wantGitHub)
			}
		})
	}
}

func TestPipelineImportRefusesWhatCannotBePlannedAndWritesNothing(t *testing.T) {
	fixture := newImportGitFixture(t, ".gitlab-ci.yml")
	conversion := importConversion(client.CIFormatGitLabCI)
	conversion.Validation = client.CIConversionValidation{Severity: "fatal", Violations: []string{"stage x needs y"}}
	tools := stubImportTools(t, &importTools{remoteURL: "git@gitlab.com:acme/shop.git"})
	_, errorOutput, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: conversion}, "--directory", fixture.checkout)
	if executeError == nil || !strings.Contains(executeError.Error(), "stage x needs y") {
		t.Fatalf("error = %v", executeError)
	}
	if calls := tools.writingCalls(); len(calls) != 0 || fixture.originRefs(t) != "refs/heads/main" {
		t.Fatalf("a pipeline that cannot be planned must not be committed or pushed: %v", calls)
	}
	if !strings.Contains(errorOutput, "runs-on was not converted") {
		t.Errorf("the report must still be printed:\n%s", errorOutput)
	}
}

func TestPipelineImportSurfacesThePlatformsRefusal(t *testing.T) {
	const detail = "format 'gitlab_ci' converts a single .gitlab-ci.yml; pass exactly one file"
	fixture := newImportGitFixture(t, ".gitlab-ci.yml")
	stubImportTools(t, &importTools{remoteURL: "git@gitlab.com:acme/shop.git"})
	_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{convertError: errors.New(detail)}, "--directory", fixture.checkout)
	if executeError == nil || executeError.Error() != detail {
		t.Fatalf("error = %v, want the platform's detail verbatim", executeError)
	}
	_, _, executeError = runPipelineImportTest(t, &pipelineImportMock{
		convertError: client.NewUnexpectedResponseError(http.StatusNotFound, "pipeline request failed: status 404")},
		"--directory", fixture.checkout)
	if executeError == nil || !strings.Contains(executeError.Error(), "does not convert CI configurations yet") ||
		exitCodeFor(executeError) != exitError {
		t.Fatalf("a platform without the route must say so: %v (exit %d)", executeError, exitCodeFor(executeError))
	}
	_, _, executeError = runPipelineImportTest(t, &pipelineImportMock{convertError: client.ErrUnauthorized}, "--directory", fixture.checkout)
	if !errors.Is(executeError, client.ErrUnauthorized) {
		t.Fatalf("error = %v", executeError)
	}
	if fixture.originRefs(t) != "refs/heads/main" {
		t.Fatal("a refused conversion pushes nothing")
	}
}

func TestPipelineImportRefusalsAndFailures(t *testing.T) {
	t.Run("an existing pipeline is not overwritten without a pull request", func(t *testing.T) {
		directory := repositoryWithFiles(t, ".github/workflows/ci.yml", ".ankra/pipeline.yaml")
		stubImportTools(t, &importTools{})
		existing := filepath.Join(directory, ".ankra", "pipeline.yaml")
		_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", directory, "--no-pull-request")
		content, _ := os.ReadFile(existing)
		if executeError == nil || !strings.Contains(executeError.Error(), "--force") || string(content) != "# .ankra/pipeline.yaml\n" {
			t.Fatalf("error = %v, content = %q", executeError, content)
		}
	})
	t.Run("no origin leaves everything untouched", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".gitlab-ci.yml")
		fixture.git(t, "remote", "remove", "origin")
		before := fixture.state(t)
		tools := stubImportTools(t, &importTools{})
		mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitLabCI)}
		_, _, executeError := runPipelineImportTest(t, mock, "--directory", fixture.checkout)
		if executeError == nil || !strings.Contains(executeError.Error(), "has no origin remote") || mock.convertCalls != 0 {
			t.Fatalf("error = %v", executeError)
		}
		if fixture.state(t) != before || len(tools.writingCalls()) != 0 {
			t.Fatalf("nothing may be written or run: %v", tools.writingCalls())
		}
	})
	t.Run("not the repository's root is refused", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".gitlab-ci.yml", "sub/.gitlab-ci.yml")
		stubImportTools(t, &importTools{remoteURL: "git@gitlab.com:acme/shop.git"})
		_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitLabCI)},
			"--directory", filepath.Join(fixture.checkout, "sub"))
		if executeError == nil || !strings.Contains(executeError.Error(), "is not the repository's root (it is sub in it)") ||
			exitCodeFor(executeError) != exitUsage {
			t.Fatalf("error = %v", executeError)
		}
	})
	t.Run("a rejected push records nothing and says so", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		hook := filepath.Join(fixture.origin, "hooks", "pre-receive")
		if writeError := os.WriteFile(hook, []byte("#!/bin/sh\necho 'refusing every push' >&2\nexit 1\n"), 0o755); writeError != nil {
			t.Fatal(writeError)
		}
		for _, structured := range []bool{false, true} {
			stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
			mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions),
				repositories: []client.PipelineRepository{{ID: "r1", Provider: "github", Owner: "acme", Name: "shop"}}}
			arguments := []string{"--directory", fixture.checkout}
			if structured {
				arguments = append(arguments, "-o", "json")
			}
			output, _, executeError := runPipelineImportTest(t, mock, arguments...)
			if executeError == nil || !strings.Contains(executeError.Error(), "origin refused the push of ankra/import-github-actions: "+
				"[remote rejected] (pre-receive hook declined) (remote: refusing every push)") ||
				!strings.Contains(executeError.Error(), "nothing was pushed, and nothing on Ankra Pipelines was changed") {
				t.Fatalf("error = %v", executeError)
			}
			if mock.platformCalls() != 0 || len(mock.listOptions) != 0 {
				t.Fatalf("a rejected push leaves Ankra Pipelines alone: %d calls, %d lookups", mock.platformCalls(), len(mock.listOptions))
			}
			if fixture.originRefs(t) != "refs/heads/main" {
				t.Fatalf("origin = %s", fixture.originRefs(t))
			}
			if structured {
				decoded := decodeImportResult(t, output)
				if decoded["pushed"] != false || decoded["definition_recorded"] != false || decoded["connected_now"] != false ||
					!strings.Contains(fmt.Sprint(decoded["error"]), "nothing was pushed") || decoded["undo"] != nil {
					t.Fatalf("partial result = %v", decoded)
				}
			} else if !strings.Contains(output, "Nothing was pushed, and nothing on Ankra Pipelines was changed.") ||
				!strings.Contains(output, "Not carried across") {
				t.Fatalf("output:\n%s", output)
			}
		}
	})
	t.Run("a failed gh after the record names everything left and how to undo it", func(t *testing.T) {
		gitHubOwner := "acme"
		for _, structured := range []bool{false, true} {
			fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
			stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git", failing: []string{"gh pr create"}})
			mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions),
				credentials: []client.Credential{{Name: "gh-acme", Provider: "github", AccountLogin: &gitHubOwner}}}
			arguments := []string{"--directory", fixture.checkout}
			if structured {
				arguments = append(arguments, "-o", "json")
			}
			output, _, executeError := runPipelineImportTest(t, mock, arguments...)
			if executeError == nil || !strings.Contains(executeError.Error(), "gh pr create failed (exit status 1: refused by the stub); "+
				"the branch ankra/import-github-actions is pushed: open the pull request at https://github.com/acme/shop/pull/new/ankra/import-github-actions") ||
				exitCodeFor(executeError) != exitError {
				t.Fatalf("error = %v", executeError)
			}
			wantUndo := []string{
				"The branch ankra/import-github-actions is pushed to origin: delete it with 'git push origin --delete ankra/import-github-actions'.",
				"The import connected the repository to Ankra Pipelines as new-repo: disconnect it with 'ankra pipeline repositories disconnect new-repo' (" +
					importDisconnectCaveat("new-repo") + ").",
				"The converted pipeline is recorded as its definition, which disconnecting the repository stops.",
			}
			if structured {
				decoded := decodeImportResult(t, output)
				for key, want := range map[string]any{"pushed": true, "connected_now": true, "definition_recorded": true,
					"review_opened": false, "repository_id": "new-repo"} {
					if decoded[key] != want {
						t.Errorf("%s = %v, want %v", key, decoded[key], want)
					}
				}
				if fmt.Sprint(decoded["undo"]) != fmt.Sprint(wantUndo) {
					t.Errorf("undo = %v\nwant %v", decoded["undo"], wantUndo)
				}
				continue
			}
			for _, want := range append([]string{"Left in place, and how to undo it",
				"gh pr create failed (exit status 1: refused by the stub), so no pull request was opened. Open the pull request at " +
					"https://github.com/acme/shop/pull/new/ankra/import-github-actions, with the conversion report as its description.",
				"Connected acme/shop to Ankra Pipelines with the credential gh-acme (repository new-repo)."}, wantUndo...) {
				if !strings.Contains(output, want) {
					t.Errorf("output lacks %q:\n%s", want, output)
				}
			}
			if strings.Contains(output, "report above") {
				t.Errorf("no output may point at a report above it:\n%s", output)
			}
		}
	})
}

func TestPipelineImportHumanOutputForGitLab(t *testing.T) {
	fixture := newImportGitFixture(t, ".gitlab-ci.yml")
	stubImportTools(t, &importTools{remoteURL: "git@gitlab.com:acme/shop.git", installed: []string{}})
	output, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitLabCI)},
		"--directory", fixture.checkout)
	if executeError != nil {
		t.Fatal(executeError)
	}
	baseCommit := fixture.originRevision(t, "refs/heads/main")
	for _, want := range []string{
		"Converted GitLab CI (.gitlab-ci.yml) into .ankra/pipeline.yaml. Validation: ok.",
		"Pushed the branch ankra/import-gitlab-ci to origin: one commit on origin/main (" + baseCommit[:12] +
			") that adds .ankra/pipeline.yaml. This checkout is unchanged.",
		"glab is not installed, so no merge request was opened. Open the merge request at https://gitlab.com/acme/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci",
		"Next steps\n  - acme/shop is not connected to Ankra Pipelines and no Git credential of this organisation matches it; add one, then connect it: ankra pipeline repositories connect --provider gitlab --owner acme --name shop --credential <org-git-credential> --default-branch main",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "action(s)") {
		t.Errorf("a GitLab conversion has no GitHub actions to count:\n%s", output)
	}
}

func TestPipelineImportIsRegistered(t *testing.T) {
	pipelineCommand := newPipelineCommand()
	importCommand := findSubcommandOrNil(pipelineCommand, "import")
	if importCommand == nil {
		t.Fatal("pipeline import is not registered")
	}
	if !importCommand.HasAlias(importGitHubActionsAlias) {
		t.Errorf("import-github-actions must stay an alias of import: %v", importCommand.Aliases)
	}
	if findSubcommandOrNil(pipelineCommand, "github-actions-compatibility") == nil {
		t.Error("pipeline github-actions-compatibility is not registered")
	}
}

// commitOnOrigin commits what prepare puts in the checkout and pushes it to
// origin's main, as a change someone else pushed.
func (fixture *importGitFixture) commitOnOrigin(t *testing.T, message string, prepare func()) {
	t.Helper()
	prepare()
	fixture.git(t, "add", "--all")
	fixture.git(t, "commit", "--quiet", "-m", message)
	fixture.git(t, "push", "--quiet", "origin", "main")
}

func writeImportHook(t *testing.T, path string, script string) {
	t.Helper()
	if writeError := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); writeError != nil {
		t.Fatal(writeError)
	}
}

// The push sends the import's branch and nothing else, through the
// checkout's own pre-push hook, and never moves a branch origin got
// meanwhile.
func TestPipelineImportPushesOnlyItsBranch(t *testing.T) {
	gitHubOwner := "acme"
	credentials := []client.Credential{{Name: "gh-acme", Provider: "github", AccountLogin: &gitHubOwner}}
	t.Run("an unpushed annotated tag stays local even with push.followTags", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		fixture.git(t, "config", "push.followTags", "true")
		fixture.git(t, "tag", "--annotate", "v9.9.9", "--message", "a release nobody pushed")
		before := fixture.state(t)
		stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
		if _, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", fixture.checkout); executeError != nil {
			t.Fatal(executeError)
		}
		if refs := fixture.originRefs(t); refs != "refs/heads/ankra/import-github-actions\nrefs/heads/main" {
			t.Fatalf("origin's references = %s, want main and the import's branch only", refs)
		}
		if after := fixture.state(t); after != before {
			t.Fatalf("the checkout changed:\n%s\nwas\n%s", after, before)
		}
	})
	t.Run("the checkout's pre-push hook runs", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		marker := filepath.Join(t.TempDir(), "pre-push-ran")
		writeImportHook(t, filepath.Join(fixture.checkout, ".git", "hooks", "pre-push"), "touch '"+marker+"'\n")
		stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
		if _, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", fixture.checkout); executeError != nil {
			t.Fatal(executeError)
		}
		if _, statError := os.Stat(marker); statError != nil {
			t.Fatal("the pre-push hook did not run")
		}
	})
	t.Run("a pre-push hook that refuses is named, and nothing on Ankra Pipelines changes", func(t *testing.T) {
		for _, structured := range []bool{false, true} {
			fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
			writeImportHook(t, filepath.Join(fixture.checkout, ".git", "hooks", "pre-push"),
				"echo 'policy: no pushes from scripts' >&2\nexit 1\n")
			stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
			mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions), credentials: credentials}
			arguments := []string{"--directory", fixture.checkout}
			if structured {
				arguments = append(arguments, "-o", "json")
			}
			output, _, executeError := runPipelineImportTest(t, mock, arguments...)
			const want = "your pre-push hook (.git/hooks/pre-push) refused the push of ankra/import-github-actions: " +
				"policy: no pushes from scripts; nothing was pushed, and nothing on Ankra Pipelines was changed"
			if executeError == nil || executeError.Error() != want || exitCodeFor(executeError) != exitBlocked {
				t.Fatalf("error = %v (exit %d), want %q", executeError, exitCodeFor(executeError), want)
			}
			if mock.platformCalls() != 0 || fixture.originRefs(t) != "refs/heads/main" {
				t.Fatalf("platform calls %d, origin %s", mock.platformCalls(), fixture.originRefs(t))
			}
			if structured {
				decoded := decodeImportResult(t, output)
				if decoded["pushed"] != false || decoded["error"] != want || decoded["undo"] != nil {
					t.Fatalf("result = %v", decoded)
				}
			} else if !strings.Contains(output, "Nothing was pushed, and nothing on Ankra Pipelines was changed.") {
				t.Fatalf("output:\n%s", output)
			}
		}
	})
	t.Run("a branch origin gets between the check and the push is not moved", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		baseCommit := fixture.originRevision(t, "refs/heads/main")
		tools := stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
		tools.beforePush = func() {
			// Someone creates the branch at the base commit: a plain push would
			// fast-forward it to the import's commit.
			runImportTestGit(t, fixture.origin, "update-ref", "refs/heads/ankra/import-github-actions", baseCommit)
		}
		mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions), credentials: credentials}
		_, _, executeError := runPipelineImportTest(t, mock, "--directory", fixture.checkout)
		if executeError == nil || !strings.Contains(executeError.Error(), "origin got a branch ankra/import-github-actions "+
			"while the import was running, so the push was refused and that branch was left as it is") ||
			exitCodeFor(executeError) != exitBlocked {
			t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
		}
		if moved := fixture.originRevision(t, "refs/heads/ankra/import-github-actions"); moved != baseCommit {
			t.Fatalf("origin's branch moved to %s", moved)
		}
		if mock.platformCalls() != 0 {
			t.Fatalf("a refused push changes nothing on Ankra Pipelines: %d calls", mock.platformCalls())
		}
	})
}

func TestPipelineImportReportsGitsOwnSigningError(t *testing.T) {
	fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
	gpg := filepath.Join(t.TempDir(), "gpg")
	writeImportHook(t, gpg, "echo 'fake-gpg: no secret key for the import test' >&2\nexit 2\n")
	fixture.git(t, "config", "gpg.program", gpg)
	fixture.git(t, "config", "commit.gpgsign", "true")
	// What this git says when it cannot sign (newer versions add gpg's own
	// line after their own).
	direct := exec.Command("git", "commit-tree", "-S", "-p", "HEAD", "-m", "probe", fixture.git(t, "rev-parse", "HEAD^{tree}"))
	direct.Dir = fixture.checkout
	var gitSaid bytes.Buffer
	direct.Stderr = &gitSaid
	if direct.Run() == nil {
		t.Fatal("the fake gpg signed")
	}
	stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
	mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)}
	_, _, executeError := runPipelineImportTest(t, mock, "--directory", fixture.checkout)
	if executeError == nil || !strings.Contains(executeError.Error(), importAllLines(gitSaid.String())) ||
		!strings.Contains(executeError.Error(), "gpg failed to sign the data") || strings.Contains(executeError.Error(), "user.name") {
		t.Fatalf("error = %v, want git's own words: %q", executeError, gitSaid.String())
	}
	if fixture.originRefs(t) != "refs/heads/main" || mock.platformCalls() != 0 {
		t.Fatalf("nothing may be pushed or recorded: %s, %d", fixture.originRefs(t), mock.platformCalls())
	}
}

func TestPipelineImportRefusesAPushURLElsewhere(t *testing.T) {
	t.Run("a pushurl to another repository", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		elsewhere := filepath.Join(t.TempDir(), "elsewhere.git")
		runImportTestGit(t, filepath.Dir(elsewhere), "init", "--quiet", "--bare", elsewhere)
		fixture.git(t, "config", "remote.origin.pushurl", elsewhere)
		tools := stubImportTools(t, &importTools{})
		mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)}
		_, _, executeError := runPipelineImportTest(t, mock, "--directory", fixture.checkout)
		if executeError == nil || exitCodeFor(executeError) != exitBlocked ||
			!strings.Contains(executeError.Error(), "origin is fetched from "+fixture.origin+" but pushes to "+elsewhere+
				" (a pushurl or pushInsteadOf setting)") {
			t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
		}
		if mock.convertCalls != 0 || len(tools.writingCalls()) != 0 {
			t.Fatalf("a refusal comes before anything: convert %d, %v", mock.convertCalls, tools.writingCalls())
		}
		if refs := runImportTestGit(t, elsewhere, "for-each-ref"); refs != "" {
			t.Fatalf("something reached the other repository: %s", refs)
		}
	})
	t.Run("pushInsteadOf to another repository", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		elsewhere := filepath.Join(t.TempDir(), "elsewhere.git")
		runImportTestGit(t, filepath.Dir(elsewhere), "init", "--quiet", "--bare", elsewhere)
		fixture.git(t, "config", "url."+elsewhere+".pushInsteadOf", fixture.origin)
		stubImportTools(t, &importTools{})
		_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", fixture.checkout)
		if executeError == nil || exitCodeFor(executeError) != exitBlocked || !strings.Contains(executeError.Error(), "pushes to "+elsewhere) {
			t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
		}
	})
	t.Run("the same repository over SSH and HTTPS is fine", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		stubImportTools(t, &importTools{remoteURL: "https://github.com/Acme/shop.git", pushURL: "git@github.com:acme/shop"})
		if _, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", fixture.checkout); executeError != nil {
			t.Fatal(executeError)
		}
	})
	t.Run("a token in the URL is not printed", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		stubImportTools(t, &importTools{remoteURL: "https://github.com/acme/shop.git",
			pushURL: "https://bot:ghp_secret@github.com/acme/other.git"})
		_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", fixture.checkout)
		if executeError == nil || strings.Contains(executeError.Error(), "ghp_secret") || !strings.Contains(executeError.Error(), "acme/other") {
			t.Fatalf("error = %v", executeError)
		}
	})
}

func TestPipelineImportBuildsOnTheFetchedBaseNotFetchHead(t *testing.T) {
	fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
	writeImportFiles(t, fixture.checkout, "local.txt")
	fixture.git(t, "add", "local.txt")
	fixture.git(t, "commit", "--quiet", "-m", "local only")
	localCommit := fixture.git(t, "rev-parse", "HEAD")
	originMain := fixture.originRevision(t, "refs/heads/main")
	tools := stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
	tools.afterFetch = func() {
		// Another fetch in this checkout rewrites FETCH_HEAD meanwhile.
		fetchHead := filepath.Join(fixture.checkout, ".git", "FETCH_HEAD")
		if writeError := os.WriteFile(fetchHead, []byte(localCommit+"\t\tbranch 'other' of elsewhere\n"), 0o644); writeError != nil {
			t.Fatal(writeError)
		}
	}
	if _, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
		"--directory", fixture.checkout); executeError != nil {
		t.Fatal(executeError)
	}
	if parent := fixture.originRevision(t, "refs/heads/ankra/import-github-actions^"); parent != originMain {
		t.Fatalf("the commit sits on %s, want origin's main %s (FETCH_HEAD named %s)", parent, originMain, localCommit)
	}
	if leftover := fixture.git(t, "for-each-ref", "refs/ankra-import"); leftover != "" {
		t.Fatalf("the import's own reference was left behind: %s", leftover)
	}
}

func TestPipelineImportSymbolicLinksOnTheBase(t *testing.T) {
	link := func(t *testing.T, fixture *importGitFixture, linkPath string, target string) {
		t.Helper()
		full := filepath.Join(fixture.checkout, filepath.FromSlash(linkPath))
		if makeError := os.MkdirAll(filepath.Dir(full), 0o755); makeError != nil {
			t.Fatal(makeError)
		}
		if linkError := os.Symlink(target, full); linkError != nil {
			t.Fatal(linkError)
		}
	}
	t.Run("a linked .ankra/pipeline.yaml exists, and --force replaces it", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		fixture.commitOnOrigin(t, "link the pipeline", func() { link(t, fixture, ".ankra/pipeline.yaml", "../README.md") })
		stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
		_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", fixture.checkout)
		if executeError == nil || exitCodeFor(executeError) != exitBlocked ||
			!strings.Contains(executeError.Error(), "origin/main already has a .ankra/pipeline.yaml; pass --force") {
			t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
		}
		output, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", fixture.checkout, "--force")
		if executeError != nil {
			t.Fatal(executeError)
		}
		if !strings.Contains(output, "that replaces .ankra/pipeline.yaml") {
			t.Fatalf("output must say replaces:\n%s", output)
		}
		entry := runImportTestGit(t, fixture.origin, "ls-tree", "refs/heads/ankra/import-github-actions", "--", ".ankra/pipeline.yaml")
		if !strings.HasPrefix(entry, "100644 blob ") {
			t.Fatalf("the pushed pipeline must be a regular file: %s", entry)
		}
	})
	t.Run("a linked .ankra is refused", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		fixture.commitOnOrigin(t, "link .ankra", func() { link(t, fixture, ".ankra", ".github") })
		stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
		_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", fixture.checkout, "--force")
		if executeError == nil || exitCodeFor(executeError) != exitBlocked ||
			!strings.Contains(executeError.Error(), "origin/main has .ankra as a symbolic link, not a directory") {
			t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
		}
		if fixture.originRefs(t) != "refs/heads/main" {
			t.Fatal("a refusal pushes nothing")
		}
	})
	for _, tc := range []struct {
		name     string
		files    []string
		linkPath string
		target   string
	}{
		{name: "a linked workflow is refused by name", files: []string{".github/workflows/release.yml"},
			linkPath: ".github/workflows/ci.yml", target: "../../README.md"},
		{name: "a linked .gitlab-ci.yml is refused by name", linkPath: ".gitlab-ci.yml", target: "/etc/passwd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newImportGitFixture(t, tc.files...)
			fixture.commitOnOrigin(t, "link the CI", func() { link(t, fixture, tc.linkPath, tc.target) })
			stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
			mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)}
			_, _, executeError := runPipelineImportTest(t, mock, "--directory", fixture.checkout)
			want := "origin/main's " + tc.linkPath + " is a symbolic link (to " + tc.target + "), and the import does not follow " +
				"symbolic links, so it cannot convert it"
			if executeError == nil || exitCodeFor(executeError) != exitBlocked || !strings.Contains(executeError.Error(), want) {
				t.Fatalf("error = %v (exit %d), want %q", executeError, exitCodeFor(executeError), want)
			}
			if mock.convertCalls != 0 || fixture.originRefs(t) != "refs/heads/main" {
				t.Fatalf("convert %d, origin %s", mock.convertCalls, fixture.originRefs(t))
			}
		})
	}
}

func TestPipelineImportNoPullRequestNeverWritesThroughALink(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(t *testing.T, root string, outside string)
		want    string
	}{
		{name: "a dangling .ankra/pipeline.yaml", prepare: func(t *testing.T, root string, outside string) {
			if makeError := os.MkdirAll(filepath.Join(root, ".ankra"), 0o755); makeError != nil {
				t.Fatal(makeError)
			}
			if linkError := os.Symlink(filepath.Join(outside, "pipeline.yaml"), filepath.Join(root, ".ankra", "pipeline.yaml")); linkError != nil {
				t.Fatal(linkError)
			}
		}, want: ".ankra/pipeline.yaml is a symbolic link (to "},
		{name: "a linked .ankra", prepare: func(t *testing.T, root string, outside string) {
			if linkError := os.Symlink(outside, filepath.Join(root, ".ankra")); linkError != nil {
				t.Fatal(linkError)
			}
		}, want: ".ankra is a symbolic link (to "},
	} {
		for _, isForced := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s (force %v)", tc.name, isForced), func(t *testing.T) {
				root := repositoryWithFiles(t, ".github/workflows/ci.yml")
				outside := t.TempDir()
				tc.prepare(t, root, outside)
				stubImportTools(t, &importTools{})
				arguments := []string{"--directory", root, "--no-pull-request"}
				if isForced {
					arguments = append(arguments, "--force")
				}
				_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
					arguments...)
				if executeError == nil || exitCodeFor(executeError) != exitBlocked || !strings.Contains(executeError.Error(), tc.want) ||
					!strings.Contains(executeError.Error(), "never through a link") {
					t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
				}
				if entries, _ := os.ReadDir(outside); len(entries) != 0 {
					t.Fatalf("something was written outside the repository: %v", entries)
				}
			})
		}
	}
}

func TestPipelineImportKeepsTheDefinitionItReplaces(t *testing.T) {
	const previous = "kind: Pipeline\nstages:\n  - name: generated\n    run: make\n"
	fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
	stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
	mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions),
		repositories:      []client.PipelineRepository{{ID: "r1", Provider: "github", Owner: "acme", Name: "shop"}},
		currentDefinition: &client.PipelineDefinition{Source: "generated", SpecYAML: previous}}
	output, _, executeError := runPipelineImportTest(t, mock, "--directory", fixture.checkout, "-o", "json")
	if executeError != nil {
		t.Fatal(executeError)
	}
	decoded := decodeImportResult(t, output)
	keptPath, _ := decoded["previous_definition_path"].(string)
	if !strings.HasPrefix(keptPath, filepath.Join(fixture.checkout, ".git", "ankra-import", "previous-definition-r1-")) {
		t.Fatalf("previous_definition_path = %q, want a file under .git/ankra-import", keptPath)
	}
	if kept, readError := os.ReadFile(keptPath); readError != nil || string(kept) != previous {
		t.Fatalf("the kept copy = %q (%v), want the generated definition", kept, readError)
	}
	if !strings.Contains(fmt.Sprint(decoded["next_steps"]), "ankra pipeline definition put --repository r1 "+keptPath) {
		t.Fatalf("the next steps must name the command that puts it back: %v", decoded["next_steps"])
	}
	if status := fixture.git(t, "status", "--porcelain=v1", "--untracked-files=all"); status != "" {
		t.Fatalf("the copy must not be in the working tree: %s", status)
	}
}

func TestPipelineImportRecognisesASelfManagedGitLab(t *testing.T) {
	const remoteURL = "git@code.example.com:acme/shop.git"
	run := func(t *testing.T, tools *importTools, arguments ...string) (string, *importTools, error) {
		t.Helper()
		fixture := newImportGitFixture(t, ".gitlab-ci.yml")
		stubbed := stubImportTools(t, tools)
		output, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitLabCI)},
			append([]string{"--directory", fixture.checkout}, arguments...)...)
		return output, stubbed, executeError
	}
	t.Run("not recognised says why", func(t *testing.T) {
		output, tools, executeError := run(t, &importTools{remoteURL: remoteURL})
		if executeError != nil {
			t.Fatal(executeError)
		}
		if _, called := tools.find("glab "); called || !strings.Contains(output, "origin is on code.example.com, which the import does "+
			"not recognise as GitHub, GitLab or Bitbucket Cloud (a self-managed GitLab is recognised when its host name contains "+
			"\"gitlab\", when glab is configured for it, or with --provider gitlab)") {
			t.Fatalf("output:\n%s", output)
		}
	})
	t.Run("--provider gitlab", func(t *testing.T) {
		output, tools, executeError := run(t, &importTools{remoteURL: remoteURL,
			glabOutput: "https://code.example.com/acme/shop/-/merge_requests/4\n"}, "--provider", "gitlab")
		if executeError != nil {
			t.Fatal(executeError)
		}
		call, called := tools.find("glab mr create")
		if !called || !strings.Contains(call.String(), "--repo https://code.example.com/acme/shop ") ||
			!strings.Contains(output, "Merge request: https://code.example.com/acme/shop/-/merge_requests/4") {
			t.Fatalf("calls %v, output:\n%s", tools.calls, output)
		}
	})
	t.Run("a glab configuration for the host", func(t *testing.T) {
		configuration := t.TempDir()
		if writeError := os.WriteFile(filepath.Join(configuration, "config.yml"),
			[]byte("git_protocol: ssh\nhosts:\n  code.example.com:\n    api_protocol: https\n"), 0o600); writeError != nil {
			t.Fatal(writeError)
		}
		fixture := newImportGitFixture(t, ".gitlab-ci.yml")
		tools := stubImportTools(t, &importTools{remoteURL: remoteURL})
		// After the stub, which points glab at an empty configuration.
		t.Setenv("GLAB_CONFIG_DIR", configuration)
		if _, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitLabCI)},
			"--directory", fixture.checkout); executeError != nil {
			t.Fatal(executeError)
		}
		if _, called := tools.find("glab mr create"); !called {
			t.Fatalf("glab was not run: %v", tools.calls)
		}
	})
	t.Run("--provider for another kind is a usage error", func(t *testing.T) {
		for _, tc := range []struct {
			remoteURL string
			provider  string
			want      string
		}{
			{remoteURL: remoteURL, provider: "github", want: `--provider "github" is not one the import takes`},
			{remoteURL: "git@github.com:acme/shop.git", provider: "gitlab", want: "--provider gitlab, but origin is on github.com"},
		} {
			_, _, executeError := run(t, &importTools{remoteURL: tc.remoteURL}, "--provider", tc.provider)
			if executeError == nil || exitCodeFor(executeError) != exitUsage || !strings.Contains(executeError.Error(), tc.want) {
				t.Fatalf("%s: error = %v (exit %d)", tc.provider, executeError, exitCodeFor(executeError))
			}
		}
	})
}

func TestPipelineImportPushesToExactlyOneRepository(t *testing.T) {
	addElsewhere := func(t *testing.T) string {
		t.Helper()
		elsewhere := filepath.Join(t.TempDir(), "elsewhere.git")
		runImportTestGit(t, filepath.Dir(elsewhere), "init", "--quiet", "--bare", elsewhere)
		return elsewhere
	}
	for _, tc := range []struct {
		name    string
		prepare func(t *testing.T, fixture *importGitFixture, elsewhere string)
	}{
		{name: "a second url", prepare: func(t *testing.T, fixture *importGitFixture, elsewhere string) {
			fixture.git(t, "config", "--add", "remote.origin.url", elsewhere)
		}},
		{name: "two pushurl entries, one of them origin itself", prepare: func(t *testing.T, fixture *importGitFixture, elsewhere string) {
			fixture.git(t, "config", "--add", "remote.origin.pushurl", fixture.origin)
			fixture.git(t, "config", "--add", "remote.origin.pushurl", elsewhere)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
			elsewhere := addElsewhere(t)
			tc.prepare(t, fixture, elsewhere)
			tools := stubImportTools(t, &importTools{})
			mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)}
			_, _, executeError := runPipelineImportTest(t, mock, "--directory", fixture.checkout)
			if executeError == nil || exitCodeFor(executeError) != exitBlocked ||
				!strings.Contains(executeError.Error(), "origin pushes to 2 URLs ("+fixture.origin+", "+elsewhere+")") {
				t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
			}
			if mock.convertCalls != 0 || len(tools.writingCalls()) != 0 || fixture.originRefs(t) != "refs/heads/main" ||
				runImportTestGit(t, elsewhere, "for-each-ref") != "" {
				t.Fatalf("a refusal comes before anything: convert %d, %v", mock.convertCalls, tools.writingCalls())
			}
		})
	}
}

func TestPipelineImportComparesPushAndFetchURLs(t *testing.T) {
	cases := []struct {
		fetch string
		push  string
		same  bool
	}{
		{"https://github.com/Acme/shop.git", "git@github.com:acme/shop", true},
		{"ssh://git@ssh.github.com:443/acme/shop.git", "https://github.com/acme/shop", true},
		{"https://github.com/acme/shop.git", "https://github.com/acme/other.git", false},
		{"ssh://git@git.example.com:2222/team/app.git", "git@git.example.com:team/app.git", false},
		{"ssh://git@git.example.com:2222/team/app.git", "ssh://git@git.example.com:2222/team/app", true},
		{"http://git.example.com:8080/team/app.git", "https://git.example.com/team/app.git", false},
		{"https://bitbucket.corp.example/scm/proj/repo.git", "ssh://git@bitbucket.corp.example:7999/proj/repo.git", true},
		{"https://bitbucket.corp.example/scm/proj/repo.git", "ssh://git@bitbucket.corp.example:7999/proj/other.git", false},
		{"https://gitlab.corp.example/team/app.git", "ssh://git@gitlab.corp.example:2222/team/app.git", true},
		{"https://gitlab.corp.example/team/app.git", "https://gitlab.corp.example/team/App.git", false},
		{"file:///srv/git/app.git", "/srv/git/app.git", true},
		{"file:///srv/git/app.git", "/srv/git/../git/app.git/", true},
		{"/srv/git/app.git", "/srv/git/other.git", false},
		{"/srv/git/app.git", "ssh://srv/git/app.git", false},
	}
	for _, tc := range cases {
		if got := importSameRepository(tc.fetch, tc.push, ""); got != tc.same {
			t.Errorf("importSameRepository(%q, %q) = %v, want %v", tc.fetch, tc.push, got, tc.same)
		}
	}
	t.Run("a port-only difference is refused", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		stubImportTools(t, &importTools{remoteURL: "ssh://git@git.example.com:2222/team/app.git",
			pushURL: "git@git.example.com:team/app.git"})
		_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", fixture.checkout)
		if executeError == nil || exitCodeFor(executeError) != exitBlocked ||
			!strings.Contains(executeError.Error(), "origin is fetched from ssh://git.example.com:2222/team/app.git but pushes "+
				"to git.example.com:team/app.git") {
			t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
		}
	})
	t.Run("file:// and the plain path of the same repository", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		fixture.git(t, "remote", "set-url", "origin", "file://"+fixture.origin)
		fixture.git(t, "config", "remote.origin.pushurl", fixture.origin)
		stubImportTools(t, &importTools{})
		if _, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", fixture.checkout); executeError != nil {
			t.Fatal(executeError)
		}
		if fixture.originRefs(t) != "refs/heads/ankra/import-github-actions\nrefs/heads/main" {
			t.Fatalf("origin = %s", fixture.originRefs(t))
		}
	})
}

func TestPipelineImportRedactsRemoteURLs(t *testing.T) {
	for _, tc := range []struct{ remoteURL, want string }{
		{"https://ghp_tokenvalue@github.com/acme/shop.git", "https://github.com/acme/shop.git"},
		{"https://bot:ghp_tokenvalue@github.com/acme/shop.git", "https://github.com/acme/shop.git"},
		{"ssh://ghp_tokenvalue@git.example.com:2222/team/app.git", "ssh://git.example.com:2222/team/app.git"},
		{"ghp_tokenvalue@git.example.com:team/app.git", "git.example.com:team/app.git"},
		{"https://ghp_tokenvalue@git.example.com/%zz", "<unparseable remote>"},
		{"/srv/git/app.git", "/srv/git/app.git"},
		{"file:///srv/git/app.git", "file:///srv/git/app.git"},
	} {
		if got := importRedactRemoteURL(tc.remoteURL); got != tc.want {
			t.Errorf("importRedactRemoteURL(%q) = %q, want %q", tc.remoteURL, got, tc.want)
		}
	}
	t.Run("a token as the user name is not printed", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		stubImportTools(t, &importTools{remoteURL: "https://github.com/acme/shop.git",
			pushURL: "https://ghp_tokenvalue@github.com/acme/other.git"})
		output, errorOutput, executeError := runPipelineImportTest(t,
			&pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)}, "--directory", fixture.checkout)
		if executeError == nil || !strings.Contains(executeError.Error(), "https://github.com/acme/other.git") {
			t.Fatalf("error = %v", executeError)
		}
		if strings.Contains(executeError.Error()+output+errorOutput, "ghp_tokenvalue") {
			t.Fatal("the token was printed")
		}
	})
}

func TestPipelineImportBlamesTheHookOnlyForAHookRefusal(t *testing.T) {
	fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
	// Husky v9: core.hooksPath points at .husky/_, whose pre-push runs the
	// project's hook and passes when there is none.
	if makeError := os.MkdirAll(filepath.Join(fixture.checkout, ".husky", "_"), 0o755); makeError != nil {
		t.Fatal(makeError)
	}
	writeImportHook(t, filepath.Join(fixture.checkout, ".husky", "_", "pre-push"), "exit 0\n")
	fixture.git(t, "config", "core.hooksPath", ".husky/_")
	tools := stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
	tools.beforePush = func() {
		// The repository is gone from origin's end, as with an expired token
		// or a deleted repository: git exits 128 before any status line.
		if renameError := os.Rename(fixture.origin, fixture.origin+".gone"); renameError != nil {
			t.Fatal(renameError)
		}
	}
	mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)}
	_, _, executeError := runPipelineImportTest(t, mock, "--directory", fixture.checkout)
	if executeError == nil || strings.Contains(executeError.Error(), "pre-push hook") ||
		!strings.Contains(executeError.Error(), "(exit status 128): fatal:") ||
		!strings.Contains(executeError.Error(), "nothing was pushed, and nothing on Ankra Pipelines was changed") {
		t.Fatalf("error = %v, want git's own error and no blame on the hook", executeError)
	}
	if mock.platformCalls() != 0 {
		t.Fatalf("platform calls = %d", mock.platformCalls())
	}
}

func TestPipelineImportCapsWhatAHookSays(t *testing.T) {
	fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
	writeImportHook(t, filepath.Join(fixture.checkout, ".git", "hooks", "pre-push"),
		"i=0\nwhile [ $i -lt 60 ]; do echo \"line $i $(printf '%0400d' 0)\" >&2; i=$((i+1)); done\nexit 1\n")
	stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
	_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
		"--directory", fixture.checkout)
	if executeError == nil || !strings.Contains(executeError.Error(), "your pre-push hook (.git/hooks/pre-push) refused the push") ||
		!strings.Contains(executeError.Error(), "(40 earlier lines left out)") || strings.Contains(executeError.Error(), "line 39 ") ||
		!strings.Contains(executeError.Error(), "line 59 ") || len(executeError.Error()) > 20*320+400 {
		t.Fatalf("error (%d characters) = %.400s", len(executeError.Error()), executeError)
	}
}

func TestPipelineImportReadsEveryPushStatusLine(t *testing.T) {
	const reference = "refs/heads/ankra/import-github-actions"
	porcelain := "To first.example:acme/shop.git\n*\tabc:" + reference + "\t[new branch]\nDone\n" +
		"To second.example:acme/shop.git\n!\tabc:" + reference + "\t[remote rejected] (pre-receive hook declined)\nDone\n"
	outcome := readImportPushOutcome(porcelain, reference)
	if !outcome.reached || len(outcome.statuses) != 2 || outcome.stale {
		t.Fatalf("outcome = %+v, want the created branch seen", outcome)
	}
	if rejected := readImportPushOutcome("!\tabc:"+reference+"\t[rejected] (stale info)\n", reference); rejected.reached ||
		!rejected.stale {
		t.Fatalf("outcome = %+v", rejected)
	}
}

func TestPipelineImportNeverReadsThroughALinkedDirectory(t *testing.T) {
	for _, arguments := range [][]string{{"--no-pull-request"}, {"--dry-run"}} {
		t.Run(arguments[0], func(t *testing.T) {
			root := repositoryWithFiles(t, "README.md")
			outside := t.TempDir()
			writeImportFiles(t, outside, "workflows/ci.yml")
			if linkError := os.Symlink(outside, filepath.Join(root, ".github")); linkError != nil {
				t.Fatal(linkError)
			}
			stubImportTools(t, &importTools{})
			mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)}
			_, _, executeError := runPipelineImportTest(t, mock, append([]string{"--directory", root}, arguments...)...)
			if executeError == nil || exitCodeFor(executeError) != exitBlocked ||
				!strings.Contains(executeError.Error(), root+"'s .github is a symbolic link (to "+outside+")") {
				t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
			}
			if mock.convertCalls != 0 {
				t.Fatal("a file outside the repository was sent to the platform")
			}
		})
	}
	t.Run("a linked workflow in the checkout is named as not compared", func(t *testing.T) {
		fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
		workflow := filepath.Join(fixture.checkout, ".github", "workflows", "ci.yml")
		if removeError := os.Remove(workflow); removeError != nil {
			t.Fatal(removeError)
		}
		if linkError := os.Symlink("../../README.md", workflow); linkError != nil {
			t.Fatal(linkError)
		}
		stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
		output, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", fixture.checkout, "--dry-run", "-o", "json")
		if executeError != nil {
			t.Fatal(executeError)
		}
		decoded := decodeImportResult(t, output)
		if fmt.Sprint(decoded["local_skipped"]) != "[.github/workflows/ci.yml]" ||
			!strings.Contains(fmt.Sprint(decoded["source_note"]), "This checkout's .github/workflows/ci.yml is a symbolic link "+
				"the import does not follow, so it was not compared with origin/main's.") {
			t.Fatalf("local_skipped = %v, source_note = %v", decoded["local_skipped"], decoded["source_note"])
		}
	})
}

func TestPipelineImportCleansUpItsReferenceWhenInterrupted(t *testing.T) {
	fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tools := stubImportTools(t, &importTools{})
	tools.afterFetch = cancel
	_, _ = fetchImportBase(ctx, fixture.checkout, "main")
	if leftover := fixture.git(t, "for-each-ref", "refs/ankra-import"); leftover != "" {
		t.Fatalf("an interrupted import left its reference behind: %s", leftover)
	}
}

func TestPipelineImportKeepsNoCopyWhenNothingIsReplaced(t *testing.T) {
	fixture := newImportGitFixture(t, ".github/workflows/ci.yml")
	stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
	mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions),
		repositories:      []client.PipelineRepository{{ID: "r1", Provider: "github", Owner: "acme", Name: "shop"}},
		currentDefinition: &client.PipelineDefinition{Source: "generated", SpecYAML: "kind: Pipeline\n"},
		putError:          errors.New("the pipeline cannot be planned")}
	output, _, executeError := runPipelineImportTest(t, mock, "--directory", fixture.checkout, "-o", "json")
	if executeError != nil {
		t.Fatal(executeError)
	}
	decoded := decodeImportResult(t, output)
	if decoded["definition_recorded"] != false || decoded["previous_definition_path"] != nil {
		t.Fatalf("definition_recorded = %v, previous_definition_path = %v", decoded["definition_recorded"],
			decoded["previous_definition_path"])
	}
	if kept, _ := os.ReadDir(filepath.Join(fixture.checkout, ".git", "ankra-import")); len(kept) != 0 {
		t.Fatalf("a copy was kept of a definition that was not replaced: %v", kept)
	}
}
