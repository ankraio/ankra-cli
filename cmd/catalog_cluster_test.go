package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"ankra/internal/client"
)

// catalogSourceMock records which catalog read a command made: the
// credential-scoped one or the one under an existing cluster.
type catalogSourceMock struct {
	calls []string
}

func (mock *catalogSourceMock) ListHetznerServerTypes(credentialID, location string) ([]client.HetznerServerType, error) {
	mock.calls = append(mock.calls, "hetzner:"+credentialID+":"+location)
	return []client.HetznerServerType{{Name: "cx22", Cores: 2, Memory: 4, Disk: 40, Architecture: "x86", Available: true}}, nil
}

func (mock *catalogSourceMock) ListHetznerClusterServerTypes(clusterID string) ([]client.HetznerServerType, error) {
	mock.calls = append(mock.calls, "hetzner-cluster:"+clusterID)
	return []client.HetznerServerType{{Name: "cx32", Cores: 4, Memory: 8, Disk: 80, Architecture: "x86", Available: true}}, nil
}

func (mock *catalogSourceMock) ListDigitaloceanSizes(credentialID, region string) ([]client.DigitaloceanSize, error) {
	mock.calls = append(mock.calls, "digitalocean:"+credentialID+":"+region)
	return []client.DigitaloceanSize{{Slug: "s-2vcpu-4gb", Vcpus: 2, Memory: 4096, Disk: 80, Available: true}}, nil
}

func (mock *catalogSourceMock) ListDigitaloceanClusterSizes(clusterID string) ([]client.DigitaloceanSize, error) {
	mock.calls = append(mock.calls, "digitalocean-cluster:"+clusterID)
	return []client.DigitaloceanSize{{Slug: "s-4vcpu-8gb", Vcpus: 4, Memory: 8192, Disk: 160, Available: true}}, nil
}

func (mock *catalogSourceMock) ListScalewayInstanceTypes(credentialID, region, zone string) (*client.ScalewayCatalogResult, error) {
	mock.calls = append(mock.calls, "scaleway-instance-types:"+credentialID+":"+region+":"+zone)
	return &client.ScalewayCatalogResult{InstanceTypes: []client.ScalewayInstanceType{{Name: "DEV1-M"}}, PricingComplete: true}, nil
}

func (mock *catalogSourceMock) ListScalewayClusterInstanceTypes(clusterID string) (*client.ScalewayCatalogResult, error) {
	mock.calls = append(mock.calls, "scaleway-instance-types-cluster:"+clusterID)
	return &client.ScalewayCatalogResult{InstanceTypes: []client.ScalewayInstanceType{{Name: "PRO2-S"}}, PricingComplete: true}, nil
}

func (mock *catalogSourceMock) ListScalewayGatewayTypes(credentialID, region, zone string) (*client.ScalewayCatalogResult, error) {
	mock.calls = append(mock.calls, "scaleway-gateway-types:"+credentialID+":"+region+":"+zone)
	return &client.ScalewayCatalogResult{}, nil
}

func (mock *catalogSourceMock) ListScalewayClusterGatewayTypes(clusterID string) (*client.ScalewayCatalogResult, error) {
	mock.calls = append(mock.calls, "scaleway-gateway-types-cluster:"+clusterID)
	return &client.ScalewayCatalogResult{}, nil
}

func (mock *catalogSourceMock) ListAwsInstanceTypes(credentialID, region string) (*client.AwsInstanceTypesCatalog, error) {
	mock.calls = append(mock.calls, "aws:"+credentialID+":"+region)
	return &client.AwsInstanceTypesCatalog{PricingComplete: true}, nil
}

func (mock *catalogSourceMock) ListAwsClusterInstanceTypes(clusterID string) (*client.AwsInstanceTypesCatalog, error) {
	mock.calls = append(mock.calls, "aws-cluster:"+clusterID)
	return &client.AwsInstanceTypesCatalog{PricingComplete: true}, nil
}

