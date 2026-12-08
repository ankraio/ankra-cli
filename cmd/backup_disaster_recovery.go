package cmd

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// disasterRecoveryNotEnabledDetail is the verbatim 403 detail the platform
// answers on every disaster recovery route while the organisation's
// stack_disaster_recovery feature (or a parent of it) is dark.
const disasterRecoveryNotEnabledDetail = "Disaster recovery is not enabled for this organisation."

// disasterRecoveryError wraps an error from the disaster recovery routes for
// the terminal, with the one case that has something better to say than the
// raw detail: a dark feature is an organisational fix, not a typo.
func disasterRecoveryError(operation string, apiError error) error {
	var unexpected *client.UnexpectedResponseError
	if errors.As(apiError, &unexpected) && unexpected.StatusCode == http.StatusForbidden &&
		strings.TrimSpace(unexpected.Error()) == disasterRecoveryNotEnabledDetail {
		return fmt.Errorf("%s: %s It is rolling out gradually - ask Ankra to enable the "+
			"`stack_disaster_recovery` feature for this organisation, or check which organisation is "+
			"selected with `ankra org current`", operation, disasterRecoveryNotEnabledDetail)
	}
	return backupLaneError(operation, apiError)
}

var backupDisasterRecoveryCmd = &cobra.Command{
	Use:     "dr",
	Aliases: []string{"disaster-recovery"},
	Short:   "Disaster recovery pairs: a warm standby of a stack and failover to it",
	Long: `Disaster recovery pairs link a stack on a primary cluster to a warm standby
on a second cluster.

  create     pair a stack with a standby cluster (and the DNS record a failover moves)
  sync       seed the standby from the stack's latest complete restore point
  get/list   read the pair's readiness: sync status, the age of the data the
             standby holds (the recovery point) and whether a failover would go
  failover   move the traffic to the standby by hand: the DNS record is pointed
             at the standby target, and the recovery point and recovery time the
             failover achieved are recorded
  failovers  the failover history

Automatic failover on a failed health check is not available yet.`,
}

// formatSeconds renders a measured duration the way a person reads it.
func formatSeconds(seconds *int64) string {
	if seconds == nil {
		return "-"
	}
	return (time.Duration(*seconds) * time.Second).String()
}

func optionalText(value *string) string {
	if value == nil || *value == "" {
		return "-"
	}
	return *value
}

func optionalTimeAgo(value *string) string {
	if value == nil || *value == "" {
		return "-"
	}
	return formatTimeAgo(*value)
}

func printDisasterRecoveryPair(pair *client.DisasterRecoveryPair) {
	fmt.Println("Disaster recovery pair:")
	fmt.Printf("  ID:              %s\n", pair.ID)
	fmt.Printf("  Stack:           %s\n", pair.StackName)
	fmt.Printf("  Primary cluster: %s\n", pair.PrimaryClusterID)
	fmt.Printf("  Standby cluster: %s\n", pair.StandbyClusterID)
	fmt.Printf("  Active side:     %s\n", pair.ActiveSide)
	if pair.DNSRecordID != nil {
		fmt.Printf("  DNS record:      %s (%s -> %s on failover)\n", *pair.DNSRecordID,
			pair.PrimaryDNSTarget, pair.StandbyDNSTarget)
	}
	if pair.HealthCheckURL != "" {
		fmt.Printf("  Health check:    %s (after %d failures)\n", pair.HealthCheckURL, pair.HealthCheckFailureThreshold)
	}
	readiness := pair.Readiness
	fmt.Println("\nReadiness:")
	fmt.Printf("  Sync:                 %s\n", readiness.SyncStatus)
	if readiness.SyncError != "" {
		fmt.Printf("  Sync error:           %s\n", readiness.SyncError)
	}
	fmt.Printf("  Standby data as of:   %s\n", optionalTimeAgo(readiness.StandbyDataAsOf))
	fmt.Printf("  Recovery point (RPO): %s\n", formatSeconds(readiness.RecoveryPointSeconds))
	fmt.Printf("  Last recovery time:   %s\n", formatSeconds(readiness.LastRecoveryTimeSeconds))
	fmt.Printf("  Newest primary restore point: %s\n", optionalTimeAgo(readiness.LatestPrimaryRestorePointAt))
	if readiness.IsFailoverReady {
		fmt.Println("  Failover:             ready")
		return
	}
	fmt.Println("  Failover:             not ready")
	for _, blocker := range readiness.FailoverBlockers {
		fmt.Printf("    - %s\n", blocker)
	}
}

