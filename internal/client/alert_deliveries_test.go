package client

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestListOrgNotifications_SendsEveryFilterAndKeepsTheDocument(t *testing.T) {
	recorder, handler := recordAlertsRequest(t, http.StatusOK, map[string]interface{}{
		"items": []map[string]interface{}{{
			"id": "n-1", "cluster_id": "c-1", "cluster_name": "prod", "kind": "alert_trigger_fired",
			"severity": "critical", "title": "CPU high", "source_type": "alert", "source_id": "a-1",
			"state": "open", "recurrence_count": 3, "first_seen_at": "2026-11-30T10:00:00+00:00",
			"last_seen_at": "2026-11-30T11:00:00+00:00", "read_at": nil, "audience": "organisation",
			"data": map[string]interface{}{"alert_id": "a-1"},
		}},
		"total": 1, "page": 2, "page_size": 10, "total_pages": 1,
	})
	testClient := newTestClient(t, handler)
	since := time.Date(2026, 11, 29, 8, 30, 0, 0, time.FixedZone("CET", 3600))

	list, listError := testClient.ListOrgNotifications(ListOrgNotificationsOptions{
		Page: 2, PageSize: 10, Kinds: []string{"alert_trigger_fired", "pipeline_failed"},
		Severities: []string{"critical"}, States: []string{"open", ""}, UnreadOnly: true,
		Query: "cpu", Since: &since, View: "needs_you",
	})
	if listError != nil {
		t.Fatalf("ListOrgNotifications: %v", listError)
	}
	recorder.assert(t, http.MethodGet, "/api/v1/org/notifications")
	query, parseError := url.ParseQuery(recorder.query)
	if parseError != nil {
		t.Fatalf("query %q: %v", recorder.query, parseError)
	}
	for name, want := range map[string][]string{
		"page": {"2"}, "page_size": {"10"}, "kind": {"alert_trigger_fired", "pipeline_failed"},
		"severity": {"critical"}, "state": {"open"}, "unread_only": {"true"}, "q": {"cpu"},
		"since": {"2026-11-29T07:30:00Z"}, "view": {"needs_you"},
	} {
		if got := query[name]; strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("query %s = %v, want %v", name, got, want)
		}
	}
	if len(list.Items) != 1 || list.Items[0].SourceID == nil || *list.Items[0].SourceID != "a-1" || list.Items[0].RecurrenceCount != 3 {
		t.Fatalf("items = %+v", list.Items)
	}
	if !strings.Contains(string(list.RawJSON()), `"data"`) {
		t.Errorf("the raw document must keep members the struct does not declare, got %s", list.RawJSON())
	}
}

func TestListOrgNotifications_SendsNothingWithoutFilters(t *testing.T) {
	recorder, handler := recordAlertsRequest(t, http.StatusOK, map[string]interface{}{"items": []interface{}{}})
	testClient := newTestClient(t, handler)
	if _, listError := testClient.ListOrgNotifications(ListOrgNotificationsOptions{}); listError != nil {
		t.Fatalf("ListOrgNotifications: %v", listError)
	}
	if recorder.query != "" {
		t.Errorf("query = %q, want none", recorder.query)
	}
}

