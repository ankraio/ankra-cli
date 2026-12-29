package cmd

import (
	"bytes"
	"encoding/json"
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
    "trigger":null,"trigger_cause":{"message":"private-trigger","details":{"future":true}},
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

// Exercise the real read and command tree. Each invocation gets just one
// page, with no follow-up reads to fill in missing observations.
func stackReadCommand(t *testing.T, status int, stacks string, args ...string) (string, error) {
	t.Helper()
	writeSelectedClusterJSON(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/api/v1/org/clusters/imported/"+testClusterID+"/stacks?page=1&page_size=100" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"stacks":[` + stacks + `],"pagination":{"total_pages":1}}`))
	}))
	defer server.Close()
	setMockClient(t, client.New("synthetic", server.URL))
	resetTreeFlags(t, clusterStacksCmd.Commands()...)
	t.Cleanup(func() { resetTreeFlags(t, clusterStacksCmd.Commands()...) })
	var output string
	var err error
	human := captureStdout(t, func() {
		output, err = executeCommand(append([]string{"cluster", "stacks"}, args...)...)
	})
	if calls.Load() != 1 {
		t.Errorf("%v sent %d requests, want one", args, calls.Load())
	}
	t.Logf("%v\n%s", args, stripANSICodes(output+human))
	return stripANSICodes(output + human), err
}

func TestStacksReadDetails(t *testing.T) {
	var previous string
	for _, verb := range []string{"list", "get"} {
		out, err := stackReadCommand(t, http.StatusOK, stackReadSample, verb, " SHOP ")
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
		if strings.Contains(out, "private-") || strings.Contains(out, "fc9af83c") || strings.Contains(out, "16:07") {
			t.Errorf("leaked internal details or used update time:\n%s", out)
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
			out, err := stackReadCommand(t, http.StatusOK, stackReadSample+","+legacyStackRead+`,{"name":"uninstalled-optional-storage","state":"failed","description":"An optional component for development","uninstalled":true,"last_deploy":null}`, "list")
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"LAST DEPLOY", "ATTENTION", "2026-12-29", "12:07 UTC", "Failed", "Not reported", "shop", "legacy", "Checkout", "services", "✓ up"} {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q in\n%s", want, out)
				}
			}
			if !strings.Contains(out, "│ 3            │") || strings.Contains(out, "private-") {
				t.Errorf("expected three affected parts and no private fields:\n%s", out)
			}
			if strings.Contains(out, "shop Checkout") {
				t.Errorf("name was joined to description:\n%s", out)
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
					input += "," + legacyStackRead + "," + noDeploy
				}
				out, err := stackReadCommand(t, http.StatusOK, input, append(args, "-o", format)...)
				if err != nil {
					t.Fatal(err)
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
	original := clusterStacksGetCmd.Args
	t.Cleanup(func() { clusterStacksGetCmd.Args = original })
	wrapArgsValidators(clusterStacksGetCmd)
	for _, args := range [][]string{{}, {"one", "two"}} {
		_, err := executeCommand(append([]string{"cluster", "stacks", "get"}, args...)...)
		if exitCodeFor(err) != exitUsage {
			t.Errorf("get %v: want usage error, got %v", args, err)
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
		out, err := stackReadCommand(t, http.StatusOK, test.stack, "get", "legacy")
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
		{nil, "In progress"},
		{[]string{"--cluster", "test-cluster"}, "Stopped reporting"},
	} {
		resetTreeFlags(t, clusterStacksGetCmd)
		out := runPortalLinkCommand(t, clusterStacksGetCmd, append([]string{"cluster", "stacks", "get", "shop"}, test.args...)...)
		if !strings.Contains(out, test.want) {
			t.Errorf("%v missing %q in\n%s", test.args, test.want, out)
		}
	}
}

func TestStacksReadClusterAvailability(t *testing.T) {
	var stack client.ClusterStackListItem
	if err := json.Unmarshal([]byte(`{"name":"store","addons":[{"state":"up","job":{"status":"failed"},"health":null,"health_unknown_reason":"cluster_stopped"}]}`), &stack); err != nil {
		t.Fatal(err)
	}
	for state, want := range map[string]string{"": "Cluster stopped", "starting": "Cluster starting", "offline": "1"} {
		if got := readStackStatus(&stack, state).attention; got != want {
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
		{"stopping rollup", `{"state":"up","addons":[{"state":"stopping","job":{"status":"failed"}},
		    {"state":"stopping","job":{"name":"uninstall_addon","status":"timeout"}}]}`, "1"},
		{"down", `{"state":"down","addons":[{"state":"down","job":{"status":"failed"},"health":"Missing"}]}`, "0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stack client.ClusterStackListItem
			if err := json.Unmarshal([]byte(test.stack), &stack); err != nil {
				t.Fatal(err)
			}
			if got := readStackStatus(&stack, "").attention; got != test.want {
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
		if got := lastStackDeploy(stack.LastDeploy, false); !strings.HasSuffix(got, want) {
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
		if got := stackHealth(report, "up", false); got != want {
			t.Errorf("health %s = %s, want %s", value, got, want)
		}
	}
}
