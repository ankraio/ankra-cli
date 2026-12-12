package client

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetOrganisationSecurityHistorySendsWindowClusterAndScope(t *testing.T) {
	var captured http.Request
	_, apiClient := newSecurityTestServer(t, `{"days": 30, "clusters_in_scope": 2, "items": [
        {"date": "2026-11-27", "clusters_reporting": 2, "critical": 1, "high": 2, "medium": 3, "low": 4, "unknown": 0,
         "fixable_critical": 1, "fixable_high": 1, "known_exploited": null, "accepted_risk": 5}
    ]}`, &captured)
	apiClient.SetSecurityProjectScope(CostProjectScopeAll)
	history, err := apiClient.GetOrganisationSecurityHistory(SecurityDashboardOptions{Days: 30, ClusterID: " 0b8f2f5e-3c1a-4d2b-9e7f-1a2b3c4d5e6f "})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if captured.URL.Path != "/api/v1/org/security/history" {
		t.Fatalf("path = %q", captured.URL.Path)
	}
	query := captured.URL.Query()
	if query.Get("days") != "30" || query.Get("cluster_id") != "0b8f2f5e-3c1a-4d2b-9e7f-1a2b3c4d5e6f" || query.Get("project_id") != "all" {
		t.Fatalf("query = %v", query)
	}
	if history.ClustersInScope != 2 || len(history.Items) != 1 || history.Items[0].KnownExploited != nil || history.Items[0].Actionable() != 10 {
		t.Fatalf("history = %+v", history)
	}
}

func TestGetOrganisationSecurityHistoryNormalisesAnEmptyList(t *testing.T) {
	var captured http.Request
	_, apiClient := newSecurityTestServer(t, `{"days": 90, "clusters_in_scope": 0, "items": null}`, &captured)
	history, err := apiClient.GetOrganisationSecurityHistory(SecurityDashboardOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if captured.URL.RawQuery != "" {
		t.Fatalf("an unset window and cluster send no query, got %q", captured.URL.RawQuery)
	}
	if history.Items == nil {
		t.Fatal("items must be an empty list, never null")
	}
}

func TestGetSecurityFixPerformanceDecodesTheSummaries(t *testing.T) {
	var captured http.Request
	_, apiClient := newSecurityTestServer(t, `{"days": 90, "history_since": "2026-09-01", "clusters_pending_history": 1,
        "deadlines": {"critical_days": 30, "high_days": 90},
        "items": [{"date": "2026-11-01", "found_critical": 1, "found_high": 0, "fixed_critical": 0, "fixed_high": 2}],
        "fixed": {"critical": {"count": 3, "median_days": 4.5, "within_deadline": 3}, "high": {"count": 0, "median_days": null, "within_deadline": 0}},
        "open": {"critical": {"count": 1, "past_deadline": 0, "oldest_days": 12}, "high": {"count": 0, "past_deadline": 0, "oldest_days": null}}}`, &captured)
	performance, err := apiClient.GetSecurityFixPerformance(SecurityDashboardOptions{Days: 90})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if captured.URL.Path != "/api/v1/org/security/fix-performance" || captured.URL.Query().Get("days") != "90" {
		t.Fatalf("url = %v", captured.URL)
	}
	if captured.URL.Query().Has("project_id") {
		t.Fatalf("no scope was set, so none is sent: %v", captured.URL)
	}
	if performance.HistorySince == nil || *performance.HistorySince != "2026-09-01" || performance.ClustersPendingHistory != 1 {
		t.Fatalf("performance = %+v", performance)
	}
	if performance.Fixed.Critical.MedianDays == nil || *performance.Fixed.Critical.MedianDays != 4.5 || performance.Fixed.High.MedianDays != nil {
		t.Fatalf("fixed = %+v", performance.Fixed)
	}
	if performance.Open.Critical.OldestDays == nil || *performance.Open.Critical.OldestDays != 12 || performance.Open.High.OldestDays != nil {
		t.Fatalf("open = %+v", performance.Open)
	}
}

func TestGetSecuritySettingsSendsNoProjectScope(t *testing.T) {
	var captured http.Request
	_, apiClient := newSecurityTestServer(t, `{"critical_fix_days": 30, "high_fix_days": 90, "is_default": true, "updated_at": null}`, &captured)
	apiClient.SetSecurityProjectScope(CostProjectScopeAll)
	settings, err := apiClient.GetSecuritySettings()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if captured.URL.Path != "/api/v1/org/security/settings" || captured.URL.RawQuery != "" {
		t.Fatalf("url = %v", captured.URL)
	}
	if !settings.IsDefault || settings.CriticalFixDays != 30 || settings.UpdatedAt != nil {
		t.Fatalf("settings = %+v", settings)
	}
}

func TestUpdateSecuritySettingsPutsBothDeadlines(t *testing.T) {
	var method, path string
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		method, path = request.Method, request.URL.Path
		raw, _ := io.ReadAll(request.Body)
		_ = json.Unmarshal(raw, &body)
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"critical_fix_days": 14, "high_fix_days": 60, "is_default": false, "updated_at": "2026-11-28T15:00:00Z"}`))
	}))
	t.Cleanup(server.Close)
	settings, err := New("test-token", server.URL).UpdateSecuritySettings(SecuritySettingsUpdate{CriticalFixDays: 14, HighFixDays: 60})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if method != http.MethodPut || path != "/api/v1/org/security/settings" {
		t.Fatalf("request = %s %s", method, path)
	}
	if body["critical_fix_days"] != float64(14) || body["high_fix_days"] != float64(60) || len(body) != 2 {
		t.Fatalf("body = %v", body)
	}
	if settings.IsDefault || settings.UpdatedAt == nil {
		t.Fatalf("settings = %+v", settings)
	}
}
