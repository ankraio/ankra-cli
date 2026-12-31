package cmd

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"ankra/internal/client"

	"gopkg.in/yaml.v3"
)

func stackManifestBody(document string) string {
	return base64.StdEncoding.EncodeToString([]byte(document))
}

func TestStacksReadManifestIdentities(t *testing.T) {
	const row = `{"name":"shop","lifecycle":"deployed_clean","draft_id":null,
		"state":"up","last_deploy":{"operation_status":"failed","created_at":"2026-12-29T04:30:00Z"},
		"manifests":[
			{"name":"credentials","resource_id":"first","namespace":null,"manifest_base64":null,"state":"up","job":{"status":"failed"}},
			{"name":"tenant","resource_id":"second","namespace":null,"manifest_base64":"","state":"up","job":{"status":"success"}}]}`
	secret := stackManifestBody("apiVersion: v1\nkind: Secret\nmetadata: {name: key, namespace: orders}\nstringData: {key: detail-only}\n")
	ns := stackManifestBody("kind: Namespace\nmetadata: {name: orders}\n")
	// The second read has a different order and an extra member. Only
	// identities belong in the original row, even in structured output.
	detail := []stackDetailFixture{{"stacks/shop", http.StatusOK, fmt.Sprintf(`{
		"stack":{"name":"shop","lifecycle":"deployed_clean","draft_id":null,"state":"down",
			"variables":{"internal":"detail-only"},"manifests":[
				{"name":"tenant","resource_id":"second","manifest_base64":%q},
				{"name":"credentials","resource_id":"first","manifest_base64":%q,"job":{"status":"success"}},
				{"name":"detail-only","manifest_base64":%q}]},
		"errors":[{"message":"detail-only"}]}`, ns, secret, secret)}}
	pages := []string{`{"name":"other","manifests":[{"name":"credentials"}],"addons":[{"health_unknown_reason":"cluster_stopped"}]}`, row}
	for _, format := range []string{"", "json", "yaml"} {
		var previous string
		for _, verb := range []string{"get", "list"} {
			args := []string{verb, " SHOP "}
			if format != "" {
				args = append(args, "-o", format)
			}
			out, err := stackReadHTTP(t, http.StatusOK, "", pages, detail, args...)
			if err != nil {
				t.Fatal(err)
			}
			if previous != "" && previous != out {
				t.Errorf("list and get disagree in %s", format)
			}
			previous = out
			for _, private := range []string{"detail-only", secret, ns, "manifest_base64", "manifestbase64"} {
				if strings.Contains(out, private) {
					t.Errorf("unexpected detail %q in %s", private, out)
				}
			}
			if format == "" {
				for _, want := range []string{"kind: Secret\n      ├─ namespace: orders", "kind: Namespace\n      ├─ namespace: -",
					"job: Failed", "04:30 UTC · Failed", "Attention:    1"} {
					if !strings.Contains(out, want) {
						t.Errorf("missing %q in %s", want, out)
					}
				}
				continue
			}
			var got struct {
				State     string
				Manifests []struct {
					Name, Kind, Namespace string
					Job                   struct{ Status string }
				}
			}
			if format == "json" {
				err = json.Unmarshal([]byte(out), &got)
			} else {
				err = yaml.Unmarshal([]byte(out), &got)
			}
			if err != nil || got.State != "up" || len(got.Manifests) != 2 ||
				got.Manifests[0].Name != "credentials" || got.Manifests[0].Kind != "Secret" ||
				got.Manifests[0].Namespace != "orders" || got.Manifests[0].Job.Status != "failed" ||
				got.Manifests[1].Name != "tenant" || got.Manifests[1].Kind != "Namespace" || got.Manifests[1].Namespace != "" {
				t.Fatalf("unexpected %s (%v): %s", format, err, out)
			}
		}
	}
}

