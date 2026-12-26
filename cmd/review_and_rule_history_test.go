package cmd

import (
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

const historyTestID = "0b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e"

// runHistoryCommand runs one command against a server that answers route with
// body, and returns what was asked, what was printed and the error.
func runHistoryCommand(t *testing.T, build func() *cobra.Command, route string, status int, body string, arguments ...string) (clusterParityRequest, string, error) {
	t.Helper()
	server := newClusterParityServer(t, map[string]string{route: body})
	if status != 0 {
		server.statuses[route] = status
	}
	stdout, _, runError := runFreshCommand(t, build(), apiClient, "", arguments...)
	requests := server.seen()
	if len(requests) != 1 {
		t.Fatalf("sent %d requests, want one: %+v", len(requests), requests)
	}
	if asked := requests[0].method + " " + requests[0].path; asked != route {
		t.Fatalf("asked %s, want %s", asked, route)
	}
	return requests[0], stdout, runError
}

func assertPrinted(t *testing.T, stdout string, runError error, wanted ...string) {
	t.Helper()
	if runError != nil {
		t.Fatal(runError)
	}
	for _, text := range wanted {
		if !strings.Contains(stdout, text) {
			t.Errorf("output lacks %q:\n%s", text, stdout)
		}
	}
}

func TestAICodeReviewHistory(t *testing.T) {
	const reviewsRoute = "GET /api/v1/org/ai-gateway/code-reviews"
	const review = `"id":"` + historyTestID + `","repo_owner":"my-org","repo_name":"portal","pull_request_number":42,"pull_request_title":"Add login",
		"pull_request_url":"https://example.com/pr/42","verdict":"request_changes","findings_count":2,"created_at":"2026-12-01T10:00:00Z"`
	request, stdout, runError := runHistoryCommand(t, newOrgAIReviewReviewsCommand, reviewsRoute, 0, `{"reviews":[{`+review+`}],"next_cursor":"next-1","period":"30d"}`,
		"list", "--repository", "my-org/portal", "--verdict", "request_changes", "--period", "30d", "--cursor", "c", "--limit", "5")
	assertPrinted(t, stdout, runError, "my-org/portal#42", "Add login", "request_changes", "--cursor next-1")
	if request.query != "cursor=c&limit=5&period=30d&repository=my-org%2Fportal&verdict=request_changes" {
		t.Errorf("query = %s", request.query)
	}
	request, stdout, runError = runHistoryCommand(t, newOrgAIReviewReviewsCommand, reviewsRoute, 0, `{"reviews":[],"next_cursor":null}`, "list")
	assertPrinted(t, stdout, runError, "No AI code reviews match.")
	if request.query != "" {
		t.Errorf("a plain list sent %s", request.query)
	}

	_, stdout, runError = runHistoryCommand(t, newOrgAIReviewReviewsCommand, reviewsRoute+"/"+historyTestID, 0, `{`+review+`,"summary":"Two problems.",
		"findings":[{"severity":"high","file":"login.go","line":12,"start_line":10,"title":"Token is logged","detail":"Drop it.","outcome":"addressed"},
		{"severity":"low","file":null,"line":null,"title":"Naming","detail":null,"outcome":"closed_unmerged"}],"findings_unreadable":false}`, "get", historyTestID)
	assertPrinted(t, stdout, runError, "Two problems.", "[high] Token is logged (addressed)", "login.go:10-12", "Drop it.", "[low] Naming (closed unmerged)")
	_, stdout, runError = runHistoryCommand(t, newOrgAIReviewReviewsCommand, reviewsRoute+"/"+historyTestID, 0, `{`+review+`,"findings":[],"findings_unreadable":true}`, "get", historyTestID)
	assertPrinted(t, stdout, runError, "could not be read")
	_, _, runError = runHistoryCommand(t, newOrgAIReviewReviewsCommand, reviewsRoute+"/"+historyTestID, http.StatusNotFound, `{"detail":"Review not found"}`, "get", historyTestID)
	if exitCodeFor(runError) != exitNotFound {
		t.Errorf("an unknown review: %v", runError)
	}

	request, stdout, runError = runHistoryCommand(t, newOrgAIReviewReviewsCommand, reviewsRoute+"/summary", 0, `{"period":"90d","pull_requests_reviewed":3,"reviews":4,"findings_raised":10,
		"findings_addressed":6,"findings_unaddressed":2,"findings_not_judged":2,"acted_on_share":0.75,"repositories":[{"repo_owner":"my-org","repo_name":"api","reviews":1,"acted_on_share":null}]}`,
		"summary", "--period", "90d")
	assertPrinted(t, stdout, runError, "Period: 90d", "my-org/api", "75%", "All")
	if request.query != "period=90d" {
		t.Errorf("query = %s", request.query)
	}
	_, stdout, runError = runHistoryCommand(t, newOrgAIReviewReviewsCommand, reviewsRoute+"/summary", 0, `{"period":"30d","reviews":0,"repositories":[]}`, "summary")
	assertPrinted(t, stdout, runError, "No AI code reviews in this period (30d).")
}

func TestAIRulesHistory(t *testing.T) {
	const route = "GET /api/v1/org/ai-rules/history"
	request, stdout, runError := runHistoryCommand(t, newAIRulesCommand, route, 0, `{"entries":[
		{"at":"2026-12-01T10:00:00Z","kind":"rule","target":"restart_pod","target_label":"Restart a pod","field":"mode","from":"ask","to":"auto","reason":"quiet month","actor":{"type":"user","name":"Ada","email":"ada@example.com"}},
		{"at":"2026-12-01T09:00:00Z","kind":"limit","target":"daily","target_label":"","field":"","from":null,"to":{"max":3},"reason":null,"actor":null}],"next_cursor":"n"}`,
		"history", "--kind", "rule,limit", "--kind", "pause", "--target", "restart_pod", "--limit", "2")
	assertPrinted(t, stdout, runError, "Restart a pod", "ask", "auto", "Ada", "quiet month", "daily", `{"max":3}`, "--cursor n")
	if request.query != "kind=rule&kind=limit&kind=pause&limit=2&target=restart_pod" {
		t.Errorf("query = %s", request.query)
	}
	_, stdout, runError = runHistoryCommand(t, newAIRulesCommand, route, 0, `{"entries":[],"next_cursor":null}`, "history")
	assertPrinted(t, stdout, runError, "No changes to the AI rules match.")
	if _, _, runError = runHistoryCommand(t, newAIRulesCommand, route, http.StatusUnauthorized, `{"detail":"Not authenticated"}`, "history"); exitCodeFor(runError) != exitAuth {
		t.Errorf("without a login: %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestSecurityFindingRemediationPlan(t *testing.T) {
	const route = "GET /api/v1/org/security/findings/" + historyTestID + "/remediation-plan"
	build := newSecurityFindingRemediationPlanCommand
	_, stdout, runError := runHistoryCommand(t, build, route, 0, `{"cve_id":"CVE-2026-1","package_name":"openssl","totals":{"images":7,"workloads":9,"clusters":2,"images_not_listed":1,"occurrences_not_read":4},"images":[
		{"image":"nginx:1","installed_versions":["3.0.1"],"fixed_versions":["3.0.2"],"workloads":1,"clusters":1,"route":"addon_upgrade","addon":{"addon_slug":"ingress","release_names":["edge"],"target_chart_version":"4.2.0","target_verdict":"verified"},
		 "placements":[{"cluster_name":"prod","namespace":"web","workload_kind":"Deployment","workload_name":"front"}],"placements_not_listed":3},
		{"image":"addon:2","route":"addon_upgrade","addon":{"addon_slug":"cache","target_chart_version":null,"target_verdict_reason":"No scan yet."}},
		{"image":"cni:1","route":"platform","platform":[{"cluster_name":"prod","addon_name":"network","installed_chart_version":"1.0","target_chart_version":null}]},
		{"image":"app:1","route":"application_rebuild","rebuild":{"state":"planned","application_name":"shop","repository":"my-org/shop"}},
		{"image":"app:2","route":"application_rebuild","rebuild":{"state":"blocked","application_name":"old","reason":"No Dockerfile."}},
		{"image":"redis:7","route":"image_update","candidate":{"state":"read","answer":{"summary":"7.2.5 carries the fix."}},"declarations":{"state":"declared","items":[{"cluster_name":"prod","stack_name":"data","member_kind":"manifest","member_name":"redis","gitops":{"repository":"my-org/gitops","file_path":"redis.yaml","line":12}}],"items_not_listed":2}},
		{"image":"mystery:1","route":"image_owner_unknown","candidate":{"state":"failed","detail":"The registry refused."},"declarations":{"state":"unknown","items":[],"detail":"The search failed."}},
		{"image":"plain:1","route":"no_fix"}]}`, historyTestID)
	assertPrinted(t, stdout, runError, "CVE-2026-1 in openssl: 7 images", "Installed 3.0.1, fixed in 3.0.2", "upgrade add-on ingress (edge) to 4.2.0 (verified)",
		"Runs on prod: web/Deployment front", "and in 3 more places", "no version that clears it is known. No scan yet.", "network on prod from 1.0 to no known version",
		"rebuild application shop from my-org/shop", "which Ankra cannot do: No Dockerfile.", "Newer image: 7.2.5 carries the fix.",
		"prod, stack data, manifest redis (my-org/gitops redis.yaml:12)", "and 2 more declarations", "Newer image: unknown. The registry refused.",
		"Declared in: unknown. The search failed.", "no fixed version is published yet", "1 more images are not listed", "4 more places were not read")
	_, stdout, runError = runHistoryCommand(t, build, route, 0, `{"cve_id":"CVE-2026-1","package_name":"openssl","totals":{},"images":[]}`, historyTestID)
	assertPrinted(t, stdout, runError, "not live in any image now")
	for _, totals := range []string{`{"images_not_listed":2}`, `{"occurrences_not_read":4}`} {
		_, stdout, runError = runHistoryCommand(t, build, route, 0, `{"cve_id":"CVE-2026-1","package_name":"openssl","totals":`+totals+`,"images":[]}`, historyTestID)
		assertPrinted(t, stdout, runError, "this answer is incomplete")
		if strings.Contains(stdout, "not live in any image") {
			t.Errorf("a partial answer %s reads as a no:\n%s", totals, stdout)
		}
	}
	_, stdout, runError = runHistoryCommand(t, build, route, 0, `{"cve_id":"CVE-2026-1","package_name":"openssl","totals":{},"images":[
		{"image":"app:3","route":"application_rebuild","rebuild":{"state":"failed","application_name":"shop","reason":"The plan timed out."},"declarations":{"state":"","items":[]}},
		{"image":"app:4","route":"image_update","declarations":{"state":"postponed","items":[],"detail":"Try later."}}]}`, historyTestID)
	assertPrinted(t, stdout, runError, "rebuild application shop; whether Ankra can do it is unknown. The plan timed out.",
		"Declared in: unknown. The platform answered a state this CLI does not know (-).", "does not know (postponed). Try later.")
	if strings.Contains(stdout, "cannot do") {
		t.Errorf("a rebuild plan that failed reads as a no:\n%s", stdout)
	}
	_, _, runError = runHistoryCommand(t, build, route, http.StatusConflict, `{"detail":"this finding is not in an image."}`, historyTestID)
	if runError == nil || !strings.Contains(runError.Error(), "not in an image") {
		t.Errorf("a finding outside an image: %v", runError)
	}
}

func TestHelmAddonCertifications(t *testing.T) {
	const route = "GET /api/v1/org/helm/addon-certifications"
	build := newHelmAddonCertificationsCommand
	const criteria = `"required_criteria":[{"key":"backup","title":"Backed up and restored"},{"key":"upgrade","title":"Upgraded"}]`
	_, stdout, runError := runHistoryCommand(t, build, route, 0, `{`+criteria+`,"result":[
		{"name":"postgresql","is_certified":true,"criteria":[{"key":"backup","is_met":true},{"key":"upgrade","is_met":true}],"verified_at":"2026-12-01T10:00:00Z"},
		{"name":"redis","is_certified":false,"criteria":[{"key":"backup","is_met":false}],"verified_at":null}]}`)
	assertPrinted(t, stdout, runError, "postgresql", "2026-12-01 10:00 UTC")
	for _, line := range strings.Split(stdout, "\n") {
		if !strings.Contains(line, "redis") {
			continue
		}
		columns := strings.Split(line, "│")
		if len(columns) != 7 || strings.TrimSpace(columns[3]) != "Backed up and restored" || strings.TrimSpace(columns[4]) != "Upgraded" {
			t.Errorf("a criterion nobody recorded reads as lacking: %q", line)
		}
	}
	_, stdout, runError = runHistoryCommand(t, build, route, 0, `{`+criteria+`,"result":[]}`)
	assertPrinted(t, stdout, runError, "No add-on has a certification record yet.")
	_, _, runError = runHistoryCommand(t, build, route, http.StatusNotFound, `{"detail":"Not Found"}`)
	if exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "not open to this organisation yet") {
		t.Errorf("while the surface is closed: %v", runError)
	}
	_, _, runError = runHistoryCommand(t, build, route, http.StatusForbidden, `{"detail":"permission_denied","permission":"charts.read"}`)
	if exitCodeFor(runError) != exitForbidden {
		t.Errorf("without the permission: %v", runError)
	}
}
