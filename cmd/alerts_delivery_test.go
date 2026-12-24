package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// deliveryCommands lists the delivery-reading commands whose flags carry
// state between Execute calls.
func deliveryCommands(t *testing.T) []*cobra.Command {
	t.Helper()
	triggersList, _, findError := rootCmd.Find([]string{"alerts", "triggers", "list"})
	if findError != nil || triggersList == nil || triggersList.Name() != "list" {
		t.Fatalf("alerts triggers list is not registered: %v", findError)
	}
	return []*cobra.Command{alertsDeliveryCmd, notificationsListCmd, triggersList, alertsDestinationsListCmd, alertsDestinationsGetCmd}
}

func runDeliveryCommand(t *testing.T, mock any, args ...string) (string, string, error) {
	t.Helper()
	withTempHome(t)
	setMockClient(t, mock)
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(stderr)
	rootCmd.SetIn(strings.NewReader(""))
	rootCmd.SetArgs(args)
	commands := deliveryCommands(t)
	resetTreeFlags(t, commands...)
	t.Cleanup(func() { resetTreeFlags(t, commands...) })
	executeError := rootCmd.Execute()
	return stdout.String(), stderr.String(), executeError
}

type deliveryMock struct {
	summary             *client.AlertDeliverySummary
	routes              []client.NotificationRoute
	routesError         error
	destinations        []client.AlertDestination
	rules               []client.AlertRule
	rulesError          error
	rulesTotalPages     int
	firings             *client.AlertFiringList
	firingsAlertID      string
	firingsOptions      *client.ListAlertFiringsOptions
	notifications       *client.OrgNotificationList
	notificationOptions *client.ListOrgNotificationsOptions
}

func (m *deliveryMock) GetAlertDeliverySummary() (*client.AlertDeliverySummary, error) {
	return m.summary, nil
}

func (m *deliveryMock) ListNotificationRoutes() (*client.NotificationRouteList, error) {
	if m.routesError != nil {
		return nil, m.routesError
	}
	return &client.NotificationRouteList{Items: m.routes}, nil
}

func (m *deliveryMock) ListAlertDestinations(options client.ListAlertDestinationsOptions) (*client.AlertDestinationList, error) {
	return &client.AlertDestinationList{
		Items:      m.destinations,
		Pagination: client.AlertDestinationPagination{Page: 1, PageSize: 100, TotalCount: len(m.destinations), TotalPages: 1},
	}, nil
}

func (m *deliveryMock) GetAlertDestination(destinationID string) (*client.AlertDestination, error) {
	for index := range m.destinations {
		if m.destinations[index].ID == destinationID {
			return &m.destinations[index], nil
		}
	}
	return nil, client.NewUnexpectedResponseError(404, "Integration not found")
}

func (m *deliveryMock) ListAlertRules(options client.ListAlertRulesOptions) (*client.AlertRuleList, error) {
	if m.rulesError != nil {
		return nil, m.rulesError
	}
	if m.rulesTotalPages > 0 {
		rule := client.AlertRule{ID: "a-page-" + strconv.Itoa(options.Page), Name: "Rule on page " + strconv.Itoa(options.Page)}
		return &client.AlertRuleList{Items: []client.AlertRule{rule}, Pagination: client.Pagination{Page: options.Page, PageSize: 100, TotalCount: m.rulesTotalPages, TotalPages: m.rulesTotalPages}}, nil
	}
	return &client.AlertRuleList{Items: m.rules, Pagination: client.Pagination{Page: 1, PageSize: 100, TotalCount: len(m.rules), TotalPages: 1}}, nil
}

func (m *deliveryMock) ListAlertFirings(alertID string, options client.ListAlertFiringsOptions) (*client.AlertFiringList, error) {
	m.firingsAlertID = alertID
	m.firingsOptions = &options
	return m.firings, nil
}

func (m *deliveryMock) ListOrgNotifications(options client.ListOrgNotificationsOptions) (*client.OrgNotificationList, error) {
	m.notificationOptions = &options
	return m.notifications, nil
}

