package cmd

// `ankra pipeline repositories …` (ankra-vn0bd.4.2, WS-D item D2): the CLI
// surface over the organisation-scoped routes cluster PRs #2490 and #2509
// added - POST/GET/DELETE /org/pipelines/repositories[/{repository_id}]
// (go/internal/pipelineapi/repositories.go) - which connect a bare Git
// repository to Ankra Pipelines (optionally linking an application and a CI
// cluster override), list what the organisation has connected, read one by
// id, and disconnect one.
//
// These four routes address the organisation alone, not one already-linked
// pipeline: unlike every other `ankra pipeline …` command (cmd/pipeline.go
// and its siblings) there is no --application/--repository selector here.
// Once connected, a repository is addressed the usual way -
// `ankra pipeline get --repository <id>` and friends, or
// `ankra application pipeline …` once it is linked to an application.
//
// There is still no `ankra application pipeline connect` alias: --application
// on connect names an id the caller already has (an application does not
// resolve itself), and an application already on Ankra links to its own
// repository automatically through the scheduler's own onboarding writer
// (enginekit/pipelineonboard.Onboard) - this route is for a bare repository
// or a repository connected ahead of the application that will use it.
//
// Re-read the merged handlers (go/internal/pipelineapi/repositories.go,
// go/internal/usecase/pipelines/repositories.go) before widening this surface
// further; this comment is not a promise of what they carry today.

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// pipelineRepositoryProviderHelp documents the accepted --provider values.
const pipelineRepositoryProviderHelp = "Repository provider: github, gitlab, or bitbucket"

// normalisePipelineRepositoryProvider translates the CLI-friendly
// "bitbucket" spelling to the wire value the server's provider vocabulary
// uses (enginekit/pipelinerun.ProviderBitbucketCloud = "bitbucket_cloud").
// Every other value, known or not, passes through unchanged so the server's
// own 422 names the ones that are not valid - the vocabulary
// (pipelinerun.IsKnownProvider) is not duplicated client-side.
func normalisePipelineRepositoryProvider(provider string) string {
	if provider == "bitbucket" {
		return "bitbucket_cloud"
	}
	return provider
}

func newPipelineRepositoriesCommand() *cobra.Command {
	repositoriesCommand := &cobra.Command{
		Use:     "repositories",
		Aliases: []string{"repos"},
		Short:   "Manage the organisation's connected pipeline repositories",
		Long: `Connect a bare Git repository to Ankra Pipelines, list what the
organisation has connected, read one by id, and disconnect one.

A connected repository is what a push, pull request or tag webhook resolves
against to start a run. Connecting one here does not require an Ankra
application - use it for a repository with no application (docs, website,
values repos) or before one exists; an application already on Ankra links to
its own repository automatically.`,
	}
	repositoriesCommand.AddCommand(
		newPipelineRepositoriesListCommand(),
		newPipelineRepositoriesGetCommand(),
		newPipelineRepositoriesConnectCommand(),
		newPipelineRepositoriesDisconnectCommand(),
		newPipelineRepositoriesSetClusterCommand(),
		newPipelineRepositoriesSetModeCommand(),
		newPipelineRepositoriesSetAutomaticRerunCommand(),
		newPipelineRepositoriesSetActionCacheCommand(),
		newPipelineRepositoriesSetCarProofCommand(),
		newPipelineRepositoriesSetContinuousFailureFixCommand(),
	)
	return repositoriesCommand
}

func newPipelineRepositoriesListCommand() *cobra.Command {
	listCommand := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List the organisation's connected pipeline repositories",
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runPipelineRepositoriesList(command)
		},
	}
	listCommand.Flags().String("provider", "", pipelineRepositoryProviderHelp+" (filter)")
	listCommand.Flags().String("cursor", "", "Page cursor from a previous listing's next_cursor")
	listCommand.Flags().Int("limit", 0, "Maximum number of repositories to return (server default 50, max 100)")
	registerStructuredOutputFlags(listCommand)
	return listCommand
}

func runPipelineRepositoriesList(command *cobra.Command) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	provider, _ := command.Flags().GetString("provider")
	cursor, _ := command.Flags().GetString("cursor")
	limit, _ := command.Flags().GetInt("limit")

	page, listError := apiClient.ListPipelineRepositories(command.Context(), client.ListPipelineRepositoriesOptions{
		Provider: normalisePipelineRepositoryProvider(strings.TrimSpace(provider)),
		Cursor:   strings.TrimSpace(cursor),
		Limit:    limit,
	})
	if listError != nil {
		return listError
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, page)
	}
	if len(page.Repositories) == 0 {
		_, _ = fmt.Fprintln(command.OutOrStdout(),
			"No pipeline repositories connected. Connect one with 'ankra pipeline repositories connect'.")
		return nil
	}
	renderPipelineRepositoryTable(command.OutOrStdout(), page.Repositories)
	if page.NextCursor != nil {
		_, _ = fmt.Fprintf(command.ErrOrStderr(),
			"\nMore repositories available: pass --cursor %s to see the next page.\n", *page.NextCursor)
	}
	return nil
}

