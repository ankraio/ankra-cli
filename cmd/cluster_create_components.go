package cmd

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// The CNI and k3s component flags of the self-managed creates, worded and
// read once. --cni-features is taken where the create request carries
// cni_features (Hetzner, OVHcloud, UpCloud, DigitalOcean, Scaleway, AWS and
// Ankra Cloud); --k3s-disabled-components on all nine creates.

// cniFeatureNames are the members of the cni_features object, in the
// spelling the --cni-features flag takes.
var cniFeatureNames = []string{"kube_proxy_replacement", "hubble", "wireguard_encryption", "ebpf_dataplane"}

// k3sDisableComponents are the packaged components k3s can be started
// without, the only entries the platform accepts in k3s_disabled_components.
var k3sDisableComponents = []string{"coredns", "servicelb", "traefik", "local-storage", "metrics-server", "runtimes"}

// createCNIFlagUsage is the help of --cni on the creates whose server default
// follows the distribution.
const createCNIFlagUsage = "CNI plugin: flannel, calico or cilium (server default: cilium on kubeadm, which supports only Cilium, " +
	"and flannel on k3s; immutable after create)"

// registerCNIFeaturesFlag adds --cni-features to a create and its preflight
// twin.
func registerCNIFeaturesFlag(commands ...*cobra.Command) {
	for _, command := range commands {
		command.Flags().StringSlice("cni-features", nil, "CNI features to switch on, comma-separated: "+
			strings.Join(cniFeatureNames, ", ")+" (default: all off)")
	}
}

// registerK3sDisabledComponentsFlag adds --k3s-disabled-components to a create
// and its preflight twin.
func registerK3sDisabledComponentsFlag(commands ...*cobra.Command) {
	for _, command := range commands {
		command.Flags().StringSlice("k3s-disabled-components", nil, "k3s packaged components to disable, comma-separated: "+
			strings.Join(k3sDisableComponents, ", ")+" (e.g. traefik,servicelb; --distribution k3s only)")
	}
}

// cniFeaturesFromFlags turns the comma-separated --cni-features list into the
// cni_features object the API decodes: four booleans, each true when named.
// An empty list sends nothing so every feature stays at the server default
// (off); a name outside the set is refused here (exit 2) rather than being
// dropped on the way to the server.
func cniFeaturesFromFlags(cmd *cobra.Command) (*client.CNIFeatures, error) {
	names, _ := cmd.Flags().GetStringSlice("cni-features")
	if len(names) == 0 {
		return nil, nil
	}
	var features client.CNIFeatures
	for _, name := range names {
		switch strings.TrimSpace(name) {
		case "kube_proxy_replacement":
			features.KubeProxyReplacement = true
		case "hubble":
			features.Hubble = true
		case "wireguard_encryption":
			features.WireguardEncryption = true
		case "ebpf_dataplane":
			features.EbpfDataplane = true
		case "":
		default:
			return nil, withExitCode(exitUsage, fmt.Errorf("unknown --cni-features value %q: want one or more of %s",
				name, strings.Join(cniFeatureNames, ", ")))
		}
	}
	return &features, nil
}

// k3sDisabledComponentsFromFlags reads --k3s-disabled-components for a create
// of the given distribution (empty is the kubeadm default). The platform
// refuses the list on kubeadm, which has no such switch, an entry k3s cannot
// disable, and an entry named twice; each is refused here first (exit 2).
func k3sDisabledComponentsFromFlags(cmd *cobra.Command, distribution string) ([]string, error) {
	requested, _ := cmd.Flags().GetStringSlice("k3s-disabled-components")
	components := []string{}
	for _, component := range requested {
		component = strings.TrimSpace(component)
		if component == "" {
			continue
		}
		if !slices.Contains(k3sDisableComponents, component) {
			return nil, withExitCode(exitUsage, fmt.Errorf("unknown --k3s-disabled-components value %q: want one or more of %s",
				component, strings.Join(k3sDisableComponents, ", ")))
		}
		if slices.Contains(components, component) {
			return nil, withExitCode(exitUsage, fmt.Errorf("--k3s-disabled-components names %q twice", component))
		}
		components = append(components, component)
	}
	if len(components) == 0 {
		return nil, nil
	}
	if !isK3sDistribution(distribution) {
		return nil, withExitCode(exitUsage, errors.New(
			"--k3s-disabled-components needs --distribution k3s: they are switches of the k3s server, and a kubeadm cluster has none"))
	}
	return components, nil
}
