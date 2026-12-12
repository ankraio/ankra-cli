package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// proxmoxEnsureInfrastructureTimeout bounds `ensure-infrastructure`: the
// setup can download and convert a cloud image on a node without a
// template, which takes minutes.
const proxmoxEnsureInfrastructureTimeout = 20 * time.Minute

var proxmoxCredLoadBalancerCmd = &cobra.Command{
	Use:     "load-balancer",
	Aliases: []string{"lb"},
	Short:   "Manage the estate ingress load balancer of a Proxmox VE credential",
	Long: `Commands to read, set or clear the estate ingress load balancer a Proxmox VE
credential carries: the nodes that run HAProxy for the clusters it builds and
the public IPv4 pool their ingress addresses come from. Ankra's reconciler
applies a change on its next pass.`,
}

var proxmoxCredLoadBalancerGetCmd = &cobra.Command{
	Use:   "get <credential>",
	Short: "Show the estate ingress load balancer of a Proxmox VE credential",
	Long: `Show the estate ingress load balancer settings of a Proxmox VE credential,
the reconciler's last pass, and the address each cluster holds. Name the
credential by id or name.

-o json or -o yaml prints the platform's answer; that output can be edited and
given back to 'set --file', which ignores the read-only configured, status and
allocations members.

Examples:
  ankra credentials proxmox load-balancer get my-lab
  ankra credentials proxmox load-balancer get my-lab -o yaml > lb.yaml`,
	Args: cobra.ExactArgs(1),
	RunE: func(command *cobra.Command, args []string) error {
		credentialID, resolveError := resolveProviderCredentialID("proxmox", args[0])
		if resolveError != nil {
			return resolveError
		}
		state, readError := apiClient.GetProxmoxCredentialLoadBalancer(credentialID)
		if readError != nil {
			return providerQuotaError("reading the Proxmox VE load balancer settings", readError)
		}
		if state == nil {
			return errors.New("reading the Proxmox VE load balancer settings: the platform answered no settings document")
		}
		if handled, renderError := renderStructured(command, state); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}
		printProxmoxLoadBalancerState(command.OutOrStdout(), credentialID, state)
		return nil
	},
}

var proxmoxCredLoadBalancerSetCmd = &cobra.Command{
	Use:   "set <credential> --file <path>",
	Short: "Set the estate ingress load balancer of a Proxmox VE credential",
	Long: `Store the estate ingress load balancer settings of a Proxmox VE credential,
read from a YAML or JSON file (- reads stdin). Name the credential by id or
name. The file holds:

  enabled: true
  hosts:
    - node: pve1
      public_ip: 203.0.113.10
  ip_pool:
    - ip: 203.0.113.20
      attach: host        # on a load balancer host: name its node
      node: pve1
    - ip: 203.0.113.21
      prefix: 32          # optional, 32 when left out
      attach: bastion     # on the cluster's bastion: name the gateway
      gateway: 203.0.113.1
      virtual_mac: 00:50:56:00:00:01   # optional, the provider's virtual MAC

The output of 'get -o yaml' or 'get -o json' for a configured credential is
accepted as it is; an unconfigured credential's has no settings to give back.
The file replaces the stored settings as a whole. The platform refuses settings it
cannot use (exit 1, with its reason), and refuses to disable them or remove a
pool address while a cluster still holds one.

Examples:
  ankra credentials proxmox load-balancer set my-lab --file lb.yaml`,
	Args: cobra.ExactArgs(1),
	RunE: func(command *cobra.Command, args []string) error {
		path, _ := command.Flags().GetString("file")
		settings, readError := readProxmoxLoadBalancerFile(command, path)
		if readError != nil {
			return readError
		}
		credentialID, resolveError := resolveProviderCredentialID("proxmox", args[0])
		if resolveError != nil {
			return resolveError
		}
		if updateError := apiClient.UpdateProxmoxCredentialLoadBalancer(credentialID, settings); updateError != nil {
			return providerQuotaError("storing the Proxmox VE load balancer settings", updateError)
		}
		_, _ = fmt.Fprintf(command.OutOrStdout(),
			"Load balancer settings stored on credential %s: %d host(s), %d pool address(es), %s. "+
				"Ankra applies them on its next pass; 'ankra credentials proxmox load-balancer get %s' shows its progress.\n",
			credentialID, len(settings.Hosts), len(settings.IPPool), proxmoxLoadBalancerEnabledWord(settings.Enabled), args[0])
		return nil
	},
}

