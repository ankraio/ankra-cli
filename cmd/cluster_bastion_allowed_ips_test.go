package cmd

// Tests for `ankra cluster <provider> bastion allowed-ips` and the
// --bastion-allowed-ips and --bastion-ssh-restricted create flags (an omitted
// flag stays off the wire, so older platforms see the same body as before).
// The update replaces the whole policy, so the command must never send an
// empty list by accident: an empty list alone reopens the bastion. No
// addresses and no flag is a read, --clear opens on purpose, and
// --platform-only restricts without an address only on a platform that
// answers the restriction.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// resetAllowedIPsFlags clears --clear, --platform-only and the output flags
// on every provider's allowed-ips command: the command tree is
// package-level, so a flag one test set would otherwise leak into the next.
func resetAllowedIPsFlags(t *testing.T) {
	t.Helper()
	var commands []*cobra.Command
	for _, provider := range []string{"hetzner", "ovh", "upcloud", "digitalocean", "aws", "scaleway", "ankracloud"} {
		if command, _, findError := rootCmd.Find([]string{"cluster", provider, "bastion", "allowed-ips"}); findError == nil {
			commands = append(commands, command)
		}
	}
	resetTreeFlags(t, commands...)
	t.Cleanup(func() { resetTreeFlags(t, commands...) })
}

type bastionAllowedIPsMock struct {
	clusterIDs []string
	requests   []client.UpdateBastionAllowedIPsRequest
	result     *client.UpdateBastionAllowedIPsResult
	// calls is every platform call in order, so a test can tell that the
	// read came before the write and that a refusal wrote nothing.
	calls     []string
	policy    *client.BastionAllowedIPsPolicy
	readError error
}

func (m *bastionAllowedIPsMock) record(clusterID string, request client.UpdateBastionAllowedIPsRequest) (*client.UpdateBastionAllowedIPsResult, error) {
	m.calls = append(m.calls, "update")
	m.clusterIDs = append(m.clusterIDs, clusterID)
	m.requests = append(m.requests, request)
	return m.result, nil
}

func (m *bastionAllowedIPsMock) read(clusterID string) (*client.BastionAllowedIPsPolicy, error) {
	m.calls = append(m.calls, "read")
	m.clusterIDs = append(m.clusterIDs, clusterID)
	return m.policy, m.readError
}

func (m *bastionAllowedIPsMock) UpdateHetznerBastionAllowedIPs(_ context.Context, clusterID string, request client.UpdateBastionAllowedIPsRequest) (*client.UpdateBastionAllowedIPsResult, error) {
	return m.record(clusterID, request)
}

func (m *bastionAllowedIPsMock) UpdateOvhBastionAllowedIPs(_ context.Context, clusterID string, request client.UpdateBastionAllowedIPsRequest) (*client.UpdateBastionAllowedIPsResult, error) {
	return m.record(clusterID, request)
}

func (m *bastionAllowedIPsMock) UpdateAwsBastionAllowedIPs(_ context.Context, clusterID string, request client.UpdateBastionAllowedIPsRequest) (*client.UpdateBastionAllowedIPsResult, error) {
	return m.record(clusterID, request)
}

func (m *bastionAllowedIPsMock) UpdateScalewayBastionAllowedIPs(_ context.Context, clusterID string, request client.UpdateBastionAllowedIPsRequest) (*client.UpdateBastionAllowedIPsResult, error) {
	return m.record(clusterID, request)
}

func (m *bastionAllowedIPsMock) UpdateAnkraCloudBastionAllowedIPs(_ context.Context, clusterID string, request client.UpdateBastionAllowedIPsRequest) (*client.UpdateBastionAllowedIPsResult, error) {
	return m.record(clusterID, request)
}

func (m *bastionAllowedIPsMock) GetScalewayBastionAllowedIPs(_ context.Context, clusterID string) (*client.BastionAllowedIPsPolicy, error) {
	return m.read(clusterID)
}

func (m *bastionAllowedIPsMock) GetHetznerBastionAllowedIPs(_ context.Context, clusterID string) (*client.BastionAllowedIPsPolicy, error) {
	return m.read(clusterID)
}

func (m *bastionAllowedIPsMock) GetOvhBastionAllowedIPs(_ context.Context, clusterID string) (*client.BastionAllowedIPsPolicy, error) {
	return m.read(clusterID)
}

