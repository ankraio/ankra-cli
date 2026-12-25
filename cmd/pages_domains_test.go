package cmd

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"ankra/internal/client"
	"ankra/internal/pages/pagestest"
)

func pagesDomainRequests(fake *pagestest.Server) []string {
	var requests []string
	for _, request := range fake.Requests() {
		if strings.Contains(request, "/domains") {
			requests = append(requests, request)
		}
	}
	return requests
}

func TestPagesDomainsAddPrintsTheRecordsToCreateValueByValue(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.EnableCustomDomains()

	stdout, stderr, runError := runPages(t, fake, "", "domains", "add", "docs", "www.example.com")
	if runError != nil {
		t.Fatalf("add: %v\n%s%s", runError, stdout, stderr)
	}
	for _, want := range []string{
		"Added www.example.com to site docs. It serves nothing until its DNS records are found.",
		"1. TXT record: proves your organisation controls the hostname",
		"   Name:  _ankra-pages.www.example.com\n",
		"   Value: ankra-pages-verification=" + pagestest.DomainToken("www.example.com") + "\n",
		"2. CNAME record: sends the hostname to the site",
		"   Name:  www.example.com\n",
		"   Value: docs." + pagestest.Domain + "\n",
		"run: ankra pages domains verify docs www.example.com",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "ALIAS") {
		t.Errorf("a subdomain was given the apex advice:\n%s", stdout)
	}
	if statuses := fake.CustomDomains("docs"); statuses["www.example.com"] != client.PagesCustomDomainPending {
		t.Errorf("domains = %v", statuses)
	}
}

func TestPagesDomainsAddOfAnApexDomainExplainsTheAliasRecord(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.EnableCustomDomains()

	stdout, _, runError := runPages(t, fake, "", "domains", "add", "docs", "example.com")
	if runError != nil {
		t.Fatalf("add: %v", runError)
	}
	if !strings.Contains(stdout, "2. ALIAS record: sends the hostname to the site") ||
		!strings.Contains(stdout, "example.com is an apex domain, which cannot carry a CNAME") {
		t.Errorf("stdout = %s", stdout)
	}
}

