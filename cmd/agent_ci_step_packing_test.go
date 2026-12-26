package cmd

// Tests for `ankra cluster agent ci set --step-packing` and the lines `get`
// prints for it (ankra-jkb3it.4).

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

func agentCIStepPackingSettings(mode string, isSupported bool) *client.AgentCISettings {
	settings := newAgentCISettings()
	settings.CIStepPacking = &mode
	settings.SupportsStepPacking = &isSupported
	return settings
}

func TestClusterAgentCISetSendsOnlyStepPacking(t *testing.T) {
	mock := &agentCIMock{settings: agentCIStepPackingSettings(client.AgentCIStepPackingOn, true)}
	output, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--step-packing", " ON ")
	if runError != nil {
		t.Fatalf("set: %v", runError)
	}
	sent, encodeError := json.Marshal(mock.lastUpdate)
	if encodeError != nil || string(sent) != `{"ci_step_packing":"on"}` {
		t.Errorf("sent %s (%v), want step packing alone", sent, encodeError)
	}
	for _, expected := range []string{"Step packing:          on", "Packing support:       advertised",
		agentCIPayloadOnlySentence} {
		if !strings.Contains(output, expected) {
			t.Errorf("output is missing %q:\n%s", expected, output)
		}
	}
}

func TestClusterAgentCISetRefusesAnUnknownStepPackingMode(t *testing.T) {
	for _, value := range []string{"", "shadow", "true"} {
		mock := &agentCIMock{settings: newAgentCISettings()}
		_, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--step-packing", value)
		if runError == nil || exitCodeFor(runError) != exitUsage ||
			!strings.Contains(runError.Error(), "--step-packing must be off, on") {
			t.Errorf("%q: error = %v, want a usage error naming the modes", value, runError)
		}
		if mock.updateCalls != 0 {
			t.Errorf("%q: an unknown mode must send nothing, sent %d", value, mock.updateCalls)
		}
	}
}

func TestClusterAgentCISetFailsWhenThePlatformDidNotStoreStepPacking(t *testing.T) {
	_, runError := runAgentCICommand(t, &agentCIMock{settings: newAgentCISettings()},
		"cluster", "agent", "ci", "set", "--workers", "2", "--step-packing", "on")
	if runError == nil || exitCodeFor(runError) != exitError ||
		!strings.Contains(runError.Error(), "did not store --step-packing on") {
		t.Fatalf("error = %v, want a runtime error naming the unstored flag", runError)
	}
}

func TestClusterAgentCIGetSaysWhetherStepPackingIsInEffect(t *testing.T) {
	const notAdvertised = "Step packing is on, but this cluster's agent does not advertise it"
	for name, testCase := range map[string]struct {
		settings  *client.AgentCISettings
		expected  string
		forbidden string
	}{
		"on and supported": {agentCIStepPackingSettings("on", true), "Step packing:          on", notAdvertised},
		"on, older agent":  {agentCIStepPackingSettings("on", false), notAdvertised, "Packing support:       advertised"},
		"off, older agent": {agentCIStepPackingSettings("off", false), "Step packing:          off", notAdvertised},
		"older platform":   {newAgentCISettings(), "Pipeline-step workers:", "Step packing"},
	} {
		output, runError := runAgentCICommand(t, &agentCIMock{settings: testCase.settings}, "cluster", "agent", "ci", "get")
		if runError != nil {
			t.Fatalf("%s: get: %v", name, runError)
		}
		if !strings.Contains(output, testCase.expected) || strings.Contains(output, testCase.forbidden) {
			t.Errorf("%s: want %q and not %q in:\n%s", name, testCase.expected, testCase.forbidden, output)
		}
	}
}
