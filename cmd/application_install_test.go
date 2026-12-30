package cmd

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ankra/internal/deployfile"
)

const (
	installTestCommit   = "0123456789abcdef0123456789abcdef01234567"
	installTestDraft    = "2b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	installTestProfile  = "0b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	installTestSecret   = "placeholder-value"
	installTestImported = "/api/v1/org/clusters/imported/" + testClusterID
	installTestImport   = "POST /api/v1/org/applications/imports/deploy-file"
	installTestStage    = "POST /api/v1/clusters/" + testClusterID + "/stacks/drafts"
	installTestManifest = `apiVersion: apps/v1
kind: Deployment
metadata: {name: orbit, namespace: northstar}
spec:
  template:
    spec:
      containers:
        - image: ghcr.io/northstar/orbit:1.2
          env:
            - {name: KEY, value: "${{ ankra.API_KEY }}"}
            - {name: SESSION, value: "${{ ankra.SESSION_KEY }}"}
            - {name: REGION, value: "${{ ankra.REGION }}"}
`
	installTestStack = `apiVersion: ankra.io/v1
kind: Deploy
metadata: {name: orbit, description: A small app.}
spec:
  url: https://orbit.example
  inputs:
    - {name: REGION, label: Region, default: eu}
    - {name: API_KEY, label: Model API key, secret: true, required: true}
    - {name: SESSION_KEY, label: Session key, secret: true, required: true, generate: true}
  stack:
    manifests: [{name: orbit, from_file: orbit.yaml}]
`
	installTestProfileFile = `apiVersion: ankra.io/v1
kind: Deploy
metadata: {name: orbit}
spec:
  profile: {organisation: northstar, id: ` + installTestProfile + `, version: 4}
`
)

func useInstallRepository(t *testing.T, deployFile string) {
	t.Helper()
	useInstallManifest(t, deployFile, installTestManifest)
}

func useInstallManifest(t *testing.T, deployFile string, manifest string) {
	t.Helper()
	answers := map[string]string{"/repos/northstar/orbit": `{"default_branch":"main"}`, "/repos/northstar/orbit/commits/main": installTestCommit,
		"/northstar/orbit/" + installTestCommit + "/.ankra/deploy.yaml": deployFile,
		"/northstar/orbit/" + installTestCommit + "/orbit.yaml":         manifest}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		answer, isKnown := answers[request.URL.Path]
		if !isKnown || answer == "" {
			writer.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = writer.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)
	previous := newDeployFileReader
	newDeployFileReader = func() *deployfile.Reader {
		reader := deployfile.NewReader()
		reader.APIURL, reader.RawURL = server.URL, server.URL
		return reader
	}
	t.Cleanup(func() { newDeployFileReader = previous })
}

func newInstallServer(t *testing.T) *clusterParityServer {
	t.Helper()
	draft := `{"name":"orbit","draft_id":"` + installTestDraft + `","is_draft_only":true,"manifests":[{"name":"orbit","state":"draft"}]}`
	return newClusterParityServer(t, map[string]string{
		"GET " + installTestImported + "/stacks":                            `{"stacks":[{"name":"shop"}],"pagination":{"total_pages":1}}`,
		"POST /api/v1/org/secret-slots":                                     `{"slot_id":"slot-1","sentinel":"${SECRET_SLOT:slot-1}"}`,
		installTestStage:                                                    `{"stacks":[{"stack_name":"orbit","draft_id":"` + installTestDraft + `"}]}`,
		"GET " + installTestImported + "/drafts/stacks/" + installTestDraft: `{"stack":` + draft + `}`,
		"POST " + installTestImported + "/stacks":                           `{"stack_name":"orbit","operation_id":"operation-1","job_count":1}`,
		installTestImport:                                                   `{"application_id":"application-1","application_name":"orbit","outcome":"created"}`,
	})
}

func runInstall(t *testing.T, input string, isTerminal bool, arguments ...string) (string, string, error) {
	t.Helper()
	previous := promptIsInteractive
	promptIsInteractive = func(io.Reader) bool { return isTerminal }
	t.Cleanup(func() { promptIsInteractive = previous })
	command := newApplicationInstallCommand()
	command.SilenceErrors, command.SilenceUsage = true, true
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	command.SetOut(stdout)
	command.SetErr(stderr)
	command.SetIn(strings.NewReader(input))
	command.SetArgs(append([]string{"northstar/orbit"}, arguments...))
	runError := command.Execute()
	return stdout.String(), stderr.String(), runError
}

