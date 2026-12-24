package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// errNoClusterSelected is returned when a command needs a selected
// cluster but none has been chosen yet.
type errNoClusterSelected struct{}

func (errNoClusterSelected) Error() string {
	return "no cluster specified and none selected; pass --cluster <name|id>, or run `ankra cluster select <name>` first"
}

// clusterCmd is the parent command for cluster operations
var clusterCmd = &cobra.Command{
	Use:   "cluster",
	Short: "Cluster operations",
	Long:  `Commands for managing and operating on clusters.`,
}

var clusterSortFields = []sortField[client.ClusterListItem]{
	{"name", func(a, b client.ClusterListItem) int { return compareFold(a.Name, b.Name) }},
	{"environment", func(a, b client.ClusterListItem) int { return compareFold(a.Environment, b.Environment) }},
	{"kube-version", func(a, b client.ClusterListItem) int { return compareFold(a.KubeVersion, b.KubeVersion) }},
	{"nodes", func(a, b client.ClusterListItem) int { return cmp.Compare(a.Nodes, b.Nodes) }},
	{"control-planes", func(a, b client.ClusterListItem) int { return cmp.Compare(a.ControlPlanes, b.ControlPlanes) }},
	{"state", func(a, b client.ClusterListItem) int { return compareFold(a.State, b.State) }},
	{"kind", func(a, b client.ClusterListItem) int { return compareFold(a.Kind, b.Kind) }},
	{"created", func(a, b client.ClusterListItem) int { return compareTimeStrings(a.CreatedAt, b.CreatedAt) }},
}

var clusterListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all clusters",
	Example: `  # newest clusters first
  ankra cluster list --sort created --order desc

  # alphabetical by name
  ankra cluster list --sort name`,
	RunE: func(cmd *cobra.Command, args []string) error {
		sortClusters, err := resolveSort(cmd, clusterSortFields)
		if err != nil {
			return err
		}
		clusters, err := listAllClusters()
		if err != nil {
			return fmt.Errorf("listing clusters: %w", err)
		}
		if clusters == nil {
			clusters = []client.ClusterListItem{}
		}
		sortClusters(clusters)
		annotateClusterPortalURLs(clusters)
		if rendered, err := renderStructured(cmd, clusters); rendered || err != nil {
			return err
		}
		if len(clusters) == 0 {
			fmt.Println("No clusters found.")
			return nil
		}
		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.SetStyle(table.StyleRounded)
		t.AppendHeader(table.Row{"Name", "Environment", "Kube Version", "Nodes", "Control Planes", "State", "Kind", "Created"})
		t.SetColumnConfigs([]table.ColumnConfig{
			{Number: 1, WidthMin: 20},
			{Number: 2, WidthMin: 10},
			{Number: 3, WidthMin: 10},
			{Number: 4, WidthMin: 5},
			{Number: 5, WidthMin: 10},
			{Number: 6, WidthMin: 10},
			{Number: 7, WidthMin: 10},
			{Number: 8, WidthMin: 15},
		})
		for _, cluster := range clusters {
			t.AppendRow(table.Row{
				cluster.Name,
				cluster.Environment,
				cluster.KubeVersion,
				cluster.Nodes,
				cluster.ControlPlanes,
				clusterStateCell(cluster),
				cluster.Kind,
				formatTimeAgo(cluster.CreatedAt),
			})
		}
		t.Render()
		printStoppedSetupHint(os.Stdout, clusters)
		return nil
	},
}

// listAllClusters paginates through the cluster list until the backend
// reports no more pages. The previous implementation called
// ListClusters(0, 0) which defaults server-side to page=1, page_size=25
// and silently truncates organisations that own more than 25 clusters.
func listAllClusters() ([]client.ClusterListItem, error) {
	const pageSize = 100
	const maxPages = 100
	var clusters []client.ClusterListItem
	for page := 1; page <= maxPages; page++ {
		response, err := apiClient.ListClusters(page, pageSize)
		if err != nil {
			return nil, err
		}
		clusters = append(clusters, response.Result...)
		if response.Pagination.TotalPages <= page || len(response.Result) == 0 {
			break
		}
	}
	return clusters, nil
}

