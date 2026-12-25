package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ankra/internal/client"
	"ankra/internal/pages/pagestest"

	"github.com/spf13/pflag"
)

func resetPagesFlags(t *testing.T) {
	t.Helper()
	for _, flagged := range []interface{ Flags() *pflag.FlagSet }{
		pagesDeployCmd, pagesListCmd, pagesGetCmd, pagesDeploymentsCmd, pagesRollbackCmd, pagesPromoteCmd, pagesDeleteCmd,
		pagesGitConnectCmd, pagesGitShowCmd, pagesGitDisconnectCmd, pagesUsageCmd, pagesAccessCmd, pagesReadCmd,
		pagesDomainsListCmd, pagesDomainsAddCmd, pagesDomainsVerifyCmd, pagesDomainsRemoveCmd,
		pagesDomainsPrimaryCmd,
		pagesShareCmd, pagesUnshareCmd, pagesSharingCmd, pagesRulesCmd, pagesRulesSetCmd, pagesRulesUndoCmd,
		pagesReleaseCmd, pagesEraseCmd, pagesNetworksCmd, pagesHeadersCmd, pagesTrafficCmd,
		pagesLinksCmd,
	} {
		flagged.Flags().VisitAll(func(flag *pflag.Flag) {
			_ = flag.Value.Set(flag.DefValue)
			flag.Changed = false
		})
	}
}

// runPages runs 'ankra pages <args>' with the real API client against the
// fake, and answers what it printed on stdout and on stderr.
func runPages(t *testing.T, fake *pagestest.Server, stdin string, args ...string) (string, string, error) {
	t.Helper()
	setMockClient(t, client.New(pagestest.Token, fake.URL))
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
	rootCmd.SetArgs(append([]string{"pages"}, args...))
	runError := rootCmd.Execute()
	if violations := fake.Violations(); len(violations) > 0 {
		t.Errorf("protocol violations: %v", violations)
	}
	return stdout.String(), stderr.String(), runError
}

func lastLine(output string) string {
	lines := strings.Split(strings.TrimRight(output, "\n"), "\n")
	return lines[len(lines)-1]
}

func writePagesSite(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), name)
	for filePath, content := range files {
		target := filepath.Join(root, filepath.FromSlash(filePath))
		if mkdirError := os.MkdirAll(filepath.Dir(target), 0o755); mkdirError != nil {
			t.Fatal(mkdirError)
		}
		if writeError := os.WriteFile(target, []byte(content), 0o600); writeError != nil {
			t.Fatal(writeError)
		}
	}
	return root
}

func TestPagesDeployCreatesTheSiteAndPrintsItsAddressLast(t *testing.T) {
	fake := pagestest.New(t)
	root := writePagesSite(t, "Handbook", map[string]string{"index.html": "<h1>handbook</h1>", "a.css": "a{}", ".git/HEAD": "ref"})

	stdout, stderr, runError := runPages(t, fake, "", "deploy", root)
	if runError != nil {
		t.Fatalf("deploy: %v\n%s%s", runError, stdout, stderr)
	}
	if got := lastLine(stdout); got != "https://handbook."+pagestest.Domain {
		t.Errorf("last line = %q, want the production address\n%s", got, stdout)
	}
	if !strings.HasPrefix(stdout, "Deployed 2 files") || !strings.Contains(stdout, "to handbook as production") {
		t.Errorf("stdout = %q", stdout)
	}
	if !fake.HasSite("handbook") || !strings.Contains(stderr, "Created site handbook.") ||
		!strings.Contains(stderr, "Left out .git/.") {
		t.Errorf("site created %v; stderr = %q", fake.HasSite("handbook"), stderr)
	}
}

func TestPagesDeployOfASingleFileAddressesTheFile(t *testing.T) {
	fake := pagestest.New(t)
	source := filepath.Join(t.TempDir(), "Q3 deck.pdf")
	if writeError := os.WriteFile(source, []byte("%PDF-1.7"), 0o600); writeError != nil {
		t.Fatal(writeError)
	}

	stdout, stderr, runError := runPages(t, fake, "", "deploy", source, "--alias", "preview")
	if runError != nil {
		t.Fatalf("deploy: %v\n%s%s", runError, stdout, stderr)
	}
	if got := lastLine(stdout); got != "https://preview--q3-deck."+pagestest.Domain+"/Q3%20deck.pdf" {
		t.Errorf("last line = %q", got)
	}
}

