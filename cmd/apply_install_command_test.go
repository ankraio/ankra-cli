package cmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

const (
	applyInstallCommandToken = "ank_cai_install-token-value"
	applyInstallCommand      = "helm upgrade --install ankra-agent oci://registry.example.com/ankra/ankra-agent\n" +
		"    --namespace ankra --set config.token=" + applyInstallCommandToken
	applyInstallCommandClusterID = "0b7c4d0c-2222-2222-2222-222222222222"
)

// applyNewClusterMock answers an apply the way the platform answers the first
// apply of a new cluster: with the agent install command.
type applyNewClusterMock struct {
	applied []client.CreateImportClusterRequest
}

func (mock *applyNewClusterMock) ApplyCluster(_ context.Context, request client.CreateImportClusterRequest, _ bool) (*client.ImportResponse, bool, error) {
	mock.applied = append(mock.applied, request)
	return &client.ImportResponse{Name: request.Name, ClusterId: applyInstallCommandClusterID, ImportCommand: applyInstallCommand}, false, nil
}

// runApplyOfANewCluster applies the document with the extra flags and returns
// stdout, what cobra wrote (stderr included) and the error.
func runApplyOfANewCluster(t *testing.T, isTerminal bool, flags ...string) (*applyNewClusterMock, string, string, error) {
	t.Helper()
	resetClusterApplyFlags(t)
	mock := &applyNewClusterMock{}
	setMockClient(t, mock)
	originalIsTerminal := stdoutIsTerminal
	stdoutIsTerminal = func() bool { return isTerminal }
	t.Cleanup(func() { stdoutIsTerminal = originalIsTerminal })

	var commandOutput string
	var executeError error
	stdout := captureStdout(t, func() {
		commandOutput, executeError = executeCommand(append([]string{"cluster", "apply", "-f", writeApplyOverrideDocument(t)}, flags...)...)
	})
	return mock, stdout, commandOutput, executeError
}

func TestClusterApplyPrintsTheInstallCommandOnATerminal(t *testing.T) {
	_, stdout, _, executeError := runApplyOfANewCluster(t, true)
	if executeError != nil {
		t.Fatalf("apply failed: %v", executeError)
	}
	if !strings.Contains(stdout, "To install the Ankra agent, run:") || !strings.Contains(stdout, "--set config.token="+applyInstallCommandToken) {
		t.Errorf("a terminal must still be shown the install command:\n%s", stdout)
	}
}

func TestClusterApplyKeepsTheInstallCommandOutOfPipedText(t *testing.T) {
	_, stdout, commandOutput, executeError := runApplyOfANewCluster(t, false)
	if executeError != nil {
		t.Fatalf("apply failed: %v", executeError)
	}
	if strings.Contains(stdout+commandOutput, applyInstallCommandToken) {
		t.Errorf("piped text output carries the agent token:\n%s%s", stdout, commandOutput)
	}
	for _, want := range []string{
		"Cluster 'hello-fleet' imported!",
		"ankra cluster agent token --cluster hello-fleet",
		"--install-command show",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output does not say %q:\n%s", want, stdout)
		}
	}
}

func TestClusterApplyInstallCommandShowPrintsItWhenPiped(t *testing.T) {
	_, stdout, _, executeError := runApplyOfANewCluster(t, false, "--install-command", "show")
	if executeError != nil {
		t.Fatalf("apply failed: %v", executeError)
	}
	if !strings.Contains(stdout, "--set config.token="+applyInstallCommandToken) {
		t.Errorf("--install-command show must print the install command:\n%s", stdout)
	}
}

func TestClusterApplyInstallCommandHideLeavesItOutEverywhere(t *testing.T) {
	for name, testCase := range map[string]struct {
		isTerminal bool
		flags      []string
	}{
		"text on a terminal": {true, []string{"--install-command", "hide"}},
		"json":               {false, []string{"--install-command", "hide", "-o", "json"}},
		"yaml":               {false, []string{"--install-command", "hide", "-o", "yaml"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, stdout, commandOutput, executeError := runApplyOfANewCluster(t, testCase.isTerminal, testCase.flags...)
			if executeError != nil {
				t.Fatalf("apply failed: %v", executeError)
			}
			everything := stdout + commandOutput
			if strings.Contains(everything, applyInstallCommandToken) {
				t.Errorf("--install-command hide printed the agent token:\n%s", everything)
			}
			if !strings.Contains(everything, "ankra cluster agent token --cluster hello-fleet") {
				t.Errorf("output does not say how to print the install command:\n%s", everything)
			}
		})
	}
}

