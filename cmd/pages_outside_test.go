package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	pagesOutsideTestID   = "0b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	pagesOutsideTestAPI  = "/api/v1/org/pages/outside"
	pagesOutsideTestSite = "/api/v1/org/pages/sites/handbook"
)

func runPagesOutside(t *testing.T, input string, isTerminal bool, arguments ...string) (string, string, error) {
	t.Helper()
	previous := promptIsInteractive
	promptIsInteractive = func(io.Reader) bool { return isTerminal }
	t.Cleanup(func() { promptIsInteractive = previous })
	root := &cobra.Command{Use: "pages", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(newPagesOutsideCommand(), newPagesHistoryCommand(), newPagesAsksCommand(), newPagesGrantsCommand(), newPagesEndSessionsCommand())
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetIn(strings.NewReader(input))
	root.SetArgs(arguments)
	runError := root.Execute()
	return stdout.String(), stderr.String(), runError
}

func requirePagesText(t *testing.T, text string, wanted ...string) {
	t.Helper()
	for _, part := range wanted {
		if !strings.Contains(text, part) {
			t.Fatalf("missing %q in:\n%s", part, text)
		}
	}
}

func requirePagesExit(t *testing.T, runError error, wanted int) {
	t.Helper()
	if runError == nil || exitCodeFor(runError) != wanted {
		t.Fatalf("exit %d: %v, want %d", exitCodeFor(runError), runError, wanted)
	}
}

func pagesWrites(server *clusterParityServer) []clusterParityRequest {
	writes := []clusterParityRequest{}
	for _, request := range server.seen() {
		if request.method != http.MethodGet {
			writes = append(writes, request)
		}
	}
	return writes
}

func TestPagesOutsideListsWhatIsOpenAndWhy(t *testing.T) {
	server := newClusterParityServer(t, map[string]string{"GET " + pagesOutsideTestAPI: `{"summary":{"sites":9},"sites":[
		{"name":"handbook","reasons":["public","guests"],"guests":3,"domains":0,"outside_since":"2026-12-01T10:00:00Z","outside_since_by":{"kind":"user","name":"Ada","has_left":true},"open_until":null,"owner":null},
		{"name":"broken","reasons":["undecided"],"guests":0,"domains":0}],
		"canvases":[{"title":"Plan\u001b[2J","url":"https://canvas.example/1","expires_at":"2027-01-01T00:00:00Z"}],"next_cursor":"next-page"}`})
	stdout, _, runError := runPagesOutside(t, "", false, "outside", "list", "--limit", "2", "--cursor", "here")
	if runError != nil {
		t.Fatal(runError)
	}
	requirePagesText(t, stdout, "handbook", "public, 3 guests", "Ada (left)", "may be open", "https://canvas.example/1", "--cursor next-page")
	if strings.Contains(stdout, "\x1b[2J") {
		t.Fatal("a title reached the terminal with its control characters")
	}
	if query := server.seen()[0].query; query != "cursor=here&limit=2" {
		t.Fatalf("query %q", query)
	}

	server.responses["GET "+pagesOutsideTestAPI] = `{"summary":{"sites":4},"sites":[],"canvases":[],"next_cursor":null}`
	stdout, _, _ = runPagesOutside(t, "", false, "outside", "list")
	requirePagesText(t, stdout, "Nothing listed here is open outside")
	server.responses["GET "+pagesOutsideTestAPI] = `{"summary":{"sites":4},"sites":[],"canvases":[],"next_cursor":"more"}`
	stdout, _, _ = runPagesOutside(t, "", false, "outside", "list")
	if strings.Contains(stdout, "Nothing") || !strings.Contains(stdout, "--cursor more") {
		t.Fatalf("an empty page with a next one read as the end: %s", stdout)
	}
	server.statuses["GET "+pagesOutsideTestAPI] = http.StatusForbidden
	server.responses["GET "+pagesOutsideTestAPI] = `{"detail":{"code":"pages_outside_organisation_only","message":"Only for the whole organisation."}}`
	_, _, runError = runPagesOutside(t, "", false, "outside", "list")
	requirePagesExit(t, runError, exitForbidden)
	server.statuses["GET "+pagesOutsideTestAPI] = http.StatusUnauthorized
	_, _, runError = runPagesOutside(t, "", false, "outside", "list")
	requirePagesExit(t, runError, exitAuth)
}

func TestPagesOutsideGuests(t *testing.T) {
	server := newClusterParityServer(t, map[string]string{"GET " + pagesOutsideTestAPI + "/guests": `{"guests":[
		{"site":"handbook","grant_id":"grant-1","kind":"guest","email":"ada@example.com","name":"Ada","added_by":{"kind":"user","name":"Bo"},"is_last_opened_hidden":true},
		{"site":"handbook","grant_id":"grant-2","kind":"domain","domain":"example.com"}],"next_cursor":null}`})
	stdout, _, runError := runPagesOutside(t, "", false, "outside", "guests")
	if runError != nil {
		t.Fatal(runError)
	}
	requirePagesText(t, stdout, "Ada <ada@example.com>", "everyone at example.com", "not shown to you", "grant-2")
	server.responses["GET "+pagesOutsideTestAPI+"/guests"] = `{"guests":[],"next_cursor":null}`
	stdout, _, _ = runPagesOutside(t, "", false, "outside", "guests")
	requirePagesText(t, stdout, "No site is shared")
	server.responses["GET "+pagesOutsideTestAPI+"/guests"] = `{"guests":[],"next_cursor":"more"}`
	stdout, _, _ = runPagesOutside(t, "", false, "outside", "guests")
	if strings.Contains(stdout, "No site is shared") || !strings.Contains(stdout, "--cursor more") {
		t.Fatalf("an empty page with a next one read as the end: %s", stdout)
	}
}

func TestPagesOutsideCloseNeedsATargetAndAnswersForIt(t *testing.T) {
	path := "POST " + pagesOutsideTestAPI + "/close"
	answer := `{"dry_run":true,"closed":[{"site":"handbook","audit_id":"` + pagesOutsideTestID + `","previous_mode":"public","guests":2,"domains":1,"sessions_ended":4}],"closed_canvases":[],"not_closed":["gone"],"next_cursor":null}`
	allClosed := strings.Replace(answer, `["gone"]`, `[]`, 1)

	t.Run("neither or both is refused before anything is sent", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{path: answer})
		for _, arguments := range [][]string{{"outside", "close"}, {"outside", "close", "handbook", "--all"}, {"outside", "close", " "}, {"outside", "close", "--yes"}} {
			_, _, runError := runPagesOutside(t, "", false, arguments...)
			requirePagesExit(t, runError, exitUsage)
		}
		if len(server.seen()) != 0 {
			t.Fatalf("sent %+v", server.seen())
		}
	})
	t.Run("a named site that is not closed fails the command", func(t *testing.T) {
		nothing := `{"dry_run":false,"closed":[],"closed_canvases":[],"not_closed":["handbok"],"next_cursor":null}`
		for name, testCase := range map[string]struct {
			answer    string
			arguments []string
			prints    string
		}{
			"nothing was open":     {nothing, []string{"handbok", "--yes"}, "Nothing to close"},
			"as a document":        {nothing, []string{"handbok", "--yes", "-o", "json"}, `"handbok"`},
			"another was closed":   {answer, []string{"handbook", "gone", "--yes"}, pagesOutsideTestID},
			"a dry run says it so": {answer, []string{"handbook", "gone", "--dry-run"}, "handbook"},
		} {
			newClusterParityServer(t, map[string]string{path: testCase.answer})
			stdout, _, runError := runPagesOutside(t, "", false, append([]string{"outside", "close"}, testCase.arguments...)...)
			requirePagesExit(t, runError, exitNotFound)
			if !strings.Contains(stdout, testCase.prints) {
				t.Fatalf("%s: missing %q in:\n%s", name, testCase.prints, stdout)
			}
		}
	})
	t.Run("a site closed on another part of the list was closed", func(t *testing.T) {
		pages := map[string]string{
			"":     `{"dry_run":true,"closed":[{"site":"handbook"}],"closed_canvases":[],"not_closed":["roadmap","gone"],"next_cursor":"next"}`,
			"next": `{"dry_run":true,"closed":[{"site":"roadmap"}],"closed_canvases":[],"not_closed":["handbook","gone"],"next_cursor":null}`,
		}
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			var body struct {
				Cursor string `json:"cursor"`
			}
			_ = json.NewDecoder(request.Body).Decode(&body)
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(pages[body.Cursor]))
		}))
		t.Cleanup(server.Close)
		setMockClient(t, client.New("test-token", server.URL))
		_, _, runError := runPagesOutside(t, "", false, "outside", "close", "handbook", "roadmap", "gone", "--dry-run")
		requirePagesExit(t, runError, exitNotFound)
		if message := runError.Error(); !strings.HasSuffix(message, "not closed: gone") {
			t.Fatal(message)
		}
	})
	t.Run("previews, asks and closes only on yes", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{path: answer})
		_, stderr, runError := runPagesOutside(t, "n\n", true, "outside", "close", "handbook", "gone")
		requirePagesExit(t, runError, exitCancelled)
		requirePagesText(t, stderr, "Would close 1 sites", "handbook", "gone")
		_, _, runError = runPagesOutside(t, "", false, "outside", "close", "handbook")
		requirePagesExit(t, runError, exitUsage)
		for _, request := range server.seen() {
			if request.body["dry_run"] != true {
				t.Fatalf("closed without a yes: %+v", request.body)
			}
		}
		server.responses[path] = allClosed
		stdout, _, runError := runPagesOutside(t, "y\n", true, "outside", "close", "handbook")
		if runError != nil {
			t.Fatal(runError)
		}
		requirePagesText(t, stdout, "handbook", pagesOutsideTestID)
		requests := server.seen()
		last := requests[len(requests)-1].body
		if last["dry_run"] != false || last["all"] != nil || len(last["sites"].([]any)) != 1 {
			t.Fatalf("closed with %+v", last)
		}
	})
	t.Run("dry run stops after the preview", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{path: allClosed})
		if _, _, runError := runPagesOutside(t, "", false, "outside", "close", "--all", "--dry-run"); runError != nil {
			t.Fatal(runError)
		}
		requests := server.seen()
		if len(requests) != 1 || requests[0].body["all"] != true || requests[0].body["sites"] != nil || requests[0].body["dry_run"] != true {
			t.Fatalf("sent %+v", requests)
		}
	})
	t.Run("nothing open asks nothing", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{path: `{"dry_run":true,"closed":[],"closed_canvases":[],"not_closed":[],"next_cursor":null}`})
		stdout, _, runError := runPagesOutside(t, "", false, "outside", "close", "--all")
		if runError != nil || len(server.seen()) != 1 {
			t.Fatalf("%v %+v", runError, server.seen())
		}
		requirePagesText(t, stdout, "Nothing to close")
	})
	t.Run("a place answered twice stops", func(t *testing.T) {
		newClusterParityServer(t, map[string]string{path: strings.Replace(answer, `"next_cursor":null`, `"next_cursor":"same"`, 1)})
		_, _, runError := runPagesOutside(t, "", false, "outside", "close", "--all", "--yes")
		if runError == nil || !strings.Contains(runError.Error(), "twice") {
			t.Fatalf("answered %v", runError)
		}
	})
}

