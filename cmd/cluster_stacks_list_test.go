package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/text"
	"gopkg.in/yaml.v3"
)

// The stack's own step succeeded. The newer grouped deploy failed, and
// one part has both a failure and bad health. Neither is two parts.
const stackReadSample = `{
  "name":"shop","description":"Checkout services","state":"up","deploy_wave":2,
  "lifecycle":"deployed_clean","is_draft_only":false,"draft_id":null,
  "jobs":[{"status":"success","updated_at":"2026-12-01T10:00:00Z"}],
  "last_deploy":{
    "operation_id":"fc9af83c-e7fe-45af-92eb-85ee020df677","operation_status":"failed",
    "operation_name":"private-operation","operation_type":"user","operation_kind":null,
    "created_at":"2026-12-29T14:07:08.123456+02:00","updated_at":"2026-12-29T16:07:08Z",
    "trigger":null,"trigger_cause":{"message":"private-trigger","details":{"future":true,"large":18446744073709551617,"ratio":1.50,"code":"0034"}},
    "progress":{"total_jobs":4,"completed_jobs":1,"failed_jobs":3,"running_jobs":0,"pending_jobs":0}
  },
  "manifests":[{"name":"base","state":"up","manifest_base64":null,
    "job":{"job_id":"private-id","name":"apply_kubernetes_manifest","status":"failed","superseded":true,
           "created_at":"2026-12-28T10:00:00Z","updated_at":"2026-12-28T10:00:01Z"}}],
  "addons":[{"name":"cache","namespace":"data","state":"up","chart_name":"redis","chart_version":"1.0",
    "parents":[{"kind":"manifest","name":"base"}],
    "job":{"name":"private-job","status":"timeout","superseded":false},
    "health":"Degraded","health_read_at":"2026-12-29T12:09:00Z","health_unknown_reason":null},
    {"name":"metrics","namespace":"data","chart_name":"metrics","chart_version":"2.3","state":"up","job":{"status":"success"},
     "health":"Missing","health_read_at":"2026-12-29T12:10:00Z","health_unknown_reason":null}],
  "applications":[{"name":"website","platform_application_id":"app-1","platform_application_version":"v7",
     "state":"stopping","health":null,"job":{"name":"delete_kubernetes_application","status":"failed"}}]
}`

const legacyStackRead = `{"name":"legacy","state":"up","jobs":[{"status":"failed"}],
  "manifests":[{"name":"base","state":"up"}],"addons":[{"name":"cache","state":"up"}],
  "applications":[{"name":"site","state":"up"}]}`

const openStackDraft = `{"name":"pending","lifecycle":"deployed_dirty","draft_id":"draft","state":"creating","deploy_wave":4,
  "last_deploy":{"created_at":"2026-12-29T04:30:00Z","operation_status":"success"},
  "addons":[{"name":"cache","state":"creating","draft":true,"job":{"name":"update_addon_configuration","status":"success"},"health_unknown_reason":"draft"}],
  "manifests":[{"name":"base","state":"creating","draft":true,"resource_id":"draft-base","job":{"name":"delete_kubernetes_manifest","status":"success"}}],
  "applications":[{"name":"web","state":"creating","draft":true,"job":{"name":"delete_kubernetes_application","status":"success","superseded":true}}]}`

const newStackDraft = `{"name":"new","lifecycle":"draft_only","draft_id":"draft","is_draft_only":true,"state":"draft","deploy_wave":1,
    "last_deploy":null,"addons":[{"name":"cache","draft":true,"state":"draft","job":null,"health_unknown_reason":"draft"}]}`

// A stack list row after an uninstall removed one member but left another up.
// Keep the full listing shape, including the independent job and deploy times.
const partlyUninstalledStack = `{
  "name":"metrics","description":null,"description_from_file":null,"variables":{},
  "manifests":[{"name":"dashboard","namespace":null,"manifest_base64":null,"parents":[],
    "dependencies_override":null,"from_file":null,"encrypted_paths":null,"force":false,
    "auto_remediate":false,"group":null,"agents_md":null,"agents_md_from_file":null,
    "delete_permanently":false,"state":"down","position":null,"node_id":null,
    "job_configuration":null,"draft":false,"job":{"job_id":"2c20dbff-b31d-4c5a-8fb1-83f07e3dad36",
      "name":"delete_kubernetes_manifest","status":"success","created_at":"2026-12-29T04:30:00Z",
      "updated_at":"2026-12-29T04:30:10Z","superseded":false},
    "resource_id":"456f1042-56ff-4337-9ed0-79bcb1c6ec3a","version_history":[]}],
  "addons":[{"name":"grafana","chart_name":"grafana","chart_version":"8.1.0","registry_name":"charts",
    "registry_url":"https://charts.example.com","namespace":"metrics","registry_credential_name":null,
    "configuration":null,"parents":[],"dependencies_override":null,"settings":null,
    "namespace_migration_strategy":null,"group":null,"agents_md":null,"agents_md_from_file":null,
    "health":"Degraded","health_read_at":"2026-12-29T04:31:00Z","health_unknown_reason":null,
    "state":"up","chart_icon":null,"delete_permanently":false,"force_delete":false,
    "intent_requested_at":null,"position":null,"node_id":null,"job_configuration":null,"draft":false,
    "job":{"job_id":"d01b6df5-88b6-44ec-9442-7f242c589afc","name":"kubernetes_update_addon",
      "status":"success","created_at":"2026-12-29T02:10:00Z","updated_at":"2026-12-29T02:11:00Z","superseded":false},
    "resource_id":"0e0da71e-f24b-4243-9122-311b85f38a7d","version_history":[]}],
  "applications":[],"deploy_wave":null,"state":"up","delete_permanently":false,
  "draft_id":null,"jobs":[],"is_draft_only":false,"lifecycle":"deployed_clean",
  "has_encrypted_values":false,"uninstalled":true,
  "last_deploy":{"operation_id":"4280e170-1564-44c9-a6a8-d70322703483","operation_status":"success",
    "operation_name":null,"operation_type":"user","operation_kind":null,
    "created_at":"2026-12-29T04:30:00Z","updated_at":"2026-12-29T04:30:10Z","trigger":null,
    "trigger_cause":{"source":"cli","reason":"uninstall","message":null,"activity_ids":[],"resource_ids":[],"details":{}},
    "progress":{"total_jobs":1,"completed_jobs":1,"failed_jobs":0,"running_jobs":0,"pending_jobs":0}}
}`