func TestClusterBastionAllowedIPsSendsTheWholeList(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetAllowedIPsFlags(t)
	operationID := "op-9"
	mock := &bastionAllowedIPsMock{result: &client.UpdateBastionAllowedIPsResult{
		Name: "bastion", BastionAllowedIPs: []string{"203.0.113.7/32", "198.51.100.0/24"},
		BastionSSHRestricted: boolPtrCmd(true), OperationID: &operationID,
	}}
	setMockClient(t, mock)

	var executeError error
	stdoutOutput := captureStdout(t, func() {
		_, executeError = executeCommand("cluster", "hetzner", "bastion", "allowed-ips", testClusterID,
			"203.0.113.7", "198.51.100.0/24,192.0.2.1")
	})
	if executeError != nil {
		t.Fatalf("allowed-ips failed: %v", executeError)
	}

	want := []string{"203.0.113.7", "198.51.100.0/24", "192.0.2.1"}
	if !reflect.DeepEqual(mock.calls, []string{"update"}) || !reflect.DeepEqual(mock.requests[0].BastionAllowedIPs, want) ||
		mock.clusterIDs[0] != testClusterID {
		t.Fatalf("expected one update with %v, got %v %v for %v", want, mock.calls, mock.requests, mock.clusterIDs)
	}
	if mock.requests[0].BastionSSHRestricted != nil {
		t.Fatalf("a list restricts on its own: bastion_ssh_restricted must stay off the wire, got %v", *mock.requests[0].BastionSSHRestricted)
	}
	for _, expected := range []string{"SSH restricted to: 203.0.113.7/32, 198.51.100.0/24",
		"platform's own egress", "ankra cluster operations list op-9"} {
		if !strings.Contains(stdoutOutput, expected) {
			t.Errorf("expected %q in the output, got: %s", expected, stdoutOutput)
		}
	}
}

func TestClusterBastionAllowedIPsClearSendsAnEmptyList(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetAllowedIPsFlags(t)
	mock := &bastionAllowedIPsMock{result: &client.UpdateBastionAllowedIPsResult{
		Name: "gateway", BastionAllowedIPs: []string{}, BastionSSHRestricted: boolPtrCmd(false),
	}}
	setMockClient(t, mock)

	var executeError error
	stdoutOutput := captureStdout(t, func() {
		_, executeError = executeCommand("cluster", "ovh", "bastion", "allowed-ips", testClusterID, "--clear")
	})
	if executeError != nil {
		t.Fatalf("allowed-ips --clear failed: %v", executeError)
	}
	if !reflect.DeepEqual(mock.calls, []string{"update"}) || mock.requests[0].BastionAllowedIPs == nil ||
		len(mock.requests[0].BastionAllowedIPs) != 0 {
		t.Fatalf("--clear must send one empty (not nil) list, got %v %#v", mock.calls, mock.requests)
	}
	if mock.requests[0].BastionSSHRestricted != nil {
		t.Fatalf("--clear must not send bastion_ssh_restricted, got %v", *mock.requests[0].BastionSSHRestricted)
	}
	if !strings.Contains(stdoutOutput, "SSH allowlist cleared") {
		t.Errorf("expected the cleared confirmation, got: %s", stdoutOutput)
	}
}

// --platform-only is an empty list plus bastion_ssh_restricted true, sent
// only after the read showed that the platform answers the restriction.
func TestClusterBastionAllowedIPsPlatformOnlyRestrictsWithoutAnAddress(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetAllowedIPsFlags(t)
	operationID := "op-12"
	mock := &bastionAllowedIPsMock{
		policy: &client.BastionAllowedIPsPolicy{Name: "bastion", BastionAllowedIPs: []string{"203.0.113.7/32"},
			BastionSSHRestricted: boolPtrCmd(true), Configured: true},
		result: &client.UpdateBastionAllowedIPsResult{Name: "bastion", BastionAllowedIPs: []string{},
			BastionSSHRestricted: boolPtrCmd(true), OperationID: &operationID},
	}
	setMockClient(t, mock)

	var executeError error
	stdoutOutput := captureStdout(t, func() {
		_, executeError = executeCommand("cluster", "hetzner", "bastion", "allowed-ips", testClusterID, "--platform-only")
	})
	if executeError != nil {
		t.Fatalf("allowed-ips --platform-only failed: %v", executeError)
	}
	if !reflect.DeepEqual(mock.calls, []string{"read", "update"}) {
		t.Fatalf("expected the read before the one update, got %v", mock.calls)
	}
	request := mock.requests[0]
	if request.BastionAllowedIPs == nil || len(request.BastionAllowedIPs) != 0 ||
		request.BastionSSHRestricted == nil || !*request.BastionSSHRestricted {
		t.Fatalf("--platform-only must send an empty list with bastion_ssh_restricted true, got %#v", request)
	}
	encoded, _ := json.Marshal(request)
	if string(encoded) != `{"bastion_allowed_ips":[],"bastion_ssh_restricted":true}` {
		t.Fatalf("body = %s", encoded)
	}
	for _, expected := range []string{
		"SSH restricted to the platform and private networks only, with no address of your own",
		"ankra cluster hetzner bastion allowed-ips " + testClusterID + " <ip-or-cidr ...>",
		"ankra cluster operations list op-12",
	} {
		if !strings.Contains(stdoutOutput, expected) {
			t.Errorf("expected %q in the output, got: %s", expected, stdoutOutput)
		}
	}
	if strings.Contains(stdoutOutput, "cleared") || strings.Contains(stdoutOutput, "from anywhere") {
		t.Errorf("a restricted result must not read as open, got: %s", stdoutOutput)
	}
}