var clusterInfoCmd = &cobra.Command{
	Use:     "info [name|id]",
	Aliases: []string{"get-cluster"},
	Short:   "Show details of a specific cluster",
	Long: `Show details of a specific cluster, named by its name or its id.

If no cluster is given, shows details for the currently selected cluster.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cluster, err := resolveClusterInfoTarget(cmd, args)
		if err != nil {
			return err
		}
		if cluster.PortalURL == "" {
			cluster.PortalURL = portalClusterURL(cluster)
		}
		if rendered, err := renderStructured(cmd, cluster); rendered || err != nil {
			return err
		}
		fmt.Printf("Cluster Details:\n")
		fmt.Printf("  ID: %s\n", cluster.ID)
		fmt.Printf("  Name: %s\n", cluster.Name)
		fmt.Printf("  Environment: %s\n", cluster.Environment)
		fmt.Printf("  Kube Version: %s\n", cluster.KubeVersion)
		fmt.Printf("  State: %s\n", clusterStateText(cluster))
		printStoppedSetup(os.Stdout, cluster)
		fmt.Printf("  Control Planes: %d\n", cluster.ControlPlanes)
		fmt.Printf("  Nodes: %d\n", cluster.Nodes)
		fmt.Printf("  Kind: %s\n", cluster.Kind)
		if cluster.PortalURL != "" {
			fmt.Printf("  Portal: %s\n", cluster.PortalURL)
		}
		if network := cluster.Network; network != nil {
			fmt.Printf("  Network (%s):\n", network.Provider)
			if network.VPCID != "" {
				fmt.Printf("    VPC ID: %s\n", network.VPCID)
			}
			if network.IPRange != "" {
				fmt.Printf("    IP Range: %s\n", network.IPRange)
			}
			if network.NATGatewayID != "" {
				fmt.Printf("    NAT Gateway ID: %s\n", network.NATGatewayID)
			}
			if network.EgressIP != "" {
				fmt.Printf("    Egress IP: %s\n", network.EgressIP)
			}
			if bastion := network.Bastion; bastion != nil {
				fmt.Printf("    Bastion: %s (public %s, private %s)\n",
					bastion.ID, bastion.PublicIP, bastion.PrivateIP)
			}
		}
		return nil
	},
}

// resolveClusterInfoTarget fetches the cluster `cluster info` describes. An
// argument resolves as a name or an id, like --cluster does
// (lookupClusterByNameOrID): the command used to look its argument up by
// name only, so the id every other cluster command accepts answered "no
// cluster found for name" (ankra-mz2awi). A missing cluster keeps that
// lookup's not-found exit code. Refresh a saved selection by its immutable
// ID: a name may have been reused for a different cluster since selection.
func resolveClusterInfoTarget(cmd *cobra.Command, args []string) (client.ClusterListItem, error) {
	if len(args) == 1 {
		return lookupClusterByNameOrID(args[0])
	}
	if override := clusterFlagOverride(cmd); override != "" {
		return lookupClusterByNameOrID(override)
	}
	selected, err := resolveActiveCluster(cmd)
	if err != nil {
		return client.ClusterListItem{}, err
	}
	// Older selection files may contain only a name.
	if selected.ID == "" {
		return lookupClusterByNameOrID(selected.Name)
	}
	cluster, err := apiClient.GetClusterByID(selected.ID)
	if err != nil {
		lookupError := fmt.Errorf("fetching selected cluster %s: %w", selected.ID, err)
		if errors.Is(err, client.ErrClusterNotFound) {
			return client.ClusterListItem{}, withExitCode(exitNotFound, lookupError)
		}
		return client.ClusterListItem{}, lookupError
	}
	return cluster, nil
}

var clusterReconcileCmd = withClusterArgument(clusterSelectionAllowed, &cobra.Command{
	Use:   "reconcile [cluster_name]",
	Short: "Trigger cluster reconciliation",
	Long: `Trigger a reconciliation for a cluster to sync desired state with actual state.

If no cluster name is provided, uses the currently selected cluster.
If a cluster name is provided, reconciles that specific cluster.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := structuredFormatFromFlags(cmd)
		if err != nil {
			return err
		}

		clusterID, clusterName, err := resolveClusterFromArgs(cmd, args)
		if err != nil {
			return err
		}

		if format == outputDefault {
			fmt.Printf("Triggering reconciliation for cluster: %s\n", clusterName)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		result, err := apiClient.TriggerReconcile(ctx, clusterID)
		if err != nil {
			return fmt.Errorf("triggering reconcile: %w", err)
		}

		if format != outputDefault {
			return encodeStructured(cmd.OutOrStdout(), format, result)
		}

		if result.CreatedOperations > 0 {
			fmt.Printf("Reconciliation triggered: %d operation(s) created\n", result.CreatedOperations)
		} else {
			fmt.Println("Reconciliation triggered: no operations created - stored state is already in sync")
		}
		return nil
	},
})

