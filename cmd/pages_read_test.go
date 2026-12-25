package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ankra/internal/client"
	"ankra/internal/pages/pagestest"
)

// readPlatform answers the platform's page read for the address it is
// given, and records every address asked for and every bearer it saw.
type readPlatform struct {
	mutex     sync.Mutex
	addresses []string
	answer    func(writer http.ResponseWriter, address string)
}

func newReadPlatform(t *testing.T, answer func(writer http.ResponseWriter, address string)) (*readPlatform, string) {
	t.Helper()
	platform := &readPlatform{answer: answer}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/v1/org/pages/read" || request.Method != http.MethodGet ||
			request.Header.Get("Authorization") != "Bearer "+pagestest.Token {
			http.NotFound(writer, request)
			return
		}
		address := request.URL.Query().Get("url")
		platform.mutex.Lock()
		platform.addresses = append(platform.addresses, address)
		platform.mutex.Unlock()
		platform.answer(writer, address)
	}))
	t.Cleanup(server.Close)
	return platform, server.URL
}

// readEdge is a Pages edge that records every Authorization header it was
// sent, so a test can prove the Ankra token never reaches it.
type readEdge struct {
	mutex          sync.Mutex
	authorizations []string
	server         *httptest.Server
}

func newReadEdge(t *testing.T, serve func(writer http.ResponseWriter, request *http.Request)) *readEdge {
	t.Helper()
	edge := &readEdge{}
	edge.server = httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		edge.mutex.Lock()
		edge.authorizations = append(edge.authorizations, request.Header.Get("Authorization"))
		edge.mutex.Unlock()
		serve(writer, request)
	}))
	t.Cleanup(edge.server.Close)
	previous := pagesEdgeHTTPClient
	pagesEdgeHTTPClient = edge.server.Client()
	t.Cleanup(func() { pagesEdgeHTTPClient = previous })
	return edge
}

func (edge *readEdge) requests() int {
	edge.mutex.Lock()
	defer edge.mutex.Unlock()
	return len(edge.authorizations)
}

func (edge *readEdge) sawToken() bool {
	edge.mutex.Lock()
	defer edge.mutex.Unlock()
	for _, authorization := range edge.authorizations {
		if strings.Contains(authorization, pagestest.Token) {
			return true
		}
	}
	return false
}

// runPagesRead runs 'ankra pages read <args>' with the real API client
// against the platform at platformURL.
func runPagesRead(t *testing.T, platformURL string, stdin string, args ...string) (string, string, error) {
	t.Helper()
	setMockClient(t, client.New(pagestest.Token, platformURL))
	resetPagesFlags(t)
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(stderr)
	rootCmd.SetIn(strings.NewReader(stdin))
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetIn(nil)
	})
	rootCmd.SetArgs(append([]string{"pages", "read"}, args...))
	runError := rootCmd.Execute()
	return stdout.String(), stderr.String(), runError
}

func answerPage(writer http.ResponseWriter, status string, content string) {
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.Header().Set("X-Ankra-Pages-URL", "https://docs.ankra.page/guide/")
	writer.Header().Set("X-Ankra-Pages-Site", "docs")
	writer.Header().Set("X-Ankra-Pages-File", "guide/index.html")
	writer.Header().Set("X-Ankra-Pages-Status", status)
	writer.Header().Set("X-Ankra-Pages-Audience", "organisation")
	_, _ = writer.Write([]byte(content))
}

func answerRefusal(writer http.ResponseWriter, status int, code string, message string) {
	writer.Header().Set("Content-Type", "application/problem+json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(map[string]any{"status": status, "detail": code, "reason": code, "code": code,
		"message": message})
}

func TestPagesReadWritesThePageThePlatformAnswers(t *testing.T) {
	platform, platformURL := newReadPlatform(t, func(writer http.ResponseWriter, _ string) {
		answerPage(writer, "200", "<h1>The guide</h1>")
	})
	stdout, stderr, runError := runPagesRead(t, platformURL, "", "docs.ankra.page/guide")
	if runError != nil {
		t.Fatalf("read: %v\n%s", runError, stderr)
	}
	if stdout != "<h1>The guide</h1>" || stderr != "" {
		t.Errorf("stdout %q, stderr %q", stdout, stderr)
	}
	if len(platform.addresses) != 1 || platform.addresses[0] != "https://docs.ankra.page/guide" {
		t.Errorf("the platform was asked for %v", platform.addresses)
	}

	target := filepath.Join(t.TempDir(), "guide.html")
	stdout, stderr, runError = runPagesRead(t, platformURL, "", "https://docs.ankra.page/guide", "--file", target)
	if runError != nil {
		t.Fatalf("read to a file: %v\n%s", runError, stderr)
	}
	written, readError := os.ReadFile(target)
	if readError != nil || string(written) != "<h1>The guide</h1>" || stdout != "" ||
		!strings.Contains(stderr, "guide/index.html of https://docs.ankra.page/guide/") {
		t.Errorf("file %q (%v), stdout %q, stderr %q", written, readError, stdout, stderr)
	}
	if info, statError := os.Stat(target); statError != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the page is not written for its reader only: %v %v", info, statError)
	}
}

// The site's own 404 page is written, and the read exits 3, so a script
// cannot take it for the page it asked for.
func TestPagesReadExitsNotFoundOnTheSitesOwn404Page(t *testing.T) {
	_, platformURL := newReadPlatform(t, func(writer http.ResponseWriter, _ string) {
		answerPage(writer, "404", "lost")
	})
	stdout, _, runError := runPagesRead(t, platformURL, "", "https://docs.ankra.page/missing")
	if stdout != "lost" || exitCodeFor(runError) != exitNotFound {
		t.Errorf("stdout %q, error %v (exit %d)", stdout, runError, exitCodeFor(runError))
	}
}

