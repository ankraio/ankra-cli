package cmd

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

type transIPCredentialMock struct {
	createRequests []client.CreateTransIPCredentialRequest
	createResult   client.CreateTransIPCredentialResponse
	createError    error
	credentials    []client.Credential
	listError      error
}

func (mock *transIPCredentialMock) CreateTransIPCredential(request client.CreateTransIPCredentialRequest) (*client.CreateTransIPCredentialResponse, error) {
	mock.createRequests = append(mock.createRequests, request)
	if mock.createError != nil {
		return nil, mock.createError
	}
	return &mock.createResult, nil
}

func (mock *transIPCredentialMock) ListTransIPCredentials() ([]client.Credential, error) {
	return mock.credentials, mock.listError
}

// transIPCommandTestKey is a well-formed PEM block that is not a key; built
// at run time so no key-shaped literal sits in the repository.
func transIPCommandTestKey(t *testing.T) string {
	t.Helper()
	return string(pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: bytes.Repeat([]byte("ankra-cli command test material, not a key. "), 12),
	}))
}

func writeTransIPKeyFile(t *testing.T, content string) string {
	t.Helper()
	keyPath := filepath.Join(t.TempDir(), "transip.key")
	if writeError := os.WriteFile(keyPath, []byte(content), 0o600); writeError != nil {
		t.Fatalf("write the key file: %v", writeError)
	}
	return keyPath
}

func requireNoTransIPKeyInOutput(t *testing.T, where, text, keyPEM string) {
	t.Helper()
	if strings.Contains(text, "PRIVATE KEY") {
		t.Errorf("%s carries the PEM marker: %q", where, text)
	}
	for _, line := range strings.Split(keyPEM, "\n") {
		line = strings.TrimSpace(line)
		if len(line) >= 16 && !strings.HasPrefix(line, "-----") && strings.Contains(text, line) {
			t.Errorf("%s carries a line of the private key: %q", where, text)
			return
		}
	}
}

func runTransIPCredentialCommand(t *testing.T, mock any, input string, arguments ...string) (string, error) {
	t.Helper()
	var runError error
	var cobraOutput string
	standardOutput := captureStdout(t, func() {
		cobraOutput, runError = runConfirmCommand(t, mock, input,
			[]*cobra.Command{transIPCredentialCreateCmd, transIPCredentialListCmd},
			append([]string{"credentials", "transip"}, arguments...)...)
	})
	return standardOutput + cobraOutput, runError
}

