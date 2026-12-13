package cmd

// `ankra org ci-settings pool list|add|remove` (ankra-q573dh.4): the
// organisation's CI cluster pool, over GET /api/v1/org/ci-settings/pool and
// PUT/DELETE /api/v1/org/ci-settings/pool/{cluster_id}. The pool spreads the
// organisation's pipeline runs over more than one cluster, so one cloud
// provider's quota on one cluster stops being the ceiling on every pipeline.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

var orgCIPoolCmd = &cobra.Command{
	Use:   "pool",
	Short: "Show or change the clusters the organisation's pipeline runs are spread across",
	Long: `Show or change the organisation's CI cluster pool: the clusters its pipeline
runs are spread across.

  ankra org ci-settings pool list
  ankra org ci-settings pool add ci-hel1-b
  ankra org ci-settings pool add ci-upcloud --weight 50
  ankra org ci-settings pool add ci-office --priority 10
  ankra org ci-settings pool add ci-laptop --opportunistic
  ankra org ci-settings pool remove ci-hel1-b

The organisation's pipeline cluster ('ankra org ci-settings set --cluster') is
always a member - the primary. Each run is pinned, when its first step is
dispatched, to a member whose agent can take a step:

  1. Priority decides which members are considered. The run goes to the
     highest priority that has a member with a CI worker free, and to a lower
     priority only when every member of every higher one is full. Every member
     is at priority 0 until you give it another.
  2. Among those members the least loaded wins: the steps the organisation's
     runs pinned to the member still have to run, never fewer than the steps
     running on it, over its CI workers, scaled by its weight. A member
     weighted 200 takes runs until it carries twice the load of a member
     weighted 100. An idle member's load is zero whatever its weight, so
     weight alone cannot keep runs off an idle member: priority does that.
  3. When two of those members are close, the one where the repository ran
     last wins, because it holds the repository's warm caches.

A run never moves between clusters. To fill one cluster first and send runs
to another only when it has no free CI worker, give the first a higher
priority: 'ankra org ci-settings pool add ci-office --priority 10'.

A member expected to come and go, such as a laptop or spot capacity, can be
marked with 'ankra org ci-settings pool add <cluster> --opportunistic'. While
'ankra org ci-settings set --pool-member-away on' is in force it takes only
the work no other member has room for, and never default branch work.

An organisation that lists no members runs every pipeline on its pipeline
cluster exactly as before.

A member must be a cluster of this organisation whose agent runs pipeline
steps (give it workers first with 'ankra cluster agent ci set --workers N'),
and a cluster may be in one organisation's pool only.

Reading requires organisation membership; changing requires organisation admin.`,
}

var orgCIPoolListCmd = &cobra.Command{
	Use:     "list",
	Aliases: []string{"ls", "get"},
	Short:   "List the organisation's CI pool members",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
		defer cancel()
		pool, poolError := apiClient.GetOrganisationCIPool(ctx)
		if poolError != nil {
			return ciPoolCommandError("list the organisation's CI pool", poolError)
		}
		return renderOrganisationCIPool(cmd, pool)
	},
}

var orgCIPoolAddCmd = &cobra.Command{
	Use:   "add <cluster>",
	Short: "Add a cluster to the organisation's CI pool, or change its weight, priority or opportunistic flag",
	Long: `Add a cluster (name or id) to the organisation's CI pool, or change the
weight, priority or opportunistic flag of one already in it.

--priority is the member's tier, 0 to 100. Runs go to the highest priority
that has a member with a CI worker free, and to a lower one only when every
member above it is full. Without it a new member gets 0 and a member already
listed keeps its priority. The primary is at 0 until you add it with
another.

--weight scales the member's load against the other members of its
priority, 1 to 1000. Without it a new member gets 100 and a member already
listed keeps its weight.

--opportunistic marks the member as one expected to come and go, such as a
laptop or spot capacity. While 'ankra org ci-settings set --pool-member-away
on' is in force it takes only the work no other member has room for, and
never default branch work. --opportunistic=false clears the mark. Without the
flag a new member is an ordinary one and a member already listed keeps its
mark, so changing a weight or a priority never clears it.

Runs queued after this land on the member as soon as it is the least loaded
member of the highest priority with a CI worker free. Requires organisation
admin.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var weight, priority *int
		if cmd.Flags().Changed("weight") {
			value, _ := cmd.Flags().GetInt("weight")
			weight = &value
		}
		if cmd.Flags().Changed("priority") {
			value, _ := cmd.Flags().GetInt("priority")
			priority = &value
		}
		var opportunistic *bool
		if cmd.Flags().Changed("opportunistic") {
			value, _ := cmd.Flags().GetBool("opportunistic")
			opportunistic = &value
		}
		clusterID, resolveError := resolveClusterID(strings.TrimSpace(args[0]))
		if resolveError != nil {
			return resolveError
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
		defer cancel()
		pool, setError := apiClient.SetOrganisationCIPoolMember(ctx, clusterID, weight, priority, opportunistic)
		if setError != nil {
			return ciPoolCommandError("add the cluster to the organisation's CI pool", setError)
		}
		return renderOrganisationCIPool(cmd, pool)
	},
}

var orgCIPoolRemoveCmd = &cobra.Command{
	Use:     "remove <cluster>",
	Aliases: []string{"rm"},
	Short:   "Remove a cluster from the organisation's CI pool",
	Long: `Remove a cluster (name or id) from the organisation's CI pool.

New runs stop going to it; runs already pinned to it finish there. Removing the
organisation's pipeline cluster (the primary) works the same way: the next
member becomes the primary, preferring one whose agent runs pipeline steps, and
removing the last CI cluster leaves the organisation with no pipeline cluster
until one is chosen or added. Requires organisation admin.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterID(strings.TrimSpace(args[0]))
		if resolveError != nil {
			return resolveError
		}
		skipConfirmation, _ := cmd.Flags().GetBool("yes")
		confirmMessage := fmt.Sprintf("Remove cluster %s from the organisation's CI pool? [y/N] ", args[0])
		if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(), confirmMessage,
			skipConfirmation); confirmError != nil {
			return confirmError
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
		defer cancel()
		pool, removeError := apiClient.RemoveOrganisationCIPoolMember(ctx, clusterID)
		if removeError != nil {
			return ciPoolCommandError("remove the cluster from the organisation's CI pool", removeError)
		}
		return renderOrganisationCIPool(cmd, pool)
	},
}

