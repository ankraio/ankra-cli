package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"ankra/internal/client"
	"ankra/internal/pages/pagestest"
)

func trafficFigure(value int64) *int64 { return &value }

func trafficDay(value string) *string { return &value }

// publicSiteTraffic is three days of a site anybody can open, today last.
func publicSiteTraffic() client.PagesSiteTraffic {
	return client.PagesSiteTraffic{Site: "docs", SiteID: "5a1d8d0e-0000-4000-8000-000000000001", From: "2026-12-22",
		To: "2026-12-24", Days: 3, RetentionMonths: 13, MinimumVisits: 5, CountedSince: trafficDay("2026-12-01"),
		Now: trafficFigure(2), Totals: client.PagesTrafficFigures{Visits: trafficFigure(1234),
			PageViews: trafficFigure(5678), NotFound: trafficFigure(9), BytesServed: trafficFigure(3 << 20)},
		BotViews: trafficFigure(40), Previous: &client.PagesTrafficFigures{Visits: trafficFigure(900)},
		Daily: []client.PagesTrafficDay{{Day: "2026-12-22", Visits: trafficFigure(500)},
			{Day: "2026-12-23", Visits: trafficFigure(600)}, {Day: "2026-12-24", Visits: trafficFigure(134)}},
		Pages:   []client.PagesTrafficPage{{Path: "/", Views: 4000}, {Path: "/guide/", Views: 1678}},
		Sources: []client.PagesTrafficSource{{Source: "news.example.com", Visits: 70}},
		Devices: []client.PagesTrafficDevice{{Device: "phone", Visits: 800}},
		Missing: []client.PagesTrafficMissing{{Path: "/old", Times: 7, LinkedFrom: trafficDay("/guide/")},
			{Path: "/wp-login.php", Times: 2}}}
}

// trafficRow answers the cells after the first of the table row that starts with
// the label.
func trafficRow(t *testing.T, output string, label string) string {
	t.Helper()
	cells := pagesUsageRow(output, label)
	if cells == nil {
		t.Fatalf("no row %q\n%s", label, output)
	}
	return strings.Join(cells, "|")
}

func TestPagesTrafficShowsASite(t *testing.T) {
	fake := pagestest.New(t)
	fake.CountTraffic(publicSiteTraffic(), "")
	stdout, stderr, runError := runPages(t, fake, "", "traffic", "docs", "--days", "3")
	if runError != nil {
		t.Fatalf("traffic: %v\n%s%s", runError, stdout, stderr)
	}
	for label, want := range map[string]string{"Visits": "1,234", "Page views": "5,678", "Pages not found": "9",
		"Served": "3.0 MiB", "Views by programs, not counted above": "40", "Visitors in the last 5 minutes": "2",
		"/": "4,000", "news.example.com": "70", "phone": "800", "/old": "7|/guide/", "/wp-login.php": "2|-"} {
		if got := trafficRow(t, stdout, label); got != want {
			t.Errorf("row %q = %q, want %q", label, got, want)
		}
	}
	for _, sentence := range []string{"Traffic of docs, 22 Dec 2026 to 24 Dec 2026 (UTC)",
		"Without today: 1,100 visits, against 900 in the same days before."} {
		if !strings.Contains(stdout, sentence) {
			t.Errorf("missing %q\n%s", sentence, stdout)
		}
	}
	for _, sentence := range []string{"limited", "Nothing has been counted", "Counted since", "not known or not shown"} {
		if strings.Contains(stdout, sentence) {
			t.Errorf("says %q of a public site counted since before the period\n%s", sentence, stdout)
		}
	}
	if days := fake.TrafficDays(); !slices.Equal(days, []string{"3"}) {
		t.Errorf("asked for days %q, want 3", days)
	}
}

