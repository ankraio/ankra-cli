package cmd

// The API firewall of an Ankra Cloud managed cluster against a scripted
// platform: `ankra cluster managed create --api-firewall`, `api-firewall
// get|set` and the line `managed status` prints. The commands run through the
// real client, so what is asserted is the request the platform would receive.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"ankra/internal/client"
)

const (
	apiFirewallManagedPath = "/api/v1/clusters/managed/ankracloud_k8s"
	apiFirewallStatusPath  = apiFirewallManagedPath + "/" + testClusterID + "/status"
	apiFirewallChangePath  = apiFirewallManagedPath + "/" + testClusterID + "/api-firewall"
)

type apiFirewallRequest struct {
	method string
	path   string
	raw    string
	body   map[string]any
}

// apiFirewallPlatform answers the managed status read, the API firewall
// change and the managed create like the platform. currentFirewall is the
// JSON of the api_firewall the status carries; empty leaves the field out.
// changeAnswer, when set, is the whole body a change is answered with.
type apiFirewallPlatform struct {
	mutex           sync.Mutex
	requests        []apiFirewallRequest
	currentFirewall string
	statusCode      int
	changeCode      int
	changeDetail    string
	changeAnswer    string
}

func newAPIFirewallPlatform(t *testing.T, currentFirewall string) (*apiFirewallPlatform, *client.Client) {
	t.Helper()
	platform := &apiFirewallPlatform{currentFirewall: currentFirewall}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		recorded := apiFirewallRequest{method: request.Method, path: request.URL.Path}
		if raw, _ := io.ReadAll(request.Body); len(raw) > 0 {
			recorded.raw = string(raw)
			if decodeError := json.Unmarshal(raw, &recorded.body); decodeError != nil {
				t.Errorf("the request body is not a JSON object: %v: %s", decodeError, raw)
			}
		}
		platform.mutex.Lock()
		defer platform.mutex.Unlock()
		platform.requests = append(platform.requests, recorded)
		switch {
		case request.Method == http.MethodGet && request.URL.Path == apiFirewallStatusPath:
			if platform.statusCode != 0 {
				writer.WriteHeader(platform.statusCode)
				_, _ = writer.Write([]byte(`{"detail":"The cluster's status cannot be read"}`))
				return
			}
			firewallField := ""
			if platform.currentFirewall != "" {
				firewallField = `,"api_firewall":` + platform.currentFirewall
			}
			_, _ = writer.Write([]byte(`{"cluster_id":"` + testClusterID + `","provider_cluster_id":"k-1","status":"running","version":"1.33.2","endpoint":"https://k-1.example.test:6443","cni":"cilium","node_pools":[{"name":"workers","size":"c2-m4","count":2}]` + firewallField + `}`))
		case request.Method == http.MethodPut && request.URL.Path == apiFirewallChangePath:
			if platform.changeCode != 0 {
				writer.WriteHeader(platform.changeCode)
				_ = json.NewEncoder(writer).Encode(map[string]string{"detail": platform.changeDetail})
				return
			}
			if platform.changeAnswer != "" {
				_, _ = writer.Write([]byte(platform.changeAnswer))
				return
			}
			_ = json.NewEncoder(writer).Encode(map[string]any{
				"cluster_id": testClusterID,
				"api_firewall": map[string]any{
					"enabled":          recorded.body["enabled"],
					"allowed_networks": recorded.body["allowed_networks"],
				},
				"applied_by": "platform",
			})
		case request.Method == http.MethodPost && request.URL.Path == apiFirewallManagedPath:
			_, _ = writer.Write([]byte(`{"cluster_id":"` + testClusterID + `","name":"demo"}`))
		default:
			writer.WriteHeader(http.StatusNotFound)
			_, _ = writer.Write([]byte(`{"detail":"not found"}`))
		}
	}))
	t.Cleanup(server.Close)
	return platform, client.New("test-token", server.URL)
}

func (platform *apiFirewallPlatform) sent(method string) []apiFirewallRequest {
	platform.mutex.Lock()
	defer platform.mutex.Unlock()
	var matching []apiFirewallRequest
	for _, request := range platform.requests {
		if request.method == method {
			matching = append(matching, request)
		}
	}
	return matching
}

// runAPIFirewall runs the real command tree against platformClient and
// returns stdout, the combined cobra output (prompts, -o json) and the error.
func runAPIFirewall(t *testing.T, platformClient any, input string, arguments ...string) (string, string, error) {
	t.Helper()
	resetConfirmFlag(t, managedCreateCmd, managedStatusCmd, managedAPIFirewallGetCmd, managedAPIFirewallSetCmd)
	var combined string
	var runError error
	stdoutOutput := captureStdout(t, func() {
		combined, runError = runWithInput(t, platformClient, input, arguments...)
	})
	return stdoutOutput, combined, runError
}

