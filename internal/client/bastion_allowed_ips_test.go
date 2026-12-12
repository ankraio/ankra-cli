package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUpdateBastionAllowedIPsPutsTheWholeList(t *testing.T) {
	var gotMethod, gotPath, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		gotMethod, gotPath = request.Method, request.URL.Path
		body, _ := io.ReadAll(request.Body)
		gotBody = string(body)
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"node_id":"n-1","kind":"upcloud_bastion","name":"b","bastion_allowed_ips":["203.0.113.7/32"],"bastion_ssh_restricted":true,"operation_id":"op-1"}`))
	}))
	defer server.Close()
	testClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}

	result, updateError := testClient.UpdateUpcloudBastionAllowedIPs(context.Background(), "cluster-1",
		UpdateBastionAllowedIPsRequest{BastionAllowedIPs: []string{"203.0.113.7"}})
	if updateError != nil {
		t.Fatalf("UpdateUpcloudBastionAllowedIPs: %v", updateError)
	}
	if gotMethod != http.MethodPut || gotPath != "/api/v1/clusters/upcloud/cluster-1/bastion/allowed-ips" {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	if gotBody != `{"bastion_allowed_ips":["203.0.113.7"]}` {
		t.Fatalf("body = %s", gotBody)
	}
	if result.OperationID == nil || *result.OperationID != "op-1" || result.BastionAllowedIPs[0] != "203.0.113.7/32" {
		t.Fatalf("result = %+v", result)
	}
	if result.BastionSSHRestricted == nil || !*result.BastionSSHRestricted || !result.IsRestricted() {
		t.Fatalf("the answered restriction was not decoded: %+v", result)
	}
}

// Clearing must send a present empty list: the platform reads a missing
// member as a validation error, never as "clear". bastion_ssh_restricted
// stays off the wire, so the body is the one every platform already reads.
func TestUpdateBastionAllowedIPsSendsAnEmptyListToClear(t *testing.T) {
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		gotBody = string(body)
		_, _ = writer.Write([]byte(`{"node_id":"n-1","name":"b","bastion_allowed_ips":[],"operation_id":null}`))
	}))
	defer server.Close()
	testClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}

	result, updateError := testClient.UpdateDigitaloceanBastionAllowedIPs(context.Background(), "cluster-1", UpdateBastionAllowedIPsRequest{})
	if updateError != nil {
		t.Fatalf("UpdateDigitaloceanBastionAllowedIPs: %v", updateError)
	}
	if gotBody != `{"bastion_allowed_ips":[]}` {
		t.Fatalf("body = %s, want an explicit empty list", gotBody)
	}
	// This answer is an older platform's: no bastion_ssh_restricted. The
	// decode must not invent one, and the empty list reads as open.
	if result.BastionSSHRestricted != nil || result.IsRestricted() {
		t.Fatalf("an answer without bastion_ssh_restricted must decode as not answered and open, got %+v", result)
	}
}

func TestUpdateBastionAllowedIPsSendsTheRestrictionWithAnEmptyList(t *testing.T) {
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		gotBody = string(body)
		_, _ = writer.Write([]byte(`{"node_id":"n-1","kind":"hetzner_bastion","name":"b","bastion_allowed_ips":[],"bastion_ssh_restricted":true,"operation_id":"op-2"}`))
	}))
	defer server.Close()
	testClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}

	result, updateError := testClient.UpdateHetznerBastionAllowedIPs(context.Background(), "cluster-1",
		UpdateBastionAllowedIPsRequest{BastionSSHRestricted: boolPtr(true)})
	if updateError != nil {
		t.Fatalf("UpdateHetznerBastionAllowedIPs: %v", updateError)
	}
	if gotBody != `{"bastion_allowed_ips":[],"bastion_ssh_restricted":true}` {
		t.Fatalf("body = %s", gotBody)
	}
	if !result.IsRestricted() || len(result.BastionAllowedIPs) != 0 {
		t.Fatalf("result = %+v, want restricted with an empty list", result)
	}
}

func TestUpdateBastionAllowedIPsSurfacesTheValidationDetail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = writer.Write([]byte(`{"detail":"bastion_allowed_ips entry \"2001:db8::/32\" is IPv6; the bastion is reached over IPv4, so list IPv4 addresses or CIDRs only"}`))
	}))
	defer server.Close()
	testClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}

	_, updateError := testClient.UpdateHetznerBastionAllowedIPs(context.Background(), "cluster-1",
		UpdateBastionAllowedIPsRequest{BastionAllowedIPs: []string{"2001:db8::/32"}})
	if updateError == nil || !strings.Contains(updateError.Error(), "is IPv6") {
		t.Fatalf("expected the platform's refusal to reach the caller, got %v", updateError)
	}
}

// The read is a GET on the update's path, per provider, with no body. The
// answer's bastion_ssh_restricted is optional: a platform that predates it
// leaves it out, which decodes as "not answered", never as false.
func TestGetBastionAllowedIPsReadsTheStoredPolicy(t *testing.T) {
	for name, testCase := range map[string]struct {
		read           func(*Client) (*BastionAllowedIPsPolicy, error)
		path           string
		answer         string
		wantAnswered   bool
		wantRestricted bool
		wantConfigured bool
		wantEntries    int
	}{
		"hetzner, restricted with no address": {
			read: func(testClient *Client) (*BastionAllowedIPsPolicy, error) {
				return testClient.GetHetznerBastionAllowedIPs(context.Background(), "cluster-1")
			},
			path:         "/api/v1/clusters/hetzner/cluster-1/bastion/allowed-ips",
			answer:       `{"node_id":"n-1","kind":"hetzner_bastion","name":"b","bastion_allowed_ips":[],"bastion_ssh_restricted":true,"configured":false}`,
			wantAnswered: true, wantRestricted: true,
		},
		"ovh, restricted to a list": {
			read: func(testClient *Client) (*BastionAllowedIPsPolicy, error) {
				return testClient.GetOvhBastionAllowedIPs(context.Background(), "cluster-1")
			},
			path:         "/api/v1/clusters/ovh/cluster-1/bastion/allowed-ips",
			answer:       `{"node_id":"n-1","kind":"ovh_gateway","name":"g","bastion_allowed_ips":["203.0.113.7/32"],"bastion_ssh_restricted":true,"configured":true}`,
			wantAnswered: true, wantRestricted: true, wantConfigured: true, wantEntries: 1,
		},
		"upcloud, open": {
			read: func(testClient *Client) (*BastionAllowedIPsPolicy, error) {
				return testClient.GetUpcloudBastionAllowedIPs(context.Background(), "cluster-1")
			},
			path:         "/api/v1/clusters/upcloud/cluster-1/bastion/allowed-ips",
			answer:       `{"node_id":"n-1","kind":"upcloud_bastion","name":"b","bastion_allowed_ips":[],"bastion_ssh_restricted":false,"configured":true}`,
			wantAnswered: true, wantConfigured: true,
		},
		"digitalocean, an older platform with a list": {
			read: func(testClient *Client) (*BastionAllowedIPsPolicy, error) {
				return testClient.GetDigitaloceanBastionAllowedIPs(context.Background(), "cluster-1")
			},
			path:           "/api/v1/clusters/digitalocean/cluster-1/bastion/allowed-ips",
			answer:         `{"node_id":"n-1","kind":"digitalocean_bastion","name":"b","bastion_allowed_ips":["203.0.113.7/32"],"configured":true}`,
			wantRestricted: true, wantConfigured: true, wantEntries: 1,
		},
		"aws, restricted to a list at the security group": {
			read: func(testClient *Client) (*BastionAllowedIPsPolicy, error) {
				return testClient.GetAwsBastionAllowedIPs(context.Background(), "cluster-1")
			},
			path:         "/api/v1/clusters/aws/cluster-1/bastion/allowed-ips",
			answer:       `{"node_id":"n-1","kind":"aws_bastion","name":"b","bastion_allowed_ips":["203.0.113.0/24"],"bastion_ssh_restricted":true,"configured":true}`,
			wantAnswered: true, wantRestricted: true, wantConfigured: true, wantEntries: 1,
		},
		"scaleway, an open gateway": {
			read: func(testClient *Client) (*BastionAllowedIPsPolicy, error) {
				return testClient.GetScalewayBastionAllowedIPs(context.Background(), "cluster-1")
			},
			path:         "/api/v1/clusters/scaleway/cluster-1/bastion/allowed-ips",
			answer:       `{"node_id":"n-1","kind":"scaleway_public_gateway","name":"g","bastion_allowed_ips":[],"bastion_ssh_restricted":false,"configured":false}`,
			wantAnswered: true,
		},
		"ankracloud, restricted at the firewall": {
			read: func(testClient *Client) (*BastionAllowedIPsPolicy, error) {
				return testClient.GetAnkraCloudBastionAllowedIPs(context.Background(), "cluster-1")
			},
			path:         "/api/v1/clusters/ankracloud/cluster-1/bastion/allowed-ips",
			answer:       `{"node_id":"n-1","kind":"ankracloud_bastion","name":"b","bastion_allowed_ips":["198.51.100.0/24","203.0.113.7/32"],"bastion_ssh_restricted":true,"configured":true}`,
			wantAnswered: true, wantRestricted: true, wantConfigured: true, wantEntries: 2,
		},
		"hetzner, an older platform with no list": {
			read: func(testClient *Client) (*BastionAllowedIPsPolicy, error) {
				return testClient.GetHetznerBastionAllowedIPs(context.Background(), "cluster-1")
			},
			path:   "/api/v1/clusters/hetzner/cluster-1/bastion/allowed-ips",
			answer: `{"node_id":"n-1","kind":"hetzner_bastion","name":"b","bastion_allowed_ips":[],"configured":false}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			var gotMethod, gotPath, gotBody string
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				gotMethod, gotPath = request.Method, request.URL.Path
				body, _ := io.ReadAll(request.Body)
				gotBody = string(body)
				_, _ = writer.Write([]byte(testCase.answer))
			}))
			defer server.Close()
			testClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}

			policy, readError := testCase.read(testClient)
			if readError != nil {
				t.Fatalf("reading the policy: %v", readError)
			}
			if gotMethod != http.MethodGet || gotPath != testCase.path || gotBody != "" {
				t.Fatalf("request = %s %s with body %q, want a GET of %s with no body", gotMethod, gotPath, gotBody, testCase.path)
			}
			if isAnswered := policy.BastionSSHRestricted != nil; isAnswered != testCase.wantAnswered {
				t.Errorf("bastion_ssh_restricted answered = %v, want %v", isAnswered, testCase.wantAnswered)
			}
			if policy.IsRestricted() != testCase.wantRestricted || policy.Configured != testCase.wantConfigured ||
				len(policy.BastionAllowedIPs) != testCase.wantEntries {
				t.Errorf("policy = %+v", policy)
			}
			if string(policy.RawJSON()) != testCase.answer {
				t.Errorf("the answered document was not kept for -o json: %s", policy.RawJSON())
			}
		})
	}
}

