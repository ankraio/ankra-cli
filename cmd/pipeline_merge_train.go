package cmd

// The Ankra merge train (cluster ankra-q573dh.11): a repository's queue of
// pull requests, each tested squashed onto the base branch and the pull
// requests ahead of it - exactly as its merge will land - and merged when that
// run passes, so the merge's own pipeline promotes the tested image instead of
// rebuilding it.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

func newPipelineTrainCommand() *cobra.Command {
	trainCommand := &cobra.Command{
		Use:     "train",
		Aliases: []string{"merge-train"},
		Short:   "Manage a repository's merge train",
		Long: `Manage a repository's Ankra merge train.

The merge train tests each pull request squashed onto the base branch and the
pull requests ahead of it, exactly as its merge will land, and merges it
through the repository host's own merge when that run passes. Every merge is
then a tree a pipeline run already passed, so a definition whose publish stage
declares promote_from: pull_request publishes the tested image instead of
rebuilding it.

The train is off by default: 'ankra pipeline train enable' switches it on
(pipelines.manage). 'ankra pipeline train add <pull request>' puts a pull
request at the end of it, 'list' shows it in order and 'remove' takes one out.
An organisation administrator can move a pull request to the front with
'front'. GitHub repositories only.

'ankra pipeline train enable --auto-admit on' lets the train add green pull
requests by itself; 'shadow' only records which ones it would add, and 'list'
shows its latest decisions. A pull request based on another pull request's
branch rides on that pull request's entry, shown as "(on #N)".

'--auto-admit-criterion' says what auto-admit waits for: green, the default,
waits for a pull request's own run to pass, and ready adds it when it is marked
ready, before that run has passed. 'ankra pipeline train enable --help' has the
details and the protected paths that keep the green rule at ready.

Auto-admit never adds a pull request that changes an excluded path or more
files than the bound a repository set: add it yourself with
'ankra pipeline train add'. 'ankra pipeline train enable --help' lists the
flags that set them.

A pull request carrying ankra:hold, needs-human or an excluded label stays out
of the train whoever adds it: 'add', the API, MCP, the ankra:merge-train label
and merge when green are refused, naming the label, and one that gets such a
label in the train leaves it as hold_label. Remove the label to add it.

The train merges under the Ankra GitHub App's identity, so adding or removing
a pull request needs pipelines.operate and, on top of it, one of: you are an
organisation administrator, you opened the pull request, or you have write
access to the repository on GitHub. Ankra reads the last two through the
GitHub identity you linked with OAuth from the Ankra portal. One exception:
with pipelines.operate you can always remove an entry you added yourself,
with or without a linked identity. Otherwise, without a linked identity only
an administrator can add or remove. If GitHub cannot be asked, the request is
refused and nothing changes.`,
	}
	trainCommand.AddCommand(
		newPipelineTrainListCommand(),
		newPipelineTrainAddCommand(),
		newPipelineTrainRemoveCommand(),
		newPipelineTrainFrontCommand(),
		newPipelineTrainSettingsCommand("enable", "Switch the merge train on", true),
		newPipelineTrainSettingsCommand("disable", "Switch the merge train off and empty it", false),
	)
	return trainCommand
}

// maxPipelineRepositoryLookupPages bounds the repository listing walk a train
// command makes to find the checkout's repository. A platform that honours
// the owner/name filter answers in one page; an older one answers the
// unfiltered listing, and an organisation with more than this many pages of
// repositories is told to pass --repository rather than walked forever.
const maxPipelineRepositoryLookupPages = 20

// resolvePipelineTrainSelector is resolvePipelineSelector for the merge train
// commands, with one more way to answer from the checkout (ankra-q573dh.37).
// A train belongs to a pipeline repository, and a connected repository need
// not have an application bound to it (cluster and ankra-cli have none), so
// when neither flag is given and no single application answers for the
// checkout's origin, the repository itself is looked up by the origin's
// owner/name. An application that does answer is still used first, exactly
// as every other pipeline command resolves it.
func resolvePipelineTrainSelector(command *cobra.Command) (client.PipelineSelector, error) {
	applicationReference, _ := command.Flags().GetString("application")
	repositoryReference, _ := command.Flags().GetString("repository")
	if strings.TrimSpace(applicationReference) != "" || strings.TrimSpace(repositoryReference) != "" {
		return resolvePipelineSelector(command)
	}
	selector, inferred, inferError := pipelineSelectorFromWorkingDirectory(command.Context())
	if inferError == nil && inferred != "" {
		reportInferredPipelineTarget(command, inferred)
		return selector, nil
	}
	// Two applications bound to one repository is ambiguous for a run, but
	// not for a train: both name the same repository, and so the same train.
	// The repository lookup below answers it; inferError is kept for the one
	// case the lookup cannot run at all.
	owner, name, isCheckout := checkoutGitHubOrigin(command.Context())
	if !isCheckout {
		if inferError != nil {
			return client.PipelineSelector{}, inferError
		}
		return client.PipelineSelector{}, withExitCode(exitUsage,
			errors.New("one of --application or --repository is required"))
	}
	repository, lookupError := findPipelineRepositoryByIdentity(command.Context(), owner, name)
	if lookupError != nil {
		return client.PipelineSelector{}, lookupError
	}
	_, _ = fmt.Fprintf(command.ErrOrStderr(),
		"Using the pipeline repository %s/%s (pass --repository to choose another).\n",
		repository.Owner, repository.Name)
	return client.PipelineSelector{RepositoryID: repository.ID}, nil
}

// checkoutGitHubOrigin answers the owner/name of the GitHub repository the
// working directory's origin points at. isCheckout is false when there is no
// such answer - not inside a checkout, no origin remote, or an origin that is
// not a github.com repository - and the caller falls back to asking for a
// flag, since the merge train serves GitHub repositories only.
func checkoutGitHubOrigin(requestContext context.Context) (string, string, bool) {
	remoteURL, remoteError := executeGit(requestContext, ".", "remote", "get-url", "origin")
	if remoteError != nil {
		return "", "", false
	}
	owner, name, parseError := parseGitHubRepositoryRemote(strings.TrimSpace(remoteURL))
	if parseError != nil {
		return "", "", false
	}
	return owner, name, true
}

// findPipelineRepositoryByIdentity looks a connected GitHub repository up by
// owner/name through GET /org/pipelines/repositories. The filter is sent, but
// every row is still matched here without case: a platform older than cluster
// ankra-q573dh.37 ignores owner and name and answers the unfiltered listing.
//
// Three answers, never two: the repository; not connected (exitNotFound, a
// listing read to its end that holds no such repository); or an error when
// the listing could not be read or was longer than the walk reads, which says
// nothing about whether the repository is connected.
func findPipelineRepositoryByIdentity(requestContext context.Context, owner string,
	name string) (client.PipelineRepository, error) {
	options := client.ListPipelineRepositoriesOptions{Provider: "github", Owner: owner, Name: name, Limit: 100}
	for page := 0; page < maxPipelineRepositoryLookupPages; page++ {
		listing, listError := apiClient.ListPipelineRepositories(requestContext, options)
		if listError != nil {
			return client.PipelineRepository{}, fmt.Errorf(
				"looking %s/%s up among the organisation's pipeline repositories: %w", owner, name, listError)
		}
		for _, repository := range listing.Repositories {
			if strings.EqualFold(repository.Provider, "github") &&
				strings.EqualFold(repository.Owner, owner) && strings.EqualFold(repository.Name, name) {
				return repository, nil
			}
		}
		if listing.NextCursor == nil || *listing.NextCursor == "" {
			return client.PipelineRepository{}, withExitCode(exitNotFound, fmt.Errorf(
				"%s/%s is not connected to Ankra Pipelines in this organisation and no application is bound to it, "+
					"so it has no merge train; connect it with 'ankra pipeline repositories connect' "+
					"or pass --application / --repository", owner, name))
		}
		options.Cursor = *listing.NextCursor
	}
	return client.PipelineRepository{}, fmt.Errorf(
		"looked through %d pages of pipeline repositories without reaching %s/%s; pass --repository with its id",
		maxPipelineRepositoryLookupPages, owner, name)
}

func newPipelineTrainListCommand() *cobra.Command {
	listCommand := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "Show the merge train in order, and what recently left it",
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			selector, selectorError := resolvePipelineTrainSelector(command)
			if selectorError != nil {
				return selectorError
			}
			return runPipelineTrainList(command, selector)
		},
	}
	registerPipelineSelectorFlags(listCommand)
	registerStructuredOutputFlags(listCommand)
	return listCommand
}

func runPipelineTrainList(command *cobra.Command, selector client.PipelineSelector) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	train, readError := apiClient.GetPipelineMergeTrain(command.Context(), selector)
	if readError != nil {
		return readError
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, train)
	}
	output := command.OutOrStdout()
	state := "off"
	if train.Settings.Enabled {
		state = "on"
	}
	_, _ = fmt.Fprintf(output, "Merge train: %s, %d car(s) tested at once%s.\n", state, train.Settings.MaxCars,
		pipelineTrainAutoSuffix(train.Settings.MaxCars, train.Settings.MaxCarsAuto, train.Settings.MaxCarsReason))
	printPipelineTrainAutoAdmit(output, train.Settings, nil)
	if sentence := pipelineTrainMainSentence(train.Main); sentence != "" {
		_, _ = fmt.Fprintln(output, sentence)
	}
	if len(train.Entries) == 0 {
		_, _ = fmt.Fprintln(output, "No pull requests in the train.")
	} else {
		writer := table.NewWriter()
		writer.SetOutputMirror(output)
		writer.SetStyle(table.StyleRounded)
		writer.AppendHeader(table.Row{"#", "PULL REQUEST", "STATUS", "ATTEMPT", "CAR", "RUN", "ENTRY ID"})
		for index, entry := range train.Entries {
			writer.AppendRow(table.Row{
				index + 1,
				pipelineTrainPullRequestLabel(entry),
				pipelineTrainStatusLabel(entry),
				entry.Attempt,
				pipelineTrainShortSHA(entry.CarCommitSHA),
				pipelineTrainOptional(entry.PipelineRunID),
				entry.ID,
			})
		}
		writer.Render()
	}
	if len(train.Recent) > 0 {
		_, _ = fmt.Fprintln(output, "\nRecently left the train:")
		writer := table.NewWriter()
		writer.SetOutputMirror(output)
		writer.SetStyle(table.StyleRounded)
		writer.AppendHeader(table.Row{"PULL REQUEST", "STATUS", "WHY", "MERGED AS", "TESTED AS MERGED"})
		for _, entry := range train.Recent {
			writer.AppendRow(table.Row{
				pipelineTrainPullRequestLabel(entry),
				entry.Status,
				pipelineTrainOptional(entry.ReasonText),
				pipelineTrainShortSHA(entry.MergeCommitSHA),
				pipelineTrainTreeMatch(entry.MergeTreeMatches),
			})
		}
		writer.Render()
	}
	if len(train.AutoAdmitDecisions) > 0 {
		_, _ = fmt.Fprintln(output, "\nAuto-admit's latest decisions:")
		writer := table.NewWriter()
		writer.SetOutputMirror(output)
		writer.SetStyle(table.StyleRounded)
		writer.AppendHeader(table.Row{"PULL REQUEST", "HEAD", "MODE", "OUTCOME", "WHY", "DECIDED AT"})
		for index, decision := range train.AutoAdmitDecisions {
			if index == maxPipelineTrainDecisionsShown {
				break
			}
			head := decision.HeadSHA
			writer.AppendRow(table.Row{
				fmt.Sprintf("#%d", decision.PullRequestNumber),
				pipelineTrainShortSHA(&head),
				decision.Mode,
				decision.Outcome,
				pipelineTrainOptional(decision.Detail),
				decision.DecidedAt,
			})
		}
		writer.Render()
		if len(train.AutoAdmitDecisions) > maxPipelineTrainDecisionsShown {
			_, _ = fmt.Fprintf(output, "%d more; -o json lists them all.\n",
				len(train.AutoAdmitDecisions)-maxPipelineTrainDecisionsShown)
		}
	}
	return nil
}