func installWrites(server *clusterParityServer) map[string][]map[string]any {
	writes := map[string][]map[string]any{}
	for _, request := range server.seen() {
		if request.method != http.MethodGet {
			key := request.method + " " + request.path
			writes[key] = append(writes[key], request.body)
		}
	}
	return writes
}

func TestApplicationInstallDeploysTheDeclaredStackAndRecordsIt(t *testing.T) {
	useInstallRepository(t, installTestStack)
	server := newInstallServer(t)
	t.Setenv("ORBIT_API_KEY", installTestSecret)
	stdout, stderr, runError := runInstall(t, "y\n", true, "--input", "REGION=us", "--secret-env", "API_KEY=ORBIT_API_KEY")
	if runError != nil {
		t.Fatalf("%v\n%s", runError, stderr)
	}
	for _, wanted := range []string{"Deploying stack orbit", "operation-1", "Application: orbit (application-1)"} {
		if !strings.Contains(stdout, wanted) {
			t.Fatalf("missing %q in:\n%s", wanted, stdout)
		}
	}
	for _, wanted := range []string{installTestCommit, "Deployment northstar/orbit, image ghcr.io/northstar/orbit:1.2", "REGION: us", "API_KEY: stored as a new organisation secret", "SESSION_KEY: generated"} {
		if !strings.Contains(stderr, wanted) {
			t.Fatalf("missing %q in:\n%s", wanted, stderr)
		}
	}
	if strings.Contains(stdout+stderr, installTestSecret) {
		t.Fatal("a secret was printed")
	}
	writes := installWrites(server)
	slots := writes["POST /api/v1/org/secret-slots"]
	if len(slots) != 2 || slots[0]["value"] != installTestSecret || slots[1]["generate"] == nil || slots[1]["value"] != nil {
		t.Fatalf("stored %v", slots)
	}
	staged, _ := json.Marshal(writes[installTestStage][0])
	if strings.Contains(string(staged), installTestSecret) || !strings.Contains(string(staged), `"variables":{"REGION":"us"}`) {
		t.Fatalf("staged %s", staged)
	}
	stack := writes[installTestStage][0]["spec"].(map[string]any)["stacks"].([]any)[0].(map[string]any)
	manifest, _ := base64.StdEncoding.DecodeString(stack["manifests"].([]any)[0].(map[string]any)["manifest_base64"].(string))
	if string(manifest) != strings.NewReplacer("${{ ankra.API_KEY }}", "${SECRET_SLOT:slot-1}", "${{ ankra.SESSION_KEY }}", "${SECRET_SLOT:slot-1}").Replace(installTestManifest) {
		t.Fatalf("manifest %s", manifest)
	}
	recorded, _ := json.Marshal(writes[installTestImport][0])
	if string(recorded) != `{"cluster_id":"`+testClusterID+`","commit_sha":"`+installTestCommit+`","deploy_file":{"description":"A small app.","name":"orbit","url_template":"https://orbit.example"},"repository":{"host":"github.com","name":"orbit","owner":"northstar"},"stack_name":"orbit"}` {
		t.Fatalf("recorded %s", recorded)
	}
}

