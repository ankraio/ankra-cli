package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"ankra/internal/client"
)

const nodeOperationsPath = "/api/v1/clusters/" + testClusterID + "/nodes"

const (
	provisionedNodeID = "0b7c4d01-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	nodeOperationID   = "0b7c4d02-5f6a-4b8c-9d0e-1f2a3b4c5d6e"

	nodeEnvelopeJSON     = `"cluster_id":"` + testClusterID + `","cluster_kind":"hetzner","family":"provisioned"`
	provisionedNodeJSON  = `{"name":"workers-1","id":"` + provisionedNodeID + `","server_name":"prod-workers-1","role":"worker","node_group":"workers","state":"up","kubernetes_ready":"not_ready","kubernetes_version":"v1.33.4","availability_zone":"fsn1-dc14","availability_zone_source":"requested"}`
	provisionedNodePath  = nodeOperationsPath + "/workers-1"
	provisionedNodeReply = `{` + nodeEnvelopeJSON + `,"node":` + provisionedNodeJSON + `,"detail":{"id":"` + provisionedNodeID + `","name":"workers-1","definition":{"server_type":"cx33"}}}`
)

type nodeReply struct {
	status int
	body   string
}

// nodeOperationsServer answers the cluster-keyed node routes. A path with
// several replies answers them in turn and then repeats the last one.
type nodeOperationsServer struct {
	mutex    sync.Mutex
	replies  map[string][]nodeReply
	requests []string
}

func (server *nodeOperationsServer) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	server.mutex.Lock()
	key := request.Method + " " + request.URL.EscapedPath()
	server.requests = append(server.requests, key)
	queue := server.replies[key]
	if len(queue) > 1 {
		server.replies[key] = queue[1:]
	}
	server.mutex.Unlock()
	writer.Header().Set("Content-Type", "application/json")
	if len(queue) == 0 {
		writer.WriteHeader(http.StatusNotFound)
		_, _ = writer.Write([]byte(`{"detail":"Not Found"}`))
		return
	}
	writer.WriteHeader(queue[0].status)
	_, _ = writer.Write([]byte(queue[0].body))
}

func (server *nodeOperationsServer) count(key string) int {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	counted := 0
	for _, request := range server.requests {
		if request == key {
			counted++
		}
	}
	return counted
}

type nodeCommandRun struct {
	stdout, stderr string
	err            error
}

func startNodeOperationsServer(t *testing.T, replies map[string][]nodeReply) *nodeOperationsServer {
	t.Helper()
	recorder := &nodeOperationsServer{replies: replies}
	server := httptest.NewServer(recorder)
	t.Cleanup(server.Close)
	setMockClient(t, client.New("test-token", server.URL))
	previousInterval := clusterNodeReadPollInterval
	clusterNodeReadPollInterval = time.Millisecond
	t.Cleanup(func() { clusterNodeReadPollInterval = previousInterval })
	return recorder
}

// runNodeCommand runs `ankra cluster nodes <arguments>` with input on stdin.
func runNodeCommand(t *testing.T, input string, arguments ...string) nodeCommandRun {
	t.Helper()
	resetConfirmFlag(t, clusterNodesCmd.Commands()...)
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(stderr)
	rootCmd.SetIn(strings.NewReader(input))
	t.Cleanup(func() { rootCmd.SetIn(nil) })
	rootCmd.SetArgs(append([]string{"cluster", "nodes"}, arguments...))
	var runError error
	// The shared record rendering (printNodeRecord) writes to os.Stdout.
	printed := captureStdout(t, func() { runError = rootCmd.Execute() })
	return nodeCommandRun{stdout: stdout.String() + printed, stderr: stderr.String(), err: runError}
}

func requireTexts(t *testing.T, name string, got string, wanted ...string) {
	t.Helper()
	for _, want := range wanted {
		if !strings.Contains(got, want) {
			t.Errorf("%s lacks %q:\n%s", name, want, got)
		}
	}
}

func requireExit(t *testing.T, run nodeCommandRun, want int) {
	t.Helper()
	if got := exitCodeFor(run.err); got != want {
		t.Fatalf("exit %d, want %d (error %v)\nstdout: %s\nstderr: %s", got, want, run.err, run.stdout, run.stderr)
	}
}

