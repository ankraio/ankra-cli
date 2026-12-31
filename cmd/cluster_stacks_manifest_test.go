package cmd

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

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
	detail := &stackDetailFixture{"shop", http.StatusOK, fmt.Sprintf(`{
		"stack":{"name":"shop","lifecycle":"deployed_clean","draft_id":null,"state":"down",
			"variables":{"internal":"detail-only"},"manifests":[
				{"name":"tenant","resource_id":"second","manifest_base64":%q},
				{"name":"credentials","resource_id":"first","manifest_base64":%q,"job":{"status":"success"}},
				{"name":"detail-only","manifest_base64":%q}]},
		"errors":[{"message":"detail-only"}]}`, ns, secret, secret)}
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
		"manifests":[{"name":"api","draft":true,"resource_id":"one","namespace":null}]}`
	body := stackManifestBody("kind: Deployment\nmetadata: {namespace: orders}")
	member := fmt.Sprintf(`{"name":"api","draft":true,"resource_id":"one","manifest_base64":%q}`, body)
	view := `{"name":"shop","draft_id":"draft","lifecycle":"deployed_dirty","manifests":[` + member + `]}`
	for _, test := range []struct {
		name, view string
		want       bool
	}{
		{"same draft", view, true},
		{"wrong stack", strings.Replace(view, "shop", "other", 1), false},
		{"new draft", strings.Replace(view, `"draft_id":"draft"`, `"draft_id":"new"`, 1), false},
		{"closed draft", strings.Replace(view, "deployed_dirty", "deployed_clean", 1), false},
		{"deployed member", strings.Replace(view, "true", "false", 1), false},
		{"different name", strings.Replace(view, "api", "API", 1), false},
		{"recreated member", strings.Replace(view, "one", "two", 1), false},
		{"duplicate member", strings.Replace(view, member, member+","+member, 1), false},
		{"no matching member", strings.Replace(view, member, "", 1), false},
		{"missing view", "null", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			detail := &stackDetailFixture{"shop", http.StatusOK, `{"stack":` + test.view + `,"deployed_stack":` + view + `}`}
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
			out, err := stackReadHTTP(t, http.StatusOK, "", []string{row}, &stackDetailFixture{"shop", test.status, response}, "get", "shop")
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
		`{"name":"shop","manifests":[{"name":"api"},{"name":"api"}]}`,
		`{"name":"shop","manifests":[{"name":"api"}]},{"name":"SHOP","manifests":[{"name":"api"}]}`,
	} {
		out, err := stackReadCommand(t, http.StatusOK, input, "get", "shop")
		if err != nil || !strings.Contains(out, "kind: -") {
			t.Errorf("expected listing alone (%v): %s", err, out)
		}
	}
}
