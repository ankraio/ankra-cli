package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	tunnelTestID        = "0b7c4d01-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	tunnelTestManagedID = "0b7c4d02-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	tunnelTestToken     = "aktn_synthetic-test-token"
	tunnelTestNewToken  = "aktn_synthetic-rotated-token"
	tunnelTestPath      = "/api/v1/org/tunnels"
)

type tunnelTestServer struct {
	*httptest.Server
	mutex    sync.Mutex
	requests []string
	// refuse answers a request itself when it returns a status.
	refuse func(method string, path string) (int, string)
}

func tunnelTestDocument(identifier string, name string, managedCluster string, hostnames ...string) string {
	entries := make([]string, 0, len(hostnames))
	for _, hostname := range hostnames {
		public, origin, _ := strings.Cut(hostname, "=")
		entries = append(entries, fmt.Sprintf(`{"hostname":%q,"origin_url":%q,"zone_id":"zone","zone_name":"example.com","created_at":"2026-12-29T10:00:00Z"}`, public, origin))
	}
	return fmt.Sprintf(`{"id":%q,"name":%q,"status":"connected","token_prefix":"aktn_synthet","token_rotated_at":"2026-12-29T10:00:00Z","hostnames":[%s],`+
		`"connectors":[{"name":"laptop\u001b[0m","remote":"192.0.2.10","connected_at":"2026-12-29T10:05:00Z"}],"status_reported_at":"2026-12-29T10:06:00Z",`+
		`"last_connected_at":"2026-12-29T10:06:00Z","install":{"relay_address":"relay.example.net:7443","image":"registry.example.net/ankra-tunnel:1.2.3","available":true},`+
		`"managed_cluster_id":%s,"created_at":"2026-12-29T10:00:00Z","updated_at":"2026-12-29T10:00:00Z","future_field":42}`,
		identifier, name, strings.Join(entries, ","), managedCluster)
}

