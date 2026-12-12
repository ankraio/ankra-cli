package cmd

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// credentialUsageDefaultWindowHours and credentialUsageMaximumWindowHours
// mirror the window the platform keeps per-credential call counts for: seven
// days.
const (
	credentialUsageDefaultWindowHours = 24
	credentialUsageMaximumWindowHours = 168
)

var credentialsUsageCmd = &cobra.Command{
	Use:   "usage <credential_id|name>",
	Short: "Show how many calls Ankra made to GitHub, GitLab or Bitbucket with a credential",
	Long: "Read how many calls Ankra made to the provider with a source-control credential, " +
		"by feature and by hour, and how many the provider refused for rate, timed out or failed.\n\n" +
		"Providers count their API limits per credential. When a credential is a person's own " +
		"login, Ankra's calls and that person's share one allowance; this command says how much " +
		"of it was Ankra, and which part of Ankra.",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		windowHours, _ := cmd.Flags().GetInt("window-hours")
		if windowHours < 1 || windowHours > credentialUsageMaximumWindowHours {
			return withExitCode(exitUsage, fmt.Errorf("--window-hours must be between 1 and %d", credentialUsageMaximumWindowHours))
		}
		credentialID, resolveError := resolveCredentialID(args[0])
		if resolveError != nil {
			return resolveError
		}

		usage, usageError := apiClient.GetCredentialCallUsage(credentialID, windowHours)
		if usageError != nil {
			var unexpected *client.UnexpectedResponseError
			if errors.As(usageError, &unexpected) && unexpected.StatusCode == http.StatusNotFound {
				return withExitCode(exitNotFound, fmt.Errorf("credential %q not found; run `ankra credentials list` to see available credentials", args[0]))
			}
			return fmt.Errorf("reading credential usage: %w", usageError)
		}

		if rendered, renderError := renderStructured(cmd, usage); rendered || renderError != nil {
			return renderError
		}
		printCredentialCallUsage(usage)
		return nil
	},
}

// printCredentialCallUsage renders the usage for a person: the totals, the
// last hour, what the provider said about the allowance, the features that
// made the calls, and what to do about a shared limit.
func printCredentialCallUsage(usage *client.CredentialCallUsage) {
	fmt.Printf("Credential: %s (%s)\n", usage.CredentialName, usage.Provider)
	if usage.AccountType != nil && *usage.AccountType != "" {
		fmt.Printf("  Account type: %s\n", *usage.AccountType)
	}
	fmt.Printf("  Window:       last %d hours (%s to %s)\n", usage.WindowHours, usage.WindowStart, usage.WindowEnd)
	fmt.Printf("  Calls:        %s\n", describeCallUsageCounts(usage.Totals))
	fmt.Printf("  Last hour:    %s\n", describeCallUsageCounts(usage.LastHour))
	fmt.Printf("  Rate limit:   %s\n", describeReportedCount(usage.RateLimit.Limit))
	fmt.Printf("  Lowest remaining in the last hour: %s\n", describeReportedCount(usage.RateLimit.LowestRemainingLastHour))
	fmt.Println()

	if len(usage.ByFeature) == 0 {
		fmt.Println("  No calls recorded in this window.")
	} else {
		features := append([]client.CredentialCallUsageByFeature(nil), usage.ByFeature...)
		sort.SliceStable(features, func(left int, right int) bool {
			return features[left].Calls > features[right].Calls
		})
		writer := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(writer, "  FEATURE\tKIND\tCALLS\tRATE LIMITED\tTIMEOUTS\tERRORS")
		for _, feature := range features {
			fmt.Fprintf(writer, "  %s\t%s\t%d\t%d\t%d\t%d\n", feature.Feature, feature.Kind,
				feature.Calls, feature.RateLimited, feature.Timeouts, feature.Errors)
		}
		_ = writer.Flush()
	}

	if usage.Advice != nil && *usage.Advice != "" {
		fmt.Println()
		fmt.Printf("  %s\n", *usage.Advice)
	}
}

func describeCallUsageCounts(counts client.CredentialCallUsageCounts) string {
	return fmt.Sprintf("%d (%d rate limited, %d timed out, %d failed, %d near the limit)",
		counts.Calls, counts.RateLimited, counts.Timeouts, counts.Errors, counts.NearLimit)
}

// describeReportedCount prints a count the provider may not have sent. Not
// reported is a different fact from zero, and must not read as one.
func describeReportedCount(count *int64) string {
	if count == nil {
		return "not reported"
	}
	return fmt.Sprintf("%d", *count)
}

func init() {
	credentialsUsageCmd.Flags().Int("window-hours", credentialUsageDefaultWindowHours,
		fmt.Sprintf("How many hours back to read, 1 to %d", credentialUsageMaximumWindowHours))
	registerStructuredOutputFlags(credentialsUsageCmd)
	credentialsCmd.AddCommand(credentialsUsageCmd)
}
