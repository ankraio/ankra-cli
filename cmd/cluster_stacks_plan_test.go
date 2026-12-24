package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// namespaceStackMock answers the plan, the take-over and the preview from the
// platform's own documents and records what each was asked.
type namespaceStackMock struct {
	plan             string
	planError        error
	taken            string
	takeOverError    error
	preview          string
	previewError     error
	registries       []client.HelmRegistryListItem
	planRequests     []client.NamespaceStackPlanRequest
	takeOverRequests []client.NamespaceStackTakeOverRequest
	previewRequests  []client.HelmUpgradePreviewRequest
	previewedRelease string
}

func (m *namespaceStackMock) GetClusterByID(clusterID string) (client.ClusterListItem, error) {
	return client.ClusterListItem{ID: clusterID, Name: "prod"}, nil
}

func (m *namespaceStackMock) ListHelmRegistries(options *client.ListHelmRegistriesOptions) (*client.ListHelmRegistriesResponse, error) {
	return &client.ListHelmRegistriesResponse{Result: m.registries, Pagination: client.Pagination{TotalPages: 1, TotalCount: len(m.registries)}}, nil
}

func (m *namespaceStackMock) GetNamespaceStackPlan(ctx context.Context, clusterID string, request client.NamespaceStackPlanRequest) (*client.NamespaceStackPlan, error) {
	m.planRequests = append(m.planRequests, request)
	if m.planError != nil {
		return nil, m.planError
	}
	plan := &client.NamespaceStackPlan{RawDocument: client.NewRawDocument([]byte(m.plan))}
	return plan, json.Unmarshal([]byte(m.plan), plan)
}

func (m *namespaceStackMock) TakeOverNamespaceStacks(ctx context.Context, clusterID string, request client.NamespaceStackTakeOverRequest) (*client.NamespaceStackTakeOver, error) {
	m.takeOverRequests = append(m.takeOverRequests, request)
	if m.takeOverError != nil {
		return nil, m.takeOverError
	}
	taken := &client.NamespaceStackTakeOver{RawDocument: client.NewRawDocument([]byte(m.taken))}
	return taken, json.Unmarshal([]byte(m.taken), taken)
}

func (m *namespaceStackMock) PreviewHelmReleaseUpgrade(ctx context.Context, clusterID, namespace, releaseName string, request client.HelmUpgradePreviewRequest) (*client.HelmUpgradePreview, error) {
	m.previewRequests = append(m.previewRequests, request)
	m.previewedRelease = namespace + "/" + releaseName
	if m.previewError != nil {
		return nil, m.previewError
	}
	preview := &client.HelmUpgradePreview{RawDocument: client.NewRawDocument([]byte(m.preview))}
	return preview, json.Unmarshal([]byte(m.preview), preview)
}

// runNamespaceStackCommand runs command with typed on its standard input and
// answers its output, its error output and its error.
func runNamespaceStackCommand(t *testing.T, mock *namespaceStackMock, command *cobra.Command, typed string, arguments ...string) (string, string, error) {
	t.Helper()
	setMockClient(t, mock)
	resetCommandFlags(t, command)
	t.Cleanup(func() { resetCommandFlags(t, command) })
	output, errorOutput := new(bytes.Buffer), new(bytes.Buffer)
	rootCmd.SetOut(output)
	rootCmd.SetErr(errorOutput)
	rootCmd.SetIn(strings.NewReader(typed))
	t.Cleanup(func() { rootCmd.SetIn(nil) })
	path := strings.Fields(strings.TrimPrefix(command.CommandPath(), "ankra "))
	rootCmd.SetArgs(append(append(path, arguments...), "--cluster", inventoryTestClusterID))
	executeError := rootCmd.Execute()
	return output.String(), errorOutput.String(), executeError
}

var bitnamiRegistry = client.HelmRegistryListItem{Name: "bitnami", URL: "https://charts.example.com/bitnami"}

// wholeShop asks for every Stack of namespace shop.
var wholeShop = client.NamespaceStackPlanRequest{Namespaces: []string{"shop"}, Stacks: []string{}}

