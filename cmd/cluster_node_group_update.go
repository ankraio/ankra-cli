package cmd

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// nodeGroupUpdateFlags are the settings `node-group update` changes, in the
// order the help lists them.
var nodeGroupUpdateFlags = []string{"cpu-pool", "disk-gib", "disk-tier"}

var clusterNodeGroupUpdateCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "update <cluster_id|name> <group_name>",
	Short: "Change the CPU pool and root disk of a node group's new servers (Ankra Cloud)",
	Long: `Change the CPU pool, root disk size or root disk tier every server an Ankra
Cloud node group creates from now on is built with: scale-ups, autoscaler
growth and replacements. Before, these could be chosen only when the group
was added, so changing them meant deleting the group and adding it again.

Only the settings you pass change; the others are kept:

  --cpu-pool <pool>   pin new servers to a CPU pool of the group's zone (see
                      'ankra cluster ankracloud cpu-pools --cluster <cluster>');
                      --cpu-pool "" removes the pin
  --disk-gib <n>      root disk size in GiB, 1 to 4096; 0 gives new servers
                      their plan's included disk
  --disk-tier <tier>  local-nvme, standard, maxiops or hdd; --disk-tier ""
                      gives new servers the zone's default tier

The platform checks the pool against the zones of the group's workers and
refuses a pool a zone does not have, naming the pools it does; nothing is
changed then. A group with no live worker has nowhere to store the settings:
set them when adding the group instead.

Existing servers are not changed: each keeps the CPU pool and disk it was
created with until it is replaced, and this command replaces none. To
replace them, scale the group up by their number, then scale it back down
naming them:

  ankra cluster node-group scale <cluster> <group> <count + N>
  ankra cluster node-group scale <cluster> <group> <count> --remove-nodes <old-1>,<old-2>,...

Ankra Cloud clusters only: on any other cluster the command exits 2 before
anything is sent.

Examples:
  ankra cluster node-group update ankra-ci workspaces --cpu-pool amd-f25-2222222222
  ankra cluster node-group update ankra-ci workspaces --disk-gib 200 --disk-tier local-nvme
  ankra cluster node-group update ankra-ci workspaces --cpu-pool "" -o json`,
	Args: nodeGroupArgs(2, 1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		groupName := args[1]
		request, requestError := nodeGroupNewNodeSettingsFromFlags(cmd)
		if requestError != nil {
			return requestError
		}
		kind, kindError := resolveNodeGroupClusterKind(args[0], clusterID)
		if kindError != nil {
			return kindError
		}
		if kind != "ankracloud" {
			return withExitCode(exitUsage, fmt.Errorf(
				"--cpu-pool, --disk-gib and --disk-tier are supported only on Ankra Cloud clusters; cluster %q is %s. "+
					"Nothing was changed", args[0], kind))
		}

		result, updateError := apiClient.UpdateNodeGroupNewNodeSettings(context.Background(), kind, clusterID,
			groupName, request)
		if updateError != nil {
			return fmt.Errorf("updating node group %s: %w", groupName, updateError)
		}
		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}
		printNodeGroupNewNodeSettings(cmd.OutOrStdout(), result)
		return nil
	},
})

// nodeGroupNewNodeSettingsFromFlags reads the settings `node-group update`
// was given: a flag left out is nil, so the platform keeps that setting.
// Nothing given, a size outside 0..4096 or an unknown tier exits 2 before
// anything is looked up or sent.
func nodeGroupNewNodeSettingsFromFlags(cmd *cobra.Command) (client.NodeGroupNewNodeSettingsRequest, error) {
	var request client.NodeGroupNewNodeSettingsRequest
	if !slices.ContainsFunc(nodeGroupUpdateFlags, cmd.Flags().Changed) {
		return request, withExitCode(exitUsage, fmt.Errorf("nothing to change: pass at least one of --%s",
			strings.Join(nodeGroupUpdateFlags, ", --")))
	}
	if cmd.Flags().Changed("cpu-pool") {
		cpuPool, _ := cmd.Flags().GetString("cpu-pool")
		cpuPool = strings.TrimSpace(cpuPool)
		request.CPUPool = &cpuPool
	}
	if cmd.Flags().Changed("disk-gib") {
		diskGibibytes, _ := cmd.Flags().GetInt("disk-gib")
		if diskGibibytes < 0 || diskGibibytes > maxAnkraCloudDiskGibibytes {
			return request, withExitCode(exitUsage, fmt.Errorf(
				"invalid --disk-gib %d: must be between 1 and %d GiB, or 0 for the plan's included disk",
				diskGibibytes, maxAnkraCloudDiskGibibytes))
		}
		request.DiskGibibytes = &diskGibibytes
	}
	if cmd.Flags().Changed("disk-tier") {
		diskTier, _ := cmd.Flags().GetString("disk-tier")
		diskTier = strings.ToLower(strings.TrimSpace(diskTier))
		if diskTier != "" && !slices.Contains(ankraCloudStorageTiers, diskTier) {
			return request, withExitCode(exitUsage, fmt.Errorf(
				"invalid --disk-tier %q: must be one of %s, or \"\" for the zone's default tier",
				diskTier, strings.Join(ankraCloudStorageTiers, ", ")))
		}
		request.DiskTier = &diskTier
	}
	return request, nil
}

// printNodeGroupNewNodeSettings prints what the group's new servers now get
// and the platform's statement that existing servers were not changed.
func printNodeGroupNewNodeSettings(output io.Writer, result *client.NodeGroupNewNodeSettingsResult) {
	cpuPool := result.CPUPool
	if cpuPool == "" {
		cpuPool = "none (the Cloud places each server)"
	}
	disk := "the plan's included disk"
	if result.DiskGibibytes > 0 {
		disk = fmt.Sprintf("%d GiB", result.DiskGibibytes)
	}
	diskTier := result.DiskTier
	if diskTier == "" {
		diskTier = "the zone's default"
	}
	_, _ = fmt.Fprintf(output, "New servers of node group '%s':\n", result.GroupName)
	_, _ = fmt.Fprintf(output, "  CPU pool:  %s\n", cpuPool)
	_, _ = fmt.Fprintf(output, "  Root disk: %s\n", disk)
	_, _ = fmt.Fprintf(output, "  Disk tier: %s\n", diskTier)
	if result.Message != "" {
		_, _ = fmt.Fprintln(output, result.Message)
	}
}

func init() {
	clusterNodeGroupUpdateCmd.Flags().String("cpu-pool", "", "CPU pool of the group's zone the group's new servers are pinned to; \"\" removes the pin. Pick one with 'ankra cluster ankracloud cpu-pools --cluster <cluster>'")
	clusterNodeGroupUpdateCmd.Flags().Int("disk-gib", 0, "Root disk size in GiB of the group's new servers, 1 to 4096; 0 gives them the plan's included disk")
	clusterNodeGroupUpdateCmd.Flags().String("disk-tier", "", "Root disk storage tier of the group's new servers: local-nvme, standard, maxiops or hdd; \"\" gives them the zone's default tier")
	registerStructuredOutputFlags(clusterNodeGroupUpdateCmd)
	clusterNodeGroupCmd.AddCommand(clusterNodeGroupUpdateCmd)
}
