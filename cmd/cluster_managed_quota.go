package cmd

// `ankra cluster managed quota` (ankra-qz1k9g).
//
// A managed create on ankracloud_k8s that does not fit the Ankra Cloud
// account's quota is refused by the platform's preflight. The only way to ask
// for more was the Ankra Cloud console. These verbs read the account's limits
// and file a request for higher ones through the organisation's Ankra Cloud
// integration, so the whole loop stays in the Ankra CLI.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// ankraCloudQuotaConsoleURL is the Ankra Cloud console page that shows the
// account's limits and takes requests for higher ones.
const ankraCloudQuotaConsoleURL = "https://cloud.ankra.app/settings/quotas"

// ankraCloudQuotaRequestFlag ties one `quota request` flag to the account
// quota it raises. Memory is asked for in GiB and sent in MiB, the unit the
// account quota counts it in.
type ankraCloudQuotaRequestFlag struct {
	flag       string
	quotaName  string
	multiplier int
	help       string
}

var ankraCloudQuotaRequestFlags = []ankraCloudQuotaRequestFlag{
	{flag: "servers", quotaName: "servers", multiplier: 1, help: "Servers the account may hold"},
	{flag: "cores", quotaName: "cores", multiplier: 1, help: "CPU cores the account may hold"},
	{flag: "memory-gb", quotaName: "memory_mebibytes", multiplier: 1024, help: "Memory in GiB the account may hold"},
	{flag: "storage-gb", quotaName: "storage_gibibytes", multiplier: 1, help: "Storage in GiB the account may hold (server disks and volumes)"},
	{flag: "floating-ips", quotaName: "floating_ips", multiplier: 1, help: "Floating IPs the account may hold"},
	{flag: "routers", quotaName: "routers", multiplier: 1, help: "Routers the account may hold"},
	{flag: "private-networks", quotaName: "private_networks", multiplier: 1, help: "Private networks the account may hold"},
}

// ankraCloudQuotaTree is one place the Ankra Cloud quota request verbs hang:
// `ankra cluster managed quota` (Ankra Cloud Kubernetes, with --provider) and
// `ankra cluster ankracloud quota` (self-managed Ankra Cloud clusters,
// ankra-ujbj6s.30). Both act on the same Ankra Cloud account: the one the
// organisation's built-in Ankra Cloud credential reaches, or the stored
// credential --credential-id names. The platform's quota-request routes take
// no provider, so the verbs are the same code under either tree.
type ankraCloudQuotaTree struct {
	// path is the command the verbs hang under, as a user types it.
	path string
	// withProvider registers --provider and refuses one other than
	// ankracloud_k8s (the managed tree, where --provider names a family).
	withProvider bool
}

var (
	managedQuotaTree     = ankraCloudQuotaTree{path: "ankra cluster managed quota", withProvider: true}
	selfManagedQuotaTree = ankraCloudQuotaTree{path: "ankra cluster ankracloud quota"}
)

// ankraCloudQuotaDefaultReason is sent when --reason is not given: Ankra
// Cloud staff need a reason to decide on.
const ankraCloudQuotaDefaultReason = "Kubernetes clusters from the Ankra platform (requested with ankra cluster managed quota request)"

// defaultReason is the reason sent when --reason is not given, naming the
// command it was filed with.
func (tree ankraCloudQuotaTree) defaultReason() string {
	if tree.withProvider {
		return ankraCloudQuotaDefaultReason
	}
	return "Kubernetes clusters from the Ankra platform (requested with " + tree.path + " request)"
}

// checkProvider refuses a --provider other than ankracloud_k8s on the tree
// that has the flag.
func (tree ankraCloudQuotaTree) checkProvider(cmd *cobra.Command) error {
	if !tree.withProvider {
		return nil
	}
	return requireAnkraCloudQuotaProvider(cmd)
}

