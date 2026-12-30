package cmd

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"ankra/internal/client"
)

func newDomainsBuyCommand() *cobra.Command {
	command := newOperationCommand(operationCommand{
		use:   "buy <domain>",
		short: "Buy a domain with your organisation's money",
		long: `Buy a domain for your organisation. It is charged now, for all the years, and a
registration cannot be undone. The domain renews automatically: a year at a time,
at the renewal price the command shows, charged 30 days before it expires.

The command shows the price first and asks you to type the domain and then the
price. Without a terminal, pass both: --confirm-domain and --confirm-price, as
'ankra domains check' shows the price, times the years. There is no --yes. If
the price is not the one you confirmed, nothing is bought.

The request is sent once and never again. If no answer comes back, read
'ankra domains list' before you run the command again.

--registrant names a YAML or JSON file with who the domain is registered to:

  name: Ada Example
  organisation: Northstar AB        # optional
  email: ada@northstar.example
  phone: "+46.700000000"
  street: Example Street 1
  city: Stockholm
  postal_code: "111 22"
  country_code: SE

Some registries also ask for the registrant's identification number. You are
asked for it with the input hidden, or pipe it with
--identification-number-stdin. It is never printed.`,
		example: `  ankra domains buy northstar.dev --registrant registrant.yaml
  ankra domains buy northstar.dev --registrant registrant.yaml --years 2 \
    --accept-registration-agreement --confirm-domain northstar.dev --confirm-price "24.00 EUR"`,
		arguments: cobra.ExactArgs(1),
		invoke:    buyDomain,
		human: func(out io.Writer, document json.RawMessage) error {
			var answer struct {
				Purchase purchasedDomain `json:"purchase"`
			}
			if decodeError := decodeDocument(document, &answer); decodeError != nil {
				return decodeError
			}
			printDomainPurchaseOutcome(out, answer.Purchase)
			return nil
		},
	})
	flags := command.Flags()
	flags.Int("years", 1, "How many years to register it for, 1 to 10")
	flags.String("registrant", "", "YAML or JSON file with who the domain is registered to")
	flags.Bool("identification-number-stdin", false, "Read the registrant's identification number from stdin")
	flags.Bool("accept-registration-agreement", false, "Accept the domain registration agreement")
	flags.Bool("use-as-ankra-domain", false, "Also make it the root domain Ankra builds your organisation's hostnames under")
	flags.String("confirm-domain", "", "The domain you are buying, instead of typing it when asked")
	flags.String("confirm-price", "", "The whole price you agree to, such as \"12.00 EUR\", instead of typing it when asked")
	return command
}

// printDomainPurchaseOutcome says "Bought" only for a domain the platform
// reports as registered. Any other answer is a request the platform took.
func printDomainPurchaseOutcome(out io.Writer, purchase purchasedDomain) {
	switch stringValue(purchase.Status) {
	case "active":
		_, _ = fmt.Fprintf(out, "Bought %s.\n", purchase.Name)
	case "failed":
		_, _ = fmt.Fprintf(out, "%s was not registered.\n", purchase.Name)
	default:
		_, _ = fmt.Fprintf(out, "The purchase of %s was accepted. It is not registered yet.\n", purchase.Name)
	}
	printPurchasedDomain(out, purchase)
	_, _ = fmt.Fprintln(out, "'ankra domains list' shows how the registration goes.")
}

func buyDomain(command *cobra.Command, arguments []string) (json.RawMessage, error) {
	name, nameError := requiredArgument(arguments, 0, "the domain")
	if nameError != nil {
		return nil, nameError
	}
	name = normalisedDomainName(name)
	flags := command.Flags()
	years, _ := flags.GetInt("years")
	if years < 1 || years > 10 {
		return nil, withExitCode(exitUsage, fmt.Errorf("--years takes 1 to 10, not %d", years))
	}
	registrant, registrantError := domainRegistrantFromFile(command)
	if registrantError != nil {
		return nil, registrantError
	}
	if refusal := refuseSecondDomainPurchase(command, name); refusal != nil {
		return nil, refusal
	}
	offer, totalCents, offerError := domainOfferFor(command, name, years)
	if offerError != nil {
		return nil, offerError
	}
	if numberError := readIdentificationNumber(command, offer, &registrant); numberError != nil {
		return nil, numberError
	}

	useAsAnkraDomain, _ := flags.GetBool("use-as-ankra-domain")
	printDomainPurchase(command.ErrOrStderr(), offer, years, totalCents, registrant, useAsAnkraDomain)
	if confirmError := confirmDomainPurchase(command, name, domainMoney(totalCents, offer.Currency)); confirmError != nil {
		return nil, confirmError
	}

	latest, latestTotal, latestError := domainOfferFor(command, name, years)
	if latestError != nil {
		return nil, latestError
	}
	if latestTotal != totalCents || latest.Currency != offer.Currency {
		return nil, withExitCode(exitBlocked, fmt.Errorf("the price of %s changed from %s to %s while you were confirming; nothing was bought",
			name, domainMoney(totalCents, offer.Currency), domainMoney(latestTotal, latest.Currency)))
	}

	document, purchaseError := apiClient.PurchaseDomain(command.Context(), client.DomainPurchaseRequest{
		Name: name, Years: years, Registrant: registrant, AcceptRegistrationAgreement: true, UseAsAnkraDomain: useAsAnkraDomain})
	var unknown *client.DomainPurchaseOutcomeUnknownError
	if errors.As(purchaseError, &unknown) {
		return nil, fmt.Errorf("%w\nDo not run this again yet: 'ankra domains list' shows whether %s was bought", purchaseError, name)
	}
	if purchaseError != nil {
		return nil, fmt.Errorf("%s was not bought: %w", name, purchaseError)
	}
	return document, nil
}