func TestApplicationInstallRefusesBeforeItWrites(t *testing.T) {
	t.Setenv("ORBIT_API_KEY", installTestSecret)
	for name, testCase := range map[string]struct {
		arguments []string
		exit      int
		says      string
	}{
		"missing secret":          {nil, exitUsage, "API_KEY"},
		"secret as plain input":   {[]string{"--input", "API_KEY=x"}, exitUsage, "never with --input"},
		"plain input as a secret": {[]string{"--secret-env", "REGION=ORBIT_API_KEY"}, exitUsage, "is not a secret"},
		"unknown input":           {[]string{"--input", "OTHER=x"}, exitUsage, "asks for no input OTHER"},
		"input given twice":       {[]string{"--input", "REGION=x", "--secret-env", "REGION=ORBIT_API_KEY"}, exitUsage, "more than once"},
		"unset environment":       {[]string{"--secret-env", "API_KEY=ORBIT_NOT_SET"}, exitUsage, "ORBIT_NOT_SET"},
		"stack name":              {[]string{"--secret-env", "API_KEY=ORBIT_API_KEY", "--stack-name", "Orbit"}, exitUsage, "--stack-name"},
		"taken name":              {[]string{"--secret-env", "API_KEY=ORBIT_API_KEY", "--stack-name", "shop"}, exitBlocked, "already has a stack shop"},
		"no confirmation":         {[]string{"--secret-env", "API_KEY=ORBIT_API_KEY"}, exitUsage, "--yes"},
		"unknown ref":             {[]string{"--ref", "gone"}, exitNotFound, "no such branch"},
	} {
		t.Run(name, func(t *testing.T) {
			useInstallRepository(t, installTestStack)
			server := newInstallServer(t)
			_, _, runError := runInstall(t, "", false, testCase.arguments...)
			if exitCodeFor(runError) != testCase.exit || !strings.Contains(runError.Error(), testCase.says) {
				t.Fatalf("exit %d: %v", exitCodeFor(runError), runError)
			}
			if writes := installWrites(server); len(writes) != 0 {
				t.Fatalf("wrote %v", writes)
			}
		})
	}
	t.Run("declined", func(t *testing.T) {
		useInstallRepository(t, installTestStack)
		server := newInstallServer(t)
		_, _, runError := runInstall(t, "n\n", true, "--secret-env", "API_KEY=ORBIT_API_KEY")
		if exitCodeFor(runError) != exitCancelled || len(installWrites(server)) != 0 {
			t.Fatalf("%v %v", runError, installWrites(server))
		}
	})
	t.Run("not a repository", func(t *testing.T) {
		command := newApplicationInstallCommand()
		command.SilenceErrors, command.SilenceUsage = true, true
		command.SetArgs([]string{"orbit"})
		if runError := command.Execute(); exitCodeFor(runError) != exitUsage {
			t.Fatal(runError)
		}
	})
}

