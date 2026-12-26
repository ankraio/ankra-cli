package cmd

import (
	"errors"
	"fmt"
	"io"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	githubActivityDefaultLimit = 50
	githubActivityMaximumLimit = 200
)

func newCredentialsGithubCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "github",
		Short: "Check, sync, plan the replacement of and delete GitHub credentials",
		Long: `Check, sync, plan the replacement of and delete the organisation's GitHub
credentials. A credential is given by name or id; 'ankra credentials list' shows
both.`,
		Example: `  ankra credentials github usages acme-github
  ankra credentials github verify acme-github`,
	}
	command.AddCommand(
		newCredentialsGithubUsagesCommand(),
		newCredentialsGithubActivityCommand(),
		newCredentialsGithubVerifyCommand(),
		newCredentialsGithubReplacementPlanCommand(),
		newCredentialsGithubSyncCommand(),
		newCredentialsGithubDeleteCommand(),
	)
	return command
}

func githubUsageTarget(usage client.GithubCredentialGitopsUsage) string {
	if usage.Branch == "" {
		return usage.Repository
	}
	return usage.Repository + " (" + usage.Branch + ")"
}

func newCredentialsGithubUsagesCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "usages <credential_id|name>",
		Short: "List the clusters and applications that depend on a GitHub credential",
		Long: `List the cluster GitOps connections and the applications that depend on a GitHub
credential. Read it before you replace or delete the credential.`,
		Example: `  ankra credentials github usages acme-github
  ankra credentials github usages acme-github -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			credentialID, resolveError := resolveCredentialID(arguments[0])
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			usages, getError := apiClient.GetGithubCredentialUsages(ctx, credentialID)
			if getError != nil {
				return fmt.Errorf("reading what uses the GitHub credential: %w", getError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, usages)
			}
			printGithubCredentialUsages(command.OutOrStdout(), usages)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func printGithubCredentialUsages(out io.Writer, usages *client.GithubCredentialUsages) {
	if usages.AmbiguousCredentialName {
		_, _ = fmt.Fprintln(out, "More than one GitHub credential has this name; the list covers all of them.")
	}
	isOneProject := selectedProjectIDForLinks() != ""
	if len(usages.Usages)+len(usages.Applications) == 0 {
		if isOneProject {
			_, _ = fmt.Fprintln(out, "Nothing in the selected project depends on this credential. Other projects are not covered.")
			return
		}
		_, _ = fmt.Fprintln(out, "Nothing depends on this credential.")
		return
	}
	rows := make([]table.Row, 0, len(usages.Usages)+len(usages.Applications))
	for _, usage := range usages.Usages {
		rows = append(rows, table.Row{"GitOps", usage.ClusterName, githubUsageTarget(usage)})
	}
	for _, application := range usages.Applications {
		repository := "-"
		if application.RepositoryOwner != nil && application.RepositoryName != nil {
			repository = *application.RepositoryOwner + "/" + *application.RepositoryName
		}
		rows = append(rows, table.Row{"Application", application.Name, repository})
	}
	renderRoundedTable(out, table.Row{"Used by", "Name", "Repository"}, rows)
	if isOneProject {
		_, _ = fmt.Fprintln(out, "This covers the selected project only.")
	}
}

func newCredentialsGithubActivityCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "activity <credential_id|name>",
		Short: "List the GitHub App events Ankra received for a credential",
		Long: `List the GitHub App installation events Ankra received for the credential, newest
