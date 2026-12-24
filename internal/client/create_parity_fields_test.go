package client

import (
	"reflect"
	"testing"
)

// The create members the self-managed creates gained carry the platform's
// wire names, and every one of them is left out when unset, so a create that
// names none of them sends the body it always sent.
func TestCreateParityFieldsUseThePlatformNames(t *testing.T) {
	branch, provider, workspace, slug := "main", "bitbucket_cloud", "acme", "platform"
	features := &CNIFeatures{Hubble: true}
	autoscaling := &NodeGroupAutoscalingRequest{Enabled: true, MinCount: 1, MaxCount: 4}
	nodeGroup := AddNodeGroupRequest{Name: "batch", InstanceType: "t", Count: 2, Autoscaling: autoscaling}

	for name, testCase := range map[string]struct {
		request any
		empty   any
		want    map[string]any
	}{
		"hetzner": {
			CreateHetznerClusterRequest{CNI: "cilium", CNIFeatures: features, K3sDisabledComponents: []string{"traefik"},
				NodeGroups:     []CreateNodeGroupRequest{{Name: "batch", InstanceType: "t", Count: 2, Autoscaling: autoscaling}},
				GitopsProvider: &provider, GitopsWorkspace: &workspace, GitopsRepoSlug: &slug, GitopsBranch: &branch},
			CreateHetznerClusterRequest{},
			map[string]any{"cni": "cilium", "cni_features": map[string]any{"hubble": true}, "k3s_disabled_components": []any{"traefik"},
				"node_groups": []any{map[string]any{"name": "batch", "instance_type": "t", "count": float64(2),
					"autoscaling": map[string]any{"enabled": true, "min_count": float64(1), "max_count": float64(4)}}},
				"gitops_provider": "bitbucket_cloud", "gitops_workspace": "acme", "gitops_repo_slug": "platform", "gitops_branch": "main"},
		},
		"ovh": {
			CreateOvhClusterRequest{CNI: "calico", CNIFeatures: features, NodeGroups: []AddNodeGroupRequest{nodeGroup}, GitopsProvider: &provider},
			CreateOvhClusterRequest{},
			map[string]any{"cni": "calico", "cni_features": map[string]any{"hubble": true}, "gitops_provider": "bitbucket_cloud"},
		},
		"upcloud": {
			CreateUpcloudClusterRequest{CNIFeatures: features, K3sDisabledComponents: []string{"servicelb"}, GitopsRepoSlug: &slug},
			CreateUpcloudClusterRequest{},
			map[string]any{"cni_features": map[string]any{"hubble": true}, "k3s_disabled_components": []any{"servicelb"}, "gitops_repo_slug": "platform"},
		},
		"digitalocean": {
			CreateDigitaloceanClusterRequest{CNI: "flannel", NodeGroups: []AddNodeGroupRequest{nodeGroup}, GitopsWorkspace: &workspace},
			CreateDigitaloceanClusterRequest{},
			map[string]any{"cni": "flannel", "gitops_workspace": "acme"},
		},
		"scaleway": {
			CreateScalewayClusterRequest{CNIFeatures: features, K3sDisabledComponents: []string{"traefik"}, GitopsProvider: &provider},
			CreateScalewayClusterRequest{},
			map[string]any{"cni_features": map[string]any{"hubble": true}, "k3s_disabled_components": []any{"traefik"}, "gitops_provider": "bitbucket_cloud"},
		},
		"aws": {
			CreateAwsClusterRequest{GitopsProvider: &provider, GitopsWorkspace: &workspace, GitopsRepoSlug: &slug},
			CreateAwsClusterRequest{},
			map[string]any{"gitops_provider": "bitbucket_cloud", "gitops_workspace": "acme", "gitops_repo_slug": "platform"},
		},
		"ankracloud": {
			CreateAnkraCloudClusterRequest{CNIFeatures: features, K3sDisabledComponents: []string{"metrics-server"}, GitopsProvider: &provider},
			CreateAnkraCloudClusterRequest{},
			map[string]any{"cni_features": map[string]any{"hubble": true}, "k3s_disabled_components": []any{"metrics-server"}, "gitops_provider": "bitbucket_cloud"},
		},
		"proxmox": {
			CreateProxmoxClusterRequest{K3sDisabledComponents: []string{"traefik"},
				NodeGroups: []CreateNodeGroupRequest{{Name: "batch", InstanceType: "px-medium", Count: 3}}},
			CreateProxmoxClusterRequest{},
			map[string]any{"k3s_disabled_components": []any{"traefik"},
				"node_groups": []any{map[string]any{"name": "batch", "instance_type": "px-medium", "count": float64(3)}}},
		},
		"morpheus": {
			CreateMorpheusClusterRequest{K3sDisabledComponents: []string{"traefik"},
				NodeGroups: []CreateMorpheusNodeGroupRequest{{Name: "batch", PlanID: 42, Count: 2, Labels: map[string]string{"a": "b"}}}},
			CreateMorpheusClusterRequest{},
			map[string]any{"k3s_disabled_components": []any{"traefik"},
				"node_groups": []any{map[string]any{"name": "batch", "plan_id": float64(42), "count": float64(2), "labels": map[string]any{"a": "b"}}}},
		},
	} {
		t.Run(name, func(subtest *testing.T) {
			body := marshalToMap(subtest, testCase.request)
			for member, want := range testCase.want {
				if !reflect.DeepEqual(body[member], want) {
					subtest.Errorf("%s = %v, want %v", member, body[member], want)
				}
			}
			empty := marshalToMap(subtest, testCase.empty)
			for _, member := range []string{"cni_features", "k3s_disabled_components", "node_groups", "gitops_provider",
				"gitops_workspace", "gitops_repo_slug", "gitops_branch"} {
				if value, present := empty[member]; present {
					subtest.Errorf("an unset %s is sent as %v", member, value)
				}
			}
		})
	}

	added := marshalToMap(t, nodeGroup)
	if !reflect.DeepEqual(added["autoscaling"], map[string]any{"enabled": true, "min_count": float64(1), "max_count": float64(4)}) {
		t.Errorf("node-group add autoscaling = %v", added["autoscaling"])
	}
	if _, present := marshalToMap(t, AddNodeGroupRequest{Name: "a", InstanceType: "t", Count: 1})["autoscaling"]; present {
		t.Error("an add without autoscaling sends an autoscaling member")
	}
}