func deliveryActivity(lastSent, lastDelivery, outcome *string, sent, failed int, countedSince *string) client.AlertDeliveryActivity {
	return client.AlertDeliveryActivity{
		LastSentAt: lastSent, LastDeliveryAt: lastDelivery, LastOutcome: outcome,
		SentCount: sent, FailedCount: failed, CountedSince: countedSince,
	}
}

// attributedDeliveryMock is an organisation whose route attribution is
// known: one route that sent, one quiet route created inside the window, a
// route the summary does not list, an alert whose every try failed and an
// alert that sent.
func attributedDeliveryMock() *deliveryMock {
	windowStart := "2026-11-01T00:00:00+00:00"
	return &deliveryMock{
		summary: &client.AlertDeliverySummary{
			WindowDays: 30, WindowStart: windowStart, RouteAttributionSince: strPtrCmd("2026-11-05T00:00:00+00:00"),
			Routes: []client.AlertRouteDelivery{
				{RouteID: "r-sent", AlertDeliveryActivity: deliveryActivity(strPtrCmd("2026-11-30T10:00:00.123456+00:00"),
					strPtrCmd("2026-11-30T10:00:00.123456+00:00"), strPtrCmd("sent"), 12, 0, strPtrCmd("2026-11-05T00:00:00+00:00"))},
				{RouteID: "r-quiet", AlertDeliveryActivity: deliveryActivity(nil, nil, nil, 0, 0, strPtrCmd("2026-11-05T00:00:00+00:00"))},
			},
			Alerts: []client.AlertRuleDelivery{
				{AlertID: "a-failing", AlertDeliveryActivity: deliveryActivity(nil, strPtrCmd("2026-11-30T09:00:00Z"),
					strPtrCmd("failed"), 0, 2, strPtrCmd(windowStart))},
				{AlertID: "a-sent", AlertDeliveryActivity: deliveryActivity(strPtrCmd("2026-11-29T09:00:00Z"),
					strPtrCmd("2026-11-29T09:00:00Z"), strPtrCmd("sent"), 3, 0, strPtrCmd(windowStart))},
			},
		},
		routes: []client.NotificationRoute{
			{ID: "r-sent", DestinationID: "d-slack", Severity: strPtrCmd("critical"), Mode: "include", CreatedAt: "2026-09-01T00:00:00Z"},
			{ID: "r-quiet", DestinationID: "d-teams", Mode: "include", CreatedAt: "2026-11-20T09:00:00Z"},
			{ID: "r-new", DestinationID: "d-teams", Kinds: []string{"pipeline_failed"}, Mode: "include", CreatedAt: "2026-11-30T12:00:00Z"},
		},
		destinations: []client.AlertDestination{{ID: "d-slack", Name: "ops-slack"}, {ID: "d-teams", Name: "ops-teams"}},
		rules: []client.AlertRule{
			{ID: "a-failing", Name: "Disk full", CreatedAt: "2026-10-01T00:00:00Z"},
			{ID: "a-sent", Name: "API down", CreatedAt: "2026-10-01T00:00:00Z"},
		},
	}
}

func TestAlertsDeliveryTellsSentNothingSentAndUnknownApart(t *testing.T) {
	stdout, stderr, runError := runDeliveryCommand(t, attributedDeliveryMock(), "alerts", "delivery")
	if runError != nil {
		t.Fatalf("alerts delivery failed: %v (stderr %s)", runError, stderr)
	}
	for _, fragment := range []string{
		"Deliveries in the last 30 days (since 2026-11-01 00:00 UTC).",
		"ops-slack (severity critical)",
		// The quiet route was created after counting started, so nothing is
		// counted from its creation, not from the window's start.
		"nothing since 2026-11-20 09:00",
		"ops-teams (kind pipeline_failed)",
		"unknown: not in the delivery summary",
		"Route deliveries are attributed to routes since 2026-11-05 00:00 UTC.",
		"Disk full", "failed ",
		"API down",
	} {
		if !strings.Contains(stdout, fragment) {
			t.Errorf("expected output to contain %q, got:\n%s", fragment, stdout)
		}
	}
	if stderr != "" {
		t.Errorf("expected no warnings, got %s", stderr)
	}
}

