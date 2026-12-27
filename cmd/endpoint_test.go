package cmd

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	endpointProbePath = "/api/v1/org/endpoint-probes"
	endpointTracePath = "/api/v1/org/request-path-traces"
	secretTargetURL   = "https://user:pa55@app.example.com/health?token=s3cret"
)

func runEndpointCommand(t *testing.T, arguments ...string) (string, string, error) {
	t.Helper()
	resetTreeFlags(t, endpointCmd.Commands()...)
	t.Cleanup(func() { resetTreeFlags(t, endpointCmd.Commands()...) })
	return runReadsCommand(t, "", append([]string{"endpoint"}, arguments...)...)
}

func requireNoSecret(t *testing.T, texts ...string) {
	t.Helper()
	for _, text := range texts {
		for _, secret := range []string{"s3cret", "pa55", "test-token"} {
			if strings.Contains(text, secret) {
				t.Errorf("%q was printed:\n%s", secret, text)
			}
		}
	}
}

func TestEndpointProbeShowsTheAnswer(t *testing.T) {
	recorder := newClusterParityServer(t, map[string]string{"POST " + endpointProbePath: `{
		"url":"` + secretTargetURL + `","method":"GET","reachable":true,"status_code":503,"status_text":"Service Unavailable",
		"latency_ms":42,"resolved_ip":"203.0.113.10","port":443,"final_url":"https://b.example.com/x?token=s3cret","redirects_followed":1,
		"headers":{"server":"nginx\u001b[31m\r\nfaked: 1","age":"1"},"body_snippet":"first\n\u001b[2Jsecond\n","body_truncated":true,
		"tls":{"version":"TLS 1.3","certificate_verified":false,"certificate_error":"expired","issuer":"Test CA","not_after":"2026-01-01T00:00:00Z","days_until_expiry":-3},
		"added_later":true}`})
	stdout, stderr, runError := runEndpointCommand(t, "probe", secretTargetURL, "--method", "head",
		"--host-header", "app.example.com", "--follow-redirects", "--timeout", "5s")
	if runError != nil {
		t.Fatalf("probe failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"https://app.example.com/health\n", "503 Service Unavailable", "42 ms", "203.0.113.10",
		"https://b.example.com/x (redirects followed: 1)", "NOT verified: expired", "Test CA", "(-3 days)", "age: 1", "  first\n", "second", "only the start"})
	if strings.ContainsAny(stdout, "\x1b\r") || strings.Contains(stdout, "\nfaked") {
		t.Fatalf("control characters reached the terminal: %q", stdout)
	}
	requireNoSecret(t, stdout, stderr)
	sent := requestsTo(recorder, "POST", endpointProbePath)[0].body
	want := map[string]any{"url": secretTargetURL, "method": "HEAD", "host_header": "app.example.com",
		"follow_redirects": true, "timeout_seconds": float64(5)}
	if !reflect.DeepEqual(map[string]any(sent), want) {
		t.Fatalf("sent %v, want %v", sent, want)
	}

	stdout, _, runError = runEndpointCommand(t, "probe", "https://app.example.com", "-o", "json")
	var document map[string]any
	if runError != nil || json.Unmarshal([]byte(stdout), &document) != nil || document["added_later"] != true {
		t.Fatalf("-o json: %v\n%s", runError, stdout)
	}
}