func TestClusterBastionAllowedIPsRefusesAnAmbiguousRequest(t *testing.T) {
	for name, testCase := range map[string]struct {
		args []string
		want string
	}{
		"a list together with --clear": {
			[]string{"203.0.113.7", "--clear"}, "--clear removes the allowlist"},
		"a list together with --platform-only": {
			[]string{"203.0.113.7", "--platform-only"}, "a list of addresses already restricts it"},
		"--platform-only together with --clear": {
			[]string{"--platform-only", "--clear"}, "pass only one of them"},
		"an address argument that holds no address": {
			[]string{""}, "the address list is empty"},
	} {
		t.Run(name, func(t *testing.T) {
			writeSelectedClusterJSON(t)
			resetAllowedIPsFlags(t)
			mock := &bastionAllowedIPsMock{}
			setMockClient(t, mock)
			args := append([]string{"cluster", "hetzner", "bastion", "allowed-ips", testClusterID}, testCase.args...)
			_, executeError := executeCommand(args...)
			if executeError == nil || !strings.Contains(executeError.Error(), testCase.want) {
				t.Fatalf("expected a refusal naming %q, got %v", testCase.want, executeError)
			}
			if exitCode := exitCodeFor(executeError); exitCode != exitUsage {
				t.Errorf("exit code = %d, want %d (usage)", exitCode, exitUsage)
			}
			if len(mock.calls) != 0 {
				t.Fatalf("a refused request must not reach the platform, got %v", mock.calls)
			}
		})
	}
}

// No addresses and no flag reads the stored policy. It must never write: a
// bare `allowed-ips <cluster>` used to be refused precisely because an empty
// list sent by accident reopens the bastion.
func TestClusterBastionAllowedIPsWithoutEntriesReadsThePolicy(t *testing.T) {
	for name, testCase := range map[string]struct {
		policy   client.BastionAllowedIPsPolicy
		want     []string
		unwanted []string
	}{
		"restricted to a list": {
			policy: client.BastionAllowedIPsPolicy{Name: "bastion", BastionAllowedIPs: []string{"203.0.113.7/32", "198.51.100.0/24"},
				BastionSSHRestricted: boolPtrCmd(true), Configured: true},
			want:     []string{"SSH is restricted to: 203.0.113.7/32, 198.51.100.0/24", "platform's own egress"},
			unwanted: []string{"from anywhere"},
		},
		"restricted with no address": {
			policy: client.BastionAllowedIPsPolicy{Name: "bastion", BastionAllowedIPs: []string{},
				BastionSSHRestricted: boolPtrCmd(true), Configured: true},
			want: []string{"SSH is restricted to the platform and private networks only, with no address of your own",
				"ankra cluster hetzner bastion allowed-ips " + testClusterID + " <ip-or-cidr ...>"},
			unwanted: []string{"from anywhere"},
		},
		"open": {
			policy: client.BastionAllowedIPsPolicy{Name: "bastion", BastionAllowedIPs: []string{},
				BastionSSHRestricted: boolPtrCmd(false)},
			want: []string{"SSH is reachable from anywhere (key-only, rate-limited)", "--platform-only"},
		},
		"an older platform with a list": {
			policy:   client.BastionAllowedIPsPolicy{Name: "bastion", BastionAllowedIPs: []string{"203.0.113.7/32"}, Configured: true},
			want:     []string{"SSH is restricted to: 203.0.113.7/32"},
			unwanted: []string{"from anywhere"},
		},
		"an older platform with no list": {
			policy:   client.BastionAllowedIPsPolicy{Name: "bastion", BastionAllowedIPs: []string{}},
			want:     []string{"SSH is reachable from anywhere"},
			unwanted: []string{"--platform-only"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			writeSelectedClusterJSON(t)
			resetAllowedIPsFlags(t)
			policy := testCase.policy
			mock := &bastionAllowedIPsMock{policy: &policy}
			setMockClient(t, mock)

			var executeError error
			stdoutOutput := captureStdout(t, func() {
				_, executeError = executeCommand("cluster", "hetzner", "bastion", "allowed-ips", testClusterID)
			})
			if executeError != nil {
				t.Fatalf("allowed-ips failed: %v", executeError)
			}
			if !reflect.DeepEqual(mock.calls, []string{"read"}) || mock.clusterIDs[0] != testClusterID {
				t.Fatalf("expected one read and no write, got %v for %v", mock.calls, mock.clusterIDs)
			}
			for _, expected := range testCase.want {
				if !strings.Contains(stdoutOutput, expected) {
					t.Errorf("expected %q in the output, got: %s", expected, stdoutOutput)
				}
			}
			for _, unexpected := range testCase.unwanted {
				if strings.Contains(stdoutOutput, unexpected) {
					t.Errorf("did not expect %q in the output, got: %s", unexpected, stdoutOutput)
				}
			}
		})
	}
}