func renderPipelineRepositoryTable(out io.Writer, repositories []client.PipelineRepository) {
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"ID", "PROVIDER", "REPOSITORY", "DEFAULT BRANCH", "MODE", "APPLICATION", "CI CLUSTER", "CREATED"})
	for _, repository := range repositories {
		writer.AppendRow(table.Row{
			repository.ID,
			repository.Provider,
			repository.Owner + "/" + repository.Name,
			repository.DefaultBranch,
			pipelineRepositoryMode(repository.WorkspacesOnly),
			pipelineOptionalString(repository.ApplicationID),
			pipelineOptionalString(repository.ClusterID),
			formatTimeAgo(repository.CreatedAt),
		})
	}
	writer.Render()
}

func newPipelineRepositoriesGetCommand() *cobra.Command {
	getCommand := &cobra.Command{
		Use:   "get <repository-id>",
		Short: "Show a connected pipeline repository",
		Long: `Show one connected repository by id.

There is no lookup by owner/name yet, only by id - run
'ankra pipeline repositories list' to find it.`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runPipelineRepositoriesGet(command, arguments[0])
		},
	}
	registerStructuredOutputFlags(getCommand)
	return getCommand
}

func runPipelineRepositoriesGet(command *cobra.Command, repositoryID string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	repositoryID = strings.TrimSpace(repositoryID)
	if !looksLikeUUID(repositoryID) {
		return withExitCode(exitUsage, fmt.Errorf(
			"%q is not a repository id - there is no lookup by owner/name yet, "+
				"run 'ankra pipeline repositories list' to find it", repositoryID))
	}
	repository, getError := apiClient.GetPipelineRepository(command.Context(), repositoryID)
	if getError != nil {
		return getError
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, repository)
	}
	printPipelineRepository(command.OutOrStdout(), repository)
	_, _ = fmt.Fprintf(command.OutOrStdout(), "  Fix suggested:  %s\n", pipelineFixSuggestionLine(repository))
	return nil
}

func printPipelineRepository(out io.Writer, repository *client.PipelineRepository) {
	credentialName := repository.CredentialName
	if credentialName == "" {
		credentialName = "-"
	}
	_, _ = fmt.Fprintf(out, "Repository:     %s/%s\n", repository.Owner, repository.Name)
	_, _ = fmt.Fprintf(out, "  ID:             %s\n", repository.ID)
	_, _ = fmt.Fprintf(out, "  Provider:       %s\n", repository.Provider)
	_, _ = fmt.Fprintf(out, "  Credential:     %s\n", credentialName)
	_, _ = fmt.Fprintf(out, "  Default branch: %s\n", repository.DefaultBranch)
	_, _ = fmt.Fprintf(out, "  Mode:           %s\n", pipelineRepositoryMode(repository.WorkspacesOnly))
	_, _ = fmt.Fprintf(out, "  Auto re-run:    %s\n", pipelineRepositoryOnOff(repository.AutomaticInfrastructureRerun))
	_, _ = fmt.Fprintf(out, "  Action cache:   %s\n", pipelineRepositoryOnOff(repository.ActionCache))
	_, _ = fmt.Fprintf(out, "  Car proof:      %s\n", pipelineOptionalString(repository.CarProof))
	_, _ = fmt.Fprintf(out, "  Failure fix:    %s\n", pipelineOptionalString(repository.ContinuousFailureFix))
	_, _ = fmt.Fprintf(out, "  Application:    %s\n", pipelineOptionalString(repository.ApplicationID))
	_, _ = fmt.Fprintf(out, "  CI cluster:     %s\n", pipelineOptionalString(repository.ClusterID))
	_, _ = fmt.Fprintf(out, "  Created:        %s\n", formatTimeAgo(repository.CreatedAt))
	_, _ = fmt.Fprintf(out, "  Updated:        %s\n", formatTimeAgo(repository.UpdatedAt))
}

// pipelineRepositoryMode names a repository's connection mode: "pipelines"
// for an ordinary pipeline repository, "workspaces only" for one connected
// for Ankra Workspaces alone, and "-" when the platform predates the mode.
func pipelineRepositoryMode(isWorkspacesOnly *bool) string {
	switch {
	case isWorkspacesOnly == nil:
		return "-"
	case *isWorkspacesOnly:
		return "workspaces only"
	default:
		return "pipelines"
	}
}