func resolveClusterFromArgs(cmd *cobra.Command, args []string) (string, string, error) {
	if len(args) > 0 {
		clusterName := args[0]
		cluster, err := apiClient.GetCluster(clusterName)
		if err != nil {
			return "", "", fmt.Errorf("finding cluster %s: %w", clusterName, err)
		}
		return cluster.ID, cluster.Name, nil
	}
	selected, err := resolveActiveCluster(cmd)
	if err != nil {
		return "", "", err
	}
	return selected.ID, selected.Name, nil
}

var clusterProvisionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "provision <cluster_name>",
	Short: "Provision a managed cluster (build its infrastructure and redeploy its stacks)",
	Long: `Provision a managed cluster that is not running.

This works for a cluster that was created but never built, and for an imported
cluster that was deprovisioned. It cannot rebuild a deprovisioned cloud cluster
(hetzner, ovh, upcloud, digitalocean, scaleway, ankracloud, aws, proxmox, morpheus): that deprovision
deleted the record, so there is nothing left to provision - create a new
cluster instead.

Provisioning rebuilds the cluster's infrastructure and then redeploys its stack
resources from the cluster's stored stack definition. Verify anything you patched
in place afterwards - see "ankra cluster addons list <addon>" and
"ankra cluster manifests list".

This is not a power-on. To resume a cluster you powered off, use its provider's
start command (for example "ankra cluster hetzner start") or
"ankra cluster power-schedules".

Name the cluster as the argument or with --cluster. Provisioning builds
infrastructure that bills, so it never falls back to the cluster selected with
'ankra cluster select': that selection is shared by every shell and agent
session on the machine.`,
	// The cluster argument may be left out for --cluster, which the run
	// reads itself, by name or id, as it always has; named nowhere, the
	// resolver refuses before the run (clusterMustBeNamed).
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := structuredFormatFromFlags(cmd)
		if err != nil {
			return err
		}

		clusterID, clusterName, err := resolveClusterFromArgs(cmd, args)
		if err != nil {
			return err
		}

		if format == outputDefault {
			fmt.Printf("Provisioning cluster: %s\n", clusterName)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		result, err := apiClient.ProvisionCluster(ctx, clusterID)
		if err != nil {
			return fmt.Errorf("provisioning cluster: %w", err)
		}

		if format != outputDefault {
			return encodeStructured(cmd.OutOrStdout(), format, result)
		}

		fmt.Printf("Cluster provisioning initiated.\n")
		if result.MarkedToStartAt != "" {
			fmt.Printf("  Scheduled at: %s\n", result.MarkedToStartAt)
		}
		// Stack resources are redeployed from the stored stack definition, so an
		// in-place patch is worth re-checking once the cluster is back online.
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(),
			"note: stacks are redeployed from the cluster's stored stack definition; "+
				"verify in-place patches with 'ankra cluster addons list <addon>' once the cluster is online")
		return nil
	},
})

// cloudClusterKind enumerates the cluster kinds that must be deprovisioned
// through provider-specific endpoints. The backend's generic deprovision
// route explicitly rejects these kinds with HTTP 409 (see
// usecase/cluster/imported/deprovision_cluster.py).
type cloudClusterKind string

