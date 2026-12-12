package cmd

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// bastionAllowedIPsFlagUsage is the create-time help shared by the four
// providers whose bastion lanes enforce the allowlist.
const bastionAllowedIPsFlagUsage = "IPv4 addresses or CIDRs allowed to reach the bastion over SSH, comma-separated " +
	"(the platform's own egress is always allowed too; IPv6 and 0.0.0.0/0 are refused). " +
	"Omit to keep the bastion reachable from anywhere (key-only SSH, rate-limited), " +
	"or pass --bastion-ssh-restricted to restrict it with no address of your own. " +
	"Change it later with 'bastion allowed-ips'."

// bastionSSHRestrictedFlagUsage is the create-time help of the same four
// providers for a bastion restricted without a list.
const bastionSSHRestrictedFlagUsage = "Restrict the bastion's SSH to the platform and private networks with no address of your own " +
	"(--bastion-allowed-ips restricts on its own, so this is for a bastion with no list). " +
	"Add addresses later with 'bastion allowed-ips'. " +
	"A platform that does not support it yet ignores it: check the result with 'bastion allowed-ips <cluster>'."

// providerFirewallBastionProviders are the providers whose bastion
// allowlist is the provider's own firewall in front of the bastion (the AWS
// security group, the Scaleway gateway's allowlist, the Ankra Cloud
// firewall) rather than a guard on the host. A provider firewall has no
// platform-only state: the platform refuses a restriction without an address
// there, so the command refuses it before anything is sent.
var providerFirewallBastionProviders = map[string]bool{"aws": true, "scaleway": true, "ankracloud": true}

// withBastionAllowedIPs adds the allowed-ips subcommand to a provider's
// bastion group. Hetzner, OVHcloud, UpCloud and DigitalOcean enforce the
// list with a guard on the bastion host; AWS, Scaleway and Ankra Cloud at
// the provider's firewall (providerFirewallBastionProviders). Proxmox VE and
// HPE Morpheus bastions are not on the public internet in the same way, so
// they do not carry it.
func withBastionAllowedIPs(bastionCmd *cobra.Command, opsFn func() bastionOps) *cobra.Command {
	allowedIPsCmd := withClusterArgumentBeforeItems(clusterMustBeNamed, isAllowedIPsEntry, &cobra.Command{
		Use:   "allowed-ips <cluster_id|name> [ip-or-cidr ...]",
		Short: "Show or change which sources may SSH to the bastion/gateway",
		Long: `Show or replace the bastion/gateway's SSH source policy.

With no addresses and no flag it prints the stored policy and changes
nothing: the sources the bastion is restricted to, that it is restricted to
the platform and private networks only, or that it is reachable from
anywhere.

With addresses, only the listed IPv4 addresses or CIDRs, the platform's own
egress addresses and private network sources can reach port 22; every other
source is dropped. The platform's egress is always added by the platform
itself, so it can never be locked out. The list you give is the complete new
list: entries may be separated by spaces or commas. IPv6 entries and
0.0.0.0/0 are refused; at most 64 entries.

--platform-only restricts the bastion to the platform and private networks
with no address of your own. It needs a platform that supports it: on one
that does not, the command refuses and changes nothing. --clear removes the
restriction and makes the bastion reachable from anywhere again (key-only
SSH). Neither flag takes addresses, and the two cannot be combined.

On AWS, Scaleway and Ankra Cloud the list is the provider's firewall in
front of the bastion: the AWS security group, the Scaleway public gateway's
allowlist, the Ankra Cloud firewall. The platform's own egress addresses are
added to it there too. A provider firewall has no platform-only state, so
--platform-only is refused on those clusters: list at least one address. AWS
takes at most 40 entries, the room its security group has for them, and an
Ankra Cloud cluster whose bastion is IPv6-only cannot change its list.

The platform applies a change through the bastion update operation reported
on success. Follow it with 'ankra cluster operations list <operation_id>'.

Examples:
  ankra cluster hetzner bastion allowed-ips my-cluster
  ankra cluster hetzner bastion allowed-ips my-cluster 203.0.113.7 198.51.100.0/24
  ankra cluster hetzner bastion allowed-ips my-cluster --platform-only
  ankra cluster ovh bastion allowed-ips my-cluster --clear
  ankra cluster aws bastion allowed-ips my-cluster 203.0.113.0/24`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			shouldClear, _ := cmd.Flags().GetBool("clear")
			isPlatformOnly, _ := cmd.Flags().GetBool("platform-only")
			request, parseError := bastionAllowedIPsArgs(args[1:], shouldClear, isPlatformOnly)
			if parseError != nil {
				return parseError
			}
			if provider := opsFn().provider; isPlatformOnly && providerFirewallBastionProviders[provider] {
				return withExitCode(exitUsage, fmt.Errorf(
					"--platform-only is not supported on %s clusters: the bastion's SSH sources are the provider's firewall, "+
						"which has no platform-only state. List at least one IPv4 address or CIDR of your own; "+
						"the platform's own egress is added to it", provider))
			}
			clusterID, resolveError := resolveClusterArg(args[0])
			if resolveError != nil {
				return resolveError
			}
			target := bastionAllowedIPsTarget{clusterID: clusterID, clusterArgument: args[0]}
			if request == nil {
				return runBastionAllowedIPsRead(cmd, opsFn, target)
			}
			return runBastionAllowedIPs(cmd, opsFn, target, *request)
		},
	})
	allowedIPsCmd.Flags().Bool("clear", false, "Remove the restriction: SSH from anywhere again")
	allowedIPsCmd.Flags().Bool("platform-only", false, "Restrict SSH to the platform and private networks, with no address of your own")
	registerStructuredOutputFlags(allowedIPsCmd)
	bastionCmd.AddCommand(allowedIPsCmd)
	return bastionCmd
}