// pipelineRepositoryOnOff names a repository's on/off setting, such
// as its automatic infrastructure re-run or its action cache: "on", "off", or
// "-" when the platform predates the setting.
func pipelineRepositoryOnOff(isOn *bool) string {
	switch {
	case isOn == nil:
		return "-"
	case *isOn:
		return "on"
	default:
		return "off"
	}
}

func newPipelineRepositoriesConnectCommand() *cobra.Command {
	connectCommand := &cobra.Command{
		Use:   "connect",
		Short: "Connect a Git repository to Ankra Pipelines",
		Long: `Connect a bare Git repository to Ankra Pipelines: a push, pull request or
tag webhook on it can then start a run.

Connecting a repository that is already connected does not create a second
row or refresh the first - the platform refuses with the existing
repository's id named in the error, so a setup script that runs this
unconditionally can still learn the id it has either way.

--application links the repository to an application already in this
organisation (by id) without changing that application's own pipeline
source - it is refused (422) for an application outside the organisation.
--cluster (a cluster name or id, the same as 'set-cluster' takes) overrides
the organisation's declared CI cluster ('ankra ci-settings' /
GET /org/ci-settings) for just this repository's pipelines - it is refused
(422) for a cluster outside the organisation, or one whose agent has not
advertised it can run pipeline steps.

For a GitHub repository, the committed .ankra/pipeline.yaml on the default
branch (read through --credential) is recorded as the definition of record in
the same call when it parses. A repository with no committed file, or on
another provider, connects with no definition - store one with
'ankra pipeline definition put --repository <id> <file>'. Running connect a
second time will not pick up a file committed since, because an already-
connected repository is refused rather than re-read (see above); disconnect
the repository and connect it again to force a fresh read.

--workspaces-only connects the repository for Ankra Workspaces alone
('ankra exec', 'ankra workspace'): its committed pipeline file is not read,
no definition is recorded, no push, pull request, tag, schedule or manual
dispatch starts a run, and no commit status or check run is posted. Use it
for a repository whose pipeline already runs somewhere else. Switch an
already-connected repository with 'ankra pipeline repositories set-mode'.`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runPipelineRepositoriesConnect(command)
		},
	}
	connectCommand.Flags().String("provider", "", pipelineRepositoryProviderHelp)
	connectCommand.Flags().String("owner", "", "Repository owner or organisation")
	connectCommand.Flags().String("name", "", "Repository name")
	connectCommand.Flags().String("credential", "",
		"Organisation Git credential used to read the repository; omit to connect without reading the committed pipeline file")
	connectCommand.Flags().String("default-branch", "", "Branch the pipeline file is read from (default: main)")
	connectCommand.Flags().String("application", "", "Application id to link this repository to (optional; must belong to this organisation)")
	connectCommand.Flags().String("cluster", "", "Cluster name or id to run this repository's pipelines on, overriding the organisation default (optional; its agent must support pipeline steps)")
	connectCommand.Flags().Bool("workspaces-only", false,
		"Connect for Ankra Workspaces only: no pipeline runs, commit statuses or check runs, and the pipeline file is not read")
	_ = connectCommand.MarkFlagRequired("provider")
	_ = connectCommand.MarkFlagRequired("owner")
	_ = connectCommand.MarkFlagRequired("name")
	registerStructuredOutputFlags(connectCommand)
	return connectCommand
}