func TestClusterNodesListShowsReadinessAndLeavesOutEmptyColumns(t *testing.T) {
	startNodeOperationsServer(t, map[string][]nodeReply{"GET " + nodeOperationsPath: {{200, `{` + nodeEnvelopeJSON + `,"nodes":[` +
		provisionedNodeJSON + `,{"name":"gateway","state":"up","role":"bastion","kubernetes_ready":null},` +
		`{"name":"workers-2","state":"","kubernetes_ready":"unknown"}]}`}}})

	run := runNodeCommand(t, "", "list", testClusterID)
	requireExit(t, run, exitOK)
	lines := strings.Split(run.stdout, "\n")
	if strings.Contains(lines[0], "PUBLIC_IP") || strings.Contains(lines[0], "SERVER") {
		t.Errorf("a column no node has a value for must be left out: %s", lines[0])
	}
	readyColumn := strings.Index(lines[0], "READY")
	for index, want := range []string{"not ready ", "- ", "unknown"} {
		if row := lines[index+1]; !strings.HasPrefix(row[readyColumn:], want) {
			t.Errorf("row %d READY, want %q: %s", index+1, want, row)
		}
	}
	requireTexts(t, "the table", run.stdout, provisionedNodeID, "v1.33.4", "fsn1-dc14*", "the provider has not confirmed it")
	if stateColumn := strings.Index(lines[0], "STATE"); !strings.HasPrefix(lines[3][stateColumn:], "unknown") {
		t.Errorf("a state nobody reported must read unknown: %s", lines[3])
	}
}

func TestClusterNodesListJSONIsThePlatformsAnswer(t *testing.T) {
	startNodeOperationsServer(t, map[string][]nodeReply{"GET " + nodeOperationsPath: {{200,
		`{` + nodeEnvelopeJSON + `,"nodes":[{"name":"workers-1","state":"up","kubernetes_ready":"unknown","added_later":7}]}`}}})

	run := runNodeCommand(t, "", "list", testClusterID, "-o", "json")
	requireExit(t, run, exitOK)
	var document struct {
		Family string           `json:"family"`
		Nodes  []map[string]any `json:"nodes"`
	}
	if decodeError := json.Unmarshal([]byte(run.stdout), &document); decodeError != nil {
		t.Fatalf("stdout must be the document alone: %v\n%s", decodeError, run.stdout)
	}
	if document.Family != "provisioned" || document.Nodes[0]["kubernetes_ready"] != "unknown" || document.Nodes[0]["added_later"] != float64(7) {
		t.Errorf("document = %+v", document)
	}
}

func TestClusterNodesListOfNoNodes(t *testing.T) {
	startNodeOperationsServer(t, map[string][]nodeReply{"GET " + nodeOperationsPath: {{200, `{` + nodeEnvelopeJSON + `,"nodes":[]}`}}})
	run := runNodeCommand(t, "", "list", testClusterID)
	requireExit(t, run, exitOK)
	requireTexts(t, "stdout", run.stdout, "No nodes found.")
}

func TestClusterNodesGetShowsTheNodeAndItsRecord(t *testing.T) {
	startNodeOperationsServer(t, map[string][]nodeReply{"GET " + provisionedNodePath: {{200, provisionedNodeReply}}})
	run := runNodeCommand(t, "", "get", testClusterID, "workers-1")
	requireExit(t, run, exitOK)
	requireTexts(t, "stdout", run.stdout, "Node: workers-1", "not ready", "prod-workers-1", provisionedNodeID,
		"fsn1-dc14 (requested; the provider has not confirmed it)", "cx33")
}

func TestClusterNodesGetOfAManagedNodeHasNoRecord(t *testing.T) {
	startNodeOperationsServer(t, map[string][]nodeReply{"GET " + provisionedNodePath: {{200, `{` + nodeEnvelopeJSON +
		`,"node":{"name":"workers-1","server_id":"srv-9","state":"running","kubernetes_ready":"unknown"},"detail":null}`}}})
	run := runNodeCommand(t, "", "get", testClusterID, "workers-1")
	requireExit(t, run, exitOK)
	requireTexts(t, "stdout", run.stdout, "srv-9", "Ready:         unknown")
	if strings.Contains(run.stdout, "Definition") {
		t.Errorf("a managed node has no platform record: %s", run.stdout)
	}
}

