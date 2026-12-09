package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ankra/internal/client"
)

type applicationAddMock struct {
	credentials         []client.Credential
	applicationResponse *client.CreateApplicationResponse
	applicationRequest  client.CreateApplicationRequest
	createError         error
	createCalls         int
	// listedProviders records the provider filter of every credential
	// listing, "" for an unfiltered one.
	listedProviders []string
}

// newApplicationAddMock is an add mock that succeeds: one available GitHub
// credential for the acme owner, and a created application.
func newApplicationAddMock() *applicationAddMock {
	applicationID := "application-id"
	acmeLogin := "acme"
	return &applicationAddMock{
		credentials: []client.Credential{
			{
				ID:           "credential-id",
				Name:         "github-acme",
				Provider:     "github",
				Available:    true,
				AccountLogin: &acmeLogin,
			},
		},
		applicationResponse: &client.CreateApplicationResponse{
			ID:     &applicationID,
			Errors: []client.ApplicationResourceError{},
		},
	}
}

func withApplicationAPIClient(t *testing.T, mockClient any) {
	t.Helper()
	previousClient := apiClient
	apiClient = adaptMockClient(mockClient)
	t.Cleanup(func() {
		apiClient = adaptMockClient(previousClient)
	})
}

func (mock *applicationAddMock) ListCredentials(provider *string) ([]client.Credential, error) {
	listedProvider := ""
	if provider != nil {
		listedProvider = *provider
	}
	mock.listedProviders = append(mock.listedProviders, listedProvider)
	return mock.credentials, nil
}

func (mock *applicationAddMock) CreateApplication(
	requestContext context.Context,
	applicationRequest client.CreateApplicationRequest,
) (*client.CreateApplicationResponse, error) {
	mock.createCalls++
	mock.applicationRequest = applicationRequest
	if mock.createError != nil {
		return nil, mock.createError
	}
	return mock.applicationResponse, nil
}

func TestParseGitHubRepositoryRemote(t *testing.T) {
	testCases := []struct {
		name              string
		remoteURL         string
		expectedOwner     string
		expectedName      string
		shouldReturnError bool
	}{
		{
			name:          "https",
			remoteURL:     "https://github.com/ankraio/ankra-cli.git",
			expectedOwner: "ankraio",
			expectedName:  "ankra-cli",
		},
		{
			name:          "scp_ssh",
			remoteURL:     "git@github.com:ankraio/ankra-cli.git",
			expectedOwner: "ankraio",
			expectedName:  "ankra-cli",
		},
		{
			name:          "ssh_url",
			remoteURL:     "ssh://git@github.com/ankraio/ankra-cli.git",
			expectedOwner: "ankraio",
			expectedName:  "ankra-cli",
		},
		{
			name:              "other_provider",
			remoteURL:         "git@gitlab.com:ankraio/ankra-cli.git",
			shouldReturnError: true,
		},
		{
			name:              "missing_owner",
			remoteURL:         "https://github.com/ankra-cli.git",
			shouldReturnError: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			owner, repositoryName, parseError := parseGitHubRepositoryRemote(testCase.remoteURL)
			if testCase.shouldReturnError {
				if parseError == nil {
					t.Fatal("expected an error")
				}
				return
			}
			if parseError != nil {
				t.Fatalf("parseGitHubRepositoryRemote() error = %v", parseError)
			}
			if owner != testCase.expectedOwner || repositoryName != testCase.expectedName {
				t.Errorf(
					"parseGitHubRepositoryRemote() = %s/%s, want %s/%s",
					owner,
					repositoryName,
					testCase.expectedOwner,
					testCase.expectedName,
				)
			}
		})
	}
}

