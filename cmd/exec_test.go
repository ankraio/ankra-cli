package cmd

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ankra/internal/client"
)

// fakeWorkspaceAPI is the platform's Workspaces API, scripted per test: one
// workspace (ws-1), a vault for presigned transfers and a queue of stream
// connections.
type fakeWorkspaceAPI struct {
	t      *testing.T
	server *httptest.Server
	client *client.Client

	mutex       sync.Mutex
	upStatus    string
	getStatuses []string
	// progressMessage is a provisioning workspace's progress_message.
	progressMessage string
	upFailures      int
	bundleRequests  []map[string]any
	uploads         map[string][]byte
	runRequests     []client.WorkspaceRunRequest
	startFailStatus int
	startFailBody   string
	streams         []func(http.ResponseWriter, *http.Request)
	streamQueries   []string
	cancels         int
	exportRequests  []client.WorkspaceRunExportRequest
	exportBodies    map[string][]byte
	runStates       map[string]string
	runMessages     map[string]string
	repositories    []client.PipelineRepository
	listStatus      int
	requests        int
	deleted         []string
	upRequests      []client.WorkspaceUpRequest
	// projectHeaders is the project override each API request carried.
	projectHeaders []string
	// profilesStatus and profilesBody answer the repository's workspace
	// profiles read; profileReads counts it.
	profilesStatus int
	profilesBody   string
	profileReads   int

	// The statuses the next reads of a run, cancels and exports are refused
	// with, in order; once they are used up the call is answered.
	runReadRefusals []int
	cancelRefusals  []int
	exportRefusals  []int
	runReads        int
	// cancelAnswer is the run a cancel answers; empty is one that had not
	// started and never will.
	cancelAnswer string
}

// neverStartedRun is what a cancel answers for a run that waited for its turn.
const neverStartedRun = `{"run_id":"run-1","state":"cancelled","started":false,"exit_code":130,` +
	`"finished_at":"2026-10-10T12:00:00Z"}`

// refuse answers the request with the next of the scripted refusals, and
// false when none is left.
func (api *fakeWorkspaceAPI) refuse(writer http.ResponseWriter, refusals *[]int) bool {
	api.mutex.Lock()
	defer api.mutex.Unlock()
	if len(*refusals) == 0 {
		return false
	}
	status := (*refusals)[0]
	writer.WriteHeader(status)
	if status == http.StatusNotFound {
		_, _ = io.WriteString(writer, `{"detail":"Workspace run not found."}`)
	} else {
		_, _ = io.WriteString(writer, "refused")
	}
	*refusals = (*refusals)[1:]
	return true
}

func newFakeWorkspaceAPI(t *testing.T) *fakeWorkspaceAPI {
	t.Helper()
	api := &fakeWorkspaceAPI{
		t:            t,
		upStatus:     client.WorkspaceStatusReady,
		uploads:      map[string][]byte{},
		exportBodies: map[string][]byte{},
		runStates:    map[string]string{},
		runMessages:  map[string]string{},
		listStatus:   http.StatusOK,
		repositories: []client.PipelineRepository{{ID: "repo-1", Provider: "github", Owner: "acme", Name: "shop"}},
	}
	api.server = httptest.NewServer(http.HandlerFunc(api.serve))
	t.Cleanup(api.server.Close)
	api.client = client.New("test-token", api.server.URL)
	return api
}

func (api *fakeWorkspaceAPI) workspaceJSON(status string) string {
	progress := "null"
	if status == client.WorkspaceStatusProvisioning && api.progressMessage != "" {
		progress = fmt.Sprintf("%q", api.progressMessage)
	}
	return fmt.Sprintf(`{"id":"ws-1","organisation_id":"org-1","user_id":"user-1","repository_id":"repo-1",`+
		`"kind":"default","status":%q,"idle_ttl_hours":24,"namespace":"ws-ns","pod_name":"workspace-0",`+
		`"image":"golang:1.26","image_source":"pipeline_defaults","last_error":%s,"progress_message":%s}`,
		status, map[bool]string{true: `"preflight failed: no bash"`, false: "null"}[status == client.WorkspaceStatusFailed],
		progress)
}

func (api *fakeWorkspaceAPI) serve(writer http.ResponseWriter, request *http.Request) {
	api.mutex.Lock()
	api.requests++
	if strings.HasPrefix(request.URL.Path, "/api/") {
		api.projectHeaders = append(api.projectHeaders, request.Header.Get("X-Ankra-Project-Id"))
	}
	api.mutex.Unlock()
	path := request.URL.Path
	route := request.Method + " " + path
	writer.Header().Set("Content-Type", "application/json")
	switch {
	case route == "POST /api/v1/org/workspaces":
		var upRequest client.WorkspaceUpRequest
		_ = json.NewDecoder(request.Body).Decode(&upRequest)
		api.mutex.Lock()
		api.upRequests = append(api.upRequests, upRequest)
		failing := api.upFailures > 0
		if failing {
			api.upFailures--
		}
		status := api.upStatus
		api.mutex.Unlock()
		if failing {
			writer.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(writer, `{"error_code":"AGENT_TIMEOUT","detail":"The agent did not answer.","retry_after":10}`)
			return
		}
		writer.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(writer, api.workspaceJSON(status))
	case route == "GET /api/v1/org/workspaces":
		if api.listStatus != http.StatusOK {
			writer.WriteHeader(api.listStatus)
			_, _ = io.WriteString(writer, `{"detail":"permission_denied","permission":"workspaces.use"}`)
			return
		}
		_, _ = io.WriteString(writer, `{"items":[`+api.workspaceJSON(client.WorkspaceStatusReady)+`],"is_capped":false}`)
	case route == "GET /api/v1/org/workspaces/ws-1":
		api.mutex.Lock()
		status := client.WorkspaceStatusReady
		if len(api.getStatuses) > 0 {
			status, api.getStatuses = api.getStatuses[0], api.getStatuses[1:]
		}
		api.mutex.Unlock()
		_, _ = io.WriteString(writer, api.workspaceJSON(status))
	case route == "DELETE /api/v1/org/workspaces/ws-1":
		api.mutex.Lock()
		api.deleted = append(api.deleted, "ws-1")
		api.mutex.Unlock()
		_, _ = io.WriteString(writer, api.workspaceJSON(client.WorkspaceStatusDestroyed))
	case route == "GET /api/v1/org/pipeline-repositories/repo-1/workspace-profiles":
		api.mutex.Lock()
		api.profileReads++
		status, body := api.profilesStatus, api.profilesBody
		api.mutex.Unlock()
		if status == 0 {
			status = http.StatusOK
		}
		if body == "" {
			body = `{"repository_id":"repo-1","profiles":{}}`
		}
		writer.WriteHeader(status)
		_, _ = io.WriteString(writer, body)
	case route == "GET /api/v1/org/pipelines/repositories":
		encoded, _ := json.Marshal(client.PipelineRepositoryList{Repositories: api.repositories})
		_, _ = writer.Write(encoded)
	case route == "POST /api/v1/org/workspaces/ws-1/bundles":
		var body map[string]any
		_ = json.NewDecoder(request.Body).Decode(&body)
		api.mutex.Lock()
		api.bundleRequests = append(api.bundleRequests, body)
		_, exists := api.uploads[fmt.Sprint(body["sha256"])]
		api.mutex.Unlock()
		_ = json.NewEncoder(writer).Encode(map[string]any{
			"object_key": "workspaces/org-1/ws-1/bundles/" + fmt.Sprint(body["sha256"]) + ".bundle",
			"upload_url": api.server.URL + "/vault/bundles/" + fmt.Sprint(body["sha256"]),
			"expires_at": "2026-10-10T12:00:00Z",
			"exists":     exists,
		})
	case request.Method == http.MethodPut && strings.HasPrefix(path, "/vault/bundles/"):
		if request.Header.Get("Authorization") != "" {
			api.t.Error("the bundle upload carried the API token")
		}
		body, _ := io.ReadAll(request.Body)
		api.mutex.Lock()
		api.uploads[strings.TrimPrefix(path, "/vault/bundles/")] = body
		api.mutex.Unlock()
	case route == "POST /api/v1/org/workspaces/ws-1/runs":
		var body client.WorkspaceRunRequest
		_ = json.NewDecoder(request.Body).Decode(&body)
		api.mutex.Lock()
		api.runRequests = append(api.runRequests, body)
		runID := fmt.Sprintf("run-%d", len(api.runRequests))
		failStatus, failBody := api.startFailStatus, api.startFailBody
		api.mutex.Unlock()
		if failStatus != 0 {
			writer.WriteHeader(failStatus)
			_, _ = io.WriteString(writer, failBody)
			return
		}
		writer.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(writer, `{"run_id":"`+runID+`","state":"accepted"}`)
	case request.Method == http.MethodGet && strings.HasSuffix(path, "/stream"):
		api.mutex.Lock()
		api.streamQueries = append(api.streamQueries, request.URL.RawQuery+" last="+request.Header.Get("Last-Event-ID"))
		var stream func(http.ResponseWriter, *http.Request)
		if len(api.streams) > 0 {
			stream, api.streams = api.streams[0], api.streams[1:]
		}
		api.mutex.Unlock()
		writer.Header().Set("Content-Type", "text/event-stream")
		if stream == nil {
			writer.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(writer, `{"error_code":"AGENT_TIMEOUT","detail":"no stream scripted"}`)
			return
		}
		stream(writer, request)
	case request.Method == http.MethodGet && strings.Contains(path, "/runs/"):
		runID := path[strings.LastIndex(path, "/")+1:]
		api.mutex.Lock()
		api.runReads++
		api.mutex.Unlock()
		if api.refuse(writer, &api.runReadRefusals) {
			return
		}
		api.mutex.Lock()
		state := api.runStates[runID]
		message := api.runMessages[runID]
		api.mutex.Unlock()
		if state == "" {
			state = "running"
		}
		// A run settled with a message is one whose command started and then
		// died (the platform records why), so it answers started as well.
		messageMember := ""
		if message != "" {
			encoded, _ := json.Marshal(message)
			messageMember = `,"started":true,"error_message":` + string(encoded)
		}
		_, _ = io.WriteString(writer, `{"run_id":"`+runID+`","workspace_id":"ws-1","state":"`+state+`","exit_code":null`+
			messageMember+`}`)
	case request.Method == http.MethodPost && strings.HasSuffix(path, "/cancel"):
		api.mutex.Lock()
		api.cancels++
		api.mutex.Unlock()
		if api.refuse(writer, &api.cancelRefusals) {
			return
		}
		answer := api.cancelAnswer
		if answer == "" {
			answer = neverStartedRun
		}
		_, _ = io.WriteString(writer, answer)
	case request.Method == http.MethodPost && strings.HasSuffix(path, "/exports"):
		var body client.WorkspaceRunExportRequest
		_ = json.NewDecoder(request.Body).Decode(&body)
		api.mutex.Lock()
		api.exportRequests = append(api.exportRequests, body)
		payload, hasPayload := api.exportBodies[body.Kind]
		api.mutex.Unlock()
		if api.refuse(writer, &api.exportRefusals) {
			return
		}
		if !hasPayload {
			_, _ = io.WriteString(writer, `{"empty":true}`)
			return
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{"empty": false,
			"download_url": api.server.URL + "/vault/exports/" + body.Kind, "size_bytes": len(payload)})
	case request.Method == http.MethodGet && strings.HasPrefix(path, "/vault/exports/"):
		api.mutex.Lock()
		payload := api.exportBodies[strings.TrimPrefix(path, "/vault/exports/")]
		api.mutex.Unlock()
		writer.Header().Set("Content-Type", "application/octet-stream")
		_, _ = writer.Write(payload)
	default:
		api.t.Errorf("unexpected request %s", route)
		writer.WriteHeader(http.StatusNotFound)
	}
}

