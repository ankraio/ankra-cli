package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const githubImportDefaultWaitTimeout = 30 * time.Minute

// githubImportPollInterval is how often --wait-for-forks asks the platform
// again. A variable so tests do not wait.
var githubImportPollInterval = 10 * time.Second

// githubImportSleep waits for the next round of --wait-for-forks, or for the
// command to be cancelled. A variable so tests do not wait.
var githubImportSleep = func(requestContext context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-requestContext.Done():
		return requestContext.Err()
	case <-timer.C:
		return nil
	}
}

func newApplicationImportGithubCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "github <repository-or-account-url>",
		Short: "Import applications from public GitHub repositories your GitHub connection does not own",
		Long: `Import applications from public GitHub repositories the organisation's GitHub
connection does not own: one repository (https://github.com/acme/api, acme/api)
or every public repository of an account (https://github.com/acme, acme).

Ankra builds an imported application from a repository in the connected
GitHub account: the account's own repository, or its fork of the source. The
command first previews the source, one row per repository, with its state:

  ready          the connected account holds it; importing registers it now
  fork_required  fork it into the connected account first (the fork link is shown)
  not_granted    the account holds it, but the GitHub App was not given it
                 (the installation settings link is shown)
  imported       an application of this organisation already builds it
  created        this run registered the application
  name_taken     the account holds an unrelated repository of the same name
  empty          the repository has no commits
  refused        Ankra could not register it; the row says why

With no selection, the command imports the repository named by the URL, or an
account's recommended repositories (those that carry a container recipe or an
application entry point), after asking; --yes skips the question, and with no
terminal to ask on and no --yes it only previews. --repository (repeatable)
and --all-recommended select explicitly and import without asking.

A repository that needs a fork or a grant stays selected: fork it (or grant
it), then run the command again, or pass --wait-for-forks to ask again every
10 seconds until every selected repository is imported or --timeout passes.
Running the same import again is safe: a repository already imported reports
imported.

Exit codes: 0 when every selected repository is imported, 9 when some still
wait on a fork or a grant, 5 when --wait-for-forks timed out, 1 when some
could not be imported, 3 when the import is not turned on for the
organisation. The import ships behind the github_import organisation feature
flag; ask Ankra support to enable it.`,
		Example: `  ankra application import github https://github.com/datum-cloud/cloud-portal
  ankra application import github https://github.com/datum-cloud
  ankra application import github datum-cloud --repository cloud-portal --repository api=datum-api
  ankra application import github datum-cloud --all-recommended --wait-for-forks --timeout 20m
  ankra application import github datum-cloud -o json`,
		Args: cobra.ExactArgs(1),
		RunE: runApplicationImportGithub,
	}
	command.Flags().String("credential", "", "GitHub credential name or ID (auto-detected when the organisation has one)")
	command.Flags().StringArray("repository", nil,
		"Source repository to import, as <name> or <name>=<application-name> (repeatable)")
	command.Flags().Bool("all-recommended", false, "Import every recommended repository of the source")
	command.Flags().BoolP("yes", "y", false, "Import the default selection without asking")
	command.Flags().Bool("wait-for-forks", false,
		"Ask again every 10 seconds until every selected repository is imported")
	command.Flags().Duration("timeout", githubImportDefaultWaitTimeout, "How long --wait-for-forks waits before giving up")
	registerStructuredOutputFlags(command)
	return command
}

// githubImportWaitingStates are the states a person's step on GitHub moves
// on: a fork, or a grant to the GitHub App.
var githubImportWaitingStates = map[string]bool{
	client.GithubImportStateForkRequired: true,
	client.GithubImportStateNotGranted:   true,
}

// githubImportSelectableStates are the states importing can still change.
var githubImportSelectableStates = map[string]bool{
	client.GithubImportStateReady:        true,
	client.GithubImportStateForkRequired: true,
	client.GithubImportStateNotGranted:   true,
}

