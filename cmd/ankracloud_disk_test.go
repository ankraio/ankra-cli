package cmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestAnkraCloudCreateAndPreflightSendTheDiskSizes(t *testing.T) {
	mock := &ankraCloudClusterMock{preflightResult: client.AnkraCloudPreflightResult{CanProceed: true}}
	diskArguments := []string{"--bastion-disk-gib", "10", "--control-plane-disk-gib", "40",
		"--etcd-disk-gib", "20", "--worker-disk-gib", "60",
		"--bastion-disk-tier", "standard", "--control-plane-disk-tier", "maxiops",
		"--etcd-disk-tier", "hdd", "--worker-disk-tier", " Local-NVMe "}
	for _, verb := range []string{"create", "preflight"} {
		arguments := append(append([]string{verb}, ankraCloudRequiredCreateArguments...), diskArguments...)
		if output, runError := runAnkraCloudCommand(t, mock, arguments...); runError != nil {
			t.Fatalf("%s: %v\n%s", verb, runError, output)
		}
	}
	for _, request := range []client.CreateAnkraCloudClusterRequest{mock.createRequests[0], mock.preflightRequests[0]} {
		if request.BastionDiskGibibytes != 10 || request.ControlPlaneDiskGibibytes != 40 ||
			request.EtcdDiskGibibytes != 20 || request.WorkerDiskGibibytes != 60 ||
			request.BastionDiskTier != "standard" || request.ControlPlaneDiskTier != "maxiops" ||
			request.EtcdDiskTier != "hdd" || request.WorkerDiskTier != "local-nvme" {
			t.Fatalf("request = %+v", request)
		}
	}
}

func TestAnkraCloudCreateOmitsUnsetDiskSizes(t *testing.T) {
	mock := &ankraCloudClusterMock{}
	if _, runError := runAnkraCloudCommand(t, mock, append([]string{"create"}, ankraCloudRequiredCreateArguments...)...); runError != nil {
		t.Fatalf("create: %v", runError)
	}
	body, marshalError := json.Marshal(mock.createRequests[0])
	if marshalError != nil {
		t.Fatal(marshalError)
	}
	if strings.Contains(string(body), "disk_") {
		t.Fatalf("an unset disk size or tier must be omitted so the plan's disk and the zone's tier apply: %s", body)
	}
}

func TestAnkraCloudCreateRefusesAnUnknownDiskTier(t *testing.T) {
	for _, verb := range []string{"create", "preflight"} {
		mock := &ankraCloudClusterMock{}
		arguments := append(append([]string{verb}, ankraCloudRequiredCreateArguments...), "--worker-disk-tier", "ceph")
		_, runError := runAnkraCloudCommand(t, mock, arguments...)
		if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "local-nvme, standard, maxiops, hdd") {
			t.Fatalf("%s: error = %v, want a usage error naming the tiers", verb, runError)
		}
		if len(mock.createRequests)+len(mock.preflightRequests) != 0 {
			t.Fatalf("%s: a request was sent", verb)
		}
	}
}

func TestAnkraCloudCreateRefusesAnInvalidDiskSize(t *testing.T) {
	for _, value := range []string{"0", "-5", "4097"} {
		mock := &ankraCloudClusterMock{}
		arguments := append(append([]string{"create"}, ankraCloudRequiredCreateArguments...), "--worker-disk-gib", value)
		_, runError := runAnkraCloudCommand(t, mock, arguments...)
		if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--worker-disk-gib") {
			t.Fatalf("--worker-disk-gib %s: error = %v, want a usage error naming the flag", value, runError)
		}
		if len(mock.createRequests) != 0 {
			t.Fatalf("--worker-disk-gib %s: a request was sent", value)
		}
	}
}

type nodeGroupAddDiskMock struct {
	kind       string
	gotRequest *client.AddNodeGroupRequest
}

func (m *nodeGroupAddDiskMock) GetClusterByID(clusterID string) (client.ClusterListItem, error) {
	return client.ClusterListItem{ID: clusterID, Kind: m.kind}, nil
}

func (m *nodeGroupAddDiskMock) record(request client.AddNodeGroupRequest) (*client.AddNodeGroupResult, bool, error) {
	m.gotRequest = &request
	return &client.AddNodeGroupResult{GroupName: request.Name, Count: request.Count}, false, nil
}

func (m *nodeGroupAddDiskMock) ListAnkraCloudClusterPlans(clusterID string) (*client.AnkraCloudCatalogResult, error) {
	return &client.AnkraCloudCatalogResult{Plans: []client.AnkraCloudPlan{{Name: "starter-16c-32g"}}}, nil
}