// A 2xx that does not name the bastion is an answer the client does not
// recognise. Decoded as a policy it would read as "open, on a platform that
// predates bastion_ssh_restricted", and decoded as a write result as a
// cleared allowlist, so both are errors and neither returns a value.
func TestBastionAllowedIPsRefusesAnAnswerWithoutABastion(t *testing.T) {
	for name, testCase := range map[string]struct {
		answer string
		want   string
	}{
		"an empty object":        {`{}`, "without a bastion"},
		"an empty body":          {``, "parse response"},
		"an unrelated document":  {`{"status":"ok","bastion_allowed_ips":[]}`, "without a bastion"},
		"a null in place of one": {`null`, "without a bastion"},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				_, _ = writer.Write([]byte(testCase.answer))
			}))
			defer server.Close()
			testClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}

			policy, readError := testClient.GetOvhBastionAllowedIPs(context.Background(), "cluster-1")
			if readError == nil || policy != nil || !strings.Contains(readError.Error(), testCase.want) {
				t.Errorf("read: expected an error naming %q and no policy, got %+v, %v", testCase.want, policy, readError)
			}
			result, updateError := testClient.UpdateOvhBastionAllowedIPs(context.Background(), "cluster-1",
				UpdateBastionAllowedIPsRequest{BastionAllowedIPs: []string{"203.0.113.7"}})
			if updateError == nil || result != nil || !strings.Contains(updateError.Error(), testCase.want) {
				t.Errorf("update: expected an error naming %q and no result, got %+v, %v", testCase.want, result, updateError)
			}
		})
	}
}

