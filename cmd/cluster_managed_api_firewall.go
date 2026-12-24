package cmd

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

const managedAPIFirewallProviderFlagHelp = "Managed Kubernetes provider (only ankracloud_k8s has an API firewall)"

// apiFirewallAlwaysAllowed names the sources the API firewall never shuts
// out, whatever the list of allowed networks holds.
const apiFirewallAlwaysAllowed = "the cluster's own nodes and Ankra"

var managedAPIFirewallCmd = &cobra.Command{
	Use:   "api-firewall",
	Short: "Show or change which networks reach a managed cluster's Kubernetes API",
	Long: `Show or change the API firewall of an Ankra Cloud managed cluster.

With the API firewall on, the cluster's Kubernetes API endpoint accepts
connections only from the networks you list, the cluster's own nodes and
Ankra. With it off, the endpoint accepts connections from every address.

The portal and the ankra CLI keep working with the firewall on, because they
reach the cluster through its Ankra agent. A kubeconfig that talks to the
endpoint directly works only from a listed network.`,
}

var managedAPIFirewallGetCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "get <cluster_id|name>",
	Short: "Show a managed cluster's API firewall",
	Long: `Show whether a managed cluster's API firewall is on and which networks it
lets through. It reads the cluster's status and changes nothing.`,
	Example: `  ankra cluster managed api-firewall get prod
  ankra cluster managed api-firewall get prod -o json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, providerError := parseManagedAPIFirewallProviderFlag(cmd)
		if providerError != nil {
			return providerError
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		status, statusError := apiClient.GetManagedClusterStatus(provider, clusterID)
		if statusError != nil {
			return fmt.Errorf("reading the API firewall: %w", statusError)
		}
		view := managedAPIFirewallView{ClusterID: clusterID}
		if status != nil {
			view.APIFirewall = status.APIFirewall
			if status.ClusterID != "" {
				view.ClusterID = status.ClusterID
			}
		}

		if handled, renderError := renderStructured(cmd, view); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if view.APIFirewall == nil {
			fmt.Printf("API firewall of managed cluster %s: not known (the platform reported none for this cluster).\n", view.ClusterID)
			return nil
		}
		fmt.Printf("API firewall of managed cluster %s: %s\n", view.ClusterID, managedAPIFirewallSummary(*view.APIFirewall))
		return nil
	},
})

var managedAPIFirewallSetCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "set <cluster_id|name>",
	Short: "Turn a managed cluster's API firewall on or off and set its allowed networks",
	Long: `Turn the API firewall of an Ankra Cloud managed cluster on or off.

  --enabled=true    only the networks named with --allowed-network, the
                    cluster's own nodes and Ankra reach the Kubernetes API
  --enabled=false   every address reaches the Kubernetes API endpoint again

--allowed-network takes an IPv4 or IPv6 address or CIDR, is repeatable and
takes several comma-separated. Up to 32 networks; private ranges are refused.
Every run replaces the whole setting, so name every network that should keep
its access, not only the one you are adding. --enabled=true with no
--allowed-network lets through no network of your own: only the cluster's
nodes and Ankra reach the API, and the portal and the ankra CLI keep working
because they go through the cluster's Ankra agent.

The change applies at once. Turning the firewall on, or taking a network off
the list, cuts off every kubeconfig used from an address that is no longer
listed, so the command asks first; --yes answers for you. Turning it off, or
adding networks to the list, is not asked about.

