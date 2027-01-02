package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	boxTestRoot        = "/api/v1/org/boxes"
	boxTestID          = "ef67350a-126e-4c48-bd45-0795938dbe17"
	boxTestPath        = "/" + boxTestID
	boxTestObject      = `{"id":"` + boxTestID + `","name":"demo","state":"running","size":"4c-8g","snapshot_count":2}`
	boxTestList        = `{"boxes":[` + boxTestObject + `]}`
	boxTestOptions     = `{"boxes":[],"placements":[{"location":"ankra-cloud","zone":"se-sto1","rates":[{"size":"4c-8g"}]}]}`
	boxTestEnvelope    = `{"box":` + boxTestObject + `,"new_field":42}`
	snapshotTestID     = "4bf3734d-e8fc-49c7-ac3b-f0f120b86bcb"
	snapshotTestPath   = boxTestPath + "/snapshots"
	snapshotTestObject = `{"id":"` + snapshotTestID + `","name":"clean","state":"available"}`
	snapshotTestList   = `{"snapshots":[` + snapshotTestObject + `]}`
)

type boxStep struct {
	method, path, body string
	status             int
	response           string
}

func boxRead(path, response string) boxStep { return boxStep{"GET", path, "", 200, response} }

var boxLookup = boxRead("?name=demo", boxTestList)

func resetBoxFlags(command *cobra.Command) {
	// pflag keeps the position of a previous -- across Parse calls. Each
	// invocation needs a fresh delimiter position, just like a new process.
	command.Flags().Init(command.Flags().Name(), pflag.ContinueOnError)
	command.LocalNonPersistentFlags().VisitAll(func(flag *pflag.Flag) {
		_ = flag.Value.Set(flag.DefValue)
		flag.Changed = false
	})
	for _, child := range command.Commands() {
		resetBoxFlags(child)
	}
}

// Use the real transport. Unexpected writes, a changed UUID after a prompt,
// or a second request following a refusal must all fail the test.
func runBoxCommand(t *testing.T, invocation, stdin string, code int, steps ...boxStep) (string, string) {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(calls.Add(1)) - 1
		if i >= len(steps) {
			t.Errorf("unexpected %s %s", r.Method, r.RequestURI)
			w.WriteHeader(500)
			return
		}
		step := steps[i]
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != step.method || r.RequestURI != boxTestRoot+step.path || string(body) != step.body {
			t.Errorf("step %d: %s %s %s (%v), want %+v", i, r.Method, r.RequestURI, body, err, step)
		}
		if r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("wrong bearer identity")
		}
		if step.method == "POST" && (step.path == "" || strings.HasSuffix(step.path, "/fork")) && r.Header.Get("Idempotency-Key") == "" {
			t.Error("missing replay key")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(step.status)
		if step.response != "" {
			_, _ = io.WriteString(w, step.response)
		}
	}))
	defer server.Close()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ANKRA_ORG", "")
	t.Setenv("ANKRA_PROJECT", "")
	setMockClient(t, client.New("synthetic", server.URL))
	resetBoxFlags(boxCmd)
	defer resetBoxFlags(boxCmd)
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetIn(strings.NewReader(stdin))
	defer func() { rootCmd.SetIn(nil); rootCmd.SetOut(nil); rootCmd.SetErr(nil); rootCmd.SetArgs(nil) }()
	rootCmd.SetArgs(append([]string{"box"}, strings.Fields(invocation)...))
	err := rootCmd.Execute()
	if exitCodeFor(err) != code || int(calls.Load()) != len(steps) {
		t.Fatalf("%s exit %d %v (%s), %d calls, want exit %d and %d calls", invocation, exitCodeFor(err), err, stderr.String(), calls.Load(), code, len(steps))
	}
	if code != 0 && stdout.Len() != 0 {
		t.Errorf("failed command polluted stdout: %s", stdout.String())
	}
	if code == 0 && strings.Contains(invocation, "-o json") && !json.Valid(stdout.Bytes()) {
		t.Errorf("invalid stdout: %s", stdout.String())
	}
	return stdout.String(), stderr.String()
}

