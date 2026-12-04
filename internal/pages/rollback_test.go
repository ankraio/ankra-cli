package pages

import (
	"strings"
	"testing"

	"ankra/internal/client"
)

func deployment(id string, alias string, status string) client.PagesDeployment {
	return client.PagesDeployment{ID: id, Alias: alias, Status: status}
}

func siteServing(productionID string) client.PagesSiteDetail {
	site := client.PagesSiteDetail{PagesSite: client.PagesSite{Name: "docs"}}
	if productionID != "" {
		site.Aliases = []client.PagesAlias{{Name: client.PagesDefaultAlias, DeploymentID: productionID}}
	}
	return site
}

func TestRollbackReturnsToTheProductionDeploymentBeforeTheOneServed(t *testing.T) {
	newestFirst := []client.PagesDeployment{
		deployment("d5", client.PagesDefaultAlias, client.PagesDeploymentReady),
		deployment("d4", "preview", client.PagesDeploymentReady),
		deployment("d3", client.PagesDefaultAlias, client.PagesDeploymentUploading),
		deployment("d2", client.PagesDefaultAlias, client.PagesDeploymentExpired),
		deployment("d1", client.PagesDefaultAlias, client.PagesDeploymentReady),
	}
	target, rollbackError := RollbackTarget(siteServing("d5"), newestFirst)
	if rollbackError != nil || target.ID != "d1" {
		t.Fatalf("target = %q, %v; want d1, skipping the preview, the unfinished and the expired ones", target.ID, rollbackError)
	}
}

func TestRollbackAfterARollbackStepsBackAgain(t *testing.T) {
	newestFirst := []client.PagesDeployment{
		deployment("d3", client.PagesDefaultAlias, client.PagesDeploymentReady),
		deployment("d2", client.PagesDefaultAlias, client.PagesDeploymentReady),
		deployment("d1", client.PagesDefaultAlias, client.PagesDeploymentReady),
	}
	target, rollbackError := RollbackTarget(siteServing("d2"), newestFirst)
	if rollbackError != nil || target.ID != "d1" {
		t.Fatalf("target = %q, %v; want d1", target.ID, rollbackError)
	}
}

func TestRollbackRefusesWhenThereIsNothingToReturnTo(t *testing.T) {
	cases := map[string]struct {
		site        client.PagesSiteDetail
		deployments []client.PagesDeployment
		want        string
	}{
		"no production alias": {siteServing(""), nil, "no production deployment"},
		"only one deployment": {siteServing("d1"),
			[]client.PagesDeployment{deployment("d1", client.PagesDefaultAlias, client.PagesDeploymentReady)}, "--to"},
		"served deployment older than the list": {siteServing("d0"),
			[]client.PagesDeployment{deployment("d1", client.PagesDefaultAlias, client.PagesDeploymentReady)}, "--to"},
	}
	for name, testCase := range cases {
		if _, rollbackError := RollbackTarget(testCase.site, testCase.deployments); rollbackError == nil ||
			!strings.Contains(rollbackError.Error(), testCase.want) {
			t.Errorf("%s: error = %v, want it to mention %q", name, rollbackError, testCase.want)
		}
	}
}
