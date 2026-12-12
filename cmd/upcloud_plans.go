package cmd

// ankra cluster upcloud plans (ankra-ujbj6s.4): the live UpCloud server plan
// catalogue over GET /api/v1/clusters/upcloud/plans?credential_id=&zone= or,
// for an existing cluster, GET /api/v1/clusters/upcloud/{cluster_id}/plans.
// Before it existed the CLI had no way to list the plan names 'upcloud
// create', the node groups, the control plane and the bastion take.

import (
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// upcloudPlansCatalogCommand is how the other UpCloud commands' help names
// this listing for an existing cluster.
const upcloudPlansCatalogCommand = "ankra cluster upcloud plans --cluster <cluster_id|name>"

// upcloudPlanAvailabilityNotice is said in the help, under the table and in
// -o json|yaml: UpCloud publishes no per-zone stock, so a listed plan can
// still be refused by the zone when a server is created on it.
const upcloudPlanAvailabilityNotice = "UpCloud publishes no per-zone stock, so whether a zone can create a plan right now " +
	"is known only when a server is created on it (cluster create, node group add or resize)."

// upcloudPlansOutput is the -o json|yaml document: the platform's plan list,
// what it was read for, and the availability notice, so a script reading it
// sees the same caveat a person reading the table does.
type upcloudPlansOutput struct {
	Zone         string               `json:"zone,omitempty" yaml:"zone,omitempty"`
	ClusterID    string               `json:"cluster_id,omitempty" yaml:"cluster_id,omitempty"`
	Plans        []client.UpcloudPlan `json:"plans" yaml:"plans"`
	Availability string               `json:"availability" yaml:"availability"`
}

var upcloudPlansCmd = &cobra.Command{
	Use:   "plans --credential-id <id> --zone <zone> | --cluster <cluster_id|name>",
	Short: "List the UpCloud server plans with their monthly price",
	Long: `List UpCloud's server plans, read live from UpCloud, GPU plans included: the
names --control-plane-plan, --worker-plan, --etcd-plan and --bastion-plan of
'ankra cluster upcloud create' take, and the instance types of
'ankra cluster node-group add|upgrade',
'ankra cluster upcloud control-plane set-instance-type' and
'ankra cluster upcloud bastion resize' on an UpCloud cluster.

Pass --credential-id with --zone to browse before creating a cluster, or
--cluster to list the plans under an existing cluster's own credential, priced
for the cluster's zone.

Each row shows the plan's family, vCPUs, memory, storage, GPUs, whether UpCloud
still sells it to new servers (Still sold, which says nothing about stock in the
zone), and its monthly EUR list price in the zone ("-" where UpCloud's price
list does not carry it). A plan changes in place only
within its family; see 'ankra cluster node-group upgrade --help'.

` + upcloudPlanAvailabilityNotice,
	Example: `  ankra cluster upcloud plans --credential-id <id> --zone fi-hel2
  ankra cluster upcloud plans --cluster prod
  ankra cluster upcloud plans --cluster prod -o json`,
	Args: cobra.NoArgs,
	RunE: func(command *cobra.Command, arguments []string) error {
		format, formatError := structuredFormatFromFlags(command)
		if formatError != nil {
			return formatError
		}
		credentialID, _ := command.Flags().GetString("credential-id")
		zone, _ := command.Flags().GetString("zone")
		clusterArgument, _ := command.Flags().GetString("cluster")
		if (credentialID == "") == (clusterArgument == "") {
			return withExitCode(exitUsage, errors.New(
				"pass --credential-id with --zone to browse, or --cluster for an existing cluster's plans, not both"))
		}

		output := upcloudPlansOutput{Availability: upcloudPlanAvailabilityNotice}
		ctx, cancel := hostedLogsContext(command)
		defer cancel()
		var plans []client.UpcloudPlan
		var listError error
		if clusterArgument != "" {
			if zone != "" {
				return withExitCode(exitUsage, errors.New("--zone is taken from the cluster when --cluster is given"))
			}
			clusterID, resolveError := resolveClusterArg(clusterArgument)
			if resolveError != nil {
				return resolveError
			}
			output.ClusterID = clusterID
			plans, listError = apiClient.ListUpcloudClusterPlans(ctx, clusterID)
		} else {
			if zone == "" {
				return withExitCode(exitUsage, errors.New(
					"--zone is required with --credential-id: prices are per zone ('ankra cluster upcloud available-zones --credential-id <id>')"))
			}
			output.Zone = zone
			plans, listError = apiClient.ListUpcloudPlans(ctx, credentialID, zone)
		}
		if listError != nil {
			return fmt.Errorf("listing UpCloud plans: %w", listError)
		}
		if plans == nil {
			plans = []client.UpcloudPlan{}
		}
		output.Plans = plans
		if format != outputDefault {
			return encodeStructured(command.OutOrStdout(), format, output)
		}
		printUpcloudPlans(command.OutOrStdout(), output)
		return nil
	},
}

func printUpcloudPlans(out io.Writer, output upcloudPlansOutput) {
	if len(output.Plans) == 0 {
		_, _ = fmt.Fprintln(out, "UpCloud listed no plans.")
		return
	}
	plansTable := table.NewWriter()
	plansTable.SetOutputMirror(out)
	plansTable.SetStyle(table.StyleRounded)
	plansTable.AppendHeader(table.Row{"Plan", "Family", "vCPU", "Memory (GB)", "Storage (GB)", "GPU", "Still sold", "EUR/month"})
	for _, plan := range output.Plans {
		plansTable.AppendRow(table.Row{
			plan.Name, formatUpcloudPlanFamily(plan.Family), plan.Vcpus,
			formatUpcloudPlanMemory(plan.MemoryGB), plan.StorageGB, formatUpcloudPlanGPU(plan),
			yesNo(plan.CurrentOffering), formatMonthlyEUR(plan.PriceMonthly),
		})
	}
	plansTable.Render()
	switch {
	case output.Zone != "":
		_, _ = fmt.Fprintf(out, "Prices are UpCloud's monthly list prices in %s.\n", output.Zone)
	case output.ClusterID != "":
		_, _ = fmt.Fprintln(out, "Prices are UpCloud's monthly list prices in the cluster's zone.")
	}
	_, _ = fmt.Fprintln(out, upcloudPlanAvailabilityNotice)
}

// formatUpcloudPlanFamily shows the family as UpCloud sends it
// (general_purpose, premium, gpu, ...), "-" when it sends none.
func formatUpcloudPlanFamily(family string) string {
	if family == "" {
		return "-"
	}
	return family
}

func formatUpcloudPlanGPU(plan client.UpcloudPlan) string {
	if !plan.IsGPU {
		return "-"
	}
	switch {
	case plan.GPUCount > 0 && plan.GPUModel != "":
		return fmt.Sprintf("%dx %s", plan.GPUCount, plan.GPUModel)
	case plan.GPUCount > 0:
		return fmt.Sprintf("%dx", plan.GPUCount)
	case plan.GPUModel != "":
		return plan.GPUModel
	default:
		// A GPU plan whose count and model UpCloud did not send.
		return "yes"
	}
}

func init() {
	upcloudPlansCmd.Flags().String("credential-id", "", "UpCloud credential whose account is read (required unless --cluster is given)")
	upcloudPlansCmd.Flags().String("zone", "", "Zone whose prices to show, e.g. fi-hel2 (required with --credential-id; see 'ankra cluster upcloud available-zones')")
	upcloudPlansCmd.Flags().String("cluster", "", "List the plans under an existing cluster's own credential, priced for its zone")
	registerStructuredOutputFlags(upcloudPlansCmd)
	upcloudCmd.AddCommand(upcloudPlansCmd)
}

// formatUpcloudPlanMemory renders a plan's memory in GB rounded to two
// decimals with trailing zeros dropped, so a float the platform derived from
// megabytes (4.000000001) reads as 4 and half a gigabyte as 0.5.
func formatUpcloudPlanMemory(gigabytes float64) string {
	return strconv.FormatFloat(math.Round(gigabytes*100)/100, 'f', -1, 64)
}
