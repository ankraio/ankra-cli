package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ankra/internal/client"
)

// importRecordingMock records whether the import reached the platform.
type importRecordingMock struct {
	imported bool
}

func (m *importRecordingMock) ImportStackProfile(request client.ImportStackProfileRequest) (*client.CreateStackProfileResult, error) {
	m.imported = true
	return &client.CreateStackProfileResult{}, nil
}

const multipleStacksDocument = `apiVersion: v1
kind: ImportCluster
metadata:
  name: datum
spec:
  stacks:
  - name: websites
  - name: cms
`

func TestStackProfilesImportRefusesSeveralStacksNamingEach(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesImportCmd)
	mock := &importRecordingMock{}
	setMockClient(t, mock)
	documentPath := filepath.Join(t.TempDir(), "datum.yaml")
	if writeError := os.WriteFile(documentPath, []byte(multipleStacksDocument), 0o600); writeError != nil {
		t.Fatal(writeError)
	}

	_, err := executeCommand("stack-profiles", "import", documentPath)
	if err == nil {
		t.Fatal("expected a multi-stack document to be refused")
	}
	if exitCodeFor(err) != exitUsage {
		t.Errorf("exit code = %d, want %d", exitCodeFor(err), exitUsage)
	}
	for _, expected := range []string{"2 stacks", `"websites"`, `"cms"`, "exactly one stack"} {
		if !strings.Contains(err.Error(), expected) {
			t.Errorf("error %q must mention %s", err.Error(), expected)
		}
	}
	if mock.imported {
		t.Error("a refused document must not reach the platform")
	}
}

func TestRefuseMultipleStackImportAcceptsOneStackAndLeavesUnparsableToThePlatform(t *testing.T) {
	single := "spec:\n  stacks:\n  - name: websites\n"
	if refusal := refuseMultipleStackImport([]byte(single)); refusal != nil {
		t.Fatalf("a single-stack document must pass, got %v", refusal)
	}
	if refusal := refuseMultipleStackImport([]byte("spec: [unterminated")); refusal != nil {
		t.Fatalf("an unparsable document is the platform's to answer, got %v", refusal)
	}
}
