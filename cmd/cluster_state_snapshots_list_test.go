package cmd

// `ankra cluster state-snapshots list` against a scripted platform: the real
// client talks to an httptest server that answers the cluster lookup and the
// provider's list route, so the path and query each run sends are pinned on
// the request itself. The bodies are in the shape the cluster's openapi.json
// declares (StateSnapshotListResponse; ankra-hn630j.3).

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// stateSnapshotListBody lists a capture this CLI does not know the trigger
// of, a verified pre-upgrade capture in a named vault, a restorable stop
// capture in the Ankra-managed vault and a failed capture with no vault.
const stateSnapshotListBody = `{"cluster_id":"` + testClusterID + `","snapshots":[` +
	`{"id":"5f3a1c2e-0000-4000-8000-000000000004","trigger":"pre_upgrade_worker","trigger_description":"Unknown trigger \"pre_upgrade_worker\"",` +
	`"status":"captured","distribution":"k3s","kube_version":"v1.34.1+k3s1","target_kube_version":null,"verification":"read_back_twice",` +
	`"created_at":"2026-11-30T12:00:00Z","captured_at":"2026-11-30T12:01:00Z","restored_at":null,"expires_at":null,` +
	`"size_bytes":1048576,"restorable":false,"not_restorable_reason":"This version of Ankra does not know its trigger, so it never restores it.",` +
	`"execution_id":null,"vault":{"id":null,"name":null,"ownership":"orbit_vault"}},` +
	`{"id":"5f3a1c2e-0000-4000-8000-000000000003","trigger":"pre_upgrade","trigger_description":"Before upgrading the control plane to v1.34.1+k3s1",` +
	`"status":"captured","distribution":"k3s","kube_version":"v1.33.4+k3s1","target_kube_version":"v1.34.1+k3s1","verification":"verified",` +
	`"created_at":"2026-11-30T10:00:00Z","captured_at":"2026-11-30T10:02:00Z","restored_at":null,"expires_at":null,` +
	`"size_bytes":12939264,"restorable":false,"not_restorable_reason":"A capture taken before an upgrade cannot be restored by a start yet.",` +
	`"execution_id":"9e1d2c3b-0000-4000-8000-000000000001","vault":{"id":"7a6b5c4d-0000-4000-8000-000000000001","name":"prod-vault","ownership":"organisation"}},` +
	`{"id":"5f3a1c2e-0000-4000-8000-000000000002","trigger":"stop","trigger_description":"When the cluster was stopped",` +
	`"status":"captured","distribution":"kubeadm","kube_version":"v1.33.4","target_kube_version":null,"verification":"not_read_back",` +
	`"created_at":"2026-11-29T18:00:00Z","captured_at":"2026-11-29T18:00:40Z","restored_at":null,"expires_at":null,` +
	`"size_bytes":4096,"restorable":true,"not_restorable_reason":null,` +
	`"execution_id":null,"vault":{"id":null,"name":null,"ownership":"ankra_managed"}},` +
	`{"id":"5f3a1c2e-0000-4000-8000-000000000001","trigger":"scheduled","trigger_description":"Routine backup of the running cluster",` +
	`"status":"failed","distribution":"k3s","kube_version":null,"target_kube_version":null,"verification":"failed",` +
	`"created_at":"2026-11-29T06:00:00Z","captured_at":null,"restored_at":null,"expires_at":null,` +
	`"size_bytes":null,"restorable":false,"not_restorable_reason":"Its capture failed.","execution_id":null,"vault":null}` +
	`],"limit":4,"truncated":true}`

type stateSnapshotListServer struct {
	mutex    sync.Mutex
	kind     string
	body     string
	status   int
	requests []string
}

func newStateSnapshotListServer(t *testing.T, kind string, body string) *stateSnapshotListServer {
	t.Helper()
	recorder := &stateSnapshotListServer{kind: kind, body: body, status: http.StatusOK}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		recorder.mutex.Lock()
		defer recorder.mutex.Unlock()
		if request.Method == http.MethodGet && request.URL.Path == "/api/v1/clusters" {
			// The cluster lookup: a selected cluster is stored as id and
			// name, so the command asks the platform for its kind.
			_, _ = writer.Write([]byte(`{"result":[{"id":"` + request.URL.Query().Get("cluster_id") +
				`","name":"test-cluster","kind":"` + recorder.kind + `"}],"pagination":{"total_count":1}}`))
			return
		}
		recorder.requests = append(recorder.requests, request.Method+" "+request.URL.RequestURI())
		if !strings.HasSuffix(request.URL.Path, "/state-snapshots") {
			writer.WriteHeader(http.StatusNotFound)
			_, _ = writer.Write([]byte(`{"detail":"unscripted route in test"}`))
			return
		}
		writer.WriteHeader(recorder.status)
		_, _ = writer.Write([]byte(recorder.body))
	}))
	t.Cleanup(server.Close)
	writeSelectedClusterJSON(t)
	setMockClient(t, client.New("test-token", server.URL))
	return recorder
}

