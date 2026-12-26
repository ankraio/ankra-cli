package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newClusterArchiveCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "archive",
		Short: "Archive a cluster you no longer follow",
		Long: `Archive the cluster: it leaves the default cluster lists and is no longer
counted as offline. Nothing on the cluster is changed or deleted, and
'ankra cluster unarchive' brings it back. A cluster that is being created or
deprovisioned is refused.

Needs permission to change the cluster (clusters.write).`,
		Example: `  ankra cluster archive --cluster old-staging`,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterArchive(command, true)
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newClusterUnarchiveCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "unarchive",
		Short:   "Bring an archived cluster back into the cluster lists",
		Example: `  ankra cluster unarchive --cluster old-staging`,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterArchive(command, false)
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func runClusterArchive(command *cobra.Command, archived bool) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}
	operation := "restoring the cluster from the archive"
	if archived {
		operation = "archiving the cluster"
	}
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	archive, archiveError := apiClient.SetClusterArchived(ctx, cluster.ID, archived)
	if archiveError != nil {
		return clusterSettingRouteError(operation, cluster, archiveError)
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, archive)
	}
	if archive.ArchivedAt == nil {
		_, _ = fmt.Fprintf(command.OutOrStdout(), "Cluster '%s' is not archived.\n", cluster.Name)
		return nil
	}
	_, _ = fmt.Fprintf(command.OutOrStdout(),
		"Cluster '%s' is archived since %s. Bring it back with: ankra cluster unarchive --cluster %s\n",
		cluster.Name, *archive.ArchivedAt, cluster.Name)
	return nil
}

func init() {
	clusterCmd.AddCommand(newClusterArchiveCommand(), newClusterUnarchiveCommand())
}
