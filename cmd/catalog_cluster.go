package cmd

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
)

// catalogClusterFlagUsage is the --cluster help of every provider catalog
// command that can read under an existing cluster.
const catalogClusterFlagUsage = "List the catalog under an existing cluster's own credential and placement instead (name or ID), for its node groups and resizes"

// registerCatalogSourceFlags declares the two sources a provider catalog
// command reads from: --credential-id, to browse before a create, and
// --cluster, the catalog under an existing cluster's own credential and
// placement. Exactly one is required; catalogCredentialOrCluster checks it.
func registerCatalogSourceFlags(credentialUsage string, commands ...*cobra.Command) {
	for _, command := range commands {
		command.Flags().String("credential-id", "", credentialUsage+" (required unless --cluster is given)")
		command.Flags().String("cluster", "", catalogClusterFlagUsage)
	}
}

// catalogCredentialOrCluster reads which source a catalog command was given:
// the credential ID, or the resolved cluster ID. Neither or both is a usage
// error, and so is a flag in credentialScopedFlags combined with --cluster:
// those narrow a credential's catalog, and the cluster's own placement
// answers them.
func catalogCredentialOrCluster(cmd *cobra.Command, credentialScopedFlags ...string) (credentialID string, clusterID string, sourceError error) {
	credentialID, _ = cmd.Flags().GetString("credential-id")
	clusterArgument, _ := cmd.Flags().GetString("cluster")
	if (credentialID == "") == (clusterArgument == "") {
		return "", "", withExitCode(exitUsage, errors.New("pass exactly one of --credential-id or --cluster"))
	}
	if clusterArgument == "" {
		return credentialID, "", nil
	}
	for _, flagName := range credentialScopedFlags {
		if cmd.Flags().Changed(flagName) {
			return "", "", withExitCode(exitUsage, fmt.Errorf(
				"--%s cannot be combined with --cluster: the cluster's own credential and placement are used", flagName))
		}
	}
	clusterID, resolveError := resolveClusterArg(clusterArgument)
	if resolveError != nil {
		return "", "", resolveError
	}
	return "", clusterID, nil
}