// bastionAllowedIPsTarget is the cluster a run acts on: the id the platform
// is called with and the argument as the user named it, which is what the
// follow-up commands in the output repeat.
type bastionAllowedIPsTarget struct {
	clusterID       string
	clusterArgument string
}

// isAllowedIPsEntry reports whether an argument is an allowlist entry (an IP
// address or a CIDR, or several of them comma-separated) rather than a
// cluster, so `allowed-ips --cluster prod 203.0.113.7` puts prod first while
// `allowed-ips staging --cluster prod` names two clusters and is refused.
func isAllowedIPsEntry(argument string) bool {
	for _, entry := range strings.Split(argument, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if net.ParseIP(entry) != nil {
			return true
		}
		_, _, cidrError := net.ParseCIDR(entry)
		return cidrError == nil
	}
	return false
}

// bastionAllowedIPsArgs turns the positional entries and the two flags into
// the request to send, or nil when the run only reads the stored policy.
// Entries are split on commas as well as spaces, so a pasted "a,b" works
// like "a b". An empty list is only ever sent on purpose: --clear opens the
// bastion, --platform-only restricts it without an address, and no entries
// with no flag is a read. Entry arguments that hold no address (an empty
// shell variable) are refused instead of read, so a script that meant to
// set a list does not pass for one that did.
func bastionAllowedIPsArgs(rawEntries []string, shouldClear bool, isPlatformOnly bool) (*client.UpdateBastionAllowedIPsRequest, error) {
	allowedIPs := []string{}
	for _, rawEntry := range rawEntries {
		for _, entry := range strings.Split(rawEntry, ",") {
			if trimmed := strings.TrimSpace(entry); trimmed != "" {
				allowedIPs = append(allowedIPs, trimmed)
			}
		}
	}
	switch {
	case shouldClear && isPlatformOnly:
		return nil, withExitCode(exitUsage, errors.New(
			"--platform-only restricts the bastion and --clear opens it to every source; pass only one of them"))
	case isPlatformOnly && len(allowedIPs) > 0:
		return nil, withExitCode(exitUsage, errors.New(
			"--platform-only restricts the bastion with no address of your own; "+
				"a list of addresses already restricts it, so list them without --platform-only"))
	case shouldClear && len(allowedIPs) > 0:
		return nil, withExitCode(exitUsage, errors.New("--clear removes the allowlist; do not list addresses with it"))
	case isPlatformOnly:
		isRestricted := true
		return &client.UpdateBastionAllowedIPsRequest{BastionAllowedIPs: allowedIPs, BastionSSHRestricted: &isRestricted}, nil
	case shouldClear:
		return &client.UpdateBastionAllowedIPsRequest{BastionAllowedIPs: allowedIPs}, nil
	case len(allowedIPs) > 0:
		return &client.UpdateBastionAllowedIPsRequest{BastionAllowedIPs: allowedIPs}, nil
	case len(rawEntries) > 0:
		return nil, withExitCode(exitUsage, errors.New(
			"the address list is empty: list at least one IPv4 address or CIDR, pass --platform-only or --clear, "+
				"or leave the list out to read the stored policy"))
	}
	return nil, nil
}