func apiFirewallSetArguments(extra ...string) []string {
	return append([]string{"cluster", "managed", "api-firewall", "set", testClusterID}, extra...)
}

func apiFirewallCreateArguments(extra ...string) []string {
	return append([]string{"cluster", "managed", "create", "--name", "demo",
		"--location", "se-sto1", "--node-pool-size", "c2-m4"}, extra...)
}

func networksOf(t *testing.T, firewall map[string]any) []string {
	t.Helper()
	entries, isList := firewall["allowed_networks"].([]any)
	if !isList {
		t.Fatalf("allowed_networks = %#v, want a list", firewall["allowed_networks"])
	}
	networks := []string{}
	for _, entry := range entries {
		networks = append(networks, entry.(string))
	}
	return networks
}

func TestManagedCreate_SendsTheAPIFirewallInTheAnkraCloudBlock(t *testing.T) {
	platform, platformClient := newAPIFirewallPlatform(t, "")
	_, combined, runError := runAPIFirewall(t, platformClient, "", apiFirewallCreateArguments(
		"--provider", "ankracloud_k8s", "--api-firewall",
		"--api-allowed-network", "203.0.113.0/24, 2001:db8::/48", "--api-allowed-network", "198.51.100.7")...)
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
	}
	creates := platform.sent(http.MethodPost)
	if len(creates) != 1 {
		t.Fatalf("creates = %d, want 1", len(creates))
	}
	options, _ := creates[0].body["ankracloud_k8s"].(map[string]any)
	firewall, _ := options["api_firewall"].(map[string]any)
	if firewall == nil || firewall["enabled"] != true {
		t.Fatalf("ankracloud_k8s = %v, want api_firewall enabled", options)
	}
	if networks := strings.Join(networksOf(t, firewall), " "); networks != "203.0.113.0/24 2001:db8::/48 198.51.100.7" {
		t.Errorf("allowed_networks = %q, want the three networks in the order given", networks)
	}
	if _, isTopLevel := creates[0].body["api_firewall"]; isTopLevel {
		t.Errorf("body = %s, want api_firewall only inside ankracloud_k8s", creates[0].raw)
	}
}

func TestManagedCreate_APIFirewallWithoutNetworksSendsAnEmptyList(t *testing.T) {
	platform, platformClient := newAPIFirewallPlatform(t, "")
	if _, combined, runError := runAPIFirewall(t, platformClient, "",
		apiFirewallCreateArguments("--provider", "ankracloud_k8s", "--api-firewall")...); runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
	}
	creates := platform.sent(http.MethodPost)
	if len(creates) != 1 || !strings.Contains(creates[0].raw, `"api_firewall":{"enabled":true,"allowed_networks":[]}`) {
		t.Fatalf("creates = %+v, want one with the firewall on and an empty list", creates)
	}
}

func TestManagedCreate_ExplicitlyOffAPIFirewallIsSentAndUnsetIsNot(t *testing.T) {
	platform, platformClient := newAPIFirewallPlatform(t, "")
	if _, combined, runError := runAPIFirewall(t, platformClient, "",
		apiFirewallCreateArguments("--provider", "ankracloud_k8s", "--api-firewall=false")...); runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
	}
	if _, combined, runError := runAPIFirewall(t, platformClient, "",
		apiFirewallCreateArguments("--provider", "ankracloud_k8s")...); runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
	}
	creates := platform.sent(http.MethodPost)
	if len(creates) != 2 {
		t.Fatalf("creates = %d, want 2", len(creates))
	}
	if !strings.Contains(creates[0].raw, `"api_firewall":{"enabled":false,"allowed_networks":[]}`) {
		t.Errorf("body = %s, want the firewall sent off", creates[0].raw)
	}
	if strings.Contains(creates[1].raw, "api_firewall") || strings.Contains(creates[1].raw, "ankracloud_k8s") {
		t.Errorf("body = %s, want no API firewall when no flag was passed", creates[1].raw)
	}
}

