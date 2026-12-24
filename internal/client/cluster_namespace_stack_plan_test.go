package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func requestDocument(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	body, readError := io.ReadAll(r.Body)
	if readError != nil {
		t.Fatalf("reading the request: %v", readError)
	}
	var document map[string]any
	if decodeError := json.Unmarshal(body, &document); decodeError != nil {
		t.Fatalf("the request is not JSON: %v\n%s", decodeError, body)
	}
	return document
}

func answerWith(statusCode int, document string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		_, _ = w.Write([]byte(document))
	}
}

func TestGetNamespaceStackPlanSendsTheAnswersAndKeepsTheWholeAnswer(t *testing.T) {
	var sent map[string]any
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/clusters/cluster-1/namespace-stack-plan" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		sent = requestDocument(t, r)
		answerWith(http.StatusOK, `{"plan_digest":"sha256:one","ready":true,"take_over_offered":true,
			"namespaces":["shop"],"read_at":"2026-12-24T03:20:00Z","a_field_added_later":7,
			"stacks":[{"name":"shop","reason":"Carries cache.","addons":[{"name":"cache","namespace":"shop","chart_name":"redis",
			"chart_version":"20.1.0","source":{"registry_name":"bitnami","registry_url":"https://charts.example.com"},
			"revision":4,"release":{"name":"cache","namespace":"shop","revision":5}}],"manifests":[]}],"secrets":[],"questions":[],"not_read":[]}`)(w, r)
	})

	plan, planError := testClient.GetNamespaceStackPlan(context.Background(), "cluster-1", NamespaceStackPlanRequest{
		Namespaces: []string{"shop"},
		Answers: &NamespaceStackAnswers{
			ChartSources: map[string]NamespaceStackChartSource{"shop/cache": {RegistryName: "bitnami", RegistryURL: "https://charts.example.com"}},
			Releases:     map[string]string{"shop/old": NamespaceStackLeaveReleaseOut},
		},
	})
	if planError != nil {
		t.Fatalf("GetNamespaceStackPlan: %v", planError)
	}
	want := map[string]any{"namespaces": []any{"shop"}, "answers": map[string]any{
		"chart_sources": map[string]any{"shop/cache": map[string]any{"registry_name": "bitnami", "registry_url": "https://charts.example.com"}},
		"releases":      map[string]any{"shop/old": "leave_out"}}}
	if !reflect.DeepEqual(sent, want) {
		t.Errorf("sent %v\nwant %v", sent, want)
	}
	if !plan.Ready || !plan.TakeOverOffered || plan.PlanDigest != "sha256:one" || plan.Stacks[0].Addons[0].Revision != 4 ||
		plan.Stacks[0].Addons[0].Source.RegistryName != "bitnami" {
		t.Errorf("plan = %+v", plan)
	}
	if !strings.Contains(string(plan.RawJSON()), "a_field_added_later") {
		t.Errorf("-o json prints the platform's own answer, a field this version does not know included")
	}
}

const partlyTakenOver = `{"cluster_id":"cluster-1","plan_digest":"sha256:one","detail":"The take-over stopped before the last Stack.",
	"stacks":[{"stack":"shop","outcome":"taken_over","releases":[{"namespace":"shop","name":"cache","revision":4,"addon":"cache"}],
	"secrets_stored":1,"commit_sha":null,"commit_url":null,"warnings":[]},
	{"stack":"billing","outcome":"unknown","releases":[],"secrets_stored":0,"commit_sha":null,"commit_url":null,"warnings":[],
	"failure":"The platform lost the answer to its own write."}],"stays_outside":[]}`

func takeOverRequest() NamespaceStackTakeOverRequest {
	return NamespaceStackTakeOverRequest{NamespaceStackPlanRequest: NamespaceStackPlanRequest{Namespaces: []string{"shop"}},
		PlanDigest: "sha256:one", Releases: []NamespaceStackReleaseConsent{{Namespace: "shop", Name: "cache", Revision: 4}}}
}

func TestTakeOverNamespaceStacksSendsThePlanAndEachReleaseAtItsRevision(t *testing.T) {
	var sent map[string]any
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/clusters/cluster-1/namespace-stack-take-over" ||
			r.Header.Get("Authorization") == "" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("request = %s %s %v", r.Method, r.URL.Path, r.Header)
		}
		sent = requestDocument(t, r)
		answerWith(http.StatusOK, `{"plan_digest":"sha256:one","stacks":[{"stack":"shop","outcome":"taken_over"}],"stays_outside":[]}`)(w, r)
	})
	taken, takeOverError := testClient.TakeOverNamespaceStacks(context.Background(), "cluster-1", takeOverRequest())
	if takeOverError != nil || len(taken.Stacks) != 1 || taken.Stacks[0].Outcome != TakeOverDone {
		t.Fatalf("taken = %+v, %v", taken, takeOverError)
	}
	want := map[string]any{"namespaces": []any{"shop"}, "plan_digest": "sha256:one",
		"releases": []any{map[string]any{"namespace": "shop", "name": "cache", "revision": float64(4)}}}
	if !reflect.DeepEqual(sent, want) {
		t.Errorf("sent %v\nwant %v", sent, want)
	}
}

