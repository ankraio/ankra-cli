package cmd

import (
	"fmt"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// newOrgBillingCommand builds `ankra org billing`: the organisation's
// billing standing and prepaid wallet, read with billing.read.
func newOrgBillingCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "billing",
		Short: "Show the organisation's billing standing and prepaid wallet",
		Long: `Read the organisation's billing state. Both need billing.read.

  ankra org billing standing   whether billing restricts what the organisation may do
  ankra org billing wallet     the prepaid credit the organisation can spend

Ankra staff change a customer organisation's billing plan with
'ankra org billing plan set' (staff session only).`,
	}

	standing := &cobra.Command{
		Use:   "standing",
		Short: "Show whether overdue invoices, the wallet or the free tier restrict the organisation",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			billingStanding, getError := apiClient.GetBillingStanding()
			if getError != nil {
				return fmt.Errorf("reading the billing standing: %w", getError)
			}
			if rendered, renderError := renderStructured(cmd, billingStanding); rendered || renderError != nil {
				return renderError
			}
			writer := table.NewWriter()
			writer.SetOutputMirror(cmd.OutOrStdout())
			writer.SetStyle(table.StyleRounded)
			writer.AppendRow(table.Row{"State", billingStanding.State})
			writer.AppendRow(table.Row{"Restricted", billingStanding.Restricted})
			if billingStanding.Reason != "" {
				writer.AppendRow(table.Row{"Reason", billingStanding.Reason})
			}
			if billingStanding.OverdueInvoices > 0 {
				writer.AppendRow(table.Row{"Overdue invoices", fmt.Sprintf("%d (%.2f, oldest %d days)",
					billingStanding.OverdueInvoices, float64(billingStanding.OverdueCents)/100, billingStanding.OldestOverdueDays)})
			}
			if billingStanding.WalletState != "" {
				walletState, walletReadError := standingWalletCell(billingStanding.WalletState)
				if walletReadError != nil {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "The wallet could not be read, so its state does not say whether the credit runs out soon: %v\n", walletReadError)
				}
				writer.AppendRow(table.Row{"Wallet", walletState})
			}
			if billingStanding.FreeTierStanding != "" {
				writer.AppendRow(table.Row{"Free tier", billingStanding.FreeTierStanding})
			}
			if billingStanding.CreditLimitCents != nil {
				writer.AppendRow(table.Row{"Credit limit", fmt.Sprintf("%.2f", float64(*billingStanding.CreditLimitCents)/100)})
			}
			if len(billingStanding.GatedActions) > 0 {
				writer.AppendRow(table.Row{"Gated actions", strings.Join(billingStanding.GatedActions, ", ")})
			}
			writer.Render()
			if billingStanding.Message != "" {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), billingStanding.Message)
			}
			return nil
		},
	}

	wallet := &cobra.Command{
		Use:   "wallet",
		Short: "Show the prepaid credit the organisation can spend",
		Long: `Show the prepaid credit wallet with one balance, Credit left: what the
organisation can spend.

Ankra Cloud usage reaches the wallet when its monthly invoice is finalised.
Credit left has already taken off the Ankra Cloud usage not invoiced yet, and
the "Ankra Cloud, not invoiced yet" row shows how much that is. When Ankra
Cloud has not reported its usage, or its figure is old, the row and a line
under the table say so: Credit left can then be lower than shown.

Spend per day and Runs out say how long the credit lasts at the current
spend. Expires says when the credit, or part of it, expires: the part that
expires first is spent first, and what expires before the spend reaches it
does not make the credit last longer. It gives days, never an amount, so the
table states one balance.

-o json and -o yaml print the platform's whole answer: every field and
credit lot.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			creditWallet, getError := apiClient.GetWallet()
			if getError != nil {
				return fmt.Errorf("reading the wallet: %w", getError)
			}
			if rendered, renderError := renderStructured(cmd, creditWallet); rendered || renderError != nil {
				return renderError
			}
			out := cmd.OutOrStdout()
			if !creditWallet.Present {
				_, _ = fmt.Fprintln(out, "The organisation has no prepaid wallet.")
				return nil
			}
			writer := table.NewWriter()
			writer.SetOutputMirror(out)
			writer.SetStyle(table.StyleRounded)
			shownState := creditWallet.ShownState()
			creditLabel := "Credit left"
			if shownState == "frozen" {
				creditLabel = "Credit, frozen and not usable"
			}
			writer.AppendRow(table.Row{creditLabel, creditWallet.CreditLeftDisplay()})
			if usage := creditWallet.CloudUsage; usage != nil && usage.Status != "" && usage.Status != "none" {
				writer.AppendRow(table.Row{"Ankra Cloud, not invoiced yet", walletCloudUsageCell(*usage)})
			}
			if creditWallet.SpendPerDayDisplay != "" {
				writer.AppendRow(table.Row{"Spend per day", creditWallet.SpendPerDayDisplay})
			}
			if runway := creditWallet.Runway; runway != nil && runway.State == "lasting" && runway.RunsOutAt != nil {
				runsOut := *runway.RunsOutAt
				if at := creditWallet.RunsOutTime(); at != nil {
					runsOut = walletMinute(*at)
				}
				if runway.EndsBy != nil && *runway.EndsBy == "expiry" {
					runsOut += " (when the last of it expires)"
				}
				writer.AppendRow(table.Row{"Runs out", runsOut})
			}
			if expiry := creditWallet.Expiry(); expiry != nil && !creditWallet.InOverdraft() {
				writer.AppendRow(table.Row{"Expires", walletExpiryCell(*expiry, shownState != "frozen", creditWallet.Runway)})
			}
			writer.AppendRow(table.Row{"State", walletStateCell(shownState)})
			if creditWallet.FrozenReason != nil && *creditWallet.FrozenReason != "" {
				writer.AppendRow(table.Row{"Frozen", *creditWallet.FrozenReason})
			}
			writer.AppendRow(table.Row{"Top-ups", creditWallet.TopUpsEnabled})
			writer.Render()
			if creditWallet.SpendableNote != "" && creditWallet.CloudUsageMissing() {
				_, _ = fmt.Fprintln(out, creditWallet.SpendableNote)
			}
			return nil
		},
	}

	registerStructuredOutputFlags(standing, wallet)
	command.AddCommand(standing, wallet, orgBillingPlanCmd)
	return command
}

func init() {
	orgCmd.AddCommand(newOrgBillingCommand())
}

// standingWalletCell is the wallet's state in `billing standing`, read as
// `billing wallet` and the Plan and billing page read it: the platform's
// funded and low rungs go by a EUR 5 floor, so standing could say funded
// while the wallet says low. Those two cost a second read, of the wallet; when
// that read fails, the platform's state comes back with the error, for the
// caller to say so.
func standingWalletCell(state string) (string, error) {
	if state != "funded" && state != "low" {
		return state, nil
	}
	creditWallet, getError := apiClient.GetWallet()
	if getError != nil {
		return state, getError
	}
	if creditWallet == nil || !creditWallet.Present {
		return state, nil
	}
	return walletStateCell(creditWallet.ShownState()), nil
}

// walletStateCell is a shown wallet state in words; the two states of the
// page's own (client.Wallet.ShownState) say what they mean.
func walletStateCell(state string) string {
	switch state {
	case "cloud_held":
		return "out: Ankra Cloud usage not invoiced yet uses all of it"
	case "none_left":
		return "none left"
	}
	return state
}

// walletMinute writes a time to the minute, in UTC.
func walletMinute(at time.Time) string {
	return at.UTC().Format("2006-01-02 15:04 UTC")
}

// walletExpiryCell says when the credit left expires, in days and never an
// amount (ankra-ihf6zq: one balance), as the Plan and billing page does. Which
// part is spent first is left out for frozen credit, none of which is used.
// When the current spend does not reach all of it before it expires, it says
// so, still without an amount.
func walletExpiryCell(expiry client.WalletExpiry, used bool, runway *client.WalletRunway) string {
	day := func(at time.Time) string { return at.UTC().Format("2006-01-02") }
	var cell string
	switch {
	case day(expiry.First) == day(expiry.Last) && expiry.All:
		cell = day(expiry.First)
	case day(expiry.First) == day(expiry.Last):
		cell = day(expiry.First) + ", part of it"
		if used {
			cell += ", spent first"
		}
	default:
		cell = "in parts, " + day(expiry.First) + " to " + day(expiry.Last)
		if !expiry.All {
			cell = "some of it " + cell
		}
		if used {
			cell += ", soonest spent first"
		}
	}
	if used && runway != nil && runway.LapsesMicros > 0 {
		cell += "; some of it expires unspent at this spend"
	}
	return cell
}

// walletCloudUsageCell is the Ankra Cloud usage Credit left has already taken
// off, saying when the figure is old or missing: a missing figure is never
// shown as no usage. It is a cost, not a second balance.
func walletCloudUsageCell(usage client.WalletCloudUsage) string {
	switch usage.Status {
	case "current":
		if usage.HeldMicros > 0 {
			return usage.HeldDisplay + ", taken off Credit left"
		}
		return usage.HeldDisplay
	case "stale":
		if usage.HeldMicros > 0 {
			return usage.HeldDisplay + " (not current), taken off Credit left"
		}
		return usage.HeldDisplay + " (not current)"
	case "unknown":
		return "not reported yet, not counted"
	default:
		return fmt.Sprintf("not known: the platform answers %q, which this version of ankra does not know", usage.Status)
	}
}
