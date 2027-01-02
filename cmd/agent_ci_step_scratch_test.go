package cmd

// Tests for `ankra cluster agent ci set --step-scratch` and the lines `get`
// prints about it: the value is validated before anything is sent, a platform
// that predates the setting is never read as "node", and a storage class the
// agent refuses is said before the next run fails on it.

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

func agentCIStepScratchSettings(mode string, status string, isSupported bool) *client.AgentCISettings {
	settings := newAgentCISettings()
	if mode != "" {
		settings.CIStepScratch = &mode
	}
	settings.CIStepScratchStatus = &status
	settings.SupportsStepScratch = &isSupported
	return settings
}

func TestClusterAgentCISetSendsOnlyStepScratch(t *testing.T) {
	for value, wantBody := range map[string]string{
		"storage-class":   `{"ci_step_scratch":"storage_class"}`,
		" Storage_Class ": `{"ci_step_scratch":"storage_class"}`,
		"node":            `{"ci_step_scratch":"node"}`,
	} {
		t.Run(value, func(t *testing.T) {
			mock := &agentCIMock{settings: agentCIStepScratchSettings(client.AgentCIStepScratchStorageClass,
				client.AgentCIStepScratchStatusRequested, true)}
			output, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--step-scratch", value)
			if runError != nil {
				t.Fatalf("set: %v", runError)
			}
			sent, encodeError := json.Marshal(mock.lastUpdate)
			if encodeError != nil || string(sent) != wantBody {
				t.Errorf("sent %s (%v), want %s", sent, encodeError, wantBody)
			}
			for _, expected := range []string{"Step scratch:          storage-class",
				"Scratch support:       advertised", agentCIPayloadOnlySentence} {
				if !strings.Contains(output, expected) {
					t.Errorf("output is missing %q:\n%s", expected, output)
				}
			}
			if strings.Contains(output, "re-rendering") {
				t.Errorf("a step-scratch-only write is reported as a release re-render:\n%s", output)
			}
		})
	}
}

func TestClusterAgentCISetRefusesAnUnknownStepScratch(t *testing.T) {
	for _, value := range []string{"", "on", "storage", "upcloud-block-storage-standard"} {
		mock := &agentCIMock{settings: newAgentCISettings()}
		_, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--step-scratch", value)
		if runError == nil || exitCodeFor(runError) != exitUsage ||
			!strings.Contains(runError.Error(), "--step-scratch must be node, storage-class") {
			t.Errorf("%q: error = %v, want a usage error that names the values", value, runError)
		}
		if mock.updateCalls != 0 {
			t.Errorf("%q: an unknown value must send nothing, sent %d", value, mock.updateCalls)
		}
	}
}

// A platform older than the setting stores the rest and answers without the
// status. The command must not exit 0 as if scratch had moved.
func TestClusterAgentCISetFailsWhenThePlatformDidNotStoreStepScratch(t *testing.T) {
	_, runError := runAgentCICommand(t, &agentCIMock{settings: newAgentCISettings()},
		"cluster", "agent", "ci", "set", "--workers", "2", "--step-scratch", "storage-class")
	if runError == nil || exitCodeFor(runError) != exitError ||
		!strings.Contains(runError.Error(), "did not store --step-scratch storage-class") {
		t.Fatalf("error = %v, want a runtime error naming the flag", runError)
	}
}

