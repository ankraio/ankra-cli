package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

func newDomainsCommand() *cobra.Command {
	domainsCommand := &cobra.Command{
		Use:   "domains",
		Short: "Search for, buy and manage your organisation's domains",
		Long: `Search for a domain, buy it for your organisation, and set what it shows until
an application answers on it.

'ankra org domain' is something else: the root domain Ankra builds hostnames
under. 'ankra domains buy --use-as-ankra-domain' sets that one to a domain you
buy.`,
		Example: `  ankra domains search northstar
  ankra domains check northstar.dev
  ankra domains buy northstar.dev --registrant registrant.yaml
  ankra domains list`,
	}
	domainsCommand.AddCommand(newDomainsSearchCommand(), newDomainsCheckCommand(), newDomainsListCommand(), newDomainsBuyCommand(),
		newDomainsSetCommand(), newDomainsResendVerificationCommand(), newDomainsLandingPageCommand())
	return domainsCommand
}

// purchasedDomainListLimit is how many purchases the platform lists, newest
// first.
const purchasedDomainListLimit = 200

const (
	domainsListCheck       = "ankra domains list"
	domainLandingPageCheck = "ankra domains landing-page get"
)

// domainWriteError words a change to a domain or a landing page that did not
// work, or whose outcome is not known. check is the command that shows it.
func domainWriteError(action string, check string, writeError error) error {
	var answer *client.UnexpectedResponseError
	if errors.As(writeError, &answer) && answer.StatusCode == http.StatusBadGateway {
		// The platform answers 502, with a sentence, when it could not read
		// the registration service's own answer.
		return withExitCode(exitError, fmt.Errorf(
			"%s: the outcome is unknown, so it may or may not have been done (%w). Check with '%s' before you try again", action, writeError, check))
	}
	if unconfirmed := unconfirmedWrite(action, check, writeError); unconfirmed != nil {
		return unconfirmed
	}
	return fmt.Errorf("%s: %w", action, writeError)
}

// domainWriteAnswer hands on the answer of a change. An answer that does not
// say what was stored, by isRead over target, leaves the outcome open.
func domainWriteAnswer(document json.RawMessage, writeError error, action string, check string, target any, isRead func() bool) (json.RawMessage, error) {
	if writeError == nil {
		writeError = decodeDocument(document, target)
	}
	if writeError == nil && !isRead() {
		writeError = errors.New("the answer does not say what was done")
	}
	if writeError != nil {
		return nil, domainWriteError(action, check, writeError)
	}
	return document, nil
}

func domainMoney(cents int64, currency string) string {
	return fmt.Sprintf("%d.%02d %s", cents/100, cents%100, currency)
}

func optionalDomainMoney(cents *int64, currency string) string {
	if cents == nil || *cents <= 0 || currency == "" {
		return "-"
	}
	return domainMoney(*cents, currency)
}

func newDomainsSearchCommand() *cobra.Command {
	return newOperationCommand(operationCommand{
		use:   "search <name>",
		short: "Find the domains a name can be bought as, with their prices",
		long: `Find the domains a name can be bought as, with their prices. A name without an
ending, such as northstar, is looked up under every ending Ankra offers.`,
		example:   "  ankra domains search northstar",
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			query, queryError := requiredArgument(arguments, 0, "the name to search for")
			if queryError != nil {
				return nil, queryError
			}
			return apiClient.SearchDomainNames(command.Context(), query)
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var search struct {
				Results []struct {
					Name          string `json:"name"`
					Availability  string `json:"availability"`
					Currency      string `json:"currency"`
					PriceCents    *int64 `json:"price_cents"`
					RenewalCents  *int64 `json:"renewal_cents"`
					IsPurchasable bool   `json:"is_purchasable"`
				} `json:"results"`
			}
			if decodeError := decodeDocument(document, &search); decodeError != nil {
				return decodeError
			}
			if len(search.Results) == 0 {
				_, _ = fmt.Fprintln(out, "No domain found for that name.")
				return nil
			}
			rows := make([]table.Row, 0, len(search.Results))
			for _, result := range search.Results {
				canBeBought := yesOrNo(result.IsPurchasable)
				if result.Availability == "unknown" && !result.IsPurchasable {
					canBeBought = "not known"
				}
				rows = append(rows, table.Row{result.Name, result.Availability, canBeBought,
					optionalDomainMoney(result.PriceCents, result.Currency), optionalDomainMoney(result.RenewalCents, result.Currency)})
			}
			renderRoundedTable(out, table.Row{"Domain", "Availability", "Can be bought", "Price a year", "Renewal a year"}, rows)
			return nil
		},
	})
}

