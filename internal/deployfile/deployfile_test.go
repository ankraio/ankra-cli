package deployfile

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testCommit = "0123456789abcdef0123456789abcdef01234567"

const testDeployFile = `apiVersion: ankra.io/v1
kind: Deploy
metadata:
  name: orbit
  description: A small app.
spec:
  url: https://orbit.example
  inputs:
    - {name: REGION, label: Region, default: eu}
    - {name: API_KEY, label: Model API key, secret: true, required: true}
  stack:
    variables: {REPLICAS: 2, DEBUG: false, API_KEY: plain}
    manifests:
      - {name: namespace-orbit, from_file: deploy/namespace.yaml}
      - {name: orbit, from_file: deploy/orbit.yaml, parents: [{name: namespace-orbit, kind: manifest}]}
`

func TestParseReadsTheFormatStrictly(t *testing.T) {
	file, parseError := Parse([]byte(testDeployFile))
	if parseError != nil {
		t.Fatal(parseError)
	}
	variables := file.StackVariables()
	if variables["REPLICAS"] != "2" || variables["DEBUG"] != "false" {
		t.Fatalf("variables %v", variables)
	}
	if _, isKept := variables["API_KEY"]; isKept {
		t.Fatal("a secret input kept its plain variable")
	}

	replace := func(old string, updated string) string {
		if strings.Count(testDeployFile, old) == 0 {
			t.Fatalf("%q is not in the file", old)
		}
		return strings.Replace(testDeployFile, old, updated, 1)
	}
	for name, content := range map[string]string{
		"not a mapping":           "just text",
		"unknown key":             replace("  url:", "  addons: []\n  url:"),
		"key named twice":         replace("kind: Deploy", "kind: Deploy\nkind: Deploy"),
		"another version":         replace("ankra.io/v1", "ankra.io/v2"),
		"another kind":            replace("kind: Deploy", "kind: Stack"),
		"second document":         testDeployFile + "---\nkind: Deploy\n",
		"stack name":              replace("name: orbit", "name: Orbit"),
		"path out of the tree":    replace("deploy/namespace.yaml", "../namespace.yaml"),
		"absolute path":           replace("deploy/namespace.yaml", "/etc/passwd"),
		"unknown parent":          replace("{name: namespace-orbit, kind: manifest}", "{name: other, kind: manifest}"),
		"input twice":             replace("name: REGION", "name: API_KEY"),
		"input name":              replace("name: REGION", "name: region"),
		"input without a label":   replace("label: Region, ", ""),
		"generated plain input":   replace("default: eu", "generate: true"),
		"generated with default":  replace("required: true", "generate: true, default: x"),
		"variable that is a list": replace("REPLICAS: 2", "REPLICAS: [2]"),
		"variable without value":  replace("REPLICAS: 2", "REPLICAS: null"),
		"manifest twice":          replace("name: namespace-orbit, from", "name: orbit, from"),
		"no stack or profile":     testDeployFile[:strings.Index(testDeployFile, "  stack:")],
		"both":                    testDeployFile + "  profile: {organisation: northstar, id: 0b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e, version: 4}\n",
	} {
		if _, refused := Parse([]byte(content)); refused == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestParseReadsAProfileReference(t *testing.T) {
	head := "apiVersion: ankra.io/v1\nkind: Deploy\nmetadata: {name: orbit}\nspec:\n"
	file, parseError := Parse([]byte(head + "  profile: {organisation: northstar, id: 0b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e, version: 4}\n"))
	if parseError != nil || file.Spec.Profile.Version != 4 {
		t.Fatalf("%v %+v", parseError, file)
	}
	for _, body := range []string{"  profile: {organisation: northstar, id: nope, version: 4}\n", "  profile: {organisation: northstar, id: 0b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e}\n",
		"  inputs: [{name: A, label: a}]\n  profile: {organisation: northstar, id: 0b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e, version: 4}\n"} {
		if _, refused := Parse([]byte(head + body)); refused == nil {
			t.Errorf("accepted %s", body)
		}
	}
}

func TestWithSecretReferences(t *testing.T) {
	text := WithSecretReferences("a: ${{ ankra.API_KEY }}\nb: ${{ankra.EMPTY}}\nc: ${{ ankra.REGION }}", map[string]string{"API_KEY": "${SECRET_SLOT:1}", "EMPTY": ""})
	if text != "a: ${SECRET_SLOT:1}\nb: \nc: ${{ ankra.REGION }}" {
		t.Fatalf("answered %q", text)
	}
}

func TestParseRepository(t *testing.T) {
	for _, value := range []string{"northstar/orbit", "https://github.com/northstar/orbit", "github.com/northstar/orbit.git", "https://github.com/northstar/orbit/"} {
		repository, parseError := ParseRepository(value)
		if parseError != nil || repository.String() != "northstar/orbit" {
			t.Errorf("%s: %v %v", value, repository, parseError)
		}
	}
	for _, value := range []string{"", "orbit", "northstar/", "northstar/..", "northstar/orbit/tree/main", "https://gitlab.com/northstar/orbit", "north star/orbit"} {
		if _, refused := ParseRepository(value); refused == nil {
			t.Errorf("accepted %q", value)
		}
	}
}

type githubAnswer struct {
	status int
	body   string
	header map[string]string
}

func newTestReader(t *testing.T, answers map[string]githubAnswer) *Reader {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "" {
			t.Error("a token was sent to GitHub")
		}
		answer, isKnown := answers[request.URL.Path]
		if !isKnown {
			answer.status = http.StatusNotFound
		}
		for name, value := range answer.header {
			writer.Header().Set(name, value)
		}
		if answer.status != 0 {
			writer.WriteHeader(answer.status)
		}
		_, _ = writer.Write([]byte(answer.body))
	}))
	t.Cleanup(server.Close)
	reader := NewReader()
	reader.APIURL, reader.RawURL = server.URL+"/api", server.URL+"/raw"
	return reader
}

