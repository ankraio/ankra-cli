package cmd

import (
	"fmt"
	"io"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

var notificationsCmd = &cobra.Command{
	Use:   "notifications",
	Short: "Read your organisation notification inbox",
	Long: `Read the notifications Ankra raised for you and your organisation: alerts
that fired, pipelines that failed, cluster problems and the rest of the inbox
the portal and the mobile app show.

Where a notification was delivered (Slack, Teams, webhooks) is on
'ankra alerts delivery' and 'ankra alerts destinations list'.

  ankra notifications list
  ankra notifications list --severity critical --since 24h
  ankra notifications list --kind alert_trigger_fired -o json`,
}

var notificationsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the notifications in your organisation inbox",
	Long: `List the notifications in your organisation inbox, most recent first.

Each row shows when the notification was last seen (and how many times it
recurred), its severity and kind, the cluster it is about ("-" for one about
the organisation), the source that raised it (its type and id: for a firing
alert, the alert), its state and its title. The inbox is your own: what is
addressed to the whole organisation and to you, held to the projects you may
see. A notification does not name a project of its own.

--kind, --severity and --state take several values, repeated or comma
separated, and match any of them; the platform refuses a value it does not
know and names the ones it does. --since keeps the notifications last seen
since then: a span back from now (90m, 24h, 7d, 2w), a date or an RFC 3339
time. --search matches the title, the body or the cluster's name. --view
picks the portal's views:
inbox, needs_you or history. -o json and -o yaml print the platform's whole
answer, each notification's data included.

  ankra notifications list --unread
  ankra notifications list --severity critical,warning --state open
  ankra notifications list --search "disk pressure" --since 7d`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		options, optionsError := notificationListOptionsFromFlags(cmd, time.Now())
		if optionsError != nil {
			return optionsError
		}
		list, listError := apiClient.ListOrgNotifications(options)
		if listError != nil {
			return fmt.Errorf("listing notifications: %w", listError)
		}
		if rendered, renderError := renderStructured(cmd, list); rendered || renderError != nil {
			return renderError
		}
		printOrgNotifications(cmd.OutOrStdout(), list)
		return nil
	},
}

// notificationListOptionsFromFlags reads the list filters. Enumerated
// values are passed through for the platform to judge, so a kind it adds
// later works without a new CLI.
func notificationListOptionsFromFlags(cmd *cobra.Command, now time.Time) (client.ListOrgNotificationsOptions, error) {
	options := client.ListOrgNotificationsOptions{}
	options.Page, _ = cmd.Flags().GetInt("page")
	options.PageSize, _ = cmd.Flags().GetInt("page-size")
	options.Kinds, _ = cmd.Flags().GetStringSlice("kind")
	options.Severities, _ = cmd.Flags().GetStringSlice("severity")
	options.States, _ = cmd.Flags().GetStringSlice("state")
	options.UnreadOnly, _ = cmd.Flags().GetBool("unread")
	options.Query, _ = cmd.Flags().GetString("search")
	options.Query = strings.TrimSpace(options.Query)
	options.View, _ = cmd.Flags().GetString("view")
	options.View = strings.TrimSpace(options.View)
	rawSince, _ := cmd.Flags().GetString("since")
	since, sinceError := parseAuditTimeBound(rawSince, now)
	if sinceError != nil {
		return options, withExitCode(exitUsage, fmt.Errorf("--since: %w", sinceError))
	}
	options.Since = since
	return options, nil
}

func printOrgNotifications(out io.Writer, list *client.OrgNotificationList) {
	if len(list.Items) == 0 {
		_, _ = fmt.Fprintln(out, "No notifications found.")
		return
	}
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"Last seen", "Severity", "Kind", "Cluster", "Source", "State", "Title"})
	for _, notification := range list.Items {
		lastSeen := formatTimeAgo(notification.LastSeenAt)
		if notification.RecurrenceCount > 1 {
			lastSeen += fmt.Sprintf(" (%d times)", notification.RecurrenceCount)
		}
		state := notification.State
		if notification.ReadAt == nil {
			state += ", unread"
		}
		writer.AppendRow(table.Row{
			lastSeen,
			notification.Severity,
			notification.Kind,
			orgNotificationCluster(notification),
			orgNotificationSource(notification),
			state,
			truncateCell(notification.Title, 60),
		})
	}
	writer.Render()
	_, _ = fmt.Fprintf(out, "\nPage %d of %d (total %d)\n", list.Page, list.TotalPages, list.Total)
}

// orgNotificationCluster names the cluster a notification is about, its id
// when the name is not known, "-" for an organisation-wide one.
func orgNotificationCluster(notification client.OrgNotification) string {
	if notification.ClusterName != nil && *notification.ClusterName != "" {
		return *notification.ClusterName
	}
	return optionalText(notification.ClusterID)
}

// orgNotificationSource is what raised a notification: its type and id.
func orgNotificationSource(notification client.OrgNotification) string {
	sourceType := ""
	if notification.SourceType != nil {
		sourceType = *notification.SourceType
	}
	sourceID := ""
	if notification.SourceID != nil {
		sourceID = *notification.SourceID
	}
	switch {
	case sourceType != "" && sourceID != "":
		return sourceType + " " + sourceID
	case sourceID != "":
		return sourceID
	case sourceType != "":
		return sourceType
	default:
		return "-"
	}
}

func init() {
	notificationsListCmd.Flags().StringSlice("kind", nil, "Only these kinds (repeat or comma separate)")
	notificationsListCmd.Flags().StringSlice("severity", nil, "Only these severities (critical, warning, info; a value the platform does not know is refused with the valid ones)")
	notificationsListCmd.Flags().StringSlice("state", nil, "Only these states (open, acknowledged, auto_resolved, dismissed; a value the platform does not know is refused with the valid ones)")
	notificationsListCmd.Flags().Bool("unread", false, "Only notifications you have not read")
	notificationsListCmd.Flags().String("since", "", "Only notifications last seen since: a span (24h, 7d), a date or an RFC 3339 time")
	notificationsListCmd.Flags().String("search", "", "Only notifications whose title, body or cluster name matches")
	notificationsListCmd.Flags().String("view", "", "A portal view: inbox, needs_you or history")
	notificationsListCmd.Flags().Int("page", 1, "Page number")
	notificationsListCmd.Flags().Int("page-size", 25, "Notifications per page (at most 100)")
	registerStructuredOutputFlags(notificationsListCmd)
	notificationsCmd.AddCommand(notificationsListCmd)
	rootCmd.AddCommand(notificationsCmd)
}