// Exercise the real read and command tree. Expect no detail request unless
// the test explicitly names the stack whose manifests need a lookup.
func stackReadCommand(t *testing.T, status int, stacks string, args ...string) (string, error) {
	t.Helper()
	return stackReadPages(t, status, "", []string{stacks}, args...)
}

// Use the actual request boundary, even for short pages. A --cluster
// lookup precedes the listing, and may give an older answer.
func stackReadPages(t *testing.T, status int, lookup string, pages []string, args ...string) (string, error) {
	t.Helper()
	return stackReadHTTP(t, status, lookup, pages, nil, args...)
}

type stackDetailFixture struct {
	path   string
	status int
	body   string
}

// A missing manifest description may cost one GET for the named stack.
// Its failure must not change how we report the listing's observations.
func stackReadWithoutDetail(t *testing.T, stack, path string, args ...string) (string, error) {
	t.Helper()
	return stackReadHTTP(t, http.StatusOK, "", []string{stack},
		[]stackDetailFixture{{path, http.StatusNotFound, `{"detail":"unavailable"}`}}, args...)
}

func stackReadHTTP(t *testing.T, status int, lookup string, pages []string, details []stackDetailFixture, args ...string) (string, error) {
	t.Helper()
	writeSelectedClusterJSON(t)
	var calls atomic.Int32
	wantCalls := len(pages) + len(details)
	if lookup != "" {
		args = append(args, "--cluster", "demo")
		wantCalls++
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := int(calls.Add(1))
		w.Header().Set("Content-Type", "application/json")
		if lookup != "" {
			page--
			if page == 0 {
				if r.Method != http.MethodGet || r.URL.RequestURI() != "/api/v1/clusters?name=demo&page=1&page_size=100" {
					t.Errorf("unexpected lookup %s %s", r.Method, r.URL)
				}
				_, _ = fmt.Fprintf(w, `{"result":[{"id":%q,"name":"demo","state":%q}]}`, testClusterID, lookup)
				return
			}
		}
		if i := page - len(pages) - 1; i >= 0 && i < len(details) {
			detail := details[i]
			path := fmt.Sprintf("/api/v1/org/clusters/imported/%s/%s", testClusterID, detail.path)
			if r.Method != http.MethodGet || r.URL.RequestURI() != path {
				t.Errorf("unexpected detail %s %s", r.Method, r.URL)
			}
			w.WriteHeader(detail.status)
			_, _ = fmt.Fprint(w, detail.body)
			return
		}
		path := fmt.Sprintf("/api/v1/org/clusters/imported/%s/stacks?page=%d&page_size=100", testClusterID, page)
		if page > len(pages) || r.Method != http.MethodGet || r.URL.RequestURI() != path {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `{"stacks":[%s],"pagination":{"total_pages":%d}}`, pages[page-1], len(pages))
	}))
	defer server.Close()
	setMockClient(t, client.New("synthetic", server.URL))
	resetTreeFlags(t, clusterStacksCmd.Commands()...)
	t.Cleanup(func() { resetTreeFlags(t, clusterStacksCmd.Commands()...) })
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs(append([]string{"cluster", "stacks"}, args...))
	var err error
	human := captureStdout(t, func() { err = rootCmd.Execute() })
	output := stdout.String()
	if err != nil && output+human != "" {
		t.Errorf("%v wrote to stdout on error: %q", args, output+human)
	}
	if strings.Contains(stderr.String(), "detail-only") {
		t.Errorf("private response on stderr: %q", stderr.String())
	}
	if int(calls.Load()) != wantCalls {
		t.Errorf("%v sent %d requests, want %d", args, calls.Load(), wantCalls)
	}
	t.Logf("%v\n%s", args, stripANSICodes(output+human))
	return stripANSICodes(output + human), err
}

func TestStacksReadDetails(t *testing.T) {
	var previous string
	for _, verb := range []string{"list", "get"} {
		out, err := stackReadWithoutDetail(t, stackReadSample, "stacks/shop", verb, " SHOP ")
		if err != nil {
			t.Fatalf("%s: %v", verb, err)
		}
		for _, want := range []string{"2026-12-29 12:07 UTC", "Failed", "Attention:    3", "job: Failed (superseded)",
			"job: Timed out", "health: Unhealthy", "health: Missing", "job: Removal failed",
			"app-1:v7", "redis:1.0", "base (manifest)", "Portal:"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s missing %q in\n%s", verb, want, out)
			}
		}
		if strings.Contains(out, "private-") || strings.Contains(out, "fc9af83c") || strings.Contains(out, "16:07") || strings.Contains(out, "✓") {
			t.Errorf("unexpected glyph, internal details or update time:\n%s", out)
		}
		if verb == "get" && previous != out {
			t.Errorf("get and list <name> disagree:\n%s\n%s", out, previous)
		}
		previous = out
	}
}

func TestStacksReadTable(t *testing.T) {
	for _, width := range []struct {
		columns string
		max     int
	}{{"80", 80}, {"120", 120}} {
		t.Run(width.columns, func(t *testing.T) {
			t.Setenv("COLUMNS", width.columns)
			input := strings.Join([]string{stackReadSample, legacyStackRead, openStackDraft, newStackDraft, partlyUninstalledStack,
				`{"name":"bad","state":"failed"}`,
				`{"name":"uninstalled-optional-storage","state":"failed","description":"An optional component for development","uninstalled":true,"last_deploy":null}`,
			}, ",")
			out, err := stackReadCommand(t, http.StatusOK, input, "list")
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"LAST DEPLOY", "ATTENTION", "2026-12-29", "12:07 UTC", "Failed", "Not reported", "shop", "legacy",
				"· Checkout", "services", "│ up ", "✗ failed", "○ uninstalled", "(failed)", "Open draft", "Draft only", "Not deployed", "Partly"} {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q in\n%s", want, out)
				}
			}
			if !strings.Contains(out, "│ 3            │") || strings.Contains(out, "private-") {
				t.Errorf("expected three affected parts and no private fields:\n%s", out)
			}
			if strings.Contains(out, "✓") || strings.Contains(out, "creating") || strings.Contains(out, "shop Checkout") {
				t.Errorf("misleading state or description:\n%s", out)
			}
			if width.max == 80 && (!strings.Contains(out, "Draft wave 4") || !strings.Contains(out, "Wave 2")) {
				t.Errorf("missing compact wave labels:\n%s", out)
			}
			if width.max == 120 && (!strings.Contains(out, "│ Draft ") || !strings.Contains(out, "○ uninstalled (failed)") ||
				!strings.Contains(out, "Partly uninstalled")) {
				t.Errorf("missing draft wave label or uninstalled state:\n%s", out)
			}
			for line := range strings.SplitSeq(out, "\n") {
				if got := text.StringWidthWithoutEscSequences(line); got > width.max {
					t.Fatalf("width %d exceeds %d: %s", got, width.max, line)
				}
			}
		})
	}
}