The command prints the setting the platform answered with. When the answer
carries none it says the setting is not known, not that the firewall is off:
read it with 'api-firewall get'.`,
	Example: `  ankra cluster managed api-firewall set prod --enabled=true --allowed-network 203.0.113.0/24
  ankra cluster managed api-firewall set prod --enabled=true \
    --allowed-network 203.0.113.0/24,2001:db8::/48 --allowed-network 198.51.100.7 --yes
  ankra cluster managed api-firewall set prod --enabled=false`,
	Args: managedAPIFirewallSetArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, providerError := parseManagedAPIFirewallProviderFlag(cmd)
		if providerError != nil {
			return providerError
		}
		isEnabled, _ := cmd.Flags().GetBool("enabled")
		networks, networksError := parseAPIFirewallNetworksFlag(cmd, "allowed-network")
		if networksError != nil {
			return networksError
		}
		if !isEnabled && len(networks) > 0 {
			return withExitCode(exitUsage, errors.New(
				"--enabled=false opens the Kubernetes API endpoint to every address: omit --allowed-network, or pass --enabled=true to allow only those networks"))
		}

		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		if yes, _ := cmd.Flags().GetBool("yes"); isEnabled && !yes {
			question := managedAPIFirewallQuestion(clusterTarget(args[0], clusterID),
				currentManagedAPIFirewall(provider, clusterID), networks)
			if question != "" {
				if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(), question, false); confirmError != nil {
					return confirmError
				}
			}
		}

		result, setError := apiClient.SetManagedAPIFirewall(provider, clusterID, client.ManagedAPIFirewall{
			Enabled:         isEnabled,
			AllowedNetworks: networks,
		})
		if setError != nil {
			return fmt.Errorf("changing the API firewall: %w", setError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		appliedClusterID := result.ClusterID
		if appliedClusterID == "" {
			appliedClusterID = clusterID
		}
		if result.APIFirewall == nil {
			fmt.Printf("API firewall of managed cluster %s: not known (the change was sent, but the platform's answer reported no setting). "+
				"Check it with 'ankra cluster managed api-firewall get %s'.\n", appliedClusterID, appliedClusterID)
			return nil
		}
		fmt.Printf("API firewall of managed cluster %s: %s\n", appliedClusterID, managedAPIFirewallSummary(*result.APIFirewall))
		return nil
	},
})

// managedAPIFirewallView is what 'api-firewall get' prints with -o json or
// yaml: the shape of the answer to a change, with api_firewall null when
// the platform reported none.
type managedAPIFirewallView struct {
	ClusterID   string                     `json:"cluster_id" yaml:"cluster_id"`
	APIFirewall *client.ManagedAPIFirewall `json:"api_firewall" yaml:"api_firewall"`
}

// managedAPIFirewallSetArgs is the argument check of 'api-firewall set'. A
// boolean flag takes its value after an equals sign, so '--enabled false'
// leaves false behind as an argument with the firewall asked on. That is
// refused by name instead of being read as a cluster. A lone true or false
// is still a cluster of that name, unless --cluster already names another.
func managedAPIFirewallSetArgs(cmd *cobra.Command, args []string) error {
	count := len(args)
	if count == 0 {
		return cobra.ExactArgs(1)(cmd, args)
	}
	last := strings.ToLower(strings.TrimSpace(args[count-1]))
	flagged := clusterFlagOverride(cmd)
	isBesideACluster := count > 1 || (flagged != "" && flagged != strings.TrimSpace(args[0]))
	if isBesideACluster && (last == "true" || last == "false") {
		return fmt.Errorf("--enabled takes its value after an equals sign: write --enabled=%s", last)
	}
	return cobra.ExactArgs(1)(cmd, args)
}

func parseManagedAPIFirewallProviderFlag(cmd *cobra.Command) (client.ManagedK8sProvider, error) {
	provider, providerError := parseManagedProviderFlag(cmd)
	if providerError != nil {
		return "", providerError
	}
	if provider != client.ManagedK8sProviderAnkraCloudK8s {
		return "", withExitCode(exitUsage, fmt.Errorf("the API firewall is only offered with --provider ankracloud_k8s, not %q", provider))
	}
	return provider, nil
}

// maximumAPIFirewallNetworks is how many networks an API firewall holds.
const maximumAPIFirewallNetworks = 32

// parseAPIFirewallNetworksFlag reads a repeatable, comma-separated flag of
// allowed networks. Each entry must read as an IPv4 or IPv6 address or
// CIDR, and there are at most maximumAPIFirewallNetworks of them; what the
// platform makes of an entry (private ranges) is left to the platform. A flag that was passed and holds no network (an
// empty shell variable) is refused, so a run that meant to list networks
// does not pass for one that allows none.
func parseAPIFirewallNetworksFlag(cmd *cobra.Command, flagName string) ([]string, error) {
	entries, _ := cmd.Flags().GetStringSlice(flagName)
	networks := []string{}
	for _, entry := range entries {
		network := strings.TrimSpace(entry)
		if network == "" {
			continue
		}
		if _, isNetwork := apiFirewallPrefix(network); !isNetwork {
			return nil, withExitCode(exitUsage, fmt.Errorf(
				"invalid --%s %q: must be an IPv4 or IPv6 address or CIDR, such as 203.0.113.7 or 2001:db8::/48", flagName, network))
		}
		networks = append(networks, network)
	}
	if len(networks) > maximumAPIFirewallNetworks {
		return nil, withExitCode(exitUsage, fmt.Errorf(
			"--%s lists %d networks: an API firewall takes at most %d", flagName, len(networks), maximumAPIFirewallNetworks))
	}
	if cmd.Flags().Changed(flagName) && len(networks) == 0 {
		return nil, withExitCode(exitUsage, fmt.Errorf(
			"--%s names no network: give an IPv4 or IPv6 address or CIDR, or leave the flag out to allow no network of your own", flagName))
	}
	return networks, nil
}

// apiFirewallPrefix reads an address or CIDR as the range it covers.
func apiFirewallPrefix(network string) (netip.Prefix, bool) {
	if strings.Contains(network, "/") {
		prefix, prefixError := netip.ParsePrefix(network)
		if prefixError != nil {
			return netip.Prefix{}, false
		}
		return prefix.Masked(), true
	}
	address, addressError := netip.ParseAddr(network)
	if addressError != nil || address.Zone() != "" {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(address, address.BitLen()), true
}

// apiFirewallKeepsEveryNetwork reports whether each network the firewall
// lets through today lies inside one network of the new list. A current
// network that cannot be read counts as lost, so the caller asks.
func apiFirewallKeepsEveryNetwork(current []string, next []string) bool {
	nextPrefixes := make([]netip.Prefix, 0, len(next))
	for _, network := range next {
		if prefix, isNetwork := apiFirewallPrefix(network); isNetwork {
			nextPrefixes = append(nextPrefixes, prefix)
		}
	}
	for _, network := range current {
		currentPrefix, isNetwork := apiFirewallPrefix(network)
		if !isNetwork {
			return false
		}
		isKept := slices.ContainsFunc(nextPrefixes, func(candidate netip.Prefix) bool {
			return candidate.Bits() <= currentPrefix.Bits() && candidate.Contains(currentPrefix.Addr())
		})
		if !isKept {
			return false
		}
	}
	return true
}

// currentManagedAPIFirewall reads the firewall the cluster has now, to tell
// a change that shuts addresses out from one that only lets more in. nil
// when the platform reports none or the read fails: the change is then
// asked about, and the write reports whatever is wrong with the cluster.
func currentManagedAPIFirewall(provider client.ManagedK8sProvider, clusterID string) *client.ManagedAPIFirewall {
	status, statusError := apiClient.GetManagedClusterStatus(provider, clusterID)
	if statusError != nil || status == nil {
		return nil
	}
	return status.APIFirewall
}

// managedAPIFirewallQuestion is the question asked before the firewall is
// turned on or its list replaced, or "" when the new list keeps every
// network the firewall already lets through, which shuts nobody out.
func managedAPIFirewallQuestion(target string, current *client.ManagedAPIFirewall, networks []string) string {
	lead := "Apply the API firewall to"
	switch {
	case current != nil && current.Enabled && apiFirewallKeepsEveryNetwork(current.AllowedNetworks, networks):
		return ""
	case current != nil && current.Enabled:
		lead = "Narrow the API firewall of"
	case current != nil:
		lead = "Turn on the API firewall of"
	}
	return fmt.Sprintf(
		"%s managed cluster %s? Only %s will reach its Kubernetes API endpoint. "+
			"A kubeconfig used from any other address stops connecting within seconds. [y/N]: ",
		lead, target, apiFirewallAllowedSources(networks))
}

// apiFirewallAllowedSources lists who reaches the API with the firewall on.
func apiFirewallAllowedSources(networks []string) string {
	if len(networks) == 0 {
		return apiFirewallAlwaysAllowed
	}
	return strings.Join(networks, ", ") + ", " + apiFirewallAlwaysAllowed
}

// managedAPIFirewallSummary words a firewall setting on one line, for the
// status output and the answers of 'api-firewall get' and 'set'.
func managedAPIFirewallSummary(firewall client.ManagedAPIFirewall) string {
	if !firewall.Enabled {
		return "off (the Kubernetes API endpoint accepts connections from every address)"
	}
	if len(firewall.AllowedNetworks) == 0 {
		return "on (no network of your own: only " + apiFirewallAlwaysAllowed + " reach the Kubernetes API)"
	}
	return "on (allowed: " + apiFirewallAllowedSources(firewall.AllowedNetworks) + ")"
}

func init() {
	managedAPIFirewallGetCmd.Flags().String("provider", string(client.ManagedK8sProviderAnkraCloudK8s), managedAPIFirewallProviderFlagHelp)

	managedAPIFirewallSetCmd.Flags().String("provider", string(client.ManagedK8sProviderAnkraCloudK8s), managedAPIFirewallProviderFlagHelp)
	managedAPIFirewallSetCmd.Flags().Bool("enabled", false, "Turn the API firewall on (--enabled=true) or off (--enabled=false)")
	managedAPIFirewallSetCmd.Flags().StringSlice("allowed-network", nil, "IPv4 or IPv6 address or CIDR allowed to reach the Kubernetes API (repeatable, or comma-separated; replaces the whole list)")
	managedAPIFirewallSetCmd.Flags().BoolP("yes", "y", false, "Skip confirmation prompt")
	_ = managedAPIFirewallSetCmd.MarkFlagRequired("enabled")

	managedAPIFirewallCmd.AddCommand(managedAPIFirewallGetCmd, managedAPIFirewallSetCmd)
	managedCmd.AddCommand(managedAPIFirewallCmd)
	registerStructuredOutputFlags(managedAPIFirewallGetCmd, managedAPIFirewallSetCmd)
}