// A password site is read from the edge with its password as HTTP basic
// authentication, and the Ankra token never goes to the edge.
func TestPagesReadReadsAPasswordSiteFromTheEdgeWithItsPassword(t *testing.T) {
	edge := newReadEdge(t, func(writer http.ResponseWriter, request *http.Request) {
		if user, password, hasAuth := request.BasicAuth(); !hasAuth || user != "ankra" || password != "open sesame" {
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = writer.Write([]byte("launch day"))
	})
	_, platformURL := newReadPlatform(t, func(writer http.ResponseWriter, _ string) {
		answerRefusal(writer, http.StatusForbidden, client.PagesCodePagePasswordProtected,
			"This site asks for its password, which this read does not take.")
	})
	pageURL := edge.server.URL + "/"
	stdout, stderr, runError := runPagesRead(t, platformURL, "open sesame\n", pageURL, "--password-stdin")
	if runError != nil || stdout != "launch day" {
		t.Fatalf("stdout %q, stderr %q, error %v", stdout, stderr, runError)
	}
	_, _, runError = runPagesRead(t, platformURL, "wrong\n", pageURL, "--password-stdin")
	if exitCodeFor(runError) != exitForbidden {
		t.Errorf("a wrong password answered %v (exit %d)", runError, exitCodeFor(runError))
	}
	_, _, runError = runPagesRead(t, platformURL, "", pageURL)
	if exitCodeFor(runError) != exitUsage {
		t.Errorf("no password and no terminal answered %v (exit %d)", runError, exitCodeFor(runError))
	}
	sent := edge.requests()
	plainURL := "http://" + strings.TrimPrefix(pageURL, "https://")
	_, _, runError = runPagesRead(t, platformURL, "open sesame\n", plainURL, "--password-stdin")
	if exitCodeFor(runError) != exitUsage || edge.requests() != sent {
		t.Errorf("a password for a plain http address answered %v (exit %d), edge requests %d -> %d", runError,
			exitCodeFor(runError), sent, edge.requests())
	}
	if edge.sawToken() {
		t.Error("the Ankra token was sent to the Pages edge")
	}
}

// An address that names no site the command can see is read as anyone on
// the internet reads it: a public page opens, and anything else is not
// found, with the way to read it in its own organisation.
func TestPagesReadReadsAnotherOrganisationsPublicPageAnonymously(t *testing.T) {
	edge := newReadEdge(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/gone" {
			writer.WriteHeader(http.StatusNotFound)
			_, _ = writer.Write([]byte("gone"))
			return
		}
		if request.URL.Path == "/private" {
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = writer.Write([]byte("public news"))
	})
	_, platformURL := newReadPlatform(t, func(writer http.ResponseWriter, _ string) {
		answerRefusal(writer, http.StatusNotFound, client.PagesCodeSiteNotFound, "Site not found.")
	})
	stdout, stderr, runError := runPagesRead(t, platformURL, "", edge.server.URL+"/news")
	if runError != nil || stdout != "public news" || !strings.Contains(stderr, "read as anyone on the internet") {
		t.Errorf("stdout %q, stderr %q, error %v", stdout, stderr, runError)
	}
	stdout, stderr, runError = runPagesRead(t, platformURL, "", edge.server.URL+"/gone")
	if exitCodeFor(runError) != exitNotFound || stdout != "gone" || strings.Contains(stderr, "read as anyone") {
		t.Errorf("another organisation's 404 page answered %q, %q, %v (exit %d): it is not a public page",
			stdout, stderr, runError, exitCodeFor(runError))
	}
	stdout, _, runError = runPagesRead(t, platformURL, "", edge.server.URL+"/private")
	if exitCodeFor(runError) != exitNotFound || stdout != "" || !strings.Contains(runError.Error(), "--org") {
		t.Errorf("a private page of another organisation answered %q, %v (exit %d)", stdout, runError,
			exitCodeFor(runError))
	}
	if edge.sawToken() {
		t.Error("the Ankra token was sent to the Pages edge")
	}
}

func TestPagesReadMapsThePlatformsRefusalsToExitCodes(t *testing.T) {
	withFastClientRetries(t)
	for code, want := range map[string]struct {
		status   int
		exitCode int
	}{
		client.PagesCodePageAccessRefused:      {http.StatusForbidden, exitForbidden},
		client.PagesCodePageNetworksRestricted: {http.StatusForbidden, exitForbidden},
		client.PagesCodePageNotFound:           {http.StatusNotFound, exitNotFound},
		client.PagesCodePageAddressInvalid:     {http.StatusBadRequest, exitUsage},
		client.PagesCodeAliasNotFound:          {http.StatusNotFound, exitNotFound},
		client.PagesCodePageRedirectsElsewhere: {http.StatusConflict, exitError},
		client.PagesCodePageAccessUndecided:    {http.StatusServiceUnavailable, exitError},
	} {
		_, platformURL := newReadPlatform(t, func(writer http.ResponseWriter, _ string) {
			answerRefusal(writer, want.status, code, "refused: "+code)
		})
		stdout, _, runError := runPagesRead(t, platformURL, "", "https://docs.ankra.page/")
		if stdout != "" || exitCodeFor(runError) != want.exitCode {
			t.Errorf("%s: stdout %q, error %v (exit %d), want exit %d", code, stdout, runError,
				exitCodeFor(runError), want.exitCode)
		}
	}
}
