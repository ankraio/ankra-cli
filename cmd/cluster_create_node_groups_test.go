package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// createParityMock records the body every self-managed create sends, as the
// platform decodes it: the request marshalled to JSON.
type createParityMock struct {
	body  map[string]any
	calls int
}

func (mock *createParityMock) record(request any) {
	mock.calls++
	encoded, _ := json.Marshal(request)
	mock.body = map[string]any{}
	_ = json.Unmarshal(encoded, &mock.body)
}

func (mock *createParityMock) CreateHetznerCluster(request client.CreateHetznerClusterRequest) (*client.CreateHetznerClusterResponse, error) {
	mock.record(request)
	return &client.CreateHetznerClusterResponse{ClusterID: testClusterID, Name: request.Name}, nil
}

func (mock *createParityMock) CreateOvhCluster(request client.CreateOvhClusterRequest) (*client.CreateOvhClusterResponse, error) {
	mock.record(request)
	return &client.CreateOvhClusterResponse{ClusterID: testClusterID, Name: request.Name}, nil
}

func (mock *createParityMock) CreateUpcloudCluster(request client.CreateUpcloudClusterRequest) (*client.CreateUpcloudClusterResponse, error) {
	mock.record(request)
	return &client.CreateUpcloudClusterResponse{ClusterID: testClusterID, Name: request.Name}, nil
}

func (mock *createParityMock) CreateDigitaloceanCluster(request client.CreateDigitaloceanClusterRequest) (*client.CreateDigitaloceanClusterResponse, error) {
	mock.record(request)
	return &client.CreateDigitaloceanClusterResponse{ClusterID: testClusterID, Name: request.Name}, nil
}

func (mock *createParityMock) CreateScalewayCluster(request client.CreateScalewayClusterRequest) (*client.CreateScalewayClusterResponse, error) {
	mock.record(request)
	return &client.CreateScalewayClusterResponse{ClusterID: testClusterID, Name: request.Name}, nil
}

func (mock *createParityMock) CreateAwsCluster(request client.CreateAwsClusterRequest) (*client.CreateAwsClusterResponse, error) {
	mock.record(request)
	return &client.CreateAwsClusterResponse{ClusterID: testClusterID, Name: request.Name}, nil
}

func (mock *createParityMock) CreateAnkraCloudCluster(request client.CreateAnkraCloudClusterRequest) (*client.CreateAnkraCloudClusterResponse, error) {
	mock.record(request)
	return &client.CreateAnkraCloudClusterResponse{ClusterID: testClusterID, Name: request.Name}, nil
}

func (mock *createParityMock) CreateProxmoxCluster(request client.CreateProxmoxClusterRequest) (*client.CreateProxmoxClusterResponse, error) {
	mock.record(request)
	return &client.CreateProxmoxClusterResponse{ClusterID: testClusterID, Name: request.Name}, nil
}

func (mock *createParityMock) CreateMorpheusCluster(request client.CreateMorpheusClusterRequest) (*client.CreateMorpheusClusterResponse, error) {
	mock.record(request)
	return &client.CreateMorpheusClusterResponse{ClusterID: testClusterID, Name: request.Name}, nil
}

// createParityCase is one provider's create: the command, the arguments a
// valid create needs, and its node-group rules.
type createParityCase struct {
	provider string
	command  *cobra.Command
	required []string
	rules    createNodeGroupRules
	// size is the --node-group size pair, and sizeJSON the member and value
	// it lands on.
	size     string
	sizeJSON [2]any
	// workerCountSent is whether the create sends worker_count even when the
	// flag is left out (the int, non-pointer requests).
	workerCountSent bool
	// cniFeatures and gitops are whether the create's request carries them.
	cniFeatures bool
	gitops      bool
}