func runPipelineRepositoriesConnect(command *cobra.Command) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	provider, _ := command.Flags().GetString("provider")
	owner, _ := command.Flags().GetString("owner")
	name, _ := command.Flags().GetString("name")
	credentialName, _ := command.Flags().GetString("credential")
	defaultBranch, _ := command.Flags().GetString("default-branch")
	applicationID, _ := command.Flags().GetString("application")
	clusterNameOrID, _ := command.Flags().GetString("cluster")
	isWorkspacesOnly, _ := command.Flags().GetBool("workspaces-only")
	// The platform takes only a cluster id here, so a name is resolved the
	// way 'set-cluster' resolves it; sent raw, a name came back as "Cluster
	// not found in this organisation".
	clusterID := ""
	if trimmed := strings.TrimSpace(clusterNameOrID); trimmed != "" {
		resolved, resolveError := resolveClusterID(trimmed)
		if resolveError != nil {
			return resolveError
		}
		clusterID = resolved
	}

	result, connectError := apiClient.ConnectPipelineRepository(command.Context(), client.ConnectPipelineRepositoryRequest{
		Provider:       normalisePipelineRepositoryProvider(strings.TrimSpace(provider)),
		Owner:          strings.TrimSpace(owner),
		Name:           strings.TrimSpace(name),
		CredentialName: strings.TrimSpace(credentialName),
		DefaultBranch:  strings.TrimSpace(defaultBranch),
		ApplicationID:  strings.TrimSpace(applicationID),
		ClusterID:      clusterID,
		WorkspacesOnly: isWorkspacesOnly,
	})
	if connectError != nil {
		var alreadyConnected *client.PipelineRepositoryAlreadyConnectedError
		if errors.As(connectError, &alreadyConnected) {
			return fmt.Errorf("%s - see it with 'ankra pipeline repositories get %s'",
				alreadyConnected.Detail, alreadyConnected.RepositoryID)
		}
		return connectError
	}
	if isWorkspacesOnly && (result.WorkspacesOnly == nil || !*result.WorkspacesOnly) {
		return undoIgnoredWorkspacesOnlyConnect(command, result)
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, result)
	}
	_, _ = fmt.Fprintf(command.OutOrStdout(), "Connected %s/%s as repository %s (provider: %s, default branch: %s)\n",
		result.Owner, result.Name, result.ID, result.Provider, result.DefaultBranch)
	if result.WorkspacesOnly != nil && *result.WorkspacesOnly {
		_, _ = fmt.Fprintln(command.OutOrStdout(),
			"Mode:        workspaces only (no pipeline runs, commit statuses or check runs)")
	}
	if result.ApplicationID != nil && *result.ApplicationID != "" {
		_, _ = fmt.Fprintf(command.OutOrStdout(), "Application: %s\n", *result.ApplicationID)
	}
	if result.ClusterID != nil && *result.ClusterID != "" {
		_, _ = fmt.Fprintf(command.OutOrStdout(), "CI cluster:  %s\n", *result.ClusterID)
	}
	_, _ = fmt.Fprintf(command.OutOrStdout(), "Definition: %s - %s\n", result.Definition.Status, result.Definition.Detail)
	if result.Definition.ReadError != nil && *result.Definition.ReadError != "" {
		_, _ = fmt.Fprintf(command.OutOrStdout(), "  (committed file: %s)\n", *result.Definition.ReadError)
	}
	if len(result.Definition.Violations) > 0 {
		_, _ = fmt.Fprintln(command.OutOrStdout(), "Violations:")
		for _, violation := range result.Definition.Violations {
			_, _ = fmt.Fprintf(command.OutOrStdout(), "  - %s\n", violation)
		}
	}
	return nil
}

// undoIgnoredWorkspacesOnlyConnect handles a platform that predates the
// Workspaces-only mode: it ignored --workspaces-only and connected an ordinary
// pipeline repository, which is exactly what the caller asked not to get. The
// repository is disconnected again at once, so no push or pull request starts
// a run on it, and the command fails saying so.
func undoIgnoredWorkspacesOnlyConnect(command *cobra.Command, result *client.ConnectPipelineRepositoryResult) error {
	ignored := fmt.Sprintf("the platform does not support --workspaces-only and connected %s/%s as an ordinary "+
		"pipeline repository", result.Owner, result.Name)
	if disconnectError := apiClient.DisconnectPipelineRepository(command.Context(), result.ID); disconnectError != nil {
		return fmt.Errorf("%s, and disconnecting it again failed (%v): disconnect it with "+
			"'ankra pipeline repositories disconnect %s'", ignored, disconnectError, result.ID)
	}
	return fmt.Errorf("%s, so it was disconnected again; connect it once the platform supports the mode", ignored)
}

func newPipelineRepositoriesDisconnectCommand() *cobra.Command {
	disconnectCommand := &cobra.Command{
		Use:     "disconnect <repository-id>",
		Aliases: []string{"rm"},
		Short:   "Disconnect a pipeline repository",
		Long: `Disconnect a connected repository: from then on a push, pull request or
tag webhook against it starts no run, and it drops out of
'ankra pipeline repositories list'/'get'.

This is reversible by construction - connecting the same provider/owner/name
again revives this exact row, definitions, runs, artifacts and findings kept -
so disconnecting is not a delete. A repository with a pipeline run still
queued or running refuses to disconnect (409); cancel or wait for it to
conclude, then disconnect again.`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runPipelineRepositoriesDisconnect(command, arguments[0])
		},
	}
	disconnectCommand.Flags().Bool("yes", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(disconnectCommand)
	return disconnectCommand
}

func runPipelineRepositoriesDisconnect(command *cobra.Command, repositoryID string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	repositoryID = strings.TrimSpace(repositoryID)
	if !looksLikeUUID(repositoryID) {
		return withExitCode(exitUsage, fmt.Errorf(
			"%q is not a repository id - there is no lookup by owner/name yet, "+
				"run 'ankra pipeline repositories list' to find it", repositoryID))
	}
	skipConfirmation, _ := command.Flags().GetBool("yes")
	confirmMessage := fmt.Sprintf("Disconnect pipeline repository %s? [y/N] ", repositoryID)
	// The prompt goes to stderr, not OutOrStdout: unlike 'schedules delete'
	// (which never registers -o json/-o yaml), this command does, and a
	// prompt byte ahead of encodeStructured's JSON/YAML would leave stdout
	// unparseable for a script that passed --format without --yes.
	if confirmError := confirmPrompt(command.InOrStdin(), command.ErrOrStderr(), confirmMessage, skipConfirmation); confirmError != nil {
		return confirmError
	}
	if disconnectError := apiClient.DisconnectPipelineRepository(command.Context(), repositoryID); disconnectError != nil {
		return disconnectError
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, map[string]any{"repository_id": repositoryID, "disconnected": true})
	}
	_, _ = fmt.Fprintf(command.OutOrStdout(), "Repository %s disconnected.\n", repositoryID)
	return nil
}