func TestClusterBastionAllowedIPsReadRendersStructuredOutput(t *testing.T) {
	for name, testCase := range map[string]struct {
		policy client.BastionAllowedIPsPolicy
		want   map[string]any
	}{
		"the platform answers the restriction": {
			policy: client.BastionAllowedIPsPolicy{NodeID: "n-1", Kind: "ovh_gateway", Name: "gateway", BastionAllowedIPs: []string{},
				BastionSSHRestricted: boolPtrCmd(true), Configured: true},
			want: map[string]any{"node_id": "n-1", "kind": "ovh_gateway", "name": "gateway", "bastion_allowed_ips": []any{},
				"bastion_ssh_restricted": true, "configured": true},
		},
		"an older platform leaves the member out": {
			policy: client.BastionAllowedIPsPolicy{NodeID: "n-1", Kind: "ovh_gateway", Name: "gateway",
				BastionAllowedIPs: []string{"203.0.113.7/32"}, Configured: true},
			want: map[string]any{"node_id": "n-1", "kind": "ovh_gateway", "name": "gateway",
				"bastion_allowed_ips": []any{"203.0.113.7/32"}, "configured": true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			writeSelectedClusterJSON(t)
			resetAllowedIPsFlags(t)
			policy := testCase.policy
			mock := &bastionAllowedIPsMock{policy: &policy}
			setMockClient(t, mock)

			var commandOutput string
			var executeError error
			stdoutOutput := captureStdout(t, func() {
				commandOutput, executeError = executeCommand("cluster", "ovh", "bastion", "allowed-ips", testClusterID, "-o", "json")
			})
			if executeError != nil {
				t.Fatalf("allowed-ips -o json failed: %v", executeError)
			}
			var got map[string]any
			if decodeError := json.Unmarshal([]byte(commandOutput+stdoutOutput), &got); decodeError != nil {
				t.Fatalf("the output is not one JSON document: %v\n%s%s", decodeError, commandOutput, stdoutOutput)
			}
			if !reflect.DeepEqual(got, testCase.want) {
				t.Fatalf("document = %#v, want %#v", got, testCase.want)
			}
			if !reflect.DeepEqual(mock.calls, []string{"read"}) {
				t.Fatalf("expected one read and no write, got %v", mock.calls)
			}
		})
	}
}

// A platform that predates bastion_ssh_restricted ignores the member and
// stores the empty list alone, which opens the bastion. Its read does not
// answer the member, so --platform-only refuses there before it writes.
func TestClusterBastionAllowedIPsPlatformOnlyRefusesOnAnOlderPlatform(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetAllowedIPsFlags(t)
	mock := &bastionAllowedIPsMock{
		policy: &client.BastionAllowedIPsPolicy{Name: "bastion", BastionAllowedIPs: []string{"203.0.113.7/32"}, Configured: true},
		result: &client.UpdateBastionAllowedIPsResult{Name: "bastion", BastionAllowedIPs: []string{}},
	}
	setMockClient(t, mock)

	var executeError error
	stdoutOutput := captureStdout(t, func() {
		_, executeError = executeCommand("cluster", "hetzner", "bastion", "allowed-ips", testClusterID, "--platform-only")
	})
	if executeError == nil {
		t.Fatal("expected --platform-only to refuse on a platform that does not answer the restriction")
	}
	for _, expected := range []string{"does not support restricting a bastion without an address yet", "nothing was changed",
		"ankra cluster hetzner bastion allowed-ips " + testClusterID + " <ip-or-cidr ...>"} {
		if !strings.Contains(executeError.Error(), expected) {
			t.Errorf("expected %q in the refusal, got: %v", expected, executeError)
		}
	}
	if exitCode := exitCodeFor(executeError); exitCode != exitBlocked {
		t.Errorf("exit code = %d, want %d (blocked, nothing changed)", exitCode, exitBlocked)
	}
	if !reflect.DeepEqual(mock.calls, []string{"read"}) {
		t.Fatalf("the refusal must come before any write, got %v", mock.calls)
	}
	if stdoutOutput != "" {
		t.Errorf("a refusal prints no result, got: %s", stdoutOutput)
	}
}