func createParityCases() []createParityCase {
	instanceType := [2]any{"instance_type", "type-a"}
	return []createParityCase{
		{provider: "hetzner", command: hetznerCreateCmd, rules: hetznerNodeGroupRules,
			required: []string{"--name", "prod", "--credential-id", "cred", "--location", "fsn1"},
			size:     "instance-type=type-a", sizeJSON: instanceType, workerCountSent: true, cniFeatures: true, gitops: true},
		{provider: "ovh", command: ovhCreateCmd, rules: ovhNodeGroupRules,
			required: []string{"--name", "prod", "--credential-id", "cred", "--region", "GRA11"},
			size:     "instance-type=type-a", sizeJSON: instanceType, workerCountSent: true, cniFeatures: true, gitops: true},
		{provider: "upcloud", command: upcloudCreateCmd, rules: upcloudNodeGroupRules,
			required: []string{"--name", "prod", "--credential-id", "cred", "--zone", "fi-hel1"},
			size:     "instance-type=type-a", sizeJSON: instanceType, workerCountSent: true, cniFeatures: true, gitops: true},
		{provider: "digitalocean", command: digitaloceanCreateCmd, rules: digitaloceanNodeGroupRules,
			required: []string{"--name", "prod", "--credential-id", "cred", "--region", "fra1"},
			size:     "instance-type=type-a", sizeJSON: instanceType, workerCountSent: true, cniFeatures: true, gitops: true},
		{provider: "scaleway", command: scalewayCreateCmd, rules: scalewayNodeGroupRules,
			required: []string{"--name", "prod", "--credential-id", "cred", "--region", "fr-par", "--zone", "fr-par-1"},
			size:     "instance-type=type-a", sizeJSON: instanceType, cniFeatures: true, gitops: true},
		{provider: "aws", command: awsCreateCmd, rules: awsNodeGroupRules,
			required: []string{"--name", "prod", "--credential-id", "cred", "--region", "eu-north-1"},
			size:     "instance-type=type-a", sizeJSON: instanceType, cniFeatures: true, gitops: true},
		{provider: "ankracloud", command: ankraCloudCreateCmd, rules: ankraCloudNodeGroupRules,
			required: []string{"--name", "prod", "--zone", "fi-hel1", "--bastion-plan", "b1", "--control-plane-plan", "c1"},
			size:     "instance-type=type-a", sizeJSON: instanceType, cniFeatures: true, gitops: true},
		{provider: "proxmox", command: proxmoxCreateCmd, rules: proxmoxNodeGroupRules,
			required: []string{"--name", "prod", "--credential-id", "cred", "--node", "pve1", "--bridge", "vmbr0"},
			size:     "instance-type=type-a", sizeJSON: instanceType, workerCountSent: true, gitops: true},
		{provider: "morpheus", command: morpheusCreateCmd, rules: morpheusNodeGroupRules,
			required: []string{"--name", "prod", "--credential-id", "cred", "--group-id", "1", "--cloud-id", "2",
				"--network-id", "3", "--layout-id", "4", "--bastion-plan-id", "5", "--control-plane-plan-id", "6", "--worker-plan-id", "7"},
			size: "plan-id=42", sizeJSON: [2]any{"plan_id", float64(42)}, workerCountSent: true, gitops: true},
	}
}

// createParityCaseFor is one provider's case.
func createParityCaseFor(t *testing.T, provider string) createParityCase {
	t.Helper()
	for _, testCase := range createParityCases() {
		if testCase.provider == provider {
			return testCase
		}
	}
	t.Fatalf("no create case for %s", provider)
	return createParityCase{}
}

// runCreateParity runs one provider's create with its required arguments and
// extra, against mock.
func runCreateParity(t *testing.T, mock *createParityMock, testCase createParityCase, extra ...string) error {
	t.Helper()
	resetTreeFlags(t, testCase.command)
	t.Cleanup(func() { resetTreeFlags(t, testCase.command) })
	arguments := append([]string{"cluster", testCase.provider, "create"}, testCase.required...)
	arguments = append(arguments, extra...)
	var runError error
	_ = captureStdout(t, func() {
		_, runError = runWithInput(t, mock, "", arguments...)
	})
	return runError
}

// expectCreateRefused checks a create was refused with exit 2 and sent nothing.
func expectCreateRefused(t *testing.T, mock *createParityMock, runError error, want string) {
	t.Helper()
	if runError == nil {
		t.Fatalf("the create was not refused, want an error saying %q", want)
	}
	if code := exitCodeFor(runError); code != exitUsage {
		t.Errorf("exit code = %d, want %d (usage): %v", code, exitUsage, runError)
	}
	if !strings.Contains(runError.Error(), want) {
		t.Errorf("error = %q, want it to say %q", runError, want)
	}
	if mock.calls != 0 {
		t.Errorf("a refused create was sent anyway: %v", mock.body)
	}
}

func bodyNodeGroups(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	raw, present := body["node_groups"].([]any)
	if !present {
		t.Fatalf("node_groups missing from the body: %v", body)
	}
	groups := make([]map[string]any, 0, len(raw))
	for _, entry := range raw {
		groups = append(groups, entry.(map[string]any))
	}
	return groups
}

