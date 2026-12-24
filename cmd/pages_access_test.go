package cmd

import (
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"

	"ankra/internal/client"
	"ankra/internal/pages/pagestest"
)

func pagesAccessRequests(fake *pagestest.Server) []string {
	var writes []string
	for _, request := range fake.Requests() {
		if strings.Contains(request, "/access") {
			writes = append(writes, request)
		}
	}
	return writes
}

func pagesPromptIsInteractive(t *testing.T, isInteractive bool) {
	t.Helper()
	previous := promptIsInteractive
	promptIsInteractive = func(io.Reader) bool { return isInteractive }
	t.Cleanup(func() { promptIsInteractive = previous })
}

func TestPagesAccessShowsTheSitesOwnSetting(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.SetAccess("docs", client.PagesAccessPublic, true, "")

	stdout, stderr, runError := runPages(t, fake, "", "access", "docs")
	if runError != nil {
		t.Fatalf("access: %v\n%s%s", runError, stdout, stderr)
	}
	for _, want := range []string{"Access:    public (everyone with the address)", "Set by:    the site's own setting",
		"Previews:  organisation only"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "Give the site a setting") || len(pagesAccessRequests(fake)) != 0 {
		t.Errorf("a site with its own setting was told to get one, or a write was sent:\n%s", stdout)
	}
}

func TestPagesAccessSaysWhenTheSiteHasNoSettingOfItsOwn(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")

	stdout, _, runError := runPages(t, fake, "", "access", "docs")
	if runError != nil {
		t.Fatalf("access: %v", runError)
	}
	if !strings.Contains(stdout, "Set by:    the platform's default; the site has no setting of its own yet") ||
		!strings.Contains(stdout, "ankra pages access docs public|organisation|password|named'") {
		t.Errorf("stdout = %s", stdout)
	}
}

// An audience the platform could not read is unknown, never public.
func TestPagesAccessPrintsAnUnreadableAudienceAsUnknown(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.MakeAccessUnknown("docs")

	stdout, _, runError := runPages(t, fake, "", "access", "docs")
	if runError != nil {
		t.Fatalf("access: %v", runError)
	}
	if !strings.Contains(stdout, "Access:    unknown (an audience Ankra could not read)") || strings.Contains(stdout, "Access:    public") {
		t.Errorf("stdout = %s", stdout)
	}
}

func TestPagesAccessWithJSONOutputPrintsThePlatformsAccessDocument(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.SetAccess("docs", client.PagesAccessPassword, false, "a-long-enough-password")

	stdout, _, runError := runPages(t, fake, "", "access", "docs", "-o", "json")
	if runError != nil {
		t.Fatalf("access: %v", runError)
	}
	var document map[string]any
	if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", decodeError, stdout)
	}
	if document["mode"] != "password" || document["decided_by"] != "site" || document["username"] != "ankra" ||
		document["password_rotated_at"] == nil || document["password"] != nil {
		t.Errorf("document = %v", document)
	}
}

func TestPagesAccessSetsTheModeAndKeepsThePreviewsSetting(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.SetAccess("docs", client.PagesAccessPassword, true, "a-long-enough-password")

	stdout, stderr, runError := runPages(t, fake, "", "access", "docs", "organisation")
	if runError != nil {
		t.Fatalf("access: %v\n%s%s", runError, stdout, stderr)
	}
	if state := fake.Access("docs"); state.Mode != client.PagesAccessOrganisation || !state.PreviewsOrganisationOnly {
		t.Errorf("access = %+v", state)
	}
	if bodies := fake.AccessBodies(); len(bodies) != 1 || len(bodies[0]) != 1 || bodies[0]["mode"] != "organisation" {
		t.Errorf("bodies = %v, want only the mode", bodies)
	}
	if !strings.HasPrefix(stdout, "Site docs is open to people in your organisation, after Ankra sign-in.") {
		t.Errorf("stdout = %s", stdout)
	}
}

