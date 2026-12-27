package cmd

import (
	"io"
	"strings"
	"testing"

	"ankra/internal/client"
)

// aiSecretInputMock records the keys the anthropic, legacy openai and
// endpoint update commands send.
type aiSecretInputMock struct {
	anthropicKeys   []string
	openAIKeys      []string
	updatedAPIKeys  []string
	updatedEndpoint string
}

func (mock *aiSecretInputMock) SaveAnthropicKey(apiKey string) (*client.AIAnthropicStatus, error) {
	mock.anthropicKeys = append(mock.anthropicKeys, apiKey)
	return &client.AIAnthropicStatus{Configured: true}, nil
}

func (mock *aiSecretInputMock) SaveOpenAICompatible(baseURL, apiKey, model string) (*client.AIOpenAICompatibleStatus, error) {
	mock.openAIKeys = append(mock.openAIKeys, apiKey)
	return &client.AIOpenAICompatibleStatus{Configured: true, BaseURL: &baseURL, Model: &model}, nil
}

func (mock *aiSecretInputMock) ListAIEndpoints() ([]client.AIEndpoint, error) {
	return []client.AIEndpoint{{ID: "ep-1", Name: "vllm", BaseURL: "https://vllm.example.com/v1"}}, nil
}

func (mock *aiSecretInputMock) UpdateAIEndpoint(endpointID, name, baseURL, apiKey string) (*client.AIEndpoint, error) {
	mock.updatedEndpoint = endpointID
	mock.updatedAPIKeys = append(mock.updatedAPIKeys, apiKey)
	return &client.AIEndpoint{ID: endpointID, Name: name, BaseURL: baseURL}, nil
}

// useAISecretInput installs the mock, pipes stdin into the command and puts
// the flags of the three commands back when the test ends.
func useAISecretInput(t *testing.T, stdin io.Reader) *aiSecretInputMock {
	t.Helper()
	mock := &aiSecretInputMock{}
	setMockClient(t, mock)
	resetCommandFlags(t, aiAnthropicSetCmd)
	resetCommandFlags(t, aiOpenAISetCmd)
	resetCommandFlags(t, aiEndpointsUpdateCmd)
	rootCmd.SetIn(stdin)
	t.Cleanup(func() {
		resetCommandFlags(t, aiAnthropicSetCmd)
		resetCommandFlags(t, aiOpenAISetCmd)
		resetCommandFlags(t, aiEndpointsUpdateCmd)
		rootCmd.SetIn(nil)
	})
	return mock
}

// runAISecretInputCommand runs one ai command and returns everything it
// printed, on stdout and through cobra, with its error.
func runAISecretInputCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var commandOutput string
	var executeError error
	stdoutOutput := captureStdout(t, func() {
		commandOutput, executeError = executeCommand(append([]string{"ai"}, args...)...)
	})
	return stdoutOutput + commandOutput, executeError
}

func TestAIAnthropicSetReadsTheKeyFromStdin(t *testing.T) {
	const rawKey = "sk-ant-stdin-secret-000"
	mock := useAISecretInput(t, strings.NewReader(rawKey+"\n"))

	output, executeError := runAISecretInputCommand(t, "anthropic", "set")
	if executeError != nil {
		t.Fatalf("anthropic set failed: %v\n%s", executeError, output)
	}
	if len(mock.anthropicKeys) != 1 || mock.anthropicKeys[0] != rawKey {
		t.Errorf("saved keys = %q, want the key piped on stdin", mock.anthropicKeys)
	}
	if strings.Contains(output, rawKey) {
		t.Errorf("the key must never be printed back:\n%s", output)
	}
}

func TestAIAnthropicSetStillTakesTheFlag(t *testing.T) {
	const rawKey = "sk-ant-flag-secret-111"
	mock := useAISecretInput(t, strings.NewReader("sk-ant-not-this-one\n"))

	if output, executeError := runAISecretInputCommand(t, "anthropic", "set", "--api-key", rawKey); executeError != nil {
		t.Fatalf("anthropic set failed: %v\n%s", executeError, output)
	}
	if len(mock.anthropicKeys) != 1 || mock.anthropicKeys[0] != rawKey {
		t.Errorf("saved keys = %q, want the flag's value and stdin left unread", mock.anthropicKeys)
	}
}

func TestAIAnthropicSetWithoutAKeyIsAUsageError(t *testing.T) {
	for name, args := range map[string][]string{
		"nothing on stdin": {"anthropic", "set"},
		"an empty flag":    {"anthropic", "set", "--api-key", ""},
	} {
		t.Run(name, func(t *testing.T) {
			mock := useAISecretInput(t, strings.NewReader("\n"))

			_, executeError := runAISecretInputCommand(t, args...)
			if executeError == nil || exitCodeFor(executeError) != exitUsage {
				t.Fatalf("error = %v, want a usage error", executeError)
			}
			if len(mock.anthropicKeys) != 0 {
				t.Errorf("saved keys = %q, want nothing sent", mock.anthropicKeys)
			}
		})
	}
}

func TestAIOpenAISetReadsTheKeyFromStdin(t *testing.T) {
	const rawKey = "sk-endpoint-stdin-secret-222"
	mock := useAISecretInput(t, strings.NewReader(rawKey+"\n"))

	output, executeError := runAISecretInputCommand(t, "openai", "set",
		"--base-url", "https://llm.example.com/v1", "--model", "gpt-4o")
	if executeError != nil {
		t.Fatalf("openai set failed: %v\n%s", executeError, output)
	}
	if len(mock.openAIKeys) != 1 || mock.openAIKeys[0] != rawKey {
		t.Errorf("saved keys = %q, want the key piped on stdin", mock.openAIKeys)
	}
	if strings.Contains(output, rawKey) {
		t.Errorf("the key must never be printed back:\n%s", output)
	}
}