// Every create that takes node groups sends them with one flag syntax, and the
// groups replace the default pool: its count and size leave the request.
func TestCreateSendsNodeGroups(t *testing.T) {
	for _, testCase := range createParityCases() {
		t.Run(testCase.provider, func(subtest *testing.T) {
			mock := &createParityMock{}
			second := "name=batch," + testCase.size + ",count=3"
			if testCase.rules.autoscaling {
				second = "name=batch," + testCase.size + ",min=2,max=4"
			}
			if runError := runCreateParity(subtest, mock, testCase,
				"--node-group", "name=general,"+testCase.size+",count=2,label=team=platform,label=tier=web,taint=dedicated=general:NoExecute,taint=spot",
				"--node-group", second,
			); runError != nil {
				subtest.Fatalf("create: %v", runError)
			}
			groups := bodyNodeGroups(subtest, mock.body)
			if len(groups) != 2 {
				subtest.Fatalf("node_groups = %v, want two", groups)
			}
			general, batch := groups[0], groups[1]
			if general["name"] != "general" || general[testCase.sizeJSON[0].(string)] != testCase.sizeJSON[1] || general["count"] != float64(2) {
				subtest.Errorf("first group = %v", general)
			}
			if !reflect.DeepEqual(general["labels"], map[string]any{"team": "platform", "tier": "web"}) {
				subtest.Errorf("labels = %v", general["labels"])
			}
			wantTaints := []any{
				map[string]any{"key": "dedicated", "value": "general", "effect": "NoExecute"},
				map[string]any{"key": "spot", "value": "", "effect": "NoSchedule"},
			}
			if !reflect.DeepEqual(general["taints"], wantTaints) {
				subtest.Errorf("taints = %v, want %v", general["taints"], wantTaints)
			}
			if _, hasAutoscaling := general["autoscaling"]; hasAutoscaling {
				subtest.Errorf("a group without min and max must not autoscale: %v", general)
			}
			if testCase.rules.autoscaling {
				// count left out starts the group at min.
				if batch["count"] != float64(2) || !reflect.DeepEqual(batch["autoscaling"],
					map[string]any{"enabled": true, "min_count": float64(2), "max_count": float64(4)}) {
					subtest.Errorf("autoscaling group = %v", batch)
				}
			} else if batch["count"] != float64(3) {
				subtest.Errorf("second group = %v", batch)
			}
			workerCount, sent := mock.body["worker_count"]
			if testCase.workerCountSent && workerCount != float64(0) {
				subtest.Errorf("worker_count = %v, want 0 beside node groups", workerCount)
			}
			if !testCase.workerCountSent && sent {
				subtest.Errorf("worker_count = %v, want it left out beside node groups", workerCount)
			}
			for _, member := range []string{"worker_server_type", "worker_flavor_id", "worker_plan", "worker_size", "worker_type", "worker_instance_type"} {
				if value, present := mock.body[member]; present {
					subtest.Errorf("%s = %v, want it left out beside node groups", member, value)
				}
			}
		})
	}
}

