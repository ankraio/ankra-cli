package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	// clusterMachinesDefaultTimeout sits above the 120 seconds the platform
	// holds the call for the report of a retirement.
	clusterMachinesDefaultTimeout = 3 * time.Minute
	// maximumRetiredMachines is how many records the platform retires at once.
	maximumRetiredMachines = 20
	freshNodeList          = "fresh"
	// nodeUnknown is the node answer of a machine the node list cannot speak
	// for, and nodeNotApplicable of one that has no node to have, such as a
	// bastion.
	nodeUnknown       = "unknown"
	nodeNotApplicable = "not_applicable"
)

// machineClassifications says in words what the platform found about a
// machine record.
var machineClassifications = map[string]string{
	"consistent": "as expected",
	"phantom":    "gone at the provider",
	"gone_kept":  "gone at the provider, kept from a stop",
	"no_node":    "runs, but is not a node",
	"unknown":    "not known",
}

var clusterMachinesCmd = &cobra.Command{
	Use:   "machines",
	Short: "Compare a cluster's machines with its cloud provider, and retire the ones that are gone",
	Long: `Compare the machines Ankra has on record for a cluster with what its cloud
provider and its node list say, and retire the records of machines that are gone.

For clusters Ankra built on Hetzner, UpCloud, DigitalOcean, AWS and Ankra Cloud.`,
	Example: `  ankra cluster machines inventory prod
  ankra cluster machines retire prod prod-worker-3`,
}