func printDisasterRecoveryFailover(failover *client.DisasterRecoveryFailover) {
	fmt.Println("Failover:")
	fmt.Printf("  ID:                   %s\n", failover.ID)
	fmt.Printf("  Status:               %s\n", failover.Status)
	fmt.Printf("  From -> to:           %s -> %s\n", failover.FromClusterID, failover.ToClusterID)
	fmt.Printf("  DNS moved:            %t\n", failover.DNSMoved)
	fmt.Printf("  Data as of:           %s\n", optionalText(failover.DataAsOf))
	fmt.Printf("  Recovery point (RPO): %s\n", formatSeconds(failover.RecoveryPointSeconds))
	fmt.Printf("  Recovery time (RTO):  %s\n", formatSeconds(failover.RecoveryTimeSeconds))
	if failover.ErrorExcerpt != nil && *failover.ErrorExcerpt != "" {
		fmt.Printf("  Error:                %s\n", *failover.ErrorExcerpt)
	}
}

var backupDisasterRecoveryListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the organisation's disaster recovery pairs with their readiness",
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterReference, _ := cmd.Flags().GetString("cluster")
		clusterID := ""
		if clusterReference != "" {
			resolved, resolveError := resolveClusterID(clusterReference)
			if resolveError != nil {
				return resolveError
			}
			clusterID = resolved
		}
		listing, listError := apiClient.ListDisasterRecoveryPairs(clusterID)
		if listError != nil {
			return disasterRecoveryError("listing disaster recovery pairs", listError)
		}
		if rendered, renderError := renderStructured(cmd, listing); rendered || renderError != nil {
			return renderError
		}
		if len(listing.Pairs) == 0 {
			fmt.Println("No disaster recovery pairs. Create one with 'ankra backup dr create <stack> --primary <cluster> --standby <cluster>'.")
			return nil
		}
		writer := table.NewWriter()
		writer.SetOutputMirror(os.Stdout)
		writer.SetStyle(table.StyleRounded)
		writer.AppendHeader(table.Row{"ID", "Stack", "Active", "Sync", "RPO", "Failover"})
		for _, pair := range listing.Pairs {
			failover := "ready"
			if !pair.Readiness.IsFailoverReady {
				failover = "not ready"
			}
			writer.AppendRow(table.Row{
				pair.ID,
				pair.StackName,
				pair.ActiveSide,
				pair.Readiness.SyncStatus,
				formatSeconds(pair.Readiness.RecoveryPointSeconds),
				failover,
			})
		}
		writer.Render()
		return nil
	},
}

var backupDisasterRecoveryGetCmd = &cobra.Command{
	Use:   "get <pair-id>",
	Short: "Show a disaster recovery pair and its measured readiness",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		pair, getError := apiClient.GetDisasterRecoveryPair(args[0])
		if getError != nil {
			return disasterRecoveryError("getting disaster recovery pair", getError)
		}
		if rendered, renderError := renderStructured(cmd, pair); rendered || renderError != nil {
			return renderError
		}
		printDisasterRecoveryPair(pair)
		return nil
	},
}

