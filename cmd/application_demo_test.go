package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ankra/internal/client"
)

// applicationDemoMock records the demo calls the command family makes, so the
// tests can assert the request the flags built rather than the rendering.
type applicationDemoMock struct {
	deployPayload json.RawMessage
	detailPayload json.RawMessage
	listPayload   json.RawMessage
	logsPayload   json.RawMessage

	demoRequest client.DeployApplicationDemoRequest
	demoCalls   int
	logsPod     string
	logsTail    int
	logsCalls   int
	detailCalls int
}

func (mock *applicationDemoMock) DeployApplicationDemo(requestContext context.Context,
	applicationID string, demoRequest client.DeployApplicationDemoRequest) (json.RawMessage, error) {
	mock.demoCalls++
	mock.demoRequest = demoRequest
	return mock.deployPayload, nil
}

func (mock *applicationDemoMock) GetApplicationDemos(requestContext context.Context,
	applicationID string) (json.RawMessage, error) {
	return mock.listPayload, nil
}

func (mock *applicationDemoMock) GetApplicationDemoDetail(requestContext context.Context,
	applicationID string, workspaceID string) (json.RawMessage, error) {
	mock.detailCalls++
	return mock.detailPayload, nil
}

func (mock *applicationDemoMock) GetApplicationDemoLogs(requestContext context.Context,
	applicationID string, workspaceID string, podName string, tailLines int) (json.RawMessage, error) {
	mock.logsCalls++
	mock.logsPod = podName
	mock.logsTail = tailLines
	return mock.logsPayload, nil
}

const demoDetailFixture = `{
  "demo": {
    "id": "ws-1",
    "status": "ready",
    "branch": "main",
    "namespace": "ankra-demo-br-553ae8f1",
    "preview_url": "https://demo.example",
    "expires_at": "2099-01-01T00:00:00Z",
    "components": [
      {"name": "crm-frontend", "image_tag": "sha-1363b7d", "container_port": 3000, "entry": true},
      {"name": "crm-api", "image_tag": "sha-1363b7d", "container_port": 8090, "ingress_path": "/api"}
    ]
  },
  "inspection": {
    "cluster_reachable": true,
    "steps": [{"label": "Workload", "status": "done", "detail": "Both deployments applied."}],
    "resources": [
      {"kind": "Pod", "name": "crm-api-old", "component": "crm-api", "present": true, "status": "failed"},
      {"kind": "Pod", "name": "crm-api-new", "component": "crm-api", "present": true, "status": "ready"},
      {"kind": "Pod", "name": "demo-front", "component": "crm-frontend", "present": true, "status": "ready"},
      {"kind": "Deployment", "name": "crm-api", "component": "crm-api", "present": true, "status": "ready"}
    ]
  }
}`

func TestApplicationDemoDeployMapsComponentFlags(t *testing.T) {
	mockClient := &applicationDemoMock{deployPayload: json.RawMessage(`{"workspace_id":"ws-1"}`)}
	_, executeError := runApplicationCommand(t, mockClient,
		"demo", "deploy", testApplicationID,
		"--branch", "main",
		"--component", "crm-frontend",
		"--component", "crm-api",
		"--component-tag", "crm-api=sha-1363b7d",
		"--component-port", "crm-api=8090",
		"--component-path", "crm-api=/api",
		"--entry-component", "crm-frontend",
	)
	if executeError != nil {
		t.Fatalf("demo deploy error = %v", executeError)
	}
	request := mockClient.demoRequest
	if len(request.Components) != 2 {
		t.Fatalf("components = %+v, want two", request.Components)
	}
	if request.Components[0].Name != "crm-frontend" || request.Components[1].Name != "crm-api" {
		t.Errorf("components are not in flag order: %+v", request.Components)
	}
	if request.Components[0].ImageTag != nil || request.Components[0].ContainerPort != nil ||
		request.Components[0].IngressPath != nil {
		t.Errorf("crm-frontend picked up overrides meant for crm-api: %+v", request.Components[0])
	}
	api := request.Components[1]
	if api.ImageTag == nil || *api.ImageTag != "sha-1363b7d" {
		t.Errorf("crm-api image tag = %v", api.ImageTag)
	}
	if api.ContainerPort == nil || *api.ContainerPort != 8090 {
		t.Errorf("crm-api container port = %v", api.ContainerPort)
	}
	if api.IngressPath == nil || *api.IngressPath != "/api" {
		t.Errorf("crm-api ingress path = %v", api.IngressPath)
	}
	if request.EntryComponent == nil || *request.EntryComponent != "crm-frontend" {
		t.Errorf("entry component = %v", request.EntryComponent)
	}
}