func TestPagesAccessPreviewsAloneKeepsTheSitesMode(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.SetAccess("docs", client.PagesAccessOrganisation, false, "")

	if _, _, runError := runPages(t, fake, "", "access", "docs", "--previews", "organisation"); runError != nil {
		t.Fatalf("access: %v", runError)
	}
	bodies := fake.AccessBodies()
	if len(bodies) != 1 || bodies[0]["mode"] != "organisation" || bodies[0]["previews_organisation_only"] != true {
		t.Errorf("bodies = %v", bodies)
	}
}

func TestPagesAccessPreviewsAloneNeedsASettingOfTheSitesOwn(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")

	_, _, runError := runPages(t, fake, "", "access", "docs", "--previews", "site")
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "no access setting of its own") {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
	if len(fake.AccessBodies()) != 0 {
		t.Error("a write was sent")
	}
}

// Opening a site to everyone asks first. Without a terminal to ask on it
// needs --yes, and nothing is written until it is given.
func TestPagesAccessAsksBeforeOpeningASiteToEveryone(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.SetAccess("docs", client.PagesAccessOrganisation, false, "")
	pagesPromptIsInteractive(t, false)

	_, _, runError := runPages(t, fake, "", "access", "docs", "public")
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--yes") ||
		len(fake.AccessBodies()) != 0 {
		t.Fatalf("error = %v (exit %d); bodies %v", runError, exitCodeFor(runError), fake.AccessBodies())
	}

	pagesPromptIsInteractive(t, true)
	_, stderr, runError := runPages(t, fake, "n\n", "access", "docs", "public")
	if exitCodeFor(runError) != exitCancelled || len(fake.AccessBodies()) != 0 ||
		!strings.Contains(stderr, "Site docs and its previews will open to everyone") {
		t.Fatalf("declined: error = %v (exit %d); stderr %q", runError, exitCodeFor(runError), stderr)
	}

	if _, _, runError = runPages(t, fake, "", "access", "docs", "public", "--yes"); runError != nil {
		t.Fatalf("with --yes: %v", runError)
	}
	if fake.Access("docs").Mode != client.PagesAccessPublic {
		t.Errorf("access = %+v", fake.Access("docs"))
	}
}

func TestPagesAccessDoesNotAskWhenNothingOpensToEveryone(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.SetAccess("docs", client.PagesAccessOrganisation, false, "")
	pagesPromptIsInteractive(t, false)

	if _, _, runError := runPages(t, fake, "", "access", "docs", "public", "--previews", "organisation"); runError == nil {
		t.Fatal("opening production to everyone did not ask")
	}
	fake.SetAccess("docs", client.PagesAccessPublic, true, "")
	if _, _, runError := runPages(t, fake, "", "access", "docs", "public"); runError != nil {
		t.Fatalf("a public site set public again asked: %v", runError)
	}
	if _, _, runError := runPages(t, fake, "", "access", "docs", "password"); runError != nil {
		t.Fatalf("closing a site asked: %v", runError)
	}
}

// A minted password is printed once, by the change that minted it, and only
// --reveal prints it again.
func TestPagesAccessPrintsAMintedPasswordOnce(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.SetAccess("docs", client.PagesAccessOrganisation, false, "")

	stdout, stderr, runError := runPages(t, fake, "", "access", "docs", "password")
	if runError != nil {
		t.Fatalf("access: %v\n%s%s", runError, stdout, stderr)
	}
	minted := fake.Access("docs").Password
	if minted == "" || strings.Count(stdout, minted) != 1 || strings.Contains(stderr, minted) ||
		!strings.Contains(stdout, "It is printed this once; 'ankra pages access docs --reveal' prints it again.") {
		t.Fatalf("minted %q; stdout:\n%s\nstderr:\n%s", minted, stdout, stderr)
	}

	stdout, _, runError = runPages(t, fake, "", "access", "docs", "password")
	if runError != nil || strings.Contains(stdout, minted) || fake.Access("docs").Password != minted {
		t.Fatalf("setting password mode again: %v; printed the password again or replaced it:\n%s", runError, stdout)
	}

	stdout, _, runError = runPages(t, fake, "", "access", "docs", "--reveal")
	if runError != nil || !strings.Contains(stdout, "User name: ankra\nPassword:  "+minted+"\n") {
		t.Fatalf("reveal: %v\n%s", runError, stdout)
	}
}

