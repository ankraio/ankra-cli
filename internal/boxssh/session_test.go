package boxssh

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// The session and broken pipe invariants also run on minimal images with
// no passwd entry. Native OpenSSH exits before reading its arguments there.
func requireOpenSSH(t *testing.T, tool string) {
	t.Helper()
	if _, err := exec.LookPath(tool); err != nil {
		t.Skipf("%s is unavailable", tool)
	}
	if uid := os.Getuid(); uid >= 0 {
		var missing user.UnknownUserIdError
		if _, err := user.LookupId(strconv.Itoa(uid)); errors.As(err, &missing) {
			t.Skipf("OpenSSH requires a local account for uid %d", uid)
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func fixturePair(key string) error {
	if err := os.WriteFile(key, []byte("fixture"), 0600); err != nil {
		return err
	}
	return os.WriteFile(key+".pub", []byte("ssh-ed25519 "+uuid.NewString()+"\n"), 0600)
}

func TestBoxSSHKeyLifetimeAndPin(t *testing.T) {
	t.Run("session", func(t *testing.T) {
		checkSession(t, func(target Target) (string, func() error, error) { return target.start(fixturePair) })
	})
	t.Run("OpenSSH", func(t *testing.T) {
		requireOpenSSH(t, "ssh-keygen")
		checkSession(t, func(target Target) (string, func() error, error) { return target.Start(t.Context()) })
	})
}

func checkSession(t *testing.T, start func(Target) (string, func() error, error)) {
	t.Helper()
	home := t.TempDir()
	target, err := New(home, "https://platform.example", uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	key, cleanup, err := start(target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
	}()
	key2, cleanup2, err := start(target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cleanup2(); err != nil {
			t.Error(err)
		}
	}()
	if key == key2 || !strings.HasPrefix(key, "ssh-ed25519 ") || len(strings.Fields(key)) != 2 {
		t.Fatal("expected unique canonical session keys")
	}
	if err := target.Pin(key); err != nil {
		t.Fatal(err)
	}
	if err := target.Pin(key); err != nil {
		t.Fatal(err)
	}
	if err := target.Pin(key2); err == nil {
		t.Fatal("changed the original host pin")
	}
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target.dir, "0", "session")); !errors.Is(err, os.ErrNotExist) {
		t.Error("private key survived")
	}
	if _, err := os.Stat(filepath.Join(target.dir, "1", "session")); err != nil {
		t.Error("second client lost its key")
	}
	_, cleanup3, err := start(target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cleanup3(); err != nil {
			t.Error(err)
		}
	}()
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target.dir, "0", "session")); err != nil {
		t.Error("repeated cleanup deleted a later session's key")
	}
	if err := cleanup3(); err != nil {
		t.Fatal(err)
	}
	if err := cleanup2(); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(target.dir)
	if err != nil || len(files) != 1 || files[0].Name() != "known_hosts" {
		t.Fatal("leftover session files")
	}
}

func TestBoxSSHConfigIsBoundToOneTarget(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "ssh home")
	id, org, project := uuid.New(), uuid.NewString(), uuid.NewString()
	target, err := New(home, "https://platform.example", id)
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(home, "ankra")
	entry, err := target.Config(binary, "demo", org, project)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"Host ankra-box-demo\n", "User box\n", "StrictHostKeyChecking yes", "IdentityAgent none", "IdentitiesOnly yes", "ServerAliveInterval 20",
		"box ssh-proxy " + id.String() + " " + target.pin + " --org " + org + " --project " + project} {
		if !strings.Contains(entry, part) {
			t.Errorf("missing %q", part)
		}
	}
	if strings.Contains(entry, "token") || strings.Contains(entry, "https:") {
		t.Error("unexpected proxy arguments")
	}
	other, err := New(home, "https://different.example", id)
	if err != nil || other.Matches(target.pin) {
		t.Error("pin crosses installations")
	}
	for _, bad := range []string{"a\nHost *", "b%h", "a$HOME", "test\"", "bad;command"} {
		if _, err := target.Config(binary, bad, org, project); err == nil {
			t.Error("bad name")
		}
		if _, err := target.Config(binary+bad, "demo", org, project); err == nil {
			t.Error("bad executable path")
		}
		if _, err := target.Config(binary, "demo", bad, project); err == nil {
			t.Error("bad scope")
		}
	}
	t.Run("OpenSSH", func(t *testing.T) {
		requireOpenSSH(t, "ssh")
		path := filepath.Join(dir, "config")
		if err := os.WriteFile(path, []byte(entry), 0600); err != nil {
			t.Fatal(err)
		}
		config, err := exec.CommandContext(t.Context(), "ssh", "-G", "-F", path, "ankra-box-demo").CombinedOutput()
		if err != nil || !bytes.Contains(config, []byte("user box\n")) || !bytes.Contains(config, []byte("hostkeyalias "+target.pin)) {
			t.Fatalf("OpenSSH did not accept the generated entry %s %v", config, err)
		}
	})
}
