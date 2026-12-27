package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

// filePermissions reads the permission bits of path, failing the test when
// it cannot be read.
func filePermissions(t *testing.T, path string) os.FileMode {
	t.Helper()
	information, statError := os.Stat(path)
	if statError != nil {
		t.Fatalf("stat %s: %v", path, statError)
	}
	return information.Mode().Perm()
}

func TestAppendPrivateFileCreatesAFileAndDirectoryForTheOwnerAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "nested", "run.log")

	if appendError := appendPrivateFile(path, []byte("first\n")); appendError != nil {
		t.Fatalf("append failed: %v", appendError)
	}
	if appendError := appendPrivateFile(path, []byte("second\n")); appendError != nil {
		t.Fatalf("second append failed: %v", appendError)
	}

	content, readError := os.ReadFile(path)
	if readError != nil || string(content) != "first\nsecond\n" {
		t.Fatalf("content = %q (%v), want both lines in order", content, readError)
	}
	if mode := filePermissions(t, path); mode != privateFileMode {
		t.Fatalf("file mode = %v, want %v", mode, privateFileMode)
	}
	for _, directory := range []string{filepath.Dir(path), filepath.Dir(filepath.Dir(path))} {
		if mode := filePermissions(t, directory); mode != privateDirectoryMode {
			t.Fatalf("directory %s mode = %v, want %v", directory, mode, privateDirectoryMode)
		}
	}
}

func TestAppendPrivateFileNarrowsAFileThatIsAlreadyThere(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "shared")
	if makeError := os.Mkdir(directory, 0o755); makeError != nil {
		t.Fatal(makeError)
	}
	if modeError := os.Chmod(directory, 0o755); modeError != nil {
		t.Fatal(modeError)
	}
	path := filepath.Join(directory, "run.log")
	if writeError := os.WriteFile(path, []byte("old\n"), 0o644); writeError != nil {
		t.Fatal(writeError)
	}
	if modeError := os.Chmod(path, 0o644); modeError != nil {
		t.Fatal(modeError)
	}

	if appendError := appendPrivateFile(path, []byte("new\n")); appendError != nil {
		t.Fatalf("append failed: %v", appendError)
	}

	content, readError := os.ReadFile(path)
	if readError != nil || string(content) != "old\nnew\n" {
		t.Fatalf("content = %q (%v), want the old line kept and the new one after it", content, readError)
	}
	if mode := filePermissions(t, path); mode != privateFileMode {
		t.Fatalf("file mode = %v, want it narrowed to %v", mode, privateFileMode)
	}
	if mode := filePermissions(t, directory); mode != 0o755 {
		t.Fatalf("directory mode = %v, want a directory that was already there left as it was", mode)
	}
}

func TestAppendPrivateFileReportsAPathItCannotWrite(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if writeError := os.WriteFile(blocker, []byte("x"), 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	if appendError := appendPrivateFile(filepath.Join(blocker, "run.log"), []byte("line\n")); appendError == nil {
		t.Fatal("append under a file succeeded, want an error")
	}
}