func runApplicationImportGithub(command *cobra.Command, arguments []string) error {
	format, outputError := structuredFormatFromFlags(command)
	if outputError != nil {
		return outputError
	}
	isStructured := format != ""
	sourceURL := strings.TrimSpace(arguments[0])
	if sourceURL == "" {
		return withExitCode(exitUsage, errors.New("pass a GitHub repository or account URL"))
	}
	explicitSelections, selectionError := parseGithubImportRepositoryFlags(command)
	if selectionError != nil {
		return selectionError
	}
	isAllRecommended, _ := command.Flags().GetBool("all-recommended")
	isWaitingForForks, _ := command.Flags().GetBool("wait-for-forks")
	timeout, _ := command.Flags().GetDuration("timeout")
	if command.Flags().Changed("timeout") && !isWaitingForForks {
		return withExitCode(exitUsage, errors.New("--timeout applies to --wait-for-forks; pass both"))
	}
	if timeout <= 0 {
		return withExitCode(exitUsage, errors.New("--timeout must be positive"))
	}

	credential, credentialError := resolveGithubImportCredential(command)
	if credentialError != nil {
		return credentialError
	}

	requestContext := command.Context()
	if requestContext == nil {
		requestContext = context.Background()
	}
	selections := explicitSelections
	if len(explicitSelections) == 0 || isAllRecommended {
		preview, previewError := apiClient.PreviewGithubImport(requestContext, credential.Name, sourceURL)
		if previewError != nil {
			return githubImportRequestError("previewing the import", previewError)
		}
		if refusal := githubImportRefusalError(preview); refusal != nil {
			return refusal
		}
		previewOutput := command.OutOrStdout()
		if isStructured {
			previewOutput = command.ErrOrStderr()
		}
		if len(explicitSelections) == 0 && !isAllRecommended {
			_, _ = fmt.Fprintln(previewOutput, "Preview (nothing imported yet):")
			writeGithubImportTable(previewOutput, preview)
		}
		selections = mergeGithubImportSelections(explicitSelections,
			defaultGithubImportSelections(preview, isAllRecommended))
		if len(selections) == 0 {
			_, _ = fmt.Fprintln(command.ErrOrStderr(),
				"Nothing to import: no repository of the source is recommended and importable. "+
					"Name one with --repository <name>.")
			_, renderError := renderStructured(command, preview)
			return renderError
		}
		if len(explicitSelections) == 0 && !isAllRecommended {
			proceed, confirmError := confirmGithubImport(command, selections)
			if confirmError != nil {
				return confirmError
			}
			if !proceed {
				_, renderError := renderStructured(command, preview)
				return renderError
			}
		}
	}

	importRequest := client.ImportGithubRequest{
		RepositoryCredentialName: credential.Name,
		SourceURL:                sourceURL,
		Repositories:             selections,
	}
	result, importError := runGithubImport(command, requestContext, importRequest)
	if importError != nil {
		return importError
	}
	isTimedOut := false
	if isWaitingForForks {
		deadline := time.Now().Add(timeout)
		for countGithubImportWaiting(result) > 0 {
			if time.Now().Add(githubImportPollInterval).After(deadline) {
				isTimedOut = true
				break
			}
			_, _ = fmt.Fprintf(command.ErrOrStderr(),
				"Waiting for %d repositories to be forked or granted; asking again in %s.\n",
				countGithubImportWaiting(result), githubImportPollInterval)
			if sleepError := githubImportSleep(requestContext, githubImportPollInterval); sleepError != nil {
				return fmt.Errorf("waiting for forks: %w", sleepError)
			}
			result, importError = runGithubImport(command, requestContext, importRequest)
			if importError != nil {
				return importError
			}
		}
	}

	if rendered, renderError := renderStructured(command, result); renderError != nil {
		return renderError
	} else if !rendered {
		output := command.OutOrStdout()
		_, _ = fmt.Fprintln(output, "Import:")
		writeGithubImportTable(output, result)
	}
	return githubImportOutcome(result, isWaitingForForks, isTimedOut, timeout)
}

// parseGithubImportRepositoryFlags reads --repository <name>[=<application-name>].
func parseGithubImportRepositoryFlags(command *cobra.Command) ([]client.GithubImportSelection, error) {
	values, _ := command.Flags().GetStringArray("repository")
	selections := make([]client.GithubImportSelection, 0, len(values))
	for _, value := range values {
		repository, applicationName, hasName := strings.Cut(value, "=")
		repository = strings.TrimSpace(repository)
		applicationName = strings.TrimSpace(applicationName)
		if repository == "" || (hasName && applicationName == "") {
			return nil, withExitCode(exitUsage, fmt.Errorf(
				"--repository %q: expected <name> or <name>=<application-name>", value))
		}
		selections = append(selections, client.GithubImportSelection{Repository: repository, Name: applicationName})
	}
	return selections, nil
}

