package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"

	"ankra/internal/client"
	"ankra/internal/pages/pagestest"
)

func pagesNetworksWrites(fake *pagestest.Server) int {
	writes := 0
	for _, request := range fake.Requests() {
		if strings.HasSuffix(request, "/networks") {
			writes++
		}
	}
	return writes
}

func TestPagesNetworksShowsTheListAndChangesNothing(t *testing.T) {
	fake := sharingFake(t)
	stdout, _, runError := runPages(t, fake, "", "networks", "docs")
	if runError != nil || !strings.Contains(stdout, "Opens from:  anywhere your organisation's Pages rules allow") ||
		strings.Contains(stdout, "both lists") {
		t.Fatalf("a site with no list: %v\n%s", runError, stdout)
	}
	fake.SetSiteNetworks("docs", "203.0.113.0/24", "2001:db8::/32")
	stdout, _, runError = runPages(t, fake, "", "networks", "docs")
	if runError != nil || !strings.Contains(stdout, "Opens from:  203.0.113.0/24, 2001:db8::/32") ||
		!strings.Contains(stdout, "a visitor has to be on both lists") {
		t.Fatalf("a site with a list: %v\n%s", runError, stdout)
	}
	stdout, _, runError = runPages(t, fake, "", "networks", "docs", "-o", "json")
	var document struct {
		Mode            string   `json:"mode"`
		AllowedNetworks []string `json:"allowed_networks"`
	}
	if decodeError := json.Unmarshal([]byte(stdout), &document); runError != nil || decodeError != nil ||
		len(document.AllowedNetworks) != 2 || document.Mode == "" {
		t.Errorf("json: %v, %v\n%s", runError, decodeError, stdout)
	}
	if writes := pagesNetworksWrites(fake); writes != 0 {
		t.Errorf("reading sent %d write(s)", writes)
	}
}

func TestPagesNetworksReplacesTheWholeListAfterAsking(t *testing.T) {
	fake := sharingFake(t)
	fake.SetSiteNetworks("docs", "192.0.2.0/24")

	_, _, declined := runPages(t, fake, "", "networks", "docs", "203.0.113.0/24")
	if exitCodeFor(declined) != exitUsage || !strings.Contains(declined.Error(),
		"Site docs opens from 192.0.2.0/24 now, and would open from 203.0.113.0/24. Everyone outside these networks is refused") {
		t.Fatalf("with no terminal and no --yes: %v", declined)
	}
	if pagesNetworksWrites(fake) != 0 {
		t.Fatal("a change nobody confirmed was sent")
	}

	stdout, _, runError := runPages(t, fake, "", "networks", "docs", "203.0.113.0/24,198.51.100.7", "2001:db8::/32", "--yes")
	want := []string{"203.0.113.0/24", "198.51.100.7/32", "2001:db8::/32"}
	if runError != nil || !slices.Equal(fake.SiteNetworks("docs"), want) {
		t.Fatalf("set: %v, networks = %v\n%s", runError, fake.SiteNetworks("docs"), stdout)
	}
	if !strings.Contains(stdout, "Opens from:  203.0.113.0/24, 198.51.100.7/32, 2001:db8::/32") {
		t.Errorf("stdout = %s", stdout)
	}
	written := pagesNetworksWrites(fake)
	stdout, _, runError = runPages(t, fake, "", "networks", "docs", "203.0.113.0/24,198.51.100.7,198.51.100.7/32,2001:DB8::/32")
	if runError != nil || pagesNetworksWrites(fake) != written || !strings.Contains(stdout,
		"Site docs opens from 203.0.113.0/24, 198.51.100.7/32, 2001:db8::/32 already; nothing was changed.") {
		t.Errorf("the list it has: %v\n%s", runError, stdout)
	}
}