// newTunnelTestServer serves one customer tunnel, on the second page of the list, and one Ankra runs for a cluster.
func newTunnelTestServer(t *testing.T) *tunnelTestServer {
	t.Helper()
	server := &tunnelTestServer{}
	current := tunnelTestDocument(tunnelTestID, "production", "null", "app.example.com=http://localhost:3000", "api.example.com=http://api:8080")
	managed := tunnelTestDocument(tunnelTestManagedID, "edge", `"0b7c4d03-5f6a-4b8c-9d0e-1f2a3b4c5d6e"`)
	server.Server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		server.mutex.Lock()
		server.requests = append(server.requests, strings.TrimSpace(request.Method+" "+strings.TrimPrefix(request.RequestURI, tunnelTestPath)+" "+string(body)))
		server.mutex.Unlock()
		if request.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("the request carries another identity")
		}
		writer.Header().Set("Content-Type", "application/json")
		if server.refuse != nil {
			if status, answer := server.refuse(request.Method, request.URL.Path); status != 0 {
				writer.WriteHeader(status)
				_, _ = io.WriteString(writer, answer)
				return
			}
		}
		switch request.Method + " " + request.RequestURI {
		case "GET " + tunnelTestPath:
			_, _ = io.WriteString(writer, `{"items":[`+managed+`],"next_cursor":"page+2"}`)
		case "GET " + tunnelTestPath + "?cursor=page%2B2":
			_, _ = io.WriteString(writer, `{"items":[`+current+`],"next_cursor":null}`)
		case "GET " + tunnelTestPath + "/" + tunnelTestID, "PATCH " + tunnelTestPath + "/" + tunnelTestID:
			_, _ = io.WriteString(writer, `{"tunnel":`+current+`}`)
		case "GET " + tunnelTestPath + "/" + tunnelTestManagedID:
			_, _ = io.WriteString(writer, `{"tunnel":`+managed+`}`)
		case "POST " + tunnelTestPath:
			writer.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(writer, `{"tunnel":`+current+`,"token":"`+tunnelTestToken+`"}`)
		case "POST " + tunnelTestPath + "/" + tunnelTestID + "/token/rotate":
			_, _ = io.WriteString(writer, `{"tunnel":`+current+`,"token":"`+tunnelTestNewToken+`"}`)
		case "DELETE " + tunnelTestPath + "/" + tunnelTestID:
			writer.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", request.Method, request.RequestURI)
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func (server *tunnelTestServer) writes() []string {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	return slices.DeleteFunc(slices.Clone(server.requests), func(request string) bool { return strings.HasPrefix(request, "GET") })
}

func (server *tunnelTestServer) run(t *testing.T, stdin string, wantCode int, arguments ...string) (string, string) {
	t.Helper()
	server.mutex.Lock()
	server.requests = nil
	server.mutex.Unlock()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ANKRA_ORG", "")
	t.Setenv("ANKRA_PROJECT", "")
	setMockClient(t, client.New("synthetic", server.URL))
	resetTunnelFlags(tunnelCmd)
	defer resetTunnelFlags(tunnelCmd)
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetIn(strings.NewReader(stdin))
	defer func() { rootCmd.SetIn(nil); rootCmd.SetOut(nil); rootCmd.SetErr(nil); rootCmd.SetArgs(nil) }()
	rootCmd.SetArgs(append([]string{"tunnel"}, arguments...))
	runError := rootCmd.Execute()
	message := stderr.String()
	if runError != nil {
		message += runError.Error()
	}
	if exitCodeFor(runError) != wantCode {
		t.Fatalf("%v exits %d (%s), want %d", arguments, exitCodeFor(runError), message, wantCode)
	}
	if wantCode != exitOK && stdout.Len() != 0 {
		t.Errorf("%v failed and wrote to stdout: %s", arguments, stdout.String())
	}
	if wantCode == exitOK && slices.Contains(arguments, "json") && !json.Valid(stdout.Bytes()) {
		t.Errorf("%v wrote no JSON: %s", arguments, stdout.String())
	}
	return stdout.String(), message
}

// resetTunnelFlags replaces a repeatable flag's values, which Set would append to.
func resetTunnelFlags(command *cobra.Command) {
	for _, child := range command.Commands() {
		if hostname := child.Flags().Lookup("hostname"); hostname != nil {
			_ = hostname.Value.(interface{ Replace([]string) error }).Replace(nil)
			hostname.Changed = false
		}
		for _, name := range []string{"name", "token-file", "output", "yes"} {
			if flag := child.Flags().Lookup(name); flag != nil {
				_ = flag.Value.Set(flag.DefValue)
				flag.Changed = false
			}
		}
	}
}

func TestTunnelListReadsEveryPage(t *testing.T) {
	server := newTunnelTestServer(t)
	output, _ := server.run(t, "", exitOK, "list")
	for _, want := range []string{"production", "edge", "app.example.com and 1 more", "connected"} {
		if !strings.Contains(output, want) {
			t.Errorf("the list lacks %q:\n%s", want, output)
		}
	}
	document, _ := server.run(t, "", exitOK, "list", "-o", "json")
	var listed struct {
		Items []struct {
			Name        string `json:"name"`
			FutureField int    `json:"future_field"`
		} `json:"items"`
		NextCursor *string `json:"next_cursor"`
	}
	if decodeError := json.Unmarshal([]byte(document), &listed); decodeError != nil {
		t.Fatal(decodeError)
	}
	if len(listed.Items) != 2 || listed.NextCursor != nil || listed.Items[1].FutureField != 42 {
		t.Errorf("the JSON list is not the platform's complete document: %s", document)
	}
}

func TestTunnelGetByNameAndID(t *testing.T) {
	server := newTunnelTestServer(t)
	for _, reference := range []string{"production", tunnelTestID} {
		output, _ := server.run(t, "", exitOK, "get", reference)
		for _, want := range []string{"https://app.example.com", "http://localhost:3000", "192.0.2.10", tunnelTestID} {
			if !strings.Contains(output, want) {
				t.Errorf("get %s lacks %q:\n%s", reference, want, output)
			}
		}
		if strings.Contains(output, "\x1b") || strings.Contains(output, "aktn_") {
			t.Errorf("get %s prints a terminal control or part of the token: %q", reference, output)
		}
	}
	document, _ := server.run(t, "", exitOK, "get", tunnelTestID, "-o", "json")
	if !strings.Contains(document, "future_field") {
		t.Errorf("the JSON answer drops a field: %s", document)
	}
	managed, _ := server.run(t, "", exitOK, "get", "edge")
	if !strings.Contains(managed, "Managed by Ankra") {
		t.Errorf("a managed tunnel does not say so:\n%s", managed)
	}
	_, message := server.run(t, "", exitNotFound, "get", "elsewhere")
	if !strings.Contains(message, "ankra tunnel list") {
		t.Errorf("an unknown name does not say where to look: %s", message)
	}
}

func TestTunnelCreatePrintsTheTokenOnce(t *testing.T) {
	server := newTunnelTestServer(t)
	create := []string{"create", "production", "--hostname", "App.example.com.=http://localhost:3000", "--hostname", "api.example.com=http://api:8080/a,b"}
	output, message := server.run(t, "", exitOK, create...)
	want := `POST  {"name":"production","hostnames":[{"hostname":"app.example.com","origin_url":"http://localhost:3000"},{"hostname":"api.example.com","origin_url":"http://api:8080/a,b"}]}`
	if writes := server.writes(); len(writes) != 1 || writes[0] != want {
		t.Errorf("create sent %q, want %q", writes, want)
	}
	if strings.Count(output+message, tunnelTestToken) != 1 {
		t.Errorf("the token is not printed exactly once:\n%s%s", output, message)
	}
	for _, line := range []string{
		"docker run -d --name ankra-tunnel-production --restart unless-stopped --network host \\\n",
		"  -e ANKRA_TUNNEL_RELAY=relay.example.net:7443 \\\n",
		"  -e ANKRA_TUNNEL_TOKEN=" + tunnelTestToken + " \\\n",
		"  registry.example.net/ankra-tunnel:1.2.3\n",
	} {
		if !strings.Contains(output, line) {
			t.Errorf("the docker command lacks %q:\n%s", line, output)
		}
	}
	document, message := server.run(t, "", exitOK, append(create, "-o", "json")...)
	if strings.Count(document, tunnelTestToken) != 1 || strings.Contains(message, tunnelTestToken) {
		t.Errorf("the JSON answer must hold the token once and stderr never: %s / %s", document, message)
	}
}

func TestTunnelTokenFile(t *testing.T) {
	for name, test := range map[string]struct {
		arguments []string
		token     string
	}{
		"create": {[]string{"create", "production"}, tunnelTestToken},
		"rotate": {[]string{"rotate-token", "production"}, tunnelTestNewToken},
	} {
		for _, format := range []string{"", "json", "yaml"} {
			t.Run(name+format, func(t *testing.T) {
				server := newTunnelTestServer(t)
				path := filepath.Join(t.TempDir(), "tunnel token")
				arguments := append(slices.Clone(test.arguments), "--token-file", path)
				if format != "" {
					arguments = append(arguments, "-o", format)
				}
				output, message := server.run(t, "", exitOK, arguments...)
				if strings.Contains(output+message, test.token) {
					t.Fatalf("the token is printed beside its file:\n%s%s", output, message)
				}
				if format == "" && (!strings.Contains(output, `ANKRA_TUNNEL_TOKEN="$(cat -- '`+path+"')\" \\\ndocker run ") || !strings.Contains(output, "  -e ANKRA_TUNNEL_TOKEN \\\n")) {
					t.Errorf("the docker command does not read the file:\n%s", output)
				}
				if format != "" && (!strings.Contains(output, "token_file") || !strings.Contains(output, "future_field")) {
					t.Errorf("the document lacks the file or a platform field: %s", output)
				}
				stored, readError := os.ReadFile(path)
				if readError != nil || string(stored) != test.token {
					t.Fatalf("the file holds %q (%v)", stored, readError)
				}
				if information, statError := os.Stat(path); statError != nil || (runtime.GOOS != "windows" && information.Mode().Perm() != 0o600) {
					t.Fatalf("file mode %v (%v), want 0600", information.Mode(), statError)
				}
				_, message = server.run(t, "", exitUsage, arguments...)
				if !strings.Contains(message, "already exists") || len(server.requests) != 0 {
					t.Errorf("an existing file must be refused before anything is sent: %s, %q", message, server.requests)
				}
				if stored, _ := os.ReadFile(path); string(stored) != test.token {
					t.Errorf("the existing file was changed to %q", stored)
				}
			})
		}
	}
}

func TestTunnelTokenFileIsCheckedBeforeSendingAndRemovedOnFailure(t *testing.T) {
	server := newTunnelTestServer(t)
	for _, arguments := range [][]string{{"create", "production"}, {"rotate-token", "production"}} {
		server.run(t, "", exitError, append(arguments, "--token-file", filepath.Join(t.TempDir(), "missing", "token"))...)
		if len(server.requests) != 0 {
			t.Errorf("%v sent %q with a path that cannot be written", arguments, server.requests)
		}
	}
	server.refuse = func(method string, _ string) (int, string) {
		if method == http.MethodPost {
			return http.StatusConflict, `{"detail":"tunnel_name_taken","reason":"tunnel_name_taken"}`
		}
		return 0, ""
	}
	path := filepath.Join(t.TempDir(), "token")
	for _, arguments := range [][]string{{"create", "production"}, {"rotate-token", "production"}} {
		server.run(t, "", exitUsage, append(arguments, "--token-file", path)...)
		if _, statError := os.Stat(path); !os.IsNotExist(statError) {
			t.Errorf("%v left an empty token file behind: %v", arguments, statError)
		}
	}
	server.run(t, "", exitNotFound, "rotate-token", "elsewhere", "--token-file", path)
	if _, statError := os.Stat(path); !os.IsNotExist(statError) {
		t.Errorf("a rotation of no tunnel left an empty token file behind: %v", statError)
	}
}

func TestTunnelRotateToken(t *testing.T) {
	server := newTunnelTestServer(t)
	output, _ := server.run(t, "", exitOK, "rotate-token", tunnelTestID)
	if strings.Count(output, tunnelTestNewToken) != 1 || !strings.Contains(output, "replaced") || !strings.Contains(output, "docker rm -f ankra-tunnel-production\n") {
		t.Errorf("rotate-token printed:\n%s", output)
	}
	if writes := server.writes(); len(writes) != 1 || writes[0] != "POST /"+tunnelTestID+"/token/rotate" {
		t.Errorf("rotate-token sent %q", writes)
	}
	document, _ := server.run(t, "", exitOK, "rotate-token", "production", "-o", "json")
	if strings.Count(document, tunnelTestNewToken) != 1 {
		t.Errorf("rotate-token -o json printed %s", document)
	}
}

func TestTunnelChangesSendTheRightHostnames(t *testing.T) {
	const app = `{"hostname":"app.example.com","origin_url":"http://localhost:3000"}`
	const api = `{"hostname":"api.example.com","origin_url":"http://api:8080"}`
	for _, test := range []struct {
		arguments []string
		want      string
	}{
		{[]string{"update", "production", "--hostname", "new.example.com=https://web"}, `{"hostnames":[{"hostname":"new.example.com","origin_url":"https://web"}]}`},
		{[]string{"update", "production", "--name", "staging"}, `{"name":"staging"}`},
		{[]string{"add-hostname", "production", "new.example.com=https://web"}, `{"hostnames":[` + app + `,` + api + `,{"hostname":"new.example.com","origin_url":"https://web"}]}`},
		{[]string{"remove-hostname", tunnelTestID, "API.example.com."}, `{"hostnames":[` + app + `]}`},
	} {
		t.Run(strings.Join(test.arguments, " "), func(t *testing.T) {
			server := newTunnelTestServer(t)
			server.run(t, "", exitOK, append(test.arguments, "-o", "json")...)
			if writes := server.writes(); len(writes) != 1 || writes[0] != "PATCH /"+tunnelTestID+" "+test.want {
				t.Errorf("sent %q, want %s", writes, test.want)
			}
		})
	}
}

func TestTunnelRemovingTheLastHostnameSendsAnEmptyList(t *testing.T) {
	server := newTunnelTestServer(t)
	single := tunnelTestDocument(tunnelTestID, "production", "null", "app.example.com=http://localhost:3000")
	server.refuse = func(string, string) (int, string) { return http.StatusOK, `{"tunnel":` + single + `}` }
	server.run(t, "", exitOK, "remove-hostname", tunnelTestID, "app.example.com")
	if writes := server.writes(); len(writes) != 1 || !strings.HasSuffix(writes[0], ` {"hostnames":[]}`) {
		t.Errorf("sent %q", writes)
	}
}

func TestTunnelHostnameChangesThatWriteNothing(t *testing.T) {
	server := newTunnelTestServer(t)
	_, message := server.run(t, "", exitOK, "add-hostname", "production", "app.example.com=HTTP://localhost:3000")
	if !strings.Contains(message, "nothing was changed") {
		t.Errorf("a repeated add does not say so: %s", message)
	}
	writes := server.writes()
	server.run(t, "", exitUsage, "add-hostname", "production", "app.example.com=http://localhost:4000")
	writes = append(writes, server.writes()...)
	server.run(t, "", exitNotFound, "remove-hostname", "production", "other.example.com")
	writes = append(writes, server.writes()...)
	if len(writes) != 0 {
		t.Errorf("sent %q", writes)
	}
}

func TestTunnelDeleteAsksFirst(t *testing.T) {
	server := newTunnelTestServer(t)
	_, message := server.run(t, "no\n", exitCancelled, "delete", "production")
	if !strings.Contains(message, "app.example.com, api.example.com") || len(server.writes()) != 0 {
		t.Errorf("the question is %q and %q was sent", message, server.writes())
	}
	document, _ := server.run(t, "", exitOK, "delete", "production", "--yes", "-o", "json")
	if writes := server.writes(); len(writes) != 1 || writes[0] != "DELETE /"+tunnelTestID || !strings.Contains(document, `"deleted": true`) {
		t.Errorf("sent %q and printed %s", writes, document)
	}
}

func TestTunnelManagedByAnkraIsReadOnly(t *testing.T) {
	for _, arguments := range [][]string{
		{"update", "edge", "--name", "mine"}, {"add-hostname", "edge", "app.example.com=http://web"}, {"remove-hostname", "edge", "app.example.com"},
		{"rotate-token", tunnelTestManagedID}, {"delete", "edge", "--yes"},
	} {
		server := newTunnelTestServer(t)
		_, message := server.run(t, "", exitUsage, arguments...)
		if !strings.Contains(message, "tunnel_managed_by_platform") || len(server.writes()) != 0 {
			t.Errorf("%v: %s, sent %q", arguments, message, server.writes())
		}
	}
}

func TestTunnelRejectsInvalidInputBeforeSending(t *testing.T) {
	for _, arguments := range [][]string{
		{"create", "production", "--hostname", "app.example.com"}, {"create", "production", "--hostname", "=http://web"},
		{"create", "production", "--hostname", "app.example.com=web:3000"}, {"create", "production", "--hostname", "app.example.com=http://user:hunter2@web"},
		{"create", "production", "--hostname", "app.example.com=http://%zz:hunter2@web"},
		{"create", "production", "--hostname", "app.example.com=http://web", "--hostname", "APP.example.com=http://other"},
		{"create", "production", "--token-file", ""}, {"create", "production", "-o", "jsn"}, {"update", "production"}, {"update", "production", "--name", ""},
		{"add-hostname", "production", "app.example.com=ftp://web"},
	} {
		server := newTunnelTestServer(t)
		_, message := server.run(t, "", exitUsage, arguments...)
		if len(server.requests) != 0 || strings.Contains(message, "hunter2") {
			t.Errorf("%v sent %q and said %s", arguments, server.requests, message)
		}
	}
}

func TestTunnelRefusals(t *testing.T) {
	for _, test := range []struct {
		status, code int
		answer, want string
	}{
		{404, exitNotFound, `{"detail":"Not Found"}`, "tunnels are not available for this organisation yet"},
		{404, exitNotFound, `404 page not found`, "tunnels are not available for this organisation yet"},
		{404, exitNotFound, `{"detail":"organisation_account_not_found","reason":"organisation_account_not_found"}`, "no Ankra Cloud account"},
		{404, exitNotFound, `{"detail":"Tunnel not found"}`, "Tunnel not found"},
		{409, exitUsage, `{"detail":"hostname_has_records"}`, "delete the record first (hostname_has_records)"},
		{409, exitUsage, `{"detail":"Something new.","reason":"something_new"}`, "Something new. (something_new)"},
		{400, exitUsage, `{"detail":"invalid_tunnel_name","reason":"invalid_tunnel_name"}`, "lowercase letters"},
		{503, exitError, `{"detail":"tunnels_unavailable","reason":"tunnels_unavailable"}`, "try again later"},
		{401, exitAuth, `{"detail":"no"}`, "ankra login"},
		{403, exitForbidden, `{"detail":"Only organisation admins can change tunnels."}`, "Only organisation admins"},
		{502, exitError, `{"detail":"Bad gateway."}`, "it may exist anyway"},
		{201, exitError, `{"tunnel":` + tunnelTestDocument(tunnelTestID, "production", "null") + `}`, "rotate-token"},
		{201, exitError, `{"token":"` + tunnelTestToken + `"`, "it may exist anyway"},
	} {
		server := newTunnelTestServer(t)
		server.refuse = func(string, string) (int, string) { return test.status, test.answer }
		_, message := server.run(t, "", test.code, "create", "production")
		if !strings.Contains(message, test.want) || strings.Contains(message, tunnelTestToken) {
			t.Errorf("%d %s reads %q, want %q", test.status, test.answer, message, test.want)
		}
	}
	server := newTunnelTestServer(t)
	server.refuse = func(string, string) (int, string) { return 404, `{"detail":"Not Found"}` }
	for _, arguments := range [][]string{{"list"}, {"get", "production"}, {"delete", tunnelTestID, "--yes"}} {
		if _, message := server.run(t, "", exitNotFound, arguments...); !strings.Contains(message, "not available for this organisation yet") {
			t.Errorf("%v does not say tunnels are unavailable: %s", arguments, message)
		}
	}
}

func TestTunnelWithoutAPublishedImagePrintsTheTokenAlone(t *testing.T) {
	server := newTunnelTestServer(t)
	document := strings.Replace(tunnelTestDocument(tunnelTestID, "production", "null"), `"registry.example.net/ankra-tunnel:1.2.3"`, "null", 1)
	server.refuse = func(string, string) (int, string) {
		return http.StatusCreated, `{"tunnel":` + document + `,"token":"` + tunnelTestToken + `"}`
	}
	output, _ := server.run(t, "", exitOK, "create", "production")
	if strings.Contains(output, "docker") || !strings.Contains(output, "Token: "+tunnelTestToken+"\n") || !strings.Contains(output, "add-hostname") {
		t.Errorf("create printed:\n%s", output)
	}
}

func TestTunnelCommandsHaveExamplesAndStructuredOutput(t *testing.T) {
	if len(tunnelCmd.Commands()) != 8 {
		t.Fatalf("%d tunnel commands, want 8", len(tunnelCmd.Commands()))
	}
	for _, command := range tunnelCmd.Commands() {
		if !strings.Contains(command.Example, command.CommandPath()) || command.Flags().ShorthandLookup("o") == nil {
			t.Errorf("%s needs an example and -o", command.CommandPath())
		}
	}
}