// domainOffer is the platform's answer about one name.
type domainOffer struct {
	Name                         string  `json:"name"`
	IsAvailable                  bool    `json:"is_available"`
	IsPremium                    bool    `json:"is_premium"`
	Currency                     string  `json:"currency"`
	PriceCents                   *int64  `json:"price_cents"`
	RenewalCents                 *int64  `json:"renewal_cents"`
	Reason                       *string `json:"reason"`
	RegistrationAgreementURL     *string `json:"registration_agreement_url"`
	RequiresIdentificationNumber *bool   `json:"requires_identification_number"`
	Suggestions                  []struct {
		Name        string `json:"name"`
		IsAvailable bool   `json:"is_available"`
	} `json:"suggestions"`
}

func (offer domainOffer) needsIdentificationNumber() bool {
	return offer.RequiresIdentificationNumber != nil && *offer.RequiresIdentificationNumber
}

func (offer domainOffer) printRefusal(out io.Writer) {
	_, _ = fmt.Fprintf(out, "%s cannot be bought", offer.Name)
	if reason := stringValue(offer.Reason); reason != "" {
		_, _ = fmt.Fprintf(out, " (%s)", strings.ReplaceAll(reason, "_", " "))
	}
	_, _ = fmt.Fprintln(out, ".")
	for _, suggestion := range offer.Suggestions {
		if suggestion.IsAvailable {
			_, _ = fmt.Fprintf(out, "  Available instead: %s\n", suggestion.Name)
		}
	}
}

func newDomainsCheckCommand() *cobra.Command {
	return newOperationCommand(operationCommand{
		use:       "check <domain>",
		aliases:   []string{"availability"},
		short:     "Show whether one domain can be bought, and its price",
		example:   "  ankra domains check northstar.dev",
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			name, nameError := requiredArgument(arguments, 0, "the domain")
			if nameError != nil {
				return nil, nameError
			}
			return apiClient.CheckDomainName(command.Context(), name)
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var offer domainOffer
			if decodeError := decodeDocument(document, &offer); decodeError != nil {
				return decodeError
			}
			if offer.Name == "" {
				return errors.New("the answer does not say whether the domain can be bought")
			}
			if !offer.IsAvailable {
				offer.printRefusal(out)
				return nil
			}
			_, _ = fmt.Fprintf(out, "%s is available.\n  Price a year:    %s\n  Renewal a year:  %s\n", offer.Name,
				optionalDomainMoney(offer.PriceCents, offer.Currency), optionalDomainMoney(offer.RenewalCents, offer.Currency))
			if offer.IsPremium {
				_, _ = fmt.Fprintln(out, "  The registry sells it as a premium name.")
			}
			if offer.RequiresIdentificationNumber == nil {
				_, _ = fmt.Fprintln(out, "  Whether its registry asks for the registrant's identification number is not known.")
			}
			if offer.needsIdentificationNumber() {
				_, _ = fmt.Fprintln(out, "  Its registry asks for the registrant's identification number.")
			}
			if agreement := stringValue(offer.RegistrationAgreementURL); agreement != "" {
				_, _ = fmt.Fprintf(out, "  Registration agreement: %s\n", agreement)
			}
			return nil
		},
	})
}

type purchasedDomain struct {
	ID                     string  `json:"id"`
	Name                   string  `json:"name"`
	Status                 *string `json:"status"`
	ExpiresAt              *string `json:"expires_at"`
	AutoRenew              *bool   `json:"auto_renew"`
	RootStatus             string  `json:"root_status"`
	RootFailure            *string `json:"root_failure"`
	CloudDomainID          *string `json:"cloud_domain_id"`
	LandingPage            *bool   `json:"landing_page"`
	LandingMode            *string `json:"landing_mode"`
	LandingPagePreviewURL  *string `json:"landing_page_preview_url"`
	RegistrantVerification *struct {
		Status   string  `json:"status"`
		Deadline *string `json:"deadline"`
	} `json:"registrant_verification"`
}

func (domain purchasedDomain) landingText() string {
	if domain.LandingPage == nil {
		return "-"
	}
	if !*domain.LandingPage {
		return "off"
	}
	return valueOrText(stringValue(domain.LandingMode), "on")
}

func (domain purchasedDomain) verificationText() string {
	if domain.RegistrantVerification == nil {
		return "-"
	}
	status := strings.ReplaceAll(domain.RegistrantVerification.Status, "_", " ")
	if deadline := stringValue(domain.RegistrantVerification.Deadline); deadline != "" && domain.RegistrantVerification.Status == "pending" {
		return status + " until " + deadline
	}
	return status
}