func TestStacksReadManifestSnapshots(t *testing.T) {
	const row = `{"name":"shop","draft_id":"draft","lifecycle":"deployed_dirty",
		"manifests":[{"name":"api","draft":false,"resource_id":"one","namespace":null},
			{"name":"added","draft":true,"resource_id":"two","kind":"Secret","namespace":"given"}]}`
	body := stackManifestBody("kind: Deployment\nmetadata: {namespace: orders}")
	member := fmt.Sprintf(`{"name":"api","draft":false,"resource_id":"one","manifest_base64":%q}`, body)
	view := `{"name":"shop","draft_id":"draft","lifecycle":"deployed_dirty","manifests":[` + member + `]}`
	for _, test := range []struct {
		name, view string
		want       bool
	}{
		{"same draft", view, true},
		{"wrong stack", strings.Replace(view, "shop", "other", 1), false},
		{"new draft", strings.Replace(view, `"draft_id":"draft"`, `"draft_id":"new"`, 1), false},
		{"closed draft", strings.Replace(view, "deployed_dirty", "deployed_clean", 1), false},
		{"newly edited member", strings.Replace(view, "false", "true", 1), false},
		{"different name", strings.Replace(view, "api", "API", 1), false},
		{"recreated member", strings.Replace(view, "one", "two", 1), false},
		{"duplicate member", strings.Replace(view, member, member+","+member, 1), false},
		{"no matching member", strings.Replace(view, member, "", 1), false},
		{"missing view", "null", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			detail := []stackDetailFixture{{"stacks/shop", http.StatusOK, `{"stack":` + test.view + `,"deployed_stack":` + view + `}`}}
			out, err := stackReadHTTP(t, http.StatusOK, "", []string{row}, detail, "get", "shop")
			if err != nil || strings.Contains(out, "kind: Deployment") != test.want || strings.Contains(out, "namespace: orders") != test.want {
				t.Errorf("wrong identity (%v): %s", err, out)
			}
		})
	}
}

func TestStacksReadManifestFallback(t *testing.T) {
	const row = `{"name":"shop","manifests":[{"name":"api"}]}`
	for _, test := range []struct {
		name   string
		status int
		data   string
	}{
		{"permission denied", http.StatusForbidden, `{"detail":"detail-only"}`},
		{"malformed response", http.StatusOK, `{"stack":`},
		{"bad base64", http.StatusOK, "%%%"},
		{"broken YAML", http.StatusOK, stackManifestBody("kind: Secret\nmetadata: [")},
		{"mixed documents", http.StatusOK, stackManifestBody("kind: Secret\n---\nkind: Service\nmetadata: {namespace: other}")},
		{"unexpected types", http.StatusOK, stackManifestBody("kind: 123\nmetadata: {namespace: true}")},
		{"invalid values", http.StatusOK, stackManifestBody("kind: 'detail-only: data'\nmetadata: {namespace: 'bad space'}")},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := test.data
			if !strings.HasPrefix(response, "{") {
				response = fmt.Sprintf(`{"stack":{"name":"shop","manifests":[{"name":"api","manifest_base64":%q}]}}`, response)
			}
			out, err := stackReadHTTP(t, http.StatusOK, "", []string{row}, []stackDetailFixture{{"stacks/shop", test.status, response}}, "get", "shop")
			if err != nil || strings.Contains(out, "detail-only") || !strings.Contains(out, "kind: -\n      ├─ namespace: -\n") {
				t.Errorf("expected unavailable identity (%v): %s", err, out)
			}
		})
	}
}

