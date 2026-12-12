package client

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestGetCredentialQuotasReadsTheCredentialRoute(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/credentials/ovh/credential-1/quotas" ||
			request.URL.Query().Get("measurement_version") != "1" {
			t.Errorf("request = %s %s?%s, want GET the credential's quotas, measurement version 1",
				request.Method, request.URL.Path, request.URL.RawQuery)
		}
		jsonResponse(t, responseWriter, http.StatusOK, map[string]any{
			"provider": "ovh", "limits_exposed": true,
			"increase": map[string]any{"mechanism": "support_ticket", "automatable": false, "instructions": "open a ticket"},
			"dimensions": []map[string]any{
				{"dimension": "instances", "scope": "region", "location": "GRA11", "unit": "count", "used": 3, "limit": 20, "remaining": 17, "exhausted": false},
				{"dimension": "vcpus", "scope": "region", "location": "GRA11", "unit": "count", "used": nil, "limit": 40, "exhausted": false},
			},
			"pressured": []map[string]any{},
		})
	})
	report, readError := testClient.GetCredentialQuotas("ovh", "credential-1")
	if readError != nil {
		t.Fatalf("quotas: %v", readError)
	}
	if report.Provider != "ovh" || len(report.Dimensions) != 2 || report.Dimensions[0].Location != "GRA11" {
		t.Fatalf("report = %+v", report)
	}
	if used := report.Dimensions[0].Used; used == nil || *used != 3 {
		t.Fatalf("instances used = %v, want 3", used)
	}
	if report.Dimensions[1].Used != nil {
		t.Fatalf("a figure the provider did not report must stay unknown, not 0: %+v", report.Dimensions[1])
	}
	if !strings.Contains(string(report.RawJSON()), `"used":null`) {
		t.Fatalf("the report must keep the platform's document for -o json, got %s", report.RawJSON())
	}
}

func TestGetCredentialCapacityKeepsTheProviderSection(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/v1/credentials/upcloud/credential-1/capacity" || request.URL.Query().Get("measurement_version") != "1" {
			t.Errorf("request = %s?%s", request.URL.Path, request.URL.RawQuery)
		}
		jsonResponse(t, responseWriter, http.StatusOK, map[string]any{
			"measurement_version": 1, "provider": "upcloud",
			"upcloud": map[string]any{"cores": map[string]any{"limit": 100, "used": 12}},
		})
	})
	capacity, readError := testClient.GetCredentialCapacity("upcloud", "credential-1")
	if readError != nil {
		t.Fatalf("capacity: %v", readError)
	}
	if capacity.Provider != "upcloud" || capacity.MeasurementVersion != 1 || !strings.Contains(string(capacity.RawJSON()), `"cores"`) {
		t.Fatalf("capacity = %+v, document %s", capacity, capacity.RawJSON())
	}
}

func TestGetClusterQuotasReadsTheProviderClusterRoute(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/clusters/digitalocean/cluster-1/quotas" ||
			request.URL.Query().Get("measurement_version") != "1" {
			t.Errorf("request = %s %s?%s", request.Method, request.URL.Path, request.URL.RawQuery)
		}
		jsonResponse(t, responseWriter, http.StatusOK, map[string]any{"provider": "digitalocean", "dimensions": []any{}, "pressured": []any{}})
	})
	report, readError := testClient.GetClusterQuotas("digitalocean", "cluster-1")
	if readError != nil || report.Provider != "digitalocean" {
		t.Fatalf("report = %+v, error %v", report, readError)
	}
}

func TestGetCredentialQuotasKeepsThePlatformRefusal(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		jsonResponse(t, responseWriter, http.StatusNotFound, map[string]any{"detail": "Credential not found"})
	})
	_, readError := testClient.GetCredentialQuotas("hetzner", "credential-9")
	var unexpected *UnexpectedResponseError
	if !errors.As(readError, &unexpected) || unexpected.StatusCode != http.StatusNotFound || unexpected.Detail != "Credential not found" {
		t.Fatalf("error = %v, want the 404 with the platform's sentence", readError)
	}
}
