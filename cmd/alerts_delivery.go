package cmd

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// The delivery state of one route or alert in `ankra alerts delivery`.
// Unknown is never folded into nothing_sent: a row the platform cannot
// account for is not a row that sent nothing.
const (
	alertDeliverySent        = "sent"
	alertDeliveryNothingSent = "nothing_sent"
	alertDeliveryUnknown     = "unknown"
)

// alertDeliveryNamePages bounds the listing reads that name the summary's
// rows (100 a page): past it a row keeps its id only.
const alertDeliveryNamePages = 20

// alertDeliveryRow is one route or alert in the delivery report: the
// platform's counts, the name the listings give it, and what the counts
// say. Listed is false for a route or alert the listings show but the
// summary does not, which is unknown.
type alertDeliveryRow struct {
	ID                           string `json:"id" yaml:"id"`
	Name                         string `json:"name,omitempty" yaml:"name,omitempty"`
	Delivery                     string `json:"delivery" yaml:"delivery"`
	UnknownReason                string `json:"unknown_reason,omitempty" yaml:"unknown_reason,omitempty"`
	NothingSentSince             string `json:"nothing_sent_since,omitempty" yaml:"nothing_sent_since,omitempty"`
	Listed                       bool   `json:"listed" yaml:"listed"`
	client.AlertDeliveryActivity `yaml:",inline"`
	createdAt                    string
}

// alertDeliveryReport is what `ankra alerts delivery -o json` prints: the
// platform's summary with each row's name and delivery state.
type alertDeliveryReport struct {
	WindowDays            int                `json:"window_days" yaml:"window_days"`
	WindowStart           string             `json:"window_start" yaml:"window_start"`
	RouteAttributionSince *string            `json:"route_attribution_since" yaml:"route_attribution_since"`
	Routes                []alertDeliveryRow `json:"routes" yaml:"routes"`
	Alerts                []alertDeliveryRow `json:"alerts" yaml:"alerts"`
}

var alertsDeliveryCmd = &cobra.Command{
	Use:   "delivery",
	Short: "Show what each notification route and alert sent in the last 30 days",
	Long: `Show, for every notification route and alert you can see, when it last
sent a notification, how its last delivery ended, and how many it sent and
failed to send in the platform's counting window (the last 30 days).

Each row reads one of three ways:

  sent          the last successful delivery and when it was
  nothing sent  nothing was delivered since the time shown: the later of
                when counting started and when the route or alert was created
  unknown       the platform cannot say. Route deliveries are attributed to
                routes only from the time shown under the table, and a route
                or alert the summary does not list is not known either.

Unknown is never "nothing sent". -o json and -o yaml print the platform's
summary with each row's name and its delivery state (sent, nothing_sent or
unknown) in "delivery". Delivery health per destination is on
'ankra alerts destinations list', and one alert's firings with the delivery
each recorded are on 'ankra alerts triggers list <alert-id>'.

  ankra alerts delivery
  ankra alerts delivery -o json | jq '.routes[] | select(.delivery == "unknown")'`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		summary, summaryError := apiClient.GetAlertDeliverySummary()
		if summaryError != nil {
			return fmt.Errorf("reading the delivery summary: %w", summaryError)
		}
		report := buildAlertDeliveryReport(summary, cmd.ErrOrStderr())
		if rendered, renderError := renderStructured(cmd, report); rendered || renderError != nil {
			return renderError
		}
		printAlertDeliveryReport(cmd.OutOrStdout(), report)
		return nil
	},
}

