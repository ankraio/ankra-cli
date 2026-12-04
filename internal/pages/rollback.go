package pages

import (
	"fmt"

	"ankra/internal/client"
)

// RollbackListLimit is how many of a site's newest deployments a rollback
// reads to find the one it returns to: the most the platform lists.
const RollbackListLimit = 100

// RollbackTarget answers the deployment a rollback of production returns to:
// the newest ready deployment made for production that is older than the one
// production serves now. deployments is the site's newest first, as the
// platform lists them.
//
// The platform keeps no history of where an alias pointed, only which
// deployment each one serves now and the alias each deployment was made
// for. So after deploys alone this is exactly what production served before;
// a second rollback steps back once more rather than returning to the
// deployment the first one left; and a deployment that reached production
// only by promotion is never chosen, because nothing records that it was
// ever live there. --to names any other one.
func RollbackTarget(site client.PagesSiteDetail, deployments []client.PagesDeployment) (client.PagesDeployment, error) {
	production, hasProduction := site.Alias(client.PagesDefaultAlias)
	if !hasProduction {
		return client.PagesDeployment{}, fmt.Errorf("site %s has no production deployment to roll back", site.Name)
	}
	currentIndex := -1
	for index, deployment := range deployments {
		if deployment.ID == production.DeploymentID {
			currentIndex = index
			break
		}
	}
	if currentIndex < 0 {
		return client.PagesDeployment{}, fmt.Errorf(
			"production serves deployment %s, which is not among the site's %d newest; name the deployment to return to with --to",
			production.DeploymentID, len(deployments))
	}
	for _, deployment := range deployments[currentIndex+1:] {
		if deployment.Status == client.PagesDeploymentReady && deployment.Alias == client.PagesDefaultAlias &&
			deployment.ID != production.DeploymentID {
			return deployment, nil
		}
	}
	return client.PagesDeployment{}, fmt.Errorf(
		"site %s has no ready production deployment older than the one it serves; name the deployment to return to with --to",
		site.Name)
}
