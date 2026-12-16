package cmd

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Support 1395 (ankra-tfzjpm): a key whose own name holds dots could not be
// sealed with `ankra cluster encrypt`, because every dotted --key was cut to
// its last segment before the document was read. The platform resolves the
// same declaration against the document (ankra-zti7g8, cluster#8016), and
// these tests hold the CLI to that rule without moving anything that worked.

// dottedKeyManifestYAML is the support 1395 shape: a custom resource, not a
// Secret, whose secret sits under a key whose own name holds dots.
const dottedKeyManifestYAML = `apiVersion: opensearch.opster.io/v1
kind: OpenSearchCluster
metadata:
  name: probe-dotted-key
  namespace: default
spec:
  dashboards:
    additionalConfig:
      opensearch_security.openid.client_id: placeholder-id
      opensearch_security.openid.client_secret: placeholder-not-a-secret
`

const dottedKeySealedManifestYAML = `apiVersion: opensearch.opster.io/v1
kind: OpenSearchCluster
metadata:
  name: probe-dotted-key
  namespace: default
spec:
  dashboards:
    additionalConfig:
      opensearch_security.openid.client_id: placeholder-id
      opensearch_security.openid.client_secret: ENC[AES256_GCM,data:abc,iv:def,tag:ghi,type:str]
sops:
  mac: ENC[AES256_GCM,data:mac]
  encrypted_regex: ^(opensearch_security\.openid\.client_secret)$
`

const (
	dottedKeyName     = "opensearch_security.openid.client_secret"
	dottedKeyFullPath = "spec.dashboards.additionalConfig.opensearch_security.openid.client_secret"
)

const tlsSecretManifestYAML = `apiVersion: v1
kind: Secret
metadata:
  name: web-tls
type: kubernetes.io/tls
data:
  tls.crt: Y2VydA==
  tls.key: a2V5
`

const tlsSecretSealedManifestYAML = `apiVersion: v1
kind: Secret
metadata:
  name: web-tls
type: kubernetes.io/tls
data:
  tls.crt: Y2VydA==
  tls.key: ENC[AES256_GCM,data:abc,iv:def,tag:ghi,type:str]
sops:
  mac: ENC[AES256_GCM,data:mac]
  encrypted_regex: ^(tls\.key)$
`

func mustResolveEncryptKey(t *testing.T, keys encryptDocumentKeys, rawKey string) []string {
	t.Helper()
	resolved, err := keys.resolveEncryptKey(rawKey)
	if err != nil {
		t.Fatalf("resolveEncryptKey(%q): %v", rawKey, err)
	}
	return resolved
}

func TestResolveEncryptKey_SealsAKeyWhoseNameHoldsDots(t *testing.T) {
	keys := indexEncryptDocumentKeys(dottedKeyManifestYAML)
	for _, rawKey := range []string{dottedKeyName, dottedKeyFullPath, "  " + dottedKeyFullPath + "  "} {
		if got := mustResolveEncryptKey(t, keys, rawKey); !reflect.DeepEqual(got, []string{dottedKeyName}) {
			t.Errorf("resolveEncryptKey(%q) = %v, want [%s]", rawKey, got, dottedKeyName)
		}
	}
	// The sibling dotted key is not the one asked for.
	if got := mustResolveEncryptKey(t, keys, "spec.dashboards.additionalConfig.opensearch_security.openid.client_id"); !reflect.DeepEqual(got, []string{"opensearch_security.openid.client_id"}) {
		t.Errorf("client_id path resolved to %v", got)
	}
	// Without the document the old reading stands: that is what failed.
	if got := mustResolveEncryptKey(t, encryptDocumentKeys{}, dottedKeyName); !reflect.DeepEqual(got, []string{"client_secret"}) {
		t.Errorf("document-free reading = %v, want [client_secret]", got)
	}
}

