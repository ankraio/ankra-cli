package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWAFClientUsesTheZoneNameRoutesAndTypesRefusals(t *testing.T) {
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls = append(calls, request.Method+" "+request.URL.EscapedPath()+"?"+request.URL.RawQuery)
		if request.Header.Get("Authorization") != "Bearer token" {
			t.Errorf("%s without the bearer token", request.URL.Path)
		}
		writer.Header().Set("Content-Type", "application/json")
		switch {
		case request.URL.Path == "/api/v1/org/dns/zones/missing.ankra.cc/waf":
			writer.WriteHeader(http.StatusNotFound)
			_, _ = writer.Write([]byte(`{"detail":"DNS zone not found."}`))
		case request.Method == http.MethodPost:
			writer.WriteHeader(http.StatusBadRequest)
			_, _ = writer.Write([]byte(`{"detail":"invalid_waf_rule_action","reason":"invalid_waf_rule_action"}`))
		case request.Method == http.MethodDelete && request.URL.Path == "/api/v1/org/dns/zones/prod.acme.ankra.cc/waf/rules/rule-1":
			writer.WriteHeader(http.StatusNoContent)
		case request.URL.Path == "/api/v1/org/dns/zones/empty.ankra.cc/waf/rules":
			_, _ = writer.Write([]byte(`{}`))
		case request.URL.Path == "/api/v1/org/dns/zones/empty.ankra.cc/waf":
			writer.WriteHeader(http.StatusNoContent)
		case request.URL.Path == "/api/v1/org/dns/zones/prod.acme.ankra.cc/waf/events":
			_, _ = writer.Write([]byte(`{"events":[],"next_cursor":null}`))
		default:
			_, _ = writer.Write([]byte(`{"waf_settings":{"zone_name":"prod.acme.ankra.cc","waf":{"mode":"block","sensitivity":"standard"},"inherits":false,` +
				`"effective":{"mode":"block","sensitivity":"standard","source":"zone","source_zone":"prod.acme.ankra.cc"},"hostnames":[]}}`))
		}
	}))
	defer server.Close()
	apiClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}
	ctx := context.Background()
	settings, readError := apiClient.GetZoneWAF(ctx, "prod.acme.ankra.cc")
	if readError != nil || settings.ZoneName != "prod.acme.ankra.cc" || settings.Hostnames == nil {
		t.Fatalf("settings = %+v, %v", settings, readError)
	}
	if _, missingError := apiClient.GetZoneWAF(ctx, "missing.ankra.cc"); !errors.Is(missingError, ErrWAFNotFound) {
		t.Fatalf("missing zone = %v", missingError)
	}
	var refusal *WAFRefusalError
	if _, createError := apiClient.CreateZoneWAFRule(ctx, "prod.acme.ankra.cc", WAFRuleInput{Action: "redirect"}); !errors.As(createError, &refusal) || refusal.Reason != "invalid_waf_rule_action" {
		t.Fatalf("refusal = %v", createError)
	}
	if _, setError := apiClient.SetHostnameWAF(ctx, "prod.acme.ankra.cc", "a/../b", WAFPolicy{Mode: "off", Sensitivity: "standard"}); setError != nil {
		t.Fatal(setError)
	}
	if deleteError := apiClient.DeleteZoneWAFRule(ctx, "prod.acme.ankra.cc", "rule-1"); deleteError != nil {
		t.Fatal(deleteError)
	}
	page, eventsError := apiClient.ListZoneWAFEvents(ctx, "prod.acme.ankra.cc", WAFEventQuery{Hostname: "sparql.prod.acme.ankra.cc", Limit: 20})
	if eventsError != nil || page.Events == nil {
		t.Fatalf("events = %+v, %v", page, eventsError)
	}
	if _, emptyError := apiClient.ListZoneWAFRules(ctx, "empty.ankra.cc"); emptyError == nil {
		t.Fatal("a 200 without rules must not read as zero rules")
	}
	if _, noContentError := apiClient.InheritZoneWAF(ctx, "empty.ankra.cc"); noContentError == nil {
		t.Fatal("a 204 where settings were expected must not read as empty settings")
	}
	calls = calls[:len(calls)-2]
	want := []string{
		"GET /api/v1/org/dns/zones/prod.acme.ankra.cc/waf?",
		"GET /api/v1/org/dns/zones/missing.ankra.cc/waf?",
		"POST /api/v1/org/dns/zones/prod.acme.ankra.cc/waf/rules?",
		"PUT /api/v1/org/dns/zones/prod.acme.ankra.cc/waf/hostnames/a%2F..%2Fb?",
		"DELETE /api/v1/org/dns/zones/prod.acme.ankra.cc/waf/rules/rule-1?",
		"GET /api/v1/org/dns/zones/prod.acme.ankra.cc/waf/events?hostname=sparql.prod.acme.ankra.cc&limit=20",
	}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v", calls)
	}
	for index := range want {
		if calls[index] != want[index] {
			t.Errorf("call %d = %s, want %s", index, calls[index], want[index])
		}
	}
}