func TestStacksReadManifestListing(t *testing.T) {
	body := stackManifestBody("kind: Service\nmetadata: {namespace: live}")
	row := fmt.Sprintf(`{"name":"shop","manifests":[{"name":"api","manifest_base64":%q},
		{"name":"base","kind":"Secret","namespace":"given"}]}`, body)
	out, err := stackReadCommand(t, http.StatusOK, row, "get", "shop", "-o", "json")
	if err != nil || !strings.Contains(out, body) || !strings.Contains(out, `"kind": "Service"`) ||
		!strings.Contains(out, `"namespace": "live"`) || !strings.Contains(out, `"kind": "Secret"`) || !strings.Contains(out, `"namespace": "given"`) {
		t.Errorf("lost listing values (%v): %s", err, out)
	}
	for _, format := range []string{"json", "yaml"} {
		out, err := stackReadCommand(t, http.StatusOK, stackReadSample, "list", "-o", format)
		if err != nil || strings.Contains(out, "manifest_base64") || strings.Contains(out, "manifestbase64") {
			t.Errorf("empty body in %s (%v): %s", format, err, out)
		}
	}
	for _, input := range []string{
		`{"name":"shop","is_draft_only":true,"manifests":[{"name":"api","draft":true}]}`,
		`{"name":"shop","lifecycle":"draft_only","draft_id":"..","manifests":[{"name":"api","draft":true}]}`,
		`{"name":"shop","lifecycle":"deployed_dirty","is_draft_only":true,"draft_id":"draft","manifests":[{"name":"api"}]}`,
		`{"name":"shop","manifests":[{"name":"api"},{"name":"api"}]}`,
		`{"name":"shop","manifests":[{"name":"api"}]},{"name":"SHOP","manifests":[{"name":"api"}]}`,
	} {
		out, err := stackReadCommand(t, http.StatusOK, input, "get", "shop")
		if err != nil || !strings.Contains(out, "kind: -") {
			t.Errorf("expected listing alone (%v): %s", err, out)
		}
	}
}

