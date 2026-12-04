package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

// securityDashboardMock answers the Security Dashboard reads and records what
// each command asked for, the project scope it set included.
type securityDashboardMock struct {
	scopes             []string
	history            *client.OrganisationSecurityHistory
	historyOptions     *client.SecurityDashboardOptions
	performance        *client.SecurityFixPerformance
	performanceOptions *client.SecurityDashboardOptions
	settings           *client.SecuritySettings
	settingsReads      int
	updates            []client.SecuritySettingsUpdate
}

func (m *securityDashboardMock) SetSecurityProjectScope(scope string) {
	m.scopes = append(m.scopes, scope)
}

func (m *securityDashboardMock) GetOrganisationSecurityHistory(options client.SecurityDashboardOptions) (*client.OrganisationSecurityHistory, error) {
	m.historyOptions = &options
	return m.history, nil
}

func (m *securityDashboardMock) GetSecurityFixPerformance(options client.SecurityDashboardOptions) (*client.SecurityFixPerformance, error) {
	m.performanceOptions = &options
	return m.performance, nil
}

func (m *securityDashboardMock) GetSecuritySettings() (*client.SecuritySettings, error) {
	m.settingsReads++
	return m.settings, nil
}

func (m *securityDashboardMock) UpdateSecuritySettings(update client.SecuritySettingsUpdate) (*client.SecuritySettings, error) {
	m.updates = append(m.updates, update)
	return &client.SecuritySettings{CriticalFixDays: update.CriticalFixDays, HighFixDays: update.HighFixDays}, nil
}

const securityDashboardClusterID = "0b8f2f5e-3c1a-4d2b-9e7f-1a2b3c4d5e6f"

func sampleOrganisationHistory() *client.OrganisationSecurityHistory {
	return &client.OrganisationSecurityHistory{Days: 30, ClustersInScope: 3, Items: []client.OrganisationSecurityHistoryDay{
		// Newest first on purpose: the table and the trend read oldest first.
		{Date: "2026-11-27", ClustersReporting: 3, Critical: 1, High: 2, Medium: 1, FixableCritical: 1, FixableHigh: 1, KnownExploited: intPointer(1), AcceptedRisk: 2},
		{Date: "2026-11-20", ClustersReporting: 2, Critical: 4, High: 4, Medium: 2, KnownExploited: nil},
	}}
}

func TestSecurityHistory_OrganisationReadsOldestFirstWithTheTrend(t *testing.T) {
	mock := &securityDashboardMock{history: sampleOrganisationHistory()}
	output, err := runSecurityCommand(t, mock, "security", "history", "--days", "30")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.historyOptions == nil || mock.historyOptions.Days != 30 || mock.historyOptions.ClusterID != "" {
		t.Fatalf("expected the organisation read over 30 days, got %+v", mock.historyOptions)
	}
	if strings.Index(output, "2026-11-20") > strings.Index(output, "2026-11-27") {
		t.Fatalf("days must read oldest first:\n%s", output)
	}
	for _, want := range []string{"2 of 3", "3 of 3", "not recorded", "2 of 30 days measured", "down 6", "from 2026-11-20 (10) to 2026-11-27 (4)"} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
}

func TestSecurityHistory_OrganisationWithNoMeasuredDaySaysUnknownNotClean(t *testing.T) {
	mock := &securityDashboardMock{history: &client.OrganisationSecurityHistory{Days: 90, ClustersInScope: 2, Items: []client.OrganisationSecurityHistoryDay{}}}
	output, err := runSecurityCommand(t, mock, "security", "history")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(output, "the trend is unknown, not clean") || strings.Contains(output, "DATE") {
		t.Fatalf("an unmeasured window must say so, never draw an empty table:\n%s", output)
	}
}

func TestSecurityHistory_OrganisationWithNoClusterInScopeSaysSo(t *testing.T) {
	mock := &securityDashboardMock{history: &client.OrganisationSecurityHistory{Days: 90, Items: []client.OrganisationSecurityHistoryDay{}}}
	output, err := runSecurityCommand(t, mock, "security", "history")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(output, "No cluster is in scope") || !strings.Contains(output, "--all-projects") {
		t.Fatalf("no cluster in scope must name the way out:\n%s", output)
	}
}