func TestClusterNodesRestartAsksAndADeclineRestartsNothing(t *testing.T) {
	recorder := startNodeOperationsServer(t, map[string][]nodeReply{"GET " + provisionedNodePath: {{200, provisionedNodeReply}}})
	run := runNodeCommand(t, "n\n", "restart", testClusterID, "workers-1")
	requireExit(t, run, exitCancelled)
	requireTexts(t, "the question", run.stderr, `Restart node "workers-1"`, "power-cycles server prod-workers-1", "[y/N]")
	for _, request := range recorder.requests {
		if strings.HasPrefix(request, "POST") {
			t.Errorf("a declined restart sent %s", request)
		}
	}
}

func TestClusterNodesRestartSendsTheNodeThatWasShown(t *testing.T) {
	restart := "POST " + nodeOperationsPath + "/" + provisionedNodeID + "/restart"
	for _, testCase := range []struct {
		name, input string
		arguments   []string
	}{
		{"confirmed", "y\n", []string{"restart", testClusterID, "workers-1"}},
		{"--yes", "", []string{"restart", testClusterID, "workers-1", "--yes"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := startNodeOperationsServer(t, map[string][]nodeReply{
				"GET " + provisionedNodePath: {{200, provisionedNodeReply}},
				restart: {{200, `{` + nodeEnvelopeJSON + `,"node":"workers-1","node_id":"` + provisionedNodeID +
					`","server_id":null,"operation_id":"` + nodeOperationID + `","provider_operation_id":null,"status":"scheduled"}`}},
			})
			run := runNodeCommand(t, testCase.input, testCase.arguments...)
			requireExit(t, run, exitOK)
			if recorder.count(restart) != 1 {
				t.Fatalf("requests = %v, want one %s", recorder.requests, restart)
			}
			requireTexts(t, "stdout", run.stdout, "workers-1", "server prod-workers-1", "scheduled",
				"ankra cluster operations list "+nodeOperationID+" --cluster "+testClusterID)
		})
	}
}

func TestClusterNodesRestartOfAManagedNodeNamesItByName(t *testing.T) {
	restart := "POST " + provisionedNodePath + "/restart"
	startNodeOperationsServer(t, map[string][]nodeReply{
		"GET " + provisionedNodePath: {{200, `{` + nodeEnvelopeJSON + `,"node":{"name":"workers-1","server_id":"srv-9","state":"running"},"detail":null}`}},
		restart: {{200, `{` + nodeEnvelopeJSON + `,"node":"workers-1","node_id":null,"server_id":"srv-9","operation_id":"` +
			nodeOperationID + `","provider_operation_id":"provider-4","status":"restarting"}`}},
	})
	run := runNodeCommand(t, "", "restart", testClusterID, "workers-1", "--yes")
	requireExit(t, run, exitOK)
	requireTexts(t, "stdout", run.stdout, "server srv-9", "restarting", "provider-4")
}

func TestClusterNodesConsoleKeepsAskingWhileTheReadRuns(t *testing.T) {
	console := "GET " + provisionedNodePath + "/console"
	running := nodeReply{200, `{` + nodeEnvelopeJSON + `,"node":"workers-1","status":"running","operation_id":"` + nodeOperationID + `","console":null,"is_truncated":null}`}
	completed := nodeReply{200, `{` + nodeEnvelopeJSON + `,"node":"workers-1","status":"completed","operation_id":"` + nodeOperationID + `","console":"one\ntwo\nthree\n","is_truncated":false}`}
	recorder := startNodeOperationsServer(t, map[string][]nodeReply{console: {running, running, completed}})

	run := runNodeCommand(t, "", "console", testClusterID, "workers-1")
	requireExit(t, run, exitOK)
	if run.stdout != "one\ntwo\nthree\n" || recorder.count(console) != 3 {
		t.Errorf("stdout %q after %d reads, want the console alone after 3", run.stdout, recorder.count(console))
	}
	if strings.Count(run.stderr, "Still running (operation "+nodeOperationID+")") != 1 {
		t.Errorf("the wait must be said once on stderr: %q", run.stderr)
	}

	startNodeOperationsServer(t, map[string][]nodeReply{console: {completed}})
	shortened := runNodeCommand(t, "", "console", testClusterID, "workers-1", "--lines", "1", "-o", "json")
	requireExit(t, shortened, exitOK)
	var document client.ClusterNodeConsoleResult
	if decodeError := json.Unmarshal([]byte(shortened.stdout), &document); decodeError != nil {
		t.Fatalf("stdout must be the document alone: %v\n%s", decodeError, shortened.stdout)
	}
	if stringValue(document.Console) != "three\n" || document.TailedToLines != 1 || document.IsTruncated == nil || !*document.IsTruncated {
		t.Errorf("--lines 1 must carry the newest line and say it was shortened: %s", shortened.stdout)
	}
}