// maxPipelineTrainDecisionsShown bounds the auto-admit decisions the table
// view prints; -o json carries every one the platform answered.
const maxPipelineTrainDecisionsShown = 10

// isPipelineTrainAutoAdmitMode reports whether mode is one the platform
// accepts for auto_admit.
func isPipelineTrainAutoAdmitMode(mode string) bool {
	return mode == "off" || mode == "shadow" || mode == "on"
}

// pipelineTrainAutoAdmitSentence says what auto-admit does in settings, and
// who set it. It is empty for a platform that sent no mode, which predates
// auto-admit, so nothing is claimed about it.
func pipelineTrainAutoAdmitSentence(settings client.PipelineMergeTrainSettings) string {
	var sentence string
	switch settings.AutoAdmit {
	case "":
		return ""
	case "off":
		sentence = "Auto-admit: off; pull requests enter only when someone adds them."
	case "shadow":
		sentence = "Auto-admit: shadow; the train records which green pull requests it would add, and adds none."
		if settings.AutoAdmitCriterion == client.PipelineMergeTrainCriterionReady {
			sentence = "Auto-admit: shadow; the train records which pull requests it would add at ready, and adds none."
		}
	case "on":
		sentence = "Auto-admit: on; the train adds green pull requests by itself."
		if settings.AutoAdmitCriterion == client.PipelineMergeTrainCriterionReady {
			sentence = "Auto-admit: on; the train adds pull requests by itself when they are marked ready."
		}
	default:
		sentence = "Auto-admit: " + settings.AutoAdmit + "."
	}
	if settings.AutoAdmitBy != nil && *settings.AutoAdmitBy != "" {
		sentence += " Set by " + *settings.AutoAdmitBy
		if settings.AutoAdmitSince != nil && *settings.AutoAdmitSince != "" {
			sentence += " at " + *settings.AutoAdmitSince
		}
		sentence += "."
	}
	return sentence
}

// printPipelineTrainAutoAdmit prints what auto-admit does in settings, leaving
// out whatever the platform did not report. The exclusions and the stale green
// rule are left out at their unset value too, which keeps a read short, unless
// request named them: a write that cleared a list or set hold says so. A read
// passes a nil request.
func printPipelineTrainAutoAdmit(output io.Writer, settings client.PipelineMergeTrainSettings,
	request *client.SetPipelineMergeTrainSettingsRequest) {
	named := client.SetPipelineMergeTrainSettingsRequest{}
	if request != nil {
		named = *request
	}
	for _, sentence := range []string{
		pipelineTrainAutoAdmitSentence(settings),
		pipelineTrainCriterionSentence(settings),
		pipelineTrainProtectedPathsSentence(settings),
		pipelineTrainExcludedPathsSentence(settings, named.AutoAdmitExcludedPaths != nil),
		pipelineTrainExcludedLabelsSentence(settings, named.AutoAdmitExcludedLabels != nil),
		pipelineTrainMaxChangedFilesSentence(settings, named.AutoAdmitMaxChangedFiles != nil),
		pipelineTrainMaxChangedLinesSentence(settings,
			named.AutoAdmitMaxChangedLines != nil && *named.AutoAdmitMaxChangedLines == nil),
		pipelineTrainStaleGreenSentence(settings, named.AutoAdmitStaleGreen != nil),
		pipelineTrainInfrastructureRecoverySentence(settings),
		pipelineTrainTrustedHeadRunSentence(settings),
		pipelineTrainTreeVerifiedCarsSentence(settings),
		pipelineTrainRedMainModeSentence(settings),
		pipelineTrainSideLanesSentence(settings),
		pipelineTrainParallelCarsSentence(settings),
		pipelineTrainBatchWhenCongestedSentence(settings),
		pipelineTrainIsolateFailuresSentence(settings, named.IsolateFailures != nil),
		pipelineTrainBuildFailureAttributionSentence(settings, named.BuildFailureAttribution != nil),
	} {
		if sentence != "" {
			_, _ = fmt.Fprintln(output, sentence)
		}
	}
}

// pipelineTrainCriterionSentence says what auto-admit waits for. It is empty
// for a platform that sent no criterion, which predates it: nobody chose green
// there, so nothing is claimed.
func pipelineTrainCriterionSentence(settings client.PipelineMergeTrainSettings) string {
	var sentence string
	switch settings.AutoAdmitCriterion {
	case "":
		return ""
	case client.PipelineMergeTrainCriterionGreen:
		sentence = "Auto-admit criterion: green; a pull request enters once its own run has passed."
	case client.PipelineMergeTrainCriterionReadyShadow:
		sentence = "Auto-admit criterion: ready_shadow; a pull request still enters once its own run has passed, " +
			"and the train records which ones it would have added at ready."
	case client.PipelineMergeTrainCriterionReady:
		sentence = "Auto-admit criterion: ready; a pull request enters the train when it is marked ready, before " +
			"its own run has passed, unless a step of that run already failed. One that changes a protected path " +
			"keeps the green rule and waits for its own run to pass."
	default:
		sentence = "Auto-admit criterion: " + settings.AutoAdmitCriterion + "."
	}
	switch settings.AutoAdmit {
	case "off":
		sentence += " Auto-admit is off, so nothing enters this way until it is on."
	case "shadow":
		sentence += " Auto-admit is in shadow, so this is only recorded until it is on."
	}
	return sentence
}

// pipelineTrainProtectedPathsSentence names the paths that keep the green rule
// at ready. It is empty for a platform that sent no list, which is "not
// reported": only a list the platform sent empty is "none". The patterns end
// the line, with no full stop that could read as part of the last one.
func pipelineTrainProtectedPathsSentence(settings client.PipelineMergeTrainSettings) string {
	if settings.AutoAdmitProtectedPaths == nil {
		return ""
	}
	patterns := *settings.AutoAdmitProtectedPaths
	if len(patterns) == 0 {
		return "Protected paths: none; at ready, no path keeps the green rule."
	}
	label := "Protected paths"
	if settings.AutoAdmitProtectedPathsIsDefault != nil && *settings.AutoAdmitProtectedPathsIsDefault {
		label = "Protected paths (the default list)"
	}
	return label + ": " + strings.Join(patterns, ", ")
}

// pipelineTrainExcludedPathsSentence names the paths whose pull requests
// auto-admit never takes. It is empty for a platform that sent no list, which
// predates the exclusions, and for an empty list unless a write named it. The
// patterns end the line, with no full stop that could read as part of the last
// one.
func pipelineTrainExcludedPathsSentence(settings client.PipelineMergeTrainSettings, isNamed bool) string {
	if settings.AutoAdmitExcludedPaths == nil {
		return ""
	}
	patterns := *settings.AutoAdmitExcludedPaths
	if len(patterns) == 0 {
		if !isNamed {
			return ""
		}
		return "Excluded paths: none."
	}
	return "Excluded paths (auto-admit never adds a pull request that changes one): " + strings.Join(patterns, ", ")
}

// pipelineTrainExcludedLabelsSentence is pipelineTrainExcludedPathsSentence for
// the labels whose pull requests auto-admit never takes.
func pipelineTrainExcludedLabelsSentence(settings client.PipelineMergeTrainSettings, isNamed bool) string {
	if settings.AutoAdmitExcludedLabels == nil {
		return ""
	}
	labels := *settings.AutoAdmitExcludedLabels
	if len(labels) == 0 {
		if !isNamed {
			return ""
		}
		return "Excluded labels: none."
	}
	return "Excluded labels (a pull request that carries one stays out of the train): " + strings.Join(labels, ", ")
}

// pipelineTrainHasExclusions reports whether the platform's answer carries
// auto-admit's exclusions. A platform that has them always answers both lists,
// so a bound that reads nil beside them is "no bound", and one that reads nil
// without them is "not reported".
func pipelineTrainHasExclusions(settings client.PipelineMergeTrainSettings) bool {
	return settings.AutoAdmitExcludedPaths != nil || settings.AutoAdmitExcludedLabels != nil ||
		settings.AutoAdmitMaxChangedFiles != nil
}

// pipelineTrainMaxChangedFilesSentence says how many changed files auto-admit
// takes at most. It is empty for a platform that predates the exclusions, and
// with no bound unless a write named it.
func pipelineTrainMaxChangedFilesSentence(settings client.PipelineMergeTrainSettings, isNamed bool) string {
	if settings.AutoAdmitMaxChangedFiles == nil {
		if !isNamed || !pipelineTrainHasExclusions(settings) {
			return ""
		}
		return "Changed files bound: none; auto-admit takes a pull request of any size."
	}
	return fmt.Sprintf("Changed files bound: %d; auto-admit never adds a pull request that changes more files.",
		*settings.AutoAdmitMaxChangedFiles)
}

// pipelineTrainMaxChangedLinesSentence says how many changed lines auto-admit
// takes at most. With no bound it is empty unless the write removed the bound,
// and then only when the platform answers the exclusions at all: a bound the
// write set that reads back null was not stored, which
// pipelineTrainMaxChangedLinesNotStored reports instead.
func pipelineTrainMaxChangedLinesSentence(settings client.PipelineMergeTrainSettings, isRemoved bool) string {
	if settings.AutoAdmitMaxChangedLines == nil {
		if !isRemoved || !pipelineTrainHasExclusions(settings) {
			return ""
		}
		return "Changed lines bound: none; auto-admit takes a pull request of any number of changed lines."
	}
	return fmt.Sprintf("Changed lines bound: %d; auto-admit never adds a pull request whose additions plus "+
		"deletions are more.", *settings.AutoAdmitMaxChangedLines)
}

// pipelineTrainStaleGreenSentence says what auto-admit does with a pull request
// whose own run passed more than 24 hours ago. It is empty for a platform that
// sent no rule, which predates it, and at hold, the default, unless a write
// named it.
func pipelineTrainStaleGreenSentence(settings client.PipelineMergeTrainSettings, isNamed bool) string {
	switch settings.AutoAdmitStaleGreen {
	case "":
		return ""
	case client.PipelineMergeTrainStaleGreenHold:
		if !isNamed {
			return ""
		}
		return "Stale green: hold; a pull request whose own run passed more than 24 hours ago stays out until a " +
			"newer run passes."
	case client.PipelineMergeTrainStaleGreenAdmit:
		return "Stale green: admit; a pull request whose own run passed more than 24 hours ago is added anyway " +
			"when every other rule holds, and its car tests it merged onto the base branch."
	}
	return "Stale green: " + settings.AutoAdmitStaleGreen + "."
}