func TestStacksReadStructured(t *testing.T) {
	const noDeploy = `{"name":"draft","state":"draft","last_deploy":null,"addons":[{"name":"db","job":null,"health":null,"health_read_at":null,"health_unknown_reason":"draft"}]}`
	for _, format := range []string{"json", "yaml"} {
		for _, args := range [][]string{{"list"}, {"list", "shop"}, {"get", "shop"}} {
			t.Run(strings.Join(args, "-")+"-"+format, func(t *testing.T) {
				input := stackReadSample
				if len(args) == 1 {
					input += "," + legacyStackRead + "," + noDeploy + "," + partlyUninstalledStack
				}
				var detail []stackDetailFixture
				if len(args) == 2 {
					detail = []stackDetailFixture{{"stacks/shop", http.StatusNotFound, `{}`}}
				}
				out, err := stackReadHTTP(t, http.StatusOK, "", []string{input}, detail, append(args, "-o", format)...)
				if err != nil {
					t.Fatal(err)
				}
				literals := []string{`"large": 18446744073709551617`, `"ratio": 1.50`, `"chart_name": "redis"`, `"deploy_wave": 2`}
				if format == "yaml" {
					literals = []string{"large: 18446744073709551617", "ratio: 1.50", "chartname: redis", "deploywave: 2"}
				}
				for _, want := range literals {
					if !strings.Contains(out, want) {
						t.Errorf("missing literal or legacy key %q in %s", want, out)
					}
				}
				var got any
				if format == "json" {
					err = json.Unmarshal([]byte(out), &got)
				} else {
					err = yaml.Unmarshal([]byte(out), &got)
				}
				if err != nil {
					t.Fatalf("invalid %s: %v\n%s", format, err, out)
				}
				var sent []map[string]any
				if err = json.Unmarshal([]byte("["+input+"]"), &sent); err != nil {
					t.Fatal(err)
				}
				rows := []any{got}
				if len(args) == 1 {
					rows = got.([]any)
				}
				for i, stack := range sent {
					row := rows[i].(map[string]any)
					if _, present := row["ResponsePage"]; present || row["responsepage"] != nil {
						t.Errorf("local page number in %s output", format)
					}
					if row["portal_url"] == nil {
						t.Errorf("missing portal URL in %v", row)
					}
					checkStackFields(t, stack, row, "last_deploy")
					for _, kind := range []string{"manifests", "addons", "applications"} {
						members, _ := stack[kind].([]any)
						for j, member := range members {
							part := row[kind].([]any)[j].(map[string]any)
							checkStackFields(t, member.(map[string]any), part, "job", "health", "health_read_at", "health_unknown_reason")
						}
					}
				}
			})
		}
	}
}

// Compare the JSON representation so YAML integers and JSON numbers agree,
// but a string, a missing key and an explicit null are never interchangeable.
func checkStackFields(t *testing.T, sent, got map[string]any, keys ...string) {
	t.Helper()
	for _, key := range keys {
		value, present := got[key]
		want, expected := sent[key]
		actual, err := json.Marshal(value)
		wanted, _ := json.Marshal(want)
		if err != nil || expected != present || !bytes.Equal(actual, wanted) {
			t.Errorf("%s = %s (present %t), want %s (present %t)", key, actual, present, wanted, expected)
		}
	}
}

func TestStacksReadExitCodes(t *testing.T) {
	for _, verb := range []string{"list", "get"} {
		for _, test := range []struct {
			status int
			stacks string
			code   int
		}{
			{http.StatusOK, legacyStackRead, exitNotFound},
			{http.StatusOK, "", exitNotFound},
			{http.StatusForbidden, "", exitForbidden},
			{http.StatusUnauthorized, "", exitAuth},
			{http.StatusBadRequest, "", exitError},
		} {
			_, err := stackReadCommand(t, test.status, test.stacks, verb, "missing", "-o", "json")
			if got := exitCodeFor(err); got != test.code {
				t.Errorf("%v HTTP %d: exit %d, want %d (%v)", verb, test.status, got, test.code, err)
			}
		}
	}
	out, err := stackReadCommand(t, http.StatusOK, "", "list", "-o", "json")
	if err != nil || strings.TrimSpace(out) != "[]" {
		t.Fatalf("empty list: %s (%v)", out, err)
	}
	// Execute wraps the validators before running the root command.
	originalGet, originalList := clusterStacksGetCmd.Args, clusterStacksListCmd.Args
	t.Cleanup(func() { clusterStacksGetCmd.Args, clusterStacksListCmd.Args = originalGet, originalList })
	wrapArgsValidators(clusterStacksGetCmd)
	wrapArgsValidators(clusterStacksListCmd)
	for _, args := range [][]string{{"get"}, {"get", "one", "two"}, {"list", "one", "two"}} {
		_, err := executeCommand(append([]string{"cluster", "stacks"}, args...)...)
		if exitCodeFor(err) != exitUsage {
			t.Errorf("%v: want usage error, got %v", args, err)
		}
	}
}

