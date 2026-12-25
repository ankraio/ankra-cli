package cmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

// providerAccessMock is one cluster of kind, its access details and its
// standalone VMs, and records the provider each call was routed to.
type providerAccessMock struct {
	kind      string
	access    client.ProviderClusterAccessInfo
	vms       []client.StandaloneVM
	provider  string
	removedVM string
	resizedVM string
	resizedTo string
	added     *client.AddStandaloneVMRequest
	abandoned string
}

func (m *providerAccessMock) GetClusterByID(clusterID string) (client.ClusterListItem, error) {
	return client.ClusterListItem{ID: clusterID, Name: "prod", Kind: m.kind}, nil
}

func (m *providerAccessMock) GetProviderClusterAccessInfo(provider, clusterID string) (*client.ProviderClusterAccessInfo, error) {
	m.provider = provider
	access := m.access
	return &access, nil
}

func (m *providerAccessMock) ListStandaloneVMs(provider, clusterID string) (*client.StandaloneVMList, error) {
	m.provider = provider
	return &client.StandaloneVMList{VMs: m.vms}, nil
}

func (m *providerAccessMock) AddStandaloneVM(ctx context.Context, provider, clusterID string, request client.AddStandaloneVMRequest, wait bool) (*client.AddStandaloneVMResult, bool, error) {
	m.provider = provider
	m.added = &request
	if !wait {
		return nil, true, nil
	}
	operationID := "op-add"
	return &client.AddStandaloneVMResult{ID: "vm-new", Name: request.Name, ServerName: "prod-vm-" + request.Name,
		InstanceType: request.InstanceType, Location: "fsn1", OperationID: &operationID}, false, nil
}

func (m *providerAccessMock) RemoveStandaloneVM(ctx context.Context, provider, clusterID, vmID string, wait bool) (*client.RemoveStandaloneVMResult, bool, error) {
	m.provider = provider
	m.removedVM = vmID
	return &client.RemoveStandaloneVMResult{ID: vmID, Name: "db"}, false, nil
}

func (m *providerAccessMock) ResizeStandaloneVM(ctx context.Context, provider, clusterID, vmID, instanceType string, wait bool) (*client.ResizeStandaloneVMResult, bool, error) {
	m.provider = provider
	m.resizedVM = vmID
	m.resizedTo = instanceType
	return &client.ResizeStandaloneVMResult{ID: vmID, Name: "db", InstanceType: instanceType}, false, nil
}

func (m *providerAccessMock) AbandonNodeGroupResize(ctx context.Context, provider, clusterID, groupName string, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	m.provider = provider
	m.abandoned = groupName
	return &client.UpdateNodeGroupResult{GroupName: groupName, Updated: 2}, false, nil
}

func TestClusterAccessInfoFillsTheProvidersLoginAccount(t *testing.T) {
	mock := &providerAccessMock{kind: "hetzner", access: client.ProviderClusterAccessInfo{
		BastionIP: stringPointer("198.51.100.7"), ControlPlaneIP: stringPointer("10.0.0.2"),
		ControlPlaneIPs: []string{"10.0.0.2", "10.0.0.3"}, ClusterName: stringPointer("prod"),
	}}
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, clusterAccessInfoCmd) })

	output, runError := executeCommand("cluster", "access-info", testClusterID)
	if runError != nil {
		t.Fatalf("access-info: %v", runError)
	}
	if mock.provider != "hetzner" {
		t.Fatalf("routed to %q, want the cluster's own provider", mock.provider)
	}
	for _, want := range []string{
		"Cluster:            prod (hetzner)",
		"Bastion SSH:        root@198.51.100.7:22",
		"Control plane IPs:  10.0.0.2, 10.0.0.3",
		"ssh -J root@198.51.100.7 root@10.0.0.2",
		"ssh -N -L 6443:10.0.0.2:6443 root@198.51.100.7",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("expected %q in:\n%s", want, output)
		}
	}
}