func (api *fakeWorkspaceAPI) addStreams(streams ...func(http.ResponseWriter, *http.Request)) {
	api.mutex.Lock()
	defer api.mutex.Unlock()
	api.streams = append(api.streams, streams...)
}

func streamOutput(stdout string, stderr string, exitCode *int, isStarted bool) func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, _ *http.Request) {
		if stdout != "" {
			sseTestFrame(writer, "stdout", base64.StdEncoding.EncodeToString([]byte(stdout)))
		}
		if stderr != "" {
			sseTestFrame(writer, "stderr", base64.StdEncoding.EncodeToString([]byte(stderr)))
		}
		if exitCode != nil {
			sseTestFrame(writer, "exit", fmt.Sprintf(`{"code":%d,"started":%t}`, *exitCode, isStarted))
		}
	}
}

func sseTestFrame(writer io.Writer, event string, data string) {
	_, _ = fmt.Fprintf(writer, "event: %s\ndata: %s\n\n", event, data)
}

func exitCode(code int) *int { return &code }

// execTestEnv is one test's working copy, log and marker file.
type execTestEnv struct {
	repository execTestRepository
	api        *fakeWorkspaceAPI
	logPath    string
	notRunPath string
}

func newExecTestEnv(t *testing.T) *execTestEnv {
	t.Helper()
	home := withTempHome(t)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	repository := newExecTestRepository(t, "git@github.com:acme/shop.git")
	api := newFakeWorkspaceAPI(t)
	setMockClient(t, api.client)
	t.Chdir(repository.top)
	environment := &execTestEnv{
		repository: repository,
		api:        api,
		logPath:    filepath.Join(home, "ankra-exec.log"),
		notRunPath: filepath.Join(home, "notrun"),
	}
	t.Setenv("ANKRA_EXEC_LOG", environment.logPath)
	t.Setenv("ANKRA_EXEC_NOTRUN_FILE", environment.notRunPath)
	t.Setenv("ANKRA_EXEC_RETRIES", "1")
	t.Setenv("ANKRA_EXEC_FORWARD_ENV", "")
	// CI's job sets GOMEMLIMIT, and so does an Ankra Workspace: any forwarded
	// name set in the test's own environment would join every run's env, so
	// each test starts from none of them and sets only what it forwards.
	for _, name := range execForwardEnv {
		unsetTestEnv(t, name)
	}
	t.Setenv("ANKRA_EXEC_ORG", "")
	t.Setenv("ANKRA_ORG", "")
	t.Setenv(envAnkraProject, "")
	originalSleep := execSleep
	execSleep = func(ctx context.Context, _ time.Duration) bool { return ctx.Err() == nil }
	t.Cleanup(func() { execSleep = originalSleep })
	return environment
}

func runExecCommand(t *testing.T, ctx context.Context, args ...string) (string, string, int) {
	t.Helper()
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(stderr)
	rootCmd.SetArgs(append([]string{"exec"}, args...))
	resetTreeFlags(t, execCmd)
	t.Cleanup(func() {
		resetTreeFlags(t, execCmd)
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		execCmd.SilenceErrors = false
	})
	// Cobra hands the root's context only to a subcommand that has none, and
	// an earlier run left one on execCmd.
	execCmd.SetContext(ctx)
	executeError := rootCmd.ExecuteContext(ctx)
	return stdout.String(), stderr.String(), exitCodeFor(executeError)
}

func (environment *execTestEnv) notRunMarked() bool {
	_, statError := os.Stat(environment.notRunPath)
	return statError == nil
}

func (environment *execTestEnv) logLines(t *testing.T) []string {
	t.Helper()
	contents, readError := os.ReadFile(environment.logPath)
	if readError != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(contents)), "\n")
}

// unsetTestEnv removes a variable for the test, restoring it afterwards.
func unsetTestEnv(t *testing.T, name string) {
	t.Helper()
	t.Setenv(name, "")
	if unsetError := os.Unsetenv(name); unsetError != nil {
		t.Fatal(unsetError)
	}
}

func TestExecForwardsAGoMemoryLimit(t *testing.T) {
	environment := newExecTestEnv(t)
	t.Setenv("GOMEMLIMIT", "5GiB")
	environment.api.addStreams(streamOutput("ok\n", "", exitCode(0), true))

	if _, stderr, code := runExecCommand(t, context.Background(), "go", "test", "./..."); code != 0 {
		t.Fatalf("exit = %d; stderr:\n%s", code, stderr)
	}
	if len(environment.api.runRequests) != 1 {
		t.Fatalf("runs started = %d", len(environment.api.runRequests))
	}
	if env := environment.api.runRequests[0].Env; env["GOMEMLIMIT"] != "5GiB" || len(env) != 1 {
		t.Fatalf("env = %v, want GOMEMLIMIT forwarded as CI sets it", env)
	}
}