// readyPlan is a plan with one release that holds a secret, one that does
// not, a manifest, and a question nobody has to answer.
const readyPlan = `{"digest":"sha256:read","plan_digest":"sha256:reviewed","ready":true,"take_over_offered":true,
	"cluster_id":"0f2f8d3a-5b39-4f43-9a1c-6b0f1e2d3c4b","namespaces":["shop"],"read_at":"2026-12-24T03:20:00Z",
	"questions":[{"id":"map/x","kind":"map","target":"StorageClass/fast","question":"StorageClass fast is cluster-wide. Is it in place?",
	"proposed":"prerequisite","choices":["prerequisite","ignore"],"blocking":false}],
	"secrets":[{"id":"addon/cache/auth.password","kind":"release_value","stack":"shop","member":"cache","member_kind":"addon","path":"auth.password"}],
	"stacks":[{"name":"shop","reason":"Carries cache and web.","addons":[
	{"name":"cache","namespace":"shop","chart_name":"redis","chart_version":"20.1.0",
	"source":{"registry_name":"bitnami","registry_url":"https://charts.example.com/bitnami"},
	"revision":4,"release":{"name":"cache","namespace":"shop","status":"deployed","revision":5}},
	{"name":"web","namespace":"shop","chart_name":"web","chart_version":"1.2.3",
	"source":{"registry_name":"own","registry_url":"https://charts.example.com/own","chart_version":"v1.2.3"},
	"revision":1,"release":{"name":"web","namespace":"shop","status":"deployed","revision":1}}],
	"manifests":[{"name":"shop-namespace","kind":"Namespace","namespace":"shop"}]}],"not_read":[]}`

// askingPlan is a plan three questions hold back.
const askingPlan = `{"plan_digest":"sha256:asking","ready":false,"take_over_offered":true,"namespaces":["shop"],"read_at":"2026-12-24T03:20:00Z",
	"questions":[
	{"id":"map/x","kind":"map","target":"StorageClass/fast","question":"StorageClass fast is cluster-wide.","choices":["ignore"],"blocking":false},
	{"id":"chart_source/shop/cache","kind":"chart_source","target":"release/shop/cache","question":"Which registry does cache come from?",
	"choices":["connect_registry","choose_registry"],"blocking":true},
	{"id":"release_not_deployed/shop/old","kind":"release_not_deployed","target":"release/shop/old","question":"Release old is failed.",
	"choices":["leave_out","carry"],"blocking":true},
	{"id":"type_not_read/CronJob/*","kind":"type_not_read","target":"CronJob","question":"The CronJobs of shop could not be read.",
	"choices":["read_again","leave_out"],"blocking":true}],
	"secrets":[],"stacks":[{"name":"shop","reason":"Carries cache.","addons":[{"name":"cache","namespace":"shop","chart_name":"redis",
	"chart_version":"20.1.0","source":null,"revision":4,"release":{"name":"cache","namespace":"shop","revision":4}}],"manifests":[]}],
	"not_read":[{"api_version":"batch/v1","kind":"CronJob","namespaces":["shop"],"reason":"the agent did not answer in time"}]}`

