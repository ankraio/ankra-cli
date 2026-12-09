package cmd

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

// transIPCommandTestRSAKey is an RSA key generated once per test binary, so
// no key sits in the repository and the command's parse sees a real one.
var transIPCommandTestRSAKey = sync.OnceValues(func() (*rsa.PrivateKey, error) {
	return rsa.GenerateKey(rand.Reader, 2048)
})

func transIPCommandRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, generateError := transIPCommandTestRSAKey()
	if generateError != nil {
		t.Fatalf("generate the test key: %v", generateError)
	}
	return key
}

// transIPCommandTestKey is the test key as PKCS #8 PEM, the form TransIP
// shows a new key pair in.
func transIPCommandTestKey(t *testing.T) string {
	t.Helper()
	der, marshalError := x509.MarshalPKCS8PrivateKey(transIPCommandRSAKey(t))
	if marshalError != nil {
		t.Fatalf("marshal the test key: %v", marshalError)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

// transIPCommandTestPKCS1Key is the test key as PKCS #1 PEM.
func transIPCommandTestPKCS1Key(t *testing.T) string {
	t.Helper()
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(transIPCommandRSAKey(t))}))
}

// transIPCommandTestKeyLine is one body line of the test key.
func transIPCommandTestKeyLine(t *testing.T) string {
	t.Helper()
	return strings.Split(transIPCommandTestKey(t), "\n")[2]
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

// What is sent is the key's own block, re-encoded: a PKCS #1 key is taken
// as well as PKCS #8, and text before the block or a block after it never
// leaves the machine.
func TestTransIPCredentialCreateSendsOnlyTheKeyBlock(t *testing.T) {
	keyPEM := transIPCommandTestKey(t)
	pkcs1PEM := transIPCommandTestPKCS1Key(t)
	trailer := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("a later block that must stay here")}))
	testCases := []struct {
		name    string
		content string
		want    string
	}{
		{"PKCS #1", pkcs1PEM, pkcs1PEM},
		{"text around the block and a later block", "Bag Attributes: made by the control panel\n" + keyPEM + trailer + "trailing note\n", keyPEM},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := &transIPCredentialMock{createResult: client.CreateTransIPCredentialResponse{Success: true}}
			output, runError := runTransIPCredentialCommand(t, mock, "",
				"create", "--name", "transip-prod", "--login", "example-login", "--private-key-file", writeTransIPKeyFile(t, testCase.content))
			if runError != nil {
				t.Fatalf("create: %v\noutput: %s", runError, output)
			}
			if len(mock.createRequests) != 1 || mock.createRequests[0].PrivateKey.PEM() != testCase.want {
				t.Fatal("the key sent is not the key's own block alone")
			}
			requireNoTransIPKeyInOutput(t, "output", output, testCase.want)
		})
	}
}