func TestClusterNodesConsoleWithoutOutputIsNotAnEmptyConsole(t *testing.T) {
	console := "GET " + provisionedNodePath + "/console"
	for body, want := range map[string]string{
		`"console":null,"is_truncated":null`: "is unknown",
		`"console":"","is_truncated":false`:  "The console is empty.",
		`"console":"x","is_truncated":null`:  "is unknown",
		`"console":"x","is_truncated":true`:  "it holds older output",
	} {
		startNodeOperationsServer(t, map[string][]nodeReply{console: {{200, `{"node":"workers-1","status":"completed",` + body + `}`}}})
		run := runNodeCommand(t, "", "console", testClusterID, "workers-1")
		requireExit(t, run, exitOK)
		requireTexts(t, body, run.stderr, want)
	}
}

func TestClusterNodesReadThatOutlivesTheTimeoutExitsFive(t *testing.T) {
	diagnose := "POST " + provisionedNodePath + "/diagnose"
	startNodeOperationsServer(t, map[string][]nodeReply{diagnose: {{200,
		`{"node":"workers-1","status":"running","operation_id":"` + nodeOperationID + `","source":"ssh"}`}}})
	run := runNodeCommand(t, "", "diagnose", testClusterID, "workers-1", "--timeout", "60ms")
	requireExit(t, run, exitWaitTimeout)
	requireTexts(t, "the error", run.err.Error(), "ankra cluster operations list "+nodeOperationID, "may still be running")
}

func TestClusterNodesDiagnose(t *testing.T) {
	diagnose := "POST " + provisionedNodePath + "/diagnose"
	for _, testCase := range []struct {
		name, body string
		exit       int
		texts      []string
	}{
		{"over SSH", `"status":"completed","source":"ssh","report":{"symptoms_detected":["kubelet_not_running"]}`, exitOK,
			[]string{"source: ssh", "kubelet_not_running"}},
		{"from the console", `"status":"completed","source":"serial_console","console":"kernel: soft lockup","is_truncated":false`, exitOK,
			[]string{"from its serial console", "kernel: soft lockup"}},
		{"without a report", `"status":"completed","source":"ssh","report":null`, exitOK, []string{"condition is unknown"}},
		{"failed", `"status":"failed","operation_id":"` + nodeOperationID + `","error":"ssh: connection timed out"`, exitError,
			[]string{"ssh: connection timed out", nodeOperationID}},
		{"failed without a reason", `"status":"failed"`, exitError, []string{"gave no reason"}},
		{"a status from a newer platform", `"status":"paused"`, exitError, []string{`"paused"`}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			startNodeOperationsServer(t, map[string][]nodeReply{diagnose: {{200, `{"node":"workers-1",` + testCase.body + `}`}}})
			run := runNodeCommand(t, "", "diagnose", testClusterID, "workers-1")
			requireExit(t, run, testCase.exit)
			output := run.stdout + run.stderr
			if run.err != nil {
				output += run.err.Error()
			}
			requireTexts(t, "the output", output, testCase.texts...)
		})
	}
}

func TestClusterNodesCapabilitiesKeepsUnknownUnknown(t *testing.T) {
	startNodeOperationsServer(t, map[string][]nodeReply{"GET " + nodeOperationsPath + "/capabilities": {{200, `{` + nodeEnvelopeJSON +
		`,"capabilities":{"list":{"status":"supported","reason":null},"get":{"status":"supported","reason":null},` +
		`"restart":{"status":"unsupported","reason":"No restart lane."},"console":{"status":"unknown","reason":"Could not tell."}}}`}}})
	run := runNodeCommand(t, "", "capabilities", testClusterID)
	requireExit(t, run, exitOK)
	requireTexts(t, "stdout", run.stdout, "Cluster kind: hetzner", "list      supported\n",
		"restart   unsupported No restart lane.", "console   unknown     Could not tell.", "diagnose  unknown\n")
}