first. A credential that is not a GitHub App installation has none and is
refused.`,
		Example: `  ankra credentials github activity acme-github --limit 20`,
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			page := client.GithubCredentialActivityQuery{}
			page.Limit, _ = command.Flags().GetInt("limit")
			page.BeforeReceivedAt, _ = command.Flags().GetString("before")
			page.BeforeID, _ = command.Flags().GetString("before-id")
			if page.Limit < 1 || page.Limit > githubActivityMaximumLimit {
				return withExitCode(exitUsage, fmt.Errorf("--limit is 1 to %d", githubActivityMaximumLimit))
			}
			if (page.BeforeReceivedAt == "") != (page.BeforeID == "") {
				return withExitCode(exitUsage, errors.New("--before and --before-id go together; the previous page prints both"))
			}
			credentialID, resolveError := resolveCredentialID(arguments[0])
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			activity, listError := apiClient.ListGithubCredentialActivity(ctx, credentialID, page)
			if listError != nil {
				return fmt.Errorf("listing the GitHub credential's activity: %w", listError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, activity)
			}
			if len(activity.Events) == 0 {
				_, _ = fmt.Fprintln(command.OutOrStdout(), "No events.")
				return nil
			}
			rows := make([]table.Row, 0, len(activity.Events))
			for _, event := range activity.Events {
				rows = append(rows, table.Row{event.ReceivedAt, event.EventType, optionalText(event.Action)})
			}
			renderRoundedTable(command.OutOrStdout(), table.Row{"Received", "Event", "Action"}, rows)
			if activity.NextBeforeReceivedAt != nil && activity.NextBeforeID != nil {
				_, _ = fmt.Fprintf(command.OutOrStdout(), "Older events: --before %s --before-id %s\n", *activity.NextBeforeReceivedAt, *activity.NextBeforeID)
			}
			return nil
		},
	}
	command.Flags().Int("limit", githubActivityDefaultLimit, "Events to list, 1 to 200")
	command.Flags().String("before", "", "Only events before this time, from the previous page")
	command.Flags().String("before-id", "", "The event id that goes with --before")
	registerStructuredOutputFlags(command)
	return command
}

func newCredentialsGithubVerifyCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "verify <credential_id|name>",
		Short: "Check that a credential's GitHub App installation still answers",
		Long: `Check step by step that the credential's GitHub App installation still answers.
A check run moments ago may be answered again instead of asking GitHub, and the
command says so. It exits 1 when a step fails.`,
		Example: `  ankra credentials github verify acme-github`,
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			credentialID, resolveError := resolveCredentialID(arguments[0])
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			verification, verifyError := apiClient.VerifyGithubCredential(ctx, credentialID)
			if verifyError != nil {
				return fmt.Errorf("verifying the GitHub credential: %w", verifyError)
			}
			if format != outputDefault {
				if encodeError := encodeStructured(command.OutOrStdout(), format, verification); encodeError != nil {
					return encodeError
				}
			} else {
				rows := make([]table.Row, 0, len(verification.Steps))
				for _, step := range verification.Steps {
					rows = append(rows, table.Row{step.Name, step.Status, fmt.Sprintf("%d ms", step.LatencyMS), optionalText(step.ErrorMessage)})
				}
				renderRoundedTable(command.OutOrStdout(), table.Row{"Step", "Result", "Took", "Problem"}, rows)
				if verification.Cached {
					_, _ = fmt.Fprintln(command.OutOrStdout(), "This is the result of a recent check; GitHub was not asked again.")
				}
			}
			if !verification.Passed {
				return withExitCode(exitError, fmt.Errorf("GitHub credential '%s' did not pass the check", arguments[0]))
			}
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newCredentialsGithubReplacementPlanCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "replacement-plan <credential_id|name>",
		Short: "Show which clusters could move from a GitHub OAuth credential to a GitHub App",
		Long: `Show which cluster GitOps connections could move from a deprecated GitHub OAuth
credential to a GitHub App credential, and what blocks the others. It changes
nothing. 'ankra credentials github delete <old> --replacement <new>' moves them all
and deletes the old credential.`,
		Example: `  ankra credentials github replacement-plan old-github --to acme-github-app`,
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			target, targetError := requiredTextFlag(command, "to", "the GitHub App credential to move to")
			if targetError != nil {
				return targetError
			}
			credentialID, resolveError := resolveCredentialID(arguments[0])
			if resolveError != nil {
				return resolveError
			}
			targetID, resolveTargetError := resolveCredentialID(target)
			if resolveTargetError != nil {
				return resolveTargetError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			plan, planError := apiClient.PlanGithubCredentialReplacement(ctx, credentialID, targetID)
			if planError != nil {
				return fmt.Errorf("planning the GitHub credential replacement: %w", planError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, plan)
			}
			out := command.OutOrStdout()
			if plan.SyncRequired {
				_, _ = fmt.Fprintf(out, "Sync the target credential first: ankra credentials github sync %s\n", target)
			}
			if len(plan.EligibleUsages)+len(plan.BlockedUsages) == 0 {
				_, _ = fmt.Fprintln(out, "No cluster uses this credential, so there is nothing to move.")
				return nil
			}
			rows := make([]table.Row, 0, len(plan.EligibleUsages)+len(plan.BlockedUsages))
			for _, planned := range plan.EligibleUsages {
				rows = append(rows, table.Row{planned.Usage.ClusterName, githubUsageTarget(planned.Usage), "can move", optionalText(planned.Message)})
			}
			for _, planned := range plan.BlockedUsages {
				rows = append(rows, table.Row{planned.Usage.ClusterName, githubUsageTarget(planned.Usage), "blocked", optionalText(planned.Message)})
			}
			renderRoundedTable(out, table.Row{"Cluster", "Repository", "Result", "Why"}, rows)
			return nil
		},
	}
	command.Flags().String("to", "", "GitHub App credential to move to, by name or id (required)")
	registerStructuredOutputFlags(command)
	return command
}

func newCredentialsGithubSyncCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "sync <credential_id|name>",
		Short: "List a GitHub credential's repositories again",
		Long: `Ask Ankra to list the credential's repositories again, for example after you gave
