package cmd

import (
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// needsYouBand is one group of the list, in the page's order.
type needsYouBand struct {
	key   string
	title string
}

var needsYouBands = []needsYouBand{
	{key: "today", title: "Act today"},
	{key: "week", title: "Act this week"},
	{key: "later", title: "When you can"},
}

var needsYouCmd = &cobra.Command{
	Use:     "needs-you",
	Aliases: []string{"needs"},
	Short:   "List everything in Ankra that needs you",
	Long: `List everything in your organisation that waits on you, as the portal's
Needs you page does: firing alerts, critical AI insights, pipeline approvals,
changes Ankra AI is holding for a decision, applications and clusters that are
stuck, security fixes and budgets.

The rows are grouped as on the page: act today, act this week, and when you
can. Each names what it is about, its area, its cluster, since when it has
waited, and the page to open to act on it.

The list holds what your role lets you see. When a part of it could not be
read, the count says "At least" and the parts are named under the list, each
with its page. Rows only someone else can act on are listed apart, and rows
you ignored on the page are left out and counted.

--area and --band shorten the list; the count stays the whole one. An area is
one the list prints, such as clusters, applications or "ankra ai". A band is
today, week or later. -o json and -o yaml print the platform's whole answer,
with only the rows that match.

This command reads and changes nothing.

  ankra needs-you
  ankra needs-you --band today
  ankra needs-you --area clusters -o json`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		area, _ := cmd.Flags().GetString("area")
		area = strings.TrimSpace(area)
		band, _ := cmd.Flags().GetString("band")
		band = strings.ToLower(strings.TrimSpace(band))
		if band != "" && !slices.ContainsFunc(needsYouBands, func(known needsYouBand) bool { return known.key == band }) {
			return withExitCode(exitUsage, fmt.Errorf("--band must be today, week or later, not %q", band))
		}
		everything, readError := apiClient.GetNeedsYou()
		if readError != nil {
			return fmt.Errorf("reading what needs you: %w", readError)
		}
		matching, filterError := everything.Matching(area, band)
		if filterError != nil {
			return filterError
		}
		if rendered, renderError := renderStructured(cmd, matching); rendered || renderError != nil {
			return renderError
		}
		printNeedsYou(cmd.OutOrStdout(), everything, matching, area, band)
		return nil
	},
}

// printNeedsYou writes the count, the rows by band, and everything that
// keeps the count from being the whole: what waits on others, what the
// person ignored and what could not be read.
func printNeedsYou(out io.Writer, everything *client.NeedsYou, matching *client.NeedsYou, area string, band string) {
	_, _ = fmt.Fprintln(out, truncateCell(everything.Title, 200))
	if area != "" || band != "" {
		_, _ = fmt.Fprintf(out, "Showing the %d %s.\n", len(matching.Items), needsYouFilterText(area, band))
		if len(matching.Items) == 0 && len(everything.Items) > 0 {
			_, _ = fmt.Fprintf(out, "What needs you is in: %s.\n", needsYouAreasText(everything.Items))
		}
	}
	for _, group := range needsYouBands {
		printNeedsYouRows(out, group.title, matching.Items, func(item client.NeedsYouItem) bool { return item.Band == group.key })
	}
	printNeedsYouRows(out, "Other", matching.Items, func(item client.NeedsYouItem) bool {
		return !slices.ContainsFunc(needsYouBands, func(known needsYouBand) bool { return known.key == item.Band })
	})
	printNeedsYouRows(out, "Waiting on others", matching.WaitingOnOthers, func(client.NeedsYouItem) bool { return true })
	if everything.IgnoresRead == client.NeedsYouReadFailed {
		_, _ = fmt.Fprintln(out, "\nThe rows you ignored could not be read, so they are listed too.")
	} else if everything.IgnoredCount > 0 {
		_, _ = fmt.Fprintf(out, "\nIgnored by you and left out: %d. Show them again on %s\n", everything.IgnoredCount,
			needsYouLink("/next/needs-you"))
	}
	printNeedsYouUnread(out, everything.Sections)
}