func TestClusterAgentCIGetSaysWhereStepScratchLives(t *testing.T) {
	const refusesEveryStep = "so the agent refuses every step"
	for name, testCase := range map[string]struct {
		settings  *client.AgentCISettings
		expected  []string
		forbidden []string
	}{
		"never chosen": {
			settings:  agentCIStepScratchSettings("", client.AgentCIStepScratchStatusNode, true),
			expected:  []string{"Step scratch:          node", "Scratch support:       advertised"},
			forbidden: []string{"Step scratch is set to"},
		},
		"on the storage class": {
			settings: agentCIStepScratchSettings(client.AgentCIStepScratchStorageClass,
				client.AgentCIStepScratchStatusRequested, true),
			expected:  []string{"Step scratch:          storage-class"},
			forbidden: []string{"Step scratch is set to"},
		},
		"older agent": {
			settings: agentCIStepScratchSettings(client.AgentCIStepScratchStorageClass,
				client.AgentCIStepScratchStatusAgentUnsupported, false),
			expected:  []string{"Scratch support:       not advertised", "stays on the node's disk, as under node"},
			forbidden: []string{refusesEveryStep},
		},
		"no storage class": {
			settings: agentCIStepScratchSettings(client.AgentCIStepScratchStorageClass,
				client.AgentCIStepScratchStatusNoStorageClass, true),
			expected: []string{"the cluster has no CI storage class", refusesEveryStep},
		},
		"class on the node's disk": {
			settings: agentCIStepScratchSettings(client.AgentCIStepScratchStorageClass,
				client.AgentCIStepScratchStatusNodeLocalStorageClass, true),
			expected: []string{"storage class proxmox-csi keeps its volumes on the node's own disk", refusesEveryStep},
		},
		"class without a provisioner": {
			settings: agentCIStepScratchSettings(client.AgentCIStepScratchStorageClass,
				client.AgentCIStepScratchStatusNoProvisionerStorageClass, true),
			expected: []string{"storage class proxmox-csi creates no volumes", refusesEveryStep},
		},
		"class that keeps its volumes": {
			settings: agentCIStepScratchSettings(client.AgentCIStepScratchStorageClass,
				client.AgentCIStepScratchStatusRetainStorageClass, true),
			expected: []string{"reclaimPolicy Retain", refusesEveryStep, "--step-scratch node"},
		},
		"older platform": {
			settings:  newAgentCISettings(),
			forbidden: []string{"Step scratch", "Scratch support"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			output, runError := runAgentCICommand(t, &agentCIMock{settings: testCase.settings},
				"cluster", "agent", "ci", "get")
			if runError != nil {
				t.Fatalf("get: %v", runError)
			}
			for _, expected := range testCase.expected {
				if !strings.Contains(output, expected) {
					t.Errorf("output is missing %q:\n%s", expected, output)
				}
			}
			for _, forbidden := range testCase.forbidden {
				if strings.Contains(output, forbidden) {
					t.Errorf("output carries %q:\n%s", forbidden, output)
				}
			}
		})
	}
}

// Structured output keeps stdout parseable, so the reason steps will not run
// goes to stderr, and only on the write that chose it.
func TestClusterAgentCISetStructuredOutputWarnsAboutStepScratch(t *testing.T) {
	settings := agentCIStepScratchSettings(client.AgentCIStepScratchStorageClass,
		client.AgentCIStepScratchStatusAgentUnsupported, false)
	writeSelectedClusterJSON(t)
	setMockClient(t, &agentCIMock{settings: settings})
	t.Cleanup(func() { resetTreeFlags(t, agentCICommands(t)...) })
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs([]string{"cluster", "agent", "ci", "set", "--step-scratch", "storage-class", "-o", "json"})
	if runError := rootCmd.Execute(); runError != nil {
		t.Fatalf("set: %v", runError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal(stdout.Bytes(), &decoded); decodeError != nil {
		t.Fatalf("stdout is not parseable JSON (%v):\n%s", decodeError, stdout.String())
	}
	if decoded["ci_step_scratch"] != "storage_class" || decoded["ci_step_scratch_status"] != "agent_unsupported" ||
		decoded["supports_step_scratch"] != false {
		t.Errorf("decoded = %v", decoded)
	}
	if !strings.Contains(stderr.String(), "Warning: Step scratch is set to storage-class") {
		t.Errorf("stderr = %q, want the warning", stderr.String())
	}
}