var proxmoxCredLoadBalancerClearCmd = &cobra.Command{
	Use:   "clear <credential>",
	Short: "Remove the estate ingress load balancer settings from a Proxmox VE credential",
	Long: `Remove the estate ingress load balancer settings from a Proxmox VE credential.
Name the credential by id or name. The platform refuses while a cluster still
holds an address from the pool. Asks first; --yes skips the question, and a
run with no terminal needs it.`,
	Args: cobra.ExactArgs(1),
	RunE: func(command *cobra.Command, args []string) error {
		credentialID, resolveError := resolveProviderCredentialID("proxmox", args[0])
		if resolveError != nil {
			return resolveError
		}
		if confirmError := confirmProxmoxLoadBalancerClear(command, args[0]); confirmError != nil {
			return confirmError
		}
		if updateError := apiClient.UpdateProxmoxCredentialLoadBalancer(credentialID, nil); updateError != nil {
			return providerQuotaError("clearing the Proxmox VE load balancer settings", updateError)
		}
		_, _ = fmt.Fprintf(command.OutOrStdout(), "Load balancer settings cleared from credential %s.\n", credentialID)
		return nil
	},
}

var proxmoxCredEnsureInfrastructureCmd = &cobra.Command{
	Use:   "ensure-infrastructure <credential>",
	Short: "Re-run the Proxmox VE setup a credential create runs",
	Long: `Re-run the storage, network and template setup a Proxmox VE credential create
runs once, for example after the API token's privileges were fixed. Name the
credential by id or name. It waits for the setup, which can take several
minutes on a node without a template. One setup runs at a time per
organisation and Proxmox VE target; a second is refused.`,
	Args: cobra.ExactArgs(1),
	RunE: func(command *cobra.Command, args []string) error {
		credentialID, resolveError := resolveProviderCredentialID("proxmox", args[0])
		if resolveError != nil {
			return resolveError
		}
		_, _ = fmt.Fprintf(command.ErrOrStderr(), "Running the Proxmox VE setup for credential %s; this can take several minutes...\n", credentialID)
		ctx, cancel := context.WithTimeout(command.Context(), proxmoxEnsureInfrastructureTimeout)
		defer cancel()
		if setupError := apiClient.EnsureProxmoxCredentialInfrastructure(ctx, credentialID); setupError != nil {
			if errors.Is(setupError, context.DeadlineExceeded) {
				return withExitCode(exitWaitTimeout, fmt.Errorf(
					"the Proxmox VE setup did not answer within %s; it may still be running, so wait before re-running it",
					proxmoxEnsureInfrastructureTimeout))
			}
			return providerQuotaError("running the Proxmox VE setup", setupError)
		}
		_, _ = fmt.Fprintf(command.OutOrStdout(), "Proxmox VE setup finished for credential %s.\n", credentialID)
		return nil
	},
}

// proxmoxLoadBalancerReadOnlyMembers are the members of the get answer a set
// ignores, so 'get -o yaml' can be edited and given back to 'set --file'.
var proxmoxLoadBalancerReadOnlyMembers = []string{"configured", "status", "allocations"}