// ListAwsClusterInstanceTypes answers the stock check node-group add runs
// on AWS before it sends anything (instance_type_check.go).
func (m *nodeGroupAddDiskMock) ListAwsClusterInstanceTypes(string) (*client.AwsInstanceTypesCatalog, error) {
	return &client.AwsInstanceTypesCatalog{InstanceTypes: []client.AwsInstanceType{{Name: "starter-16c-32g"}}}, nil
}

func (m *nodeGroupAddDiskMock) AddAnkraCloudNodeGroup(_ context.Context, _ string, request client.AddNodeGroupRequest,
	_ bool) (*client.AddNodeGroupResult, bool, error) {
	return m.record(request)
}

func (m *nodeGroupAddDiskMock) AddAwsNodeGroup(_ context.Context, _ string, request client.AddNodeGroupRequest,
	_ bool) (*client.AddNodeGroupResult, bool, error) {
	return m.record(request)
}

func (m *nodeGroupAddDiskMock) AddHetznerNodeGroup(_ context.Context, _ string, request client.AddNodeGroupRequest,
	_ bool) (*client.AddNodeGroupResult, bool, error) {
	return m.record(request)
}

func runNodeGroupAddWithDisk(t *testing.T, mock *nodeGroupAddDiskMock, extra ...string) error {
	t.Helper()
	writeSelectedClusterJSON(t)
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, clusterNodeGroupAddCmd) })
	var runError error
	_ = captureStdout(t, func() {
		arguments := append([]string{"cluster", "node-group", "add", testClusterID, "--name", "ci",
			"--instance-type", "starter-16c-32g", "--wait"}, extra...)
		_, runError = executeCommand(arguments...)
	})
	return runError
}

func TestClusterNodeGroupAddSendsTheDiskSizeOnAnkraCloud(t *testing.T) {
	mock := &nodeGroupAddDiskMock{kind: "ankracloud"}
	if runError := runNodeGroupAddWithDisk(t, mock, "--disk-gib", "30", "--disk-tier", "local-nvme"); runError != nil {
		t.Fatalf("add: %v", runError)
	}
	if mock.gotRequest == nil || mock.gotRequest.DiskGibibytes != 30 || mock.gotRequest.DiskTier != "local-nvme" {
		t.Fatalf("request = %+v", mock.gotRequest)
	}
}

func TestClusterNodeGroupAddOmitsAnUnsetDiskSize(t *testing.T) {
	mock := &nodeGroupAddDiskMock{kind: "ankracloud"}
	if runError := runNodeGroupAddWithDisk(t, mock); runError != nil {
		t.Fatalf("add: %v", runError)
	}
	body, _ := json.Marshal(mock.gotRequest)
	if strings.Contains(string(body), "disk_") {
		t.Fatalf("an unset disk size or tier must be omitted: %s", body)
	}
}

func TestClusterNodeGroupAddRefusesTheDiskSizeOffAnkraCloud(t *testing.T) {
	mock := &nodeGroupAddDiskMock{kind: "hetzner"}
	runError := runNodeGroupAddWithDisk(t, mock, "--disk-gib", "30")
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "only on Ankra Cloud") {
		t.Fatalf("error = %v, want a usage error", runError)
	}
	if mock.gotRequest != nil {
		t.Fatalf("a request was sent: %+v", mock.gotRequest)
	}
}

func TestClusterNodeGroupAddRefusesTheDiskTierOffAnkraCloud(t *testing.T) {
	mock := &nodeGroupAddDiskMock{kind: "hetzner"}
	runError := runNodeGroupAddWithDisk(t, mock, "--disk-tier", "local-nvme")
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "only on Ankra Cloud") {
		t.Fatalf("error = %v, want a usage error", runError)
	}
	if mock.gotRequest != nil {
		t.Fatalf("a request was sent: %+v", mock.gotRequest)
	}
}

func TestClusterNodeGroupAddRefusesAnUnknownDiskTier(t *testing.T) {
	mock := &nodeGroupAddDiskMock{kind: "ankracloud"}
	runError := runNodeGroupAddWithDisk(t, mock, "--disk-tier", "ceph")
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--disk-tier") {
		t.Fatalf("error = %v, want a usage error", runError)
	}
	if mock.gotRequest != nil {
		t.Fatalf("a request was sent: %+v", mock.gotRequest)
	}
}