// Every value that worked before the document was read resolves exactly as
// normalizeEncryptKey did, on a document where nothing has a dotted name.
func TestResolveEncryptKey_LeavesEveryEarlierReadingAsItWas(t *testing.T) {
	documents := map[string]string{
		"secret": plainSecretManifestYAML + "stringData:\n  DB_PASSWORD: x\n",
		"values": "spec:\n  template:\n    secret:\n      apiKey: k\ntls:\n  key: v\n",
		"none":   "",
	}
	rawKeys := []string{
		"password", "data.password", "  password  ", "spec.template.secret.apiKey",
		".dockerconfigjson", "  .dockerconfigjson  ", "glob:stringData.DB_*", "  glob:*Password  ",
		"stringData.DB_*", "tls.key", "data.username", "backups.s3.accessKey",
	}
	for documentName, document := range documents {
		keys := indexEncryptDocumentKeys(document)
		for _, rawKey := range rawKeys {
			want, wantErr := normalizeEncryptKey(rawKey)
			got, err := keys.resolveEncryptKey(rawKey)
			if wantErr != nil || err != nil {
				t.Fatalf("%s %q: unexpected error %v / %v", documentName, rawKey, wantErr, err)
			}
			if !reflect.DeepEqual(got, []string{want}) {
				t.Errorf("%s: resolveEncryptKey(%q) = %v, want [%s] as before", documentName, rawKey, got, want)
			}
		}
		for _, rawKey := range []string{"", "   ", "data.", ".", "glob:", "glob:*", "glob:stringData.DB_PASSWORD"} {
			if got, err := keys.resolveEncryptKey(rawKey); err == nil {
				t.Errorf("%s: resolveEncryptKey(%q) accepted %v", documentName, rawKey, got)
			}
		}
	}
}

// A TLS Secret's data map really does hold a key named "tls.key". Cutting
// --key tls.key to "key" named no key there, so it could not be sealed; the
// key of exactly that name is what the value means. Where no key has that
// name, tls.key keeps meaning "key", as it did.
func TestResolveEncryptKey_TLSKey(t *testing.T) {
	tlsSecret := indexEncryptDocumentKeys(tlsSecretManifestYAML)
	for _, rawKey := range []string{"tls.key", "data.tls.key"} {
		if got := mustResolveEncryptKey(t, tlsSecret, rawKey); !reflect.DeepEqual(got, []string{"tls.key"}) {
			t.Errorf("TLS Secret: resolveEncryptKey(%q) = %v, want [tls.key]", rawKey, got)
		}
	}
	nestedValues := indexEncryptDocumentKeys("ingress:\n  tls:\n    key: v\ntls:\n  key: w\n")
	if got := mustResolveEncryptKey(t, nestedValues, "tls.key"); !reflect.DeepEqual(got, []string{"key"}) {
		t.Errorf("nested values: resolveEncryptKey(tls.key) = %v, want [key]", got)
	}
}

// A key name that appears twice is one key name: SOPS seals both, and the
// verification refuses an output that sealed only one of them.
func TestResolveEncryptKey_AKeyNameThatAppearsTwice(t *testing.T) {
	document := dottedKeyManifestYAML + "  security:\n    opensearch_security.openid.client_secret: second-copy\n"
	keys := indexEncryptDocumentKeys(document)
	for _, rawKey := range []string{dottedKeyName, dottedKeyFullPath, "spec.security.opensearch_security.openid.client_secret"} {
		if got := mustResolveEncryptKey(t, keys, rawKey); !reflect.DeepEqual(got, []string{dottedKeyName}) {
			t.Errorf("resolveEncryptKey(%q) = %v, want [%s]", rawKey, got, dottedKeyName)
		}
	}
	halfSealed := strings.Replace(dottedKeySealedManifestYAML, "sops:\n",
		"  security:\n    opensearch_security.openid.client_secret: second-copy\nsops:\n", 1)
	if err := verifyKeyEncrypted(halfSealed, dottedKeyName); err == nil || !strings.Contains(err.Error(), "still plaintext") {
		t.Errorf("a second plaintext copy must fail verification, got %v", err)
	}
	bothSealed := strings.Replace(halfSealed, "second-copy", "ENC[AES256_GCM,data:x,iv:y,tag:z,type:str]", 1)
	if err := verifyKeyEncrypted(bothSealed, dottedKeyName); err != nil {
		t.Errorf("both copies sealed must verify, got %v", err)
	}
}

func TestResolveEncryptKey_ReadsEveryDocumentOfAStream(t *testing.T) {
	keys := indexEncryptDocumentKeys("apiVersion: v1\nkind: Namespace\nmetadata:\n  name: search\n---\n" + dottedKeyManifestYAML)
	for _, rawKey := range []string{dottedKeyName, dottedKeyFullPath} {
		if got := mustResolveEncryptKey(t, keys, rawKey); !reflect.DeepEqual(got, []string{dottedKeyName}) {
			t.Errorf("resolveEncryptKey(%q) = %v, want [%s]", rawKey, got, dottedKeyName)
		}
	}
	// A stream that stops parsing keeps what it read before the failure.
	truncated := indexEncryptDocumentKeys(dottedKeyManifestYAML + "---\nspec: [unclosed\n")
	if got := mustResolveEncryptKey(t, truncated, dottedKeyFullPath); !reflect.DeepEqual(got, []string{dottedKeyName}) {
		t.Errorf("truncated stream: %v", got)
	}
}

