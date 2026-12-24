package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"ankra/internal/client"

	"github.com/dustin/go-humanize"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

const (
	// pagesTrafficNotKnown fills a cell for a figure the platform answers null.
	pagesTrafficNotKnown = "-"
	// pagesTrafficRows is how many rows of each list a site's traffic prints.
	pagesTrafficRows = 10
)

var pagesTrafficCmd = &cobra.Command{
	Use:   "traffic [site]",
	Short: "Show the visits of your Pages sites",
	Long: `Show how many people visited your Ankra Pages sites. Without a site it lists
every site's visits over the last 7 days (up to 31 with --days). With a site
it shows that site's visits and page views over the last 30 days (up to 395),
its most read pages, where visitors came from, their kind of device, and the
pages they asked for that the site does not have.

Visits are counted without a cookie or a script. A visit is one visitor on
one day, in UTC, so somebody who comes on three days counts three times.
Where visitors sign in, a visitor is a person; on a site with a password or a
list of networks it is a network; elsewhere it is a network and browser.
Today is included and not over yet, so the days are also compared without it.

A site open only to some people, a password or some networks shows a day on
the third day after it, and only when it had enough visits. Where its visitors
came from and their devices are never counted. "-" means a figure is not known
or not shown, which is not zero.

--csv writes the page views of every page on every day, to save or to open in
a spreadsheet. -o json carries every day and longer lists.`,
	Example: `  ankra pages traffic
  ankra pages traffic docs
  ankra pages traffic docs --days 90 -o json
  ankra pages traffic docs --days 395 --csv > docs-page-views.csv`,
	Args: cobra.MaximumNArgs(1),
	RunE: runPagesTraffic,
}