func TestWAFHistoryReadsThePageWithAbsentStatesAndRefusesAMissingList(t *testing.T) {
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls = append(calls, request.Method+" "+request.URL.EscapedPath()+"?"+request.URL.RawQuery)
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/api/v1/org/dns/zones/off.ankra.cc/waf/history":
			writer.WriteHeader(http.StatusNotFound)
			_, _ = writer.Write([]byte(`{"detail":"Not Found"}`))
		case "/api/v1/org/dns/zones/empty.ankra.cc/waf/history":
			_, _ = writer.Write([]byte(`{"next_cursor":null}`))
		default:
			_, _ = writer.Write([]byte(`{"entries":[` +
				`{"id":"e1","occurred_at":"2026-12-01T10:00:00Z","action":"rule_added","hostname":"sparql.prod.acme.ankra.cc",` +
				`"rule":{"id":"r1","summary":"skip_rules /sparql"},"before":null,` +
				`"after":{"action":"skip_rules","hostname":"sparql.prod.acme.ankra.cc","description":"SPARQL","path_prefix":"/sparql","methods":["POST"],"sources":[],"rule_ids":[942151],"enabled":true},` +
				`"actor":{"kind":"platform_user","name":"Jane Doe","email":"jane@acme.test"},"detail":"rule added"},` +
				`{"id":"e2","occurred_at":"2026-12-01T09:00:00Z","action":"zone_set","hostname":null,"rule":null,` +
				`"before":{"mode":"block","sensitivity":"standard"},"after":{"mode":"monitor","sensitivity":"standard"},` +
				`"actor":{"kind":"ankra","name":null,"email":null},"detail":"zone set"}` +
				`],"next_cursor":"c2"}`))
		}
	}))
	defer server.Close()
	apiClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}
	ctx := context.Background()
	page, listError := apiClient.ListZoneWAFHistory(ctx, "prod.acme.ankra.cc", WAFHistoryQuery{Cursor: "c1", Limit: 20})
	if listError != nil || len(page.Entries) != 2 || page.NextCursor == nil || *page.NextCursor != "c2" {
		t.Fatalf("page = %+v, %v", page, listError)
	}
	added, zoneSet := page.Entries[0], page.Entries[1]
	if added.Before != nil || added.After == nil || added.After.Action != "skip_rules" || added.After.Enabled == nil || !*added.After.Enabled ||
		added.Rule == nil || added.Rule.ID != "r1" || added.Actor.Name == nil || *added.Actor.Name != "Jane Doe" {
		t.Fatalf("rule entry = %+v", added)
	}
	if zoneSet.Hostname != nil || zoneSet.Rule != nil || zoneSet.Before.Mode != "block" || zoneSet.After.Mode != "monitor" || zoneSet.Actor.Kind != "ankra" || zoneSet.Actor.Email != nil {
		t.Fatalf("zone entry = %+v", zoneSet)
	}
	if _, offError := apiClient.ListZoneWAFHistory(ctx, "off.ankra.cc", WAFHistoryQuery{}); !errors.Is(offError, ErrWAFNotFound) {
		t.Fatalf("flag off = %v", offError)
	}
	if _, emptyError := apiClient.ListZoneWAFHistory(ctx, "empty.ankra.cc", WAFHistoryQuery{}); emptyError == nil {
		t.Fatal("a 200 without entries must not read as no changes")
	}
	want := []string{
		"GET /api/v1/org/dns/zones/prod.acme.ankra.cc/waf/history?cursor=c1&limit=20",
		"GET /api/v1/org/dns/zones/off.ankra.cc/waf/history?",
		"GET /api/v1/org/dns/zones/empty.ankra.cc/waf/history?",
	}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v", calls)
	}
	for index := range want {
		if calls[index] != want[index] {
			t.Errorf("call %d = %s, want %s", index, calls[index], want[index])
		}
	}
}