// The walk is the platform's: both list index spellings, a mapping with a
// non-string key, and the sops metadata key skipped at the top level only.
func TestResolveEncryptKey_FollowsThePlatformsDocumentWalk(t *testing.T) {
	listeners := indexEncryptDocumentKeys("listeners:\n  - tls:\n      key.pem: private-key\nports:\n  9092:\n    sasl.password: p\n")
	for rawKey, want := range map[string]string{
		"listeners[0].tls.key.pem":   "key.pem",
		"listeners.0.tls.key.pem":    "key.pem",
		"ports.9092.sasl.password":   "sasl.password",
		"ports[0].sasl.password":     "password",
		"listeners[1].tls.key.pem":   "pem",
		"listeners[0].tls.other.pem": "pem",
	} {
		if got := mustResolveEncryptKey(t, listeners, rawKey); !reflect.DeepEqual(got, []string{want}) {
			t.Errorf("resolveEncryptKey(%q) = %v, want [%s]", rawKey, got, want)
		}
	}
	sealed := indexEncryptDocumentKeys("data:\n  a: b\nsops:\n  age.recipient: x\n")
	if got := mustResolveEncryptKey(t, sealed, "sops.age.recipient"); !reflect.DeepEqual(got, []string{"recipient"}) {
		t.Errorf("the sops metadata must not be read as content, got %v", got)
	}
}

// A path that names a key with a dotted name AND the key its last segment
// names (two readings of one string) keeps both: the reading that worked
// before stays, and the dotted key is added.
func TestResolveEncryptKey_APathWithTwoReadingsKeepsBoth(t *testing.T) {
	keys := indexEncryptDocumentKeys("a:\n  b.c: one\na.b:\n  c: two\n")
	if got := mustResolveEncryptKey(t, keys, "a.b.c"); !reflect.DeepEqual(got, []string{"b.c", "c"}) {
		t.Errorf("resolveEncryptKey(a.b.c) = %v, want [b.c c]", got)
	}
}

func TestEncryptDocumentKeys_DeclaredEntriesNameTheSameKey(t *testing.T) {
	keys := indexEncryptDocumentKeys(dottedKeyManifestYAML)
	if !keys.containsEntry([]string{dottedKeyFullPath}, dottedKeyName) {
		t.Error("a declared full path records the key at its end")
	}
	if !keys.containsEntry([]string{dottedKeyName}, dottedKeyFullPath) {
		t.Error("a declared key name records the full path to it")
	}
	if containsEncryptedPath([]string{dottedKeyFullPath}, dottedKeyName) {
		t.Error("without the document the two spellings cannot be told apart")
	}
	if got := keys.unionEntries([]string{dottedKeyName}, []string{dottedKeyFullPath, "glob:*_id"}); !reflect.DeepEqual(got, []string{dottedKeyName, "glob:*_id"}) {
		t.Errorf("unionEntries = %v", got)
	}
	// What the CLI compared before keeps comparing the same way.
	secret := indexEncryptDocumentKeys(plainSecretManifestYAML + "backups:\n  s3:\n    accessKey: k\n")
	if !secret.containsEntry([]string{"data.username"}, "username") || !secret.containsEntry([]string{"username"}, "stringData.username") {
		t.Error("section-qualified and bare spellings must stay one entry")
	}
	if secret.containsEntry([]string{"backups.s3.accessKey"}, "accessKey") {
		t.Error("a nested declaration ending at an undotted key compares as before (by its spelling)")
	}
	if secret.containsEntry([]string{"glob:pass*"}, "password") {
		t.Error("a glob is compared verbatim, never expanded")
	}
}