func TestPagesDomainsAddSendsAnInternationalisedHostnameInItsXNForm(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.EnableCustomDomains()

	stdout, stderr, runError := runPages(t, fake, "", "domains", "add", "docs", "Bücher.example")
	if runError != nil {
		t.Fatalf("add: %v\n%s%s", runError, stdout, stderr)
	}
	if bodies := fake.DomainBodies(); len(bodies) != 1 || bodies[0]["hostname"] != "xn--bcher-kva.example" {
		t.Errorf("bodies = %v", bodies)
	}
	if !strings.Contains(stderr, "Sending Bücher.example as xn--bcher-kva.example, its xn-- form.") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestPagesDomainsAddFoldsFullwidthLettersAsBrowsersDo(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.EnableCustomDomains()

	stdout, stderr, runError := runPages(t, fake, "", "domains", "add", "docs", "ｗｗｗ.example.com")
	if runError != nil {
		t.Fatalf("add: %v\n%s%s", runError, stdout, stderr)
	}
	if bodies := fake.DomainBodies(); len(bodies) != 1 || bodies[0]["hostname"] != "www.example.com" {
		t.Errorf("bodies = %v", bodies)
	}
	if !strings.Contains(stderr, "Sending ｗｗｗ.example.com as www.example.com.\n") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestPagesDomainsAddSaysXNFormOnlyForALabelItEncoded(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.EnableCustomDomains()

	stdout, stderr, runError := runPages(t, fake, "", "domains", "add", "docs", "ｗｗｗ.xn--bcher-kva.example")
	if runError != nil {
		t.Fatalf("add: %v\n%s%s", runError, stdout, stderr)
	}
	if bodies := fake.DomainBodies(); len(bodies) != 1 || bodies[0]["hostname"] != "www.xn--bcher-kva.example" {
		t.Errorf("bodies = %v", bodies)
	}
	if !strings.Contains(stderr, "Sending ｗｗｗ.xn--bcher-kva.example as www.xn--bcher-kva.example.\n") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestPagesDomainsAddRefusesANonASCIILabelAlreadyInItsXNForm(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.EnableCustomDomains()

	_, _, runError := runPages(t, fake, "", "domains", "add", "docs", "xn--bü.example")
	if runError == nil || exitCodeFor(runError) != exitUsage {
		t.Fatalf("add = %v, want a usage refusal", runError)
	}
	if bodies := fake.DomainBodies(); len(bodies) != 0 {
		t.Errorf("a refused hostname was sent: %v", bodies)
	}
}

func TestPagesDomainsAddWithJSONOutputPrintsThePlatformsDocument(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.EnableCustomDomains()

	stdout, _, runError := runPages(t, fake, "", "domains", "add", "docs", "www.example.com", "-o", "json")
	if runError != nil {
		t.Fatalf("add: %v", runError)
	}
	var document map[string]any
	if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", decodeError, stdout)
	}
	if records, _ := document["dns_records"].([]any); document["status"] != "pending" || len(records) != 2 ||
		document["verified_at"] != nil {
		t.Errorf("document = %v", document)
	}
}

func TestPagesDomainsSayInWordsWhenCustomDomainsAreOff(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")

	_, _, runError := runPages(t, fake, "", "domains", "add", "docs", "www.example.com")
	if runError == nil || !strings.Contains(runError.Error(), "Custom domains are not available on this platform yet") ||
		exitCodeFor(runError) != exitError {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}

	older := pagestest.New(t)
	older.AddSite("docs")
	older.LackDomainRoutes()
	_, _, olderError := runPages(t, older, "", "domains", "list", "docs")
	if olderError == nil || !strings.Contains(olderError.Error(), "Custom domains are not available on this platform yet") ||
		strings.Contains(olderError.Error(), "Pages is not available") {
		t.Fatalf("older platform: %v", olderError)
	}
}

func TestPagesDomainsListShowsEachStatusAndWhatTheLastCheckFound(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.EnableCustomDomains()
	fake.AddCustomDomain("docs", "docs.example.com", true)
	fake.AddCustomDomain("docs", "www.example.com", false)
	if _, _, verifyError := runPages(t, fake, "", "domains", "verify", "docs", "www.example.com"); exitCodeFor(verifyError) != exitWaiting {
		t.Fatalf("verify: %v", verifyError)
	}

	stdout, _, runError := runPages(t, fake, "", "domains", "list", "docs")
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	for _, want := range []string{"HOSTNAME", "LAST CHECKED", "docs.example.com", "verified", "www.example.com", "pending",
		"No TXT record _ankra-pages.www.example.com"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}
}

func TestPagesDomainsListOfASiteWithNoneSaysHowToAddOne(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.ReportCustomDomainsSwitch()
	fake.EnableCustomDomains()

	stdout, _, runError := runPages(t, fake, "", "domains", "list", "docs")
	if runError != nil || !strings.Contains(stdout, "ankra pages domains add docs <hostname>") {
		t.Fatalf("list: %v\n%s", runError, stdout)
	}

	off := pagestest.New(t)
	off.AddSite("docs")
	off.ReportCustomDomainsSwitch()
	stdout, _, runError = runPages(t, off, "", "domains", "list", "docs")
	if runError != nil || strings.TrimSpace(stdout) != "Custom domains are not available on this platform yet." {
		t.Fatalf("list with custom domains off: %v\n%s", runError, stdout)
	}
}

func TestPagesDomainsVerifyOfAPendingHostnameSaysWhatTheCheckFoundAndWaits(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.EnableCustomDomains()
	fake.AddCustomDomain("docs", "www.example.com", false)

	stdout, _, runError := runPages(t, fake, "", "domains", "verify", "docs", "www.example.com")
	if exitCodeFor(runError) != exitWaiting {
		t.Fatalf("error = %v (exit %d), want waiting", runError, exitCodeFor(runError))
	}
	for _, want := range []string{
		"www.example.com is pending: the check did not find every record it needs.",
		"  - No TXT record _ankra-pages.www.example.com with the value ankra-pages-verification=",
		"  - www.example.com does not resolve. Point it at docs." + pagestest.Domain + " with a CNAME record.",
		"   Value: ankra-pages-verification=" + pagestest.DomainToken("www.example.com"),
		"DNS changes can take a few minutes to appear.",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}
	if statuses := fake.CustomDomains("docs"); statuses["www.example.com"] != client.PagesCustomDomainPending {
		t.Errorf("domains = %v", statuses)
	}
}

func TestPagesDomainsVerifyWithJSONOutputPrintsTheRefusalDocumentAndWaits(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.EnableCustomDomains()
	fake.AddCustomDomain("docs", "www.example.com", false)

	stdout, _, runError := runPages(t, fake, "", "domains", "verify", "docs", "www.example.com", "-o", "json")
	if exitCodeFor(runError) != exitWaiting {
		t.Fatalf("error = %v (exit %d), want waiting", runError, exitCodeFor(runError))
	}
	var document map[string]any
	if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", decodeError, stdout)
	}
	if missing, _ := document["missing"].([]any); document["code"] != client.PagesCodeDomainNotVerified || len(missing) != 2 {
		t.Errorf("document = %v", document)
	}
}

func TestPagesDomainsVerifyAttachesAHostnameWhoseRecordsAreInPlace(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.EnableCustomDomains()
	fake.AddCustomDomain("docs", "www.example.com", false)
	fake.PublishRecords("www.example.com")

	stdout, _, runError := runPages(t, fake, "", "domains", "verify", "docs", "www.example.com")
	if runError != nil {
		t.Fatalf("verify: %v", runError)
	}
	if strings.TrimSpace(stdout) != "www.example.com is verified: it serves site docs at https://www.example.com" {
		t.Errorf("stdout = %q", stdout)
	}
	if statuses := fake.CustomDomains("docs"); statuses["www.example.com"] != client.PagesCustomDomainVerified {
		t.Errorf("domains = %v", statuses)
	}
}

func TestPagesDomainsListSaysWhereEachHostnameStands(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("handbook")
	fake.EnableCustomDomains()
	retryAt := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	for hostname, fields := range map[string]map[string]any{
		"www.example.com": {"state": client.PagesCustomDomainServing},
		"dns.example.com": {"state": client.PagesCustomDomainWaitingForDNS, "last_checked_at": "2026-12-24T09:00:00Z",
			"last_check_message": "dns.example.com does not resolve.", "next_check_at": "2026-12-24T10:00:00Z"},
		"elsewhere.example.com":   {"state": client.PagesCustomDomainPointsElsewhere},
		"taken.example.com":       {"state": client.PagesCustomDomainTaken},
		"certificate.example.com": {"state": client.PagesCustomDomainGettingCertificate},
		"refused.example.com": {"state": client.PagesCustomDomainNoCertificate, "certificate_problem": "Its CAA record names another authority.",
			"certificate_retry_at": retryAt},
		"overdue.example.com": {"state": client.PagesCustomDomainNoCertificate, "certificate_problem": "The authority was busy.",
			"certificate_retry_at": "2026-01-01T00:00:00Z"},
		"later.example.com": {"state": "some_new_state"},
	} {
		fake.AddCustomDomain("handbook", hostname, true)
		fake.AnswerDomain("handbook", hostname, fields)
	}

	stdout, _, runError := runPages(t, fake, "", "domains", "list", "handbook")
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	for _, want := range []string{"serving", "waiting for DNS", "points elsewhere", "used by another site", "getting a certificate",
		"no certificate", "some new state",
		"dns.example.com\n  Last checked at 2026-12-24T09:00:00Z: dns.example.com does not resolve. Ankra looks again by itself at 2026-12-24T10:00:00Z.",
		"refused.example.com\n  Its CAA record names another authority. Ankra asks for a certificate again after " + retryAt + ".",
		"overdue.example.com\n  The authority was busy. Ankra asks for a certificate again soon.",
		"certificate.example.com\n  Its certificate is on its way"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "www.example.com\n") {
		t.Errorf("a hostname that needs nothing has a note:\n%s", stdout)
	}
}

func TestPagesDomainsVerifySaysWhereAVerifiedHostnameStands(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		fields map[string]any
		code   int
		want   []string
	}{
		{"serving", map[string]any{"state": client.PagesCustomDomainServing}, exitOK,
			[]string{"www.example.com is verified: it serves site handbook at https://www.example.com"}},
		{"its ownership record went missing", map[string]any{"state": client.PagesCustomDomainServing,
			"last_checked_at": "2026-12-24T09:00:00Z", "last_check_message": "The ownership record is gone."}, exitOK,
			[]string{"it serves site handbook at", "The ownership record is gone."}},
		{"no certificate yet", map[string]any{"state": client.PagesCustomDomainGettingCertificate}, exitWaiting,
			[]string{"does not serve it yet. Its certificate is on its way"}},
		{"a refused certificate", map[string]any{"state": client.PagesCustomDomainNoCertificate,
			"certificate_problem": "Its CAA record names another authority."}, exitWaiting,
			[]string{"does not serve it yet. Its CAA record names another authority."}},
		{"a state this version does not know", map[string]any{"state": "some_new_state"}, exitWaiting,
			[]string{"does not serve site handbook now (some new state)"}},
		{"a platform that answers no state", map[string]any{}, exitOK, []string{"it serves site handbook at"}},
		{"moved away", map[string]any{"state": client.PagesCustomDomainPointsElsewhere, "last_checked_at": "2026-12-24T09:00:00Z",
			"last_check_message": "www.example.com points elsewhere.",
			"dns_records": []map[string]string{
				{"type": "TXT", "name": "_ankra-pages.www.example.com", "value": "proof", "purpose": "ownership", "found_status": "found"},
				{"type": "CNAME", "name": "www.example.com", "value": "handbook." + pagestest.Domain, "purpose": "routing",
					"found_status": "different", "found_value": "shop.example.net"}}}, exitWaiting,
			[]string{"does not serve site handbook now (points elsewhere)", "www.example.com points elsewhere.",
				"Create these DNS records", "   Found: in place", "   Found: shop.example.net instead"}},
	} {
		fake := pagestest.New(t)
		fake.AddSite("handbook")
		fake.EnableCustomDomains()
		fake.AddCustomDomain("handbook", "www.example.com", true)
		fake.AnswerDomain("handbook", "www.example.com", testCase.fields)
		stdout, _, runError := runPages(t, fake, "", "domains", "verify", "handbook", "www.example.com")
		if exitCodeFor(runError) != testCase.code {
			t.Errorf("%s: %v (exit %d), want exit %d", testCase.name, runError, exitCodeFor(runError), testCase.code)
		}
		for _, want := range testCase.want {
			if !strings.Contains(stdout, want) {
				t.Errorf("%s: stdout lacks %q:\n%s", testCase.name, want, stdout)
			}
		}
		document, _, structuredError := runPages(t, fake, "", "domains", "verify", "handbook", "www.example.com", "-o", "json")
		if exitCodeFor(structuredError) != testCase.code || !strings.Contains(document, `"hostname": "www.example.com"`) {
			t.Errorf("%s: -o json = %v (exit %d), want exit %d:\n%s", testCase.name, structuredError,
				exitCodeFor(structuredError), testCase.code, document)
		}
	}
}