func TestStacksReadLegacyAndUnknown(t *testing.T) {
	for _, test := range []struct {
		stack string
		want  []string
	}{
		{`{"name":"legacy","lifecycle":"deployed_dirty","draft_id":"draft","addons":[{"draft":true,"state":"creating","job":{"status":"failed"},"health_unknown_reason":"draft"}]}`,
			[]string{"job: Failed", "Attention:    1", "health: Not reported (Open draft)"}},
		{legacyStackRead, []string{"Last deploy:  Not reported", "Attention:    Not reported", "job: Not reported", "health: Not reported"}},
		{`{"name":"legacy","last_deploy":null,"addons":[{"state":"up","job":null,"health":{"status":"degraded"}}]}`,
			[]string{"No deploy recorded", "Attention:    1", "health: Unhealthy"}},
		{`{"name":"legacy","last_deploy":{"created_at":"invalid","operation_status":"failed"},
		"addons":[{"state":"up","job":{"status":"private-status"},"health":"Healthy","health_unknown_reason":"private-reason"}]}`,
			[]string{"Could not read the last deploy", "job: Not reported", "health: Not reported", "Attention:    Not reported"}},
		{`{"name":"legacy","last_deploy":{"created_at":"2026-12-29T04:30:00Z","operation_status":"private-status"},
		 "addons":[{"state":"up","job":{"status":4},"health":true},{"state":"up","job":{"status":"failed"},"health":null,"health_unknown_reason":"stale"}]}`,
			[]string{"04:30 UTC · Not reported", "job: Not reported", "Health report out of date", "Attention:    At least 1"}},
	} {
		var detail []stackDetailFixture
		if test.stack == legacyStackRead {
			detail = []stackDetailFixture{{"stacks/legacy", http.StatusNotFound, `{}`}}
		}
		out, err := stackReadHTTP(t, http.StatusOK, "", []string{test.stack}, detail, "get", "legacy")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range test.want {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in\n%s", want, out)
			}
		}
		if strings.Contains(out, "private-") || strings.Contains(out, "Running") {
			t.Errorf("unexpected detail:\n%s", out)
		}
	}
}

func TestStacksReadStoppedCluster(t *testing.T) {
	writeSelectedClusterJSON(t)
	cluster := client.ClusterListItem{ID: testClusterID, Name: "test-cluster", State: "stopped"}
	if err := saveSelectedCluster(cluster); err != nil {
		t.Fatal(err)
	}
	var stack client.ClusterStackListItem
	if err := json.Unmarshal([]byte(strings.Replace(stackReadSample, `"operation_status":"failed"`, `"operation_status":"running"`, 1)), &stack); err != nil {
		t.Fatal(err)
	}
	setMockClient(t, &stacksListMock{cluster: cluster, stacks: []client.ClusterStackListItem{stack}})
	t.Cleanup(func() { resetTreeFlags(t, clusterStacksGetCmd) })
	for _, test := range []struct {
		args []string
		want string
	}{
		{nil, "Last reported in progress"},
		{[]string{"--cluster", "test-cluster"}, "Stopped reporting"},
	} {
		resetTreeFlags(t, clusterStacksGetCmd)
		out := runPortalLinkCommand(t, clusterStacksGetCmd, append([]string{"cluster", "stacks", "get", "shop"}, test.args...)...)
		if !strings.Contains(out, test.want) {
			t.Errorf("%v missing %q in\n%s", test.args, test.want, out)
		}
	}
}

func singleStackStatus(stack client.ClusterStackListItem, lookup string) stackStatus {
	state := stackClusterState([]client.ClusterStackListItem{stack}, lookup)
	return readStackStatus(&stack, state)
}

func TestStacksReadClusterAvailability(t *testing.T) {
	var stack client.ClusterStackListItem
	if err := json.Unmarshal([]byte(`{"name":"store","addons":[{"state":"up","job":{"status":"failed"},"health":null,"health_unknown_reason":"cluster_stopped"}]}`), &stack); err != nil {
		t.Fatal(err)
	}
	for state, want := range map[string]string{"": "Cluster stopped", "starting": "Cluster starting", "offline": "1"} {
		if got := singleStackStatus(stack, state).attention; got != want {
			t.Errorf("cluster %q: attention = %s, want %s", state, got, want)
		}
	}
}

func TestStacksReadAttention(t *testing.T) {
	for _, test := range []struct{ name, stack, want string }{
		{"unavailable", `{"addons":[{"state":"up","job":{"status":"success"},"health":"Healthy","health_read_at":null,"health_unknown_reason":null}]}`, stackNotReported},
		{"unknown state", `{"addons":[{"state":"new","job":{"status":"success"},"health":"Healthy"}]}`, stackNotReported},
		{"superseded", `{"addons":[{"state":"up","job":{"status":"failed","superseded":true},"health":"Healthy"}]}`, "0"},
		{"still missing", `{"addons":[{"state":"up","job":{"status":"failed","superseded":true},"health":"Missing"}]}`, "1"},
		{"busy", `{"addons":[{"state":"up","job":{"status":"running"},"health":"Degraded"}]}`, "0"},
		{"same name different kinds", `{"manifests":[{"name":"web","state":"up","job":{"status":"timeout"}}],"applications":[{"name":"web","state":"up","job":{"status":"failed"}}]}`, "2"},
		{"draft only", `{"is_draft_only":true,"addons":[{"state":"draft","job":{"status":"failed"}}]}`, "Not deployed"},
		{"open draft", `{"lifecycle":"deployed_dirty","draft_id":"draft","addons":[{"state":"creating","draft":true,"job":{"status":"failed"}}]}`, "1"},
		{"uninstalled", `{"uninstalled":true,"addons":[{"state":"stopping","job":{"name":"uninstall_addon","status":"failed"}},
		    {"state":"up","health":"Missing","job":{"status":"failed"}},{"state":"down","job":{"name":"uninstall_addon","status":"timeout"}}]}`, "1"},
		{"being deleted", `{"delete_permanently":true,"manifests":[{"state":"stopping","delete_permanently":true,"job":{"name":"delete_kubernetes_manifest","status":"timeout"}}]}`, "1"},
		{"stopping rollup", `{"state":"up","addons":[{"state":"stopping","job":{"name":"kubernetes_update_addon","status":"failed"}},
		    {"state":"stopping","job":{"name":"uninstall_addon","status":"timeout"}}]}`, "1"},
		{"missing state", `{"state":"up","uninstalled":true,"addons":[{"job":{"name":"uninstall_addon","status":"failed"}}]}`, stackNotReported},
		{"unknown removal state", `{"state":"up","uninstalled":true,"addons":[{"state":"future","job":{"name":"uninstall_addon","status":"timeout"}}]}`, stackNotReported},
		{"missing identity", `{"state":"up","uninstalled":true,"addons":[{"state":"stopping","job":{"status":"failed"}}]}`, stackNotReported},
		{"mixed evidence", `{"uninstalled":true,"addons":[{"state":"stopping","job":{"name":"uninstall_addon","status":"timeout"}},
		    {"state":"stopping","job":{"status":"failed"}}]}`, "At least 1"},
		{"failed cleanup after uninstall", `{"uninstalled":true,"addons":[{"state":"stopping","job":{"name":"delete_addon_configuration","status":"failed"}}]}`, "0"},
		{"superseded uninstall", `{"uninstalled":true,"addons":[{"state":"stopping","job":{"name":"uninstall_addon","status":"failed","superseded":true}}]}`, "0"},
		{"down", `{"state":"down","addons":[{"state":"down","job":{"status":"failed"},"health":"Missing"}]}`, "0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stack client.ClusterStackListItem
			if err := json.Unmarshal([]byte(test.stack), &stack); err != nil {
				t.Fatal(err)
			}
			if got := singleStackStatus(stack, "").attention; got != test.want {
				t.Errorf("attention = %q, want %q", got, test.want)
			}
		})
	}
}

