package client

import (
	"net/http"
	"sort"
	"strings"
	"time"
)

const (
	billingStandingPath = "/api/v1/org/billing/standing"
	billingWalletPath   = "/api/v1/org/billing/wallet"
)

// BillingStanding is the organisation's billing standing: whether overdue
// invoices, the prepaid wallet or the free tier restrict what it may do, and
// which actions that gates. -o json prints the platform's whole answer.
type BillingStanding struct {
	RawDocument       `json:"-" yaml:"-"`
	State             string   `json:"state" yaml:"state"`
	Reason            string   `json:"reason" yaml:"reason"`
	Message           string   `json:"message" yaml:"message"`
	Restricted        bool     `json:"restricted" yaml:"restricted"`
	Enforced          bool     `json:"enforced" yaml:"enforced"`
	OverdueInvoices   int      `json:"overdue_invoices" yaml:"overdue_invoices"`
	OldestOverdueDays int      `json:"oldest_overdue_days" yaml:"oldest_overdue_days"`
	OverdueCents      int64    `json:"overdue_cents" yaml:"overdue_cents"`
	GatedActions      []string `json:"gated_actions" yaml:"gated_actions"`
	WalletState       string   `json:"wallet_state" yaml:"wallet_state"`
	FreeTierStanding  string   `json:"free_tier_standing" yaml:"free_tier_standing"`
	CreditLimitCents  *int64   `json:"credit_limit_cents" yaml:"credit_limit_cents"`
}

// Wallet is the organisation's prepaid credit wallet. -o json prints the
// platform's whole answer, credit lots included.
//
// SpendableDisplay is what the organisation can spend: the net position less
// the Ankra Cloud usage not drawn from the wallet yet, which the platform
// explains in SpendableNote. Both are empty from a platform that predates them,
// and CloudUsage is nil then. The table states one balance, CreditLeftDisplay,
// as the Plan and billing page does (ankra-ihf6zq): the balance, the net
// position and what is left of each credit stay in the structured output.
type Wallet struct {
	RawDocument        `json:"-" yaml:"-"`
	Present            bool        `json:"present" yaml:"present"`
	State              string      `json:"state" yaml:"state"`
	Currency           string      `json:"currency" yaml:"currency"`
	BalanceMicros      int64       `json:"balance_micros" yaml:"balance_micros"`
	BalanceDisplay     string      `json:"balance_display" yaml:"balance_display"`
	OverdraftMicros    int64       `json:"overdraft_micros" yaml:"overdraft_micros"`
	NetPositionMicros  int64       `json:"net_position_micros" yaml:"net_position_micros"`
	NetPositionDisplay string      `json:"net_position_display" yaml:"net_position_display"`
	FrozenAt           *string     `json:"frozen_at" yaml:"frozen_at"`
	FrozenReason       *string     `json:"frozen_reason" yaml:"frozen_reason"`
	TopUpsEnabled      bool        `json:"top_ups_enabled" yaml:"top_ups_enabled"`
	Lots               []WalletLot `json:"lots" yaml:"lots"`

	// SpendableMicros is nil from a platform that predates it.
	SpendableMicros    *int64            `json:"spendable_micros" yaml:"spendable_micros"`
	SpendableDisplay   string            `json:"spendable_display" yaml:"spendable_display"`
	SpendableNote      string            `json:"spendable_note" yaml:"spendable_note"`
	CloudUsage         *WalletCloudUsage `json:"cloud_usage" yaml:"cloud_usage"`
	SpendPerDayDisplay string            `json:"spend_per_day_display" yaml:"spend_per_day_display"`
	Runway             *WalletRunway     `json:"runway" yaml:"runway"`
	// LowCreditStage is how close the credit is to running out, read from the
	// runway while something spends it and from the EUR 5 floor when nothing
	// does: none, first or final, the same reading the low-credit email goes
	// by. Empty from a platform that predates it.
	LowCreditStage string `json:"low_credit_stage" yaml:"low_credit_stage"`
}