func TestManagedCreate_APIFirewallRefusals(t *testing.T) {
	for name, testCase := range map[string]struct {
		arguments []string
		wantText  []string
	}{
		"networks without the firewall": {
			[]string{"--provider", "ankracloud_k8s", "--api-allowed-network", "203.0.113.0/24"},
			[]string{"--api-allowed-network", "add --api-firewall"}},
		"networks with the firewall off": {
			[]string{"--provider", "ankracloud_k8s", "--api-firewall=false", "--api-allowed-network", "203.0.113.0/24"},
			[]string{"--api-allowed-network", "--api-firewall"}},
		"a dev cluster": {
			[]string{"--provider", "ankracloud_k8s", "--dev-cluster", "--api-firewall"},
			[]string{"--dev-cluster", "--api-firewall"}},
		"a dev cluster with networks": {
			[]string{"--provider", "ankracloud_k8s", "--dev-cluster", "--api-allowed-network", "203.0.113.0/24"},
			[]string{"--dev-cluster", "--api-allowed-network"}},
		"another provider": {
			[]string{"--provider", "doks", "--credential-id", "cred-1", "--api-firewall"},
			[]string{"--api-firewall", "ankracloud_k8s"}},
		"another provider with networks": {
			[]string{"--provider", "doks", "--credential-id", "cred-1", "--api-allowed-network", "203.0.113.0/24"},
			[]string{"--api-allowed-network", "ankracloud_k8s"}},
		"a network that is no address": {
			[]string{"--provider", "ankracloud_k8s", "--api-firewall", "--api-allowed-network", "office"},
			[]string{"--api-allowed-network", `"office"`, "CIDR"}},
		"a network with a bad prefix": {
			[]string{"--provider", "ankracloud_k8s", "--api-firewall", "--api-allowed-network", "203.0.113.0/40"},
			[]string{`"203.0.113.0/40"`}},
		"an empty network": {
			[]string{"--provider", "ankracloud_k8s", "--api-firewall", "--api-allowed-network", ""},
			[]string{"--api-allowed-network", "names no network"}},
		"more networks than a firewall holds": {
			[]string{"--provider", "ankracloud_k8s", "--api-firewall", "--api-allowed-network", thirtyThreeAPIFirewallNetworks()},
			[]string{"--api-allowed-network", "33 networks", "at most 32"}},
	} {
		t.Run(name, func(t *testing.T) {
			platform, platformClient := newAPIFirewallPlatform(t, "")
			_, _, runError := runAPIFirewall(t, platformClient, "", apiFirewallCreateArguments(testCase.arguments...)...)
			if exitCodeFor(runError) != exitUsage {
				t.Fatalf("error = %v, want a usage error", runError)
			}
			for _, text := range testCase.wantText {
				if !strings.Contains(runError.Error(), text) {
					t.Errorf("error should name %q, got: %v", text, runError)
				}
			}
			if len(platform.requests) != 0 {
				t.Errorf("a refused create reached the platform: %+v", platform.requests)
			}
		})
	}
}

func TestManagedAPIFirewallSet_TurningOnAsksAndSendsTheWholeSetting(t *testing.T) {
	platform, platformClient := newAPIFirewallPlatform(t, `{"enabled":false,"allowed_networks":[]}`)
	stdout, combined, runError := runAPIFirewall(t, platformClient, "y\n", apiFirewallSetArguments(
		"--enabled=true", "--allowed-network", "203.0.113.0/24,2001:db8::/48", "--allowed-network", "198.51.100.7")...)
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
	}
	for _, want := range []string{
		"Turn on the API firewall of managed cluster",
		"Only 203.0.113.0/24, 2001:db8::/48, 198.51.100.7, the cluster's own nodes and Ankra will reach its Kubernetes API endpoint.",
		"A kubeconfig used from any other address stops connecting within seconds.",
		"[y/N]",
	} {
		if !strings.Contains(combined, want) {
			t.Errorf("the question misses %q:\n%s", want, combined)
		}
	}
	changes := platform.sent(http.MethodPut)
	if len(changes) != 1 {
		t.Fatalf("changes = %d, want 1", len(changes))
	}
	if changes[0].path != apiFirewallChangePath {
		t.Errorf("path = %s, want %s", changes[0].path, apiFirewallChangePath)
	}
	if changes[0].body["enabled"] != true || len(changes[0].body) != 2 {
		t.Errorf("body = %s, want enabled true and allowed_networks only", changes[0].raw)
	}
	if networks := strings.Join(networksOf(t, changes[0].body), " "); networks != "203.0.113.0/24 2001:db8::/48 198.51.100.7" {
		t.Errorf("allowed_networks = %q, want the three networks in the order given", networks)
	}
	want := "API firewall of managed cluster " + testClusterID +
		": on (allowed: 203.0.113.0/24, 2001:db8::/48, 198.51.100.7, the cluster's own nodes and Ankra)"
	if !strings.Contains(stdout, want) {
		t.Errorf("output misses %q:\n%s", want, stdout)
	}
}

func TestManagedAPIFirewallSet_DeclineSendsNothing(t *testing.T) {
	for name, input := range map[string]string{"no": "n\n", "no answer": ""} {
		t.Run(name, func(t *testing.T) {
			platform, platformClient := newAPIFirewallPlatform(t, `{"enabled":false,"allowed_networks":[]}`)
			_, _, runError := runAPIFirewall(t, platformClient, input,
				apiFirewallSetArguments("--enabled=true", "--allowed-network", "203.0.113.0/24")...)
			if !errors.Is(runError, errCancelled) {
				t.Fatalf("expected errCancelled on decline, got %v", runError)
			}
			if exitCodeFor(runError) != exitCancelled {
				t.Errorf("exit code = %d, want %d", exitCodeFor(runError), exitCancelled)
			}
			if changes := platform.sent(http.MethodPut); len(changes) != 0 {
				t.Errorf("changes = %+v, want none after a decline", changes)
			}
		})
	}
}