func (mock *catalogSourceMock) ListMorpheusPlans(credentialID string) ([]client.MorpheusPlan, error) {
	mock.calls = append(mock.calls, "morpheus-plans:"+credentialID)
	return []client.MorpheusPlan{{ID: 75, Name: "1 CPU, 4GB Memory"}}, nil
}

func (mock *catalogSourceMock) ListMorpheusPlacementPlans(credentialID string, cloudID, groupID, layoutID int64) ([]client.MorpheusPlan, error) {
	mock.calls = append(mock.calls, fmt.Sprintf("morpheus-placement-plans:%s:%d:%d:%d", credentialID, cloudID, groupID, layoutID))
	return []client.MorpheusPlan{{ID: 76, Name: "2 CPU, 8GB Memory"}}, nil
}

func (mock *catalogSourceMock) ListMorpheusClusterProvisionablePlans(clusterID string) ([]client.MorpheusPlan, error) {
	mock.calls = append(mock.calls, "morpheus-cluster-provisionable-plans:"+clusterID)
	return []client.MorpheusPlan{{ID: 77, Name: "4 CPU, 16GB Memory"}}, nil
}

func (mock *catalogSourceMock) ListMorpheusVirtualImages(credentialID, filterType, phrase string) ([]client.MorpheusVirtualImage, error) {
	mock.calls = append(mock.calls, "morpheus-images:"+credentialID+":"+filterType+":"+phrase)
	imageType := "vmware"
	return []client.MorpheusVirtualImage{
		{ID: 12, Name: "ubuntu-24.04", ImageType: &imageType, CloudIDs: []int64{7, 9}},
		{ID: 3, Name: "alpine"},
	}, nil
}

// runCatalogCommand runs one `ankra cluster ...` catalog command against
// the mock and answers what it wrote to stdout: the human rendering goes to
// os.Stdout and -o json|yaml to the command's own output writer, so both are
// read, and the command's error writer is kept apart from them.
func runCatalogCommand(t *testing.T, mock any, arguments ...string) (string, error) {
	t.Helper()
	setMockClient(t, mock)
	t.Cleanup(func() {
		resetTreeFlags(t, hetznerServerTypesCmd, digitaloceanSizesCmd, scalewayInstanceTypesCmd, scalewayGatewayTypesCmd,
			awsInstanceTypesCmd, morpheusPlansCmd, morpheusImagesCmd)
	})
	commandOutput := new(bytes.Buffer)
	rootCmd.SetOut(commandOutput)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs(append([]string{"cluster"}, arguments...))
	var runError error
	stdout := captureStdout(t, func() {
		runError = rootCmd.Execute()
	})
	return stdout + commandOutput.String(), runError
}