func TestClusterAccessInfoKeepsWhatThePlatformServes(t *testing.T) {
	// Scaleway's gateway answers on its own port and user; the platform's
	// values win over the defaults, in the text and in -o json.
	mock := &providerAccessMock{kind: "scaleway", access: client.ProviderClusterAccessInfo{
		BastionIP: stringPointer("192.0.2.4"), BastionHost: stringPointer("192.0.2.4"), BastionPort: 61000,
		BastionUser: "bastion", TargetUser: "root", ControlPlaneIP: stringPointer("172.16.0.2"),
		ControlPlaneIPs: []string{"172.16.0.2"},
	}}
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, clusterAccessInfoCmd) })

	output, runError := executeCommand("cluster", "access-info", testClusterID)
	if runError != nil {
		t.Fatalf("access-info: %v", runError)
	}
	for _, want := range []string{
		"ssh -J bastion@192.0.2.4:61000 root@172.16.0.2",
		"ssh -p 61000 -N -L 6443:172.16.0.2:6443 bastion@192.0.2.4",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("expected %q in:\n%s", want, output)
		}
	}

	resetTreeFlags(t, clusterAccessInfoCmd)
	mock.kind = "ovh"
	mock.access = client.ProviderClusterAccessInfo{BastionIP: stringPointer("203.0.113.9"),
		ControlPlaneIP: stringPointer("10.1.0.5"), ControlPlaneIPs: []string{"10.1.0.5"}}
	jsonOutput, jsonError := executeCommand("cluster", "access-info", testClusterID, "-o", "json")
	if jsonError != nil {
		t.Fatalf("access-info -o json: %v", jsonError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(jsonOutput), &decoded); decodeError != nil {
		t.Fatalf("-o json is not JSON: %v\n%s", decodeError, jsonOutput)
	}
	if decoded["bastion_user"] != "ubuntu" || decoded["target_user"] != "ubuntu" ||
		decoded["bastion_host"] != "203.0.113.9" || decoded["bastion_port"] != float64(22) {
		t.Fatalf("an OVH cluster's JSON must name the ubuntu account and port 22, got %v", decoded)
	}
}

func TestClusterAccessInfoWithoutAddressesShowsNoCommand(t *testing.T) {
	setMockClient(t, &providerAccessMock{kind: "proxmox"})
	t.Cleanup(func() { resetTreeFlags(t, clusterAccessInfoCmd) })
	output, runError := executeCommand("cluster", "access-info", testClusterID)
	if runError != nil {
		t.Fatalf("access-info: %v", runError)
	}
	if strings.Contains(output, "ssh -J") || !strings.Contains(output, "has no address yet") {
		t.Fatalf("a cluster without addresses must say so instead of printing a command:\n%s", output)
	}
}

func TestClusterAccessInfoRefusesAnImportedCluster(t *testing.T) {
	setMockClient(t, &providerAccessMock{kind: "imported"})
	t.Cleanup(func() { resetTreeFlags(t, clusterAccessInfoCmd) })
	_, runError := executeCommand("cluster", "access-info", testClusterID)
	if exitCodeFor(runError) != exitUsage {
		t.Fatalf("an imported cluster must exit 2, got %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestClusterVMsListAndResizeByName(t *testing.T) {
	mock := &providerAccessMock{kind: "upcloud", vms: []client.StandaloneVM{
		{ID: "vm-1", Name: "db", ServerName: "prod-vm-db", InstanceType: "2xCPU-4GB", Location: "se-sto1",
			State: "up", PrivateAddress: stringPointer("10.0.0.9")},
	}}
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, clusterVMsListCmd, clusterVMsResizeCmd) })

	output, listError := executeCommand("cluster", "vms", "list", testClusterID)
	if listError != nil {
		t.Fatalf("vms list: %v", listError)
	}
	for _, want := range []string{"db", "vm-1", "2xCPU-4GB", "se-sto1", "10.0.0.9", "none"} {
		if !strings.Contains(output, want) {
			t.Errorf("expected %q in:\n%s", want, output)
		}
	}
	if mock.provider != "upcloud" {
		t.Fatalf("list routed to %q", mock.provider)
	}

	if _, resizeError := executeCommand("cluster", "vms", "resize", testClusterID, "db", "4xCPU-8GB", "--wait"); resizeError != nil {
		t.Fatalf("vms resize: %v", resizeError)
	}
	if mock.resizedVM != "vm-1" || mock.resizedTo != "4xCPU-8GB" {
		t.Fatalf("resize sent vm %q type %q, want the VM named db resolved to its id", mock.resizedVM, mock.resizedTo)
	}
}