func bastionAllowedIPsContext(cmd *cobra.Command) context.Context {
	if ctx := cmd.Context(); ctx != nil {
		return ctx
	}
	return context.Background()
}

// runBastionAllowedIPsRead prints the stored policy. It never writes.
func runBastionAllowedIPsRead(cmd *cobra.Command, opsFn func() bastionOps, target bastionAllowedIPsTarget) error {
	ops := opsFn()
	policy, readError := ops.sshPolicy(bastionAllowedIPsContext(cmd), target.clusterID)
	if readError != nil {
		return fmt.Errorf("reading the bastion SSH source policy: %w", readError)
	}
	if policy == nil {
		return errors.New("reading the bastion SSH source policy: the platform answered without a result")
	}
	if handled, renderError := renderStructured(cmd, policy); renderError != nil {
		return renderError
	} else if handled {
		return nil
	}
	printBastionAllowedIPsPolicy(policy, ops.provider, target)
	return nil
}

func runBastionAllowedIPs(cmd *cobra.Command, opsFn func() bastionOps, target bastionAllowedIPsTarget, request client.UpdateBastionAllowedIPsRequest) error {
	ops := opsFn()
	ctx := bastionAllowedIPsContext(cmd)
	isRestrictionWithoutList := request.BastionSSHRestricted != nil && *request.BastionSSHRestricted && len(request.BastionAllowedIPs) == 0
	var storedAllowedIPs []string
	if isRestrictionWithoutList {
		// A platform that predates bastion_ssh_restricted ignores the member
		// and reads the empty list as "open from anywhere". Its read does not
		// answer the member either, so the read tells the two apart before
		// anything is written.
		storedPolicy, readError := ops.sshPolicy(ctx, target.clusterID)
		if readError != nil {
			return fmt.Errorf("checking that the platform can restrict the bastion without an address (nothing was changed): %w", readError)
		}
		if storedPolicy == nil {
			return errors.New("checking that the platform can restrict the bastion without an address (nothing was changed): the platform answered without a result")
		}
		if storedPolicy.BastionSSHRestricted == nil {
			return withExitCode(exitBlocked, fmt.Errorf(
				"this platform does not support restricting a bastion without an address yet, so nothing was changed. "+
					"Until it does, restrict the bastion to addresses of your own: %s",
				bastionAllowedIPsCommand(ops.provider, target, nil)))
		}
		storedAllowedIPs = storedPolicy.BastionAllowedIPs
	}
	result, updateError := ops.allowedIPs(ctx, target.clusterID, request)
	if updateError != nil {
		return fmt.Errorf("updating the bastion SSH allowlist: %w", updateError)
	}
	if result == nil {
		return errors.New("updating the bastion SSH allowlist: the platform answered without a result")
	}
	if isRestrictionWithoutList && (result.BastionSSHRestricted == nil || !*result.BastionSSHRestricted) {
		return bastionRestrictionNotAppliedError(result, ops.provider, target, storedAllowedIPs)
	}
	if handled, renderError := renderStructured(cmd, result); renderError != nil {
		return renderError
	} else if handled {
		return nil
	}
	printBastionAllowedIPs(result, ops.provider, target)
	return nil
}

// bastionRestrictionNotAppliedError is the failure of a --platform-only
// write the platform answered without the restriction: it stored the empty
// list alone, which opens the bastion. The error says so and names the
// command that puts a list back, with the list that was stored before the
// write when there was one.
func bastionRestrictionNotAppliedError(result *client.UpdateBastionAllowedIPsResult, provider string, target bastionAllowedIPsTarget, storedAllowedIPs []string) error {
	message := "the platform did not apply the restriction (it does not support restricting a bastion without an address yet). " +
		"The bastion's SSH allowlist is now EMPTY, so SSH is OPEN from anywhere (key-only, rate-limited). "
	if len(storedAllowedIPs) > 0 {
		message += "Restore the list it had with: " + bastionAllowedIPsCommand(provider, target, storedAllowedIPs)
	} else {
		message += "It had no list before either. Restrict it to addresses of your own with: " + bastionAllowedIPsCommand(provider, target, nil)
	}
	if result.OperationID != nil && *result.OperationID != "" {
		message += fmt.Sprintf(" (the change that opened it is operation %s)", *result.OperationID)
	}
	return errors.New(message)
}

