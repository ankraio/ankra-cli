package client

import (
	"net/http"
	neturl "net/url"
	"strconv"
	"time"
)

const (
	// orgNotificationsPath is the bearer twin of the organisation
	// notification inbox: the caller's own inbox, held to the projects the
	// caller may see.
	orgNotificationsPath = "/api/v1/org/notifications"
	// alertDeliverySummaryPath is what each notification route and alert
	// sent in the platform's counting window (30 days).
	alertDeliverySummaryPath = "/api/v1/org/alerts/delivery-summary"
)

// OrgNotification is one row of the organisation notification inbox. The
// row names the cluster it is about (nil for an organisation-wide one) and
// the source that raised it (an alert, a pipeline, a cluster resource),
// but not a project: the inbox is held to the projects the caller may see,
// and a row carries no project of its own.
type OrgNotification struct {
	ID              string  `json:"id" yaml:"id"`
	ClusterID       *string `json:"cluster_id" yaml:"cluster_id"`
	ClusterName     *string `json:"cluster_name" yaml:"cluster_name"`
	Kind            string  `json:"kind" yaml:"kind"`
	Severity        string  `json:"severity" yaml:"severity"`
	Title           string  `json:"title" yaml:"title"`
	Body            *string `json:"body" yaml:"body"`
	SourceType      *string `json:"source_type" yaml:"source_type"`
	SourceID        *string `json:"source_id" yaml:"source_id"`
	State           string  `json:"state" yaml:"state"`
	RecurrenceCount int     `json:"recurrence_count" yaml:"recurrence_count"`
	FirstSeenAt     string  `json:"first_seen_at" yaml:"first_seen_at"`
	LastSeenAt      string  `json:"last_seen_at" yaml:"last_seen_at"`
	ResolvedAt      *string `json:"resolved_at" yaml:"resolved_at"`
	ReadAt          *string `json:"read_at" yaml:"read_at"`
	DismissedAt     *string `json:"dismissed_at" yaml:"dismissed_at"`
	Audience        string  `json:"audience" yaml:"audience"`
}

// OrgNotificationList is the GET /api/v1/org/notifications body. -o json
// prints the platform's whole answer.
type OrgNotificationList struct {
	RawDocument `json:"-" yaml:"-"`
	Items       []OrgNotification `json:"items" yaml:"items"`
	Total       int               `json:"total" yaml:"total"`
	Page        int               `json:"page" yaml:"page"`
	PageSize    int               `json:"page_size" yaml:"page_size"`
	TotalPages  int               `json:"total_pages" yaml:"total_pages"`
}

// ListOrgNotificationsOptions narrows the inbox. Kinds, Severities and
// States are sent as repeated query members, each matching any of its
// values; the platform refuses a value it does not know (422, naming the
// allowed ones). Empty members are not sent.
type ListOrgNotificationsOptions struct {
	Page       int
	PageSize   int
	Kinds      []string
	Severities []string
	States     []string
	UnreadOnly bool
	Query      string
	Since      *time.Time
	View       string
}

// ListOrgNotifications reads one page of the caller's organisation
// notification inbox, newest first.
func (c *Client) ListOrgNotifications(options ListOrgNotificationsOptions) (*OrgNotificationList, error) {
	query := neturl.Values{}
	if options.Page > 0 {
		query.Set("page", strconv.Itoa(options.Page))
	}
	if options.PageSize > 0 {
		query.Set("page_size", strconv.Itoa(options.PageSize))
	}
	for name, values := range map[string][]string{
		"kind":     options.Kinds,
		"severity": options.Severities,
		"state":    options.States,
	} {
		for _, value := range values {
			if value != "" {
				query.Add(name, value)
			}
		}
	}
	if options.UnreadOnly {
		query.Set("unread_only", "true")
	}
	if options.Query != "" {
		query.Set("q", options.Query)
	}
	if options.Since != nil {
		query.Set("since", options.Since.UTC().Format(time.RFC3339))
	}
	if options.View != "" {
		query.Set("view", options.View)
	}
	endpoint := c.BaseURL + orgNotificationsPath
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	var list OrgNotificationList
	if listError := c.sendJSON(http.MethodGet, endpoint, nil, &list); listError != nil {
		return nil, listError
	}
	return &list, nil
}

