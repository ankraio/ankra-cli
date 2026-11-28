package cmd

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// The Security Dashboard reads (ankra-nprfeq.8): the organisation's daily
// posture ('security history' without --cluster), how fast critical and high
// issues are fixed ('security fix-performance'), and the fix deadlines that
// is measured against ('security settings').

const (
	securityDashboardMinDays = 1
	securityDashboardMaxDays = 365
	securityFixDaysMin       = 1
	securityFixDaysMax       = 365
)

// securityDashboardOptionsFromFlags reads --days and --cluster. The dashboard
// routes refuse a window outside 1 to 365, so it is refused here first, with
// the usage exit code.
func securityDashboardOptionsFromFlags(cmd *cobra.Command) (client.SecurityDashboardOptions, error) {
	days, _ := cmd.Flags().GetInt("days")
	if days < securityDashboardMinDays || days > securityDashboardMaxDays {
		return client.SecurityDashboardOptions{}, withExitCode(exitUsage,
			fmt.Errorf("--days must be between %d and %d, got %d", securityDashboardMinDays, securityDashboardMaxDays, days))
	}
	options := client.SecurityDashboardOptions{Days: days}
	clusterFlag, _ := cmd.Flags().GetString("cluster")
	if strings.TrimSpace(clusterFlag) != "" {
		clusterID, err := resolveSecurityClusterID(cmd, clusterFlag)
		if err != nil {
			return client.SecurityDashboardOptions{}, err
		}
		options.ClusterID = clusterID
	}
	return options, nil
}

// runOrganisationSecurityHistory is 'security history' without --cluster.
func runOrganisationSecurityHistory(cmd *cobra.Command) error {
	options, err := securityDashboardOptionsFromFlags(cmd)
	if err != nil {
		return err
	}
	history, err := apiClient.GetOrganisationSecurityHistory(options)
	if err != nil {
		return fmt.Errorf("reading the organisation's security history: %w", err)
	}
	if rendered, err := renderStructured(cmd, history); rendered || err != nil {
		return err
	}
	renderOrganisationSecurityHistory(cmd.OutOrStdout(), history)
	return nil
}

func renderOrganisationSecurityHistory(out io.Writer, history *client.OrganisationSecurityHistory) {
	if history.ClustersInScope == 0 {
		_, _ = fmt.Fprintln(out, "No cluster is in scope, so there is no posture to show. --all-projects reads the whole organisation.")
		return
	}
	if len(history.Items) == 0 {
		_, _ = fmt.Fprintf(out, "No day in the last %d days was measured: none of the %d clusters in scope has reported a security snapshot yet, so the trend is unknown, not clean.\n",
			history.Days, history.ClustersInScope)
		return
	}
	days := make([]client.OrganisationSecurityHistoryDay, len(history.Items))
	copy(days, history.Items)
	sort.SliceStable(days, func(left int, right int) bool { return days[left].Date < days[right].Date })
	writer := newSecurityTable(out)
	writer.AppendHeader(table.Row{"Date", "Clusters", "Actionable", "Critical", "High", "Medium", "Low", "Unknown", "Fixable severe", "Used by attackers", "Accepted risk"})
	for _, day := range days {
		writer.AppendRow(table.Row{
			day.Date,
			fmt.Sprintf("%d of %d", day.ClustersReporting, history.ClustersInScope),
			day.Actionable(),
			day.Critical,
			day.High,
			day.Medium,
			day.Low,
			day.Unknown,
			day.FixableCritical + day.FixableHigh,
			knownExploitedHistoryCell(day.KnownExploited),
			day.AcceptedRisk,
		})
	}
	writer.Render()
	_, _ = fmt.Fprintf(out, "%d of %d days measured · %s\n", len(days), history.Days, organisationHistoryTrendText(days))
}

// knownExploitedHistoryCell renders a day's used-by-attackers count; a day no
// reporting cluster recorded it reads "not recorded", never 0.
func knownExploitedHistoryCell(count *int) string {
	if count == nil {
		return "not recorded"
	}
	if *count > 0 {
		return text.FgRed.Sprint(*count)
	}
	return fmt.Sprintf("%d", *count)
}

// organisationHistoryTrendText compares the oldest and newest measured day;
// one day is a point, not a trend.
func organisationHistoryTrendText(days []client.OrganisationSecurityHistoryDay) string {
	last := days[len(days)-1]
	if len(days) == 1 {
		return fmt.Sprintf("one measured day (%s): %d actionable findings", last.Date, last.Actionable())
	}
	first := days[0]
	delta := last.Actionable() - first.Actionable()
	direction := "unchanged"
	switch {
	case delta > 0:
		direction = text.FgRed.Sprintf("up %d", delta)
	case delta < 0:
		direction = text.FgGreen.Sprintf("down %d", -delta)
	}
	return fmt.Sprintf("actionable findings %s from %s (%d) to %s (%d)",
		direction, first.Date, first.Actionable(), last.Date, last.Actionable())
}