// bastionAllowedIPsCommand is the command line that sets a list on the
// target's bastion: the given entries, or a placeholder for them.
func bastionAllowedIPsCommand(provider string, target bastionAllowedIPsTarget, allowedIPs []string) string {
	entries := "<ip-or-cidr ...>"
	if len(allowedIPs) > 0 {
		entries = strings.Join(allowedIPs, " ")
	}
	return fmt.Sprintf("ankra cluster %s bastion allowed-ips %s %s", provider, target.clusterArgument, entries)
}

// printBastionAllowedIPs reports the stored policy and the operation that
// applies it; like the resize, the write returns before the bastion has the
// new rules, so it points at the poller rather than claiming they are live.
func printBastionAllowedIPs(result *client.UpdateBastionAllowedIPsResult, provider string, target bastionAllowedIPsTarget) {
	switch isRestricted := result.IsRestricted(); {
	case isRestricted && len(result.BastionAllowedIPs) > 0:
		fmt.Printf("Bastion/gateway '%s' SSH restricted to: %s\n", result.Name, strings.Join(result.BastionAllowedIPs, ", "))
		fmt.Println(bastionAlwaysAllowedLine(provider, "stay allowed."))
	case isRestricted:
		fmt.Printf("Bastion/gateway '%s' SSH restricted to the platform and private networks only, with no address of your own.\n", result.Name)
		fmt.Printf("Add addresses of your own with: %s\n", bastionAllowedIPsCommand(provider, target, nil))
	default:
		fmt.Printf("Bastion/gateway '%s' SSH allowlist cleared: SSH is reachable from anywhere again (%s).\n", result.Name,
			bastionOpenSSHDescription(provider))
	}
	if result.OperationID != nil && *result.OperationID != "" {
		fmt.Printf("Track progress with: ankra cluster operations list %s\n", *result.OperationID)
		return
	}
	fmt.Println("No operation was scheduled: the list already matched, or a stopped cluster applies it on start.")
}

// printBastionAllowedIPsPolicy reports the stored policy of a read. It is
// what the platform holds for the bastion, which a change still in progress
// may not have applied yet.
func printBastionAllowedIPsPolicy(policy *client.BastionAllowedIPsPolicy, provider string, target bastionAllowedIPsTarget) {
	switch isRestricted := policy.IsRestricted(); {
	case isRestricted && len(policy.BastionAllowedIPs) > 0:
		fmt.Printf("Bastion/gateway '%s' SSH is restricted to: %s\n", policy.Name, strings.Join(policy.BastionAllowedIPs, ", "))
		fmt.Println(bastionAlwaysAllowedLine(provider, "are allowed too."))
	case isRestricted:
		fmt.Printf("Bastion/gateway '%s' SSH is restricted to the platform and private networks only, with no address of your own.\n", policy.Name)
		fmt.Printf("Add addresses of your own with: %s\n", bastionAllowedIPsCommand(provider, target, nil))
	default:
		fmt.Printf("Bastion/gateway '%s' SSH is reachable from anywhere (%s).\n", policy.Name, bastionOpenSSHDescription(provider))
		fmt.Printf("Restrict it with: %s\n", bastionAllowedIPsCommand(provider, target, nil))
		if policy.BastionSSHRestricted != nil && !providerFirewallBastionProviders[provider] {
			fmt.Println("Pass --platform-only instead of addresses to allow only the platform and private networks.")
		}
	}
}

// bastionAlwaysAllowedLine says which sources a restricted bastion admits
// besides the list: the platform's egress everywhere, and the private
// networks where the guard on the host admits them.
func bastionAlwaysAllowedLine(provider string, verb string) string {
	if providerFirewallBastionProviders[provider] {
		return "The platform's own egress addresses " + verb
	}
	return "The platform's own egress addresses and private network sources " + verb
}

// bastionOpenSSHDescription words how an open bastion still guards SSH:
// key-only everywhere, and rate-limited where the guard on the host does it.
func bastionOpenSSHDescription(provider string) string {
	if providerFirewallBastionProviders[provider] {
		return "key-only"
	}
	return "key-only, rate-limited"
}
