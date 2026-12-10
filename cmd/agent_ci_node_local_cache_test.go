package cmd

// Tests for `ankra cluster agent ci set --node-local-cache` and
// `--in-place-cpu-resize` and the lines `get` prints for them (ankra-rctc5p.59):
// each mode is validated before anything is sent, a write naming only them is
// reported as applying to the next dispatched step rather than as a release
// re-render, and a platform that predates the settings is never read as "off".

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

func agentCINodeLocalCacheSettings(cacheMode string, isCacheSupported bool, resizeMode string,
	isResizeSupported bool) *client.AgentCISettings {
	settings := newAgentCISettings()
	settings.CINodeLocalCache = &cacheMode
	settings.SupportsNodeLocalCache = &isCacheSupported
	settings.CIInPlaceCPUResize = &resizeMode
	settings.SupportsInPlaceCPUResize = &isResizeSupported
	return settings
}

func TestClusterAgentCISetSendsOnlyTheNodeLocalCache(t *testing.T) {
	mock := &agentCIMock{settings: agentCINodeLocalCacheSettings(client.AgentCINodeLocalCacheOn, true,
		client.AgentCIInPlaceCPUResizeOff, true)}
	output, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--node-local-cache", " ON ")
	if runError != nil {
		t.Fatalf("set: %v", runError)
	}
	update := mock.lastUpdate
	if update.CINodeLocalCache == nil || *update.CINodeLocalCache != client.AgentCINodeLocalCacheOn {
		t.Fatalf("node-local cache sent = %v, want on", update.CINodeLocalCache)
	}
	if update.CIWorkerCount != nil || update.CIStorageClass != nil || update.CIPlacement != nil ||
		update.ClearPlacement || update.CIRunReservation != nil || update.CIInPlaceCPUResize != nil {
		t.Errorf("a node-local-cache-only write sent other settings: %+v", update)
	}
	for _, expected := range []string{
		"Node-local cache:      on",
		"Cache support:         advertised",
		"In-place CPU resize:   off",
		agentCIPayloadOnlySentence,
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("output is missing %q:\n%s", expected, output)
		}
	}
	if strings.Contains(output, "re-rendering") {
		t.Errorf("a payload-only write is reported as a release re-render:\n%s", output)
	}
}

func TestClusterAgentCISetSendsOnlyTheInPlaceCPUResize(t *testing.T) {
	mock := &agentCIMock{settings: agentCINodeLocalCacheSettings(client.AgentCINodeLocalCacheOff, true,
		client.AgentCIInPlaceCPUResizeOn, true)}
	output, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--in-place-cpu-resize", "on")
	if runError != nil {
		t.Fatalf("set: %v", runError)
	}
	update := mock.lastUpdate
	if update.CIInPlaceCPUResize == nil || *update.CIInPlaceCPUResize != client.AgentCIInPlaceCPUResizeOn {
		t.Fatalf("in-place CPU resize sent = %v, want on", update.CIInPlaceCPUResize)
	}
	if update.CINodeLocalCache != nil || update.CIWorkerCount != nil {
		t.Errorf("an in-place-cpu-resize-only write sent other settings: %+v", update)
	}
	for _, expected := range []string{"In-place CPU resize:   on", "Resize support:        advertised",
		agentCIPayloadOnlySentence} {
		if !strings.Contains(output, expected) {
			t.Errorf("output is missing %q:\n%s", expected, output)
		}
	}
}

func TestClusterAgentCISetRefusesAnUnknownNodeLocalCacheOrResizeMode(t *testing.T) {
	for _, flagName := range []string{"node-local-cache", "in-place-cpu-resize"} {
		for _, value := range []string{"", "shadow", "true", "1"} {
			t.Run(flagName+"="+value, func(t *testing.T) {
				mock := &agentCIMock{settings: newAgentCISettings()}
				_, runError := runAgentCICommand(t, mock, "cluster", "agent", "ci", "set", "--"+flagName, value)
				if runError == nil || exitCodeFor(runError) != exitUsage {
					t.Fatalf("error = %v, want a usage error", runError)
				}
				if !strings.Contains(runError.Error(), "--"+flagName+" must be off, on") {
					t.Errorf("the refusal names the flag and its modes: %v", runError)
				}
				if mock.updateCalls != 0 {
					t.Errorf("an unknown mode must send nothing, sent %d", mock.updateCalls)
				}
			})
		}
	}
}

