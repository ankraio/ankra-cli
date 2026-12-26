package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	ssoClientSecretStdinFlag = "client-secret-stdin"
	ssoEnforcementRequired   = "required"
	// ssoRequestTimeout covers the calls the platform answers only after it
	// spoke to the identity provider or looked a DNS record up.
	ssoRequestTimeout = time.Minute
	ssoShowCommand    = "ankra org sso show"
)

func newOrgSSOCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "sso",
		Short: "Manage how members sign in through your identity provider",
		Long: `Manage the organisation's single sign-on: the OpenID Connect provider members sign
in through, the email domains it covers, who has to use it, and which groups get
which role.

Set it up in this order:

  1. ankra org sso configure          the issuer, client id and client secret
  2. ankra org sso domain add         then publish the TXT record it prints
  3. ankra org sso domain verify
  4. ankra org sso policy --enabled on, and sign in once through the provider
  5. ankra org sso policy --enforcement required

Your login needs organisation.manage and must belong to this organisation. The
platform refuses service account tokens and tokens limited to a project.
Changing the issuer or client id of an existing connection needs an owner in the
browser.`,
	}
	domainCommand := &cobra.Command{
		Use:   "domain",
		Short: "Claim, verify and remove the email domains single sign-on covers",
	}
	domainCommand.AddCommand(newOrgSSODomainAddCommand(), newOrgSSODomainVerifyCommand(), newOrgSSODomainRemoveCommand())
	groupsCommand := &cobra.Command{
		Use:   "groups",
		Short: "Give the groups of your identity provider a role",
	}
	groupsCommand.AddCommand(newOrgSSOGroupsSetCommand())
	command.AddCommand(newOrgSSOShowCommand(), newOrgSSOConfigureCommand(), domainCommand, groupsCommand,
		newOrgSSOPolicyCommand(), newOrgSSODeleteCommand())
	return command
}

func organisationSSOContext(command *cobra.Command) (context.Context, context.CancelFunc) {
	parent := command.Context()
	if parent == nil {
		parent = context.Background()
	}
	return context.WithTimeout(parent, ssoRequestTimeout)
}

// readOrganisationSSO resolves the organisation a command acts on and reads
// its settings, which every change is described from.
func readOrganisationSSO(command *cobra.Command) (client.OrganisationSummary, *client.OrganisationSSO, error) {
	organisation, _, resolveError := resolveTargetOrganisation(command)
	if resolveError != nil {
		return organisation, nil, resolveError
	}
	ctx, cancel := organisationSSOContext(command)
	defer cancel()
	settings, getError := apiClient.GetOrganisationSSO(ctx, organisation.OrganisationID)
	if getError != nil {
		return organisation, nil, fmt.Errorf("reading single sign-on of organisation %s: %w", organisationLabel(organisation), getError)
	}
	return organisation, settings, nil
}

func requireSSOConnection(organisation client.OrganisationSummary, settings *client.OrganisationSSO) error {
	if settings.Connection != nil {
		return nil
	}
	return withExitCode(exitNotFound, fmt.Errorf(
		"organisation %s has no single sign-on connection; create one with 'ankra org sso configure'", organisationLabel(organisation)))
}

func requiresSSO(settings *client.OrganisationSSO) bool {
	return settings.Connection != nil && settings.Connection.IsEnabled && settings.Connection.Enforcement == ssoEnforcementRequired
}

// ssoWriteError words a change that did not succeed, or whose outcome is not
// known.
func ssoWriteError(operation string, writeError error) error {
	if unconfirmed := unconfirmedWrite(operation, ssoShowCommand, writeError); unconfirmed != nil {
		return unconfirmed
	}
	return fmt.Errorf("%s: %w", operation, writeError)
}