// A figure the platform does not know or does not show is never printed as
// zero, and the reason is said.
func TestPagesTrafficOfALimitedSiteSaysWhatIsNotShown(t *testing.T) {
	fake := pagestest.New(t)
	fake.CountTraffic(client.PagesSiteTraffic{Site: "handbook", From: "2026-12-18", To: "2026-12-24", Days: 7,
		IsLimited: true, MinimumVisits: 5, ShownThrough: trafficDay("2026-12-21"), CountedSince: trafficDay("2026-12-20"),
		Daily: []client.PagesTrafficDay{{Day: "2026-12-23"}, {Day: "2026-12-24"}}}, "")
	stdout, _, runError := runPages(t, fake, "", "traffic", "handbook")
	if runError != nil {
		t.Fatalf("traffic: %v\n%s", runError, stdout)
	}
	for _, label := range []string{"Visits", "Page views", "Served"} {
		if got := trafficRow(t, stdout, label); got != "-" {
			t.Errorf("row %q = %q, want -", label, got)
		}
	}
	for _, sentence := range []string{"at least 5 visits. The latest day that can show is 21 Dec 2026.",
		"Counted since 20 Dec 2026.", "Days not known or not shown, and left out of the figures: 2 of 2."} {
		if !strings.Contains(stdout, sentence) {
			t.Errorf("missing %q\n%s", sentence, stdout)
		}
	}
	for _, sentence := range []string{"last 5 minutes", "Without today", "Nothing has been counted", "NOT FOUND"} {
		if strings.Contains(stdout, sentence) {
			t.Errorf("says %q of a limited site with nothing to show\n%s", sentence, stdout)
		}
	}
	if days := fake.TrafficDays(); !slices.Equal(days, []string{""}) {
		t.Errorf("asked for days %q, want the platform's own number", days)
	}
}

// Anybody can ask a site for any path, so a path may hold what would rewrite
// the reader's terminal.
func TestPagesTrafficWritesNoEscapeSequenceToTheTerminal(t *testing.T) {
	traffic := publicSiteTraffic()
	traffic.Missing = []client.PagesTrafficMissing{{Path: "/\x1b[2J\x1b]0;owned\a\u202e", Times: 1,
		LinkedFrom: trafficDay("evil\x1b[31m.example")}}
	fake := pagestest.New(t)
	fake.CountTraffic(traffic, "")
	stdout, _, runError := runPages(t, fake, "", "traffic", "docs")
	if runError != nil {
		t.Fatal(runError)
	}
	if strings.ContainsAny(stdout, "\x1b\a\u202e") {
		t.Errorf("control characters reached the terminal: %q", stdout)
	}
	if got := trafficRow(t, stdout, `/\x1b[2J\x1b]0;owned\a\u202e`); got != `1|evil\x1b[31m.example` {
		t.Errorf("row = %q", got)
	}
}

func TestPagesTrafficSaysHowManyRowsItLeftOut(t *testing.T) {
	traffic := publicSiteTraffic()
	traffic.Pages = nil
	for index := range 13 {
		traffic.Pages = append(traffic.Pages, client.PagesTrafficPage{Path: fmt.Sprintf("/page-%02d", index), Views: 1})
	}
	fake := pagestest.New(t)
	fake.CountTraffic(traffic, "")
	stdout, _, runError := runPages(t, fake, "", "traffic", "docs")
	if runError != nil {
		t.Fatal(runError)
	}
	if !strings.Contains(stdout, "/page-09") || strings.Contains(stdout, "/page-10") ||
		!strings.Contains(stdout, "3 more; -o json has them.") {
		t.Errorf("want ten pages and the number left out\n%s", stdout)
	}
}