func TestCreateRequestsOmitAnUnsetBastionAllowlist(t *testing.T) {
	for name, request := range map[string]any{
		"hetzner":      CreateHetznerClusterRequest{},
		"ovh":          CreateOvhClusterRequest{},
		"upcloud":      CreateUpcloudClusterRequest{},
		"digitalocean": CreateDigitaloceanClusterRequest{},
	} {
		encoded, _ := json.Marshal(request)
		if strings.Contains(string(encoded), "bastion_allowed_ips") {
			t.Errorf("%s: an unset allowlist must stay off the wire, got %s", name, encoded)
		}
		if strings.Contains(string(encoded), "bastion_ssh_restricted") {
			t.Errorf("%s: an unset restriction must stay off the wire, got %s", name, encoded)
		}
	}
}

func TestCreateRequestsSendTheBastionRestrictionWhenSet(t *testing.T) {
	for name, request := range map[string]any{
		"hetzner":      CreateHetznerClusterRequest{BastionSSHRestricted: true},
		"ovh":          CreateOvhClusterRequest{BastionSSHRestricted: true},
		"upcloud":      CreateUpcloudClusterRequest{BastionSSHRestricted: true},
		"digitalocean": CreateDigitaloceanClusterRequest{BastionSSHRestricted: true},
	} {
		encoded, _ := json.Marshal(request)
		if !strings.Contains(string(encoded), `"bastion_ssh_restricted":true`) {
			t.Errorf("%s: the restriction must reach the wire, got %s", name, encoded)
		}
	}
}