func TestSecurityHistory_OrganisationAllProjectsSetsTheScope(t *testing.T) {
	mock := &securityDashboardMock{history: sampleOrganisationHistory()}
	if _, err := runSecurityCommand(t, mock, "security", "history", "--all-projects", "-o", "json"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(mock.scopes) != 1 || mock.scopes[0] != client.CostProjectScopeAll {
		t.Fatalf("--all-projects sets the scope to all once, got %q", mock.scopes)
	}
}

func TestSecurityHistory_OrganisationJSONIsTheAPIDocument(t *testing.T) {
	mock := &securityDashboardMock{history: sampleOrganisationHistory()}
	output, err := runSecurityCommand(t, mock, "security", "history", "-o", "json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("output is not JSON: %v\n%s", decodeError, output)
	}
	items, _ := decoded["items"].([]any)
	if decoded["clusters_in_scope"] != float64(3) || len(items) != 2 {
		t.Fatalf("structured output must be the API document, got %v", decoded)
	}
	if second, _ := items[1].(map[string]any); second == nil || second["known_exploited"] != nil {
		t.Fatalf("a day without the count keeps known_exploited null, got %v", items[1])
	}
}

func TestSecurityDashboardReads_RefuseAWindowOutsideTheRange(t *testing.T) {
	for _, args := range [][]string{
		{"security", "history", "--days", "0"},
		{"security", "history", "--days", "366"},
		{"security", "fix-performance", "--days", "0"},
		{"security", "fix-performance", "--days", "400"},
	} {
		mock := &securityDashboardMock{history: sampleOrganisationHistory(), performance: &client.SecurityFixPerformance{}}
		_, err := runSecurityCommand(t, mock, args...)
		if err == nil || exitCodeFor(err) != exitUsage {
			t.Errorf("%v: expected a usage error, got %v", args, err)
		}
		if mock.historyOptions != nil || mock.performanceOptions != nil {
			t.Errorf("%v: a refused window must not reach the API", args)
		}
	}
}

func sampleFixPerformance() *client.SecurityFixPerformance {
	since := "2026-09-01"
	return &client.SecurityFixPerformance{
		Days:         90,
		HistorySince: &since,
		Deadlines:    client.SecurityFixDeadlines{CriticalDays: 30, HighDays: 90},
		Items: []client.SecurityFixPerformanceDay{
			{Date: "2026-11-10", FixedHigh: 2},
			{Date: "2026-11-02"},
			{Date: "2026-11-01", FoundCritical: 1},
		},
		Fixed: client.SecurityFixedIssuesBySeverity{
			Critical: client.SecurityFixedIssues{Count: 3, MedianDays: securityFloatPointer(4.5), WithinDeadline: 3},
			High:     client.SecurityFixedIssues{Count: 0},
		},
		Open: client.SecurityOpenIssuesBySeverity{
			Critical: client.SecurityOpenIssues{Count: 1, OldestDays: intPointer(12)},
			High:     client.SecurityOpenIssues{Count: 2, PastDeadline: 1, OldestDays: intPointer(120)},
		},
	}
}

func TestSecurityFixPerformance_ReadsTheDefaultWindowAndRendersBothSeverities(t *testing.T) {
	mock := &securityDashboardMock{performance: sampleFixPerformance()}
	output, err := runSecurityCommand(t, mock, "security", "fix-performance")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.performanceOptions == nil || mock.performanceOptions.Days != securityHistoryDefaultDays || mock.performanceOptions.ClusterID != "" {
		t.Fatalf("expected the organisation read over the default window, got %+v", mock.performanceOptions)
	}
	for _, want := range []string{"critical 30 days, high 90 days", "Issue history since 2026-09-01", "4.5", "3 of 3", "12 days", "120 days",
		"found 1 critical and 0 high", "fixed 0 critical and 2 high"} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "FOUND CRITICAL") {
		t.Fatalf("the day list is only drawn with --daily:\n%s", output)
	}
}

func TestSecurityFixPerformance_DailyListsOnlyActiveDaysOldestFirst(t *testing.T) {
	mock := &securityDashboardMock{performance: sampleFixPerformance()}
	output, err := runSecurityCommand(t, mock, "security", "fix-performance", "--daily")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(output, "FOUND CRITICAL") || strings.Contains(output, "2026-11-02") {
		t.Fatalf("--daily lists the days an issue was found or fixed, and only those:\n%s", output)
	}
	if strings.Index(output, "2026-11-01") > strings.Index(output, "2026-11-10") {
		t.Fatalf("days must read oldest first:\n%s", output)
	}
}

