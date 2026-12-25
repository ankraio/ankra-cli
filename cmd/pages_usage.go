package cmd

import (
	"context"
	"fmt"
	"io"

	"ankra/internal/client"

	"github.com/dustin/go-humanize"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// pagesUsageNotShown fills a cell the usage has no figure for: transfer has
// no limit, and one deployment's limit has no usage of its own.
const pagesUsageNotShown = "-"

var pagesUsageCmd = &cobra.Command{
	Use:   "usage",
	Short: "Show your organisation's Pages usage against its limits",
	Long: `Show what your organisation holds in Ankra Pages against its limits: the
live sites, the bytes stored across every site and deployment (each file
counted once), and the most one deployment may hold. It also shows the bytes
the organisation's sites served this month.

Served bytes are a lower bound: each Pages edge reports what it served about
once a minute, and bytes an edge has not reported yet are not counted. When no
edge on the platform reports what it serves, they show as unknown, which is
not zero. The figures are read from a replica, so a deploy or a delete can
take a moment to show.

What a site serves while it is limited to named people is left out, also after
it is opened to others: the figure would say when one of them opened it.

Usage is the whole organisation's, so a member or a token held to one project
cannot read it.`,
	Example: `  ankra pages usage
  ankra pages usage -o json`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
		defer cancel()
		usage, usageError := apiClient.GetPagesUsage(ctx)
		if usageError != nil {
			return pagesError("read usage", "", usageError)
		}
		if written, renderError := renderStructured(cmd, usage); written || renderError != nil {
			return renderError
		}
		renderPagesUsage(cmd.OutOrStdout(), usage)
		return nil
	},
}

func renderPagesUsage(out io.Writer, usage *client.PagesUsage) {
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"", "USED", "LIMIT", "SHARE"})
	writer.AppendRow(table.Row{"Live sites", fmt.Sprint(usage.SitesUsed), pagesUsageCount(int64(usage.SitesLimit)),
		pagesUsageShare(int64(usage.SitesUsed), int64(usage.SitesLimit))})
	writer.AppendRow(table.Row{"Stored", pagesUsageBytes(usage.StoredBytesUsed),
		pagesUsageLimitBytes(usage.StoredBytesLimit), pagesUsageShare(usage.StoredBytesUsed, usage.StoredBytesLimit)})
	served := "unknown"
	if usage.TransferBytes != nil {
		served = pagesUsageBytes(*usage.TransferBytes)
	}
	writer.AppendRow(table.Row{"Served in " + usage.TransferMonth.UTC().Format("January 2006"), served,
		pagesUsageNotShown, pagesUsageNotShown})
	writer.AppendRow(table.Row{"One deployment", pagesUsageNotShown, pagesUsageLimitBytes(usage.DeploymentBytesLimit),
		pagesUsageNotShown})
	writer.Render()
	if usage.TransferBytes == nil {
		_, _ = fmt.Fprintln(out, "Served bytes are unknown: no Pages edge on this platform reports what it serves.")
	} else if leftOut := usage.TransferSitesLeftOut; leftOut != nil && *leftOut > 0 {
		_, _ = fmt.Fprintf(out, "Served bytes leave out what a site serves while it is limited to named people. Limited now: %s.\n",
			pluralCount(*leftOut, "site"))
	}
}

func pagesUsageBytes(bytes int64) string {
	return humanize.IBytes(uint64(max(bytes, 0)))
}

// pagesUsageCount and pagesUsageLimitBytes print a limit, or no figure for
// one the platform did not give.
func pagesUsageCount(limit int64) string {
	if limit <= 0 {
		return pagesUsageNotShown
	}
	return fmt.Sprint(limit)
}

func pagesUsageLimitBytes(limit int64) string {
	if limit <= 0 {
		return pagesUsageNotShown
	}
	return pagesUsageBytes(limit)
}

// pagesUsageShare is the part of the limit used, in whole percent rounded
// down, so a limit shows as reached only once it is. Usage that rounds down
// to nothing still shows as some.
func pagesUsageShare(used int64, limit int64) string {
	if limit <= 0 {
		return pagesUsageNotShown
	}
	percent := used * 100 / limit
	if percent == 0 && used > 0 {
		return "<1%"
	}
	return fmt.Sprintf("%d%%", percent)
}

func init() {
	registerStructuredOutputFlags(pagesUsageCmd)
	pagesCmd.AddCommand(pagesUsageCmd)
}