// AlertFiringDelivery is the delivery one alert firing row records: the
// destination it went to (WebhookName, nil when the row names none), when
// it was sent and the receiver's HTTP answer. Status is the FIRING's state
// (triggered, pending, acknowledged, resolved), not the delivery outcome:
// a firing with no SentAt was not recorded as sent, which is not the same
// as a failed delivery.
type AlertFiringDelivery struct {
	ID           string  `json:"id" yaml:"id"`
	WebhookID    *string `json:"webhook_id" yaml:"webhook_id"`
	WebhookName  *string `json:"webhook_name" yaml:"webhook_name"`
	Status       string  `json:"status" yaml:"status"`
	CreatedAt    string  `json:"created_at" yaml:"created_at"`
	SentAt       *string `json:"sent_at" yaml:"sent_at"`
	ResponseCode *int    `json:"response_code" yaml:"response_code"`
}

// AlertFiringJob is the platform job that sent a firing's notification.
type AlertFiringJob struct {
	JobID        *string `json:"job_id" yaml:"job_id"`
	JobStatus    *string `json:"job_status" yaml:"job_status"`
	ExecutedAt   *string `json:"executed_at" yaml:"executed_at"`
	ErrorMessage *string `json:"error_message" yaml:"error_message"`
}

// AlertFiring is one row of an alert's history: one notification a firing
// raised. TriggerID is the firing the acknowledge and snooze commands take;
// it is nil on a row that names no trigger.
type AlertFiring struct {
	ID              string                `json:"id" yaml:"id"`
	AlertRuleID     string                `json:"alert_rule_id" yaml:"alert_rule_id"`
	AlertName       *string               `json:"alert_name" yaml:"alert_name"`
	RuleName        *string               `json:"rule_name" yaml:"rule_name"`
	Status          string                `json:"status" yaml:"status"`
	TriggeredAt     string                `json:"triggered_at" yaml:"triggered_at"`
	ResolvedAt      *string               `json:"resolved_at" yaml:"resolved_at"`
	TriggerValue    *string               `json:"trigger_value" yaml:"trigger_value"`
	AcknowledgedAt  *string               `json:"acknowledged_at" yaml:"acknowledged_at"`
	DurationSeconds *int                  `json:"duration_seconds" yaml:"duration_seconds"`
	Notifications   []AlertFiringDelivery `json:"notifications" yaml:"notifications"`
	JobInfo         *AlertFiringJob       `json:"job_info" yaml:"job_info"`
	TriggerID       *string               `json:"trigger_id" yaml:"trigger_id"`
	ReopenedFrom    *string               `json:"reopened_from" yaml:"reopened_from"`
	ResolvedBy      *string               `json:"resolved_by,omitempty" yaml:"resolved_by,omitempty"`
	ResolutionNote  *string               `json:"resolution_note,omitempty" yaml:"resolution_note,omitempty"`
	LastReportedAt  *string               `json:"last_reported_at,omitempty" yaml:"last_reported_at,omitempty"`
	ClusterName     *string               `json:"cluster_name,omitempty" yaml:"cluster_name,omitempty"`
}

// AlertFiringStats counts an alert's firings across every page.
type AlertFiringStats struct {
	TotalTriggers            int      `json:"total_triggers" yaml:"total_triggers"`
	TriggeredCount           int      `json:"triggered_count" yaml:"triggered_count"`
	ResolvedCount            int      `json:"resolved_count" yaml:"resolved_count"`
	AcknowledgedCount        int      `json:"acknowledged_count" yaml:"acknowledged_count"`
	AvgResolutionTimeSeconds *float64 `json:"avg_resolution_time_seconds" yaml:"avg_resolution_time_seconds"`
}

