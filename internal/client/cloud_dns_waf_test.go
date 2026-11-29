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