func TestStacksReadWords(t *testing.T) {
	for status, want := range map[string]string{
		"cleanup": "In progress", "running": "In progress", "success": "Completed", "critical": "Failed",
		"failed": "Failed", "stopping": "Stopping", "cancelled": "Cancelled", "future": stackNotReported,
	} {
		var stack client.ClusterStackListItem
		if err := json.Unmarshal([]byte(`{"last_deploy":{"created_at":"2026-12-29T04:30:00Z","operation_status":"`+status+`"}}`), &stack); err != nil {
			t.Fatal(err)
		}
		if got := lastStackDeploy(stack.LastDeploy, "online"); !strings.HasSuffix(got, want) {
			t.Errorf("deploy %q = %s, want %s", status, got, want)
		}
	}
	for value, want := range map[string]string{
		`"health":"Healthy"`:                                                 "Running",
		`"health":"Progressing"`:                                             "Deploying",
		`"health":"Suspended"`:                                               "Paused",
		`"health":"Unknown"`:                                                 stackNotReported,
		`"health":"Healthy","health_read_at":"yesterday"`:                    stackNotReported,
		`"health":"Healthy","health_unknown_reason":"cluster_stopped"`:       "Not reported (Cluster was stopped)",
		`"health":"Missing","health_unknown_reason":"cluster_not_reporting"`: "Not reported (Cluster not reporting)",
		`"health":"Healthy","health_unknown_reason":"unavailable"`:           "Not reported (Health unavailable)",
		`"health":"Healthy","draft":true`:                                    "Not reported (Open draft)",
	} {
		var report client.StackPartReport
		if err := json.Unmarshal([]byte("{"+value+"}"), &report); err != nil {
			t.Fatal(err)
		}
		if got, _ := stackHealth(report, "up", false); got != want {
			t.Errorf("health %s = %s, want %s", value, got, want)
		}
	}
}

func TestStacksReadDrafts(t *testing.T) {
	for _, verb := range []string{"list", "get"} {
		out, err := stackReadWithoutDetail(t, openStackDraft, "drafts/stacks/draft", verb, "pending")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"State:        Open draft", "Draft wave:   4", "04:30 UTC · Completed",
			"job: Completed", "job: Removal completed", "job: Removal completed (superseded)",
			"health: Not reported (Open draft)", "Attention:    Not reported"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in\n%s", want, out)
			}
		}
		if strings.Contains(out, "creating") || strings.Contains(out, "✓") || strings.Count(out, "state: down") != 1 ||
			strings.Count(out, "state: Not reported (Open draft)") != 2 {
			t.Errorf("draft placeholders are not deployed state, only the completed removal confirms down:\n%s", out)
		}
		out, err = stackReadCommand(t, http.StatusOK, newStackDraft, verb, "new")
		if err != nil || !strings.Contains(out, "State:        Draft only") || !strings.Contains(out, "Draft wave:   1") ||
			!strings.Contains(out, "job: Not deployed") || !strings.Contains(out, "Attention:    Not deployed") {
			t.Errorf("unexpected never-deployed draft: %v\n%s", err, out)
		}
	}
}

// The API selects the worst step of each part's newest deploy. After an
// uninstall succeeds this can be the remaining configuration cleanup.
func TestStacksReadCleanup(t *testing.T) {
	for _, test := range []struct{ status, want, attention string }{
		{"running", "Configuration removal last reported running", "0"},
		{"failed", "Configuration removal failed", "1"},
		{"timeout", "Configuration removal timed out", "1"},
		{"success", "Configuration removed", "0"},
		{"blocked", "Configuration removal waiting", "0"},
		{"cancelled", "Configuration removal cancelled", "0"},
	} {
		stack := `{"name":"shop","state":"up","addons":[{"name":"cache","state":"down",
			"job":{"name":"delete_addon_configuration","status":"` + test.status + `"}}]}`
		for _, verb := range []string{"get", "list"} {
			out, err := stackReadCommand(t, http.StatusOK, stack, verb, "shop")
			if err != nil || !strings.Contains(out, "job: "+test.want) || !strings.Contains(out, "Attention:    "+test.attention) {
				t.Errorf("cleanup %s: %v\n%s", test.status, err, out)
			}
		}
	}
}