func TestApplicationInstallSaysWhatHappenedWhenAStepFails(t *testing.T) {
	t.Setenv("ORBIT_API_KEY", installTestSecret)
	run := func(t *testing.T, change func(server *clusterParityServer)) (string, string, map[string][]map[string]any, error) {
		useInstallRepository(t, installTestStack)
		server := newInstallServer(t)
		change(server)
		stdout, stderr, runError := runInstall(t, "", false, "--secret-env", "API_KEY=ORBIT_API_KEY", "--yes", "-o", "json")
		return stdout, stderr, installWrites(server), runError
	}
	t.Run("a failed import keeps the deployed stack", func(t *testing.T) {
		stdout, stderr, _, runError := run(t, func(server *clusterParityServer) {
			server.statuses[installTestImport] = http.StatusForbidden
			server.responses[installTestImport] = `{"detail":"permission_denied","permission":"applications.write"}`
		})
		var install deployFileInstall
		if runError != nil || json.Unmarshal([]byte(stdout), &install) != nil || install.StackName != "orbit" || install.ApplicationError == "" || string(install.Application) != "null" {
			t.Fatalf("%v %s", runError, stdout)
		}
		if !strings.Contains(stderr, "The stack is deployed, but it was not added to Applications") {
			t.Fatalf("said %s", stderr)
		}
	})
	for code, isDeferred := range map[string]string{"GIT_PUSH_DEFERRED": "true", "GIT_PUSH_FAILED": "false"} {
		t.Run("a saved stack whose commit did not go through is a deploy, "+code, func(t *testing.T) {
			stdout, stderr, writes, runError := run(t, func(server *clusterParityServer) {
				server.statuses["POST "+installTestImported+"/stacks"] = http.StatusUnprocessableEntity
				server.responses["POST "+installTestImported+"/stacks"] = `{"detail":"Saved; the push did not go through.","error_code":"` + code + `","operation_id":"operation-9"}`
			})
			if runError != nil || !strings.Contains(stdout, `"git_push_deferred": `+isDeferred) || !strings.Contains(stdout, `"operation_id": "operation-9"`) || len(writes[installTestImport]) != 1 {
				t.Fatalf("%v %s", runError, stdout)
			}
			if !strings.Contains(stdout, "Saved; the push did not go through.") || !strings.Contains(stderr, "Warning: Saved; the push did not go through.") {
				t.Fatalf("the warning is missing in:\n%s\n%s", stdout, stderr)
			}
		})
	}
	t.Run("the platform's warnings are shown", func(t *testing.T) {
		stdout, stderr, _, runError := run(t, func(server *clusterParityServer) {
			server.responses["POST "+installTestImported+"/stacks"] = `{"stack_name":"orbit","warnings":[{"kind":"manifest","name":"orbit","key":"x","message":"over your quota"}]}`
		})
		if runError != nil || !strings.Contains(stdout, "over your quota") || !strings.Contains(stderr, "over your quota") || !strings.Contains(stdout, `"git_push_deferred": false`) {
			t.Fatalf("%v\n%s\n%s", runError, stdout, stderr)
		}
	})
	for name, failed := range map[string]string{"staging": installTestStage, "deploying": "POST " + installTestImported + "/stacks"} {
		t.Run("a failure while "+name+" names the stored secrets", func(t *testing.T) {
			_, _, _, runError := run(t, func(server *clusterParityServer) {
				server.statuses[failed] = http.StatusForbidden
				server.responses[failed] = `{"detail":"permission_denied","permission":"stacks.write"}`
			})
			if exitCodeFor(runError) != exitForbidden || !strings.Contains(runError.Error(), "ankra secrets list") || !strings.Contains(runError.Error(), "orbit API_KEY 0123456, orbit SESSION_KEY 0123456") {
				t.Fatalf("exit %d: %v", exitCodeFor(runError), runError)
			}
		})
	}
	t.Run("a refused deploy is not recorded", func(t *testing.T) {
		_, _, writes, runError := run(t, func(server *clusterParityServer) {
			server.responses["POST "+installTestImported+"/stacks"] = `{"stack_name":"orbit","errors":[{"name":"orbit","kind":"manifest","errors":[{"message":"no such namespace"}]}]}`
		})
		if runError == nil || !strings.Contains(runError.Error(), "no such namespace") || !strings.Contains(runError.Error(), "show-draft orbit") || len(writes[installTestImport]) != 0 {
			t.Fatalf("%v %v", runError, writes)
		}
	})
	for name, unanswered := range map[string]struct {
		route string
		says  []string
	}{
		"a secret":  {"POST /api/v1/org/secret-slots", []string{"may or may not have been done", "ankra secrets list", "Nothing was deployed"}},
		"the draft": {installTestStage, []string{"may or may not have been done", "show-draft orbit", "Nothing was deployed"}},
		"the stack": {"POST " + installTestImported + "/stacks", []string{"may or may not have been done", "ankra cluster stacks list", "ankra secrets list"}},
	} {
		t.Run(name+" without a readable answer is not a failure", func(t *testing.T) {
			for _, status := range []int{http.StatusOK, http.StatusBadGateway} {
				_, _, writes, runError := run(t, func(server *clusterParityServer) {
					server.responses[unanswered.route], server.statuses[unanswered.route] = "", status
				})
				if exitCodeFor(runError) != exitError || len(writes[installTestImport]) != 0 {
					t.Fatalf("exit %d: %v", exitCodeFor(runError), runError)
				}
				requirePagesText(t, runError.Error(), unanswered.says...)
			}
		})
	}
	t.Run("an import without a readable answer may have been made", func(t *testing.T) {
		stdout, stderr, _, runError := run(t, func(server *clusterParityServer) { server.responses[installTestImport] = "" })
		if runError != nil || strings.Contains(stderr, "was not added") {
			t.Fatalf("%v %s", runError, stderr)
		}
		requirePagesText(t, stdout, "may or may not have been done")
		requirePagesText(t, stderr, "The stack is deployed.", "ankra application list")
	})
	t.Run("a refused secret deploys nothing", func(t *testing.T) {
		_, _, writes, runError := run(t, func(server *clusterParityServer) {
			server.statuses["POST /api/v1/org/secret-slots"] = http.StatusForbidden
			server.responses["POST /api/v1/org/secret-slots"] = `{"detail":"permission_denied","permission":"variables.write"}`
		})
		if runError == nil || !strings.Contains(runError.Error(), "Nothing was deployed") || len(writes[installTestStage]) != 0 {
			t.Fatalf("%v %v", runError, writes)
		}
		_, _, _, runError = run(t, func(server *clusterParityServer) {
			server.statuses["POST /api/v1/org/secret-slots"] = http.StatusConflict
			server.responses["POST /api/v1/org/secret-slots"] = `{"detail":"The label is taken."}`
		})
		if runError == nil || !strings.Contains(runError.Error(), "The label is taken.") || strings.Contains(runError.Error(), "may or may not") {
			t.Fatalf("a refusal is a known outcome: %v", runError)
		}
	})
}