// changeOrganisationSSO sends a change and prints the settings it left. Every
// change leaves a connection, so settings without one do not show what
// happened.
func changeOrganisationSSO(command *cobra.Command, operation string, done string,
	change func(ctx context.Context) (*client.OrganisationSSO, error)) error {
	ctx, cancel := organisationSSOContext(command)
	defer cancel()
	settings, changeError := change(ctx)
	if changeError == nil && settings.Connection == nil {
		changeError = errors.New("the answer does not hold the settings")
	}
	if changeError != nil {
		return ssoWriteError(operation, changeError)
	}
	if rendered, renderError := renderStructured(command, settings); rendered || renderError != nil {
		return renderError
	}
	_, _ = fmt.Fprintf(command.OutOrStdout(), "%s\n\n", done)
	printOrganisationSSO(command.OutOrStdout(), settings)
	return nil
}

func newOrgSSOShowCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "show",
		Short:   "Show the single sign-on settings, domains and group roles",
		Long:    `Show the organisation's single sign-on settings. The client secret is never shown.`,
		Example: `  ankra org sso show -o json`,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			_, settings, readError := readOrganisationSSO(command)
			if readError != nil {
				return readError
			}
			if rendered, renderError := renderStructured(command, settings); rendered || renderError != nil {
				return renderError
			}
			printOrganisationSSO(command.OutOrStdout(), settings)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func printOrganisationSSO(out io.Writer, settings *client.OrganisationSSO) {
	if settings.Connection == nil {
		if !settings.IsAvailable {
			_, _ = fmt.Fprintln(out, "Single sign-on is not available on this Ankra installation.")
			return
		}
		_, _ = fmt.Fprintln(out, "Single sign-on is not configured.")
		_, _ = fmt.Fprintf(out, "Redirect URI to register with your provider: %s\n", settings.RedirectURI)
		return
	}
	connection := settings.Connection
	onOrOff := map[bool]string{true: "on", false: "off"}
	_, _ = fmt.Fprintf(out, "Single sign-on:   %s, %s for members\n", onOrOff[connection.IsEnabled], connection.Enforcement)
	_, _ = fmt.Fprintf(out, "Issuer:           %s\n", connection.Issuer)
	_, _ = fmt.Fprintf(out, "Client id:        %s\n", connection.ClientID)
	_, _ = fmt.Fprintf(out, "Redirect URI:     %s\n", settings.RedirectURI)
	_, _ = fmt.Fprintf(out, "Sign-in link:     %s\n", optionalText(settings.SignInURL))
	_, _ = fmt.Fprintf(out, "Last sign-in:     %s\n", optionalText(connection.LastLoginAt))
	_, _ = fmt.Fprintf(out, "New people:       added at first sign-in %s, as %s\n", onOrOff[connection.JITEnabled], connection.JITDefaultRole)
	_, _ = fmt.Fprintf(out, "Sign in again:    every %s\n", pluralCount(connection.ReverifyIntervalHours, "hour"))
	_, _ = fmt.Fprintf(out, "Members under it: %d, suspended: %d\n", settings.GovernedMemberCount, settings.SuspendedMemberCount)
	_, _ = fmt.Fprintf(out, "Break-glass:      %s\n", strings.Join(connection.BreakGlassUserIDs, ", "))
	if len(settings.Domains) > 0 {
		rows := make([]table.Row, 0, len(settings.Domains))
		for _, domain := range settings.Domains {
			rows = append(rows, table.Row{domain.Domain, yesOrNo(domain.IsVerified), domain.ID})
		}
		renderRoundedTable(out, table.Row{"Domain", "Verified", "ID"}, rows)
	}
	for _, domain := range settings.Domains {
		if !domain.IsVerified {
			printSSODomainRecord(out, domain)
		}
	}
	if len(settings.GroupMappings) > 0 {
		rows := make([]table.Row, 0, len(settings.GroupMappings))
		for _, mapping := range settings.GroupMappings {
			rows = append(rows, table.Row{mapping.Group, mapping.Role})
		}
		renderRoundedTable(out, table.Row{"Group", "Role"}, rows)
	}
}