// A script that reads import_command from -o json keeps getting it: the field
// only goes when --install-command hide asks, and stderr says what it carries.
func TestClusterApplyJSONKeepsImportCommandAndSaysWhatItCarries(t *testing.T) {
	_, _, commandOutput, executeError := runApplyOfANewCluster(t, false, "-o", "json")
	if executeError != nil {
		t.Fatalf("apply failed: %v", executeError)
	}
	notice, document, isFound := strings.Cut(commandOutput, "\n")
	if !isFound || !strings.Contains(notice, "import_command carries this cluster's agent token") {
		t.Fatalf("no notice about the field ahead of the document:\n%s", commandOutput)
	}
	var response client.ImportResponse
	if decodeError := json.Unmarshal([]byte(document), &response); decodeError != nil {
		t.Fatalf("the document is not JSON: %v\n%s", decodeError, document)
	}
	if response.ImportCommand != applyInstallCommand || response.ClusterId != applyInstallCommandClusterID {
		t.Errorf("document = %+v, want import_command kept as the platform sent it", response)
	}
}

func TestClusterApplyJSONWithHideKeepsTheFieldEmpty(t *testing.T) {
	_, _, commandOutput, executeError := runApplyOfANewCluster(t, false, "--install-command", "hide", "-o", "json")
	if executeError != nil {
		t.Fatalf("apply failed: %v", executeError)
	}
	_, document, _ := strings.Cut(commandOutput, "\n")
	var fields map[string]any
	if decodeError := json.Unmarshal([]byte(document), &fields); decodeError != nil {
		t.Fatalf("the document is not JSON: %v\n%s", decodeError, document)
	}
	if value, isPresent := fields["import_command"]; !isPresent || value != "" {
		t.Errorf("import_command = %v (present %v), want the field kept and empty", value, isPresent)
	}
	if fields["cluster_id"] != applyInstallCommandClusterID {
		t.Errorf("cluster_id = %v, want the rest of the answer kept", fields["cluster_id"])
	}
}

func TestClusterApplyRefusesAnUnknownInstallCommandValueBeforeApplying(t *testing.T) {
	mock, _, _, executeError := runApplyOfANewCluster(t, true, "--install-command", "never")
	if executeError == nil || exitCodeFor(executeError) != exitUsage {
		t.Fatalf("error = %v, want a usage error", executeError)
	}
	if len(mock.applied) != 0 {
		t.Errorf("applied %d times, want nothing sent for a mistyped flag", len(mock.applied))
	}
}

// An apply to a cluster that already exists carries no install command, and
// its output is what it was.
func TestClusterApplyOfAnExistingClusterIsUnchanged(t *testing.T) {
	resetClusterApplyFlags(t)
	setMockClient(t, &applyOverrideMock{})
	var commandOutput string
	stdout := captureStdout(t, func() {
		commandOutput, _ = executeCommand("cluster", "apply", "-f", writeApplyOverrideDocument(t), "-o", "json")
	})
	if strings.Contains(stdout+commandOutput, "agent token") {
		t.Errorf("an apply with no install command mentions one:\n%s%s", stdout, commandOutput)
	}
	var response client.ImportResponse
	if decodeError := json.Unmarshal([]byte(commandOutput), &response); decodeError != nil {
		t.Fatalf("the output is not one JSON document: %v\n%s", decodeError, commandOutput)
	}
}

const applyInstallCommandHintLead = "Print it where you install the agent with: "

// agentTokenReadMock answers the cluster lookup and the agent token read for
// the cluster an apply has just created.
type agentTokenReadMock struct {
	tokenReads []string
}

func (mock *agentTokenReadMock) GetCluster(name string) (client.ClusterListItem, error) {
	if name != "hello-fleet" {
		return client.ClusterListItem{}, client.ErrClusterNotFound
	}
	return client.ClusterListItem{ID: applyInstallCommandClusterID, Name: name}, nil
}

func (mock *agentTokenReadMock) GetAgentToken(clusterID string) (*client.AgentToken, error) {
	mock.tokenReads = append(mock.tokenReads, clusterID)
	return &client.AgentToken{Token: applyInstallCommandToken, ClusterID: clusterID, Command: applyInstallCommand}, nil
}