func TestTransIPCredentialCreateReadsTheKeyFromAFile(t *testing.T) {
	keyPEM := transIPCommandTestKey(t)
	keyPath := writeTransIPKeyFile(t, "\n"+keyPEM+"\n\n")
	mock := &transIPCredentialMock{createResult: client.CreateTransIPCredentialResponse{
		Success: true, ID: "6f1c2a43-3f3e-4c1e-9a55-0f4d1e2b7c10", Name: "transip-prod",
	}}
	output, runError := runTransIPCredentialCommand(t, mock, "",
		"create", "--name", "transip-prod", "--login", "example-login", "--private-key-file", keyPath)
	if runError != nil {
		t.Fatalf("create: %v\noutput: %s", runError, output)
	}
	if len(mock.createRequests) != 1 {
		t.Fatalf("create calls = %d, want 1", len(mock.createRequests))
	}
	request := mock.createRequests[0]
	if request.Name != "transip-prod" || request.Login != "example-login" {
		t.Errorf("request = %+v, want name transip-prod and login example-login", request)
	}
	if request.PrivateKey.PEM() != strings.TrimSpace(keyPEM)+"\n" {
		t.Error("the key sent is not the file's PEM, trimmed")
	}
	requireNoTransIPKeyInOutput(t, "output", output, keyPEM)
	for _, want := range []string{
		"6f1c2a43-3f3e-4c1e-9a55-0f4d1e2b7c10",
		"--provider transip --credential-id 6f1c2a43-3f3e-4c1e-9a55-0f4d1e2b7c10",
		"reaches the whole TransIP account, domains and invoices included",
		"whitelisted IP addresses",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
}

func TestTransIPCredentialCreateReadsTheKeyFromStdin(t *testing.T) {
	keyPEM := transIPCommandTestKey(t)
	mock := &transIPCredentialMock{createResult: client.CreateTransIPCredentialResponse{Success: true}}
	output, runError := runTransIPCredentialCommand(t, mock, keyPEM,
		"create", "--name", "transip-prod", "--login", "example-login", "--private-key-stdin")
	if runError != nil {
		t.Fatalf("create: %v\noutput: %s", runError, output)
	}
	if len(mock.createRequests) != 1 || mock.createRequests[0].PrivateKey.PEM() != strings.TrimSpace(keyPEM)+"\n" {
		t.Fatalf("requests = %+v, want one carrying the stdin PEM", mock.createRequests)
	}
	requireNoTransIPKeyInOutput(t, "output", output, keyPEM)
}

func TestTransIPCredentialCreateTakesNoKeyAsAFlagValue(t *testing.T) {
	for _, flagName := range []string{"private-key", "key", "secret"} {
		if transIPCredentialCreateCmd.Flags().Lookup(flagName) != nil {
			t.Errorf("create has a --%s flag, and a key must never be a flag value", flagName)
		}
	}
	keyPEM := transIPCommandTestKey(t)
	mock := &transIPCredentialMock{createResult: client.CreateTransIPCredentialResponse{Success: true}}
	output, runError := runTransIPCredentialCommand(t, mock, "",
		"create", "--name", "transip-prod", "--login", "example-login", "--private-key", keyPEM)
	if exitCodeFor(runError) != exitUsage {
		t.Errorf("error = %v, want a usage error", runError)
	}
	if len(mock.createRequests) != 0 {
		t.Errorf("create calls = %d, want 0", len(mock.createRequests))
	}
	if runError != nil {
		requireNoTransIPKeyInOutput(t, "error", runError.Error(), keyPEM)
	}
	requireNoTransIPKeyInOutput(t, "output", output, keyPEM)
}

func TestTransIPCredentialCreateRefusesWhatCannotBeTheKey(t *testing.T) {
	keyPEM := transIPCommandTestKey(t)
	secretLookingText := "this-is-not-pem-but-must-never-be-echoed-0123456789"
	publicKey := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: []byte("public key bytes for the test")}))
	encryptedKey := string(pem.EncodeToMemory(&pem.Block{
		Type: "RSA PRIVATE KEY", Headers: map[string]string{"Proc-Type": "4,ENCRYPTED", "DEK-Info": "AES-256-CBC,00"},
		Bytes: []byte("encrypted key bytes for the test"),
	}))
	testCases := []struct {
		name        string
		stdin       string
		fileContent *string
		arguments   []string
		wantMessage string
	}{
		{name: "no key source", arguments: []string{}, wantMessage: "--private-key-file <path> or --private-key-stdin"},
		{name: "both key sources", fileContent: &keyPEM, arguments: []string{"--private-key-stdin"}, wantMessage: "not both"},
		{name: "missing file", arguments: []string{"--private-key-file", filepath.Join(t.TempDir(), "absent.key")}, wantMessage: "open the private key file"},
		{name: "empty stdin", stdin: "  \n", arguments: []string{"--private-key-stdin"}, wantMessage: "no private key was read from stdin"},
		{name: "not PEM", stdin: secretLookingText, arguments: []string{"--private-key-stdin"}, wantMessage: "holds no PEM-encoded key"},
		{name: "public key", fileContent: &publicKey, arguments: []string{}, wantMessage: `type "PUBLIC KEY"`},
		{name: "encrypted key", stdin: encryptedKey, arguments: []string{"--private-key-stdin"}, wantMessage: "passphrase-protected"},
		{name: "oversized", stdin: strings.Repeat("A", transIPPrivateKeyReadLimit+10), arguments: []string{"--private-key-stdin"}, wantMessage: "more than 64 KiB"},
		{name: "blank login", stdin: keyPEM, arguments: []string{"--private-key-stdin", "--login", "  "}, wantMessage: "--login must name"},
		{name: "blank name", stdin: keyPEM, arguments: []string{"--private-key-stdin", "--name", " "}, wantMessage: "--name must name"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			arguments := []string{"create", "--name", "transip-prod", "--login", "example-login"}
			if testCase.fileContent != nil {
				arguments = append(arguments, "--private-key-file", writeTransIPKeyFile(t, *testCase.fileContent))
			}
			arguments = append(arguments, testCase.arguments...)
			mock := &transIPCredentialMock{createResult: client.CreateTransIPCredentialResponse{Success: true}}
			output, runError := runTransIPCredentialCommand(t, mock, testCase.stdin, arguments...)
			if exitCodeFor(runError) != exitUsage {
				t.Fatalf("error = %v, want a usage error", runError)
			}
			if !strings.Contains(runError.Error(), testCase.wantMessage) {
				t.Errorf("error = %q, want it to say %q", runError.Error(), testCase.wantMessage)
			}
			if len(mock.createRequests) != 0 {
				t.Errorf("create calls = %d, want 0", len(mock.createRequests))
			}
			for _, text := range []string{runError.Error(), output} {
				requireNoTransIPKeyInOutput(t, "refusal", text, keyPEM)
				if strings.Contains(text, secretLookingText) {
					t.Errorf("the refusal quotes what was read: %q", text)
				}
			}
		})
	}
}