var backupDisasterRecoveryCreateCmd = &cobra.Command{
	Use:   "create <stack>",
	Short: "Pair a stack with a standby on a second cluster",
	Long: `Pair a stack on its primary cluster with a standby on a second cluster.

Nothing moves until 'ankra backup dr sync'. Name the organisation DNS record a
failover moves with --dns-record-id and what it points at afterwards with
--standby-target; a pair that moves a DNS record needs an organisation admin.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		primaryReference, _ := cmd.Flags().GetString("primary")
		standbyReference, _ := cmd.Flags().GetString("standby")
		dnsRecordID, _ := cmd.Flags().GetString("dns-record-id")
		standbyTarget, _ := cmd.Flags().GetString("standby-target")
		healthCheckURL, _ := cmd.Flags().GetString("health-check")
		if (dnsRecordID == "") != (standbyTarget == "") {
			return withExitCode(exitUsage, fmt.Errorf("--dns-record-id and --standby-target go together"))
		}
		primaryClusterID, primaryError := resolveClusterID(primaryReference)
		if primaryError != nil {
			return primaryError
		}
		standbyClusterID, standbyError := resolveClusterID(standbyReference)
		if standbyError != nil {
			return standbyError
		}
		request := client.CreateDisasterRecoveryPairRequest{
			PrimaryClusterID: primaryClusterID,
			StandbyClusterID: standbyClusterID,
			StackName:        args[0],
			DNSRecordID:      dnsRecordID,
			StandbyDNSTarget: standbyTarget,
			HealthCheckURL:   healthCheckURL,
		}
		if cmd.Flags().Changed("failure-threshold") {
			threshold, _ := cmd.Flags().GetInt("failure-threshold")
			request.HealthCheckFailureThreshold = &threshold
		}
		pair, createError := apiClient.CreateDisasterRecoveryPair(request)
		if createError != nil {
			return disasterRecoveryError("creating disaster recovery pair", createError)
		}
		if rendered, renderError := renderStructured(cmd, pair); rendered || renderError != nil {
			return renderError
		}
		printDisasterRecoveryPair(pair)
		fmt.Printf("\nSeed the standby with 'ankra backup dr sync %s'.\n", pair.ID)
		return nil
	},
}

var backupDisasterRecoveryDeleteCmd = &cobra.Command{
	Use:   "delete <pair-id>",
	Short: "Retire a disaster recovery pair",
	Long: `Retire a disaster recovery pair. The standby stack, its data and the DNS
record are left exactly as they are.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		yes, _ := cmd.Flags().GetBool("yes")
		prompt := fmt.Sprintf("Retire disaster recovery pair %s? [y/N]: ", args[0])
		if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(), prompt, yes); confirmError != nil {
			return confirmError
		}
		if deleteError := apiClient.DeleteDisasterRecoveryPair(args[0]); deleteError != nil {
			return disasterRecoveryError("deleting disaster recovery pair", deleteError)
		}
		fmt.Printf("Disaster recovery pair %s retired. The standby stack and the DNS record are untouched.\n", args[0])
		return nil
	},
}

var backupDisasterRecoverySyncCmd = &cobra.Command{
	Use:   "sync <pair-id>",
	Short: "Seed the standby from the stack's latest complete restore point",
	Long: `Seed the pair's standby: the stack is cloned onto the standby cluster with
its data, restored from the primary stack's latest complete restore point, and
deployed once the restore lands. Nothing is captured on the primary. Follow the
run with 'ankra runs get <run-id>'.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		result, syncError := apiClient.SyncDisasterRecoveryStandby(args[0])
		if syncError != nil {
			return disasterRecoveryError("syncing disaster recovery standby", syncError)
		}
		if rendered, renderError := renderStructured(cmd, result); rendered || renderError != nil {
			return renderError
		}
		fmt.Printf("Standby sync started: run %s restores restore point %s.\n", result.RunID, result.RestorePointID)
		for _, warning := range result.DataWarnings {
			fmt.Printf("  ! %s\n", warning)
		}
		fmt.Printf("Follow it with 'ankra runs get %s'.\n", result.RunID)
		return nil
	},
}

var backupDisasterRecoveryFailoverCmd = &cobra.Command{
	Use:   "failover <pair-id>",
	Short: "Fail a pair over to its standby by hand",
	Long: `Move the pair's traffic to its standby: the DNS record the pair names is
pointed at the standby target, and the recovery point and recovery time the
failover achieved are recorded. Refused unless the standby's sync succeeded.
You retype the stack name to confirm.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		yes, _ := cmd.Flags().GetBool("yes")
		reason, _ := cmd.Flags().GetString("reason")
		pair, getError := apiClient.GetDisasterRecoveryPair(args[0])
		if getError != nil {
			return disasterRecoveryError("getting disaster recovery pair", getError)
		}
		consequence := fmt.Sprintf("This moves the traffic of stack %q to its standby cluster %s; the standby holds "+
			"data as of %s (recovery point %s).", pair.StackName, pair.StandbyClusterID,
			optionalText(pair.Readiness.StandbyDataAsOf), formatSeconds(pair.Readiness.RecoveryPointSeconds))
		if confirmError := confirmStackName(cmd, pair.StackName, yes, consequence); confirmError != nil {
			return confirmError
		}
		failover, failoverError := apiClient.FailOverDisasterRecoveryPair(args[0], client.DisasterRecoveryFailoverRequest{
			Confirm: pair.StackName,
			Reason:  reason,
		})
		if failoverError != nil {
			return disasterRecoveryError("failing over disaster recovery pair", failoverError)
		}
		if rendered, renderError := renderStructured(cmd, failover); rendered || renderError != nil {
			return renderError
		}
		printDisasterRecoveryFailover(failover)
		return nil
	},
}