// pipelineTrainInfrastructureRecoverySentence says whether the train recovers
// from infrastructure outcomes itself. It is empty for a platform that sent no
// value, which predates the setting.
func pipelineTrainInfrastructureRecoverySentence(settings client.PipelineMergeTrainSettings) string {
	if settings.InfrastructureRecovery == nil {
		return ""
	}
	if !*settings.InfrastructureRecovery {
		return "Infrastructure recovery: off; a passed car whose own required check timed out or was cancelled " +
			"waits at the front until someone re-runs it."
	}
	return "Infrastructure recovery: on; a passed car whose own required check timed out, was cancelled or never " +
		"got a CI node is set aside (queued, waiting_for_head_check) while that check is re-run once, a car whose " +
		"run gave no verdict is rebuilt (three times at once, then every 10 minutes for up to 12 hours) instead of " +
		"failing, and no new car is built while the organisation's pipeline runs keep ending untested."
}

// pipelineTrainInfrastructureRecoveryFromFlag reads --infrastructure-recovery,
// nil when it is not named.
func pipelineTrainInfrastructureRecoveryFromFlag(command *cobra.Command) (*bool, error) {
	if command.Flags().Lookup("infrastructure-recovery") == nil ||
		!command.Flags().Changed("infrastructure-recovery") {
		return nil, nil
	}
	named, _ := command.Flags().GetString("infrastructure-recovery")
	switch strings.ToLower(strings.TrimSpace(named)) {
	case "on":
		isOn := true
		return &isOn, nil
	case "off":
		isOn := false
		return &isOn, nil
	}
	return nil, withExitCode(exitUsage, fmt.Errorf("--infrastructure-recovery must be on or off, got %q", named))
}

// pipelineTrainInfrastructureRecoveryNotStored is
// pipelineTrainCriterionNotStored for --infrastructure-recovery.
func pipelineTrainInfrastructureRecoveryNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	if request.InfrastructureRecovery == nil || settings.InfrastructureRecovery != nil {
		return nil
	}
	return errors.New("the platform did not store --infrastructure-recovery: it predates infrastructure recovery; " +
		"the other settings shown were stored")
}

// pipelineTrainTrustedHeadRunSentence says whether the front car may merge on
// its pull request's own run. It is empty for a platform that sent no value,
// which predates the setting.
func pipelineTrainTrustedHeadRunSentence(settings client.PipelineMergeTrainSettings) string {
	if settings.TrustedHeadRun == nil {
		return ""
	}
	if !*settings.TrustedHeadRun {
		return "Trusted head runs: off; every car is tested by a run of its own."
	}
	return "Trusted head runs: on; the first car, when it is exactly its pull request's head and that head's own " +
		"run passed in the last 24 hours under the same pipeline definition, merges on that run (head_run_reused)."
}

// pipelineTrainTrustedHeadRunFromFlag reads --trusted-head-run, nil when it is
// not named.
func pipelineTrainTrustedHeadRunFromFlag(command *cobra.Command) (*bool, error) {
	if command.Flags().Lookup("trusted-head-run") == nil || !command.Flags().Changed("trusted-head-run") {
		return nil, nil
	}
	named, _ := command.Flags().GetString("trusted-head-run")
	switch strings.ToLower(strings.TrimSpace(named)) {
	case "on":
		isOn := true
		return &isOn, nil
	case "off":
		isOn := false
		return &isOn, nil
	}
	return nil, withExitCode(exitUsage, fmt.Errorf("--trusted-head-run must be on or off, got %q", named))
}

// pipelineTrainTrustedHeadRunNotStored is pipelineTrainCriterionNotStored for
// --trusted-head-run.
func pipelineTrainTrustedHeadRunNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	if request.TrustedHeadRun == nil || settings.TrustedHeadRun != nil {
		return nil
	}
	return errors.New("the platform did not store --trusted-head-run: it predates trusted head runs; " +
		"the other settings shown were stored")
}

// pipelineTrainTreeVerifiedCarsSentence says whether a car's run counts on a
// pull request's own run only when that run tested exactly the car's tree. It
// is empty for a platform that sent no value, which predates the setting.
func pipelineTrainTreeVerifiedCarsSentence(settings client.PipelineMergeTrainSettings) string {
	if settings.TreeVerifiedCars == nil {
		return ""
	}
	if !*settings.TreeVerifiedCars {
		return "Tree-verified cars: off; a car skips the stages its pipeline skips for verified pull requests when " +
			"every pull request in it passed its own run at its head."
	}
	return "Tree-verified cars: on; a car skips those stages only when it carries one pull request whose own run " +
		"tested exactly the car's tree; every batch, and a car whose base moved since, runs them in full."
}

// pipelineTrainTreeVerifiedCarsFromFlag reads --tree-verified-cars, nil when
// it is not named.
func pipelineTrainTreeVerifiedCarsFromFlag(command *cobra.Command) (*bool, error) {
	if command.Flags().Lookup("tree-verified-cars") == nil || !command.Flags().Changed("tree-verified-cars") {
		return nil, nil
	}
	named, _ := command.Flags().GetString("tree-verified-cars")
	switch strings.ToLower(strings.TrimSpace(named)) {
	case "on":
		isOn := true
		return &isOn, nil
	case "off":
		isOn := false
		return &isOn, nil
	}
	return nil, withExitCode(exitUsage, fmt.Errorf("--tree-verified-cars must be on or off, got %q", named))
}

// pipelineTrainTreeVerifiedCarsNotStored is pipelineTrainCriterionNotStored
// for --tree-verified-cars.
func pipelineTrainTreeVerifiedCarsNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	if request.TreeVerifiedCars == nil || settings.TreeVerifiedCars != nil {
		return nil
	}
	return errors.New("the platform did not store --tree-verified-cars: it predates tree-verified cars; " +
		"the other settings shown were stored")
}

// pipelineTrainRedMainModeSentence says whether the train parks cars that fail
// only where the base branch fails. It is empty for a platform that sent no
// value, which predates red main mode.
func pipelineTrainRedMainModeSentence(settings client.PipelineMergeTrainSettings) string {
	if settings.RedMainMode == nil {
		return ""
	}
	if !*settings.RedMainMode {
		return "Red main mode: off; a car that fails is judged on its own run whatever main's run says."
	}
	return "Red main mode: on; while main's push run is red, a car that fails only where main fails waits for " +
		"main instead of leaving, main's fix goes ahead of the queue, and the waiting cars resume when main is green."
}

// pipelineTrainMainSentence is the train's line about a red main: the
// platform's summary, "Main is red: <summary>", or "" while main is not red
// or the platform predates red main mode.
func pipelineTrainMainSentence(main *client.PipelineMergeTrainMain) string {
	if main == nil || !main.IsRed {
		return ""
	}
	if main.Summary != nil && *main.Summary != "" {
		return "Main is red: " + *main.Summary + "."
	}
	return fmt.Sprintf("Main is red on %s; %d entries waiting.", strings.Join(main.FailingSteps, ", "),
		main.WaitingForMain)
}

// pipelineTrainRedMainModeFromFlag reads --red-main-mode, nil when it is not
// named.
func pipelineTrainRedMainModeFromFlag(command *cobra.Command) (*bool, error) {
	if command.Flags().Lookup("red-main-mode") == nil || !command.Flags().Changed("red-main-mode") {
		return nil, nil
	}
	named, _ := command.Flags().GetString("red-main-mode")
	switch strings.ToLower(strings.TrimSpace(named)) {
	case "on":
		isOn := true
		return &isOn, nil
	case "off":
		isOn := false
		return &isOn, nil
	}
	return nil, withExitCode(exitUsage, fmt.Errorf("--red-main-mode must be on or off, got %q", named))
}

// pipelineTrainRedMainModeNotStored is pipelineTrainCriterionNotStored for
// --red-main-mode.
func pipelineTrainRedMainModeNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	if request.RedMainMode == nil || settings.RedMainMode != nil {
		return nil
	}
	return errors.New("the platform did not store --red-main-mode: it predates red main mode; " +
		"the other settings shown were stored")
}

// pipelineTrainBatchWhenCongestedSentence says whether auto-admit boards a
// ready pull request before its own run passed while CI is congested. It is
// empty for a platform that sent no value, which predates the setting.
func pipelineTrainBatchWhenCongestedSentence(settings client.PipelineMergeTrainSettings) string {
	switch settings.BatchWhenCongested {
	case "off":
		return "Batch when congested: off; a pull request waits for its own run as its criterion says."
	case "on":
		return "Batch when congested: on; while 20 or more runs are queued in CI, auto-admit boards a ready pull " +
			"request before its own run passed, and its car run is its test."
	}
	return ""
}

// pipelineTrainBatchWhenCongestedFromFlag reads --batch-when-congested, nil
// when it is not named.
func pipelineTrainBatchWhenCongestedFromFlag(command *cobra.Command) (*string, error) {
	if command.Flags().Lookup("batch-when-congested") == nil || !command.Flags().Changed("batch-when-congested") {
		return nil, nil
	}
	named, _ := command.Flags().GetString("batch-when-congested")
	value := strings.ToLower(strings.TrimSpace(named))
	if value == "on" || value == "off" {
		return &value, nil
	}
	return nil, withExitCode(exitUsage, fmt.Errorf("--batch-when-congested must be on or off, got %q", named))
}

// pipelineTrainBatchWhenCongestedNotStored is pipelineTrainCriterionNotStored
// for --batch-when-congested.
func pipelineTrainBatchWhenCongestedNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	if request.BatchWhenCongested == nil || settings.BatchWhenCongested != "" {
		return nil
	}
	return errors.New("the platform did not store --batch-when-congested: it predates batching when congested; " +
		"the other settings shown were stored")
}

// pipelineTrainSideLanesSentence says how many suspects of a failed car run
// the train tests alone at once. It is empty for a platform that sent no
// value, which predates the setting.
func pipelineTrainSideLanesSentence(settings client.PipelineMergeTrainSettings) string {
	if settings.SideLanes == nil {
		return ""
	}
	isAuto := settings.SideLanesAuto != nil && *settings.SideLanesAuto
	if *settings.SideLanes <= 0 && !isAuto {
		return "Side lanes: off; a car whose run failed on its own work leaves the train, and a failed batch is " +
			"split in two and tested again half by half."
	}
	return fmt.Sprintf("Side lanes: %d%s; the pull requests a failed car run can be are set aside and tested alone "+
		"on the base branch head, up to %d at once, while the others are rebuilt and the train goes on.",
		*settings.SideLanes, pipelineTrainAutoSuffix(*settings.SideLanes, settings.SideLanesAuto, settings.SideLanesReason),
		*settings.SideLanes)
}

// pipelineTrainAutoSuffix is " (auto: <reason>)" for a setting the train picks
// itself, " (auto)" when the platform gave no reason, and empty for a number.
// The platform's reason opens with the number, "8: 2 of the last 30 …", which
// the sentence already says, so that opening is left out.
func pipelineTrainAutoSuffix(number int, isAuto *bool, reason *string) string {
	if isAuto == nil || !*isAuto {
		return ""
	}
	if reason == nil {
		return " (auto)"
	}
	explanation := strings.TrimSpace(*reason)
	explanation = strings.TrimSpace(strings.TrimPrefix(explanation, fmt.Sprintf("%d:", number)))
	explanation = strings.TrimSuffix(explanation, ".")
	if explanation == "" {
		return " (auto)"
	}
	return fmt.Sprintf(" (auto: %s)", explanation)
}

