package client

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
)

// Each BoxSSH connection carries one native SSH session. No key or frame
// can be replayed on another connection.
type BoxSSH struct {
	HostKey string
	conn    *websocket.Conn
}

// Only the canonical SSH wire encoding of one Ed25519 public key. Reject
// comments, options, extra headers, alternate encodings and trailing bytes.
func boxSSHKey(key string) bool {
	const prefix = "ssh-ed25519 "
	if !strings.HasPrefix(key, prefix) || len(key) != len(prefix)+68 {
		return false
	}
	wire, err := base64.StdEncoding.Strict().DecodeString(key[len(prefix):])
	return err == nil && len(wire) == 51 &&
		bytes.HasPrefix(wire, []byte("\x00\x00\x00\x0bssh-ed25519\x00\x00\x00\x20"))
}

func (c *Client) OpenBoxSSH(ctx context.Context, id uuid.UUID, publicKey string) (*BoxSSH, error) {
	if id == uuid.Nil || !boxSSHKey(publicKey) {
		return nil, errors.New("expected a box ID and an Ed25519 session public key")
	}
	if !strings.HasPrefix(c.BaseURL, "https://") {
		return nil, errors.New("Box SSH requires HTTPS")
	}
	// The usual shared GET transport retries transient failures. An upgrade
	// can already have woken the Box and admitted this particular key.
	return c.dialBoxSSH(ctx, id, publicKey, &http.Transport{TLSHandshakeTimeout: 10 * time.Second})
}

func (c *Client) dialBoxSSH(ctx context.Context, id uuid.UUID, publicKey string, transport http.RoundTripper) (*BoxSSH, error) {
	scoped := &scopeOverrideTransport{
		base:  transport,
		orgID: &c.orgOverride, projectID: &c.projectOverride, baseURL: &c.BaseURL,
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+c.Token)
	headers.Set("X-Ankra-Box-SSH-Key", publicKey)
	conn, response, err := dialTerminal(ctx, c.BaseURL+boxesPath+"/"+id.String()+"/ssh", headers,
		&requestPathGuardTransport{base: scoped}, func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse })
	if err != nil {
		if response != nil {
			if response.StatusCode == http.StatusUnauthorized {
				return nil, ErrUnauthorized
			}
			return nil, &UnexpectedResponseError{StatusCode: response.StatusCode, message: fmt.Sprintf("the Box SSH connection was refused with HTTP %d", response.StatusCode)}
		}
		return nil, fmt.Errorf("opening Box SSH: %w", err)
	}
	keys := response.Header.Values("X-Ankra-Box-SSH-Host-Key")
	if len(keys) != 1 || !boxSSHKey(keys[0]) || keys[0] == publicKey {
		_ = conn.CloseNow()
		return nil, errors.New("the platform did not confirm the SSH host key")
	}
	conn.SetReadLimit(32 << 10)
	return &BoxSSH{HostKey: keys[0], conn: conn}, nil
}

func (s *BoxSSH) Close() error { return s.conn.CloseNow() }

// Relay owns both pipes of the dedicated OpenSSH proxy process. Either
// pipe can block even after a hangup. The caller must be free to close the
// socket, delete the private key and exit without joining a blocked pipe.
func (s *BoxSSH) Relay(ctx context.Context, input io.Reader, output io.Writer) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	done := make(chan error, 2)
	go func() { done <- s.upload(ctx, input) }()
	go func() { done <- s.download(ctx, output, cancel) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (s *BoxSSH) upload(ctx context.Context, input io.Reader) error {
	b := make([]byte, 64<<10)
	for ctx.Err() == nil {
		n, err := input.Read(b)
		if n > 0 && ctx.Err() == nil {
			writeCtx, end := context.WithTimeout(ctx, 10*time.Second)
			writeErr := s.conn.Write(writeCtx, websocket.MessageBinary, b[:n])
			end()
			if writeErr != nil {
				return errors.New("writing to the Box SSH connection failed")
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return context.Cause(ctx)
}

func (s *BoxSSH) download(ctx context.Context, output io.Writer, cancel context.CancelCauseFunc) error {
	for {
		kind, data, err := s.conn.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return context.Cause(ctx)
			}
			if websocket.CloseStatus(err) == websocket.StatusNormalClosure {
				return nil
			}
			return errors.New("the Box SSH connection closed")
		}
		if kind != websocket.MessageBinary || len(data) == 0 {
			return errors.New("invalid data on the Box SSH connection")
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		stalled := time.AfterFunc(10*time.Second, func() {
			cancel(errors.New("local SSH client stopped reading"))
		})
		n, err := output.Write(data)
		stalled.Stop()
		if err != nil {
			return err
		}
		if n != len(data) {
			return io.ErrShortWrite
		}
	}
}