func TestClusterVMsRemoveAsksFirst(t *testing.T) {
	mock := &providerAccessMock{kind: "hetzner", vms: []client.StandaloneVM{{ID: "vm-1", Name: "db"}}}
	setMockClient(t, mock)
	t.Cleanup(func() {
		rootCmd.SetIn(nil)
		resetTreeFlags(t, clusterVMsRemoveCmd)
	})

	rootCmd.SetIn(strings.NewReader("n\n"))
	_, declineError := executeCommand("cluster", "vms", "remove", testClusterID, "db")
	if exitCodeFor(declineError) != exitCancelled {
		t.Fatalf("a declined remove must exit 4, got %v (exit %d)", declineError, exitCodeFor(declineError))
	}
	if mock.removedVM != "" {
		t.Fatalf("a declined remove sent a delete for %q", mock.removedVM)
	}

	resetTreeFlags(t, clusterVMsRemoveCmd)
	if _, removeError := executeCommand("cluster", "vms", "remove", testClusterID, "db", "--yes"); removeError != nil {
		t.Fatalf("vms remove --yes: %v", removeError)
	}
	if mock.removedVM != "vm-1" {
		t.Fatalf("removed %q, want vm-1", mock.removedVM)
	}

	resetTreeFlags(t, clusterVMsRemoveCmd)
	_, missingError := executeCommand("cluster", "vms", "remove", testClusterID, "cache", "--yes")
	if exitCodeFor(missingError) != exitNotFound {
		t.Fatalf("an unknown VM must exit 3, got %v (exit %d)", missingError, exitCodeFor(missingError))
	}
}

func TestClusterVMsAddValidatesAndRoutes(t *testing.T) {
	mock := &providerAccessMock{kind: "digitalocean"}
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, clusterVMsAddCmd) })

	_, badNameError := executeCommand("cluster", "vms", "add", testClusterID, "--name", "DB_1", "--instance-type", "s-2vcpu-4gb")
	if exitCodeFor(badNameError) != exitUsage || mock.added != nil {
		t.Fatalf("a name the platform refuses must exit 2 before sending, got %v (exit %d)", badNameError, exitCodeFor(badNameError))
	}

	resetTreeFlags(t, clusterVMsAddCmd)
	output, addError := executeCommand("cluster", "vms", "add", testClusterID, "--name", "db", "--instance-type", "s-2vcpu-4gb",
		"--public-ip", "--wait")
	if addError != nil {
		t.Fatalf("vms add: %v", addError)
	}
	if mock.provider != "digitalocean" || mock.added == nil || !mock.added.PublicIP || mock.added.Location != "" {
		t.Fatalf("add request = %+v via %q", mock.added, mock.provider)
	}
	if !strings.Contains(output, "ankra cluster operations list op-add") {
		t.Fatalf("the add must point at its operation:\n%s", output)
	}
}

func TestClusterVMsRefuseAProviderWithoutThem(t *testing.T) {
	setMockClient(t, &providerAccessMock{kind: "aws"})
	t.Cleanup(func() { resetTreeFlags(t, clusterVMsListCmd) })
	_, runError := executeCommand("cluster", "vms", "list", testClusterID)
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "only "+standaloneVMKindsSentence) {
		t.Fatalf("an AWS cluster must exit 2 naming the kinds with VMs, got %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestNodeGroupAbandonResizeRoutesToTheClustersProvider(t *testing.T) {
	mock := &providerAccessMock{kind: "morpheus"}
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, clusterNodeGroupAbandonResizeCmd) })

	output, runError := executeCommand("cluster", "node-group", "abandon-resize", testClusterID, "workers", "--wait")
	if runError != nil {
		t.Fatalf("abandon-resize: %v", runError)
	}
	if mock.provider != "morpheus" || mock.abandoned != "workers" {
		t.Fatalf("abandoned %q via %q", mock.abandoned, mock.provider)
	}
	if !strings.Contains(output, "pending resize is abandoned") {
		t.Fatalf("unexpected output:\n%s", output)
	}
}