var securityFixPerformanceCmd = &cobra.Command{
	Use:   "fix-performance",
	Short: "How fast critical and high issues are fixed, against the organisation's deadlines",
	Long: `Show how fast the organisation fixes critical and high issues over the last
--days days (default 90, 1 to 365) - the numbers behind the Security
Dashboard's goals: per severity, how many issues were fixed, the median days
to fix, how many were fixed within the deadline, how many are open now, how
many of those are past the deadline, and the oldest open one.

An issue is one critical or high CVE on one cluster, from the first scan
that listed it to the first scan without it. The deadlines are the
organisation's ('ankra security settings get'). With no issue history yet the
read says so: time to fix is unknown, never zero.

It covers the clusters of the project you act in (--all-projects for the
whole organisation); --cluster narrows it to one. --daily also lists every
day on which an issue was found or fixed.`,
	Example: `  ankra security fix-performance
  ankra security fix-performance --days 365 --daily
  ankra security fix-performance --cluster production -o json`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		options, err := securityDashboardOptionsFromFlags(cmd)
		if err != nil {
			return err
		}
		performance, err := apiClient.GetSecurityFixPerformance(options)
		if err != nil {
			return fmt.Errorf("reading security fix performance: %w", err)
		}
		if rendered, err := renderStructured(cmd, performance); rendered || err != nil {
			return err
		}
		daily, _ := cmd.Flags().GetBool("daily")
		renderSecurityFixPerformance(cmd.OutOrStdout(), performance, daily)
		return nil
	},
}

func renderSecurityFixPerformance(out io.Writer, performance *client.SecurityFixPerformance, daily bool) {
	_, _ = fmt.Fprintf(out, "Fix performance, last %d days · deadlines: critical %s, high %s\n",
		performance.Days, pluralDays(performance.Deadlines.CriticalDays), pluralDays(performance.Deadlines.HighDays))
	if performance.ClustersPendingHistory > 0 {
		_, _ = fmt.Fprintf(out, "%s still being built: their issues are left out until it is.\n",
			fmt.Sprintf("%d %s", performance.ClustersPendingHistory, pluralise(performance.ClustersPendingHistory, "cluster's issue history is", "clusters' issue history is")))
	}
	if performance.HistorySince == nil {
		_, _ = fmt.Fprintln(out, "No issue history yet: the platform has not recorded when any critical or high issue was found, so time to fix is unknown, not zero.")
		return
	}
	_, _ = fmt.Fprintf(out, "Issue history since %s.\n", *performance.HistorySince)
	writer := newSecurityTable(out)
	writer.AppendHeader(table.Row{"Severity", "Fixed", "Median days to fix", "Fixed within deadline", "Open", "Open past deadline", "Oldest open"})
	for _, row := range []struct {
		severity string
		fixed    client.SecurityFixedIssues
		open     client.SecurityOpenIssues
	}{
		{"Critical", performance.Fixed.Critical, performance.Open.Critical},
		{"High", performance.Fixed.High, performance.Open.High},
	} {
		writer.AppendRow(table.Row{
			row.severity,
			row.fixed.Count,
			medianDaysCell(row.fixed.MedianDays),
			withinDeadlineCell(row.fixed),
			row.open.Count,
			pastDeadlineCell(row.open.PastDeadline),
			oldestOpenCell(row.open.OldestDays),
		})
	}
	writer.Render()
	var foundCritical, foundHigh, fixedCritical, fixedHigh int
	active := make([]client.SecurityFixPerformanceDay, 0, len(performance.Items))
	for _, day := range performance.Items {
		foundCritical += day.FoundCritical
		foundHigh += day.FoundHigh
		fixedCritical += day.FixedCritical
		fixedHigh += day.FixedHigh
		if day.FoundCritical+day.FoundHigh+day.FixedCritical+day.FixedHigh > 0 {
			active = append(active, day)
		}
	}
	_, _ = fmt.Fprintf(out, "In the window: found %d critical and %d high · fixed %d critical and %d high\n",
		foundCritical, foundHigh, fixedCritical, fixedHigh)
	if !daily {
		return
	}
	if len(active) == 0 {
		_, _ = fmt.Fprintln(out, "No issue was found or fixed on any day of the window.")
		return
	}
	sort.SliceStable(active, func(left int, right int) bool { return active[left].Date < active[right].Date })
	dayWriter := newSecurityTable(out)
	dayWriter.AppendHeader(table.Row{"Date", "Found critical", "Found high", "Fixed critical", "Fixed high"})
	for _, day := range active {
		dayWriter.AppendRow(table.Row{day.Date, day.FoundCritical, day.FoundHigh, day.FixedCritical, day.FixedHigh})
	}
	dayWriter.Render()
}

func medianDaysCell(median *float64) string {
	if median == nil {
		return "-"
	}
	return fmt.Sprintf("%.1f", *median)
}

func withinDeadlineCell(fixed client.SecurityFixedIssues) string {
	if fixed.Count == 0 {
		return "-"
	}
	return fmt.Sprintf("%d of %d", fixed.WithinDeadline, fixed.Count)
}

func pastDeadlineCell(count int) string {
	if count > 0 {
		return text.FgRed.Sprint(count)
	}
	return fmt.Sprintf("%d", count)
}