// buildAlertDeliveryReport names the summary's rows from the route,
// destination and alert listings and classifies each one. A listing that
// fails leaves its rows named by id and says so on warnings; it never
// fails the command, because the counts are the answer.
func buildAlertDeliveryReport(summary *client.AlertDeliverySummary, warnings io.Writer) alertDeliveryReport {
	report := alertDeliveryReport{
		WindowDays:            summary.WindowDays,
		WindowStart:           summary.WindowStart,
		RouteAttributionSince: summary.RouteAttributionSince,
		Routes:                []alertDeliveryRow{},
		Alerts:                []alertDeliveryRow{},
	}

	routeRows := map[string]int{}
	for _, route := range summary.Routes {
		routeRows[route.RouteID] = len(report.Routes)
		report.Routes = append(report.Routes, alertDeliveryRow{ID: route.RouteID, Listed: true, AlertDeliveryActivity: route.AlertDeliveryActivity})
	}
	if routes, routesError := apiClient.ListNotificationRoutes(); routesError != nil {
		_, _ = fmt.Fprintf(warnings, "Warning: routes are shown by id: listing them failed: %v\n", routesError)
	} else {
		destinationNames := alertDestinationNames(warnings)
		for _, route := range routes.Items {
			name := alertDeliveryRouteName(route, destinationNames)
			if index, listed := routeRows[route.ID]; listed {
				report.Routes[index].Name, report.Routes[index].createdAt = name, route.CreatedAt
				continue
			}
			report.Routes = append(report.Routes, alertDeliveryRow{ID: route.ID, Name: name, createdAt: route.CreatedAt})
		}
	}

	alertRows := map[string]int{}
	for _, alert := range summary.Alerts {
		alertRows[alert.AlertID] = len(report.Alerts)
		report.Alerts = append(report.Alerts, alertDeliveryRow{ID: alert.AlertID, Listed: true, AlertDeliveryActivity: alert.AlertDeliveryActivity})
	}
	for page := 1; ; page++ {
		if page > alertDeliveryNamePages {
			_, _ = fmt.Fprintf(warnings, "Warning: alerts past the first %d are shown by id, and any the summary does not list are left out: the name lookup stops at %d pages\n",
				alertDeliveryNamePages*100, alertDeliveryNamePages)
			break
		}
		rules, rulesError := apiClient.ListAlertRules(client.ListAlertRulesOptions{Page: page, PageSize: 100})
		if rulesError != nil {
			_, _ = fmt.Fprintf(warnings, "Warning: some alerts are shown by id: listing them failed: %v\n", rulesError)
			break
		}
		for _, rule := range rules.Items {
			if index, listed := alertRows[rule.ID]; listed {
				report.Alerts[index].Name, report.Alerts[index].createdAt = rule.Name, rule.CreatedAt
				continue
			}
			report.Alerts = append(report.Alerts, alertDeliveryRow{ID: rule.ID, Name: rule.Name, createdAt: rule.CreatedAt})
		}
		if page >= rules.Pagination.TotalPages || len(rules.Items) == 0 {
			break
		}
	}

	for index := range report.Routes {
		classifyAlertDelivery(&report.Routes[index], true)
	}
	for index := range report.Alerts {
		classifyAlertDelivery(&report.Alerts[index], false)
	}
	sortAlertDeliveryRows(report.Routes)
	sortAlertDeliveryRows(report.Alerts)
	return report
}

// classifyAlertDelivery sets a row's delivery state. A row with a readable
// last send is sent; one the summary does not list, or whose counting start
// is missing or unreadable, is unknown; only a listed row with a readable
// counting start and no send is nothing_sent, since the later of that start
// and the row's creation.
func classifyAlertDelivery(row *alertDeliveryRow, isRoute bool) {
	switch {
	case !row.Listed:
		row.Delivery, row.UnknownReason = alertDeliveryUnknown, "not in the delivery summary"
	case row.LastSentAt != nil:
		if _, readable := parseAlertDeliveryTime(*row.LastSentAt); readable {
			row.Delivery = alertDeliverySent
			return
		}
		row.Delivery, row.UnknownReason = alertDeliveryUnknown, "the last send time is unreadable"
	case row.CountedSince == nil:
		row.Delivery = alertDeliveryUnknown
		if isRoute {
			row.UnknownReason = "route deliveries are not attributed yet"
		} else {
			row.UnknownReason = "the platform reported no counting start"
		}
	default:
		countedSince, readable := parseAlertDeliveryTime(*row.CountedSince)
		if !readable {
			row.Delivery, row.UnknownReason = alertDeliveryUnknown, "the counting start is unreadable"
			return
		}
		since := countedSince
		if created, createdReadable := parseAlertDeliveryTime(row.createdAt); createdReadable && created.After(since) {
			since = created
		}
		row.Delivery = alertDeliveryNothingSent
		row.NothingSentSince = since.UTC().Format(time.RFC3339)
	}
}