func TestListAlertFirings_ReadsTheAlertHistory(t *testing.T) {
	recorder, handler := recordAlertsRequest(t, http.StatusOK, map[string]interface{}{
		"items": []map[string]interface{}{{
			"id": "row-1", "alert_rule_id": "a-1", "status": "triggered",
			"triggered_at": "2026-11-30T10:00:00.000Z", "trigger_id": "t-1", "cluster_name": "prod",
			"notifications": []map[string]interface{}{{
				"id": "row-1", "webhook_name": "ops-slack", "status": "triggered",
				"created_at": "2026-11-30T10:00:00.000Z", "sent_at": "2026-11-30T10:00:02Z", "response_code": 200,
			}},
		}},
		"stats":      map[string]interface{}{"total_triggers": 4, "triggered_count": 1, "resolved_count": 3},
		"pagination": map[string]interface{}{"page": 1, "page_size": 20, "total_count": 4, "total_pages": 1},
	})
	testClient := newTestClient(t, handler)

	firings, listError := testClient.ListAlertFirings("a-1", ListAlertFiringsOptions{Page: 1, PageSize: 20, Status: "triggered"})
	if listError != nil {
		t.Fatalf("ListAlertFirings: %v", listError)
	}
	recorder.assert(t, http.MethodGet, "/api/v1/org/alerts/alerts/a-1/history")
	if recorder.query != "page=1&page_size=20&status=triggered" {
		t.Errorf("query = %q", recorder.query)
	}
	if len(firings.Items) != 1 || firings.Items[0].TriggerID == nil || *firings.Items[0].TriggerID != "t-1" {
		t.Fatalf("items = %+v", firings.Items)
	}
	delivery := firings.Items[0].Notifications[0]
	if delivery.ResponseCode == nil || *delivery.ResponseCode != 200 || delivery.SentAt == nil {
		t.Errorf("delivery = %+v", delivery)
	}
	if firings.Stats.ResolvedCount != 3 || firings.Pagination.TotalCount != 4 {
		t.Errorf("stats = %+v pagination = %+v", firings.Stats, firings.Pagination)
	}
}

func TestGetAlertDeliverySummary_KeepsNullCountingStarts(t *testing.T) {
	recorder, handler := recordAlertsRequest(t, http.StatusOK, map[string]interface{}{
		"window_days": 30, "window_start": "2026-11-01T00:00:00Z", "route_attribution_since": nil,
		"routes": []map[string]interface{}{{
			"route_id": "r-1", "last_sent_at": nil, "last_delivery_at": nil, "last_outcome": nil,
			"sent_count": 0, "failed_count": 0, "counted_since": nil,
		}},
		"alerts": []map[string]interface{}{{
			"alert_id": "a-1", "last_sent_at": "2026-11-30T10:00:00Z", "last_delivery_at": "2026-11-30T11:00:00Z",
			"last_outcome": "failed", "sent_count": 4, "failed_count": 1, "counted_since": "2026-11-01T00:00:00Z",
		}},
	})
	testClient := newTestClient(t, handler)

	summary, getError := testClient.GetAlertDeliverySummary()
	if getError != nil {
		t.Fatalf("GetAlertDeliverySummary: %v", getError)
	}
	recorder.assert(t, http.MethodGet, "/api/v1/org/alerts/delivery-summary")
	if summary.RouteAttributionSince != nil || len(summary.Routes) != 1 || summary.Routes[0].CountedSince != nil {
		t.Errorf("a null counting start must decode to nil: %+v", summary)
	}
	alert := summary.Alerts[0]
	if alert.AlertID != "a-1" || alert.SentCount != 4 || alert.FailedCount != 1 || alert.LastOutcome == nil || *alert.LastOutcome != "failed" {
		t.Errorf("alert = %+v", alert)
	}
	encoded, marshalError := json.Marshal(alert)
	if marshalError != nil {
		t.Fatal(marshalError)
	}
	if !strings.Contains(string(encoded), `"sent_count":4`) || strings.Contains(string(encoded), "AlertDeliveryActivity") {
		t.Errorf("the activity must flatten into the row, got %s", encoded)
	}
}

func TestAlertDestination_DecodesHealthAndToleratesItsAbsence(t *testing.T) {
	var withHealth AlertDestination
	if decodeError := json.Unmarshal([]byte(`{"id":"d-1","name":"ops","health":{"state":"failing",
		"reason":"the last 3 deliveries failed","last_failure_at":"2026-11-30T10:00:00Z","judged_at":"2026-11-30T10:05:00Z"}}`),
		&withHealth); decodeError != nil {
		t.Fatal(decodeError)
	}
	if withHealth.Health == nil || withHealth.Health.State != AlertDestinationFailing || withHealth.Health.Reason == nil {
		t.Errorf("health = %+v", withHealth.Health)
	}
	var withoutHealth AlertDestination
	if decodeError := json.Unmarshal([]byte(`{"id":"d-2","name":"old"}`), &withoutHealth); decodeError != nil {
		t.Fatal(decodeError)
	}
	if withoutHealth.Health != nil {
		t.Errorf("a platform without health must decode to nil, got %+v", withoutHealth.Health)
	}
}