func TestPagesOutsideReopenAndRecord(t *testing.T) {
	path := "POST " + pagesOutsideTestSite + "/reopen"
	server := newClusterParityServer(t, map[string]string{path: `{"access":{"mode":"public"},"guests_restored":2,"guests_skipped":1}`,
		"GET " + pagesOutsideTestAPI + "/record.csv": "site,who\nhandbook,ada@example.com\n"})
	history := "GET " + pagesOutsideTestSite + "/history"
	for details, wanted := range map[string]string{
		`{"previous_mode":"public","subjects":[]}`:                   "becomes PUBLIC again",
		`{"previous_mode":"password"}`:                               "anyone who has its password",
		`{"previous_mode":"named","subjects":[{"kind":"guest"},{}]}`: "to its guests only, and to nobody else outside your organisation. The 2 guests",
		`{"previous_mode":""}`:                                       "is not known",
	} {
		server.responses[history] = `{"items":[{"id":"another","details":{}},{"id":"` + pagesOutsideTestID + `","details":` + details + `}],"next_cursor":null}`
		_, stderr, runError := runPagesOutside(t, "n\n", true, "outside", "reopen", "handbook", pagesOutsideTestID)
		requirePagesExit(t, runError, exitCancelled)
		requirePagesText(t, stderr, wanted)
		_, _, runError = runPagesOutside(t, "", false, "outside", "reopen", "handbook", pagesOutsideTestID)
		requirePagesExit(t, runError, exitUsage)
		requirePagesText(t, runError.Error(), wanted)
	}
	server.responses[history] = `{"items":[],"next_cursor":null}`
	_, _, runError := runPagesOutside(t, "", false, "outside", "reopen", "handbook", pagesOutsideTestID)
	requirePagesExit(t, runError, exitNotFound)
	if writes := pagesWrites(server); len(writes) != 0 {
		t.Fatalf("reopened without a yes: %+v", writes)
	}
	stdout, _, runError := runPagesOutside(t, "", false, "outside", "reopen", "handbook", pagesOutsideTestID, "--yes")
	if runError != nil || len(pagesWrites(server)) != 1 || pagesWrites(server)[0].body["audit_id"] != pagesOutsideTestID {
		t.Fatalf("%v %+v", runError, server.seen())
	}
	requirePagesText(t, stdout, "Access: public, 2 guests", "1 were not")
	server.statuses[path] = http.StatusConflict
	server.responses[path] = `{"detail":{"code":"pages_closure_settled","message":"It was reopened already."}}`
	_, _, runError = runPagesOutside(t, "", false, "outside", "reopen", "handbook", pagesOutsideTestID, "--yes")
	requirePagesExit(t, runError, exitBlocked)

	_, _, runError = runPagesOutside(t, "", false, "outside", "record", "--from", "2026-10-01")
	requirePagesExit(t, runError, exitUsage)
	stdout, _, runError = runPagesOutside(t, "", false, "outside", "record", "--from", "2026-10-01", "--to", "2026-12-31")
	if runError != nil || stdout != "site,who\nhandbook,ada@example.com\n" {
		t.Fatalf("%v %q", runError, stdout)
	}
	server.statuses["GET "+pagesOutsideTestAPI+"/record.csv"] = http.StatusForbidden
	server.responses["GET "+pagesOutsideTestAPI+"/record.csv"] = `{"detail":{"code":"pages_access_record_forbidden","message":"Needs audit.read."}}`
	_, _, runError = runPagesOutside(t, "", false, "outside", "record", "--from", "2026-10-01", "--to", "2026-12-31")
	requirePagesExit(t, runError, exitForbidden)
}