// parseAlertDeliveryTime reads a platform timestamp: RFC 3339 with or
// without fractions, or a zone-less one taken as UTC.
func parseAlertDeliveryTime(value string) (time.Time, bool) {
	text := strings.TrimSpace(value)
	if text == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999"} {
		if parsed, parseError := time.Parse(layout, text); parseError == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

// alertDestinationNames maps destination ids to names, best effort.
func alertDestinationNames(warnings io.Writer) map[string]string {
	names := map[string]string{}
	for page := 1; ; page++ {
		if page > alertDeliveryNamePages {
			_, _ = fmt.Fprintf(warnings, "Warning: routes to destinations past the first %d name them by id: the name lookup stops at %d pages\n",
				alertDeliveryNamePages*100, alertDeliveryNamePages)
			return names
		}
		list, listError := apiClient.ListAlertDestinations(client.ListAlertDestinationsOptions{Page: page, PageSize: 100})
		if listError != nil {
			_, _ = fmt.Fprintf(warnings, "Warning: some routes name their destination by id: listing destinations failed: %v\n", listError)
			return names
		}
		for _, destination := range list.Items {
			names[destination.ID] = destination.Name
		}
		if page >= list.Pagination.TotalPages || len(list.Items) == 0 {
			return names
		}
	}
}

// alertDeliveryRouteName describes a route, which has no name of its own,
// by its destination and the filters it sets.
func alertDeliveryRouteName(route client.NotificationRoute, destinationNames map[string]string) string {
	destination := destinationNames[route.DestinationID]
	if destination == "" {
		destination = pushRouteAudienceName(route.DestinationID)
	}
	if destination == "" {
		destination = "destination " + route.DestinationID
	}
	filters := []string{}
	if kinds := renderRouteKindFilter(route); kinds != "any" {
		filters = append(filters, "kind "+kinds)
	}
	if route.Severity != nil && *route.Severity != "" {
		filters = append(filters, "severity "+*route.Severity)
	}
	if route.ClusterID != nil && *route.ClusterID != "" {
		filters = append(filters, "cluster "+*route.ClusterID)
	}
	if route.SourceID != nil && *route.SourceID != "" {
		filters = append(filters, "source "+*route.SourceID)
	}
	if route.Mode == "exclude" {
		filters = append(filters, "excluded")
	}
	if len(filters) == 0 {
		return destination
	}
	return destination + " (" + strings.Join(filters, ", ") + ")"
}

// pushRouteAudienceName names a mobile push route's audience
// ("push:<audience>"), "" for any other destination.
func pushRouteAudienceName(destinationID string) string {
	audience, isPush := strings.CutPrefix(destinationID, "push:")
	if !isPush {
		return ""
	}
	switch {
	case audience == "cluster_members":
		return "mobile push to the cluster's members"
	case audience == "org_admins":
		return "mobile push to the organisation's admins"
	case strings.HasPrefix(audience, "user:"):
		return "mobile push to member " + strings.TrimPrefix(audience, "user:")
	case strings.HasPrefix(audience, "users:"):
		return "mobile push to members " + strings.TrimPrefix(audience, "users:")
	default:
		return "mobile push (" + audience + ")"
	}
}

// sortAlertDeliveryRows orders rows by name, then id, so a reader finds a
// route or alert where they expect it; rows named by id only come last.
func sortAlertDeliveryRows(rows []alertDeliveryRow) {
	sort.SliceStable(rows, func(left, right int) bool {
		leftName, rightName := strings.ToLower(rows[left].Name), strings.ToLower(rows[right].Name)
		if (leftName == "") != (rightName == "") {
			return rightName == ""
		}
		if leftName != rightName {
			return leftName < rightName
		}
		return rows[left].ID < rows[right].ID
	})
}

func printAlertDeliveryReport(out io.Writer, report alertDeliveryReport) {
	window := report.WindowStart
	if start, readable := parseAlertDeliveryTime(report.WindowStart); readable {
		window = start.UTC().Format("2006-01-02 15:04 UTC")
	}
	_, _ = fmt.Fprintf(out, "Deliveries in the last %d days (since %s).\n", report.WindowDays, window)

	_, _ = fmt.Fprintln(out, "\nRoutes")
	if len(report.Routes) == 0 {
		_, _ = fmt.Fprintln(out, "No notification routes.")
	} else {
		renderAlertDeliveryTable(out, "Route", report.Routes)
	}
	if report.RouteAttributionSince == nil {
		_, _ = fmt.Fprintln(out, "Route attribution: not recorded yet, so a route with nothing counted is unknown, not \"nothing sent\".")
	} else {
		since := *report.RouteAttributionSince
		if parsed, readable := parseAlertDeliveryTime(since); readable {
			since = parsed.UTC().Format("2006-01-02 15:04 UTC")
		}
		_, _ = fmt.Fprintf(out, "Route deliveries are attributed to routes since %s.\n", since)
	}

	_, _ = fmt.Fprintln(out, "\nAlerts")
	if len(report.Alerts) == 0 {
		_, _ = fmt.Fprintln(out, "No alerts.")
		return
	}
	renderAlertDeliveryTable(out, "Alert", report.Alerts)
}

func renderAlertDeliveryTable(out io.Writer, subject string, rows []alertDeliveryRow) {
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{subject, "ID", "Last sent", "Last try", "Sent", "Failed"})
	for _, row := range rows {
		name := row.Name
		if name == "" {
			name = "-"
		}
		known := row.Delivery != alertDeliveryUnknown
		writer.AppendRow(table.Row{
			truncateCell(name, 60),
			row.ID,
			alertDeliveryLastSentCell(row),
			alertDeliveryLastTryCell(row),
			alertDeliveryCountCell(row.SentCount, known),
			alertDeliveryCountCell(row.FailedCount, known),
		})
	}
	writer.Render()
}