// TransIP's control panel copies a new key pair's private key without its
// BEGIN and END lines (ankra-sicwzb.19). A key read that way, or with one of
// its lines lost, is sent as the whole PEM key, labelled by its own form.
func TestTransIPCredentialCreateAddsTheLinesTransIPsCopyLeavesOut(t *testing.T) {
	keyPEM := transIPCommandTestKey(t)
	pkcs1PEM := transIPCommandTestPKCS1Key(t)
	bodyOf := func(pemText string) string {
		var bodyLines []string
		for _, line := range strings.Split(strings.TrimSpace(pemText), "\n") {
			if !strings.HasPrefix(line, "-----") {
				bodyLines = append(bodyLines, line)
			}
		}
		return strings.Join(bodyLines, "\n")
	}
	testCases := []struct {
		name    string
		content string
		want    string
	}{
		{"a PKCS #8 body", bodyOf(keyPEM) + "\n", keyPEM},
		{"a PKCS #1 body", bodyOf(pkcs1PEM), pkcs1PEM},
		{"one long line", strings.ReplaceAll(bodyOf(keyPEM), "\n", ""), keyPEM},
		{"the BEGIN line kept, END lost", "-----BEGIN PRIVATE KEY-----\n" + bodyOf(keyPEM), keyPEM},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := &transIPCredentialMock{createResult: client.CreateTransIPCredentialResponse{Success: true}}
			output, runError := runTransIPCredentialCommand(t, mock, testCase.content,
				"create", "--name", "transip-prod", "--login", "example-login", "--private-key-stdin")
			if runError != nil {
				t.Fatalf("create: %v\noutput: %s", runError, output)
			}
			if len(mock.createRequests) != 1 || mock.createRequests[0].PrivateKey.PEM() != testCase.want {
				t.Fatal("the key sent is not the whole PEM key")
			}
			requireNoTransIPKeyInOutput(t, "output", output, testCase.want)
		})
	}
	cutShort := bodyOf(keyPEM)
	mock := &transIPCredentialMock{createResult: client.CreateTransIPCredentialResponse{Success: true}}
	_, runError := runTransIPCredentialCommand(t, mock, cutShort[:len(cutShort)-70],
		"create", "--name", "transip-prod", "--login", "example-login", "--private-key-stdin")
	if exitCodeFor(runError) != exitUsage || len(mock.createRequests) != 0 {
		t.Fatalf("a body cut short: error = %v, requests = %d; want a usage error and nothing sent", runError, len(mock.createRequests))
	}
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
	_, ed25519Key, generateError := ed25519.GenerateKey(rand.Reader)
	if generateError != nil {
		t.Fatalf("generate the Ed25519 key: %v", generateError)
	}
	ed25519DER, marshalError := x509.MarshalPKCS8PrivateKey(ed25519Key)
	if marshalError != nil {
		t.Fatalf("marshal the Ed25519 key: %v", marshalError)
	}
	notRSAKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: ed25519DER}))
	junkKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: []byte("these bytes do not parse as a key")}))
	absentPath := filepath.Join(t.TempDir(), "absent.key")
	testCases := []struct {
		name        string
		stdin       string
		fileContent *string
		arguments   []string
		wantMessage string
	}{
		{name: "no key source", arguments: []string{}, wantMessage: "--private-key-file <path> or --private-key-stdin"},
		{name: "both key sources", fileContent: &keyPEM, arguments: []string{"--private-key-stdin"}, wantMessage: "not both"},
		{name: "missing file", arguments: []string{"--private-key-file", absentPath}, wantMessage: "open the private key file: no such file or directory"},
		{name: "the key given as the path", arguments: []string{"--private-key-file", keyPEM}, wantMessage: "key material, not a path"},
		{name: "a line of the key given as the path", arguments: []string{"--private-key-file", transIPCommandTestKeyLine(t)}, wantMessage: "open the private key file"},
		{name: "a PKCS #8 key that is not RSA", stdin: notRSAKey, arguments: []string{"--private-key-stdin"}, wantMessage: "does not parse as an RSA private key"},
		{name: "a block that is no key", stdin: junkKey, arguments: []string{"--private-key-stdin"}, wantMessage: "does not parse as an RSA private key"},
		{name: "an EC private key", stdin: string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: []byte("ec key bytes for the test")})),
			arguments: []string{"--private-key-stdin"}, wantMessage: "a private key of another kind"},
		{name: "an encrypted PKCS #8 key", stdin: string(pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: []byte("encrypted bytes for the test")})),
			arguments: []string{"--private-key-stdin"}, wantMessage: "passphrase-protected"},
		{name: "empty stdin", stdin: "  \n", arguments: []string{"--private-key-stdin"}, wantMessage: "no private key was read from stdin"},
		{name: "not PEM", stdin: secretLookingText, arguments: []string{"--private-key-stdin"}, wantMessage: "holds no PEM-encoded key"},
		{name: "public key", fileContent: &publicKey, arguments: []string{}, wantMessage: `labelled "PUBLIC KEY"`},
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
				if strings.Contains(text, absentPath) {
					t.Errorf("the refusal quotes the path given: %q", text)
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

// The closed-beta reason rides only the bare not-found the platform gives a
// TransIP route while the flag is off, never a not-found that carries a
// sentence of its own.
func TestTransIPCredentialClosedBetaHintRidesOnlyTheBareNotFound(t *testing.T) {
	keyPEM := transIPCommandTestKey(t)
	testCases := []struct {
		name       string
		answer     error
		isHintWant bool
	}{
		{"the flag-off answer", &client.UnexpectedResponseError{StatusCode: http.StatusNotFound, Detail: "Not Found"}, true},
		{"a not-found without a detail", client.NewUnexpectedResponseError(http.StatusNotFound, "404 page not found"), true},
		{"a not-found with a sentence of its own", &client.UnexpectedResponseError{StatusCode: http.StatusNotFound, Detail: "Credential not found"}, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := &transIPCredentialMock{createError: testCase.answer}
			_, runError := runTransIPCredentialCommand(t, mock, keyPEM,
				"create", "--name", "transip-prod", "--login", "example-login", "--private-key-stdin")
			if runError == nil || strings.Contains(runError.Error(), "closed beta") != testCase.isHintWant {
				t.Fatalf("error = %v, want the closed-beta reason %t", runError, testCase.isHintWant)
			}
			if exitCodeFor(runError) != exitNotFound {
				t.Errorf("exit = %d, want %d", exitCodeFor(runError), exitNotFound)
			}
		})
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