func printSSODomainRecord(out io.Writer, domain client.OrganisationSSODomain) {
	_, _ = fmt.Fprintf(out, "To verify %s, publish this TXT record, then run 'ankra org sso domain verify %s':\n  %s  %s\n",
		domain.Domain, domain.Domain, domain.VerificationRecordName, domain.VerificationRecordValue)
}

func newOrgSSOConfigureCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "configure --issuer <url> --client-id <id>",
		Short: "Connect your OpenID Connect provider, or change its client secret",
		Long: `Connect the organisation's OpenID Connect provider. Register the redirect URI that
'ankra org sso show' prints with the provider first. The connection starts
switched off, so nobody's sign-in changes until 'ankra org sso policy'.

Run it again with the same issuer and client id to change the client secret. That
asks first, because members cannot sign in through the provider with a wrong one.

The client secret is asked for with the input hidden, or read from stdin with
--client-secret-stdin. There is no flag that takes it, and it is never printed.`,
		Example: `  ankra org sso configure --issuer https://login.example.com --client-id ankra
  ankra org sso configure --issuer https://login.example.com --client-id ankra --client-secret-stdin --yes < client-secret`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			issuer, issuerError := requiredTextFlag(command, "issuer", "the provider's issuer URL")
			if issuerError != nil {
				return issuerError
			}
			clientID, clientIDError := requiredTextFlag(command, "client-id", "the client the provider registered for Ankra")
			if clientIDError != nil {
				return clientIDError
			}
			organisation, settings, readError := readOrganisationSSO(command)
			if readError != nil {
				return readError
			}
			if settings.Connection != nil {
				if confirmError := confirmOrganisationChange(command,
					ssoReconfigureConsequence(organisation, settings.Connection, issuer, clientID)); confirmError != nil {
					return confirmError
				}
			}
			clientSecret, secretError := readSecretFromStdinOrPrompt(command, ssoClientSecretStdinFlag, "client secret")
			if secretError != nil {
				return secretError
			}
			return changeOrganisationSSO(command, "configuring single sign-on", "Single sign-on connection saved.",
				func(ctx context.Context) (*client.OrganisationSSO, error) {
					return apiClient.ConfigureOrganisationSSO(ctx, organisation.OrganisationID,
						client.ConfigureOrganisationSSORequest{Issuer: issuer, ClientID: clientID, ClientSecret: clientSecret})
				})
		},
	}
	command.Flags().String("issuer", "", "Issuer URL of the OpenID Connect provider")
	command.Flags().String("client-id", "", "Client id the provider registered for Ankra")
	command.Flags().Bool(ssoClientSecretStdinFlag, false, "Read the client secret from stdin")
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

// ssoReconfigureConsequence says what saving over an existing connection
// does: replace its client secret, or point sign-in at another provider.
func ssoReconfigureConsequence(organisation client.OrganisationSummary, connection *client.OrganisationSSOConnection,
	issuer string, clientID string) string {
	if strings.TrimRight(issuer, "/") != strings.TrimRight(connection.Issuer, "/") || clientID != connection.ClientID {
		return fmt.Sprintf(
			"Organisation %s signs in through %s with client id %s. This changes that to %s with client id %s, which the platform accepts only from an owner in the browser and refuses from an API token.",
			organisationLabel(organisation), connection.Issuer, connection.ClientID, issuer, clientID)
	}
	return fmt.Sprintf(
		"This replaces the single sign-on client secret of organisation %s. With a wrong secret, nobody can sign in through the provider.",
		organisationLabel(organisation))
}

func newOrgSSODomainAddCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "add <domain>",
		Short: "Claim an email domain and print the TXT record that proves it",
		Long: `Claim an email domain for single sign-on. The output has the TXT record to publish;
'ankra org sso domain verify' checks it. Nothing changes for members until then.`,
		Example: `  ankra org sso domain add example.com`,
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			organisation, settings, readError := readOrganisationSSO(command)
			if readError != nil {
				return readError
			}
			if connectionError := requireSSOConnection(organisation, settings); connectionError != nil {
				return connectionError
			}
			return changeOrganisationSSO(command, "adding domain "+arguments[0], fmt.Sprintf("Domain %s added.", arguments[0]),
				func(ctx context.Context) (*client.OrganisationSSO, error) {
					return apiClient.AddOrganisationSSODomain(ctx, organisation.OrganisationID, arguments[0])
				})
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

