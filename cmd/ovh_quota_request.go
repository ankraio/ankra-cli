package cmd

// OVHcloud quota tiers and quota increases (ankra-ujbj6s.39):
//
//	ankra credentials ovh quotas tiers <credential> --region DE1
//	ankra credentials ovh quotas request <credential> --region DE1 --dimension vcpus --limit 128
//
// OVHcloud sells a region's limits in named quota tiers, and its API lets a
// project switch a region to any tier it is allowed. The request goes through
// the platform's quota lane, which keeps the rails (one call at most doubles
// a limit, never lowers one, picks the smallest tier that reaches the value
// and lowers nothing, and records the change in the organisation's audit
// log); this command shows what it is about to ask for, with OVHcloud's
// billing note, and asks before it does.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// ovhQuotaTierDimensions are the limits an OVHcloud quota tier carries, in
// the platform's names: what --dimension accepts.
var ovhQuotaTierDimensions = []string{"vcpus", "instances", "memory_gb", "volume_gb", "volumes", "networks", "subnets"}

// ovhQuotaTierTableDimensions are the tier columns the table shows; -o json
// carries every limit.
var ovhQuotaTierTableDimensions = []string{"vcpus", "instances", "memory_gb", "volume_gb", "volumes"}

// ovhQuotaRequestTimeout bounds the increase call: the platform follows
// OVHcloud's operation for up to 20 seconds and reads the quota around it.
const ovhQuotaRequestTimeout = 2 * time.Minute

// ovhQuotaSubcommands are the OVHcloud-only verbs under
// `ankra credentials ovh quotas`.
func ovhQuotaSubcommands() []*cobra.Command {
	tiersCmd := newOvhQuotaTiersCmd()
	requestCmd := newOvhQuotaRequestCmd()
	registerStructuredOutputFlags(tiersCmd, requestCmd)
	return []*cobra.Command{tiersCmd, requestCmd}
}