// hintedAgentTokenCommand returns the command a piped apply names for
// printing the install command, as the words after "ankra".
func hintedAgentTokenCommand(t *testing.T, stdout string) []string {
	t.Helper()
	for _, line := range strings.Split(stdout, "\n") {
		if hinted, isHint := strings.CutPrefix(line, applyInstallCommandHintLead); isHint {
			words := strings.Fields(hinted)
			if len(words) < 2 || words[0] != "ankra" {
				t.Fatalf("the hint is not an ankra command: %q", line)
			}
			return words[1:]
		}
	}
	t.Fatalf("no line starts with %q:\n%s", applyInstallCommandHintLead, stdout)
	return nil
}

func TestClusterApplyPipedTextNamesTheAgentTokenCommandOnceOnStdout(t *testing.T) {
	_, stdout, commandOutput, executeError := runApplyOfANewCluster(t, false)
	if executeError != nil {
		t.Fatalf("apply failed: %v", executeError)
	}
	const hint = "ankra cluster agent token --cluster hello-fleet"
	if count := strings.Count(stdout, hint); count != 1 {
		t.Errorf("stdout names the command %d times, want once:\n%s", count, stdout)
	}
	if count := strings.Count(stdout, applyInstallCommandHintLead); count != 1 {
		t.Errorf("stdout carries the hint line %d times, want once:\n%s", count, stdout)
	}
	if strings.Contains(commandOutput, hint) {
		t.Errorf("text output repeats the hint on stderr:\n%s", commandOutput)
	}
}

// The command a piped apply names has to exist, take --cluster, and print the
// install command the apply left out.
func TestClusterApplyHintedCommandPrintsTheInstallCommand(t *testing.T) {
	_, applyStdout, _, applyError := runApplyOfANewCluster(t, false)
	if applyError != nil {
		t.Fatalf("apply failed: %v", applyError)
	}
	hinted := hintedAgentTokenCommand(t, applyStdout)

	hintedCommand, remaining, findError := rootCmd.Find(hinted)
	if findError != nil || hintedCommand != clusterAgentTokenCmd {
		t.Fatalf("%v resolves to %v (%v), want the agent token command", hinted, hintedCommand, findError)
	}
	if len(remaining) != 2 || remaining[0] != "--"+activeClusterFlagName || hintedCommand.InheritedFlags().Lookup(activeClusterFlagName) == nil {
		t.Fatalf("left over %v, want --%s and a value the command accepts", remaining, activeClusterFlagName)
	}

	resetTreeFlags(t, clusterAgentTokenCmd)
	t.Cleanup(func() { resetTreeFlags(t, clusterAgentTokenCmd) })
	mock := &agentTokenReadMock{}
	setMockClient(t, mock)
	var executeError error
	stdout := captureStdout(t, func() {
		_, executeError = executeCommand(hinted...)
	})
	if executeError != nil {
		t.Fatalf("%v failed: %v", hinted, executeError)
	}
	if len(mock.tokenReads) != 1 || mock.tokenReads[0] != applyInstallCommandClusterID {
		t.Errorf("token reads = %v, want one for the cluster the apply created", mock.tokenReads)
	}
	if !strings.Contains(stdout, applyInstallCommand) {
		t.Errorf("the hinted command did not print the install command:\n%s", stdout)
	}
}

// Whether the install command is printed never changes how an apply exits: a
// first apply and a repeat apply both succeed in every mode.
func TestClusterApplyInstallCommandModeNeverChangesTheExitCode(t *testing.T) {
	modes := map[string][]string{
		"auto":       nil,
		"show":       {"--install-command", "show"},
		"hide":       {"--install-command", "hide"},
		"json":       {"-o", "json"},
		"json, hide": {"--install-command", "hide", "-o", "json"},
	}
	for name, flags := range modes {
		for _, isTerminal := range []bool{true, false} {
			_, _, _, firstError := runApplyOfANewCluster(t, isTerminal, flags...)
			if exitCodeFor(firstError) != exitOK {
				t.Errorf("%s (terminal %v): first apply exits %d (%v), want 0", name, isTerminal, exitCodeFor(firstError), firstError)
			}

			resetClusterApplyFlags(t)
			setMockClient(t, &applyOverrideMock{})
			var repeatError error
			captureStdout(t, func() {
				_, repeatError = executeCommand(append([]string{"cluster", "apply", "-f", writeApplyOverrideDocument(t)}, flags...)...)
			})
			if exitCodeFor(repeatError) != exitOK {
				t.Errorf("%s (terminal %v): repeat apply exits %d (%v), want 0", name, isTerminal, exitCodeFor(repeatError), repeatError)
			}
		}
	}
}
