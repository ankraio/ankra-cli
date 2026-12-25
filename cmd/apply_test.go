package cmd

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"ankra/internal/client"
)

func TestParseParentList(t *testing.T) {
	tests := []struct {
		name     string
		input    interface{}
		expected int
	}{
		{
			name: "valid parent list",
			input: []interface{}{
				map[string]interface{}{"name": "cert-manager", "kind": "addon"},
				map[string]interface{}{"name": "namespace", "kind": "manifest"},
			},
			expected: 2,
		},
		{
			name:     "nil input",
			input:    nil,
			expected: 0,
		},
		{
			name:     "non-slice input",
			input:    "not-a-slice",
			expected: 0,
		},
		{
			name: "malformed entry skipped",
			input: []interface{}{
				"not-a-map",
				map[string]interface{}{"name": "valid", "kind": "addon"},
			},
			expected: 1,
		},
		{
			name: "missing name field skipped",
			input: []interface{}{
				map[string]interface{}{"kind": "addon"},
			},
			expected: 0,
		},
		{
			name: "missing kind field skipped",
			input: []interface{}{
				map[string]interface{}{"name": "test"},
			},
			expected: 0,
		},
		{
			name:     "empty slice",
			input:    []interface{}{},
			expected: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseParentList(tt.input)
			if len(result) != tt.expected {
				t.Errorf("parseParentList() returned %d parents, want %d", len(result), tt.expected)
			}
		})
	}
}