// The question shows the list as it is saved, and is about the list the site
// has when it is answered: a change somebody else makes meanwhile is kept.
func TestPagesNetworksKeepsAChangeMadeWhileItAsks(t *testing.T) {
	fake := sharingFake(t)
	fake.SetSiteNetworks("docs", "192.0.2.0/24")
	whileAsking := func() {}
	previous := promptIsInteractive
	promptIsInteractive = func(io.Reader) bool { whileAsking(); return true }
	t.Cleanup(func() { promptIsInteractive = previous })

	_, stderr, runError := runPages(t, fake, "y\n", "networks", "docs", "198.51.100.7", "198.51.100.7/32")
	if runError != nil || !slices.Equal(fake.SiteNetworks("docs"), []string{"198.51.100.7/32"}) ||
		!strings.Contains(stderr, "and would open from 198.51.100.7/32.") {
		t.Fatalf("a change nobody raced: %v, networks = %v\n%s", runError, fake.SiteNetworks("docs"), stderr)
	}
	written := pagesNetworksWrites(fake)
	for name, meanwhile := range map[string]struct {
		change func()
		says   string
	}{
		"another list":       {func() { fake.SetSiteNetworks("docs", "203.0.113.0/24") }, "changed while the question was open"},
		"another audience":   {func() { fake.SetAccess("docs", client.PagesAccessPublic, false, "") }, "changed while the question was open"},
		"an audience unread": {func() { fake.SetAccess("docs", "", false, "") }, "could not be read again"},
	} {
		fake.SetSiteNetworks("docs", "198.51.100.0/24")
		fake.SetAccess("docs", client.PagesAccessOrganisation, false, "")
		whileAsking = meanwhile.change
		_, _, runError = runPages(t, fake, "y\n", "networks", "docs", "192.0.2.0/24")
		if exitCodeFor(runError) != exitError || !strings.Contains(runError.Error(), meanwhile.says) ||
			!strings.Contains(runError.Error(), "nothing was changed") || pagesNetworksWrites(fake) != written {
			t.Errorf("%s: %v, networks = %v", name, runError, fake.SiteNetworks("docs"))
		}
	}
	fake.SetAccess("docs", "", false, "")
	whileAsking = func() { fake.SetAccess("docs", client.PagesAccessPublic, false, "") }
	if _, _, runError = runPages(t, fake, "y\n", "networks", "docs", "192.0.2.0/24"); runError != nil {
		t.Errorf("an audience that was asked about as unknown: %v", runError)
	}
}

// A platform's answer without the list is never read as an empty one.
func TestPagesNetworksPrintsAListItWasNotAnsweredAsNotKnown(t *testing.T) {
	printed := new(bytes.Buffer)
	renderPagesNetworks(printed, "docs", &client.PagesSiteAccess{Mode: client.PagesAccessPublic})
	if !strings.Contains(printed.String(), "Opens from:  not known") {
		t.Errorf("printed %s", printed)
	}
}

func TestPagesNetworksClearSaysWhoCanOpenTheSiteThen(t *testing.T) {
	fake := sharingFake(t)
	fake.SetAccess("docs", client.PagesAccessPublic, false, "")
	fake.SetSiteNetworks("docs", "192.0.2.0/24")
	_, _, declined := runPages(t, fake, "", "networks", "docs", "--clear")
	if exitCodeFor(declined) != exitUsage || !strings.Contains(declined.Error(),
		"would open from anywhere your organisation's Pages rules allow. It is open to everyone with the address.") {
		t.Fatalf("clearing the list of a public site: %v", declined)
	}
	if _, _, runError := runPages(t, fake, "", "networks", "docs", "--clear", "--yes"); runError != nil ||
		len(fake.SiteNetworks("docs")) != 0 {
		t.Fatalf("clear: %v, networks = %v", runError, fake.SiteNetworks("docs"))
	}
	_, _, declined = runPages(t, fake, "", "networks", "docs", "0.0.0.0/0")
	if declined == nil || !strings.Contains(declined.Error(), "From inside them it is open to everyone with the address.") {
		t.Errorf("a list of a public site: %v", declined)
	}
	fake.SetSiteNetworks("docs", "192.0.2.0/24")
	fake.SetAccess("docs", client.PagesAccessOrganisation, false, "")
	_, _, declined = runPages(t, fake, "", "networks", "docs", "--clear")
	if declined == nil || strings.Contains(declined.Error(), "is open to") {
		t.Errorf("clearing opens nothing to the internet here: %v", declined)
	}
	fake.SetAccess("docs", "", false, "")
	_, _, declined = runPages(t, fake, "", "networks", "docs", "--clear")
	if declined == nil || !strings.Contains(declined.Error(), "Who can open it could not be read, so it may be open to everyone.") {
		t.Errorf("clearing the list of a site whose audience is not known: %v", declined)
	}
}