func TestPagesHistory(t *testing.T) {
	path := "GET " + pagesOutsideTestSite + "/history"
	server := newClusterParityServer(t, map[string]string{path: `{"items":[{"id":"` + pagesOutsideTestID + `","action":"pages.closed_outside","at":"2026-12-01T10:00:00Z","actor":{"kind":"user","name":"Ada"},"details":{}}],"next_cursor":"older"}`})
	stdout, _, runError := runPagesOutside(t, "", false, "history", "handbook")
	if runError != nil {
		t.Fatal(runError)
	}
	requirePagesText(t, stdout, "Ada", "--cursor older")
	server.responses[path] = `{"items":[],"next_cursor":null}`
	stdout, _, _ = runPagesOutside(t, "", false, "history", "handbook")
	requirePagesText(t, stdout, "Nothing recorded yet")
	server.responses[path] = `{"items":[],"next_cursor":"older"}`
	stdout, _, _ = runPagesOutside(t, "", false, "history", "handbook")
	if strings.Contains(stdout, "Nothing") || !strings.Contains(stdout, "--cursor older") {
		t.Fatalf("an empty page with a next one read as the end: %s", stdout)
	}
	_, _, runError = runPagesOutside(t, "", false, "outside", "reopen", "handbook", pagesOutsideTestID)
	if runError == nil || exitCodeFor(runError) == exitNotFound || !strings.Contains(runError.Error(), "was not looked at") {
		t.Fatalf("a History read in part said there is no such closing: %v", runError)
	}
}

