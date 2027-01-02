package client

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
)

func syntheticSSHKey(fill byte) string {
	wire := append([]byte("\x00\x00\x00\x0bssh-ed25519\x00\x00\x00\x20"), bytes.Repeat([]byte{fill}, 32)...)
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString(wire)
}

type stalledSSHPipe struct {
	blocked chan struct{}
	release chan struct{}
}

func TestBoxSSHRefusesUnsafePathBeforeUpgrade(t *testing.T) {
	server, hits := newCountingServer(t, nil)
	c := New(testToken, server.URL+"/..")
	_, err := c.dialBoxSSH(t.Context(), uuid.New(), syntheticSSHKey(1), &http.Transport{})
	var refusal *UnsafeRequestPathError
	if !errors.As(err, &refusal) || hits.Load() != 0 {
		t.Fatalf("Box SSH path guard: got %v, %d requests", err, hits.Load())
	}
}

func (pipe stalledSSHPipe) Write(p []byte) (int, error) {
	close(pipe.blocked)
	<-pipe.release
	return len(p), nil
}

func TestBoxSSHStalledClientCancellation(t *testing.T) {
	readFailure := errors.New("input closed unexpectedly")
	if err := new(BoxSSH).upload(t.Context(), iotest.ErrReader(readFailure)); !errors.Is(err, readFailure) {
		t.Fatal("lost input error")
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Ankra-Box-SSH-Host-Key", syntheticSSHKey(2))
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.CloseNow() }()
		if err := conn.Write(r.Context(), websocket.MessageBinary, []byte{1}); err != nil {
			t.Error(err)
		}
		_, _, _ = conn.Read(r.Context())
	}))
	defer server.Close()
	c := New("synthetic", server.URL)
	stream, err := c.dialBoxSSH(t.Context(), uuid.New(), syntheticSSHKey(1), server.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	reader, writer := io.Pipe()
	defer func() { _ = reader.Close() }()
	defer func() { _ = writer.Close() }()
	stalled := stalledSSHPipe{make(chan struct{}), make(chan struct{})}
	defer close(stalled.release)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- stream.Relay(ctx, reader, stalled) }()
	select {
	case <-stalled.blocked:
		cancel()
	case <-time.After(5 * time.Second):
		t.Fatal("writer never started")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cleanup blocked on the local client")
	}
}

func TestBoxSSHBoundedBinarySession(t *testing.T) {
	id, org, project := uuid.New(), uuid.NewString(), uuid.NewString()
	key, host := syntheticSSHKey(1), syntheticSSHKey(2)
	input := bytes.Repeat([]byte{0, 255}, 32769)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Proto != "HTTP/1.1" || r.URL.RequestURI() != boxesPath+"/"+id.String()+"/ssh" || r.Header.Get("Authorization") != "Bearer synthetic" ||
			r.Header.Get("Origin") != "" || r.Header.Get(orgOverrideHeader) != org || r.Header.Get(projectOverrideHeader) != project || r.Header.Get("X-Ankra-Box-SSH-Key") != key {
			t.Error("unexpected upgrade request")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("X-Ankra-Box-SSH-Host-Key", host)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.CloseNow() }()
		conn.SetReadLimit(64 << 10)
		var all []byte
		for len(all) < len(input) {
			kind, frame, err := conn.Read(r.Context())
			if err != nil || kind != websocket.MessageBinary || len(frame) == 0 || len(frame) > 64<<10 {
				t.Errorf("bad frame: %v", err)
				return
			}
			all = append(all, frame...)
		}
		if !bytes.Equal(all, input) {
			t.Error("wrong input")
		}
		if err := conn.Write(r.Context(), websocket.MessageBinary, []byte{0, 255}); err != nil {
			t.Error(err)
		}
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	c := New("synthetic", server.URL)
	c.SetOrganisationOverride(org)
	c.SetProjectOverride(project)
	ssh, err := c.dialBoxSSH(ctx, id, key, server.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ssh.Close() }()
	if ssh.HostKey != host {
		t.Fatal("missing host pin")
	}
	reader, writer := io.Pipe()
	defer func() { _ = reader.Close() }()
	defer func() { _ = writer.Close() }()
	go func() { _, _ = writer.Write(input) }()
	var out bytes.Buffer
	if err := ssh.Relay(ctx, reader, &out); err != nil || !bytes.Equal(out.Bytes(), []byte{0, 255}) {
		t.Fatalf("output %x: %v", out.Bytes(), err)
	}
}

func TestBoxSSHRefusesRedirectOrMissingPin(t *testing.T) {
	key, host := syntheticSSHKey(1), syntheticSSHKey(2)
	for _, mode := range []string{"redirect", "503", "same", "missing", "invalid", "multiple"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				const pin = "X-Ankra-Box-SSH-Host-Key"
				switch mode {
				case "redirect":
					http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
					return
				case "503":
					w.WriteHeader(503)
					_, _ = fmt.Fprint(w, "private error body")
					return
				case "same":
					w.Header().Set(pin, key)
				case "invalid":
					w.Header().Set(pin, host+" extra")
				case "multiple":
					w.Header().Add(pin, host)
					w.Header().Add(pin, host)
				}
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				_ = conn.CloseNow()
			}))
			defer server.Close()
			c := New("synthetic", server.URL)
			_, err := c.dialBoxSSH(t.Context(), uuid.New(), key, server.Client().Transport)
			if err == nil || calls.Load() != 1 || strings.Contains(err.Error(), "private error body") {
				t.Fatalf("unexpected result %v, %d calls", err, calls.Load())
			}
		})
	}
	c := New("synthetic", "http://example.invalid")
	if _, err := c.OpenBoxSSH(t.Context(), uuid.New(), key); err == nil {
		t.Error("insecure transport")
	}
	for _, bad := range []string{key + " comment", key + "\n", strings.Replace(key, "ed25519", "rsa", 1), "ssh-ed25519 " + strings.Repeat("A", 68)} {
		if boxSSHKey(bad) {
			t.Error("accepted a noncanonical public key")
		}
	}
}