func newOvhQuotaTiersCmd() *cobra.Command {
	command := &cobra.Command{
		Use:   "tiers <credential>",
		Short: "List the OVHcloud quota tiers a region of the project can switch to",
		Long: "OVHcloud sells a region's limits in named quota tiers. This lists the region's limits now and every tier " +
			"OVHcloud allows the project to switch it to, with what each tier sets, which one is current, and which " +
			"limits a tier would lower (the platform never picks such a tier). A limit OVHcloud does not report is " +
			"shown as unknown.\n\n" +
			"Raise a limit with `ankra credentials ovh quotas request`. Name the credential by id or by name. " +
			"Reading it needs credentials.read.",
		Example: `  ankra credentials ovh quotas tiers ovh-ci --region DE1
  ankra credentials ovh quotas tiers 0b7c4d11-5f6a-4b8c-9d0e-1f2a3b4c5d6e --region GRA11 -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
				return formatError
			}
			region, regionError := ovhQuotaRegionFlag(cmd)
			if regionError != nil {
				return regionError
			}
			credentialID, resolveError := resolveProviderCredentialID("ovh", args[0])
			if resolveError != nil {
				return resolveError
			}
			report, readError := apiClient.GetOvhQuotaTiers(credentialID, region)
			if readError != nil {
				return providerQuotaError(fmt.Sprintf("reading the OVHcloud quota tiers of %s for credential %s", region, args[0]), readError)
			}
			if handled, renderError := renderStructured(cmd, report); renderError != nil || handled {
				return renderError
			}
			printOvhQuotaTiers(cmd.OutOrStdout(), args[0], report)
			return nil
		},
	}
	command.Flags().String("region", "", "OVHcloud region whose tiers to list, for example DE1 (required)")
	return command
}

func newOvhQuotaRequestCmd() *cobra.Command {
	command := &cobra.Command{
		Use:   "request <credential>",
		Short: "Raise an OVHcloud limit in a region by switching it to a larger quota tier",
		Long: "Ask the platform to raise one limit of the OVHcloud project behind a credential, in one region. OVHcloud " +
			"sells limits in tiers, so the platform switches the region to the smallest allowed tier whose limit reaches " +
			"--limit and that lowers no other limit, follows OVHcloud's operation, and reads the limit back. A tier moves " +
			"every limit of the region together; the command lists what it expects to change before it asks.\n\n" +
			"One call may at most double a limit (or add 16 to a small one) and never lowers one: the platform refuses " +
			"anything else and names the value it would accept. When no allowed tier reaches --limit, nothing is changed " +
			"and the answer says how to ask OVHcloud for more.\n\n" +
			"Cost: OVHcloud's guide says a manual quota increase is billed immediately, as Public Cloud credit charged " +
			"to the account's default payment method and drawn down by later usage. It does not say whether a tier " +
			"change through the API is billed the same way, so treat it as possibly billed and check the project's " +
			"billing.\n\n" +
			"It asks before it runs; --yes skips the question, and without a terminal --yes is required. Exit 0 when " +
			"the new limit reads back, exit 9 when OVHcloud is still applying it or when a person has to ask OVHcloud. " +
			"It needs credentials.write, and the credential's consumer key needs POST on " +
			"/cloud/project/<project>/region/*/quota (the documented GET, POST, PUT and DELETE on /cloud/project/* " +
			"include it).",
		Example: `  ankra credentials ovh quotas request ovh-ci --region DE1 --dimension vcpus --limit 128
  ankra credentials ovh quotas request ovh-ci --region DE1 --dimension memory_gb --limit 512 --reason "CI pool growth" --yes -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
				return formatError
			}
			region, regionError := ovhQuotaRegionFlag(cmd)
			if regionError != nil {
				return regionError
			}
			dimension, dimensionError := ovhQuotaDimensionFlag(cmd)
			if dimensionError != nil {
				return dimensionError
			}
			limit, _ := cmd.Flags().GetInt("limit")
			if limit <= 0 {
				return withExitCode(exitUsage, errors.New("--limit is required: the value the limit should reach, in its unit (GiB for memory_gb and volume_gb)"))
			}
			reason, _ := cmd.Flags().GetString("reason")

			credentialID, resolveError := resolveProviderCredentialID("ovh", args[0])
			if resolveError != nil {
				return resolveError
			}
			tiers, readError := apiClient.GetOvhQuotaTiers(credentialID, region)
			if readError != nil {
				return providerQuotaError(fmt.Sprintf("reading the OVHcloud quota tiers of %s for credential %s", region, args[0]), readError)
			}
			current := ovhQuotaLimitOf(tiers.Current, dimension)
			if current == nil {
				// The platform refuses a raise it cannot check against the
				// limit in force, so asking would only lead to that refusal.
				return withExitCode(exitBlocked, fmt.Errorf(
					"OVHcloud does not report the current %s limit in %s, so Ankra cannot check that a tier would raise it "+
						"rather than lower it; nothing was changed. Raise it in the OVHcloud Control Panel: the Public Cloud "+
						"project, Project Management, the Quotas tab",
					strings.ToLower(quotaDimensionLabel(dimension)), region))
			}
			if float64(limit) <= *current {
				return withExitCode(exitUsage, fmt.Errorf(
					"the %s limit in %s is already %s; this command only raises limits",
					strings.ToLower(quotaDimensionLabel(dimension)), region, ovhQuotaAmount(current, dimension)))
			}
			if confirmError := confirmOvhQuotaRequest(cmd, args[0], region, dimension, limit, tiers); confirmError != nil {
				return confirmError
			}

			parent := cmd.Context()
			if parent == nil {
				parent = context.Background()
			}
			ctx, cancel := context.WithTimeout(parent, ovhQuotaRequestTimeout)
			defer cancel()
			outcome, requestError := apiClient.RequestOvhQuotaIncrease(ctx, credentialID, client.QuotaIncreaseRequest{
				Dimension: dimension, NewLimit: limit, Location: region, Reason: reason,
			})
			if requestError != nil {
				return providerQuotaError(fmt.Sprintf("raising the %s limit in %s for credential %s", dimension, region, args[0]), requestError)
			}
			if handled, renderError := renderStructured(cmd, outcome); renderError != nil {
				return renderError
			} else if !handled {
				printOvhQuotaOutcome(cmd.OutOrStdout(), outcome)
			}
			return ovhQuotaOutcomeExit(args[0], outcome)
		},
	}
	command.Flags().String("region", "", "OVHcloud region, for example DE1 (required)")
	command.Flags().String("dimension", "", "Limit to raise: "+strings.Join(ovhQuotaTierDimensions, ", ")+" (required)")
	command.Flags().Int("limit", 0, "Value the limit should reach, in its unit: a count, or GiB for memory_gb and volume_gb (required)")
	command.Flags().String("reason", "", "Why the limit has to grow; recorded in the organisation's audit log")
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation")
	return command
}