func TestAnEndpointThatIsDownIsAnAnswer(t *testing.T) {
	newClusterParityServer(t, map[string]string{"POST " + endpointProbePath: `{"url":"` + secretTargetURL + `","method":"GET","reachable":false,
		"failure_stage":"connect","error":"Get \"https://app.example.com/health?token=s3cret\": connection refused","latency_ms":0}`})
	stdout, stderr, runError := runEndpointCommand(t, "probe", secretTargetURL)
	if runError != nil {
		t.Fatalf("an endpoint that is down failed the command: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"failed at connect", "connection refused", "0 ms"})
	requireNoSecret(t, stdout, stderr)
}

func TestEndpointProbeRefusesBadValuesBeforeItSends(t *testing.T) {
	recorder := newClusterParityServer(t, map[string]string{"POST " + endpointProbePath: `{}`})
	for _, arguments := range [][]string{
		{"probe", " "}, {"probe", secretTargetURL, "--method", "POST"}, {"probe", secretTargetURL, "--timeout", "31s"},
		{"probe", secretTargetURL, "--timeout", "0s"}, {"probe", secretTargetURL, "--timeout", "1500ms"},
		{"trace", ""}, {"trace", secretTargetURL, "--cluster", ""}, {"probe", secretTargetURL, "-o", "jsn"},
	} {
		_, stderr, runError := runEndpointCommand(t, arguments...)
		requireReadsExit(t, runError, exitUsage)
		requireNoSecret(t, stderr, runError.Error())
	}
	if len(recorder.requests) != 0 {
		t.Fatalf("a refused command sent %d request(s)", len(recorder.requests))
	}
}

func TestEndpointCheckExitCodes(t *testing.T) {
	recorder := newClusterParityServer(t, map[string]string{})
	for _, testCase := range []struct {
		status int
		detail string
		exit   int
		says   string
	}{
		{http.StatusBadRequest, "Blocked: https://user:pa55@app.example.com/health?token=s3cret is a private address.", exitUsage, "private address"},
		{http.StatusUnauthorized, "expired", exitAuth, ""},
		{http.StatusForbidden, "not allowed", exitForbidden, "not allowed"},
		{http.StatusNotFound, "Cluster not found.", exitNotFound, "Cluster not found"},
		{http.StatusNotFound, client.RouterNotFoundDetail, exitError, "does not serve this check yet"},
		{http.StatusTooManyRequests, "Rate limit exceeded.", exitError, "Rate limit exceeded"},
		{http.StatusServiceUnavailable, "not available right now", exitError, "not available"},
		{http.StatusGatewayTimeout, "took too long", exitWaitTimeout, "took too long"},
	} {
		body, _ := json.Marshal(map[string]string{"detail": testCase.detail})
		for command, path := range map[string]string{"probe": endpointProbePath, "trace": endpointTracePath} {
			recorder.responses["POST "+path], recorder.statuses["POST "+path] = string(body), testCase.status
			stdout, stderr, runError := runEndpointCommand(t, command, secretTargetURL)
			requireReadsExit(t, runError, testCase.exit)
			assertContainsAll(t, runError.Error(), []string{testCase.says})
			requireNoSecret(t, stdout, stderr, runError.Error())
		}
	}
}

func TestEndpointTraceNamesTheBrokenHop(t *testing.T) {
	recorder := newClusterParityServer(t, map[string]string{
		"GET /api/v1/clusters": clusterParityListing,
		"POST " + endpointTracePath: `{"url":"` + secretTargetURL + `","scheme":"https","host":"app.example.com","port":443,"path":"/health",
			"cluster":{"id":"` + testClusterID + `","name":"demo"},"cluster_source":"given",
			"hops":[{"hop":"dns","status":"ok","summary":"resolves","source":"dns","elapsed_ms":3},
			{"hop":"http","status":"failed","summary":"Get \"https://app.example.com/health?token=s3cret\": refused\u001b[2J","source":"probe","elapsed_ms":9}],
			"verdict":{"outcome":"broken","hop":"service","cause":"no endpoints"},"elapsed_ms":12,"truncated":true}`})
	stdout, stderr, runError := runEndpointCommand(t, "trace", secretTargetURL, "--cluster", testClusterID, "--namespace", "web")
	if runError != nil {
		t.Fatalf("a broken path failed the command: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"Cluster: demo", "Verdict: broken at service", "no endpoints", "resolves", "refused", "was shortened"})
	if strings.Contains(stdout, "\x1b") {
		t.Fatalf("a control character reached the terminal: %q", stdout)
	}
	requireNoSecret(t, stdout, stderr)
	want := map[string]any{"url": secretTargetURL, "cluster_id": testClusterID, "namespace": "web"}
	if sent := requestsTo(recorder, "POST", endpointTracePath)[0].body; !reflect.DeepEqual(map[string]any(sent), want) {
		t.Fatalf("sent %v, want %v", sent, want)
	}

	recorder.responses["POST "+endpointTracePath] = `{"url":"https://app.example.com","cluster":null,"cluster_hint":"Name the cluster.","hops":[],"verdict":{"outcome":"inconclusive","hop":"","cause":""}}`
	stdout, _, runError = runEndpointCommand(t, "trace", "app.example.com")
	if runError != nil {
		t.Fatal(runError)
	}
	assertContainsAll(t, stdout, []string{"Cluster: not known. Name the cluster.", "Verdict: inconclusive\n"})
	sent := requestsTo(recorder, "POST", endpointTracePath)[1].body
	if _, isNamed := sent["cluster_id"]; isNamed {
		t.Fatalf("no cluster was named, sent %v", sent)
	}
}

func TestEndpointCommandsWantOneURL(t *testing.T) {
	for _, command := range []*cobra.Command{newEndpointProbeCommand(), newEndpointTraceCommand()} {
		wrapArgsValidators(command)
		for _, arguments := range [][]string{{}, {"https://a.test", "https://b.test"}} {
			requireReadsExit(t, command.Args(command, arguments), exitUsage)
		}
	}
}