func (recorder *stateSnapshotListServer) seen() []string {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	return append([]string{}, recorder.requests...)
}

func runStateSnapshotList(t *testing.T, arguments ...string) (string, string, error) {
	t.Helper()
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(stderr)
	rootCmd.SetArgs(append([]string{"cluster", "state-snapshots", "list"}, arguments...))
	var commands []*cobra.Command
	for _, candidate := range clusterCmd.Commands() {
		if candidate.Name() == "state-snapshots" {
			commands = append([]*cobra.Command{candidate}, candidate.Commands()...)
		}
	}
	resetTreeFlags(t, commands...)
	t.Cleanup(func() { resetTreeFlags(t, commands...) })
	runError := rootCmd.Execute()
	return stdout.String(), stderr.String(), runError
}

const stateSnapshotListTestPath = "/api/v1/clusters/hetzner/" + testClusterID + "/state-snapshots"

func TestStateSnapshotListPrintsEveryRowAndWhatItMeans(t *testing.T) {
	recorder := newStateSnapshotListServer(t, "hetzner", stateSnapshotListBody)
	stdout, stderr, runError := runStateSnapshotList(t)
	if runError != nil {
		t.Fatalf("list failed: %v (stderr %q)", runError, stderr)
	}
	if requests := recorder.seen(); len(requests) != 1 || requests[0] != "GET "+stateSnapshotListTestPath+"?limit=50" {
		t.Fatalf("expected one GET of the list with the default limit, got %v", requests)
	}
	assertContainsAll(t, stdout, []string{
		"State snapshots of cluster 'test-cluster', newest first",
		// An unknown trigger, verification and vault ownership are shown
		// as the platform sent them.
		"pre_upgrade_worker", "read_back_twice", "orbit_vault",
		"v1.33.4+k3s1 -> v1.34.1+k3s1", "prod-vault", "12.3 MiB",
		"not read back", "Ankra-managed vault", "4.0 KiB",
		"unknown", // the failed capture's size is unknown, never 0 B
		"Captured, but a start does not restore:",
		"5f3a1c2e-0000-4000-8000-000000000003: A capture taken before an upgrade cannot be restored by a start yet.",
		"Showing the newest 4. The cluster has older snapshots: --limit lists up to 200.",
		"ankra cluster hetzner start test-cluster --restore-snapshot-id <id>",
	})
	if strings.Contains(stdout, "Its capture failed.") {
		t.Fatalf("a failed capture's refusal belongs to its status, not the restore notes:\n%s", stdout)
	}
	if strings.Contains(stdout, "0 B") {
		t.Fatalf("an unknown size must not read as an empty backup:\n%s", stdout)
	}
}

func TestStateSnapshotListJSONIsThePlatformsAnswer(t *testing.T) {
	newStateSnapshotListServer(t, "hetzner", stateSnapshotListBody)
	stdout, _, runError := runStateSnapshotList(t, "-o", "json", "--limit", "4")
	if runError != nil {
		t.Fatalf("list -o json failed: %v", runError)
	}
	var got, want any
	if decodeError := json.Unmarshal([]byte(stdout), &got); decodeError != nil {
		t.Fatalf("stdout is not JSON: %v: %q", decodeError, stdout)
	}
	_ = json.Unmarshal([]byte(stateSnapshotListBody), &want)
	gotEncoded, _ := json.Marshal(got)
	wantEncoded, _ := json.Marshal(want)
	if string(gotEncoded) != string(wantEncoded) {
		t.Fatalf("-o json changed the platform's answer:\n got %s\nwant %s", gotEncoded, wantEncoded)
	}
}

