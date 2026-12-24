package cmd

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"ankra/internal/client"
)

// previewAnswer is a preview that changed nothing on the cluster, with the
// given changes, refusals and unchecked objects.
func previewAnswer(changes, refusals, unchecked, isTruncated string) string {
	return `{"revision":4,"chart_name":"redis","chart_version":"20.1.0","changes_apply_method":false,"hooks":[],
		"objects":{"changes":[` + changes + `],"refusals":[` + refusals + `],"unchecked":[` + unchecked + `],"checked_count":9,"is_truncated":` + isTruncated + `}}`
}

const (
	previewedChange = `{"api_version":"apps/v1","kind":"Deployment","namespace":"shop","name":"cache","action":"update","restarts_pods":true,
		"generated":false,"field_count":7,"fields":[
		{"path":"spec.replicas","action":"change","from":2,"to":1,"managers":["kubectl-edit"],"generated":false},
		{"path":"spec.template.spec.priority","action":"add","from":null,"to":5,"managers":[],"generated":false},
		{"path":"spec.template.spec.nodeName","action":"remove","from":null,"to":null,"managers":[],"generated":false},
		{"path":"data.cert","action":"change","from":null,"to":null,"managers":[],"generated":true}]}`
	previewedRefusal   = `{"api_version":"apps/v1","kind":"StatefulSet","namespace":"shop","name":"cache-master","status_code":422,"reason":"Invalid","fields":["spec.volumeClaimTemplates"]}`
	previewedUnchecked = `{"api_version":"rbac.authorization.k8s.io/v1","kind":"ClusterRole","namespace":"","name":"cache","reason":"not_allowed"}`
)

func runUpgradePreview(t *testing.T, mock *namespaceStackMock, arguments ...string) (string, error) {
	t.Helper()
	mock.registries = []client.HelmRegistryListItem{bitnamiRegistry}
	output, _, previewError := runNamespaceStackCommand(t, mock, clusterHelmUpgradePreviewCmd, "",
		append([]string{"cache", "--namespace", "shop", "--registry", "bitnami"}, arguments...)...)
	return output, previewError
}

func TestClusterHelmUpgradePreviewShowsEachChangeAndHidesNoValueSilently(t *testing.T) {
	mock := &namespaceStackMock{preview: previewAnswer(previewedChange, "", "", "false")}
	output, previewError := runUpgradePreview(t, mock, "--version", "20.2.0")
	if previewError != nil {
		t.Fatalf("preview: %v", previewError)
	}
	wantInOutput(t, output, "Helm release shop/cache, revision 4, upgraded with chart redis 20.1.0 from registry bitnami.",
		"Tried on the cluster as a dry run: 9 objects. Nothing was changed.",
		"The upgrade changes 1 object:\n  update Deployment shop/cache (replaces its pods)\n",
		"    spec.replicas: 2 -> 1 (undoes what kubectl-edit set on the cluster)\n",
		"    spec.template.spec.priority: added, 5\n",
		"    spec.template.spec.nodeName: removed, value not shown\n",
		"    data.cert: changes, value not shown (the chart makes a new value on every upgrade)\n",
		"    and 3 fields more\n")
	want := client.HelmUpgradePreviewRequest{RegistryName: "bitnami", RegistryURL: bitnamiRegistry.URL, ChartVersion: "20.2.0"}
	if !reflect.DeepEqual(mock.previewRequests, []client.HelmUpgradePreviewRequest{want}) || mock.previewedRelease != "shop/cache" {
		t.Errorf("requests = %+v of %s", mock.previewRequests, mock.previewedRelease)
	}
}

