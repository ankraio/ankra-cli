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
		"Ankra does not check again by itself.",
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
