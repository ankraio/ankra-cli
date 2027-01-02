package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"ankra/internal/client"

	"github.com/google/uuid"
)

func TestBoxExecReconnectAndRemoteStatus(t *testing.T) {
	for _, state := range []string{"running", "starting", "delivery_unknown"} {
		t.Run(state, func(t *testing.T) {
			var launches, reads, controls atomic.Int32
			eof := make(chan struct{})
			var ready atomic.Bool
			path := boxTestRoot + boxTestPath + "/exec"
			run := uuid.NewString()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.RequestURI() {
				case "GET " + boxTestRoot + "?name=demo":
					_, _ = io.WriteString(w, boxTestList)
				case "POST " + path:
					var command client.BoxCommand
					if json.NewDecoder(r.Body).Decode(&command) != nil || strings.Join(command.Argv, "/") != "make/test/--flag/two words/" || command.WorkingDirectory != "/work " {
						t.Errorf("changed command: %+v", command)
					}
					launches.Add(1)
					if state == "delivery_unknown" {
						w.WriteHeader(503)
						_, _ = fmt.Fprintf(w, `{"reason":"delivery_unknown","run_id":%q}`, run)
						return
					}
					w.WriteHeader(202)
					_, _ = fmt.Fprintf(w, `{"id":%q,"state":%q}`, run, state)
				case "POST " + path + "/" + run + "/control":
					var control client.BoxCommandControl
					if !ready.Load() || json.NewDecoder(r.Body).Decode(&control) != nil || !control.EOF || control.Signal != "" || len(control.Input) > 0 {
						t.Error("expected EOF after first successful attachment")
					}
					if controls.Add(1) == 1 {
						close(eof)
					}
					w.WriteHeader(204)
				case "GET " + path + "/" + run + "/stream":
					if state == "delivery_unknown" && !ready.Swap(true) {
						w.WriteHeader(404)
						return
					}
					ready.Store(true)
					w.Header().Set("Content-Type", "text/event-stream")
					var expected string
					switch reads.Add(1) {
					case 1:
						expected = "0:0"
						w.(http.Flusher).Flush()
						select {
						case <-eof:
						case <-time.After(5 * time.Second):
							t.Error("command blocked waiting for EOF")
						}
						_, _ = fmt.Fprint(w, "event: stdout\nid: 3:0\ndata: {\"data\":\"YWJj\"}\n\nevent: stderr\nid: 3:2\ndata: {\"data\":\"AAE=\"}\n")
					case 2:
						expected = "3:0"
						_, _ = fmt.Fprint(w, "event: stderr\nid: 3:2\ndata: {\"data\":\"AAE=\"}\n\nevent: reconnect\ndata: {\"stdout_offset\":999,\"stderr_offset\":7}\n\n")
					case 3:
						expected = "3:2"
						_, _ = fmt.Fprint(w, "event: exit\ndata: {\"code\":47,\"started\":true,\"state\":\"finished\"}\n\n")
					default:
						t.Error("reconnected after exit")
						w.WriteHeader(400)
					}
					if got := r.Header.Get("Last-Event-ID"); got != expected {
						t.Errorf("resumed at %s instead of %s", got, expected)
					}
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.RequestURI)
					w.WriteHeader(400)
				}
			}))
			defer server.Close()
			t.Setenv("HOME", t.TempDir())
			t.Setenv("ANKRA_ORG", "")
			t.Setenv("ANKRA_PROJECT", "")
			setMockClient(t, client.New("synthetic", server.URL))
			resetBoxFlags(boxCmd)
			var stdout, stderr bytes.Buffer
			rootCmd.SetOut(&stdout)
			rootCmd.SetErr(&stderr)
			rootCmd.SetArgs([]string{"box", "exec", "demo", "--workdir", "/work ", "--", "make", "test", "--flag", "two words", ""})
			defer func() { rootCmd.SetOut(nil); rootCmd.SetErr(nil); rootCmd.SetArgs(nil); resetBoxFlags(boxCmd) }()
			cmd, err := rootCmd.ExecuteC()
			defer func() { cmd.SilenceErrors = false }()
			if exitCodeFor(err) != 47 || stdout.String() != "abc" || stderr.String() != "\x00\x01" || launches.Load() != 1 || reads.Load() != 3 || controls.Load() != 1 {
				t.Fatalf("got %v, %d, %q, %q, launches %d streams %d", err, exitCodeFor(err), stdout.String(), stderr.String(), launches.Load(), reads.Load())
			}
		})
	}
}

func TestBoxExecRequiresDelimiter(t *testing.T) {
	runBoxCommand(t, "exec demo echo", "", exitUsage)
}

type boxCommandFixture struct {
	read func(context.Context, func(client.WorkspaceRunEvent) error) error
	send func(client.BoxCommandControl) error
}

func (f boxCommandFixture) StreamBoxCommand(ctx context.Context, _, _ uuid.UUID, _ client.WorkspaceRunOffsets, attached func(), consume func(client.WorkspaceRunEvent) error) error {
	attached()
	return f.read(ctx, consume)
}
func (f boxCommandFixture) ControlBoxCommand(_ context.Context, _, _ uuid.UUID, control client.BoxCommandControl) error {
	return f.send(control)
}

func TestBoxExecCtrlCForwardsOnceAndWaitsForExit(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	signalled := make(chan struct{})
	interrupts := make(chan os.Signal, 1)
	fixture := boxCommandFixture{
		read: func(ctx context.Context, consume func(client.WorkspaceRunEvent) error) error {
			interrupts <- os.Interrupt
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-signalled:
				return consume(client.WorkspaceRunEvent{Type: "exit", ExitCode: 130, Started: true})
			}
		},
		send: func(control client.BoxCommandControl) error {
			if control.EOF {
				return nil
			}
			if control.Signal != "INT" || control.EOF || len(control.Input) > 0 {
				t.Error("wrong interrupt")
			}
			close(signalled)
			return nil
		},
	}
	code, err := (boxSession{api: adaptMockClient(fixture)}).follow(ctx, nil, interrupts)
	if err != nil || code != 130 {
		t.Fatalf("exit %d, %v", code, err)
	}
}