// findSSODomain finds a claimed domain by name or id.
func findSSODomain(organisation client.OrganisationSummary, settings *client.OrganisationSSO, reference string) (client.OrganisationSSODomain, error) {
	for _, domain := range settings.Domains {
		if domain.ID == reference || strings.EqualFold(domain.Domain, strings.TrimSpace(reference)) {
			return domain, nil
		}
	}
	return client.OrganisationSSODomain{}, withExitCode(exitNotFound, fmt.Errorf(
		"organisation %s has not claimed domain %q; 'ankra org sso show' lists its domains", organisationLabel(organisation), reference))
}

func newOrgSSODomainVerifyCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "verify <domain>",
		Short: "Check the TXT record of a claimed domain",
		Long: `Check the TXT record of a domain you claimed. DNS can take a while; when the record
is not visible yet, nothing changes and you can run it again. While single
sign-on is required, it asks first: people on the domain then sign in through the
provider.`,
		Example: `  ankra org sso domain verify example.com`,
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			organisation, settings, readError := readOrganisationSSO(command)
			if readError != nil {
				return readError
			}
			domain, domainError := findSSODomain(organisation, settings, arguments[0])
			if domainError != nil {
				return domainError
			}
			if requiresSSO(settings) && !domain.IsVerified {
				if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
					"Single sign-on is required in organisation %s. Once %s is verified, people with that email domain have to sign in through the provider.",
					organisationLabel(organisation), domain.Domain)); confirmError != nil {
					return confirmError
				}
			}
			return changeOrganisationSSO(command, "verifying domain "+domain.Domain, fmt.Sprintf("Domain %s is verified.", domain.Domain),
				func(ctx context.Context) (*client.OrganisationSSO, error) {
					verified, verifyError := apiClient.VerifyOrganisationSSODomain(ctx, organisation.OrganisationID, domain.ID)
					if verifyError != nil {
						return nil, verifyError
					}
					if current, findError := findSSODomain(organisation, verified, domain.ID); findError != nil || !current.IsVerified {
						return nil, errors.New("the answer does not show the domain as verified")
					}
					return verified, nil
				})
		},
	}
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

func newOrgSSODomainRemoveCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "remove <domain>",
		Short: "Stop covering an email domain with single sign-on",
		Long: `Stop covering an email domain with single sign-on. People with that email domain can
no longer sign in through the provider, and members it already suspended stay
suspended. It asks first.`,
		Example: `  ankra org sso domain remove example.com`,
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			organisation, settings, readError := readOrganisationSSO(command)
			if readError != nil {
				return readError
			}
			domain, domainError := findSSODomain(organisation, settings, arguments[0])
			if domainError != nil {
				return domainError
			}
			if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
				"This removes %s from the single sign-on of organisation %s. People with that email domain can no longer sign in through the provider, and suspended members stay suspended.",
				domain.Domain, organisationLabel(organisation))); confirmError != nil {
				return confirmError
			}
			return changeOrganisationSSO(command, "removing domain "+domain.Domain, fmt.Sprintf("Domain %s removed.", domain.Domain),
				func(ctx context.Context) (*client.OrganisationSSO, error) {
					return apiClient.RemoveOrganisationSSODomain(ctx, organisation.OrganisationID, domain.ID)
				})
		},
	}
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

func newOrgSSOGroupsSetCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "set --map <group>=<role>",
		Short: "Replace the roles your identity provider's groups give",
		Long: `Replace every group role with the ones you give. From then on each sign-in sets the
member's role from their groups: the highest mapped role wins, and somebody in no
mapped group gets the default role. A member can lose their role that way, also
an admin, so it asks first.

--clear removes every group role; members then keep the role they have.`,
		Example: `  ankra org sso groups set --map platform-admins=admin --map developers=member
  ankra org sso groups set --clear`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			mappings, mappingsError := ssoGroupMappingsFromFlags(command)
			if mappingsError != nil {
				return mappingsError
			}
			organisation, settings, readError := readOrganisationSSO(command)
			if readError != nil {
				return readError
			}
			if connectionError := requireSSOConnection(organisation, settings); connectionError != nil {
				return connectionError
			}
			consequence := fmt.Sprintf(
				"This replaces the %s of organisation %s with %d. At their next sign-in, every member gets the role their groups give, and %s without a mapped group.",
				pluralCount(len(settings.GroupMappings), "group role"), organisationLabel(organisation), len(mappings), settings.Connection.JITDefaultRole)
			if len(mappings) == 0 {
				consequence = fmt.Sprintf("This removes the %s of organisation %s. Members keep the role they have.",
					pluralCount(len(settings.GroupMappings), "group role"), organisationLabel(organisation))
			}
			if confirmError := confirmOrganisationChange(command, consequence); confirmError != nil {
				return confirmError
			}
			return changeOrganisationSSO(command, "setting the group roles", "Group roles saved.",
				func(ctx context.Context) (*client.OrganisationSSO, error) {
					return apiClient.SetOrganisationSSOGroupMappings(ctx, organisation.OrganisationID, mappings)
				})
		},
	}
	command.Flags().StringArray("map", nil, "Role a group gives, as <group>=<role> (repeat for more)")
	command.Flags().Bool("clear", false, "Remove every group role")
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

// ssoGroupMappingsFromFlags reads the --map pairs. A group name may hold "="
// and ",", as a directory's distinguished names do, so the last "=" splits.
func ssoGroupMappingsFromFlags(command *cobra.Command) ([]client.OrganisationSSOGroupMapping, error) {
	pairs, _ := command.Flags().GetStringArray("map")
	isClearing, _ := command.Flags().GetBool("clear")
	if isClearing == (len(pairs) > 0) {
		return nil, withExitCode(exitUsage, errors.New("give the group roles with --map <group>=<role>, or --clear to remove them all"))
	}
	mappings := make([]client.OrganisationSSOGroupMapping, 0, len(pairs))
	for _, pair := range pairs {
		separator := strings.LastIndex(pair, "=")
		if separator < 0 {
			return nil, withExitCode(exitUsage, fmt.Errorf("--map %q is not <group>=<role>", pair))
		}
		group, role := strings.TrimSpace(pair[:separator]), strings.TrimSpace(pair[separator+1:])
		if group == "" || role == "" {
			return nil, withExitCode(exitUsage, fmt.Errorf("--map %q is not <group>=<role>", pair))
		}
		mappings = append(mappings, client.OrganisationSSOGroupMapping{Group: group, Role: role})
	}
	return mappings, nil
}

func newOrgSSOPolicyCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "policy",
		Short: "Turn single sign-on on, require it, and set who is added how",
		Long: `Change the single sign-on policy. What you leave out keeps its value. It always says
what the change means for members and asks first.

--enabled on needs a verified domain. --enforcement required needs one sign-in
through the provider first; members on a verified domain then have to use it, and
you are added to the break-glass members. --enabled off also ends the requirement.
Whoever does not sign in through it within --reverify-hours is suspended.

--break-glass names the members who can always sign in another way. The list you
give replaces the current one, and one of them has to be able to manage the
organisation.`,
		Example: `  ankra org sso policy --enabled on
  ankra org sso policy --enforcement required --break-glass ada@example.com
  ankra org sso policy --add-members on --default-role read-only`,
		Args: cobra.NoArgs,
		RunE: runOrgSSOPolicy,
	}
	command.Flags().String("enabled", "", "Sign-in through the provider: on or off")
	command.Flags().String("enforcement", "", "Whether members have to use it: optional or required")
	command.Flags().String("add-members", "", "Add new people at their first sign-in: on or off")
	command.Flags().String("default-role", "", "Role of new people, and of members in no mapped group: member, admin or read-only")
	command.Flags().Int("reverify-hours", 0, "Hours until a member has to sign in through the provider again, 1 to 720")
	command.Flags().StringSlice("break-glass", nil, "Members who can always sign in another way, by email or user id (replaces the list)")
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