func TestProviderGroupHelpNamesTheDayTwoVerbs(t *testing.T) {
	for _, group := range []string{"hetzner", "ovh", "upcloud", "digitalocean", "scaleway", "ankracloud", "aws", "proxmox", "morpheus"} {
		command, _, findError := rootCmd.Find([]string{"cluster", group})
		if findError != nil {
			t.Fatalf("finding %s: %v", group, findError)
		}
		for _, verb := range []string{"ankra cluster node-group", "ankra cluster access-info", "ankra cluster deprovision"} {
			if !strings.Contains(command.Long, verb) {
				t.Errorf("ankra cluster %s --help must name %q", group, verb)
			}
		}
		if strings.Contains(command.Long, "ankra cluster vms") != standaloneVMKinds[group] {
			t.Errorf("ankra cluster %s --help must name 'ankra cluster vms' exactly when the provider has standalone VMs", group)
		}
	}
}

func TestEveryCloudClusterKindHasALoginAccount(t *testing.T) {
	for _, kind := range allCloudClusterKinds {
		if providerLoginAccount[string(kind)] == "" {
			t.Errorf("%s has no entry in providerLoginAccount: access-info would print an ssh command with no user", kind)
		}
	}
}

func TestClusterAccessInfoUsesTheFirstListedControlPlaneWhenNoneIsNamed(t *testing.T) {
	setMockClient(t, &providerAccessMock{kind: "hetzner", access: client.ProviderClusterAccessInfo{
		BastionIP:       stringPointer("203.0.113.7"),
		ControlPlaneIPs: []string{"10.0.0.3", "10.0.0.4"},
	}})
	t.Cleanup(func() { resetTreeFlags(t, clusterAccessInfoCmd) })
	output, runError := executeCommand("cluster", "access-info", testClusterID)
	if runError != nil {
		t.Fatalf("access-info: %v", runError)
	}
	if !strings.Contains(output, "ssh -J root@203.0.113.7 root@10.0.0.3") || !strings.Contains(output, "use the first listed one (10.0.0.3)") {
		t.Fatalf("the commands must reach the first listed control plane node and say so:\n%s", output)
	}
}

func TestClusterVMsRefuseAReferenceThatNamesTwoVMs(t *testing.T) {
	mock := &providerAccessMock{kind: "hetzner", vms: []client.StandaloneVM{
		{ID: "vm-1", Name: "db", ServerName: "prod-vm-db"},
		{ID: "vm-2", Name: "prod-vm-db", ServerName: "prod-vm-prod-vm-db"},
	}}
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, clusterVMsRemoveCmd) })
	_, runError := executeCommand("cluster", "vms", "remove", testClusterID, "prod-vm-db", "--yes")
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "vm-1") || !strings.Contains(runError.Error(), "vm-2") {
		t.Fatalf("a reference naming two VMs must exit 2 listing both, got %v (exit %d)", runError, exitCodeFor(runError))
	}
	if mock.removedVM != "" {
		t.Fatalf("nothing may be removed on an ambiguous reference, removed %q", mock.removedVM)
	}
}

func TestStandaloneVMKindsSentenceNamesTheKindsWithVMs(t *testing.T) {
	if want := "Hetzner, OVH, UpCloud, DigitalOcean and Proxmox VE"; standaloneVMKindsSentence != want {
		t.Fatalf("standaloneVMKindsSentence = %q, want %q", standaloneVMKindsSentence, want)
	}
	if got := providerLabelsSentence(map[string]bool{"aws": true}); got != "AWS" {
		t.Fatalf("one kind is its label alone, got %q", got)
	}
}

func TestClusterAccessInfoFallsBackToTheScalewayGatewayAccount(t *testing.T) {
	setMockClient(t, &providerAccessMock{kind: "scaleway", access: client.ProviderClusterAccessInfo{
		BastionIP: stringPointer("192.0.2.4"), ControlPlaneIP: stringPointer("172.16.0.2"),
		ControlPlaneIPs: []string{"172.16.0.2"},
	}})
	t.Cleanup(func() { resetTreeFlags(t, clusterAccessInfoCmd) })
	output, runError := executeCommand("cluster", "access-info", testClusterID)
	if runError != nil {
		t.Fatalf("access-info: %v", runError)
	}
	if !strings.Contains(output, "ssh -J bastion@192.0.2.4:61000 root@172.16.0.2") {
		t.Fatalf("a Scaleway answer without accounts must use the gateway's, not the node's:\n%s", output)
	}
}