func newPipelineRepositoriesSetClusterCommand() *cobra.Command {
	setClusterCommand := &cobra.Command{
		Use:   "set-cluster <repository-id>",
		Short: "Change the cluster a repository's pipeline runs on",
		Long: `Change a connected repository's CI cluster override without disconnecting it.

  ankra pipeline repositories set-cluster <repository-id> --cluster build-cluster
  ankra pipeline repositories set-cluster <repository-id> --cluster ""

The cluster (name or id) must belong to the organisation and its agent must run
pipeline steps. An empty --cluster clears the override, so the repository's
runs follow the organisation's CI settings - its pipeline cluster, or its CI
pool - again.

It changes where the repository's next runs go; a run already queued or
running keeps the cluster it was pinned to, because a run's steps never split
across clusters. Requires the pipelines.manage permission.`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runPipelineRepositoriesSetCluster(command, arguments[0])
		},
	}
	setClusterCommand.Flags().String("cluster", "", "Cluster name or id the repository's runs go to; empty clears the override")
	_ = setClusterCommand.MarkFlagRequired("cluster")
	registerStructuredOutputFlags(setClusterCommand)
	return setClusterCommand
}

func runPipelineRepositoriesSetCluster(command *cobra.Command, repositoryID string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	repositoryID = strings.TrimSpace(repositoryID)
	if !looksLikeUUID(repositoryID) {
		return withExitCode(exitUsage, fmt.Errorf(
			"%q is not a repository id - there is no lookup by owner/name yet, "+
				"run 'ankra pipeline repositories list' to find it", repositoryID))
	}
	nameOrID, _ := command.Flags().GetString("cluster")
	clusterID := ""
	if trimmed := strings.TrimSpace(nameOrID); trimmed != "" {
		resolved, resolveError := resolveClusterID(trimmed)
		if resolveError != nil {
			return resolveError
		}
		clusterID = resolved
	}
	repository, setError := apiClient.SetPipelineRepositoryCluster(command.Context(), repositoryID, clusterID)
	if setError != nil {
		return setError
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, repository)
	}
	printPipelineRepository(command.OutOrStdout(), repository)
	return nil
}

func newPipelineRepositoriesSetModeCommand() *cobra.Command {
	setModeCommand := &cobra.Command{
		Use:   "set-mode <repository-id> <workspaces-only|pipelines>",
		Short: "Switch a repository between Workspaces only and full pipelines",
		Long: `Switch a connected repository's mode without disconnecting it.

  ankra pipeline repositories set-mode <repository-id> workspaces-only
  ankra pipeline repositories set-mode <repository-id> pipelines

workspaces-only keeps Ankra Workspaces ('ankra exec', 'ankra workspace')
working and stops everything else: no push, pull request, tag, schedule or
manual dispatch starts a run, no commit status or check run is posted, and
the committed pipeline file is not read. It is refused (409) while a pipeline
run is queued or running; cancel it or wait for it to conclude first.

pipelines makes it an ordinary pipeline repository again: its committed
.ankra/pipeline.yaml is read on the next reconcile and its webhooks start runs.
Requires the pipelines.manage permission.`,
		Args: cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runPipelineRepositoriesSetMode(command, arguments[0], arguments[1])
		},
	}
	registerStructuredOutputFlags(setModeCommand)
	return setModeCommand
}

func runPipelineRepositoriesSetMode(command *cobra.Command, repositoryID string, mode string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	repositoryID = strings.TrimSpace(repositoryID)
	if !looksLikeUUID(repositoryID) {
		return withExitCode(exitUsage, fmt.Errorf(
			"%q is not a repository id - there is no lookup by owner/name yet, "+
				"run 'ankra pipeline repositories list' to find it", repositoryID))
	}
	var isWorkspacesOnly bool
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "workspaces-only", "workspaces_only", "workspaces":
		isWorkspacesOnly = true
	case "pipelines", "pipeline":
		isWorkspacesOnly = false
	default:
		return withExitCode(exitUsage, fmt.Errorf("mode %q is not one of workspaces-only, pipelines", mode))
	}
	repository, setError := apiClient.SetPipelineRepositoryWorkspacesOnly(command.Context(), repositoryID, isWorkspacesOnly)
	if setError != nil {
		return setError
	}
	if repository.WorkspacesOnly == nil || *repository.WorkspacesOnly != isWorkspacesOnly {
		return fmt.Errorf("the platform answered without applying the mode (it reads %s); it may predate "+
			"Workspaces-only repositories", pipelineRepositoryMode(repository.WorkspacesOnly))
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, repository)
	}
	printPipelineRepository(command.OutOrStdout(), repository)
	return nil
}