func TestBuildManifest(t *testing.T) {
	t.Run("inline content", func(t *testing.T) {
		mm := map[string]interface{}{
			"name":      "my-namespace",
			"manifest":  "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: test",
			"namespace": "default",
		}
		m, err := buildManifest(mm, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.Name != "my-namespace" {
			t.Errorf("name = %q, want %q", m.Name, "my-namespace")
		}
		if m.Namespace != "default" {
			t.Errorf("namespace = %q, want %q", m.Namespace, "default")
		}
		decoded, _ := base64.StdEncoding.DecodeString(m.ManifestBase64)
		if string(decoded) != "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: test" {
			t.Errorf("decoded manifest content mismatch")
		}
	})

	t.Run("from_file content", func(t *testing.T) {
		tmpDir := t.TempDir()
		manifestContent := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: test"
		manifestPath := filepath.Join(tmpDir, "manifests", "cm.yaml")
		if err := os.MkdirAll(filepath.Dir(manifestPath), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(manifestPath, []byte(manifestContent), 0644); err != nil {
			t.Fatal(err)
		}

		mm := map[string]interface{}{
			"name":      "config-map",
			"from_file": "manifests/cm.yaml",
		}
		m, err := buildManifest(mm, tmpDir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		decoded, _ := base64.StdEncoding.DecodeString(m.ManifestBase64)
		if string(decoded) != manifestContent {
			t.Errorf("decoded content = %q, want %q", string(decoded), manifestContent)
		}
	})

	t.Run("missing name", func(t *testing.T) {
		mm := map[string]interface{}{
			"manifest": "content",
		}
		_, err := buildManifest(mm, "")
		if err == nil {
			t.Error("expected error for missing name")
		}
	})

	t.Run("missing both inline and from_file", func(t *testing.T) {
		mm := map[string]interface{}{
			"name": "no-content",
		}
		_, err := buildManifest(mm, "")
		if err == nil {
			t.Error("expected error for missing content")
		}
	})

	t.Run("encrypted_paths parsing", func(t *testing.T) {
		mm := map[string]interface{}{
			"name":            "secret",
			"manifest":        "apiVersion: v1\nkind: Secret",
			"encrypted_paths": []interface{}{"data.password", "data.token"},
		}
		m, err := buildManifest(mm, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(m.EncryptedPaths) != 2 {
			t.Errorf("encrypted_paths count = %d, want 2", len(m.EncryptedPaths))
		}
	})

	t.Run("multi-document inline manifest", func(t *testing.T) {
		mm := map[string]interface{}{
			"name":     "two-docs",
			"manifest": "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: a\n---\napiVersion: v1\nkind: Namespace\nmetadata:\n  name: b",
		}
		if _, err := buildManifest(mm, ""); err != nil {
			t.Fatalf("unexpected error for multi-document manifest: %v", err)
		}
	})

	t.Run("invalid inline YAML", func(t *testing.T) {
		mm := map[string]interface{}{
			"name":     "broken",
			"manifest": "apiVersion: v1\n  kind: Namespace\n bad: : :",
		}
		_, err := buildManifest(mm, "")
		if err == nil {
			t.Fatal("expected error for invalid inline YAML")
		}
		if !strings.Contains(err.Error(), "not valid YAML") {
			t.Errorf("expected YAML validation error, got: %v", err)
		}
	})

	// ankra-o0k2f: the 'group' key the platform's IaC export writes was not
	// read at all, so a clone-edit-apply round trip flattened the stack's
	// grouping while apply and validate both reported success.
	t.Run("group passes through", func(t *testing.T) {
		mm := map[string]interface{}{
			"name":     "fluent-bit",
			"manifest": "apiVersion: v1\nkind: Namespace",
			"group":    "observability",
		}
		m, err := buildManifest(mm, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.Group != "observability" {
			t.Errorf("group = %q, want %q", m.Group, "observability")
		}
	})

	t.Run("group absent stays empty", func(t *testing.T) {
		mm := map[string]interface{}{
			"name":     "ungrouped",
			"manifest": "apiVersion: v1\nkind: Namespace",
		}
		m, err := buildManifest(mm, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.Group != "" {
			t.Errorf("group = %q, want empty for an ungrouped manifest", m.Group)
		}
	})

	t.Run("non-string group is rejected", func(t *testing.T) {
		mm := map[string]interface{}{
			"name":     "numeric-group",
			"manifest": "apiVersion: v1\nkind: Namespace",
			"group":    7,
		}
		_, err := buildManifest(mm, "")
		if err == nil {
			t.Fatal("expected error for a non-string group")
		}
		if !strings.Contains(err.Error(), "'group'") {
			t.Errorf("error should name the field, got: %v", err)
		}
	})

	t.Run("agents_md absent leaves both fields nil", func(t *testing.T) {
		mm := map[string]interface{}{
			"name":     "plain",
			"manifest": "apiVersion: v1\nkind: Namespace",
		}
		m, err := buildManifest(mm, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.AgentsMd != nil {
			t.Errorf("agents_md should be nil when absent, got %q", *m.AgentsMd)
		}
		if m.AgentsMdFromFile != nil {
			t.Errorf("agents_md_from_file should be nil when absent, got %q", *m.AgentsMdFromFile)
		}
	})

	t.Run("inline agents_md passes through", func(t *testing.T) {
		mm := map[string]interface{}{
			"name":      "with-agents",
			"manifest":  "apiVersion: v1\nkind: Namespace",
			"agents_md": "# Learnings\nnamespace must exist first",
		}
		m, err := buildManifest(mm, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.AgentsMd == nil || *m.AgentsMd != "# Learnings\nnamespace must exist first" {
			t.Errorf("agents_md = %v, want inline content", m.AgentsMd)
		}
		if m.AgentsMdFromFile != nil {
			t.Errorf("agents_md_from_file should stay nil for inline agents_md, got %q", *m.AgentsMdFromFile)
		}
	})

	t.Run("empty agents_md is an explicit clear", func(t *testing.T) {
		mm := map[string]interface{}{
			"name":      "clear-agents",
			"manifest":  "apiVersion: v1\nkind: Namespace",
			"agents_md": "",
		}
		m, err := buildManifest(mm, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.AgentsMd == nil || *m.AgentsMd != "" {
			t.Errorf("agents_md should be a pointer to \"\" (clear), got %v", m.AgentsMd)
		}
	})

	t.Run("agents_md_from_file reads content and keeps the path", func(t *testing.T) {
		tmpDir := t.TempDir()
		agentsContent := "# fluent-bit\nDo not touch the lua filter."
		agentsPath := filepath.Join(tmpDir, "manifests", "fluent-bit.AGENTS.md")
		if err := os.MkdirAll(filepath.Dir(agentsPath), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(agentsPath, []byte(agentsContent), 0644); err != nil {
			t.Fatal(err)
		}
		mm := map[string]interface{}{
			"name":                "fluent-bit",
			"manifest":            "apiVersion: v1\nkind: Namespace",
			"agents_md_from_file": "manifests/fluent-bit.AGENTS.md",
		}
		m, err := buildManifest(mm, tmpDir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.AgentsMd == nil || *m.AgentsMd != agentsContent {
			t.Errorf("agents_md = %v, want file content", m.AgentsMd)
		}
		if m.AgentsMdFromFile == nil || *m.AgentsMdFromFile != "manifests/fluent-bit.AGENTS.md" {
			t.Errorf("agents_md_from_file = %v, want the authored path", m.AgentsMdFromFile)
		}
	})

	t.Run("agents_md_from_file escaping baseDir is refused", func(t *testing.T) {
		mm := map[string]interface{}{
			"name":                "escape",
			"manifest":            "apiVersion: v1\nkind: Namespace",
			"agents_md_from_file": "../outside.AGENTS.md",
		}
		_, err := buildManifest(mm, t.TempDir())
		if err == nil {
			t.Fatal("expected error for path escaping the base directory")
		}
		if !strings.Contains(err.Error(), "agents_md_from_file") {
			t.Errorf("error should name the field, got: %v", err)
		}
	})

	t.Run("missing agents_md_from_file target errors", func(t *testing.T) {
		mm := map[string]interface{}{
			"name":                "missing-file",
			"manifest":            "apiVersion: v1\nkind: Namespace",
			"agents_md_from_file": "nope.AGENTS.md",
		}
		_, err := buildManifest(mm, t.TempDir())
		if err == nil {
			t.Fatal("expected error for missing agents_md_from_file target")
		}
	})

	t.Run("invalid from_file YAML names the file", func(t *testing.T) {
		tmpDir := t.TempDir()
		manifestPath := filepath.Join(tmpDir, "broken.yaml")
		if err := os.WriteFile(manifestPath, []byte("key: value\n\tbad-tab-indent: x"), 0644); err != nil {
			t.Fatal(err)
		}
		mm := map[string]interface{}{
			"name":      "broken-file",
			"from_file": "broken.yaml",
		}
		_, err := buildManifest(mm, tmpDir)
		if err == nil {
			t.Fatal("expected error for invalid from_file YAML")
		}
		if !strings.Contains(err.Error(), "broken.yaml") || !strings.Contains(err.Error(), "not valid YAML") {
			t.Errorf("expected error naming the file and YAML problem, got: %v", err)
		}
	})

	t.Run("manifest_base64 round trip", func(t *testing.T) {
		manifestContent := "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: exported"
		encoded := base64.StdEncoding.EncodeToString([]byte(manifestContent))
		mm := map[string]interface{}{
			"name":            "exported-ns",
			"namespace":       "default",
			"manifest_base64": encoded,
		}
		m, err := buildManifest(mm, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		// The encoded string is passed straight through, not re-encoded, so
		// what the platform stores is what its own export emitted.
		if m.ManifestBase64 != encoded {
			t.Errorf("manifest_base64 = %q, want the encoded string passed through (%q)", m.ManifestBase64, encoded)
		}
		decoded, _ := base64.StdEncoding.DecodeString(m.ManifestBase64)
		if string(decoded) != manifestContent {
			t.Errorf("decoded content = %q, want %q", string(decoded), manifestContent)
		}
	})

	t.Run("manifest_base64 that is not base64 is refused", func(t *testing.T) {
		mm := map[string]interface{}{
			"name":            "not-base64",
			"manifest_base64": "apiVersion: v1\nkind: Namespace",
		}
		_, err := buildManifest(mm, "")
		if err == nil {
			t.Fatal("expected error for non-base64 manifest_base64")
		}
		if !strings.Contains(err.Error(), "not valid base64") {
			t.Errorf("expected a base64 error naming the field, got: %v", err)
		}
	})

	t.Run("manifest_base64 that does not decode to YAML is refused", func(t *testing.T) {
		mm := map[string]interface{}{
			"name":            "not-yaml",
			"manifest_base64": base64.StdEncoding.EncodeToString([]byte("key: value\n\tbad-tab-indent: x")),
		}
		_, err := buildManifest(mm, "")
		if err == nil {
			t.Fatal("expected error for manifest_base64 decoding to invalid YAML")
		}
		if !strings.Contains(err.Error(), "manifest_base64") || !strings.Contains(err.Error(), "not valid YAML") {
			t.Errorf("expected a YAML error naming the field, got: %v", err)
		}
	})

	t.Run("inline manifest wins over manifest_base64", func(t *testing.T) {
		inline := "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: inline-wins"
		mm := map[string]interface{}{
			"name":            "precedence",
			"manifest":        inline,
			"manifest_base64": base64.StdEncoding.EncodeToString([]byte("apiVersion: v1\nkind: Namespace\nmetadata:\n  name: loser")),
		}
		m, err := buildManifest(mm, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		decoded, _ := base64.StdEncoding.DecodeString(m.ManifestBase64)
		if string(decoded) != inline {
			t.Errorf("decoded content = %q, want the inline 'manifest' content", string(decoded))
		}
	})

	t.Run("from_file wins over manifest_base64", func(t *testing.T) {
		tmpDir := t.TempDir()
		fileContent := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: file-wins"
		if err := os.WriteFile(filepath.Join(tmpDir, "cm.yaml"), []byte(fileContent), 0644); err != nil {
			t.Fatal(err)
		}
		mm := map[string]interface{}{
			"name":            "precedence-file",
			"from_file":       "cm.yaml",
			"manifest_base64": base64.StdEncoding.EncodeToString([]byte("apiVersion: v1\nkind: Namespace\nmetadata:\n  name: loser")),
		}
		m, err := buildManifest(mm, tmpDir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		decoded, _ := base64.StdEncoding.DecodeString(m.ManifestBase64)
		if string(decoded) != fileContent {
			t.Errorf("decoded content = %q, want the 'from_file' content", string(decoded))
		}
	})

	t.Run("no content at all names every accepted key", func(t *testing.T) {
		mm := map[string]interface{}{
			"name": "no-content",
		}
		_, err := buildManifest(mm, "")
		if err == nil {
			t.Fatal("expected error for missing content")
		}
		for _, key := range []string{"manifest", "from_file", "manifest_base64"} {
			if !strings.Contains(err.Error(), key) {
				t.Errorf("error should name %q so the user can fix the file, got: %v", key, err)
			}
		}
	})
}

func TestBuildAddon(t *testing.T) {
	t.Run("basic addon", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "cert-manager",
			"chart_name":    "cert-manager",
			"chart_version": "1.14.0",
			"namespace":     "cert-manager",
		}
		a, err := buildAddon(am, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if a.Name != "cert-manager" {
			t.Errorf("name = %q, want %q", a.Name, "cert-manager")
		}
		if a.ChartVersion != "1.14.0" {
			t.Errorf("chart_version = %q, want %q", a.ChartVersion, "1.14.0")
		}
	})

	t.Run("missing name", func(t *testing.T) {
		am := map[string]interface{}{
			"chart_name": "test",
		}
		_, err := buildAddon(am, "")
		if err == nil {
			t.Error("expected error for missing name")
		}
	})

	t.Run("standalone config from_file", func(t *testing.T) {
		tmpDir := t.TempDir()
		valuesContent := "replicaCount: 3\nimage:\n  tag: latest"
		valuesPath := filepath.Join(tmpDir, "values", "cert-manager.yaml")
		if err := os.MkdirAll(filepath.Dir(valuesPath), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(valuesPath, []byte(valuesContent), 0644); err != nil {
			t.Fatal(err)
		}

		am := map[string]interface{}{
			"name":          "cert-manager",
			"chart_name":    "cert-manager",
			"chart_version": "1.14.0",
			"configuration": map[string]interface{}{
				"from_file": "values/cert-manager.yaml",
			},
		}
		a, err := buildAddon(am, tmpDir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		cfg, ok := a.Configuration.(client.AddonStandaloneConfiguration)
		if !ok {
			t.Fatalf("configuration type = %T, want AddonStandaloneConfiguration", a.Configuration)
		}
		decoded, _ := base64.StdEncoding.DecodeString(cfg.ValuesBase64)
		if string(decoded) != valuesContent {
			t.Errorf("decoded values = %q, want %q", string(decoded), valuesContent)
		}
	})

	// values_base64 is the form the platform's IaC export emits, so these
	// cover the round trip that installed every addon with chart defaults
	// before the CLI read the key at all (ankra-yxxa).
	t.Run("standalone config values_base64", func(t *testing.T) {
		valuesContent := "replicaCount: 3\nimage:\n  tag: latest"
		encoded := base64.StdEncoding.EncodeToString([]byte(valuesContent))

		am := map[string]interface{}{
			"name":          "cert-manager",
			"chart_name":    "cert-manager",
			"chart_version": "1.14.0",
			"configuration": map[string]interface{}{
				"values_base64":   encoded,
				"encrypted_paths": []interface{}{"secrets.token"},
			},
		}
		a, err := buildAddon(am, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		cfg, ok := a.Configuration.(client.AddonStandaloneConfiguration)
		if !ok {
			t.Fatalf("configuration type = %T, want AddonStandaloneConfiguration", a.Configuration)
		}
		if cfg.ValuesBase64 != encoded {
			t.Errorf("values_base64 = %q, want %q", cfg.ValuesBase64, encoded)
		}
		if len(cfg.EncryptedPaths) != 1 || cfg.EncryptedPaths[0] != "secrets.token" {
			t.Errorf("encrypted_paths = %v, want [secrets.token]", cfg.EncryptedPaths)
		}
	})

	t.Run("from_file and values still win over values_base64", func(t *testing.T) {
		inline := "replicaCount: 1"
		am := map[string]interface{}{
			"name":          "cert-manager",
			"chart_name":    "cert-manager",
			"chart_version": "1.14.0",
			"configuration": map[string]interface{}{
				"values":        inline,
				"values_base64": base64.StdEncoding.EncodeToString([]byte("replicaCount: 9")),
			},
		}
		a, err := buildAddon(am, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		cfg := a.Configuration.(client.AddonStandaloneConfiguration)
		decoded, _ := base64.StdEncoding.DecodeString(cfg.ValuesBase64)
		if string(decoded) != inline {
			t.Errorf("decoded values = %q, want the inline values %q", string(decoded), inline)
		}
	})

	t.Run("values_base64 rejects undecodable content", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "cert-manager",
			"chart_name":    "cert-manager",
			"chart_version": "1.14.0",
			"configuration": map[string]interface{}{"values_base64": "not base64!!"},
		}
		_, err := buildAddon(am, "")
		if err == nil || !strings.Contains(err.Error(), "not valid base64") {
			t.Errorf("error = %v, want a 'not valid base64' error", err)
		}
	})

	t.Run("values_base64 rejects content that is not YAML", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "cert-manager",
			"chart_name":    "cert-manager",
			"chart_version": "1.14.0",
			"configuration": map[string]interface{}{
				"values_base64": base64.StdEncoding.EncodeToString([]byte("key: [unclosed")),
			},
		}
		_, err := buildAddon(am, "")
		if err == nil || !strings.Contains(err.Error(), "valid YAML") {
			t.Errorf("error = %v, want a 'valid YAML' error", err)
		}
	})

	t.Run("configuration with a key this CLI cannot read is rejected", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "cert-manager",
			"chart_name":    "cert-manager",
			"chart_version": "1.14.0",
			"configuration": map[string]interface{}{"valuez": "replicaCount: 3"},
		}
		_, err := buildAddon(am, "")
		if err == nil || !strings.Contains(err.Error(), "no values this CLI can read") {
			t.Fatalf("error = %v, want an error about values the CLI cannot read", err)
		}
		if !strings.Contains(err.Error(), "valuez") {
			t.Errorf("error = %v, want it to name the unrecognised key", err)
		}
	})

	// A recognised key holding the wrong type failed its type assertion and
	// left the block worth nothing, so the addon installed on chart defaults
	// with apply reporting success - ankra-yxxa reached through a malformed
	// value instead of an unread key, and invisible to the unrecognised-key
	// error because the key itself is one this CLI reads.
	t.Run("configuration keys holding the wrong type are rejected", func(t *testing.T) {
		for label, conf := range map[string]map[string]interface{}{
			"values_base64 as a map":  {"values_base64": map[string]interface{}{"replicaCount": 3}},
			"values as a map":         {"values": map[string]interface{}{"replicaCount": 3}},
			"values as a number":      {"values": 3},
			"from_file as a list":     {"from_file": []interface{}{"values.yaml"}},
			"encrypted_paths as text": {"encrypted_paths": "secrets.password"},
		} {
			am := map[string]interface{}{
				"name":          "cert-manager",
				"chart_name":    "cert-manager",
				"chart_version": "1.14.0",
				"configuration": conf,
			}
			a, err := buildAddon(am, "")
			if err == nil {
				t.Errorf("%s: expected an error, got configuration = %v", label, a.Configuration)
				continue
			}
			if !strings.Contains(err.Error(), "must be a") {
				t.Errorf("%s: error = %v, want it to name the expected type", label, err)
			}
		}
	})

	// Dropping a single non-string entry silently would ship the secret it
	// names unencrypted.
	t.Run("encrypted_paths entries that are not strings are rejected", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "cert-manager",
			"chart_name":    "cert-manager",
			"chart_version": "1.14.0",
			"configuration": map[string]interface{}{
				"values":          "replicaCount: 3",
				"encrypted_paths": []interface{}{"secrets.password", map[string]interface{}{"secrets": "token"}},
			},
		}
		_, err := buildAddon(am, "")
		if err == nil || !strings.Contains(err.Error(), "encrypted_paths") {
			t.Errorf("error = %v, want an error naming encrypted_paths", err)
		}
	})

	// A typo next to a key that does work: the values still reach the addon,
	// so failing the apply would be wrong (the platform's export writes these
	// files, and a dialect that gains a key must not break older CLIs), but
	// the ignored key has to be said out loud rather than dropped in silence.
	t.Run("an unrecognised key beside a working one warns without failing", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "cert-manager",
			"chart_name":    "cert-manager",
			"chart_version": "1.14.0",
			"configuration": map[string]interface{}{
				"values": "replicaCount: 3",
				"valuez": "replicaCount: 9",
			},
		}
		var a client.Addon
		var err error
		warning := captureStderr(t, func() {
			a, err = buildAddon(am, "")
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		cfg, ok := a.Configuration.(client.AddonStandaloneConfiguration)
		if !ok {
			t.Fatalf("configuration type = %T, want the values to still be sent", a.Configuration)
		}
		decoded, decodeErr := base64.StdEncoding.DecodeString(cfg.ValuesBase64)
		if decodeErr != nil || string(decoded) != "replicaCount: 3" {
			t.Errorf("values = %q (err %v), want the readable key to still win", string(decoded), decodeErr)
		}
		if !strings.Contains(warning, "valuez") {
			t.Errorf("stderr = %q, want a warning naming the ignored key", warning)
		}
	})

	// Both diagnostics only fire for a block that yielded no values, so the
	// question is only which one you get: the typo is the actionable half.
	t.Run("an unrecognised key is named even when encrypted_paths is set", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "cert-manager",
			"chart_name":    "cert-manager",
			"chart_version": "1.14.0",
			"configuration": map[string]interface{}{
				"valuez":          "replicaCount: 3",
				"encrypted_paths": []interface{}{"secrets.password"},
			},
		}
		_, err := buildAddon(am, "")
		if err == nil || !strings.Contains(err.Error(), "valuez") {
			t.Errorf("error = %v, want it to name the unrecognised key rather than the generic encrypted_paths message", err)
		}
	})

	t.Run("configuration blocks that deliberately carry nothing stay configuration-free", func(t *testing.T) {
		for label, conf := range map[string]map[string]interface{}{
			"empty block":          {},
			"empty values":         {"values": ""},
			"empty values_base64":  {"values_base64": ""},
			"null values":          {"values": nil},
			"null encrypted_paths": {"encrypted_paths": nil},
		} {
			am := map[string]interface{}{
				"name":          "cert-manager",
				"chart_name":    "cert-manager",
				"chart_version": "1.14.0",
				"configuration": conf,
			}
			a, err := buildAddon(am, "")
			if err != nil {
				t.Errorf("%s: unexpected error: %v", label, err)
				continue
			}
			if a.Configuration != nil {
				t.Errorf("%s: configuration = %v, want nil", label, a.Configuration)
			}
		}
	})

	t.Run("registry fields", func(t *testing.T) {
		am := map[string]interface{}{
			"name":                     "custom-chart",
			"chart_name":               "my-chart",
			"chart_version":            "1.0.0",
			"registry_name":            "my-registry",
			"registry_url":             "oci://registry.example.com",
			"registry_credential_name": "reg-cred",
		}
		a, err := buildAddon(am, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if a.RegistryName != "my-registry" {
			t.Errorf("registry_name = %q, want %q", a.RegistryName, "my-registry")
		}
		if a.RegistryURL != "oci://registry.example.com" {
			t.Errorf("registry_url = %q, want %q", a.RegistryURL, "oci://registry.example.com")
		}
		if a.RegistryCredentialName != "reg-cred" {
			t.Errorf("registry_credential_name = %q, want %q", a.RegistryCredentialName, "reg-cred")
		}
	})

	t.Run("settings map", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "with-settings",
			"chart_name":    "test",
			"chart_version": "1.0.0",
			"settings": map[string]interface{}{
				"sync_policy": map[string]interface{}{
					"automated": true,
				},
			},
		}
		a, err := buildAddon(am, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if a.Settings == nil {
			t.Error("expected settings to be populated")
		}
	})

	// ankra-o0k2f, the addon half: same unread 'group' key, same silent drop.
	t.Run("group passes through", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "cert-manager",
			"chart_name":    "cert-manager",
			"chart_version": "1.0.0",
			"group":         "platform services",
		}
		a, err := buildAddon(am, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if a.Group != "platform services" {
			t.Errorf("group = %q, want %q", a.Group, "platform services")
		}
	})

	t.Run("group absent stays empty", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "ungrouped",
			"chart_name":    "ungrouped",
			"chart_version": "1.0.0",
		}
		a, err := buildAddon(am, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if a.Group != "" {
			t.Errorf("group = %q, want empty for an ungrouped addon", a.Group)
		}
	})

	t.Run("non-string group is rejected", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "numeric-group",
			"chart_name":    "numeric-group",
			"chart_version": "1.0.0",
			"group":         1.20,
		}
		_, err := buildAddon(am, "")
		if err == nil {
			t.Fatal("expected error for a non-string group")
		}
		if !strings.Contains(err.Error(), "'group'") {
			t.Errorf("error should name the field, got: %v", err)
		}
	})

	t.Run("agents_md absent leaves both fields nil", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "plain",
			"chart_name":    "plain",
			"chart_version": "1.0.0",
		}
		a, err := buildAddon(am, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if a.AgentsMd != nil || a.AgentsMdFromFile != nil {
			t.Errorf("agents_md fields should be nil when absent, got %v / %v", a.AgentsMd, a.AgentsMdFromFile)
		}
	})

	t.Run("inline agents_md passes through", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "with-agents",
			"chart_name":    "test",
			"chart_version": "1.0.0",
			"agents_md":     "# cert-manager\nCRDs install separately.",
		}
		a, err := buildAddon(am, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if a.AgentsMd == nil || *a.AgentsMd != "# cert-manager\nCRDs install separately." {
			t.Errorf("agents_md = %v, want inline content", a.AgentsMd)
		}
		if a.AgentsMdFromFile != nil {
			t.Errorf("agents_md_from_file should stay nil for inline agents_md, got %q", *a.AgentsMdFromFile)
		}
	})

	t.Run("agents_md_from_file reads content and keeps the path", func(t *testing.T) {
		tmpDir := t.TempDir()
		agentsContent := "# website addon\nPin the registry credential."
		agentsPath := filepath.Join(tmpDir, "agents", "website.AGENTS.md")
		if err := os.MkdirAll(filepath.Dir(agentsPath), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(agentsPath, []byte(agentsContent), 0644); err != nil {
			t.Fatal(err)
		}
		am := map[string]interface{}{
			"name":                "website",
			"chart_name":          "website",
			"chart_version":       "1.0.0",
			"agents_md_from_file": "agents/website.AGENTS.md",
		}
		a, err := buildAddon(am, tmpDir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if a.AgentsMd == nil || *a.AgentsMd != agentsContent {
			t.Errorf("agents_md = %v, want file content", a.AgentsMd)
		}
		if a.AgentsMdFromFile == nil || *a.AgentsMdFromFile != "agents/website.AGENTS.md" {
			t.Errorf("agents_md_from_file = %v, want the authored path", a.AgentsMdFromFile)
		}
	})

	t.Run("non-empty inline agents_md wins over agents_md_from_file", func(t *testing.T) {
		tmpDir := t.TempDir()
		agentsPath := filepath.Join(tmpDir, "a.AGENTS.md")
		if err := os.WriteFile(agentsPath, []byte("file content"), 0644); err != nil {
			t.Fatal(err)
		}
		am := map[string]interface{}{
			"name":                "both",
			"chart_name":          "test",
			"chart_version":       "1.0.0",
			"agents_md":           "inline wins",
			"agents_md_from_file": "a.AGENTS.md",
		}
		a, err := buildAddon(am, tmpDir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if a.AgentsMd == nil || *a.AgentsMd != "inline wins" {
			t.Errorf("agents_md = %v, want the inline content to win", a.AgentsMd)
		}
		if a.AgentsMdFromFile == nil || *a.AgentsMdFromFile != "a.AGENTS.md" {
			t.Errorf("agents_md_from_file = %v, want the authored path", a.AgentsMdFromFile)
		}
	})

	t.Run("agents_md_from_file escaping baseDir is refused", func(t *testing.T) {
		am := map[string]interface{}{
			"name":                "escape",
			"chart_name":          "test",
			"chart_version":       "1.0.0",
			"agents_md_from_file": "../outside.AGENTS.md",
		}
		_, err := buildAddon(am, t.TempDir())
		if err == nil {
			t.Fatal("expected error for path escaping the base directory")
		}
		if !strings.Contains(err.Error(), "agents_md_from_file") {
			t.Errorf("error should name the field, got: %v", err)
		}
	})

	t.Run("invalid inline values YAML", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "bad-values",
			"chart_name":    "test",
			"chart_version": "1.0.0",
			"configuration": map[string]interface{}{
				"values": "replicaCount: 3\n  badIndent: : :",
			},
		}
		_, err := buildAddon(am, "")
		if err == nil {
			t.Fatal("expected error for invalid inline values YAML")
		}
		if !strings.Contains(err.Error(), "not valid YAML") {
			t.Errorf("expected YAML validation error, got: %v", err)
		}
	})

	t.Run("invalid values file YAML names the file", func(t *testing.T) {
		tmpDir := t.TempDir()
		valuesPath := filepath.Join(tmpDir, "values", "bad.yaml")
		if err := os.MkdirAll(filepath.Dir(valuesPath), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(valuesPath, []byte("a: b\n\tc: d"), 0644); err != nil {
			t.Fatal(err)
		}
		am := map[string]interface{}{
			"name":          "bad-values-file",
			"chart_name":    "test",
			"chart_version": "1.0.0",
			"configuration": map[string]interface{}{
				"from_file": "values/bad.yaml",
			},
		}
		_, err := buildAddon(am, tmpDir)
		if err == nil {
			t.Fatal("expected error for invalid values file YAML")
		}
		if !strings.Contains(err.Error(), "bad.yaml") || !strings.Contains(err.Error(), "not valid YAML") {
			t.Errorf("expected error naming the file and YAML problem, got: %v", err)
		}
	})

	t.Run("encrypted_paths round-trip from inline values", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "sealed",
			"chart_name":    "test",
			"chart_version": "1.0.0",
			"configuration": map[string]interface{}{
				"values":          "password: ENC[...]",
				"encrypted_paths": []interface{}{"password", "apiKey"},
			},
		}
		a, err := buildAddon(am, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		cfg, ok := a.Configuration.(client.AddonStandaloneConfiguration)
		if !ok {
			t.Fatalf("configuration type = %T, want AddonStandaloneConfiguration", a.Configuration)
		}
		if len(cfg.EncryptedPaths) != 2 || cfg.EncryptedPaths[0] != "password" || cfg.EncryptedPaths[1] != "apiKey" {
			t.Errorf("encrypted_paths = %v, want [password apiKey]", cfg.EncryptedPaths)
		}
	})

	t.Run("encrypted_paths round-trip from from_file", func(t *testing.T) {
		tmpDir := t.TempDir()
		valuesPath := filepath.Join(tmpDir, "values", "sealed.yaml")
		if err := os.MkdirAll(filepath.Dir(valuesPath), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(valuesPath, []byte("password: ENC[...]"), 0644); err != nil {
			t.Fatal(err)
		}
		am := map[string]interface{}{
			"name":          "sealed-file",
			"chart_name":    "test",
			"chart_version": "1.0.0",
			"configuration": map[string]interface{}{
				"from_file":       "values/sealed.yaml",
				"encrypted_paths": []interface{}{"password"},
			},
		}
		a, err := buildAddon(am, tmpDir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		cfg, ok := a.Configuration.(client.AddonStandaloneConfiguration)
		if !ok {
			t.Fatalf("configuration type = %T, want AddonStandaloneConfiguration", a.Configuration)
		}
		if len(cfg.EncryptedPaths) != 1 || cfg.EncryptedPaths[0] != "password" {
			t.Errorf("encrypted_paths = %v, want [password]", cfg.EncryptedPaths)
		}
	})

	t.Run("encrypted_paths with nothing to decrypt errors", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "sealed-empty",
			"chart_name":    "test",
			"chart_version": "1.0.0",
			"configuration": map[string]interface{}{
				"encrypted_paths": []interface{}{"password"},
			},
		}
		_, err := buildAddon(am, "")
		if err == nil {
			t.Fatal("expected error for encrypted_paths with no configuration")
		}
		if !strings.Contains(err.Error(), "encrypted_paths") {
			t.Errorf("expected encrypted_paths error, got: %v", err)
		}
	})

	t.Run("missing chart_version errors", func(t *testing.T) {
		am := map[string]interface{}{
			"name":       "no-version",
			"chart_name": "test",
		}
		_, err := buildAddon(am, "")
		if err == nil {
			t.Fatal("expected error for missing chart_version")
		}
		if !strings.Contains(err.Error(), "chart_version is required") {
			t.Errorf("expected chart_version-required error, got: %v", err)
		}
	})

	t.Run("missing chart_name errors", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "no-chart",
			"chart_version": "1.0.0",
		}
		_, err := buildAddon(am, "")
		if err == nil {
			t.Fatal("expected error for missing chart_name")
		}
		if !strings.Contains(err.Error(), "chart_name is required") {
			t.Errorf("expected chart_name-required error, got: %v", err)
		}
	})

	t.Run("unquoted float chart_version errors with quote hint", func(t *testing.T) {
		am := map[string]interface{}{
			"name":          "float-version",
			"chart_name":    "test",
			"chart_version": 1.20, // YAML parses unquoted 1.20 as float64(1.2)
		}
		_, err := buildAddon(am, "")
		if err == nil {
			t.Fatal("expected error for unquoted float chart_version")
		}
		if !strings.Contains(err.Error(), "quoted string") {
			t.Errorf("expected quote-hint error, got: %v", err)
		}
	})
}

