package client

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// A failed read says why it failed, in the platform's words, and keeps the
// status code the exit code is chosen from (ankra-ujbj6s.1). getJSON answered
// only "unexpected status: <status>" from the first release on.
func TestReadErrorFromResponseSurfacesThePlatformsReason(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		body        string
		wantMessage string
		wantDetail  string
		notContains string
	}{
		{
			name:        "detail sentence",
			status:      http.StatusBadRequest,
			body:        `{"detail":"Could not reach the Proxmox VE API at https://pve.example:8006: connection refused"}`,
			wantMessage: "Could not reach the Proxmox VE API at https://pve.example:8006: connection refused",
			wantDetail:  "Could not reach the Proxmox VE API at https://pve.example:8006: connection refused",
		},
		{
			name:        "problem+json detail wins over title",
			status:      http.StatusUnprocessableEntity,
			body:        `{"type":"about:blank","title":"Unprocessable Entity","status":422,"detail":"zone is required"}`,
			wantMessage: "zone is required",
			wantDetail:  "zone is required",
		},
		{
			name:        "problem+json title when there is no detail",
			status:      http.StatusBadGateway,
			body:        `{"type":"about:blank","title":"HPE Morpheus rejected the API token","status":502}`,
			wantMessage: "unexpected status: 502 Bad Gateway: HPE Morpheus rejected the API token",
		},
		{
			name:        "a title that only repeats the status falls through to the body",
			status:      http.StatusBadRequest,
			body:        `{"title":"Bad Request","errors":[{"location":"query.zone","message":"required"}]}`,
			wantMessage: `unexpected status: 400 Bad Request: {"errors":[{"location":"query.zone","message":"required"}],"title":"Bad Request"}`,
		},
		{
			name:        "a structured detail falls through to the body",
			status:      http.StatusUnprocessableEntity,
			body:        `{"detail":[{"loc":["query","zone"],"msg":"field required"}]}`,
			wantMessage: `unexpected status: 422 Unprocessable Entity: {"detail":[{"loc":["query","zone"],"msg":"field required"}]}`,
		},
		{
			name:        "a body with no detail or title is quoted, redacted",
			status:      http.StatusInternalServerError,
			body:        `{"error":"boom","api_token":"s3cr3t-value"}`,
			wantMessage: `unexpected status: 500 Internal Server Error: {"api_token":"<redacted>","error":"boom"}`,
			notContains: "s3cr3t-value",
		},
		{
			name:        "a proxy page is quoted",
			status:      http.StatusBadGateway,
			body:        "upstream connect error",
			wantMessage: "unexpected status: 502 Bad Gateway: upstream connect error",
		},
		{
			name:        "an empty body leaves the status line",
			status:      http.StatusServiceUnavailable,
			body:        "",
			wantMessage: "unexpected status: 503 Service Unavailable",
		},
		{
			name:        "the router's not-found keeps the status line and records the detail",
			status:      http.StatusNotFound,
			body:        `{"detail":"Not Found"}`,
			wantMessage: "unexpected status: 404 Not Found",
			wantDetail:  RouterNotFoundDetail,
		},
		{
			name:        "a handler's not-found is its sentence",
			status:      http.StatusNotFound,
			body:        `{"detail":"Credential not found"}`,
			wantMessage: "Credential not found",
			wantDetail:  "Credential not found",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			testClient := newTestClient(t, func(writer http.ResponseWriter, _ *http.Request) {
				writer.Header().Set("Content-Type", "application/problem+json")
				writer.WriteHeader(testCase.status)
				_, _ = writer.Write([]byte(testCase.body))
			})
			var target map[string]any
			readError := testClient.getJSON(testClient.BaseURL+"/api/v1/anything", &target)
			var unexpected *UnexpectedResponseError
			if !errors.As(readError, &unexpected) {
				t.Fatalf("error = %T %v, want *UnexpectedResponseError", readError, readError)
			}
			if unexpected.StatusCode != testCase.status {
				t.Errorf("StatusCode = %d, want %d", unexpected.StatusCode, testCase.status)
			}
			if readError.Error() != testCase.wantMessage {
				t.Errorf("message = %q\nwant      %q", readError.Error(), testCase.wantMessage)
			}
			if unexpected.Detail != testCase.wantDetail {
				t.Errorf("Detail = %q, want %q", unexpected.Detail, testCase.wantDetail)
			}
			if testCase.notContains != "" && strings.Contains(readError.Error(), testCase.notContains) {
				t.Errorf("message %q leaks %q", readError.Error(), testCase.notContains)
			}
		})
	}
}