func TestApplicationDemoDeployWithoutComponentFlagsSendsNoSelection(t *testing.T) {
	mockClient := &applicationDemoMock{deployPayload: json.RawMessage(`{"workspace_id":"ws-1"}`)}
	if _, executeError := runApplicationCommand(t, mockClient,
		"demo", "deploy", testApplicationID, "--branch", "main"); executeError != nil {
		t.Fatalf("demo deploy error = %v", executeError)
	}
	if mockClient.demoRequest.Components != nil {
		t.Errorf("components = %+v, want nil so the backend deploys every component",
			mockClient.demoRequest.Components)
	}
	if mockClient.demoRequest.EntryComponent != nil {
		t.Errorf("entry component = %v, want nil", mockClient.demoRequest.EntryComponent)
	}
}

func TestApplicationDemoDeployRejectsBadComponentFlags(t *testing.T) {
	for name, arguments := range map[string][]string{
		"override for an unselected component": {
			"--component", "crm-frontend", "--component-port", "crm-api=8090"},
		"override without any selection":   {"--component-tag", "crm-api=sha-1"},
		"override missing the equals sign": {"--component", "crm-api", "--component-tag", "crm-api"},
		"override with an empty name":      {"--component", "crm-api", "--component-port", "=8090"},
		"non-numeric port":                 {"--component", "crm-api", "--component-port", "crm-api=web"},
		"component listed twice":           {"--component", "crm-api", "--component", "crm-api"},
		"empty component name":             {"--component", "  "},
	} {
		t.Run(name, func(t *testing.T) {
			mockClient := &applicationDemoMock{}
			_, executeError := runApplicationCommand(t, mockClient,
				append([]string{"demo", "deploy", testApplicationID, "--branch", "main"}, arguments...)...)
			if exitCodeFor(executeError) != exitUsage {
				t.Errorf("exit code = %d, want %d: %v", exitCodeFor(executeError), exitUsage, executeError)
			}
			if mockClient.demoCalls != 0 {
				t.Errorf("DeployApplicationDemo calls = %d, want 0", mockClient.demoCalls)
			}
		})
	}
}

func TestApplicationDemoLogsResolvesComponentToReadyPod(t *testing.T) {
	mockClient := &applicationDemoMock{
		detailPayload: json.RawMessage(demoDetailFixture),
		logsPayload:   json.RawMessage(`{"lines":["listening on 8090"]}`),
	}
	if _, executeError := runApplicationCommand(t, mockClient,
		"demo", "logs", testApplicationID, "ws-1", "--component", "crm-api", "--tail", "500"); executeError != nil {
		t.Fatalf("demo logs error = %v", executeError)
	}
	if mockClient.logsPod != "crm-api-new" {
		t.Errorf("pod = %q, want the ready pod crm-api-new", mockClient.logsPod)
	}
	if mockClient.logsTail != 500 {
		t.Errorf("tail = %d, want 500", mockClient.logsTail)
	}
}

func TestApplicationDemoLogsWithoutComponentSkipsDetailLookup(t *testing.T) {
	mockClient := &applicationDemoMock{logsPayload: json.RawMessage(`{"lines":[]}`)}
	if _, executeError := runApplicationCommand(t, mockClient,
		"demo", "logs", testApplicationID, "ws-1"); executeError != nil {
		t.Fatalf("demo logs error = %v", executeError)
	}
	if mockClient.detailCalls != 0 {
		t.Errorf("detail calls = %d, want 0 without a component selector", mockClient.detailCalls)
	}
	if mockClient.logsPod != "" {
		t.Errorf("pod = %q, want empty so the backend picks the demo's pod", mockClient.logsPod)
	}
}

func TestApplicationDemoLogsRejectsUnknownComponent(t *testing.T) {
	mockClient := &applicationDemoMock{detailPayload: json.RawMessage(demoDetailFixture)}
	output, executeError := runApplicationCommand(t, mockClient,
		"demo", "logs", testApplicationID, "ws-1", "--component", "billing")
	if exitCodeFor(executeError) != exitNotFound {
		t.Fatalf("exit code = %d, want %d: %v", exitCodeFor(executeError), exitNotFound, executeError)
	}
	if mockClient.logsCalls != 0 {
		t.Errorf("GetApplicationDemoLogs calls = %d, want 0", mockClient.logsCalls)
	}
	if !strings.Contains(output+executeError.Error(), "crm-api") {
		t.Errorf("error does not name the demo's components: %v", executeError)
	}
}