// ovhQuotaRegionFlag reads --region, upper-cased the way OVHcloud names
// regions.
func ovhQuotaRegionFlag(cmd *cobra.Command) (string, error) {
	region, _ := cmd.Flags().GetString("region")
	region = strings.ToUpper(strings.TrimSpace(region))
	if region == "" {
		return "", withExitCode(exitUsage, errors.New("--region is required: OVHcloud limits are per region, for example --region DE1"))
	}
	return region, nil
}

// ovhQuotaDimensionFlag reads --dimension and accepts only a limit a tier
// carries.
func ovhQuotaDimensionFlag(cmd *cobra.Command) (string, error) {
	dimension, _ := cmd.Flags().GetString("dimension")
	dimension = strings.ToLower(strings.TrimSpace(dimension))
	for _, known := range ovhQuotaTierDimensions {
		if dimension == known {
			return dimension, nil
		}
	}
	if dimension == "" {
		return "", withExitCode(exitUsage, fmt.Errorf("--dimension is required: one of %s", strings.Join(ovhQuotaTierDimensions, ", ")))
	}
	return "", withExitCode(exitUsage, fmt.Errorf(
		"OVHcloud quota tiers carry %s, not %q; a limit no tier carries (load balancers, floating IPs) is raised by OVHcloud support",
		strings.Join(ovhQuotaTierDimensions, ", "), dimension))
}

// ovhQuotaLimitOf finds one dimension's limit; nil when it is not listed or
// OVHcloud did not report it.
func ovhQuotaLimitOf(limits []client.QuotaTierLimit, dimension string) *float64 {
	for _, limit := range limits {
		if limit.Dimension == dimension {
			return limit.Limit
		}
	}
	return nil
}

// ovhQuotaUnit is the unit of a tier dimension.
func ovhQuotaUnit(dimension string) string {
	if dimension == "memory_gb" || dimension == "volume_gb" {
		return "GB"
	}
	return "count"
}

// ovhQuotaAmount prints a limit, or "unknown" when OVHcloud did not report it.
func ovhQuotaAmount(value *float64, dimension string) string {
	if value == nil {
		return "unknown"
	}
	return formatQuotaAmount(*value, ovhQuotaUnit(dimension))
}

// expectedOvhQuotaTier is the tier the platform will pick, as far as the
// listing shows: the smallest whose limit reaches the value and that lowers
// nothing. The platform decides when it runs; this only lets the person
// approving see what they are approving.
func expectedOvhQuotaTier(report *client.OvhQuotaTierReport, dimension string, limit int) *client.OvhQuotaTier {
	var expected *client.OvhQuotaTier
	var expectedValue float64
	for index := range report.Tiers {
		tier := &report.Tiers[index]
		value := ovhQuotaLimitOf(tier.Limits, dimension)
		if value == nil || *value < float64(limit) || len(tier.Lowers) > 0 {
			continue
		}
		if expected == nil || *value < expectedValue || (*value == expectedValue && tier.Name < expected.Name) {
			expected, expectedValue = tier, *value
		}
	}
	return expected
}

// ovhQuotaTiersSilentOn counts the tiers that do not state the dimension's
// limit at all.
func ovhQuotaTiersSilentOn(report *client.OvhQuotaTierReport, dimension string) int {
	silent := 0
	for _, tier := range report.Tiers {
		if ovhQuotaLimitOf(tier.Limits, dimension) == nil {
			silent++
		}
	}
	return silent
}