// A hostname another site was verified with waits for that site to give it up:
// a waiting state, and a document of its own as structured output.
func TestPagesDomainsVerifyOfAHostnameAnotherSiteUses(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("handbook")
	fake.EnableCustomDomains()
	fake.AddCustomDomain("handbook", "www.example.com", false)
	fake.AnswerDomain("handbook", "www.example.com", map[string]any{"state": client.PagesCustomDomainTaken})
	stdout, _, runError := runPages(t, fake, "", "domains", "verify", "handbook", "www.example.com")
	if exitCodeFor(runError) != exitWaiting || stdout != "" || !strings.Contains(runError.Error(), "another Ankra Pages site") {
		t.Errorf("verify = %v (exit %d):\n%s", runError, exitCodeFor(runError), stdout)
	}
	document, _, structuredError := runPages(t, fake, "", "domains", "verify", "handbook", "www.example.com", "-o", "json")
	if exitCodeFor(structuredError) != exitWaiting || !strings.Contains(document, client.PagesCodeDomainTaken) {
		t.Errorf("verify -o json = %v (exit %d):\n%s", structuredError, exitCodeFor(structuredError), document)
	}
}

// The platform gives a check no time when it could not read every record.
func TestPagesDomainNoteOfACheckWithNoTimeNamesNone(t *testing.T) {
	domain := client.PagesCustomDomain{State: client.PagesCustomDomainWaitingForDNS,
		LastCheckMessage: "Not every record could be read this time."}
	if note := pagesDomainNote(domain, true); note != domain.LastCheckMessage {
		t.Errorf("the note reads %q, want %q", note, domain.LastCheckMessage)
	}
	domain.LastCheckedAt = "2026-12-24T09:00:00Z"
	if note := pagesDomainNote(domain, true); note != "Last checked at 2026-12-24T09:00:00Z: "+domain.LastCheckMessage {
		t.Errorf("with a time the note reads %q", note)
	}
}