func TestStacksReadDeletionPaused(t *testing.T) {
	const deleting = `{"name":"shop","state":"stopping","delete_permanently":true,
		"manifests":[{"name":"base","state":"stopping","delete_permanently":true,
		"job":{"name":"delete_kubernetes_manifest","status":"failed"}}]}`
	var stack client.ClusterStackListItem
	if err := json.Unmarshal([]byte(deleting), &stack); err != nil {
		t.Fatal(err)
	}
	for state, want := range map[string]string{
		"": "1", "unknown": "1", "running": "1", "online": "1",
		"offline": "Deletion paused", "stopped": "Deletion paused", "starting": "Deletion paused",
	} {
		if got := singleStackStatus(stack, state).attention; got != want {
			t.Errorf("cluster %q: attention = %s, want %s", state, got, want)
		}
	}
	writeSelectedClusterJSON(t)
	mock := &stacksListMock{cluster: client.ClusterListItem{ID: testClusterID, Name: "demo", State: "offline"}, stacks: []client.ClusterStackListItem{stack}}
	setMockClient(t, mock)
	t.Cleanup(func() { resetTreeFlags(t, clusterStacksListCmd, clusterStacksGetCmd) })
	for _, args := range [][]string{{"list"}, {"get", "shop"}, {"list", "shop"}} {
		resetTreeFlags(t, clusterStacksListCmd, clusterStacksGetCmd)
		out := runPortalLinkCommand(t, clusterStacksCmd, append([]string{"cluster", "stacks", "--cluster", "demo"}, args...)...)
		t.Logf("%v\n%s", args, stripANSICodes(out))
		if len(args) == 1 {
			if !strings.Contains(out, "Deletion") || !strings.Contains(out, "paused") {
				t.Errorf("missing pause in table:\n%s", out)
			}
		} else if !strings.Contains(out, "Attention:    Deletion paused") || !strings.Contains(out, "job: Removal failed") {
			t.Errorf("missing pause or historical job:\n%s", out)
		}
	}
}

func TestStacksReadOfflineEvidence(t *testing.T) {
	for _, test := range []struct{ name, cluster, stack, want string }{
		{"inferred offline", "", `{"delete_permanently":true,"addons":[{"state":"stopping","delete_permanently":true,
			"health_unknown_reason":"cluster_not_reporting","job":{"name":"uninstall_addon","status":"failed"}}]}`, "Deletion paused"},
		{"unconfirmed", "", `{"delete_permanently":true,"addons":[{"state":"stopping","delete_permanently":true,
			"health_unknown_reason":"cluster_not_reporting","job":{"name":"uninstall_addon","status":"failed"}},
			{"state":"down","health_unknown_reason":"unavailable"}]}`, "1"},
		{"mixed removals", "offline", `{"uninstalled":true,"addons":[{"state":"stopping","delete_permanently":true,
			"job":{"name":"uninstall_addon","status":"failed"}},{"state":"stopping","job":{"name":"uninstall_addon","status":"timeout"}}]}`, "1 · Deletion paused"},
		{"uninstall", "offline", `{"uninstalled":true,"addons":[{"state":"stopping","job":{"name":"uninstall_addon","status":"failed"}}]}`, "1"},
		{"normal job", "offline", `{"state":"up","addons":[{"state":"up","job":{"name":"kubernetes_update_addon","status":"failed"}}]}`, "1"},
		{"stopped down", "stopped", `{"state":"down","addons":[{"state":"down","job":{"status":"failed"}}]}`, "Cluster stopped"},
		{"stopped uninstall", "stopped", `{"uninstalled":true,"addons":[{"state":"stopping","job":{"name":"uninstall_addon","status":"timeout"}}]}`, "1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stack client.ClusterStackListItem
			if err := json.Unmarshal([]byte(test.stack), &stack); err != nil {
				t.Fatal(err)
			}
			if got := singleStackStatus(stack, test.cluster).attention; got != test.want {
				t.Errorf("attention = %s, want %s", got, test.want)
			}
		})
	}
}

func TestStacksReadEscapedPair(t *testing.T) {
	const input = `{"name":"shop","last_deploy":{"trigger_cause":{"details":{"text":"\ud83d\ude80\ntrue"}}}}`
	for _, format := range []string{"json", "yaml"} {
		out, err := stackReadCommand(t, http.StatusOK, input, "get", "shop", "-o", format)
		if err != nil {
			t.Errorf("%s: %v", format, err)
			continue
		}
		// Decode just the nested field. Other top-level properties have unrelated types.
		var result struct {
			Deploy map[string]map[string]map[string]string `json:"last_deploy" yaml:"last_deploy"`
		}
		if format == "json" {
			err = json.Unmarshal([]byte(out), &result)
		} else {
			err = yaml.Unmarshal([]byte(out), &result)
		}
		if err != nil || result.Deploy["trigger_cause"]["details"]["text"] != "🚀\ntrue" {
			t.Errorf("escaped text in %s: %v\n%s", format, err, out)
		}
	}
}

func TestStacksReadActivity(t *testing.T) {
	for _, test := range []struct{ name, status, cluster, want string }{
		{"uninstall_addon", "running", "online", "Removing"},
		{"uninstall_addon", "running", "offline", "Removal last reported running"},
		{"uninstall_addon", "pending", "stopped", "Removal not started"},
		{"delete_kubernetes_manifest", "cancelling", "stopped", "Removal stopped reporting"},
		{"delete_kubernetes_application", "blocked", "", "Removal waiting"},
		{"delete_kubernetes_application", "cancelled", "online", "Removal cancelled"},
		{"delete_addon_configuration", "running", "stopped", "Configuration removal stopped reporting"},
		{"delete_addon_configuration", "cancelling", "offline", "Configuration removal last reported cancelling"},
		{"update_addon_configuration", "running", "online", "Deploying"},
		{"update_addon_configuration", "blocked", "online", "Waiting"},
		{"update_addon_configuration", "cancelled", "online", "Cancelled"},
		{"", "running", "", "Last reported running"},
		{"", "running", "online", "In progress"},
		{"uninstall_addon", "blocked", "online", "Removal waiting"},
		{"delete_kubernetes_manifest", "pending", "online", "Removal waiting"},
		{"delete_addon_configuration", "running", "online", "Removing configuration"},
		{"", "future", "online", stackNotReported},
	} {
		job := stackJob{Name: test.name, Status: test.status}
		if got := job.label(test.cluster, false); got != test.want {
			t.Errorf("%s %s on %q: job = %q, want %q", job.Name, job.Status, test.cluster, got, test.want)
		}
	}
}

func TestStacksReadConflictingReports(t *testing.T) {
	var stack client.ClusterStackListItem
	if err := json.Unmarshal([]byte(`{"state":"stopping","delete_permanently":true,
		"last_deploy":{"created_at":"2026-12-29T04:30:00Z","operation_status":"running"},
		"addons":[{"state":"stopping","delete_permanently":true,"health_unknown_reason":"cluster_not_reporting",
			"job":{"name":"uninstall_addon","status":"running"}}]}`), &stack); err != nil {
		t.Fatal(err)
	}
	status := singleStackStatus(stack, "online")
	if status.addons[0].job != "Removal last reported running" || !strings.Contains(status.deploy, "Last reported in progress") {
		t.Errorf("conflicting signals should qualify the last recorded activity: %+v", status)
	}
}