func TestManagedAPIFirewallSet_YesSkipsTheQuestionAndTheRead(t *testing.T) {
	platform, platformClient := newAPIFirewallPlatform(t, `{"enabled":false,"allowed_networks":[]}`)
	_, combined, runError := runAPIFirewall(t, platformClient, "",
		apiFirewallSetArguments("--enabled=true", "--allowed-network", "203.0.113.0/24", "--yes")...)
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
	}
	if strings.Contains(combined, "[y/N]") {
		t.Errorf("--yes still asked:\n%s", combined)
	}
	if reads := platform.sent(http.MethodGet); len(reads) != 0 {
		t.Errorf("reads = %+v, want none with --yes", reads)
	}
	if changes := platform.sent(http.MethodPut); len(changes) != 1 {
		t.Errorf("changes = %d, want 1", len(changes))
	}
}

func TestManagedAPIFirewallSet_TurningOnWithNoNetworkSaysWhoStillReachesTheAPI(t *testing.T) {
	platform, platformClient := newAPIFirewallPlatform(t, `{"enabled":false,"allowed_networks":[]}`)
	stdout, combined, runError := runAPIFirewall(t, platformClient, "yes\n", apiFirewallSetArguments("--enabled")...)
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
	}
	if !strings.Contains(combined, "Only the cluster's own nodes and Ankra will reach its Kubernetes API endpoint.") {
		t.Errorf("the question does not say that no network of the user's own is let through:\n%s", combined)
	}
	changes := platform.sent(http.MethodPut)
	if len(changes) != 1 || changes[0].raw != `{"enabled":true,"allowed_networks":[]}` {
		t.Fatalf("changes = %+v, want the firewall on with an empty list", changes)
	}
	if !strings.Contains(stdout, "on (no network of your own: only the cluster's own nodes and Ankra reach the Kubernetes API)") {
		t.Errorf("output does not say only the nodes and Ankra reach the API:\n%s", stdout)
	}
}

func TestManagedAPIFirewallSet_TurningOffDoesNotAsk(t *testing.T) {
	platform, platformClient := newAPIFirewallPlatform(t, `{"enabled":true,"allowed_networks":["203.0.113.0/24"]}`)
	stdout, combined, runError := runAPIFirewall(t, platformClient, "", apiFirewallSetArguments("--enabled=false")...)
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
	}
	if strings.Contains(combined, "[y/N]") {
		t.Errorf("turning the firewall off asked:\n%s", combined)
	}
	if reads := platform.sent(http.MethodGet); len(reads) != 0 {
		t.Errorf("reads = %+v, want none when turning the firewall off", reads)
	}
	changes := platform.sent(http.MethodPut)
	if len(changes) != 1 || changes[0].raw != `{"enabled":false,"allowed_networks":[]}` {
		t.Fatalf("changes = %+v, want the firewall off with an empty list", changes)
	}
	if !strings.Contains(stdout, "off (the Kubernetes API endpoint accepts connections from every address)") {
		t.Errorf("output does not say the endpoint is open again:\n%s", stdout)
	}
}