func TestApplicationInstallDeploysAProfile(t *testing.T) {
	profilePath, deployPath := "GET /api/v1/org/stack-profiles/"+installTestProfile, "POST "+installTestImported+"/stacks/from-profile"
	profile := `{"profile":{"id":"` + installTestProfile + `","name":"Orbit","organisation_id":"other","publisher_slug":"northstar","visibility":"public"},"versions":[{"version":4}],
		"current_version_detail":{"version":4,"parameters":[{"name":"size","type":"string","required":true,"default":"small"},{"name":"token","type":"secret","required":true}]}}`
	t.Setenv("ORBIT_API_KEY", installTestSecret)
	deployed := `{"draft_id":"d","stack_name":"orbit","deployed":true,"operation_id":"operation-2"}`
	var stdout, stderr string
	run := func(t *testing.T, document string) (*clusterParityServer, error) {
		useInstallRepository(t, installTestProfileFile)
		server := newInstallServer(t)
		server.responses[profilePath] = document
		server.responses[deployPath] = deployed
		var runError error
		stdout, stderr, runError = runInstall(t, "", false, "--secret-env", "token=ORBIT_API_KEY", "--yes", "-o", "json")
		return server, runError
	}
	server, runError := run(t, profile)
	if runError != nil {
		t.Fatal(runError)
	}
	sent, _ := json.Marshal(installWrites(server)[deployPath][0])
	if string(sent) != `{"deploy":true,"new_stack_name":"orbit","parameters":[{"explicit":true,"name":"token","value":"${SECRET_SLOT:slot-1}"}],"profile_id":"`+installTestProfile+`","version":4}` {
		t.Fatalf("sent %s", sent)
	}
	if len(installWrites(server)[installTestImport]) != 1 {
		t.Fatal("the install was not recorded")
	}
	if !strings.Contains(stdout, `"git_push_deferred": false`) || !strings.Contains(stderr, "ankra stack-profiles contents "+installTestProfile+" 4") {
		t.Fatalf("%s\n%s", stdout, stderr)
	}
	deployed = `{"draft_id":"d","stack_name":"orbit","deployed":true,"operation_id":"operation-2","warnings":["The stack was saved, but the push to Git failed."]}`
	if _, warnedError := run(t, profile); warnedError != nil || !strings.Contains(stdout, `"git_push_deferred": null`) ||
		!strings.Contains(stdout, "the push to Git failed") || !strings.Contains(stderr, "Warning: The stack was saved, but the push to Git failed.") {
		t.Fatalf("%v\n%s\n%s", warnedError, stdout, stderr)
	}
	deployed = ""
	unansweredServer, unanswered := run(t, profile)
	if exitCodeFor(unanswered) != exitError || len(installWrites(unansweredServer)[installTestImport]) != 0 {
		t.Fatalf("exit %d: %v", exitCodeFor(unanswered), unanswered)
	}
	requirePagesText(t, unanswered.Error(), "may or may not have been done", "ankra cluster stacks list")
	for name, document := range map[string]string{
		"another publisher": strings.Replace(profile, `"northstar"`, `"impostor"`, 1),
		"not public":        strings.Replace(profile, `"public"`, `"private"`, 1),
		"withdrawn":         strings.Replace(profile, `{"version":4}],`, `{"version":4,"deprecation":{"reason":"CVE"}}],`, 1),
		"not published":     strings.Replace(profile, `"versions":[{"version":4}]`, `"versions":[{"version":3}]`, 1),
	} {
		refusedServer, refused := run(t, document)
		if refused == nil || len(installWrites(refusedServer)) != 0 {
			t.Errorf("%s: %v", name, refused)
		}
	}
}