// --cluster reads the catalog under the cluster's own credential and
// placement (ankra-ujbj6s.28, ankra-ujbj6s.6), and --credential-id still
// reads the credential's.
func TestCatalogCommandsReadUnderAClusterOrACredential(t *testing.T) {
	for _, testCase := range []struct {
		arguments []string
		wantCall  string
		wantRow   string
	}{
		{[]string{"hetzner", "server-types", "--cluster", testClusterID}, "hetzner-cluster:" + testClusterID, "cx32"},
		{[]string{"hetzner", "server-types", "--credential-id", "cred-1", "--location", "fsn1"}, "hetzner:cred-1:fsn1", "cx22"},
		{[]string{"digitalocean", "sizes", "--cluster", testClusterID}, "digitalocean-cluster:" + testClusterID, "s-4vcpu-8gb"},
		{[]string{"digitalocean", "sizes", "--credential-id", "cred-1", "--region", "ams3"}, "digitalocean:cred-1:ams3", "s-2vcpu-4gb"},
		{[]string{"scaleway", "instance-types", "--cluster", testClusterID}, "scaleway-instance-types-cluster:" + testClusterID, "PRO2-S"},
		{[]string{"scaleway", "instance-types", "--credential-id", "cred-1", "--zone", "fr-par-1"}, "scaleway-instance-types:cred-1::fr-par-1", "DEV1-M"},
		{[]string{"scaleway", "gateway-types", "--cluster", testClusterID}, "scaleway-gateway-types-cluster:" + testClusterID, ""},
		{[]string{"aws", "instance-types", "--cluster", testClusterID}, "aws-cluster:" + testClusterID, ""},
		{[]string{"aws", "instance-types", "--credential-id", "cred-1", "--region", "eu-north-1"}, "aws:cred-1:eu-north-1", ""},
		{[]string{"morpheus", "plans", "--cluster", testClusterID}, "morpheus-cluster-provisionable-plans:" + testClusterID, "4 CPU, 16GB Memory"},
		{[]string{"morpheus", "plans", "--credential-id", "cred-1"}, "morpheus-plans:cred-1", "1 CPU, 4GB Memory"},
		{[]string{"morpheus", "plans", "--credential-id", "cred-1", "--cloud-id", "7", "--group-id", "3", "--layout-id", "11"},
			"morpheus-placement-plans:cred-1:7:3:11", "2 CPU, 8GB Memory"},
	} {
		t.Run(strings.Join(testCase.arguments, " "), func(t *testing.T) {
			mock := &catalogSourceMock{}
			output, runError := runCatalogCommand(t, mock, testCase.arguments...)
			if runError != nil {
				t.Fatalf("run: %v\n%s", runError, output)
			}
			if len(mock.calls) != 1 || mock.calls[0] != testCase.wantCall {
				t.Fatalf("calls = %v, want [%s]", mock.calls, testCase.wantCall)
			}
			if !strings.Contains(output, testCase.wantRow) {
				t.Errorf("expected %q in output, got:\n%s", testCase.wantRow, output)
			}
		})
	}
}

// A catalog command reads one source: neither, both, or a flag that narrows
// a credential's catalog given with --cluster is a usage error that reads
// nothing.
func TestCatalogCommandsRefuseAmbiguousSources(t *testing.T) {
	for _, arguments := range [][]string{
		{"hetzner", "server-types"},
		{"hetzner", "server-types", "--credential-id", "cred-1", "--cluster", testClusterID},
		{"hetzner", "server-types", "--cluster", testClusterID, "--location", "fsn1"},
		{"digitalocean", "sizes", "--cluster", testClusterID, "--region", "ams3"},
		{"scaleway", "instance-types", "--cluster", testClusterID, "--zone", "fr-par-1"},
		{"scaleway", "gateway-types"},
		{"aws", "instance-types", "--cluster", testClusterID, "--region", "eu-north-1"},
		{"aws", "instance-types", "--credential-id", "cred-1"},
		{"morpheus", "plans"},
		{"morpheus", "plans", "--cluster", testClusterID, "--cloud-id", "7"},
		{"morpheus", "plans", "--credential-id", "cred-1", "--cloud-id", "7", "--group-id", "3"},
		{"morpheus", "plans", "--credential-id", "cred-1", "--cloud-id", "0", "--group-id", "3", "--layout-id", "11"},
		{"morpheus", "images", "--credential-id", "cred-1", "--filter-type", "everything"},
		{"morpheus", "images", "--credential-id", "cred-1", "--filter-type", ""},
	} {
		t.Run(strings.Join(arguments, " "), func(t *testing.T) {
			mock := &catalogSourceMock{}
			if _, runError := runCatalogCommand(t, mock, arguments...); exitCodeFor(runError) != exitUsage {
				t.Errorf("error %v (exit %d), want a usage error", runError, exitCodeFor(runError))
			}
			if len(mock.calls) != 0 {
				t.Errorf("calls = %v, want none", mock.calls)
			}
		})
	}
}