func wantInOutput(t *testing.T, output string, wanted ...string) {
	t.Helper()
	for _, want := range wanted {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
}

func wantExitCode(t *testing.T, commandError error, want int) {
	t.Helper()
	if got := exitCodeFor(commandError); got != want {
		t.Errorf("exit code = %d, want %d (%v)", got, want, commandError)
	}
}

func TestClusterStacksPlanShowsEachReleaseAndWhereItsSecretsAre(t *testing.T) {
	mock := &namespaceStackMock{plan: readyPlan}
	output, _, planError := runNamespaceStackCommand(t, mock, clusterStacksPlanCmd, "", "--namespace", "shop")
	if planError != nil {
		t.Fatalf("plan: %v", planError)
	}
	wantInOutput(t, output, "Cluster:     prod", "Plan:        sha256:reviewed", "Stack shop: Carries cache and web.",
		"redis 20.1.0", "shop/cache revision 4", "auth.password", "shop-namespace", "[to know] StorageClass fast is cluster-wide.",
		"The plan is ready.",
		"ankra cluster helm upgrade-preview cache --namespace shop --registry bitnami\n",
		"ankra cluster helm upgrade-preview web --namespace shop --registry own --version v1.2.3\n")
	if strings.Contains(output, "must answer") {
		t.Errorf("nothing holds this plan back:\n%s", output)
	}
	if request := mock.planRequests[0]; !reflect.DeepEqual(request, wholeShop) {
		t.Errorf("request = %+v", request)
	}
}

func TestClusterStacksPlanOffersNoTakeOverWhereThePlatformDoesNot(t *testing.T) {
	mock := &namespaceStackMock{plan: strings.Replace(readyPlan, `"take_over_offered":true,`, "", 1)}
	output, _, planError := runNamespaceStackCommand(t, mock, clusterStacksPlanCmd, "", "--namespace", "shop")
	if planError != nil {
		t.Fatalf("plan: %v", planError)
	}
	if strings.Contains(output, "take-over") || !strings.Contains(output, "The plan is ready.") {
		t.Errorf("a platform that does not offer it gets no pointer to it:\n%s", output)
	}
}

func TestClusterStacksPlanSaysHowEachOpenQuestionIsAnswered(t *testing.T) {
	output, _, planError := runNamespaceStackCommand(t, &namespaceStackMock{plan: askingPlan}, clusterStacksPlanCmd, "", "--namespace", "shop")
	if planError != nil {
		t.Fatalf("plan: %v", planError)
	}
	wantInOutput(t, output,
		"[must answer] Which registry does cache come from?\n      connect the registry first ('ankra helm registries create'), or --chart-source shop/cache=<registry>\n",
		"[must answer] Release old is failed.\n      --leave-out shop/old, or --carry shop/old\n",
		"[must answer] The CronJobs of shop could not be read.\n      read the plan again, or --leave-out-type 'type_not_read/CronJob/*'\n",
		"CronJob (batch/v1) in shop: the agent did not answer in time",
		"The plan is not ready", "not known")
	if strings.Contains(output, "take-over") {
		t.Errorf("a plan that is not ready is not offered:\n%s", output)
	}
	if strings.Index(output, "must answer") > strings.Index(output, "to know") {
		t.Errorf("what holds the plan back comes first:\n%s", output)
	}
}

func TestClusterStacksPlanSendsTheAnswersTheFlagsGive(t *testing.T) {
	mock := &namespaceStackMock{plan: readyPlan, registries: []client.HelmRegistryListItem{
		{Name: "bitnami-mirror", URL: "https://mirror.example.com"}, bitnamiRegistry, bitnamiRegistry}}
	output, _, planError := runNamespaceStackCommand(t, mock, clusterStacksPlanCmd, "", "--namespace", "shop,billing", "--stack", "shop",
		"--chart-source", " shop / cache = bitnami @ 20.1.0", "--carry", "shop/ old", "--leave-out", "shop/gone ",
		"--leave-out-type", "type_not_read/shop/CronJob", "-o", "json")
	if planError != nil {
		t.Fatalf("plan: %v", planError)
	}
	want := client.NamespaceStackPlanRequest{Namespaces: []string{"shop", "billing"}, Stacks: []string{"shop"},
		Answers: &client.NamespaceStackAnswers{
			ChartSources: map[string]client.NamespaceStackChartSource{
				"shop/cache": {RegistryName: "bitnami", RegistryURL: bitnamiRegistry.URL, ChartVersion: "20.1.0"}},
			Releases:     map[string]string{"shop/old": "carry", "shop/gone": "leave_out"},
			TypesLeftOut: []string{"type_not_read/shop/CronJob"}}}
	if !reflect.DeepEqual(mock.planRequests[0], want) {
		t.Errorf("request = %+v\nwant %+v", mock.planRequests[0], want)
	}
	var document map[string]any
	if decodeError := json.Unmarshal([]byte(output), &document); decodeError != nil || document["digest"] != "sha256:read" {
		t.Errorf("-o json prints the platform's whole answer: %v\n%s", decodeError, output)
	}
}

func TestClusterStacksPlanRefusesFlagsItCannotSend(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		arguments []string
		exitCode  int
		want      string
	}{
		{"no namespace", nil, exitUsage, "--namespace"},
		{"too many namespaces", []string{"-n", "a,b,c,d,e,f,g,h,i,j,k,l,m,n,o,p,q,r,s,t,u"}, exitUsage, "at most 20"},
		{"a release without its namespace", []string{"-n", "shop", "--leave-out", "cache"}, exitUsage, "--leave-out shop/cache"},
		{"one release answered twice", []string{"-n", "shop", "--carry", "shop/old", "--leave-out", "shop/old"}, exitUsage, "both --carry and --leave-out"},
		{"a chart source without a registry", []string{"-n", "shop", "--chart-source", "shop/cache="}, exitUsage, "--chart-source"},
		{"a chart source with an empty version", []string{"-n", "shop", "--chart-source", "shop/cache=bitnami@"}, exitUsage, "--chart-source"},
		{"two chart sources for one release", []string{"-n", "shop", "--chart-source", "shop/cache=bitnami,shop/cache=other"}, exitUsage, "twice"},
		{"a registry that is not connected", []string{"-n", "shop", "--chart-source", "shop/cache=bit"}, exitNotFound, "no Helm registry named bit "},
		{"a name two registries have", []string{"-n", "shop", "--chart-source", "shop/cache=twin"}, exitError, "https://one.example.com and https://two.example.com"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			mock := &namespaceStackMock{plan: readyPlan, registries: []client.HelmRegistryListItem{bitnamiRegistry,
				{Name: "twin", URL: "https://one.example.com"}, {Name: "twin", URL: "https://two.example.com"}}}
			_, _, planError := runNamespaceStackCommand(t, mock, clusterStacksPlanCmd, "", testCase.arguments...)
			if planError == nil || !strings.Contains(planError.Error(), testCase.want) || len(mock.planRequests) != 0 {
				t.Fatalf("error = %v, %d requests", planError, len(mock.planRequests))
			}
			wantExitCode(t, planError, testCase.exitCode)
		})
	}
}

