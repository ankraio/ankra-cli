package client

import (
	"encoding/json"
	"strings"
	"testing"
)

// The structured output is this struct encoded again, so a figure it does not
// declare is lost on the way to -o json.
func TestBackupVaultContentsKeepsHiddenUsage(t *testing.T) {
	const hidden = `"hidden_usage":{"versioning":"enabled","noncurrent_version_count":2,"noncurrent_bytes":15,` +
		`"noncurrent_complete":false,"incomplete_uploads":[{"key":"base/data.tar.gz","upload_id":"2~x",` +
		`"initiated_at":"2026-12-09T21:00:00Z","part_count":3,"total_bytes":35,"size_complete":true}],` +
		`"incomplete_uploads_complete":true}`
	var contents BackupVaultContents
	if decodeError := json.Unmarshal([]byte("{"+hidden+"}"), &contents); decodeError != nil {
		t.Fatal(decodeError)
	}
	encoded, encodeError := json.Marshal(contents)
	if encodeError != nil {
		t.Fatal(encodeError)
	}
	if !strings.Contains(string(encoded), hidden) {
		t.Fatalf("hidden usage changed on the way through: %s", encoded)
	}

	encoded, encodeError = json.Marshal(BackupVaultContents{})
	if encodeError != nil {
		t.Fatal(encodeError)
	}
	if strings.Contains(string(encoded), "hidden_usage") {
		t.Fatalf("a platform that reports no hidden usage reads as one that found none: %s", encoded)
	}
}