// readProxmoxLoadBalancerFile reads the settings 'set --file' stores. The
// document is YAML or JSON; a member the settings do not have is refused
// (exit 2) rather than dropped, so a misspelt key is not silently lost.
func readProxmoxLoadBalancerFile(command *cobra.Command, path string) (*client.ProxmoxLoadBalancer, error) {
	if strings.TrimSpace(path) == "" {
		return nil, withExitCode(exitUsage, errors.New("--file is required: a YAML or JSON file with the settings (- reads stdin)"))
	}
	content, readError := readDocumentFile(command, path)
	if readError != nil {
		return nil, readError
	}
	var document map[string]any
	if decodeError := yaml.Unmarshal(content, &document); decodeError != nil {
		return nil, withExitCode(exitUsage, fmt.Errorf("%s is not YAML or JSON: %w", path, decodeError))
	}
	if document == nil {
		return nil, withExitCode(exitUsage, fmt.Errorf("%s holds no settings", path))
	}
	for _, member := range proxmoxLoadBalancerReadOnlyMembers {
		delete(document, member)
	}
	// An unconfigured credential's get answer is only read-only members, so
	// it names nothing to store: say that rather than ask for enabled.
	if len(document) == 0 {
		return nil, withExitCode(exitUsage, fmt.Errorf(
			"%s holds no settings (the get output of a credential with no load balancer has none to give back): "+
				"write enabled, hosts and ip_pool, as in the example in --help; nothing was changed", path))
	}
	// enabled decodes to false when it is left out, so a file written from
	// scratch without it would switch the load balancer off unasked.
	if _, saysEnabled := document["enabled"]; !saysEnabled {
		return nil, withExitCode(exitUsage, fmt.Errorf(
			"%s does not say whether the load balancer is on: add enabled: true or enabled: false; nothing was changed", path))
	}
	encoded, encodeError := json.Marshal(document)
	if encodeError != nil {
		return nil, withExitCode(exitUsage, fmt.Errorf("%s cannot be read as settings: %w", path, encodeError))
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	var settings client.ProxmoxLoadBalancer
	if decodeError := decoder.Decode(&settings); decodeError != nil {
		return nil, withExitCode(exitUsage, fmt.Errorf("%s is not load balancer settings: %w", path, decodeError))
	}
	return &settings, nil
}

// confirmProxmoxLoadBalancerClear asks before the settings go. Everything goes
// to stderr.
func confirmProxmoxLoadBalancerClear(command *cobra.Command, credential string) error {
	if yes, _ := command.Flags().GetBool("yes"); yes {
		return nil
	}
	if !promptIsInteractive(command.InOrStdin()) {
		return withExitCode(exitUsage, fmt.Errorf(
			"clearing the load balancer settings of credential '%s' needs confirmation, but there is no terminal "+
				"to ask on; nothing was changed. Re-run with --yes to confirm", credential))
	}
	errOut := command.ErrOrStderr()
	_, _ = fmt.Fprintf(errOut, "Clusters built with credential '%s' will no longer be given ingress addresses from its pool.\n", credential)
	if promptError := confirmPrompt(command.InOrStdin(), errOut, "Clear the load balancer settings? [y/N]: ", false); promptError != nil {
		if errors.Is(promptError, errCancelled) {
			return promptError
		}
		return fmt.Errorf("reading the confirmation: %w", promptError)
	}
	return nil
}

// printProxmoxLoadBalancerState renders the get answer: the settings, the
// reconciler's last pass and the address each cluster holds.
func printProxmoxLoadBalancerState(out io.Writer, credentialID string, state *client.ProxmoxLoadBalancerState) {
	_, _ = fmt.Fprintf(out, "Credential: %s\n", credentialID)
	if !state.Configured {
		_, _ = fmt.Fprintln(out, "Load balancer: not configured. Set it with 'ankra credentials proxmox load-balancer set'.")
	} else {
		isEnabled := state.Enabled != nil && *state.Enabled
		_, _ = fmt.Fprintf(out, "Load balancer: %s\n", proxmoxLoadBalancerEnabledWord(isEnabled))
		hostsTable := table.NewWriter()
		hostsTable.SetOutputMirror(out)
		hostsTable.SetStyle(table.StyleRounded)
		hostsTable.SetTitle("Hosts")
		hostsTable.AppendHeader(table.Row{"Node", "Public IP"})
		for _, host := range state.Hosts {
			hostsTable.AppendRow(table.Row{host.Node, host.PublicIP})
		}
		hostsTable.Render()
		poolTable := table.NewWriter()
		poolTable.SetOutputMirror(out)
		poolTable.SetStyle(table.StyleRounded)
		poolTable.SetTitle("IP pool")
		poolTable.AppendHeader(table.Row{"Address", "Attach", "Node", "Gateway", "Virtual MAC"})
		for _, entry := range state.IPPool {
			prefix := entry.Prefix
			if prefix == 0 {
				prefix = 32
			}
			poolTable.AppendRow(table.Row{entry.IP + "/" + strconv.Itoa(prefix), entry.Attach,
				orDash(entry.Node), orDash(entry.Gateway), orDash(entry.VirtualMAC)})
		}
		poolTable.Render()
	}
	if updatedAt, hasPass := state.Status["updated_at"].(string); hasPass && updatedAt != "" {
		lastError, _ := state.Status["last_error"].(string)
		_, _ = fmt.Fprintf(out, "Last reconciler pass: %s, %s\n", updatedAt, valueOrText(lastError, "no error"))
	} else {
		_, _ = fmt.Fprintln(out, "Last reconciler pass: none yet")
	}
	if len(state.Allocations) == 0 {
		_, _ = fmt.Fprintln(out, "No cluster holds an address.")
		return
	}
	allocationsTable := table.NewWriter()
	allocationsTable.SetOutputMirror(out)
	allocationsTable.SetStyle(table.StyleRounded)
	allocationsTable.SetTitle("Cluster addresses")
	allocationsTable.AppendHeader(table.Row{"Cluster", "Address", "Attach", "State", "Last error"})
	for _, allocation := range state.Allocations {
		allocationsTable.AppendRow(table.Row{allocation.ClusterName, valueOrDash(allocation.PoolIP),
			valueOrDash(allocation.AttachMode), allocation.State, valueOrDash(allocation.LastError)})
	}
	allocationsTable.Render()
}

// proxmoxLoadBalancerEnabledWord is "enabled" or "disabled".
func proxmoxLoadBalancerEnabledWord(isEnabled bool) string {
	if isEnabled {
		return "enabled"
	}
	return "disabled"
}

// valueOrText is value, or fallback when it is empty.
func valueOrText(value string, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func init() {
	registerStructuredOutputFlags(proxmoxCredLoadBalancerGetCmd)
	proxmoxCredLoadBalancerSetCmd.Flags().StringP("file", "f", "", "YAML or JSON file with the load balancer settings (- reads stdin)")
	proxmoxCredLoadBalancerClearCmd.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")

	proxmoxCredLoadBalancerCmd.AddCommand(proxmoxCredLoadBalancerGetCmd)
	proxmoxCredLoadBalancerCmd.AddCommand(proxmoxCredLoadBalancerSetCmd)
	proxmoxCredLoadBalancerCmd.AddCommand(proxmoxCredLoadBalancerClearCmd)
	proxmoxCredCmd.AddCommand(proxmoxCredLoadBalancerCmd)
	proxmoxCredCmd.AddCommand(proxmoxCredEnsureInfrastructureCmd)
}
