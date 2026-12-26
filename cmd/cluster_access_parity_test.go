package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"ankra/internal/client"
)

const (
	clusterGroupsPath          = "/api/v1/org/organisation/cluster-groups"
	clusterGroupListing        = `{"groups":[{"id":"g1","name":"Payments","slug":"payments","description":"","membership_mode":"static"},{"id":"g2","name":"EU","slug":"eu","description":"","membership_mode":"dynamic","selector":{"region":"eu","environment":"production"}}]}`
	accessRevokeAllPath        = "/api/v1/clusters/" + testClusterID + "/access/revoke-all"
	heldUpdatesPath            = "/api/v1/org/clusters/" + testClusterID + "/held-platform-updates"
	revokeAllOrganisationsPath = "/api/v1/org/organisation"
	revokeAllOrganisations     = `[{"organisation_id":"org-acme","name":"Acme"},{"organisation_id":"org-other","name":"Other","user_current":true}]`
	revokeAllClusterListing    = `{"result":[{"id":"` + testClusterID + `","name":"demo","kind":"hetzner","organisation_id":"org-acme"}],"pagination":{"total_pages":1,"page":1,"page_size":1}}`
	creationEstimatePath       = "/api/v1/clusters/creation-estimate"
)

func requireParityExitCode(t *testing.T, runError error, expected int) {
	t.Helper()
	if runError == nil || exitCodeFor(runError) != expected {
		t.Fatalf("expected exit %d, got %v (exit %d)", expected, runError, exitCodeFor(runError))
	}
}

func promptsAnswerNo(t *testing.T) {
	t.Helper()
	previous := promptIsInteractive
	promptIsInteractive = func(io.Reader) bool { return true }
	t.Cleanup(func() { promptIsInteractive = previous })
}

// runClusterGroupsCommand is runClusterParityCommand for commands outside the
// cluster tree, whose flags it does not reset.
func runClusterGroupsCommand(t *testing.T, arguments ...string) (string, string, error) {
	t.Helper()
	groups, _, findError := orgCmd.Find([]string{"cluster-groups"})
	if findError != nil {
		t.Fatal(findError)
	}
	resetTreeFlags(t, groups.Commands()...)
	t.Cleanup(func() { resetTreeFlags(t, groups.Commands()...) })
	return runClusterParityCommand(t, append([]string{"org", "cluster-groups"}, arguments...)...)
}