// refuseSecondDomainPurchase stops a purchase of a name the organisation
// already holds, or may hold after an answer that got lost.
func refuseSecondDomainPurchase(command *cobra.Command, name string) error {
	listing, listError := listPurchasedDomains(command)
	if listError != nil {
		return listError
	}
	for _, domain := range listing.Purchases {
		if domain.Name != name {
			continue
		}
		switch status := stringValue(domain.Status); status {
		case "failed", "expired", "deleted":
		case "":
			// A refused purchase leaves nothing behind, so one without a
			// registration was not answered yet or its answer was lost.
			if stringValue(domain.CloudDomainID) == "" && !listing.RegistrationsUnavailable {
				return withExitCode(exitBlocked, fmt.Errorf("your organisation already asked for %s and no registration is known yet, so it may still be bought; nothing more was bought. 'ankra domains list' shows when it is known", name))
			}
			if listing.RegistrationsUnavailable {
				return withExitCode(exitBlocked, fmt.Errorf("your organisation already asked for %s, and whether it was registered cannot be read just now; nothing was bought", name))
			}
		default:
			return withExitCode(exitBlocked, fmt.Errorf("your organisation already bought %s (%s); nothing was bought", name, status))
		}
	}
	return nil
}

// domainOfferFor reads what the platform asks for name now, and the whole
// price for years. A name without a price is refused.
func domainOfferFor(command *cobra.Command, name string, years int) (domainOffer, int64, error) {
	var offer domainOffer
	document, checkError := apiClient.CheckDomainName(command.Context(), name)
	if checkError != nil {
		return offer, 0, fmt.Errorf("reading the price of %s: %w", name, checkError)
	}
	if decodeError := decodeDocument(document, &offer); decodeError != nil {
		return offer, 0, decodeError
	}
	if !offer.IsAvailable {
		var refusal strings.Builder
		offer.printRefusal(&refusal)
		return offer, 0, withExitCode(exitBlocked, errors.New(strings.TrimSpace(refusal.String())))
	}
	if offer.Name != name || offer.PriceCents == nil || *offer.PriceCents <= 0 || offer.Currency == "" {
		return offer, 0, withExitCode(exitBlocked, fmt.Errorf("the platform gave no price for %s, so it was not bought", name))
	}
	return offer, *offer.PriceCents * int64(years), nil
}

// domainRegistrantFields are the keys of a registrant file and where each
// goes.
func domainRegistrantFields(registrant *client.DomainRegistrant) map[string]*string {
	return map[string]*string{"name": &registrant.Name, "organisation": &registrant.Organisation, "email": &registrant.Email,
		"phone": &registrant.Phone, "street": &registrant.Street, "city": &registrant.City, "postal_code": &registrant.PostalCode,
		"country_code": &registrant.CountryCode, "identification_number": &registrant.IdentificationNumber}
}

// domainRegistrantFromFile reads the registrant. The file is personal data, so
// an error names a key and never quotes a value; the parser's own message
// would.
func domainRegistrantFromFile(command *cobra.Command) (client.DomainRegistrant, error) {
	var registrant client.DomainRegistrant
	path, pathError := requiredTextFlag(command, "registrant", "a YAML or JSON file with who the domain is registered to")
	if pathError != nil {
		return registrant, pathError
	}
	if path == "-" {
		return registrant, withExitCode(exitUsage, errors.New("--registrant takes a file, not stdin"))
	}
	content, readError := readDocumentFile(command, path)
	if readError != nil {
		return registrant, readError
	}
	var values map[string]yaml.Node
	if parseError := yaml.Unmarshal(content, &values); parseError != nil {
		return registrant, withExitCode(exitUsage, fmt.Errorf("%s is not a YAML or JSON mapping of the registrant's details", path))
	}
	fields := domainRegistrantFields(&registrant)
	for key, value := range values {
		target, isKnown := fields[key]
		if !isKnown {
			return registrant, withExitCode(exitUsage, fmt.Errorf("%s has a key %q that a registrant does not have", path, key))
		}
		if value.Kind != yaml.ScalarNode {
			return registrant, withExitCode(exitUsage, fmt.Errorf("%s of %s must be text", key, path))
		}
		if value.Tag != "!!null" {
			*target = strings.TrimSpace(value.Value)
		}
	}
	for _, key := range []string{"name", "email", "phone", "street", "city", "postal_code", "country_code"} {
		if *fields[key] == "" {
			return registrant, withExitCode(exitUsage, fmt.Errorf("%s has no %s", path, key))
		}
	}
	return registrant, nil
}