func TestBoxJSONLifecycle(t *testing.T) {
	for _, test := range []struct {
		args  string
		steps []boxStep
		want  string
	}{
		{"list --limit 2 --state running", []boxStep{boxRead("?limit=2&state=running", boxTestList)}, "demo"},
		{"get demo", []boxStep{boxLookup, boxRead(boxTestPath, boxTestEnvelope)}, "new_field"},
		{"create demo", []boxStep{boxRead("?limit=1", boxTestOptions), {"POST", "", `{"name":"demo","zone":"se-sto1","location":"ankra-cloud","size":"4c-8g","template":"node"}`, 201, boxTestEnvelope}}, "demo"},
		{"create copy --snapshot demo/clean", []boxStep{boxLookup, boxRead(snapshotTestPath, snapshotTestList), boxRead("?limit=1", boxTestOptions), {"POST", "", `{"name":"copy","zone":"se-sto1","location":"ankra-cloud","size":"4c-8g","snapshot_id":"` + snapshotTestID + `"}`, 201, boxTestEnvelope}}, "demo"},
		{"pause demo", []boxStep{boxLookup, {"POST", boxTestPath + "/pause", "", 202, boxTestEnvelope}}, "demo"},
		{"resume demo", []boxStep{boxLookup, {"POST", boxTestPath + "/resume", "", 202, boxTestEnvelope}}, "demo"},
		{"resize demo --size 2c-4g", []boxStep{boxLookup, {"POST", boxTestPath + "/resize", `{"size":"2c-4g"}`, 202, boxTestEnvelope}}, "demo"},
		{"update demo --pause-after never --size 2c-4g --wake-on-connect=false", []boxStep{boxLookup, {"PATCH", boxTestPath, `{"idle_minutes":0,"wake_on_connect":false}`, 200, boxTestEnvelope}, {"POST", boxTestPath + "/resize", `{"size":"2c-4g"}`, 202, boxTestEnvelope}}, "demo"},
		{"update demo --reach none --pause-after 1h", []boxStep{boxLookup, {"PATCH", boxTestPath, `{"idle_minutes":60,"reach":"none"}`, 200, boxTestEnvelope}}, "demo"},
		{"port publish demo 3000", []boxStep{boxLookup, {"POST", boxTestPath + "/ports", `{"access":"organisation","port":3000}`, 201, `{"access":"organisation","port":3000}`}}, "organisation"},
		{"port publish demo 65535 --everyone", []boxStep{boxLookup, {"POST", boxTestPath + "/ports", `{"access":"everyone","port":65535}`, 201, `{"access":"everyone","port":65535}`}}, "everyone"},
		{"port unpublish demo 3000 --yes", []boxStep{boxLookup, {"DELETE", boxTestPath + "/ports/3000", "", 204, ""}}, "unpublished"},
		{"port list demo", []boxStep{boxLookup, boxRead(boxTestPath+"/ports", `{"ports":[]}`)}, "ports"},
		{"snapshot save demo --name clean", []boxStep{boxLookup, {"POST", snapshotTestPath, `{"name":"clean"}`, 202, snapshotTestObject}}, "clean"},
		{"snapshot list demo", []boxStep{boxLookup, boxRead(snapshotTestPath, snapshotTestList)}, "clean"},
		{"snapshot delete demo --name clean --yes", []boxStep{boxLookup, boxRead(snapshotTestPath, snapshotTestList), {"DELETE", snapshotTestPath + "/" + snapshotTestID, "", 202, snapshotTestObject}}, "clean"},
		{"restore demo --snapshot clean --yes", []boxStep{boxLookup, boxRead(snapshotTestPath, snapshotTestList), {"POST", snapshotTestPath + "/" + snapshotTestID + "/restore", "", 202, boxTestEnvelope}}, "demo"},
		{"fork demo --name tests --count 3", []boxStep{boxLookup, {"POST", boxTestPath + "/fork", `{"count":3,"name":"tests"}`, 201, `{"copies_saved_secrets":true,"boxes":[]}`}}, "copies_saved_secrets"},
		{"history demo --cursor c+1 --limit 3", []boxStep{boxLookup, boxRead(boxTestPath+"/history?cursor=c%2B1&limit=3", `{"events":[]}`)}, "events"},
		{"usage demo", []boxStep{boxLookup, boxRead(boxTestPath+"/usage", `{"cost_millicents":300000}`)}, "300000"},
		{"delete demo --yes", []boxStep{boxLookup, boxRead(boxTestPath, boxTestEnvelope), {"DELETE", boxTestPath, "", 202, boxTestEnvelope}}, "demo"},
	} {
		t.Run(test.args, func(t *testing.T) {
			out, _ := runBoxCommand(t, test.args+" -o json", "", exitOK, test.steps...)
			if !strings.Contains(out, test.want) {
				t.Fatalf("missing %q: %s", test.want, out)
			}
		})
	}
}

