package cmd

// Tests for `ankra cluster agent ci set --warm-pods` and `--automatic-sizing`
// and the lines `get` prints for them (ankra-rctc5p): each value is validated
// before anything is sent, 0 warm pods is sent rather than dropped, a write
// naming only them is reported as applying to the next dispatched step rather
// than as a release re-render, and a platform that predates the settings is
// never read as 0 or "off".

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"ankra/internal/client"
)

func agentCIWarmPodsSettings(warmPods int, isWarmPodsSupported bool, automaticSizing string) *client.AgentCISettings {
	settings := newAgentCISettings()
	settings.CIWarmPods = &warmPods
	settings.SupportsWarmPods = &isWarmPodsSupported
	settings.CIAutomaticSizing = &automaticSizing
	return settings
}

func TestClusterAgentCISetSendsOnlyTheWarmPods(t *testing.T) {
	for _, warmPods := range []int{0, 4, 128} {
		t.Run(strconv.Itoa(warmPods), func(t *testing.T) {
			mock := &agentCIMock{settings: agentCIWarmPodsSettings(4, true, client.AgentCIAutomaticSizingOff)}
			output, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--warm-pods", strconv.Itoa(warmPods))
			if runError != nil {
				t.Fatalf("set: %v", runError)
			}
			update := mock.lastUpdate
			if update.CIWarmPods == nil || *update.CIWarmPods != warmPods {
				t.Fatalf("warm pods sent = %v, want %d", update.CIWarmPods, warmPods)
			}
			if update.CIWorkerCount != nil || update.CIStorageClass != nil || update.CIPlacement != nil ||
				update.ClearPlacement || update.CIAutomaticSizing != nil || update.CIInPlaceCPUResize != nil {
				t.Errorf("a warm-pods-only write sent other settings: %+v", update)
			}
			for _, expected := range []string{"Warm pods:             4", "Warm pods support:     advertised",
				"Automatic sizing:      off", agentCIPayloadOnlySentence} {
				if !strings.Contains(output, expected) {
					t.Errorf("output is missing %q:\n%s", expected, output)
				}
			}
			if strings.Contains(output, "re-rendering") {
				t.Errorf("a payload-only write is reported as a release re-render:\n%s", output)
			}
		})
	}
}

func TestClusterAgentCISetSendsOnlyTheAutomaticSizing(t *testing.T) {
	mock := &agentCIMock{settings: agentCIWarmPodsSettings(0, true, client.AgentCIAutomaticSizingShadow)}
	output, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--automatic-sizing", " Shadow ")
	if runError != nil {
		t.Fatalf("set: %v", runError)
	}
	update := mock.lastUpdate
	if update.CIAutomaticSizing == nil || *update.CIAutomaticSizing != client.AgentCIAutomaticSizingShadow {
		t.Fatalf("automatic sizing sent = %v, want shadow", update.CIAutomaticSizing)
	}
	if update.CIWarmPods != nil || update.CIWorkerCount != nil {
		t.Errorf("an automatic-sizing-only write sent other settings: %+v", update)
	}
	for _, expected := range []string{"Automatic sizing:      shadow", "Warm pods:             0 (off)",
		agentCIPayloadOnlySentence} {
		if !strings.Contains(output, expected) {
			t.Errorf("output is missing %q:\n%s", expected, output)
		}
	}
	if strings.Contains(output, "Automatic sizing support") {
		t.Errorf("automatic sizing has no agent capability to show:\n%s", output)
	}
}

func TestClusterAgentCISetRefusesWarmPodsOutOfRange(t *testing.T) {
	for _, value := range []string{"-1", "129", "1000"} {
		t.Run(value, func(t *testing.T) {
			mock := &agentCIMock{settings: newAgentCISettings()}
			_, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--warm-pods="+value)
			if runError == nil || exitCodeFor(runError) != exitUsage {
				t.Fatalf("error = %v, want a usage error", runError)
			}
			if !strings.Contains(runError.Error(), "--warm-pods must be between 0 and 128") {
				t.Errorf("the refusal names the flag and its bounds: %v", runError)
			}
			if mock.updateCalls != 0 {
				t.Errorf("an out-of-range count must send nothing, sent %d", mock.updateCalls)
			}
		})
	}
}