func TestApplicationDemoLogsRejectsComponentWithPod(t *testing.T) {
	mockClient := &applicationDemoMock{detailPayload: json.RawMessage(demoDetailFixture)}
	_, executeError := runApplicationCommand(t, mockClient,
		"demo", "logs", testApplicationID, "ws-1", "--component", "crm-api", "--pod", "crm-api-new")
	if exitCodeFor(executeError) != exitUsage {
		t.Errorf("exit code = %d, want %d: %v", exitCodeFor(executeError), exitUsage, executeError)
	}
	if mockClient.logsCalls != 0 {
		t.Errorf("GetApplicationDemoLogs calls = %d, want 0", mockClient.logsCalls)
	}
}

func TestApplicationDemoListRendersComponents(t *testing.T) {
	mockClient := &applicationDemoMock{listPayload: json.RawMessage(`{
	  "demos": [{
	    "id": "ws-1",
	    "status": "ready",
	    "branch": "main",
	    "preview_url": "https://demo.example",
	    "expires_at": "2099-01-01T00:00:00Z",
	    "components": [
	      {"name": "crm-frontend", "entry": true},
	      {"name": "crm-api", "ingress_path": "/api"}
	    ]
	  }]
	}`)}
	output, executeError := runApplicationCommand(t, mockClient, "demo", "list", testApplicationID)
	if executeError != nil {
		t.Fatalf("demo list error = %v", executeError)
	}
	for _, expected := range []string{"ws-1", "ready", "main", "crm-frontend*", "crm-api", "entry component"} {
		if !strings.Contains(output, expected) {
			t.Errorf("output is missing %q:\n%s", expected, output)
		}
	}
}

func TestApplicationDemoListEmpty(t *testing.T) {
	mockClient := &applicationDemoMock{listPayload: json.RawMessage(`{"demos":[]}`)}
	output, executeError := runApplicationCommand(t, mockClient, "demo", "list", testApplicationID)
	if executeError != nil {
		t.Fatalf("demo list error = %v", executeError)
	}
	if !strings.Contains(output, "No active demo workspaces.") {
		t.Errorf("output = %q", output)
	}
}

func TestApplicationDemoListFallsBackWhenPayloadCarriesNoDemosKey(t *testing.T) {
	// "No active demo workspaces." is a claim about the application, so a
	// payload that never carried the list must print raw instead.
	mockClient := &applicationDemoMock{listPayload: json.RawMessage(`{"detail":"staging cluster missing"}`)}
	output, executeError := runApplicationCommand(t, mockClient, "demo", "list", testApplicationID)
	if executeError != nil {
		t.Fatalf("demo list error = %v", executeError)
	}
	if strings.Contains(output, "No active demo workspaces.") {
		t.Errorf("a payload without a demos key was summarised as empty:\n%s", output)
	}
	if !strings.Contains(output, "staging cluster missing") {
		t.Errorf("output = %q", output)
	}
}

func TestApplicationDemoListStructuredOutputStaysRaw(t *testing.T) {
	mockClient := &applicationDemoMock{listPayload: json.RawMessage(`{"demos":[],"default_container_port":3000}`)}
	output, executeError := runApplicationCommand(t, mockClient, "demo", "list", testApplicationID, "-o", "json")
	if executeError != nil {
		t.Fatalf("demo list error = %v", executeError)
	}
	if !strings.Contains(output, "\"default_container_port\": 3000") {
		t.Errorf("-o json dropped payload fields the summary does not render:\n%s", output)
	}
}

func TestApplicationDemoDetailRendersComponentsAndSteps(t *testing.T) {
	mockClient := &applicationDemoMock{detailPayload: json.RawMessage(demoDetailFixture)}
	output, executeError := runApplicationCommand(t, mockClient, "demo", "detail", testApplicationID, "ws-1")
	if executeError != nil {
		t.Fatalf("demo detail error = %v", executeError)
	}
	for _, expected := range []string{
		"Demo ws-1", "ready", "ankra-demo-br-553ae8f1", "https://demo.example",
		"crm-frontend", "crm-api", "8090", "/api", "sha-1363b7d", "crm-api-new",
		"Steps:", "Workload",
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("output is missing %q:\n%s", expected, output)
		}
	}
}

