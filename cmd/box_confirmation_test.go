package cmd

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

type boxTestTransport func(*http.Request) (*http.Response, error)

func (send boxTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return send(req)
}

type delayedBoxAnswer struct{}

func (delayedBoxAnswer) Read(p []byte) (int, error) {
	time.Sleep(2 * time.Minute)
	return copy(p, "yes\n"), io.EOF
}

func TestBoxRechecksConfirmedTarget(t *testing.T) {
	current := boxRead(boxTestPath, boxTestEnvelope)
	snapshots := boxRead(snapshotTestPath, snapshotTestList)
	for _, test := range []struct {
		command string
		before  []boxStep
		write   boxStep
	}{
		{"delete demo", []boxStep{boxLookup, current}, boxStep{"DELETE", boxTestPath, "", 202, boxTestEnvelope}},
		{"restore demo --snapshot clean", []boxStep{boxLookup, snapshots}, boxStep{"POST", snapshotTestPath + "/" + snapshotTestID + "/restore", "", 202, boxTestEnvelope}},
		{"snapshot delete demo --name clean", []boxStep{boxLookup, snapshots}, boxStep{"DELETE", snapshotTestPath + "/" + snapshotTestID, "", 202, snapshotTestObject}},
		{"port unpublish demo 3000", []boxStep{boxLookup}, boxStep{"DELETE", boxTestPath + "/ports/3000", "", 204, ""}},
	} {
		t.Run(test.command, func(t *testing.T) {
			invocation := test.command + " -o json"
			runBoxCommand(t, invocation, "yes\n", exitOK, append(test.before, current, test.write)...)
			runBoxCommand(t, invocation, "yes\n", exitForbidden, append(test.before, boxStep{"GET", boxTestPath, "", 403, `{"detail":"Access denied."}`})...)
			for _, changed := range []string{
				strings.Replace(boxTestEnvelope, "demo", "renamed", 1),
				strings.Replace(boxTestEnvelope, boxTestID, snapshotTestID, 1),
			} {
				runBoxCommand(t, invocation, "yes\n", exitBlocked, append(test.before, boxRead(boxTestPath, changed))...)
			}
		})
	}
	for _, count := range []string{"0", "3", "null"} {
		changed := strings.Replace(boxTestEnvelope, `"snapshot_count":2`, `"snapshot_count":`+count, 1)
		_, message := runBoxCommand(t, "delete demo", "yes\n", exitBlocked, boxLookup, current, boxRead(boxTestPath, changed))
		if !strings.Contains(message, "snapshot count") {
			t.Fatal(message)
		}
	}
}

// Advance past the lookup deadline without waiting on the wall clock.
// The command's parent still controls the entire interaction.
func TestBoxDelayedConfirmation(t *testing.T) {
	for _, test := range []struct {
		name                string
		action              boxAction
		method, path, check string
	}{
		{"delete", runBoxDelete, "DELETE", boxTestPath, "get demo"},
		{"restore", runBoxRestore, "POST", snapshotTestPath + "/" + snapshotTestID + "/restore", "get demo"},
		{"snapshot delete", runBoxSnapshotDelete, "DELETE", snapshotTestPath + "/" + snapshotTestID, "snapshot list demo"},
		{"port unpublish", runBoxUnpublish, "DELETE", boxTestPath + "/ports/3000", "port list demo"},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := client.New("synthetic", "https://example.invalid")
				setMockClient(t, c)
				writes := 0
				c.HTTP.Transport = boxTestTransport(func(req *http.Request) (*http.Response, error) {
					if err := req.Context().Err(); err != nil {
						return nil, err
					}
					path := strings.TrimPrefix(req.URL.RequestURI(), boxTestRoot)
					deadline, ok := req.Context().Deadline()
					if !ok || time.Until(deadline) <= 0 || time.Until(deadline) > time.Minute {
						t.Fatalf("unexpected deadline for %s %s: %v", req.Method, path, deadline)
					}
					if req.Method != "GET" {
						writes++
						if time.Until(deadline) != time.Minute || req.Method != test.method || path != test.path {
							t.Fatalf("unexpected write %s %s with %v left", req.Method, path, time.Until(deadline))
						}
						<-req.Context().Done()
						return nil, req.Context().Err()
					}
					response := map[string]string{"?name=demo": boxTestList, boxTestPath: boxTestEnvelope, snapshotTestPath: snapshotTestList}[path]
					if response == "" {
						t.Fatalf("unexpected GET %s", path)
					}
					time.Sleep(time.Second)
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
				})
				run := func(parent context.Context) error {
					command := &cobra.Command{}
					command.SetContext(parent)
					command.SetIn(delayedBoxAnswer{})
					command.SetErr(io.Discard)
					command.Flags().Bool("yes", false, "")
					command.Flags().String("snapshot", "clean", "")
					command.Flags().String("name", "clean", "")
					ctx, cancel := context.WithTimeout(parent, time.Minute)
					defer cancel()
					_, err := test.action(ctx, command, []string{"demo", "3000"})
					return err
				}
				parent, cancel := context.WithTimeout(t.Context(), 90*time.Second)
				defer cancel()
				if err := run(parent); !errors.Is(err, context.DeadlineExceeded) || writes != 0 {
					t.Fatalf("ignored parent deadline: %v, %d writes", err, writes)
				}
				err := run(t.Context())
				if writes != 1 || !errors.Is(err, context.DeadlineExceeded) || exitCodeFor(err) != exitError || !strings.Contains(err.Error(), "ankra box "+test.check) {
					t.Fatalf("want one timed-out write and advice to check its outcome, got %v, %d writes", err, writes)
				}
			})
		})
	}
}