func TestBuildStack(t *testing.T) {
	t.Run("stack with manifests and addons", func(t *testing.T) {
		tmpDir := t.TempDir()
		manifestContent := "apiVersion: v1\nkind: Namespace"
		manifestPath := filepath.Join(tmpDir, "ns.yaml")
		if err := os.WriteFile(manifestPath, []byte(manifestContent), 0644); err != nil {
			t.Fatal(err)
		}

		sm := map[string]interface{}{
			"name":        "monitoring",
			"description": "Monitoring stack",
			"manifests": []interface{}{
				map[string]interface{}{
					"name":      "namespace",
					"from_file": "ns.yaml",
				},
			},
			"addons": []interface{}{
				map[string]interface{}{
					"name":          "prometheus",
					"chart_name":    "kube-prometheus-stack",
					"chart_version": "56.0.0",
				},
			},
		}
		s, err := buildStack(sm, tmpDir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if s.Name != "monitoring" {
			t.Errorf("name = %q, want %q", s.Name, "monitoring")
		}
		if len(s.Manifests) != 1 {
			t.Errorf("manifests count = %d, want 1", len(s.Manifests))
		}
		if len(s.Addons) != 1 {
			t.Errorf("addons count = %d, want 1", len(s.Addons))
		}
	})

	t.Run("missing stack name", func(t *testing.T) {
		sm := map[string]interface{}{
			"description": "no name",
		}
		_, err := buildStack(sm, "")
		if err == nil {
			t.Error("expected error for missing stack name")
		}
	})

	t.Run("empty stack", func(t *testing.T) {
		sm := map[string]interface{}{
			"name": "empty",
		}
		s, err := buildStack(sm, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if s.Name != "empty" {
			t.Errorf("name = %q, want %q", s.Name, "empty")
		}
		if s.DeployWave != nil {
			t.Errorf("deploy wave = %v, want nil for a stack without deploy_wave", *s.DeployWave)
		}
		if s.Variables != nil {
			t.Errorf("variables = %v, want nil for a stack without variables", s.Variables)
		}
	})

	// Apply dropped the stack-level variables map entirely, so an applied
	// stack came back with none and every '${VAR}' reached the cluster as a
	// literal token (ankra-yxxa).
	t.Run("variables are parsed", func(t *testing.T) {
		sm := map[string]interface{}{
			"name": "gpu-chat",
			"variables": map[string]interface{}{
				"STORAGE_CLASS": "longhorn",
				"REPLICAS":      2,
				"DEBUG":         false,
			},
		}
		s, err := buildStack(sm, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := map[string]string{"STORAGE_CLASS": "longhorn", "REPLICAS": "2", "DEBUG": "false"}
		if len(s.Variables) != len(want) {
			t.Fatalf("variables = %v, want %v", s.Variables, want)
		}
		for key, value := range want {
			if s.Variables[key] != value {
				t.Errorf("variable %q = %q, want %q", key, s.Variables[key], value)
			}
		}
	})

	// The int/int64/uint64 cases above only matter if the file decoder hands
	// unquoted YAML integers over as Go ints. gopkg.in/yaml.v3 does; a decoder
	// that round-trips through JSON (sigs.k8s.io/yaml, encoding/json) would
	// instead yield float64 for every number, drop each one into the default
	// branch and reject 'REPLICAS: 2' as unquotable - the ankra-yxxa symptom
	// again, in a new coat. Pin that contract here so swapping the decoder
	// fails loudly rather than at apply time.
	t.Run("unquoted YAML scalars decode to Go ints and bools", func(t *testing.T) {
		var raw map[string]interface{}
		if err := yaml.Unmarshal([]byte("REPLICAS: 2\nDEBUG: false\n"), &raw); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, ok := raw["REPLICAS"].(int); !ok {
			t.Fatalf("REPLICAS decoded as %T, want int - parseStackVariables would reject it", raw["REPLICAS"])
		}
		if _, ok := raw["DEBUG"].(bool); !ok {
			t.Fatalf("DEBUG decoded as %T, want bool", raw["DEBUG"])
		}
	})

	// An integer above int64's range decodes as uint64 rather than int, which
	// is the whole reason parseStackVariables carries a uint64 case. Verified
	// against the decoder rather than assumed, so the branch is not mistaken
	// for dead code and deleted.
	t.Run("integers too large for int64 decode to uint64 and survive", func(t *testing.T) {
		var raw map[string]interface{}
		if err := yaml.Unmarshal([]byte("MAX_BYTES: 18446744073709551615\n"), &raw); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, ok := raw["MAX_BYTES"].(uint64); !ok {
			t.Fatalf("MAX_BYTES decoded as %T, want uint64", raw["MAX_BYTES"])
		}
		s, err := buildStack(map[string]interface{}{"name": "gpu-chat", "variables": raw}, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if s.Variables["MAX_BYTES"] != "18446744073709551615" {
			t.Errorf("MAX_BYTES = %q, want it carried through exactly", s.Variables["MAX_BYTES"])
		}
	})

	t.Run("variables reject values a string conversion would mangle", func(t *testing.T) {
		sm := map[string]interface{}{
			"name":      "gpu-chat",
			"variables": map[string]interface{}{"CHART_VERSION": 1.20},
		}
		_, err := buildStack(sm, "")
		if err == nil || !strings.Contains(err.Error(), "CHART_VERSION") {
			t.Errorf("error = %v, want an error naming the unquoted variable", err)
		}
	})

	// The rejection message travels into CI logs, so a nested block - the one
	// shape that could be hiding a credential - is described by type rather
	// than printed. A scalar is still echoed: seeing the 1.20 is what makes
	// the "quote it" hint land.
	t.Run("rejecting a structured variable does not echo its contents", func(t *testing.T) {
		sm := map[string]interface{}{
			"name": "gpu-chat",
			"variables": map[string]interface{}{
				"DB": map[string]interface{}{"password": "hunter2-should-not-appear"},
			},
		}
		_, err := buildStack(sm, "")
		if err == nil {
			t.Fatal("expected an error for a structured variable")
		}
		if !strings.Contains(err.Error(), "DB") {
			t.Errorf("error = %v, want it to name the variable", err)
		}
		if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("error = %v, want the nested value described by type, not echoed", err)
		}
	})

	t.Run("variables must be a map", func(t *testing.T) {
		sm := map[string]interface{}{
			"name":      "gpu-chat",
			"variables": []interface{}{"STORAGE_CLASS=longhorn"},
		}
		if _, err := buildStack(sm, ""); err == nil {
			t.Error("expected an error for a non-map 'variables'")
		}
	})

	t.Run("deploy_wave is parsed", func(t *testing.T) {
		sm := map[string]interface{}{
			"name":        "waved",
			"deploy_wave": 2,
		}
		s, err := buildStack(sm, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if s.DeployWave == nil || *s.DeployWave != 2 {
			t.Errorf("deploy wave = %v, want 2", s.DeployWave)
		}
	})

	t.Run("deploy_wave rejects negatives and fractions", func(t *testing.T) {
		if _, err := buildStack(map[string]interface{}{"name": "w", "deploy_wave": -1}, ""); err == nil {
			t.Error("expected error for a negative deploy_wave")
		}
		if _, err := buildStack(map[string]interface{}{"name": "w", "deploy_wave": 1.5}, ""); err == nil {
			t.Error("expected error for a fractional deploy_wave")
		}
		if _, err := buildStack(map[string]interface{}{"name": "w", "deploy_wave": "first"}, ""); err == nil {
			t.Error("expected error for a non-numeric deploy_wave")
		}
	})

	t.Run("invalid manifest entry", func(t *testing.T) {
		sm := map[string]interface{}{
			"name": "bad-manifest",
			"manifests": []interface{}{
				"not-a-map",
			},
		}
		_, err := buildStack(sm, "")
		if err == nil {
			t.Error("expected error for invalid manifest entry")
		}
	})

	t.Run("description_from_file is read", func(t *testing.T) {
		tmpDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(tmpDir, "desc.txt"), []byte("a longer description"), 0644); err != nil {
			t.Fatal(err)
		}
		sm := map[string]interface{}{
			"name":                  "documented",
			"description_from_file": "desc.txt",
		}
		s, err := buildStack(sm, tmpDir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if s.Description != "a longer description" {
			t.Errorf("description = %q, want %q", s.Description, "a longer description")
		}
	})

	t.Run("missing description_from_file is validated even with inline description", func(t *testing.T) {
		sm := map[string]interface{}{
			"name":                  "documented",
			"description":           "inline wins",
			"description_from_file": "does-not-exist.txt",
		}
		_, err := buildStack(sm, t.TempDir())
		if err == nil {
			t.Fatal("expected error for missing description_from_file")
		}
		if !strings.Contains(err.Error(), "description_from_file") {
			t.Errorf("expected description_from_file error, got: %v", err)
		}
	})

	t.Run("inline description wins over file content", func(t *testing.T) {
		tmpDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(tmpDir, "desc.txt"), []byte("from file"), 0644); err != nil {
			t.Fatal(err)
		}
		sm := map[string]interface{}{
			"name":                  "documented",
			"description":           "inline wins",
			"description_from_file": "desc.txt",
		}
		s, err := buildStack(sm, tmpDir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if s.Description != "inline wins" {
			t.Errorf("description = %q, want %q", s.Description, "inline wins")
		}
	})
}

// The platform replaces the whole prometheus_metrics block on import, so a
// member the CLI did not carry was cleared on the cluster: a Mimir's tenant
// and a certificate check set in the file disappeared on every apply.
func TestBuildImportRequestKeepsMetricsTenantAndCertificateCheck(t *testing.T) {
	document := func(extra string) []byte {
		return []byte(`kind: ImportCluster
metadata:
  name: metrics
spec:
  prometheus_metrics:
    endpoint: http://mimir-gateway.mimir.svc/prometheus
    flavor: grafana_cloud
` + extra + `  stacks: []
`)
	}
	request, buildError := buildImportRequestFromBytes(document("    tenant_id: team-a\n    verify_ssl: false\n"), t.TempDir())
	if buildError != nil {
		t.Fatalf("unexpected error: %v", buildError)
	}
	encoded, marshalError := json.Marshal(request.Spec.PrometheusMetrics)
	if marshalError != nil {
		t.Fatal(marshalError)
	}
	want := `{"endpoint":"http://mimir-gateway.mimir.svc/prometheus","flavor":"grafana_cloud","verify_ssl":false,"tenant_id":"team-a"}`
	if string(encoded) != want {
		t.Errorf("prometheus_metrics = %s, want %s", encoded, want)
	}

	request, buildError = buildImportRequestFromBytes(document(""), t.TempDir())
	if buildError != nil {
		t.Fatalf("unexpected error: %v", buildError)
	}
	if encoded, _ := json.Marshal(request.Spec.PrometheusMetrics); strings.Contains(string(encoded), "verify_ssl") || strings.Contains(string(encoded), "tenant_id") {
		t.Errorf("a file that sets neither sends neither, got %s", encoded)
	}

	if _, buildError = buildImportRequestFromBytes(document("    verify_ssl: \"no\"\n"), t.TempDir()); buildError == nil || !strings.Contains(buildError.Error(), "verify_ssl") {
		t.Errorf("a verify_ssl that is not a boolean is refused, got %v", buildError)
	}
}

func TestBuildImportRequest(t *testing.T) {
	t.Run("valid import cluster yaml", func(t *testing.T) {
		tmpDir := t.TempDir()
		yamlContent := `kind: ImportCluster
metadata:
  name: test-cluster
  description: A test cluster
spec:
  stacks:
    - name: monitoring
      manifests: []
      addons: []
`
		yamlPath := filepath.Join(tmpDir, "cluster.yaml")
		if err := os.WriteFile(yamlPath, []byte(yamlContent), 0644); err != nil {
			t.Fatal(err)
		}

		req, err := buildImportRequest(yamlPath)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if req.Name != "test-cluster" {
			t.Errorf("name = %q, want %q", req.Name, "test-cluster")
		}
		if req.Description != "A test cluster" {
			t.Errorf("description = %q, want %q", req.Description, "A test cluster")
		}
		if len(req.Spec.Stacks) != 1 {
			t.Errorf("stacks count = %d, want 1", len(req.Spec.Stacks))
		}
	})

	// The gpu-chat-rag incident file (ankra-yxxa): an exported ImportCluster
	// whose addons carry configuration.values_base64 and whose stack carries a
	// variables map. Both used to be dropped on the way to the API, so the
	// apply installed chart defaults and cleared the stack's variables while
	// reporting success.
	t.Run("exported dialect keeps addon values and stack variables", func(t *testing.T) {
		tmpDir := t.TempDir()
		values := "resources:\n  limits:\n    nvidia.com/gpu: 1"
		encoded := base64.StdEncoding.EncodeToString([]byte(values))
		yamlContent := `kind: ImportCluster
metadata:
  name: gpu-chat-rag
spec:
  stacks:
    - name: gpu-chat
      variables:
        STORAGE_CLASS: longhorn
        MODEL_REPLICAS: 3
        DEBUG_LOGGING: false
      manifests: []
      addons:
        - name: vllm
          chart_name: vllm
          chart_version: "0.9.1"
          configuration:
            values_base64: ` + encoded + `
`
		yamlPath := filepath.Join(tmpDir, "cluster.yaml")
		if err := os.WriteFile(yamlPath, []byte(yamlContent), 0644); err != nil {
			t.Fatal(err)
		}

		req, err := buildImportRequest(yamlPath)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		stack := req.Spec.Stacks[0]
		wantVariables := map[string]string{
			"STORAGE_CLASS":  "longhorn",
			"MODEL_REPLICAS": "3",
			"DEBUG_LOGGING":  "false",
		}
		for key, value := range wantVariables {
			if stack.Variables[key] != value {
				t.Errorf("variable %q = %q, want %q", key, stack.Variables[key], value)
			}
		}
		cfg, ok := stack.Addons[0].Configuration.(client.AddonStandaloneConfiguration)
		if !ok {
			t.Fatalf("addon configuration type = %T, want AddonStandaloneConfiguration", stack.Addons[0].Configuration)
		}
		decoded, decodeErr := base64.StdEncoding.DecodeString(cfg.ValuesBase64)
		if decodeErr != nil {
			t.Fatalf("decoding the addon values: %v", decodeErr)
		}
		if string(decoded) != values {
			t.Errorf("decoded addon values = %q, want %q", string(decoded), values)
		}
	})

	// ankra-o0k2f: apply also prunes what the file does not declare, so
	// dropping the unread 'group' key flattened the stack's grouping on every
	// clone-edit-apply round trip. The platform's write schema does take it
	// (importedapi/specparse.go parses 'group' on manifests and addons), so
	// the fix is to carry it rather than to warn about it.
	t.Run("exported dialect keeps manifest and addon groups", func(t *testing.T) {
		tmpDir := t.TempDir()
		manifestB64 := base64.StdEncoding.EncodeToString([]byte("apiVersion: v1\nkind: Namespace\nmetadata:\n  name: obs"))
		yamlContent := `kind: ImportCluster
metadata:
  name: grouped-cluster
spec:
  stacks:
    - name: platform
      manifests:
        - name: namespaces
          manifest_base64: ` + manifestB64 + `
          group: bootstrap
      addons:
        - name: cert-manager
          chart_name: cert-manager
          chart_version: "1.14.5"
          group: platform services
        - name: ungrouped-addon
          chart_name: nginx
          chart_version: "1.0.0"
`
		yamlPath := filepath.Join(tmpDir, "cluster.yaml")
		if err := os.WriteFile(yamlPath, []byte(yamlContent), 0644); err != nil {
			t.Fatal(err)
		}

		req, err := buildImportRequest(yamlPath)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		stack := req.Spec.Stacks[0]
		if stack.Manifests[0].Group != "bootstrap" {
			t.Errorf("manifest group = %q, want %q", stack.Manifests[0].Group, "bootstrap")
		}
		if stack.Addons[0].Group != "platform services" {
			t.Errorf("addon group = %q, want %q", stack.Addons[0].Group, "platform services")
		}
		if stack.Addons[1].Group != "" {
			t.Errorf("ungrouped addon group = %q, want empty", stack.Addons[1].Group)
		}
	})

	t.Run("wrong kind", func(t *testing.T) {
		tmpDir := t.TempDir()
		yamlContent := `kind: Deployment
metadata:
  name: test
spec: {}`
		yamlPath := filepath.Join(tmpDir, "deploy.yaml")
		if err := os.WriteFile(yamlPath, []byte(yamlContent), 0644); err != nil {
			t.Fatal(err)
		}

		_, err := buildImportRequest(yamlPath)
		if err == nil {
			t.Error("expected error for wrong kind")
		}
	})

	t.Run("missing metadata", func(t *testing.T) {
		tmpDir := t.TempDir()
		yamlContent := `kind: ImportCluster
spec:
  stacks: []`
		yamlPath := filepath.Join(tmpDir, "no-meta.yaml")
		if err := os.WriteFile(yamlPath, []byte(yamlContent), 0644); err != nil {
			t.Fatal(err)
		}

		_, err := buildImportRequest(yamlPath)
		if err == nil {
			t.Error("expected error for missing metadata")
		}
	})

	t.Run("missing spec", func(t *testing.T) {
		tmpDir := t.TempDir()
		yamlContent := `kind: ImportCluster
metadata:
  name: test`
		yamlPath := filepath.Join(tmpDir, "no-spec.yaml")
		if err := os.WriteFile(yamlPath, []byte(yamlContent), 0644); err != nil {
			t.Fatal(err)
		}

		_, err := buildImportRequest(yamlPath)
		if err == nil {
			t.Error("expected error for missing spec")
		}
	})

	t.Run("missing metadata name", func(t *testing.T) {
		tmpDir := t.TempDir()
		yamlContent := `kind: ImportCluster
metadata:
  description: no name
spec:
  stacks: []`
		yamlPath := filepath.Join(tmpDir, "no-name.yaml")
		if err := os.WriteFile(yamlPath, []byte(yamlContent), 0644); err != nil {
			t.Fatal(err)
		}

		_, err := buildImportRequest(yamlPath)
		if err == nil {
			t.Error("expected error for missing metadata.name")
		}
	})

	t.Run("nonexistent file", func(t *testing.T) {
		_, err := buildImportRequest("/nonexistent/path/cluster.yaml")
		if err == nil {
			t.Error("expected error for nonexistent file")
		}
	})

	t.Run("git_repository parsing", func(t *testing.T) {
		tmpDir := t.TempDir()
		yamlContent := `kind: ImportCluster
metadata:
  name: git-cluster
spec:
  git_repository:
    provider: github
    credential_name: my-cred
    branch: main
    repository: org/repo
  stacks: []`
		yamlPath := filepath.Join(tmpDir, "git-cluster.yaml")
		if err := os.WriteFile(yamlPath, []byte(yamlContent), 0644); err != nil {
			t.Fatal(err)
		}

		req, err := buildImportRequest(yamlPath)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if req.Spec.GitRepository == nil {
			t.Fatal("expected git_repository to be set")
		}
		if req.Spec.GitRepository.Provider != "github" {
			t.Errorf("provider = %q, want %q", req.Spec.GitRepository.Provider, "github")
		}
		if req.Spec.GitRepository.Branch != "main" {
			t.Errorf("branch = %q, want %q", req.Spec.GitRepository.Branch, "main")
		}
	})
}

func manifestWithParents(name string, parents ...client.Parent) client.Manifest {
	return client.Manifest{Name: name, Parents: parents}
}

func addonWithParents(name string, parents ...client.Parent) client.Addon {
	return client.Addon{Name: name, Parents: parents}
}

func TestValidateResourceGraph(t *testing.T) {
	manifestParent := func(name string) client.Parent {
		return client.Parent{Name: name, Kind: client.AnkraResourceKind("manifest")}
	}
	addonParent := func(name string) client.Parent {
		return client.Parent{Name: name, Kind: client.AnkraResourceKind("addon")}
	}

	t.Run("valid acyclic graph with cross-stack parent", func(t *testing.T) {
		request := client.CreateImportClusterRequest{
			Spec: client.CreateResourceSpec{
				Stacks: []client.Stack{
					{
						Name:      "base",
						Manifests: []client.Manifest{manifestWithParents("namespace")},
					},
					{
						Name:   "apps",
						Addons: []client.Addon{addonWithParents("cert-manager", manifestParent("namespace"))},
					},
				},
			},
		}
		if err := validateResourceGraph(request); err != nil {
			t.Errorf("expected valid graph, got error: %v", err)
		}
	})

	t.Run("parent does not exist", func(t *testing.T) {
		request := client.CreateImportClusterRequest{
			Spec: client.CreateResourceSpec{
				Stacks: []client.Stack{
					{
						Name:   "apps",
						Addons: []client.Addon{addonWithParents("cert-manager", manifestParent("missing-namespace"))},
					},
				},
			},
		}
		err := validateResourceGraph(request)
		if err == nil {
			t.Fatal("expected error for missing parent")
		}
		if !strings.Contains(err.Error(), "missing-namespace") {
			t.Errorf("expected error to name the missing parent, got: %v", err)
		}
	})

	t.Run("invalid parent kind", func(t *testing.T) {
		request := client.CreateImportClusterRequest{
			Spec: client.CreateResourceSpec{
				Stacks: []client.Stack{
					{
						Name:   "apps",
						Addons: []client.Addon{addonWithParents("cert-manager", client.Parent{Name: "x", Kind: client.AnkraResourceKind("stack")})},
					},
				},
			},
		}
		err := validateResourceGraph(request)
		if err == nil {
			t.Fatal("expected error for invalid parent kind")
		}
		if !strings.Contains(err.Error(), "invalid kind") {
			t.Errorf("expected invalid-kind error, got: %v", err)
		}
	})

	t.Run("dependency cycle", func(t *testing.T) {
		request := client.CreateImportClusterRequest{
			Spec: client.CreateResourceSpec{
				Stacks: []client.Stack{
					{
						Name: "apps",
						Addons: []client.Addon{
							addonWithParents("a", addonParent("b")),
							addonWithParents("b", addonParent("a")),
						},
					},
				},
			},
		}
		err := validateResourceGraph(request)
		if err == nil {
			t.Fatal("expected error for dependency cycle")
		}
		if !strings.Contains(err.Error(), "cycle") {
			t.Errorf("expected cycle error, got: %v", err)
		}
	})

	t.Run("self dependency is a cycle", func(t *testing.T) {
		request := client.CreateImportClusterRequest{
			Spec: client.CreateResourceSpec{
				Stacks: []client.Stack{
					{
						Name:   "apps",
						Addons: []client.Addon{addonWithParents("a", addonParent("a"))},
					},
				},
			},
		}
		if err := validateResourceGraph(request); err == nil {
			t.Fatal("expected error for self-referential dependency")
		}
	})

	t.Run("duplicate resource name across stacks is rejected", func(t *testing.T) {
		request := client.CreateImportClusterRequest{
			Spec: client.CreateResourceSpec{
				Stacks: []client.Stack{
					{
						Name:      "base",
						Manifests: []client.Manifest{manifestWithParents("namespace")},
					},
					{
						Name:      "apps",
						Manifests: []client.Manifest{manifestWithParents("namespace")},
					},
				},
			},
		}
		err := validateResourceGraph(request)
		if err == nil {
			t.Fatal("expected error for duplicate resource name")
		}
		if !strings.Contains(err.Error(), "more than once") {
			t.Errorf("expected duplicate-name error, got: %v", err)
		}
	})

	t.Run("same name different kind is allowed", func(t *testing.T) {
		request := client.CreateImportClusterRequest{
			Spec: client.CreateResourceSpec{
				Stacks: []client.Stack{
					{
						Name:      "base",
						Manifests: []client.Manifest{manifestWithParents("shared")},
						Addons:    []client.Addon{addonWithParents("shared")},
					},
				},
			},
		}
		if err := validateResourceGraph(request); err != nil {
			t.Errorf("expected manifest and addon to share a name, got error: %v", err)
		}
	})

	t.Run("no parents is valid", func(t *testing.T) {
		request := client.CreateImportClusterRequest{
			Spec: client.CreateResourceSpec{
				Stacks: []client.Stack{
					{
						Name:      "base",
						Manifests: []client.Manifest{manifestWithParents("namespace")},
						Addons:    []client.Addon{addonWithParents("cert-manager")},
					},
				},
			},
		}
		if err := validateResourceGraph(request); err != nil {
			t.Errorf("expected valid graph, got error: %v", err)
		}
	})
}