func TestApplicationDemoDetailFallsBackToRawJSON(t *testing.T) {
	// A payload this rendering cannot decode must still print: a wire shape
	// the CLI has not caught up with is not a reason to fail a read.
	mockClient := &applicationDemoMock{detailPayload: json.RawMessage(`{"demo":"not-an-object"}`)}
	output, executeError := runApplicationCommand(t, mockClient, "demo", "detail", testApplicationID, "ws-1")
	if executeError != nil {
		t.Fatalf("demo detail error = %v", executeError)
	}
	if !strings.Contains(output, "not-an-object") {
		t.Errorf("output = %q", output)
	}
}

func TestApplicationDemoDetailRendersLegacySingleComponent(t *testing.T) {
	mockClient := &applicationDemoMock{detailPayload: json.RawMessage(`{
	  "demo": {"id":"ws-9","status":"ready","pr_number":42,"component":"website",
	           "image_tag":"sha-abc","container_port":3000,"expires_at":"2099-01-01T00:00:00Z"},
	  "inspection": {"cluster_reachable": true, "steps": [], "resources": []}
	}`)}
	output, executeError := runApplicationCommand(t, mockClient, "demo", "detail", testApplicationID, "ws-9")
	if executeError != nil {
		t.Fatalf("demo detail error = %v", executeError)
	}
	for _, expected := range []string{"PR #42", "website", "sha-abc", "3000"} {
		if !strings.Contains(output, expected) {
			t.Errorf("output is missing %q:\n%s", expected, output)
		}
	}
}

// applicationDemoConfigMock serves a saved demo configuration and records the
// body `demo config set` writes back.
type applicationDemoConfigMock struct {
	saved   string
	written []json.RawMessage
}

func (mock *applicationDemoConfigMock) GetApplicationDemoConfig(context.Context, string) (json.RawMessage, error) {
	return json.RawMessage(mock.saved), nil
}

func (mock *applicationDemoConfigMock) UpdateApplicationDemoConfig(_ context.Context, _ string,
	configuration json.RawMessage) (json.RawMessage, error) {
	mock.written = append(mock.written, configuration)
	return configuration, nil
}

func (mock *applicationDemoConfigMock) writtenDocument(t *testing.T) map[string]any {
	t.Helper()
	if len(mock.written) != 1 {
		t.Fatalf("wrote %d configurations, want 1", len(mock.written))
	}
	var document map[string]any
	if unmarshalError := json.Unmarshal(mock.written[0], &document); unmarshalError != nil {
		t.Fatalf("written body is not JSON: %v", unmarshalError)
	}
	return document
}

const savedDemoConfig = `{"env":[{"name":"MODE","value":"demo","secret":false}],"database":true,
	"migrate_command":"make migrate","protected":false,"access":"open"}`

func TestApplicationDemoConfigSetAccessPreservesTheRest(t *testing.T) {
	mockClient := &applicationDemoConfigMock{saved: savedDemoConfig}
	output, executeError := runApplicationCommand(t, mockClient,
		"demo", "config", "set", testApplicationID, "--access", "Organisation")
	if executeError != nil {
		t.Fatalf("demo config set error = %v", executeError)
	}
	document := mockClient.writtenDocument(t)
	if document["access"] != "organisation" {
		t.Errorf("access = %v, want organisation", document["access"])
	}
	if document["database"] != true || document["migrate_command"] != "make migrate" {
		t.Errorf("unnamed settings were not carried forward: %v", document)
	}
	if environment, _ := document["env"].([]any); len(environment) != 1 {
		t.Errorf("env = %v, want the saved entry kept", document["env"])
	}
	if !strings.Contains(output, "Preview access set to organisation: visitors sign in with Ankra") {
		t.Errorf("output does not confirm the access change:\n%s", output)
	}
}

func TestApplicationDemoConfigSetWithoutAccessSendsNone(t *testing.T) {
	for _, saved := range []string{"open", "organisation"} {
		t.Run(saved, func(t *testing.T) {
			mockClient := &applicationDemoConfigMock{saved: `{"env":[],"database":false,"access":"` + saved + `"}`}
			if _, executeError := runApplicationCommand(t, mockClient,
				"demo", "config", "set", testApplicationID, "--env", "A=1"); executeError != nil {
				t.Fatalf("demo config set error = %v", executeError)
			}
			if access, isSent := mockClient.writtenDocument(t)["access"]; isSent {
				t.Errorf("access %v was sent although nobody named it", access)
			}
		})
	}
}