// pipelineTrainCountFromFlag reads --max-cars or --side-lanes: auto, or a
// number from minimum to maximum. It is nil when the flag is not named, so a
// setting in auto stays in auto unless the user names a number.
func pipelineTrainCountFromFlag(command *cobra.Command, flagName string, minimum int,
	maximum int) (*client.PipelineMergeTrainCount, error) {
	if command.Flags().Lookup(flagName) == nil || !command.Flags().Changed(flagName) {
		return nil, nil
	}
	value, _ := command.Flags().GetString(flagName)
	value = strings.ToLower(strings.TrimSpace(value))
	if value == client.PipelineMergeTrainAuto {
		return client.PipelineMergeTrainAutoCount(), nil
	}
	number, parseError := strconv.Atoi(value)
	if parseError != nil || number < minimum || number > maximum {
		return nil, withExitCode(exitUsage, fmt.Errorf("--%s must be between %d and %d or auto, got %q",
			flagName, minimum, maximum, value))
	}
	return client.PipelineMergeTrainNumber(number), nil
}

// pipelineTrainSideLanesNotStored is pipelineTrainCriterionNotStored for
// --side-lanes.
func pipelineTrainSideLanesNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	if request.SideLanes == nil {
		return nil
	}
	if settings.SideLanes == nil {
		return errors.New("the platform did not store --side-lanes: it predates side lanes; " +
			"the other settings shown were stored")
	}
	return pipelineTrainAutoNotStored("side-lanes", request.SideLanes, settings.SideLanesAuto)
}

// pipelineTrainMaxCarsNotStored says when --max-cars auto was not stored.
func pipelineTrainMaxCarsNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	return pipelineTrainAutoNotStored("max-cars", request.MaxCars, settings.MaxCarsAuto)
}

// pipelineTrainAutoNotStored reports a write of auto that did not read back
// as auto: a platform that predates auto sends no auto flag at all.
func pipelineTrainAutoNotStored(flagName string, requested *client.PipelineMergeTrainCount, isAuto *bool) error {
	if requested == nil || !requested.IsAuto || (isAuto != nil && *isAuto) {
		return nil
	}
	if isAuto == nil {
		return fmt.Errorf("the platform did not store --%s auto: it predates auto; "+
			"the other settings shown were stored", flagName)
	}
	return fmt.Errorf("the platform did not store --%s auto; the other settings shown were stored", flagName)
}

// The platform's bounds on max_cars and side_lanes.
const (
	pipelineTrainMinCars      = 1
	pipelineTrainMaxCars      = 16
	pipelineTrainMaxSideLanes = 8
)

// pipelineTrainMaxParallelCars is the most batches a fixed --parallel-cars
// sets, and pipelineTrainMaxParallelCarsCeiling the highest
// --parallel-cars-ceiling, the most batches auto may choose.
const (
	pipelineTrainMaxParallelCars        = 4
	pipelineTrainMaxParallelCarsCeiling = 8
)

// pipelineTrainParallelCarsSentence says how many batches the train tests at
// once, and in auto the ceiling and the number it last chose with its
// reason. It is empty for a platform that sent no value, which predates the
// setting.
func pipelineTrainParallelCarsSentence(settings client.PipelineMergeTrainSettings) string {
	if settings.ParallelCarsAuto != nil && *settings.ParallelCarsAuto {
		ceiling := "the platform's ceiling"
		if settings.ParallelCarsCeiling != nil {
			ceiling = fmt.Sprintf("%d", *settings.ParallelCarsCeiling)
		}
		if settings.ParallelCarsDecision == nil {
			return fmt.Sprintf("Parallel cars: auto, up to %s batches at once as free CI allows; "+
				"not decided yet.", ceiling)
		}
		return fmt.Sprintf("Parallel cars: auto, up to %s batches at once as free CI allows; now %d (%s).",
			ceiling, settings.ParallelCarsDecision.ParallelCars, settings.ParallelCarsDecision.Reason)
	}
	if settings.ParallelCars == nil {
		return ""
	}
	if *settings.ParallelCars <= 1 {
		return "Parallel cars: 1; one batch is tested at a time."
	}
	return fmt.Sprintf("Parallel cars: %d; up to %d batches are tested at once, each built on the one ahead.",
		*settings.ParallelCars, *settings.ParallelCars)
}

// pipelineTrainParallelCarsFromFlags reads --parallel-cars (a number from 1
// to pipelineTrainMaxParallelCars, or auto) and --parallel-cars-ceiling, each
// nil when it is not named.
func pipelineTrainParallelCarsFromFlags(command *cobra.Command) (any, *int, error) {
	var parallelCars any
	if command.Flags().Lookup("parallel-cars") != nil && command.Flags().Changed("parallel-cars") {
		value, _ := command.Flags().GetString("parallel-cars")
		value = strings.ToLower(strings.TrimSpace(value))
		if value == client.PipelineMergeTrainParallelCarsAuto {
			parallelCars = value
		} else {
			number, parseError := strconv.Atoi(value)
			if parseError != nil || number < 1 || number > pipelineTrainMaxParallelCars {
				return nil, nil, withExitCode(exitUsage, fmt.Errorf(
					"--parallel-cars must be a number from 1 to %d or auto, got %q",
					pipelineTrainMaxParallelCars, value))
			}
			parallelCars = number
		}
	}
	if command.Flags().Lookup("parallel-cars-ceiling") == nil || !command.Flags().Changed("parallel-cars-ceiling") {
		return parallelCars, nil, nil
	}
	ceiling, _ := command.Flags().GetInt("parallel-cars-ceiling")
	if ceiling < 1 || ceiling > pipelineTrainMaxParallelCarsCeiling {
		return nil, nil, withExitCode(exitUsage, fmt.Errorf("--parallel-cars-ceiling must be between 1 and %d, got %d",
			pipelineTrainMaxParallelCarsCeiling, ceiling))
	}
	return parallelCars, &ceiling, nil
}

// pipelineTrainParallelCarsNotStored is pipelineTrainCriterionNotStored for
// --parallel-cars and --parallel-cars-ceiling: a platform that predates
// parallel cars reports no parallel_cars, and one that predates auto no
// parallel_cars_auto.
func pipelineTrainParallelCarsNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	if request.ParallelCars != nil && settings.ParallelCars == nil {
		return errors.New("the platform did not store --parallel-cars: it predates parallel cars; " +
			"the other settings shown were stored")
	}
	isAutoNamed := request.ParallelCars == client.PipelineMergeTrainParallelCarsAuto ||
		request.ParallelCarsCeiling != nil
	if isAutoNamed && settings.ParallelCarsAuto == nil {
		return errors.New("the platform did not store --parallel-cars auto or --parallel-cars-ceiling: it " +
			"predates parallel cars in auto; the other settings shown were stored")
	}
	return nil
}

// pipelineTrainReadyCarSentence qualifies a write that named ready: the sentence
// a read prints says what enters, and this one what that costs, which a person
// deciding it needs once rather than on every list.
const pipelineTrainReadyCarSentence = "At ready the car's run is the only run that has to pass before the merge, " +
	"so use it only once this repository's cars run everything its pull request runs do."

// pipelineTrainCriterionFromFlag reads --auto-admit-criterion, nil when it is
// not named. The vocabulary is closed, so a misspelling is refused here before
// anything is sent; the platform validates it again.
func pipelineTrainCriterionFromFlag(command *cobra.Command) (*string, error) {
	if !command.Flags().Changed("auto-admit-criterion") {
		return nil, nil
	}
	named, _ := command.Flags().GetString("auto-admit-criterion")
	criterion := strings.ToLower(strings.TrimSpace(named))
	if !slices.Contains(client.PipelineMergeTrainCriteria, criterion) {
		return nil, withExitCode(exitUsage, fmt.Errorf("--auto-admit-criterion must be %s, got %q",
			strings.Join(client.PipelineMergeTrainCriteria, ", "), named))
	}
	return &criterion, nil
}

// pipelineTrainProtectedPathsFromFlags reads the protected path flags into the
// three things the platform takes: nil when none is named, a pointer to a nil
// slice to restore the default list, and a pointer to the list otherwise.
//
// An empty --auto-admit-protected-paths is refused rather than sent as []. That
// list lets migrations and deploy values into the train before their own run
// passed, and a script whose variable came out empty must not choose it, so
// protecting nothing takes its own flag.
func pipelineTrainProtectedPathsFromFlags(command *cobra.Command) (*[]string, error) {
	if isDefault, _ := command.Flags().GetBool("auto-admit-protected-paths-default"); isDefault {
		defaultList := []string(nil)
		return &defaultList, nil
	}
	if isNone, _ := command.Flags().GetBool("auto-admit-protected-paths-none"); isNone {
		nothing := []string{}
		return &nothing, nil
	}
	if !command.Flags().Changed("auto-admit-protected-paths") {
		return nil, nil
	}
	named, _ := command.Flags().GetStringSlice("auto-admit-protected-paths")
	if len(named) == 0 {
		return nil, withExitCode(exitUsage, errors.New("--auto-admit-protected-paths names no pattern: name at least "+
			"one, or pass --auto-admit-protected-paths-default for the default list or "+
			"--auto-admit-protected-paths-none to protect nothing"))
	}
	if len(named) > client.PipelineMergeTrainProtectedPathsLimit {
		return nil, withExitCode(exitUsage, fmt.Errorf("--auto-admit-protected-paths takes at most %d patterns, got %d",
			client.PipelineMergeTrainProtectedPathsLimit, len(named)))
	}
	patterns := make([]string, 0, len(named))
	for _, pattern := range named {
		trimmed := strings.TrimSpace(pattern)
		if trimmed == "" || trimmed == "!" {
			return nil, withExitCode(exitUsage, fmt.Errorf("--auto-admit-protected-paths has an empty pattern: %q",
				strings.Join(named, ",")))
		}
		if len(trimmed) > client.PipelineMergeTrainProtectedPathLengthLimit {
			return nil, withExitCode(exitUsage, fmt.Errorf(
				"--auto-admit-protected-paths takes patterns of at most %d characters, one has %d",
				client.PipelineMergeTrainProtectedPathLengthLimit, len(trimmed)))
		}
		patterns = append(patterns, trimmed)
	}
	return &patterns, nil
}

// pipelineTrainExclusionList is one of auto-admit's exclusion lists as
// 'ankra pipeline train enable' takes it: the flag that names the list, the flag
// that clears it, what one entry is called, and the platform's bounds.
type pipelineTrainExclusionList struct {
	flag        string
	noneFlag    string
	noun        string
	limit       int
	lengthLimit int
}

var (
	pipelineTrainExcludedPathsList = pipelineTrainExclusionList{flag: "auto-admit-excluded-paths",
		noneFlag: "auto-admit-excluded-paths-none", noun: "pattern",
		limit:       client.PipelineMergeTrainExcludedPathsLimit,
		lengthLimit: client.PipelineMergeTrainExcludedPathLengthLimit}
	pipelineTrainExcludedLabelsList = pipelineTrainExclusionList{flag: "auto-admit-excluded-labels",
		noneFlag: "auto-admit-excluded-labels-none", noun: "label",
		limit:       client.PipelineMergeTrainExcludedLabelsLimit,
		lengthLimit: client.PipelineMergeTrainExcludedLabelLengthLimit}
)