func TestClusterNodeGroupAddRefusesAnInvalidDiskSize(t *testing.T) {
	mock := &nodeGroupAddDiskMock{kind: "ankracloud"}
	runError := runNodeGroupAddWithDisk(t, mock, "--disk-gib", "0")
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--disk-gib") {
		t.Fatalf("error = %v, want a usage error", runError)
	}
	if mock.gotRequest != nil {
		t.Fatalf("a request was sent: %+v", mock.gotRequest)
	}
}

func TestNodeGroupDiskSuffix(t *testing.T) {
	if suffix := nodeGroupDiskSuffix(client.NodeGroupInfo{}); suffix != "" {
		t.Fatalf("suffix = %q", suffix)
	}
	cases := []struct {
		nodeGroup client.NodeGroupInfo
		want      string
	}{
		{client.NodeGroupInfo{DiskGibibytes: 30}, "  disk=30GiB"},
		{client.NodeGroupInfo{DiskTier: "local-nvme"}, "  disk=local-nvme"},
		{client.NodeGroupInfo{DiskGibibytes: 30, DiskTier: "maxiops"}, "  disk=30GiB/maxiops"},
		{client.NodeGroupInfo{DiskGibibytes: 100, DiskType: "gp2"}, "  disk=100GiB/gp2"},
		{client.NodeGroupInfo{DiskGibibytes: 40}, "  disk=40GiB"},
	}
	for _, testCase := range cases {
		if suffix := nodeGroupDiskSuffix(testCase.nodeGroup); suffix != testCase.want {
			t.Fatalf("suffix = %q, want %q", suffix, testCase.want)
		}
	}

}

// AWS node groups take a root volume size and an EBS type at add
// (ankra-ujbj6s.23): the size within the platform's 20-2000 GiB, the type gp3
// or gp2, and neither Ankra Cloud's storage tier nor a size the platform
// would refuse is sent.
func TestClusterNodeGroupAddSendsTheRootVolumeOnAws(t *testing.T) {
	mock := &nodeGroupAddDiskMock{kind: "aws"}
	if runError := runNodeGroupAddWithDisk(t, mock, "--disk-gib", "200", "--disk-type", " GP2 "); runError != nil {
		t.Fatalf("add: %v", runError)
	}
	if mock.gotRequest == nil || mock.gotRequest.DiskGibibytes != 200 || mock.gotRequest.DiskType != "gp2" ||
		mock.gotRequest.DiskTier != "" {
		t.Fatalf("request = %+v", mock.gotRequest)
	}
	body, _ := json.Marshal(mock.gotRequest)
	if !strings.Contains(string(body), `"disk_type":"gp2"`) || strings.Contains(string(body), "disk_tier") {
		t.Fatalf("body = %s", body)
	}
}

func TestClusterNodeGroupAddRefusesWhatAnAwsRootVolumeCannotBe(t *testing.T) {
	for name, testCase := range map[string]struct {
		arguments []string
		want      string
	}{
		"a size below the floor":   {[]string{"--disk-gib", "10"}, "between 20 and 2000"},
		"a size above the ceiling": {[]string{"--disk-gib", "3000"}, "between 20 and 2000"},
		"an io1 volume":            {[]string{"--disk-type", "io1"}, "gp3, gp2"},
		"an Ankra Cloud tier":      {[]string{"--disk-tier", "maxiops"}, "On AWS choose --disk-type"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &nodeGroupAddDiskMock{kind: "aws"}
			runError := runNodeGroupAddWithDisk(t, mock, testCase.arguments...)
			if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), testCase.want) {
				t.Fatalf("error = %v, want a usage error naming %q", runError, testCase.want)
			}
			if mock.gotRequest != nil {
				t.Fatalf("a request was sent: %+v", mock.gotRequest)
			}
		})
	}
}

func TestClusterNodeGroupAddRefusesTheDiskTypeOffAws(t *testing.T) {
	for _, kind := range []string{"ankracloud", "hetzner"} {
		mock := &nodeGroupAddDiskMock{kind: kind}
		runError := runNodeGroupAddWithDisk(t, mock, "--disk-type", "gp3")
		if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--disk-type") {
			t.Fatalf("%s: error = %v, want a usage error", kind, runError)
		}
		if mock.gotRequest != nil {
			t.Fatalf("%s: a request was sent: %+v", kind, mock.gotRequest)
		}
	}
}

func TestNodeGroupAddAvailabilityZoneHelpNamesAws(t *testing.T) {
	usage := clusterNodeGroupAddCmd.Flags().Lookup("availability-zone").Usage
	if !strings.Contains(usage, "AWS") || !strings.Contains(usage, "OVH 3-AZ") {
		t.Fatalf("--availability-zone help = %q, want it to name OVH 3-AZ regions and AWS", usage)
	}
}