const (
	cloudClusterKindHetzner      cloudClusterKind = "hetzner"
	cloudClusterKindOvh          cloudClusterKind = "ovh"
	cloudClusterKindUpcloud      cloudClusterKind = "upcloud"
	cloudClusterKindDigitalocean cloudClusterKind = "digitalocean"
	cloudClusterKindScaleway     cloudClusterKind = "scaleway"
	cloudClusterKindAnkraCloud   cloudClusterKind = "ankracloud"
	cloudClusterKindAws          cloudClusterKind = "aws"
	cloudClusterKindProxmox      cloudClusterKind = "proxmox"
	cloudClusterKindMorpheus     cloudClusterKind = "morpheus"
)

// allCloudClusterKinds is the list the cloud-kind decisions in THIS FILE
// derive from. It exists because Scaleway was absent from four separately
// hand-maintained copies of it, so `ankra cluster deprovision` fell through
// to the generic imported lane - which the platform refuses for a cloud
// cluster, so the command failed with a 409 telling the operator to use
// DELETE /api/v1/clusters/scaleway/{id} and they had to fall back to
// `ankra scaleway cluster deprovision` (ankra-e3pa7).
//
// It is NOT the only such list, and the other one still has a hole. This list
// covers the nine SELF-HOSTED kinds, which are exactly the kinds
// DeprovisionImportedCluster refuses (cluster providers/lifecycle.go). The
// nine MANAGED kinds - kapsule, doks, uks, gke, ovh_mks, aks, eks, ankracloud_k8s, transip - are
// refused only by the imported DELETE route, not by deprovision, so they
// still reach the generic lane and get a 200. Adding them here would be
// wrong: they need managed-delete routing this dispatch does not have. See
// ankra-menqa.
//
// Go does not check switch exhaustiveness, so this list cannot make the
// dispatch below a compile error. What it does is give the tests one place
// to enumerate: TestEveryCloudClusterKindHasADeprovisionDispatch walks it and
// fails when a kind reaches the generic lane. Note what that cannot see: a
// kind missing from the list is invisible to a test that iterates the list.
var allCloudClusterKinds = []cloudClusterKind{
	cloudClusterKindHetzner,
	cloudClusterKindOvh,
	cloudClusterKindUpcloud,
	cloudClusterKindDigitalocean,
	cloudClusterKindScaleway,
	cloudClusterKindAnkraCloud,
	cloudClusterKindAws,
	cloudClusterKindProxmox,
	cloudClusterKindMorpheus,
}

// deprovisionForceFlagUsage is --force on the provider deprovision commands
// that had none (Scaleway, Ankra Cloud): what the platform does with force on
// every cloud kind, and what it leaves to the volume consent.
const deprovisionForceFlagUsage = "Force teardown: skip the in-cluster agent's uninstall of the stack resources " +
	"and tolerate infrastructure that can no longer be reached. It never decides the persistent volumes: a cluster " +
	"whose retention_policy is retain keeps them, and a delete cluster's are deleted only with " +
	"--accept-volume-data-loss or a yes at the prompt"

// isCloudClusterKind reports whether deprovisioning this kind goes to the
// provider endpoint, which deletes the cluster record along with its
// resources. The generic imported lane keeps the record, so the two are not
// interchangeable and the difference has to reach the operator.
func isCloudClusterKind(kind cloudClusterKind) bool {
	for _, cloudKind := range allCloudClusterKinds {
		if kind == cloudKind {
			return true
		}
	}
	return false
}

var clusterDeprovisionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "deprovision <cluster_name>",
	Short: "Deprovision a managed cluster (tear it down and release everything it runs on)",
	Long: `Tear down a managed cluster: everything it runs on is released.

Whether the cluster survives as a record depends on its kind, and the two
outcomes are very different:

  - cloud clusters (hetzner, ovh, upcloud, digitalocean, scaleway, ankracloud, aws, proxmox, morpheus)
    go to the provider-specific endpoint, which DELETES the cluster. The
    record does not survive, "ankra cluster provision" cannot bring it back,
    and the cluster id, its stacks and anything referencing them are gone.
    Rebuilding means creating a new cluster;
  - imported clusters keep their record, so "ankra cluster provision" can
    rebuild them from the stored stack definition later.

This is a teardown, not a power-off:

  - all cloud resources are released (servers, networks, SSH keys);
  - every stack resource on the cluster is uninstalled;
  - on hetzner, ovh, upcloud, digitalocean, scaleway, ankracloud, aws and proxmox
    the cluster's persistent volumes (the cloud volumes or, on proxmox, the
    disks its CSI driver provisioned) are deleted with it, and the data on
    them. The command names them first and deletes them only when you accept
    that: answer the prompt on a terminal,
    or pass --accept-volume-data-loss (--yes does not imply it). A cluster
    whose retention_policy is retain (aws, scaleway, ankracloud) keeps its volumes, which
    keep billing in your cloud account.

To power a cluster off and back on while keeping its state, use its provider's
stop and start commands (for example "ankra cluster hetzner stop" and
"ankra cluster hetzner start") or "ankra cluster power-schedules" instead.

Name the cluster as the argument or with --cluster. Deprovision never falls
back to the cluster selected with 'ankra cluster select': that selection is
shared by every shell and agent session on the machine.`,
	// The cluster argument may be left out for --cluster, which the run
	// reads itself, by name or id, as it always has; named nowhere, the
	// resolver refuses before the run (clusterMustBeNamed).
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		force, _ := cmd.Flags().GetBool("force")
		yes, _ := cmd.Flags().GetBool("yes")

		format, err := structuredFormatFromFlags(cmd)
		if err != nil {
			return err
		}

		clusterID, clusterName, clusterKind, err := resolveClusterFromArgsWithKind(cmd, args)
		if err != nil {
			return err
		}
		// The dispatch below picks the endpoint, the volume check and the
		// prompt from the kind, so a kind that was not read, or one the
		// generic lane cannot tear down, never reaches it.
		if refusal := deprovisionKindRefusal(clusterName, clusterID, clusterKind); refusal != nil {
			return refusal
		}

		// Every cloud kind's deprovision endpoint honours force: it skips the
		// in-cluster agent's uninstall and force-deletes every resource. Only
		// the generic imported deprovision takes no force, so that is the one
		// lane told the flag does nothing.
		if force && !isCloudClusterKind(cloudClusterKind(clusterKind)) {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(),
				"warning: --force has no effect on an imported cluster's deprovision")
		}

		// The persistent volumes go with the cluster only when the operator
		// accepts it: named here, asked for or refused before anything else.
		acceptsVolumeDataLoss, volumeError := acknowledgeVolumeDataLoss(cmd, cloudClusterKind(clusterKind),
			clusterID, fmt.Sprintf("%q", clusterName))
		if volumeError != nil {
			return volumeError
		}
		deprovisionOptions := client.DeprovisionOptions{Force: force, AcceptVolumeDataLoss: acceptsVolumeDataLoss}

		// A cloud deprovision deletes the cluster itself, not just what it
		// runs on, and no later "cluster provision" can undo that. Saying so
		// here is the only warning an operator sees before typing y.
		recordWarning := ""
		if isCloudClusterKind(cloudClusterKind(clusterKind)) {
			recordWarning = " The cluster record itself is DELETED - this cannot be provisioned again, only recreated."
		}
		if err := confirmPrompt(
			cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Deprovision cluster %q? This deletes all its cloud resources (servers, networks, SSH keys) "+
				"and uninstalls every stack resource on it - this is a teardown, not a power-off.%s [y/N]: ",
				clusterName, recordWarning),
			yes,
		); err != nil {
			return err
		}

		if format == outputDefault {
			fmt.Printf("Deprovisioning cluster: %s\n", clusterName)
		}

		switch cloudClusterKind(clusterKind) {
		case cloudClusterKindHetzner:
			result, err := apiClient.DeprovisionHetznerCluster(clusterID, deprovisionOptions)
			if err != nil {
				return fmt.Errorf("deprovisioning Hetzner cluster: %w", err)
			}
			if format != outputDefault {
				return encodeStructured(cmd.OutOrStdout(), format, result)
			}
			fmt.Printf("Hetzner cluster deprovision initiated.\n")
			fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
			if result.OperationID != nil && *result.OperationID != "" {
				fmt.Printf("  Operation ID: %s\n", *result.OperationID)
			}
			return nil
		case cloudClusterKindOvh:
			result, err := apiClient.DeprovisionOvhCluster(clusterID, deprovisionOptions)
			if err != nil {
				return fmt.Errorf("deprovisioning OVH cluster: %w", err)
			}
			if format != outputDefault {
				return encodeStructured(cmd.OutOrStdout(), format, result)
			}
			fmt.Printf("OVH cluster deprovision initiated.\n")
			fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
			return nil
		case cloudClusterKindUpcloud:
			result, err := apiClient.DeprovisionUpcloudCluster(clusterID, deprovisionOptions)
			if err != nil {
				return fmt.Errorf("deprovisioning UpCloud cluster: %w", err)
			}
			if format != outputDefault {
				return encodeStructured(cmd.OutOrStdout(), format, result)
			}
			fmt.Printf("UpCloud cluster deprovision initiated.\n")
			fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
			if result.OperationID != nil && *result.OperationID != "" {
				fmt.Printf("  Operation ID: %s\n", *result.OperationID)
			}
			return nil
		case cloudClusterKindDigitalocean:
			result, err := apiClient.DeprovisionDigitaloceanCluster(clusterID, deprovisionOptions)
			if err != nil {
				return fmt.Errorf("deprovisioning DigitalOcean cluster: %w", err)
			}
			if format != outputDefault {
				return encodeStructured(cmd.OutOrStdout(), format, result)
			}
			fmt.Printf("DigitalOcean cluster deprovision initiated.\n")
			fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
			if result.OperationID != nil && *result.OperationID != "" {
				fmt.Printf("  Operation ID: %s\n", *result.OperationID)
			}
			return nil
		case cloudClusterKindScaleway:
			result, deprovisionError := apiClient.DeprovisionScalewayCluster(clusterID, deprovisionOptions)
			if deprovisionError != nil {
				return fmt.Errorf("deprovisioning Scaleway cluster: %w", deprovisionError)
			}
			if format != outputDefault {
				return encodeStructured(cmd.OutOrStdout(), format, result)
			}
			fmt.Printf("Scaleway cluster deprovision initiated.\n")
			fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
			if result.OperationID != nil && *result.OperationID != "" {
				fmt.Printf("  Operation ID: %s\n", *result.OperationID)
			}
			return nil
		case cloudClusterKindAnkraCloud:
			result, deprovisionError := apiClient.DeprovisionAnkraCloudCluster(clusterID, deprovisionOptions)
			if deprovisionError != nil {
				return fmt.Errorf("deprovisioning Ankra Cloud cluster: %w", deprovisionError)
			}
			if format != outputDefault {
				return encodeStructured(cmd.OutOrStdout(), format, result)
			}
			fmt.Printf("Ankra Cloud cluster deprovision initiated.\n")
			fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
			if result.OperationID != nil && *result.OperationID != "" {
				fmt.Printf("  Operation ID: %s\n", *result.OperationID)
			}
			return nil
		case cloudClusterKindAws:
			result, deprovisionError := apiClient.DeprovisionAwsCluster(clusterID, deprovisionOptions)
			if deprovisionError != nil {
				return fmt.Errorf("deprovisioning AWS cluster: %w", deprovisionError)
			}
			if format != outputDefault {
				return encodeStructured(cmd.OutOrStdout(), format, result)
			}
			fmt.Printf("AWS cluster deprovision initiated.\n")
			fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
			if result.OperationID != nil && *result.OperationID != "" {
				fmt.Printf("  Operation ID: %s\n", *result.OperationID)
			}
			return nil
		case cloudClusterKindProxmox:
			result, deprovisionError := apiClient.DeprovisionProxmoxCluster(clusterID, deprovisionOptions)
			if deprovisionError != nil {
				return fmt.Errorf("deprovisioning Proxmox VE cluster: %w", deprovisionError)
			}
			if format != outputDefault {
				if force {
					_, _ = fmt.Fprintln(cmd.ErrOrStderr(), proxmoxForcedDeprovisionHint(clusterID))
				}
				return encodeStructured(cmd.OutOrStdout(), format, result)
			}
			fmt.Printf("Proxmox VE cluster deprovision initiated.\n")
			fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
			if result.OperationID != nil && *result.OperationID != "" {
				fmt.Printf("  Operation ID: %s\n", *result.OperationID)
			}
			if force {
				fmt.Println(proxmoxForcedDeprovisionHint(clusterID))
			}
			return nil
		case cloudClusterKindMorpheus:
			result, deprovisionError := apiClient.DeprovisionMorpheusCluster(clusterID, deprovisionOptions)
			if deprovisionError != nil {
				return fmt.Errorf("deprovisioning HPE Morpheus cluster: %w", deprovisionError)
			}
			if format != outputDefault {
				return encodeStructured(cmd.OutOrStdout(), format, result)
			}
			fmt.Printf("HPE Morpheus cluster deprovision initiated.\n")
			fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
			if result.OperationID != nil && *result.OperationID != "" {
				fmt.Printf("  Operation ID: %s\n", *result.OperationID)
			}
			return nil
		}

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		result, err := apiClient.DeprovisionCluster(ctx, clusterID)
		if err != nil {
			return fmt.Errorf("deprovisioning cluster: %w", err)
		}

		if format != outputDefault {
			return encodeStructured(cmd.OutOrStdout(), format, result)
		}

		fmt.Printf("Cluster deprovision initiated.\n")
		if result.MarkedForDeprovisionAt != "" {
			fmt.Printf("  Scheduled at: %s\n", result.MarkedForDeprovisionAt)
		}
		return nil
	},
})

