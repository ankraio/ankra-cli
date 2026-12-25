package cmd

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ankra/internal/client"
	"ankra/internal/pages/pagestest"
)

func pagesHeadersWrites(fake *pagestest.Server) int {
	writes := 0
	for _, request := range fake.Requests() {
		if strings.HasPrefix(request, "PUT ") && strings.HasSuffix(request, "/headers") {
			writes++
		}
	}
	return writes
}

func TestPagesHeadersShowsTheSettingsAndChangesNothing(t *testing.T) {
	fake := sharingFake(t)
	stdout, _, runError := runPages(t, fake, "", "headers", "docs")
	for _, line := range []string{"Search engines:  may list it\n", "Frames:          no other site may show it in a frame\n",
		"Live version:    none yet\n"} {
		if runError != nil || !strings.Contains(stdout, line) {
			t.Fatalf("a site nobody changed, want %q: %v\n%s", line, runError, stdout)
		}
	}
	fake.SetSiteHeaders("docs", client.PagesSiteHeaders{IsIndexingAllowed: true, IsFramingAllowed: true,
		IndexingBlockedBy: []string{client.PagesIndexingBlockedByAccess, "a_new_reason"},
		LiveVersion: client.PagesLiveVersionHeaders{State: client.PagesLiveHeadersRead, DeploymentID: "d1",
			Headers: []client.PagesFileHeader{{Path: "/*", Name: "X-Robots-Tag", Value: "none\x1b[2J"},
				{Path: "/embed/*", Name: "X-Frame-Options", IsRemoved: true}}}})
	stdout, _, runError = runPages(t, fake, "", "headers", "docs")
	for _, line := range []string{
		"Search engines:  do not list it: it is not open to everyone; a_new_reason (the site's own setting lets them)\n",
		"Frames:          any other site may show it in a frame\n",
		"  /*  X-Robots-Tag: none\\x1b[2J\n", "  /embed/*  X-Frame-Options removed\n"} {
		if runError != nil || !strings.Contains(stdout, line) {
			t.Fatalf("want %q: %v\n%s", line, runError, stdout)
		}
	}
	stdout, _, runError = runPages(t, fake, "", "headers", "docs", "-o", "json")
	var document client.PagesSiteHeaders
	if decodeError := json.Unmarshal([]byte(stdout), &document); runError != nil || decodeError != nil ||
		!document.IsFramingAllowed || len(document.LiveVersion.Headers) != 2 {
		t.Errorf("json: %v, %v\n%s", runError, decodeError, stdout)
	}
	if writes := pagesHeadersWrites(fake); writes != 0 {
		t.Errorf("reading sent %d write(s)", writes)
	}
}

// A file that could not be read is said, never shown as one that sets nothing.
func TestPagesHeadersSaysWhenTheLiveVersionCouldNotBeRead(t *testing.T) {
	fake := sharingFake(t)
	for state, says := range map[string]string{
		client.PagesLiveHeadersUnknown: "its _headers file could not be read",
		"a_new_state":                  "its _headers file could not be read",
		client.PagesLiveHeadersRead:    "sets none of these headers itself",
	} {
		fake.SetSiteHeaders("docs", client.PagesSiteHeaders{IsIndexingAllowed: true,
			LiveVersion: client.PagesLiveVersionHeaders{State: state}})
		if stdout, _, runError := runPages(t, fake, "", "headers", "docs"); runError != nil || !strings.Contains(stdout, says) {
			t.Errorf("%s: %v\n%s", state, runError, stdout)
		}
	}
}

// A change asks only when it lets search engines or other sites in, and sends
// only the settings it changes.
func TestPagesHeadersChangesOnlyWhatIsNamed(t *testing.T) {
	fake := sharingFake(t)
	stdout, _, runError := runPages(t, fake, "", "headers", "docs", "--search-engines", "block")
	if runError != nil || !strings.Contains(stdout, "Search engines:  do not list it: the site's setting asks them not to\n") ||
		!strings.Contains(stdout, "Saved.") {
		t.Fatalf("asking search engines not to list it: %v\n%s", runError, stdout)
	}
	_, _, declined := runPages(t, fake, "", "headers", "docs", "--search-engines", "allow", "--frames", "allow")
	if exitCodeFor(declined) != exitUsage || !strings.Contains(declined.Error(), "Search engines may then list site docs") ||
		!strings.Contains(declined.Error(), "Any other site may then show site docs in a frame") ||
		pagesHeadersWrites(fake) != 1 {
		t.Fatalf("letting them in with no terminal and no --yes: %v", declined)
	}
	stdout, _, runError = runPages(t, fake, "", "headers", "docs", "--frames", "allow", "--yes")
	if runError != nil || !strings.Contains(stdout, "any other site may show it in a frame") ||
		!strings.Contains(stdout, "the site's setting asks them not to") {
		t.Fatalf("one setting changes and the other stays: %v\n%s", runError, stdout)
	}
	if changes := fake.HeaderChanges(); !slices.Equal(changes,
		[]string{`{"is_indexing_allowed":false}`, `{"is_framing_allowed":true}`}) {
		t.Fatalf("the changes sent were %v", changes)
	}
	stdout, _, runError = runPages(t, fake, "", "headers", "docs", "--frames", "allow", "--search-engines", "block")
	if runError != nil || pagesHeadersWrites(fake) != 2 || !strings.Contains(stdout, "nothing was changed") {
		t.Fatalf("the settings it has: %v\n%s", runError, stdout)
	}
	stdout, _, runError = runPages(t, fake, "", "headers", "docs", "--frames", "block", "-o", "json")
	var document client.PagesSiteHeaders
	if decodeError := json.Unmarshal([]byte(stdout), &document); runError != nil || decodeError != nil ||
		document.IsFramingAllowed || document.IsIndexingAllowed || pagesHeadersWrites(fake) != 3 {
		t.Fatalf("a change answered as json: %v, %v\n%s", runError, decodeError, stdout)
	}
}

