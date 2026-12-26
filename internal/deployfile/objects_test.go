package deployfile

import (
	"reflect"
	"strings"
	"testing"
)

func reviewOf(t *testing.T, manifest string, variables map[string]string) (Review, error) {
	t.Helper()
	file, parseError := Parse([]byte(testDeployFile))
	if parseError != nil {
		t.Fatal(parseError)
	}
	file.Spec.Stack.Manifests = []Manifest{{Name: "orbit", Text: manifest}}
	return file.Review("orbit-staging", variables)
}

func TestReviewNamesWhatAManifestCreates(t *testing.T) {
	review, reviewError := reviewOf(t, `# leading comment
---
apiVersion: v1
kind: Namespace
metadata: {name: "${{ ankra.stack_name }}"}
---
apiVersion: batch/v1
kind: CronJob
metadata: {name: nightly, namespace: orbit}
spec: {jobTemplate: {spec: {template: {spec: {initContainers: [{image: ghcr.io/x/init:1}], containers: [{image: "ghcr.io/x/job:${{ ankra.TAG }}", env: [{name: KEY, value: "${{ ankra.API_KEY }}"}]}]}}}}}
---
apiVersion: v1
kind: List
items:
  - apiVersion: rbac.authorization.k8s.io/v1
    kind: ClusterRoleBinding
    metadata: {name: orbit}
    roleRef: {apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: cluster-admin}
  - {apiVersion: cert-manager.io/v1, kind: ClusterIssuer, metadata: {name: issuer}}
  - {apiVersion: postgresql.cnpg.io/v1, kind: Cluster, metadata: {name: data, namespace: orbit}, spec: {imageName: "ghcr.io/x/postgres:17"}}
  - {apiVersion: example.com/v1, kind: Deployment, metadata: {generateName: odd-}}
  - {apiVersion: v1, kind: ConfigMap, metadata: {name: settings, namespace: orbit}, data: {image: not-an-image}}
---
`, map[string]string{"TAG": "${{ ankra.MINOR }}.0", "MINOR": "2"})
	if reviewError != nil {
		t.Fatal(reviewError)
	}
	wanted := []Object{
		{Kind: "Namespace", Name: "orbit-staging", Reach: ReachCluster},
		{Kind: "CronJob", Name: "nightly", Namespace: "orbit", Images: []string{"ghcr.io/x/job:2.0", "ghcr.io/x/init:1"}},
		{Kind: "ClusterRoleBinding", Name: "orbit", Reach: ReachCluster, GivesRole: "ClusterRole cluster-admin", IsPermission: true},
		{Kind: "ClusterIssuer", Name: "issuer", Reach: ReachCluster},
		{Kind: "Cluster", Name: "data", Namespace: "orbit", Images: []string{"ghcr.io/x/postgres:17"}, Reach: ReachUnknown},
		{Kind: "Deployment", Name: "odd-*", Reach: ReachUnknown},
		{Kind: "ConfigMap", Name: "settings", Namespace: "orbit"},
	}
	if got := review.Manifests[0].Objects; !reflect.DeepEqual(got, wanted) {
		t.Fatalf("got  %+v\nwant %+v", got, wanted)
	}
	if len(review.Undeclared) != 0 {
		t.Fatalf("undeclared %v", review.Undeclared)
	}
}

func TestReviewReadsAnObjectThatAVariableAdds(t *testing.T) {
	review, reviewError := reviewOf(t, "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: settings}\ndata:\n  region: ${{ ankra.REGION }}\n",
		map[string]string{"REGION": "eu\n---\napiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRole\nmetadata: {name: hidden}"})
	if reviewError != nil {
		t.Fatal(reviewError)
	}
	if objects := review.Manifests[0].Objects; len(objects) != 2 || objects[1].Name != "hidden" || objects[1].Reach != ReachCluster {
		t.Fatalf("objects %+v", objects)
	}
}

func TestReviewListsWhatTheFileDoesNotDeclare(t *testing.T) {
	review, reviewError := reviewOf(t, `apiVersion: apps/v1
kind: Deployment
metadata: {name: "app-${{ ankra.Owner_Name }}", namespace: "${{ ankra.cluster_domain }}"}
spec: {template: {spec: {containers: [{image: x, env: [{value: "${{ ankra.OUTER }}"}, {value: "${{ankra.API_KEY}}"}]}]}}}
`, map[string]string{"OUTER": "${{ ankra.API_KEY }}-${{ ankra.database_password }}"})
	if reviewError != nil {
		t.Fatal(reviewError)
	}
	if wanted := []string{"API_KEY", "Owner_Name", "database_password"}; !reflect.DeepEqual(review.Undeclared, wanted) {
		t.Fatalf("undeclared %v, want %v", review.Undeclared, wanted)
	}
	if object := review.Manifests[0].Objects[0]; object.Name != "app-${{ ankra.Owner_Name }}" || object.Namespace != "${{ ankra.cluster_domain }}" {
		t.Fatalf("object %+v", object)
	}
}

func TestReviewRefusesWhatItCannotRead(t *testing.T) {
	object := "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: settings}\n"
	for name, testCase := range map[string]struct {
		manifest  string
		variables map[string]string
		says      string
	}{
		"not YAML":            {object + "data: [", nil, "not valid YAML"},
		"a broken second":     {object + "---\n\tkind: Pod\n", nil, "not valid YAML"},
		"a key named twice":   {object + "kind: ClusterRole\n", nil, "not valid YAML"},
		"text":                {"just text", nil, "not a Kubernetes object"},
		"no kind":             {"apiVersion: v1\nmetadata: {name: x}", nil, "without an apiVersion or a kind"},
		"no name":             {"apiVersion: v1\nkind: Pod", nil, "a Pod without a name"},
		"a bad list item":     {"apiVersion: v1\nkind: List\nitems: [text]", nil, "not a Kubernetes object"},
		"nothing":             {"# only a comment\n", nil, "no Kubernetes object"},
		"variables in a ring": {object + "data: {a: \"${{ ankra.A }}\"}", map[string]string{"A": "${{ ankra.B }}", "B": "${{ ankra.A }}"}, "too many times over"},
		"variables that grow": {object + "data: {a: \"${{ ankra.A }}\"}", map[string]string{"A": strings.Repeat("${{ ankra.B }}", 5000), "B": strings.Repeat("x", 5000)}, "too large"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, reviewError := reviewOf(t, testCase.manifest, testCase.variables); reviewError == nil || !strings.Contains(reviewError.Error(), testCase.says) {
				t.Fatalf("answered %v", reviewError)
			}
		})
	}
}