var managedQuotaCmd = &cobra.Command{
	Use:   "quota",
	Short: "Show the Ankra Cloud account quota managed clusters draw on",
	Long: "Show the limits of the Ankra Cloud account the organisation's managed ankracloud_k8s clusters are " +
		"built in, what the account already holds, and what is left: servers, cores, memory, storage, floating " +
		"IPs, private networks and routers.\n\n" +
		"A managed create or node pool change that does not fit is refused before anything is built. Ask for " +
		"higher limits with `ankra cluster managed quota request`, and follow the request with " +
		"`ankra cluster managed quota requests`.\n\n" +
		"Quota applies to --provider ankracloud_k8s only. The account is the one the organisation's built-in " +
		"Ankra Cloud credential reaches, or the stored Ankra Cloud credential --credential-id names.",
	Example: `  ankra cluster managed quota
  ankra cluster managed quota -o json
  ankra cluster managed quota request --cores 16 --memory-gb 32 --reason "production cluster"
  ankra cluster managed quota requests`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		if providerError := requireAnkraCloudQuotaProvider(cmd); providerError != nil {
			return providerError
		}
		credentialID, _ := cmd.Flags().GetString("credential-id")
		report, fetchError := apiClient.GetAnkraCloudAccountQuotas(strings.TrimSpace(credentialID))
		if fetchError != nil {
			return ankraCloudAccountQuotaError("reading the Ankra Cloud account quota", fetchError)
		}
		if handled, renderError := renderStructured(cmd, report); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}
		printClusterQuotaReport(cmd.OutOrStdout(), report)
		return nil
	},
}

var managedQuotaRequestCmd = newAnkraCloudQuotaRequestCmd(managedQuotaTree)

var managedQuotaRequestWithdrawCmd = newAnkraCloudQuotaRequestWithdrawCmd(managedQuotaTree)

// newAnkraCloudQuotaRequestCmd builds `<tree> request`.
func newAnkraCloudQuotaRequestCmd(tree ankraCloudQuotaTree) *cobra.Command {
	return &cobra.Command{
		Use:   "request",
		Short: "Ask Ankra Cloud staff for higher limits on the Ankra Cloud account",
		Long: "File a request for higher limits on the Ankra Cloud account behind the organisation's built-in Ankra " +
			"Cloud credential (or the stored one --credential-id names), and print its status. Self-managed Ankra " +
			"Cloud clusters and Ankra Cloud Kubernetes clusters draw on that account alike. Each flag is the limit " +
			"wanted, not an increment: --cores 16 asks for an account that may hold 16 cores. A limit not named stays " +
			"as it is, and each value must be above today's limit (see `" + tree.quotaReadCommand() + "`).\n\n" +
			"A request changes no limit by itself: Ankra Cloud staff approve or decline it, and an approval raises " +
			"each limit to at least the value asked for. An account holds one pending request at a time. Follow it " +
			"with `" + tree.path + " requests`.\n\n" +
			"Filing a request needs credentials.write for the whole organisation.",
		Example: "  " + tree.path + " request --cores 16 --memory-gb 32\n" +
			"  " + tree.path + " request --servers 12 --reason \"staging cluster with 6 workers\"\n" +
			"  " + tree.path + " request withdraw <request-id>",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
				return formatError
			}
			if providerError := tree.checkProvider(cmd); providerError != nil {
				return providerError
			}
			limits, limitsError := ankraCloudQuotaRequestLimits(cmd)
			if limitsError != nil {
				return limitsError
			}
			reason, _ := cmd.Flags().GetString("reason")
			reason = strings.TrimSpace(reason)
			if reason == "" {
				reason = tree.defaultReason()
			}
			credentialID, _ := cmd.Flags().GetString("credential-id")
			created, createError := apiClient.CreateAnkraCloudQuotaRequestForAccount(client.CreateAnkraCloudQuotaRequest{
				CredentialID: strings.TrimSpace(credentialID), Limits: limits, Reason: reason,
			})
			if createError != nil {
				return ankraCloudAccountQuotaError("requesting higher Ankra Cloud limits", createError)
			}
			if handled, renderError := renderStructured(cmd, created); renderError != nil {
				return renderError
			} else if handled {
				return nil
			}
			printAnkraCloudQuotaRequest(cmd.OutOrStdout(), *created, tree)
			return nil
		},
	}
}