func resolveClusterFromArgsWithKind(cmd *cobra.Command, args []string) (string, string, string, error) {
	if len(args) > 0 {
		identifier := args[0]
		// Accept either a cluster ID (consistent with `cluster scale`,
		// `cluster node-group`, `cluster upgrade`) or a cluster name.
		if cluster, err := apiClient.GetClusterByID(identifier); err == nil {
			return cluster.ID, cluster.Name, cluster.Kind, nil
		}
		cluster, err := apiClient.GetCluster(identifier)
		if err != nil {
			return "", "", "", fmt.Errorf("finding cluster %s: %w", identifier, err)
		}
		return cluster.ID, cluster.Name, cluster.Kind, nil
	}
	selected, err := resolveActiveCluster(cmd)
	if err != nil {
		return "", "", "", err
	}
	// The kind decides which teardown a cluster gets, so a selection whose
	// kind cannot be read is an error, never a cluster of no kind: that used
	// to send a cloud cluster down the generic lane with its volume check
	// skipped (ankra-kpq4ae).
	cluster, lookupErr := apiClient.GetCluster(selected.Name)
	if lookupErr != nil {
		if errors.Is(lookupErr, client.ErrClusterNotFound) {
			return "", "", "", withExitCode(exitNotFound, fmt.Errorf(
				"the selected cluster %s no longer exists: select another with 'ankra cluster select'", selected.Name))
		}
		return "", "", "", fmt.Errorf("could not read the selected cluster %s, so nothing was changed; try again: %w",
			selected.Name, lookupErr)
	}
	return cluster.ID, cluster.Name, cluster.Kind, nil
}

