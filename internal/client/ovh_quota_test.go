package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestGetOvhQuotaTiersReadsTheRegionsTiers(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/credentials/ovh/credential-1/quotas/tiers" ||
			request.URL.Query().Get("region") != "DE1" {
			t.Errorf("request = %s %s?%s, want GET the credential's tiers in DE1",
				request.Method, request.URL.Path, request.URL.RawQuery)
		}
		jsonResponse(t, responseWriter, http.StatusOK, map[string]any{
			"provider": "ovh", "region": "DE1",
			"current": []map[string]any{{"dimension": "vcpus", "unit": "count", "limit": 64},
				{"dimension": "networks", "unit": "count", "limit": nil}},
			"tiers": []map[string]any{{"name": "quota-128", "is_current": false, "lowers": []string{},
				"limits": []map[string]any{{"dimension": "vcpus", "unit": "count", "limit": 128}}}},
			"cost_implication": "OVHcloud bills a manual quota increase immediately",
		})
	})
	report, readError := testClient.GetOvhQuotaTiers("credential-1", "DE1")
	if readError != nil {
		t.Fatalf("tiers: %v", readError)
	}
	if report.Region != "DE1" || len(report.Tiers) != 1 || report.Tiers[0].Name != "quota-128" {
		t.Fatalf("report = %+v", report)
	}
	if report.Current[1].Limit != nil {
		t.Fatalf("a limit OVHcloud did not report must stay unknown, not 0: %+v", report.Current[1])
	}
	if !strings.Contains(string(report.RawJSON()), `"cost_implication"`) {
		t.Fatalf("the report must keep the platform's document for -o json, got %s", report.RawJSON())
	}
}

func TestRequestOvhQuotaIncreasePostsTheRequest(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/v1/credentials/ovh/credential-1/quotas/increase" {
			t.Errorf("request = %s %s, want POST the credential's increase", request.Method, request.URL.Path)
		}
		body, _ := io.ReadAll(request.Body)
		var sent map[string]any
		if decodeError := json.Unmarshal(body, &sent); decodeError != nil {
			t.Errorf("body %s: %v", body, decodeError)
		}
		if sent["dimension"] != "vcpus" || sent["new_limit"] != 128.0 || sent["location"] != "DE1" || sent["reason"] != "CI" {
			t.Errorf("body = %s", body)
		}
		jsonResponse(t, responseWriter, http.StatusOK, map[string]any{
			"provider": "ovh", "status": "applied", "submitted": true, "dimension": "vcpus", "location": "DE1",
			"previous_limit": 64, "requested_limit": 128, "new_limit": 128, "provider_tier": "quota-128",
			"provider_request_id": "op-1", "provider_state": "completed",
			"tier_changes": []map[string]any{{"dimension": "vcpus", "unit": "count", "previous": 64, "new": 128}},
			"detail":       "OVHcloud switched DE1 to quota tier quota-128.",
		})
	})
	outcome, requestError := testClient.RequestOvhQuotaIncrease(context.Background(), "credential-1",
		QuotaIncreaseRequest{Dimension: "vcpus", NewLimit: 128, Location: "DE1", Reason: "CI"})
	if requestError != nil {
		t.Fatalf("increase: %v", requestError)
	}
	if outcome.Status != QuotaIncreaseApplied || outcome.ProviderTier != "quota-128" ||
		outcome.NewLimit == nil || *outcome.NewLimit != 128 || len(outcome.TierChanges) != 1 {
		t.Fatalf("outcome = %+v", outcome)
	}
}

func TestRequestOvhQuotaIncreaseKeepsThePlatformsRefusal(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		jsonResponse(t, responseWriter, http.StatusBadRequest, map[string]any{
			"detail": "OVHcloud refused POST /cloud/project/p/region/DE1/quota because this credential's consumer key is not granted that call.",
		})
	})
	_, requestError := testClient.RequestOvhQuotaIncrease(context.Background(), "credential-1",
		QuotaIncreaseRequest{Dimension: "vcpus", NewLimit: 128, Location: "DE1"})
	if requestError == nil || !strings.Contains(requestError.Error(), "not granted that call") {
		t.Fatalf("error = %v, want the platform's detail", requestError)
	}
}