// newAnkraCloudQuotaRequestWithdrawCmd builds `<tree> request withdraw`.
func newAnkraCloudQuotaRequestWithdrawCmd(tree ankraCloudQuotaTree) *cobra.Command {
	return &cobra.Command{
		Use:   "withdraw <request-id>",
		Short: "Withdraw a pending request for higher limits on the Ankra Cloud account",
		Long: "Withdraw a pending request for higher limits on the Ankra Cloud account, so Ankra Cloud staff no longer " +
			"decide on it and a new request can be filed. Only a pending request can be withdrawn; find its id with `" +
			tree.path + " requests`.\n\n" +
			"Asks for confirmation first (--yes skips it). Withdrawing needs credentials.write for the whole organisation.",
		Example: "  " + tree.path + " request withdraw 0b7c4d01-5f6a-4b8c-9d0e-1f2a3b4c5d6e\n" +
			"  " + tree.path + " request withdraw 0b7c4d01-5f6a-4b8c-9d0e-1f2a3b4c5d6e --yes",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
				return formatError
			}
			if providerError := tree.checkProvider(cmd); providerError != nil {
				return providerError
			}
			requestID := strings.TrimSpace(args[0])
			if requestID == "" {
				return withExitCode(exitUsage, errors.New("name the quota request to withdraw"))
			}
			isConfirmed, _ := cmd.Flags().GetBool("yes")
			if promptError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
				fmt.Sprintf("Withdraw Ankra Cloud quota request %s? [y/N]: ", requestID), isConfirmed); promptError != nil {
				return promptError
			}
			credentialID, _ := cmd.Flags().GetString("credential-id")
			withdrawn, withdrawError := apiClient.WithdrawAnkraCloudQuotaRequest(strings.TrimSpace(credentialID), requestID)
			if withdrawError != nil {
				return ankraCloudQuotaWithdrawError(requestID, withdrawError, tree)
			}
			if handled, renderError := renderStructured(cmd, withdrawn); renderError != nil {
				return renderError
			} else if handled {
				return nil
			}
			printAnkraCloudQuotaRequest(cmd.OutOrStdout(), *withdrawn, tree)
			return nil
		},
	}
}

// ankraCloudQuotaWithdrawError explains a failed withdrawal: a request the
// account does not hold is not found (exit 3), one that is no longer
// pending keeps the platform's sentence.
func ankraCloudQuotaWithdrawError(requestID string, withdrawError error, tree ankraCloudQuotaTree) error {
	var unexpected *client.UnexpectedResponseError
	if errors.As(withdrawError, &unexpected) && unexpected.StatusCode == http.StatusNotFound &&
		unexpected.Detail == "Quota request not found" {
		return withExitCode(exitNotFound, fmt.Errorf(
			"withdrawing Ankra Cloud quota request %s: the account holds no such request; list them with `%s requests`",
			requestID, tree.path))
	}
	return ankraCloudAccountQuotaError("withdrawing Ankra Cloud quota request "+requestID, withdrawError)
}

var managedQuotaRequestsCmd = newAnkraCloudQuotaRequestsCmd(managedQuotaTree)

// newAnkraCloudQuotaRequestsCmd builds `<tree> requests`.
func newAnkraCloudQuotaRequestsCmd(tree ankraCloudQuotaTree) *cobra.Command {
	return &cobra.Command{
		Use:   "requests",
		Short: "List the requests for higher limits on the Ankra Cloud account, newest first",
		Long: "List the requests for higher limits on the Ankra Cloud account behind the organisation's built-in Ankra " +
			"Cloud credential (or the stored one --credential-id names), newest first, with each one's state (pending, " +
			"approved, declined or withdrawn) and the reason Ankra Cloud staff gave for their decision.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
				return formatError
			}
			if providerError := tree.checkProvider(cmd); providerError != nil {
				return providerError
			}
			limit, _ := cmd.Flags().GetInt("limit")
			if limit < 1 || limit > 100 {
				return withExitCode(exitUsage, errors.New("--limit must be from 1 to 100"))
			}
			credentialID, _ := cmd.Flags().GetString("credential-id")
			page, listError := apiClient.ListAnkraCloudQuotaRequests(strings.TrimSpace(credentialID), limit)
			if listError != nil {
				return ankraCloudAccountQuotaError("listing the Ankra Cloud quota requests", listError)
			}
			if handled, renderError := renderStructured(cmd, page); renderError != nil {
				return renderError
			} else if handled {
				return nil
			}
			printAnkraCloudQuotaRequests(cmd.OutOrStdout(), page.Items)
			return nil
		},
	}
}