func TestManagedAPIFirewallSet_AsksOnlyWhenANetworkLosesAccess(t *testing.T) {
	for name, testCase := range map[string]struct {
		current    string
		statusCode int
		networks   string
		wantLead   string
	}{
		"adding a network":              {current: `{"enabled":true,"allowed_networks":["203.0.113.0/24"]}`, networks: "203.0.113.0/24,198.51.100.0/24"},
		"the same list":                 {current: `{"enabled":true,"allowed_networks":["203.0.113.0/24","2001:db8::/48"]}`, networks: "2001:db8::/48,203.0.113.0/24"},
		"a wider range":                 {current: `{"enabled":true,"allowed_networks":["203.0.113.128/25","198.51.100.7/32"]}`, networks: "203.0.113.0/24,198.51.100.7"},
		"the first network of your own": {current: `{"enabled":true,"allowed_networks":[]}`, networks: "203.0.113.0/24"},
		"removing a network":            {current: `{"enabled":true,"allowed_networks":["203.0.113.0/24","198.51.100.0/24"]}`, networks: "203.0.113.0/24", wantLead: "Narrow the API firewall of"},
		"a smaller range":               {current: `{"enabled":true,"allowed_networks":["203.0.113.0/24"]}`, networks: "203.0.113.0/25", wantLead: "Narrow the API firewall of"},
		"another address family":        {current: `{"enabled":true,"allowed_networks":["2001:db8::/48"]}`, networks: "203.0.113.0/24", wantLead: "Narrow the API firewall of"},
		"a list that cannot be read":    {current: `{"enabled":true,"allowed_networks":["office"]}`, networks: "203.0.113.0/24", wantLead: "Narrow the API firewall of"},
		"a firewall that is off":        {current: `{"enabled":false,"allowed_networks":["203.0.113.0/24"]}`, networks: "203.0.113.0/24", wantLead: "Turn on the API firewall of"},
		"a firewall not reported":       {current: "", networks: "203.0.113.0/24", wantLead: "Apply the API firewall to"},
		"a status that cannot be read":  {statusCode: http.StatusNotFound, networks: "203.0.113.0/24", wantLead: "Apply the API firewall to"},
	} {
		t.Run(name, func(t *testing.T) {
			platform, platformClient := newAPIFirewallPlatform(t, testCase.current)
			platform.statusCode = testCase.statusCode
			_, combined, runError := runAPIFirewall(t, platformClient, "",
				apiFirewallSetArguments("--enabled=true", "--allowed-network", testCase.networks)...)
			changes := platform.sent(http.MethodPut)
			if testCase.wantLead == "" {
				if runError != nil {
					t.Fatalf("a change that shuts nobody out was not sent: %v\noutput: %s", runError, combined)
				}
				if strings.Contains(combined, "[y/N]") || len(changes) != 1 {
					t.Errorf("changes = %d, output %q, want one change and no question", len(changes), combined)
				}
				return
			}
			if !errors.Is(runError, errCancelled) {
				t.Fatalf("error = %v, want the unanswered question to cancel", runError)
			}
			if !strings.Contains(combined, testCase.wantLead) {
				t.Errorf("the question does not start %q:\n%s", testCase.wantLead, combined)
			}
			if len(changes) != 0 {
				t.Errorf("changes = %+v, want none before the question is answered", changes)
			}
		})
	}
}

func TestManagedAPIFirewallSet_Refusals(t *testing.T) {
	for name, testCase := range map[string]struct {
		arguments []string
		wantText  []string
	}{
		"networks with the firewall off": {
			apiFirewallSetArguments("--enabled=false", "--allowed-network", "203.0.113.0/24"),
			[]string{"--enabled=false", "--allowed-network"}},
		"a network that is no address": {
			apiFirewallSetArguments("--enabled=true", "--allowed-network", "office", "--yes"),
			[]string{"--allowed-network", `"office"`}},
		"an address with a zone": {
			apiFirewallSetArguments("--enabled=true", "--allowed-network", "fe80::1%eth0", "--yes"),
			[]string{`"fe80::1%eth0"`}},
		"an empty network": {
			apiFirewallSetArguments("--enabled=true", "--allowed-network", " , ", "--yes"),
			[]string{"--allowed-network", "names no network"}},
		"more networks than a firewall holds": {
			apiFirewallSetArguments("--enabled=true", "--allowed-network", thirtyThreeAPIFirewallNetworks(), "--yes"),
			[]string{"--allowed-network", "33 networks", "at most 32"}},
		"another provider": {
			apiFirewallSetArguments("--enabled=true", "--provider", "doks", "--yes"),
			[]string{"ankracloud_k8s", "doks"}},
		"the value after a space": {
			apiFirewallSetArguments("--enabled", "false"),
			[]string{"--enabled=false"}},
		"the value after a space, cluster by flag": {
			[]string{"cluster", "managed", "api-firewall", "set", "--cluster", testClusterID, "--enabled", "true"},
			[]string{"--enabled=true"}},
		"no cluster": {
			[]string{"cluster", "managed", "api-firewall", "set", "--enabled=true"},
			nil},
	} {
		t.Run(name, func(t *testing.T) {
			platform, platformClient := newAPIFirewallPlatform(t, "")
			resetConfirmFlag(t, clusterCmd)
			_, _, runError := runAPIFirewall(t, platformClient, "y\n", testCase.arguments...)
			if exitCodeFor(runError) != exitUsage {
				t.Fatalf("error = %v (exit %d), want a usage error", runError, exitCodeFor(runError))
			}
			for _, text := range testCase.wantText {
				if !strings.Contains(runError.Error(), text) {
					t.Errorf("error should name %q, got: %v", text, runError)
				}
			}
			if len(platform.requests) != 0 {
				t.Errorf("a refused change reached the platform: %+v", platform.requests)
			}
		})
	}
}

func TestManagedAPIFirewallSet_AClusterNamedLikeABooleanIsStillACluster(t *testing.T) {
	if argumentError := managedAPIFirewallSetArgs(managedAPIFirewallSetCmd, []string{"false"}); argumentError != nil {
		t.Errorf("a lone argument was not read as the cluster: %v", argumentError)
	}
	if argumentError := managedAPIFirewallSetArgs(managedAPIFirewallSetCmd, nil); argumentError == nil {
		t.Error("no argument at all was accepted")
	}
}