// ovhQuotaTierChangeText lists what a tier changes against the region now.
func ovhQuotaTierChangeText(current []client.QuotaTierLimit, tier *client.OvhQuotaTier) string {
	parts := []string{}
	for _, limit := range tier.Limits {
		before := ovhQuotaLimitOf(current, limit.Dimension)
		if limit.Limit == nil || (before != nil && *before == *limit.Limit) {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %s -> %s", quotaDimensionLabel(limit.Dimension),
			ovhQuotaAmount(before, limit.Dimension), ovhQuotaAmount(limit.Limit, limit.Dimension)))
	}
	return strings.Join(parts, ", ")
}

// confirmOvhQuotaRequest says what the request asks OVHcloud for and what it
// may cost, and asks. Everything goes to stderr so -o json|yaml stays
// parseable. Without a terminal --yes is required: a script that never saw
// the cost line must not raise a spend ceiling by accident.
func confirmOvhQuotaRequest(cmd *cobra.Command, credential string, region string, dimension string, limit int,
	tiers *client.OvhQuotaTierReport) error {
	errOut := cmd.ErrOrStderr()
	label := strings.ToLower(quotaDimensionLabel(dimension))
	limitText := formatQuotaAmount(float64(limit), ovhQuotaUnit(dimension))
	_, _ = fmt.Fprintf(errOut, "This asks OVHcloud to raise the %s limit of region %s from %s to at least %s, for the project behind credential %s.\n",
		label, region, ovhQuotaAmount(ovhQuotaLimitOf(tiers.Current, dimension), dimension), limitText, credential)
	if expected := expectedOvhQuotaTier(tiers, dimension, limit); expected != nil {
		_, _ = fmt.Fprintf(errOut, "OVHcloud sells limits in tiers: the platform switches %s to the smallest allowed tier that reaches it and "+
			"lowers nothing, expected %s (%s). The platform decides when it runs.\n",
			region, expected.Name, ovhQuotaTierChangeText(tiers.Current, expected))
	} else {
		_, _ = fmt.Fprintf(errOut, "No tier OVHcloud allows this project in %s reaches %s without lowering another limit, so nothing will "+
			"be changed; the answer says how to ask OVHcloud for more.\n", region, limitText)
		if silent := ovhQuotaTiersSilentOn(tiers, dimension); silent > 0 {
			// A tier that does not state the limit is unknown, not too
			// small: say so, so the person does not read it as a refusal.
			_, _ = fmt.Fprintf(errOut, "%d of the tiers OVHcloud lists do not state a %s limit, so neither this preview nor the platform "+
				"can count them as reaching it.\n", silent, label)
		}
	}
	if tiers.CostImplication != "" {
		_, _ = fmt.Fprintf(errOut, "Cost: %s\n", tiers.CostImplication)
	}
	yes, _ := cmd.Flags().GetBool("yes")
	if yes {
		_, _ = fmt.Fprintln(errOut)
		return nil
	}
	if !promptIsInteractive(cmd.InOrStdin()) {
		return withExitCode(exitUsage, errors.New(
			"raising an OVHcloud limit may be billed and needs confirmation, but there is no terminal to ask on; "+
				"re-run with --yes to confirm"))
	}
	if promptError := confirmPrompt(cmd.InOrStdin(), errOut, "\nRaise it? [y/N]: ", false); promptError != nil {
		if errors.Is(promptError, errCancelled) {
			return promptError
		}
		return fmt.Errorf("reading the confirmation: %w", promptError)
	}
	return nil
}