// pipelineTrainExclusionListFromFlags reads one exclusion list's two flags into
// what the platform takes: nil when neither is named, a pointer to an empty
// list to exclude nothing by that class, and a pointer to the list otherwise.
//
// An empty list flag is refused rather than sent as []. Clearing the list lets
// pull requests a person was meant to add into the train by themselves, and a
// script whose variable came out empty must not choose that, so excluding
// nothing takes its own flag. A bare ! is refused as the platform refuses it.
func pipelineTrainExclusionListFromFlags(command *cobra.Command, list pipelineTrainExclusionList) (*[]string, error) {
	if isNone, _ := command.Flags().GetBool(list.noneFlag); isNone {
		nothing := []string{}
		return &nothing, nil
	}
	if !command.Flags().Changed(list.flag) {
		return nil, nil
	}
	named, _ := command.Flags().GetStringSlice(list.flag)
	if len(named) == 0 {
		return nil, withExitCode(exitUsage, fmt.Errorf("--%s names no %s: name at least one, or pass --%s to "+
			"exclude nothing", list.flag, list.noun, list.noneFlag))
	}
	if len(named) > list.limit {
		return nil, withExitCode(exitUsage, fmt.Errorf("--%s takes at most %d %ss, got %d", list.flag, list.limit,
			list.noun, len(named)))
	}
	entries := make([]string, 0, len(named))
	for _, entry := range named {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" || trimmed == "!" {
			return nil, withExitCode(exitUsage, fmt.Errorf("--%s has an empty %s: %q", list.flag, list.noun,
				strings.Join(named, ",")))
		}
		if len(trimmed) > list.lengthLimit {
			return nil, withExitCode(exitUsage, fmt.Errorf("--%s takes %ss of at most %d characters, one has %d",
				list.flag, list.noun, list.lengthLimit, len(trimmed)))
		}
		entries = append(entries, trimmed)
	}
	return &entries, nil
}

// pipelineTrainExclusionBound is one of auto-admit's size bounds as flags: the
// flag that sets it (flag-none removes it) and the largest value the platform
// takes.
type pipelineTrainExclusionBound struct {
	flag  string
	limit int
}

var (
	pipelineTrainMaxChangedFilesBound = pipelineTrainExclusionBound{flag: "auto-admit-max-changed-files",
		limit: client.PipelineMergeTrainMaxChangedFilesLimit}
	pipelineTrainMaxChangedLinesBound = pipelineTrainExclusionBound{flag: "auto-admit-max-changed-lines",
		limit: client.PipelineMergeTrainMaxChangedLinesLimit}
)

// pipelineTrainBoundFromFlags reads a size bound's two flags into the three
// things the platform takes: nil when neither is named, a pointer to a nil
// bound to remove it, which is sent as null because the platform refuses 0,
// and a pointer to the bound otherwise.
func pipelineTrainBoundFromFlags(command *cobra.Command, bound pipelineTrainExclusionBound) (**int, error) {
	if isNone, _ := command.Flags().GetBool(bound.flag + "-none"); isNone {
		var noBound *int
		return &noBound, nil
	}
	if !command.Flags().Changed(bound.flag) {
		return nil, nil
	}
	value, _ := command.Flags().GetInt(bound.flag)
	if value < 1 || value > bound.limit {
		return nil, withExitCode(exitUsage, fmt.Errorf("--%s must be between 1 and %d, got %d; pass --%s-none "+
			"to remove the bound", bound.flag, bound.limit, value, bound.flag))
	}
	stored := &value
	return &stored, nil
}

// pipelineTrainStaleGreenFromFlag reads --auto-admit-stale-green, nil when it
// is not named. The vocabulary is closed, so a misspelling is refused here
// before anything is sent; the platform validates it again.
func pipelineTrainStaleGreenFromFlag(command *cobra.Command) (*string, error) {
	if !command.Flags().Changed("auto-admit-stale-green") {
		return nil, nil
	}
	named, _ := command.Flags().GetString("auto-admit-stale-green")
	rule := strings.ToLower(strings.TrimSpace(named))
	if !slices.Contains(client.PipelineMergeTrainStaleGreenRules, rule) {
		return nil, withExitCode(exitUsage, fmt.Errorf("--auto-admit-stale-green must be %s, got %q",
			strings.Join(client.PipelineMergeTrainStaleGreenRules, " or "), named))
	}
	return &rule, nil
}

// pipelineTrainIsolateFailuresFromFlag reads --isolate-failures, nil when it is
// not named. The vocabulary is closed, so a misspelling is refused here before
// anything is sent; the platform validates it again.
func pipelineTrainIsolateFailuresFromFlag(command *cobra.Command) (*string, error) {
	if command.Flags().Lookup("isolate-failures") == nil || !command.Flags().Changed("isolate-failures") {
		return nil, nil
	}
	named, _ := command.Flags().GetString("isolate-failures")
	mode := strings.ToLower(strings.TrimSpace(named))
	if !slices.Contains(client.PipelineMergeTrainIsolateFailuresModes, mode) {
		return nil, withExitCode(exitUsage, fmt.Errorf("--isolate-failures must be %s, got %q",
			strings.Join(client.PipelineMergeTrainIsolateFailuresModes, ", "), named))
	}
	return &mode, nil
}

// pipelineTrainIsolateFailuresSentence says what the train does with the cars
// behind a car that failed on its own work. It is empty for a platform that
// sent no mode, which predates the setting, and at off, the default, unless a
// write named it.
func pipelineTrainIsolateFailuresSentence(settings client.PipelineMergeTrainSettings, isNamed bool) string {
	switch settings.IsolateFailures {
	case "":
		return ""
	case client.PipelineMergeTrainIsolateFailuresOff:
		if !isNamed {
			return ""
		}
		return "Isolate failures: off; the cars behind a car that failed on its own work are rebuilt behind the " +
			"cars that remain."
	case client.PipelineMergeTrainIsolateFailuresShadow:
		return "Isolate failures: shadow; the cars behind a failed car are rebuilt as before, and the train " +
			"records which ones on would have tested alone."
	case client.PipelineMergeTrainIsolateFailuresOn:
		return "Isolate failures: on; a car behind a car that failed on its own work, whose pull request changes " +
			"none of the failed pull requests' files, is tested alone on the base branch head and merges in its " +
			"turn when that run passes."
	}
	return "Isolate failures: " + settings.IsolateFailures + "."
}

// pipelineTrainIsolateFailuresNotStored is pipelineTrainCriterionNotStored for
// --isolate-failures.
func pipelineTrainIsolateFailuresNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	if request.IsolateFailures == nil || settings.IsolateFailures != "" {
		return nil
	}
	return fmt.Errorf("the platform did not store --isolate-failures %s: it predates isolating failures; "+
		"the other settings shown were stored", *request.IsolateFailures)
}

// pipelineTrainBuildFailureAttributionFromFlag reads --build-failure-attribution,
// nil when it is not named. The vocabulary is closed, so a misspelling is
// refused here before anything is sent; the platform validates it again.
func pipelineTrainBuildFailureAttributionFromFlag(command *cobra.Command) (*string, error) {
	if command.Flags().Lookup("build-failure-attribution") == nil ||
		!command.Flags().Changed("build-failure-attribution") {
		return nil, nil
	}
	named, _ := command.Flags().GetString("build-failure-attribution")
	mode := strings.ToLower(strings.TrimSpace(named))
	if !slices.Contains(client.PipelineMergeTrainBuildFailureAttributionModes, mode) {
		return nil, withExitCode(exitUsage, fmt.Errorf("--build-failure-attribution must be %s, got %q",
			strings.Join(client.PipelineMergeTrainBuildFailureAttributionModes, ", "), named))
	}
	return &mode, nil
}

// pipelineTrainBuildFailureAttributionSentence says what the train does with a
// car run that fails to compile. It is empty for a platform that sent no mode,
// which predates the setting, and at off, the default, unless a write named
// it.
func pipelineTrainBuildFailureAttributionSentence(settings client.PipelineMergeTrainSettings, isNamed bool) string {
	switch settings.BuildFailureAttribution {
	case "":
		return ""
	case client.PipelineMergeTrainBuildFailureAttributionOff:
		if !isNamed {
			return ""
		}
		return "Build failure attribution: off; a car run that fails to compile is decided as any failure."
	case client.PipelineMergeTrainBuildFailureAttributionShadow:
		return "Build failure attribution: shadow; a car run that fails to compile is decided as before, and the " +
			"train records which pull request on would have taken out."
	case client.PipelineMergeTrainBuildFailureAttributionOn:
		return "Build failure attribution: on; when a car run's Go compile errors name one pull request, it " +
			"leaves the train (breaks_build_against_main) and the others stay."
	}
	return "Build failure attribution: " + settings.BuildFailureAttribution + "."
}

// pipelineTrainBuildFailureAttributionNotStored is
// pipelineTrainCriterionNotStored for --build-failure-attribution.
func pipelineTrainBuildFailureAttributionNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	if request.BuildFailureAttribution == nil || settings.BuildFailureAttribution != "" {
		return nil
	}
	return fmt.Errorf("the platform did not store --build-failure-attribution %s: it predates attributing build "+
		"failures; the other settings shown were stored", *request.BuildFailureAttribution)
}

// pipelineTrainExclusionsNotStored is pipelineTrainCriterionNotStored for the
// exclusions, whichever flag named one. A platform that has them answers both
// lists on every write, so an answer carrying none of the three predates them;
// that also tells a bound the write removed, which reads null, from one the
// platform never stored.
func pipelineTrainExclusionsNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	isNamed := request.AutoAdmitExcludedPaths != nil || request.AutoAdmitExcludedLabels != nil ||
		request.AutoAdmitMaxChangedFiles != nil
	if !isNamed || pipelineTrainHasExclusions(*settings) {
		return nil
	}
	return errors.New("the platform did not store the auto-admit exclusions: it predates them; " +
		"the other settings shown were stored")
}

// pipelineTrainMaxChangedLinesNotStored is pipelineTrainCriterionNotStored for
// --auto-admit-max-changed-lines. The line bound arrived after the other
// exclusions, so a platform that answers them may still predate it: a bound
// the write set that reads back null was not stored. A removed bound reads null
// either way, so it says nothing.
func pipelineTrainMaxChangedLinesNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	if request.AutoAdmitMaxChangedLines == nil || *request.AutoAdmitMaxChangedLines == nil ||
		settings.AutoAdmitMaxChangedLines != nil {
		return nil
	}
	return fmt.Errorf("the platform did not store --auto-admit-max-changed-lines %d: it predates the changed-line "+
		"bound; the other settings shown were stored", **request.AutoAdmitMaxChangedLines)
}

// pipelineTrainStaleGreenNotStored is pipelineTrainCriterionNotStored for
// --auto-admit-stale-green.
func pipelineTrainStaleGreenNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	if request.AutoAdmitStaleGreen == nil || settings.AutoAdmitStaleGreen != "" {
		return nil
	}
	return fmt.Errorf("the platform did not store --auto-admit-stale-green %s: it predates the stale green rule; "+
		"the other settings shown were stored", *request.AutoAdmitStaleGreen)
}

// pipelineTrainCriterionNotStored is the error for a write that named a
// criterion the platform's answer does not carry: the platform predates it, so
// whatever else the write named is stored and the criterion is not.
func pipelineTrainCriterionNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	if request.AutoAdmitCriterion == nil || settings.AutoAdmitCriterion != "" {
		return nil
	}
	return fmt.Errorf("the platform did not store --auto-admit-criterion %s: it predates the auto-admit criterion; "+
		"the other settings shown were stored", *request.AutoAdmitCriterion)
}

