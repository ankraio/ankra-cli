package client

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

func TestChangeOrganisationPlanPostsThePlanAndReasonWithTheStaffSession(t *testing.T) {
	server, recorded := newStaffRecoveryServer(t, http.StatusOK, `{"status":"ok","message":"Plan changed to free"}`)
	staffClient := NewStaffSessionClient(server.URL, "staff-session")

	change, changeError := staffClient.ChangeOrganisationPlan(context.Background(), "org-1", "free", "monthly", "card-free cluster create")
	if changeError != nil {
		t.Fatalf("change: %v", changeError)
	}
	if change.Status != "ok" || change.Message != "Plan changed to free" || len(change.RawJSON()) == 0 {
		t.Fatalf("change = %+v", change)
	}
	if len(*recorded) != 1 {
		t.Fatalf("requests = %+v", *recorded)
	}
	request := (*recorded)[0]
	if request.method != http.MethodPost || request.path != "/admin/api/billing/orgs/org-1/plan" {
		t.Fatalf("request = %s %s", request.method, request.path)
	}
	if request.authorization != "" || request.session != "staff-session" ||
		request.csrfHeader == "" || request.csrfHeader != request.csrfCookie {
		t.Fatalf("credentials = %+v", request)
	}
	if request.body["plan_name"] != "free" || request.body["billing_cycle"] != "monthly" ||
		request.body["reason"] != "card-free cluster create" {
		t.Fatalf("body = %+v", request.body)
	}
}

func TestChangeOrganisationPlanReturnsThePlatformRefusal(t *testing.T) {
	server, _ := newStaffRecoveryServer(t, http.StatusForbidden, `{"detail":"Access denied: staff only"}`)
	staffClient := NewStaffSessionClient(server.URL, "customer-session")

	_, changeError := staffClient.ChangeOrganisationPlan(context.Background(), "org-1", "free", "monthly", "x")
	var unexpected *UnexpectedResponseError
	if !errors.As(changeError, &unexpected) || unexpected.StatusCode != http.StatusForbidden ||
		unexpected.Detail != "Access denied: staff only" {
		t.Fatalf("error = %v", changeError)
	}
}