func TestPagesAccessRotateMintsANewPassword(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.SetAccess("docs", client.PagesAccessPassword, false, "the-old-password-1")

	stdout, _, runError := runPages(t, fake, "", "access", "docs", "password", "--rotate")
	if runError != nil {
		t.Fatalf("rotate: %v", runError)
	}
	rotated := fake.Access("docs").Password
	if rotated == "the-old-password-1" || !strings.Contains(stdout, "Password:  "+rotated+"\n") {
		t.Errorf("password now %q; stdout:\n%s", rotated, stdout)
	}
	if bodies := fake.AccessBodies(); len(bodies) != 1 || bodies[0]["rotate_password"] != true {
		t.Errorf("bodies = %v", bodies)
	}
}

// A password set from stdin is sent and never printed back.
func TestPagesAccessPasswordFromStdinIsSentAndNeverPrinted(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	const password = "correct horse battery staple"

	stdout, stderr, runError := runPages(t, fake, password+"\n", "access", "docs", "password", "--password-stdin")
	if runError != nil {
		t.Fatalf("access: %v\n%s%s", runError, stdout, stderr)
	}
	if fake.Access("docs").Password != password {
		t.Errorf("stored password = %q", fake.Access("docs").Password)
	}
	if strings.Contains(stdout+stderr, password) || !strings.Contains(stdout, "The site answers the password you set.") {
		t.Errorf("stdout:\n%s\nstderr:\n%s", stdout, stderr)
	}
}

func TestPagesAccessRefusesFlagsThatDoNotGoTogether(t *testing.T) {
	cases := map[string][]string{
		"rotate without password mode":       {"access", "docs", "--rotate"},
		"password-stdin with organisation":   {"access", "docs", "organisation", "--password-stdin"},
		"password-stdin and rotate together": {"access", "docs", "password", "--rotate", "--password-stdin"},
		"reveal with a mode":                 {"access", "docs", "password", "--reveal"},
		"reveal with previews":               {"access", "docs", "--reveal", "--previews", "site"},
		"an unknown mode":                    {"access", "docs", "private"},
		"an unknown previews value":          {"access", "docs", "public", "--previews", "everyone"},
	}
	for name, args := range cases {
		fake := pagestest.New(t)
		fake.AddSite("docs")
		_, _, runError := runPages(t, fake, "a-long-enough-password\n", args...)
		if exitCodeFor(runError) != exitUsage {
			t.Errorf("%s: error = %v (exit %d), want a usage refusal", name, runError, exitCodeFor(runError))
		}
		if requests := fake.Requests(); len(requests) != 0 {
			t.Errorf("%s: sent %v", name, requests)
		}
	}
}