// TestClusterHelmUpgradePreviewSaysNothingChangesOnlyWhenItKnows pins that an
// object nobody could try, a refused one and a cut-off list are never read as
// an upgrade that changes nothing.
func TestClusterHelmUpgradePreviewSaysNothingChangesOnlyWhenItKnows(t *testing.T) {
	const nothingChanges = "The upgrade changes none of them."
	for _, testCase := range []struct {
		name     string
		preview  string
		exitCode int
		want     string
	}{
		{"every object tried", previewAnswer("", "", "", "false"), exitOK, nothingChanges},
		{"one not tried", previewAnswer("", "", previewedUnchecked, "false"), exitOK,
			"Not known: 1 object could not be tried, and may change:\n  ClusterRole cache: you may not change it\n"},
		{"cut off", previewAnswer("", "", "", "true"), exitOK, "this is not everything the upgrade does"},
		{"one refused", previewAnswer("", previewedRefusal, "", "false"), exitBlocked,
			"so the upgrade would fail:\n  StatefulSet shop/cache-master: Invalid (HTTP 422) at spec.volumeClaimTemplates\n"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			output, previewError := runUpgradePreview(t, &namespaceStackMock{preview: testCase.preview})
			wantExitCode(t, previewError, testCase.exitCode)
			wantInOutput(t, output, testCase.want)
			if testCase.want != nothingChanges {
				if strings.Contains(output, nothingChanges) {
					t.Errorf("it is not known that nothing changes:\n%s", output)
				}
				wantInOutput(t, output, "No change was found among the objects that could be tried.")
			}
		})
	}
}

func TestClusterHelmUpgradePreviewNamesTheHooksAndTheApplyMethod(t *testing.T) {
	preview := strings.NewReplacer(`"changes_apply_method":false`, `"changes_apply_method":true`,
		`"hooks":[]`, `"hooks":[{"kind":"Job","name":"cache-check","events":["pre-upgrade","post-upgrade"]}]`).Replace(previewAnswer("", "", "", "false"))
	output, previewError := runUpgradePreview(t, &namespaceStackMock{preview: preview})
	if previewError != nil {
		t.Fatalf("preview: %v", previewError)
	}
	wantInOutput(t, output, "The upgrade runs 1 hook:\n  Job cache-check (pre-upgrade, post-upgrade)\n", "This upgrade applies it server-side.")
}

func TestClusterHelmUpgradePreviewThatFailedSaysWhatIsNotKnown(t *testing.T) {
	output, previewError := runUpgradePreview(t, &namespaceStackMock{previewError: errors.New("the agent is too old to preview a change")})
	wantExitCode(t, previewError, exitError)
	if previewError == nil || !strings.Contains(previewError.Error(), "what it would change is not known") ||
		!strings.Contains(previewError.Error(), "too old") || output != "" {
		t.Errorf("error = %v, output %q", previewError, output)
	}
}

func TestClusterHelmUpgradePreviewPrintsThePlatformsOwnDocument(t *testing.T) {
	output, previewError := runUpgradePreview(t, &namespaceStackMock{preview: previewAnswer("", previewedRefusal, "", "false")}, "-o", "json")
	wantExitCode(t, previewError, exitBlocked)
	var document map[string]any
	if decodeError := json.Unmarshal([]byte(output), &document); decodeError != nil || document["chart_name"] != "redis" {
		t.Errorf("-o json prints one document: %v\n%s", decodeError, output)
	}
}

func TestClusterHelmUpgradePreviewNeedsTheReleaseAndItsRegistry(t *testing.T) {
	mock := &namespaceStackMock{}
	_, _, previewError := runNamespaceStackCommand(t, mock, clusterHelmUpgradePreviewCmd, "", "cache", "--namespace", "shop")
	wantExitCode(t, previewError, exitUsage)
	if len(mock.previewRequests) != 0 {
		t.Errorf("sent %+v", mock.previewRequests)
	}
}

// TestHelmUpgradeObjectNameTellsTwoGroupsApart pins that an object an upgrade
// moves between two API groups does not read as one object listed twice.
func TestHelmUpgradeObjectNameTellsTwoGroupsApart(t *testing.T) {
	for apiVersion, want := range map[string]string{
		"v1": "Issuer shop/ca", "apps/v1": "Issuer shop/ca", "networking.k8s.io/v1": "Issuer shop/ca",
		"certmanager.k8s.io.example/v1": "Issuer.certmanager.k8s.io.example shop/ca",
		"cert-manager.io/v1":            "Issuer.cert-manager.io shop/ca",
	} {
		object := client.HelmUpgradeObject{APIVersion: apiVersion, Kind: "Issuer", Namespace: "shop", Name: "ca"}
		if got := helmUpgradeObjectName(object); got != want {
			t.Errorf("%s: %q, want %q", apiVersion, got, want)
		}
	}
}
