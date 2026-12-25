package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
	"ankra/internal/pages/pagestest"
)

// linksFake is a site with a live version and an older one.
func linksFake(t *testing.T) (*pagestest.Server, string, string) {
	t.Helper()
	fake := pagestest.New(t)
	fake.AddSite("handbook")
	earlier := fake.AddDeployment("handbook", client.PagesDefaultAlias, client.PagesDeploymentReady)
	live := fake.AddDeployment("handbook", client.PagesDefaultAlias, client.PagesDeploymentReady)
	fake.PointAlias("handbook", client.PagesDefaultAlias, live)
	return fake, live, earlier
}

func TestPagesLinksShowsWhatTheLiveVersionLinksTo(t *testing.T) {
	fake, live, _ := linksFake(t)
	fake.CheckLinks("handbook", live, client.PagesLinkCheck{CheckedAt: "2026-12-28T10:00:00Z", ReadFileCount: 12,
		UnreadFileCount: 1, BrokenLinkCount: 3, BrokenLinks: []client.PagesBrokenLink{
			{Path: "/old\x1b[2J", Page: "index.html", PageCount: 4}, {Path: "/gone", Page: "a.html", PageCount: 1}},
		OutsideHostCount: 1, OutsideHosts: []client.PagesOutsideHost{{Host: "fonts.example.com", Loads: []string{"fonts", "styles"}}}})
	stdout, _, runError := runPages(t, fake, "", "links", "handbook")
	if runError != nil {
		t.Fatal(runError)
	}
	want := "Site:          handbook\n" +
		"Version:       " + live + "\n" +
		"Served by:     production\n" +
		"Read:          12 pages and stylesheets, 2026-12-28T10:00:00Z\n" +
		"Not read:      1, so there may be more than is listed here\n" +
		"Broken links:  3\n" +
		"  /old\\x1b[2J  in index.html and 3 more\n" +
		"  /gone  in a.html\n" +
		"  and 1 more\n" +
		"Other hosts:   1\n" +
		"  fonts.example.com  fonts, styles\n"
	if stdout != want {
		t.Errorf("got\n%s\nwant\n%s", stdout, want)
	}
	for _, request := range fake.Requests() {
		if !strings.HasPrefix(request, "GET ") {
			t.Errorf("reading the links sent %s", request)
		}
	}
}

// A version with nothing recorded is said to be unknown, and why, never shown
// as one without broken links, in the text and in the structured answer.
func TestPagesLinksSaysWhyNothingIsKnown(t *testing.T) {
	fake, live, earlier := linksFake(t)
	held := fake.AddDeployment("handbook", client.PagesDefaultAlias, client.PagesDeploymentHeld)
	for _, example := range []struct{ deploymentID, says string }{
		{live, "not known yet: Ankra reads a version in the background"},
		{earlier, "none serves this one"},
		{held, "the version is held"},
	} {
		stdout, _, runError := runPages(t, fake, "", "links", "handbook", "--deployment", example.deploymentID)
		if runError != nil || !strings.Contains(stdout, example.says) || strings.Contains(stdout, "Broken links") {
			t.Errorf("want %q: %v\n%s", example.says, runError, stdout)
		}
	}
	stdout, _, runError := runPages(t, fake, "", "links", "handbook", "-o", "json")
	var document map[string]any
	decodeError := json.Unmarshal([]byte(stdout), &document)
	check, isPresent := document["link_check"]
	aliases, _ := document["aliases"].([]any)
	if runError != nil || decodeError != nil || !isPresent || check != nil || document["deployment_id"] != live ||
		document["status"] != client.PagesDeploymentReady || len(aliases) != 1 || aliases[0] != "production" {
		t.Errorf("json: %v, %v\n%s", runError, decodeError, stdout)
	}
}