func TestClusterStacksPlanWhereItIsNotOfferedIsNotFound(t *testing.T) {
	mock := &namespaceStackMock{planError: &client.UnexpectedResponseError{StatusCode: http.StatusNotFound}}
	_, _, planError := runNamespaceStackCommand(t, mock, clusterStacksPlanCmd, "", "--namespace", "shop")
	wantExitCode(t, planError, exitNotFound)
	if planError == nil || !strings.Contains(planError.Error(), "cluster prod") {
		t.Errorf("error = %v", planError)
	}
}

const everyStackTaken = `{"plan_digest":"sha256:reviewed","stacks":[{"stack":"shop","outcome":"taken_over","releases":[
	{"namespace":"shop","name":"cache","revision":4,"addon":"cache"},{"namespace":"shop","name":"web","revision":1,"addon":"web"}],
	"secrets_stored":1,"commit_url":"https://git.example.com/commit/1","warnings":["Self-healing is off."]}],
	"stays_outside":[{"kind":"Namespace","name":"shop"},{"kind":"ConfigMap","namespace":"shop","name":"flags"}]}`

// TestClusterStacksTakeOverIsHiddenWhileItIsClosedToCustomers pins that help
// and the command tree do not offer what the platform refuses nearly
// everyone. The change that opens take_over_helm_releases lists the command
// and turns this round (ankra-ekcw03).
func TestClusterStacksTakeOverIsHiddenWhileItIsClosedToCustomers(t *testing.T) {
	if !clusterStacksTakeOverCmd.Hidden {
		t.Error("ankra cluster stacks take-over is hidden while take_over_helm_releases is closed to customers")
	}
	for _, listed := range []*cobra.Command{clusterStacksPlanCmd, clusterHelmUpgradePreviewCmd} {
		if listed.Hidden || strings.Contains(listed.Long, "take-over") {
			t.Errorf("%s is for every organisation and does not point to a hidden command", listed.CommandPath())
		}
	}
}

func TestClusterStacksTakeOverAsksThenSendsExactlyThePlanItShowed(t *testing.T) {
	mock := &namespaceStackMock{plan: readyPlan, taken: everyStackTaken}
	output, errorOutput, takeOverError := runNamespaceStackCommand(t, mock, clusterStacksTakeOverCmd, "y\n", "--namespace", "shop")
	if takeOverError != nil {
		t.Fatalf("take-over: %v", takeOverError)
	}
	wantInOutput(t, errorOutput, "On cluster prod, Ankra takes over:", "Helm release shop/cache revision 4 (redis 20.1.0), as add-on cache of Stack shop",
		"Helm release shop/web revision 1", "Nothing on the cluster changes now.", "1 secret value is kept in the organisation's secrets.",
		"Take over 2 Helm releases?")
	wantInOutput(t, output, "Stack shop: Ankra manages it from now on.", "Helm release shop/cache is add-on cache", "1 secret value is kept in the organisation's secrets",
		"Commit: https://git.example.com/commit/1", "Warning: Self-healing is off.", "Namespace shop", "ConfigMap shop/flags")
	want := client.NamespaceStackTakeOverRequest{NamespaceStackPlanRequest: wholeShop,
		PlanDigest: "sha256:reviewed", Releases: []client.NamespaceStackReleaseConsent{
			{Namespace: "shop", Name: "cache", Revision: 4}, {Namespace: "shop", Name: "web", Revision: 1}}}
	if len(mock.takeOverRequests) != 1 || !reflect.DeepEqual(mock.takeOverRequests[0], want) {
		t.Errorf("requests = %+v\nwant %+v", mock.takeOverRequests, want)
	}
}