func TestAIOpenAISetStillTakesTheFlag(t *testing.T) {
	const rawKey = "sk-endpoint-flag-secret-333"
	mock := useAISecretInput(t, strings.NewReader(""))

	if output, executeError := runAISecretInputCommand(t, "openai", "set",
		"--base-url", "https://llm.example.com/v1", "--model", "gpt-4o", "--api-key", rawKey); executeError != nil {
		t.Fatalf("openai set failed: %v\n%s", executeError, output)
	}
	if len(mock.openAIKeys) != 1 || mock.openAIKeys[0] != rawKey {
		t.Errorf("saved keys = %q, want the flag's value", mock.openAIKeys)
	}
}

func TestAIOpenAISetWithoutAKeyIsAUsageError(t *testing.T) {
	mock := useAISecretInput(t, strings.NewReader(""))

	_, executeError := runAISecretInputCommand(t, "openai", "set",
		"--base-url", "https://llm.example.com/v1", "--model", "gpt-4o")
	if executeError == nil || exitCodeFor(executeError) != exitUsage {
		t.Fatalf("error = %v, want a usage error", executeError)
	}
	if len(mock.openAIKeys) != 0 {
		t.Errorf("saved keys = %q, want nothing sent", mock.openAIKeys)
	}
}

func TestAIEndpointsUpdateReadsTheNewKeyFromStdin(t *testing.T) {
	const rawKey = "sk-endpoint-rotated-444"
	mock := useAISecretInput(t, strings.NewReader(rawKey+"\n"))

	output, executeError := runAISecretInputCommand(t, "endpoints", "update", "ep-1", "--api-key-stdin")
	if executeError != nil {
		t.Fatalf("endpoints update failed: %v\n%s", executeError, output)
	}
	if mock.updatedEndpoint != "ep-1" || len(mock.updatedAPIKeys) != 1 || mock.updatedAPIKeys[0] != rawKey {
		t.Errorf("update = %q %q, want the key piped on stdin", mock.updatedEndpoint, mock.updatedAPIKeys)
	}
	if strings.Contains(output, rawKey) {
		t.Errorf("the key must never be printed back:\n%s", output)
	}
}

func TestAIEndpointsUpdateAsksForTheNewKeyOnATerminal(t *testing.T) {
	const rawKey = "sk-endpoint-typed-555"
	mock := useAISecretInput(t, strings.NewReader(""))
	originalInteractive, originalPrompt := promptIsInteractive, maskedSecretPrompt
	promptIsInteractive = func(io.Reader) bool { return true }
	maskedSecretPrompt = func(string) (string, error) { return rawKey, nil }
	t.Cleanup(func() { promptIsInteractive, maskedSecretPrompt = originalInteractive, originalPrompt })

	if output, executeError := runAISecretInputCommand(t, "endpoints", "update", "ep-1", "--api-key-stdin"); executeError != nil {
		t.Fatalf("endpoints update failed: %v\n%s", executeError, output)
	}
	if len(mock.updatedAPIKeys) != 1 || mock.updatedAPIKeys[0] != rawKey {
		t.Errorf("updated keys = %q, want the key typed at the hidden prompt", mock.updatedAPIKeys)
	}
}

func TestAIEndpointsUpdateKeepsTheStoredKeyWithoutReadingStdin(t *testing.T) {
	mock := useAISecretInput(t, strings.NewReader("sk-must-not-be-read\n"))

	if output, executeError := runAISecretInputCommand(t, "endpoints", "update", "ep-1", "--name", "staging"); executeError != nil {
		t.Fatalf("endpoints update failed: %v\n%s", executeError, output)
	}
	if len(mock.updatedAPIKeys) != 1 || mock.updatedAPIKeys[0] != "" {
		t.Errorf("updated keys = %q, want an empty key, which keeps the stored one", mock.updatedAPIKeys)
	}
}

func TestAIEndpointsUpdateStillTakesTheFlag(t *testing.T) {
	const rawKey = "sk-endpoint-flag-666"
	mock := useAISecretInput(t, strings.NewReader(""))

	if output, executeError := runAISecretInputCommand(t, "endpoints", "update", "ep-1", "--api-key", rawKey); executeError != nil {
		t.Fatalf("endpoints update failed: %v\n%s", executeError, output)
	}
	if len(mock.updatedAPIKeys) != 1 || mock.updatedAPIKeys[0] != rawKey {
		t.Errorf("updated keys = %q, want the flag's value", mock.updatedAPIKeys)
	}
}

func TestAIEndpointsUpdateRefusesAnUnusableStdinKey(t *testing.T) {
	for name, testCase := range map[string]struct {
		stdin string
		args  []string
		want  string
	}{
		"nothing piped":      {"", []string{"--api-key-stdin"}, "no new endpoint API key was read from stdin"},
		"both ways of a key": {"sk-piped\n", []string{"--api-key-stdin", "--api-key", "sk-flag"}, "pass one"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := useAISecretInput(t, strings.NewReader(testCase.stdin))

			_, executeError := runAISecretInputCommand(t, append([]string{"endpoints", "update", "ep-1"}, testCase.args...)...)
			if executeError == nil || exitCodeFor(executeError) != exitUsage {
				t.Fatalf("error = %v, want a usage error", executeError)
			}
			if !strings.Contains(executeError.Error(), testCase.want) {
				t.Errorf("error = %v, want it to say %q", executeError, testCase.want)
			}
			if len(mock.updatedAPIKeys) != 0 {
				t.Errorf("updated keys = %q, want nothing sent", mock.updatedAPIKeys)
			}
		})
	}
}