// The keys only some providers honour at create reach their members there.
func TestCreateSendsProviderNodeGroupKeys(t *testing.T) {
	userDataPath := filepath.Join(t.TempDir(), "user-data.yaml")
	if writeError := os.WriteFile(userDataPath, []byte("#cloud-config\nruncmd: [true]\n"), 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	for _, testCase := range []struct {
		provider string
		spec     string
		want     map[string]any
	}{
		{"ovh", "availability-zone=eu-west-par-b,user-data-file=" + userDataPath,
			map[string]any{"availability_zone": "eu-west-par-b", "user_data": "#cloud-config\nruncmd: [true]\n"}},
		{"upcloud", "zone=fi-hel2", map[string]any{"zone": "fi-hel2"}},
		{"aws", "availability-zone=eu-north-1b", map[string]any{"availability_zone": "eu-north-1b"}},
		{"ankracloud", "disk-gib=200,disk-tier=Local-NVMe", map[string]any{"disk_gibibytes": float64(200), "disk_tier": "local-nvme"}},
	} {
		t.Run(testCase.provider, func(subtest *testing.T) {
			mock := &createParityMock{}
			if runError := runCreateParity(subtest, mock, createParityCaseFor(subtest, testCase.provider),
				"--node-group", "name=pinned,instance-type=type-a,"+testCase.spec); runError != nil {
				subtest.Fatalf("create: %v", runError)
			}
			group := bodyNodeGroups(subtest, mock.body)[0]
			for member, want := range testCase.want {
				if group[member] != want {
					subtest.Errorf("%s = %v, want %v", member, group[member], want)
				}
			}
		})
	}
}

// Everything the platform would refuse about a group is refused before the
// create is sent, with exit 2.
func TestCreateRefusesBadNodeGroups(t *testing.T) {
	tooMany := []string{}
	for index := 0; index < 3; index++ {
		tooMany = append(tooMany, "--node-group", "name=group-"+string(rune('a'+index))+",instance-type=t,count=40")
	}
	for name, testCase := range map[string]struct {
		provider  string
		arguments []string
		want      string
	}{
		"an unknown key":          {"hetzner", []string{"--node-group", "name=a,instance-type=t,colour=red"}, `unknown key "colour"`},
		"another provider's key":  {"hetzner", []string{"--node-group", "name=a,instance-type=t,availability-zone=x"}, `unknown key "availability-zone"`},
		"no name":                 {"ovh", []string{"--node-group", "instance-type=t"}, "it needs a name"},
		"no size":                 {"upcloud", []string{"--node-group", "name=a,count=2"}, "it needs a node size: write instance-type"},
		"no Morpheus plan":        {"morpheus", []string{"--node-group", "name=a,instance-type=t"}, `unknown key "instance-type"`},
		"a bad Morpheus plan":     {"morpheus", []string{"--node-group", "name=a,plan-id=zero"}, "is not a service plan id"},
		"a name no node can have": {"digitalocean", []string{"--node-group", "name=Web_1,instance-type=t"}, "lowercase letters, digits and hyphens"},
		"a key with no value":     {"scaleway", []string{"--node-group", "name=a,instance-type="}, "instance-type has no value"},
		"a key given twice":       {"aws", []string{"--node-group", "name=a,instance-type=t,count=1,count=2"}, "count is given twice"},
		"a count that is no number": {"ankracloud", []string{"--node-group", "name=a,instance-type=t,count=two"},
			`count "two" is not a whole number`},
		"a negative count":         {"aws", []string{"--node-group", "name=a,instance-type=t,count=-1"}, "outside 0 to 100"},
		"a count over the bound":   {"ovh", []string{"--node-group", "name=a,instance-type=t,count=101"}, "outside 0 to 100"},
		"an empty bounded group":   {"hetzner", []string{"--node-group", "name=a,instance-type=t,count=0"}, "outside 1 to 50"},
		"a Proxmox group over 50":  {"proxmox", []string{"--node-group", "name=a,instance-type=t,count=51"}, "outside 1 to 50"},
		"two groups of one name":   {"upcloud", []string{"--node-group", "name=a,instance-type=t", "--node-group", "name=a,instance-type=u"}, `name the group "a"`},
		"more than 100 workers":    {"aws", tooMany, "add up to 120 nodes"},
		"min without max":          {"hetzner", []string{"--node-group", "name=a,instance-type=t,min=1"}, "min and max go together"},
		"a zero floor at create":   {"scaleway", []string{"--node-group", "name=a,instance-type=t,min=0,max=3"}, "floor of at least 1"},
		"max below min":            {"digitalocean", []string{"--node-group", "name=a,instance-type=t,min=3,max=2"}, "max 2 is below min 3"},
		"max over 100":             {"ankracloud", []string{"--node-group", "name=a,instance-type=t,min=1,max=101"}, "above 100"},
		"a count outside min, max": {"ovh", []string{"--node-group", "name=a,instance-type=t,count=6,min=1,max=4"}, "outside the autoscaling bounds"},
		"autoscaling on Proxmox":   {"proxmox", []string{"--node-group", "name=a,instance-type=t,min=1,max=3"}, "Proxmox VE node groups cannot autoscale"},
		"autoscaling on Morpheus":  {"morpheus", []string{"--node-group", "name=a,plan-id=3,min=1,max=3"}, "HPE Morpheus node groups cannot autoscale"},
		"a taint effect that does not exist": {"hetzner", []string{"--node-group", "name=a,instance-type=t,taint=gpu=true:Never"},
			`effect "Never"`},
		"a label without a value": {"hetzner", []string{"--node-group", "name=a,instance-type=t,label=gpu"}, "key=value"},
		"a label twice":           {"hetzner", []string{"--node-group", "name=a,instance-type=t,label=gpu=a,label=gpu=b"}, "given twice"},
		"a sandbox group on k3s": {"aws", []string{"--distribution", "k3s", "--node-group",
			"name=a,instance-type=t,label=ankra.cloud/sandbox-runtime=gvisor"}, "kubeadm clusters only"},
		"a disk too large":      {"ankracloud", []string{"--node-group", "name=a,instance-type=t,disk-gib=5000"}, "from 1 to 4096"},
		"a disk tier unknown":   {"ankracloud", []string{"--node-group", "name=a,instance-type=t,disk-tier=ssd"}, "must be one of"},
		"a user data file gone": {"ovh", []string{"--node-group", "name=a,instance-type=t,user-data-file=/nonexistent/ud"}, "--user-data-file"},
	} {
		t.Run(name, func(subtest *testing.T) {
			mock := &createParityMock{}
			runError := runCreateParity(subtest, mock, createParityCaseFor(subtest, testCase.provider), testCase.arguments...)
			expectCreateRefused(subtest, mock, runError, testCase.want)
		})
	}
}

// Node groups replace the default pool, so the flags that size it are
// refused beside them; --worker-count 0 says the same as the groups and is
// taken. Without groups a kubeadm cluster needs a worker, a k3s one does not.
func TestCreateAppliesTheWorkerAndNodeGroupRule(t *testing.T) {
	for _, testCase := range createParityCases() {
		t.Run(testCase.provider, func(subtest *testing.T) {
			group := "name=a," + testCase.size
			for _, workerFlag := range testCase.rules.workerFlags {
				value := "x"
				switch workerFlag {
				case "worker-count":
					value = "2"
				case "worker-disk-gib":
					value = "40"
				case "worker-disk-tier":
					value = "standard"
				}
				mock := &createParityMock{}
				runError := runCreateParity(subtest, mock, testCase, "--node-group", group, "--"+workerFlag, value)
				expectCreateRefused(subtest, mock, runError, "--"+workerFlag+" size the default worker pool, which --node-group replaces")
			}

			mock := &createParityMock{}
			if runError := runCreateParity(subtest, mock, testCase, "--node-group", group, "--worker-count", "0"); runError != nil {
				subtest.Errorf("--worker-count 0 beside a node group: %v", runError)
			}

			kubeadm := &createParityMock{}
			runError := runCreateParity(subtest, kubeadm, testCase, "--distribution", "kubeadm", "--worker-count", "0")
			expectCreateRefused(subtest, kubeadm, runError, "--worker-count 0 leaves a kubeadm cluster no node to run workloads on")

			negative := &createParityMock{}
			runError = runCreateParity(subtest, negative, testCase, "--distribution", "k3s", "--worker-count", "-1")
			expectCreateRefused(subtest, negative, runError, "--worker-count cannot be negative")

			k3s := &createParityMock{}
			if runError := runCreateParity(subtest, k3s, testCase, "--distribution", "k3s", "--worker-count", "0"); runError != nil {
				subtest.Errorf("a k3s cluster without workers: %v", runError)
			} else if k3s.body["worker_count"] != float64(0) {
				subtest.Errorf("worker_count = %v, want 0 sent", k3s.body["worker_count"])
			}
		})
	}
}

// --sandbox-nodes on AWS builds the same groups as on Ankra Cloud: the
// workers as a group of their own, and a group labelled for gVisor beside it.
func TestAwsCreateSendsSandboxNodes(t *testing.T) {
	aws := createParityCaseFor(t, "aws")
	mock := &createParityMock{}
	if runError := runCreateParity(t, mock, aws, "--worker-type", "m6i.large", "--worker-count", "2", "--sandbox-nodes", "1"); runError != nil {
		t.Fatalf("create: %v", runError)
	}
	groups := bodyNodeGroups(t, mock.body)
	want := []map[string]any{
		{"name": "workers", "instance_type": "m6i.large", "count": float64(2)},
		{"name": "sandbox", "instance_type": "m6i.large", "count": float64(1),
			"labels": map[string]any{"ankra.cloud/sandbox-runtime": "gvisor"}},
	}
	if !reflect.DeepEqual(groups, want) {
		t.Errorf("node_groups = %v, want %v", groups, want)
	}
	for _, member := range []string{"worker_count", "worker_type"} {
		if value, present := mock.body[member]; present {
			t.Errorf("%s = %v, want it left out once the workers are a group", member, value)
		}
	}

	sized := &createParityMock{}
	if runError := runCreateParity(t, sized, aws, "--worker-type", "m6i.large", "--sandbox-nodes", "2",
		"--sandbox-node-type", "c7i.xlarge"); runError != nil {
		t.Fatalf("create with --sandbox-node-type: %v", runError)
	}
	if sandbox := bodyNodeGroups(t, sized.body)[1]; sandbox["instance_type"] != "c7i.xlarge" || sandbox["count"] != float64(2) {
		t.Errorf("sandbox group = %v", sandbox)
	}

	// Beside named groups the sandbox group joins them.
	named := &createParityMock{}
	if runError := runCreateParity(t, named, aws, "--node-group", "name=build,instance-type=m6i.large,count=2",
		"--sandbox-nodes", "1", "--sandbox-node-type", "c7i.large"); runError != nil {
		t.Fatalf("create beside --node-group: %v", runError)
	}
	namedGroups := bodyNodeGroups(t, named.body)
	if len(namedGroups) != 2 || namedGroups[0]["name"] != "build" || namedGroups[1]["name"] != "sandbox" ||
		namedGroups[1]["instance_type"] != "c7i.large" {
		t.Errorf("node_groups = %v", namedGroups)
	}
}

// AWS refuses everything Ankra Cloud's --sandbox-nodes refuses, with exit 2.
func TestCreateRefusesBadSandboxNodes(t *testing.T) {
	for _, provider := range []string{"aws", "ankracloud"} {
		sizeFlag, workerSizeFlag := "--sandbox-node-type", "--worker-type"
		if provider == "ankracloud" {
			sizeFlag, workerSizeFlag = "--sandbox-node-plan", "--worker-plan"
		}
		for name, testCase := range map[string]struct {
			arguments []string
			want      string
		}{
			"on k3s":           {[]string{"--distribution", "k3s", workerSizeFlag, "w", "--sandbox-nodes", "1"}, "needs --distribution kubeadm"},
			"a negative count": {[]string{workerSizeFlag, "w", "--sandbox-nodes", "-1"}, "--sandbox-nodes cannot be negative"},
			"a size alone":     {[]string{sizeFlag, "s"}, sizeFlag + " needs --sandbox-nodes"},
			"no worker size":   {[]string{"--sandbox-nodes", "1"}, "--sandbox-nodes needs " + workerSizeFlag},
			"only sandbox nodes": {[]string{"--node-group", "name=idle,instance-type=t,count=0", "--sandbox-nodes", "1", sizeFlag, "s"},
				"needs workers beside it"},
			"beside groups without a size": {[]string{"--node-group", "name=build,instance-type=t", "--sandbox-nodes", "1"},
				"--sandbox-nodes beside --node-group needs " + sizeFlag},
			"a group of the sandbox's name": {[]string{"--node-group", "name=sandbox,instance-type=t", "--sandbox-nodes", "1", sizeFlag, "s"},
				`a --node-group is named "sandbox"`},
		} {
			t.Run(provider+"/"+name, func(subtest *testing.T) {
				mock := &createParityMock{}
				runError := runCreateParity(subtest, mock, createParityCaseFor(subtest, provider), testCase.arguments...)
				expectCreateRefused(subtest, mock, runError, testCase.want)
			})
		}
	}
}

// The help of every create names its own node-group syntax and the flags the
// groups replace.
func TestCreateNodeGroupHelp(t *testing.T) {
	for _, testCase := range createParityCases() {
		flag := testCase.command.Flags().Lookup("node-group")
		if flag == nil {
			t.Errorf("%s create has no --node-group", testCase.provider)
			continue
		}
		if !strings.Contains(flag.Usage, "name=<name>,"+testCase.rules.sizeKey+"=") ||
			!strings.Contains(flag.Usage, "--"+testCase.rules.workerFlags[0]) {
			t.Errorf("%s --node-group help = %q", testCase.provider, flag.Usage)
		}
		if testCase.rules.autoscaling != strings.Contains(flag.Usage, "min=<n>,max=<n>") {
			t.Errorf("%s --node-group help says autoscaling wrongly: %q", testCase.provider, flag.Usage)
		}
	}
	for _, command := range []*cobra.Command{awsCreateCmd, awsPreflightCmd} {
		for _, name := range []string{"sandbox-nodes", "sandbox-node-type", "node-group"} {
			if command.Flags().Lookup(name) == nil {
				t.Errorf("%s has no --%s", command.CommandPath(), name)
			}
		}
	}
	if usage := awsCreateCmd.Flags().Lookup("sandbox-node-type").Usage; !strings.Contains(usage, "--worker-type") {
		t.Errorf("--sandbox-node-type help = %q", usage)
	}
}