type purchasedDomainList struct {
	Purchases                []purchasedDomain `json:"purchases"`
	RegistrationsUnavailable bool              `json:"registrations_unavailable"`
}

func newDomainsListCommand() *cobra.Command {
	return newOperationCommand(operationCommand{
		use:       "list",
		aliases:   []string{"ls", "purchases"},
		short:     "List the domains your organisation bought",
		example:   "  ankra domains list",
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			return apiClient.ListPurchasedDomains(command.Context())
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var listing purchasedDomainList
			if decodeError := decodeDocument(document, &listing); decodeError != nil {
				return decodeError
			}
			if listing.Purchases == nil {
				return errDomainListUnread
			}
			if len(listing.Purchases) == 0 {
				_, _ = fmt.Fprintln(out, "Your organisation has bought no domains.")
				return nil
			}
			rows := make([]table.Row, 0, len(listing.Purchases))
			for _, domain := range listing.Purchases {
				renews := "-"
				if domain.AutoRenew != nil {
					renews = yesOrNo(*domain.AutoRenew)
				}
				rows = append(rows, table.Row{domain.Name, valueOrText(stringValue(domain.Status), "unknown"), orDash(stringValue(domain.ExpiresAt)),
					renews, domain.verificationText(), domain.landingText(), strings.ReplaceAll(domain.RootStatus, "_", " ")})
			}
			renderRoundedTable(out, table.Row{"Domain", "Status", "Expires", "Renews itself", "Email verified", "Landing page", "Ankra domain"}, rows)
			if len(listing.Purchases) >= purchasedDomainListLimit {
				_, _ = fmt.Fprintf(out, "These are the newest %d; there may be older ones.\n", len(listing.Purchases))
			}
			if listing.RegistrationsUnavailable {
				_, _ = fmt.Fprintln(out, "The registrations could not be read just now, so their status is unknown.")
			}
			return nil
		},
	})
}

var errDomainListUnread = errors.New("the answer does not list your organisation's domains")

func listPurchasedDomains(command *cobra.Command) (purchasedDomainList, error) {
	var listing purchasedDomainList
	document, listError := apiClient.ListPurchasedDomains(command.Context())
	if listError != nil {
		return listing, fmt.Errorf("reading your organisation's domains: %w", listError)
	}
	if decodeError := decodeDocument(document, &listing); decodeError != nil {
		return listing, decodeError
	}
	if listing.Purchases == nil {
		return listing, errDomainListUnread
	}
	return listing, nil
}

// findPurchasedDomain finds a domain by name or purchase id. A name bought
// more than once needs the id.
func findPurchasedDomain(command *cobra.Command, reference string) (purchasedDomain, error) {
	listing, listError := listPurchasedDomains(command)
	if listError != nil {
		return purchasedDomain{}, listError
	}
	name := normalisedDomainName(reference)
	var matches []purchasedDomain
	for _, domain := range listing.Purchases {
		if domain.ID == strings.TrimSpace(reference) {
			return domain, nil
		}
		if domain.Name == name {
			matches = append(matches, domain)
		}
	}
	switch len(matches) {
	case 0:
		if len(listing.Purchases) >= purchasedDomainListLimit {
			return purchasedDomain{}, fmt.Errorf("%q is not among the newest %d domains of your organisation, and older ones are not listed, so nothing was done", reference, len(listing.Purchases))
		}
		return purchasedDomain{}, withExitCode(exitNotFound, fmt.Errorf("your organisation has bought no domain %q; 'ankra domains list' shows the ones it has", reference))
	case 1:
		return matches[0], nil
	}
	identifiers := make([]string, 0, len(matches))
	for _, match := range matches {
		identifiers = append(identifiers, match.ID)
	}
	return purchasedDomain{}, withExitCode(exitUsage, fmt.Errorf("%s was bought more than once; pass the purchase id: %s", name, strings.Join(identifiers, ", ")))
}

func normalisedDomainName(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
}

func printPurchasedDomain(out io.Writer, domain purchasedDomain) {
	_, _ = fmt.Fprintf(out, "%s: %s\n", domain.Name, valueOrText(stringValue(domain.Status), "status unknown"))
	if domain.LandingPage != nil {
		_, _ = fmt.Fprintf(out, "  Landing page: %s\n", domain.landingText())
	}
	if preview := stringValue(domain.LandingPagePreviewURL); preview != "" {
		_, _ = fmt.Fprintf(out, "  Preview: %s\n", preview)
	}
	if domain.RegistrantVerification != nil {
		_, _ = fmt.Fprintf(out, "  Registrant's email: %s\n", domain.verificationText())
	}
	if failure := stringValue(domain.RootFailure); failure != "" {
		_, _ = fmt.Fprintf(out, "  It is not your Ankra domain yet: %s\n", failure)
	}
}