func newClusterMachinesInventoryCommand() *cobra.Command {
	command := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:   "inventory <cluster_id|name>",
		Short: "Show every machine on record and what the cloud provider says about it",
		Long: `Show every machine Ankra has on record for the cluster, what its cloud provider
answers about it, and whether it is a node of the cluster. It changes nothing.

The command waits for the result. Exit 5 means the comparison is still running.`,
		Example: `  ankra cluster machines inventory prod
  ankra cluster machines inventory prod -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterMachinesInventory(command, arguments[0])
		},
	})
	command.Flags().Duration("timeout", clusterMachinesDefaultTimeout, "Maximum time to wait for the result")
	registerStructuredOutputFlags(command)
	return command
}

func newClusterMachinesRetireCommand() *cobra.Command {
	command := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:   "retire <cluster_id|name> <machine>...",
		Short: "Retire the records of worker machines that are gone at the cloud provider",
		Long: `Retire the records of worker machines that no longer exist at the cloud provider.
Name each machine as 'ankra cluster machines inventory' shows it, or by its record ID.

The command compares the machines first and refuses one that is not gone. Ankra
then asks the provider again for each machine, and leaves a record alone when the
machine turns out to exist. No machine is deleted. A record of a control plane or
a bastion is never retired here.

It asks before it retires anything. Exit 8 means at least one machine was not
retired; exit 5 means the retirement is still running.`,
		Example: `  ankra cluster machines retire prod prod-worker-3
  ankra cluster machines retire prod prod-worker-3 prod-worker-4 --yes`,
		Args: cobra.MatchAll(cobra.MinimumNArgs(2), cobra.MaximumNArgs(1+maximumRetiredMachines)),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterMachinesRetire(command, arguments[0], arguments[1:])
		},
	})
	command.Flags().Duration("timeout", clusterMachinesDefaultTimeout, "Maximum time to wait for the result")
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

func clusterMachinesContext(command *cobra.Command) (context.Context, context.CancelFunc) {
	timeout, _ := command.Flags().GetDuration("timeout")
	parent := command.Context()
	if parent == nil {
		parent = context.Background()
	}
	return context.WithTimeout(parent, timeout)
}

func resolveMachinesCluster(clusterArgument string) (clusterID string, kind string, resolveError error) {
	clusterID, resolveError = resolveClusterArg(clusterArgument)
	if resolveError != nil {
		return "", "", resolveError
	}
	kind, resolveError = resolveCloudClusterKind(clusterArgument, clusterID, "a machine inventory")
	return clusterID, kind, resolveError
}

// machineRunReport answers the report of a run, or why there is none.
func machineRunReport(clusterArgument string, action string, result *client.MachineRunResult) (*client.MachineReport, error) {
	switch {
	case !result.Completed:
		return nil, withExitCode(exitWaitTimeout, fmt.Errorf(
			"%s is still running as operation %s; follow it with 'ankra cluster operations list %s --cluster %s'",
			action, result.OperationID, result.OperationID, clusterArgument))
	case result.ErrorExcerpt != "":
		return nil, withExitCode(exitError, fmt.Errorf("%s failed: %s", action, result.ErrorExcerpt))
	case result.Report == nil:
		return nil, withExitCode(exitError, fmt.Errorf("%s ended without a report; see operation %s", action, result.OperationID))
	}
	return result.Report, nil
}

func readMachineInventory(ctx context.Context, clusterArgument string, kind string, clusterID string) (*client.MachineRunResult, error) {
	result, readError := apiClient.GetMachineInventory(ctx, kind, clusterID)
	if errors.Is(readError, context.DeadlineExceeded) {
		return nil, withExitCode(exitWaitTimeout, fmt.Errorf("no machine inventory of cluster '%s' in time: %w", clusterArgument, readError))
	}
	if readError != nil {
		return nil, fmt.Errorf("reading the machine inventory of cluster '%s': %w", clusterArgument, readError)
	}
	return result, nil
}

func runClusterMachinesInventory(command *cobra.Command, clusterArgument string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	clusterID, kind, resolveError := resolveMachinesCluster(clusterArgument)
	if resolveError != nil {
		return resolveError
	}
	ctx, cancel := clusterMachinesContext(command)
	defer cancel()
	result, readError := readMachineInventory(ctx, clusterArgument, kind, clusterID)
	if readError != nil {
		return readError
	}
	if format != outputDefault {
		if encodeError := encodeStructured(command.OutOrStdout(), format, result); encodeError != nil {
			return encodeError
		}
	}
	report, reportError := machineRunReport(clusterArgument, "the machine inventory", result)
	if reportError != nil || format != outputDefault {
		return reportError
	}
	printMachineInventory(command.OutOrStdout(), clusterArgument, report)
	return nil
}

// machineClassificationText is what the inventory found about a machine, in
// words. Whether a machine that runs is a node is only known from a fresh node
// list; one that is gone at the provider is known without it.
func machineClassificationText(report *client.MachineReport, record client.MachineRecord) string {
	restsOnNodeList := (record.Classification == "consistent" || record.Classification == "no_node") && record.Node != nodeNotApplicable
	if restsOnNodeList && (report.NodeList != freshNodeList || record.Node == nodeUnknown) {
		return machineClassifications["unknown"]
	}
	if text, isKnown := machineClassifications[record.Classification]; isKnown {
		return text
	}
	return orDash(record.Classification)
}

func printMachineInventory(out io.Writer, clusterArgument string, report *client.MachineReport) {
	if len(report.Rows) == 0 {
		_, _ = fmt.Fprintf(out, "Ankra has no machine on record for cluster '%s'.\n", clusterArgument)
	} else {
		rows := make([]table.Row, 0, len(report.Rows))
		for _, record := range report.Rows {
			rows = append(rows, table.Row{record.Name, orDash(record.Role), orDash(record.NodeGroup),
				orDash(record.MachineID), machineClassificationText(report, record), orDash(record.Reason), record.ResourceID})
		}
		renderRoundedTable(out, table.Row{"Machine", "Role", "Node group", "Provider ID", "Found", "Why", "Record ID"}, rows)
	}
	if report.RowsTotal != nil && *report.RowsTotal > len(report.Rows) {
		_, _ = fmt.Fprintf(out, "Showing %d of %d machines.\n", len(report.Rows), *report.RowsTotal)
	}
	if report.NodeList != freshNodeList {
		_, _ = fmt.Fprintln(out, "The cluster's node list could not be read, so which machines are nodes is not known.")
	}
	if len(report.NodesWithoutRow) > 0 {
		_, _ = fmt.Fprintf(out, "Nodes without a machine on record: %s\n", strings.Join(report.NodesWithoutRow, ", "))
	}
	if len(report.RetirableResourceIDs) > 0 {
		_, _ = fmt.Fprintf(out, "%d can be retired: ankra cluster machines retire %s <machine>\n", len(report.RetirableResourceIDs), clusterArgument)
	}
}

// retirableMachines finds the named machines in the inventory. One that is
// not there, or whose name several records share, is a usage error; one the
// platform does not offer for retirement is a refusal.
func retirableMachines(clusterArgument string, report *client.MachineReport, named []string) ([]client.MachineRecord, error) {
	found := []client.MachineRecord{}
	chosen := map[string]bool{}
	for _, reference := range named {
		matches := []client.MachineRecord{}
		for _, record := range report.Rows {
			if record.ResourceID == reference {
				matches = []client.MachineRecord{record}
				break
			}
			if record.Name == reference {
				matches = append(matches, record)
			}
		}
		if len(matches) == 0 && slices.Contains(report.RetirableResourceIDs, reference) {
			// The report lists only so many machines, and offers all of them.
			matches = []client.MachineRecord{{Name: reference, ResourceID: reference}}
		}
		switch {
		case len(matches) == 0:
			return nil, withExitCode(exitNotFound, fmt.Errorf(
				"cluster '%s' has no machine '%s' in its inventory; see 'ankra cluster machines inventory %s'",
				clusterArgument, reference, clusterArgument))
		case len(matches) > 1:
			return nil, withExitCode(exitUsage, fmt.Errorf(
				"%d records of cluster '%s' are named '%s'; name the one you mean by its record ID, which 'ankra cluster machines inventory %s' shows",
				len(matches), clusterArgument, reference, clusterArgument))
		}
		record := matches[0]
		if !slices.Contains(report.RetirableResourceIDs, record.ResourceID) {
			return nil, withExitCode(exitBlocked, fmt.Errorf(
				"machine '%s' cannot be retired, so nothing was changed. The inventory says: %s (%s)",
				record.Name, machineClassificationText(report, record), orDash(record.Reason)))
		}
		if !chosen[record.ResourceID] {
			chosen[record.ResourceID] = true
			found = append(found, record)
		}
	}
	return found, nil
}

func runClusterMachinesRetire(command *cobra.Command, clusterArgument string, named []string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	clusterID, kind, resolveError := resolveMachinesCluster(clusterArgument)
	if resolveError != nil {
		return resolveError
	}
	inventoryContext, cancelInventory := clusterMachinesContext(command)
	defer cancelInventory()
	inventory, readError := readMachineInventory(inventoryContext, clusterArgument, kind, clusterID)
	if readError != nil {
		return readError
	}
	report, reportError := machineRunReport(clusterArgument, "the machine inventory", inventory)
	if reportError != nil {
		return fmt.Errorf("nothing was retired: %w", reportError)
	}
	records, matchError := retirableMachines(clusterArgument, report, named)
	if matchError != nil {
		return matchError
	}
	names, resourceIDs := make([]string, 0, len(records)), make([]string, 0, len(records))
	for _, record := range records {
		names = append(names, record.Name)
		resourceIDs = append(resourceIDs, record.ResourceID)
	}
	if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
		"This retires Ankra's record of %s in cluster '%s'. The cloud provider no longer has the machine behind it. This cannot be undone.",
		strings.Join(names, ", "), clusterArgument)); confirmError != nil {
		return confirmError
	}

	retireContext, cancelRetire := clusterMachinesContext(command)
	defer cancelRetire()
	result, retireError := apiClient.RetireGoneMachines(retireContext, kind, clusterID, resourceIDs)
	if retireError != nil {
		action := fmt.Sprintf("retiring machines of cluster '%s'", clusterArgument)
		if errors.Is(retireError, context.DeadlineExceeded) {
			return withExitCode(exitWaitTimeout, fmt.Errorf(
				"%s: no result in time, so it may still be running; see 'ankra cluster operations list --cluster %s': %w",
				action, clusterArgument, retireError))
		}
		if unconfirmed := unconfirmedWrite(action, "ankra cluster machines inventory "+clusterArgument, retireError); unconfirmed != nil {
			return unconfirmed
		}
		return fmt.Errorf("%s: %w", action, retireError)
	}
	out := command.OutOrStdout()
	if format != outputDefault {
		if encodeError := encodeStructured(out, format, result); encodeError != nil {
			return encodeError
		}
		out = io.Discard
	}
	return machineRetirementOutcome(out, clusterArgument, records, result)
}

// machineRetirementOutcome prints what became of every record and turns all
// but a full retirement into an error. A record the report does not mention
// is not reported as retired. A run that failed part way may have retired
// some records already, so what its report says is told before the failure.
func machineRetirementOutcome(out io.Writer, clusterArgument string, asked []client.MachineRecord, result *client.MachineRunResult) error {
	report, reportError := machineRunReport(clusterArgument, "the retirement", result)
	hasPartialReport := reportError != nil && result.Completed && result.Report != nil
	if hasPartialReport {
		report = result.Report
	} else if reportError != nil {
		return reportError
	}
	left := []string{}
	for _, record := range asked {
		index := slices.IndexFunc(report.Rows, func(reported client.MachineRecord) bool {
			return reported.ResourceID == record.ResourceID
		})
		if index >= 0 && report.Rows[index].Retired != nil && *report.Rows[index].Retired {
			_, _ = fmt.Fprintf(out, "Retired the record of %s.\n", record.Name)
			continue
		}
		reason := "not known, the platform did not say what became of it"
		if index >= 0 && report.Rows[index].Retired != nil {
			reason = orDash(report.Rows[index].Reason)
			if hasPartialReport {
				reason = "not retired, " + reason
			}
		}
		left = append(left, fmt.Sprintf("%s: %s", record.Name, reason))
	}
	if hasPartialReport {
		for _, line := range left {
			_, _ = fmt.Fprintln(out, line)
		}
		return reportError
	}
	if len(left) > 0 {
		return withExitCode(exitBlocked, fmt.Errorf("%d of %d machines not retired. %s", len(left), len(asked), strings.Join(left, "; ")))
	}
	return nil
}

func init() {
	clusterMachinesCmd.AddCommand(newClusterMachinesInventoryCommand(), newClusterMachinesRetireCommand())
	clusterCmd.AddCommand(clusterMachinesCmd)
}