// pipelineTrainProtectedPathsNotStored is pipelineTrainCriterionNotStored for
// the protected paths, whichever of the three flags named them.
func pipelineTrainProtectedPathsNotStored(request client.SetPipelineMergeTrainSettingsRequest,
	settings *client.PipelineMergeTrainSettings) error {
	if request.AutoAdmitProtectedPaths == nil || settings.AutoAdmitProtectedPaths != nil {
		return nil
	}
	return errors.New("the platform did not store the protected paths: it predates them; " +
		"the other settings shown were stored")
}

const pipelineTrainEnableLong = `Switch the merge train on and set how it runs. A flag you leave out keeps its
current value.

--max-cars <n>|auto sets how many pull requests are tested at once, each
stacked on the ones ahead of it, from 1 to 16. auto has the train pick it on
every pass as the batch size that merges the most per car run, from the share
of the last 30 pull requests to leave the train that failed on their own work;
with fewer than 10 of them it keeps the number last set. A number takes it out
of auto. enable and list print the number in use with "(auto: <reason>)".

--auto-admit off|shadow|on decides whether the train adds pull requests by
itself. shadow only records which ones it would add.

--auto-admit-criterion green|ready_shadow|ready says what auto-admit waits for
once it is on. Every other auto-admit rule applies under all three: a draft, an
ankra:hold label, a blocked review or an exclusion keeps a pull request out.

  green         A pull request enters once its own run has passed. Every
                repository's default.
  ready_shadow  Still enters at green, and records which pull requests ready
                would have added while their own run was going, as
                ready_shadow_admit in 'ankra pipeline train list'. Use it to
                read what ready would do first.
  ready         A pull request enters when it is marked ready, before its own
                run has passed, unless a step of that run already failed or
                GitHub says it does not merge cleanly. If its own run fails
                before its car has passed, it leaves the train. A pull request
                that changes a protected path, or whose list of changes could
                not be read in full, keeps the green rule and waits for its own
                run to pass.

At ready the car's run is the only run that has to pass before the merge, so
use it only once this repository's cars run everything its pull request runs
do. Going back to green leaves the entries already in the train where they are.

--auto-admit-protected-paths <glob,...> sets the paths that keep the green rule
at ready: at most 50 GitHub-style patterns of at most 256 characters, where the
last matching pattern wins and a leading ! excludes.
--auto-admit-protected-paths-default restores the default list, alembic/**,
deploy/charts/*/values.yaml and deploy/charts/*/values.schema.json.
--auto-admit-protected-paths-none protects nothing, so migrations and deploy
values enter at ready too. An empty --auto-admit-protected-paths is refused.

Exclusions are the pull requests auto-admit leaves to a person under every
criterion. Auto-admit never adds a pull request that changes an excluded path,
carries an excluded label, or changes more files or lines than a bound. Add one
excluded by a path or a bound yourself with 'ankra pipeline train add'. One
that carries an excluded label is refused by 'add' too, as for ankra:hold and
needs-human: remove the label to add it. 'ankra pipeline train list' shows it
as excluded_path, excluded_label or excluded_size, with the reason. A pull
request whose list of changes could not be read in full is left out the same
way while a path or the file bound is set, and one whose line count GitHub did
not answer while the line bound is set. A repository excludes nothing until you
set an exclusion.

--auto-admit-excluded-paths <glob,...> sets the excluded paths: at most 50
patterns of at most 256 characters, in the syntax of the protected paths.
--auto-admit-excluded-labels <label,...> sets the excluded labels: at most 20
labels of at most 50 characters, compared without regard to case.
--auto-admit-max-changed-files <n> sets the file bound, from 1 to 100000
changed files.
--auto-admit-max-changed-lines <n> sets the line bound, from 1 to 10000000
changed lines: additions plus deletions, as GitHub shows them.
--auto-admit-excluded-paths-none, --auto-admit-excluded-labels-none,
--auto-admit-max-changed-files-none and --auto-admit-max-changed-lines-none
each clear one of the four. An empty --auto-admit-excluded-paths or
--auto-admit-excluded-labels is refused.

--auto-admit-stale-green hold|admit says what auto-admit does with a pull
request whose own run passed more than 24 hours ago. hold, the default, keeps
it out as stale_green until a newer run passes. admit adds it anyway when every
other rule holds, and the train's car tests it merged onto the base branch.

A service account token may set green or ready_shadow. It may not set ready,
change the protected paths, change an exclusion or set stale green to admit:
those need a human member, and the platform refuses the token with its reason.

--infrastructure-recovery on|off decides whether the train recovers from
infrastructure outcomes itself. Off by default. On:

  - A car that passed but that GitHub will not merge because the pull
    request's own required check timed out, was cancelled or never got a CI
    node is set aside (queued, reason waiting_for_head_check) so the pull
    requests behind it go on merging. The train re-runs that check once and
    puts the pull request back at its place when the check passes. A check
    that failed on the change takes it out (head_check_failed).
  - A car left with no run for 15 minutes is rebuilt (car_without_run).
  - A car whose run gave no verdict, because it tested nothing or timed out
    while the CI pool could not place its other steps, is never taken out as
    failed and never splits its batch. It is rebuilt three times at once, then
    every 10 minutes (run_unplaced, or run_infrastructure, with both times in
    the detail), until such runs have gone on for 12 hours, when it leaves as
    run_untested, which says nothing against the pull request.
  - While at least 3 of the organisation's pipeline runs that concluded in the
    last 15 minutes, and at least half of them, ended without testing their
    change, the train builds no new car. The entry it would have built stays
    queued and its check reads Waiting for the CI pool; cars already being
    tested keep their runs and a passed first car still merges. It resumes by
    itself once those runs are older than 15 minutes or outnumbered.

--trusted-head-run on|off decides whether the first car may merge on its pull
request's own run instead of a run of its own. Off by default. On, a car built
on the base branch head whose tree is exactly its pull request's head, where
that head's newest pull request run passed in the last 24 hours under the same
pipeline definition and authority and every other check on the head passed,
merges on that run: the entry reads passed (head_run_reused) and its run is the
pull request's. Only the first car can, never one behind another car. Switch
it on only for a repository whose cars run nothing its pull request runs do
not. A service account token may switch it off but not on.

--tree-verified-cars on|off decides when a car counts on its pull request's own
run. A pipeline can skip stages on a car whose pull requests already passed them
(ankra.merge_train.members_verified). Off by default: that holds whenever every
pull request in the car passed its own run at its head, whatever tree that run
tested. On, it holds only for a car of one pull request whose own run checked
out a commit with exactly the car's tree, under the authority a car run would
get; every batch, and a car whose base branch moved since that run, runs those
stages in full. The car's check says why. A service account token may switch
it on but not off.

--red-main-mode on|off decides what the train does while the base branch's own
push run is red. Off by default. On, a car that fails only on steps or tests
main also fails waits for main (queued, waiting_for_main) with its attempt
given back instead of leaving the train, a queued pull request labelled
fixes-main, titled "fix(ci): red main" or changing a failing test's file is
moved ahead of the queue, the organisation is notified once when main turns
red and once when it recovers, and the waiting entries resume by themselves.
ankra pipeline train list says "Main is red: ..." while it is.

--side-lanes <n> sets how many suspects of a failed car run the train tests
alone at once, beside the train, from 0 to 8. 0, the default, is no side lane:
a car whose run failed on its own work leaves the train, and a failed batch is
split in two and tested again half by half. Above 0, the train names the pull
requests the failure can be (those whose changed files match the paths of a
stage that failed; every pull request in the batch when a failed stage has no
paths or its paths cannot be read), sets them aside (suspect_set_aside) and
rebuilds the others at once as one batch, and tests each suspect alone on the
base branch head, up to n at once. A suspect that passes alone goes back in the
train behind its cars (suspect_cleared); one that fails alone leaves as
run_failed. When every suspect of a failed run had already passed alone, the
last of them leaves as run_failed, failing only together with the others. A run
that gave no verdict sets nobody aside. Setting it back to 0 puts every suspect
back in the train (side_lane_closed). --side-lanes auto has the train pick it on
every pass: one lane for each suspect set aside, bounded by the organisation's
free pipeline run slots less one kept for the train's own car, from 1 to 8. A
number takes it out of auto.

--parallel-cars <n> tests n batches of --max-cars pull requests at once, from 1
to 4: each batch is built on the last car of the batch ahead of it and its run
starts at once, and batches still merge in order. --parallel-cars auto lets the
train choose n itself on every pass: the batches already holding a car, plus as
many more as the CI pool's free step slots hold at the repository's measured
peak steps per car run, beside a tenth of the pool kept for pull request runs,
up to --parallel-cars-ceiling (1 to 8, 4 by default). It adds no batch while a
step waits on a CI slot, while the CI pool is losing runs or while the pool
cannot be read, and it never cuts a batch already testing, so a full pool only
stops new batches. 'ankra pipeline train list' shows the number it chose and
why; a number for --parallel-cars takes the train out of auto.

--batch-when-congested on|off lets auto-admit board a ready pull request before
its own run passed while the organisation has 20 or more runs queued in CI: the
pull request's car run is its test, and its own run is stopped while it is still
queued, never once a step started. Every other auto-admit rule still holds (not
a draft, not held, no excluded label, path or size, author trusted, review
clear, dependencies landed, merges cleanly, no step of its run failed), and a
pull request touching a protected path still waits for its own run. Below 20
queued runs nothing changes. Off by default; it acts only while --auto-admit is
on. 'ankra pipeline train list' notes an entry that boarded without its own run.
A service account token may switch it off but not on.

--isolate-failures off|shadow|on says what the train does with the cars built
behind a car that failed on its own work (run_failed, a suspect set aside, a
failed batch). off, the default, rebuilds them behind the cars that remain
(predecessor_changed), where the next failure ahead rebuilds them again. on
tests each one whose pull request changes none of the failed pull requests'
files, and that is not part of a stack, alone on the base branch head
(isolated_from_failure), so a failure takes out only the failing car. An
isolated car merges in its turn when its run passed on the base branch head as
it still stands; one whose base branch moved first goes back in the train
(isolated_rejoined). shadow decides as off and records which cars on would have
isolated, in the ankra_pipeline_merge_train_isolation_total metric.

--build-failure-attribution off|shadow|on says what the train does with a car
run that fails to compile. off, the default, decides it as any failure: the
side lane tests its pull requests alone, or the batch is split. on reads the
failed step's log for Go compile errors and matches each error's file and the
symbol it names against the pull requests the run tested: when exactly one is
implicated it leaves the train at once (breaks_build_against_main), its compile
errors in the reason and in a comment on the pull request, and the others stay
in the train as ordinary cars. It is taken back only at a new head. Anything
else is decided as off decides it. shadow decides as off and records which pull
request on would have taken out, in the
ankra_pipeline_merge_train_build_attribution_total metric and in the reason
'ankra pipeline train list' shows.`