// deprovisionKindRefusal is the refusal for a cluster `ankra cluster
// deprovision` must not send anywhere, or nil when its kind has a lane here.
// A kind the platform did not report is refused, because the endpoint, the
// volume check and the prompt all follow from it. Managed Kubernetes and
// playgrounds have their own removal commands; the generic lane would mark
// them deprovisioned while their cloud resources keep running (ankra-menqa).
func deprovisionKindRefusal(name, clusterID, kind string) error {
	switch {
	case kind == "":
		return fmt.Errorf("the platform did not report what kind of cluster %s is, so nothing was deprovisioned; try again", name)
	case managedClusterKinds[kind]:
		return withExitCode(exitUsage, fmt.Errorf(
			"%s is a managed Kubernetes cluster (its kind is %s), which `ankra cluster deprovision` cannot remove; "+
				"run `ankra cluster managed delete %s --provider %s` instead so its cloud resources are released",
			name, kind, clusterID, kind))
	case kind == "playground":
		return withExitCode(exitUsage, fmt.Errorf(
			"%s is a playground, which `ankra cluster deprovision` cannot remove; "+
				"run `ankra cluster playground destroy %s` instead so its environment is released",
			name, clusterID))
	}
	return nil
}

var clusterRollToCmd = &cobra.Command{
	Use:   "roll-to",
	Short: "Roll a cluster resource to a specific version",
	Long: `Roll a cluster to a specific resource version.

Uses the currently selected cluster unless --cluster is provided.

Example:
  ankra cluster roll-to --version abc123`,
	RunE: func(cmd *cobra.Command, args []string) error {
		versionID, _ := cmd.Flags().GetString("version")

		selected, err := resolveActiveCluster(cmd)
		if err != nil {
			return err
		}
		clusterID := selected.ID

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		result, err := apiClient.RollToClusterResourceVersion(ctx, clusterID, versionID)
		if err != nil {
			return fmt.Errorf("rolling to version: %w", err)
		}

		if result.Ok {
			fmt.Printf("Roll-to version %s initiated successfully.\n", versionID)
			return nil
		}
		return fmt.Errorf("roll-to request completed but reported not ok")
	},
}