func TestMorpheusImagesListsTheImagesACreateTakes(t *testing.T) {
	mock := &catalogSourceMock{}
	output, runError := runCatalogCommand(t, mock, "morpheus", "images", "--credential-id", "cred-1",
		"--filter-type", "synced", "--phrase", "ubu")
	if runError != nil {
		t.Fatalf("images: %v", runError)
	}
	if len(mock.calls) != 1 || mock.calls[0] != "morpheus-images:cred-1:synced:ubu" {
		t.Fatalf("calls = %v", mock.calls)
	}
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "ubuntu-24.04") && (!strings.Contains(line, "12") || !strings.Contains(line, "7, 9") || !strings.Contains(line, "vmware")) {
			t.Errorf("ubuntu line = %q, want its id, type and clouds", line)
		}
		if strings.Contains(line, "alpine") && strings.Contains(line, "none") {
			t.Errorf("an image Morpheus sent no locations for must not read as having none: %q", line)
		}
	}
}

func TestMorpheusImagesStructuredOutputIsTheList(t *testing.T) {
	mock := &catalogSourceMock{}
	output, runError := runCatalogCommand(t, mock, "morpheus", "images", "--credential-id", "cred-1", "-o", "json")
	if runError != nil {
		t.Fatalf("images -o json: %v", runError)
	}
	var images []client.MorpheusVirtualImage
	if decodeError := json.Unmarshal([]byte(output), &images); decodeError != nil {
		t.Fatalf("stdout must be the JSON list: %v\n%s", decodeError, output)
	}
	if len(images) != 2 || images[0].ID != 12 || images[1].CloudIDs != nil {
		t.Fatalf("decoded images = %+v", images)
	}
	if mock.calls[0] != "morpheus-images:cred-1:all:" {
		t.Fatalf("the default filter must ask for all images, calls = %v", mock.calls)
	}
}

// emptyClusterCatalogMock answers every catalog read under a cluster with
// nothing.
type emptyClusterCatalogMock struct{}

func (emptyClusterCatalogMock) ListHetznerClusterServerTypes(string) ([]client.HetznerServerType, error) {
	return nil, nil
}

func (emptyClusterCatalogMock) ListDigitaloceanClusterSizes(string) ([]client.DigitaloceanSize, error) {
	return nil, nil
}

func (emptyClusterCatalogMock) ListScalewayClusterInstanceTypes(string) (*client.ScalewayCatalogResult, error) {
	return &client.ScalewayCatalogResult{PricingComplete: true}, nil
}

func (emptyClusterCatalogMock) ListScalewayClusterGatewayTypes(string) (*client.ScalewayCatalogResult, error) {
	return &client.ScalewayCatalogResult{}, nil
}

func (emptyClusterCatalogMock) ListAwsClusterInstanceTypes(string) (*client.AwsInstanceTypesCatalog, error) {
	return &client.AwsInstanceTypesCatalog{PricingComplete: true}, nil
}

func (emptyClusterCatalogMock) ListMorpheusClusterProvisionablePlans(string) ([]client.MorpheusPlan, error) {
	return nil, nil
}

// An empty catalog read under --cluster says it was the cluster's, not a
// credential nobody passed.
func TestCatalogCommandsSayAnEmptyClusterCatalogIsTheClusters(t *testing.T) {
	for _, arguments := range [][]string{
		{"hetzner", "server-types"},
		{"digitalocean", "sizes"},
		{"scaleway", "instance-types"},
		{"scaleway", "gateway-types"},
		{"aws", "instance-types"},
		{"morpheus", "plans"},
	} {
		t.Run(strings.Join(arguments, " "), func(t *testing.T) {
			output, runError := runCatalogCommand(t, emptyClusterCatalogMock{}, append(arguments, "--cluster", testClusterID)...)
			if runError != nil {
				t.Fatalf("run: %v", runError)
			}
			if !strings.Contains(output, "this cluster") || strings.Contains(output, "credential") {
				t.Errorf("empty cluster catalog output = %q, want it to name the cluster and no credential", output)
			}
		})
	}
}