const pipelineTrainEnableExample = `  ankra pipeline train enable --max-cars 4
  ankra pipeline train enable --max-cars auto --side-lanes auto
  ankra pipeline train enable --auto-admit on --auto-admit-criterion ready_shadow
  ankra pipeline train enable --auto-admit-criterion ready
  ankra pipeline train enable --auto-admit-protected-paths 'alembic/**,deploy/**'
  ankra pipeline train enable --auto-admit-protected-paths-default
  ankra pipeline train enable --auto-admit-excluded-paths 'src/signIn/**,deploy/**'
  ankra pipeline train enable --auto-admit-excluded-labels security,needs-review
  ankra pipeline train enable --auto-admit-max-changed-files 40
  ankra pipeline train enable --auto-admit-max-changed-files-none
  ankra pipeline train enable --auto-admit-max-changed-lines 1500
  ankra pipeline train enable --auto-admit-max-changed-lines-none
  ankra pipeline train enable --auto-admit-stale-green admit
  ankra pipeline train enable --infrastructure-recovery on
  ankra pipeline train enable --trusted-head-run on
  ankra pipeline train enable --tree-verified-cars on
  ankra pipeline train enable --red-main-mode on
  ankra pipeline train enable --side-lanes 3
  ankra pipeline train enable --parallel-cars 2
  ankra pipeline train enable --parallel-cars auto --parallel-cars-ceiling 6
  ankra pipeline train enable --batch-when-congested on
  ankra pipeline train enable --isolate-failures shadow
  ankra pipeline train enable --build-failure-attribution shadow`

func newPipelineTrainAddCommand() *cobra.Command {
	addCommand := &cobra.Command{
		Use:   "add <pull request number>",
		Short: "Put a pull request at the end of the merge train",
		Long: `Put a pull request at the end of the merge train.

The train tests the pull request's head as it is now: pass --head-sha to pin
the commit you reviewed. A push to the pull request after it entered takes it
out of the train again. A pull request already in the train is answered with
its entry.

A head that already left the train as stale_against_main or merge_conflict, or
whose car failed there twice, is refused with the departure named: the same
head would only leave again. Merge the base branch, fix and push instead. A
rerun of the pull request's own run replays the base it was created on, so it
passes without proving anything. When the cause is gone without a push (the
base branch was fixed since, the runs died on infrastructure), say so with
--readd-reason and the head goes back in; the audit log records the reason.

You must be an organisation administrator, the pull request's author, or have
write access to the repository on GitHub (through the GitHub identity you
linked from the Ankra portal), as well as pipelines.operate.

A pull request that carries ankra:hold, needs-human or one of the repository's
excluded labels is refused, naming the label: remove the label, then add it.
Ankra reads the labels from GitHub; when it cannot, nothing changes.`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			selector, selectorError := resolvePipelineTrainSelector(command)
			if selectorError != nil {
				return selectorError
			}
			number, parseError := strconv.ParseInt(strings.TrimPrefix(strings.TrimSpace(arguments[0]), "#"), 10, 64)
			if parseError != nil || number <= 0 {
				return withExitCode(exitUsage, fmt.Errorf("%q is not a pull request number", arguments[0]))
			}
			headSHA, _ := command.Flags().GetString("head-sha")
			readdReason, _ := command.Flags().GetString("readd-reason")
			entry, enqueueError := apiClient.EnqueuePipelineMergeTrain(command.Context(), selector,
				client.EnqueuePipelineMergeTrainRequest{PullRequestNumber: number, HeadSHA: strings.TrimSpace(headSHA),
					ReaddReason: strings.TrimSpace(readdReason)})
			if enqueueError != nil {
				return enqueueError
			}
			if isStructured, renderError := renderStructured(command, entry); isStructured || renderError != nil {
				return renderError
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(), "Pull request #%d is in the merge train (%s, entry %s).\n",
				entry.PullRequestNumber, pipelineTrainStatusLabel(*entry), entry.ID)
			return nil
		},
	}
	registerPipelineSelectorFlags(addCommand)
	addCommand.Flags().String("head-sha", "", "Full commit sha to pin as the head the train tests and merges")
	addCommand.Flags().String("readd-reason", "",
		"Why a head that already left the train for a reason the same head meets again will pass now (10 to 500 characters)")
	registerStructuredOutputFlags(addCommand)
	return addCommand
}

func newPipelineTrainRemoveCommand() *cobra.Command {
	removeCommand := &cobra.Command{
		Use:     "remove <entry id>",
		Aliases: []string{"rm"},
		Short:   "Take a pull request out of the merge train",
		Long: `Take a pull request out of the merge train.

You can always remove an entry you added yourself. Removing anyone else's needs
the authority adding it would: organisation administrator, the pull request's
author, or write access to the repository on GitHub, as well as
pipelines.operate.`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			selector, selectorError := resolvePipelineTrainSelector(command)
			if selectorError != nil {
				return selectorError
			}
			entry, dequeueError := apiClient.DequeuePipelineMergeTrain(command.Context(), selector,
				strings.TrimSpace(arguments[0]))
			if dequeueError != nil {
				return dequeueError
			}
			if isStructured, renderError := renderStructured(command, entry); isStructured || renderError != nil {
				return renderError
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(), "Pull request #%d left the merge train.\n",
				entry.PullRequestNumber)
			return nil
		},
	}
	registerPipelineSelectorFlags(removeCommand)
	registerStructuredOutputFlags(removeCommand)
	return removeCommand
}

func newPipelineTrainFrontCommand() *cobra.Command {
	frontCommand := &cobra.Command{
		Use:   "front <pull request number | entry id>",
		Short: "Move a pull request to the front of the merge train",
		Long: `Move a pull request to the front of the merge train.

The pull request goes ahead of every car that is still queued, building or
testing. Cars that already passed or are being merged stay ahead of it. Every
car it passes is built again on top of it and its running test is stopped, so
those pull requests wait longer.

Name the pull request by its number, as 'ankra pipeline train list' shows it,
or by its entry id. Only a pull request that is queued, building or testing
can move.

You must be an organisation administrator, as well as hold pipelines.operate.
Being the pull request's author or having write access is not enough, because
moving it delays pull requests other people added.`,
		Example: `  ankra pipeline train front 776
  ankra pipeline train front 0b7c4d1f-5f6a-4b8c-9d0e-1f2a3b4c5d6e`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			selector, selectorError := resolvePipelineTrainSelector(command)
			if selectorError != nil {
				return selectorError
			}
			entryID, resolveError := resolvePipelineTrainEntryID(command.Context(), selector, arguments[0])
			if resolveError != nil {
				return resolveError
			}
			entry, moveError := apiClient.MovePipelineMergeTrainToFront(command.Context(), selector, entryID)
			if moveError != nil {
				return moveError
			}
			if isStructured, renderError := renderStructured(command, entry); isStructured || renderError != nil {
				return renderError
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(),
				"Pull request #%d is at the front of the merge train (%s, entry %s).\n",
				entry.PullRequestNumber, pipelineTrainStatusLabel(*entry), entry.ID)
			return nil
		},
	}
	registerPipelineSelectorFlags(frontCommand)
	registerStructuredOutputFlags(frontCommand)
	return frontCommand
}

// resolvePipelineTrainEntryID answers the entry id a person named: an entry id
// as given, or the entry of the pull request whose number they typed (with or
// without a leading #), read from the train.
func resolvePipelineTrainEntryID(ctx context.Context, selector client.PipelineSelector,
	argument string) (string, error) {
	trimmed := strings.TrimSpace(argument)
	number, parseError := strconv.ParseInt(strings.TrimPrefix(trimmed, "#"), 10, 64)
	if parseError != nil {
		if trimmed == "" {
			return "", withExitCode(exitUsage, errors.New("name a pull request number or an entry id"))
		}
		return trimmed, nil
	}
	if number <= 0 {
		return "", withExitCode(exitUsage, fmt.Errorf("%q is not a pull request number", argument))
	}
	train, readError := apiClient.GetPipelineMergeTrain(ctx, selector)
	if readError != nil {
		return "", readError
	}
	for _, entry := range train.Entries {
		if entry.PullRequestNumber == number {
			return entry.ID, nil
		}
	}
	return "", withExitCode(exitNotFound, fmt.Errorf("pull request #%d is not in the merge train; add it with "+
		"'ankra pipeline train add %d'", number, number))
}