func init() {
	clusterDeprovisionCmd.Flags().Bool("auto-delete", false, "Automatically delete the cluster after deprovisioning")
	// The backend never implemented auto_delete: it parsed and discarded the
	// parameter, so the flag has always been a silent no-op. Kept (hidden)
	// so existing scripts don't break on an unknown flag; see DEPRECATIONS.md.
	_ = clusterDeprovisionCmd.Flags().MarkDeprecated("auto-delete",
		"the backend does not support it; deprovision never deletes the cluster record (use 'ankra delete cluster' afterwards)")
	clusterDeprovisionCmd.Flags().Bool("force", false, "Force the teardown of a cloud cluster of any kind: skip the in-cluster agent's uninstall of the stack resources and tolerate infrastructure that can no longer be reached. On UpCloud, Hetzner, OVH, DigitalOcean and AWS it also deletes leftover load balancers; on Proxmox it finishes the teardown when the host or jumphost is unreachable, leaving the VMs behind ('ankra cluster proxmox left-behind-vms <cluster_id>' lists them). It never decides the persistent volumes: they are deleted only with --accept-volume-data-loss or a yes at the prompt, and a cluster whose retention_policy is retain keeps them. No effect on an imported cluster")
	clusterDeprovisionCmd.Flags().Bool("yes", false, "Skip the confirmation prompt (not the persistent volume acknowledgement)")
	registerAcceptVolumeDataLossFlag(clusterDeprovisionCmd)

	clusterRollToCmd.Flags().String("version", "", "Resource version ID to roll to (required)")
	_ = clusterRollToCmd.MarkFlagRequired("version")

	registerStructuredOutputFlags(
		clusterListCmd,
		clusterInfoCmd,
		clusterReconcileCmd,
		clusterProvisionCmd,
		clusterDeprovisionCmd,
	)
	registerSortFlags(clusterListCmd, clusterSortFields)

	clusterCmd.AddCommand(clusterListCmd)
	clusterCmd.AddCommand(clusterInfoCmd)
	clusterCmd.AddCommand(clusterReconcileCmd)
	clusterCmd.AddCommand(clusterProvisionCmd)
	clusterCmd.AddCommand(clusterDeprovisionCmd)
	clusterCmd.AddCommand(clusterRollToCmd)
	rootCmd.AddCommand(clusterCmd)
}