the GitHub App access to a new one. It runs in the background;
'ankra credentials repositories' shows the result.`,
		Example: `  ankra credentials github sync acme-github`,
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			credentialName, resolveError := resolveCredentialName(arguments[0])
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			started, syncError := apiClient.SyncGithubCredential(ctx, credentialName)
			if syncError == nil && !started.Syncing {
				syncError = errAnswerWithoutOutcome
			}
			if unconfirmed := unconfirmedWrite("syncing GitHub credential '"+credentialName+"'", "ankra credentials repositories "+credentialName, syncError); unconfirmed != nil {
				return unconfirmed
			}
			if syncError != nil {
				return fmt.Errorf("syncing GitHub credential '%s': %w", credentialName, syncError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, started)
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(), "Ankra is listing the repositories of '%s' again.\n", credentialName)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

// resolveCredentialName answers the name of a credential given by name or id,
// for a route that takes the name.
func resolveCredentialName(nameOrID string) (string, error) {
	if !looksLikeUUID(nameOrID) {
		return nameOrID, nil
	}
	credentials, listError := apiClient.ListCredentials(nil)
	if listError != nil {
		return "", fmt.Errorf("looking up credential %q: %w", nameOrID, listError)
	}
	for _, credential := range credentials {
		if credential.ID == nameOrID {
			return credential.Name, nil
		}
	}
	return "", withExitCode(exitNotFound, fmt.Errorf("credential %q not found; 'ankra credentials list' shows them", nameOrID))
}

func newCredentialsGithubDeleteCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "delete <credential_id|name>",
		Short: "Delete a GitHub credential, optionally moving its clusters to another one",
		Long: `Delete a GitHub credential. Ankra refuses while cluster GitOps connections still
name it, unless --replacement gives a credential to move them to first.
'ankra credentials github usages' lists what depends on it, applications
included.`,
		Example: `  ankra credentials github delete old-github
  ankra credentials github delete old-github --replacement acme-github-app`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			credentialID, resolveError := resolveCredentialID(arguments[0])
			if resolveError != nil {
				return resolveError
			}
			consequence := fmt.Sprintf("This deletes GitHub credential '%s'. Applications built through it can no longer reach their repositories.", arguments[0])
			replacementID := ""
			if replacement, _ := command.Flags().GetString("replacement"); replacement != "" {
				resolvedID, resolveReplacementError := resolveCredentialID(replacement)
				if resolveReplacementError != nil {
					return resolveReplacementError
				}
				replacementID = resolvedID
				consequence += fmt.Sprintf(" Clusters that use it for GitOps move to '%s' first.", replacement)
			}
			if confirmError := confirmOrganisationChange(command, consequence); confirmError != nil {
				return confirmError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			deletion, deleteError := apiClient.DeleteGithubCredential(ctx, credentialID, replacementID)
			if deleteError == nil && deletion.MarkedForDeletionAt == "" {
				deleteError = errAnswerWithoutOutcome
			}
			if unconfirmed := unconfirmedWrite("deleting GitHub credential '"+arguments[0]+"'", "ankra credentials list", deleteError); unconfirmed != nil {
				return unconfirmed
			}
			if deleteError != nil {
				return fmt.Errorf("deleting GitHub credential '%s': %w", arguments[0], deleteError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, deletion)
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(), "Deleted GitHub credential '%s'.\n", arguments[0])
			return nil
		},
	}
	command.Flags().String("replacement", "", "Credential to move the clusters' GitOps connections to first, by name or id")
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

func init() {
	credentialsCmd.AddCommand(newCredentialsGithubCommand())
}
