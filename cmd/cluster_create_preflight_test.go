package cmd

import (
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// createPreflightMock records the request each provider's create or
// preflight sent, and answers a preflight with result.
type createPreflightMock struct {
	createRequest    any
	preflightRequest any
	result           *client.CreatePreflightResult
}

func (m *createPreflightMock) preflight(request any) (*client.CreatePreflightResult, error) {
	m.preflightRequest = request
	return m.result, nil
}

func (m *createPreflightMock) CreateHetznerCluster(request client.CreateHetznerClusterRequest) (*client.CreateHetznerClusterResponse, error) {
	m.createRequest = request
	return &client.CreateHetznerClusterResponse{ClusterID: "cluster-1", Name: request.Name}, nil
}

func (m *createPreflightMock) PreflightHetznerCluster(request client.CreateHetznerClusterRequest) (*client.CreatePreflightResult, error) {
	return m.preflight(request)
}

func (m *createPreflightMock) CreateOvhCluster(request client.CreateOvhClusterRequest) (*client.CreateOvhClusterResponse, error) {
	m.createRequest = request
	return &client.CreateOvhClusterResponse{ClusterID: "cluster-1", Name: request.Name}, nil
}

func (m *createPreflightMock) PreflightOvhCluster(request client.CreateOvhClusterRequest) (*client.CreatePreflightResult, error) {
	return m.preflight(request)
}

func (m *createPreflightMock) CreateDigitaloceanCluster(request client.CreateDigitaloceanClusterRequest) (*client.CreateDigitaloceanClusterResponse, error) {
	m.createRequest = request
	return &client.CreateDigitaloceanClusterResponse{ClusterID: "cluster-1", Name: request.Name}, nil
}

func (m *createPreflightMock) PreflightDigitaloceanCluster(request client.CreateDigitaloceanClusterRequest) (*client.CreatePreflightResult, error) {
	return m.preflight(request)
}

func (m *createPreflightMock) CreateUpcloudCluster(request client.CreateUpcloudClusterRequest) (*client.CreateUpcloudClusterResponse, error) {
	m.createRequest = request
	return &client.CreateUpcloudClusterResponse{ClusterID: "cluster-1", Name: request.Name}, nil
}

func (m *createPreflightMock) PreflightUpcloudCluster(request client.CreateUpcloudClusterRequest) (*client.CreatePreflightResult, error) {
	return m.preflight(request)
}

func (m *createPreflightMock) CreateProxmoxCluster(request client.CreateProxmoxClusterRequest) (*client.CreateProxmoxClusterResponse, error) {
	m.createRequest = request
	return &client.CreateProxmoxClusterResponse{ClusterID: "cluster-1", Name: request.Name}, nil
}

func (m *createPreflightMock) PreflightProxmoxCluster(request client.CreateProxmoxClusterRequest) (*client.CreatePreflightResult, error) {
	return m.preflight(request)
}

func (m *createPreflightMock) CreateMorpheusCluster(request client.CreateMorpheusClusterRequest) (*client.CreateMorpheusClusterResponse, error) {
	m.createRequest = request
	return &client.CreateMorpheusClusterResponse{ClusterID: "cluster-1", Name: request.Name}, nil
}

func (m *createPreflightMock) PreflightMorpheusCluster(request client.CreateMorpheusClusterRequest) (*client.CreatePreflightResult, error) {
	return m.preflight(request)
}

// createPreflightLane is one provider's create and preflight commands and
// the arguments a valid request takes, every required flag set and a few
// optional ones changed so a dropped flag shows.
type createPreflightLane struct {
	provider  string
	create    *cobra.Command
	preflight *cobra.Command
	arguments []string
}

func createPreflightLanes() []createPreflightLane {
	common := []string{"--name", "preflight-test", "--credential-id", "cred-1", "--ssh-key-credential-id", "ssh-1",
		"--worker-count", "3", "--kubernetes-version", "v1.33.1", "--environment", "staging"}
	return []createPreflightLane{
		{"hetzner", hetznerCreateCmd, hetznerPreflightCmd, append([]string{"--location", "fsn1"}, common...)},
		{"ovh", ovhCreateCmd, ovhPreflightCmd, append([]string{"--region", "EU-WEST-PAR", "--control-plane-count", "3",
			"--availability-zones", "eu-west-par-a,eu-west-par-b"}, common...)},
		{"digitalocean", digitaloceanCreateCmd, digitaloceanPreflightCmd, append([]string{"--region", "fra1"}, common...)},
		{"upcloud", upcloudCreateCmd, upcloudPreflightCmd, append([]string{"--zone", "fi-hel2"}, common...)},
		{"proxmox", proxmoxCreateCmd, proxmoxPreflightCmd, append([]string{"--node", "pve1", "--bridge", "vmbr0"}, common...)},
		{"morpheus", morpheusCreateCmd, morpheusPreflightCmd, append([]string{"--group-id", "3", "--cloud-id", "7",
			"--network-id", "5", "--layout-id", "11", "--bastion-plan-id", "75", "--control-plane-plan-id", "76",
			"--worker-plan-id", "76"}, common...)},
	}
}

// commandOwnFlagNames is the names of the flags a command declares itself,
// leaving out those it inherits from its parents and cobra's help flag.
func commandOwnFlagNames(command *cobra.Command) []string {
	names := []string{}
	command.LocalNonPersistentFlags().VisitAll(func(flag *pflag.Flag) {
		if flag.Name != "help" {
			names = append(names, flag.Name)
		}
	})
	sort.Strings(names)
	return names
}

// A flag added to a create later is a flag its preflight takes too: the
// preflight runs the create's builder, which reads every one of them.
func TestCreatePreflightTakesEveryCreateFlag(t *testing.T) {
	for _, lane := range createPreflightLanes() {
		preflightFlags, createFlags := commandOwnFlagNames(lane.preflight), commandOwnFlagNames(lane.create)
		if len(createFlags) == 0 || !reflect.DeepEqual(preflightFlags, createFlags) {
			t.Errorf("%s preflight flags = %v\nwant the create's %v", lane.provider, preflightFlags, createFlags)
		}
	}
}

// The preflight checks the request the create would send: the same
// arguments build the same body, and the preflight creates nothing.
func TestCreatePreflightSendsTheRequestTheCreateSends(t *testing.T) {
	for _, lane := range createPreflightLanes() {
		t.Run(lane.provider, func(t *testing.T) {
			resetTreeFlags(t, lane.create, lane.preflight)
			mock := &createPreflightMock{result: &client.CreatePreflightResult{CanProceed: true,
				Items: []client.CreatePreflightItem{{Check: "request", Status: "pass", Message: "The cluster request is valid"}}}}
			createArguments := append([]string{"cluster", lane.provider, "create"}, lane.arguments...)
			if out, runError := runWithInput(t, mock, "", createArguments...); runError != nil {
				t.Fatalf("create: %v\noutput: %s", runError, out)
			}
			createRequest := mock.createRequest

			resetTreeFlags(t, lane.create, lane.preflight)
			mock.createRequest = nil
			preflightArguments := append([]string{"cluster", lane.provider, "preflight"}, lane.arguments...)
			out, runError := runWithInput(t, mock, "", preflightArguments...)
			t.Cleanup(func() { resetTreeFlags(t, lane.create, lane.preflight) })
			if runError != nil {
				t.Fatalf("preflight: %v\noutput: %s", runError, out)
			}
			if mock.createRequest != nil {
				t.Fatal("a preflight must not create the cluster")
			}
			if !reflect.DeepEqual(mock.preflightRequest, createRequest) {
				t.Fatalf("preflight request = %+v\nwant the create's %+v", mock.preflightRequest, createRequest)
			}
			if !strings.Contains(out, "Preflight passed: the cluster can be created.") {
				t.Fatalf("output %q does not say the preflight passed", out)
			}
		})
	}
}

// A failed check exits 8 in every output mode, and -o json prints the
// platform's answer as it came.
func TestCreatePreflightExitsBlockedWhenACheckFails(t *testing.T) {
	lane := createPreflightLanes()[1]
	result := &client.CreatePreflightResult{CanProceed: false, Items: []client.CreatePreflightItem{
		{Check: "request", Status: "pass", Message: "The cluster request is valid"},
		{Check: "flavors", Status: "fail", Message: "Flavor 'b3-16' is not available in OVH region 'EU-WEST-PAR'"},
	}}

	resetTreeFlags(t, lane.create, lane.preflight)
	t.Cleanup(func() { resetTreeFlags(t, lane.create, lane.preflight) })
	out, runError := runWithInput(t, &createPreflightMock{result: result}, "",
		append([]string{"cluster", "ovh", "preflight"}, lane.arguments...)...)
	if exitCodeFor(runError) != exitBlocked {
		t.Fatalf("exit code = %d (%v), want %d", exitCodeFor(runError), runError, exitBlocked)
	}
	if !strings.Contains(out, "not available in OVH region") || strings.Contains(out, "Preflight passed") {
		t.Fatalf("output %q must show the failed check and no pass verdict", out)
	}

	resetTreeFlags(t, lane.create, lane.preflight)
	jsonOut := &strings.Builder{}
	setMockClient(t, &createPreflightMock{result: result})
	rootCmd.SetOut(jsonOut)
	rootCmd.SetErr(&strings.Builder{})
	rootCmd.SetArgs(append([]string{"cluster", "ovh", "preflight", "-o", "json"}, lane.arguments...))
	runError = rootCmd.Execute()
	if exitCodeFor(runError) != exitBlocked {
		t.Fatalf("-o json exit code = %d (%v), want %d", exitCodeFor(runError), runError, exitBlocked)
	}
	var decoded client.CreatePreflightResult
	if decodeError := json.Unmarshal([]byte(jsonOut.String()), &decoded); decodeError != nil {
		t.Fatalf("-o json stdout is not the answer: %v\n%s", decodeError, jsonOut.String())
	}
	if !reflect.DeepEqual(&decoded, result) {
		t.Fatalf("-o json printed %+v, want %+v", decoded, result)
	}
}

// A check the platform could not make passes the preflight but is named,
// so "passed" never reads as "everything was checked".
func TestCreatePreflightNamesTheChecksItCouldNotMake(t *testing.T) {
	lane := createPreflightLanes()[3]
	resetTreeFlags(t, lane.create, lane.preflight)
	t.Cleanup(func() { resetTreeFlags(t, lane.create, lane.preflight) })
	out, runError := runWithInput(t, &createPreflightMock{result: &client.CreatePreflightResult{CanProceed: true,
		Items: []client.CreatePreflightItem{{Check: "gateway_plan", Status: "warn", Message: "Could not check the gateway plan"}}}}, "",
		append([]string{"cluster", "upcloud", "preflight"}, lane.arguments...)...)
	if runError != nil {
		t.Fatalf("preflight: %v\noutput: %s", runError, out)
	}
	if !strings.Contains(out, "1 check could not be made") || strings.Contains(out, "the cluster can be created") {
		t.Fatalf("output %q must name the unchecked check rather than a plain pass", out)
	}
}

// A refused request (an invalid body, a missing permission) is the API's
// error, not a blocked preflight.
func TestCreatePreflightReportsARefusedRequestAsAnError(t *testing.T) {
	lane := createPreflightLanes()[0]
	resetTreeFlags(t, lane.create, lane.preflight)
	t.Cleanup(func() { resetTreeFlags(t, lane.create, lane.preflight) })
	_, runError := runWithInput(t, &refusedPreflightMock{}, "",
		append([]string{"cluster", "hetzner", "preflight"}, lane.arguments...)...)
	if runError == nil || exitCodeFor(runError) == exitBlocked || !strings.Contains(runError.Error(), "running Hetzner preflight") {
		t.Fatalf("error = %v (exit %d), want the API error and not a blocked preflight", runError, exitCodeFor(runError))
	}
}

type refusedPreflightMock struct{}

func (refusedPreflightMock) PreflightHetznerCluster(client.CreateHetznerClusterRequest) (*client.CreatePreflightResult, error) {
	return nil, errors.New("preflight failed (422)")
}