// requireAnkraCloudQuotaProvider refuses a provider other than
// ankracloud_k8s: the account quota is Ankra Cloud's only.
func requireAnkraCloudQuotaProvider(cmd *cobra.Command) error {
	provider, parseError := parseManagedProviderFlag(cmd)
	if parseError != nil {
		return withExitCode(exitUsage, parseError)
	}
	if provider != client.ManagedK8sProviderAnkraCloudK8s {
		return withExitCode(exitUsage, fmt.Errorf(
			"quota is read and raised through Ankra for --provider ankracloud_k8s only, not %q; raise a %s limit in that provider's console",
			provider, provider))
	}
	return nil
}

// ankraCloudQuotaRequestLimits reads the limit flags the user set into the
// request's limits, keyed as the account quota keys them.
func ankraCloudQuotaRequestLimits(cmd *cobra.Command) (map[string]int, error) {
	limits := map[string]int{}
	for _, quotaFlag := range ankraCloudQuotaRequestFlags {
		if !cmd.Flags().Changed(quotaFlag.flag) {
			continue
		}
		value, _ := cmd.Flags().GetInt(quotaFlag.flag)
		if value < 1 {
			return nil, withExitCode(exitUsage, fmt.Errorf("--%s must be a whole number above 0", quotaFlag.flag))
		}
		limits[quotaFlag.quotaName] = value * quotaFlag.multiplier
	}
	if len(limits) == 0 {
		names := make([]string, 0, len(ankraCloudQuotaRequestFlags))
		for _, quotaFlag := range ankraCloudQuotaRequestFlags {
			names = append(names, "--"+quotaFlag.flag)
		}
		return nil, withExitCode(exitUsage, fmt.Errorf("name at least one limit to raise: %s", strings.Join(names, ", ")))
	}
	return limits, nil
}

// ankraCloudAccountQuotaError explains a failed account quota call. The
// platform answers 404 while the organisation is not admitted to managing
// its Ankra Cloud quota from Ankra, which would otherwise reach the user as
// a bare "Not Found": it is said so, with the console page as the way to
// ask meanwhile.
func ankraCloudAccountQuotaError(action string, callError error) error {
	var unexpected *client.UnexpectedResponseError
	if errors.As(callError, &unexpected) && unexpected.StatusCode == http.StatusNotFound &&
		(unexpected.Detail == "" || unexpected.Detail == "Not Found") {
		return withExitCode(exitNotFound, fmt.Errorf(
			"%s: managing the Ankra Cloud quota from Ankra is not turned on for this organisation; "+
				"see or request a higher limit at %s", action, ankraCloudQuotaConsoleURL))
	}
	return fmt.Errorf("%s: %w", action, callError)
}

// ankraCloudQuotaLimitLabels names each requestable limit with its unit.
var ankraCloudQuotaLimitLabels = map[string]string{
	"servers":           "Servers",
	"cores":             "Cores",
	"memory_mebibytes":  "Memory",
	"storage_gibibytes": "Storage",
	"floating_ips":      "Floating IPs",
	"routers":           "Routers",
	"private_networks":  "Private networks",
}

func formatAnkraCloudQuotaRequestLimits(limits map[string]int) string {
	parts := []string{}
	for _, quotaFlag := range ankraCloudQuotaRequestFlags {
		value, isAsked := limits[quotaFlag.quotaName]
		if !isAsked {
			continue
		}
		amount := fmt.Sprintf("%d", value)
		switch quotaFlag.quotaName {
		case "memory_mebibytes":
			amount = fmt.Sprintf("%g GiB", float64(value)/1024)
		case "storage_gibibytes":
			amount += " GiB"
		}
		parts = append(parts, ankraCloudQuotaLimitLabels[quotaFlag.quotaName]+" "+amount)
	}
	unknownNames := []string{}
	for name := range limits {
		if _, isKnown := ankraCloudQuotaLimitLabels[name]; !isKnown {
			unknownNames = append(unknownNames, name)
		}
	}
	sort.Strings(unknownNames)
	for _, name := range unknownNames {
		parts = append(parts, fmt.Sprintf("%s %d", name, limits[name]))
	}
	return strings.Join(parts, ", ")
}