func TestAlertsDeliveryJSONCarriesEachRowsState(t *testing.T) {
	stdout, _, runError := runDeliveryCommand(t, attributedDeliveryMock(), "alerts", "delivery", "-o", "json")
	if runError != nil {
		t.Fatalf("alerts delivery -o json failed: %v", runError)
	}
	var report struct {
		Routes []map[string]any `json:"routes"`
		Alerts []map[string]any `json:"alerts"`
	}
	if decodeError := json.Unmarshal([]byte(stdout), &report); decodeError != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", decodeError, stdout)
	}
	states := map[string]string{}
	for _, row := range append(report.Routes, report.Alerts...) {
		states[row["id"].(string)] = row["delivery"].(string)
	}
	want := map[string]string{
		"r-sent": alertDeliverySent, "r-quiet": alertDeliveryNothingSent, "r-new": alertDeliveryUnknown,
		"a-failing": alertDeliveryNothingSent, "a-sent": alertDeliverySent,
	}
	for id, state := range want {
		if states[id] != state {
			t.Errorf("%s delivery = %q, want %q (all: %v)", id, states[id], state, states)
		}
	}
	for _, row := range report.Routes {
		if row["id"] == "r-sent" && (row["sent_count"] != float64(12) || row["name"] != "ops-slack (severity critical)") {
			t.Errorf("the platform's counts and the name must be on the row: %v", row)
		}
		if row["id"] == "r-quiet" && row["nothing_sent_since"] != "2026-11-20T09:00:00Z" {
			t.Errorf("nothing_sent_since = %v, want the route's creation", row["nothing_sent_since"])
		}
	}
}

func TestAlertsDeliveryWithoutRouteAttributionNeverSaysNothingSent(t *testing.T) {
	mock := &deliveryMock{
		summary: &client.AlertDeliverySummary{
			WindowDays: 30, WindowStart: "2026-11-01T00:00:00Z",
			Routes: []client.AlertRouteDelivery{{RouteID: "r-1", AlertDeliveryActivity: deliveryActivity(nil, nil, nil, 0, 0, nil)}},
		},
		routes:       []client.NotificationRoute{{ID: "r-1", DestinationID: "d-1", Mode: "include"}},
		destinations: []client.AlertDestination{{ID: "d-1", Name: "ops-slack"}},
	}
	stdout, _, runError := runDeliveryCommand(t, mock, "alerts", "delivery")
	if runError != nil {
		t.Fatalf("alerts delivery failed: %v", runError)
	}
	if !strings.Contains(stdout, "unknown: route deliveries are not attributed yet") ||
		!strings.Contains(stdout, "Route attribution: not recorded yet") {
		t.Errorf("expected the route to read unknown, got:\n%s", stdout)
	}
	if strings.Contains(stdout, "nothing since") {
		t.Errorf("an unattributed route must not read nothing sent:\n%s", stdout)
	}
}

func TestAlertsDeliveryNamesByIDWhenAListingFails(t *testing.T) {
	mock := attributedDeliveryMock()
	mock.routesError = errors.New("boom")
	mock.rulesError = errors.New("boom")
	stdout, stderr, runError := runDeliveryCommand(t, mock, "alerts", "delivery")
	if runError != nil {
		t.Fatalf("a failed name lookup must not fail the command: %v", runError)
	}
	if !strings.Contains(stderr, "Warning: routes are shown by id") || !strings.Contains(stderr, "Warning: some alerts are shown by id") {
		t.Errorf("expected the warnings on stderr, got %q", stderr)
	}
	if !strings.Contains(stdout, "r-sent") || !strings.Contains(stdout, "a-failing") {
		t.Errorf("expected the rows by id, got:\n%s", stdout)
	}
}

func TestAlertsDeliveryWarnsWhenTheNameLookupStopsShort(t *testing.T) {
	mock := attributedDeliveryMock()
	mock.rulesTotalPages = alertDeliveryNamePages + 5
	stdout, stderr, runError := runDeliveryCommand(t, mock, "alerts", "delivery")
	if runError != nil {
		t.Fatalf("alerts delivery failed: %v", runError)
	}
	if !strings.Contains(stderr, "the name lookup stops at 20 pages") {
		t.Errorf("expected a warning that the lookup was capped, got %q", stderr)
	}
	if !strings.Contains(stdout, "Rule on page 20") || strings.Contains(stdout, "Rule on page 21") {
		t.Errorf("expected the lookup to read exactly %d pages, got:\n%s", alertDeliveryNamePages, stdout)
	}
}