func TestStacksReadManifestDraftOnly(t *testing.T) {
	const row = `{"name":"shop","lifecycle":"draft_only","is_draft_only":true,"draft_id":"draft","state":"draft",
		"manifests":[{"name":"api","draft":true,"state":"draft","resource_id":"one","manifest_base64":null},
			{"name":"tenant","draft":true,"state":"draft","resource_id":"two","manifest_base64":null}]}`
	body := stackManifestBody("kind: Service\nmetadata: {namespace: orders}")
	ns := stackManifestBody("kind: Namespace\nmetadata: {name: orders}")
	// The draft read has the draft's rows, without the listing's lifecycle
	// decoration. Its placeholder state must not displace the listed one.
	view := fmt.Sprintf(`{"stack":{"name":"shop","lifecycle":null,"is_draft_only":false,"draft_id":"draft","state":"creating",
		"variables":{"internal":"detail-only"},"manifests":[
			{"name":"tenant","draft":true,"state":"creating","resource_id":"two","manifest_base64":%q},
			{"name":"api","draft":true,"state":"creating","resource_id":"one","manifest_base64":%q}]}}`, ns, body)
	const path = "drafts/stacks/draft"
	detail := []stackDetailFixture{{path, http.StatusOK, view}}
	for _, verb := range []string{"get", "list"} {
		out, err := stackReadHTTP(t, http.StatusOK, "", []string{row}, detail, verb, "shop")
		if err != nil || !strings.Contains(out, "kind: Service\n      ├─ namespace: orders") ||
			!strings.Contains(out, "kind: Namespace\n      ├─ namespace: -") {
			t.Errorf("%s lost draft identity (%v): %s", verb, err, out)
		}
		out, err = stackReadHTTP(t, http.StatusOK, "", []string{row}, detail, verb, "shop", "-o", "json")
		var got struct {
			Lifecycle, State string
			Manifests        []struct{ Name, Kind, Namespace, State string }
		}
		if err != nil || json.Unmarshal([]byte(out), &got) != nil || got.Lifecycle != "draft_only" || got.State != "draft" ||
			len(got.Manifests) != 2 || got.Manifests[0].Name != "api" || got.Manifests[0].Kind != "Service" ||
			got.Manifests[0].Namespace != "orders" || got.Manifests[0].State != "draft" || got.Manifests[1].Kind != "Namespace" ||
			strings.Contains(out, "manifest_base64") || strings.Contains(out, "resource_id") || strings.Contains(out, "detail-only") {
			t.Errorf("%s unexpected draft output (%v): %s", verb, err, out)
		}
	}

	for _, test := range []struct {
		name   string
		status int
		data   string
	}{
		{"discarded", http.StatusGone, `{"detail":{"message":"detail-only"}}`},
		{"renamed", http.StatusOK, strings.Replace(view, "shop", "other", 1)},
		{"different draft", http.StatusOK, strings.Replace(view, `"draft_id":"draft"`, `"draft_id":"other"`, 1)},
		{"deployed", http.StatusOK, strings.Replace(view, `"lifecycle":null`, `"lifecycle":"deployed_dirty"`, 1)},
		{"member replaced", http.StatusOK, strings.Replace(view, `"one"`, `"three"`, 1)},
		{"member ID missing", http.StatusOK, strings.Replace(view, `"one"`, "null", 1)},
		{"malformed members", http.StatusOK, `{"stack":{"name":"shop","draft_id":"draft","manifests":{}}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			detail := []stackDetailFixture{{path, test.status, test.data}}
			out, err := stackReadHTTP(t, http.StatusOK, "", []string{row}, detail, "get", "shop")
			if err != nil || strings.Contains(out, "kind: Service") || strings.Contains(out, "namespace: orders") ||
				strings.Contains(out, "detail-only") || !strings.Contains(out, "kind: -") {
				t.Errorf("unexpected draft identity (%v): %s", err, out)
			}
		})
	}
}

func TestStacksReadManifestMissingIDs(t *testing.T) {
	body := stackManifestBody("kind: Service\nmetadata: {namespace: orders}")
	for _, test := range []struct {
		name, listed, detail string
		want                 bool
	}{
		{"older replies without IDs", "", "", true},
		{"missing deployed ID", `"resource_id":"one",`, "", false},
		{"missing listing ID", "", `"resource_id":"one",`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := `{"name":"shop","manifests":[{` + test.listed + `"name":"api"}]}`
			view := fmt.Sprintf(`{"stack":{"name":"shop","manifests":[{%s"name":"api","manifest_base64":%q}]}}`, test.detail, body)
			out, err := stackReadHTTP(t, http.StatusOK, "", []string{row}, []stackDetailFixture{{"stacks/shop", http.StatusOK, view}}, "get", "shop")
			if err != nil || strings.Contains(out, "kind: Service") != test.want || strings.Contains(out, "namespace: orders") != test.want {
				t.Errorf("unexpected identity (%v): %s", err, out)
			}
		})
	}
}

func TestStacksReadManifestMixedDraft(t *testing.T) {
	const row = `{"name":"shop","lifecycle":"deployed_dirty","draft_id":"draft","manifests":[
		{"name":"moved","draft":true,"state":"creating","resource_id":"draft-moved"},
		{"name":"added","draft":true,"state":"creating","resource_id":"draft-added"},
		{"name":"stable","draft":false,"state":"up","resource_id":"live"}]}`
	moved := stackManifestBody("kind: ConfigMap\nmetadata: {namespace: orders}")
	added := stackManifestBody("kind: Service\nmetadata: {namespace: sales}")
	stable := stackManifestBody("kind: Deployment\nmetadata: {namespace: apps}")
	// A position edit has a draft row but keeps the deployed ID and
	// draft=false in the named view. An addition has no ID in that view.
	draft := fmt.Sprintf(`{"stack":{"name":"shop","draft_id":"draft","lifecycle":null,"is_draft_only":false,"manifests":[
		{"name":"added","draft":true,"state":"creating","resource_id":"draft-added","manifest_base64":%q},
		{"name":"moved","draft":true,"state":"creating","resource_id":"draft-moved","position":{"x":320,"y":140},"manifest_base64":%q}]}}`, added, moved)
	named := fmt.Sprintf(`{"stack":{"name":"shop","draft_id":"draft","lifecycle":"deployed_dirty","manifests":[
		{"name":"stable","draft":false,"resource_id":"live","manifest_base64":%q},
		{"name":"added","draft":true,"state":"creating","resource_id":null,"manifest_base64":%q},
		{"name":"moved","draft":false,"resource_id":"deployed-moved","manifest_base64":%q}]}}`, stable, added, moved)
	const denied = `{"detail":"detail-only"}`
	draftOK := stackDetailFixture{"drafts/stacks/draft", http.StatusOK, draft}
	namedOK := stackDetailFixture{"stacks/shop", http.StatusOK, named}
	replaced := stackDetailFixture{draftOK.path, http.StatusOK, strings.Replace(draft, "draft-added", "replacement", 1)}
	type identity struct{ Kind, Namespace string }
	movedID := identity{"ConfigMap", "orders"}
	addedID := identity{"Service", "sales"}
	stableID := identity{"Deployment", "apps"}
	for _, test := range []struct {
		name         string
		draft, named stackDetailFixture
		want         []identity
	}{
		{"both views", draftOK, namedOK, []identity{movedID, addedID, stableID}},
		{"recreated addition", replaced, namedOK, []identity{movedID, {}, stableID}},
		{"draft unavailable", stackDetailFixture{draftOK.path, http.StatusForbidden, denied}, namedOK, []identity{{}, {}, stableID}},
		{"named unavailable", draftOK, stackDetailFixture{namedOK.path, http.StatusForbidden, denied}, []identity{movedID, addedID, {}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, verb := range []string{"list", "get"} {
				details := []stackDetailFixture{test.draft, test.named}
				out, err := stackReadHTTP(t, http.StatusOK, "", []string{row}, details, verb, "shop", "-o", "json")
				var got struct{ Manifests []identity }
				if err != nil || json.Unmarshal([]byte(out), &got) != nil || !slices.Equal(got.Manifests, test.want) ||
					strings.Contains(out, "manifest_base64") || strings.Contains(out, "detail-only") {
					t.Errorf("%s want %v (%v): %s", verb, test.want, err, out)
				}
			}
		})
	}
}

func TestStacksReadManifestDraftMembers(t *testing.T) {
	const row = `{"name":"shop","lifecycle":"deployed_dirty","draft_id":"draft","manifests":[
		{"name":"api","draft":true,"state":"creating","resource_id":"one"},
		{"name":"base","draft":false,"kind":"ConfigMap","namespace":"given"}]}`
	body := stackManifestBody("kind: Service\nmetadata: {namespace: orders}")
	view := fmt.Sprintf(`{"stack":{"name":"shop","draft_id":"draft","lifecycle":null,"manifests":[
		{"name":"api","draft":true,"state":"creating","resource_id":"one","manifest_base64":%q}]}}`, body)
	for _, test := range []struct {
		name, view string
		want       bool
	}{
		{"only draft needed", view, true},
		{"deployed marker", strings.Replace(view, "true", "false", 1), false},
		{"missing ID", strings.Replace(view, `"one"`, "null", 1), false},
		{"wrong lifecycle", strings.Replace(view, "null", `"draft_only"`, 1), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			details := []stackDetailFixture{{"drafts/stacks/draft", http.StatusOK, test.view}}
			out, err := stackReadHTTP(t, http.StatusOK, "", []string{row}, details, "get", "shop")
			if err != nil || strings.Contains(out, "kind: Service") != test.want ||
				strings.Contains(out, "namespace: orders") != test.want || !strings.Contains(out, "namespace: given") {
				t.Errorf("unexpected draft identity (%v): %s", err, out)
			}
		})
	}
	for _, input := range []string{
		strings.Replace(row, `"one"`, "null", 1),
		strings.Replace(row, `"one"`, `" "`, 1),
		strings.Replace(row, `"draft_id":"draft"`, `"draft_id":".."`, 1),
	} {
		out, err := stackReadCommand(t, http.StatusOK, input, "list", "shop")
		if err != nil || !strings.Contains(out, "kind: -") {
			t.Errorf("unmatchable draft row (%v): %s", err, out)
		}
	}
}

func TestStacksReadManifestDeclaredNamespace(t *testing.T) {
	const row = `{"name":"shop","manifests":[{"name":"api"}]}`
	for _, test := range []struct {
		namespace, want string
	}{
		{"${{ ankra.stack_name }}", "${{ ankra.stack_name }}"},
		{"ingress-${{ankra.env}}", "ingress-${{ankra.env}}"},
		{"${{ ankra.env }}-${{   ankra.stack_name   }}", "${{ ankra.env }}-${{   ankra.stack_name   }}"},
		{"UPPER-${{ ankra.stack_name }}", ""},
		{"${{ ankra.env }}_system", ""},
		{"${{ other.env }}", ""},
		{"${{ ankra.env", ""},
		{"${{ ankra.env\n}}", ""},
	} {
		t.Run(test.namespace, func(t *testing.T) {
			body := stackManifestBody(fmt.Sprintf("kind: Service\nmetadata:\n  name: api\n  namespace: %q\n", test.namespace))
			details := []stackDetailFixture{{"stacks/shop", http.StatusOK, fmt.Sprintf(`{"stack":{"name":"shop","manifests":[{"name":"api","manifest_base64":%q}]}}`, body)}}
			out, err := stackReadHTTP(t, http.StatusOK, "", []string{row}, details, "get", "shop")
			if err != nil || !strings.Contains(out, "kind: Service\n      ├─ namespace: "+valueOrDashString(test.want)+"\n") {
				t.Errorf("unexpected declared namespace (%v): %s", err, out)
			}
			out, err = stackReadHTTP(t, http.StatusOK, "", []string{row}, details, "list", "shop", "-o", "json")
			var got struct{ Manifests []struct{ Namespace string } }
			if err != nil || json.Unmarshal([]byte(out), &got) != nil || len(got.Manifests) != 1 || got.Manifests[0].Namespace != test.want {
				t.Errorf("wrong namespace in JSON (%v): %s", err, out)
			}
		})
	}
}

func TestStacksReadManifestKindNames(t *testing.T) {
	const row = `{"name":"shop","manifests":[{"name":"api"}]}`
	for _, test := range []struct {
		kind, want string
	}{
		{"A", "A"},
		{"My-App2", "My-App2"},
		{"X--2", "X--2"},
		{"A" + strings.Repeat("-", 61) + "0", "A" + strings.Repeat("-", 61) + "0"},
		{"A" + strings.Repeat("-", 62) + "0", ""},
		{"-App", ""},
		{"App-", ""},
		{"3App", ""},
		{"App.v1", ""},
	} {
		t.Run(test.kind, func(t *testing.T) {
			body := stackManifestBody(fmt.Sprintf("kind: %q\nmetadata: {name: api, namespace: orders}\n", test.kind))
			details := []stackDetailFixture{{"stacks/shop", http.StatusOK, fmt.Sprintf(`{"stack":{"name":"shop","manifests":[{"name":"api","manifest_base64":%q}]}}`, body)}}
			out, err := stackReadHTTP(t, http.StatusOK, "", []string{row}, details, "get", "shop", "-o", "json")
			var got struct{ Manifests []struct{ Kind string } }
			if err != nil || json.Unmarshal([]byte(out), &got) != nil || len(got.Manifests) != 1 || got.Manifests[0].Kind != test.want {
				t.Errorf("unexpected manifest kind (%v): %s", err, out)
			}
		})
	}
}

type manifestDraftLookup struct{ calls int }

func (d *manifestDraftLookup) GetClusterStackDraft(context.Context, string, string) (client.ClusterStackDocument, error) {
	d.calls++
	return nil, context.Canceled
}

func TestStacksReadManifestSkipsCancelledDraftLookup(t *testing.T) {
	previous := apiClient
	t.Cleanup(func() { apiClient = previous })
	lookup := &manifestDraftLookup{}
	apiClient = adaptMockClient(lookup)
	stack := client.ClusterStackListItem{
		Name: "shop", DraftID: "draft-1", Lifecycle: "deployed_dirty",
		Manifests: []client.StackManifest{{
			Name: "api", ResourceID: "row-1", StackPartReport: client.StackPartReport{Draft: true},
		}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fillStackManifestIdentities(ctx, "cluster", &stack, nil)
	if lookup.calls != 0 {
		t.Fatal("started a draft lookup after cancellation")
	}
	fillStackManifestIdentities(context.Background(), "cluster", &stack, nil)
	if lookup.calls != 1 {
		t.Fatalf("draft lookups with a live context = %d, want 1", lookup.calls)
	}
}