// The typed refusals still come first, so the exit codes 6 (re-login),
// 7 (role) and the billing refusal do not change.
func TestReadErrorFromResponseKeepsTheTypedRefusals(t *testing.T) {
	respond := func(status int, body string) *Client {
		return newTestClient(t, func(writer http.ResponseWriter, _ *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(status)
			_, _ = writer.Write([]byte(body))
		})
	}
	var target map[string]any

	unauthorized := respond(http.StatusUnauthorized, `{"detail":"Not authenticated"}`)
	if readError := unauthorized.getJSON(unauthorized.BaseURL+"/x", &target); !errors.Is(readError, ErrUnauthorized) {
		t.Errorf("401: error = %v, want ErrUnauthorized", readError)
	}

	forbidden := respond(http.StatusForbidden, `{"detail":"permission_denied","permission":"clusters.read"}`)
	var denied *PermissionDeniedError
	if readError := forbidden.getJSON(forbidden.BaseURL+"/x", &target); !errors.As(readError, &denied) || denied.Permission != "clusters.read" {
		t.Errorf("403: error = %v, want PermissionDeniedError for clusters.read", readError)
	}

	billing := respond(http.StatusPaymentRequired, `{"error_code":"BILLING_RESTRICTED","detail":"Prepaid credit is used up."}`)
	var restricted *BillingRestrictedError
	if readError := billing.getJSON(billing.BaseURL+"/x", &target); !errors.As(readError, &restricted) {
		t.Errorf("402: error = %T %v, want BillingRestrictedError", readError, readError)
	}

	otherForbidden := respond(http.StatusForbidden, `{"detail":"Only organisation admins can read this."}`)
	var unexpected *UnexpectedResponseError
	readError := otherForbidden.getJSON(otherForbidden.BaseURL+"/x", &target)
	if !errors.As(readError, &unexpected) || unexpected.StatusCode != http.StatusForbidden ||
		readError.Error() != "Only organisation admins can read this." {
		t.Errorf("403 with a sentence: error = %T %v", readError, readError)
	}
}