func TestProjectWAFClientUsesTheProjectRoutes(t *testing.T) {
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls = append(calls, request.Method+" "+request.URL.EscapedPath())
		if request.Header.Get("Authorization") != "Bearer token" {
			t.Errorf("%s without the bearer token", request.URL.Path)
		}
		writer.Header().Set("Content-Type", "application/json")
		rule := `{"id":"rule-1","zone_id":null,"set_at_zone":null,"project_id":"p-1","hostname":null,"description":"","action":"block",` +
			`"path_prefix":"/wp-admin","methods":[],"sources":[],"rule_ids":[],"enabled":true,"created_at":"2026-11-30T12:00:00Z","updated_at":"2026-11-30T12:00:00Z"}`
		switch {
		case request.URL.Path == "/api/v1/org/projects/gone/waf":
			writer.WriteHeader(http.StatusNotFound)
			_, _ = writer.Write([]byte(`{"detail":"Project not found"}`))
		case request.Method == http.MethodDelete && request.URL.Path == "/api/v1/org/projects/payments/waf/rules/rule-1":
			writer.WriteHeader(http.StatusNoContent)
		case request.URL.Path == "/api/v1/org/projects/payments/waf/rules" && request.Method == http.MethodGet:
			_, _ = writer.Write([]byte(`{"rules":[` + rule + `]}`))
		case request.URL.Path == "/api/v1/org/projects/payments/waf/rules" || request.URL.Path == "/api/v1/org/projects/payments/waf/rules/rule-1":
			_, _ = writer.Write([]byte(`{"rule":` + rule + `}`))
		case request.Method == http.MethodPut:
			_, _ = writer.Write([]byte(`{"waf_settings":{"project_id":"p-1","waf":{"mode":"monitor","sensitivity":"strict"},"inherits":false,"updated_at":"2026-11-30T12:00:00Z"}}`))
		default:
			_, _ = writer.Write([]byte(`{"waf_settings":{"project_id":"p-1","waf":null,"inherits":true,"updated_at":null}}`))
		}
	}))
	defer server.Close()
	apiClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}
	ctx := context.Background()
	settings, readError := apiClient.GetProjectWAF(ctx, "payments")
	if readError != nil || !settings.Inherits || settings.WAF != nil || settings.UpdatedAt != nil {
		t.Fatalf("settings = %+v, %v", settings, readError)
	}
	if _, missingError := apiClient.GetProjectWAF(ctx, "gone"); !errors.Is(missingError, ErrWAFNotFound) {
		t.Fatalf("missing project = %v", missingError)
	}
	set, setError := apiClient.SetProjectWAF(ctx, "payments", WAFPolicy{Mode: "monitor", Sensitivity: "strict"})
	if setError != nil || set.WAF == nil || set.WAF.Mode != "monitor" || set.Inherits {
		t.Fatalf("set = %+v, %v", set, setError)
	}
	if _, inheritError := apiClient.InheritProjectWAF(ctx, "payments"); inheritError != nil {
		t.Fatal(inheritError)
	}
	rules, listError := apiClient.ListProjectWAFRules(ctx, "payments")
	if listError != nil || len(rules.Rules) != 1 || rules.Rules[0].ProjectID == nil || *rules.Rules[0].ProjectID != "p-1" {
		t.Fatalf("rules = %+v, %v", rules, listError)
	}
	if _, createError := apiClient.CreateProjectWAFRule(ctx, "payments", WAFRuleInput{Action: "block", PathPrefix: "/wp-admin"}); createError != nil {
		t.Fatal(createError)
	}
	if _, updateError := apiClient.UpdateProjectWAFRule(ctx, "payments", "rule-1", WAFRuleInput{Action: "block", PathPrefix: "/wp-admin"}); updateError != nil {
		t.Fatal(updateError)
	}
	if deleteError := apiClient.DeleteProjectWAFRule(ctx, "payments", "rule-1"); deleteError != nil {
		t.Fatal(deleteError)
	}
	want := []string{
		"GET /api/v1/org/projects/payments/waf",
		"GET /api/v1/org/projects/gone/waf",
		"PUT /api/v1/org/projects/payments/waf",
		"DELETE /api/v1/org/projects/payments/waf",
		"GET /api/v1/org/projects/payments/waf/rules",
		"POST /api/v1/org/projects/payments/waf/rules",
		"PUT /api/v1/org/projects/payments/waf/rules/rule-1",
		"DELETE /api/v1/org/projects/payments/waf/rules/rule-1",
	}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v", calls)
	}
	for index := range want {
		if calls[index] != want[index] {
			t.Errorf("call %d = %s, want %s", index, calls[index], want[index])
		}
	}
}