func TestClusterStacksTakeOverSendsNothingUnlessThePersonSaysYes(t *testing.T) {
	for name, typed := range map[string]string{"no": "n\n", "just enter": "\n", "nobody there": ""} {
		t.Run(name, func(t *testing.T) {
			mock := &namespaceStackMock{plan: readyPlan, taken: everyStackTaken}
			_, _, takeOverError := runNamespaceStackCommand(t, mock, clusterStacksTakeOverCmd, typed, "--namespace", "shop")
			wantExitCode(t, takeOverError, exitCancelled)
			if len(mock.takeOverRequests) != 0 {
				t.Errorf("sent %+v", mock.takeOverRequests)
			}
		})
	}
}

func TestClusterStacksTakeOverWithoutAskingNeedsTheReviewedPlan(t *testing.T) {
	mock := &namespaceStackMock{plan: readyPlan, taken: everyStackTaken}
	_, _, takeOverError := runNamespaceStackCommand(t, mock, clusterStacksTakeOverCmd, "", "--namespace", "shop", "--yes")
	wantExitCode(t, takeOverError, exitUsage)
	if takeOverError == nil || !strings.Contains(takeOverError.Error(), "--plan-digest") || len(mock.planRequests)+len(mock.takeOverRequests) != 0 {
		t.Fatalf("error = %v, plans %d, take-overs %d", takeOverError, len(mock.planRequests), len(mock.takeOverRequests))
	}

	output, _, takeOverError := runNamespaceStackCommand(t, mock, clusterStacksTakeOverCmd, "", "--namespace", "shop", "--yes",
		"--plan-digest", "sha256:reviewed", "-o", "json")
	if takeOverError != nil || len(mock.takeOverRequests) != 1 {
		t.Fatalf("take-over: %v, %d requests", takeOverError, len(mock.takeOverRequests))
	}
	var document map[string]any
	if decodeError := json.Unmarshal([]byte(output), &document); decodeError != nil {
		t.Errorf("-o json prints one document: %v\n%s", decodeError, output)
	}
}

func TestClusterStacksTakeOverTakesNothingOfAPlanItCannotTake(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		plan      string
		arguments []string
		exitCode  int
		want      string
	}{
		{"the plan is another one now", readyPlan, []string{"--yes", "--plan-digest", "sha256:earlier"}, exitBlocked, "it is sha256:reviewed now"},
		{"open questions", askingPlan, nil, exitBlocked, "open questions"},
		{"not offered", strings.Replace(readyPlan, `"take_over_offered":true,`, "", 1), nil, exitNotFound, "does not offer"},
		{"no Helm release", `{"plan_digest":"sha256:none","ready":true,"take_over_offered":true,"namespaces":["shop"],"stacks":[]}`, nil, exitBlocked,
			"no Helm release"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			mock := &namespaceStackMock{plan: testCase.plan, taken: everyStackTaken}
			_, errorOutput, takeOverError := runNamespaceStackCommand(t, mock, clusterStacksTakeOverCmd, "y\n",
				append([]string{"--namespace", "shop"}, testCase.arguments...)...)
			if takeOverError == nil || !strings.Contains(takeOverError.Error(), testCase.want) || len(mock.takeOverRequests) != 0 {
				t.Fatalf("error = %v, %d requests", takeOverError, len(mock.takeOverRequests))
			}
			wantExitCode(t, takeOverError, testCase.exitCode)
			if testCase.plan == askingPlan {
				wantInOutput(t, errorOutput, "--chart-source shop/cache=<registry>")
			}
		})
	}
}