// AlertFiringList is the GET /api/v1/org/alerts/alerts/{alert_id}/history
// body. -o json prints the platform's whole answer.
type AlertFiringList struct {
	RawDocument `json:"-" yaml:"-"`
	Items       []AlertFiring    `json:"items" yaml:"items"`
	Stats       AlertFiringStats `json:"stats" yaml:"stats"`
	Pagination  Pagination       `json:"pagination" yaml:"pagination"`
}

// ListAlertFiringsOptions narrows an alert's history. Status is triggered,
// resolved or acknowledged; empty lists every firing.
type ListAlertFiringsOptions struct {
	Page     int
	PageSize int
	Status   string
}

// ListAlertFirings reads one page of an alert's firings, newest first.
func (c *Client) ListAlertFirings(alertID string, options ListAlertFiringsOptions) (*AlertFiringList, error) {
	query := neturl.Values{}
	if options.Page > 0 {
		query.Set("page", strconv.Itoa(options.Page))
	}
	if options.PageSize > 0 {
		query.Set("page_size", strconv.Itoa(options.PageSize))
	}
	if options.Status != "" {
		query.Set("status", options.Status)
	}
	endpoint := c.alertRuleURL(alertID) + "/history"
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	var list AlertFiringList
	if listError := c.sendJSON(http.MethodGet, endpoint, nil, &list); listError != nil {
		return nil, listError
	}
	return &list, nil
}

// AlertDeliveryActivity is what one route or one alert sent inside the
// summary's window. Only settled deliveries count. CountedSince is when the
// counts became complete; nil means the platform cannot yet say which route
// sent anything, and then a row with nothing counted is UNKNOWN, not
// "nothing sent". A row with a LastSentAt is known either way.
type AlertDeliveryActivity struct {
	LastSentAt     *string `json:"last_sent_at" yaml:"last_sent_at"`
	LastDeliveryAt *string `json:"last_delivery_at" yaml:"last_delivery_at"`
	LastOutcome    *string `json:"last_outcome" yaml:"last_outcome"`
	SentCount      int     `json:"sent_count" yaml:"sent_count"`
	FailedCount    int     `json:"failed_count" yaml:"failed_count"`
	CountedSince   *string `json:"counted_since" yaml:"counted_since"`
}

// AlertRouteDelivery is one notification route's activity.
type AlertRouteDelivery struct {
	RouteID               string `json:"route_id" yaml:"route_id"`
	AlertDeliveryActivity `yaml:",inline"`
}

// AlertRuleDelivery is one alert's activity: its own destinations and the
// firings a route delivered.
type AlertRuleDelivery struct {
	AlertID               string `json:"alert_id" yaml:"alert_id"`
	AlertDeliveryActivity `yaml:",inline"`
}

// AlertDeliverySummary is the GET /api/v1/org/alerts/delivery-summary
// body: every route and alert the caller can see, with zero counts when
// nothing was sent. A route or alert the summary does not list is not
// known.
type AlertDeliverySummary struct {
	RawDocument           `json:"-" yaml:"-"`
	WindowDays            int                  `json:"window_days" yaml:"window_days"`
	WindowStart           string               `json:"window_start" yaml:"window_start"`
	RouteAttributionSince *string              `json:"route_attribution_since" yaml:"route_attribution_since"`
	Routes                []AlertRouteDelivery `json:"routes" yaml:"routes"`
	Alerts                []AlertRuleDelivery  `json:"alerts" yaml:"alerts"`
}

// GetAlertDeliverySummary reads what each route and alert sent in the
// platform's counting window.
func (c *Client) GetAlertDeliverySummary() (*AlertDeliverySummary, error) {
	var summary AlertDeliverySummary
	if getError := c.sendJSON(http.MethodGet, c.BaseURL+alertDeliverySummaryPath, nil, &summary); getError != nil {
		return nil, getError
	}
	return &summary, nil
}