func runPagesTraffic(cmd *cobra.Command, args []string) error {
	format, formatError := structuredFormatFromFlags(cmd)
	if formatError != nil {
		return formatError
	}
	days, _ := cmd.Flags().GetInt("days")
	asCSV, _ := cmd.Flags().GetBool("csv")
	most := client.MaxPagesTrafficListDays
	if len(args) == 1 {
		most = client.MaxPagesSiteTrafficDays
	}
	switch {
	case asCSV && len(args) == 0:
		return withExitCode(exitUsage, errors.New("read traffic: --csv needs a site: 'ankra pages traffic <site> --csv'"))
	case asCSV && format != outputDefault:
		return withExitCode(exitUsage, errors.New("read traffic: use --csv or -o, not both"))
	case cmd.Flags().Changed("days") && (days < 1 || days > most):
		what := "every site"
		if len(args) == 1 {
			what = "one site"
		}
		return withExitCode(exitUsage, fmt.Errorf("read traffic: --days takes 1 to %d for %s", most, what))
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	if len(args) == 0 {
		list, listError := apiClient.ListPagesTraffic(ctx, days)
		if listError != nil {
			return pagesTrafficError("", listError)
		}
		if written, renderError := renderStructured(cmd, list); written || renderError != nil {
			return renderError
		}
		renderPagesTrafficList(cmd.OutOrStdout(), list)
		return nil
	}
	if asCSV {
		// A year of a large site takes longer than pagesRequestTimeout over a
		// slow connection; the client bounds the download.
		if exportError := apiClient.WritePagesSiteTrafficCSV(cmd.Context(), args[0], days,
			cmd.OutOrStdout()); exportError != nil {
			return pagesTrafficError(args[0], exportError)
		}
		return nil
	}
	traffic, trafficError := apiClient.GetPagesSiteTraffic(ctx, args[0], days)
	if trafficError != nil {
		return pagesTrafficError(args[0], trafficError)
	}
	if written, renderError := renderStructured(cmd, traffic); written || renderError != nil {
		return renderError
	}
	renderPagesSiteTraffic(cmd.OutOrStdout(), traffic)
	return nil
}

// pagesTrafficError says what a refused traffic read means.
func pagesTrafficError(siteName string, err error) error {
	const action = "read traffic"
	refusal, isPagesRefusal := client.AsPagesError(err)
	if !isPagesRefusal {
		return pagesError(action, siteName, err)
	}
	switch refusal.Code {
	case client.PagesCodeNotAvailable:
		return errors.New("read traffic: this Ankra platform does not count the visits of Pages sites yet")
	case client.PagesCodeTrafficUnavailable:
		return errors.New("read traffic: the visits of Pages sites are not counted for your organisation yet")
	case client.PagesCodeTrafficAccessRefused:
		return withExitCode(exitForbidden, fmt.Errorf("read traffic: site %q is open only to some people and you are "+
			"not one of them, so its visits are not shown to you; 'ankra pages sharing %s' lists who it is shared with",
			siteName, siteName))
	case client.PagesCodePageAccessUndecided:
		return errors.New("read traffic: whether you may open the site could not be decided right now; try again in a minute")
	}
	return pagesError(action, siteName, err)
}

func renderPagesTrafficList(out io.Writer, list *client.PagesTrafficList) {
	if len(list.Sites) == 0 {
		_, _ = fmt.Fprintln(out, "No sites. Publish one with 'ankra pages deploy <directory>'.")
		return
	}
	sites := slices.Clone(list.Sites)
	slices.SortStableFunc(sites, func(left, right client.PagesSiteVisits) int {
		return cmp.Compare(pagesTrafficOrder(right.Visits), pagesTrafficOrder(left.Visits))
	})
	_, _ = fmt.Fprintf(out, "Visits %s\n", pagesTrafficPeriod(list.From, list.To))
	writer := pagesTrafficTable(out)
	writer.AppendHeader(table.Row{"SITE", "VISITS", "WITHOUT TODAY", "THE DAYS BEFORE"})
	isAnyHidden := false
	for _, site := range sites {
		visits := pagesTrafficCount(site.Visits)
		switch site.State {
		case client.PagesVisitsShown:
		case client.PagesVisitsNotShown:
			visits, isAnyHidden = "not shown", true
		default:
			visits = "not known"
		}
		dailyVisits := make([]*int64, 0, len(site.Daily))
		for _, day := range site.Daily {
			dailyVisits = append(dailyVisits, day.Visits)
		}
		writer.AppendRow(table.Row{site.Site, visits, pagesTrafficCount(pagesTrafficWithoutToday(dailyVisits)),
			pagesTrafficCount(site.PreviousVisits)})
	}
	writer.Render()
	if isAnyHidden {
		_, _ = fmt.Fprintf(out, "not shown: the site is limited and had too few visits to show (a day needs %d), "+
			"or you are not one of the people who can open it.\n", list.MinimumVisits)
	}
}

func renderPagesSiteTraffic(out io.Writer, traffic *client.PagesSiteTraffic) {
	_, _ = fmt.Fprintf(out, "Traffic of %s, %s\n", traffic.Site, pagesTrafficPeriod(traffic.From, traffic.To))
	writer := pagesTrafficTable(out)
	served := pagesTrafficNotKnown
	if traffic.Totals.BytesServed != nil {
		served = humanize.IBytes(uint64(max(*traffic.Totals.BytesServed, 0)))
	}
	writer.AppendRows([]table.Row{
		{"Visits", pagesTrafficCount(traffic.Totals.Visits)},
		{"Page views", pagesTrafficCount(traffic.Totals.PageViews)},
		{"Pages not found", pagesTrafficCount(traffic.Totals.NotFound)},
		{"Served", served},
		{"Views by programs, not counted above", pagesTrafficCount(traffic.BotViews)},
	})
	if !traffic.IsLimited {
		writer.AppendRow(table.Row{"Visitors in the last 5 minutes", pagesTrafficCount(traffic.Now)})
	}
	writer.Render()
	renderPagesTrafficNotes(out, traffic)

	pages := make([]table.Row, 0, len(traffic.Pages))
	for _, page := range traffic.Pages {
		pages = append(pages, table.Row{pagesTrafficText(page.Path), pagesTrafficCount(&page.Views)})
	}
	renderPagesTrafficRows(out, table.Row{"PAGE", "VIEWS"}, pages)
	sources := make([]table.Row, 0, len(traffic.Sources))
	for _, source := range traffic.Sources {
		sources = append(sources, table.Row{pagesTrafficText(source.Source), pagesTrafficCount(&source.Visits)})
	}
	renderPagesTrafficRows(out, table.Row{"CAME FROM", "VISITS"}, sources)
	devices := make([]table.Row, 0, len(traffic.Devices))
	for _, device := range traffic.Devices {
		devices = append(devices, table.Row{pagesTrafficText(device.Device), pagesTrafficCount(&device.Visits)})
	}
	renderPagesTrafficRows(out, table.Row{"DEVICE", "VISITS"}, devices)
	missing := make([]table.Row, 0, len(traffic.Missing))
	for _, page := range traffic.Missing {
		linkedFrom := pagesTrafficNotKnown
		if page.LinkedFrom != nil {
			linkedFrom = pagesTrafficText(*page.LinkedFrom)
		}
		missing = append(missing, table.Row{pagesTrafficText(page.Path), pagesTrafficCount(&page.Times), linkedFrom})
	}
	renderPagesTrafficRows(out, table.Row{"NOT FOUND", "TIMES", "LINKED FROM"}, missing)
}

// renderPagesTrafficNotes says how the visits compare with the days before,
// and why days are missing.
func renderPagesTrafficNotes(out io.Writer, traffic *client.PagesSiteTraffic) {
	dailyVisits := make([]*int64, 0, len(traffic.Daily))
	for _, day := range traffic.Daily {
		dailyVisits = append(dailyVisits, day.Visits)
	}
	if withoutToday := pagesTrafficWithoutToday(dailyVisits); withoutToday != nil && traffic.Previous != nil &&
		traffic.Previous.Visits != nil {
		_, _ = fmt.Fprintf(out, "Without today: %s visits, against %s in the same days before.\n",
			pagesTrafficCount(withoutToday), pagesTrafficCount(traffic.Previous.Visits))
	}
	unknownDays := 0
	for _, visits := range dailyVisits {
		if visits == nil {
			unknownDays++
		}
	}
	if traffic.CountedSince != nil && unknownDays > 0 {
		_, _ = fmt.Fprintf(out, "%d of the %d days are not known or not shown, and the figures leave them out.\n",
			unknownDays, len(traffic.Daily))
	}
	switch {
	case traffic.CountedSince == nil:
		_, _ = fmt.Fprintln(out, "Nothing has been counted yet.")
	case traffic.IsLimited && traffic.ShownThrough != nil:
		_, _ = fmt.Fprintf(out, "The site is limited, so a day is shown on the third day after it and only with at "+
			"least %d visits. The latest day that can show is %s.\n", traffic.MinimumVisits,
			pagesTrafficDate(*traffic.ShownThrough))
	}
	if traffic.CountedSince != nil && *traffic.CountedSince > traffic.From {
		_, _ = fmt.Fprintf(out, "Counted since %s.\n", pagesTrafficDate(*traffic.CountedSince))
	}
}

// renderPagesTrafficRows prints the first rows of a list and how many it left
// out; an empty list prints nothing.
func renderPagesTrafficRows(out io.Writer, header table.Row, rows []table.Row) {
	if len(rows) == 0 {
		return
	}
	_, _ = fmt.Fprintln(out)
	writer := pagesTrafficTable(out)
	writer.AppendHeader(header)
	writer.AppendRows(rows[:min(len(rows), pagesTrafficRows)])
	writer.Render()
	if left := len(rows) - pagesTrafficRows; left > 0 {
		_, _ = fmt.Fprintf(out, "%d more; -o json has them.\n", left)
	}
}

func pagesTrafficTable(out io.Writer) table.Writer {
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	return writer
}

// pagesTrafficWithoutToday adds up the days before the last, which is today
// and not over. It answers nil when one of them is not known, because the rest
// would then compare with more days than they are.
func pagesTrafficWithoutToday(daily []*int64) *int64 {
	if len(daily) < 2 {
		return nil
	}
	var total int64
	for _, visits := range daily[:len(daily)-1] {
		if visits == nil {
			return nil
		}
		total += *visits
	}
	return &total
}

// pagesTrafficOrder puts a site with no figure below one with none.
func pagesTrafficOrder(visits *int64) int64 {
	if visits == nil {
		return -1
	}
	return *visits
}

func pagesTrafficCount(count *int64) string {
	if count == nil {
		return pagesTrafficNotKnown
	}
	return humanize.Comma(*count)
}

// pagesTrafficText makes a value safe for a terminal. A path nobody has is
// whatever a visitor asked for, so it can carry an escape sequence that would
// rewrite the reader's screen: anything that does not print is written as Go
// writes it in a string.
func pagesTrafficText(value string) string {
	if strings.IndexFunc(value, func(character rune) bool { return !unicode.IsPrint(character) }) < 0 {
		return value
	}
	quoted := strconv.Quote(value)
	return quoted[1 : len(quoted)-1]
}

func pagesTrafficPeriod(from string, to string) string {
	return pagesTrafficDate(from) + " to " + pagesTrafficDate(to) + " (UTC)"
}

// pagesTrafficDate writes a day of the platform's as people read one, and one
// it cannot read as it came.
func pagesTrafficDate(day string) string {
	parsed, parseError := time.Parse(time.DateOnly, day)
	if parseError != nil {
		return pagesTrafficText(day)
	}
	return parsed.Format("2 Jan 2006")
}

func init() {
	pagesTrafficCmd.Flags().Int("days", 0, "How many days to cover, today included (default 30 for a site, 7 for every site)")
	pagesTrafficCmd.Flags().Bool("csv", false, "Write the site's page views by page and day as CSV")
	registerStructuredOutputFlags(pagesTrafficCmd)
	pagesCmd.AddCommand(pagesTrafficCmd)
}