// With custom domains switched off nothing goes on by itself, so no hostname's
// note says that it does.
func TestPagesDomainNotePromisesNothingWhileCustomDomainsAreOff(t *testing.T) {
	retryAt := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	for _, domain := range []client.PagesCustomDomain{
		{State: client.PagesCustomDomainWaitingForDNS, LastCheckedAt: "2026-12-24T09:00:00Z", LastCheckMessage: "It does not resolve.",
			NextCheckAt: retryAt},
		{State: client.PagesCustomDomainNoCertificate, CertificateProblem: "The authority was busy.", CertificateRetryAt: retryAt},
		{State: client.PagesCustomDomainGettingCertificate},
	} {
		if on, off := pagesDomainNote(domain, true), pagesDomainNote(domain, false); off == on || strings.Contains(off, "Ankra") {
			t.Errorf("%s: the note reads %q with custom domains off and %q with them on", domain.State, off, on)
		}
	}
}

func TestPagesDomainsPrimaryShowsSetsAndClearsTheChoice(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("handbook")
	fake.EnableCustomDomains()
	for hostname, state := range map[string]string{"www.example.com": client.PagesCustomDomainServing,
		"example.com": client.PagesCustomDomainServing, "new.example.com": client.PagesCustomDomainGettingCertificate} {
		fake.AddCustomDomain("handbook", hostname, true)
		fake.AnswerDomain("handbook", hostname, map[string]any{"state": state})
	}
	for _, step := range []struct {
		arguments []string
		code      int
		want      string
		primary   string
	}{
		{[]string{"handbook"}, exitOK, "has no primary domain", ""},
		{[]string{"handbook", "--clear"}, exitOK, "has no primary domain", ""},
		{[]string{"handbook", "new.example.com"}, exitWaiting, "ankra pages domains list handbook", ""},
		{[]string{"handbook", "WWW.example.com"}, exitOK, "are sent to www.example.com from now on", "www.example.com"},
		{[]string{"handbook", "example.com"}, exitOK, "are sent to example.com from now on", "example.com"},
		{[]string{"handbook"}, exitOK, "other addresses are sent to example.com.", "example.com"},
		{[]string{"handbook", "-o", "json"}, exitOK, `"hostname": "example.com"`, "example.com"},
		{[]string{"handbook", "example.com", "--clear"}, exitUsage, "not both", "example.com"},
		{[]string{"handbook", "missing.example.com"}, exitNotFound, "no such custom domain", "example.com"},
		{[]string{"..", "example.com"}, exitUsage, "", "example.com"},
		{[]string{"handbook", "--clear"}, exitOK, "are not sent to example.com any more", ""},
		{[]string{"handbook", "--clear", "-o", "json"}, exitOK, `"hostname": null`, ""},
	} {
		stdout, _, runError := runPages(t, fake, "", append([]string{"domains", "primary"}, step.arguments...)...)
		said := stdout
		if runError != nil {
			said += runError.Error()
		}
		if exitCodeFor(runError) != step.code || !strings.Contains(said, step.want) || fake.PrimaryDomain("handbook") != step.primary {
			t.Errorf("%v = exit %d, primary %q, want exit %d, primary %q and %q:\n%s", step.arguments, exitCodeFor(runError),
				fake.PrimaryDomain("handbook"), step.code, step.primary, step.want, said)
		}
	}
}