func alertDeliveryLastSentCell(row alertDeliveryRow) string {
	switch row.Delivery {
	case alertDeliverySent:
		return formatTimeAgo(*row.LastSentAt)
	case alertDeliveryNothingSent:
		if since, readable := parseAlertDeliveryTime(row.NothingSentSince); readable {
			return "nothing since " + since.UTC().Format("2006-01-02 15:04")
		}
		return "nothing sent"
	default:
		return "unknown: " + row.UnknownReason
	}
}

// alertDeliveryLastTryCell is how the latest delivery attempt ended: failed
// with when, or ok. It is the platform's record of the last try, so it is
// shown on an unknown row too: unknown says "nothing sent" cannot be
// claimed, not that the recorded try did not happen. A try time that does
// not parse says so instead of printing the raw value as a time.
func alertDeliveryLastTryCell(row alertDeliveryRow) string {
	if row.LastOutcome == nil || *row.LastOutcome == "" {
		return "-"
	}
	if *row.LastOutcome == "failed" {
		if row.LastDeliveryAt == nil {
			return "failed"
		}
		if _, readable := parseAlertDeliveryTime(*row.LastDeliveryAt); !readable {
			return "failed (time unreadable)"
		}
		return "failed " + formatTimeAgo(*row.LastDeliveryAt)
	}
	if *row.LastOutcome == "sent" {
		return "ok"
	}
	return *row.LastOutcome
}

// alertDeliveryCountCell prints a count, or "-" for an unknown row that
// counted nothing, whose zero is not a measurement.
func alertDeliveryCountCell(count int, known bool) string {
	if !known && count == 0 {
		return "-"
	}
	return strconv.Itoa(count)
}

func init() {
	registerStructuredOutputFlags(alertsDeliveryCmd)
	alertsCmd.AddCommand(alertsDeliveryCmd)
}
