package cmd

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	staticClusterGroup  = "static"
	dynamicClusterGroup = "dynamic"

	clusterGroupsListCommand = "ankra org cluster-groups list"
)

func newOrgClusterGroupsCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "cluster-groups",
		Aliases: []string{"cluster-group"},
		Short:   "Manage the groups of clusters that roles are assigned to",
		Long: `Manage cluster groups. A member's role can be assigned to a group instead of to
the whole organisation, and then holds on the clusters in the group.

A static group lists its clusters. A dynamic group selects them by label, and by
the cluster's environment under the key 'environment', so a cluster joins or
leaves it when its labels change ('ankra cluster label').

Because a change here can change what members can reach, 'delete', 'set-clusters'
and 'set-selector' ask first. Every command needs permission to manage members
(members.manage). <group> is a group's slug or id.`,
		Example: `  ankra org cluster-groups create "EU production" --slug eu-production --selector environment=production --selector region=eu
  ankra org cluster-groups create Payments --slug payments
  ankra org cluster-groups set-clusters payments prod-1 prod-2`,
	}
	command.AddCommand(
		newOrgClusterGroupsListCommand(),
		newOrgClusterGroupsCreateCommand(),
		newOrgClusterGroupsClustersCommand(),
		newOrgClusterGroupsSetClustersCommand(),
		newOrgClusterGroupsSetSelectorCommand(),
		newOrgClusterGroupsDeleteCommand(),
	)
	return command
}

func newOrgClusterGroupsListCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "list",
		Short:   "List the organisation's cluster groups",
		Example: `  ankra org cluster-groups list -o json`,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			groups, listError := apiClient.ListClusterGroups(ctx)
			if listError != nil {
				return fmt.Errorf("listing cluster groups: %w", listError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, groups)
			}
			if len(groups.Groups) == 0 {
				_, _ = fmt.Fprintln(command.OutOrStdout(), "This organisation has no cluster groups.")
				return nil
			}
			rows := make([]table.Row, 0, len(groups.Groups))
			for _, group := range groups.Groups {
				rows = append(rows, table.Row{group.Slug, group.Name, group.MembershipMode, clusterSelectorText(group.Selector), group.ID})
			}
			renderRoundedTable(command.OutOrStdout(), table.Row{"Slug", "Name", "Mode", "Selector", "ID"}, rows)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newOrgClusterGroupsCreateCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a cluster group",
		Long: `Create a cluster group. With --selector the group is dynamic and holds every
cluster that carries all the labels you give. Without it the group is static and
starts empty; fill it with 'ankra org cluster-groups set-clusters'.`,
		Example: `  ankra org cluster-groups create Payments --slug payments --description "Clusters of the payments team"
  ankra org cluster-groups create Production --slug production --selector environment=production`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			slug, slugError := requiredTextFlag(command, "slug", "the group's short name in lowercase, such as eu-production")
			if slugError != nil {
				return slugError
			}
			description, _ := command.Flags().GetString("description")
			request := client.CreateClusterGroupRequest{
				Name: arguments[0], Slug: slug, Description: description, MembershipMode: staticClusterGroup,
			}
			if command.Flags().Changed("selector") {
				selector, selectorError := clusterSelectorFromFlags(command)
				if selectorError != nil {
					return selectorError
				}
				request.MembershipMode = dynamicClusterGroup
				request.Selector = selector
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			group, createError := apiClient.CreateClusterGroup(ctx, request)
			if createError != nil {
				return clusterGroupWriteError("creating the cluster group", clusterGroupsListCommand, createError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, group)
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(), "Created the %s cluster group '%s' (id %s).\n", group.MembershipMode, group.Slug, group.ID)
			return nil
		},
	}
	command.Flags().String("slug", "", "Short name in lowercase, with hyphens (required)")
	command.Flags().String("description", "", "What the group is for")
	command.Flags().StringArray("selector", nil, "Label a cluster must carry, as <key>=<value> (repeatable); makes the group dynamic")
	registerStructuredOutputFlags(command)
	return command
}

func newOrgClusterGroupsClustersCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "clusters <group>",
		Short: "Show the clusters a group holds now",
		Long: `Show the ids of the clusters the group holds now. For a dynamic group these are
the clusters its selector matches.

This read needs a personal token without scopes that is not limited to a
project.`,
		Example: `  ankra org cluster-groups clusters eu-production`,
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			group, resolveError := resolveClusterGroup(command, arguments[0])
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			membership, readError := apiClient.GetClusterGroupMembership(ctx, group.ID)
			if readError != nil {
				return fmt.Errorf("reading the clusters of group '%s': %w", group.Slug, readError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, membership)
			}
			if len(membership.ClusterIDs) == 0 {
				_, _ = fmt.Fprintf(command.OutOrStdout(), "Group '%s' holds no clusters.\n", group.Slug)
				return nil
			}
			for _, clusterID := range membership.ClusterIDs {
				_, _ = fmt.Fprintln(command.OutOrStdout(), clusterID)
			}
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newOrgClusterGroupsSetClustersCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "set-clusters <group> [cluster...]",
		Short: "Replace the clusters of a static group",
		Long: `Replace the clusters of a static group with the ones you name, by name or id. A
cluster you leave out leaves the group. --empty takes every cluster out. It asks
first, because roles assigned to the group move with it.`,
		Example: `  ankra org cluster-groups set-clusters payments prod-1 prod-2
  ankra org cluster-groups set-clusters payments --empty`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			isEmpty, _ := command.Flags().GetBool("empty")
			if isEmpty == (len(arguments) > 1) {
				return withExitCode(exitUsage, errors.New("name the clusters the group should hold, or pass --empty for none"))
			}
			group, resolveError := resolveClusterGroup(command, arguments[0])
			if resolveError != nil {
				return resolveError
			}
			clusterIDs := make([]string, 0, len(arguments)-1)
			clusterNames := make([]string, 0, len(arguments)-1)
			for _, reference := range arguments[1:] {
				cluster, lookupError := lookupClusterByNameOrID(reference)
				if lookupError != nil {
					return lookupError
				}
				if !slices.Contains(clusterIDs, cluster.ID) {
					clusterIDs = append(clusterIDs, cluster.ID)
					clusterNames = append(clusterNames, cluster.Name)
				}
			}
			consequence := fmt.Sprintf("Group '%s' will hold only: %s. Members with a role on the group lose it on every other cluster.",
				group.Slug, strings.Join(clusterNames, ", "))
			if isEmpty {
				consequence = fmt.Sprintf("Group '%s' will hold no clusters. Members with a role on the group lose it on all of them.", group.Slug)
			}
			if confirmError := confirmOrganisationChange(command, consequence); confirmError != nil {
				return confirmError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			if setError := apiClient.SetClusterGroupMembers(ctx, group.ID, clusterIDs); setError != nil {
				return clusterGroupWriteError(fmt.Sprintf("changing the clusters of group '%s'", group.Slug), "ankra org cluster-groups clusters "+group.Slug, setError)
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(), "Group '%s' now holds %d %s.\n",
				group.Slug, len(clusterIDs), pluralise(len(clusterIDs), "cluster", "clusters"))
			return nil
		},
	}
	command.Flags().Bool("empty", false, "Take every cluster out of the group")
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	return command
}

func newOrgClusterGroupsSetSelectorCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "set-selector <group> <key>=<value>...",
		Short: "Select a group's clusters by label",
		Long: `Replace the label selector of a group. A static group becomes dynamic, and the
clusters it listed are no longer what decides who is in it. It asks first,
because roles assigned to the group move with it.`,
		Example: `  ankra org cluster-groups set-selector eu-production environment=production region=eu`,
		Args:    cobra.MinimumNArgs(2),
		RunE: func(command *cobra.Command, arguments []string) error {
			selector, selectorError := parseClusterSelector(arguments[1:])
			if selectorError != nil {
				return selectorError
			}
			group, resolveError := resolveClusterGroup(command, arguments[0])
			if resolveError != nil {
				return resolveError
			}
			if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
				"Group '%s' will hold every cluster with %s. Members with a role on the group get it on those clusters and lose it on the others.",
				group.Slug, clusterSelectorText(selector))); confirmError != nil {
				return confirmError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			if setError := apiClient.SetClusterGroupSelector(ctx, group.ID, selector); setError != nil {
				return clusterGroupWriteError(fmt.Sprintf("changing the selector of group '%s'", group.Slug), clusterGroupsListCommand, setError)
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(), "Group '%s' now selects clusters with %s.\n", group.Slug, clusterSelectorText(selector))
			return nil
		},
	}
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	return command
}

func newOrgClusterGroupsDeleteCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "delete <group>",
		Short: "Delete a cluster group and the roles assigned to it",
		Long: `Delete a cluster group. The role assignments made to the group are deleted with
it, so members who reached clusters only through the group lose them. The
clusters themselves are not touched. It asks first.`,
		Example: `  ankra org cluster-groups delete payments`,
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			group, resolveError := resolveClusterGroup(command, arguments[0])
			if resolveError != nil {
				return resolveError
			}
			if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
				"This deletes the cluster group '%s' (%s) and every role assignment made to it. No cluster is touched.",
				group.Slug, group.Name)); confirmError != nil {
				return confirmError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			if deleteError := apiClient.DeleteClusterGroup(ctx, group.ID); deleteError != nil {
				return clusterGroupWriteError(fmt.Sprintf("deleting cluster group '%s'", group.Slug), clusterGroupsListCommand, deleteError)
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(), "Deleted the cluster group '%s'.\n", group.Slug)
			return nil
		},
	}
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	return command
}

// clusterGroupWriteError words a change that did not succeed, or whose
// outcome is not known. check is the command that shows it.
func clusterGroupWriteError(action string, check string, writeError error) error {
	if unconfirmed := unconfirmedWrite(action, check, writeError); unconfirmed != nil {
		return unconfirmed
	}
	return fmt.Errorf("%s: %w", action, writeError)
}

func resolveClusterGroup(command *cobra.Command, reference string) (client.ClusterGroup, error) {
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	groups, listError := apiClient.ListClusterGroups(ctx)
	if listError != nil {
		return client.ClusterGroup{}, fmt.Errorf("listing cluster groups: %w", listError)
	}
	for _, group := range groups.Groups {
		if group.ID == reference || group.Slug == reference {
			return group, nil
		}
	}
	return client.ClusterGroup{}, withExitCode(exitNotFound, fmt.Errorf(
		"no cluster group %q in this organisation; 'ankra org cluster-groups list' shows them", reference))
}

func clusterSelectorFromFlags(command *cobra.Command) (map[string]string, error) {
	pairs, _ := command.Flags().GetStringArray("selector")
	return parseClusterSelector(pairs)
}

func parseClusterSelector(pairs []string) (map[string]string, error) {
	selector := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		key, value, hasValue := strings.Cut(pair, "=")
		if !hasValue || key == "" || value == "" {
			return nil, withExitCode(exitUsage, fmt.Errorf("%q does not select anything; write it as <key>=<value>", pair))
		}
		if _, isRepeated := selector[key]; isRepeated {
			return nil, withExitCode(exitUsage, fmt.Errorf("the key %q is given twice; a cluster has to carry every label you give", key))
		}
		selector[key] = value
	}
	return selector, nil
}

func clusterSelectorText(selector map[string]string) string {
	if len(selector) == 0 {
		return "-"
	}
	pairs := make([]string, 0, len(selector))
	for key, value := range selector {
		pairs = append(pairs, key+"="+value)
	}
	slices.Sort(pairs)
	return strings.Join(pairs, ", ")
}

func init() {
	orgCmd.AddCommand(newOrgClusterGroupsCommand())
}