// pipelineAutomaticRerunOnSentence says what an automatic infrastructure
// re-run that is on does, once a change turned it on.
const pipelineAutomaticRerunOnSentence = "Ankra now re-runs the failed steps of a push run of the default " +
	"branch that ended without a verdict on the code, at most twice per commit. A run that failed on its own " +
	"work, a cancelled run and a commit with a newer push are left alone."

func newPipelineRepositoriesSetAutomaticRerunCommand() *cobra.Command {
	setAutomaticRerunCommand := &cobra.Command{
		Use:     "set-automatic-rerun <repository-id> <on|off>",
		Aliases: []string{"set-automatic-infrastructure-rerun"},
		Short:   "Re-run a default-branch push run that ended without a verdict on the code",
		Long: `Turn a connected repository's automatic infrastructure re-run on or off.

  ankra pipeline repositories set-automatic-rerun <repository-id> on
  ankra pipeline repositories set-automatic-rerun <repository-id> off

On, when a push run of the repository's default branch ends without a verdict
on the code (Ankra failed a step, a step was never placed on a CI node, or a
step timed out on a starved CI pool, and no step failed on its own work), Ankra
re-runs the failed steps by itself, as 'ankra pipeline rerun --failed-only'
would, at most twice per commit. The run's check says the re-run follows, so
anything waiting on that check, such as a production deploy gate, keeps
waiting instead of reading a failure.

It never re-runs a run that failed on its own work, a cancelled or superseded
run, a pull request's or a fork's run, or a commit whose branch has a newer
push. Off by default. Switching it changes no run that already ended.
'ankra pipeline repositories get' prints it on the 'Auto re-run' line and
-o json carries automatic_infrastructure_rerun. Requires the pipelines.manage
permission.`,
		Args: cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runPipelineRepositoriesSetAutomaticRerun(command, arguments[0], arguments[1])
		},
	}
	registerStructuredOutputFlags(setAutomaticRerunCommand)
	return setAutomaticRerunCommand
}

func runPipelineRepositoriesSetAutomaticRerun(command *cobra.Command, repositoryID string, value string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	repositoryID = strings.TrimSpace(repositoryID)
	if !looksLikeUUID(repositoryID) {
		return withExitCode(exitUsage, fmt.Errorf(
			"%q is not a repository id - there is no lookup by owner/name yet, "+
				"run 'ankra pipeline repositories list' to find it", repositoryID))
	}
	var isOn bool
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "on":
		isOn = true
	case "off":
		isOn = false
	default:
		return withExitCode(exitUsage, fmt.Errorf("%q is not one of on, off", value))
	}
	repository, setError := apiClient.SetPipelineRepositoryAutomaticInfrastructureRerun(command.Context(),
		repositoryID, isOn)
	if setError != nil {
		return setError
	}
	if repository.AutomaticInfrastructureRerun == nil || *repository.AutomaticInfrastructureRerun != isOn {
		return fmt.Errorf("the platform answered without storing the automatic re-run (it reads %s); it may "+
			"predate the setting", pipelineRepositoryOnOff(repository.AutomaticInfrastructureRerun))
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, repository)
	}
	printPipelineRepository(command.OutOrStdout(), repository)
	if isOn {
		_, _ = fmt.Fprintln(command.OutOrStdout(), pipelineAutomaticRerunOnSentence)
	}
	return nil
}

// pipelineActionCacheOnSentence says what an action cache that is on does,
// once a change turned it on.
const pipelineActionCacheOnSentence = "Ankra now answers a step from a passing result this repository already " +
	"produced on exactly the same checked-out tree, step definition, pipeline definition and authority, " +
	"instead of running it again. Runs already planned are unchanged."

// pipelineCarProofNeedsActionCacheSentence warns that a car proof setting has
// no effect while the repository's action cache is off.
const pipelineCarProofNeedsActionCacheSentence = "The action cache is off, so no step is answered from a merge " +
	"train car until 'ankra pipeline repositories set-action-cache <repository-id> on'."

// pipelineCarProofValues are the car proof settings the platform accepts.
var pipelineCarProofValues = []string{"auto", "declared", "off"}