func printNeedsYouRows(out io.Writer, title string, items []client.NeedsYouItem, isWanted func(client.NeedsYouItem) bool) {
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"What", "Kind", "Area", "Cluster", "Since"})
	count := 0
	for _, item := range items {
		if !isWanted(item) {
			continue
		}
		count++
		clusterName := "-"
		if item.Cluster != nil && item.Cluster.Name != "" {
			clusterName = truncateCell(item.Cluster.Name, 40)
		}
		since := "-"
		if item.Since != nil && *item.Since != "" {
			since = formatTimeAgo(*item.Since)
		}
		what := truncateCell(item.Title, 90)
		if item.Deadline != nil && item.Deadline.At != "" {
			what += "\n" + truncateCell(item.Deadline.Label, 40) + " " + formatTimeAgo(item.Deadline.At)
		}
		writer.AppendRow(table.Row{what + "\n" + needsYouLink(item.Link), item.Kind, item.Area, clusterName, since})
	}
	if count == 0 {
		return
	}
	_, _ = fmt.Fprintf(out, "\n%s (%d)\n", title, count)
	writer.Render()
}

// printNeedsYouUnread names what the count does not hold: a section that
// could not be read, what a section left unchecked, and one that lists only
// its first rows.
func printNeedsYouUnread(out io.Writer, sections []client.NeedsYouSection) {
	var lines []string
	for _, section := range sections {
		var unread string
		switch {
		case section.Read != client.NeedsYouReadReady:
			unread = "could not be read"
			if section.Reason != nil && *section.Reason != "" {
				unread = *section.Reason
			}
		case section.NotChecked != nil && *section.NotChecked != "":
			unread = *section.NotChecked
		case section.Floor:
			unread = "holds more than is listed here"
		default:
			continue
		}
		lines = append(lines, fmt.Sprintf("  %s: %s\n    %s", section.Label, truncateCell(unread, 200), needsYouLink(section.Link)))
	}
	if len(lines) == 0 {
		return
	}
	_, _ = fmt.Fprintf(out, "\nNot in this count:\n%s\n", strings.Join(lines, "\n"))
}

// needsYouLink is the address of a portal path the platform answered, with
// the organisation this invocation asked about, so the page opens on it for
// a member whose portal is on another one.
func needsYouLink(path string) string {
	parsed, parseError := url.Parse(path)
	if parseError != nil || !strings.HasPrefix(path, "/") || parsed.Host != "" {
		return truncateCell(path, 200)
	}
	if organisationID := invocationOrganisationIDForLinks(); organisationID != "" {
		query := parsed.Query()
		query.Set("org", organisationID)
		parsed.RawQuery = query.Encode()
	}
	return portalBaseURL() + parsed.String()
}

func needsYouFilterText(area string, band string) string {
	var parts []string
	if area != "" {
		parts = append(parts, "in "+area)
	}
	for _, known := range needsYouBands {
		if known.key == band {
			parts = append(parts, "under \""+known.title+"\"")
		}
	}
	return strings.Join(parts, " ")
}

// needsYouAreasText counts the rows of each area, in the list's order.
func needsYouAreasText(items []client.NeedsYouItem) string {
	counts := map[string]int{}
	var areas []string
	for _, item := range items {
		if counts[item.Area] == 0 {
			areas = append(areas, item.Area)
		}
		counts[item.Area]++
	}
	for index, area := range areas {
		areas[index] = fmt.Sprintf("%s (%d)", area, counts[area])
	}
	return strings.Join(areas, ", ")
}

func init() {
	needsYouCmd.Flags().String("area", "", "Only this area, as the list prints it (such as clusters or applications)")
	needsYouCmd.Flags().String("band", "", "Only this band: today, week or later")
	registerStructuredOutputFlags(needsYouCmd)
	rootCmd.AddCommand(needsYouCmd)
}