const pagesOutsideTestSharing = `{"grants":[{"id":"` + pagesOutsideTestID + `","kind":"guest","email":"ada@example.com"},{"id":"1b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e","kind":"role","role":"viewer"}],
	"asks":[{"id":"ask-1","kind":"access","email":"eve@example.com","name":"Ada Admin","note":"let me in\u001b[2J","created_at":"2026-12-01T10:00:00Z","let_in_until":"2027-01-01T00:00:00Z"},
	{"id":"ask-2","kind":"more_time","email":"bo@example.com","created_at":"2026-12-02T10:00:00Z"}]}`

func TestPagesAsks(t *testing.T) {
	sharing, letIn, turnDown := "GET "+pagesOutsideTestSite+"/sharing", "POST "+pagesOutsideTestSite+"/asks/ask-1/let-in", "POST "+pagesOutsideTestSite+"/asks/turn-down"
	server := newClusterParityServer(t, map[string]string{sharing: pagesOutsideTestSharing,
		letIn:    `{"grant":{"id":"grant-9","kind":"guest","email":"eve@example.com"},"email":{"outcome":"queued","message":"The email is on its way."}}`,
		turnDown: `{"items":[{"ask_id":"ask-1","result":"turned_down"},{"ask_id":"ask-2","result":"already_answered"}]}`})
	stdout, _, runError := runPagesOutside(t, "", false, "asks", "list", "handbook")
	if runError != nil {
		t.Fatal(runError)
	}
	requirePagesText(t, stdout, `eve@example.com (says they are "Ada Admin")`, "more time", "ask-2")
	if strings.Contains(stdout, "\x1b[2J") {
		t.Fatal("a note reached the terminal with its control characters")
	}

	_, stderr, runError := runPagesOutside(t, "n\n", true, "asks", "let-in", "handbook", "ask-1")
	requirePagesExit(t, runError, exitCancelled)
	requirePagesText(t, stderr, "eve@example.com", "handbook")
	_, _, runError = runPagesOutside(t, "", false, "asks", "let-in", "handbook", "ask-9", "--yes")
	requirePagesExit(t, runError, exitNotFound)
	_, _, runError = runPagesOutside(t, "", false, "asks", "turn-down", "handbook", "--yes")
	requirePagesExit(t, runError, exitUsage)
	_, _, runError = runPagesOutside(t, "", false, "asks", "turn-down", "handbook", "--all")
	requirePagesExit(t, runError, exitUsage)
	if writes := pagesWrites(server); len(writes) != 0 {
		t.Fatalf("wrote %+v", writes)
	}

	stdout, _, runError = runPagesOutside(t, "", false, "asks", "let-in", "handbook", "ask-1", "--yes")
	if runError != nil {
		t.Fatal(runError)
	}
	requirePagesText(t, stdout, "Let in:", "The email is on its way.")
	stdout, _, runError = runPagesOutside(t, "", false, "asks", "turn-down", "handbook", "--all", "--no-email", "--yes")
	if runError != nil {
		t.Fatal(runError)
	}
	requirePagesText(t, stdout, "ask-1: turned down.", "ask-2: already answered.")
	writes := pagesWrites(server)
	if _, isSent := writes[0].body["ends_at"]; isSent {
		t.Fatalf("an end nobody gave was sent: %+v", writes[0].body)
	}
	if sent, _ := json.Marshal(writes[1].body); string(sent) != `{"ask_ids":["ask-1","ask-2"],"notify":false}` {
		t.Fatalf("turned down with %s", sent)
	}

	server.statuses[letIn] = http.StatusConflict
	server.responses[letIn] = `{"detail":{"code":"pages_ask_answered","message":"Someone answered already."}}`
	_, _, runError = runPagesOutside(t, "", false, "asks", "let-in", "handbook", "ask-1", "--yes")
	requirePagesExit(t, runError, exitBlocked)
	server.responses[sharing] = `{"grants":[],"asks":[]}`
	stdout, _, runError = runPagesOutside(t, "", false, "asks", "turn-down", "handbook", "--all")
	if runError != nil || !strings.Contains(stdout, "Nobody waits") {
		t.Fatalf("%v %s", runError, stdout)
	}
}