func TestClusterBastionAllowedIPsPlatformOnlyWritesNothingWhenTheCheckFails(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetAllowedIPsFlags(t)
	mock := &bastionAllowedIPsMock{readError: errors.New("the platform is unreachable")}
	setMockClient(t, mock)

	_, executeError := executeCommand("cluster", "hetzner", "bastion", "allowed-ips", testClusterID, "--platform-only")
	if executeError == nil || !strings.Contains(executeError.Error(), "nothing was changed") ||
		!strings.Contains(executeError.Error(), "the platform is unreachable") {
		t.Fatalf("expected the failed check to be reported with nothing changed, got %v", executeError)
	}
	if !reflect.DeepEqual(mock.calls, []string{"read"}) {
		t.Fatalf("a failed check must not be followed by a write, got %v", mock.calls)
	}
}

// A read the platform answers 200 without naming a bastion says nothing
// about the bastion. Through the real client it must reach the user as an
// error: printed as a policy it would read "reachable from anywhere", and
// as the --platform-only check "this platform does not support it yet".
// Either way nothing is written.
func TestClusterBastionAllowedIPsRefusesAnAnswerWithoutABastion(t *testing.T) {
	for name, testCase := range map[string]struct {
		args []string
		want []string
	}{
		"the read": {nil, []string{"reading the bastion SSH source policy", "without a bastion"}},
		"the --platform-only check": {[]string{"--platform-only"},
			[]string{"nothing was changed", "without a bastion"}},
	} {
		t.Run(name, func(t *testing.T) {
			writeSelectedClusterJSON(t)
			resetAllowedIPsFlags(t)
			var mutex sync.Mutex
			var methods []string
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				mutex.Lock()
				methods = append(methods, request.Method+" "+request.URL.Path)
				mutex.Unlock()
				_, _ = writer.Write([]byte(`{}`))
			}))
			defer server.Close()
			setMockClient(t, &bastionAllowedIPsMock{})
			previousClient := apiClient
			apiClient = client.New("test-token", server.URL)
			t.Cleanup(func() { apiClient = previousClient })

			var executeError error
			args := append([]string{"cluster", "hetzner", "bastion", "allowed-ips", testClusterID}, testCase.args...)
			stdoutOutput := captureStdout(t, func() { _, executeError = executeCommand(args...) })
			if executeError == nil {
				t.Fatal("expected an error for an answer that names no bastion")
			}
			for _, expected := range testCase.want {
				if !strings.Contains(executeError.Error(), expected) {
					t.Errorf("expected %q in the error, got: %v", expected, executeError)
				}
			}
			for _, unexpected := range []string{"from anywhere", "does not support"} {
				if strings.Contains(stdoutOutput+executeError.Error(), unexpected) {
					t.Errorf("an unknown answer must not read as %q, got: %s%v", unexpected, stdoutOutput, executeError)
				}
			}
			mutex.Lock()
			defer mutex.Unlock()
			wantMethods := []string{"GET /api/v1/clusters/hetzner/" + testClusterID + "/bastion/allowed-ips"}
			if !reflect.DeepEqual(methods, wantMethods) {
				t.Fatalf("expected one read and no write, got %v", methods)
			}
		})
	}
}

// The check and the write are two requests. Should the platform answer the
// write without the restriction all the same, the bastion is open, and the
// command must fail and say so instead of printing a result.
func TestClusterBastionAllowedIPsPlatformOnlyFailsWhenTheRestrictionWasNotApplied(t *testing.T) {
	operationID := "op-13"
	for name, testCase := range map[string]struct {
		stored  []string
		result  client.UpdateBastionAllowedIPsResult
		restore string
	}{
		"the answer leaves the member out, a list was stored": {
			stored:  []string{"203.0.113.7/32", "198.51.100.0/24"},
			result:  client.UpdateBastionAllowedIPsResult{Name: "bastion", BastionAllowedIPs: []string{}, OperationID: &operationID},
			restore: "ankra cluster hetzner bastion allowed-ips " + testClusterID + " 203.0.113.7/32 198.51.100.0/24",
		},
		"the answer says not restricted, no list was stored": {
			stored: []string{},
			result: client.UpdateBastionAllowedIPsResult{Name: "bastion", BastionAllowedIPs: []string{},
				BastionSSHRestricted: boolPtrCmd(false), OperationID: &operationID},
			restore: "ankra cluster hetzner bastion allowed-ips " + testClusterID + " <ip-or-cidr ...>",
		},
	} {
		t.Run(name, func(t *testing.T) {
			writeSelectedClusterJSON(t)
			resetAllowedIPsFlags(t)
			result := testCase.result
			mock := &bastionAllowedIPsMock{
				policy: &client.BastionAllowedIPsPolicy{Name: "bastion", BastionAllowedIPs: testCase.stored,
					BastionSSHRestricted: boolPtrCmd(len(testCase.stored) > 0), Configured: true},
				result: &result,
			}
			setMockClient(t, mock)

			var commandOutput string
			var executeError error
			stdoutOutput := captureStdout(t, func() {
				commandOutput, executeError = executeCommand("cluster", "hetzner", "bastion", "allowed-ips", testClusterID,
					"--platform-only", "-o", "json")
			})
			if executeError == nil {
				t.Fatal("expected a failure when the platform did not apply the restriction")
			}
			for _, expected := range []string{"did not apply the restriction", "now EMPTY", "OPEN from anywhere", testCase.restore, "op-13"} {
				if !strings.Contains(executeError.Error(), expected) {
					t.Errorf("expected %q in the failure, got: %v", expected, executeError)
				}
			}
			if exitCode := exitCodeFor(executeError); exitCode != exitError {
				t.Errorf("exit code = %d, want %d", exitCode, exitError)
			}
			if stdoutOutput != "" || strings.Contains(commandOutput, "bastion_allowed_ips") {
				t.Errorf("a failed restriction prints no result, got: %s%s", stdoutOutput, commandOutput)
			}
		})
	}
}