func TestBoxConfirmations(t *testing.T) {
	for _, test := range []struct {
		command, warning string
		steps            []boxStep
	}{
		{"delete demo", "2 snapshots", []boxStep{boxLookup, boxRead(boxTestPath, boxTestEnvelope)}},
		{"snapshot delete demo --name clean", "clean", []boxStep{boxLookup, boxRead(snapshotTestPath, snapshotTestList)}},
		{"restore demo --snapshot clean", "running programs", []boxStep{boxLookup, boxRead(snapshotTestPath, snapshotTestList)}},
		{"port unpublish demo 3000", "3000", []boxStep{boxLookup}},
	} {
		t.Run(test.command, func(t *testing.T) {
			_, message := runBoxCommand(t, test.command+" -o json", "no\n", exitCancelled, test.steps...)
			if !strings.Contains(message, test.warning) {
				t.Errorf("missing %q: %s", test.warning, message)
			}
		})
	}
}

func TestBoxRejectsInvalidInputBeforeRequests(t *testing.T) {
	for _, args := range []string{"create bad-", "create demo --template bad", "create demo --snapshot clean --template node", "create demo --on elsewhere", "create demo --size xxx", "create demo --zone=", "create demo --idempotency-key=", "delete demo --yes -o jsn", "update demo", "update demo --pause-after 4m", "update demo --pause-after 5m1s", "update demo --reach private_network", "update demo --network-id invalid", "resize demo --size 5", "snapshot save demo --name Bad", "fork demo --name x --count 6", "fork demo --name " + strings.Repeat("x", 38) + " --count 2", "port publish demo 0", "port unpublish demo 65536", "list --limit -1"} {
		t.Run(args, func(t *testing.T) { runBoxCommand(t, args, "", exitUsage) })
	}
}

func TestBoxAdmissionFailures(t *testing.T) {
	for _, test := range []struct {
		status, code int
		detail       string
	}{
		{402, exitBlocked, "Add a card."}, {409, exitBlocked, "There is no room."}, {422, exitBlocked, "Limit exceeded."},
		{401, exitAuth, "Sign in."}, {403, exitForbidden, "Access denied."}, {404, exitNotFound, "Boxes are unavailable."},
	} {
		t.Run(test.detail, func(t *testing.T) {
			_, message := runBoxCommand(t, "create demo -o json", "", test.code, boxRead("?limit=1", boxTestOptions),
				boxStep{"POST", "", `{"name":"demo","zone":"se-sto1","location":"ankra-cloud","size":"4c-8g","template":"node"}`, test.status, fmt.Sprintf(`{"detail":%q}`, test.detail)})
			if test.code == exitBlocked && !strings.Contains(message, test.detail) {
				t.Errorf("missing remedy in %q", message)
			}
		})
	}
}

func TestBoxPartialUpdateReportsTheCompletedChange(t *testing.T) {
	_, message := runBoxCommand(t, "update demo --size 2c-4g --pause-after 20m -o json", "", exitError, boxLookup,
		boxStep{"PATCH", boxTestPath, `{"idle_minutes":20}`, 200, boxTestEnvelope},
		boxStep{"POST", boxTestPath + "/resize", `{"size":"2c-4g"}`, 409, `{"detail":"No room."}`})
	if !strings.Contains(message, "settings saved") || !strings.Contains(message, "No room.") {
		t.Fatal(message)
	}
	runBoxCommand(t, "update demo --size 2c-4g --pause-after 20m", "", exitBlocked, boxLookup,
		boxStep{"PATCH", boxTestPath, `{"idle_minutes":20}`, 409, `{"detail":"Box busy."}`})
}

