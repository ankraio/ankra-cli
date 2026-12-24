package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"ankra/internal/client"
)

// instanceTypeCheckMock is one cluster of kind whose catalog answers the
// given entries (or catalogError), and records the instance type each write
// sent and how often a catalog was read.
type instanceTypeCheckMock struct {
	kind         string
	awsTypes     []string
	upcloudPlans []string
	catalogError error
	catalogReads int
	sent         []string
}

func (m *instanceTypeCheckMock) GetClusterByID(clusterID string) (client.ClusterListItem, error) {
	return client.ClusterListItem{ID: clusterID, Name: "prod", Kind: m.kind}, nil
}

func (m *instanceTypeCheckMock) ListAwsClusterInstanceTypes(clusterID string) (*client.AwsInstanceTypesCatalog, error) {
	m.catalogReads++
	if m.catalogError != nil {
		return nil, m.catalogError
	}
	catalog := &client.AwsInstanceTypesCatalog{}
	for _, name := range m.awsTypes {
		catalog.InstanceTypes = append(catalog.InstanceTypes, client.AwsInstanceType{Name: name})
	}
	return catalog, nil
}

func (m *instanceTypeCheckMock) ListUpcloudClusterPlans(ctx context.Context, clusterID string) ([]client.UpcloudPlan, error) {
	m.catalogReads++
	if m.catalogError != nil {
		return nil, m.catalogError
	}
	plans := make([]client.UpcloudPlan, 0, len(m.upcloudPlans))
	for _, name := range m.upcloudPlans {
		plans = append(plans, client.UpcloudPlan{Name: name})
	}
	return plans, nil
}

func (m *instanceTypeCheckMock) UpdateUpcloudNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions client.DrainOptions, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return m.resized(instanceType)
}

func (m *instanceTypeCheckMock) resized(instanceType string) (*client.UpdateNodeGroupResult, bool, error) {
	m.sent = append(m.sent, instanceType)
	return &client.UpdateNodeGroupResult{GroupName: "workers", Updated: 2}, false, nil
}

func (m *instanceTypeCheckMock) UpdateAwsNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions client.DrainOptions, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return m.resized(instanceType)
}

func (m *instanceTypeCheckMock) UpdateHetznerNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions client.DrainOptions, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return m.resized(instanceType)
}

func (m *instanceTypeCheckMock) AddMorpheusNodeGroup(ctx context.Context, clusterID string, request client.AddNodeGroupRequest, wait bool) (*client.AddNodeGroupResult, bool, error) {
	m.sent = append(m.sent, request.InstanceType)
	return &client.AddNodeGroupResult{GroupName: request.Name, Count: request.Count}, false, nil
}

func (m *instanceTypeCheckMock) GetAwsControlPlane(clusterID string) (*client.ControlPlaneInfo, error) {
	return &client.ControlPlaneInfo{}, nil
}

func (m *instanceTypeCheckMock) ChangeAwsControlPlaneInstanceType(clusterID, instanceType string, options client.ControlPlaneInstanceTypeOptions) (*client.ChangeControlPlaneInstanceTypeResult, error) {
	m.sent = append(m.sent, instanceType)
	return &client.ChangeControlPlaneInstanceTypeResult{PreviousInstanceType: "m5.large", NewInstanceType: instanceType, Updated: 3}, nil
}

func runNodeGroupUpgrade(t *testing.T, mock *instanceTypeCheckMock, instanceType string, extra ...string) (string, error) {
	t.Helper()
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, clusterNodeGroupUpgradeCmd) })
	arguments := append([]string{"cluster", "node-group", "upgrade", testClusterID, "workers", instanceType, "--wait"}, extra...)
	var output string
	var runError error
	_ = captureStdout(t, func() { output, runError = executeCommand(arguments...) })
	return output, runError
}

func TestNodeGroupUpgradeRefusesAnAwsTypeTheClusterCannotUse(t *testing.T) {
	mock := &instanceTypeCheckMock{kind: "aws", awsTypes: []string{"m5.large", "m5.xlarge", "c7g.large", "t3.medium"}}
	_, runError := runNodeGroupUpgrade(t, mock, "m5.larg")
	if exitCodeFor(runError) != exitUsage {
		t.Fatalf("an unknown type must exit 2 before sending, got %v (exit %d)", runError, exitCodeFor(runError))
	}
	message := runError.Error()
	for _, want := range []string{`"m5.larg" is not one of the AWS instance types this cluster can use`, "Did you mean: m5.large", "ankra cluster aws instance-types --cluster " + testClusterID, "--skip-type-check"} {
		if !strings.Contains(message, want) {
			t.Errorf("expected %q in:\n%s", want, message)
		}
	}
	if strings.Contains(message, "t3.medium") {
		t.Errorf("a type nowhere near the one given is not a suggestion:\n%s", message)
	}
	if len(mock.sent) != 0 {
		t.Fatalf("a refused type was sent: %v", mock.sent)
	}

	if _, okError := runNodeGroupUpgrade(t, mock, "m5.xlarge"); okError != nil || len(mock.sent) != 1 || mock.sent[0] != "m5.xlarge" {
		t.Fatalf("a type in the catalog must be sent as given, got %v, sent %v", okError, mock.sent)
	}
}