// The platform's bastion_ssh_restricted decides what is printed when it is
// answered; a platform that predates it restricts exactly when the list has
// entries. A result that says restricted never reads as cleared.
func TestPrintBastionAllowedIPsFollowsTheAnsweredRestriction(t *testing.T) {
	target := bastionAllowedIPsTarget{clusterID: testClusterID, clusterArgument: "prod"}
	for name, testCase := range map[string]struct {
		result   client.UpdateBastionAllowedIPsResult
		want     string
		unwanted string
	}{
		"answered restricted with a list": {
			client.UpdateBastionAllowedIPsResult{Name: "b", BastionAllowedIPs: []string{"203.0.113.7/32"}, BastionSSHRestricted: boolPtrCmd(true)},
			"SSH restricted to: 203.0.113.7/32", "cleared"},
		"answered restricted with no list": {
			client.UpdateBastionAllowedIPsResult{Name: "b", BastionAllowedIPs: []string{}, BastionSSHRestricted: boolPtrCmd(true)},
			"ankra cluster upcloud bastion allowed-ips prod <ip-or-cidr ...>", "from anywhere"},
		"answered open": {
			client.UpdateBastionAllowedIPsResult{Name: "b", BastionAllowedIPs: []string{}, BastionSSHRestricted: boolPtrCmd(false)},
			"SSH allowlist cleared: SSH is reachable from anywhere again", "restricted"},
		"not answered, a list": {
			client.UpdateBastionAllowedIPsResult{Name: "b", BastionAllowedIPs: []string{"203.0.113.7/32"}},
			"SSH restricted to: 203.0.113.7/32", "cleared"},
		"not answered, no list": {
			client.UpdateBastionAllowedIPsResult{Name: "b", BastionAllowedIPs: []string{}},
			"SSH allowlist cleared: SSH is reachable from anywhere again", "restricted"},
	} {
		t.Run(name, func(t *testing.T) {
			result := testCase.result
			stdoutOutput := captureStdout(t, func() { printBastionAllowedIPs(&result, "upcloud", target) })
			if !strings.Contains(stdoutOutput, testCase.want) {
				t.Errorf("expected %q in the output, got: %s", testCase.want, stdoutOutput)
			}
			if strings.Contains(stdoutOutput, testCase.unwanted) {
				t.Errorf("did not expect %q in the output, got: %s", testCase.unwanted, stdoutOutput)
			}
			if !strings.Contains(stdoutOutput, "No operation was scheduled") {
				t.Errorf("expected the operation line, got: %s", stdoutOutput)
			}
		})
	}
}

func TestBastionAllowedIPsSubcommandExistsOnlyWhereThePlatformEnforcesIt(t *testing.T) {
	for _, provider := range []string{"hetzner", "ovh", "upcloud", "digitalocean", "ankracloud", "aws", "scaleway", "proxmox", "morpheus"} {
		bastionCommand, _, bastionFindError := rootCmd.Find([]string{"cluster", provider, "bastion"})
		if bastionFindError != nil || bastionCommand == nil || bastionCommand.Name() != "bastion" {
			t.Fatalf("%s has no bastion group (%v): the not-mounted assertion below would pass vacuously", provider, bastionFindError)
		}
		command, _, findError := rootCmd.Find([]string{"cluster", provider, "bastion", "allowed-ips"})
		mounted := findError == nil && command != nil && command.Name() == "allowed-ips"
		want := provider != "proxmox" && provider != "morpheus"
		if mounted != want {
			t.Errorf("%s bastion allowed-ips mounted = %v, want %v", provider, mounted, want)
		}
	}
}