func TestStateSnapshotListSendsTheLimitAndSaysWhenNothingIsThere(t *testing.T) {
	recorder := newStateSnapshotListServer(t, "ankracloud",
		`{"cluster_id":"`+testClusterID+`","snapshots":[],"limit":200,"truncated":false}`)
	stdout, _, runError := runStateSnapshotList(t, "--limit", "200")
	if runError != nil {
		t.Fatalf("list failed: %v", runError)
	}
	if requests := recorder.seen(); len(requests) != 1 ||
		requests[0] != "GET /api/v1/clusters/ankracloud/"+testClusterID+"/state-snapshots?limit=200" {
		t.Fatalf("requests = %v", requests)
	}
	if strings.TrimSpace(stdout) != "Cluster 'test-cluster' has no state snapshots." {
		t.Fatalf("stdout = %q", stdout)
	}
}

func TestStateSnapshotListRefusesAnOutOfRangeLimitAndSendsNothing(t *testing.T) {
	for _, limit := range []string{"0", "201"} {
		recorder := newStateSnapshotListServer(t, "hetzner", stateSnapshotListBody)
		_, _, runError := runStateSnapshotList(t, "--limit", limit)
		if code := exitCodeFor(runError); code != exitUsage {
			t.Fatalf("--limit %s: exit code %d (%v), want %d", limit, code, runError, exitUsage)
		}
		if requests := recorder.seen(); len(requests) != 0 {
			t.Fatalf("--limit %s sent %v", limit, requests)
		}
	}
}

func TestStateSnapshotListRefusesAClusterAnkraDidNotProvision(t *testing.T) {
	recorder := newStateSnapshotListServer(t, "imported", stateSnapshotListBody)
	_, _, runError := runStateSnapshotList(t)
	if code := exitCodeFor(runError); code != exitUsage {
		t.Fatalf("exit code %d (%v), want %d", code, runError, exitUsage)
	}
	if runError == nil || !strings.Contains(runError.Error(), "state snapshots") {
		t.Fatalf("error = %v", runError)
	}
	if requests := recorder.seen(); len(requests) != 0 {
		t.Fatalf("an imported cluster sent %v", requests)
	}
}

func TestStateSnapshotListErrorsMapToExitCodes(t *testing.T) {
	cluster := client.ClusterListItem{ID: testClusterID, Name: "test-cluster", Kind: "hetzner"}
	cases := []struct {
		name string
		err  error
		code int
	}{
		{"forbidden", &client.UnexpectedResponseError{StatusCode: http.StatusForbidden}, exitForbidden},
		{"cluster outside the organisation", &client.UnexpectedResponseError{StatusCode: http.StatusNotFound, Detail: "Cluster not found"}, exitNotFound},
		{"platform without the route", &client.UnexpectedResponseError{StatusCode: http.StatusNotFound, Detail: "Not Found"}, exitError},
		{"404 without a detail", &client.UnexpectedResponseError{StatusCode: http.StatusNotFound}, exitError},
		{"refused limit", &client.UnexpectedResponseError{StatusCode: http.StatusUnprocessableEntity}, exitUsage},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := exitCodeFor(stateSnapshotListError(testCase.err, cluster)); got != testCase.code {
				t.Fatalf("exit code %d, want %d", got, testCase.code)
			}
		})
	}
	if plain := stateSnapshotListError(errors.New("boom"), cluster); plain == nil {
		t.Fatal("an unclassified error must still be returned")
	}
}

func TestStateSnapshotListNotFoundFromThePlatformExitsThree(t *testing.T) {
	recorder := newStateSnapshotListServer(t, "hetzner", `{"detail":"Cluster not found"}`)
	recorder.status = http.StatusNotFound
	_, _, runError := runStateSnapshotList(t)
	if code := exitCodeFor(runError); code != exitNotFound {
		t.Fatalf("exit code %d (%v), want %d", code, runError, exitNotFound)
	}
}

// The kinds cluster mounts GET /api/v1/clusters/<kind>/{cluster_id}/state-snapshots
// for, read off its openapi.json (ankra-hn630j.3). The command reaches the
// list through providerFamilies, so a kind the platform adds or drops shows
// up here.
func TestStateSnapshotListServesEveryProviderThePlatformListsFor(t *testing.T) {
	platformKinds := []string{
		"ankracloud", "aws", "digitalocean", "hetzner", "morpheus", "ovh", "proxmox", "scaleway", "upcloud",
	}
	if got := slices.Sorted(maps.Keys(providerFamilies)); !slices.Equal(got, platformKinds) {
		t.Fatalf("provider families %v; the platform lists state snapshots for %v", got, platformKinds)
	}
}