func TestBoxSnapshotDisambiguationAcrossPages(t *testing.T) {
	source := `{"name":"other","id":"` + snapshotTestID + `","snapshot_count":1}`
	_, message := runBoxCommand(t, "create copy --snapshot clean", "", exitUsage,
		boxRead("?limit=100", `{"boxes":[`+boxTestObject+`],"next_cursor":"more"}`),
		boxRead(snapshotTestPath, snapshotTestList),
		boxRead("?cursor=more&limit=100", `{"boxes":[`+source+`]}`), boxRead("/"+snapshotTestID+"/snapshots", snapshotTestList))
	if !strings.Contains(message, "BOX/NAME") {
		t.Fatal(message)
	}
	runBoxCommand(t, "restore demo --snapshot clean --yes", "", exitNotFound, boxLookup, boxRead(snapshotTestPath, `{"snapshots":[]}`))
}

func TestBoxRejectsIncompleteIdentityAndDeletionCount(t *testing.T) {
	runBoxCommand(t, "delete demo --yes", "", exitNotFound, boxRead("?name=demo", `{"boxes":[]}`))
	runBoxCommand(t, "delete demo --yes", "", exitError, boxRead("?name=demo", `{"boxes":[{"name":"other","id":"`+boxTestID+`"}]}`))
	runBoxCommand(t, "delete demo --yes", "", exitError, boxLookup, boxRead(boxTestPath, `{"box":{"name":"demo","id":"`+boxTestID+`"}}`))
}

func TestBoxHumanOutputShowsFailedStartAndSnapshot(t *testing.T) {
	out, _ := runBoxCommand(t, "get demo", "", exitOK, boxLookup, boxRead(boxTestPath, `{"box":{"state":"failed","failure_reason":"no_room","source_snapshot_name":"clean","created_by":"example\u001b[0m"}}`))
	if !strings.Contains(out, "failed") || !strings.Contains(out, "no_room") || !strings.Contains(out, "snapshot clean") || strings.Contains(out, "\x1b") {
		t.Fatalf("output %q", out)
	}
	out, _ = runBoxCommand(t, "usage demo", "", exitOK, boxLookup, boxRead(boxTestPath+"/usage", `{"cost_millicents":300000,"hourly_millicents":5000}`))
	if !strings.Contains(out, "3.00000") || !strings.Contains(out, "0.05000") {
		t.Fatal(out)
	}
}

func TestBoxExamplesAndOutputFlags(t *testing.T) {
	count := 0
	var visit func(*cobra.Command)
	visit = func(cmd *cobra.Command) {
		if cmd.Runnable() {
			count++
			// Raw commands carry program output, SSH bytes or OpenSSH text.
			// Structured rendering would corrupt that protocol.
			raw := cmd.Parent() == boxCmd && (cmd.Name() == "exec" || cmd.Name() == "ssh" || cmd.Name() == "ssh-config" || cmd.Name() == "ssh-proxy")
			if (cmd.Flags().ShorthandLookup("o") != nil) == raw {
				t.Errorf("%s has the wrong output flags", cmd.CommandPath())
			}
			if !cmd.Hidden && !strings.Contains(cmd.Example, cmd.CommandPath()) {
				t.Errorf("%s needs a command example", cmd.CommandPath())
			}
		}
		for _, child := range cmd.Commands() {
			visit(child)
		}
	}
	visit(boxCmd)
	if count < 18 {
		t.Fatalf("only %d box commands", count)
	}
}

func TestBoxRetryGoesToServerEvenWhenPlacementHasChanged(t *testing.T) {
	const input = `{"name":"demo","zone":"se-sto1","location":"ankra-cloud","size":"4c-8g","template":"node"}`
	// No preflight read. An accepted response might have been lost, and the
	// original size might no longer be offered when replayed.
	for _, test := range []struct {
		status, code int
		response     string
	}{
		{201, exitOK, boxTestEnvelope},
		{422, exitUsage, `{"reason":"idempotency_key_reused","detail":"Use a new key."}`},
		{422, exitBlocked, `{"reason":"quota_exceeded","detail":"Too many boxes."}`},
		{429, exitError, `{"detail":"Try again later."}`},
	} {
		t.Run(fmt.Sprintf("%d-%d", test.status, test.code), func(t *testing.T) {
			runBoxCommand(t, "create demo --idempotency-key attempt -o json", "", test.code, boxStep{"POST", "", input, test.status, test.response})
		})
	}
	runBoxCommand(t, "create demo", "", exitBlocked, boxRead("?limit=1", `{"boxes":[],"placements":[]}`))
}
