package client

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestProviderClusterAccessInfoReadsTheProvidersRoute(t *testing.T) {
	apiClient, recorded := recordingClient(t, map[string]any{
		"bastion_ip": "198.51.100.7", "control_plane_ip": "10.0.0.2",
		"control_plane_ips": []string{"10.0.0.2", "10.0.0.3"}, "cluster_name": "prod",
	})
	info, readError := apiClient.GetProviderClusterAccessInfo("hetzner", "c1")
	if readError != nil {
		t.Fatalf("access info: %v", readError)
	}
	if recorded.method != http.MethodGet || recorded.path != "/api/v1/clusters/hetzner/c1/access-info" {
		t.Fatalf("request = %s %s", recorded.method, recorded.path)
	}
	if info.BastionIP == nil || *info.BastionIP != "198.51.100.7" || len(info.ControlPlaneIPs) != 2 || info.BastionUser != "" {
		t.Fatalf("decoded %+v", info)
	}
}

func TestStandaloneVMWritesHitTheVMRoutes(t *testing.T) {
	apiClient, recorded := recordingClient(t, map[string]any{"id": "vm-1", "name": "db"})
	ctx := context.Background()

	if _, _, addError := apiClient.AddStandaloneVM(ctx, "ovh", "c1",
		AddStandaloneVMRequest{Name: "db", InstanceType: "b3-8"}, true); addError != nil {
		t.Fatalf("add: %v", addError)
	}
	if recorded.method != http.MethodPost || recorded.path != "/api/v1/clusters/ovh/c1/vms" || recorded.query.Get("wait") != "true" {
		t.Fatalf("add request = %s %s ?%s", recorded.method, recorded.path, recorded.query.Encode())
	}
	var addBody map[string]any
	if decodeError := json.Unmarshal([]byte(recorded.body), &addBody); decodeError != nil {
		t.Fatalf("add body %q: %v", recorded.body, decodeError)
	}
	if _, sent := addBody["location"]; sent {
		t.Errorf("an unset location must be left out so the platform uses the bastion's: %s", recorded.body)
	}
	if addBody["public_ip"] != false || addBody["name"] != "db" || addBody["instance_type"] != "b3-8" {
		t.Errorf("add body = %s", recorded.body)
	}

	if _, _, resizeError := apiClient.ResizeStandaloneVM(ctx, "ovh", "c1", "vm-1", "b3-16", true); resizeError != nil {
		t.Fatalf("resize: %v", resizeError)
	}
	if recorded.method != http.MethodPut || recorded.path != "/api/v1/clusters/ovh/c1/vms/vm-1/instance-type" ||
		recorded.body != `{"instance_type":"b3-16"}` {
		t.Fatalf("resize request = %s %s %s", recorded.method, recorded.path, recorded.body)
	}

	if _, _, removeError := apiClient.RemoveStandaloneVM(ctx, "ovh", "c1", "vm-1", true); removeError != nil {
		t.Fatalf("remove: %v", removeError)
	}
	if recorded.method != http.MethodDelete || recorded.path != "/api/v1/clusters/ovh/c1/vms/vm-1" {
		t.Fatalf("remove request = %s %s", recorded.method, recorded.path)
	}
}

func TestAbandonNodeGroupResizeSendsOnlyTheAbandonFlag(t *testing.T) {
	apiClient, recorded := recordingClient(t, map[string]any{"group_name": "workers", "updated": 3})
	result, submitted, abandonError := apiClient.AbandonNodeGroupResize(context.Background(), "aws", "c1", "workers", true)
	if abandonError != nil || submitted {
		t.Fatalf("abandon: submitted=%v err=%v", submitted, abandonError)
	}
	if recorded.method != http.MethodPut || recorded.path != "/api/v1/clusters/aws/c1/node-groups/workers/instance-type" {
		t.Fatalf("request = %s %s", recorded.method, recorded.path)
	}
	// The platform refuses abandon_pending_resize beside instance_type or
	// force_drain, so the body carries the flag and nothing else.
	if recorded.body != `{"abandon_pending_resize":true}` {
		t.Fatalf("body = %s", recorded.body)
	}
	if result.GroupName != "workers" || result.Updated != 3 {
		t.Fatalf("result = %+v", result)
	}
}