func TestBoxExecExitRacingClosedInput(t *testing.T) {
	for _, input := range []io.Reader{nil, strings.NewReader("a")} {
		closed := make(chan struct{})
		fixture := boxCommandFixture{
			read: func(ctx context.Context, consume func(client.WorkspaceRunEvent) error) error {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-closed:
					time.Sleep(25 * time.Millisecond)
					return consume(client.WorkspaceRunEvent{Type: "exit", ExitCode: 23, Started: true})
				}
			},
			send: func(control client.BoxCommandControl) error {
				if (input == nil) != control.EOF {
					t.Error("expected EOF only when no stdin")
				}
				close(closed)
				return errors.New("already closed")
			},
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		code, err := (boxSession{api: adaptMockClient(fixture)}).follow(ctx, input, nil)
		cancel()
		if err != nil || code != 23 {
			t.Errorf("lost remote status: %d %v", code, err)
		}
	}
}

func TestBoxExecRejectsInvalidCursorBeforeWriting(t *testing.T) {
	var out bytes.Buffer
	fixture := boxCommandFixture{
		read: func(_ context.Context, consume func(client.WorkspaceRunEvent) error) error {
			if err := consume(client.WorkspaceRunEvent{Type: "stdout", ID: "1:0", Data: []byte("a")}); err != nil {
				return err
			}
			return consume(client.WorkspaceRunEvent{Type: "stdout", ID: "invalid", Data: []byte("b")})
		},
		send: func(client.BoxCommandControl) error { return nil },
	}
	_, err := (boxSession{api: adaptMockClient(fixture), stdout: &out}).follow(t.Context(), nil, nil)
	if err == nil || !strings.Contains(err.Error(), "cursor") || out.String() != "a" {
		t.Fatalf("invalid cursor: %q, %v", out.String(), err)
	}
}

func TestBoxExecForwardsInputWithoutReplayAndWaitsForExit(t *testing.T) {
	synctest.Test(t, testBoxExecInput)
}

func testBoxExecInput(t *testing.T) {
	for _, fail := range []bool{false, true} {
		var sizes []int
		end := make(chan struct{})
		var stderr bytes.Buffer
		fixture := boxCommandFixture{
			read: func(ctx context.Context, consume func(client.WorkspaceRunEvent) error) error {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-end:
					return consume(client.WorkspaceRunEvent{Type: "exit", ExitCode: 0, Started: true})
				}
			},
			send: func(control client.BoxCommandControl) error {
				sizes = append(sizes, len(control.Input))
				if fail {
					time.AfterFunc(5*time.Second, func() { close(end) })
					return errors.New("delivery unknown")
				}
				if control.EOF {
					close(end)
				}
				return nil
			},
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		code, err := (boxSession{api: adaptMockClient(fixture), stderr: &stderr}).follow(ctx, strings.NewReader(strings.Repeat("x", 65537)), nil)
		cancel()
		if fail {
			if code != 0 || err != nil || len(sizes) != 1 || stderr.Len() != 0 {
				t.Errorf("unexpected result after interruption: %d %v %v %q", code, err, sizes, stderr.String())
			}
		} else if err != nil || code != 0 || fmt.Sprint(sizes) != "[65536 1 0]" {
			t.Errorf("input: %d %v %v", code, err, sizes)
		}
	}
}

func TestBoxExecInterruptWhileOutputBlocked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader, writer := io.Pipe()
		defer func() { _ = reader.Close() }()
		defer func() { _ = writer.Close() }()
		interrupts := make(chan os.Signal, 1)
		fixture := boxCommandFixture{
			read: func(_ context.Context, consume func(client.WorkspaceRunEvent) error) error {
				if err := consume(client.WorkspaceRunEvent{Type: "stdout", ID: "1:0", Data: []byte("x")}); err != nil {
					return err
				}
				return consume(client.WorkspaceRunEvent{Type: "exit", ExitCode: 130, Started: true})
			},
			send: func(control client.BoxCommandControl) error {
				if control.EOF {
					time.AfterFunc(5*time.Second, func() { interrupts <- os.Interrupt })
					return errors.New("already closed")
				}
				if control.Signal != "INT" {
					t.Errorf("unexpected control: %v", control)
				}
				_, err := reader.Read(make([]byte, 1))
				return err
			},
		}
		session := boxSession{api: adaptMockClient(fixture), stdout: writer, stderr: io.Discard}
		if code, err := session.follow(t.Context(), nil, interrupts); code != 130 || err != nil {
			t.Fatalf("exit %d, %v", code, err)
		}
	})
}

func TestBoxExecInputFailureWithBlockedStderr(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader, writer := io.Pipe()
		defer func() { _ = reader.Close() }()
		defer func() { _ = writer.Close() }()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		fixture := boxCommandFixture{
			read: func(ctx context.Context, _ func(client.WorkspaceRunEvent) error) error {
				<-ctx.Done()
				return ctx.Err()
			},
			send: func(client.BoxCommandControl) error {
				time.AfterFunc(5*time.Second, cancel)
				return errors.New("already closed")
			},
		}
		session := boxSession{api: adaptMockClient(fixture), stderr: writer}
		if _, err := session.follow(ctx, nil, nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel with unread stderr: %v", err)
		}
	})
}