// resolveGithubImportCredential picks the GitHub credential the way
// `application add` does. The credential's account is where forks go, not
// the source's owner, so the source never decides it.
func resolveGithubImportCredential(command *cobra.Command) (client.Credential, error) {
	requestedCredential, _ := command.Flags().GetString("credential")
	requestedCredential = strings.TrimSpace(requestedCredential)
	if command.Flags().Changed("credential") && requestedCredential == "" {
		return client.Credential{}, withExitCode(exitUsage, errors.New("credential cannot be empty"))
	}
	githubProvider := "github"
	credentials, credentialsError := apiClient.ListCredentials(&githubProvider)
	if credentialsError != nil {
		return client.Credential{}, fmt.Errorf("listing GitHub credentials: %w", credentialsError)
	}
	if requestedCredential == "" {
		names := []string{}
		for _, credential := range credentials {
			if strings.EqualFold(credential.Provider, "github") {
				names = append(names, credential.Name)
			}
		}
		if len(names) > 1 {
			sort.Strings(names)
			return client.Credential{}, withExitCode(exitUsage, fmt.Errorf(
				"this organisation has several GitHub credentials (%s); pass --credential <name-or-id> "+
					"for the account the applications build from", strings.Join(names, ", ")))
		}
	}
	return selectApplicationCredential(credentials, "", requestedCredential)
}

// defaultGithubImportSelections is what the command imports when nothing is
// named: a repository source's one repository, or an account's recommended
// repositories, as long as importing can still change their state.
// isAllRecommended keeps to the recommended ones even for a repository source.
//
// The platform answers Source as it parsed the input: "owner" for an account
// and "owner/name" for one repository (a source it could not parse is a
// refusal, answered before this runs). So a repository source is an
// owner/name Source whose one row is that repository.
func defaultGithubImportSelections(preview *client.GithubImportResponse, isAllRecommended bool) []client.GithubImportSelection {
	isRepositorySource := len(preview.Repositories) == 1 &&
		strings.Count(preview.Source, "/") == 1 && !strings.Contains(preview.Source, ":") &&
		strings.EqualFold(preview.Repositories[0].Repository, preview.Source)
	selections := []client.GithubImportSelection{}
	for _, candidate := range preview.Repositories {
		if !githubImportSelectableStates[candidate.State] {
			continue
		}
		if candidate.IsRecommended || (isRepositorySource && !isAllRecommended) {
			selections = append(selections, client.GithubImportSelection{Repository: githubImportRepositoryName(candidate.Repository)})
		}
	}
	return selections
}

// mergeGithubImportSelections keeps the named selections (with their
// application names) and adds the defaults not already named.
func mergeGithubImportSelections(named []client.GithubImportSelection, defaults []client.GithubImportSelection) []client.GithubImportSelection {
	merged := append([]client.GithubImportSelection{}, named...)
	seen := map[string]bool{}
	for _, selection := range named {
		seen[strings.ToLower(githubImportRepositoryName(selection.Repository))] = true
	}
	for _, selection := range defaults {
		key := strings.ToLower(githubImportRepositoryName(selection.Repository))
		if !seen[key] {
			seen[key] = true
			merged = append(merged, selection)
		}
	}
	return merged
}

func githubImportRepositoryName(repository string) string {
	if index := strings.LastIndex(repository, "/"); index >= 0 {
		return repository[index+1:]
	}
	return repository
}

// confirmGithubImport asks before importing the default selection. It
// answers false, with no error, when there is no terminal and no --yes: the
// run was a preview. Everything goes to stderr so -o json stays parseable.
func confirmGithubImport(command *cobra.Command, selections []client.GithubImportSelection) (bool, error) {
	if yes, _ := command.Flags().GetBool("yes"); yes {
		return true, nil
	}
	names := make([]string, 0, len(selections))
	for _, selection := range selections {
		names = append(names, selection.Repository)
	}
	errorOutput := command.ErrOrStderr()
	if !promptIsInteractive(command.InOrStdin()) {
		_, _ = fmt.Fprintf(errorOutput,
			"\nPreview only. Re-run with --yes to import %s, or name repositories with --repository.\n",
			strings.Join(names, ", "))
		return false, nil
	}
	if promptError := confirmPrompt(command.InOrStdin(), errorOutput,
		fmt.Sprintf("\nImport %s? [y/N]: ", strings.Join(names, ", ")), false); promptError != nil {
		if errors.Is(promptError, errCancelled) {
			return false, promptError
		}
		return false, fmt.Errorf("reading the confirmation: %w", promptError)
	}
	return true, nil
}

func runGithubImport(command *cobra.Command, requestContext context.Context,
	importRequest client.ImportGithubRequest) (*client.GithubImportResponse, error) {
	result, importError := apiClient.ImportGithubApplications(requestContext, importRequest)
	if importError != nil {
		return nil, githubImportRequestError("importing", importError)
	}
	if refusal := githubImportRefusalError(result); refusal != nil {
		return nil, refusal
	}
	return result, nil
}

