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
counted as offline. Nothing running on the cluster is changed or deleted, but
Ankra stops looking after it until it is brought back:

  - scheduled backups stop, and so do the notices about missed backups
  - restore points past their retention are no longer cleaned up
  - alerts on the state of the cluster stop, such as the one when it is offline
  - service storage no longer grows by itself

'ankra cluster unarchive' brings the cluster back, and all of this with it. A
cluster that is being created or deprovisioned is refused.

It asks first and exits 4 when you decline. The cluster has to be in the
organisation the command is scoped to; pass --org for another one. Needs
permission to change the cluster (clusters.write).`,
		Example: `  ankra cluster archive --cluster old-staging
  ankra cluster archive --cluster old-staging --yes`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterArchive(command, true)
		},
	}
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

func newClusterUnarchiveCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "unarchive",
		Short: "Bring an archived cluster back into the cluster lists",
		Long: `Bring an archived cluster back: it is listed again, and its scheduled backups,
the alerts on its state and its automatic storage growth go on. Needs permission
to change the cluster (clusters.write).`,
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
	cluster, resolveError := resolveClusterInScopedOrganisation(command)
	if resolveError != nil {
		return resolveError
	}
	operation := "restoring the cluster from the archive"
	if archived {
		operation = "archiving the cluster"
		if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
			"This archives cluster '%s' in %s. Until you unarchive it, its scheduled backups and the notices about missed backups stop, old restore points are not cleaned up, alerts on the state of the cluster stop, and service storage no longer grows by itself.",
			cluster.Name, clusterOrganisationPhrase(cluster))); confirmError != nil {
			return confirmError
		}
	}
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	archive, archiveError := apiClient.SetClusterArchived(ctx, cluster.ID, archived)
	if archiveError == nil && archived != (archive.ArchivedAt != nil) {
		archiveError = errSettingAnswerIncomplete
	}
	if archiveError != nil {
		// The default cluster list leaves an archived cluster out.
		if unconfirmed := unconfirmedWrite(operation+" '"+cluster.Name+"'", "ankra cluster list", archiveError); unconfirmed != nil {
			return unconfirmed
		}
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