func TestHetznerCreateSendsTheBastionAllowlist(t *testing.T) {
	for name, testCase := range map[string]struct {
		args []string
		want []string
	}{
		"omitted": {nil, nil},
		"listed":  {[]string{"--bastion-allowed-ips", "203.0.113.7,198.51.100.0/24"}, []string{"203.0.113.7", "198.51.100.0/24"}},
	} {
		t.Run(name, func(t *testing.T) {
			resetTreeFlags(t, hetznerCreateCmd)
			t.Cleanup(func() { resetTreeFlags(t, hetznerCreateCmd) })
			mock := &hetznerCreateMock{}
			args := append([]string{"cluster", "hetzner", "create", "--name", "allowlist-test",
				"--credential-id", "cred-1", "--ssh-key-credential-id", "ssh-1", "--location", "fsn1"}, testCase.args...)
			if output, runError := runWithInput(t, mock, "", args...); runError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", runError, output)
			}
			if len(testCase.want) == 0 && len(mock.gotRequest.BastionAllowedIPs) == 0 {
				return
			}
			if !reflect.DeepEqual(mock.gotRequest.BastionAllowedIPs, testCase.want) {
				t.Fatalf("bastion_allowed_ips = %#v, want %#v", mock.gotRequest.BastionAllowedIPs, testCase.want)
			}
		})
	}
}

// --bastion-ssh-restricted reaches the create body as bastion_ssh_restricted
// true on each of the four providers, and stays off the wire when it is not
// passed, so a create that does not use it has the body it always had.
func TestCreateSendsBastionSSHRestrictedOnlyWhenAsked(t *testing.T) {
	for provider, providerCase := range map[string]struct {
		command  *cobra.Command
		location []string
		create   func(t *testing.T, args []string) any
	}{
		"hetzner": {hetznerCreateCmd, []string{"--location", "fsn1"}, func(t *testing.T, args []string) any {
			mock := &hetznerCreateMock{}
			runBastionRestrictedCreate(t, mock, args)
			return mock.gotRequest
		}},
		"ovh": {ovhCreateCmd, []string{"--region", "EU-WEST-PAR"}, func(t *testing.T, args []string) any {
			mock := &ovhCreateZonesMock{}
			runBastionRestrictedCreate(t, mock, args)
			return mock.gotRequest
		}},
		"upcloud": {upcloudCreateCmd, []string{"--zone", "fi-hel2"}, func(t *testing.T, args []string) any {
			mock := &upcloudCreateMock{}
			runBastionRestrictedCreate(t, mock, args)
			return mock.gotRequest
		}},
		"digitalocean": {digitaloceanCreateCmd, []string{"--region", "fra1"}, func(t *testing.T, args []string) any {
			mock := &digitaloceanCreateMock{}
			runBastionRestrictedCreate(t, mock, args)
			return mock.gotRequest
		}},
	} {
		for name, testCase := range map[string]struct {
			args           []string
			wantRestricted bool
			wantList       bool
		}{
			"omitted":         {nil, false, false},
			"asked":           {[]string{"--bastion-ssh-restricted"}, true, false},
			"set to false":    {[]string{"--bastion-ssh-restricted=false"}, false, false},
			"asked with list": {[]string{"--bastion-ssh-restricted", "--bastion-allowed-ips", "203.0.113.7"}, true, true},
		} {
			t.Run(provider+"/"+name, func(t *testing.T) {
				resetTreeFlags(t, providerCase.command)
				resetOvhCommandFlags(t, providerCase.command)
				t.Cleanup(func() {
					resetTreeFlags(t, providerCase.command)
					resetOvhCommandFlags(t, providerCase.command)
				})
				args := append([]string{"cluster", provider, "create", "--name", "restricted-test",
					"--credential-id", "cred-1", "--ssh-key-credential-id", "ssh-1"}, providerCase.location...)
				encoded, marshalError := json.Marshal(providerCase.create(t, append(args, testCase.args...)))
				if marshalError != nil {
					t.Fatalf("encoding the create body: %v", marshalError)
				}
				body := string(encoded)
				if isRestricted := strings.Contains(body, `"bastion_ssh_restricted":true`); isRestricted != testCase.wantRestricted {
					t.Errorf("bastion_ssh_restricted true on the wire = %v, want %v: %s", isRestricted, testCase.wantRestricted, body)
				}
				if !testCase.wantRestricted && strings.Contains(body, "bastion_ssh_restricted") {
					t.Errorf("an unset flag must stay off the wire, got %s", body)
				}
				if hasList := strings.Contains(body, `"bastion_allowed_ips":["203.0.113.7"]`); hasList != testCase.wantList {
					t.Errorf("bastion_allowed_ips on the wire = %v, want %v: %s", hasList, testCase.wantList, body)
				}
			})
		}
	}
}

