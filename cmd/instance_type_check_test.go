package cmd

import (
	"context"
	"errors"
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
	morpheus     []client.MorpheusPlan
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

func (m *instanceTypeCheckMock) ListMorpheusClusterPlans(clusterID string) ([]client.MorpheusPlan, error) {
	m.catalogReads++
	if m.catalogError != nil {
		return nil, m.catalogError
	}
	return m.morpheus, nil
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
	mock := &instanceTypeCheckMock{kind: "morpheus", morpheus: []client.MorpheusPlan{{ID: 12, Name: "Medium"}, {ID: 14, Name: "Large"}}}
	setMockClient(t, mock)
	run := func(instanceType string, extra ...string) error {
		t.Helper()
		resetTreeFlags(t, clusterNodeGroupAddCmd)
		arguments := append([]string{"cluster", "node-group", "add", testClusterID, "--name", "batch",
			"--instance-type", instanceType, "--wait"}, extra...)
		var runError error
		_ = captureStdout(t, func() { _, runError = executeCommand(arguments...) })
		return runError
	}
	t.Cleanup(func() { resetTreeFlags(t, clusterNodeGroupAddCmd) })

	byName := run("medium")
	if exitCodeFor(byName) != exitUsage || !strings.Contains(byName.Error(), `the plan "Medium" is ID 12`) {
		t.Fatalf("a plan given by name must exit 2 naming its ID, got %v", byName)
	}
	readsBefore := mock.catalogReads
	skipped := run("medium", "--skip-type-check")
	if exitCodeFor(skipped) != exitUsage {
		t.Fatalf("a name is not a plan ID even with --skip-type-check, got %v", skipped)
	}
	if mock.catalogReads != readsBefore {
		t.Fatalf("--skip-type-check must not read the catalog, read %d time(s)", mock.catalogReads-readsBefore)
	}
	unknown := run("99")
	if exitCodeFor(unknown) != exitUsage || !strings.Contains(unknown.Error(), "Its service plan IDs: 12 (Medium), 14 (Large)") || strings.Contains(unknown.Error(), "Did you mean") {
		t.Fatalf("an unknown plan ID must exit 2 listing the plans, got %v", unknown)
	}
	if len(mock.sent) != 0 {
		t.Fatalf("a refused plan was sent: %v", mock.sent)
	}
	if okError := run("14"); okError != nil || len(mock.sent) != 1 || mock.sent[0] != "14" {
		t.Fatalf("a plan ID in the catalog must be sent, got %v, sent %v", okError, mock.sent)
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
	for _, want := range []string{"checks the service plan ID against HPE Morpheus's catalog", "--skip-type-check", "an integer, not by the plan's name"} {
		if !strings.Contains(morpheus, want) {
			t.Errorf("expected %q in:\n%s", want, morpheus)
		}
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

func TestNodeGroupAddOnMorpheusSendsAPlanIDUncheckedWhileThePlanListIsNotServed(t *testing.T) {
	mock := &instanceTypeCheckMock{kind: "morpheus", catalogError: routeNotServedError()}
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, clusterNodeGroupAddCmd) })
	var output string
	var runError error
	_ = captureStdout(t, func() {
		output, runError = executeCommand("cluster", "node-group", "add", testClusterID, "--name", "batch", "--instance-type", "14", "--wait")
	})
	if runError != nil || len(mock.sent) != 1 || mock.sent[0] != "14" {
		t.Fatalf("a plan ID must be sent while the platform does not list the plans, got %v, sent %v", runError, mock.sent)
	}
	if !strings.Contains(output, "sent without checking") {
		t.Fatalf("the unchecked send must say so on stderr:\n%s", output)
	}
	resetTreeFlags(t, clusterNodeGroupAddCmd)
	_ = captureStdout(t, func() {
		_, runError = executeCommand("cluster", "node-group", "add", testClusterID, "--name", "batch", "--instance-type", "medium", "--wait")
	})
	if exitCodeFor(runError) != exitUsage || len(mock.sent) != 1 {
		t.Fatalf("a name is still not a plan ID, got %v, sent %v", runError, mock.sent)
	}
}

func TestNodeGroupUpgradeOnAwsStillRefusesWhenTheCatalogAnswers404(t *testing.T) {
	mock := &instanceTypeCheckMock{kind: "aws", catalogError: routeNotServedError()}
	_, runError := runNodeGroupUpgrade(t, mock, "m5.large")
	if runError == nil || !strings.Contains(runError.Error(), "--skip-type-check") || len(mock.sent) != 0 {
		t.Fatalf("an AWS catalog that cannot be read must refuse naming --skip-type-check, got %v, sent %v", runError, mock.sent)
	}
}

func TestMorpheusPlansForAClusterExplainsANotServedList(t *testing.T) {
	mock := &instanceTypeCheckMock{kind: "morpheus", catalogError: routeNotServedError()}
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, morpheusPlansCmd) })
	_, runError := executeCommand("cluster", "morpheus", "plans", "--cluster", testClusterID)
	if exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "--credential-id") {
		t.Fatalf("a plan list the platform does not serve must exit 3 naming --credential-id, got %v (exit %d)", runError, exitCodeFor(runError))
	}
}

// routeNotServedError is the platform router's answer for a path it does
// not serve: 404 with the bare "Not Found" detail.
func routeNotServedError() error {
	return &client.UnexpectedResponseError{StatusCode: 404, Detail: client.RouterNotFoundDetail}
}

func TestNodeGroupAddOnMorpheusRefusesWhenTheClusterIsNotFound(t *testing.T) {
	mock := &instanceTypeCheckMock{kind: "morpheus", catalogError: &client.UnexpectedResponseError{StatusCode: 404, Detail: "Cluster or credential not found"}}
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, clusterNodeGroupAddCmd) })
	var runError error
	_ = captureStdout(t, func() {
		_, runError = executeCommand("cluster", "node-group", "add", testClusterID, "--name", "batch", "--instance-type", "14", "--wait")
	})
	if runError == nil || !strings.Contains(runError.Error(), "--skip-type-check") || len(mock.sent) != 0 {
		t.Fatalf("a handler's own 404 is a failed read, not a route the platform does not serve, got %v, sent %v", runError, mock.sent)
	}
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