func newPipelineTrainSettingsCommand(use string, short string, isEnabled bool) *cobra.Command {
	settingsCommand := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			criterion, criterionError := pipelineTrainCriterionFromFlag(command)
			if criterionError != nil {
				return criterionError
			}
			protectedPaths, protectedPathsError := pipelineTrainProtectedPathsFromFlags(command)
			if protectedPathsError != nil {
				return protectedPathsError
			}
			infrastructureRecovery, recoveryError := pipelineTrainInfrastructureRecoveryFromFlag(command)
			if recoveryError != nil {
				return recoveryError
			}
			trustedHeadRun, trustedHeadRunError := pipelineTrainTrustedHeadRunFromFlag(command)
			if trustedHeadRunError != nil {
				return trustedHeadRunError
			}
			treeVerifiedCars, treeVerifiedCarsError := pipelineTrainTreeVerifiedCarsFromFlag(command)
			if treeVerifiedCarsError != nil {
				return treeVerifiedCarsError
			}
			redMainMode, redMainModeError := pipelineTrainRedMainModeFromFlag(command)
			if redMainModeError != nil {
				return redMainModeError
			}
			maxCars, maxCarsError := pipelineTrainCountFromFlag(command, "max-cars", pipelineTrainMinCars,
				pipelineTrainMaxCars)
			if maxCarsError != nil {
				return maxCarsError
			}
			sideLanes, sideLanesError := pipelineTrainCountFromFlag(command, "side-lanes", 0,
				pipelineTrainMaxSideLanes)
			if sideLanesError != nil {
				return sideLanesError
			}
			batchWhenCongested, batchWhenCongestedError := pipelineTrainBatchWhenCongestedFromFlag(command)
			if batchWhenCongestedError != nil {
				return batchWhenCongestedError
			}
			parallelCars, parallelCarsCeiling, parallelCarsError := pipelineTrainParallelCarsFromFlags(command)
			if parallelCarsError != nil {
				return parallelCarsError
			}
			excludedPaths, excludedPathsError := pipelineTrainExclusionListFromFlags(command,
				pipelineTrainExcludedPathsList)
			if excludedPathsError != nil {
				return excludedPathsError
			}
			excludedLabels, excludedLabelsError := pipelineTrainExclusionListFromFlags(command,
				pipelineTrainExcludedLabelsList)
			if excludedLabelsError != nil {
				return excludedLabelsError
			}
			maxChangedFiles, maxChangedFilesError := pipelineTrainBoundFromFlags(command,
				pipelineTrainMaxChangedFilesBound)
			if maxChangedFilesError != nil {
				return maxChangedFilesError
			}
			maxChangedLines, maxChangedLinesError := pipelineTrainBoundFromFlags(command,
				pipelineTrainMaxChangedLinesBound)
			if maxChangedLinesError != nil {
				return maxChangedLinesError
			}
			staleGreen, staleGreenError := pipelineTrainStaleGreenFromFlag(command)
			if staleGreenError != nil {
				return staleGreenError
			}
			isolateFailures, isolateFailuresError := pipelineTrainIsolateFailuresFromFlag(command)
			if isolateFailuresError != nil {
				return isolateFailuresError
			}
			buildFailureAttribution, buildFailureAttributionError :=
				pipelineTrainBuildFailureAttributionFromFlag(command)
			if buildFailureAttributionError != nil {
				return buildFailureAttributionError
			}
			selector, selectorError := resolvePipelineTrainSelector(command)
			if selectorError != nil {
				return selectorError
			}
			request := client.SetPipelineMergeTrainSettingsRequest{Enabled: isEnabled, AutoAdmitCriterion: criterion,
				AutoAdmitProtectedPaths: protectedPaths, InfrastructureRecovery: infrastructureRecovery,
				TrustedHeadRun: trustedHeadRun, AutoAdmitExcludedPaths: excludedPaths,
				AutoAdmitExcludedLabels: excludedLabels, AutoAdmitMaxChangedFiles: maxChangedFiles,
				AutoAdmitMaxChangedLines: maxChangedLines, AutoAdmitStaleGreen: staleGreen,
				TreeVerifiedCars: treeVerifiedCars, RedMainMode: redMainMode, MaxCars: maxCars, SideLanes: sideLanes,
				ParallelCars: parallelCars, ParallelCarsCeiling: parallelCarsCeiling,
				BatchWhenCongested: batchWhenCongested, IsolateFailures: isolateFailures,
				BuildFailureAttribution: buildFailureAttribution}
			if command.Flags().Lookup("auto-admit") != nil && command.Flags().Changed("auto-admit") {
				autoAdmit, _ := command.Flags().GetString("auto-admit")
				autoAdmit = strings.ToLower(strings.TrimSpace(autoAdmit))
				if !isPipelineTrainAutoAdmitMode(autoAdmit) {
					return withExitCode(exitUsage, fmt.Errorf("--auto-admit must be off, shadow or on"))
				}
				request.AutoAdmit = &autoAdmit
			}
			settings, setError := apiClient.SetPipelineMergeTrainSettings(command.Context(), selector, request)
			if setError != nil {
				return setError
			}
			// A platform older than the criterion ignores the fields and answers
			// without them. Saying nothing and exiting 0 would tell the caller a
			// rule is in force that the platform never stored.
			unstoredError := errors.Join(pipelineTrainCriterionNotStored(request, settings),
				pipelineTrainProtectedPathsNotStored(request, settings),
				pipelineTrainInfrastructureRecoveryNotStored(request, settings),
				pipelineTrainTrustedHeadRunNotStored(request, settings),
				pipelineTrainExclusionsNotStored(request, settings),
				pipelineTrainMaxChangedLinesNotStored(request, settings),
				pipelineTrainStaleGreenNotStored(request, settings),
				pipelineTrainTreeVerifiedCarsNotStored(request, settings),
				pipelineTrainRedMainModeNotStored(request, settings),
				pipelineTrainSideLanesNotStored(request, settings),
				pipelineTrainMaxCarsNotStored(request, settings),
				pipelineTrainParallelCarsNotStored(request, settings),
				pipelineTrainBatchWhenCongestedNotStored(request, settings),

				pipelineTrainIsolateFailuresNotStored(request, settings),
				pipelineTrainBuildFailureAttributionNotStored(request, settings))
			isStructured, renderError := renderStructured(command, settings)
			if renderError != nil {
				return renderError
			}
			if isStructured {
				return unstoredError
			}
			if settings.Enabled {
				_, _ = fmt.Fprintf(command.OutOrStdout(), "The merge train is on, testing %d car(s) at once%s.\n",
					settings.MaxCars, pipelineTrainAutoSuffix(settings.MaxCars, settings.MaxCarsAuto, settings.MaxCarsReason))
				printPipelineTrainAutoAdmit(command.OutOrStdout(), *settings, &request)
				if criterion != nil && *criterion == client.PipelineMergeTrainCriterionReady &&
					settings.AutoAdmitCriterion == client.PipelineMergeTrainCriterionReady {
					_, _ = fmt.Fprintln(command.OutOrStdout(), pipelineTrainReadyCarSentence)
				}
				return unstoredError
			}
			_, _ = fmt.Fprintln(command.OutOrStdout(),
				"The merge train is off; the pull requests in it leave on its next pass.")
			return unstoredError
		},
	}
	registerPipelineSelectorFlags(settingsCommand)
	if isEnabled {
		settingsCommand.Flags().String("max-cars", "",
			"How many pull requests are tested at once, each stacked on the ones ahead of it: 1-8, or auto for "+
				"the train to pick it on every pass from how often recent pull requests failed; omitted keeps "+
				"the current value")
		settingsCommand.Flags().String("auto-admit", "",
			"Whether the train puts pull requests in by itself: off, shadow (only records what it "+
				"would admit) or on; omitted keeps the current mode")
		settingsCommand.Long = pipelineTrainEnableLong
		settingsCommand.Example = pipelineTrainEnableExample
		settingsCommand.Flags().String("auto-admit-criterion", "",
			"What auto-admit waits for: green (its own run passed), ready_shadow (green, and records what ready "+
				"would add) or ready (marked ready, before its own run passed); omitted keeps the current one")
		settingsCommand.Flags().StringSlice("auto-admit-protected-paths", nil,
			"Glob patterns, comma-separated, that keep the green rule at ready; omitted keeps the current list")
		settingsCommand.Flags().Bool("auto-admit-protected-paths-default", false,
			"Restore the default protected paths")
		settingsCommand.Flags().Bool("auto-admit-protected-paths-none", false,
			"Protect no path, so migrations and deploy values enter at ready too")
		settingsCommand.MarkFlagsMutuallyExclusive("auto-admit-protected-paths", "auto-admit-protected-paths-default",
			"auto-admit-protected-paths-none")
		settingsCommand.Flags().StringSlice("auto-admit-excluded-paths", nil,
			"Glob patterns, comma-separated, whose pull requests auto-admit never adds; omitted keeps the "+
				"current list")
		settingsCommand.Flags().Bool("auto-admit-excluded-paths-none", false,
			"Exclude no path from auto-admit")
		settingsCommand.MarkFlagsMutuallyExclusive("auto-admit-excluded-paths", "auto-admit-excluded-paths-none")
		settingsCommand.Flags().StringSlice("auto-admit-excluded-labels", nil,
			"Labels, comma-separated, whose pull requests auto-admit never adds; omitted keeps the current list")
		settingsCommand.Flags().Bool("auto-admit-excluded-labels-none", false,
			"Exclude no label from auto-admit")
		settingsCommand.MarkFlagsMutuallyExclusive("auto-admit-excluded-labels",
			"auto-admit-excluded-labels-none")
		settingsCommand.Flags().Int("auto-admit-max-changed-files", 0,
			"The most files a pull request may change for auto-admit to add it (1-100000); omitted keeps the "+
				"current bound")
		settingsCommand.Flags().Bool("auto-admit-max-changed-files-none", false,
			"Remove the changed-file bound, so auto-admit takes a pull request of any size")
		settingsCommand.MarkFlagsMutuallyExclusive("auto-admit-max-changed-files",
			"auto-admit-max-changed-files-none")
		settingsCommand.Flags().Int("auto-admit-max-changed-lines", 0,
			"The most lines (additions plus deletions) a pull request may change for auto-admit to add it "+
				"(1-10000000); omitted keeps the current bound")
		settingsCommand.Flags().Bool("auto-admit-max-changed-lines-none", false,
			"Remove the changed-line bound, so auto-admit takes a pull request of any number of changed lines")
		settingsCommand.MarkFlagsMutuallyExclusive("auto-admit-max-changed-lines",
			"auto-admit-max-changed-lines-none")
		settingsCommand.Flags().String("auto-admit-stale-green", "",
			"What auto-admit does with a pull request whose own run passed more than 24 hours ago: hold (it "+
				"waits for a newer run) or admit (it enters and its car tests it); omitted keeps the current rule")
		settingsCommand.Flags().String("infrastructure-recovery", "",
			"Whether the train recovers from CI infrastructure outcomes itself (parks a passed car whose own "+
				"check did not finish, rebuilds a car whose run gave no verdict, holds new cars while the CI pool "+
				"loses runs): on or off; omitted keeps the current value")
		settingsCommand.Flags().String("trusted-head-run", "",
			"Whether the first car may merge on its pull request's own run when it is exactly that head: on or "+
				"off; omitted keeps the current value")
		settingsCommand.Flags().String("tree-verified-cars", "",
			"Whether a car counts on its pull request's own run only when that run tested exactly the car's "+
				"tree: on or off; omitted keeps the current value")
		settingsCommand.Flags().String("red-main-mode", "",
			"Whether a car that fails only where main's own push run fails waits for main instead of leaving the "+
				"train, and main's fix goes ahead: on or off; omitted keeps the current value")
		settingsCommand.Flags().String("side-lanes", "",
			"How many suspects of a failed car run are tested alone at once on the base branch head while the "+
				"train goes on: 0-8 (0 for no side lane), or auto for the train to pick it on every pass from the "+
				"suspects and free run slots; omitted keeps the current value")
		settingsCommand.Flags().String("parallel-cars", "",
			"How many batches of --max-cars pull requests are tested at once, each built on the one ahead (1-4), "+
				"or auto to let the train choose from free CI capacity; omitted keeps the current value")
		settingsCommand.Flags().String("batch-when-congested", "",
			"Whether auto-admit boards a ready pull request before its own run passed while 20 or more runs are "+
				"queued in CI, its car run being its test: on or off; omitted keeps the current value")
		settingsCommand.Flags().Int("parallel-cars-ceiling", 0,
			"The most batches --parallel-cars auto may choose (1-8); omitted keeps the current value")
		settingsCommand.Flags().String("isolate-failures", "",
			"What the train does with the cars behind a car that failed on its own work: off (rebuild them "+
				"behind the others), shadow (do so and record what on would do) or on (test the ones the failure "+
				"cannot reach alone on the base branch); omitted keeps the current value")
		settingsCommand.Flags().String("build-failure-attribution", "",
			"What the train does with a car run that fails to compile: off (decide it as any failure), shadow "+
				"(do so and record what on would do) or on (take out the one pull request the Go compile errors "+
				"name and keep the others); omitted keeps the current value")
	}
	registerStructuredOutputFlags(settingsCommand)
	return settingsCommand
}

func pipelineTrainPullRequestLabel(entry client.PipelineMergeTrainEntry) string {
	label := fmt.Sprintf("#%d", entry.PullRequestNumber)
	if title := strings.TrimSpace(entry.PullRequestTitle); title != "" {
		if len([]rune(title)) > 48 {
			title = string([]rune(title)[:47]) + "…"
		}
		label += " " + title
	}
	if entry.ParentPullRequestNumber != nil && *entry.ParentPullRequestNumber > 0 {
		label += fmt.Sprintf(" (on #%d)", *entry.ParentPullRequestNumber)
	}
	return label
}

func pipelineTrainStatusLabel(entry client.PipelineMergeTrainEntry) string {
	isBoardedWithoutOwnRun := entry.BoardedWithoutOwnRun != nil && *entry.BoardedWithoutOwnRun != "" &&
		(entry.Status == "queued" || entry.Status == "testing")
	if entry.Status == "queued" && entry.Reason != nil && *entry.Reason != "" {
		if isBoardedWithoutOwnRun {
			return "queued (" + *entry.Reason + "; boarded without its own run)"
		}
		return "queued (" + *entry.Reason + ")"
	}
	if isBoardedWithoutOwnRun {
		return entry.Status + " (boarded without its own run)"
	}
	if entry.Status == "passed" && entry.Reason != nil && *entry.Reason == "head_run_reused" {
		return "passed (head_run_reused)"
	}
	return entry.Status
}

func pipelineTrainShortSHA(sha *string) string {
	if sha == nil || *sha == "" {
		return "-"
	}
	if len(*sha) > 7 {
		return (*sha)[:7]
	}
	return *sha
}

func pipelineTrainOptional(value *string) string {
	if value == nil || *value == "" {
		return "-"
	}
	return *value
}

func pipelineTrainTreeMatch(matches *bool) string {
	switch {
	case matches == nil:
		return "-"
	case *matches:
		return "yes"
	default:
		return "no"
	}
}