// WalletLot is one credit in the wallet: what is left of it and when it
// expires (nil when it never does).
type WalletLot struct {
	RemainingMicros int64   `json:"remaining_micros" yaml:"remaining_micros"`
	ExpiresAt       *string `json:"expires_at" yaml:"expires_at"`
}

// CreditLeftDisplay is the one balance the wallet table states: the credit the
// organisation can spend, or the net position from a platform that predates
// the spendable balance. A balance below zero is written with its sign in
// front, -€3.20, as the Plan and billing page writes it (the platform writes
// €-3.20).
func (w Wallet) CreditLeftDisplay() string {
	display := w.SpendableDisplay
	if display == "" {
		display = w.NetPositionDisplay
	}
	if display == "" {
		display = w.BalanceDisplay
	}
	if rest, negative := strings.CutPrefix(display, "€-"); negative {
		return "-€" + rest
	}
	return display
}

// cloudUsageMissing reports whether Ankra Cloud usage is missing from the
// credit left: none of it reported (unknown) or only what came after an old
// report (stale).
func (w Wallet) cloudUsageMissing() bool {
	return w.CloudUsage != nil && (w.CloudUsage.Status == "stale" || w.CloudUsage.Status == "unknown")
}

// CloudUsageMissing reports whether the credit left can be lower than stated
// because Ankra Cloud usage is missing from it. A wallet no credit holds
// anything of cannot go lower, because Ankra Cloud draws only what a credit
// can pay, so it is false then, as on the Plan and billing page. Only then
// does the platform's SpendableNote say something the table's rows do not.
func (w Wallet) CloudUsageMissing() bool {
	if !w.cloudUsageMissing() {
		return false
	}
	for _, lot := range w.Lots {
		if lot.RemainingMicros > 0 {
			return true
		}
	}
	return false
}

// ShownState is the state to show, read as the Plan and billing page reads it
// (ankra-frontend src/server/organisationWallet.ts shownState). The funded and
// low rungs follow the low-credit stage, so "low" means the current spend uses
// the credit up, or reaches the expiry of its last part, within about a week,
// or, when nothing spends it, that less than EUR 5 is left. Two cases the stage
// alone gets wrong:
//
//   - Ankra Cloud usage that holds all of the credit leaves nothing to spend:
//     cloud_held for an organisation that pays with credit, and none_left for
//     one Ankra invoices, which gets the stage none whatever is left.
//   - A stage worked out while Ankra Cloud's usage is missing or old never
//     takes a warning back: stage none then keeps the platform's own state.
//
// Any other state, and every state from a platform that predates the stage,
// is shown as the platform states it.
func (w Wallet) ShownState() string {
	if w.State != "funded" && w.State != "low" {
		return w.State
	}
	stage := w.LowCreditStage
	if stage != "" && w.SpendableMicros != nil && *w.SpendableMicros <= 0 {
		if stage == "none" {
			return "none_left"
		}
		return "cloud_held"
	}
	switch stage {
	case "none":
		if w.cloudUsageMissing() {
			return w.State
		}
		return "funded"
	case "first", "final":
		return "low"
	}
	return w.State
}

// WalletExpiry is when the credit left expires: the first and the last day,
// and whether all of it does. Days only, never how much, so the table states
// one balance.
type WalletExpiry struct {
	First time.Time
	Last  time.Time
	All   bool
}

// InOverdraft says whether the wallet is past zero, as the Plan and billing
// page reads it: usage beyond the credit is taken from the next credit added,
// so when a credit expires is not worth saying.
func (w Wallet) InOverdraft() bool {
	return w.OverdraftMicros > 0 || w.NetPositionMicros < 0
}

