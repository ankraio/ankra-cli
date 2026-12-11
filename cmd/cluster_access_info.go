package cmd

import (
	"fmt"
	"io"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// providerLoginAccount is the account the platform itself logs in as on a
// provider's bastion and nodes, and the one the cluster's SSH keys (the ones
// 'ankra cluster ssh-keys' manages) are authorised for. The access-info route
// names the accounts only for Scaleway, AWS and Ankra Cloud; for the other
// kinds this table supplies them, from the platform's per-provider SSH
// profiles: OVH images log in as ubuntu, the others as root.
var providerLoginAccount = map[string]string{
	string(cloudClusterKindHetzner):      "root",
	string(cloudClusterKindOvh):          "ubuntu",
	string(cloudClusterKindUpcloud):      "root",
	string(cloudClusterKindDigitalocean): "root",
	string(cloudClusterKindScaleway):     "root",
	string(cloudClusterKindAnkraCloud):   "root",
	string(cloudClusterKindAws):          "ubuntu",
	string(cloudClusterKindProxmox):      "root",
	string(cloudClusterKindMorpheus):     "root",
}

// resolveCloudClusterKind looks the cluster up and confirms it is a kind
// Ankra builds. Any other kind is a usage error (exit 2) naming it; typed is
// the cluster as the user named it and capability what the command does.
func resolveCloudClusterKind(typed, clusterID, capability string) (string, error) {
	cluster, lookupError := apiClient.GetClusterByID(clusterID)
	if lookupError != nil {
		return "", fmt.Errorf("looking up cluster %q: %w", clusterID, lookupError)
	}
	if !isCloudClusterKind(cloudClusterKind(cluster.Kind)) {
		return "", unsupportedClusterKindError(typed, cluster.Kind, capability)
	}
	return cluster.Kind, nil
}

// withAccessDefaults fills what the platform left out with the provider's
// login account and the standard SSH port, so the human answer and -o json
// both name the account to use. The bastion host is its public IP when the
// platform names no separate host.
// scalewayGatewayPort and scalewayGatewayAccount are what a Scaleway public
// gateway's SSH bastion answers on and logs in as. The platform fills both
// in itself with these same values when the gateway's record lacks them, so
// they apply here only to an answer that somehow carries neither: the
// gateway is not a node, and the node account would be wrong for it.
const (
	scalewayGatewayPort    = 61000
	scalewayGatewayAccount = "bastion"
)

func withAccessDefaults(kind string, info *client.ProviderClusterAccessInfo) *client.ProviderClusterAccessInfo {
	filled := *info
	gateway := kind == string(cloudClusterKindScaleway)
	if filled.BastionHost == nil || *filled.BastionHost == "" {
		filled.BastionHost = filled.BastionIP
	}
	if filled.BastionPort == 0 {
		filled.BastionPort = 22
		if gateway {
			filled.BastionPort = scalewayGatewayPort
		}
	}
	if filled.BastionUser == "" {
		filled.BastionUser = providerLoginAccount[kind]
		if gateway {
			filled.BastionUser = scalewayGatewayAccount
		}
	}
	if filled.TargetUser == "" {
		filled.TargetUser = providerLoginAccount[kind]
	}
	return &filled
}

var clusterAccessInfoCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "access-info <cluster_id|name>",
	Short: "Show how to reach a cloud cluster's nodes over SSH through its bastion",
	Long: `Show the bastion (or gateway) address, the control plane's private
addresses and the accounts to log in as, with ready-to-run commands for an
SSH jump to a control plane node and a port-forward of the Kubernetes API.

The cloud provider (Hetzner, OVH, UpCloud, DigitalOcean, Scaleway, Ankra Cloud, AWS, Proxmox VE, or
HPE Morpheus) is detected automatically from the cluster. The commands work
with a key the cluster authorises: add yours with
'ankra cluster ssh-keys set <cluster> --ssh-key-credential-ids <id>'.

Examples:
  ankra cluster access-info prod
  ankra cluster access-info prod -o json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		kind, kindError := resolveCloudClusterKind(args[0], clusterID, "SSH access info")
		if kindError != nil {
			return kindError
		}
		result, fetchError := apiClient.GetProviderClusterAccessInfo(kind, clusterID)
		if fetchError != nil {
			return fmt.Errorf("fetching access info: %w", fetchError)
		}
		info := withAccessDefaults(kind, result)
		if handled, renderError := renderStructured(cmd, info); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}
		printClusterAccessInfo(cmd.OutOrStdout(), kind, info)
		return nil
	},
})

// printClusterAccessInfo renders the access details and, once both the
// bastion and a control plane node have an address, the two commands.
func printClusterAccessInfo(out io.Writer, kind string, info *client.ProviderClusterAccessInfo) {
	dash := func(value *string) string {
		if value == nil || *value == "" {
			return "-"
		}
		return *value
	}
	if info.ClusterName != nil && *info.ClusterName != "" {
		_, _ = fmt.Fprintf(out, "Cluster:            %s (%s)\n", *info.ClusterName, kind)
	}
	_, _ = fmt.Fprintf(out, "Bastion IP:         %s\n", dash(info.BastionIP))
	bastionHost := dash(info.BastionHost)
	if bastionHost != "-" {
		_, _ = fmt.Fprintf(out, "Bastion SSH:        %s@%s:%d\n", info.BastionUser, bastionHost, info.BastionPort)
	}
	if len(info.ControlPlaneIPs) > 0 {
		_, _ = fmt.Fprintf(out, "Control plane IPs:  %s\n", strings.Join(info.ControlPlaneIPs, ", "))
	} else {
		_, _ = fmt.Fprintln(out, "Control plane IPs:  -")
	}
	_, _ = fmt.Fprintf(out, "Node user:          %s\n", info.TargetUser)

	controlPlaneIP := dash(info.ControlPlaneIP)
	firstListed := false
	if controlPlaneIP == "-" && len(info.ControlPlaneIPs) > 0 && info.ControlPlaneIPs[0] != "" {
		controlPlaneIP = info.ControlPlaneIPs[0]
		firstListed = true
	}
	if bastionHost == "-" || controlPlaneIP == "-" {
		_, _ = fmt.Fprintln(out, "\nThe bastion or the control plane has no address yet, so there is no SSH command to show. Try again once the cluster is running.")
		return
	}
	if firstListed {
		_, _ = fmt.Fprintf(out, "\nThe platform named no single control plane node, so the commands use the first listed one (%s); use another listed address if it does not answer.\n", controlPlaneIP)
	}
	jumpPort := ""
	portFlag := ""
	if info.BastionPort != 22 {
		jumpPort = fmt.Sprintf(":%d", info.BastionPort)
		portFlag = fmt.Sprintf("-p %d ", info.BastionPort)
	}
	_, _ = fmt.Fprintln(out, "\nSSH to a control plane node through the bastion:")
	_, _ = fmt.Fprintf(out, "  ssh -J %s@%s%s %s@%s\n", info.BastionUser, bastionHost, jumpPort, info.TargetUser, controlPlaneIP)
	_, _ = fmt.Fprintln(out, "Port-forward the Kubernetes API to localhost:6443:")
	_, _ = fmt.Fprintf(out, "  ssh %s-N -L 6443:%s:6443 %s@%s\n", portFlag, controlPlaneIP, info.BastionUser, bastionHost)
}

func init() {
	registerStructuredOutputFlags(clusterAccessInfoCmd)
	clusterCmd.AddCommand(clusterAccessInfoCmd)
}