func TestPagesDeployWithJSONOutputPrintsTheDeploymentDocument(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	root := writePagesSite(t, "site", map[string]string{"index.html": "<h1>docs</h1>"})

	stdout, stderr, runError := runPages(t, fake, "", "deploy", root, "--site", "docs", "-o", "json")
	if runError != nil {
		t.Fatalf("deploy: %v\n%s%s", runError, stdout, stderr)
	}
	var document map[string]any
	if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", decodeError, stdout)
	}
	if document["id"] != fake.AliasTarget("docs", "production") || document["status"] != client.PagesDeploymentReady ||
		document["url"] != "https://docs."+pagestest.Domain {
		t.Errorf("document = %v", document)
	}
}

func TestPagesDeployRefusesWhatItCannotDeployBeforeSendingAnything(t *testing.T) {
	component := filepath.Join(t.TempDir(), "App.tsx")
	if writeError := os.WriteFile(component, []byte("export default () => null"), 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	site := writePagesSite(t, "site", map[string]string{"index.html": "x"})
	notAZip := filepath.Join(t.TempDir(), "site.zip")
	if writeError := os.WriteFile(notAZip, []byte("not a zip"), 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	cases := map[string][]string{
		"a component that needs a build":   {"deploy", component},
		"a site name that is no DNS label": {"deploy", site, "--site", "My_Site"},
		"an alias that is no DNS label":    {"deploy", site, "--site", "docs", "--alias", "a--b"},
		"a path that does not exist":       {"deploy", filepath.Join(site, "missing"), "--site", "docs"},
		"a zip that is not one":            {"deploy", notAZip, "--site", "docs"},
	}
	for name, args := range cases {
		fake := pagestest.New(t)
		_, _, runError := runPages(t, fake, "", args...)
		if exitCodeFor(runError) != exitUsage {
			t.Errorf("%s: error = %v (exit %d), want a usage refusal", name, runError, exitCodeFor(runError))
		}
		if requests := fake.Requests(); len(requests) != 0 {
			t.Errorf("%s: sent %v", name, requests)
		}
	}
}

func TestPagesRollbackReturnsProductionToTheDeploymentItServedBefore(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	previous := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
	fake.PointAlias("docs", "production", previous)
	fake.AddDeployment("docs", "preview", client.PagesDeploymentReady)
	current := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
	fake.PointAlias("docs", "production", current)

	stdout, stderr, runError := runPages(t, fake, "", "rollback", "docs")
	if runError != nil {
		t.Fatalf("rollback: %v\n%s%s", runError, stdout, stderr)
	}
	if fake.AliasTarget("docs", "production") != previous {
		t.Errorf("production serves %s, want %s", fake.AliasTarget("docs", "production"), previous)
	}
	if lastLine(stdout) != "https://docs."+pagestest.Domain || !strings.Contains(stdout, "not "+current) {
		t.Errorf("stdout = %q", stdout)
	}
}

// TestPagesRollbackUndoesTheLastMoveExactly pins the rollback to production's
// recorded moves (ankra-pwj130.61): a second rollback undoes the first, and a
// rollback after --to returns to what production served before it, however
// old that deployment is.
func TestPagesRollbackUndoesTheLastMoveExactly(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	first := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
	fake.PointAlias("docs", "production", first)
	second := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
	fake.PointAlias("docs", "production", second)
	third := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
	fake.PointAlias("docs", "production", third)

	for _, step := range []struct {
		args []string
		want string
	}{
		{[]string{"rollback", "docs"}, second},
		{[]string{"rollback", "docs"}, third},
		{[]string{"rollback", "docs", "--to", first}, first},
		{[]string{"rollback", "docs"}, third},
	} {
		if _, stderr, runError := runPages(t, fake, "", step.args...); runError != nil {
			t.Fatalf("%v: %v\n%s", step.args, runError, stderr)
		}
		if served := fake.AliasTarget("docs", "production"); served != step.want {
			t.Fatalf("after %v production serves %s, want %s", step.args, served, step.want)
		}
	}
}

func TestPagesRollbackToADeploymentNoLongerReadySaysToNameOne(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	failed := fake.AddDeployment("docs", "production", client.PagesDeploymentUploading)
	fake.PointAlias("docs", "production", failed)
	current := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
	fake.PointAlias("docs", "production", current)

	_, _, runError := runPages(t, fake, "", "rollback", "docs")
	if runError == nil || !strings.Contains(runError.Error(), "no longer ready") || !strings.Contains(runError.Error(), "--to") ||
		fake.AliasTarget("docs", "production") != current {
		t.Fatalf("error = %v, production %s; want a refusal pointing at --to", runError, fake.AliasTarget("docs", "production"))
	}
}

func TestPagesRollbackToANamedDeployment(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	promoted := fake.AddDeployment("docs", "preview", client.PagesDeploymentReady)
	current := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
	fake.PointAlias("docs", "production", current)

	if _, stderr, runError := runPages(t, fake, "", "rollback", "docs", "--to", promoted); runError != nil {
		t.Fatalf("rollback: %v\n%s", runError, stderr)
	}
	if fake.AliasTarget("docs", "production") != promoted {
		t.Errorf("production serves %s, want %s", fake.AliasTarget("docs", "production"), promoted)
	}
}

func TestPagesRollbackWithNothingEarlierSaysToNameOne(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	only := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
	fake.PointAlias("docs", "production", only)

	_, _, runError := runPages(t, fake, "", "rollback", "docs")
	if runError == nil || !strings.Contains(runError.Error(), "--to") || fake.AliasTarget("docs", "production") != only {
		t.Fatalf("error = %v, production %s; want a refusal pointing at --to", runError, fake.AliasTarget("docs", "production"))
	}
}

func TestPagesPromotePutsTheAliasDeploymentLive(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	live := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
	candidate := fake.AddDeployment("docs", "preview", client.PagesDeploymentReady)
	fake.PointAlias("docs", "production", live)
	fake.PointAlias("docs", "preview", candidate)

	stdout, stderr, runError := runPages(t, fake, "", "promote", "docs", "--from", "preview")
	if runError != nil {
		t.Fatalf("promote: %v\n%s%s", runError, stdout, stderr)
	}
	if fake.AliasTarget("docs", "production") != candidate || fake.AliasTarget("docs", "preview") != candidate {
		t.Errorf("production %s, preview %s; want both on %s", fake.AliasTarget("docs", "production"),
			fake.AliasTarget("docs", "preview"), candidate)
	}
	if lastLine(stdout) != "https://docs."+pagestest.Domain {
		t.Errorf("stdout = %q", stdout)
	}

	_, _, missingError := runPages(t, fake, "", "promote", "docs", "--from", "staging")
	if exitCodeFor(missingError) != exitNotFound {
		t.Errorf("promoting an alias the site lacks: %v (exit %d), want not found", missingError, exitCodeFor(missingError))
	}
}

func TestPagesDeleteConfirmsFirst(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")

	_, _, declinedError := runPages(t, fake, "n\n", "delete", "docs")
	if exitCodeFor(declinedError) != exitCancelled || !fake.HasSite("docs") {
		t.Fatalf("declined: %v (exit %d), site kept %v", declinedError, exitCodeFor(declinedError), fake.HasSite("docs"))
	}
	stdout, _, runError := runPages(t, fake, "", "delete", "docs", "--yes")
	if runError != nil || fake.HasSite("docs") || !strings.Contains(stdout, `Site "docs" deleted.`) {
		t.Fatalf("delete --yes: %v, site kept %v, stdout %q", runError, fake.HasSite("docs"), stdout)
	}
}

func TestPagesNamesAMissingSiteWithTheNotFoundExitCode(t *testing.T) {
	fake := pagestest.New(t)
	_, _, runError := runPages(t, fake, "", "get", "nowhere")
	if exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "ankra pages list") {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestPagesListsSitesAndDeployments(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	live := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
	fake.PointAlias("docs", "production", live)

	stdout, _, runError := runPages(t, fake, "", "list")
	if runError != nil || !strings.Contains(stdout, "docs") || !strings.Contains(stdout, "live") {
		t.Fatalf("list: %v\n%s", runError, stdout)
	}
	stdout, _, runError = runPages(t, fake, "", "deployments", "docs")
	if runError != nil || !strings.Contains(stdout, live) || !strings.Contains(stdout, "production") {
		t.Fatalf("deployments: %v\n%s", runError, stdout)
	}
}

func TestPagesDeployIsDiscoverable(t *testing.T) {
	for _, path := range runnableCommandPaths(rootCmd) {
		if path == "ankra pages deploy" {
			return
		}
	}
	t.Fatal("pages deploy should be discoverable")
}

// TestPagesRollbackRefusalsSayWhatToDo pins the rollback refusals the fake
// cannot provoke through the command: production moved by someone else while
// the rollback ran (exit 1), and an alias the site does not have (exit 3).
func TestPagesRollbackRefusalsSayWhatToDo(t *testing.T) {
	moved := pagesError("roll back", "docs", &client.PagesError{StatusCode: 409, Code: client.PagesCodeAliasMoved})
	if !strings.Contains(moved.Error(), "moved while this ran") || exitCodeFor(moved) != exitError {
		t.Errorf("moved = %v (exit %d)", moved, exitCodeFor(moved))
	}
	missing := pagesError("roll back", "docs", &client.PagesError{StatusCode: 404, Code: client.PagesCodeAliasNotFound})
	if !strings.Contains(missing.Error(), "has no such alias") || exitCodeFor(missing) != exitNotFound {
		t.Errorf("missing = %v (exit %d)", missing, exitCodeFor(missing))
	}
}