func TestApplicationInstallShowsWhatReachesPastTheStack(t *testing.T) {
	t.Setenv("ORBIT_API_KEY", installTestSecret)
	useInstallManifest(t, installTestStack, installTestManifest+`---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata: {name: "orbit\e[2J"}
roleRef: {kind: ClusterRole, name: cluster-admin}
---
apiVersion: cert-manager.io/v1
kind: Certificate
metadata: {name: orbit, namespace: northstar}
spec: {dnsNames: ["${{ ankra.cluster_domain }}"]}
`)
	server := newInstallServer(t)
	_, stderr, runError := runInstall(t, "n\n", true, "--secret-env", "API_KEY=ORBIT_API_KEY")
	if exitCodeFor(runError) != exitCancelled || len(installWrites(server)) != 0 {
		t.Fatal(runError)
	}
	for _, wanted := range []string{
		"apply to the WHOLE CLUSTER, not only to this stack:\n    ClusterRoleBinding orbit\\x1b[2J, which gives ClusterRole cluster-admin (permissions in every namespace)\n",
		"may apply to the whole cluster:\n    Certificate northstar/orbit\n"} {
		if !strings.Contains(stderr, wanted) {
			t.Fatalf("missing %q in:\n%s", wanted, stderr)
		}
	}
	if strings.Contains(stderr, "\x1b") {
		t.Fatal("a control character reached the terminal")
	}
}

func TestApplicationInstallRefusesWhatItCannotReadOrTheFileDoesNotDeclare(t *testing.T) {
	t.Setenv("ORBIT_API_KEY", installTestSecret)
	for manifest, says := range map[string]string{
		installTestManifest + "---\nkind: [":              "nothing was deployed",
		installTestManifest + "# ${{ankra.team_token}}\n": "variables it does not declare: team_token. The repository's author has to declare",
	} {
		useInstallManifest(t, installTestStack, manifest)
		server := newInstallServer(t)
		_, _, runError := runInstall(t, "", false, "--secret-env", "API_KEY=ORBIT_API_KEY", "--yes")
		if exitCodeFor(runError) != exitBlocked || !strings.Contains(runError.Error(), says) || len(installWrites(server)) != 0 {
			t.Fatalf("%v %v", runError, installWrites(server))
		}
	}
	useInstallRepository(t, installTestStack)
	server := newInstallServer(t)
	_, _, runError := runInstall(t, "", false, "--secret-env", "API_KEY=ORBIT_API_KEY", "--yes", "--input", "REGION=${{ ankra.team_token }}")
	if exitCodeFor(runError) != exitBlocked || len(installWrites(server)) != 0 {
		t.Fatalf("an input's value: %v %v", runError, installWrites(server))
	}
}

func TestApplicationInstallShowsThePlanBeforeItAsksForASecret(t *testing.T) {
	useInstallRepository(t, strings.Replace(installTestStack, "label: Model API key", `label: "Model\e[2J key"`, 1))
	server := newInstallServer(t)
	previousPrompt := maskedSecretPrompt
	t.Cleanup(func() { maskedSecretPrompt = previousPrompt })
	command := newApplicationInstallCommand()
	command.SilenceErrors, command.SilenceUsage = true, true
	previousInteractive := promptIsInteractive
	promptIsInteractive = func(io.Reader) bool { return true }
	t.Cleanup(func() { promptIsInteractive = previousInteractive })
	stderr, asked := new(bytes.Buffer), []string{}
	maskedSecretPrompt = func(label string) (string, error) {
		asked = append(asked, label)
		if shown := stderr.String(); !strings.Contains(shown, installTestCommit) || !strings.Contains(shown, "Deployment northstar/orbit") || !strings.Contains(shown, "API_KEY: you are asked for it next") {
			t.Fatalf("asked for a secret after showing only:\n%s", shown)
		}
		return installTestSecret, nil
	}
	command.SetOut(io.Discard)
	command.SetErr(stderr)
	command.SetIn(strings.NewReader("y\n"))
	command.SetArgs([]string{"northstar/orbit"})
	if runError := command.Execute(); runError != nil {
		t.Fatal(runError)
	}
	if len(asked) != 1 || asked[0] != `Model\x1b[2J key` {
		t.Fatalf("asked %q", asked)
	}
	if slots := installWrites(server)["POST /api/v1/org/secret-slots"]; len(slots) != 2 || slots[0]["value"] != installTestSecret {
		t.Fatalf("stored %v", slots)
	}
}