func TestClusterAgentCISetRefusesAnUnknownAutomaticSizingMode(t *testing.T) {
	for _, value := range []string{"", "auto", "true", "1"} {
		t.Run(value, func(t *testing.T) {
			mock := &agentCIMock{settings: newAgentCISettings()}
			_, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--automatic-sizing", value)
			if runError == nil || exitCodeFor(runError) != exitUsage {
				t.Fatalf("error = %v, want a usage error", runError)
			}
			if !strings.Contains(runError.Error(), "--automatic-sizing must be off, shadow, on") {
				t.Errorf("the refusal names the flag and its modes: %v", runError)
			}
			if mock.updateCalls != 0 {
				t.Errorf("an unknown mode must send nothing, sent %d", mock.updateCalls)
			}
		})
	}
}

// A platform older than the settings drops members it does not know when
// another one is named, stores the rest, and answers without them. The
// command must not exit 0 as if they were set.
func TestClusterAgentCISetFailsWhenThePlatformDidNotStoreTheWarmPods(t *testing.T) {
	mock := &agentCIMock{settings: newAgentCISettings()}
	writeSelectedClusterJSON(t)
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, agentCICommands(t)...) })
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs([]string{"cluster", "agent", "ci", "set", "--workers", "2", "--warm-pods", "4",
		"--automatic-sizing", "on"})
	runError := rootCmd.Execute()
	if runError == nil || exitCodeFor(runError) != exitError {
		t.Fatalf("error = %v, want a runtime error", runError)
	}
	for _, expected := range []string{"did not store --warm-pods 4", "did not store --automatic-sizing on"} {
		if !strings.Contains(runError.Error(), expected) {
			t.Errorf("error is missing %q: %v", expected, runError)
		}
	}
	if !strings.Contains(stdout.String(), "Pipeline-step workers: 2") {
		t.Errorf("what was stored is still shown:\n%s", stdout.String())
	}
}

func TestClusterAgentCIGetPrintsTheWarmPodsAndAutomaticSizing(t *testing.T) {
	for name, testCase := range map[string]struct {
		settings  *client.AgentCISettings
		expected  []string
		forbidden []string
	}{
		"warm pods on and supported": {
			settings: agentCIWarmPodsSettings(8, true, client.AgentCIAutomaticSizingOn),
			expected: []string{"Warm pods:             8", "Warm pods support:     advertised",
				"Automatic sizing:      on"},
			forbidden: []string{"until the agent is upgraded"},
		},
		"warm pods on without agent support": {
			settings: agentCIWarmPodsSettings(8, false, client.AgentCIAutomaticSizingShadow),
			expected: []string{"Warm pods support:     not advertised",
				"Warm pods are set to 8, but this cluster's agent does not advertise them"},
		},
		"off": {
			settings:  agentCIWarmPodsSettings(0, false, client.AgentCIAutomaticSizingOff),
			expected:  []string{"Warm pods:             0 (off)", "Automatic sizing:      off"},
			forbidden: []string{"until the agent is upgraded"},
		},
		"older platform": {
			settings:  newAgentCISettings(),
			forbidden: []string{"Warm pods", "Automatic sizing"},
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

func TestClusterAgentCIGetStructuredOutputCarriesTheWarmPodsAndAutomaticSizing(t *testing.T) {
	output, runError := runAgentCICommand(t,
		&agentCIMock{settings: agentCIWarmPodsSettings(0, false, client.AgentCIAutomaticSizingShadow)},
		"cluster", "agent", "ci", "get", "-o", "json")
	if runError != nil {
		t.Fatalf("get: %v", runError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("stdout is not parseable JSON (%v):\n%s", decodeError, output)
	}
	if decoded["ci_warm_pods"] != float64(0) || decoded["supports_warm_pods"] != false ||
		decoded["ci_automatic_sizing"] != "shadow" {
		t.Errorf("decoded = %v", decoded)
	}
}