func TestAlertDeliveryLastTryCell(t *testing.T) {
	for _, testCase := range []struct {
		name string
		row  alertDeliveryRow
		want string
	}{
		{name: "no try", row: alertDeliveryRow{}, want: "-"},
		{name: "sent", row: alertDeliveryRow{AlertDeliveryActivity: deliveryActivity(nil, strPtrCmd("2026-11-30T10:00:00Z"), strPtrCmd("sent"), 1, 0, nil)}, want: "ok"},
		{name: "failed without a time", row: alertDeliveryRow{AlertDeliveryActivity: deliveryActivity(nil, nil, strPtrCmd("failed"), 0, 1, nil)}, want: "failed"},
		{name: "failed at an unreadable time", row: alertDeliveryRow{AlertDeliveryActivity: deliveryActivity(nil, strPtrCmd("not a time"), strPtrCmd("failed"), 0, 1, nil)}, want: "failed (time unreadable)"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if got := alertDeliveryLastTryCell(testCase.row); got != testCase.want {
				t.Errorf("alertDeliveryLastTryCell = %q, want %q", got, testCase.want)
			}
		})
	}
	failedRow := alertDeliveryRow{AlertDeliveryActivity: deliveryActivity(nil, strPtrCmd("2026-11-30T10:00:00Z"), strPtrCmd("failed"), 0, 1, nil)}
	if got := alertDeliveryLastTryCell(failedRow); !strings.HasPrefix(got, "failed ") || strings.Contains(got, "2026-11-30") {
		t.Errorf("a readable failed try reads as a relative time, got %q", got)
	}
}

func TestClassifyAlertDelivery(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		row       alertDeliveryRow
		isRoute   bool
		want      string
		wantSince string
	}{
		{name: "sent", row: alertDeliveryRow{Listed: true, AlertDeliveryActivity: deliveryActivity(strPtrCmd("2026-11-30T10:00:00Z"), nil, nil, 1, 0, nil)}, want: alertDeliverySent},
		{name: "unreadable last send", row: alertDeliveryRow{Listed: true, AlertDeliveryActivity: deliveryActivity(strPtrCmd("yesterday"), nil, nil, 1, 0, strPtrCmd("2026-11-01T00:00:00Z"))}, want: alertDeliveryUnknown},
		{name: "not listed", row: alertDeliveryRow{}, want: alertDeliveryUnknown},
		{name: "no counting start", row: alertDeliveryRow{Listed: true}, isRoute: true, want: alertDeliveryUnknown},
		{name: "unreadable counting start", row: alertDeliveryRow{Listed: true, AlertDeliveryActivity: deliveryActivity(nil, nil, nil, 0, 0, strPtrCmd("soon"))}, want: alertDeliveryUnknown},
		{name: "quiet since counting started", row: alertDeliveryRow{Listed: true, createdAt: "2026-01-01T00:00:00Z", AlertDeliveryActivity: deliveryActivity(nil, nil, nil, 0, 0, strPtrCmd("2026-11-01T00:00:00Z"))}, want: alertDeliveryNothingSent, wantSince: "2026-11-01T00:00:00Z"},
		{name: "quiet since created", row: alertDeliveryRow{Listed: true, createdAt: "2026-11-25T08:00:00.5Z", AlertDeliveryActivity: deliveryActivity(nil, nil, nil, 0, 0, strPtrCmd("2026-11-01T00:00:00Z"))}, want: alertDeliveryNothingSent, wantSince: "2026-11-25T08:00:00Z"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			row := testCase.row
			classifyAlertDelivery(&row, testCase.isRoute)
			if row.Delivery != testCase.want || row.NothingSentSince != testCase.wantSince {
				t.Errorf("delivery = %q since %q, want %q since %q", row.Delivery, row.NothingSentSince, testCase.want, testCase.wantSince)
			}
			if row.Delivery == alertDeliveryUnknown && row.UnknownReason == "" {
				t.Error("an unknown row must say why")
			}
		})
	}
}

