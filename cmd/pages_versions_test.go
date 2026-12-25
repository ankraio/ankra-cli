package cmd

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"ankra/internal/client"
	"ankra/internal/pages/pagestest"
)

func TestPagesDeployPrintsWhyItWasHeldAndExitsNonZero(t *testing.T) {
	root := writePagesSite(t, "dist", map[string]string{"index.html": "<h1>hi</h1>", "config.js": "const token = 'x'"})
	for _, args := range [][]string{{"deploy", root, "--site", "docs"}, {"deploy", root, "--site", "docs", "-o", "json"}} {
		fake := pagestest.New(t)
		fake.AddSite("docs")
		live := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
		fake.PointAlias("docs", "production", live)
		fake.HoldDeploys(client.PagesFinding{Kind: "github_token", Path: "config.js", Line: 1})

		stdout, stderr, runError := runPages(t, fake, "", args...)
		if exitCodeFor(runError) != exitWaiting || !strings.Contains(runError.Error(), "ankra pages release docs ") {
			t.Fatalf("%v: error = %v (exit %d)", args, runError, exitCodeFor(runError))
		}
		if !strings.Contains(stderr, pagestest.HoldMessage) || !strings.Contains(stderr, "github_token in config.js line 1") {
			t.Errorf("%v: stderr = %q", args, stderr)
		}
		if fake.AliasTarget("docs", "production") != live {
			t.Errorf("%v: production moved to a held deployment", args)
		}
		if len(args) == 4 {
			if stdout != "" {
				t.Errorf("a held deploy has no address to print, got %q", stdout)
			}
			continue
		}
		var document client.PagesDeployment
		if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil ||
			document.Status != client.PagesDeploymentHeld || document.Hold == nil || len(document.Hold.Findings) != 1 {
			t.Errorf("-o json = %q (%v)", stdout, decodeError)
		}
	}
}

// pagesPromptOnTerminal answers the terminal check yes for the test, so the
// question is asked on its stdin.
func pagesPromptOnTerminal(t *testing.T) {
	previous := promptIsInteractive
	promptIsInteractive = func(io.Reader) bool { return true }
	t.Cleanup(func() { promptIsInteractive = previous })
}

func TestPagesReleaseShowsTheFindingsAndConfirmsFirst(t *testing.T) {
	pagesPromptOnTerminal(t)
	fake := pagestest.New(t)
	fake.AddSite("docs")
	held := fake.AddHeldDeployment("docs", "production", client.PagesFinding{Kind: "github_token", Path: "config.js", Line: 3})

	_, stderr, declinedError := runPages(t, fake, "n\n", "release", "docs", held)
	if exitCodeFor(declinedError) != exitCancelled || fake.AliasTarget("docs", "production") != "" {
		t.Fatalf("declined: %v (exit %d)", declinedError, exitCodeFor(declinedError))
	}
	if !strings.Contains(stderr, "github_token in config.js line 3") {
		t.Errorf("the findings belong before the question: %q", stderr)
	}
	stdout, stderr, runError := runPages(t, fake, "y\n", "release", "docs", held)
	if runError != nil || fake.AliasTarget("docs", "production") != held ||
		lastLine(stdout) != "https://docs."+pagestest.Domain {
		t.Fatalf("release: %v\n%s%s", runError, stdout, stderr)
	}
	_, _, againError := runPages(t, fake, "", "release", "docs", held, "--yes")
	if againError == nil || !strings.Contains(againError.Error(), "not held") {
		t.Errorf("a second release = %v", againError)
	}
}

// TestPagesReleaseMatchesTheDeploymentWhateverItsCase: a deployment id typed in
// upper case is the same deployment, so its findings are shown and it releases.
func TestPagesReleaseMatchesTheDeploymentWhateverItsCase(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	held := fake.AddHeldDeployment("docs", "production", client.PagesFinding{Kind: "github_token", Path: "config.js", Line: 3})
	_, stderr, runError := runPages(t, fake, "", "release", "docs", strings.ToUpper(held), "--yes")
	if runError != nil || !strings.Contains(stderr, "github_token in config.js line 3") ||
		strings.Contains(stderr, "cannot be shown here") || fake.AliasTarget("docs", "production") != held {
		t.Fatalf("release of an upper-case id: %v, stderr %q", runError, stderr)
	}
}

// TestPagesVersionCommandsNeedYesWithoutATerminal: with no terminal to ask on,
// release and erase exit 2, name --yes and change nothing.
func TestPagesVersionCommandsNeedYesWithoutATerminal(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	held := fake.AddHeldDeployment("docs", "production", client.PagesFinding{Kind: "github_token", Path: "config.js", Line: 3})
	old := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
	previous := promptIsInteractive
	promptIsInteractive = func(io.Reader) bool { return false }
	t.Cleanup(func() { promptIsInteractive = previous })
	for _, arguments := range [][]string{{"release", "docs", held}, {"erase", "docs", old}} {
		_, _, runError := runPages(t, fake, "", arguments...)
		if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--yes") {
			t.Errorf("%v with no terminal = %v (exit %d), want exit %d naming --yes", arguments, runError, exitCodeFor(runError), exitUsage)
		}
	}
	if fake.AliasTarget("docs", "production") != "" || !fake.HasDeployment("docs", old) {
		t.Error("a refused command must change nothing")
	}
}