// TestTakeOverNamespaceStacksReadsWhatBecameOfEachStackWhenItStopped pins
// that the platform's 500 with Stacks in it is an answer, not an error: it is
// the only place that says which releases Ankra manages by now.
func TestTakeOverNamespaceStacksReadsWhatBecameOfEachStackWhenItStopped(t *testing.T) {
	testClient := newTestClient(t, answerWith(http.StatusInternalServerError, partlyTakenOver))
	taken, takeOverError := testClient.TakeOverNamespaceStacks(context.Background(), "cluster-1", takeOverRequest())
	if takeOverError != nil {
		t.Fatalf("TakeOverNamespaceStacks: %v", takeOverError)
	}
	if taken.Detail == "" || len(taken.Stacks) != 2 || taken.Stacks[0].Outcome != TakeOverDone || taken.Stacks[1].Outcome != TakeOverUnknown {
		t.Fatalf("taken = %+v", taken)
	}
	if len(taken.RawJSON()) == 0 {
		t.Error("-o json prints the platform's own answer")
	}
}

func TestTakeOverNamespaceStacksTellsARefusalFromAnUnknownOutcome(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		statusCode int
		body       string
		isUnknown  bool
		want       string
	}{
		{"the plan moved", http.StatusConflict, `{"detail":"What runs in these namespaces changed."}`, false, "What runs in these namespaces changed."},
		{"the platform failed before it wrote", http.StatusInternalServerError, `{"detail":"Internal server error"}`, false, "Internal server error"},
		{"the agent did not answer", http.StatusGatewayTimeout, `{"error_code":"AGENT_TIMEOUT","detail":"The agent did not answer in time."}`, false,
			"The agent did not answer in time."},
		{"a proxy gave up", http.StatusGatewayTimeout, `<html>504 Gateway Time-out</html>`, true, "may have completed it"},
		{"a proxy lost the platform", http.StatusBadGateway, ``, true, "may have completed it"},
		{"the answer was cut off", http.StatusOK, `{"plan_digest":"sha256:one","stacks":[{"stack":"shop","outc`, true, "may have completed it"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			testClient := newTestClient(t, answerWith(testCase.statusCode, testCase.body))
			taken, takeOverError := testClient.TakeOverNamespaceStacks(context.Background(), "cluster-1", takeOverRequest())
			if taken != nil || takeOverError == nil || !strings.Contains(takeOverError.Error(), testCase.want) {
				t.Fatalf("taken = %+v, error = %v", taken, takeOverError)
			}
			var unknown *WriteOutcomeUnknownError
			if errors.As(takeOverError, &unknown) != testCase.isUnknown {
				t.Errorf("unknown outcome = %v, want %v: %v", !testCase.isUnknown, testCase.isUnknown, takeOverError)
			}
		})
	}
}

func TestTakeOverNamespaceStacksThatNobodyAnsweredIsAnUnknownOutcome(t *testing.T) {
	release := make(chan struct{})
	testClient := newTestClient(t, func(http.ResponseWriter, *http.Request) { <-release })
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, takeOverError := testClient.TakeOverNamespaceStacks(ctx, "cluster-1", takeOverRequest())
	var unknown *WriteOutcomeUnknownError
	if !errors.As(takeOverError, &unknown) || !strings.Contains(takeOverError.Error(), "ankra cluster inventory") {
		t.Fatalf("error = %v", takeOverError)
	}
}

func TestPreviewHelmReleaseUpgradeReadsHiddenValuesAsNotShown(t *testing.T) {
	var sent map[string]any
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/clusters/cluster-1/kubernetes/helm/releases/shop/cache/upgrade-preview" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		sent = requestDocument(t, r)
		answerWith(http.StatusOK, `{"revision":4,"chart_name":"redis","chart_version":"20.1.0","changes_apply_method":true,
			"hooks":[{"kind":"Job","name":"cache-check","events":["pre-upgrade"]}],
			"objects":{"changes":[{"api_version":"apps/v1","kind":"Deployment","namespace":"shop","name":"cache","action":"update",
			"restarts_pods":true,"generated":false,"field_count":2,"fields":[
			{"path":"spec.replicas","action":"change","from":2,"to":1,"managers":["kubectl-edit"],"generated":false},
			{"path":"spec.template.metadata.annotations.checksum","action":"change","from":null,"to":null,"managers":[],"generated":true}]}],
			"refusals":[],"unchecked":[],"checked_count":4,"is_truncated":false}}`)(w, r)
	})
	preview, previewError := testClient.PreviewHelmReleaseUpgrade(context.Background(), "cluster-1", "shop", "cache",
		HelmUpgradePreviewRequest{RegistryName: "bitnami", RegistryURL: "https://charts.example.com"})
	if previewError != nil {
		t.Fatalf("PreviewHelmReleaseUpgrade: %v", previewError)
	}
	if want := (map[string]any{"registry_name": "bitnami", "registry_url": "https://charts.example.com"}); !reflect.DeepEqual(sent, want) {
		t.Errorf("no version asked for is no version sent: %v", sent)
	}
	change := preview.Objects.Changes[0]
	if change.Name != "cache" || !change.RestartsPods || change.Fields[0].To != float64(1) || change.Fields[1].From != nil || change.Fields[1].To != nil {
		t.Errorf("change = %+v", change)
	}
}

func TestPreviewHelmReleaseUpgradeSurfacesWhyThereIsNoPreview(t *testing.T) {
	testClient := newTestClient(t, answerWith(http.StatusServiceUnavailable,
		`{"error_code":"AGENT_TOO_OLD","detail":"This cluster's agent is too old to preview a change. Upgrade the agent and try again.","retry_after":null}`))
	preview, previewError := testClient.PreviewHelmReleaseUpgrade(context.Background(), "cluster-1", "shop", "cache",
		HelmUpgradePreviewRequest{RegistryName: "bitnami", RegistryURL: "https://charts.example.com"})
	if preview != nil || previewError == nil || !strings.Contains(previewError.Error(), "too old to preview a change") {
		t.Fatalf("preview = %+v, error = %v", preview, previewError)
	}
}
