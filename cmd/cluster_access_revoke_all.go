package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

func newClusterAccessRevokeAllCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "revoke-all",
		Short: "End everyone's kubectl access to a cluster at once",
		Long: `End kubectl access to the cluster through Ankra for everyone at once: every
token already handed out stops working, and every grant made by hand is deleted.
Use it when access may have leaked. Yours ends too.

A grant that comes from a member's organisation role is kept, because the role
would give it back; the command says how many there are and why. Those members
can get a new token. Change the member's role, or the role's Kubernetes access,
to end that.

It asks first and exits 4 when you decline. The deleted grants are not restored:
grant access again with 'ankra cluster access grant'. Needs an organisation
admin who may manage kubectl access (kube_access.manage).`,
		Example: `  ankra cluster access revoke-all --cluster prod
  ankra cluster access revoke-all --cluster prod --yes -o json`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterAccessRevokeAll(command)
		},
	}
	command.Flags().String("cluster", "", "Cluster name or ID (defaults to the selected cluster)")
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

func runClusterAccessRevokeAll(command *cobra.Command) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	clusterReference, _ := command.Flags().GetString("cluster")
	clusterID, _, resolveError := resolveGatewayClusterID(clusterReference, command.ErrOrStderr())
	if resolveError != nil {
		return resolveError
	}
	clusterName := kubeTokenClusterReference(clusterReference, clusterID)
	if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
		"This ends every kubectl token for cluster '%s' and deletes every access grant made by hand, yours included. The grants are not restored.",
		clusterName)); confirmError != nil {
		return confirmError
	}
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	revocation, revokeError := apiClient.RevokeAllClusterAccess(ctx, clusterID)
	if revokeError != nil {
		return clusterSettingRouteError("revoking all access", client.ClusterListItem{ID: clusterID, Name: clusterName}, revokeError)
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, revocation)
	}
	out := command.OutOrStdout()
	_, _ = fmt.Fprintf(out, "Revoked tokens:   %d\n", revocation.RevokedTokens)
	_, _ = fmt.Fprintf(out, "Deleted grants:   %d\n", revocation.DeletedGrants)
	if revocation.RetainedRoleGrants > 0 {
		_, _ = fmt.Fprintf(out, "Kept role grants: %d\n", revocation.RetainedRoleGrants)
	}
	if revocation.RetainedRoleGrantsReason != nil && *revocation.RetainedRoleGrantsReason != "" {
		_, _ = fmt.Fprintf(out, "Why they are kept: %s\n", *revocation.RetainedRoleGrantsReason)
	}
	return nil
}

func init() {
	clusterAccessCmd.AddCommand(newClusterAccessRevokeAllCommand())
}