// TestPagesReleaseTheUnholdByRuleRefusesSaysWhoMay: once the rules are in
// force, a release unhold_by does not let the caller make prints the
// platform's sentence and exits 7, and nothing goes live.
func TestPagesReleaseTheUnholdByRuleRefusesSaysWhoMay(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.ActOnUnholdBy(false)
	held := fake.AddHeldDeployment("docs", "production", client.PagesFinding{Kind: "github_token", Path: "config.js", Line: 3})
	fake.ChangeRuleBehindTheCLI(client.PagesRuleUnholdBy, "admins")
	// The platform holds a release to the rules only while pages_sharing is on.
	fake.EnableSharing()

	_, _, refusal := runPages(t, fake, "", "release", "docs", held, "--yes")
	if exitCodeFor(refusal) != exitForbidden || fake.AliasTarget("docs", "production") != "" ||
		!strings.Contains(refusal.Error(), "release deployment: Your organisation's Pages rules let only owners and admins put a held version live.") ||
		!strings.Contains(refusal.Error(), "ankra pages rules set unhold_by <publishers|admins|nobody>") {
		t.Fatalf("refused release = %v (exit %d)", refusal, exitCodeFor(refusal))
	}
	fake.ChangeRuleBehindTheCLI(client.PagesRuleUnholdBy, "publishers")
	if _, _, runError := runPages(t, fake, "", "release", "docs", held, "--yes"); runError != nil ||
		fake.AliasTarget("docs", "production") != held {
		t.Fatalf("release under publishers: %v", runError)
	}
}

// TestPagesReleaseIsNotHeldToTheRulesWhileSharingIsOff: the platform reads
// unhold_by only while the organisation's pages_sharing flag is on.
func TestPagesReleaseIsNotHeldToTheRulesWhileSharingIsOff(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.ActOnUnholdBy(false)
	held := fake.AddHeldDeployment("docs", "production", client.PagesFinding{Kind: "github_token", Path: "config.js", Line: 3})
	fake.ChangeRuleBehindTheCLI(client.PagesRuleUnholdBy, "nobody")
	if _, _, runError := runPages(t, fake, "", "release", "docs", held, "--yes"); runError != nil ||
		fake.AliasTarget("docs", "production") != held {
		t.Fatalf("release with sharing off: %v", runError)
	}
}

func TestPagesReleaseWithNoPublishMovesNoAlias(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	held := fake.AddHeldDeployment("docs", "production", client.PagesFinding{Kind: "github_token", Path: "config.js", Line: 3})

	stdout, _, runError := runPages(t, fake, "", "release", "docs", held, "--no-publish", "--yes")
	if runError != nil || fake.AliasTarget("docs", "production") != "" || !strings.Contains(stdout, "No alias serves it.") ||
		strings.Contains(stdout, "https://") {
		t.Fatalf("release --no-publish: %v\n%s", runError, stdout)
	}
	if _, _, usageError := runPages(t, fake, "", "release", "docs", held, "--no-publish", "--replace", held,
		"--yes"); exitCodeFor(usageError) != exitUsage {
		t.Errorf("--no-publish with --replace = %v", usageError)
	}
}

func TestPagesReleaseOverANewerVersionNeedsItNamed(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	held := fake.AddHeldDeployment("docs", "production", client.PagesFinding{Kind: "github_token", Path: "config.js", Line: 3})
	newer := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
	fake.PointAlias("docs", "production", newer)

	_, _, refusal := runPages(t, fake, "", "release", "docs", held, "--yes")
	if refusal == nil || !strings.Contains(refusal.Error(), "--replace") || fake.AliasTarget("docs", "production") != newer {
		t.Fatalf("release over a newer version = %v", refusal)
	}
	if _, _, runError := runPages(t, fake, "", "release", "docs", held, "--replace", newer, "--yes"); runError != nil ||
		fake.AliasTarget("docs", "production") != held {
		t.Fatalf("release --replace: %v", runError)
	}
}

func TestPagesEraseConfirmsFirstAndRefusesALiveDeployment(t *testing.T) {
	pagesPromptOnTerminal(t)
	fake := pagestest.New(t)
	fake.AddSite("docs")
	old := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
	live := fake.AddDeployment("docs", "production", client.PagesDeploymentReady)
	fake.PointAlias("docs", "production", live)

	_, stderr, declinedError := runPages(t, fake, "\n", "erase", "docs", old)
	if exitCodeFor(declinedError) != exitCancelled || !fake.HasDeployment("docs", old) ||
		!strings.Contains(stderr, "cannot be brought back") {
		t.Fatalf("declined: %v (exit %d), stderr %q", declinedError, exitCodeFor(declinedError), stderr)
	}
	stdout, _, runError := runPages(t, fake, "", "erase", "docs", old, "--yes")
	if runError != nil || fake.HasDeployment("docs", old) || !strings.Contains(stdout, "erased") {
		t.Fatalf("erase --yes: %v, stdout %q", runError, stdout)
	}
	_, _, liveError := runPages(t, fake, "", "erase", "docs", live, "--yes")
	if exitCodeFor(liveError) != exitBlocked || !fake.HasDeployment("docs", live) ||
		!strings.Contains(liveError.Error(), "ankra pages rollback docs") {
		t.Errorf("erasing a live deployment = %v (exit %d)", liveError, exitCodeFor(liveError))
	}
	_, _, missingError := runPages(t, fake, "", "erase", "docs", old, "--yes")
	if exitCodeFor(missingError) != exitNotFound {
		t.Errorf("erasing it again = %v (exit %d)", missingError, exitCodeFor(missingError))
	}
}

func TestPagesHeldDeploymentBehindAnAliasNamesTheRelease(t *testing.T) {
	refusal := pagesError("roll back", "docs", &client.PagesError{Code: client.PagesCodeDeploymentHeld})
	if exitCodeFor(refusal) != exitBlocked || !strings.Contains(refusal.Error(), "ankra pages release docs") ||
		errors.Is(refusal, errCancelled) {
		t.Errorf("refusal = %v", refusal)
	}
}
