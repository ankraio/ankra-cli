package client

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Each provider's preflight posts the create body to its own preflight
// route and decodes the checks; a failed check is part of the answer.
func TestPreflightProviderClusterPostsTheCreateBodyToThePreflightRoute(t *testing.T) {
	lanes := []struct {
		path      string
		preflight func(*Client) (*CreatePreflightResult, error)
	}{
		{"/api/v1/clusters/hetzner/preflight", func(c *Client) (*CreatePreflightResult, error) {
			return c.PreflightHetznerCluster(CreateHetznerClusterRequest{Name: "preflight-test"})
		}},
		{"/api/v1/clusters/ovh/preflight", func(c *Client) (*CreatePreflightResult, error) {
			return c.PreflightOvhCluster(CreateOvhClusterRequest{Name: "preflight-test"})
		}},
		{"/api/v1/clusters/digitalocean/preflight", func(c *Client) (*CreatePreflightResult, error) {
			return c.PreflightDigitaloceanCluster(CreateDigitaloceanClusterRequest{Name: "preflight-test"})
		}},
		{"/api/v1/clusters/upcloud/preflight", func(c *Client) (*CreatePreflightResult, error) {
			return c.PreflightUpcloudCluster(CreateUpcloudClusterRequest{Name: "preflight-test"})
		}},
		{"/api/v1/clusters/proxmox/preflight", func(c *Client) (*CreatePreflightResult, error) {
			return c.PreflightProxmoxCluster(CreateProxmoxClusterRequest{Name: "preflight-test"})
		}},
		{"/api/v1/clusters/morpheus/preflight", func(c *Client) (*CreatePreflightResult, error) {
			return c.PreflightMorpheusCluster(CreateMorpheusClusterRequest{Name: "preflight-test"})
		}},
	}
	for _, lane := range lanes {
		t.Run(lane.path, func(t *testing.T) {
			testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
				if request.Method != http.MethodPost || request.URL.Path != lane.path {
					t.Errorf("request = %s %s, want POST %s", request.Method, request.URL.Path, lane.path)
				}
				var body map[string]any
				if decodeError := json.NewDecoder(request.Body).Decode(&body); decodeError != nil || body["name"] != "preflight-test" {
					t.Errorf("body = %v (%v), want the create request", body, decodeError)
				}
				jsonResponse(t, responseWriter, http.StatusOK, CreatePreflightResult{CanProceed: false,
					Items: []CreatePreflightItem{{Check: "cluster_name", Status: "fail", Message: "Cluster with name 'preflight-test' already exists"}}})
			})
			result, preflightError := lane.preflight(testClient)
			if preflightError != nil {
				t.Fatalf("preflight: %v", preflightError)
			}
			if result.CanProceed || len(result.Items) != 1 || result.Items[0].Status != "fail" {
				t.Fatalf("result = %+v, want the failed check", result)
			}
		})
	}
}

// A refused request is an error naming the status, not an empty answer.
func TestPreflightProviderClusterReturnsARefusalAsAnError(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		jsonResponse(t, responseWriter, http.StatusUnprocessableEntity, map[string]string{"detail": "name is required"})
	})
	result, preflightError := testClient.PreflightOvhCluster(CreateOvhClusterRequest{})
	if preflightError == nil || result != nil || !strings.Contains(preflightError.Error(), "422") {
		t.Fatalf("result = %+v, error = %v, want an error naming 422", result, preflightError)
	}
}