func TestPagesNetworksRefusals(t *testing.T) {
	fake := sharingFake(t)
	if _, _, ruleError := runPages(t, fake, "", "rules", "set", "networks", "192.0.2.0/24", "--yes"); ruleError != nil {
		t.Fatalf("setting the rule: %v", ruleError)
	}
	for name, refused := range map[string]struct {
		arguments []string
		says      string
	}{
		"both the list and --clear": {[]string{"docs", "192.0.2.0/24", "--clear"}, "not both"},
		"an empty argument":         {[]string{"docs", " , ", "--yes"}, "--clear"},
		"no network":                {[]string{"docs", "office", "--yes"}, `"office" is not a network such as 203.0.113.0/24`},
		"an address of one link":    {[]string{"docs", "fe80::1%eth0", "--yes"}, "is not a network such as"},
		"bits past the prefix":      {[]string{"docs", "192.0.2.7/24", "--yes"}, "the network is 192.0.2.0/24"},
		"a list outside the rule's": {[]string{"docs", "203.0.113.0/24", "--yes"}, "nobody could open the site"},
	} {
		_, _, runError := runPages(t, fake, "", append([]string{"networks"}, refused.arguments...)...)
		if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), refused.says) {
			t.Errorf("%s: %v (exit %d)", name, runError, exitCodeFor(runError))
		}
	}
	if _, _, runError := runPages(t, fake, "", "networks", "nowhere"); exitCodeFor(runError) != exitNotFound {
		t.Errorf("a site that is not there: %v", runError)
	}
	if networks := fake.SiteNetworks("docs"); len(networks) != 0 {
		t.Errorf("a refused change was saved: %v", networks)
	}
}

// A platform that leaves the list out holds the site to none, and has no
// route to set one: that is said, never read as an empty list.
func TestPagesNetworksOnAPlatformWithoutThemSaysSo(t *testing.T) {
	fake := sharingFake(t)
	fake.LackSiteNetworks()
	for _, arguments := range [][]string{{"docs"}, {"docs", "192.0.2.0/24", "--yes"}} {
		stdout, _, runError := runPages(t, fake, "", append([]string{"networks"}, arguments...)...)
		if stdout != "" || exitCodeFor(runError) != exitError ||
			!strings.Contains(runError.Error(), "cannot hold a site to networks of its own yet") {
			t.Errorf("%v: stdout %q, %v", arguments, stdout, runError)
		}
	}
	if stdout, _, runError := runPages(t, fake, "", "access", "docs", "-o", "json"); runError != nil ||
		strings.Contains(stdout, "allowed_networks") {
		t.Errorf("access: %v\n%s", runError, stdout)
	}
}