// Expiry is when the credit left expires, read as the Plan and billing page
// reads it (ankra-frontend organisationWallet.ts expiryOf): the credits that
// still hold something, soonest to expire first and credit that never expires
// last, less the Ankra Cloud usage not drawn yet and what the credits hold
// beyond the net position, taken off the first of them as the platform's
// runway takes them. Nil when none of the credit left expires.
func (w Wallet) Expiry() *WalletExpiry {
	type openLot struct {
		expiresAt *time.Time
		micros    int64
	}
	lots := make([]openLot, 0, len(w.Lots))
	held := int64(0)
	for _, lot := range w.Lots {
		micros := max(0, lot.RemainingMicros)
		lots = append(lots, openLot{expiresAt: walletTime(lot.ExpiresAt), micros: micros})
		held += micros
	}
	sort.SliceStable(lots, func(a, b int) bool {
		switch {
		case lots[a].expiresAt == nil:
			return false
		case lots[b].expiresAt == nil:
			return true
		}
		return lots[a].expiresAt.Before(*lots[b].expiresAt)
	})
	net := w.NetPositionMicros
	spendable := net
	if w.SpendableMicros != nil {
		spendable = *w.SpendableMicros
	}
	taken := max(0, net-spendable) + max(0, held-net)
	var expiry *WalletExpiry
	openCount, expiringCount := 0, 0
	for _, lot := range lots {
		used := min(taken, lot.micros)
		taken -= used
		if lot.micros-used <= 0 {
			continue
		}
		openCount++
		if lot.expiresAt == nil {
			continue
		}
		expiringCount++
		if expiry == nil {
			expiry = &WalletExpiry{First: *lot.expiresAt}
		}
		expiry.Last = *lot.expiresAt
	}
	if expiry != nil {
		expiry.All = expiringCount == openCount
	}
	return expiry
}

// walletTime reads one of the wallet's timestamps as UTC; a time the platform
// writes without a zone is UTC. Nil when there is none or it cannot be read.
func walletTime(value *string) *time.Time {
	if value == nil || *value == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999"} {
		if parsed, parseError := time.Parse(layout, *value); parseError == nil {
			utc := parsed.UTC()
			return &utc
		}
	}
	return nil
}

// RunsOutTime is when the credit runs out at the current spend, as UTC; nil
// unless the runway says so.
func (w Wallet) RunsOutTime() *time.Time {
	if w.Runway == nil {
		return nil
	}
	return walletTime(w.Runway.RunsOutAt)
}

// WalletCloudUsage is the Ankra Cloud usage held against the wallet until its
// invoice draws it. Status is none (no Ankra Cloud account), current, stale
// (the figure is older than half an hour) or unknown (Ankra Cloud has not
// reported one, so nothing is subtracted).
type WalletCloudUsage struct {
	Status      string `json:"status" yaml:"status"`
	HeldMicros  int64  `json:"held_micros" yaml:"held_micros"`
	HeldDisplay string `json:"held_display" yaml:"held_display"`
}

// WalletRunway is how long the spendable balance lasts at the current spend,
// spending the credit that expires first first and dropping what is left of
// it at its expiry: State is lasting (RunsOutAt says when), out, or no_spend
// (nothing is spending and some of the credit never expires). EndsBy says
// whether the credit runs out by being spent or because the last of it
// expires; LapsesDisplay is the credit that expires before the spend reaches
// it. Both are empty from a platform that predates them.
type WalletRunway struct {
	State         string  `json:"state" yaml:"state"`
	Hours         int64   `json:"hours" yaml:"hours"`
	RunsOutAt     *string `json:"runs_out_at" yaml:"runs_out_at"`
	EndsBy        *string `json:"ends_by" yaml:"ends_by"`
	LapsesMicros  int64   `json:"lapses_micros" yaml:"lapses_micros"`
	LapsesDisplay string  `json:"lapses_display" yaml:"lapses_display"`
}

// GetBillingStanding reads the token organisation's billing standing.
func (c *Client) GetBillingStanding() (*BillingStanding, error) {
	var standing BillingStanding
	if getError := c.sendJSON(http.MethodGet, c.BaseURL+billingStandingPath, nil, &standing); getError != nil {
		return nil, getError
	}
	return &standing, nil
}

// GetWallet reads the token organisation's prepaid credit wallet.
func (c *Client) GetWallet() (*Wallet, error) {
	var wallet Wallet
	if getError := c.sendJSON(http.MethodGet, c.BaseURL+billingWalletPath, nil, &wallet); getError != nil {
		return nil, getError
	}
	return &wallet, nil
}