func TestAlertsTriggersListShowsEachFiringsDelivery(t *testing.T) {
	mock := &deliveryMock{firings: &client.AlertFiringList{
		Items: []client.AlertFiring{
			{Status: "triggered", TriggeredAt: "2026-11-30T10:00:00.000Z", TriggerID: strPtrCmd("t-sent"), ClusterName: strPtrCmd("prod"),
				Notifications: []client.AlertFiringDelivery{{WebhookName: strPtrCmd("ops-slack"), SentAt: strPtrCmd("2026-11-30T10:00:02Z"), ResponseCode: intPtrCmd(200)}}},
			{Status: "resolved", TriggeredAt: "2026-11-29T10:00:00.000Z", ResolvedAt: strPtrCmd("2026-11-29T11:00:00.000Z"), ResolvedBy: strPtrCmd("auto"), TriggerID: strPtrCmd("t-failed"),
				Notifications: []client.AlertFiringDelivery{{WebhookName: strPtrCmd("ops-teams")}},
				JobInfo:       &client.AlertFiringJob{ErrorMessage: strPtrCmd("webhook answered 410 Gone")}},
			{Status: "pending", TriggeredAt: "2026-11-28T10:00:00.000Z", Notifications: []client.AlertFiringDelivery{{}}},
		},
		Stats:      client.AlertFiringStats{TotalTriggers: 3, TriggeredCount: 1, ResolvedCount: 1},
		Pagination: client.Pagination{Page: 1, PageSize: 20, TotalCount: 3, TotalPages: 1},
	}}
	stdout, _, runError := runDeliveryCommand(t, mock, "alerts", "triggers", "list", "a-1", "--status", "triggered", "--page-size", "50")
	if runError != nil {
		t.Fatalf("alerts triggers list failed: %v", runError)
	}
	if mock.firingsAlertID != "a-1" || mock.firingsOptions.Status != "triggered" || mock.firingsOptions.PageSize != 50 {
		t.Errorf("request = %s %+v", mock.firingsAlertID, mock.firingsOptions)
	}
	for _, fragment := range []string{
		"t-sent", "prod", "ops-slack", "(HTTP 200)",
		"t-failed", "by auto", "ops-teams", "failed: webhook answered 410 Gone",
		"not recorded",
		"Page 1 of 1 (total 3). All firings: 1 triggered, 0 acknowledged, 1 resolved.",
	} {
		if !strings.Contains(stdout, fragment) {
			t.Errorf("expected output to contain %q, got:\n%s", fragment, stdout)
		}
	}
}

func TestAlertsTriggersListPointsAtTheSummaryWhenNoFiringRecordsADelivery(t *testing.T) {
	mock := &deliveryMock{firings: &client.AlertFiringList{
		Items: []client.AlertFiring{{Status: "resolved", TriggeredAt: "2026-11-29T10:00:00.000Z", TriggerID: strPtrCmd("t-1"),
			Notifications: []client.AlertFiringDelivery{{WebhookName: strPtrCmd("")}}}},
		Pagination: client.Pagination{Page: 1, PageSize: 20, TotalCount: 1, TotalPages: 1},
	}}
	stdout, _, runError := runDeliveryCommand(t, mock, "alerts", "triggers", "list", "a-1")
	if runError != nil {
		t.Fatalf("alerts triggers list failed: %v", runError)
	}
	if !strings.Contains(stdout, "not recorded") || !strings.Contains(stdout, "counted per alert by 'ankra alerts delivery'") {
		t.Errorf("expected the pointer to the delivery summary, got:\n%s", stdout)
	}
}

func TestPushRouteAudienceName(t *testing.T) {
	for destination, want := range map[string]string{
		"push:cluster_members": "mobile push to the cluster's members",
		"push:org_admins":      "mobile push to the organisation's admins",
		"push:user:u-1":        "mobile push to member u-1",
		"push:users:u-1,u-2":   "mobile push to members u-1,u-2",
		"push:somebody_new":    "mobile push (somebody_new)",
		"d-1":                  "",
	} {
		if got := pushRouteAudienceName(destination); got != want {
			t.Errorf("pushRouteAudienceName(%q) = %q, want %q", destination, got, want)
		}
	}
}

