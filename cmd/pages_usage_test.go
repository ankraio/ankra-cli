package cmd

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
	"ankra/internal/pages/pagestest"
)

func TestPagesUsageShowsTheOrganisationAgainstItsLimits(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.AddSite("handbook")
	fake.HoldBlob(bytes.Repeat([]byte("a"), 3<<20))
	fake.ReportTransfer(5 << 20)

	stdout, stderr, runError := runPages(t, fake, "", "usage")
	if runError != nil {
		t.Fatalf("usage: %v\n%s%s", runError, stdout, stderr)
	}
	want := map[string][]string{
		"Live sites":              {"2", "25", "8%"},
		"Stored":                  {"3.0 MiB", "10 GiB", "<1%"},
		"Served in December 2026": {"5.0 MiB", "-", "-"},
		"One deployment":          {"-", "1.0 GiB", "-"},
	}
	for label, cells := range want {
		if got := pagesUsageRow(stdout, label); strings.Join(got, "|") != strings.Join(cells, "|") {
			t.Errorf("row %q = %q, want %q\n%s", label, got, cells, stdout)
		}
	}
	if strings.Contains(stdout, "unknown") {
		t.Errorf("reported transfer printed as unknown\n%s", stdout)
	}
}

// pagesUsageRow answers the cells after the label in the table row that
// starts with it, trimmed; nil when no row does.
func pagesUsageRow(output string, label string) []string {
	for _, line := range strings.Split(output, "\n") {
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "│"), "│")
		if len(cells) < 2 || strings.TrimSpace(cells[0]) != label {
			continue
		}
		var values []string
		for _, cell := range cells[1:] {
			values = append(values, strings.TrimSpace(cell))
		}
		return values
	}
	return nil
}

// Transfer no edge reports is not known, which is not zero: the platform
// answers null, and the table must not print it as 0 B.
func TestPagesUsageSaysServedBytesAreUnknownWhenNoEdgeReports(t *testing.T) {
	unreported := pagestest.New(t)
	stdout, _, runError := runPages(t, unreported, "", "usage")
	if runError != nil {
		t.Fatalf("usage: %v\n%s", runError, stdout)
	}
	if served := pagesUsageRow(stdout, "Served in December 2026"); len(served) == 0 || served[0] != "unknown" ||
		!strings.Contains(stdout, "no Pages edge on this platform reports") {
		t.Errorf("unreported transfer not shown as unknown\n%s", stdout)
	}

	reportedNothing := pagestest.New(t)
	reportedNothing.ReportTransfer(0)
	stdout, _, runError = runPages(t, reportedNothing, "", "usage")
	if runError != nil {
		t.Fatalf("usage: %v\n%s", runError, stdout)
	}
	if served := pagesUsageRow(stdout, "Served in December 2026"); len(served) == 0 || served[0] != "0 B" ||
		strings.Contains(stdout, "unknown") {
		t.Errorf("zero reported transfer not shown as 0 B\n%s", stdout)
	}
}

func TestPagesUsageWithJSONOutputPrintsThePlatformsDocument(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")

	stdout, stderr, runError := runPages(t, fake, "", "usage", "-o", "json")
	if runError != nil {
		t.Fatalf("usage: %v\n%s%s", runError, stdout, stderr)
	}
	var document map[string]any
	if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", decodeError, stdout)
	}
	transfer, hasTransfer := document["transfer_bytes"]
	if document["sites_used"] != float64(1) || document["sites_limit"] != float64(pagestest.SitesLimit) ||
		document["site_domain"] != pagestest.Domain || !hasTransfer || transfer != nil ||
		document["transfer_month"] != "2026-12-01T00:00:00Z" {
		t.Errorf("document = %v", document)
	}
}

func TestPagesUsageRefusesACallerHeldToOneProject(t *testing.T) {
	fake := pagestest.New(t)
	fake.ConfineToProject()

	stdout, _, runError := runPages(t, fake, "", "usage")
	if exitCodeFor(runError) != exitForbidden || !strings.Contains(runError.Error(), "not pinned to a project") {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
	if stdout != "" {
		t.Errorf("a refusal printed on stdout: %q", stdout)
	}
}

func TestPagesUsageShareRoundsDownAndNeverHidesUsage(t *testing.T) {
	cases := []struct {
		used  int64
		limit int64
		want  string
	}{
		{0, 25, "0%"},
		{2, 25, "8%"},
		{24, 25, "96%"},
		{25, 25, "100%"},
		{1, 10 << 30, "<1%"},
		{(10 << 30) - 1, 10 << 30, "99%"},
		{3, 0, "-"},
	}
	for _, testCase := range cases {
		if got := pagesUsageShare(testCase.used, testCase.limit); got != testCase.want {
			t.Errorf("pagesUsageShare(%d, %d) = %q, want %q", testCase.used, testCase.limit, got, testCase.want)
		}
	}
}

// The platform tells nobody what a site limited to named people served, which
// is neither unmeasured nor zero.
func TestPagesTransferOfASiteLimitedToNamedPeopleIsNotShown(t *testing.T) {
	fake := pagestest.New(t)
	fake.EnableSharing()
	fake.AddSite("handbook")
	fake.AddSite("board")
	fake.SetSiteTransfer("handbook", 1536, 0)
	fake.SetSiteTransfer("board", 1536, 0)
	fake.ReportTransfer(1536)
	stdout, _, runError := runPages(t, fake, "", "usage")
	if runError != nil || strings.Contains(stdout, "leave out") {
		t.Errorf("usage with no limited site: %v\n%s", runError, stdout)
	}
	fake.SetAccess("board", client.PagesAccessNamed, false, "")
	for arguments, says := range map[string]string{
		"list": "not shown", "get board": "Served:  not shown, since the site is limited to named people",
		"usage": "Served bytes leave out 1 site limited to named people.",
	} {
		stdout, _, runError := runPages(t, fake, "", strings.Fields(arguments)...)
		if runError != nil || !strings.Contains(stdout, says) || strings.Contains(stdout, "not measured") {
			t.Errorf("%s, want %q: %v\n%s", arguments, says, runError, stdout)
		}
	}
}