func TestManagedAPIFirewallSet_RefusesAnUnknownProvider(t *testing.T) {
	platform, platformClient := newAPIFirewallPlatform(t, "")
	_, _, runError := runAPIFirewall(t, platformClient, "",
		apiFirewallSetArguments("--enabled=true", "--provider", "nope", "--yes")...)
	if runError == nil || !strings.Contains(runError.Error(), `invalid provider "nope"`) {
		t.Fatalf("error = %v, want the unknown provider refused", runError)
	}
	if len(platform.requests) != 0 {
		t.Errorf("a change for an unknown provider reached the platform: %+v", platform.requests)
	}
}

func TestManagedAPIFirewallSet_RequiresEnabled(t *testing.T) {
	platform, platformClient := newAPIFirewallPlatform(t, "")
	_, _, runError := runAPIFirewall(t, platformClient, "y\n", apiFirewallSetArguments("--allowed-network", "203.0.113.0/24")...)
	if runError == nil || !strings.Contains(runError.Error(), "enabled") {
		t.Fatalf("error = %v, want --enabled to be required", runError)
	}
	if len(platform.requests) != 0 {
		t.Errorf("a change without --enabled reached the platform: %+v", platform.requests)
	}
}

func TestManagedAPIFirewallSet_CarriesThePlatformsRefusal(t *testing.T) {
	platform, platformClient := newAPIFirewallPlatform(t, "")
	platform.changeCode = http.StatusBadRequest
	platform.changeDetail = "10.0.0.0/8 is a private range and cannot be allowed"
	stdout, _, runError := runAPIFirewall(t, platformClient, "",
		apiFirewallSetArguments("--enabled=true", "--allowed-network", "10.0.0.0/8", "--yes")...)
	if runError == nil {
		t.Fatal("a refused change was reported as done")
	}
	for _, want := range []string{"changing the API firewall", platform.changeDetail} {
		if !strings.Contains(runError.Error(), want) {
			t.Errorf("error = %v, want it to carry %q", runError, want)
		}
	}
	if strings.Contains(stdout, "API firewall of managed cluster") {
		t.Errorf("a refused change printed a result:\n%s", stdout)
	}
}

func TestManagedAPIFirewallSet_PrintsTheSettingOnlyWhenTheAnswerCarriesIt(t *testing.T) {
	notKnown := "API firewall of managed cluster " + testClusterID +
		": not known (the change was sent, but the platform's answer reported no setting). " +
		"Check it with 'ankra cluster managed api-firewall get " + testClusterID + "'.\n"
	for name, testCase := range map[string]struct {
		answer string
		want   string
	}{
		"with the setting": {
			`{"cluster_id":"` + testClusterID + `","api_firewall":{"enabled":true,"allowed_networks":["203.0.113.0/24"]}}`,
			"API firewall of managed cluster " + testClusterID + ": on (allowed: 203.0.113.0/24, the cluster's own nodes and Ankra)\n"},
		"without the setting":      {`{"cluster_id":"` + testClusterID + `"}`, notKnown},
		"with the setting as null": {`{"cluster_id":"` + testClusterID + `","api_firewall":null}`, notKnown},
		"without the cluster":      {`{}`, notKnown},
	} {
		t.Run(name, func(t *testing.T) {
			platform, platformClient := newAPIFirewallPlatform(t, "")
			platform.changeAnswer = testCase.answer
			stdout, combined, runError := runAPIFirewall(t, platformClient, "",
				apiFirewallSetArguments("--enabled=true", "--allowed-network", "203.0.113.0/24", "--yes")...)
			if runError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
			}
			if stdout != testCase.want {
				t.Errorf("output = %q, want %q", stdout, testCase.want)
			}
			if strings.Contains(stdout, ": off") {
				t.Errorf("a firewall that was just turned on is reported off:\n%s", stdout)
			}
			if changes := platform.sent(http.MethodPut); len(changes) != 1 {
				t.Errorf("changes = %d, want 1", len(changes))
			}
		})
	}
}

func TestManagedAPIFirewallSet_StructuredOutputOfAnAnswerWithoutTheSettingIsTheAnswer(t *testing.T) {
	for name, answer := range map[string]string{
		"absent": `{"cluster_id":"` + testClusterID + `","note":"accepted"}`,
		"null":   `{"cluster_id":"` + testClusterID + `","api_firewall":null,"note":"accepted"}`,
	} {
		t.Run(name, func(t *testing.T) {
			platform, platformClient := newAPIFirewallPlatform(t, "")
			platform.changeAnswer = answer
			stdout, combined, runError := runAPIFirewall(t, platformClient, "",
				apiFirewallSetArguments("--enabled=true", "--yes", "-o", "json")...)
			if runError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
			}
			var printed, sent map[string]any
			if decodeError := json.Unmarshal([]byte(combined), &printed); decodeError != nil {
				t.Fatalf("-o json is not JSON: %v\n%s", decodeError, combined)
			}
			_ = json.Unmarshal([]byte(answer), &sent)
			printedKeys, _ := json.Marshal(printed)
			sentKeys, _ := json.Marshal(sent)
			if string(printedKeys) != string(sentKeys) {
				t.Errorf("-o json = %s, want the platform's answer as it came: %s", printedKeys, sentKeys)
			}
			if strings.TrimSpace(stdout) != "" {
				t.Errorf("-o json also printed the human line:\n%s", stdout)
			}
		})
	}
}