// printOvhQuotaTiers renders a region's limits and its allowed tiers.
func printOvhQuotaTiers(out io.Writer, credential string, report *client.OvhQuotaTierReport) {
	currentParts := []string{}
	for _, limit := range report.Current {
		currentParts = append(currentParts, quotaDimensionLabel(limit.Dimension)+" "+ovhQuotaAmount(limit.Limit, limit.Dimension))
	}
	_, _ = fmt.Fprintf(out, "Limits in %s now: %s.\n\n", report.Region, strings.Join(currentParts, ", "))
	if len(report.Tiers) == 0 {
		_, _ = fmt.Fprintf(out, "OVHcloud lists no quota tier this project can switch %s to.\n", report.Region)
	} else {
		tierTable := table.NewWriter()
		tierTable.SetOutputMirror(out)
		tierTable.SetStyle(table.StyleRounded)
		header := table.Row{"Tier"}
		for _, dimension := range ovhQuotaTierTableDimensions {
			header = append(header, quotaDimensionLabel(dimension))
		}
		header = append(header, "Now", "Lowers")
		tierTable.AppendHeader(header)
		for _, tier := range report.Tiers {
			row := table.Row{tier.Name}
			for _, dimension := range ovhQuotaTierTableDimensions {
				row = append(row, ovhQuotaAmount(ovhQuotaLimitOf(tier.Limits, dimension), dimension))
			}
			now := ""
			if tier.IsCurrent {
				now = "current"
			}
			lowers := "-"
			if len(tier.Lowers) > 0 {
				labels := make([]string, 0, len(tier.Lowers))
				for _, dimension := range tier.Lowers {
					labels = append(labels, strings.ToLower(quotaDimensionLabel(dimension)))
				}
				lowers = strings.Join(labels, ", ")
			}
			tierTable.AppendRow(append(row, now, lowers))
		}
		tierTable.Render()
	}
	_, _ = fmt.Fprintf(out, "\nRaise a limit with `ankra credentials ovh quotas request %s --region %s --dimension vcpus --limit <n>`: "+
		"the platform takes the smallest tier that reaches it and lowers nothing.\n", credential, report.Region)
	if report.CostImplication != "" {
		_, _ = fmt.Fprintf(out, "Cost: %s\n", report.CostImplication)
	}
}

// printOvhQuotaOutcome renders where the increase landed.
func printOvhQuotaOutcome(out io.Writer, outcome *client.QuotaIncreaseOutcome) {
	_, _ = fmt.Fprintln(out, outcome.Detail)
	if len(outcome.TierChanges) > 0 {
		_, _ = fmt.Fprintf(out, "\nTier %s sets:\n", outcome.ProviderTier)
		for _, change := range outcome.TierChanges {
			_, _ = fmt.Fprintf(out, "  %s: %s -> %s\n", quotaDimensionLabel(change.Dimension),
				ovhQuotaAmount(change.Previous, change.Dimension), ovhQuotaAmount(change.New, change.Dimension))
		}
	}
	if outcome.ProviderRequestID != "" {
		_, _ = fmt.Fprintf(out, "OVHcloud operation: %s (%s)\n", outcome.ProviderRequestID, outcome.ProviderState)
	}
	if escalation := outcome.Escalation; escalation != nil {
		if escalation.Increase.Instructions != "" {
			_, _ = fmt.Fprintf(out, "\nWhat to do: %s\n", escalation.Increase.Instructions)
		}
		if escalation.RequestText != "" {
			_, _ = fmt.Fprintf(out, "Request text: %s\n", escalation.RequestText)
		}
	}
}

// ovhQuotaOutcomeExit maps the outcome onto the exit contract: 0 when the
// new limit is in force, 9 when the work is unfinished (OVHcloud is still
// applying it, or a person has to ask OVHcloud).
func ovhQuotaOutcomeExit(credential string, outcome *client.QuotaIncreaseOutcome) error {
	switch outcome.Status {
	case client.QuotaIncreaseApplied:
		return nil
	case client.QuotaIncreaseSubmitted:
		return withExitCode(exitWaiting, fmt.Errorf(
			"OVHcloud is still applying the new limit; check it with `ankra credentials ovh quotas %s` before provisioning against it",
			credential))
	case client.QuotaIncreaseManualActionRequired:
		return withExitCode(exitWaiting, errors.New(
			"the limit was not raised: no allowed tier reaches it, so a person has to ask OVHcloud"))
	default:
		return fmt.Errorf("the platform answered status %q, which this version of the CLI does not know", outcome.Status)
	}
}