// ciPoolCommandError wraps a pool request's error. A platform that predates
// the pool routes answers client.ErrCIPoolUnavailable, which says so in its
// own sentence, and is a not-found for the exit code rather than a runtime
// failure: there is no pool there to act on.
func ciPoolCommandError(action string, requestError error) error {
	wrapped := fmt.Errorf("%s: %w", action, requestError)
	if errors.Is(requestError, client.ErrCIPoolUnavailable) {
		return withExitCode(exitNotFound, wrapped)
	}
	return wrapped
}

// renderOrganisationCIPool prints the pool, or encodes it under -o json|yaml.
func renderOrganisationCIPool(cmd *cobra.Command, pool *client.OrganisationCIPool) error {
	if rendered, renderError := renderStructured(cmd, pool); rendered || renderError != nil {
		return renderError
	}
	out := cmd.OutOrStdout()
	if len(pool.Members) == 0 {
		_, _ = fmt.Fprintln(out, "No CI pool: the organisation has no pipeline cluster and lists no members.")
		return nil
	}
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleLight)
	writer.AppendHeader(table.Row{"Cluster", "ID", "Priority", "Weight", "Opportunistic", "Role"})
	for _, member := range pool.Members {
		role := "member"
		switch {
		case member.IsPrimary && member.IsListed:
			role = "primary (listed)"
		case member.IsPrimary:
			role = "primary"
		}
		writer.AppendRow(table.Row{member.ClusterName, member.ClusterID, ciPoolPriorityCell(member.Priority),
			member.Weight, ciPoolOpportunisticCell(member.Opportunistic), role})
	}
	writer.Render()
	if !pool.IsPooled {
		_, _ = fmt.Fprintln(out, "\nNo members are listed, so every run goes to the pipeline cluster. "+
			"Add one with: ankra org ci-settings pool add <cluster>")
	}
	return nil
}

// ciPoolPriorityCell renders a member's priority, or "-" from a platform that
// predates priorities: an unknown priority is not priority 0.
func ciPoolPriorityCell(priority *int) string {
	if priority == nil {
		return "-"
	}
	return fmt.Sprint(*priority)
}

// ciPoolOpportunisticCell renders a member's opportunistic flag, or "-" from a
// platform that predates it: an unknown flag is not "no".
func ciPoolOpportunisticCell(opportunistic *bool) string {
	if opportunistic == nil {
		return "-"
	}
	return yesNo(*opportunistic)
}

func init() {
	registerStructuredOutputFlags(orgCIPoolListCmd, orgCIPoolAddCmd, orgCIPoolRemoveCmd)
	orgCIPoolAddCmd.Flags().Int("weight", 0,
		"Scales the member's load against the members of its priority, 1-1000 (100 when new)")
	orgCIPoolAddCmd.Flags().Int("priority", 0,
		"The member's tier, 0-100 (0 when new): a higher priority is filled first")
	orgCIPoolAddCmd.Flags().Bool("opportunistic", false,
		"Mark the member as one expected to come and go, such as a laptop or spot capacity. While the "+
			"organisation's pool member away setting is on, it takes only the work no other member has room "+
			"for, and never default branch work; =false clears the mark")
	orgCIPoolRemoveCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	orgCIPoolCmd.AddCommand(orgCIPoolListCmd, orgCIPoolAddCmd, orgCIPoolRemoveCmd)
	orgCISettingsCmd.AddCommand(orgCIPoolCmd)
}
