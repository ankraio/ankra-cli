package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStaffFeatureFlagWritesCarryTheReasonAndTheStaffSession(t *testing.T) {
	server, recorded := newStaffRecoveryServer(t, http.StatusOK,
		`{"assignment":{"organisation_id":"org-1","organisation_name":"Datum","flag_key":"quota","enabled":true,"updated_at":"2026-12-08T10:00:00+00:00"},"success":true}`)
	staffClient := NewStaffSessionClient(server.URL, "staff-session")

	assignment, setError := staffClient.SetFeatureFlagAssignment(context.Background(), "org-1", "quota", true, "trial agreed")
	if setError != nil {
		t.Fatalf("set: %v", setError)
	}
	if assignment.Assignment.FlagKey != "quota" || !assignment.Assignment.Enabled ||
		assignment.Assignment.OrganisationName == nil || *assignment.Assignment.OrganisationName != "Datum" {
		t.Fatalf("assignment = %+v", assignment)
	}
	cleared, clearError := staffClient.ClearFeatureFlagAssignment(context.Background(), "org-1", "quota", "trial over")
	if clearError != nil || !cleared.Success {
		t.Fatalf("clear = %+v, %v", cleared, clearError)
	}

	if len(*recorded) != 2 {
		t.Fatalf("requests = %+v", *recorded)
	}
	setRequest, clearRequest := (*recorded)[0], (*recorded)[1]
	if setRequest.method != http.MethodPost || setRequest.path != "/admin/api/feature-flags/assignments" ||
		setRequest.body["organisation_id"] != "org-1" || setRequest.body["flag_key"] != "quota" ||
		setRequest.body["enabled"] != true || setRequest.body["reason"] != "trial agreed" {
		t.Fatalf("set request = %+v", setRequest)
	}
	if clearRequest.method != http.MethodDelete || clearRequest.path != "/admin/api/feature-flags/assignments/org-1/quota" ||
		clearRequest.body["reason"] != "trial over" {
		t.Fatalf("clear request = %+v", clearRequest)
	}
	for _, request := range *recorded {
		if request.authorization != "" || request.session != "staff-session" ||
			request.csrfHeader == "" || request.csrfHeader != request.csrfCookie {
			t.Fatalf("credentials = %+v", request)
		}
	}
}

func TestListFeatureFlagAssignmentsSendsOnlyTheFiltersGiven(t *testing.T) {
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		queries = append(queries, request.URL.Path+"?"+request.URL.RawQuery)
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"items":[]}`))
	}))
	t.Cleanup(server.Close)
	staffClient := NewStaffSessionClient(server.URL, "staff-session")

	if _, listError := staffClient.ListFeatureFlagAssignments(context.Background(), "", ""); listError != nil {
		t.Fatalf("list: %v", listError)
	}
	if _, listError := staffClient.ListFeatureFlagAssignments(context.Background(), "org-1", "quota"); listError != nil {
		t.Fatalf("filtered list: %v", listError)
	}
	if _, registryError := staffClient.ListFeatureFlags(context.Background()); registryError != nil {
		t.Fatalf("registry: %v", registryError)
	}
	want := []string{
		"/admin/api/feature-flags/assignments?",
		"/admin/api/feature-flags/assignments?flag_key=quota&organisation_id=org-1",
		"/admin/api/feature-flags?",
	}
	if len(queries) != len(want) {
		t.Fatalf("queries = %v", queries)
	}
	for index := range want {
		if queries[index] != want[index] {
			t.Fatalf("query %d = %q, want %q", index, queries[index], want[index])
		}
	}
}