func TestManagedAPIFirewallSet_StructuredOutputIsThePlatformsAnswer(t *testing.T) {
	_, platformClient := newAPIFirewallPlatform(t, "")
	stdout, combined, runError := runAPIFirewall(t, platformClient, "",
		apiFirewallSetArguments("--enabled=true", "--allowed-network", "203.0.113.0/24", "--yes", "-o", "json")...)
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(combined), &decoded); decodeError != nil {
		t.Fatalf("-o json is not JSON: %v\n%s", decodeError, combined)
	}
	firewall, _ := decoded["api_firewall"].(map[string]any)
	if decoded["cluster_id"] != testClusterID || firewall == nil || firewall["enabled"] != true {
		t.Errorf("decoded = %v, want the cluster and its firewall on", decoded)
	}
	if decoded["applied_by"] != "platform" {
		t.Errorf("decoded = %v, want every field the platform answered", decoded)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Errorf("-o json also printed the human line:\n%s", stdout)
	}
}

func TestManagedAPIFirewallGet_ShowsTheSetting(t *testing.T) {
	for name, testCase := range map[string]struct {
		current string
		want    string
	}{
		"on":                 {`{"enabled":true,"allowed_networks":["203.0.113.0/24","2001:db8::/48"]}`, ": on (allowed: 203.0.113.0/24, 2001:db8::/48, the cluster's own nodes and Ankra)"},
		"on with no network": {`{"enabled":true,"allowed_networks":[]}`, ": on (no network of your own: only the cluster's own nodes and Ankra reach the Kubernetes API)"},
		"off":                {`{"enabled":false,"allowed_networks":[]}`, ": off (the Kubernetes API endpoint accepts connections from every address)"},
		"not reported":       {"", ": not known (the platform reported none for this cluster)."},
		"reported as null":   {"null", ": not known (the platform reported none for this cluster)."},
	} {
		t.Run(name, func(t *testing.T) {
			platform, platformClient := newAPIFirewallPlatform(t, testCase.current)
			stdout, combined, runError := runAPIFirewall(t, platformClient, "",
				"cluster", "managed", "api-firewall", "get", testClusterID)
			if runError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
			}
			if want := "API firewall of managed cluster " + testClusterID + testCase.want; !strings.Contains(stdout, want) {
				t.Errorf("output misses %q:\n%s", want, stdout)
			}
			if reads := platform.sent(http.MethodGet); len(reads) != 1 || reads[0].path != apiFirewallStatusPath {
				t.Errorf("reads = %+v, want one status read", reads)
			}
			if len(platform.requests) != 1 {
				t.Errorf("requests = %+v, want the read only", platform.requests)
			}
		})
	}
}

func TestManagedAPIFirewallGet_StructuredOutput(t *testing.T) {
	for name, testCase := range map[string]struct {
		current string
		format  string
		want    string
	}{
		"json":              {`{"enabled":true,"allowed_networks":["203.0.113.0/24"]}`, "json", `{"api_firewall":{"allowed_networks":["203.0.113.0/24"],"enabled":true},"cluster_id":"` + testClusterID + `"}`},
		"json not reported": {"", "json", `{"api_firewall":null,"cluster_id":"` + testClusterID + `"}`},
		"yaml":              {`{"enabled":true,"allowed_networks":["203.0.113.0/24"]}`, "yaml", "cluster_id: " + testClusterID + "\napi_firewall:\n  enabled: true\n  allowed_networks:\n    - 203.0.113.0/24\n"},
		"yaml not reported": {"", "yaml", "cluster_id: " + testClusterID + "\napi_firewall: null\n"},
	} {
		t.Run(name, func(t *testing.T) {
			_, platformClient := newAPIFirewallPlatform(t, testCase.current)
			stdout, combined, runError := runAPIFirewall(t, platformClient, "",
				"cluster", "managed", "api-firewall", "get", testClusterID, "-o", testCase.format)
			if runError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
			}
			rendered := combined
			if testCase.format == "json" {
				var decoded map[string]any
				if decodeError := json.Unmarshal([]byte(combined), &decoded); decodeError != nil {
					t.Fatalf("-o json is not JSON: %v\n%s", decodeError, combined)
				}
				sortedKeys, _ := json.Marshal(decoded)
				rendered = string(sortedKeys)
			}
			if rendered != testCase.want {
				t.Errorf("-o %s = %q, want %q", testCase.format, rendered, testCase.want)
			}
			if strings.TrimSpace(stdout) != "" {
				t.Errorf("-o %s also printed the human line:\n%s", testCase.format, stdout)
			}
		})
	}
}