func TestApplicationDemoConfigSetKeepsASecretEntrySecret(t *testing.T) {
	mockClient := &applicationDemoConfigMock{saved: `{"database":false,"env":[
		{"name":"BILLING_PASSWORD","value":"old","secret":true},{"name":"MODE","value":"demo","secret":false}]}`}
	if _, executeError := runApplicationCommand(t, mockClient, "demo", "config", "set", testApplicationID,
		"--env", "BILLING_PASSWORD=hunter2-prod", "--env", "MODE=test", "--env", "REGION=eu"); executeError != nil {
		t.Fatalf("demo config set error = %v", executeError)
	}
	written, _ := json.Marshal(mockClient.writtenDocument(t)["env"])
	want := `[{"name":"BILLING_PASSWORD","secret":true,"value":"hunter2-prod"},` +
		`{"name":"MODE","secret":false,"value":"test"},{"name":"REGION","secret":false,"value":"eu"}]`
	if string(written) != want {
		t.Errorf("env = %s, want %s", written, want)
	}
}

func TestApplicationDemoConfigSetOmitsAccessThePlatformDoesNotReport(t *testing.T) {
	mockClient := &applicationDemoConfigMock{saved: `{"env":[],"database":false}`}
	if _, executeError := runApplicationCommand(t, mockClient,
		"demo", "config", "set", testApplicationID, "--database=true"); executeError != nil {
		t.Fatalf("demo config set error = %v", executeError)
	}
	if _, present := mockClient.writtenDocument(t)["access"]; present {
		t.Error("access was sent to a platform that never reported one")
	}
}

func TestApplicationDemoConfigSetRefusesBadAccess(t *testing.T) {
	cases := map[string]struct {
		saved     string
		arguments []string
		want      string
	}{
		"unknown value": {
			saved:     savedDemoConfig,
			arguments: []string{"--access", "public"},
			want:      `--access must be "open"`,
		},
		"organisation with the password in one command": {
			saved:     savedDemoConfig,
			arguments: []string{"--access", "organisation", "--protected=true"},
			want:      "choose one",
		},
		"organisation while the password is saved": {
			saved:     `{"env":[],"database":false,"protected":true,"access":"open"}`,
			arguments: []string{"--access", "organisation"},
			want:      "add --protected=false",
		},
		"password while the sign-in is saved": {
			saved:     `{"env":[],"database":false,"protected":false,"access":"organisation"}`,
			arguments: []string{"--protected=true"},
			want:      "add --access open",
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			mockClient := &applicationDemoConfigMock{saved: testCase.saved}
			arguments := append([]string{"demo", "config", "set", testApplicationID}, testCase.arguments...)
			_, executeError := runApplicationCommand(t, mockClient, arguments...)
			if exitCodeFor(executeError) != exitUsage {
				t.Fatalf("exit = %d (%v), want usage", exitCodeFor(executeError), executeError)
			}
			if !strings.Contains(executeError.Error(), testCase.want) {
				t.Errorf("error = %q, want it to contain %q", executeError, testCase.want)
			}
			if len(mockClient.written) != 0 {
				t.Errorf("a refused configuration was written: %s", mockClient.written)
			}
		})
	}
}

func TestApplicationDemoConfigSetOrganisationReplacingThePassword(t *testing.T) {
	mockClient := &applicationDemoConfigMock{saved: `{"env":[],"database":false,"protected":true,"access":"open"}`}
	if _, executeError := runApplicationCommand(t, mockClient,
		"demo", "config", "set", testApplicationID, "--access", "organisation", "--protected=false"); executeError != nil {
		t.Fatalf("demo config set error = %v", executeError)
	}
	document := mockClient.writtenDocument(t)
	if document["access"] != "organisation" || document["protected"] != false {
		t.Errorf("wrote %v, want organisation access with protection off", document)
	}
}