// githubImportRequestError names the dark flag on a 404: the platform keeps
// the routes invisible while the organisation's github_import flag is off.
func githubImportRequestError(action string, requestError error) error {
	var unexpected *client.UnexpectedResponseError
	if errors.As(requestError, &unexpected) && unexpected.StatusCode == 404 {
		return withExitCode(exitNotFound, errors.New(
			"the GitHub import is not turned on for this organisation (the github_import feature flag is off; "+
				"ask Ankra support to enable it) - check the selected organisation with `ankra org current`"))
	}
	return fmt.Errorf("%s: %w", action, requestError)
}

func githubImportRefusalError(response *client.GithubImportResponse) error {
	if response == nil {
		return errors.New("the platform returned an empty GitHub import response")
	}
	if len(response.Errors) == 0 {
		return nil
	}
	messages := make([]string, 0, len(response.Errors))
	for _, item := range response.Errors {
		if strings.TrimSpace(item.Message) != "" {
			messages = append(messages, item.Message)
		}
	}
	if len(messages) == 0 {
		messages = append(messages, "the platform refused the import")
	}
	return errors.New(strings.Join(messages, "; "))
}

func countGithubImportWaiting(response *client.GithubImportResponse) int {
	count := 0
	for _, candidate := range response.Repositories {
		if githubImportWaitingStates[candidate.State] {
			count++
		}
	}
	return count
}

// githubImportOutcome maps the import's states onto the exit-code contract.
func githubImportOutcome(response *client.GithubImportResponse, isWaitingForForks bool, isTimedOut bool, timeout time.Duration) error {
	failed := []string{}
	for _, candidate := range response.Repositories {
		switch candidate.State {
		case client.GithubImportStateRefused, client.GithubImportStateNameTaken, client.GithubImportStateEmpty:
			failed = append(failed, candidate.Repository+" ("+candidate.State+")")
		}
	}
	if len(failed) > 0 {
		return withExitCode(exitError, fmt.Errorf("not imported: %s", strings.Join(failed, ", ")))
	}
	waiting := countGithubImportWaiting(response)
	if waiting == 0 {
		return nil
	}
	if isTimedOut {
		return withExitCode(exitWaitTimeout, fmt.Errorf(
			"%d repositories were still not forked or granted after %s; run the import again once they are",
			waiting, timeout))
	}
	if !isWaitingForForks {
		return withExitCode(exitWaiting, fmt.Errorf(
			"%d repositories wait on a fork or a grant on GitHub; do the step shown, then run the import again "+
				"(or pass --wait-for-forks)", waiting))
	}
	return nil
}

// writeGithubImportTable prints the source, the account and one row per
// repository with what happens next.
func writeGithubImportTable(output io.Writer, response *client.GithubImportResponse) {
	_, _ = fmt.Fprintf(output, "  Source:  %s\n", response.Source)
	if response.Account != "" {
		_, _ = fmt.Fprintf(output, "  Account: %s (applications build from repositories here)\n", response.Account)
	}
	if len(response.Repositories) == 0 {
		_, _ = fmt.Fprintln(output, "  No public repositories.")
		return
	}
	writer := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(writer, "  REPOSITORY\tSTATE\tRECOMMENDED\tNEXT STEP")
	for _, candidate := range response.Repositories {
		_, _ = fmt.Fprintf(writer, "  %s\t%s\t%s\t%s\n", candidate.Repository, candidate.State,
			githubImportRecommendation(candidate), githubImportNextStep(candidate))
	}
	_ = writer.Flush()
	if response.IsTruncated {
		_, _ = fmt.Fprintln(output, "  The account has more public repositories than one preview lists; name others with --repository.")
	}
}

func githubImportRecommendation(candidate client.GithubImportCandidate) string {
	switch {
	case candidate.IsRecommended:
		return "yes"
	case candidate.Signals == nil:
		return "unknown"
	default:
		return "no"
	}
}

func githubImportNextStep(candidate client.GithubImportCandidate) string {
	switch candidate.State {
	case client.GithubImportStateReady:
		return "import builds " + candidate.ImportRepository
	case client.GithubImportStateForkRequired:
		return "fork it: " + candidate.ForkURL
	case client.GithubImportStateNotGranted:
		return "grant the GitHub App access: " + candidate.SettingsURL
	case client.GithubImportStateCreated, client.GithubImportStateImported:
		applicationID := ""
		if candidate.ApplicationID != nil {
			applicationID = " (" + *candidate.ApplicationID + ")"
		}
		return "application " + candidate.ApplicationName + applicationID
	default:
		return candidate.Message
	}
}