var backupDisasterRecoveryFailoversCmd = &cobra.Command{
	Use:   "failovers <pair-id>",
	Short: "List a pair's failovers with the RPO and RTO each achieved",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		listing, listError := apiClient.ListDisasterRecoveryFailovers(args[0])
		if listError != nil {
			return disasterRecoveryError("listing failovers", listError)
		}
		if rendered, renderError := renderStructured(cmd, listing); rendered || renderError != nil {
			return renderError
		}
		if len(listing.Failovers) == 0 {
			fmt.Println("This pair has never failed over.")
			return nil
		}
		writer := table.NewWriter()
		writer.SetOutputMirror(os.Stdout)
		writer.SetStyle(table.StyleRounded)
		writer.AppendHeader(table.Row{"Requested", "Trigger", "Status", "RPO", "RTO", "DNS moved"})
		for _, failover := range listing.Failovers {
			writer.AppendRow(table.Row{
				formatTimeAgo(failover.RequestedAt),
				failover.TriggerKind,
				failover.Status,
				formatSeconds(failover.RecoveryPointSeconds),
				formatSeconds(failover.RecoveryTimeSeconds),
				failover.DNSMoved,
			})
		}
		writer.Render()
		return nil
	},
}

func init() {
	backupDisasterRecoveryListCmd.Flags().String("cluster", "", "Only pairs with this cluster (name or id) as primary or standby")

	backupDisasterRecoveryCreateCmd.Flags().String("primary", "", "Primary cluster name or id, where the stack runs (required)")
	backupDisasterRecoveryCreateCmd.Flags().String("standby", "", "Standby cluster name or id (required)")
	backupDisasterRecoveryCreateCmd.Flags().String("dns-record-id", "", "Organisation DNS record a failover moves")
	backupDisasterRecoveryCreateCmd.Flags().String("standby-target", "", "What the DNS record points at after a failover")
	backupDisasterRecoveryCreateCmd.Flags().String("health-check", "", "https URL on the primary for automatic failover, stored for when it ships")
	backupDisasterRecoveryCreateCmd.Flags().Int("failure-threshold", 3, "Consecutive failed health checks before automatic failover would act (1-60)")
	_ = backupDisasterRecoveryCreateCmd.MarkFlagRequired("primary")
	_ = backupDisasterRecoveryCreateCmd.MarkFlagRequired("standby")

	backupDisasterRecoveryDeleteCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	backupDisasterRecoveryFailoverCmd.Flags().Bool("yes", false, "Skip retyping the stack name")
	backupDisasterRecoveryFailoverCmd.Flags().String("reason", "", "Why the pair is failed over, recorded with the failover")

	registerStructuredOutputFlags(backupDisasterRecoveryListCmd, backupDisasterRecoveryGetCmd,
		backupDisasterRecoveryCreateCmd, backupDisasterRecoverySyncCmd, backupDisasterRecoveryFailoverCmd,
		backupDisasterRecoveryFailoversCmd)

	backupDisasterRecoveryCmd.AddCommand(backupDisasterRecoveryListCmd)
	backupDisasterRecoveryCmd.AddCommand(backupDisasterRecoveryGetCmd)
	backupDisasterRecoveryCmd.AddCommand(backupDisasterRecoveryCreateCmd)
	backupDisasterRecoveryCmd.AddCommand(backupDisasterRecoveryDeleteCmd)
	backupDisasterRecoveryCmd.AddCommand(backupDisasterRecoverySyncCmd)
	backupDisasterRecoveryCmd.AddCommand(backupDisasterRecoveryFailoverCmd)
	backupDisasterRecoveryCmd.AddCommand(backupDisasterRecoveryFailoversCmd)
	backupCmd.AddCommand(backupDisasterRecoveryCmd)
}
