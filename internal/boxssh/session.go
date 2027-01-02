// Package boxssh owns the OpenSSH configuration and per-connection files.
// The API token and the user's personal keys are never in these files.
package boxssh

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"

	"github.com/google/uuid"
)

// Reserve separate identities for concurrent clients such as editors. Each
// connection admits only its own public key. Keep below sshd's six attempts.
const slots = 4

// ProxyContext is installed only in the short-lived OpenSSH helper. A
// broken stdout pipe otherwise terminates the process before key cleanup.
func ProxyContext(parent context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGPIPE)
}

type Target struct {
	id  uuid.UUID
	dir string
	pin string
}

func New(home, base string, id uuid.UUID) (Target, error) {
	if !filepath.IsAbs(home) || base == "" || id == uuid.Nil {
		return Target{}, errors.New("invalid Box SSH destination")
	}
	// Keep identical UUIDs on separate installations apart. Explicit and
	// implicit selection of the same organisation must check the same pin.
	pin := fmt.Sprintf("ankra-box-%x", sha256.Sum256([]byte(base+"/"+id.String())))
	return Target{id: id, dir: filepath.Join(home, ".ankra", "box-ssh", pin), pin: pin}, nil
}

var (
	namePattern = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,37}[a-z0-9])?$")
	pathPattern = regexp.MustCompile("^[a-zA-Z0-9._:/ +@-]+$")
)

// Config uses the immutable Box ID, never a later occupant of this name.
// The proxy command contains only an absolute executable and validated IDs.
func (t Target) Config(executable, name, org, project string) (string, error) {
	if !namePattern.MatchString(name) || !filepath.IsAbs(executable) ||
		!pathPattern.MatchString(filepath.ToSlash(executable)) || !pathPattern.MatchString(filepath.ToSlash(t.dir)) {
		return "", errors.New("unsupported characters in the OpenSSH entry or local path")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Host ankra-box-%s\n  HostName %s.invalid\n  User box\n", name, t.pin)
	fmt.Fprintf(&b, "  ProxyCommand \"%s\" box ssh-proxy %s %s", filepath.ToSlash(executable), t.id, t.pin)
	for _, scope := range []struct{ flag, value string }{{"org", org}, {"project", project}} {
		if scope.value == "" {
			continue
		}
		id, err := uuid.Parse(scope.value)
		if err != nil || id == uuid.Nil || id.String() != scope.value {
			return "", errors.New("expected an organisation or project ID")
		}
		fmt.Fprintf(&b, " --%s %s", scope.flag, id)
	}
	fmt.Fprintf(&b, "\n  HostKeyAlias %s\n  UserKnownHostsFile \"%s/known_hosts\"\n", t.pin, filepath.ToSlash(t.dir))
	b.WriteString(`  StrictHostKeyChecking yes
  GlobalKnownHostsFile none
  UpdateHostKeys no
  HostKeyAlgorithms ssh-ed25519
  VerifyHostKeyDNS no
  CheckHostIP no
  IdentityAgent none
  IdentitiesOnly yes
  ForwardAgent no
  AddKeysToAgent no
  PreferredAuthentications publickey
  BatchMode yes
  ControlMaster no
  ControlPath none
  ServerAliveInterval 20
  ServerAliveCountMax 3
`)
	for i := range slots {
		fmt.Fprintf(&b, "  IdentityFile \"%s/%d/session\"\n", filepath.ToSlash(t.dir), i)
	}
	return b.String(), nil
}

func (t Target) Matches(pin string) bool { return t.pin == pin }

func (t Target) prepare() error {
	parent := filepath.Dir(t.dir)
	for _, p := range []string{filepath.Dir(parent), parent, t.dir} {
		if err := os.Mkdir(p, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm()&0022 != 0 {
			return errors.New("the local Box SSH directory must be protected from other users")
		}
	}
	return nil
}

// Start generates a key in a newly reserved directory. Never replace
// another proxy's key, including when several editor connections race.
func (t Target) Start(ctx context.Context) (string, func() error, error) {
	return t.start(func(key string) error {
		return exec.CommandContext(ctx, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "", "-f", key).Run()
	})
}

func (t Target) start(generate func(string) error) (string, func() error, error) {
	if err := t.prepare(); err != nil {
		return "", nil, err
	}
	for i := range slots {
		p := filepath.Join(t.dir, fmt.Sprint(i))
		if err := os.Mkdir(p, 0700); errors.Is(err, os.ErrExist) {
			continue
		} else if err != nil {
			return "", nil, err
		}
		cleanup := sync.OnceValue(func() error { return os.RemoveAll(p) })
		key := filepath.Join(p, "session")
		if err := generate(key); err != nil {
			return "", nil, errors.Join(fmt.Errorf("creating a temporary OpenSSH key: %w", err), cleanup())
		}
		public, err := os.ReadFile(key + ".pub")
		if err != nil {
			return "", nil, errors.Join(err, cleanup())
		}
		return strings.TrimSpace(string(public)), cleanup, nil
	}
	return "", nil, errors.New("all four Box SSH connection slots are occupied")
}

// Pin installs a complete, verified public host key without overwriting a
// previous one. Concurrent first connections must agree, even on a restart.
func (t Target) Pin(public string) (result error) {
	if strings.ContainsAny(public, "\r\n") || !strings.HasPrefix(public, "ssh-ed25519 ") {
		return errors.New("invalid SSH host key")
	}
	path := filepath.Join(t.dir, "known_hosts")
	expected := []byte(t.pin + " " + public + "\n")
	f, err := os.CreateTemp(t.dir, ".host-*")
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, os.Remove(f.Name())) }()
	_, writeErr := f.Write(expected)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	if err := os.Link(f.Name(), path); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	pinned, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(pinned, expected) {
		return errors.New("the Box SSH host key has changed. Verify the change before reconnecting")
	}
	return nil
}