// Every provider catalog read surfaces the platform's reason. One row per
// client method a catalog command calls, so a method moved off the shared
// read path, or a shared path that drops the body again, fails here by name.
func TestProviderCatalogReadsSurfaceThePlatformsDetail(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		status int
		detail string
		read   func(*Client) error
	}{
		{"proxmox hosts", http.StatusBadRequest, "Could not reach the Proxmox VE API: connection refused",
			func(c *Client) error { _, err := c.ListProxmoxNodes("cred"); return err }},
		{"proxmox storages", http.StatusBadRequest, "Proxmox node pve1 is offline",
			func(c *Client) error { _, err := c.ListProxmoxStorages("cred", "pve1"); return err }},
		{"proxmox bridges", http.StatusBadRequest, "Proxmox node pve1 is offline",
			func(c *Client) error { _, err := c.ListProxmoxBridges("cred", "pve1"); return err }},
		{"proxmox templates", http.StatusBadRequest, "Proxmox node pve1 is offline",
			func(c *Client) error { _, err := c.ListProxmoxTemplates("cred", "pve1"); return err }},
		{"proxmox sizes", http.StatusServiceUnavailable, "Proxmox sizes are unavailable",
			func(c *Client) error { _, err := c.ListProxmoxSizes(); return err }},
		{"morpheus groups", http.StatusBadRequest, "HPE Morpheus rejected the API token",
			func(c *Client) error { _, err := c.ListMorpheusGroups("cred"); return err }},
		{"morpheus clouds", http.StatusBadRequest, "HPE Morpheus rejected the API token",
			func(c *Client) error { _, err := c.ListMorpheusClouds("cred"); return err }},
		{"morpheus plans", http.StatusBadRequest, "HPE Morpheus rejected the API token",
			func(c *Client) error { _, err := c.ListMorpheusPlans("cred"); return err }},
		{"morpheus layouts", http.StatusBadRequest, "HPE Morpheus rejected the API token",
			func(c *Client) error { _, err := c.ListMorpheusLayouts("cred"); return err }},
		{"morpheus networks", http.StatusBadRequest, "HPE Morpheus rejected the API token",
			func(c *Client) error { _, err := c.ListMorpheusNetworks("cred"); return err }},
		{"scaleway locations", http.StatusNotFound, "Scaleway credential not found",
			func(c *Client) error { _, err := c.ListScalewayLocations("cred"); return err }},
		{"scaleway instance-types", http.StatusUnprocessableEntity, "zone is required",
			func(c *Client) error { _, err := c.ListScalewayInstanceTypes("cred", "", ""); return err }},
		{"scaleway gateway-types", http.StatusUnprocessableEntity, "zone is required",
			func(c *Client) error { _, err := c.ListScalewayGatewayTypes("cred", "", ""); return err }},
		{"scaleway networks", http.StatusUnprocessableEntity, "region is required",
			func(c *Client) error { _, err := c.ListScalewayNetworks("cred", "", ""); return err }},
		{"ovh regions", http.StatusBadRequest, "OVHcloud rejected the application key",
			func(c *Client) error { _, err := c.ListOvhRegions("cred", false); return err }},
		{"hetzner locations", http.StatusBadRequest, "Hetzner rejected the API token",
			func(c *Client) error { _, err := c.ListHetznerLocations("cred"); return err }},
		{"hetzner server types", http.StatusBadRequest, "Hetzner rejected the API token",
			func(c *Client) error { _, err := c.ListHetznerServerTypes("cred", "fsn1"); return err }},
		{"digitalocean regions", http.StatusBadRequest, "DigitalOcean rejected the token",
			func(c *Client) error { _, err := c.ListDigitaloceanRegions("cred"); return err }},
		{"digitalocean sizes", http.StatusBadRequest, "DigitalOcean rejected the token",
			func(c *Client) error { _, err := c.ListDigitaloceanSizes("cred", "ams3"); return err }},
		{"aws regions", http.StatusBadRequest, "AWS could not assume the role",
			func(c *Client) error { _, err := c.ListAwsRegions("cred"); return err }},
		{"aws instance-types", http.StatusBadRequest, "AWS could not assume the role",
			func(c *Client) error { _, err := c.ListAwsInstanceTypes("cred", "eu-north-1"); return err }},
		{"aws vpcs", http.StatusBadRequest, "AWS could not assume the role",
			func(c *Client) error { _, err := c.ListAwsVpcs("cred", "eu-north-1"); return err }},
		{"aws subnets", http.StatusBadRequest, "AWS could not assume the role",
			func(c *Client) error { _, err := c.ListAwsSubnets("cred", "eu-north-1", "vpc-1"); return err }},
		{"aws availability-zones", http.StatusBadRequest, "AWS could not assume the role",
			func(c *Client) error { _, err := c.ListAwsAvailabilityZones("cred", "eu-north-1"); return err }},
		{"aws images", http.StatusBadRequest, "AWS could not assume the role",
			func(c *Client) error { _, err := c.ListAwsImages("cred", "eu-north-1"); return err }},
		{"aws pricing", http.StatusBadRequest, "AWS could not assume the role",
			func(c *Client) error { _, err := c.ListAwsPricing("cred", "eu-north-1"); return err }},
		{"aws cluster instance-types", http.StatusConflict, "The cluster has no credential",
			func(c *Client) error { _, err := c.ListAwsClusterInstanceTypes("cluster-1"); return err }},
		{"ankra cloud zones", http.StatusBadRequest, "The Ankra Cloud credential was rejected",
			func(c *Client) error { _, err := c.ListAnkraCloudZones("cred"); return err }},
		{"ankra cloud plans", http.StatusBadRequest, "The Ankra Cloud credential was rejected",
			func(c *Client) error { _, err := c.ListAnkraCloudPlans("cred", ""); return err }},
		{"ankra cloud templates", http.StatusBadRequest, "The Ankra Cloud credential was rejected",
			func(c *Client) error { _, err := c.ListAnkraCloudTemplates("cred"); return err }},
		{"ankra cloud networks", http.StatusUnprocessableEntity, "zone is required",
			func(c *Client) error { _, err := c.ListAnkraCloudNetworks("cred", ""); return err }},
		{"ankra cloud pricing", http.StatusBadRequest, "The Ankra Cloud credential was rejected",
			func(c *Client) error { _, err := c.ListAnkraCloudPricing("cred"); return err }},
		{"ankra cloud cpu-pools", http.StatusUnprocessableEntity, "zone is required",
			func(c *Client) error { _, err := c.ListAnkraCloudCPUPools("cred", ""); return err }},
		{"ankra cloud cluster cpu-pools", http.StatusConflict, "The cluster has no credential",
			func(c *Client) error { _, err := c.ListAnkraCloudClusterCPUPools("cluster-1"); return err }},
		{"ankra cloud cluster plans", http.StatusConflict, "The cluster has no credential",
			func(c *Client) error { _, err := c.ListAnkraCloudClusterPlans("cluster-1"); return err }},
		{"ankra cloud quotas", http.StatusBadGateway, "Ankra Cloud did not answer the quota read",
			func(c *Client) error { _, err := c.GetAnkraCloudAccountQuotas(""); return err }},
		{"ankra cloud quota requests", http.StatusBadGateway, "Ankra Cloud did not answer the quota read",
			func(c *Client) error { _, err := c.ListAnkraCloudQuotaRequests("", 0); return err }},
		{"upcloud zones", http.StatusBadRequest, "UpCloud rejected the credentials",
			func(c *Client) error { _, err := c.ListUpcloudZones(ctx, "cred"); return err }},
		{"upcloud gateway plans", http.StatusBadRequest, "UpCloud rejected the credentials",
			func(c *Client) error { _, err := c.ListUpcloudGatewayPlans(ctx, "cred"); return err }},
		{"upcloud load balancer plans", http.StatusBadRequest, "UpCloud rejected the credentials",
			func(c *Client) error { _, err := c.ListUpcloudLoadBalancerPlans(ctx, "cred"); return err }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
				if request.Method != http.MethodGet {
					t.Errorf("method = %s, want GET", request.Method)
				}
				jsonResponse(t, writer, testCase.status, map[string]string{"detail": testCase.detail})
			})
			readError := testCase.read(testClient)
			if readError == nil {
				t.Fatal("read succeeded, want the platform's refusal")
			}
			if !strings.Contains(readError.Error(), testCase.detail) {
				t.Errorf("error = %q, want it to carry the platform's detail %q", readError.Error(), testCase.detail)
			}
			var unexpected *UnexpectedResponseError
			if !errors.As(readError, &unexpected) || unexpected.StatusCode != testCase.status {
				t.Errorf("error = %T %v, want *UnexpectedResponseError with status %d", readError, readError, testCase.status)
			}
		})
	}
}