func oldestOpenCell(days *int) string {
	if days == nil {
		return "-"
	}
	return pluralDays(*days)
}

var securitySettingsCmd = &cobra.Command{
	Use:   "settings",
	Short: "The organisation's fix deadlines for critical and high issues",
	Long: `The organisation's fix deadlines: how many days a critical and a high issue
may stay open. The Security Dashboard's goals and 'ankra security
fix-performance' measure against them. Until someone sets them they are the
platform's defaults, 30 days for critical and 90 for high.

They are the organisation's whatever the project you act in.`,
}

var securitySettingsGetCmd = &cobra.Command{
	Use:   "get",
	Short: "Show the organisation's fix deadlines",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		settings, err := apiClient.GetSecuritySettings()
		if err != nil {
			return fmt.Errorf("reading security settings: %w", err)
		}
		if rendered, err := renderStructured(cmd, settings); rendered || err != nil {
			return err
		}
		renderSecuritySettings(cmd.OutOrStdout(), settings)
		return nil
	},
}

var securitySettingsSetCmd = &cobra.Command{
	Use:   "set",
	Short: "Change the organisation's fix deadlines (needs the manage security permission)",
	Long: `Change one or both fix deadlines, each 1 to 365 days. Only the flags you pass
change; the other deadline keeps its current value. The Security Dashboard's
goals and 'ankra security fix-performance' measure against the new deadlines
from the next read.`,
	Example: `  ankra security settings set --critical-fix-days 14
  ankra security settings set --critical-fix-days 14 --high-fix-days 60`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		criticalChanged := cmd.Flags().Changed("critical-fix-days")
		highChanged := cmd.Flags().Changed("high-fix-days")
		if !criticalChanged && !highChanged {
			return withExitCode(exitUsage, errors.New("pass --critical-fix-days, --high-fix-days or both"))
		}
		criticalDays, _ := cmd.Flags().GetInt("critical-fix-days")
		highDays, _ := cmd.Flags().GetInt("high-fix-days")
		for _, flag := range []struct {
			name    string
			changed bool
			value   int
		}{{"--critical-fix-days", criticalChanged, criticalDays}, {"--high-fix-days", highChanged, highDays}} {
			if flag.changed && (flag.value < securityFixDaysMin || flag.value > securityFixDaysMax) {
				return withExitCode(exitUsage, fmt.Errorf("%s must be between %d and %d, got %d", flag.name, securityFixDaysMin, securityFixDaysMax, flag.value))
			}
		}
		update := client.SecuritySettingsUpdate{CriticalFixDays: criticalDays, HighFixDays: highDays}
		if !criticalChanged || !highChanged {
			// The route takes both deadlines: the one not passed keeps the
			// value in force.
			current, err := apiClient.GetSecuritySettings()
			if err != nil {
				return fmt.Errorf("reading security settings: %w", err)
			}
			if !criticalChanged {
				update.CriticalFixDays = current.CriticalFixDays
			}
			if !highChanged {
				update.HighFixDays = current.HighFixDays
			}
		}
		saved, err := apiClient.UpdateSecuritySettings(update)
		if err != nil {
			return fmt.Errorf("updating security settings: %w", err)
		}
		if rendered, err := renderStructured(cmd, saved); rendered || err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		_, _ = fmt.Fprintln(out, "Fix deadlines updated.")
		renderSecuritySettings(out, saved)
		return nil
	},
}

func renderSecuritySettings(out io.Writer, settings *client.SecuritySettings) {
	_, _ = fmt.Fprintf(out, "Fix deadlines: critical issues %s · high issues %s\n",
		pluralDays(settings.CriticalFixDays), pluralDays(settings.HighFixDays))
	switch {
	case settings.IsDefault:
		_, _ = fmt.Fprintln(out, "These are the platform's defaults: nobody in the organisation has set them. Change them with 'ankra security settings set'.")
	case settings.UpdatedAt != nil && *settings.UpdatedAt != "":
		_, _ = fmt.Fprintf(out, "Set by the organisation, last changed %s.\n", formatTimeAgo(*settings.UpdatedAt))
	default:
		_, _ = fmt.Fprintln(out, "Set by the organisation.")
	}
}

func init() {
	securityCmd.AddCommand(securityFixPerformanceCmd, securitySettingsCmd)
	securitySettingsCmd.AddCommand(securitySettingsGetCmd, securitySettingsSetCmd)

	securityFixPerformanceCmd.Flags().Int("days", securityHistoryDefaultDays, "Window in days (1..365)")
	securityFixPerformanceCmd.Flags().String("cluster", "", "Narrow the read to one cluster (name or id)")
	securityFixPerformanceCmd.Flags().Bool("daily", false, "Also list every day on which an issue was found or fixed")
	registerSecurityProjectScopeFlag(securityFixPerformanceCmd)

	securitySettingsSetCmd.Flags().Int("critical-fix-days", 0, "Days a critical issue may stay open (1..365)")
	securitySettingsSetCmd.Flags().Int("high-fix-days", 0, "Days a high issue may stay open (1..365)")

	registerStructuredOutputFlags(securityFixPerformanceCmd, securitySettingsGetCmd, securitySettingsSetCmd)
}