func runBastionRestrictedCreate(t *testing.T, mock any, args []string) {
	t.Helper()
	var output string
	var runError error
	_ = captureStdout(t, func() { output, runError = runWithInput(t, mock, "", args...) })
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, output)
	}
}

// AWS, Scaleway and Ankra Cloud change the list at the provider's firewall
// (ankra-ujbj6s.15): the same whole-list PUT, on the provider's path, and a
// result that names only the platform's egress beside the list.
func TestClusterBastionAllowedIPsSendsTheListOnTheProviderFirewallProviders(t *testing.T) {
	for _, provider := range []string{"aws", "scaleway", "ankracloud"} {
		t.Run(provider, func(t *testing.T) {
			writeSelectedClusterJSON(t)
			resetAllowedIPsFlags(t)
			operationID := "op-21"
			mock := &bastionAllowedIPsMock{result: &client.UpdateBastionAllowedIPsResult{
				Name: "bastion", BastionAllowedIPs: []string{"203.0.113.0/24"},
				BastionSSHRestricted: boolPtrCmd(true), OperationID: &operationID,
			}}
			setMockClient(t, mock)

			var executeError error
			stdoutOutput := captureStdout(t, func() {
				_, executeError = executeCommand("cluster", provider, "bastion", "allowed-ips", testClusterID, "203.0.113.0/24")
			})
			if executeError != nil {
				t.Fatalf("allowed-ips failed: %v", executeError)
			}
			if !reflect.DeepEqual(mock.calls, []string{"update"}) ||
				!reflect.DeepEqual(mock.requests[0].BastionAllowedIPs, []string{"203.0.113.0/24"}) {
				t.Fatalf("expected one update with the list, got %v %v", mock.calls, mock.requests)
			}
			for _, expected := range []string{"SSH restricted to: 203.0.113.0/24", "The platform's own egress addresses stay allowed.",
				"ankra cluster operations list op-21"} {
				if !strings.Contains(stdoutOutput, expected) {
					t.Errorf("expected %q in the output, got: %s", expected, stdoutOutput)
				}
			}
			if strings.Contains(stdoutOutput, "private network") {
				t.Errorf("a provider firewall's result must not promise the private networks, got: %s", stdoutOutput)
			}
		})
	}
}

// A provider firewall has no platform-only state, so --platform-only is a
// usage error on those clusters and nothing is read or written.
func TestClusterBastionAllowedIPsRefusesPlatformOnlyOnTheProviderFirewallProviders(t *testing.T) {
	for _, provider := range []string{"aws", "scaleway", "ankracloud"} {
		t.Run(provider, func(t *testing.T) {
			writeSelectedClusterJSON(t)
			resetAllowedIPsFlags(t)
			mock := &bastionAllowedIPsMock{}
			setMockClient(t, mock)

			_, executeError := executeCommand("cluster", provider, "bastion", "allowed-ips", testClusterID, "--platform-only")
			if exitCodeFor(executeError) != exitUsage || !strings.Contains(executeError.Error(), "List at least one IPv4 address") {
				t.Fatalf("error = %v, want a usage error", executeError)
			}
			if len(mock.calls) != 0 {
				t.Fatalf("nothing may be read or written, got %v", mock.calls)
			}
		})
	}
}

// An open Scaleway gateway reads as reachable from anywhere, key-only,
// without the on-host rate limit or a --platform-only hint it cannot take.
func TestClusterBastionAllowedIPsReadsAnOpenProviderFirewall(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetAllowedIPsFlags(t)
	mock := &bastionAllowedIPsMock{policy: &client.BastionAllowedIPsPolicy{Name: "gateway", BastionAllowedIPs: []string{},
		BastionSSHRestricted: boolPtrCmd(false)}}
	setMockClient(t, mock)

	var executeError error
	stdoutOutput := captureStdout(t, func() {
		_, executeError = executeCommand("cluster", "scaleway", "bastion", "allowed-ips", testClusterID)
	})
	if executeError != nil {
		t.Fatalf("allowed-ips failed: %v", executeError)
	}
	if !strings.Contains(stdoutOutput, "SSH is reachable from anywhere (key-only).") ||
		!strings.Contains(stdoutOutput, "ankra cluster scaleway bastion allowed-ips "+testClusterID+" <ip-or-cidr ...>") {
		t.Errorf("unexpected output: %s", stdoutOutput)
	}
	for _, unexpected := range []string{"rate-limited", "--platform-only"} {
		if strings.Contains(stdoutOutput, unexpected) {
			t.Errorf("did not expect %q in the output, got: %s", unexpected, stdoutOutput)
		}
	}
}