func TestNodeGroupUpgradeNamesTheSkipFlagWhenTheCatalogCannotBeRead(t *testing.T) {
	mock := &instanceTypeCheckMock{kind: "aws", catalogError: errors.New("AWS refused the read")}
	_, runError := runNodeGroupUpgrade(t, mock, "m5.large")
	if runError == nil || !strings.Contains(runError.Error(), "AWS refused the read") ||
		!strings.Contains(runError.Error(), "--skip-type-check") || len(mock.sent) != 0 {
		t.Fatalf("an unreadable catalog must refuse and name the escape hatch, got %v, sent %v", runError, mock.sent)
	}

	reads := mock.catalogReads
	if _, skipError := runNodeGroupUpgrade(t, mock, "m5.large", "--skip-type-check"); skipError != nil {
		t.Fatalf("--skip-type-check must send without the catalog: %v", skipError)
	}
	if mock.catalogReads != reads || len(mock.sent) != 1 {
		t.Fatalf("--skip-type-check read the catalog (%d -> %d) or sent %v", reads, mock.catalogReads, mock.sent)
	}
}

func TestNodeGroupUpgradeLeavesAnUncheckedProviderAlone(t *testing.T) {
	mock := &instanceTypeCheckMock{kind: "hetzner"}
	if _, runError := runNodeGroupUpgrade(t, mock, "cx43"); runError != nil || mock.catalogReads != 0 || len(mock.sent) != 1 {
		t.Fatalf("a provider without a day-2 catalog sends unchecked: %v, reads %d, sent %v", runError, mock.catalogReads, mock.sent)
	}
}

func TestNodeGroupAddOnMorpheusTakesAPlanID(t *testing.T) {
	mock := &instanceTypeCheckMock{kind: "morpheus"}
	setMockClient(t, mock)
	run := func(instanceType string) error {
		t.Helper()
		resetTreeFlags(t, clusterNodeGroupAddCmd)
		var runError error
		_ = captureStdout(t, func() {
			_, runError = executeCommand("cluster", "node-group", "add", testClusterID, "--name", "batch",
				"--instance-type", instanceType, "--wait")
		})
		return runError
	}
	t.Cleanup(func() { resetTreeFlags(t, clusterNodeGroupAddCmd) })

	byName := run("medium")
	if exitCodeFor(byName) != exitUsage || !strings.Contains(byName.Error(), "service plan ID, an integer") ||
		!strings.Contains(byName.Error(), "ankra cluster morpheus plans --credential-id") {
		t.Fatalf("a plan given by name must exit 2 naming the command that lists the IDs, got %v", byName)
	}
	if len(mock.sent) != 0 || mock.catalogReads != 0 {
		t.Fatalf("a refused plan was sent (%v) or a catalog read (%d)", mock.sent, mock.catalogReads)
	}
	if okError := run("14"); okError != nil || len(mock.sent) != 1 || mock.sent[0] != "14" {
		t.Fatalf("a plan ID must be sent, got %v, sent %v", okError, mock.sent)
	}
}

func TestControlPlaneSetInstanceTypeChecksTheTypeFirst(t *testing.T) {
	mock := &instanceTypeCheckMock{kind: "aws", awsTypes: []string{"m5.large", "m5.2xlarge"}}
	setMockClient(t, mock)
	command := findSetInstanceTypeCommand(t, "aws")
	t.Cleanup(func() { resetTreeFlags(t, command) })
	_, runError := executeCommand("cluster", "aws", "control-plane", "set-instance-type", testClusterID, "M5.2XLARGE")
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "Did you mean: m5.2xlarge") || len(mock.sent) != 0 {
		t.Fatalf("a mis-cased type must exit 2 suggesting the catalog's spelling, got %v, sent %v", runError, mock.sent)
	}
}

func TestSetInstanceTypeHelpSaysWhatIsChecked(t *testing.T) {
	morpheus := setInstanceTypeLong("HPE Morpheus", "morpheus plans")
	for _, want := range []string{"an integer, not by the plan's name", "The ID is not yet checked"} {
		if !strings.Contains(morpheus, want) {
			t.Errorf("expected %q in:\n%s", want, morpheus)
		}
	}
	if strings.Contains(morpheus, "--skip-type-check") || findSetInstanceTypeCommand(t, "morpheus").Flags().Lookup(skipTypeCheckFlag) != nil {
		t.Errorf("HPE Morpheus reads no catalog, so --%s would do nothing there", skipTypeCheckFlag)
	}
	aws := setInstanceTypeLong("AWS", "aws instance-types")
	if !strings.Contains(aws, "checks the instance type against AWS's catalog") || !strings.Contains(aws, "--skip-type-check") {
		t.Errorf("the AWS help must say the type is checked and how to skip it:\n%s", aws)
	}
	if command := findSetInstanceTypeCommand(t, "hetzner"); command.Flags().Lookup(skipTypeCheckFlag) != nil {
		t.Errorf("--%s on a provider whose type is not checked would do nothing", skipTypeCheckFlag)
	}
	// Every checked kind: set-instance-type finds its catalog by the
	// provider's display name, so a name that drifts from the catalog's
	// would leave the command unchecked without this.
	for _, kind := range checkedInstanceTypeKinds {
		if findSetInstanceTypeCommand(t, string(kind)).Flags().Lookup(skipTypeCheckFlag) == nil {
			t.Errorf("cluster %s control-plane set-instance-type needs --%s", kind, skipTypeCheckFlag)
		}
	}
}