func TestApplicationDemoConfigGetShowsAccess(t *testing.T) {
	mockClient := &applicationDemoConfigMock{saved: `{"env":[],"database":false,"access":"organisation"}`}
	output, executeError := runApplicationCommand(t, mockClient, "demo", "config", "get", testApplicationID)
	if executeError != nil {
		t.Fatalf("demo config get error = %v", executeError)
	}
	if !strings.Contains(output, "Preview access: organisation: visitors sign in with Ankra and must belong to the organisation") {
		t.Errorf("human output does not state the access:\n%s", output)
	}
}

func TestApplicationDemoConfigGetStructuredOutputStaysJSON(t *testing.T) {
	mockClient := &applicationDemoConfigMock{saved: `{"env":[],"database":false,"access":"open"}`}
	output, executeError := runApplicationCommand(t, mockClient,
		"demo", "config", "get", testApplicationID, "-o", "json")
	if executeError != nil {
		t.Fatalf("demo config get error = %v", executeError)
	}
	var document map[string]any
	if unmarshalError := json.Unmarshal([]byte(output), &document); unmarshalError != nil {
		t.Fatalf("-o json output is not JSON: %v\n%s", unmarshalError, output)
	}
	if document["access"] != "open" {
		t.Errorf("access = %v, want open", document["access"])
	}
}

// demoEnvironmentValues reads the written document's env entries by name.
func demoEnvironmentValues(t *testing.T, document map[string]any) map[string]string {
	t.Helper()
	values := map[string]string{}
	entries, _ := document["env"].([]any)
	for _, entry := range entries {
		fields, _ := entry.(map[string]any)
		name, _ := fields["name"].(string)
		value, _ := fields["value"].(string)
		values[name] = value
	}
	return values
}

const demoEnvironmentFileText = `# what the demo needs
API_TOKEN=token-from-the-file
export GREETING="hello there"

MODE='review'
EMPTY=
`

func TestApplicationDemoConfigSetReadsEnvEntriesFromStdin(t *testing.T) {
	mockClient := &applicationDemoConfigMock{saved: savedDemoConfig}
	if _, executeError := runApplicationCommandWithInput(t, mockClient, demoEnvironmentFileText,
		"demo", "config", "set", testApplicationID, "--env-file", "-"); executeError != nil {
		t.Fatalf("demo config set error = %v", executeError)
	}
	values := demoEnvironmentValues(t, mockClient.writtenDocument(t))
	want := map[string]string{"API_TOKEN": "token-from-the-file", "GREETING": "hello there", "MODE": "review", "EMPTY": ""}
	if len(values) != len(want) {
		t.Fatalf("env = %v, want %v", values, want)
	}
	for name, value := range want {
		if stored, isStored := values[name]; !isStored || stored != value {
			t.Errorf("env %s = %q (stored %v), want %q", name, stored, isStored, value)
		}
	}
}

func TestApplicationDemoConfigSetReadsEnvEntriesFromAFileAndAFlagWins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "demo.env")
	if writeError := os.WriteFile(path, []byte(demoEnvironmentFileText), 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	mockClient := &applicationDemoConfigMock{saved: savedDemoConfig}
	if _, executeError := runApplicationCommand(t, mockClient,
		"demo", "config", "set", testApplicationID, "--env-file", path, "--env", "MODE=flag"); executeError != nil {
		t.Fatalf("demo config set error = %v", executeError)
	}
	values := demoEnvironmentValues(t, mockClient.writtenDocument(t))
	if values["API_TOKEN"] != "token-from-the-file" || values["MODE"] != "flag" {
		t.Errorf("env = %v, want the file's token and the flag's MODE", values)
	}
}

func TestApplicationDemoConfigSetRefusesAnUnusableEnvFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.env")
	for name, testCase := range map[string]struct {
		input     string
		arguments []string
		want      string
	}{
		"nothing piped":          {"", []string{"--env-file", "-"}, "no NAME=VALUE entry was read from stdin"},
		"only comments":          {"# nothing here\n\n", []string{"--env-file", "-"}, "no NAME=VALUE entry was read from stdin"},
		"a line with no equals":  {"A=1\ntoken-with-no-name\n", []string{"--env-file", "-"}, "line 2 of stdin is not NAME=VALUE"},
		"a line with no name":    {"=token-value\n", []string{"--env-file", "-"}, "line 1 of stdin is not NAME=VALUE"},
		"a file that is missing": {"", []string{"--env-file", missing}, "--env-file:"},
		"an empty flag":          {"", []string{"--env-file", ""}, "--env-file is empty"},
	} {
		t.Run(name, func(t *testing.T) {
			mockClient := &applicationDemoConfigMock{saved: savedDemoConfig}
			_, executeError := runApplicationCommandWithInput(t, mockClient, testCase.input,
				append([]string{"demo", "config", "set", testApplicationID}, testCase.arguments...)...)
			if executeError == nil || exitCodeFor(executeError) != exitUsage {
				t.Fatalf("error = %v, want a usage error", executeError)
			}
			if !strings.Contains(executeError.Error(), testCase.want) {
				t.Errorf("error = %v, want it to say %q", executeError, testCase.want)
			}
			if strings.Contains(executeError.Error(), "token-") {
				t.Errorf("the error quotes a line of the file: %v", executeError)
			}
			if len(mockClient.written) != 0 {
				t.Errorf("wrote %d configurations, want none", len(mockClient.written))
			}
		})
	}
}

