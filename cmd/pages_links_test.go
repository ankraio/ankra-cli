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
		"Version:       " + live + " (live)\n" +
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

// A version nobody has read is said to be unknown, never shown as one without
// broken links, in the text and in the structured answer.
func TestPagesLinksSaysWhenNothingIsKnown(t *testing.T) {
	fake, live, earlier := linksFake(t)
	fake.CheckLinks("handbook", earlier, client.PagesLinkCheck{ReadFileCount: 1})
	stdout, _, runError := runPages(t, fake, "", "links", "handbook")
	if runError != nil || !strings.Contains(stdout, "Links:         not known") || strings.Contains(stdout, "Broken links") {
		t.Errorf("text: %v\n%s", runError, stdout)
	}
	stdout, _, runError = runPages(t, fake, "", "links", "handbook", "-o", "json")
	var document map[string]any
	decodeError := json.Unmarshal([]byte(stdout), &document)
	check, isPresent := document["link_check"]
	if runError != nil || decodeError != nil || !isPresent || check != nil || document["deployment_id"] != live ||
		document["is_live"] != true {
		t.Errorf("json: %v, %v\n%s", runError, decodeError, stdout)
	}
}

func TestPagesLinksLooksAtTheVersionNamed(t *testing.T) {
	fake, _, earlier := linksFake(t)
	fake.CheckLinks("handbook", earlier, client.PagesLinkCheck{ReadFileCount: 1})
	stdout, _, runError := runPages(t, fake, "", "links", "handbook", "--deployment", strings.ToUpper(earlier))
	if runError != nil || !strings.Contains(stdout, earlier+" (not live)\n") ||
		!strings.Contains(stdout, "Read:          1 page or stylesheet,") || !strings.Contains(stdout, "Broken links:  0\n") {
		t.Errorf("%v\n%s", runError, stdout)
	}
	_, _, runError = runPages(t, fake, "", "links", "handbook", "--deployment", "00000000-0000-0000-0000-000000000000")
	if exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "not among the newest") {
		t.Errorf("a version that is not listed: %v", runError)
	}
	if _, _, runError = runPages(t, fake, "", "links", "handbook", "--deployment", ""); exitCodeFor(runError) != exitUsage {
		t.Errorf("an empty id: %v", runError)
	}
}

func TestPagesLinksOfASiteWithNothingLive(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("handbook")
	stdout, _, runError := runPages(t, fake, "", "links", "handbook")
	if runError != nil || !strings.Contains(stdout, "none is live yet") {
		t.Errorf("%v\n%s", runError, stdout)
	}
	if _, _, runError = runPages(t, fake, "", "links", "nowhere"); exitCodeFor(runError) != exitNotFound {
		t.Errorf("a site that does not exist: %v", runError)
	}
	if _, _, runError = runPages(t, fake, "", "links", ".."); exitCodeFor(runError) != exitUsage {
		t.Errorf("a name no site can have: %v", runError)
	}
}
