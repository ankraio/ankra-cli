package cmd

import (
	"fmt"
	"io"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// A forced deprovision of a Proxmox VE cluster finishes even when the host or
// jumphost cannot be reached, so the VMs on that host are never deleted, and
// the cluster record they belonged to is gone once the teardown ends. Before
// ankra-ujbj6s.24 nothing in Ankra named them afterwards: the deprovision
// answered only success, the cluster id and the operation. The platform now
// records each VM it gave up on (its VMID, its node and why), and this
// command reads that record back, by cluster id, after the cluster is gone.

var proxmoxLeftBehindVMsCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "left-behind-vms <cluster_id|name>",
	Short: "List the VMs a forced deprovision of a Proxmox VE cluster could not delete",
	Long: `List the Proxmox VE VMs that 'ankra cluster deprovision --force' left on
their host because Ankra could not reach it: the VMID, the node it was on, and
why it was not deleted. Those VMs may still be running on the host, outside
Ankra, until someone deletes them there.

The list stays readable after the deprovision removed the cluster, so name a
deprovisioned cluster by its id (the one the deprovision printed): its name no
longer resolves. A cluster nothing was left behind for lists no VMs.

Exit codes: 0 listed (also when the list is empty), 3 no Proxmox VE cluster
with that id in this organisation.`,
	Example: `  ankra cluster proxmox left-behind-vms 0b7c4d24-5f6a-4b8c-9d0e-1f2a3b4c5d6e
  ankra cluster proxmox left-behind-vms 0b7c4d24-5f6a-4b8c-9d0e-1f2a3b4c5d6e -o json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		result, listError := apiClient.ListProxmoxLeftBehindVMs(clusterID)
		if listError != nil {
			return fmt.Errorf("listing the VMs left behind: %w", listError)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
			return renderError
		}
		printProxmoxLeftBehindVMs(cmd.OutOrStdout(), result)
		return nil
	},
})

// printProxmoxLeftBehindVMs prints the VMs a forced deprovision left behind,
// the platform's clean-up hint under them, and says so when the list is not
// the whole of it.
func printProxmoxLeftBehindVMs(out io.Writer, result *client.ProxmoxLeftBehindVMs) {
	if len(result.VMs) == 0 {
		_, _ = fmt.Fprintf(out, "No VMs were left behind by a forced deprovision of cluster %s.\n", result.ClusterID)
		return
	}
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"VMID", "Node", "Recorded", "Reason"})
	for _, vm := range result.VMs {
		recorded := "-"
		if !vm.RecordedAt.IsZero() {
			recorded = vm.RecordedAt.UTC().Format("2006-01-02 15:04 MST")
		}
		writer.AppendRow(table.Row{vm.ProxmoxVMID, orDash(vm.Node), recorded, orDash(vm.Reason)})
	}
	writer.Render()
	if result.Truncated {
		_, _ = fmt.Fprintf(out, "More VMs were left behind than one answer lists; these are the %d most recent.\n",
			len(result.VMs))
	}
	if result.CleanupHint != "" {
		_, _ = fmt.Fprintln(out, result.CleanupHint)
	}
}

// proxmoxForcedDeprovisionHint is what a forced Proxmox VE deprovision prints
// beside its answer: the teardown runs after the command returns, so the VMs
// it leaves behind are known only later, and only through left-behind-vms.
func proxmoxForcedDeprovisionHint(clusterID string) string {
	return "With --force, VMs on a Proxmox VE host Ankra cannot reach are left running there. " +
		"Once the teardown has finished, list them with: ankra cluster proxmox left-behind-vms " + clusterID
}

func init() {
	registerStructuredOutputFlags(proxmoxLeftBehindVMsCmd)
	proxmoxCmd.AddCommand(proxmoxLeftBehindVMsCmd)
}