func TestManagedAPIFirewallGet_RefusesOtherProviders(t *testing.T) {
	platform, platformClient := newAPIFirewallPlatform(t, "")
	_, _, runError := runAPIFirewall(t, platformClient, "",
		"cluster", "managed", "api-firewall", "get", testClusterID, "--provider", "gke")
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "ankracloud_k8s") {
		t.Fatalf("error = %v, want a usage error naming ankracloud_k8s", runError)
	}
	if len(platform.requests) != 0 {
		t.Errorf("a refused read reached the platform: %+v", platform.requests)
	}
}

func TestManagedAPIFirewallGet_CarriesAReadFailure(t *testing.T) {
	platform, platformClient := newAPIFirewallPlatform(t, "")
	platform.statusCode = http.StatusNotFound
	stdout, _, runError := runAPIFirewall(t, platformClient, "",
		"cluster", "managed", "api-firewall", "get", testClusterID)
	if runError == nil || !strings.Contains(runError.Error(), "reading the API firewall") {
		t.Fatalf("error = %v, want the failed read reported", runError)
	}
	if strings.Contains(stdout, "API firewall of managed cluster") {
		t.Errorf("a failed read printed a setting:\n%s", stdout)
	}
}

func TestManagedStatus_ShowsTheAPIFirewallWhenTheAnswerCarriesIt(t *testing.T) {
	for name, testCase := range map[string]struct {
		current string
		want    string
	}{
		"on":  {`{"enabled":true,"allowed_networks":["203.0.113.0/24"]}`, "  API firewall: on (allowed: 203.0.113.0/24, the cluster's own nodes and Ankra)\n"},
		"off": {`{"enabled":false,"allowed_networks":[]}`, "  API firewall: off (the Kubernetes API endpoint accepts connections from every address)\n"},
	} {
		t.Run(name, func(t *testing.T) {
			_, platformClient := newAPIFirewallPlatform(t, testCase.current)
			stdout, combined, runError := runAPIFirewall(t, platformClient, "",
				"cluster", "managed", "status", testClusterID, "--provider", "ankracloud_k8s")
			if runError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
			}
			if !strings.Contains(stdout, testCase.want) {
				t.Errorf("output misses %q:\n%s", testCase.want, stdout)
			}
			if !strings.Contains(stdout, "workers  size c2-m4  count 2") {
				t.Errorf("the status lost its node pools:\n%s", stdout)
			}
		})
	}
}

func TestManagedStatus_OmitsTheAPIFirewallWhenTheAnswerDoesNot(t *testing.T) {
	for name, current := range map[string]string{"absent": "", "null": "null"} {
		t.Run(name, func(t *testing.T) {
			_, platformClient := newAPIFirewallPlatform(t, current)
			stdout, combined, runError := runAPIFirewall(t, platformClient, "",
				"cluster", "managed", "status", testClusterID, "--provider", "ankracloud_k8s")
			if runError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
			}
			if strings.Contains(stdout, "API firewall") {
				t.Errorf("output shows an API firewall the platform did not report:\n%s", stdout)
			}
			if !strings.Contains(stdout, "Status: running") {
				t.Errorf("the status was not printed:\n%s", stdout)
			}
		})
	}
}

func TestManagedStatus_StructuredOutputKeepsTheAPIFirewall(t *testing.T) {
	_, platformClient := newAPIFirewallPlatform(t, `{"enabled":true,"allowed_networks":["203.0.113.0/24"]}`)
	_, combined, runError := runAPIFirewall(t, platformClient, "",
		"cluster", "managed", "status", testClusterID, "--provider", "ankracloud_k8s", "-o", "json")
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, combined)
	}
	var decoded client.ManagedClusterStatusResponse
	if decodeError := json.Unmarshal([]byte(combined), &decoded); decodeError != nil {
		t.Fatalf("-o json is not JSON: %v\n%s", decodeError, combined)
	}
	if decoded.APIFirewall == nil || !decoded.APIFirewall.Enabled || len(decoded.APIFirewall.AllowedNetworks) != 1 {
		t.Errorf("decoded = %+v, want the firewall on with one network", decoded.APIFirewall)
	}
}

// thirtyThreeAPIFirewallNetworks is one comma-separated flag value with one
// network more than an API firewall holds.
func thirtyThreeAPIFirewallNetworks() string {
	networks := make([]string, 0, maximumAPIFirewallNetworks+1)
	for index := 0; index <= maximumAPIFirewallNetworks; index++ {
		networks = append(networks, "198.51.100."+strconv.Itoa(index)+"/32")
	}
	return strings.Join(networks, ",")
}