func newPipelineRepositoriesSetActionCacheCommand() *cobra.Command {
	setActionCacheCommand := &cobra.Command{
		Use:   "set-action-cache <repository-id> <on|off>",
		Short: "Answer a step from a passing result on exactly the same inputs",
		Long: `Turn a connected repository's action cache on or off.

  ankra pipeline repositories set-action-cache <repository-id> on
  ankra pipeline repositories set-action-cache <repository-id> off

On, Ankra answers a step from a passing result the repository already produced
on exactly the same checked-out tree, step definition, pipeline definition and
authority, instead of running it again. The step is reported as reused, with
the run that proved it. A merge train car's passing result answers the default
branch's push run only for the steps 'set-car-proof' allows.

Off by default, and off runs every step. Switching it changes no run already
planned. 'ankra pipeline repositories get' prints it on the 'Action cache' line
and -o json carries action_cache. Requires the pipelines.manage permission.`,
		Args: cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runPipelineRepositoriesSetActionCache(command, arguments[0], arguments[1])
		},
	}
	registerStructuredOutputFlags(setActionCacheCommand)
	return setActionCacheCommand
}

func runPipelineRepositoriesSetActionCache(command *cobra.Command, repositoryID string, value string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	repositoryID, repositoryError := pipelineRepositoryIDArgument(repositoryID)
	if repositoryError != nil {
		return repositoryError
	}
	var isOn bool
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "on":
		isOn = true
	case "off":
		isOn = false
	default:
		return withExitCode(exitUsage, fmt.Errorf("%q is not one of on, off", value))
	}
	repository, setError := apiClient.SetPipelineRepositoryActionCache(command.Context(), repositoryID, isOn)
	if setError != nil {
		return setError
	}
	if repository.ActionCache == nil || *repository.ActionCache != isOn {
		return fmt.Errorf("the platform answered without storing the action cache (it reads %s); it may "+
			"predate the setting", pipelineRepositoryOnOff(repository.ActionCache))
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, repository)
	}
	printPipelineRepository(command.OutOrStdout(), repository)
	if isOn {
		_, _ = fmt.Fprintln(command.OutOrStdout(), pipelineActionCacheOnSentence)
	}
	return nil
}

func newPipelineRepositoriesSetCarProofCommand() *cobra.Command {
	setCarProofCommand := &cobra.Command{
		Use:   "set-car-proof <repository-id> <auto|declared|off>",
		Short: "Choose which push-run steps a merge train car's passing result answers",
		Long: `Set which steps of the default branch's push run a merge train car's
passing result may answer.

  ankra pipeline repositories set-car-proof <repository-id> auto
  ankra pipeline repositories set-car-proof <repository-id> declared
  ankra pipeline repositories set-car-proof <repository-id> off

A merge train car runs the pull request merged onto the default branch, the
tree the push of that merge then checks out. With the repository's action cache
on, a step the car passed need not run again on the push:

  auto      every main-phase stage whose scripts read nothing that differs
            between a car and a push (the platform's default for repositories
            connected since the setting exists)
  declared  only the stages that declare event_independent: true
  off       none; the push runs every step

It matters only with the action cache on ('set-action-cache'). Switching it
changes no run already planned. 'ankra pipeline repositories get' prints it on
the 'Car proof' line and -o json carries car_proof. Requires the
pipelines.manage permission.`,
		Args: cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runPipelineRepositoriesSetCarProof(command, arguments[0], arguments[1])
		},
	}
	registerStructuredOutputFlags(setCarProofCommand)
	return setCarProofCommand
}

func runPipelineRepositoriesSetCarProof(command *cobra.Command, repositoryID string, value string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	repositoryID, repositoryError := pipelineRepositoryIDArgument(repositoryID)
	if repositoryError != nil {
		return repositoryError
	}
	carProof := strings.ToLower(strings.TrimSpace(value))
	if !slices.Contains(pipelineCarProofValues, carProof) {
		return withExitCode(exitUsage, fmt.Errorf("%q is not one of %s", value,
			strings.Join(pipelineCarProofValues, ", ")))
	}
	repository, setError := apiClient.SetPipelineRepositoryCarProof(command.Context(), repositoryID, carProof)
	if setError != nil {
		return setError
	}
	if repository.CarProof == nil || *repository.CarProof != carProof {
		return fmt.Errorf("the platform answered without storing the car proof (it reads %s); it may "+
			"predate the setting", pipelineOptionalString(repository.CarProof))
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, repository)
	}
	printPipelineRepository(command.OutOrStdout(), repository)
	if carProof != "off" && repository.ActionCache != nil && !*repository.ActionCache {
		_, _ = fmt.Fprintln(command.OutOrStdout(), pipelineCarProofNeedsActionCacheSentence)
	}
	return nil
}

// pipelineContinuousFailureFixValues are the continuous-failure fix settings
// the platform accepts.
var pipelineContinuousFailureFixValues = []string{"off", "suggest", "suggest_and_validate"}

