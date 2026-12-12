package client

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

func TestGetAnkraCloudAccountQuotasReadsTheOrganisationAccount(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/clusters/ankracloud/quotas" ||
			request.URL.Query().Has("credential_id") || request.URL.Query().Get("measurement_version") != "1" {
			t.Errorf("request = %s %s?%s, want GET the account quotas with no credential, measurement version 1",
				request.Method, request.URL.Path, request.URL.RawQuery)
		}
		jsonResponse(t, responseWriter, http.StatusOK, map[string]any{
			"provider": "ankracloud", "limits_exposed": true,
			"increase": map[string]any{"mechanism": "provider_support", "instructions": "ankra cluster managed quota request"},
			"dimensions": []map[string]any{
				{"dimension": "vcpus", "scope": "account", "unit": "count", "used": 8, "limit": 12, "remaining": 4, "exhausted": false, "provider_quota_name": "cores"},
			},
			"pressured": []map[string]any{},
		})
	})
	report, readError := testClient.GetAnkraCloudAccountQuotas("")
	if readError != nil {
		t.Fatalf("account quotas: %v", readError)
	}
	if len(report.Dimensions) != 1 || report.Dimensions[0].ProviderQuotaName != "cores" || *report.Dimensions[0].Limit != 12 {
		t.Fatalf("report = %+v", report)
	}
}

func TestListAnkraCloudQuotaRequestsNamesTheCredentialAndLimit(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/v1/clusters/ankracloud/quota-requests" ||
			request.URL.Query().Get("credential_id") != "credential-1" || request.URL.Query().Get("limit") != "5" {
			t.Errorf("request = %s?%s", request.URL.Path, request.URL.RawQuery)
		}
		jsonResponse(t, responseWriter, http.StatusOK, map[string]any{
			"items":       []map[string]any{{"id": "request-1", "state": "approved", "limits": map[string]int{"cores": 16}, "reason": "more", "staff_reason": "ok"}},
			"next_cursor": nil,
		})
	})
	page, listError := testClient.ListAnkraCloudQuotaRequests("credential-1", 5)
	if listError != nil {
		t.Fatalf("list: %v", listError)
	}
	if len(page.Items) != 1 || page.Items[0].State != "approved" || page.Items[0].Limits["cores"] != 16 || page.NextCursor != nil {
		t.Fatalf("page = %+v", page)
	}
}

func TestCreateAnkraCloudQuotaRequestPostsTheLimitsAndReason(t *testing.T) {
	var sent map[string]any
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/v1/clusters/ankracloud/quota-requests" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
		}
		if decodeError := json.NewDecoder(request.Body).Decode(&sent); decodeError != nil {
			t.Errorf("body: %v", decodeError)
		}
		jsonResponse(t, responseWriter, http.StatusCreated, map[string]any{
			"request": map[string]any{"id": "request-2", "state": "pending", "limits": map[string]int{"cores": 16}, "reason": "cluster"},
		})
	})
	created, createError := testClient.CreateAnkraCloudQuotaRequestForAccount(CreateAnkraCloudQuotaRequest{
		Limits: map[string]int{"cores": 16}, Reason: "cluster",
	})
	if createError != nil {
		t.Fatalf("create: %v", createError)
	}
	if created.ID != "request-2" || created.State != AnkraCloudQuotaRequestStatePending {
		t.Fatalf("created = %+v", created)
	}
	if _, namesCredential := sent["credential_id"]; namesCredential || sent["reason"] != "cluster" {
		t.Fatalf("body = %v, want the reason and no credential_id for the built-in credential", sent)
	}
}

func TestCreateAnkraCloudQuotaRequestSurfacesTheConflict(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		jsonResponse(t, responseWriter, http.StatusConflict, map[string]any{"detail": "The account already has a pending quota request"})
	})
	_, createError := testClient.CreateAnkraCloudQuotaRequestForAccount(CreateAnkraCloudQuotaRequest{Limits: map[string]int{"cores": 16}, Reason: "x"})
	var unexpected *UnexpectedResponseError
	if !errors.As(createError, &unexpected) || unexpected.StatusCode != http.StatusConflict || unexpected.Detail == "" {
		t.Fatalf("error = %v, want the 409 with its detail", createError)
	}
}

func TestWithdrawAnkraCloudQuotaRequestDeletesTheEscapedRequest(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodDelete || request.URL.EscapedPath() != "/api/v1/clusters/ankracloud/quota-requests/request%2F1" ||
			request.URL.Query().Get("credential_id") != "credential-1" {
			t.Errorf("request = %s %s?%s", request.Method, request.URL.EscapedPath(), request.URL.RawQuery)
		}
		jsonResponse(t, responseWriter, http.StatusOK, map[string]any{
			"request": map[string]any{"id": "request/1", "state": "withdrawn", "limits": map[string]int{"cores": 16}, "reason": "x"},
		})
	})
	withdrawn, withdrawError := testClient.WithdrawAnkraCloudQuotaRequest("credential-1", "request/1")
	if withdrawError != nil {
		t.Fatalf("withdraw: %v", withdrawError)
	}
	if withdrawn.State != AnkraCloudQuotaRequestStateWithdrawn {
		t.Fatalf("withdrawn = %+v", withdrawn)
	}
}