func printAnkraCloudQuotaRequest(out io.Writer, request client.AnkraCloudQuotaRequest, tree ankraCloudQuotaTree) {
	_, _ = fmt.Fprintf(out, "Quota request %s is %s.\n", request.ID, request.State)
	_, _ = fmt.Fprintf(out, "  Limits asked for: %s\n", formatAnkraCloudQuotaRequestLimits(request.Limits))
	_, _ = fmt.Fprintf(out, "  Reason: %s\n", request.Reason)
	if request.StaffReason != nil && strings.TrimSpace(*request.StaffReason) != "" {
		_, _ = fmt.Fprintf(out, "  Ankra Cloud staff: %s\n", *request.StaffReason)
	}
	if request.State == client.AnkraCloudQuotaRequestStatePending {
		_, _ = fmt.Fprintf(out, "\nAnkra Cloud staff review each request. Follow it with `%s requests`.\n", tree.path)
	}
}

func printAnkraCloudQuotaRequests(out io.Writer, requests []client.AnkraCloudQuotaRequest) {
	if len(requests) == 0 {
		_, _ = fmt.Fprintln(out, "The Ankra Cloud account has no quota requests.")
		return
	}
	requestTable := table.NewWriter()
	requestTable.SetOutputMirror(out)
	requestTable.SetStyle(table.StyleRounded)
	requestTable.AppendHeader(table.Row{"ID", "State", "Limits", "Filed", "Decision"})
	for _, request := range requests {
		decision := "-"
		if request.StaffReason != nil && strings.TrimSpace(*request.StaffReason) != "" {
			decision = *request.StaffReason
		}
		requestTable.AppendRow(table.Row{request.ID, request.State, formatAnkraCloudQuotaRequestLimits(request.Limits),
			request.CreatedAt.Local().Format(time.DateTime), decision})
	}
	requestTable.Render()
}

func addAnkraCloudQuotaCommonFlags(command *cobra.Command, tree ankraCloudQuotaTree) {
	if tree.withProvider {
		command.Flags().String("provider", string(client.ManagedK8sProviderAnkraCloudK8s),
			"Managed Kubernetes provider (only ankracloud_k8s has a quota Ankra reads and raises)")
	}
	command.Flags().String("credential-id", "",
		"Stored Ankra Cloud credential whose account to use (default: the organisation's built-in Ankra Cloud credential)")
	registerStructuredOutputFlags(command)
}

// quotaReadCommand is the command that shows the account's limits today.
func (tree ankraCloudQuotaTree) quotaReadCommand() string {
	if tree.withProvider {
		return tree.path
	}
	return "ankra credentials ankracloud quotas"
}

// attachAnkraCloudQuotaRequestVerbs registers the flags of request, requests
// and request withdraw and hangs them under parent.
func attachAnkraCloudQuotaRequestVerbs(parent, request, requests, withdraw *cobra.Command, tree ankraCloudQuotaTree) {
	addAnkraCloudQuotaCommonFlags(request, tree)
	addAnkraCloudQuotaCommonFlags(requests, tree)
	addAnkraCloudQuotaCommonFlags(withdraw, tree)
	withdraw.Flags().BoolP("yes", "y", false, "Skip confirmation prompt")
	request.AddCommand(withdraw)
	for _, quotaFlag := range ankraCloudQuotaRequestFlags {
		request.Flags().Int(quotaFlag.flag, 0, quotaFlag.help)
	}
	request.Flags().String("reason", "", "Why the account needs the higher limits, for Ankra Cloud staff to decide on")
	requests.Flags().Int("limit", 20, "Most requests to list (1 to 100)")
	parent.AddCommand(request, requests)
}

func init() {
	addAnkraCloudQuotaCommonFlags(managedQuotaCmd, managedQuotaTree)
	attachAnkraCloudQuotaRequestVerbs(managedQuotaCmd, managedQuotaRequestCmd, managedQuotaRequestsCmd,
		managedQuotaRequestWithdrawCmd, managedQuotaTree)
	managedCmd.AddCommand(managedQuotaCmd)
}