func readIdentificationNumber(command *cobra.Command, offer domainOffer, registrant *client.DomainRegistrant) error {
	isPiped, _ := command.Flags().GetBool("identification-number-stdin")
	if !isPiped && (registrant.IdentificationNumber != "" || !offer.needsIdentificationNumber()) {
		return nil
	}
	number, readError := readSecretFromStdinOrPrompt(command, "identification-number-stdin", "registrant's identification number")
	if readError != nil {
		return readError
	}
	registrant.IdentificationNumber = strings.TrimSpace(number)
	return nil
}

func domainRenewalText(offer domainOffer) string {
	if offer.RenewalCents == nil || *offer.RenewalCents <= 0 || offer.Currency == "" {
		return "automatic, every year; the platform gave no renewal price"
	}
	return fmt.Sprintf("automatic, every year, at %s a year, charged 30 days before it expires", domainMoney(*offer.RenewalCents, offer.Currency))
}

func printDomainPurchase(out io.Writer, offer domainOffer, years int, totalCents int64, registrant client.DomainRegistrant, useAsAnkraDomain bool) {
	_, _ = fmt.Fprintf(out, "Domain:      %s\nYears:       %d\nPrice:       %s, charged to your organisation now\nRenewal:     %s\nRegistrant:  %s <%s>\n",
		offer.Name, years, domainMoney(totalCents, offer.Currency), domainRenewalText(offer), registrant.Name, registrant.Email)
	if offer.IsPremium {
		_, _ = fmt.Fprintln(out, "The registry sells it as a premium name.")
	}
	if useAsAnkraDomain {
		_, _ = fmt.Fprintln(out, "It also becomes the root domain Ankra builds your organisation's hostnames under.")
	}
	if agreement := stringValue(offer.RegistrationAgreementURL); agreement != "" {
		_, _ = fmt.Fprintf(out, "Registration agreement: %s\n", agreement)
	}
}

// confirmDomainPurchase has the agreement accepted, and the domain and the
// price stated, each by its flag or typed in that order.
func confirmDomainPurchase(command *cobra.Command, name string, price string) error {
	flags := command.Flags()
	isInteractive := promptIsInteractive(command.InOrStdin())
	input := bufio.NewReader(command.InOrStdin())
	ask := func(question string) (string, error) {
		_, _ = fmt.Fprint(command.ErrOrStderr(), question)
		line, readError := input.ReadString('\n')
		if readError != nil && !errors.Is(readError, io.EOF) {
			return "", fmt.Errorf("reading the confirmation: %w", readError)
		}
		return strings.TrimSpace(line), nil
	}

	isAccepted, _ := flags.GetBool("accept-registration-agreement")
	if !isAccepted {
		if !isInteractive {
			return withExitCode(exitUsage, errors.New("buying a domain needs --accept-registration-agreement; nothing was bought"))
		}
		answer, askError := ask("Do you accept the domain registration agreement? [y/N]: ")
		if askError != nil {
			return askError
		}
		if answer = strings.ToLower(answer); answer != "y" && answer != "yes" {
			return errCancelled
		}
	}
	for _, confirmation := range []struct {
		flag     string
		question string
		wanted   string
	}{
		{"confirm-domain", "Type the domain to buy it: ", name},
		{"confirm-price", fmt.Sprintf("Type the price, %s, to pay it: ", price), price},
	} {
		if flags.Changed(confirmation.flag) {
			stated, _ := flags.GetString(confirmation.flag)
			if !strings.EqualFold(strings.TrimSpace(stated), confirmation.wanted) {
				return withExitCode(exitBlocked, fmt.Errorf("--%s says %q, but it is %s; nothing was bought", confirmation.flag, stated, confirmation.wanted))
			}
			continue
		}
		if !isInteractive {
			return withExitCode(exitUsage, fmt.Errorf("there is no terminal to confirm on; to buy %s for %s, pass --confirm-domain %s --confirm-price %q",
				name, price, name, price))
		}
		typed, askError := ask(confirmation.question)
		if askError != nil {
			return askError
		}
		if !strings.EqualFold(typed, confirmation.wanted) {
			return errCancelled
		}
	}
	return nil
}