func TestSecurityFixPerformance_NoHistoryIsUnknownNotZero(t *testing.T) {
	mock := &securityDashboardMock{performance: &client.SecurityFixPerformance{Days: 90, ClustersPendingHistory: 2,
		Deadlines: client.SecurityFixDeadlines{CriticalDays: 30, HighDays: 90}}}
	output, err := runSecurityCommand(t, mock, "security", "fix-performance")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, want := range []string{"No issue history yet", "unknown, not zero", "2 clusters' issue history is still being built"} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "MEDIAN DAYS TO FIX") {
		t.Fatalf("without history there is no table of zeros:\n%s", output)
	}
}

func TestSecurityFixPerformance_ClusterNarrowsTheRead(t *testing.T) {
	mock := &securityDashboardMock{performance: sampleFixPerformance()}
	if _, err := runSecurityCommand(t, mock, "security", "fix-performance", "--cluster", securityDashboardClusterID, "--days", "30", "-o", "json"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.performanceOptions == nil || mock.performanceOptions.ClusterID != securityDashboardClusterID || mock.performanceOptions.Days != 30 {
		t.Fatalf("expected one cluster over 30 days, got %+v", mock.performanceOptions)
	}
}

func TestSecuritySettingsGet_SaysWhenTheDeadlinesAreTheDefaults(t *testing.T) {
	mock := &securityDashboardMock{settings: &client.SecuritySettings{CriticalFixDays: 30, HighFixDays: 90, IsDefault: true}}
	output, err := runSecurityCommand(t, mock, "security", "settings", "get")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(output, "critical issues 30 days · high issues 90 days") || !strings.Contains(output, "platform's defaults") {
		t.Fatalf("unexpected output:\n%s", output)
	}
}

func TestSecuritySettingsSet_KeepsTheDeadlineNotPassed(t *testing.T) {
	mock := &securityDashboardMock{settings: &client.SecuritySettings{CriticalFixDays: 30, HighFixDays: 60}}
	output, err := runSecurityCommand(t, mock, "security", "settings", "set", "--critical-fix-days", "14")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.settingsReads != 1 || len(mock.updates) != 1 || mock.updates[0] != (client.SecuritySettingsUpdate{CriticalFixDays: 14, HighFixDays: 60}) {
		t.Fatalf("expected one read and a PUT of 14 and the current 60, got reads=%d updates=%+v", mock.settingsReads, mock.updates)
	}
	if !strings.Contains(output, "Fix deadlines updated.") || !strings.Contains(output, "critical issues 14 days · high issues 60 days") {
		t.Fatalf("unexpected output:\n%s", output)
	}
}

func TestSecuritySettingsSet_BothDeadlinesNeedNoRead(t *testing.T) {
	mock := &securityDashboardMock{settings: &client.SecuritySettings{CriticalFixDays: 30, HighFixDays: 90}}
	if _, err := runSecurityCommand(t, mock, "security", "settings", "set", "--critical-fix-days", "7", "--high-fix-days", "45", "-o", "json"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mock.settingsReads != 0 || len(mock.updates) != 1 || mock.updates[0] != (client.SecuritySettingsUpdate{CriticalFixDays: 7, HighFixDays: 45}) {
		t.Fatalf("expected a PUT of 7 and 45 with no read, got reads=%d updates=%+v", mock.settingsReads, mock.updates)
	}
}

func TestSecuritySettingsSet_RefusesNothingToChangeAndValuesOutOfRange(t *testing.T) {
	for _, args := range [][]string{
		{"security", "settings", "set"},
		{"security", "settings", "set", "--critical-fix-days", "0"},
		{"security", "settings", "set", "--high-fix-days", "366"},
		{"security", "settings", "set", "--critical-fix-days", "14", "--high-fix-days", "-1"},
	} {
		mock := &securityDashboardMock{settings: &client.SecuritySettings{CriticalFixDays: 30, HighFixDays: 90}}
		_, err := runSecurityCommand(t, mock, args...)
		if err == nil || exitCodeFor(err) != exitUsage {
			t.Errorf("%v: expected a usage error, got %v", args, err)
		}
		if mock.settingsReads != 0 || len(mock.updates) != 0 {
			t.Errorf("%v: a refused change must not reach the API", args)
		}
	}
}