// Pages that were all too large to read are no site without broken links.
func TestPagesLinksOfAVersionNoneOfWhosePagesCouldBeRead(t *testing.T) {
	fake, live, _ := linksFake(t)
	fake.CheckLinks("handbook", live, client.PagesLinkCheck{UnreadFileCount: 3})
	stdout, _, runError := runPages(t, fake, "", "links", "handbook")
	if runError != nil || !strings.Contains(stdout, "not known: none of its 3 could be read whole\n") ||
		strings.Contains(stdout, "Broken links") || strings.Contains(stdout, "Other hosts") {
		t.Errorf("%v\n%s", runError, stdout)
	}
	// What was found in a page read in part is still shown.
	fake.CheckLinks("handbook", live, client.PagesLinkCheck{UnreadFileCount: 1, BrokenLinkCount: 1,
		BrokenLinks: []client.PagesBrokenLink{{Path: "/gone", Page: "index.html", PageCount: 1}}})
	stdout, _, runError = runPages(t, fake, "", "links", "handbook")
	if runError != nil || !strings.Contains(stdout, "Not read:      1, so there may be more") ||
		!strings.Contains(stdout, "  /gone  in index.html\n") {
		t.Errorf("a page read in part: %v\n%s", runError, stdout)
	}
}

func TestPagesLinksLooksAtTheVersionNamed(t *testing.T) {
	fake, _, earlier := linksFake(t)
	fake.CheckLinks("handbook", earlier, client.PagesLinkCheck{ReadFileCount: 1})
	fake.PointAlias("handbook", "preview", earlier)
	for _, arguments := range [][]string{{"--deployment", strings.ToUpper(earlier)}, {"--alias", "preview"}} {
		stdout, _, runError := runPages(t, fake, "", append([]string{"links", "handbook"}, arguments...)...)
		if runError != nil || !strings.Contains(stdout, "Version:       "+earlier+"\nServed by:     preview\n") ||
			!strings.Contains(stdout, "Read:          1 page or stylesheet,") || !strings.Contains(stdout, "Broken links:  0\n") {
			t.Errorf("%v: %v\n%s", arguments, runError, stdout)
		}
	}
	for code, refused := range map[int][][]string{
		exitNotFound: {{"--deployment", "00000000-0000-0000-0000-000000000000"}, {"--alias", "nowhere"}},
		exitUsage:    {{"--deployment", ""}, {"--alias", ""}, {"--alias", "preview", "--deployment", earlier}},
	} {
		for _, arguments := range refused {
			if _, _, runError := runPages(t, fake, "", append([]string{"links", "handbook"}, arguments...)...); exitCodeFor(runError) != code {
				t.Errorf("%v: %v, want exit %d", arguments, runError, code)
			}
		}
	}
}

// Production's version is found however many previews were deployed after it.
func TestPagesLinksFindsAVersionPastTheFirstPage(t *testing.T) {
	fake, live, _ := linksFake(t)
	fake.CheckLinks("handbook", live, client.PagesLinkCheck{ReadFileCount: 2})
	for range 230 {
		fake.AddDeployment("handbook", "preview", client.PagesDeploymentReady)
	}
	stdout, _, runError := runPages(t, fake, "", "links", "handbook")
	if runError != nil || !strings.Contains(stdout, live) || !strings.Contains(stdout, "Read:          2 pages") {
		t.Errorf("%v\n%s", runError, stdout)
	}
	if _, _, runError = runPages(t, fake, "", "links", "handbook", "--deployment", "none"); exitCodeFor(runError) != exitNotFound {
		t.Errorf("a version the site never had: %v", runError)
	}
}

func TestPagesLinksOfASiteWithNothingLive(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("handbook")
	stdout, _, runError := runPages(t, fake, "", "links", "handbook")
	if runError != nil || !strings.Contains(stdout, "the alias production serves none yet") || strings.Contains(stdout, "--alias") {
		t.Errorf("%v\n%s", runError, stdout)
	}
	fake.PointAlias("handbook", "preview", fake.AddDeployment("handbook", "preview", client.PagesDeploymentReady))
	stdout, _, runError = runPages(t, fake, "", "links", "handbook")
	if runError != nil || !strings.Contains(stdout, "--alias looks at another one, such as preview") {
		t.Errorf("only a preview: %v\n%s", runError, stdout)
	}
	if _, _, runError = runPages(t, fake, "", "links", "nowhere"); exitCodeFor(runError) != exitNotFound {
		t.Errorf("a site that does not exist: %v", runError)
	}
	if _, _, runError = runPages(t, fake, "", "links", ".."); exitCodeFor(runError) != exitUsage {
		t.Errorf("a name no site can have: %v", runError)
	}
}