func TestClusterStacksTakeOverExitCodeSaysHowMuchWasTaken(t *testing.T) {
	const done = `{"stack":"shop","outcome":"taken_over","releases":[{"namespace":"shop","name":"cache","revision":4,"addon":"cache"}]}`
	const refused = `{"stack":"billing","outcome":"refused","releases":[],"refusal":"An add-on named web exists already."}`
	const unknown = `{"stack":"mail","outcome":"unknown","releases":[],"failure":"The platform lost the answer to its own write."}`
	const notHeardOf = `{"stack":"chat","outcome":"parked","releases":[]}`
	const notAttempted = `{"stack":"search","outcome":"not_attempted","releases":[],"failure":"The take-over stopped before this Stack."}`
	for _, testCase := range []struct {
		name     string
		taken    string
		exitCode int
		want     []string
	}{
		{"every one refused", `{"stacks":[` + refused + `]}`, exitBlocked, []string{"Stack billing: not taken over. An add-on named web exists already."}},
		{"one of two refused", `{"stacks":[` + done + `,` + refused + `]}`, exitError,
			[]string{"Stack shop: Ankra manages it from now on.", "Stack billing: not taken over."}},
		{"an outcome this version does not know", `{"stacks":[` + done + `,` + notHeardOf + `]}`, exitError,
			[]string{"Stack chat: not known. The platform answered \"parked\""}},
		{"no Stack in the answer", `{"stacks":[]}`, exitError, nil},
		{"stopped", `{"detail":"The take-over stopped.","stacks":[` + done + `,` + unknown + `,` + notAttempted + `]}`, exitError,
			[]string{"Stack shop: Ankra manages it from now on.", "Stack mail: not known. The platform lost the answer to its own write.",
				"Stack search: not taken over. The take-over stopped before this Stack."}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			output, _, takeOverError := runNamespaceStackCommand(t, &namespaceStackMock{plan: readyPlan, taken: testCase.taken},
				clusterStacksTakeOverCmd, "y\n", "--namespace", "shop")
			wantExitCode(t, takeOverError, testCase.exitCode)
			wantInOutput(t, output, testCase.want...)
			if testCase.exitCode == exitError && strings.Contains(takeOverError.Error(), "no Stack was taken over") {
				t.Errorf("some of it may be taken over: %v", takeOverError)
			}
		})
	}
}

func TestClusterStacksTakeOverSaysWhatBecameOfThePush(t *testing.T) {
	for state, want := range map[string]string{
		`{"state":"pending","execution_id":"run-1"}`:                     "The push to the cluster's Git repository is running: operation run-1\n",
		`{"state":"failed","detail":"The repository refused the push."}`: "Warning: the push to the cluster's Git repository failed: The repository refused the push.\n",
	} {
		taken := `{"stacks":[{"stack":"shop","outcome":"taken_over","releases":[],"git_push":` + state + `}]}`
		output, _, takeOverError := runNamespaceStackCommand(t, &namespaceStackMock{plan: readyPlan, taken: taken},
			clusterStacksTakeOverCmd, "y\n", "--namespace", "shop")
		if takeOverError != nil {
			t.Fatalf("a push does not decide whether the release is taken over: %v", takeOverError)
		}
		wantInOutput(t, output, want)
	}
}

func TestClusterStacksTakeOverThePlatformRefusedChangedNothing(t *testing.T) {
	refusal := &client.UnexpectedResponseError{StatusCode: http.StatusConflict}
	_, _, takeOverError := runNamespaceStackCommand(t, &namespaceStackMock{plan: readyPlan, takeOverError: refusal},
		clusterStacksTakeOverCmd, "y\n", "--namespace", "shop")
	wantExitCode(t, takeOverError, exitBlocked)

	lost := &client.WriteOutcomeUnknownError{Operation: "take the Helm releases over", Cause: errors.New("timeout")}
	_, _, takeOverError = runNamespaceStackCommand(t, &namespaceStackMock{plan: readyPlan, takeOverError: lost},
		clusterStacksTakeOverCmd, "y\n", "--namespace", "shop")
	wantExitCode(t, takeOverError, exitError)
	if takeOverError == nil || !strings.Contains(takeOverError.Error(), "may have completed it") {
		t.Errorf("error = %v", takeOverError)
	}
}