func TestInspectLocalApplicationRepositoryUsesRemoteDefaultBranch(t *testing.T) {
	repositoryPath := createTestGitRepository(
		t,
		"feature/local-work",
		"git@github.com:acme/payments.git",
	)
	runTestGit(t, repositoryPath, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	nestedPath := filepath.Join(repositoryPath, "services", "api")
	if makeDirectoryError := os.MkdirAll(nestedPath, 0o755); makeDirectoryError != nil {
		t.Fatalf("create nested directory: %v", makeDirectoryError)
	}

	repository, inspectError := inspectLocalApplicationRepository(
		context.Background(),
		nestedPath,
		"origin",
		"",
	)
	if inspectError != nil {
		t.Fatalf("inspectLocalApplicationRepository() error = %v", inspectError)
	}
	if repository.Owner != "acme" || repository.Name != "payments" {
		t.Errorf("repository = %s/%s, want acme/payments", repository.Owner, repository.Name)
	}
	if repository.Branch != "main" {
		t.Errorf("branch = %q, want main", repository.Branch)
	}
}

func TestInspectLocalApplicationRepositoryIgnoresInheritedGitEnvironment(t *testing.T) {
	repositoryPath := createTestGitRepository(
		t,
		"main",
		"git@github.com:acme/payments.git",
	)
	hookRepositoryPath := createTestGitRepository(
		t,
		"master",
		"git@github.com:acme/unrelated.git",
	)

	// What `git commit` exports into .githooks/pre-commit: without stripping
	// these, every Git invocation below addresses the hook's repository no
	// matter which directory it was pointed at.
	t.Setenv("GIT_DIR", filepath.Join(hookRepositoryPath, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(hookRepositoryPath, ".git", "index"))
	t.Setenv("GIT_PREFIX", "")

	repository, inspectError := inspectLocalApplicationRepository(
		context.Background(),
		repositoryPath,
		"origin",
		"",
	)
	if inspectError != nil {
		t.Fatalf("inspectLocalApplicationRepository() error = %v", inspectError)
	}
	if repository.Owner != "acme" || repository.Name != "payments" {
		t.Errorf("repository = %s/%s, want acme/payments", repository.Owner, repository.Name)
	}
	if repository.Branch != "main" {
		t.Errorf("branch = %q, want main", repository.Branch)
	}

	_, outsideError := inspectLocalApplicationRepository(
		context.Background(),
		t.TempDir(),
		"origin",
		"",
	)
	if exitCodeFor(outsideError) != exitUsage {
		t.Errorf(
			"exit code outside a repository = %d, want %d: %v",
			exitCodeFor(outsideError),
			exitUsage,
			outsideError,
		)
	}
}

func TestInspectLocalApplicationRepositoryExitCodes(t *testing.T) {
	t.Run("missing_path", func(t *testing.T) {
		_, inspectError := inspectLocalApplicationRepository(
			context.Background(),
			filepath.Join(t.TempDir(), "missing"),
			"origin",
			"",
		)
		if exitCodeFor(inspectError) != exitNotFound {
			t.Errorf("exit code = %d, want %d: %v", exitCodeFor(inspectError), exitNotFound, inspectError)
		}
	})

	t.Run("not_a_repository", func(t *testing.T) {
		_, inspectError := inspectLocalApplicationRepository(
			context.Background(),
			t.TempDir(),
			"origin",
			"",
		)
		if exitCodeFor(inspectError) != exitUsage {
			t.Errorf("exit code = %d, want %d: %v", exitCodeFor(inspectError), exitUsage, inspectError)
		}
	})

	t.Run("git_not_installed", func(t *testing.T) {
		t.Setenv("PATH", "")
		_, inspectError := inspectLocalApplicationRepository(
			context.Background(),
			t.TempDir(),
			"origin",
			"",
		)
		if exitCodeFor(inspectError) != exitError {
			t.Errorf("exit code = %d, want %d: %v", exitCodeFor(inspectError), exitError, inspectError)
		}
		if inspectError == nil || !strings.Contains(inspectError.Error(), "execute git") {
			t.Errorf("error = %v, want preserved Git execution failure", inspectError)
		}
	})
}

// TestSelectApplicationCredentialKeepsAnUnavailableCredential pins that a
// credential marked down is still a candidate. Availability is one verdict
// over every repository every application binds to a credential, so one
// application whose repository the installation cannot reach used to hide the
// credential from `application add` entirely and refuse every new repository
// with "install the Ankra GitHub App" (ankra-ctsmd). Reachability is answered
// per repository instead, by credentialReachesRepository.
func TestSelectApplicationCredentialKeepsAnUnavailableCredential(t *testing.T) {
	acmeLogin := "acme"
	downState := "down"
	credentials := []client.Credential{{
		ID:           "credential-acme",
		Name:         "github-acme",
		Provider:     "github",
		Available:    false,
		State:        &downState,
		AccountLogin: &acmeLogin,
	}}
	selected, selectionError := selectApplicationCredential(credentials, "acme", "")
	if selectionError != nil {
		t.Fatalf("an unavailable credential is still a candidate, got error %v", selectionError)
	}
	if selected.ID != "credential-acme" {
		t.Errorf("selected credential = %q, want credential-acme", selected.ID)
	}
	selected, selectionError = selectApplicationCredential(credentials, "acme", "github-acme")
	if selectionError != nil {
		t.Fatalf("naming it explicitly is not refused either, got error %v", selectionError)
	}
	if selected.ID != "credential-acme" {
		t.Errorf("explicit credential = %q, want credential-acme", selected.ID)
	}
}

// TestSelectApplicationCredentialPrefersTheHealthyOwnerMatch pins that
// availability still ranks: two credentials for one owner are no longer
// ambiguous when only one of them is healthy.
func TestSelectApplicationCredentialPrefersTheHealthyOwnerMatch(t *testing.T) {
	acmeLogin := "acme"
	credentials := []client.Credential{
		{ID: "credential-down", Name: "github-down", Provider: "github", Available: false, AccountLogin: &acmeLogin},
		{ID: "credential-up", Name: "github-up", Provider: "github", Available: true, AccountLogin: &acmeLogin},
	}
	selected, selectionError := selectApplicationCredential(credentials, "acme", "")
	if selectionError != nil {
		t.Fatalf("selectApplicationCredential() error = %v", selectionError)
	}
	if selected.ID != "credential-up" {
		t.Errorf("selected credential = %q, want credential-up", selected.ID)
	}
}

// TestInstallationSettingsURL pins the page the refusal points at: a personal
// account's installations live under the user's settings, an organisation's
// under the organisation's, and an installation with no stored id gets the
// account's list rather than a wrong deep link.
func TestInstallationSettingsURL(t *testing.T) {
	login := "acme"
	organisation := "Organization"
	user := "User"
	installation := 145425934
	cases := []struct {
		name       string
		credential client.Credential
		want       string
	}{
		{"personal", client.Credential{AccountLogin: &login, AccountType: &user, InstallationID: &installation},
			"https://github.com/settings/installations/145425934"},
		{"organisation", client.Credential{AccountLogin: &login, AccountType: &organisation, InstallationID: &installation},
			"https://github.com/organizations/acme/settings/installations/145425934"},
		{"no id", client.Credential{AccountLogin: &login, AccountType: &user},
			"https://github.com/settings/installations"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := installationSettingsURL(testCase.credential); got != testCase.want {
				t.Errorf("installationSettingsURL() = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestSelectApplicationCredential(t *testing.T) {
	acmeLogin := "acme"
	otherLogin := "other"
	credentials := []client.Credential{
		{
			ID:           "credential-acme",
			Name:         "github-acme",
			Provider:     "github",
			Available:    true,
			AccountLogin: &acmeLogin,
		},
		{
			ID:           "credential-other",
			Name:         "github-other",
			Provider:     "github",
			Available:    true,
			AccountLogin: &otherLogin,
		},
	}

	selectedCredential, selectionError := selectApplicationCredential(credentials, "acme", "")
	if selectionError != nil {
		t.Fatalf("selectApplicationCredential() error = %v", selectionError)
	}
	if selectedCredential.ID != "credential-acme" {
		t.Errorf("selected credential = %q, want credential-acme", selectedCredential.ID)
	}

	selectedCredential, selectionError = selectApplicationCredential(
		credentials,
		"unmatched-owner",
		"credential-other",
	)
	if selectionError != nil {
		t.Fatalf("selectApplicationCredential() explicit error = %v", selectionError)
	}
	if selectedCredential.ID != "credential-other" {
		t.Errorf("explicit credential = %q, want credential-other", selectedCredential.ID)
	}

	_, selectionError = selectApplicationCredential(credentials, "unmatched-owner", "")
	if selectionError == nil || !strings.Contains(selectionError.Error(), "--credential") {
		t.Errorf("ambiguous selection error = %v, want --credential guidance", selectionError)
	}
	if exitCodeFor(selectionError) != exitUsage {
		t.Errorf("ambiguous selection exit code = %d, want %d", exitCodeFor(selectionError), exitUsage)
	}

	// An explicitly named credential is no longer refused for being globally
	// unavailable: that verdict spans every repository every application
	// binds to it, and whether it can read THIS repository is answered by
	// credentialReachesRepository (ankra-ctsmd).
	downState := "down"
	selectedCredential, selectionError = selectApplicationCredential(
		[]client.Credential{
			{
				ID:        "unavailable-credential",
				Name:      "github-unavailable",
				Provider:  "github",
				Available: false,
				State:     &downState,
			},
		},
		"acme",
		"unavailable-credential",
	)
	if selectionError != nil {
		t.Fatalf("explicitly named unavailable credential = %v, want it selected", selectionError)
	}
	if selectedCredential.ID != "unavailable-credential" {
		t.Errorf("selected credential = %q, want unavailable-credential", selectedCredential.ID)
	}
}

func TestApplicationAddCommand(t *testing.T) {
	repositoryPath := createTestGitRepository(
		t,
		"main",
		"https://github.com/acme/payments.git",
	)
	applicationID := "application-id"
	acmeLogin := "acme"
	mockClient := &applicationAddMock{
		credentials: []client.Credential{
			{
				ID:           "credential-id",
				Name:         "github-acme",
				Provider:     "github",
				Available:    true,
				AccountLogin: &acmeLogin,
			},
		},
		applicationResponse: &client.CreateApplicationResponse{
			ID:     &applicationID,
			Errors: []client.ApplicationResourceError{},
		},
	}
	previousClient := apiClient
	apiClient = adaptMockClient(mockClient)
	t.Cleanup(func() {
		apiClient = adaptMockClient(previousClient)
	})

	applicationCommand := newApplicationCommand()
	var output bytes.Buffer
	applicationCommand.SetOut(&output)
	applicationCommand.SetErr(&output)
	applicationCommand.SetArgs([]string{"add", repositoryPath})
	if executeError := applicationCommand.Execute(); executeError != nil {
		t.Fatalf("application add error = %v", executeError)
	}

	if mockClient.applicationRequest.Name != "payments" {
		t.Errorf("application name = %q, want payments", mockClient.applicationRequest.Name)
	}
	if mockClient.applicationRequest.RepositoryCredentialName != "github-acme" {
		t.Errorf(
			"credential name = %q, want github-acme",
			mockClient.applicationRequest.RepositoryCredentialName,
		)
	}
	if mockClient.applicationRequest.RepositoryOwner != "acme" ||
		mockClient.applicationRequest.RepositoryName != "payments" {
		t.Errorf(
			"repository = %s/%s, want acme/payments",
			mockClient.applicationRequest.RepositoryOwner,
			mockClient.applicationRequest.RepositoryName,
		)
	}
	if mockClient.applicationRequest.RepositoryBranch != "main" {
		t.Errorf(
			"repository branch = %q, want main",
			mockClient.applicationRequest.RepositoryBranch,
		)
	}
	if !strings.Contains(output.String(), "Application added successfully.") ||
		!strings.Contains(output.String(), applicationID) {
		t.Errorf("output = %q", output.String())
	}
}

func TestApplicationAddCommandStructuredOutput(t *testing.T) {
	repositoryPath := createTestGitRepository(
		t,
		"main",
		"https://github.com/acme/payments.git",
	)
	applicationID := "application-id"
	mockClient := &applicationAddMock{
		credentials: []client.Credential{
			{
				ID:        "credential-id",
				Name:      "github-acme",
				Provider:  "github",
				Available: true,
			},
		},
		applicationResponse: &client.CreateApplicationResponse{
			ID:     &applicationID,
			Errors: []client.ApplicationResourceError{},
		},
	}
	previousClient := apiClient
	apiClient = adaptMockClient(mockClient)
	t.Cleanup(func() {
		apiClient = adaptMockClient(previousClient)
	})

	applicationCommand := newApplicationCommand()
	var output bytes.Buffer
	applicationCommand.SetOut(&output)
	applicationCommand.SetErr(&output)
	applicationCommand.SetArgs([]string{"add", repositoryPath, "-o", "json"})
	if executeError := applicationCommand.Execute(); executeError != nil {
		t.Fatalf("application add error = %v", executeError)
	}

	var result applicationAddOutput
	if decodeError := json.Unmarshal(output.Bytes(), &result); decodeError != nil {
		t.Fatalf("structured output is not JSON: %v\n%s", decodeError, output.String())
	}
	if result.ID != applicationID || result.Repository != "acme/payments" {
		t.Errorf("structured output = %+v", result)
	}
	if strings.Contains(output.String(), "successfully") {
		t.Errorf("structured output contains human text: %q", output.String())
	}
}

func TestApplicationAddCommandRejectsInvalidOutputBeforeCreating(t *testing.T) {
	mockClient := &applicationAddMock{}
	previousClient := apiClient
	apiClient = adaptMockClient(mockClient)
	t.Cleanup(func() {
		apiClient = adaptMockClient(previousClient)
	})

	applicationCommand := newApplicationCommand()
	applicationCommand.SetArgs([]string{"add", ".", "-o", "xml"})
	executeError := applicationCommand.Execute()
	if executeError == nil {
		t.Fatal("expected invalid output format to fail")
	}
	if mockClient.createCalls != 0 {
		t.Errorf("CreateApplication() calls = %d, want 0", mockClient.createCalls)
	}
}

func TestApplicationAddCommandMapsEveryRegistryFlag(t *testing.T) {
	repositoryPath := createTestGitRepository(
		t,
		"main",
		"https://github.com/acme/payments.git",
	)
	mockClient := newApplicationAddMock()

	applicationCommand := newApplicationCommand()
	var output bytes.Buffer
	applicationCommand.SetOut(&output)
	applicationCommand.SetErr(&output)
	applicationCommand.SetArgs([]string{
		"add", repositoryPath,
		"--registry-url", " oci://artifact.example.com/commerce ",
		"--registry-credential", "example-harbor",
		"--registry-api-url", "https://artifact.example.com",
		"--registry-pull-secret", "harbor-pull",
		"--registry-username-secret", "HARBOR_USERNAME",
		"--registry-password-secret", "HARBOR_PASSWORD",
		"--registry-manage-actions-secrets",
	})
	withApplicationAPIClient(t, mockClient)
	if executeError := applicationCommand.Execute(); executeError != nil {
		t.Fatalf("application add error = %v", executeError)
	}

	declaration := mockClient.applicationRequest.ImageRegistry
	if declaration == nil {
		t.Fatal("the declaration must ride along with the create request")
	}
	if declaration.URL != "oci://artifact.example.com/commerce" {
		t.Errorf("url = %q, want it trimmed", declaration.URL)
	}
	if declaration.CredentialName != "example-harbor" || declaration.APIURL != "https://artifact.example.com" ||
		declaration.PullSecretName != "harbor-pull" || declaration.UsernameSecretName != "HARBOR_USERNAME" ||
		declaration.PasswordSecretName != "HARBOR_PASSWORD" || !declaration.ManageActionsSecrets {
		t.Errorf("declaration = %+v", declaration)
	}
	if !strings.Contains(output.String(), "oci://artifact.example.com/commerce") {
		t.Errorf("the declared registry is not reported: %q", output.String())
	}
}

// An application added without --registry-url publishes to the organisation's
// own Ankra registry project. The key is omitted entirely rather than sent
// empty: an empty declaration would name a registry with no host.
//
// The command says which registry that is. It used to print nothing at all,
// which is what PLA-825 reported: an organisation that also runs its own
// Harbor had no way to see the choice had been made for it, and found out
// from a build workflow logging in to the wrong registry.
func TestApplicationAddCommandOmitsTheRegistryWhenUndeclared(t *testing.T) {
	repositoryPath := createTestGitRepository(
		t,
		"main",
		"https://github.com/acme/payments.git",
	)
	mockClient := newApplicationAddMock()

	applicationCommand := newApplicationCommand()
	var output bytes.Buffer
	applicationCommand.SetOut(&output)
	applicationCommand.SetErr(&output)
	applicationCommand.SetArgs([]string{"add", repositoryPath})
	withApplicationAPIClient(t, mockClient)
	if executeError := applicationCommand.Execute(); executeError != nil {
		t.Fatalf("application add error = %v", executeError)
	}

	if mockClient.applicationRequest.ImageRegistry != nil {
		t.Errorf("undeclared registry must stay nil, got %+v", mockClient.applicationRequest.ImageRegistry)
	}
	encoded, marshalError := json.Marshal(mockClient.applicationRequest)
	if marshalError != nil {
		t.Fatalf("marshalling the request: %v", marshalError)
	}
	if strings.Contains(string(encoded), "image_registry") {
		t.Errorf("the key must be omitted entirely, got %s", encoded)
	}
	if !strings.Contains(output.String(), "Registry:") {
		t.Errorf("the defaulted registry must be named, not left silent: %q", output.String())
	}
	if !strings.Contains(output.String(), "Ankra registry project") {
		t.Errorf("the default is the organisation's Ankra registry and must be named as such: %q", output.String())
	}
	// Named by what it IS, never by a host the CLI was not told: the create
	// response carries an id and errors only, so printing a hardcoded host
	// would assert as fact the very thing this notice exists to stop being
	// guessed at.
	if strings.Contains(output.String(), ankraRegistryHost) {
		t.Errorf("the notice must not assert a registry host the CLI was never told: %q", output.String())
	}
	if !strings.Contains(output.String(), "--registry-url") {
		t.Errorf("the notice must name the flag that overrides the default: %q", output.String())
	}
}

// The other --registry-* flags only mean something alongside a URL, so
// passing one without it is a usage error rather than a half declaration.
func TestApplicationAddCommandRefusesRegistryFlagsWithoutURL(t *testing.T) {
	for _, flagAndValue := range [][]string{
		{"--registry-credential", "example-harbor"},
		{"--registry-api-url", "https://artifact.example.com"},
		{"--registry-pull-secret", "harbor-pull"},
		{"--registry-username-secret", "HARBOR_USERNAME"},
		{"--registry-password-secret", "HARBOR_PASSWORD"},
		{"--registry-manage-actions-secrets"},
	} {
		t.Run(flagAndValue[0], func(t *testing.T) {
			mockClient := newApplicationAddMock()
			applicationCommand := newApplicationCommand()
			applicationCommand.SetArgs(append([]string{"add", "."}, flagAndValue...))
			withApplicationAPIClient(t, mockClient)
			executeError := applicationCommand.Execute()
			if executeError == nil {
				t.Fatalf("expected %s without --registry-url to fail", flagAndValue[0])
			}
			if exitCodeFor(executeError) != exitUsage {
				t.Errorf("exit code = %d, want %d", exitCodeFor(executeError), exitUsage)
			}
			if mockClient.createCalls != 0 {
				t.Errorf("CreateApplication() calls = %d, want 0", mockClient.createCalls)
			}
		})
	}
}

func TestApplicationAddCommandRejectsAnEmptyRegistryURL(t *testing.T) {
	mockClient := newApplicationAddMock()
	applicationCommand := newApplicationCommand()
	applicationCommand.SetArgs([]string{"add", ".", "--registry-url", "  "})
	withApplicationAPIClient(t, mockClient)
	executeError := applicationCommand.Execute()
	if executeError == nil {
		t.Fatal("expected an empty --registry-url to fail")
	}
	if exitCodeFor(executeError) != exitUsage {
		t.Errorf("exit code = %d, want %d", exitCodeFor(executeError), exitUsage)
	}
	if mockClient.createCalls != 0 {
		t.Errorf("CreateApplication() calls = %d, want 0", mockClient.createCalls)
	}
}

func TestApplicationCreationError(t *testing.T) {
	creationError := applicationCreationError([]client.ApplicationResourceError{
		{
			Name: "payments",
			Kind: "application",
			Errors: []client.ApplicationErrorItem{
				{Key: "name", Message: "Application already exists."},
			},
		},
	})
	if creationError.Error() != "Application already exists." {
		t.Errorf("applicationCreationError() = %v", creationError)
	}
}

func createTestGitRepository(t *testing.T, branchName string, remoteURL string) string {
	t.Helper()
	if _, lookupError := exec.LookPath("git"); lookupError != nil {
		t.Skip("git is not installed")
	}
	repositoryPath := filepath.Join(t.TempDir(), "repository")
	runExternalCommand(t, "git", "init", "--initial-branch", branchName, repositoryPath)
	runTestGit(t, repositoryPath, "remote", "add", "origin", remoteURL)
	return repositoryPath
}

func runTestGit(t *testing.T, repositoryPath string, arguments ...string) {
	t.Helper()
	commandArguments := append([]string{"-C", repositoryPath}, arguments...)
	runExternalCommand(t, "git", commandArguments...)
}

func runExternalCommand(
	t *testing.T,
	commandName string,
	arguments ...string,
) {
	t.Helper()
	command := exec.Command(commandName, arguments...)
	// Without this the temp repository these helpers build would be created
	// and mutated inside whatever repository the test runner inherited from —
	// `git commit` exports GIT_DIR and GIT_INDEX_FILE into the pre-commit hook.
	command.Env = gitEnvironment()
	if commandOutput, commandError := command.CombinedOutput(); commandError != nil {
		t.Fatalf("%s failed: %v\n%s", commandName, commandError, commandOutput)
	}
}