func TestExecPassesTheRemoteExitCodeThrough(t *testing.T) {
	environment := newExecTestEnv(t)
	t.Setenv("GOFLAGS", "-count=1")
	t.Setenv("PATH_NOT_FORWARDED", "x")
	environment.api.addStreams(streamOutput("ok\n", "warn\n", exitCode(3), true))

	stdout, stderr, code := runExecCommand(t, context.Background(), "go", "test", "-run", "X", "./...")
	if code != 3 {
		t.Fatalf("exit = %d, want the remote 3; stderr:\n%s", code, stderr)
	}
	if stdout != "ok\n" || !strings.Contains(stderr, "warn\n") {
		t.Fatalf("stdout %q stderr %q", stdout, stderr)
	}
	if environment.notRunMarked() {
		t.Fatal("a run that ran created the not-run file")
	}
	if len(environment.api.runRequests) != 1 {
		t.Fatalf("runs started = %d", len(environment.api.runRequests))
	}
	request := environment.api.runRequests[0]
	head := gitTestOutput(t, environment.repository.top, "rev-parse", "HEAD")
	if strings.Join(request.Argv, " ") != "go test -run X ./..." || request.SnapshotSHA != head ||
		request.HeadSHA != head || request.BaseRef != "refs/remotes/origin/main" || request.BaseSHA != head ||
		request.CwdPrefix != "" || request.Apply {
		t.Fatalf("run request = %+v", request)
	}
	if request.Env["GOFLAGS"] != "-count=1" || len(request.Env) != 1 {
		t.Fatalf("env = %v, want only the allowlisted GOFLAGS", request.Env)
	}
	if !strings.HasSuffix(request.AgentID, "-"+execAgentID(environment.repository.top)[len(execAgentID(environment.repository.top))-12:]) {
		t.Fatalf("agent id = %q", request.AgentID)
	}
	if request.BundleObjectKey == "" || len(environment.api.uploads) != 1 {
		t.Fatalf("the first run sent no bundle: key %q, uploads %d", request.BundleObjectKey, len(environment.api.uploads))
	}
	lines := environment.logLines(t)
	if len(lines) != 1 || !strings.Contains(lines[0], "\trepo=acme/shop\tpod=ws-1\trc=3\tmode=remote/api\tbundle_bytes=") ||
		!strings.HasSuffix(lines[0], "\tcmd=go") {
		t.Fatalf("log = %q, want the program's name and none of its arguments", lines)
	}
	logInformation, statError := os.Stat(environment.logPath)
	if statError != nil {
		t.Fatalf("the log file is missing: %v", statError)
	}
	if logInformation.Mode().Perm() != privateFileMode {
		t.Fatalf("log file mode = %v, want %v", logInformation.Mode().Perm(), privateFileMode)
	}

	// Nothing changed: the second run sends no bundle at all.
	environment.api.addStreams(streamOutput("", "", exitCode(0), true))
	if _, stderr, code = runExecCommand(t, context.Background(), "--", "go", "vet"); code != 0 {
		t.Fatalf("second run exit = %d; stderr:\n%s", code, stderr)
	}
	if second := environment.api.runRequests[1]; second.BundleObjectKey != "" || len(environment.api.bundleRequests) != 1 {
		t.Fatalf("the second run re-sent history: key %q, bundle requests %d", second.BundleObjectKey,
			len(environment.api.bundleRequests))
	}
}

func TestExecPassesARemote196ThroughWithoutTheNotRunFile(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.addStreams(streamOutput("", "", exitCode(execExitNotRun), true))
	if _, _, code := runExecCommand(t, context.Background(), "false"); code != execExitNotRun {
		t.Fatalf("exit = %d, want 196 passed through", code)
	}
	if environment.notRunMarked() {
		t.Fatal("a command that ran and exited 196 must not create the not-run file: the shims would re-run it")
	}
}

func TestExecResumesTheStreamFromItsOffsets(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.addStreams(
		// Drops mid-run.
		streamOutput("abc", "x", nil, true),
		// The platform asks for a reconnect.
		func(writer http.ResponseWriter, request *http.Request) {
			sseTestFrame(writer, "stdout", base64.StdEncoding.EncodeToString([]byte("de")))
			sseTestFrame(writer, "reconnect", "{}")
		},
		streamOutput("f\n", "y\n", exitCode(0), true),
	)
	stdout, stderr, code := runExecCommand(t, context.Background(), "pnpm", "typecheck")
	if code != 0 {
		t.Fatalf("exit = %d; stderr:\n%s", code, stderr)
	}
	if stdout != "abcdef\n" {
		t.Fatalf("stdout = %q, want every byte exactly once", stdout)
	}
	if !strings.HasPrefix(stderr, "x") || !strings.Contains(stderr, "y\n") {
		t.Fatalf("stderr = %q", stderr)
	}
	want := []string{
		"stderr_offset=0&stdout_offset=0 last=0:0",
		"stderr_offset=1&stdout_offset=3 last=3:1",
		"stderr_offset=1&stdout_offset=5 last=5:1",
	}
	if strings.Join(environment.api.streamQueries, "|") != strings.Join(want, "|") {
		t.Fatalf("stream connections = %q, want %q", environment.api.streamQueries, want)
	}
}

// streamRefusals answers count stream connections with the status of a platform
// that cannot answer.
func streamRefusals(status int, count int) []func(http.ResponseWriter, *http.Request) {
	refusals := make([]func(http.ResponseWriter, *http.Request), count)
	for index := range refusals {
		refusals[index] = func(writer http.ResponseWriter, _ *http.Request) {
			writer.WriteHeader(status)
			_, _ = io.WriteString(writer, "Internal Server Error")
		}
	}
	return refusals
}

// repeatedStatus is a list of count refusals with one status.
func repeatedStatus(status int, count int) []int {
	statuses := make([]int, count)
	for index := range statuses {
		statuses[index] = status
	}
	return statuses
}

// tickExecClock makes every look at the clock find it step later.
func tickExecClock(t *testing.T, step time.Duration) {
	t.Helper()
	originalNow := execNow
	t.Cleanup(func() { execNow = originalNow })
	now := originalNow()
	execNow = func() time.Time {
		now = now.Add(step)
		return now
	}
}

// A minute in which the platform answers 500 takes more asks than the old
// budget had. The command runs on meanwhile, so its output and its exit code
// have to arrive, and it must not run a second time here.
func TestExecFollowsARunThroughAPlatformOutage(t *testing.T) {
	for name, testCase := range map[string]struct {
		printedBefore string
		resumesFrom   string
		notices       int
	}{
		"after output":      {"abc", "last=3:0", 1},
		"before any output": {"", "last=0:0", 0},
	} {
		t.Run(name, func(t *testing.T) {
			environment := newExecTestEnv(t)
			environment.api.addStreams(streamOutput(testCase.printedBefore, "", nil, true))
			environment.api.addStreams(streamRefusals(http.StatusInternalServerError, 9)...)
			environment.api.addStreams(streamOutput("def\n", "", exitCode(3), true))
			stdout, stderr, code := runExecCommand(t, context.Background(), "go", "test")
			if code != 3 || stdout != testCase.printedBefore+"def\n" {
				t.Fatalf("exit = %d stdout %q, want 3 and every byte once; stderr:\n%s", code, stdout, stderr)
			}
			if environment.notRunMarked() || environment.api.cancels != 0 || len(environment.api.runRequests) != 1 {
				t.Fatalf("marked %v cancels %d runs %d, want one run that is left alone", environment.notRunMarked(),
					environment.api.cancels, len(environment.api.runRequests))
			}
			connections := environment.api.streamQueries
			if len(connections) != 11 || !strings.HasSuffix(connections[10], testCase.resumesFrom) {
				t.Fatalf("stream connections = %q, want 11 and the last to ask from where the output stopped (%s)",
					connections, testCase.resumesFrom)
			}
			if notices := strings.Count(stderr, "re-attaching for up to"); notices != testCase.notices {
				t.Fatalf("notices = %d, want %d; stderr:\n%s", notices, testCase.notices, stderr)
			}
		})
	}
}