func TestPagesWritesWithoutAReadableAnswerAreNotFailures(t *testing.T) {
	grant, closePath := pagesOutsideTestSite+"/grants/"+pagesOutsideTestID, "POST "+pagesOutsideTestAPI+"/close"
	for _, testCase := range []struct {
		route     string
		arguments []string
		check     string
	}{
		{"POST " + pagesOutsideTestSite + "/reopen", []string{"outside", "reopen", "handbook", pagesOutsideTestID, "--yes"}, "ankra pages history handbook"},
		{"POST " + pagesOutsideTestSite + "/asks/ask-1/let-in", []string{"asks", "let-in", "handbook", "ask-1", "--yes"}, "ankra pages history handbook"},
		{"POST " + pagesOutsideTestSite + "/asks/turn-down", []string{"asks", "turn-down", "handbook", "ask-1", "--yes"}, "ankra pages history handbook"},
		{"PATCH " + grant, []string{"grants", "set-end", "handbook", pagesOutsideTestID, "--never", "--yes"}, "ankra pages history handbook"},
		{"POST " + grant + "/resend", []string{"grants", "resend", "handbook", pagesOutsideTestID}, "ankra pages history handbook"},
		{"POST " + grant + "/take-over", []string{"grants", "take-over", "handbook", pagesOutsideTestID}, "ankra pages history handbook"},
		{"POST " + pagesOutsideTestSite + "/sessions/end", []string{"end-sessions", "handbook", "--all", "--yes"}, "ankra pages history handbook"},
	} {
		server := newClusterParityServer(t, map[string]string{"GET " + pagesOutsideTestSite + "/sharing": pagesOutsideTestSharing,
			"GET /api/v1/org/pages/share-candidates": `{"members":[],"roles":[],"projects":[]}`})
		for _, answer := range []string{"", `{}`, `[]`, `{"detail":{"code":"pages_internal","message":"It broke."}}`} {
			server.responses[testCase.route] = answer
			if strings.Contains(answer, "detail") {
				server.statuses[testCase.route] = http.StatusInternalServerError
			}
			stdout, _, runError := runPagesOutside(t, "", false, testCase.arguments...)
			requirePagesExit(t, runError, exitError)
			requirePagesText(t, runError.Error(), "may or may not have been done", testCase.check)
			if stdout != "" {
				t.Fatalf("%v printed a result: %s", testCase.arguments, stdout)
			}
		}
	}

	for _, answer := range []string{"", `{}`} {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			var body struct {
				DryRun bool `json:"dry_run"`
			}
			_ = json.NewDecoder(request.Body).Decode(&body)
			if body.DryRun {
				_, _ = writer.Write([]byte(`{"dry_run":true,"closed":[{"site":"handbook"}],"closed_canvases":[],"not_closed":[],"next_cursor":null}`))
				return
			}
			_, _ = writer.Write([]byte(answer))
		}))
		t.Cleanup(server.Close)
		setMockClient(t, client.New("test-token", server.URL))
		stdout, _, runError := runPagesOutside(t, "", false, "outside", "close", "handbook", "--yes")
		requirePagesExit(t, runError, exitError)
		requirePagesText(t, runError.Error(), "may or may not have been done", "ankra pages outside list")
		if stdout != "" {
			t.Fatalf("close printed a result: %s", stdout)
		}
	}
	newClusterParityServer(t, map[string]string{closePath: `{}`})
	stdout, _, runError := runPagesOutside(t, "", false, "outside", "close", "--all", "--dry-run")
	if runError == nil || strings.Contains(stdout, "Nothing to close") || strings.Contains(runError.Error(), "may or may not") {
		t.Fatalf("a preview that could not be read: %v %s", runError, stdout)
	}
}