func TestPagesAccessRevealOfASiteWithoutAPasswordIsNotFound(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")

	_, _, runError := runPages(t, fake, "", "access", "docs", "--reveal")
	if exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "ankra pages access docs password") {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestPagesAccessOfAMissingSiteIsNotFound(t *testing.T) {
	fake := pagestest.New(t)
	_, _, runError := runPages(t, fake, "", "access", "docs", "organisation")
	if exitCodeFor(runError) != exitNotFound {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestPagesAccessOnAPlatformWithoutSiteAccessSaysSo(t *testing.T) {
	for _, args := range [][]string{{"access", "docs"}, {"access", "docs", "organisation"}, {"access", "docs", "--reveal"}} {
		fake := pagestest.New(t)
		fake.LackSiteAccess()
		fake.AddSite("docs")
		_, _, runError := runPages(t, fake, "", args...)
		if runError == nil || exitCodeFor(runError) != exitError ||
			!strings.Contains(runError.Error(), "this Ankra platform cannot show or set who can open a site yet") {
			t.Errorf("%v: error = %v (exit %d)", args, runError, exitCodeFor(runError))
		}
		if len(fake.AccessBodies()) != 0 {
			t.Errorf("%v: a write was sent", args)
		}
	}
}

// The deploy says who can open what it put live, above the address, which
// stays the last line, and passes the platform's notices on on stderr.
func TestPagesDeploySaysWhoCanOpenItAndPassesNoticesOn(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.SetAccess("docs", client.PagesAccessPublic, true, "")
	root := writePagesSite(t, "site", map[string]string{"index.html": "<h1>docs</h1>", "_access": "organisation\n"})

	stdout, stderr, runError := runPages(t, fake, "", "deploy", root, "--site", "docs")
	if runError != nil {
		t.Fatalf("deploy: %v\n%s%s", runError, stdout, stderr)
	}
	if got := lastLine(stdout); got != "https://docs."+pagestest.Domain {
		t.Errorf("last line = %q\n%s", got, stdout)
	}
	if !strings.Contains(stdout, "\nOpen to everyone with the address.\n") {
		t.Errorf("stdout = %s", stdout)
	}
	if !strings.Contains(stderr, pagestest.IgnoredAccessFileNotice) || strings.Contains(stdout, pagestest.IgnoredAccessFileNotice) {
		t.Errorf("notice not on stderr alone; stderr = %q", stderr)
	}

	stdout, _, runError = runPages(t, fake, "", "deploy", root, "--site", "docs", "--alias", "review")
	if runError != nil || !strings.Contains(stdout, "Open to people in your organisation, after Ankra sign-in: the previews of this site stay organisation-only.") {
		t.Errorf("preview deploy: %v\n%s", runError, stdout)
	}
}

func TestPagesDeployOnAPlatformWithoutSiteAccessSaysNothingOfIt(t *testing.T) {
	fake := pagestest.New(t)
	fake.LackSiteAccess()
	root := writePagesSite(t, "site", map[string]string{"index.html": "<h1>docs</h1>"})

	stdout, stderr, runError := runPages(t, fake, "", "deploy", root, "--site", "docs")
	if runError != nil {
		t.Fatalf("deploy: %v\n%s%s", runError, stdout, stderr)
	}
	if strings.Contains(stdout, "Open to") || len(strings.Split(strings.TrimSpace(stdout), "\n")) != 2 {
		t.Errorf("stdout = %s", stdout)
	}
}

// --access gives a new site its audience before a single file is sent.
func TestPagesDeployWithAccessSetsANewSiteBeforeUploading(t *testing.T) {
	fake := pagestest.New(t)
	root := writePagesSite(t, "site", map[string]string{"index.html": "<h1>docs</h1>", "_access": "public\n"})

	stdout, stderr, runError := runPages(t, fake, "", "deploy", root, "--site", "docs", "--access", "organisation")
	if runError != nil {
		t.Fatalf("deploy: %v\n%s%s", runError, stdout, stderr)
	}
	requests := fake.Requests()
	accessAt := slices.Index(requests, "PUT /api/v1/org/pages/sites/docs/access")
	deployAt := slices.Index(requests, "POST /api/v1/org/pages/sites/docs/deploy?alias=production&source=cli")
	if accessAt < 0 || deployAt < accessAt {
		t.Fatalf("requests = %v, want the access set before the deploy", requests)
	}
	if state := fake.Access("docs"); !state.HasOwnSetting || state.Mode != client.PagesAccessOrganisation {
		t.Errorf("access = %+v: the deploy's _access file must not have opened the site", state)
	}
	if !strings.Contains(stdout, "Open to people in your organisation") ||
		!strings.Contains(stderr, "Site docs is set to organisation") {
		t.Errorf("stdout:\n%s\nstderr:\n%s", stdout, stderr)
	}
}

func TestPagesDeployWithAccessInPasswordModeDoesNotPrintThePassword(t *testing.T) {
	fake := pagestest.New(t)
	root := writePagesSite(t, "site", map[string]string{"index.html": "<h1>docs</h1>"})

	stdout, stderr, runError := runPages(t, fake, "", "deploy", root, "--site", "docs", "--access", "password")
	if runError != nil {
		t.Fatalf("deploy: %v\n%s%s", runError, stdout, stderr)
	}
	minted := fake.Access("docs").Password
	if minted == "" || strings.Contains(stdout+stderr, minted) ||
		!strings.Contains(stderr, "'ankra pages access docs --reveal' prints it") {
		t.Errorf("minted %q\nstdout:\n%s\nstderr:\n%s", minted, stdout, stderr)
	}
}

// A deploy never changes an audience someone set: it refuses with exit 8 and
// sends nothing.
func TestPagesDeployWithAccessRefusesASiteSetToAnother(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.SetAccess("docs", client.PagesAccessPublic, false, "")
	root := writePagesSite(t, "site", map[string]string{"index.html": "<h1>docs</h1>"})

	_, _, runError := runPages(t, fake, "", "deploy", root, "--site", "docs", "--access", "organisation")
	if exitCodeFor(runError) != exitBlocked || !strings.Contains(runError.Error(), "Nothing was deployed") ||
		!strings.Contains(runError.Error(), "ankra pages access docs organisation") {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
	if requests := fake.Requests(); !slices.Equal(requests, []string{"GET /api/v1/org/pages/sites/docs"}) {
		t.Errorf("requests = %v, want only the read", requests)
	}
}

func TestPagesDeployWithAccessDeploysToASiteAlreadySetSo(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.SetAccess("docs", client.PagesAccessOrganisation, false, "")
	root := writePagesSite(t, "site", map[string]string{"index.html": "<h1>docs</h1>"})

	stdout, stderr, runError := runPages(t, fake, "", "deploy", root, "--site", "docs", "--access", "organisation")
	if runError != nil || len(fake.AccessBodies()) != 0 || strings.Contains(stderr, "is set to") {
		t.Fatalf("deploy: %v; bodies %v\n%s%s", runError, fake.AccessBodies(), stdout, stderr)
	}
}

func TestPagesDeployWithAccessOnAPlatformWithoutSiteAccessDeploysNothing(t *testing.T) {
	fake := pagestest.New(t)
	fake.LackSiteAccess()
	root := writePagesSite(t, "site", map[string]string{"index.html": "<h1>docs</h1>"})

	_, _, runError := runPages(t, fake, "", "deploy", root, "--site", "docs", "--access", "organisation")
	if runError == nil || !strings.Contains(runError.Error(), "nothing was deployed") ||
		!strings.Contains(runError.Error(), "Site docs was created and holds nothing yet") {
		t.Fatalf("error = %v", runError)
	}
	for _, request := range fake.Requests() {
		if strings.Contains(request, "/deploy") || strings.Contains(request, "/deployments") {
			t.Errorf("sent %s", request)
		}
	}
}

func TestPagesDeployRefusesAnUnknownAccessModeBeforeSendingAnything(t *testing.T) {
	fake := pagestest.New(t)
	root := writePagesSite(t, "site", map[string]string{"index.html": "x"})
	_, _, runError := runPages(t, fake, "", "deploy", root, "--site", "docs", "--access", "private")
	if exitCodeFor(runError) != exitUsage || len(fake.Requests()) != 0 {
		t.Fatalf("error = %v (exit %d); requests %v", runError, exitCodeFor(runError), fake.Requests())
	}
}

func TestPagesGetAndListShowTheAccess(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.SetAccess("docs", client.PagesAccessPublic, true, "")

	stdout, _, runError := runPages(t, fake, "", "get", "docs")
	if runError != nil || !strings.Contains(stdout, "Access:  public (previews: organisation) (the site's own setting)") {
		t.Errorf("get: %v\n%s", runError, stdout)
	}
	stdout, _, runError = runPages(t, fake, "", "list")
	if runError != nil || !strings.Contains(stdout, "ACCESS") || !strings.Contains(stdout, "public (previews: organisation)") {
		t.Errorf("list: %v\n%s", runError, stdout)
	}

	older := pagestest.New(t)
	older.LackSiteAccess()
	older.AddSite("docs")
	stdout, _, runError = runPages(t, older, "", "list")
	if runError != nil || strings.Contains(stdout, "ACCESS") {
		t.Errorf("list on an older platform: %v\n%s", runError, stdout)
	}
}