func optionalOnOffFlag(command *cobra.Command, flagName string) (*bool, error) {
	if !command.Flags().Changed(flagName) {
		return nil, nil
	}
	value, _ := command.Flags().GetString(flagName)
	if value != "on" && value != "off" {
		return nil, withExitCode(exitUsage, fmt.Errorf("--%s is on or off, got %q", flagName, value))
	}
	isOn := value == "on"
	return &isOn, nil
}

func optionalChoiceFlag(command *cobra.Command, flagName string, choices ...string) (*string, error) {
	if !command.Flags().Changed(flagName) {
		return nil, nil
	}
	value, _ := command.Flags().GetString(flagName)
	if !slices.Contains(choices, value) {
		return nil, withExitCode(exitUsage, fmt.Errorf("--%s is one of %s, got %q", flagName, strings.Join(choices, ", "), value))
	}
	return &value, nil
}

func ssoPolicyChangeFromFlags(command *cobra.Command) (client.OrganisationSSOPolicyChange, error) {
	change := client.OrganisationSSOPolicyChange{}
	var flagError error
	if change.IsEnabled, flagError = optionalOnOffFlag(command, "enabled"); flagError != nil {
		return change, flagError
	}
	if change.Enforcement, flagError = optionalChoiceFlag(command, "enforcement", "optional", ssoEnforcementRequired); flagError != nil {
		return change, flagError
	}
	if change.JITEnabled, flagError = optionalOnOffFlag(command, "add-members"); flagError != nil {
		return change, flagError
	}
	if change.JITDefaultRole, flagError = optionalChoiceFlag(command, "default-role", "member", "admin", "read-only"); flagError != nil {
		return change, flagError
	}
	if command.Flags().Changed("reverify-hours") {
		hours, _ := command.Flags().GetInt("reverify-hours")
		if hours < 1 || hours > 720 {
			return change, withExitCode(exitUsage, errors.New("--reverify-hours is 1 to 720"))
		}
		change.ReverifyIntervalHours = &hours
	}
	if change == (client.OrganisationSSOPolicyChange{}) && !command.Flags().Changed("break-glass") {
		return change, withExitCode(exitUsage, errors.New("say what to change; 'ankra org sso policy --help' lists the flags"))
	}
	return change, nil
}

func runOrgSSOPolicy(command *cobra.Command, _ []string) error {
	if _, formatError := structuredFormatFromFlags(command); formatError != nil {
		return formatError
	}
	change, changeError := ssoPolicyChangeFromFlags(command)
	if changeError != nil {
		return changeError
	}
	organisation, settings, readError := readOrganisationSSO(command)
	if readError != nil {
		return readError
	}
	if connectionError := requireSSOConnection(organisation, settings); connectionError != nil {
		return connectionError
	}
	breakGlassLabels := []string{}
	if command.Flags().Changed("break-glass") {
		references, _ := command.Flags().GetStringSlice("break-glass")
		userIDs := make([]string, 0, len(references))
		for _, reference := range references {
			member, memberError := resolveOrganisationMember(organisation.OrganisationID, reference)
			if memberError != nil {
				return memberError
			}
			userIDs = append(userIDs, member.userID)
			breakGlassLabels = append(breakGlassLabels, member.label)
		}
		if len(userIDs) == 0 {
			return withExitCode(exitUsage, errors.New("--break-glass needs at least one member"))
		}
		change.BreakGlassUserIDs = &userIDs
	}
	if confirmError := confirmOrganisationChange(command, ssoPolicyConsequence(organisation, settings, change, breakGlassLabels)); confirmError != nil {
		return confirmError
	}
	return changeOrganisationSSO(command, "changing the single sign-on policy", "Single sign-on policy saved.",
		func(ctx context.Context) (*client.OrganisationSSO, error) {
			return apiClient.UpdateOrganisationSSOPolicy(ctx, organisation.OrganisationID, change)
		})
}