func TestClusterGroupsListCreateAndClusters(t *testing.T) {
	recorder := newClusterParityServer(t, map[string]string{
		"GET " + clusterGroupsPath:                    clusterGroupListing,
		"POST " + clusterGroupsPath:                   `{"id":"g3","name":"Production","slug":"production","description":"","membership_mode":"dynamic"}`,
		"GET " + clusterGroupsPath + "/g2/membership": `{"cluster_ids":["c1","c2"]}`,
		"GET " + clusterGroupsPath + "/g1/membership": `{"cluster_ids":[]}`,
	})
	stdout, _, runError := runClusterGroupsCommand(t, "list")
	if runError != nil {
		t.Fatalf("list failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"payments", "static", "environment=production, region=eu"})

	if _, _, runError = runClusterGroupsCommand(t, "create", "Production", "--slug", "production", "--selector", "environment=production", "--selector", "region=eu"); runError != nil {
		t.Fatalf("create failed: %v", runError)
	}
	if _, _, runError = runClusterGroupsCommand(t, "create", "Payments", "--slug", "payments"); runError != nil {
		t.Fatalf("create failed: %v", runError)
	}
	requests := recorder.seen()
	selector, _ := requests[1].body["selector"].(map[string]any)
	if requests[1].body["membership_mode"] != "dynamic" || selector["environment"] != "production" || selector["region"] != "eu" {
		t.Fatalf("unexpected dynamic create: %+v", requests[1].body)
	}
	if _, hasSelector := requests[2].body["selector"]; hasSelector || requests[2].body["membership_mode"] != "static" {
		t.Fatalf("unexpected static create: %+v", requests[2].body)
	}

	stdout, _, runError = runClusterGroupsCommand(t, "clusters", "eu")
	if runError != nil || stdout != "c1\nc2\n" {
		t.Fatalf("clusters failed: %v %q", runError, stdout)
	}
	stdout, _, runError = runClusterGroupsCommand(t, "clusters", "g1")
	if runError != nil || !strings.Contains(stdout, "holds no clusters") {
		t.Fatalf("an empty group must say so: %v %q", runError, stdout)
	}
	_, _, runError = runClusterGroupsCommand(t, "clusters", "missing")
	requireParityExitCode(t, runError, exitNotFound)
	for _, arguments := range [][]string{{"create", "X"}, {"create", "X", "--slug", "x", "--selector", "region"}, {"create", "X", "--slug", "x", "--selector", "a=1", "--selector", "a=2"}} {
		_, _, runError = runClusterGroupsCommand(t, arguments...)
		requireParityExitCode(t, runError, exitUsage)
	}
}

func TestClusterGroupChangesAskFirst(t *testing.T) {
	recorder := newClusterParityServer(t, map[string]string{
		"GET /api/v1/clusters":                      clusterParityListing,
		"GET " + clusterGroupsPath:                  clusterGroupListing,
		"PUT " + clusterGroupsPath + "/g1/members":  `{"success":true}`,
		"PUT " + clusterGroupsPath + "/g1/selector": `{"success":true}`,
		"DELETE " + clusterGroupsPath + "/g1":       `{"success":true}`,
	})
	changes := [][]string{
		{"set-clusters", "payments", "demo"},
		{"set-clusters", "payments", "--empty"},
		{"set-selector", "payments", "region=eu"},
		{"delete", "payments"},
	}
	promptsAnswerNo(t)
	for _, change := range changes {
		_, _, runError := runClusterGroupsCommand(t, change...)
		requireParityExitCode(t, runError, exitCancelled)
	}
	for _, request := range recorder.seen() {
		if request.method != http.MethodGet {
			t.Fatalf("a declined change must send nothing: %+v", request)
		}
	}
	for _, change := range changes {
		if _, _, runError := runClusterGroupsCommand(t, append(slices.Clone(change), "--yes")...); runError != nil {
			t.Fatalf("%v failed: %v", change, runError)
		}
	}
	var writes []clusterParityRequest
	for _, request := range recorder.seen() {
		if request.method != http.MethodGet {
			writes = append(writes, request)
		}
	}
	if len(writes) != len(changes) {
		t.Fatalf("expected one write per change, got %+v", writes)
	}
	members, _ := writes[0].body["cluster_ids"].([]any)
	if len(members) != 1 || members[0] != testClusterID {
		t.Fatalf("a cluster name must be sent as its id: %+v", writes[0].body)
	}
	if none, isList := writes[1].body["cluster_ids"].([]any); !isList || len(none) != 0 {
		t.Fatalf("--empty must send an empty list, not null: %+v", writes[1].body)
	}
	_, _, runError := runClusterGroupsCommand(t, "set-clusters", "payments", "--yes")
	requireParityExitCode(t, runError, exitUsage)
}

func TestAccessWritesWithoutAReadableAnswerAreNotFailures(t *testing.T) {
	takePath := heldUpdatesPath + "/n1/take"
	recorder := newClusterParityServer(t, map[string]string{
		"GET /api/v1/clusters":                      clusterParityListing,
		"GET " + clusterGroupsPath:                  clusterGroupListing,
		"POST " + clusterGroupsPath:                 "",
		"PUT " + clusterGroupsPath + "/g1/members":  "",
		"PUT " + clusterGroupsPath + "/g1/selector": "",
		"DELETE " + clusterGroupsPath + "/g1":       "",
		"POST " + takePath:                          "",
	})
	for _, route := range []string{"PUT " + clusterGroupsPath + "/g1/members", "PUT " + clusterGroupsPath + "/g1/selector", "DELETE " + clusterGroupsPath + "/g1"} {
		recorder.statuses[route] = http.StatusGatewayTimeout
	}
	for _, scenario := range []struct {
		arguments []string
		check     string
	}{
		{[]string{"create", "Payments", "--slug", "payments"}, "cluster-groups list"},
		{[]string{"set-clusters", "payments", "demo", "--yes"}, "cluster-groups clusters payments"},
		{[]string{"set-selector", "payments", "region=eu", "--yes"}, "cluster-groups list"},
		{[]string{"delete", "payments", "--yes"}, "cluster-groups list"},
	} {
		_, _, runError := runClusterGroupsCommand(t, scenario.arguments...)
		requireParityExitCode(t, runError, exitError)
		assertContainsAll(t, runError.Error(), []string{"may or may not have been done", scenario.check})
	}
	_, _, runError := runClusterParityCommand(t, "cluster", "held-updates", "take", "n1", "--fingerprint", "fp1")
	requireParityExitCode(t, runError, exitError)
	assertContainsAll(t, runError.Error(), []string{"may or may not have been done", "held-updates list"})
}

func TestAccessRevokeAllConfirmsAndReports(t *testing.T) {
	recorder := newClusterParityServer(t, map[string]string{
		"GET /api/v1/clusters":              revokeAllClusterListing,
		"GET " + revokeAllOrganisationsPath: revokeAllOrganisations,
		"POST " + accessRevokeAllPath:       `{"revoked_tokens":4,"deleted_grants":2,"retained_role_grants":1,"retained_role_grants_reason":"the role would re-create it"}`,
	})
	promptsAnswerNo(t)
	_, stderr, runError := runClusterParityCommand(t, "cluster", "access", "revoke-all")
	requireParityExitCode(t, runError, exitCancelled)
	assertContainsAll(t, stderr, []string{"cluster 'demo'", `organisation "Acme" (org-acme)`, "every access grant made by hand", "[y/N]"})
	for _, request := range recorder.seen() {
		if request.path == accessRevokeAllPath {
			t.Fatal("a declined revoke-all must not be sent")
		}
	}
	promptsNotInteractive(t)
	_, _, runError = runClusterParityCommand(t, "cluster", "access", "revoke-all")
	requireParityExitCode(t, runError, exitUsage)

	stdout, _, runError := runClusterParityCommand(t, "cluster", "access", "revoke-all", "--yes")
	if runError != nil {
		t.Fatalf("revoke-all failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"Revoked tokens:   4", "Deleted grants:   2", "Kept role grants: 1", "the role would re-create it"})

	stdout, _, runError = runClusterParityCommand(t, "cluster", "access", "revoke-all", "--yes", "-o", "json")
	if runError != nil || !strings.Contains(stdout, `"retained_role_grants_reason"`) {
		t.Fatalf("-o json failed: %v %q", runError, stdout)
	}

	recorder.responses["POST "+accessRevokeAllPath] = `{"revoked_tokens":0,"deleted_grants":0,"retained_role_grants":0,"retained_role_grants_reason":null}`
	stdout, _, runError = runClusterParityCommand(t, "cluster", "access", "revoke-all", "--yes")
	if runError != nil || strings.Contains(stdout, "Kept") {
		t.Fatalf("nothing kept must not be reported as kept: %v %q", runError, stdout)
	}

	recorder.responses["POST "+accessRevokeAllPath] = `{"detail":"permission_denied","permission":"kube_access.manage"}`
	recorder.statuses["POST "+accessRevokeAllPath] = http.StatusForbidden
	_, _, runError = runClusterParityCommand(t, "cluster", "access", "revoke-all", "--yes")
	requireParityExitCode(t, runError, exitForbidden)
	if strings.Contains(runError.Error(), "partly revoked") {
		t.Fatalf("a refusal revoked nothing: %v", runError)
	}

	recorder.responses["POST "+accessRevokeAllPath] = `{"detail":"Internal server error"}`
	recorder.statuses["POST "+accessRevokeAllPath] = http.StatusInternalServerError
	_, _, runError = runClusterParityCommand(t, "cluster", "access", "revoke-all", "--yes")
	if runError == nil {
		t.Fatal("a failed revoke-all must fail the command")
	}
	assertContainsAll(t, runError.Error(), []string{"may be partly revoked", "again is safe"})
}

func TestAccessRevokeAllNeverFollowsTheClusterToAnotherOrganisation(t *testing.T) {
	var mutex sync.Mutex
	revocations := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		answer := `{"result":[],"pagination":{"total_pages":0,"page":1,"page_size":1}}`
		switch request.URL.Path {
		case accessRevokeAllPath:
			mutex.Lock()
			revocations++
			mutex.Unlock()
			answer = `{"revoked_tokens":1,"deleted_grants":1,"retained_role_grants":0}`
		case revokeAllOrganisationsPath:
			answer = revokeAllOrganisations
		case "/api/v1/clusters":
			if request.Header.Get("X-Ankra-Organisation-Id") == "org-acme" {
				answer = revokeAllClusterListing
			}
		default:
			writer.WriteHeader(http.StatusNotFound)
			answer = `{"detail":"Not Found"}`
		}
		_, _ = writer.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)
	writeSelectedClusterJSON(t)
	setMockClient(t, client.New("test-token", server.URL))

	for _, arguments := range [][]string{{}, {"--cluster", testClusterID}} {
		_, _, runError := runClusterParityCommand(t, append([]string{"cluster", "access", "revoke-all", "--yes"}, arguments...)...)
		requireParityExitCode(t, runError, exitNotFound)
		assertContainsAll(t, runError.Error(), []string{`belongs to "Acme" (org-acme)`, "ankra --org org-acme"})
	}
	mutex.Lock()
	defer mutex.Unlock()
	if revocations != 0 {
		t.Fatalf("revoke-all reached another organisation %d times", revocations)
	}
}

func TestHeldUpdatesList(t *testing.T) {
	recorder := newClusterParityServer(t, map[string]string{
		"GET " + heldUpdatesPath: `{"items":[{"id":"n1","title":"A platform add-on update is waiting for you","state":"open","data":{"fingerprint":"fp1","pin_moves_held":[{"stack":"monitoring","member_kind":"addon","member":"grafana","pin_kind":"version","running":"8.1.0","pinned":"8.2.0","reason":"production"}]}}],"total":1,"page":1,"page_size":25,"total_pages":1}`,
	})
	stdout, _, runError := runClusterParityCommand(t, "cluster", "held-updates", "list")
	if runError != nil {
		t.Fatalf("list failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"A platform add-on update is waiting for you", "n1", "fp1", "grafana", "8.1.0 -> 8.2.0", "production"})
	request := requireOneClusterParityRequest(t, recorder, http.MethodGet, heldUpdatesPath)
	assertContainsAll(t, request.query, []string{"page=1", "page_size=25"})
	stdout, _, runError = runClusterParityCommand(t, "cluster", "held-updates", "list", "-o", "json")
	if runError != nil || !strings.Contains(stdout, `"pin_moves_held"`) || !strings.Contains(stdout, `"fp1"`) {
		t.Fatalf("-o json failed: %v %q", runError, stdout)
	}
	recorder.responses["GET "+heldUpdatesPath] = `{"items":[],"total":0,"page":1,"page_size":25,"total_pages":0}`
	stdout, _, runError = runClusterParityCommand(t, "cluster", "held-updates", "list")
	if runError != nil || !strings.Contains(stdout, "is shown to you") {
		t.Fatalf("an empty list must say so: %v %q", runError, stdout)
	}
	recorder.responses["GET "+heldUpdatesPath] = `{"items":[],"total":3,"page":9,"page_size":25,"total_pages":1}`
	stdout, _, runError = runClusterParityCommand(t, "cluster", "held-updates", "list", "--page", "9")
	if runError != nil || !strings.Contains(stdout, "Page 9 is past the end: 3 notifications wait") {
		t.Fatalf("a page past the end must not say none wait: %v %q", runError, stdout)
	}
	_, _, runError = runClusterParityCommand(t, "cluster", "held-updates", "list", "--page", "0")
	requireParityExitCode(t, runError, exitUsage)
	recorder.responses["GET "+heldUpdatesPath] = `{"detail":"Cluster not found"}`
	recorder.statuses["GET "+heldUpdatesPath] = http.StatusNotFound
	_, _, runError = runClusterParityCommand(t, "cluster", "held-updates", "list")
	requireParityExitCode(t, runError, exitNotFound)
}

func TestCreationShapeOf(t *testing.T) {
	three := 3
	groups := []client.AddNodeGroupRequest{{InstanceType: "large", Count: 2}, {InstanceType: "large", Count: 1}, {InstanceType: "idle", Count: 0}}
	for name, scenario := range map[string]struct {
		request  any
		expected client.ClusterCreationShape
		isKnown  bool
	}{
		"hetzner": {client.CreateHetznerClusterRequest{Location: "fsn1", Distribution: "k3s", ControlPlaneCount: 3, ControlPlaneServerType: "cx33", WorkerCount: 2, WorkerServerType: "cx43"},
			client.ClusterCreationShape{Provider: "hetzner", Location: "fsn1", Distribution: "k3s", ControlPlaneCount: 3, ControlPlaneType: "cx33", WorkerCount: 2, WorkerType: "cx43"}, true},
		"ovh node groups": {client.CreateOvhClusterRequest{Region: "GRA", ControlPlaneCount: 1, ControlPlaneFlavorID: "b3-8", NodeGroups: groups},
			client.ClusterCreationShape{Provider: "ovh", Location: "GRA", Distribution: "kubeadm", ControlPlaneCount: 1, ControlPlaneType: "b3-8", WorkerCount: 3, WorkerType: "large"}, true},
		"upcloud without workers": {client.CreateUpcloudClusterRequest{Zone: "se-sto1", ControlPlaneCount: 1, ControlPlanePlan: "2xCPU-4GB"},
			client.ClusterCreationShape{Provider: "upcloud", Location: "se-sto1", Distribution: "kubeadm", ControlPlaneCount: 1, ControlPlaneType: "2xCPU-4GB"}, true},
		"digitalocean": {client.CreateDigitaloceanClusterRequest{Region: "ams3", ControlPlaneCount: 1, ControlPlaneSize: "s-2", WorkerCount: 1, WorkerSize: "s-4"},
			client.ClusterCreationShape{Provider: "digitalocean", Location: "ams3", Distribution: "kubeadm", ControlPlaneCount: 1, ControlPlaneType: "s-2", WorkerCount: 1, WorkerType: "s-4"}, true},
		"scaleway default workers": {client.CreateScalewayClusterRequest{Region: "fr-par", Zone: "fr-par-1", ControlPlaneType: "PRO2-S", WorkerType: "PRO2-M"},
			client.ClusterCreationShape{Provider: "scaleway", Location: "fr-par-1", Distribution: "kubeadm", ControlPlaneCount: 1, ControlPlaneType: "PRO2-S", WorkerCount: 1, WorkerType: "PRO2-M"}, true},
		"ankracloud": {client.CreateAnkraCloudClusterRequest{Zone: "se-sto1", ControlPlaneCount: 3, ControlPlanePlan: "a", WorkerCount: &three, WorkerPlan: "b"},
			client.ClusterCreationShape{Provider: "ankracloud", Location: "se-sto1", Distribution: "kubeadm", ControlPlaneCount: 3, ControlPlaneType: "a", WorkerCount: 3, WorkerType: "b"}, true},
		"aws size left to the platform": {client.CreateAwsClusterRequest{Region: "eu-north-1", ControlPlaneType: "m6i.large"}, client.ClusterCreationShape{}, false},
		"proxmox mixed groups": {client.CreateProxmoxClusterRequest{Node: "pve1", ControlPlaneCount: 1, ControlPlaneInstanceType: "small",
			NodeGroups: []client.CreateNodeGroupRequest{{InstanceType: "a", Count: 1}, {InstanceType: "b", Count: 1}}}, client.ClusterCreationShape{}, false},
		"morpheus": {client.CreateMorpheusClusterRequest{CloudID: 7, ControlPlaneCount: 1, ControlPlanePlanID: 11, WorkerCount: 2, WorkerPlanID: 12},
			client.ClusterCreationShape{Provider: "morpheus", Location: "7", Distribution: "kubeadm", ControlPlaneCount: 1, ControlPlaneType: "11", WorkerCount: 2, WorkerType: "12"}, true},
		"unknown request": {struct{}{}, client.ClusterCreationShape{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			shape, isKnown := creationShapeOf(scenario.request)
			if isKnown != scenario.isKnown || (isKnown && shape != scenario.expected) {
				t.Fatalf("got %+v (%v), want %+v (%v)", shape, isKnown, scenario.expected, scenario.isKnown)
			}
		})
	}
}

func TestPrintCreationEstimateNeverStopsACreate(t *testing.T) {
	request := client.CreateHetznerClusterRequest{Location: "fsn1", ControlPlaneCount: 1, ControlPlaneServerType: "cx33"}
	for name, scenario := range map[string]struct {
		answer   string
		status   int
		expected string
	}{
		"available":  {`{"status":"available","typical_seconds":540,"slow_seconds":900}`, 0, "Setup time: usually about 9 minutes, up to 15 minutes when it is slow.\n"},
		"same slow":  {`{"status":"available","typical_seconds":60,"slow_seconds":70}`, 0, "Setup time: usually about 1 minute.\n"},
		"no history": {`{"status":"insufficient_history"}`, 0, "Setup time: no history yet for this shape.\n"},
		"not known":  {`{"status":"unavailable"}`, 0, ""},
		"refused":    {`{"detail":"permission_denied"}`, http.StatusForbidden, ""},
	} {
		t.Run(name, func(t *testing.T) {
			recorder := newClusterParityServer(t, map[string]string{"GET " + creationEstimatePath: scenario.answer})
			recorder.statuses["GET "+creationEstimatePath] = scenario.status
			command := newClusterAccessRevokeAllCommand()
			var stdout, stderr strings.Builder
			command.SetOut(&stdout)
			command.SetErr(&stderr)
			printCreationEstimate(command, request)
			if stderr.String() != scenario.expected || stdout.String() != "" {
				t.Fatalf("stderr %q stdout %q, want %q", stderr.String(), stdout.String(), scenario.expected)
			}
			query := requireOneClusterParityRequest(t, recorder, http.MethodGet, creationEstimatePath).query
			assertContainsAll(t, query, []string{"provider=hetzner", "location=fsn1", "distribution=kubeadm", "control_plane_count=1", "control_plane_type=cx33", "worker_count=0"})
			if strings.Contains(query, "worker_type") {
				t.Fatalf("worker_type must be left out without workers: %s", query)
			}
		})
	}
}
