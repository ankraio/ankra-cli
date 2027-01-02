//go:build !windows

package boxssh

import (
	"os"
	"os/exec"
	"testing"

	"github.com/google/uuid"
)

func TestBoxSSHBrokenPipeCleansSession(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("OpenSSH is unavailable")
	}
	home := os.Getenv("ANKRA_TEST_BOX_SSH_PIPE_HOME")
	worker := home != ""
	if !worker {
		home = t.TempDir()
	}
	target, err := New(home, "https://platform.example", uuid.MustParse("33ed1a9e-88fc-4ed8-b5be-c7c248e05a01"))
	if err != nil {
		t.Fatal(err)
	}
	if worker {
		ctx, stop := ProxyContext(t.Context())
		defer stop()
		_, cleanup, err := target.Start(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := cleanup(); err != nil {
				t.Error(err)
			}
		}()
		if _, err := os.Stdout.Write([]byte("connection closed")); err == nil {
			t.Fatal("expected broken pipe")
		}
		// Avoid the test runner writing PASS to the same closed pipe.
		os.Stdout = os.Stderr
		return
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Close() }()
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	helper := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestBoxSSHBrokenPipeCleansSession$")
	helper.Env = append(os.Environ(), "ANKRA_TEST_BOX_SSH_PIPE_HOME="+home)
	helper.Stdout = writer
	helper.Stderr = os.Stderr
	if err := helper.Run(); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(target.dir)
	if err != nil || len(files) != 0 {
		t.Fatalf("session files after disconnect: %d (%v)", len(files), err)
	}
}