func newPipelineRepositoriesSetContinuousFailureFixCommand() *cobra.Command {
	setCommand := &cobra.Command{
		Use:   "set-continuous-failure-fix <repository-id> <off|suggest|suggest_and_validate>",
		Short: "Choose whether Ankra suggests a fix when the pipeline keeps failing",
		Long: `Set what Ankra does when a repository's pipeline keeps failing on its own work.

  ankra pipeline repositories set-continuous-failure-fix <repository-id> suggest
  ankra pipeline repositories set-continuous-failure-fix <repository-id> suggest_and_validate
  ankra pipeline repositories set-continuous-failure-fix <repository-id> off

A continuous failure is the same failing step or tests in 3 runs of a branch
within 7 days, the default branch staying red after its automatic retries
(merge train red main mode), or a pull request failing the same way at 3
different commits. Infrastructure failures, time-outs, flaky tests and tests
the repository's quarantine holds never count.

  off                   nothing (the default)
  suggest               Ankra's fix mission reproduces the failure in an Ankra
                        Workspace, fixes it following the repository's own
                        rules and gates, and opens one pull request labelled
                        ankra:suggested-fix with the diagnosis, what it ran and
                        a confidence note. One per failure; never merged by
                        Ankra, and the merge train never admits it on its own.
  suggest_and_validate  the same, and the pull request's run includes the
                        pipeline's test environment stages (kind: environment)
                        on an isolated throwaway cluster, torn down afterwards

The repository must be linked to an application for the mission to run.
'ankra pipeline repositories get' prints the setting on the 'Failure fix' line
and the newest suggestion on the 'Fix suggested' line; -o json carries
continuous_failure_fix and fix_suggestion. Requires the pipelines.manage
permission.`,
		Args: cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runPipelineRepositoriesSetContinuousFailureFix(command, arguments[0], arguments[1])
		},
	}
	registerStructuredOutputFlags(setCommand)
	return setCommand
}

func runPipelineRepositoriesSetContinuousFailureFix(command *cobra.Command, repositoryID string,
	value string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	repositoryID, repositoryError := pipelineRepositoryIDArgument(repositoryID)
	if repositoryError != nil {
		return repositoryError
	}
	setting := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(value)), "-", "_")
	if !slices.Contains(pipelineContinuousFailureFixValues, setting) {
		return withExitCode(exitUsage, fmt.Errorf("%q is not one of %s", value,
			strings.Join(pipelineContinuousFailureFixValues, ", ")))
	}
	repository, setError := apiClient.SetPipelineRepositoryContinuousFailureFix(command.Context(), repositoryID,
		setting)
	if setError != nil {
		return setError
	}
	if repository.ContinuousFailureFix == nil || *repository.ContinuousFailureFix != setting {
		return fmt.Errorf("the platform answered without storing the continuous-failure fix (it reads %s); it "+
			"may predate the setting", pipelineOptionalString(repository.ContinuousFailureFix))
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, repository)
	}
	printPipelineRepository(command.OutOrStdout(), repository)
	return nil
}

// pipelineFixSuggestionLine is the repository's newest fix suggestion in one
// line, for the single-repository read, the only answer that carries it: the
// pull request once it is open, else its state and reason; "none" when the
// platform read it and Ankra made none, and "unknown" when it could not be
// read. Every other printout leaves the line out rather than say "none"
// about a field its answer does not carry.
func pipelineFixSuggestionLine(repository *client.PipelineRepository) string {
	if repository.FixSuggestionUnavailable != "" {
		return "unknown (" + repository.FixSuggestionUnavailable + ")"
	}
	suggestion := repository.FixSuggestion
	if suggestion == nil {
		return "none"
	}
	if suggestion.PullRequestNumber != nil {
		line := fmt.Sprintf("PR #%d for %s on %s", *suggestion.PullRequestNumber, suggestion.StepKey,
			suggestion.Branch)
		if suggestion.PullRequestURL != "" {
			line += " (" + suggestion.PullRequestURL + ")"
		}
		return line
	}
	return fmt.Sprintf("%s for %s on %s: %s", suggestion.State, suggestion.StepKey, suggestion.Branch,
		suggestion.Reason)
}

// pipelineRepositoryIDArgument trims a repository id argument and refuses
// anything that is not a UUID with a usage error, since there is no lookup by
// owner/name.
func pipelineRepositoryIDArgument(repositoryID string) (string, error) {
	repositoryID = strings.TrimSpace(repositoryID)
	if !looksLikeUUID(repositoryID) {
		return "", withExitCode(exitUsage, fmt.Errorf(
			"%q is not a repository id - there is no lookup by owner/name yet, "+
				"run 'ankra pipeline repositories list' to find it", repositoryID))
	}
	return repositoryID, nil
}