func TestPagesRulesNameTheSitesTheirNetworksLeaveOpenToNobody(t *testing.T) {
	fake := sharingFake(t)
	fake.SetSiteNetworks("docs", "203.0.113.0/24")
	stdout, _, runError := runPages(t, fake, "", "rules", "set", "networks", "192.0.2.0/24", "--dry-run")
	line := "1 site(s) nobody can open, because no address is in both their own networks and the rule's:\n" +
		"  - site docs opens only from 203.0.113.0/24; change its list with 'ankra pages networks docs'\n"
	if runError != nil || !strings.Contains(stdout, line) || strings.Contains(stdout, "Nothing breaks") ||
		strings.Contains(stdout, "these would break the rules") {
		t.Fatalf("dry run: %v\n%s", runError, stdout)
	}
	_, _, declined := runPages(t, fake, "", "rules", "set", "networks", "192.0.2.0/24")
	if exitCodeFor(declined) != exitUsage || !strings.Contains(declined.Error(),
		"1 site(s) list networks of their own that share no address with these, so nobody could open them: docs.") {
		t.Errorf("the question: %v", declined)
	}
	if _, _, setError := runPages(t, fake, "", "rules", "set", "networks", "192.0.2.0/24", "--yes"); setError != nil {
		t.Fatalf("set: %v", setError)
	}
	if stdout, _, readError := runPages(t, fake, "", "rules"); readError != nil || !strings.Contains(stdout, line) {
		t.Errorf("the rules as they stand: %v\n%s", readError, stdout)
	}
	// docs is closed already, so a change of another rule is not why.
	if _, _, asked := runPages(t, fake, "", "rules", "set", "guest_longest_days", "30"); asked == nil ||
		strings.Contains(asked.Error(), "nobody could open them") {
		t.Errorf("another rule's question: %v", asked)
	}
	many := make([]client.PagesClosedSite, 12)
	for index := range many {
		many[index].Name = "site"
	}
	if said := pagesClosedSentence(many); !strings.Contains(said, "12 site(s)") ||
		!strings.HasSuffix(said, "site, and 2 more.") {
		t.Errorf("many: %s", said)
	}
}

// Who can open a site is never said without the networks it is held to.
func TestPagesAccessAndDeploySayTheNetworksASiteOpensFrom(t *testing.T) {
	fake := sharingFake(t)
	stdout, _, runError := runPages(t, fake, "", "access", "docs")
	if runError != nil || strings.Contains(stdout, "Networks:") {
		t.Fatalf("a site with no list: %v\n%s", runError, stdout)
	}
	fake.SetSiteNetworks("docs", "203.0.113.0/24", "2001:db8::/32")
	stdout, _, runError = runPages(t, fake, "", "access", "docs")
	if runError != nil || !strings.Contains(stdout, "Networks:  opens only from 203.0.113.0/24, 2001:db8::/32\n") {
		t.Fatalf("a site with a list: %v\n%s", runError, stdout)
	}
	stdout, _, runError = runPages(t, fake, "", "sharing", "docs")
	if runError != nil || !strings.Contains(stdout, "Networks:  opens only from 203.0.113.0/24, 2001:db8::/32\n") {
		t.Fatalf("the sharing of a site with a list: %v\n%s", runError, stdout)
	}
	stdout, _, runError = runPages(t, fake, "", "access", "docs", "organisation")
	if runError != nil || !strings.Contains(stdout, "Networks:  opens only from 203.0.113.0/24, 2001:db8::/32\n") {
		t.Fatalf("a change of who opens it: %v\n%s", runError, stdout)
	}
	_, _, asked := runPages(t, fake, "", "access", "docs", "public")
	if asked == nil || !strings.Contains(asked.Error(), " It opens only from 203.0.113.0/24, 2001:db8::/32.") {
		t.Fatalf("the question before it opens to everyone: %v", asked)
	}
	root := writePagesSite(t, "docs", map[string]string{"index.html": "<h1>docs</h1>"})
	stdout, stderr, runError := runPages(t, fake, "", "deploy", root, "--site", "docs")
	if runError != nil || !strings.Contains(stdout+stderr, " It opens only from 203.0.113.0/24, 2001:db8::/32.") {
		t.Fatalf("a deploy: %v\n%s\n%s", runError, stdout, stderr)
	}
}
