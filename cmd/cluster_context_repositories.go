package cmd

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const contextRepositoryNoteCellLength = 60

const contextRepositoriesCheck = "ankra cluster context-repos list"

func newClusterContextRepositoriesCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "context-repos",
		Aliases: []string{"context-repo"},
		Short:   "Choose the repositories Ankra AI reads for a cluster",
		Long: `Choose the repositories Ankra AI reads when it works on the cluster, next to the
cluster's own GitOps repository. A note tells the AI what the repository is for.
Removing one here leaves the repository itself alone.

Changing them needs permission to change the cluster (clusters.write).`,
		Example: `  ankra cluster context-repos list
  ankra cluster context-repos add acme/payments --note "the checkout service"`,
	}
	command.AddCommand(
		newClusterContextRepositoriesListCommand(),
		newClusterContextRepositoriesAddCommand(),
		newClusterContextRepositoriesUpdateCommand(),
		newClusterContextRepositoriesRemoveCommand(),
	)
	return command
}

func newClusterContextRepositoriesListCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "list",
		Short: "List the repositories Ankra AI reads for a cluster",
		Long: `List the repositories Ankra AI reads for the cluster.

This read needs a personal token without scopes that is not limited to a
project.`,
		Example: `  ankra cluster context-repos list --cluster prod -o json`,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			cluster, resolveError := resolveActiveCluster(command)
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			repositories, listError := apiClient.ListClusterContextRepositories(ctx, cluster.ID)
			if listError != nil {
				return clusterSettingRouteError("listing context repositories", cluster, listError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, repositories)
			}
			if len(repositories.Items) == 0 {
				_, _ = fmt.Fprintf(command.OutOrStdout(), "Cluster '%s' has no context repositories.\n", cluster.Name)
				return nil
			}
			rows := make([]table.Row, 0, len(repositories.Items))
			for _, repository := range repositories.Items {
				rows = append(rows, table.Row{
					repository.ID, repository.Owner + "/" + repository.Name,
					contextRepositoryBranch(repository), truncateCell(optionalText(repository.Note), contextRepositoryNoteCellLength),
				})
			}
			renderRoundedTable(command.OutOrStdout(), table.Row{"ID", "Repository", "Branch", "Note"}, rows)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newClusterContextRepositoriesAddCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "add <owner>/<repository>",
		Short: "Let Ankra AI read a GitHub repository for a cluster",
		Example: `  ankra cluster context-repos add acme/payments
  ankra cluster context-repos add acme/payments --branch release --note "the checkout service" --cluster prod`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			owner, name, isPair := strings.Cut(arguments[0], "/")
			if !isPair || owner == "" || name == "" || strings.Contains(name, "/") {
				return withExitCode(exitUsage, fmt.Errorf("%q is not a repository; write it as <owner>/<repository>", arguments[0]))
			}
			cluster, resolveError := resolveActiveCluster(command)
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			repository, addError := apiClient.AddClusterContextRepository(ctx, cluster.ID, client.AddClusterContextRepositoryRequest{
				Provider: "github",
				Owner:    owner,
				Name:     name,
				Branch:   changedTextFlag(command, "branch"),
				Note:     changedTextFlag(command, "note"),
			})
			if addError == nil && repository.ID == "" {
				addError = errSettingAnswerIncomplete
			}
			if addError != nil {
				return clusterSettingWriteError("adding a context repository", contextRepositoriesCheck, cluster, addError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, repository)
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(), "Ankra AI now reads %s/%s (%s) for cluster '%s' (id %s).\n",
				repository.Owner, repository.Name, contextRepositoryBranch(*repository), cluster.Name, repository.ID)
			return nil
		},
	}
	command.Flags().String("branch", "", "Branch to read (default: the repository's default branch)")
	command.Flags().String("note", "", "What the repository is for")
	registerStructuredOutputFlags(command)
	return command
}

func newClusterContextRepositoriesUpdateCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "update <id>",
		Short: "Change the branch or the note of a context repository",
		Long: `Change the branch or the note of a context repository. A flag you leave out
changes nothing; an empty value clears it, and a cleared branch means the
repository's default branch.`,
		Example: `  ankra cluster context-repos update 0b7c4d11-5f6a-4b8c-9d0e-1f2a3b4c5d6e --branch main
  ankra cluster context-repos update 0b7c4d11-5f6a-4b8c-9d0e-1f2a3b4c5d6e --note ""`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			change := client.ClusterContextRepositoryChange{
				Branch: changedTextFlag(command, "branch"),
				Note:   changedTextFlag(command, "note"),
			}
			if change.Branch == nil && change.Note == nil {
				return withExitCode(exitUsage, errors.New("say what to change: --branch or --note"))
			}
			if idError := requireContextRepositoryID(arguments[0]); idError != nil {
				return idError
			}
			cluster, resolveError := resolveActiveCluster(command)
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			repository, updateError := apiClient.UpdateClusterContextRepository(ctx, cluster.ID, arguments[0], change)
			if updateError == nil && repository.ID == "" {
				updateError = errSettingAnswerIncomplete
			}
			if updateError != nil {
				return clusterSettingWriteError("changing a context repository", contextRepositoriesCheck, cluster, updateError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, repository)
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(), "Changed %s/%s (%s) for cluster '%s'.\n",
				repository.Owner, repository.Name, contextRepositoryBranch(*repository), cluster.Name)
			return nil
		},
	}
	command.Flags().String("branch", "", "Branch to read; empty for the default branch")
	command.Flags().String("note", "", "What the repository is for; empty to clear it")
	registerStructuredOutputFlags(command)
	return command
}

func newClusterContextRepositoriesRemoveCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "remove <id>",
		Aliases: []string{"rm"},
		Short:   "Stop Ankra AI from reading a repository for a cluster",
		Example: `  ankra cluster context-repos remove 0b7c4d11-5f6a-4b8c-9d0e-1f2a3b4c5d6e --cluster prod`,
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			if idError := requireContextRepositoryID(arguments[0]); idError != nil {
				return idError
			}
			cluster, resolveError := resolveActiveCluster(command)
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			if removeError := apiClient.RemoveClusterContextRepository(ctx, cluster.ID, arguments[0]); removeError != nil {
				return clusterSettingWriteError("removing a context repository", contextRepositoriesCheck, cluster, removeError)
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(), "Ankra AI no longer reads repository %s for cluster '%s'.\n", arguments[0], cluster.Name)
			return nil
		},
	}
}

func requireContextRepositoryID(value string) error {
	if looksLikeUUID(value) {
		return nil
	}
	return withExitCode(exitUsage, fmt.Errorf("%q is not a context repository id; 'ankra cluster context-repos list' shows them", value))
}

func contextRepositoryBranch(repository client.ClusterContextRepository) string {
	if repository.Branch == nil || *repository.Branch == "" {
		return "default branch"
	}
	return *repository.Branch
}

// changedTextFlag answers the flag's value when it was given, also when it is
// empty, and nil when it was not.
func changedTextFlag(command *cobra.Command, name string) *string {
	if !command.Flags().Changed(name) {
		return nil
	}
	value, _ := command.Flags().GetString(name)
	return &value
}

func init() {
	clusterCmd.AddCommand(newClusterContextRepositoriesCommand())
}