func TestPagesTrafficListsEverySite(t *testing.T) {
	fake := pagestest.New(t)
	fake.ListTraffic(client.PagesTrafficList{From: "2026-12-18", To: "2026-12-24", Days: 7, MinimumVisits: 5,
		Sites: []client.PagesSiteVisits{
			{Site: "handbook", State: client.PagesVisitsNotShown},
			{Site: "quiet", State: client.PagesVisitsShown, Visits: trafficFigure(0)},
			{Site: "docs", State: client.PagesVisitsShown, Visits: trafficFigure(1500), PreviousVisits: trafficFigure(1200),
				Daily: []client.PagesDayVisits{{Day: "2026-12-23", Visits: trafficFigure(1400)},
					{Day: "2026-12-24", Visits: trafficFigure(100)}}},
			{Site: "gap", State: client.PagesVisitsShown, Visits: trafficFigure(3),
				Daily: []client.PagesDayVisits{{Day: "2026-12-23"}, {Day: "2026-12-24", Visits: trafficFigure(3)}}},
			{Site: "unread", State: "unknown"},
		}})
	stdout, _, runError := runPages(t, fake, "", "traffic")
	if runError != nil {
		t.Fatalf("traffic: %v\n%s", runError, stdout)
	}
	for label, want := range map[string]string{"docs": "1,500|1,400|1,200", "quiet": "0|-|-", "gap": "3|-|-",
		"handbook": "not shown|-|-", "unread": "not known|-|-"} {
		if got := trafficRow(t, stdout, label); got != want {
			t.Errorf("row %q = %q, want %q", label, got, want)
		}
	}
	if strings.Index(stdout, "docs") > strings.Index(stdout, "gap") ||
		strings.Index(stdout, "quiet") > strings.Index(stdout, "handbook") {
		t.Errorf("want the most visited first and a site with no figure last\n%s", stdout)
	}
	if !strings.Contains(stdout, "a day needs 5") {
		t.Errorf("does not say why a site is not shown\n%s", stdout)
	}

	empty := pagestest.New(t)
	empty.ListTraffic(client.PagesTrafficList{From: "2026-12-18", To: "2026-12-24"})
	if stdout, _, runError = runPages(t, empty, "", "traffic"); runError != nil || !strings.HasPrefix(stdout, "No sites.") {
		t.Errorf("no sites: %v %q", runError, stdout)
	}
}

func TestPagesTrafficWritesTheCSVAsItComes(t *testing.T) {
	var export strings.Builder
	export.WriteString("day,page,page_views\n")
	for index := range 400_000 {
		_, _ = fmt.Fprintf(&export, "2026-12-24,/guide/page-%06d,1\n", index)
	}
	fake := pagestest.New(t)
	fake.CountTraffic(publicSiteTraffic(), export.String())
	stdout, stderr, runError := runPages(t, fake, "", "traffic", "docs", "--days", "395", "--csv")
	if runError != nil {
		t.Fatalf("csv: %v\n%s", runError, stderr)
	}
	if stdout != export.String() {
		t.Errorf("%d bytes written, want all %d as they came", len(stdout), export.Len())
	}
}

// A download cut off on the way fails, and says that the file it was written to
// is not complete.
func TestPagesTrafficFailsOnACutCSV(t *testing.T) {
	platform := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/csv; charset=utf-8")
		writer.Header().Set("Content-Length", "1000")
		_, _ = writer.Write([]byte("day,page,page_views\n"))
	}))
	defer platform.Close()
	fake := pagestest.New(t)
	fake.URL = platform.URL
	stdout, _, runError := runPages(t, fake, "", "traffic", "docs", "--csv")
	if runError == nil || !strings.Contains(runError.Error(), "not complete") || exitCodeFor(runError) != exitError {
		t.Errorf("error = %v after %q, want one that says the file is not complete", runError, stdout)
	}
}

// Without the days before to compare with, the command compares with nothing;
// a site nothing was counted of says so, limited or not.
func TestPagesTrafficSaysOnlyWhatIsKnown(t *testing.T) {
	uncompared, uncounted := publicSiteTraffic(), publicSiteTraffic()
	uncompared.Previous = nil
	uncounted.CountedSince, uncounted.IsLimited, uncounted.ShownThrough = nil, true, trafficDay("2026-12-21")
	for name, testCase := range map[string]struct {
		traffic client.PagesSiteTraffic
		says    string
		isSaid  bool
	}{"no days before": {uncompared, "Without today", false},
		"nothing counted": {uncounted, "Nothing has been counted yet.", true}} {
		fake := pagestest.New(t)
		fake.CountTraffic(testCase.traffic, "")
		stdout, _, runError := runPages(t, fake, "", "traffic", "docs")
		if runError != nil || strings.Contains(stdout, testCase.says) != testCase.isSaid {
			t.Errorf("%s: %v\n%s", name, runError, stdout)
		}
	}
}

