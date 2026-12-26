package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// resolveClusterInScopedOrganisation finds the cluster a hard-to-undo command
// acts on, in the organisation the command is scoped to and in no other.
//
// A cluster selected before 'ankra org switch' belongs to another
// organisation than the one in scope. Read commands may follow it there; a
// command that takes something away refuses, names the owning organisation
// and leaves --org to the person.
func resolveClusterInScopedOrganisation(command *cobra.Command) (client.ClusterListItem, error) {
	clusterID := clusterFlagOverride(command)
	if clusterID == "" {
		selected, selectionError := loadSelectedCluster()
		if selectionError != nil {
			return client.ClusterListItem{}, errNoClusterSelected{}
		}
		clusterID = selected.ID
	}
	if !isLikelyClusterID(clusterID) {
		return lookupClusterByNameOrID(clusterID)
	}
	answer := lookUpClusterInScope(clusterID)
	if answer.absent() {
		if named, nameError := apiClient.GetCluster(clusterID); nameError == nil {
			return named, nil
		}
		answer = findClusterInOrganisationProjects(clusterID)
	}
	if answer.found() {
		return answer.cluster, nil
	}
	if answer.unanswered != nil {
		return client.ClusterListItem{}, fmt.Errorf("looking up cluster %q: %w", clusterID, answer.unanswered)
	}
	return client.ClusterListItem{}, withExitCode(exitNotFound,
		notInScopedOrganisationError(findClusterInOtherOrganisations(clusterID), clusterID, nil))
}

// clusterOrganisationPhrase names the organisation that owns the cluster, for
// a confirmation prompt. It falls back to what is known locally when the
// organisations cannot be listed.
func clusterOrganisationPhrase(cluster client.ClusterListItem) string {
	organisationID := cluster.OrganisationID
	if organisationID == "" {
		organisationID = effectiveOrganisationID()
	}
	if organisations, listError := apiClient.ListOrganisations(); listError == nil {
		for _, organisation := range organisations {
			if organisationID != "" && organisation.OrganisationID == organisationID {
				return scopedOrganisationPhrase(organisationLabel(organisation))
			}
		}
	}
	if organisationID != "" {
		return scopedOrganisationPhrase(organisationID)
	}
	return scopedOrganisationPhrase(scopedOrganisationLabel())
}