func TestAlertFiringDeliveryCell(t *testing.T) {
	code := 502
	failed := "connection refused"
	running := "running"
	for _, testCase := range []struct {
		name     string
		delivery client.AlertFiringDelivery
		job      *client.AlertFiringJob
		want     string
	}{
		{name: "nothing recorded", want: "not recorded"},
		{name: "job only", job: &client.AlertFiringJob{JobStatus: &running}, want: "not recorded (job running)"},
		{name: "receiver answered without a send time", delivery: client.AlertFiringDelivery{ResponseCode: &code}, want: "answered HTTP 502, no send time recorded"},
		{name: "job error", delivery: client.AlertFiringDelivery{ResponseCode: &code}, job: &client.AlertFiringJob{ErrorMessage: &failed}, want: "failed: connection refused (HTTP 502)"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if got := alertFiringDeliveryCell(testCase.delivery, testCase.job); got != testCase.want {
				t.Errorf("alertFiringDeliveryCell = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestAlertsTriggersListRefusesAnUnknownStatus(t *testing.T) {
	mock := &deliveryMock{}
	_, _, runError := runDeliveryCommand(t, mock, "alerts", "triggers", "list", "a-1", "--status", "firing")
	if got := exitCodeFor(runError); got != exitUsage {
		t.Errorf("exit code = %d, want %d (%v)", got, exitUsage, runError)
	}
	if mock.firingsOptions != nil {
		t.Error("a refused status must not reach the platform")
	}
}

func TestAlertsDestinationsShowHealth(t *testing.T) {
	failing := client.AlertDestination{
		ID: "d-1", Name: "ops-slack", URL: strPtrCmd("https://***"), Enabled: true,
		CreatedAt: "2026-08-01T10:00:00Z", UpdatedAt: "2026-08-01T10:00:00Z",
		Health: &client.AlertDestinationHealth{
			State: client.AlertDestinationFailing, Reason: strPtrCmd("the last 3 deliveries failed"),
			LastFailureAt: strPtrCmd("2026-11-30T10:00:00Z"), JudgedAt: strPtrCmd("2026-11-30T10:05:00Z"),
		},
	}
	unjudged := client.AlertDestination{ID: "d-2", Name: "ops-teams", Enabled: true,
		Health: &client.AlertDestinationHealth{State: client.AlertDestinationUnknown}}
	legacy := client.AlertDestination{ID: "d-3", Name: "old-hook", Enabled: true}
	mock := &deliveryMock{destinations: []client.AlertDestination{failing, unjudged, legacy}}

	stdout, _, runError := runDeliveryCommand(t, mock, "alerts", "destinations", "list")
	if runError != nil {
		t.Fatalf("alerts destinations list failed: %v", runError)
	}
	for _, fragment := range []string{"HEALTH", "LAST FAILED", "failing", "unknown"} {
		if !strings.Contains(stdout, fragment) {
			t.Errorf("expected the list to contain %q, got:\n%s", fragment, stdout)
		}
	}
	if strings.Count(stdout, "unknown") != 2 {
		t.Errorf("an unjudged destination and one from a platform without health must both read unknown:\n%s", stdout)
	}

	stdout, _, runError = runDeliveryCommand(t, mock, "alerts", "destinations", "get", "d-1")
	if runError != nil {
		t.Fatalf("alerts destinations get failed: %v", runError)
	}
	for _, fragment := range []string{"Health:      failing (judged", "Reason:      the last 3 deliveries failed", "Last failed: 2026-11-30T10:00:00Z"} {
		if !strings.Contains(stdout, fragment) {
			t.Errorf("expected get to contain %q, got:\n%s", fragment, stdout)
		}
	}
	stdout, _, _ = runDeliveryCommand(t, mock, "alerts", "destinations", "get", "d-2")
	if !strings.Contains(stdout, "Health:      unknown: no recent verdict, so not counted as delivering") {
		t.Errorf("expected the unknown verdict explained, got:\n%s", stdout)
	}
	stdout, _, _ = runDeliveryCommand(t, mock, "alerts", "destinations", "get", "d-3")
	if !strings.Contains(stdout, "this platform does not report destination health") {
		t.Errorf("expected a platform without health to say so, got:\n%s", stdout)
	}
}

func TestNotificationsListSendsFiltersAndRendersRows(t *testing.T) {
	mock := &deliveryMock{notifications: &client.OrgNotificationList{
		Items: []client.OrgNotification{
			{ID: "n-1", ClusterName: strPtrCmd("prod"), Kind: "alert_trigger_fired", Severity: "critical",
				Title: "CPU high on prod", SourceType: strPtrCmd("alert"), SourceID: strPtrCmd("a-1"),
				State: "open", RecurrenceCount: 3, LastSeenAt: "2026-11-30T10:00:00+00:00"},
			{ID: "n-2", Kind: "billing_invoice_overdue", Severity: "warning", Title: "Invoice overdue",
				State: "acknowledged", RecurrenceCount: 1, LastSeenAt: "2026-11-29T10:00:00+00:00", ReadAt: strPtrCmd("2026-11-29T11:00:00+00:00")},
		},
		Total: 2, Page: 1, PageSize: 25, TotalPages: 1,
	}}
	before := time.Now()
	stdout, _, runError := runDeliveryCommand(t, mock, "notifications", "list",
		"--kind", "alert_trigger_fired", "--kind", "pipeline_failed,cluster_offline", "--severity", "critical,warning",
		"--state", "open", "--unread", "--since", "24h", "--search", " cpu ", "--view", "needs_you", "--page", "2", "--page-size", "10")
	if runError != nil {
		t.Fatalf("notifications list failed: %v", runError)
	}
	options := mock.notificationOptions
	if options == nil {
		t.Fatal("expected the list call to reach the client")
	}
	if strings.Join(options.Kinds, ",") != "alert_trigger_fired,pipeline_failed,cluster_offline" ||
		strings.Join(options.Severities, ",") != "critical,warning" || strings.Join(options.States, ",") != "open" ||
		!options.UnreadOnly || options.Query != "cpu" || options.View != "needs_you" || options.Page != 2 || options.PageSize != 10 {
		t.Errorf("options = %+v", options)
	}
	if options.Since == nil || options.Since.After(before.Add(-23*time.Hour)) || options.Since.Before(before.Add(-25*time.Hour)) {
		t.Errorf("--since 24h = %v, want about a day before %v", options.Since, before)
	}
	for _, fragment := range []string{
		"(3 times)", "critical", "alert_trigger_fired", "prod", "alert a-1", "open, unread", "CPU high on prod",
		"billing_invoice_overdue", "acknowledged", "Page 1 of 1 (total 2)",
	} {
		if !strings.Contains(stdout, fragment) {
			t.Errorf("expected output to contain %q, got:\n%s", fragment, stdout)
		}
	}
	if strings.Contains(stdout, "acknowledged, unread") {
		t.Errorf("a read notification must not read unread:\n%s", stdout)
	}
}

func TestNotificationsListRefusesABadSince(t *testing.T) {
	mock := &deliveryMock{}
	_, _, runError := runDeliveryCommand(t, mock, "notifications", "list", "--since", "last tuesday")
	if got := exitCodeFor(runError); got != exitUsage {
		t.Errorf("exit code = %d, want %d (%v)", got, exitUsage, runError)
	}
	if mock.notificationOptions != nil {
		t.Error("a refused --since must not reach the platform")
	}
}

func TestNotificationsListJSONOutputIsPure(t *testing.T) {
	mock := &deliveryMock{notifications: &client.OrgNotificationList{
		Items: []client.OrgNotification{{ID: "n-1", Kind: "alert_trigger_fired", Severity: "info", State: "open"}},
		Total: 1, Page: 1, PageSize: 25, TotalPages: 1,
	}}
	stdout, _, runError := runDeliveryCommand(t, mock, "notifications", "list", "-o", "json")
	if runError != nil {
		t.Fatalf("notifications list -o json failed: %v", runError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(stdout), &decoded); decodeError != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", decodeError, stdout)
	}
	if decoded["total"] != float64(1) {
		t.Errorf("decoded = %v", decoded)
	}
}