func TestExecGivesUpOnAnOutageThatOutlastsItsBudget(t *testing.T) {
	environment := newExecTestEnv(t)
	tickExecClock(t, 0)
	environment.api.addStreams(streamOutput("abc", "", nil, true))
	environment.api.addStreams(streamRefusals(http.StatusInternalServerError, 200)...)
	environment.api.runReadRefusals = repeatedStatus(http.StatusInternalServerError, 200)
	var waited time.Duration
	execSleep = func(ctx context.Context, delay time.Duration) bool {
		waited += delay
		return ctx.Err() == nil
	}
	stdout, stderr, code := runExecCommand(t, context.Background(), "go", "test")
	if code != 1 || stdout != "abc" || !strings.Contains(stderr, "may still be running in the workspace") {
		t.Fatalf("exit = %d stdout %q; stderr:\n%s", code, stdout, stderr)
	}
	if waited > execOutageBudget || waited <= execOutageBudget-execOutageLongestDelay {
		t.Fatalf("waited %s, want the whole of %s and no more", waited, execOutageBudget)
	}
	if environment.api.runReads != 1 || environment.api.cancels != 0 {
		t.Fatalf("state reads = %d cancels = %d, want one read within a spent budget and a started run left alone",
			environment.api.runReads, environment.api.cancels)
	}
	// One line when it starts and one a minute, not one per ask, each with
	// what is left.
	var notices []string
	for _, line := range strings.Split(stderr, "\n") {
		if _, left, isNotice := strings.Cut(line, "the run goes on, re-attaching for up to "); isNotice {
			notices = append(notices, left)
		}
	}
	if strings.Join(notices, ",") != "5 min more,4 min more,3 min more,2 min more,1 min more" {
		t.Fatalf("notices = %q; stderr:\n%s", notices, stderr)
	}
}

// A platform that takes half a minute to refuse each ask spends the budget on
// the asks, not only on the pauses between them.
func TestExecCountsTheTimeAFailedAskTook(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.addStreams(streamOutput("abc", "", nil, true))
	environment.api.addStreams(streamRefusals(http.StatusInternalServerError, 200)...)
	tickExecClock(t, 30*time.Second)
	_, stderr, code := runExecCommand(t, context.Background(), "go", "test")
	if connections := len(environment.api.streamQueries); code != 1 || connections < 8 || connections > 11 {
		t.Fatalf("exit = %d after %d connections of half a minute each, want about ten in five minutes; stderr:\n%s",
			code, connections, stderr)
	}
}

// An outage that ends gives the next one its whole budget again.
func TestExecCountsEachOutageOnItsOwn(t *testing.T) {
	environment := newExecTestEnv(t)
	for range 3 {
		environment.api.addStreams(streamOutput("a", "", nil, true))
		environment.api.addStreams(streamRefusals(http.StatusInternalServerError, 30)...)
	}
	environment.api.addStreams(streamOutput("z", "", exitCode(0), true))
	stdout, stderr, code := runExecCommand(t, context.Background(), "go", "test")
	if code != 0 || stdout != "aaaz" {
		t.Fatalf("exit = %d stdout %q; stderr:\n%s", code, stdout, stderr)
	}
}

// silenceStream makes the silentFrom-th stream connection one that the client's
// own watchdog gave up on.
func silenceStream(t *testing.T, silentFrom int) {
	t.Helper()
	originalStream := execStream
	t.Cleanup(func() { execStream = originalStream })
	connections := 0
	execStream = func(ctx context.Context, workspaceID string, runID string,
		offsets client.WorkspaceRunOffsets) (<-chan client.WorkspaceRunEvent, error) {
		if connections++; connections != silentFrom {
			return originalStream(ctx, workspaceID, runID, offsets)
		}
		events := make(chan client.WorkspaceRunEvent, 1)
		events <- client.WorkspaceRunEvent{Type: client.WorkspaceRunEventError, Message: "the stream went silent",
			IsDrop: true, IsSilence: true}
		close(events)
		return events, nil
	}
}

// A command can print nothing for an hour. A connection that stayed open shows
// that the platform answers, so the outage before it is over; one that broke
// at once, or on which not even a keepalive came, shows nothing.
func TestExecKnowsASilentCommandFromASilentPlatform(t *testing.T) {
	for name, testCase := range map[string]struct {
		lastedFor       time.Duration
		refusals        int
		isSilentConnect bool
		isFollowed      bool
	}{
		"the connection stayed open":     {lastedFor: 25 * time.Second, refusals: 8, isFollowed: true},
		"the connection broke at once":   {lastedFor: 10 * time.Second, refusals: 12},
		"no keepalive came on it either": {lastedFor: 25 * time.Second, refusals: 8, isSilentConnect: true},
	} {
		t.Run(name, func(t *testing.T) {
			environment := newExecTestEnv(t)
			environment.api.addStreams(streamOutput("abc", "", nil, true))
			environment.api.addStreams(streamRefusals(http.StatusInternalServerError, testCase.refusals)...)
			if testCase.isSilentConnect {
				silenceStream(t, testCase.refusals+2)
			} else {
				environment.api.addStreams(streamOutput("", "", nil, true))
			}
			environment.api.addStreams(streamRefusals(http.StatusInternalServerError, testCase.refusals)...)
			environment.api.addStreams(streamOutput("def", "", exitCode(0), true))
			tickExecClock(t, testCase.lastedFor)
			stdout, stderr, code := runExecCommand(t, context.Background(), "golangci-lint", "run")
			if isFollowed := code == 0 && stdout == "abcdef"; isFollowed != testCase.isFollowed {
				t.Fatalf("exit = %d stdout %q, want followed to its end = %v; stderr:\n%s", code, stdout,
					testCase.isFollowed, stderr)
			}
		})
	}
}

// A platform that hands the stream back as soon as it is opened is asked again
// with the same pauses as one that refuses it.
func TestExecPacesAPlatformThatKeepsAskingForANewConnection(t *testing.T) {
	environment := newExecTestEnv(t)
	tickExecClock(t, 0)
	handBack := func(writer http.ResponseWriter, _ *http.Request) {
		sseTestFrame(writer, "reconnect", "{}")
	}
	environment.api.addStreams(streamOutput("abc", "", nil, true))
	for range 200 {
		environment.api.addStreams(handBack)
	}
	_, stderr, code := runExecCommand(t, context.Background(), "go", "test")
	if connections := len(environment.api.streamQueries); code != 1 || connections < 30 || connections > 45 {
		t.Fatalf("exit = %d after %d connections, want about forty in five minutes; stderr:\n%s", code, connections, stderr)
	}
}