func TestStacksReadPartialUninstall(t *testing.T) {
	for _, verb := range []string{"get", "list"} {
		out, err := stackReadWithoutDetail(t, partlyUninstalledStack, "stacks/metrics", verb, "metrics")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Partly uninstalled", "health: Unhealthy", "Attention:    0", "job: Removal completed"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s missing %q in\n%s", verb, want, out)
			}
		}
		if strings.Contains(out, "Uninstalled:  yes") {
			t.Errorf("%s implies the uninstall finished:\n%s", verb, out)
		}
	}
	var stack client.ClusterStackListItem
	if err := json.Unmarshal([]byte(partlyUninstalledStack), &stack); err != nil {
		t.Fatal(err)
	}
	for state, want := range map[string]string{"online": "Unhealthy", "offline": "Unhealthy", "stopped": stackNotReported} {
		status := singleStackStatus(stack, state)
		if status.addons[0].health != want || status.attention != "0" {
			t.Errorf("on %s got %+v, want health %q and no failed removals", state, status, want)
		}
	}
}

// A stopping child can hold other members. The listing lacks the full graph,
// and a failure can appear before or after a sibling in the rendered order.
func TestStacksReadRemovalSiblings(t *testing.T) {
	for _, test := range []struct {
		name, input, manifest, addon, application, attention string
	}{
		{"failed uninstall", `{"uninstalled":true,
			"manifests":[{"state":"stopping","job":{"name":"delete_kubernetes_manifest","status":"running"}}],
			"addons":[{"state":"stopping","job":{"name":"uninstall_addon","status":"failed"}}],
			"applications":[{"state":"stopping","job":{"name":"delete_kubernetes_application","status":"blocked"}}]}`,
			"Removal last reported running", "Removal failed", "Removal waiting", "1"},
		{"timed out deletion", `{"delete_permanently":true,
			"manifests":[{"state":"stopping","delete_permanently":true,"job":{"name":"delete_kubernetes_manifest","status":"timeout"}}],
			"addons":[{"state":"stopping","delete_permanently":true,"job":{"name":"uninstall_addon","status":"running"}}],
			"applications":[{"state":"stopping","delete_permanently":true,"job":{"name":"delete_kubernetes_application","status":"pending"}}]}`,
			"Removal timed out", "Removal last reported running", "Removal waiting", "1"},
		{"failed deletion during uninstall", `{"uninstalled":true,
			"manifests":[{"state":"stopping","job":{"name":"delete_kubernetes_manifest","status":"cancelling"}}],
			"addons":[{"state":"stopping","job":{"name":"uninstall_addon","status":"cancelled"}}],
			"applications":[{"state":"stopping","delete_permanently":true,"job":{"name":"delete_kubernetes_application","status":"failed"}}]}`,
			"Removal last reported cancelling", "Removal cancelled", "Removal failed", "1"},
		{"failed cleanup", `{"uninstalled":true,
			"manifests":[{"state":"stopping","job":{"name":"delete_kubernetes_manifest","status":"running"}}],
			"addons":[{"state":"stopping","job":{"name":"delete_addon_configuration","status":"failed"}}],
			"applications":[{"state":"stopping","job":{"name":"delete_kubernetes_application","status":"cancelled"}}]}`,
			"Removing", "Configuration removal failed", "Removal cancelled", "0"},
		{"superseded failure", `{"uninstalled":true,
			"manifests":[{"state":"stopping","job":{"name":"delete_kubernetes_manifest","status":"running"}}],
			"addons":[{"state":"stopping","job":{"name":"uninstall_addon","status":"failed","superseded":true}}],
			"applications":[{"state":"stopping","job":{"name":"delete_kubernetes_application","status":"cancelled"}}]}`,
			"Removing", "Removal failed (superseded)", "Removal cancelled", "0"},
		{"old failure on down member", `{"uninstalled":true,
			"manifests":[{"state":"down","job":{"name":"delete_kubernetes_manifest","status":"failed"}}],
			"addons":[{"state":"stopping","job":{"name":"uninstall_addon","status":"running"}}],
			"applications":[{"state":"stopping","job":{"name":"delete_kubernetes_application","status":"running"}}]}`,
			"Removal failed", "Removing", "Removing", "0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stack client.ClusterStackListItem
			if err := json.Unmarshal([]byte(test.input), &stack); err != nil {
				t.Fatal(err)
			}
			got := singleStackStatus(stack, "online")
			if got.manifests[0].job != test.manifest || got.addons[0].job != test.addon ||
				got.applications[0].job != test.application || got.attention != test.attention {
				t.Errorf("got %+v, want %s, %s, %s and attention %s", got, test.manifest, test.addon, test.application, test.attention)
			}
		})
	}
}

func TestStacksReadActivityWithoutCurrentCluster(t *testing.T) {
	const input = `{"name":"store","state":"up","last_deploy":{"created_at":"2026-12-29T04:30:00Z","operation_status":"running"},
		"applications":[{"name":"web","state":"up","job":{"name":"update_kubernetes_application","status":"running"}}]}`
	for _, args := range [][]string{{"list"}, {"get", "store"}, {"list", "store"}} {
		out, err := stackReadCommand(t, http.StatusOK, input, args...)
		if err != nil {
			t.Fatal(err)
		}
		if len(args) == 1 {
			_, store, found := strings.Cut(out, "store")
			if !found || !strings.Contains(store, "Last") || !strings.Contains(store, "reported") || strings.Contains(store, "In progress") {
				t.Errorf("table claims unconfirmed activity:\n%s", out)
			}
		} else if !strings.Contains(out, "Last reported in progress") || !strings.Contains(out, "job: Last reported running") {
			t.Errorf("%v claims unconfirmed activity:\n%s", args, out)
		}
	}
}

// Read the last cell of one row, including wrapped lines at either width.
func stackTableAttention(out, name string) string {
	_, row, found := strings.Cut(out, "│ "+name+" ")
	if !found {
		return ""
	}
	row, _, _ = strings.Cut(row, "├")
	var words []string
	for line := range strings.SplitSeq(row, "\n") {
		cells := strings.Split(line, "│")
		if len(cells) >= 2 {
			words = append(words, strings.Fields(cells[len(cells)-2])...)
		}
	}
	return strings.Join(words, " ")
}

