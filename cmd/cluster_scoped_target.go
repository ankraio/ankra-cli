package cmd

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

var errSettingAnswerIncomplete = errors.New("the answer does not say what was stored")

// clusterSettingWriteError words a change of a cluster setting that did not
// work, or whose outcome is not known. check is the command that shows it,
// empty when none does and setting it again is safe.
func clusterSettingWriteError(operation string, check string, cluster client.ClusterListItem, writeError error) error {
	action := operation + " for cluster '" + cluster.Name + "'"
	if check != "" {
		if unconfirmed := unconfirmedWrite(action, check+" --cluster "+cluster.Name, writeError); unconfirmed != nil {
			return unconfirmed
		}
	} else if !isWriteOutcomeKnown(writeError) {
		return withExitCode(exitError, fmt.Errorf(
			"%s: the outcome is unknown, so it may or may not have been done (%w). Setting it again is safe", action, writeError))
	}
	return clusterSettingRouteError(operation, cluster, writeError)
}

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