// AWS, Scaleway and Ankra Cloud take the same PUT on their own provider
// path (ankra-ujbj6s.15).
func TestUpdateBastionAllowedIPsPutsOnTheProviderFirewallPaths(t *testing.T) {
	for _, testCase := range []struct {
		update func(*Client) (*UpdateBastionAllowedIPsResult, error)
		path   string
	}{
		{func(testClient *Client) (*UpdateBastionAllowedIPsResult, error) {
			return testClient.UpdateAwsBastionAllowedIPs(context.Background(), "cluster-1",
				UpdateBastionAllowedIPsRequest{BastionAllowedIPs: []string{"203.0.113.7"}})
		}, "/api/v1/clusters/aws/cluster-1/bastion/allowed-ips"},
		{func(testClient *Client) (*UpdateBastionAllowedIPsResult, error) {
			return testClient.UpdateScalewayBastionAllowedIPs(context.Background(), "cluster-1",
				UpdateBastionAllowedIPsRequest{BastionAllowedIPs: []string{"203.0.113.7"}})
		}, "/api/v1/clusters/scaleway/cluster-1/bastion/allowed-ips"},
		{func(testClient *Client) (*UpdateBastionAllowedIPsResult, error) {
			return testClient.UpdateAnkraCloudBastionAllowedIPs(context.Background(), "cluster-1",
				UpdateBastionAllowedIPsRequest{BastionAllowedIPs: []string{"203.0.113.7"}})
		}, "/api/v1/clusters/ankracloud/cluster-1/bastion/allowed-ips"},
	} {
		var gotMethod, gotPath, gotBody string
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			gotMethod, gotPath = request.Method, request.URL.Path
			body, _ := io.ReadAll(request.Body)
			gotBody = string(body)
			_, _ = writer.Write([]byte(`{"node_id":"n-1","name":"b","bastion_allowed_ips":["203.0.113.7/32"],"bastion_ssh_restricted":true,"operation_id":"op-1"}`))
		}))
		testClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}
		result, updateError := testCase.update(testClient)
		server.Close()
		if updateError != nil {
			t.Fatalf("%s: %v", testCase.path, updateError)
		}
		if gotMethod != http.MethodPut || gotPath != testCase.path || gotBody != `{"bastion_allowed_ips":["203.0.113.7"]}` {
			t.Fatalf("request = %s %s %s, want a PUT of %s", gotMethod, gotPath, gotBody, testCase.path)
		}
		if !result.IsRestricted() || result.OperationID == nil {
			t.Fatalf("%s: result = %+v", testCase.path, result)
		}
	}
}