func TestClusterNodeOperationRefusals(t *testing.T) {
	ambiguous := "'workers-1' names 2 nodes of this cluster: 'a' (node id " + provisionedNodeID + "), 'b' (node id " + nodeOperationID +
		"). Use the node id of the one you mean"
	for _, testCase := range []struct {
		name  string
		reply nodeReply
		exit  int
		text  string
	}{
		{"an ambiguous node", nodeReply{404, `{"detail":"` + ambiguous + `","error_code":"NODE_NOT_FOUND"}`}, exitNotFound, ambiguous},
		{"unsupported", nodeReply{409, `{"detail":"This cluster was imported.","error_code":"NODE_OPERATION_UNSUPPORTED"}`}, exitUsage,
			"This cluster was imported."},
		{"support unknown", nodeReply{409, `{"detail":"Ankra cannot say.","error_code":"NODE_OPERATION_SUPPORT_UNKNOWN"}`}, exitError,
			"Ankra cannot say."},
		{"a conflict", nodeReply{409, `{"detail":"A restart is already running.","error_code":"NODE_OPERATION_CONFLICT"}`}, exitError,
			"A restart is already running."},
		{"another organisation's cluster", nodeReply{404, `{"detail":"Cluster not found"}`}, exitNotFound, "Cluster not found"},
		{"a platform without the routes", nodeReply{404, `{"detail":"Not Found"}`}, exitError, "does not serve `ankra cluster nodes`"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := startNodeOperationsServer(t, map[string][]nodeReply{"GET " + provisionedNodePath: {testCase.reply}})
			run := runNodeCommand(t, "", "restart", testClusterID, "workers-1", "--yes")
			requireExit(t, run, testCase.exit)
			requireTexts(t, "the error", run.err.Error(), testCase.text)
			if len(recorder.requests) != 1 {
				t.Errorf("a refused node must not be restarted: %v", recorder.requests)
			}
		})
	}
}

func TestClusterNodesRefusesWhatItCannotSend(t *testing.T) {
	recorder := startNodeOperationsServer(t, nil)
	for _, arguments := range [][]string{
		{"get", testClusterID, "capabilities"},
		{"restart", testClusterID, "capabilities", "--yes"},
		{"restart", testClusterID},
		{"list"},
		{"console", testClusterID, "workers-1", "--lines", "-1"},
		{"diagnose", testClusterID, "workers-1", "--timeout", "0s"},
	} {
		requireExit(t, runNodeCommand(t, "", arguments...), exitUsage)
	}
	if len(recorder.requests) != 0 {
		t.Errorf("a usage error must send nothing: %v", recorder.requests)
	}
}

func TestProviderNodeCommandsPointAtTheGenericOnes(t *testing.T) {
	for path, want := range map[string]string{
		"hetzner nodes list":     "ankra cluster nodes list",
		"aws nodes get":          "ankra cluster nodes get",
		"proxmox nodes restart":  "ankra cluster nodes restart",
		"ovh nodes console-log":  "ankra cluster nodes console",
		"upcloud nodes diagnose": "ankra cluster nodes diagnose",
		"managed node list":      "ankra cluster nodes list",
		"managed node restart":   "ankra cluster nodes restart",
		"managed node console":   "ankra cluster nodes console",
	} {
		command := findSubcommandPath(t, append([]string{"cluster"}, strings.Fields(path)...)...)
		if !strings.Contains(command.Deprecated, want+" ") {
			t.Errorf("%s: deprecated %q, want a pointer to %q", path, command.Deprecated, want)
		}
	}
	if kept := findSubcommandPath(t, "cluster", "hetzner", "nodes", "cloud-init-log"); kept.Deprecated != "" {
		t.Errorf("cloud-init-log has no replacement, so it must not be deprecated: %q", kept.Deprecated)
	}
}
