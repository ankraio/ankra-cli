package cmd

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

var clusterUpgradeChannelCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "channel <cluster_id|name> <stable|fast|candidate>",
	Short: "Set the Kubernetes update channel of a cloud cluster (closed beta)",
	Long: `Set the update channel that decides which Kubernetes version Ankra recommends
for a cluster it built. Setting the channel starts no upgrade.

  stable     the newest version of a minor no newer than the catalogue's default minor,
             released at least 14 days ago, that the fleet's upgrades hold nothing against
             (the default)
  fast       the newest version of any supported minor, released at least 3 days ago,
             that the fleet's upgrades hold nothing against
  candidate  the newest version in the catalogue, as soon as it is listed

'ankra cluster upgrade recommend' shows what the channel recommends and the path to it.
Update channels are in closed beta: an organisation that has not been admitted is
answered not found (exit 3).

Examples:
  ankra cluster upgrade channel my-cluster fast
  ankra cluster upgrade channel my-cluster stable -o json`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		channel := strings.ToLower(strings.TrimSpace(args[1]))
		if !slices.Contains(client.UpdateChannels, channel) {
			return withExitCode(exitUsage, fmt.Errorf("unknown update channel %q: use one of %s",
				args[1], strings.Join(client.UpdateChannels, ", ")))
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		cluster, lookupError := apiClient.GetClusterByID(clusterID)
		if lookupError != nil {
			return fmt.Errorf("looking up cluster %q: %w", clusterID, lookupError)
		}
		if _, supported := upgradeFunctionForKind(cluster.Kind); !supported {
			return unsupportedClusterKindError(args[0], cluster.Kind, "Kubernetes update channels")
		}
		result, setError := apiClient.SetUpdateChannel(cluster.Kind, clusterID, channel)
		if setError != nil {
			return fmt.Errorf("setting the update channel: %w", setError)
		}
		written, renderError := renderStructured(cmd, result)
		if renderError != nil || written {
			return renderError
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Update channel of %s is now %s. No upgrade was started.\n",
			args[0], result.Channel)
		return nil
	},
})

var clusterUpgradeRecommendCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "recommend <cluster_id|name>",
	Short: "Show the Kubernetes upgrade a cloud cluster's update channel recommends (closed beta)",
	Long: `Show the version the cluster's update channel recommends upgrading to, why, every
newer catalogue version with why the channel does or does not recommend it, and the
path to the recommended version: each hop, and the upgrade preflight of the first hop
against the cluster as it is now. Nothing is changed.

A version is held on the stable and fast channels while at least 2 of the fleet's
upgrades to it in the window shown failed and they are at least 20% of all of them.

Exit codes: 0 with a recommendation or when the cluster is up to date, 8 when the first
hop's preflight blocks. Update channels are in closed beta: an organisation that has not
been admitted is answered not found (exit 3).

Examples:
  ankra cluster upgrade recommend my-cluster
  ankra cluster upgrade recommend my-cluster -o json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		cluster, lookupError := apiClient.GetClusterByID(clusterID)
		if lookupError != nil {
			return fmt.Errorf("looking up cluster %q: %w", clusterID, lookupError)
		}
		if _, supported := upgradeFunctionForKind(cluster.Kind); !supported {
			return unsupportedClusterKindError(args[0], cluster.Kind, "Kubernetes update channels")
		}
		recommendation, readError := apiClient.GetUpgradeRecommendation(cluster.Kind, clusterID)
		if readError != nil {
			return fmt.Errorf("reading the upgrade recommendation: %w", readError)
		}
		written, renderError := renderStructured(cmd, recommendation)
		if renderError != nil {
			return renderError
		}
		if !written {
			printUpgradeRecommendation(cmd.OutOrStdout(), recommendation)
		}
		if firstHopPreflightBlocks(recommendation) {
			return withExitCode(exitBlocked, errUpgradePreflightBlocked)
		}
		return nil
	},
})

// firstHopPreflightBlocks answers whether the recommended path's first hop
// has a preflight whose verdict blocks.
func firstHopPreflightBlocks(recommendation *client.UpgradeRecommendation) bool {
	if recommendation.Path == nil || len(recommendation.Path.Hops) == 0 {
		return false
	}
	preflight := recommendation.Path.Hops[0].Preflight
	return preflight != nil && preflight.Verdict == client.UpgradePreflightVerdictBlocked
}

// printUpgradeRecommendation renders a recommendation: the channel and
// verdict, the versions the channel judged, and the path.
func printUpgradeRecommendation(out io.Writer, recommendation *client.UpgradeRecommendation) {
	_, _ = fmt.Fprintf(out, "Channel: %s   Running: %s (%s)   Default minor: %s\n",
		recommendation.Channel, recommendation.CurrentVersion, recommendation.Distribution, recommendation.DefaultMinor)
	if recommendation.CurrentVersion != "" && !recommendation.IsCurrentMinorSupported {
		_, _ = fmt.Fprintln(out, text.FgYellow.Sprint("The cluster's minor version is no longer in the catalogue."))
	}
	if recommendation.RecommendedVersion != nil {
		_, _ = fmt.Fprintf(out, "Recommended: %s\n", text.FgGreen.Sprint(*recommendation.RecommendedVersion))
	} else {
		_, _ = fmt.Fprintln(out, "Recommended: nothing")
	}
	_, _ = fmt.Fprintln(out, recommendation.Reason)

	if len(recommendation.Versions) > 0 {
		versionsTable := table.NewWriter()
		versionsTable.SetOutputMirror(out)
		versionsTable.SetStyle(table.StyleRounded)
		versionsTable.AppendHeader(table.Row{"Version", "Eligible", "Fleet (ok/failed)", "Why"})
		versionsTable.SetColumnConfigs([]table.ColumnConfig{{Number: 4, WidthMax: 90}})
		for _, version := range recommendation.Versions {
			eligible := text.FgYellow.Sprint("no")
			if version.IsEligible {
				eligible = text.FgGreen.Sprint("yes")
			}
			versionsTable.AppendRow(table.Row{version.Version, eligible,
				fmt.Sprintf("%d/%d", version.FleetSucceeded, version.FleetFailed), version.Reason})
		}
		versionsTable.Render()
		_, _ = fmt.Fprintf(out, "Fleet outcomes cover the last %d days.\n", recommendation.FleetLookbackDays)
	}

	path := recommendation.Path
	if path == nil {
		return
	}
	hopVersions := make([]string, 0, len(path.Hops))
	for _, hop := range path.Hops {
		hopVersions = append(hopVersions, hop.Version)
	}
	_, _ = fmt.Fprintf(out, "Path: %s -> %s\n", path.FromVersion, strings.Join(hopVersions, " -> "))
	if path.Refusal != nil {
		_, _ = fmt.Fprintf(out, "%s %s\n", text.FgRed.Sprint("An upgrade would be refused now:"), path.Refusal.Message)
	}
	if len(path.Hops) > 0 && path.Hops[0].Preflight != nil {
		printUpgradePreflight(out, path.Hops[0].Preflight)
	}
	_, _ = fmt.Fprintf(out, "Start it with: ankra cluster upgrade <cluster> %s\n", path.TargetVersion)
}

func init() {
	registerStructuredOutputFlags(clusterUpgradeChannelCmd)
	registerStructuredOutputFlags(clusterUpgradeRecommendCmd)
	clusterUpgradeCmd.AddCommand(clusterUpgradeChannelCmd)
	clusterUpgradeCmd.AddCommand(clusterUpgradeRecommendCmd)
}