func TestPagesGrantsAndSessions(t *testing.T) {
	grant := pagesOutsideTestSite + "/grants/" + pagesOutsideTestID
	answered := `{"id":"` + pagesOutsideTestID + `","kind":"guest","email":"ada@example.com","owner":{"kind":"user","name":"Bo"}}`
	server := newClusterParityServer(t, map[string]string{"GET " + pagesOutsideTestSite + "/sharing": pagesOutsideTestSharing,
		"GET /api/v1/org/pages/share-candidates": `{"members":[],"roles":[],"projects":[]}`,
		"PATCH " + grant:                         answered, "POST " + grant + "/resend": `{"grant_id":"x","outcome":"queued","message":"On its way."}`,
		"POST " + grant + "/take-over": answered, "POST " + pagesOutsideTestSite + "/sessions/end": `{"ended":3}`})

	for _, arguments := range [][]string{{"grants", "set-end", "handbook", "guest:ada@example.com", "--yes"},
		{"grants", "set-end", "handbook", "guest:ada@example.com", "--never", "--until", "2099-01-01", "--yes"},
		{"grants", "set-end", "handbook", "guest:ada@example.com", "--never"},
		{"end-sessions", "handbook", "--yes"}, {"end-sessions", "handbook", "guest:ada@example.com", "--all", "--yes"},
		{"end-sessions", "handbook", "1b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e", "--yes"}, {"end-sessions", "handbook", "--all"}} {
		_, _, runError := runPagesOutside(t, "", false, arguments...)
		requirePagesExit(t, runError, exitUsage)
	}
	if writes := pagesWrites(server); len(writes) != 0 {
		t.Fatalf("wrote %+v", writes)
	}

	for _, testCase := range []struct {
		arguments []string
		body      string
		says      string
	}{
		{[]string{"grants", "set-end", "handbook", "guest:ada@example.com", "--never", "--yes"}, `{"ends_at":null}`, "ada@example.com"},
		{[]string{"grants", "set-end", "handbook", pagesOutsideTestID, "--until", "2099-01-01T00:00:00Z", "--yes"}, `{"ends_at":"2099-01-01T00:00:00Z"}`, "ada@example.com"},
		{[]string{"grants", "resend", "handbook", "guest:ada@example.com"}, `null`, "Email queued. On its way."},
		{[]string{"grants", "take-over", "handbook", "guest:ada@example.com"}, `null`, "Bo now answers"},
		{[]string{"end-sessions", "handbook", "guest:ada@example.com", "--yes"}, `{"grant_id":"` + pagesOutsideTestID + `"}`, "Ended 3 guest sessions."},
		{[]string{"end-sessions", "handbook", "--all", "--yes"}, `{}`, "Ended 3 guest sessions."},
	} {
		stdout, _, runError := runPagesOutside(t, "", false, testCase.arguments...)
		if runError != nil {
			t.Fatalf("%v: %v", testCase.arguments, runError)
		}
		requirePagesText(t, stdout, testCase.says)
		writes := pagesWrites(server)
		if sent, _ := json.Marshal(writes[len(writes)-1].body); string(sent) != testCase.body {
			t.Fatalf("%v sent %s, want %s", testCase.arguments, sent, testCase.body)
		}
	}
	server.statuses["POST "+grant+"/resend"] = http.StatusTooManyRequests
	server.responses["POST "+grant+"/resend"] = `{"detail":{"code":"pages_resend_too_soon","message":"Wait a minute."}}`
	_, _, runError := runPagesOutside(t, "", false, "grants", "resend", "handbook", "guest:ada@example.com")
	if runError == nil || !strings.Contains(runError.Error(), "Wait a minute.") {
		t.Fatalf("answered %v", runError)
	}
}