// The other reads that read the status themselves answer the same way.
func TestHandRolledReadsSurfaceThePlatformsDetail(t *testing.T) {
	refuse := func(status int, body string) *Client {
		return newTestClient(t, func(writer http.ResponseWriter, _ *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(status)
			_, _ = writer.Write([]byte(body))
		})
	}

	cancelled := refuse(http.StatusConflict, `{"detail":"The run already finished: succeeded"}`)
	if _, cancelError := cancelled.CancelAgentRun("run-1"); cancelError == nil ||
		cancelError.Error() != "The run already finished: succeeded" {
		t.Errorf("CancelAgentRun: error = %v", cancelError)
	}

	cancelledBare := refuse(http.StatusBadGateway, `upstream timed out`)
	if _, cancelError := cancelledBare.CancelAgentRun("run-1"); cancelError == nil ||
		cancelError.Error() != "unexpected status: 502 Bad Gateway: upstream timed out" {
		t.Errorf("CancelAgentRun without a detail: error = %v", cancelError)
	}

	hub := refuse(http.StatusServiceUnavailable, `{"detail":"The catalogue is being rebuilt"}`)
	if _, hubError := FetchHubCatalogue(context.Background(), hub.BaseURL); hubError == nil ||
		hubError.Error() != "The catalogue is being rebuilt" {
		t.Errorf("FetchHubCatalogue: error = %v", hubError)
	}

	security := refuse(http.StatusBadGateway, `{"title":"The cluster agent sent a malformed answer"}`)
	var target map[string]any
	if securityError := security.getSecurityLiveJSON(security.BaseURL+"/x", &target); securityError == nil ||
		securityError.Error() != "unexpected status: 502 Bad Gateway: The cluster agent sent a malformed answer" {
		t.Errorf("getSecurityLiveJSON: error = %v", securityError)
	}
}
