package cmd

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	defaultInsightPageSize = 25
	insightTitleCellLength = 70
)

func newClusterAIInsightsCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "ai-insights",
		Short: "List a cluster's AI insights, or turn them off or pause them",
		Long: `Ankra AI watches a cluster and records what looks wrong as insights. List them,
or turn them off or pause them for one cluster, for example while you work on
it.`,
		Example: `  ankra cluster ai-insights list --severity critical
  ankra cluster ai-insights set --pause-for 4h --cluster staging`,
	}
	command.AddCommand(newClusterAIInsightsListCommand(), newClusterAIInsightsSetCommand())
	return command
}

func newClusterAIInsightsListCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "list",
		Short: "List a cluster's AI insights",
		Long: `List the AI insights of the cluster. The titles are written by an AI model from
what it read on your cluster. -o json prints the platform's answer as it is,
with the root cause summary of each insight.`,
		Example: `  ankra cluster ai-insights list
  ankra cluster ai-insights list --status open --namespace payments --cluster prod -o json`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterAIInsightsList(command)
		},
	}
	command.Flags().String("status", "", "Only insights with this status (comma-separated for several)")
	command.Flags().String("severity", "", "Only insights with this severity (comma-separated for several)")
	command.Flags().String("namespace", "", "Only insights about this namespace")
	command.Flags().String("search", "", "Only insights that contain this text")
	command.Flags().Int("page", 1, "Page number")
	command.Flags().Int("page-size", defaultInsightPageSize, "Insights per page")
	registerStructuredOutputFlags(command)
	return command
}

func runClusterAIInsightsList(command *cobra.Command) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	query := url.Values{}
	for _, name := range []string{"status", "severity", "namespace", "search"} {
		if value, _ := command.Flags().GetString(name); value != "" {
			query.Set(name, value)
		}
	}
	for flagName, parameter := range map[string]string{"page": "page", "page-size": "page_size"} {
		value, _ := command.Flags().GetInt(flagName)
		if value < 1 {
			return withExitCode(exitUsage, fmt.Errorf("--%s must be 1 or more", flagName))
		}
		query.Set(parameter, strconv.Itoa(value))
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	insights, listError := apiClient.ListClusterAIInsights(ctx, cluster.ID, query)
	if listError != nil {
		return clusterSettingRouteError("listing AI insights", cluster, listError)
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, insights)
	}
	out := command.OutOrStdout()
	if len(insights.Items) == 0 && insights.Total > 0 {
		_, _ = fmt.Fprintf(out, "Page %d is past the end: cluster '%s' has %d AI %s that match, on %d %s.\n",
			insights.Page, cluster.Name, insights.Total, pluralise(insights.Total, "insight", "insights"),
			insights.TotalPages, pluralise(insights.TotalPages, "page", "pages"))
		return nil
	}
	if len(insights.Items) == 0 {
		_, _ = fmt.Fprintf(out, "No AI insights to show for cluster '%s'.\n", cluster.Name)
		return nil
	}
	rows := make([]table.Row, 0, len(insights.Items))
	for _, insight := range insights.Items {
		rows = append(rows, table.Row{
			insight.ID, insight.Severity, insight.Status, truncateCell(insight.Title, insightTitleCellLength),
			optionalText(insight.Namespace), insight.RecurrenceCount, formatTimeAgo(insight.LastSeenAt),
		})
	}
	renderRoundedTable(out, table.Row{"ID", "Severity", "Status", "Title", "Namespace", "Seen", "Last seen"}, rows)
	_, _ = fmt.Fprintf(out, "Page %d of %d, %d in total.\n", insights.Page, insights.TotalPages, insights.Total)
	return nil
}

func newClusterAIInsightsSetCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "set",
		Short: "Turn a cluster's AI insights on or off, or pause them",
		Long: `Turn the AI insights of the cluster on or off with --enabled, or pause them for a
while with --pause-for or --pause-until (90 days at most). --resume ends a
pause. Turning insights on or off without a pause also ends a pause that is in
place.

--settle-open also dismisses the insights that are open now; it asks first.

Needs permission to change the cluster (clusters.write).`,
		Example: `  ankra cluster ai-insights set --enabled=false --cluster staging
  ankra cluster ai-insights set --pause-for 4h
  ankra cluster ai-insights set --pause-until 2027-01-10T08:00:00Z
  ankra cluster ai-insights set --resume`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterAIInsightsSet(command)
		},
	}
	command.Flags().Bool("enabled", true, "Whether Ankra AI records insights for the cluster")
	command.Flags().Duration("pause-for", 0, "Pause insights for this long, such as 4h")
	command.Flags().String("pause-until", "", "Pause insights until this time (RFC 3339)")
	command.Flags().Bool("resume", false, "End a pause")
	command.Flags().Bool("settle-open", false, "Also dismiss the insights that are open now")
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	command.MarkFlagsMutuallyExclusive("pause-for", "pause-until", "resume")
	registerStructuredOutputFlags(command)
	return command
}

func clusterAIInsightsUpdateFromFlags(command *cobra.Command, now time.Time) (client.ClusterAIInsightsUpdate, error) {
	var update client.ClusterAIInsightsUpdate
	if command.Flags().Changed("enabled") {
		enabled, _ := command.Flags().GetBool("enabled")
		update.Enabled = &enabled
	}
	update.SettleOpenInsights, _ = command.Flags().GetBool("settle-open")
	isResume, _ := command.Flags().GetBool("resume")
	switch {
	case command.Flags().Changed("pause-for"):
		pauseFor, _ := command.Flags().GetDuration("pause-for")
		if pauseFor <= 0 {
			return update, withExitCode(exitUsage, errors.New("--pause-for must be longer than zero"))
		}
		pausedUntil := now.Add(pauseFor).UTC().Format(time.RFC3339)
		update.PausedUntil = &pausedUntil
	case command.Flags().Changed("pause-until"):
		pauseUntil, _ := command.Flags().GetString("pause-until")
		parsed, parseError := time.Parse(time.RFC3339, pauseUntil)
		if parseError != nil {
			return update, withExitCode(exitUsage, fmt.Errorf("--pause-until %q is not an RFC 3339 time such as 2027-01-10T08:00:00Z", pauseUntil))
		}
		pausedUntil := parsed.Format(time.RFC3339)
		update.PausedUntil = &pausedUntil
	case !isResume && update.Enabled == nil:
		return update, withExitCode(exitUsage, errors.New(
			"say what to change: --enabled=true|false, --pause-for, --pause-until or --resume"))
	}
	return update, nil
}

func runClusterAIInsightsSet(command *cobra.Command) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	update, updateError := clusterAIInsightsUpdateFromFlags(command, time.Now())
	if updateError != nil {
		return updateError
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}
	if update.SettleOpenInsights {
		if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
			"This dismisses every open AI insight of cluster '%s'.", cluster.Name)); confirmError != nil {
			return confirmError
		}
	}
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	settings, setError := apiClient.UpdateClusterAIInsights(ctx, cluster.ID, update)
	if setError == nil && settings.Enabled == nil {
		setError = errSettingAnswerIncomplete
	}
	if setError != nil {
		return clusterSettingWriteError("changing AI insights", "", cluster, setError)
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, settings)
	}
	out := command.OutOrStdout()
	_, _ = fmt.Fprintf(out, "AI insights of cluster '%s': %s\n", cluster.Name, controlPlaneHealLabel(*settings.Enabled))
	if settings.PausedUntil != nil {
		_, _ = fmt.Fprintf(out, "Paused until: %s\n", *settings.PausedUntil)
	}
	if update.SettleOpenInsights {
		_, _ = fmt.Fprintf(out, "Dismissed open insights: %d\n", settings.SettledInsights)
	}
	return nil
}

func init() {
	clusterCmd.AddCommand(newClusterAIInsightsCommand())
}