// ssoPolicyConsequence says what a policy change means for the members, and
// names what can lock somebody out.
func ssoPolicyConsequence(organisation client.OrganisationSummary, settings *client.OrganisationSSO,
	change client.OrganisationSSOPolicyChange, breakGlassLabels []string) string {
	lines := []string{fmt.Sprintf("This changes how members sign in to organisation %s:", organisationLabel(organisation))}
	if change.IsEnabled != nil {
		if *change.IsEnabled {
			lines = append(lines, "people on a verified domain can sign in through the provider")
		} else {
			lines = append(lines, fmt.Sprintf("nobody can sign in through the provider; %s under it now need another way to sign in, and it is no longer required",
				pluralCount(settings.GovernedMemberCount, "member")))
		}
	}
	if change.Enforcement != nil {
		if *change.Enforcement == ssoEnforcementRequired {
			lines = append(lines, "members on a verified domain have to sign in through the provider, and are locked out when they cannot; only break-glass members are exempt, and you become one")
		} else {
			lines = append(lines, "members on a verified domain may also sign in another way")
		}
	}
	if change.ReverifyIntervalHours != nil {
		lines = append(lines, fmt.Sprintf("a member who does not sign in through the provider for %s is suspended",
			pluralCount(*change.ReverifyIntervalHours, "hour")))
	}
	if change.JITEnabled != nil {
		if *change.JITEnabled {
			lines = append(lines, "new people are added to the organisation at their first sign-in")
		} else {
			lines = append(lines, "new people are not added and need an invitation")
		}
	}
	if change.JITDefaultRole != nil {
		lines = append(lines, fmt.Sprintf("the default role becomes %s", *change.JITDefaultRole))
	}
	if change.BreakGlassUserIDs != nil {
		lines = append(lines, fmt.Sprintf("only %s can always sign in without the provider", strings.Join(breakGlassLabels, ", ")))
	}
	return strings.Join(lines, "\n  - ")
}

func newOrgSSODeleteCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "delete",
		Short: "Remove the organisation's single sign-on connection",
		Long: `Remove the organisation's single sign-on connection with its domains and group
roles. Nobody can sign in through the provider after that, and members it already
suspended stay suspended. It asks first.`,
		Example: `  ankra org sso delete`,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			organisation, settings, readError := readOrganisationSSO(command)
			if readError != nil {
				return readError
			}
			if connectionError := requireSSOConnection(organisation, settings); connectionError != nil {
				return connectionError
			}
			if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
				"This removes single sign-on from organisation %s, with %s and %s. %s under it now can no longer sign in through the provider and need another way in; %d suspended stay suspended.",
				organisationLabel(organisation), pluralCount(len(settings.Domains), "domain"), pluralCount(len(settings.GroupMappings), "group role"),
				pluralCount(settings.GovernedMemberCount, "member"), settings.SuspendedMemberCount)); confirmError != nil {
				return confirmError
			}
			ctx, cancel := organisationSSOContext(command)
			defer cancel()
			deletion, deleteError := apiClient.DeleteOrganisationSSO(ctx, organisation.OrganisationID)
			if deleteError == nil && deletion.Success == nil {
				deleteError = errors.New("the answer does not say whether it was removed")
			}
			if deleteError != nil {
				return ssoWriteError("removing single sign-on", deleteError)
			}
			if !*deletion.Success {
				return withExitCode(exitError, fmt.Errorf("the platform did not remove single sign-on: %s", deletion.Message))
			}
			if rendered, renderError := renderStructured(command, deletion); rendered || renderError != nil {
				return renderError
			}
			_, _ = fmt.Fprintln(command.OutOrStdout(), deletion.Message)
			return nil
		},
	}
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

func init() {
	orgCmd.AddCommand(newOrgSSOCommand())
}