func TestPathsToSealWithDeclared_ADeclaredFullPathIsTheRequestedKey(t *testing.T) {
	keys := indexEncryptDocumentKeys(dottedKeyManifestYAML)
	out := new(bytes.Buffer)
	got := pathsToSealWithDeclared(out, keys, []string{dottedKeyName}, []string{dottedKeyFullPath})
	if !reflect.DeepEqual(got, []string{dottedKeyName}) {
		t.Errorf("paths = %v, want only the requested key", got)
	}
	if out.Len() != 0 {
		t.Errorf("the declaration added nothing, so nothing is announced: %q", out.String())
	}

	out.Reset()
	got = pathsToSealWithDeclared(out, keys, []string{"opensearch_security.openid.client_id"}, []string{dottedKeyFullPath})
	if !reflect.DeepEqual(got, []string{"opensearch_security.openid.client_id", dottedKeyFullPath}) {
		t.Errorf("paths = %v, want the declared entry sent as written after the requested key", got)
	}
	if !strings.Contains(out.String(), "Including the already-declared key \""+dottedKeyFullPath+"\"") {
		t.Errorf("announcement = %q", out.String())
	}
}

// writeDottedKeyFileModeFixture lays out the support 1395 file-mode shape:
// a cluster.yaml whose manifest has the given encrypted_paths (none when
// empty) over the plaintext custom resource.
func writeDottedKeyFileModeFixture(t *testing.T, manifestYAML string, declared ...string) (clusterPath, manifestPath string) {
	t.Helper()
	dir := t.TempDir()
	manifestPath = filepath.Join(dir, "manifests", "probe.yaml")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, []byte(manifestYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	clusterYAML := `apiVersion: v1
kind: ImportCluster
metadata:
  name: probe-dotted-key
spec:
  stacks:
    - name: probe
      manifests:
        - name: probe-dotted-key
          from_file: manifests/probe.yaml
`
	if len(declared) > 0 {
		clusterYAML += "          encrypted_paths:\n"
		for _, entry := range declared {
			clusterYAML += "            - " + entry + "\n"
		}
	}
	clusterPath = filepath.Join(dir, "cluster.yaml")
	if err := os.WriteFile(clusterPath, []byte(clusterYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	return clusterPath, manifestPath
}

func runEncryptCommand(t *testing.T, mock *upgradeMock, args ...string) (string, error) {
	t.Helper()
	setMockClient(t, mock)
	resetUpgradeCommandFlags(t)
	cmd := rootCmd
	out := new(bytes.Buffer)
	cmd.SetOut(out)
	cmd.SetErr(out)
	cmd.SetArgs(append([]string{"cluster", "encrypt"}, args...))
	err := cmd.Execute()
	return out.String(), err
}

func TestRunEncryptManifest_FileModeSealsADottedKeyByEitherSpelling(t *testing.T) {
	for _, rawKey := range []string{dottedKeyName, dottedKeyFullPath} {
		t.Run(rawKey, func(t *testing.T) {
			clusterPath, manifestPath := writeDottedKeyFileModeFixture(t, dottedKeyManifestYAML)
			mock := &upgradeMock{encryptResult: dottedKeySealedManifestYAML}
			output, err := runEncryptCommand(t, mock, "manifest", "probe-dotted-key", "--key", rawKey, "-f", clusterPath)
			if err != nil {
				t.Fatalf("execute failed: %v\noutput: %s", err, output)
			}
			if len(mock.encryptCalls) != 1 || !reflect.DeepEqual(mock.encryptCalls[0].EncryptedPaths, []string{dottedKeyName}) {
				t.Fatalf("encrypt calls = %+v, want one call for [%s]", mock.encryptCalls, dottedKeyName)
			}
			written, readErr := os.ReadFile(manifestPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(written) != dottedKeySealedManifestYAML {
				t.Errorf("manifest file = %q, want the sealed content", written)
			}
			writtenCluster, readErr := os.ReadFile(clusterPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			// Recorded by the key's name, the form every platform lane reads.
			assertContainsAll(t, string(writtenCluster), []string{"encrypted_paths:", "- " + dottedKeyName})
			if strings.Contains(output, `"client_secret"`) || strings.Contains(output, "last segment") {
				t.Errorf("the key must not be cut to its last segment:\n%s", output)
			}
			if rawKey == dottedKeyFullPath && !strings.Contains(output, `encrypting key "`+dottedKeyName+`", the key at --key`) {
				t.Errorf("a full path should say which key it was read as:\n%s", output)
			}
			if rawKey == dottedKeyName && strings.Contains(output, "Note:") {
				t.Errorf("a key encrypted as written needs no note:\n%s", output)
			}
		})
	}
}

// The support 1395 report, as filed: the cluster file already declares the
// full path, and --key names the key. The declaration is the same key, so it
// is neither announced as an extra entry nor recorded a second time.
func TestRunEncryptManifest_FileModeWithTheFullPathDeclared(t *testing.T) {
	for _, rawKey := range []string{dottedKeyName, dottedKeyFullPath} {
		t.Run(rawKey, func(t *testing.T) {
			clusterPath, _ := writeDottedKeyFileModeFixture(t, dottedKeyManifestYAML, dottedKeyFullPath)
			before, err := os.ReadFile(clusterPath)
			if err != nil {
				t.Fatal(err)
			}
			mock := &upgradeMock{encryptResult: dottedKeySealedManifestYAML}
			output, err := runEncryptCommand(t, mock, "manifest", "probe-dotted-key", "--key", rawKey, "-f", clusterPath)
			if err != nil {
				t.Fatalf("execute failed: %v\noutput: %s", err, output)
			}
			if !reflect.DeepEqual(mock.encryptCalls[0].EncryptedPaths, []string{dottedKeyName}) {
				t.Errorf("encrypted paths = %v, want [%s]", mock.encryptCalls[0].EncryptedPaths, dottedKeyName)
			}
			if strings.Contains(output, "Including the already-declared") {
				t.Errorf("the declared full path is the requested key, not an extra one:\n%s", output)
			}
			after, err := os.ReadFile(clusterPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != string(before) {
				t.Errorf("the declared entry must be left as written.\n--- got ---\n%s", after)
			}
		})
	}
}

// A declared full path sealed together with a different --key is sent as
// written, and the encrypt route resolves it against the same document.
func TestRunEncryptManifest_FileModeDeclaredFullPathTravelsWithAnotherKey(t *testing.T) {
	clusterPath, _ := writeDottedKeyFileModeFixture(t, dottedKeyManifestYAML, dottedKeyFullPath)
	sealedBoth := strings.Replace(dottedKeySealedManifestYAML, "client_id: placeholder-id", "client_id: ENC[AES256_GCM,data:id,iv:a,tag:b,type:str]", 1)
	mock := &upgradeMock{encryptResult: sealedBoth}
	output, err := runEncryptCommand(t, mock, "manifest", "probe-dotted-key",
		"--key", "opensearch_security.openid.client_id", "-f", clusterPath)
	if err != nil {
		t.Fatalf("execute failed: %v\noutput: %s", err, output)
	}
	want := []string{"opensearch_security.openid.client_id", dottedKeyFullPath}
	if !reflect.DeepEqual(mock.encryptCalls[0].EncryptedPaths, want) {
		t.Errorf("encrypted paths = %v, want %v", mock.encryptCalls[0].EncryptedPaths, want)
	}
	writtenCluster, err := os.ReadFile(clusterPath)
	if err != nil {
		t.Fatal(err)
	}
	assertContainsAll(t, string(writtenCluster), []string{"- " + dottedKeyFullPath, "- opensearch_security.openid.client_id"})
}

func TestRunEncryptManifest_FileModeTLSKey(t *testing.T) {
	for _, rawKey := range []string{"tls.key", "data.tls.key"} {
		t.Run(rawKey, func(t *testing.T) {
			clusterPath, manifestPath := writeEncryptFileModeFixture(t, tlsSecretManifestYAML)
			mock := &upgradeMock{encryptResult: tlsSecretSealedManifestYAML}
			output, err := runEncryptCommand(t, mock, "manifest", "my-secret", "--key", rawKey, "-f", clusterPath)
			if err != nil {
				t.Fatalf("execute failed: %v\noutput: %s", err, output)
			}
			if !reflect.DeepEqual(mock.encryptCalls[0].EncryptedPaths, []string{"tls.key"}) {
				t.Errorf("encrypted paths = %v, want [tls.key]", mock.encryptCalls[0].EncryptedPaths)
			}
			written, readErr := os.ReadFile(manifestPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(written) != tlsSecretSealedManifestYAML {
				t.Errorf("manifest file = %q", written)
			}
			writtenCluster, readErr := os.ReadFile(clusterPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			assertContainsAll(t, string(writtenCluster), []string{"- tls.key"})
		})
	}
}

// The last-segment reading still says what it did, in the words the note
// used before plus why the document did not settle it.
func TestRunEncryptManifest_LastSegmentNoteNamesTheReading(t *testing.T) {
	clusterPath, _ := writeEncryptFileModeFixture(t, plainSecretManifestYAML)
	mock := &upgradeMock{encryptResult: encryptedSecretManifestYAML}
	output, err := runEncryptCommand(t, mock, "manifest", "my-secret", "--key", "data.password", "-f", clusterPath)
	if err != nil {
		t.Fatalf("execute failed: %v\noutput: %s", err, output)
	}
	assertContainsAll(t, output, []string{
		`the document has no key named "data.password"`,
		`encrypting key "password", the last segment of --key "data.password"`,
	})
}

const dottedKeyIaCYAML = `apiVersion: v1
kind: ImportCluster
metadata:
  name: search
spec:
  stacks:
    - name: search
      addons:
        - name: opensearch-dashboards
          chart_name: opensearch-dashboards
          chart_version: 3.0.0
          namespace: search
          configuration:
            encrypted_paths:
              - config.opensearch_security.openid.client_secret
      manifests:
        - name: probe-dotted-key
          namespace: default
          encrypted_paths:
            - spec.dashboards.additionalConfig.opensearch_security.openid.client_secret
`

func TestRunEncryptManifest_ClusterModeSealsADottedKeyAndKeepsTheDeclaration(t *testing.T) {
	for _, rawKey := range []string{dottedKeyName, dottedKeyFullPath} {
		t.Run(rawKey, func(t *testing.T) {
			mock := &upgradeMock{
				iac:           dottedKeyIaCYAML,
				manifestB64:   base64.StdEncoding.EncodeToString([]byte(dottedKeyManifestYAML)),
				encryptResult: dottedKeySealedManifestYAML,
			}
			output, err := runEncryptCommand(t, mock, "manifest", "probe-dotted-key", "--key", rawKey, "--cluster", fakeClusterUUID)
			if err != nil {
				t.Fatalf("execute failed: %v\noutput: %s", err, output)
			}
			if !reflect.DeepEqual(mock.encryptCalls[0].EncryptedPaths, []string{dottedKeyName}) {
				t.Errorf("encrypted paths = %v, want [%s]", mock.encryptCalls[0].EncryptedPaths, dottedKeyName)
			}
			if len(mock.capturedRequests) != 1 {
				t.Fatalf("expected one PATCH, got %d", len(mock.capturedRequests))
			}
			manifest := mock.capturedRequests[0].Body.Spec.Stacks[0].Manifests[0]
			if !reflect.DeepEqual(manifest.EncryptedPaths, []string{dottedKeyFullPath}) {
				t.Errorf("manifest.encrypted_paths = %v, want the declared full path kept as the one entry", manifest.EncryptedPaths)
			}
		})
	}
}

func TestRunEncryptManifest_ClusterModeRecordsADottedKeyByItsName(t *testing.T) {
	mock := &upgradeMock{
		iac:           sampleIaCYAMLForCmd,
		manifestB64:   base64.StdEncoding.EncodeToString([]byte(dottedKeyManifestYAML)),
		encryptResult: dottedKeySealedManifestYAML,
	}
	output, err := runEncryptCommand(t, mock, "manifest", "demo-namespace", "--key", dottedKeyFullPath, "--cluster", fakeClusterUUID)
	if err != nil {
		t.Fatalf("execute failed: %v\noutput: %s", err, output)
	}
	manifest := mock.capturedRequests[0].Body.Spec.Stacks[0].Manifests[0]
	if !reflect.DeepEqual(manifest.EncryptedPaths, []string{dottedKeyName}) {
		t.Errorf("manifest.encrypted_paths = %v, want [%s]", manifest.EncryptedPaths, dottedKeyName)
	}
}

const dottedKeyAddonValuesYAML = `config:
  opensearch_security.openid.client_id: dashboards
  opensearch_security.openid.client_secret: placeholder-not-a-secret
replicas: 1
`

const dottedKeySealedAddonValuesYAML = `config:
  opensearch_security.openid.client_id: dashboards
  opensearch_security.openid.client_secret: ENC[AES256_GCM,data:abc,iv:def,tag:ghi,type:str]
replicas: 1
sops:
  mac: ENC[AES256_GCM,data:mac]
`

func TestRunEncryptAddon_ClusterModeSealsADottedKey(t *testing.T) {
	for _, rawKey := range []string{dottedKeyName, "config." + dottedKeyName} {
		t.Run(rawKey, func(t *testing.T) {
			mock := &upgradeMock{
				iac:           dottedKeyIaCYAML,
				addonValues:   dottedKeyAddonValuesYAML,
				encryptResult: dottedKeySealedAddonValuesYAML,
			}
			output, err := runEncryptCommand(t, mock, "addon", "--name", "opensearch-dashboards", "--key", rawKey, "--cluster", fakeClusterUUID)
			if err != nil {
				t.Fatalf("execute failed: %v\noutput: %s", err, output)
			}
			if !reflect.DeepEqual(mock.encryptCalls[0].EncryptedPaths, []string{dottedKeyName}) {
				t.Errorf("encrypted paths = %v, want [%s] (the declared full path is the same key)", mock.encryptCalls[0].EncryptedPaths, dottedKeyName)
			}
			addon := mock.capturedRequests[0].Body.Spec.Stacks[0].Addons[0]
			if addon.Configuration == nil || !reflect.DeepEqual(addon.Configuration.EncryptedPaths, []string{"config." + dottedKeyName}) {
				t.Errorf("addon.encrypted_paths = %+v, want the declared entry unchanged", addon.Configuration)
			}
		})
	}
}

func TestRunEncryptAddon_FileModeSealsADottedKey(t *testing.T) {
	clusterPath, valuesPath := writeEncryptAddonFileModeFixture(t, dottedKeyAddonValuesYAML)
	mock := &upgradeMock{encryptResult: dottedKeySealedAddonValuesYAML}
	output, err := runEncryptCommand(t, mock, "addon", "--name", "grafana", "--key", "config."+dottedKeyName, "-f", clusterPath)
	if err != nil {
		t.Fatalf("execute failed: %v\noutput: %s", err, output)
	}
	if !reflect.DeepEqual(mock.encryptCalls[0].EncryptedPaths, []string{dottedKeyName}) {
		t.Errorf("encrypted paths = %v, want [%s]", mock.encryptCalls[0].EncryptedPaths, dottedKeyName)
	}
	written, err := os.ReadFile(valuesPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != dottedKeySealedAddonValuesYAML {
		t.Errorf("values file = %q", written)
	}
	writtenCluster, err := os.ReadFile(clusterPath)
	if err != nil {
		t.Fatal(err)
	}
	assertContainsAll(t, string(writtenCluster), []string{"encrypted_paths:", "- " + dottedKeyName})
}

// nameAndPathValuesYAML has a key literally named "a.b.c" and, under a.b, a
// key "c" whose full path is also "a.b.c"; a second "c" sits elsewhere. The
// platform's encrypt route reads the entry "a.b.c" as both keys
// (collectKeysToEncrypt matches the key name and the document path alike),
// and the push lane's candidates for a recorded "a.b.c" include "c".
const nameAndPathValuesYAML = `a.b.c: one
a:
  b:
    c: two
other:
  c: three
`

const nameAndPathSealedValuesYAML = `a.b.c: ENC[AES256_GCM,data:one,iv:a,tag:b,type:str]
a:
  b:
    c: ENC[AES256_GCM,data:two,iv:a,tag:b,type:str]
other:
  c: ENC[AES256_GCM,data:three,iv:a,tag:b,type:str]
sops:
  mac: ENC[AES256_GCM,data:mac]
`

// A value that is one key's own name and another key's full path names both,
// as the platform reads it, so the CLI verifies and reports every key the
// encrypt route seals for it.
func TestResolveEncryptKey_ANameThatIsAlsoAPathNamesBoth(t *testing.T) {
	keys := indexEncryptDocumentKeys(nameAndPathValuesYAML)
	if got := mustResolveEncryptKey(t, keys, "a.b.c"); !reflect.DeepEqual(got, []string{"a.b.c", "c"}) {
		t.Errorf("resolveEncryptKey(a.b.c) = %v, want [a.b.c c]", got)
	}
	if got := keys.entryKeys("a.b.c"); !reflect.DeepEqual(got, []string{"a.b.c", "c"}) {
		t.Errorf("entryKeys(a.b.c) = %v, want [a.b.c c]", got)
	}
	// A plain key name with nothing at its path reads as before.
	tlsSecret := indexEncryptDocumentKeys(tlsSecretManifestYAML)
	if got := mustResolveEncryptKey(t, tlsSecret, "tls.key"); !reflect.DeepEqual(got, []string{"tls.key"}) {
		t.Errorf("TLS Secret: resolveEncryptKey(tls.key) = %v, want [tls.key]", got)
	}
}

// A declared entry is dropped from what is sent only when the keys it names
// were all named by an earlier entry. "x.a.b" names the key a.b; "a.b" names
// a.b and also b under a, so sending "x.a.b" alone would leave b plaintext
// under the SOPS metadata, which the push lane refuses and master sealed.
func TestPathsToSealWithDeclared_KeepsADeclaredNameThatIsAlsoAPath(t *testing.T) {
	keys := indexEncryptDocumentKeys("x:\n  a.b: one\na:\n  b: two\nother: three\n")
	out := new(bytes.Buffer)
	got := pathsToSealWithDeclared(out, keys, []string{"other"}, []string{"x.a.b", "a.b"})
	if want := []string{"other", "x.a.b", "a.b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("paths = %v, want %v", got, want)
	}
	// "a.b" names every key "x.a.b" and "b" name, so they add nothing to it:
	// the route seals each key by its name wherever it stands.
	out.Reset()
	got = pathsToSealWithDeclared(out, keys, []string{"a.b", "b"}, []string{"a.b", "x.a.b"})
	if want := []string{"a.b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("paths = %v, want %v", got, want)
	}
	if out.Len() != 0 {
		t.Errorf("the declaration added nothing, so nothing is announced: %q", out.String())
	}
}

func TestRunEncryptManifest_FileModeANameThatIsAlsoAPath(t *testing.T) {
	t.Run("verifies both, records one entry", func(t *testing.T) {
		clusterPath, manifestPath := writeEncryptFileModeFixture(t, nameAndPathValuesYAML)
		mock := &upgradeMock{encryptResult: nameAndPathSealedValuesYAML}
		output, err := runEncryptCommand(t, mock, "manifest", "my-secret", "--key", "a.b.c", "-f", clusterPath)
		if err != nil {
			t.Fatalf("execute failed: %v\noutput: %s", err, output)
		}
		// "a.b.c" is sent once: the route resolves it to both key names.
		if !reflect.DeepEqual(mock.encryptCalls[0].EncryptedPaths, []string{"a.b.c"}) {
			t.Errorf("encrypted paths = %v, want [a.b.c]", mock.encryptCalls[0].EncryptedPaths)
		}
		if !strings.Contains(output, `Note: --key "a.b.c" is the name of one key and the path of another in this document; encrypting keys "a.b.c", "c".`) {
			t.Errorf("the note must say both keys are encrypted:\n%s", output)
		}
		written, readErr := os.ReadFile(manifestPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if string(written) != nameAndPathSealedValuesYAML {
			t.Errorf("manifest file = %q", written)
		}
		writtenCluster, readErr := os.ReadFile(clusterPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		assertContainsAll(t, string(writtenCluster), []string{"encrypted_paths:", "- a.b.c"})
		if strings.Contains(string(writtenCluster), "- c\n") {
			t.Errorf("one --key records one entry, as cluster mode does:\n%s", writtenCluster)
		}
	})
	t.Run("a c left plaintext writes nothing", func(t *testing.T) {
		clusterPath, manifestPath := writeEncryptFileModeFixture(t, nameAndPathValuesYAML)
		clusterBefore, err := os.ReadFile(clusterPath)
		if err != nil {
			t.Fatal(err)
		}
		halfSealed := strings.Replace(nameAndPathSealedValuesYAML, "ENC[AES256_GCM,data:three,iv:a,tag:b,type:str]", "three", 1)
		mock := &upgradeMock{encryptResult: halfSealed}
		output, err := runEncryptCommand(t, mock, "manifest", "my-secret", "--key", "a.b.c", "-f", clusterPath)
		if err == nil || !strings.Contains(err.Error(), `value under key "c" is still plaintext`) {
			t.Fatalf("want a verification failure for c, got %v\noutput: %s", err, output)
		}
		manifestAfter, readErr := os.ReadFile(manifestPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if string(manifestAfter) != nameAndPathValuesYAML {
			t.Errorf("the manifest file must be left as it was:\n%s", manifestAfter)
		}
		clusterAfter, readErr := os.ReadFile(clusterPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if string(clusterAfter) != string(clusterBefore) {
			t.Errorf("the cluster file must be left as it was:\n%s", clusterAfter)
		}
	})
}