// Whatever keeps the answer away, a command may run here only when the platform
// says that it never started there. A cancel that arrived does not say so by
// itself: it is also answered for a command that runs or has ended.
func TestExecRunsACommandElsewhereOnlyWhenItNeverStartedThere(t *testing.T) {
	const internalError = http.StatusInternalServerError
	for name, testCase := range map[string]struct {
		state          string
		readRefusals   []int
		cancelRefusals []int
		cancelAnswer   string
		askTakes       time.Duration
		cancels        int
		isNotRun       bool
		code           int
		says           string
	}{
		"nothing is known":                     {readRefusals: repeatedStatus(internalError, 200), says: "may still be running"},
		"the run is gone":                      {readRefusals: []int{http.StatusNotFound}, says: "Workspace run not found"},
		"it never started":                     {state: "not_started", isNotRun: true},
		"it runs":                              {state: "running", says: "may still be running"},
		"it was lost":                          {state: "lost", says: "ended (lost)"},
		"a late read finds":                    {state: "finished", readRefusals: repeatedStatus(internalError, 3), says: "ended"},
		"it waits for its turn and is dropped": {state: "accepted", cancels: 1, isNotRun: true},
		"it waits for its turn and the drop is only recorded": {state: "accepted", cancels: 1, isNotRun: true,
			cancelAnswer: `{"run_id":"run-1","state":"cancelled","started":false,"exit_code":null}`},
		"it waits for its turn and the cancel arrives late": {state: "accepted",
			cancelRefusals: repeatedStatus(internalError, 3), cancels: 4, isNotRun: true},
		"it waits for its turn and the cancel fails": {state: "accepted",
			cancelRefusals: repeatedStatus(internalError, 200), cancels: 41, says: "asking for up to 4 min more"},
		"each cancel takes half a minute to fail": {state: "accepted", askTakes: 30 * time.Second,
			cancelRefusals: repeatedStatus(internalError, 200), cancels: 9, says: "could not tell the workspace to drop"},
		"the cancel is refused": {state: "accepted", cancelRefusals: []int{http.StatusForbidden}, cancels: 1,
			says: "could not tell the workspace to drop"},
		"the workspace is gone when it is cancelled": {state: "accepted", cancelRefusals: []int{http.StatusNotFound},
			cancels: 1, says: "Workspace run not found"},
		"it started while the cancel was on its way": {state: "accepted", cancels: 1,
			cancelAnswer: `{"run_id":"run-1","state":"cancelled","started":true,"exit_code":null}`,
			says:         "had started and was told to stop"},
		"it ended while the cancel was on its way": {state: "accepted", cancels: 1,
			cancelAnswer: `{"run_id":"run-1","state":"finished","started":true,"exit_code":3}`, code: 3,
			says: "ended with exit 3"},
		"it was lost while the cancel was on its way": {state: "accepted", cancels: 1,
			cancelAnswer: `{"run_id":"run-1","state":"lost","started":null,"exit_code":null}`, says: "ended (lost)"},
		"the cancel's answer says nothing": {state: "accepted", cancels: 1, cancelAnswer: `{}`,
			says: "may still be running"},
	} {
		t.Run(name, func(t *testing.T) {
			environment := newExecTestEnv(t)
			tickExecClock(t, testCase.askTakes)
			environment.api.runStates["run-1"] = testCase.state
			environment.api.addStreams(func(writer http.ResponseWriter, _ *http.Request) {
				sseTestFrame(writer, "error", `{"message":"The run can no longer be followed."}`)
			})
			environment.api.runReadRefusals = testCase.readRefusals
			environment.api.cancelRefusals = testCase.cancelRefusals
			environment.api.cancelAnswer = testCase.cancelAnswer
			_, stderr, code := runExecCommand(t, context.Background(), "golangci-lint", "run")
			wantCode := max(testCase.code, 1)
			if testCase.isNotRun {
				wantCode = execExitNotRun
			}
			if code != wantCode || environment.notRunMarked() != testCase.isNotRun || !strings.Contains(stderr, testCase.says) {
				t.Fatalf("exit = %d marked %v, want %d and marked %v, and %q said; stderr:\n%s", code,
					environment.notRunMarked(), wantCode, testCase.isNotRun, testCase.says, stderr)
			}
			if environment.api.cancels != testCase.cancels {
				t.Fatalf("cancels = %d, want %d; stderr:\n%s", environment.api.cancels, testCase.cancels, stderr)
			}
			if starts := len(environment.api.runRequests); starts != 1 && testCase.state != "not_started" {
				t.Fatalf("the command was started %d times", starts)
			}
		})
	}
}

// The platform ends a stream without saying whether the command had started
// when it cannot tell at that moment.
func TestExecAsksWhetherACommandStartedWhenTheStreamDoesNotSay(t *testing.T) {
	for name, testCase := range map[string]struct {
		state         string
		ends          int
		printedBefore string
		readRefusals  []int
		isInterrupted bool
		starts        int
		code          int
	}{
		"it never started, so it is sent again": {state: "not_started", ends: 75, readRefusals: repeatedStatus(500, 3),
			starts: 2},
		"it ran":               {state: "finished", ends: 75, starts: 1, code: 75},
		"it was lost":          {state: "lost", ends: 2, starts: 1, code: 2},
		"it printed something": {state: "not_started", ends: 75, printedBefore: "abc", starts: 1, code: 75},
		"nobody can say, and it may never have started": {ends: 75, readRefusals: repeatedStatus(500, 200), starts: 1,
			code: 1},
		"nobody can say, and it passed": {ends: 0, readRefusals: repeatedStatus(500, 200), starts: 1},
		"nobody can say, and it failed": {ends: 2, readRefusals: repeatedStatus(500, 200), starts: 1, code: 2},
		"interrupted while asking": {ends: 75, readRefusals: repeatedStatus(500, 200), isInterrupted: true, starts: 1,
			code: 130},
	} {
		t.Run(name, func(t *testing.T) {
			environment := newExecTestEnv(t)
			environment.api.runStates["run-1"] = testCase.state
			environment.api.runReadRefusals = testCase.readRefusals
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if testCase.printedBefore != "" {
				environment.api.addStreams(streamOutput(testCase.printedBefore, "", nil, true))
			}
			environment.api.addStreams(func(writer http.ResponseWriter, _ *http.Request) {
				sseTestFrame(writer, "exit", fmt.Sprintf(`{"code":%d,"started":null}`, testCase.ends))
			}, streamOutput("", "", exitCode(0), true))
			if testCase.isInterrupted {
				execSleep = func(context.Context, time.Duration) bool {
					cancel()
					return false
				}
			}
			_, stderr, code := runExecCommand(t, ctx, "go", "test")
			if starts := len(environment.api.runRequests); code != testCase.code || starts != testCase.starts {
				t.Fatalf("exit = %d after %d starts, want %d after %d; stderr:\n%s", code, starts, testCase.code,
					testCase.starts, stderr)
			}
		})
	}
}

// Ctrl-C while the platform cannot answer stops the wait and the command,
// whatever is being asked.
func TestExecInterruptDuringAnOutage(t *testing.T) {
	const internalError = http.StatusInternalServerError
	isOver := func(writer http.ResponseWriter, _ *http.Request) {
		sseTestFrame(writer, "error", `{"message":"The run can no longer be followed."}`)
	}
	for name, testCase := range map[string]struct {
		streams     []func(http.ResponseWriter, *http.Request)
		connections int
	}{
		"the stream is refused":       {streamRefusals(internalError, 200), 5},
		"the run's state is not read": {[]func(http.ResponseWriter, *http.Request){isOver}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			environment := newExecTestEnv(t)
			environment.api.addStreams(streamOutput("abc", "", nil, true))
			environment.api.addStreams(testCase.streams...)
			environment.api.runReadRefusals = repeatedStatus(internalError, 200)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			pauses := 0
			execSleep = func(ctx context.Context, _ time.Duration) bool {
				if pauses++; pauses == 5 {
					cancel()
				}
				return ctx.Err() == nil
			}
			_, stderr, code := runExecCommand(t, ctx, "go", "test")
			if code != execExitInterrupted || environment.api.cancels != 1 || environment.notRunMarked() {
				t.Fatalf("exit = %d cancels = %d marked %v, want one cancel and 130; stderr:\n%s", code,
					environment.api.cancels, environment.notRunMarked(), stderr)
			}
			if connections := len(environment.api.streamQueries); connections != testCase.connections {
				t.Fatalf("stream connections = %d, want none after the interrupt", connections)
			}
		})
	}
}

// What a finished run left behind is still there when the platform answers
// again.
func TestExecBringsResultsBackThroughAnOutage(t *testing.T) {
	environment := newExecTestEnv(t)
	top := environment.repository.top
	writeTestFile(t, filepath.Join(top, "pkg", "a.go"), "package pkg\n\n// formatted\n")
	patch := gitTestOutput(t, top, "diff", "--binary") + "\n"
	gitTestOutput(t, top, "checkout", "--", "pkg/a.go")
	environment.api.exportBodies["patch"] = []byte(patch)
	environment.api.exportRefusals = repeatedStatus(http.StatusInternalServerError, 3)
	environment.api.addStreams(streamOutput("", "", exitCode(0), true))
	_, stderr, code := runExecCommand(t, context.Background(), "--apply", "--", "gofmt", "-w", "pkg")
	contents, _ := os.ReadFile(filepath.Join(top, "pkg", "a.go"))
	if code != 0 || !strings.Contains(string(contents), "// formatted") || len(environment.api.exportRequests) != 4 {
		t.Fatalf("exit = %d after %d asks, a.go = %q; stderr:\n%s", code, len(environment.api.exportRequests),
			contents, stderr)
	}
}