func TestPagesTrafficStructuredOutputKeepsNull(t *testing.T) {
	fake := pagestest.New(t)
	fake.CountTraffic(client.PagesSiteTraffic{Site: "docs", From: "2026-12-24", To: "2026-12-24"}, "")
	stdout, _, runError := runPages(t, fake, "", "traffic", "docs", "-o", "json")
	if runError != nil {
		t.Fatal(runError)
	}
	var document map[string]any
	if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil {
		t.Fatalf("%v\n%s", decodeError, stdout)
	}
	if totals, isObject := document["totals"].(map[string]any); !isObject || totals["visits"] != nil {
		t.Errorf("totals = %v, want visits null", document["totals"])
	}
}

func TestPagesTrafficRefusals(t *testing.T) {
	cases := map[string]struct {
		prepare   func(*pagestest.Server)
		arguments []string
		exitCode  int
		says      string
	}{
		"not on for the organisation": {arguments: []string{"traffic"}, exitCode: exitError,
			says: "not counted for your organisation yet"},
		"an older platform": {prepare: (*pagestest.Server).LackTraffic, arguments: []string{"traffic", "docs"},
			exitCode: exitError, says: "does not count the visits of Pages sites yet"},
		"no such site": {prepare: func(fake *pagestest.Server) { fake.CountTraffic(publicSiteTraffic(), "") },
			arguments: []string{"traffic", "nosuch"}, exitCode: exitNotFound, says: `site "nosuch" not found`},
		"no such site, as CSV": {prepare: func(fake *pagestest.Server) { fake.CountTraffic(publicSiteTraffic(), "") },
			arguments: []string{"traffic", "nosuch", "--csv"}, exitCode: exitNotFound, says: `site "nosuch" not found`},
		"not let into the site": {
			prepare:   func(fake *pagestest.Server) { fake.RefuseTraffic(client.PagesCodeTrafficAccessRefused) },
			arguments: []string{"traffic", "docs"}, exitCode: exitForbidden, says: "ankra pages sharing docs"},
		"undecided": {
			prepare:   func(fake *pagestest.Server) { fake.RefuseTraffic(client.PagesCodePageAccessUndecided) },
			arguments: []string{"traffic", "docs"}, exitCode: exitError, says: "try again in a minute"},
		"too many days for every site": {arguments: []string{"traffic", "--days", "32"}, exitCode: exitUsage,
			says: "1 to 31 for every site"},
		"too many days for a site": {arguments: []string{"traffic", "docs", "--days", "396"}, exitCode: exitUsage,
			says: "1 to 395 for one site"},
		"no days": {arguments: []string{"traffic", "docs", "--days", "0"}, exitCode: exitUsage,
			says: "1 to 395 for one site"},
		"CSV of every site": {arguments: []string{"traffic", "--csv"}, exitCode: exitUsage, says: "--csv needs a site"},
		"CSV and JSON": {arguments: []string{"traffic", "docs", "--csv", "-o", "json"}, exitCode: exitUsage,
			says: "not both"},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			fake := pagestest.New(t)
			if testCase.prepare != nil {
				testCase.prepare(fake)
			}
			stdout, _, runError := runPages(t, fake, "", testCase.arguments...)
			if runError == nil || !strings.Contains(runError.Error(), testCase.says) {
				t.Fatalf("error = %v, want one that says %q", runError, testCase.says)
			}
			if code := exitCodeFor(runError); code != testCase.exitCode {
				t.Errorf("exit code = %d, want %d", code, testCase.exitCode)
			}
			if stdout != "" {
				t.Errorf("printed %q on a refusal", stdout)
			}
		})
	}
}