func newDomainsSetCommand() *cobra.Command {
	command := newOperationCommand(operationCommand{
		use:   "set <domain>",
		short: "Change what one domain's landing page shows",
		long: `Change what one of your domains shows until an application answers on it. A flag
you leave out keeps its value.`,
		example: `  ankra domains set northstar.dev --landing-page off
  ankra domains set northstar.dev --mode pages --pages-site launch
  ankra domains set northstar.dev --mode default`,
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			reference, referenceError := requiredArgument(arguments, 0, "the domain")
			if referenceError != nil {
				return nil, referenceError
			}
			change, changeError := domainLandingChange(command)
			if changeError != nil {
				return nil, changeError
			}
			domain, findError := findPurchasedDomain(command, reference)
			if findError != nil {
				return nil, findError
			}
			document, updateError := apiClient.UpdatePurchasedDomain(command.Context(), domain.ID, change)
			var stored struct {
				Purchase purchasedDomain `json:"purchase"`
			}
			return domainWriteAnswer(document, updateError, "changing the landing page of "+domain.Name, domainsListCheck,
				&stored, func() bool { return stored.Purchase.Name != "" })
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var answer struct {
				Purchase purchasedDomain `json:"purchase"`
			}
			if decodeError := decodeDocument(document, &answer); decodeError != nil {
				return decodeError
			}
			printPurchasedDomain(out, answer.Purchase)
			return nil
		},
	})
	command.Flags().String("landing-page", "", "on or off")
	command.Flags().String("mode", "", "ankra, custom, pages or off, or default to follow the organisation")
	command.Flags().String("pages-site", "", "The Ankra Pages site this domain shows (empty to follow the organisation)")
	return command
}

func domainLandingChange(command *cobra.Command) (map[string]any, error) {
	flags := command.Flags()
	change := map[string]any{}
	if flags.Changed("landing-page") {
		state, _ := flags.GetString("landing-page")
		if state != "on" && state != "off" {
			return nil, withExitCode(exitUsage, fmt.Errorf("--landing-page takes on or off, not %q", state))
		}
		change["landing_page"] = state == "on"
	}
	if flags.Changed("mode") {
		mode, _ := flags.GetString("mode")
		change["landing_mode"] = mode
		if mode == "default" {
			change["landing_mode"] = nil
		}
	}
	if flags.Changed("pages-site") {
		site, _ := flags.GetString("pages-site")
		change["landing_pages_site"] = site
		if strings.TrimSpace(site) == "" {
			change["landing_pages_site"] = nil
		}
	}
	if len(change) == 0 {
		return nil, withExitCode(exitUsage, errors.New("nothing to change: pass --landing-page, --mode or --pages-site"))
	}
	return change, nil
}

func newDomainsResendVerificationCommand() *cobra.Command {
	return newOperationCommand(operationCommand{
		use:   "resend-verification <domain>",
		short: "Send the registrant's verification email again",
		long: `Send the email that asks the registrant to confirm their address again. A domain
whose registrant does not confirm it in time is suspended.`,
		example:   "  ankra domains resend-verification northstar.dev",
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			reference, referenceError := requiredArgument(arguments, 0, "the domain")
			if referenceError != nil {
				return nil, referenceError
			}
			domain, findError := findPurchasedDomain(command, reference)
			if findError != nil {
				return nil, findError
			}
			domainID := stringValue(domain.CloudDomainID)
			if domainID == "" {
				return nil, withExitCode(exitBlocked, fmt.Errorf("the registration of %s is not known yet, so no email was sent; try again when 'ankra domains list' shows its status", domain.Name))
			}
			document, resendError := apiClient.ResendDomainVerificationEmail(command.Context(), domainID)
			var sent struct {
				Domain purchasedDomain `json:"domain"`
			}
			return domainWriteAnswer(document, resendError, "sending the verification email of "+domain.Name, domainsListCheck,
				&sent, func() bool { return sent.Domain.Name != "" })
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var answer struct {
				Domain purchasedDomain `json:"domain"`
			}
			if decodeError := decodeDocument(document, &answer); decodeError != nil {
				return decodeError
			}
			_, _ = fmt.Fprintf(out, "Sent the verification email for %s again (%s).\n", answer.Domain.Name, answer.Domain.verificationText())
			return nil
		},
	})
}

func init() {
	rootCmd.AddCommand(newDomainsCommand())
}