// A start that got a 500 may have been carried out, so it is not sent again.
func TestExecSendsAStartThatGotA500Once(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.startFailStatus = http.StatusInternalServerError
	_, stderr, _ := runExecCommand(t, context.Background(), "go", "test")
	if starts := len(environment.api.runRequests); starts != 1 {
		t.Fatalf("the command was started %d times; stderr:\n%s", starts, stderr)
	}
}

func TestExecAsksOnceForAStreamThatIsRefused(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusBadRequest, http.StatusUnauthorized} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			environment := newExecTestEnv(t)
			environment.api.runStates["run-1"] = "finished"
			environment.api.addStreams(streamOutput("abc", "", nil, true))
			environment.api.addStreams(streamRefusals(status, 20)...)
			_, stderr, code := runExecCommand(t, context.Background(), "go", "test")
			if code != 1 || len(environment.api.streamQueries) != 2 {
				t.Fatalf("exit = %d after %d connections, want 1 after 2; stderr:\n%s", code,
					len(environment.api.streamQueries), stderr)
			}
		})
	}
}

// What is asked for again depends on what asking twice can do: nothing for a
// read or a cancel, a second pack for an export, a second run for a start.
func TestWhatIsAskedAgainDependsOnWhatItDoes(t *testing.T) {
	refusal := func(status int, code string) error {
		return &client.WorkspaceAPIError{StatusCode: status, Code: code, IsPlatformAnswer: code != ""}
	}
	type answers struct{ read, export, anyCall bool }
	for name, testCase := range map[string]struct {
		refusal error
		isAsked answers
	}{
		"internal error":      {refusal(http.StatusInternalServerError, ""), answers{read: true, export: true}},
		"bad gateway":         {refusal(http.StatusBadGateway, ""), answers{true, true, true}},
		"workspace refused":   {refusal(http.StatusBadGateway, "its own detail"), answers{read: true, anyCall: true}},
		"cluster offline":     {refusal(http.StatusServiceUnavailable, "CLUSTER_OFFLINE"), answers{true, true, true}},
		"agent out of time":   {refusal(http.StatusServiceUnavailable, "AGENT_TIMEOUT"), answers{read: true, anyCall: true}},
		"unavailable":         {refusal(http.StatusServiceUnavailable, ""), answers{true, true, true}},
		"gateway out of time": {refusal(http.StatusGatewayTimeout, ""), answers{read: true, anyCall: true}},
		"not ready":           {refusal(http.StatusConflict, "WORKSPACE_NOT_READY"), answers{read: true, anyCall: true}},
		"not found":           {refusal(http.StatusNotFound, ""), answers{}},
		"bad request":         {refusal(http.StatusBadRequest, ""), answers{}},
		"token refused":       {client.ErrUnauthorized, answers{}},
		"permission refused":  {&client.PermissionDeniedError{}, answers{}},
		"interrupted":         {context.Canceled, answers{}},
		"connection dropped":  {errors.New("connection reset by peer"), answers{read: true, anyCall: true}},
	} {
		isAsked := answers{read: isPassingReadError(testCase.refusal), export: isPassingExportError(testCase.refusal),
			anyCall: isTransientWorkspaceError(testCase.refusal)}
		if isAsked != testCase.isAsked {
			t.Errorf("%s: asked again = %+v, want %+v", name, isAsked, testCase.isAsked)
		}
	}
}

func TestExecResendsTheWholeHistoryOn197(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.addStreams(streamOutput("", "", exitCode(0), true))
	if _, stderr, code := runExecCommand(t, context.Background(), "true"); code != 0 {
		t.Fatalf("first run exit = %d; stderr:\n%s", code, stderr)
	}
	writeTestFile(t, filepath.Join(environment.repository.top, "pkg", "c.go"), "package pkg\n\nvar C = 3\n")
	environment.api.addStreams(
		streamOutput("", "", exitCode(execExitNeedsFull), false),
		streamOutput("done\n", "", exitCode(0), true),
	)
	stdout, stderr, code := runExecCommand(t, context.Background(), "true")
	if code != 0 || stdout != "done\n" {
		t.Fatalf("exit = %d stdout %q; stderr:\n%s", code, stdout, stderr)
	}
	sizes := []float64{}
	for _, request := range environment.api.bundleRequests {
		sizes = append(sizes, request["size_bytes"].(float64))
	}
	if len(sizes) != 3 || sizes[2] <= sizes[1] {
		t.Fatalf("bundle sizes = %v, want full, thin, then full again (larger than the thin one)", sizes)
	}
	if environment.notRunMarked() {
		t.Fatal("the resend ran the command, so nothing may fall back")
	}
}

func TestExecIsNotRunWhenRefusedBeforeItStarts(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.startFailStatus = http.StatusBadRequest
	environment.api.startFailBody = `{"detail":"FOO cannot be forwarded."}`
	_, stderr, code := runExecCommand(t, context.Background(), "go", "test")
	if code != execExitNotRun || !environment.notRunMarked() {
		t.Fatalf("exit = %d, marked %v; want 196 and the not-run file", code, environment.notRunMarked())
	}
	if !strings.Contains(stderr, "FOO cannot be forwarded.") {
		t.Fatalf("stderr = %q, want the platform's reason", stderr)
	}
	if len(environment.api.runRequests) != 1 {
		t.Fatalf("a refusal was retried %d times", len(environment.api.runRequests))
	}
	if lines := environment.logLines(t); len(lines) != 1 || !strings.Contains(lines[0], "\trc=196\tmode=not-run/api\t") {
		t.Fatalf("log = %q", lines)
	}
}

func TestExecIsNotRunWhenTheAPIIsUnreachable(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.server.Close()
	_, stderr, code := runExecCommand(t, context.Background(), "go", "test")
	if code != execExitNotRun || !environment.notRunMarked() {
		t.Fatalf("exit = %d, marked %v; stderr:\n%s", code, environment.notRunMarked(), stderr)
	}
	if !strings.Contains(stderr, "retrying") {
		t.Fatalf("stderr = %q, want the retry before giving up", stderr)
	}
}

func TestExecRetriesAPassingAgentTimeout(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.upFailures = 1
	environment.api.addStreams(streamOutput("", "", exitCode(0), true))
	if _, stderr, code := runExecCommand(t, context.Background(), "go", "test"); code != 0 {
		t.Fatalf("exit = %d; stderr:\n%s", code, stderr)
	}
}

func TestExecIsNotRunOutsideAGitWorktree(t *testing.T) {
	environment := newExecTestEnv(t)
	chdirOutsideGitDiscovery(t, environment.repository.top)
	_, stderr, code := runExecCommand(t, context.Background(), "go", "test")
	if code != execExitNotRun || !environment.notRunMarked() || !strings.Contains(stderr, "not inside a git worktree") {
		t.Fatalf("exit = %d, marked %v, stderr %q", code, environment.notRunMarked(), stderr)
	}
}

func TestExecWaitsForAProvisioningWorkspace(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.upStatus = client.WorkspaceStatusProvisioning
	environment.api.getStatuses = []string{client.WorkspaceStatusProvisioning, client.WorkspaceStatusProvisioning,
		client.WorkspaceStatusReady}
	environment.api.progressMessage = "Waiting for a node: 0/1 nodes are available: 1 Insufficient memory."
	environment.api.addStreams(streamOutput("", "", exitCode(0), true))
	_, stderr, code := runExecCommand(t, context.Background(), "go", "test")
	if code != 0 || !strings.Contains(stderr, "bringing up the default workspace") {
		t.Fatalf("exit = %d; stderr:\n%s", code, stderr)
	}
	// The same message on three reads is printed once.
	if strings.Count(stderr, "still provisioning: Waiting for a node: 0/1 nodes are available: 1 Insufficient memory.") != 1 {
		t.Fatalf("the progress message was not printed exactly once; stderr:\n%s", stderr)
	}
}

func TestExecIsNotRunWhenTheWorkspaceFailed(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.upStatus = client.WorkspaceStatusFailed
	_, stderr, code := runExecCommand(t, context.Background(), "go", "test")
	if code != execExitNotRun || !strings.Contains(stderr, "preflight failed: no bash") {
		t.Fatalf("exit = %d; stderr:\n%s", code, stderr)
	}
}