func TestStacksReadPagePower(t *testing.T) {
	const stopped = `{"name":"base","addons":[{"state":"down","health_unknown_reason":"cluster_stopped"}]}`
	const offline = `{"name":"web","addons":[{"state":"up","health_unknown_reason":"cluster_not_reporting"}]}`
	const current = `{"name":"cache","addons":[{"state":"up","health":"Degraded","health_read_at":"2026-12-29T04:30:00Z","health_unknown_reason":null}]}`
	const down = `{"name":"store","state":"up","manifests":[{"state":"down","job":{"status":"failed"}},
		{"state":"down","job":{"status":"success"}}]}`
	const deleting = `{"name":"store","state":"stopping","delete_permanently":true,
		"manifests":[{"state":"stopping","delete_permanently":true,"job":{"name":"delete_kubernetes_manifest","status":"failed"}}]}`
	const removing = `{"name":"store","state":"stopping","uninstalled":true,
		"applications":[{"state":"stopping","job":{"name":"delete_kubernetes_application","status":"failed"}}]}`
	const moving = `{"name":"store","state":"up","last_deploy":{"created_at":"2026-12-29T04:30:00Z","operation_status":"running"},
		"applications":[{"state":"up","job":{"name":"update_kubernetes_application","status":"running"}}]}`
	for _, test := range []struct {
		name, lookup, attention, job string
		pages                        []string
	}{
		{"stopped", "", "Cluster stopped", "Failed", []string{stopped + "," + down}},
		{"later evidence", "", "Cluster stopped", "Failed", []string{down + "," + newStackDraft + "," + stopped}},
		{"next page", "", "1", "Failed", []string{stopped, down}},
		{"previous page", "", "1", "Failed", []string{down, stopped}},
		{"second page", "", "Cluster stopped", "Failed", []string{offline, stopped + "," + down}},
		{"mixed", "", "1", "Failed", []string{stopped + "," + offline + "," + down}},
		{"draft only", "", "1", "Failed", []string{newStackDraft + "," + down}},
		{"offline", "", "Deletion paused", "Removal failed", []string{offline + "," + deleting}},
		{"reconnected", "offline", "1", "Removal failed", []string{current + "," + deleting}},
		{"reconnected Healthy", "offline", "1", "Removal failed", []string{strings.Replace(current, "Degraded", "Healthy", 1) + "," + deleting}},
		{"reconnected Progressing", "offline", "1", "Removal failed", []string{strings.Replace(current, "Degraded", "Progressing", 1) + "," + deleting}},
		{"reconnected Suspended", "offline", "1", "Removal failed", []string{strings.Replace(current, "Degraded", "Suspended", 1) + "," + deleting}},
		{"reconnected Unknown", "offline", "Deletion paused", "Removal failed", []string{strings.Replace(current, "Degraded", "Unknown", 1) + "," + deleting}},
		{"separate readings", "offline", "Deletion paused", "Removal failed", []string{current, deleting}},
		{"held", "", "1", "Removal failed", []string{stopped + "," + removing}},
		{"stopped job", "", "Cluster stopped", "Stopped reporting", []string{stopped + "," + moving}},
		{"lost connection", "online", "0", "Last reported running", []string{offline + "," + moving}},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, args := range [][]string{{"list"}, {"get", "store"}, {"list", "store"}} {
				out, err := stackReadPages(t, http.StatusOK, test.lookup, test.pages, args...)
				if err != nil {
					t.Fatal(err)
				}
				if len(args) == 1 {
					if got := stackTableAttention(out, "store"); got != test.attention {
						t.Errorf("list attention = %q, want %q", got, test.attention)
					}
				} else if !strings.Contains(out, "Attention:    "+test.attention+"\n") || !strings.Contains(out, "job: "+test.job) {
					t.Errorf("%v: want attention %q, job %q", args, test.attention, test.job)
				}
			}
		})
	}
}

func TestStacksReadReconnect(t *testing.T) {
	const report = `"health_read_at":"2026-12-29T04:30:00Z","health_unknown_reason":null`
	for _, test := range []struct{ name, fields, health, attention string }{
		{"degraded", `"health":"Degraded",` + report, "Unhealthy", "1"},
		{"healthy", `"health":"Healthy",` + report, "Running", "0"},
		{"progressing", `"health":"Progressing",` + report, "Deploying", "0"},
		{"suspended", `"health":"Suspended",` + report, "Paused", "0"},
		{"missing", `"health":"Missing",` + report, "Missing", "1"},
		{"legacy", `"health":"Degraded"`, stackNotReported, stackNotReported},
		{"draft", `"draft":true,"health":"Degraded",` + report, stackNotReported, stackNotReported},
		{"invalid", `"health":"Degraded","health_read_at":"invalid"`, stackNotReported, stackNotReported},
		{"stale", `"health":"Missing","health_read_at":"2026-12-29T04:30:00Z","health_unknown_reason":"stale"`, stackNotReported, stackNotReported},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := `{"name":"store","state":"up","last_deploy":{"created_at":"2026-12-29T04:30:00Z","operation_status":"running"},
				"manifests":[{"state":"up","job":{"status":"running"}}],
				"addons":[{"state":"up","job":{"status":"success"},` + test.fields + `}]}`
			for _, args := range [][]string{{"list"}, {"get", "store"}, {"list", "store"}} {
				out, err := stackReadPages(t, http.StatusOK, "offline", []string{input}, args...)
				if err != nil {
					t.Fatal(err)
				}
				if len(args) == 1 {
					if got := stackTableAttention(out, "store"); got != test.attention {
						t.Errorf("list attention = %q, want %q", got, test.attention)
					}
					continue
				}
				_, addons, _ := strings.Cut(out, "  Addons:\n")
				if !strings.Contains(out, "Attention:    "+test.attention+"\n") || !strings.Contains(addons, "health: "+test.health) ||
					!strings.Contains(out, "job: Last reported running") || !strings.Contains(out, "Last reported in progress") {
					t.Errorf("%v: want attention %q, health %q and qualified activity", args, test.attention, test.health)
				}
			}
		})
	}
}