// A platform older than the settings drops members it does not know when
// another one is named, stores the rest, and answers without them. The
// command must not exit 0 as if the modes were set.
func TestClusterAgentCISetFailsWhenThePlatformDidNotStoreTheNodeLocalCache(t *testing.T) {
	mock := &agentCIMock{settings: newAgentCISettings()}
	writeSelectedClusterJSON(t)
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, agentCICommands(t)...) })
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs([]string{"cluster", "agent", "ci", "set", "--workers", "2", "--node-local-cache", "on",
		"--in-place-cpu-resize", "on"})
	runError := rootCmd.Execute()
	if runError == nil || exitCodeFor(runError) != exitError {
		t.Fatalf("error = %v, want a runtime error", runError)
	}
	for _, expected := range []string{"did not store --node-local-cache on", "did not store --in-place-cpu-resize on"} {
		if !strings.Contains(runError.Error(), expected) {
			t.Errorf("error is missing %q: %v", expected, runError)
		}
	}
	if !strings.Contains(stdout.String(), "Pipeline-step workers: 2") {
		t.Errorf("what was stored is still shown:\n%s", stdout.String())
	}
}

func TestClusterAgentCIGetPrintsTheNodeLocalCacheAndResize(t *testing.T) {
	for name, testCase := range map[string]struct {
		settings  *client.AgentCISettings
		expected  []string
		forbidden []string
	}{
		"both on and supported": {
			settings: agentCINodeLocalCacheSettings(client.AgentCINodeLocalCacheOn, true,
				client.AgentCIInPlaceCPUResizeOn, true),
			expected: []string{"Node-local cache:      on", "Cache support:         advertised",
				"In-place CPU resize:   on", "Resize support:        advertised"},
			forbidden: []string{"until the agent is upgraded"},
		},
		"both on without agent support": {
			settings: agentCINodeLocalCacheSettings(client.AgentCINodeLocalCacheOn, false,
				client.AgentCIInPlaceCPUResizeOn, false),
			expected: []string{"Cache support:         not advertised",
				"The node-local cache is on, but this cluster's agent does not advertise it",
				"In-place CPU resize is on, but this cluster's agent does not advertise it"},
		},
		"off": {
			settings: agentCINodeLocalCacheSettings(client.AgentCINodeLocalCacheOff, false,
				client.AgentCIInPlaceCPUResizeOff, false),
			expected:  []string{"Node-local cache:      off", "In-place CPU resize:   off"},
			forbidden: []string{"until the agent is upgraded"},
		},
		"older platform": {
			settings:  newAgentCISettings(),
			forbidden: []string{"Node-local cache", "Cache support", "In-place CPU resize", "Resize support"},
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

func TestClusterAgentCIGetStructuredOutputCarriesTheNodeLocalCacheAndResize(t *testing.T) {
	output, runError := runAgentCICommand(t,
		&agentCIMock{settings: agentCINodeLocalCacheSettings(client.AgentCINodeLocalCacheOn, true,
			client.AgentCIInPlaceCPUResizeOff, false)},
		"cluster", "agent", "ci", "get", "-o", "json")
	if runError != nil {
		t.Fatalf("get: %v", runError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("stdout is not parseable JSON (%v):\n%s", decodeError, output)
	}
	if decoded["ci_node_local_cache"] != "on" || decoded["supports_node_local_cache"] != true ||
		decoded["ci_in_place_cpu_resize"] != "off" || decoded["supports_in_place_cpu_resize"] != false {
		t.Errorf("decoded = %v", decoded)
	}
}