func TestExecInterruptStopsTheRemoteCommand(t *testing.T) {
	environment := newExecTestEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	environment.api.addStreams(func(writer http.ResponseWriter, request *http.Request) {
		sseTestFrame(writer, "stdout", base64.StdEncoding.EncodeToString([]byte("working\n")))
		writer.(http.Flusher).Flush()
		cancel()
		select {
		case <-request.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
	_, stderr, code := runExecCommand(t, ctx, "go", "test")
	if code != execExitInterrupted {
		t.Fatalf("exit = %d, want 130; stderr:\n%s", code, stderr)
	}
	if environment.api.cancels != 1 || environment.notRunMarked() {
		t.Fatalf("cancels = %d, marked %v", environment.api.cancels, environment.notRunMarked())
	}
}

func TestExecApplyBringsTheChangesBack(t *testing.T) {
	environment := newExecTestEnv(t)
	top := environment.repository.top
	writeTestFile(t, filepath.Join(top, "pkg", "a.go"), "package pkg\n\n// formatted\n")
	patch := gitTestOutput(t, top, "diff", "--binary") + "\n"
	gitTestOutput(t, top, "checkout", "--", "pkg/a.go")
	environment.api.exportBodies["patch"] = []byte(patch)
	environment.api.addStreams(streamOutput("", "", exitCode(0), true))

	_, stderr, code := runExecCommand(t, context.Background(), "--apply", "--", "gofmt", "-w", "pkg")
	if code != 0 {
		t.Fatalf("exit = %d; stderr:\n%s", code, stderr)
	}
	if !environment.api.runRequests[0].Apply || environment.api.exportRequests[0].Kind != "patch" {
		t.Fatalf("run %+v export %+v", environment.api.runRequests[0], environment.api.exportRequests)
	}
	contents, _ := os.ReadFile(filepath.Join(top, "pkg", "a.go"))
	if !strings.Contains(string(contents), "// formatted") || !strings.Contains(stderr, "applied the workspace's changes (1 file(s))") {
		t.Fatalf("a.go = %q; stderr:\n%s", contents, stderr)
	}

	// A patch that no longer applies is kept, and the run reports failure.
	environment.api.exportBodies["patch"] = []byte("diff --git a/missing.go b/missing.go\n--- a/missing.go\n+++ b/missing.go\n@@ -1 +1 @@\n-old\n+new\n")
	environment.api.addStreams(streamOutput("", "", exitCode(0), true))
	_, stderr, code = runExecCommand(t, context.Background(), "--apply", "--", "gofmt", "-w", "pkg")
	if code != 1 {
		t.Fatalf("exit = %d, want 1 for changes that did not apply; stderr:\n%s", code, stderr)
	}
	kept := filepath.Join(top, ".git", "ankra-exec-unapplied-run-2.patch")
	if _, statError := os.Stat(kept); statError != nil || !strings.Contains(stderr, kept) {
		t.Fatalf("the unapplied patch was not kept at %s: %v; stderr:\n%s", kept, statError, stderr)
	}
}

func tarGz(t *testing.T, entries []tar.Header, contents map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzipWriter := gzip.NewWriter(&buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	for _, header := range entries {
		header := header
		body := contents[header.Name]
		header.Size = int64(len(body))
		if header.Typeflag != tar.TypeReg {
			header.Size = 0
		}
		if writeError := tarWriter.WriteHeader(&header); writeError != nil {
			t.Fatal(writeError)
		}
		if header.Typeflag == tar.TypeReg {
			_, _ = tarWriter.Write([]byte(body))
		}
	}
	_ = tarWriter.Close()
	_ = gzipWriter.Close()
	return buffer.Bytes()
}

func TestExecFetchReplacesTheDirectoriesWhateverTheExitCode(t *testing.T) {
	environment := newExecTestEnv(t)
	top := environment.repository.top
	writeTestFile(t, filepath.Join(top, "test-results", "stale.txt"), "old run\n")
	environment.api.exportBodies["dirs"] = tarGz(t, []tar.Header{
		{Name: "test-results/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "test-results/trace.zip", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: "test-results/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
		{Name: "../escape.txt", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: "elsewhere.txt", Typeflag: tar.TypeReg, Mode: 0o644},
	}, map[string]string{"test-results/trace.zip": "trace", "../escape.txt": "x", "elsewhere.txt": "y"})
	environment.api.addStreams(streamOutput("", "1 failed\n", exitCode(1), true))

	_, stderr, code := runExecCommand(t, context.Background(), "--kind", "playwright", "--fetch", "test-results",
		"--fetch", "../outside", "--", "pnpm", "test:e2e")
	if code != 1 {
		t.Fatalf("exit = %d, want the remote 1; stderr:\n%s", code, stderr)
	}
	if exports := environment.api.exportRequests; len(exports) != 1 || exports[0].Kind != "dirs" ||
		strings.Join(exports[0].Paths, ",") != "test-results" {
		t.Fatalf("exports = %+v, want the one usable directory", exports)
	}
	if _, statError := os.Stat(filepath.Join(top, "test-results", "stale.txt")); statError == nil {
		t.Fatal("the local directory was not replaced")
	}
	if contents, _ := os.ReadFile(filepath.Join(top, "test-results", "trace.zip")); string(contents) != "trace" {
		t.Fatalf("trace.zip = %q", contents)
	}
	for _, unwanted := range []string{filepath.Join(top, "test-results", "link"), filepath.Join(filepath.Dir(top), "escape.txt"),
		filepath.Join(top, "elsewhere.txt")} {
		if _, statError := os.Lstat(unwanted); statError == nil {
			t.Fatalf("%s was extracted", unwanted)
		}
	}
	if !strings.Contains(stderr, "copied back test-results") {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestExecCheckAnswersAndCaches(t *testing.T) {
	environment := newExecTestEnv(t)
	if _, _, code := runExecCommand(t, context.Background(), "--check"); code != 0 {
		t.Fatalf("--check = %d, want 0 for a connected repository", code)
	}
	requests := environment.api.requests
	if _, _, code := runExecCommand(t, context.Background(), "--check", "--kind", "go"); code != 0 {
		t.Fatalf("cached --check = %d", code)
	}
	if environment.api.requests != requests {
		t.Fatalf("the cached --check asked the platform again (%d -> %d requests)", requests, environment.api.requests)
	}
	if environment.notRunMarked() {
		t.Fatal("--check created the not-run file")
	}
}

func TestExecCheckRefusesAnUnconnectedRepository(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.repositories = nil
	if _, _, code := runExecCommand(t, context.Background(), "--check"); code != 1 {
		t.Fatalf("--check = %d, want 1", code)
	}
}

func TestExecCheckRefusesWithoutTheWorkspacesPermission(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.listStatus = http.StatusForbidden
	if _, _, code := runExecCommand(t, context.Background(), "--check"); code != 1 {
		t.Fatalf("--check = %d, want 1", code)
	}
}

func TestExecWithoutACommandIsAUsageError(t *testing.T) {
	newExecTestEnv(t)
	if _, _, code := runExecCommand(t, context.Background()); code != exitUsage {
		t.Fatalf("exit = %d, want %d", code, exitUsage)
	}
}

func TestFormatExecLogLine(t *testing.T) {
	line := formatExecLogLine(time.Date(2026, 10, 9, 8, 7, 6, 0, time.UTC), "acme/shop", "ws-1", 0,
		"remote/api", 1234, 2500*time.Millisecond, []string{"go", "test", "./..."})
	want := "2026-10-09T08:07:06Z\trepo=acme/shop\tpod=ws-1\trc=0\tmode=remote/api\tbundle_bytes=1234\twall_ms=2500\tcmd=go\n"
	if line != want {
		t.Fatalf("line = %q\nwant  %q", line, want)
	}
}

// The log outlives the run, so it carries the program's name and nothing an
// argument could hold.
func TestExecLogProgramNameLeavesOutEveryArgument(t *testing.T) {
	for name, testCase := range map[string]struct {
		argv []string
		want string
	}{
		"a program and its arguments":      {[]string{"curl", "-H", "Authorization: Bearer token-value", "https://example.com"}, "curl"},
		"a path to the program":            {[]string{"/usr/local/bin/psql", "postgres://user:password-value@host/db"}, "psql"},
		"a whole command line as one word": {[]string{"deploy --token token-value"}, "deploy"},
		"an assignment before the program": {[]string{"API_TOKEN=token-value", "make", "test"}, ""},
		"an assignment inside one word":    {[]string{"API_TOKEN=token-value make test"}, ""},
		"a very long name":                 {[]string{strings.Repeat("x", 300)}, strings.Repeat("x", execLogProgramNameLimit)},
		"no command":                       {nil, ""},
		"an empty first word":              {[]string{"  "}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := execLogProgramName(testCase.argv); got != testCase.want {
				t.Fatalf("program name = %q, want %q", got, testCase.want)
			}
			line := formatExecLogLine(time.Unix(0, 0), "a/b", "", 0, "remote/api", 0, 0, testCase.argv)
			if strings.Contains(line, "value") {
				t.Fatalf("log line carries an argument: %q", line)
			}
		})
	}
}

func runWorkspaceCommand(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(stderr)
	rootCmd.SetIn(strings.NewReader(""))
	rootCmd.SetArgs(append([]string{"workspace"}, args...))
	workspaceCommand, _, _ := rootCmd.Find([]string{"workspace"})
	resetTreeFlags(t, workspaceCommand.Commands()...)
	t.Cleanup(func() {
		resetTreeFlags(t, workspaceCommand.Commands()...)
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetIn(nil)
	})
	executeError := rootCmd.Execute()
	if executeError != nil {
		_, _ = fmt.Fprintln(stderr, executeError)
	}
	return stdout.String(), stderr.String(), exitCodeFor(executeError)
}

func TestWorkspaceUpWaitsUntilReady(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.upStatus = client.WorkspaceStatusProvisioning
	environment.api.getStatuses = []string{client.WorkspaceStatusProvisioning, client.WorkspaceStatusReady}
	environment.api.progressMessage = `Pulling: Pulling image "golang:1.26"`
	shrinkWorkspacePollInterval(t)
	stdout, stderr, code := runWorkspaceCommand(t, "up", "--wait")
	if code != 0 || !strings.Contains(stdout, "Status:      ready") || !strings.Contains(stderr, "was created") {
		t.Fatalf("exit = %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if strings.Count(stdout+stderr, `  Pulling: Pulling image "golang:1.26"`) != 1 {
		t.Fatalf("the progress message was not printed exactly once\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
	}
}

func TestWorkspaceUpReportsAFailedWorkspace(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.upStatus = client.WorkspaceStatusFailed
	_, stderr, code := runWorkspaceCommand(t, "up", "-o", "json")
	if code != exitError || !strings.Contains(stderr, "preflight failed") {
		t.Fatalf("exit = %d; stderr:\n%s", code, stderr)
	}
}

func TestWorkspaceStatusAndDown(t *testing.T) {
	environment := newExecTestEnv(t)
	stdout, stderr, code := runWorkspaceCommand(t, "status", "-o", "json")
	if code != 0 {
		t.Fatalf("status exit = %d; stderr:\n%s", code, stderr)
	}
	var listed []client.Workspace
	if decodeError := json.Unmarshal([]byte(stdout), &listed); decodeError != nil || len(listed) != 1 || listed[0].ID != "ws-1" {
		t.Fatalf("status output = %s (%v)", stdout, decodeError)
	}
	if _, _, code = runWorkspaceCommand(t, "down"); code != exitCancelled || len(environment.api.deleted) != 0 {
		t.Fatalf("an unconfirmed down = %d, deleted %v", code, environment.api.deleted)
	}
	stdout, stderr, code = runWorkspaceCommand(t, "down", "--yes")
	if code != 0 || len(environment.api.deleted) != 1 || !strings.Contains(stdout, "is destroyed") {
		t.Fatalf("down exit = %d deleted %v\nstdout %s\nstderr %s", code, environment.api.deleted, stdout, stderr)
	}
	environment.api.repositories = nil
	if _, stderr, code = runWorkspaceCommand(t, "status"); code != exitNotFound ||
		!strings.Contains(stderr, "not connected to Ankra Pipelines") {
		t.Fatalf("status of an unconnected repository = %d; stderr:\n%s", code, stderr)
	}
}

func shrinkWorkspacePollInterval(t *testing.T) {
	t.Helper()
	original := workspacePollInterval
	workspacePollInterval = 10 * time.Millisecond
	t.Cleanup(func() { workspacePollInterval = original })
}

func TestExecSettlesARunThePlatformCannotFollow(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.runStates["run-1"] = "finished"
	environment.api.addStreams(func(writer http.ResponseWriter, _ *http.Request) {
		sseTestFrame(writer, "stdout", base64.StdEncoding.EncodeToString([]byte("partial\n")))
		sseTestFrame(writer, "error", `{"message":"The run's files are no longer in the workspace.","state":"lost"}`)
	})
	stdout, stderr, code := runExecCommand(t, context.Background(), "go", "test")
	// The run answers finished with no exit code here, and it printed output,
	// so it started: no fallback, a failure exit, and the reason said.
	if code != 1 || stdout != "partial\n" || environment.notRunMarked() ||
		!strings.Contains(stderr, "no longer in the workspace") {
		t.Fatalf("exit = %d stdout %q marked %v; stderr:\n%s", code, stdout, environment.notRunMarked(), stderr)
	}
	if len(environment.api.streamQueries) != 1 {
		t.Fatalf("an error frame was retried: %q", environment.api.streamQueries)
	}
}

// A run the platform settled without an exit code carries why when it knows
// (an out-of-memory kill names the limit to raise); the client says it even
// when it learned the end from the run's record rather than the stream.
func TestExecSaysWhyARunEndedWithoutAnExitCode(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.runStates["run-1"] = "lost"
	environment.api.runMessages["run-1"] = "The command ran out of memory: the workspace's limit is 8Gi; raise resources.memory."
	environment.api.addStreams(func(writer http.ResponseWriter, _ *http.Request) {
		sseTestFrame(writer, "stdout", base64.StdEncoding.EncodeToString([]byte("partial\n")))
		sseTestFrame(writer, "error", `{"message":"The run's files are no longer in the workspace.","state":"lost"}`)
	})
	_, stderr, code := runExecCommand(t, context.Background(), "go", "test")
	if code != 1 || !strings.Contains(stderr, "ran out of memory: the workspace's limit is 8Gi") {
		t.Fatalf("exit = %d; stderr:\n%s", code, stderr)
	}
}

func TestExecFallsBackWhenNothingProvesTheRunStarted(t *testing.T) {
	environment := newExecTestEnv(t)
	environment.api.runStates["run-1"] = "accepted"
	environment.api.addStreams(func(writer http.ResponseWriter, _ *http.Request) {
		sseTestFrame(writer, "error", `{"message":"The run's files are no longer in the workspace."}`)
	})
	_, stderr, code := runExecCommand(t, context.Background(), "go", "test")
	if code != execExitNotRun || !environment.notRunMarked() || environment.api.cancels != 1 {
		t.Fatalf("exit = %d marked %v cancels %d; stderr:\n%s", code, environment.notRunMarked(),
			environment.api.cancels, stderr)
	}
}

func TestExecFetchKeepsTheLocalDirectoryWhenTheArchiveIsBroken(t *testing.T) {
	environment := newExecTestEnv(t)
	top := environment.repository.top
	writeTestFile(t, filepath.Join(top, "test-results", "previous.txt"), "keep me\n")
	environment.api.exportBodies["dirs"] = []byte("not a gzip stream")
	environment.api.addStreams(streamOutput("", "", exitCode(0), true))
	_, stderr, code := runExecCommand(t, context.Background(), "--fetch", "test-results", "--", "pnpm", "test")
	if code != 0 {
		t.Fatalf("exit = %d; stderr:\n%s", code, stderr)
	}
	if contents, _ := os.ReadFile(filepath.Join(top, "test-results", "previous.txt")); string(contents) != "keep me\n" {
		t.Fatalf("the local results were lost: %q; stderr:\n%s", contents, stderr)
	}
	if !strings.Contains(stderr, "the local ones are unchanged") {
		t.Fatalf("stderr = %q", stderr)
	}
	leftovers, _ := filepath.Glob(filepath.Join(top, ".git", "ankra-exec-fetch-*"))
	if len(leftovers) != 0 {
		t.Fatalf("staging directories left behind: %v", leftovers)
	}
}
