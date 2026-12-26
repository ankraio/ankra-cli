package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"ankra/internal/hiddenunicode"
)

const defaultHeldUpdatesPageSize = 25

func newClusterHeldUpdatesListCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "list",
		Short: "List the platform add-on updates that wait on the cluster",
		Long: `List the notifications about platform add-on updates that wait on the cluster.
Each shows its id and fingerprint, which 'ankra cluster held-updates take' asks
for, and every update in it: the add-on, the version that runs, the version
Ankra has, and why it waits. It is your own notification feed: a notification you
dismissed or muted is left out, although its updates still wait.

-o json prints the platform's answer as it is.`,
		Example: `  ankra cluster held-updates list
  ankra cluster held-updates list --cluster prod -o json`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterHeldUpdatesList(command)
		},
	}
	command.Flags().Int("page", 1, "Page number")
	command.Flags().Int("page-size", defaultHeldUpdatesPageSize, "Notifications per page")
	registerStructuredOutputFlags(command)
	return command
}

func runClusterHeldUpdatesList(command *cobra.Command) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	page, _ := command.Flags().GetInt("page")
	pageSize, _ := command.Flags().GetInt("page-size")
	if page < 1 || pageSize < 1 {
		return withExitCode(exitUsage, fmt.Errorf("--page and --page-size must be 1 or more"))
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	updates, listError := apiClient.ListHeldPlatformUpdates(ctx, cluster.ID, page, pageSize)
	if listError != nil {
		return clusterSettingRouteError("listing held platform updates", cluster, listError)
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, updates)
	}
	out := command.OutOrStdout()
	if len(updates.Items) == 0 {
		if updates.Total > 0 {
			_, _ = fmt.Fprintf(out, "Page %d is past the end: %d %s on cluster '%s', on %d %s.\n",
				page, updates.Total, pluralise(updates.Total, "notification waits", "notifications wait"), cluster.Name,
				updates.TotalPages, pluralise(updates.TotalPages, "page", "pages"))
			return nil
		}
		_, _ = fmt.Fprintf(out, "No waiting platform add-on update is shown to you on cluster '%s'. Notifications you dismissed or muted are left out.\n", cluster.Name)
		return nil
	}
	for _, notice := range updates.Items {
		title, _ := hiddenunicode.Strip(notice.Title)
		_, _ = fmt.Fprintf(out, "%s\n  ID:          %s\n  Fingerprint: %s\n", title, notice.ID, notice.Data.Fingerprint)
		if notice.Data.TakenAt != "" {
			_, _ = fmt.Fprintf(out, "  Taken:       %s\n", notice.Data.TakenAt)
		}
		printHeldPlatformUpdates(out, "Updates", notice.Data.Updates)
		_, _ = fmt.Fprintln(out)
	}
	if updates.TotalPages > 1 {
		_, _ = fmt.Fprintf(out, "Page %d of %d, %d in total.\n", updates.Page, updates.TotalPages, updates.Total)
	}
	return nil
}