const (
	demoSecretSlotID    = "7d2f0c1e-3333-4333-8333-333333333333"
	demoSecretName      = "demo-api-token"
	demoSecretReference = "${SECRET_SLOT:" + demoSecretSlotID + "}"
	// demoSecretValue is what the organisation secret holds. No command here
	// is given it, and none may print or send it.
	demoSecretValue = "credential-kept-in-the-secret"
)

// applicationDemoSecretMock serves a saved demo configuration and the
// organisation's secrets, and records what `demo config set` writes.
type applicationDemoSecretMock struct {
	saved   string
	written []json.RawMessage
}

func (mock *applicationDemoSecretMock) GetApplicationDemoConfig(context.Context, string) (json.RawMessage, error) {
	if len(mock.written) > 0 {
		return mock.written[len(mock.written)-1], nil
	}
	return json.RawMessage(mock.saved), nil
}

func (mock *applicationDemoSecretMock) UpdateApplicationDemoConfig(_ context.Context, _ string,
	configuration json.RawMessage) (json.RawMessage, error) {
	mock.written = append(mock.written, configuration)
	return configuration, nil
}

func (mock *applicationDemoSecretMock) ListSecretSlots(context.Context) (*client.SecretSlotListResult, error) {
	return &client.SecretSlotListResult{Slots: []client.SecretSlot{{
		SlotID: demoSecretSlotID, Label: demoSecretName, Sentinel: demoSecretReference,
	}}}, nil
}

// demoEnvironmentEntryFields reads one env entry of a demo configuration.
func demoEnvironmentEntryFields(t *testing.T, configuration json.RawMessage, name string) map[string]any {
	t.Helper()
	var document struct {
		Env []map[string]any `json:"env"`
	}
	if unmarshalError := json.Unmarshal(configuration, &document); unmarshalError != nil {
		t.Fatalf("the configuration is not JSON: %v", unmarshalError)
	}
	for _, entry := range document.Env {
		if entry["name"] == name {
			return entry
		}
	}
	t.Fatalf("no env entry %s in %s", name, configuration)
	return nil
}

func TestApplicationDemoConfigSetSecretEnvSendsTheReferenceAndNeverAValue(t *testing.T) {
	for name, reference := range map[string]string{
		"by name":     demoSecretName,
		"by id":       demoSecretSlotID,
		"by sentinel": demoSecretReference,
	} {
		t.Run(name, func(t *testing.T) {
			mockClient := &applicationDemoSecretMock{saved: savedDemoConfig}
			var setOutput, getOutput string
			var setError, getError error
			printed := captureStdout(t, func() {
				setOutput, setError = runApplicationCommand(t, mockClient,
					"demo", "config", "set", testApplicationID, "--secret-env", "API_TOKEN="+reference)
				getOutput, getError = runApplicationCommand(t, mockClient, "demo", "config", "get", testApplicationID)
			})
			if setError != nil || getError != nil {
				t.Fatalf("set error = %v, get error = %v", setError, getError)
			}
			if len(mockClient.written) != 1 {
				t.Fatalf("wrote %d configurations, want 1", len(mockClient.written))
			}
			entry := demoEnvironmentEntryFields(t, mockClient.written[0], "API_TOKEN")
			if entry["secret"] != true || entry["value"] != demoSecretReference {
				t.Errorf("API_TOKEN = %v, want secret true and the reference %s", entry, demoSecretReference)
			}
			if kept := demoEnvironmentEntryFields(t, mockClient.written[0], "MODE"); kept["secret"] != false || kept["value"] != "demo" {
				t.Errorf("MODE = %v, want the saved plain entry kept as it was", kept)
			}
			everything := string(mockClient.written[0]) + setOutput + getOutput + printed
			if strings.Contains(everything, demoSecretValue) {
				t.Errorf("the secret's value was sent or printed:\n%s", everything)
			}
			if !strings.Contains(getOutput+printed, demoSecretReference) {
				t.Errorf("demo config get does not show the reference:\n%s%s", getOutput, printed)
			}
		})
	}
}

