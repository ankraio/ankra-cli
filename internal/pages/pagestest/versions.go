package pagestest

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"

	"ankra/internal/client"
)

// HoldMessage is the sentence the fake answers with a held deployment.
const HoldMessage = "This deployment is held because its files carry what looks like a credential."

// HoldDeploys holds every deploy from here on over the findings, as the
// platform does when a check finds a credential: the deployment is stored and
// no alias moves.
func (fake *Server) HoldDeploys(findings ...client.PagesFinding) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.deployFindings = findings
}

// AddHeldDeployment records a deployment made for the alias and held over the
// findings, and answers its id.
func (fake *Server) AddHeldDeployment(siteName string, alias string, findings ...client.PagesFinding) string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	deployment := fake.insertDeploymentLocked(siteName, alias, client.PagesDeploymentHeld, "cli", nil)
	deployment.findings = findings
	return deployment.id
}

// HasDeployment reports whether the site still has the deployment.
func (fake *Server) HasDeployment(siteName string, deploymentID string) bool {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return fake.findDeploymentLocked(siteName, deploymentID) != nil
}

// holdLocked holds the deployment when HoldDeploys asked for it.
func (fake *Server) holdLocked(deployment *fakeDeployment) bool {
	if len(fake.deployFindings) == 0 {
		return false
	}
	deployment.status, deployment.findings = client.PagesDeploymentHeld, fake.deployFindings
	return true
}

// release releases a held deployment with the platform's refusals: one that
// is not held, and one whose alias moved since it was made unless the request
// names the deployment the alias serves.
func (fake *Server) release(writer http.ResponseWriter, request *http.Request, site *fakeSite, deploymentID string) {
	var body client.PagesReleaseRequest
	if raw, readError := io.ReadAll(request.Body); readError != nil || (len(raw) > 0 && json.Unmarshal(raw, &body) != nil) {
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "The request body is not valid JSON.", nil)
		return
	}
	deployment := fake.findDeploymentLocked(site.name, deploymentID)
	if deployment == nil {
		writeProblem(writer, http.StatusNotFound, client.PagesCodeDeploymentNotFound, "Deployment not found.", nil)
		return
	}
	if deployment.status != client.PagesDeploymentHeld {
		writeProblem(writer, http.StatusConflict, client.PagesCodeDeploymentNotHeld,
			"This deployment is not held, so there is nothing to release.", nil)
		return
	}
	if refusal := fake.releaseRefusalLocked(); refusal != "" {
		writeProblem(writer, http.StatusForbidden, client.PagesCodeReleaseNotAllowed, refusal, nil)
		return
	}
	isPublished := body.Publish == nil || *body.Publish
	served := site.aliases[deployment.alias]
	current := fake.findDeploymentLocked(site.name, served)
	isOverNewer := body.ExpectedDeploymentID == "" && current != nil && current.created.After(deployment.created)
	if isPublished && (isOverNewer || (body.ExpectedDeploymentID != "" && body.ExpectedDeploymentID != served)) {
		writeProblem(writer, http.StatusConflict, client.PagesCodeAliasMoved, "The alias has moved.", nil)
		return
	}
	deployment.status, deployment.isStoredOnly = client.PagesDeploymentReady, !isPublished
	if isPublished {
		site.moveAlias(deployment.alias, deployment.id)
	}
	writeJSON(writer, http.StatusOK, fake.deploymentView(deployment, deployment.alias))
}

// erase removes a deployment no alias serves.
func (fake *Server) erase(writer http.ResponseWriter, site *fakeSite, deploymentID string) {
	deployment := fake.findDeploymentLocked(site.name, deploymentID)
	if deployment == nil {
		writeProblem(writer, http.StatusNotFound, client.PagesCodeDeploymentNotFound, "Deployment not found.", nil)
		return
	}
	for _, served := range site.aliases {
		if strings.EqualFold(served, deploymentID) {
			writeProblem(writer, http.StatusConflict, client.PagesCodeDeploymentLive,
				"An alias serves this deployment, so it cannot be erased.", nil)
			return
		}
	}
	fake.deployments = slices.DeleteFunc(fake.deployments, func(candidate *fakeDeployment) bool { return candidate == deployment })
	writer.WriteHeader(http.StatusNoContent)
}