// Letting search engines list a site that something else keeps out names what
// that is, before the change and after it.
func TestPagesHeadersNamesWhatStillKeepsASiteOut(t *testing.T) {
	fake := sharingFake(t)
	fake.SetSiteHeaders("docs", client.PagesSiteHeaders{IndexingBlockedBy: []string{client.PagesIndexingBlockedBySite,
		client.PagesIndexingBlockedByAccess, client.PagesIndexingBlockedByNetworks}})
	_, _, declined := runPages(t, fake, "", "headers", "docs", "--search-engines", "allow")
	if exitCodeFor(declined) != exitUsage || strings.Contains(declined.Error(), "may then list") ||
		!strings.Contains(declined.Error(), "now it is not open to everyone and it opens only from some networks.") {
		t.Fatalf("a site something else keeps out: %v", declined)
	}
	fake.SetSiteHeaders("docs", client.PagesSiteHeaders{IndexingBlockedBy: []string{}})
	if stdout, _, runError := runPages(t, fake, "", "headers", "docs"); runError != nil ||
		!strings.Contains(stdout, "Search engines:  do not list it: the site's setting asks them not to\n") {
		t.Fatalf("the setting alone, with no reason named: %v\n%s", runError, stdout)
	}
}

func TestPagesHeadersRefusals(t *testing.T) {
	fake := sharingFake(t)
	for _, arguments := range [][]string{{"docs", "--frames", "yes"}, {"docs", "--search-engines", ""}} {
		_, _, runError := runPages(t, fake, "", append([]string{"headers"}, arguments...)...)
		if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "takes allow or block") {
			t.Errorf("%v: %v", arguments, runError)
		}
	}
	if _, _, runError := runPages(t, fake, "", "headers", "nowhere"); exitCodeFor(runError) != exitNotFound {
		t.Errorf("a site that is not there: %v", runError)
	}
	reads := len(fake.Requests())
	for _, command := range []string{"headers", "networks", "access"} {
		for _, siteName := range []string{"", "..", "Docs"} {
			if _, _, runError := runPages(t, fake, "", command, siteName); exitCodeFor(runError) != exitUsage ||
				!strings.Contains(runError.Error(), "is not a site name") || len(fake.Requests()) != reads {
				t.Errorf("%s with the site name %q: %v", command, siteName, runError)
			}
		}
	}
	if reads == 0 || slices.ContainsFunc(fake.Requests(), func(request string) bool {
		return strings.HasPrefix(request, "PUT ")
	}) {
		t.Errorf("a refused call wrote: %v", fake.Requests())
	}
	fake.LackSiteHeaders()
	for _, arguments := range [][]string{{"docs"}, {"docs", "--frames", "allow", "--yes"}} {
		stdout, _, runError := runPages(t, fake, "", append([]string{"headers"}, arguments...)...)
		if stdout != "" || exitCodeFor(runError) != exitError || !strings.Contains(runError.Error(), "has no settings for it yet") {
			t.Errorf("a platform without them, %v: stdout %q, %v", arguments, stdout, runError)
		}
	}
}

func TestPagesHistorySaysWhatAHeadersChangeDid(t *testing.T) {
	said := pagesHistoryWhat(client.PagesHistoryItem{Action: pagesHistoryHeadersChanged,
		From: map[string]any{"is_indexing_allowed": true, "is_framing_allowed": false},
		To:   map[string]any{"is_indexing_allowed": false, "is_framing_allowed": false}})
	if said != "headers changed: search engines allow, frames block -> search engines block, frames block" {
		t.Errorf("said %q", said)
	}
	if said = pagesHistoryWhat(client.PagesHistoryItem{Action: pagesHistoryHeadersChanged, To: "x"}); said !=
		"headers changed: none -> x" {
		t.Errorf("another shape: %q", said)
	}
}