func TestTransIPCredentialCreateSurfacesTheRefusal(t *testing.T) {
	sentence := "TransIP refused the request: this key pair only accepts whitelisted IP addresses, and Ankra called from 203.0.113.7. " +
		"Add 203.0.113.7 to the IP whitelist of the account's API settings in the TransIP control panel."
	keyPEM := transIPCommandTestKey(t)
	mock := &transIPCredentialMock{createError: client.NewUnexpectedResponseError(400, sentence)}
	output, runError := runTransIPCredentialCommand(t, mock, keyPEM,
		"create", "--name", "transip-prod", "--login", "example-login", "--private-key-stdin")
	if runError == nil || !strings.Contains(runError.Error(), "Ankra called from 203.0.113.7") {
		t.Fatalf("error = %v, want the platform's refusal", runError)
	}
	if exitCodeFor(runError) != exitError {
		t.Errorf("exit = %d, want %d", exitCodeFor(runError), exitError)
	}
	if strings.Contains(runError.Error(), "closed beta") {
		t.Errorf("a refusal that is not a 404 names the closed beta: %v", runError)
	}
	requireNoTransIPKeyInOutput(t, "output", output+runError.Error(), keyPEM)

	refused := &transIPCredentialMock{createResult: client.CreateTransIPCredentialResponse{
		Errors: []client.ResourceError{{Key: "name", Message: "A credential named transip-prod already exists"}},
	}}
	_, runError = runTransIPCredentialCommand(t, refused, keyPEM,
		"create", "--name", "transip-prod", "--login", "example-login", "--private-key-stdin")
	if runError == nil || !strings.Contains(runError.Error(), "already exists") {
		t.Fatalf("error = %v, want the resource error", runError)
	}
}

func TestTransIPCredentialCommandsSayTheClosedBetaOnNotFound(t *testing.T) {
	keyPEM := transIPCommandTestKey(t)
	notFound := client.NewUnexpectedResponseError(404, "Not Found")
	mock := &transIPCredentialMock{createError: notFound, listError: notFound}
	for _, arguments := range [][]string{
		{"create", "--name", "transip-prod", "--login", "example-login", "--private-key-stdin"},
		{"list"},
	} {
		_, runError := runTransIPCredentialCommand(t, mock, keyPEM, arguments...)
		if runError == nil || !strings.Contains(runError.Error(), "closed beta") || !strings.Contains(runError.Error(), "transip_provider") {
			t.Fatalf("%s: error = %v, want the closed-beta reason", arguments[0], runError)
		}
		if exitCodeFor(runError) != exitNotFound {
			t.Errorf("%s: exit = %d, want %d", arguments[0], exitCodeFor(runError), exitNotFound)
		}
	}
}

func TestTransIPCredentialList(t *testing.T) {
	mock := &transIPCredentialMock{credentials: []client.Credential{
		{ID: "credential-1", Name: "transip-prod", Provider: "transip", Available: true, CreatedAt: "2026-11-29T10:00:00Z"},
		{ID: "credential-2", Name: "transip-dev", Provider: "transip", Available: false, CreatedAt: "2026-11-29T10:00:00Z"},
	}}
	output, runError := runTransIPCredentialCommand(t, mock, "", "list")
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	if !strings.Contains(output, "transip-dev") || !strings.Contains(output, "credential-1") {
		t.Errorf("output = %q, want both credentials", output)
	}

	output, runError = runTransIPCredentialCommand(t, &transIPCredentialMock{}, "", "list")
	if runError != nil || !strings.Contains(output, "No TransIP credentials found") {
		t.Fatalf("empty list: error %v, output %q", runError, output)
	}

	output, runError = runTransIPCredentialCommand(t, mock, "", "list", "-o", "json")
	if runError != nil {
		t.Fatalf("list -o json: %v", runError)
	}
	var decoded []client.Credential
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil || len(decoded) != 2 {
		t.Fatalf("output %q is not the JSON list: %v", output, decodeError)
	}
}

func TestTransIPCredentialHelpSaysScopeAllowlistAndClosedBeta(t *testing.T) {
	for _, command := range []*cobra.Command{transIPCredentialCmd, transIPCredentialCreateCmd} {
		for _, want := range []string{
			"reaches the whole TransIP account, domains and invoices included",
			"whitelisted IP addresses",
			"closed beta",
			"transip_provider",
		} {
			if !strings.Contains(command.Long, want) {
				t.Errorf("%s help lacks %q", command.CommandPath(), want)
			}
		}
	}
	if !strings.Contains(transIPCredentialCreateCmd.Long, "never from a flag value") {
		t.Error("create help does not say the key is never a flag value")
	}
}