// A reference replaces a plain value of the same name. A plain --env of a name
// that holds a reference replaces the value, and the entry stays a secret one.
func TestApplicationDemoConfigSetSecretEnvReplacesAPlainEntryOfTheSameName(t *testing.T) {
	mockClient := &applicationDemoSecretMock{saved: savedDemoConfig}
	if _, executeError := runApplicationCommand(t, mockClient,
		"demo", "config", "set", testApplicationID, "--secret-env", "MODE="+demoSecretName); executeError != nil {
		t.Fatalf("demo config set error = %v", executeError)
	}
	if entry := demoEnvironmentEntryFields(t, mockClient.written[0], "MODE"); entry["secret"] != true || entry["value"] != demoSecretReference {
		t.Errorf("MODE = %v, want the reference", entry)
	}
	if _, executeError := runApplicationCommand(t, mockClient,
		"demo", "config", "set", testApplicationID, "--env", "MODE=review"); executeError != nil {
		t.Fatalf("demo config set error = %v", executeError)
	}
	if entry := demoEnvironmentEntryFields(t, mockClient.written[1], "MODE"); entry["secret"] != true || entry["value"] != "review" {
		t.Errorf("MODE = %v, want the new value in an entry that stays secret", entry)
	}
}

func TestApplicationDemoConfigSetSecretEnvRefusalsSendNothingAndRepeatNoValue(t *testing.T) {
	const typedValue = "token-typed-where-the-name-belongs"
	for name, testCase := range map[string]struct {
		arguments []string
		exitCode  int
		want      string
	}{
		"a secret that does not exist":   {[]string{"--secret-env", "API_TOKEN=" + typedValue}, exitNotFound, "--secret-env API_TOKEN: no secret with the given name or id"},
		"no secret named":                {[]string{"--secret-env", "API_TOKEN="}, exitUsage, "--secret-env entry 1 must be NAME=<secret name or id>"},
		"no equals sign":                 {[]string{"--secret-env", typedValue}, exitUsage, "--secret-env entry 1 must be NAME=<secret name or id>"},
		"the same name twice":            {[]string{"--secret-env", "API_TOKEN=" + demoSecretName, "--secret-env", "API_TOKEN=" + typedValue}, exitUsage, "--secret-env sets API_TOKEN more than once"},
		"a name --env sets as well":      {[]string{"--secret-env", "API_TOKEN=" + demoSecretName, "--env", "API_TOKEN=" + typedValue}, exitUsage, "API_TOKEN is set both by --secret-env and by --env or --env-file"},
		"a name --env-file sets as well": {[]string{"--secret-env", "API_TOKEN=" + demoSecretName, "--env-file", "-"}, exitUsage, "API_TOKEN is set both by --secret-env and by --env or --env-file"},
	} {
		t.Run(name, func(t *testing.T) {
			mockClient := &applicationDemoSecretMock{saved: savedDemoConfig}
			var output string
			var executeError error
			printed := captureStdout(t, func() {
				output, executeError = runApplicationCommandWithInput(t, mockClient, "API_TOKEN="+typedValue+"\n",
					append([]string{"demo", "config", "set", testApplicationID}, testCase.arguments...)...)
			})
			if executeError == nil || exitCodeFor(executeError) != testCase.exitCode {
				t.Fatalf("error = %v (exit %d), want exit %d", executeError, exitCodeFor(executeError), testCase.exitCode)
			}
			if !strings.Contains(executeError.Error(), testCase.want) {
				t.Errorf("error = %v, want it to say %q", executeError, testCase.want)
			}
			everything := executeError.Error() + output + printed
			if strings.Contains(everything, typedValue) || strings.Contains(everything, demoSecretValue) {
				t.Errorf("the refusal repeats a value:\n%s", everything)
			}
			if len(mockClient.written) != 0 {
				t.Errorf("wrote %d configurations, want none", len(mockClient.written))
			}
		})
	}
}