// A chosen hostname that stopped serving sends nobody on, and the command says
// so instead of naming it as where visitors land.
func TestPagesDomainsPrimaryOfAHostnameThatStoppedServing(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("handbook")
	fake.EnableCustomDomains()
	fake.AddCustomDomain("handbook", "www.example.com", true)
	fake.AnswerDomain("handbook", "www.example.com", map[string]any{"state": client.PagesCustomDomainServing})
	if _, _, setError := runPages(t, fake, "", "domains", "primary", "handbook", "www.example.com"); setError != nil {
		t.Fatalf("primary: %v", setError)
	}
	fake.AnswerDomain("handbook", "www.example.com", map[string]any{"state": client.PagesCustomDomainPointsElsewhere})
	stdout, _, runError := runPages(t, fake, "", "domains", "primary", "handbook")
	if runError != nil || !strings.Contains(stdout, "does not serve the site now (points elsewhere)") {
		t.Fatalf("primary = %v:\n%s", runError, stdout)
	}
}

func TestPagesDomainsVerifyOfAnUnclaimedHostnameIsNotFound(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.EnableCustomDomains()

	_, _, runError := runPages(t, fake, "", "domains", "verify", "docs", "www.example.com")
	if exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "ankra pages domains list docs") {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestPagesDomainsRemoveAsksFirstAndNeedsYesWithoutATerminal(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.AddCustomDomain("docs", "www.example.com", true)

	pagesPromptIsInteractive(t, false)
	_, _, refusedError := runPages(t, fake, "", "domains", "remove", "docs", "www.example.com")
	if exitCodeFor(refusedError) != exitUsage || !strings.Contains(refusedError.Error(), "--yes") ||
		len(pagesDomainRequests(fake)) != 0 {
		t.Fatalf("no terminal: %v (exit %d), requests %v", refusedError, exitCodeFor(refusedError), pagesDomainRequests(fake))
	}

	pagesPromptIsInteractive(t, true)
	_, stderr, declinedError := runPages(t, fake, "n\n", "domains", "remove", "docs", "www.example.com")
	if exitCodeFor(declinedError) != exitCancelled || len(fake.CustomDomains("docs")) != 1 ||
		!strings.Contains(stderr, "stops serving the site at once") {
		t.Fatalf("declined: %v (exit %d)\n%s", declinedError, exitCodeFor(declinedError), stderr)
	}

	stdout, _, runError := runPages(t, fake, "", "domains", "remove", "docs", "www.example.com", "--yes")
	if runError != nil || len(fake.CustomDomains("docs")) != 0 ||
		!strings.Contains(stdout, "Removed www.example.com from site docs.") {
		t.Fatalf("remove --yes: %v\n%s", runError, stdout)
	}
}

// A domain an earlier CLI claimed for ｗｗｗ.example.com was sent as
// xn--8i7caa.example.com, a label UTS #46 refuses: verify and remove still
// name it as the platform holds it (ankra-pwj130.93.13).
func TestPagesDomainsVerifyAndRemoveTakeADomainAnEarlierCLIClaimed(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.EnableCustomDomains()
	fake.AddCustomDomain("docs", "xn--8i7caa.example.com", false)
	fake.PublishRecords("xn--8i7caa.example.com")

	stdout, stderr, verifyError := runPages(t, fake, "", "domains", "verify", "docs", "XN--8I7CAA.example.com")
	if verifyError != nil || !strings.Contains(stdout, "xn--8i7caa.example.com is verified") {
		t.Fatalf("verify: %v\n%s%s", verifyError, stdout, stderr)
	}
	stdout, stderr, removeError := runPages(t, fake, "", "domains", "remove", "docs", "xn--8i7caa.example.com", "--yes")
	if removeError != nil || len(fake.CustomDomains("docs")) != 0 ||
		!strings.Contains(stdout, "Removed xn--8i7caa.example.com from site docs.") {
		t.Fatalf("remove: %v\n%s%s", removeError, stdout, stderr)
	}

	_, _, addError := runPages(t, fake, "", "domains", "add", "docs", "xn--8i7caa.example.com")
	if exitCodeFor(addError) != exitUsage {
		t.Errorf("add of the old form = %v, want a usage refusal", addError)
	}
}

func TestPagesListAndGetShowServedBytesAndNeverZeroForUnmeasured(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.AddSite("handbook")
	fake.SetSiteTransfer("docs", 1536, 3<<20)

	stdout, _, runError := runPages(t, fake, "", "list")
	if runError != nil || !strings.Contains(stdout, "SERVED THIS MONTH") || !strings.Contains(stdout, "1.5 KiB") ||
		!strings.Contains(stdout, "not measured") {
		t.Fatalf("list: %v\n%s", runError, stdout)
	}

	stdout, _, runError = runPages(t, fake, "", "get", "docs")
	if runError != nil ||
		!strings.Contains(stdout, "Served:  1.5 KiB this month (December 2026, so far), 3.0 MiB last month (November 2026)") {
		t.Fatalf("get docs: %v\n%s", runError, stdout)
	}
	stdout, _, runError = runPages(t, fake, "", "get", "handbook")
	if runError != nil || !strings.Contains(stdout, "Served:  not measured") || strings.Contains(stdout, "0 B") {
		t.Fatalf("get handbook: %v\n%s", runError, stdout)
	}
}

func TestPagesDeployToAHeldNameSaysUntilWhenInWords(t *testing.T) {
	fake := pagestest.New(t)
	fake.HoldName("docs", time.Date(2027, 1, 9, 10, 30, 0, 0, time.UTC))
	root := writePagesSite(t, "site", map[string]string{"index.html": "<h1>hi</h1>"})

	_, _, runError := runPages(t, fake, "", "deploy", root, "--site", "docs")
	if runError == nil || exitCodeFor(runError) != exitUsage ||
		runError.Error() != "docs was deleted by another organisation and stays theirs until 9 January 2027 10:30 UTC. Choose another name" {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
	if fake.HasSite("docs") {
		t.Error("a held name was given a site")
	}
}