func testAnswers() map[string]githubAnswer {
	raw := "/raw/northstar/orbit/" + testCommit + "/"
	return map[string]githubAnswer{
		"/api/repos/northstar/orbit":                   {body: `{"default_branch":"main"}`},
		"/api/repos/northstar/orbit/commits/main":      {body: testCommit},
		"/api/repos/northstar/orbit/commits/release/1": {body: testCommit},
		raw + ".ankra/deploy.yaml":                     {body: testDeployFile},
		raw + "deploy/namespace.yaml":                  {body: "kind: Namespace"},
		raw + "deploy/orbit.yaml":                      {body: "kind: Deployment"},
	}
}

func TestReadAnswersTheFileAndItsManifestsAtOneCommit(t *testing.T) {
	repository := Repository{Owner: "northstar", Name: "orbit"}
	for _, ref := range []string{"", "release/1"} {
		fetched, readError := newTestReader(t, testAnswers()).Read(context.Background(), repository, ref)
		if readError != nil {
			t.Fatal(readError)
		}
		if fetched.Commit != testCommit || fetched.File.Spec.Stack.Manifests[1].Text != "kind: Deployment" {
			t.Fatalf("read %+v", fetched)
		}
	}
}

func TestReadRefusals(t *testing.T) {
	raw := "/raw/northstar/orbit/" + testCommit + "/"
	for name, testCase := range map[string]struct {
		path   string
		answer githubAnswer
		ref    string
		wanted error
		says   string
	}{
		"missing repository": {path: "/api/repos/northstar/orbit", answer: githubAnswer{status: 404}, wanted: ErrRepositoryNotFound},
		"private repository": {path: "/api/repos/northstar/orbit", answer: githubAnswer{body: `{"default_branch":"main","private":true}`}, wanted: ErrRepositoryNotFound},
		"moved repository":   {path: "/api/repos/northstar/orbit", answer: githubAnswer{status: 301, header: map[string]string{"Location": "https://example.com/"}}, wanted: ErrRepositoryNotFound},
		"unknown ref":        {ref: "gone", wanted: ErrRefNotFound},
		"ref that climbs":    {ref: "../../user", wanted: ErrRefNotFound},
		"rate limited":       {path: "/api/repos/northstar/orbit", answer: githubAnswer{status: 403, header: map[string]string{"X-RateLimit-Remaining": "0"}}, wanted: ErrRateLimited},
		"no deploy file":     {path: raw + ".ankra/deploy.yaml", answer: githubAnswer{status: 404}, wanted: ErrNoDeployFile},
		"GitHub is down":     {path: raw + ".ankra/deploy.yaml", answer: githubAnswer{status: 500}, says: "status 500"},
		"missing manifest":   {path: raw + "deploy/orbit.yaml", answer: githubAnswer{status: 404}, says: "deploy/orbit.yaml, which is not in the repository"},
		"empty manifest":     {path: raw + "deploy/orbit.yaml", answer: githubAnswer{body: " \n"}, says: "is empty"},
		"binary manifest":    {path: raw + "deploy/orbit.yaml", answer: githubAnswer{body: "\xff\xfe"}, says: "is not text"},
		"large manifest":     {path: raw + "deploy/orbit.yaml", answer: githubAnswer{body: strings.Repeat("a", FileByteLimit+1)}, says: "larger than 256 KiB"},
		"unreadable commit":  {path: "/api/repos/northstar/orbit/commits/main", answer: githubAnswer{body: "<html>"}, says: "commit could not be read"},
	} {
		t.Run(name, func(t *testing.T) {
			answers := testAnswers()
			if testCase.path != "" {
				answers[testCase.path] = testCase.answer
			}
			_, readError := newTestReader(t, answers).Read(context.Background(), Repository{Owner: "northstar", Name: "orbit"}, testCase.ref)
			if readError == nil || (testCase.wanted != nil && !errors.Is(readError, testCase.wanted)) || !strings.Contains(readError.Error(), testCase.says) {
				t.Fatalf("answered %v", readError)
			}
		})
	}
}