func TestEditDistance(t *testing.T) {
	for _, testCase := range []struct {
		left, right string
		want        int
	}{
		{"", "", 0}, {"m5.large", "m5.large", 0}, {"m5.larg", "m5.large", 1}, {"m5.large", "m6.large", 1},
		{"kitten", "sitting", 3}, {"", "abc", 3},
	} {
		if got := editDistance(testCase.left, testCase.right); got != testCase.want {
			t.Errorf("editDistance(%q, %q) = %d, want %d", testCase.left, testCase.right, got, testCase.want)
		}
	}
}

func TestNodeGroupUpgradeOnAwsStillRefusesWhenTheCatalogAnswers404(t *testing.T) {
	mock := &instanceTypeCheckMock{kind: "aws", catalogError: routeNotServedError()}
	_, runError := runNodeGroupUpgrade(t, mock, "m5.large")
	if runError == nil || !strings.Contains(runError.Error(), "--skip-type-check") || len(mock.sent) != 0 {
		t.Fatalf("an AWS catalog that cannot be read must refuse naming --skip-type-check, got %v, sent %v", runError, mock.sent)
	}
}

// routeNotServedError is the platform router's answer for a path it does
// not serve: 404 with the bare "Not Found" detail.
func routeNotServedError() error {
	return &client.UnexpectedResponseError{StatusCode: 404, Detail: client.RouterNotFoundDetail}
}

func TestProviderKindForLabelPanicsOnALabelThatIsNoProviders(t *testing.T) {
	for kind, family := range providerFamilies {
		if got := providerKindForLabel(family.label); got != kind {
			t.Errorf("providerKindForLabel(%q) = %q, want %q", family.label, got, kind)
		}
	}
	defer func() {
		if recover() == nil {
			t.Fatal("a label that drifted from providerFamilies must fail loudly, not leave the command unchecked")
		}
	}()
	providerKindForLabel("Morpheus")
}

// Every refusal ends with the command that lists the catalog: that command,
// and each flag it names, must exist, or the refusal sends the reader to a
// command that fails.
func TestInstanceTypeListCommandsExist(t *testing.T) {
	for _, kind := range allCloudClusterKinds {
		catalog, known := instanceTypeCatalogFor(string(kind))
		if !known {
			continue
		}
		words := strings.Fields(fmt.Sprintf(catalog.listCommand, testClusterID))
		if len(words) < 2 || words[0] != "ankra" {
			t.Errorf("%s: list command %q does not start with ankra", kind, catalog.listCommand)
			continue
		}
		var path, flags []string
		for _, word := range words[1:] {
			switch {
			case strings.HasPrefix(word, "--"):
				flags = append(flags, strings.TrimPrefix(word, "--"))
			case len(flags) == 0:
				path = append(path, word)
			}
		}
		command, _, findError := rootCmd.Find(path)
		if findError != nil || command.Name() != path[len(path)-1] {
			t.Errorf("%s: %q names no command (%v)", kind, catalog.listCommand, findError)
			continue
		}
		for _, flag := range flags {
			if command.Flags().Lookup(flag) == nil {
				t.Errorf("%s: %q passes --%s, which %s does not take", kind, catalog.listCommand, flag, command.CommandPath())
			}
		}
	}
}

// UpCloud's plans are read under the cluster's own credential (#1024's
// ListUpcloudClusterPlans), so a plan the cluster cannot use is refused there
// too.
func TestNodeGroupUpgradeRefusesAnUpcloudPlanTheClusterCannotUse(t *testing.T) {
	mock := &instanceTypeCheckMock{kind: "upcloud", upcloudPlans: []string{"2xCPU-4GB", "4xCPU-8GB", "DEV-1xCPU-1GB"}}
	_, runError := runNodeGroupUpgrade(t, mock, "4xcpu-8gb")
	if exitCodeFor(runError) != exitUsage || len(mock.sent) != 0 {
		t.Fatalf("an unknown plan must exit 2 before sending, got %v, sent %v", runError, mock.sent)
	}
	for _, want := range []string{`"4xcpu-8gb" is not one of the UpCloud plans this cluster can use`, "Did you mean: 4xCPU-8GB", "ankra cluster upcloud plans --cluster " + testClusterID} {
		if !strings.Contains(runError.Error(), want) {
			t.Errorf("expected %q in:\n%s", want, runError)
		}
	}
	if _, okError := runNodeGroupUpgrade(t, mock, "4xCPU-8GB"); okError != nil || len(mock.sent) != 1 || mock.sent[0] != "4xCPU-8GB" {
		t.Fatalf("a plan in the catalog must be sent as given, got %v, sent %v", okError, mock.sent)
	}
}
