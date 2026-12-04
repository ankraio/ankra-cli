package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"ankra/internal/client"
)

// playgroundTestClusterID is id-shaped: the playground commands resolve
// anything else as a cluster name (resolvePlaygroundClusterID).
const playgroundTestClusterID = "8f6a4d2e-1c3b-4a5d-9e7f-0123456789ab"

type playgroundMock struct {

	// clusters answers ListClusters for the name-resolution tests; nil
	// keeps the base mock's "not implemented".
	clusters []client.ClusterListItem

	createResult    *client.CreatePlaygroundResult
	createError     error
	status          *client.PlaygroundStatus
	statusError     error
	statusRequested string

	destroyResult    *client.DestroyPlaygroundResult
	destroyError     error
	destroyRequested string

	createRequestedPlan string
	plansCatalog        *client.PlaygroundPlanCatalog
	plansError          error
	resizeRequested     string
	resizeResult        *client.ResizePlaygroundResult
	resizeError         error
	diskRequested       string
}

func (m *playgroundMock) ListClusters(page int, pageSize int) (*client.ClusterListResponse, error) {
	if m.clusters == nil {
		return baseMock{}.ListClusters(page, pageSize)
	}
	return &client.ClusterListResponse{Result: m.clusters, Pagination: client.Pagination{TotalPages: 1, Page: page, PageSize: pageSize}}, nil
}

func (m *playgroundMock) CreatePlayground(planID string) (*client.CreatePlaygroundResult, error) {
	m.createRequestedPlan = planID
	return m.createResult, m.createError
}

func (m *playgroundMock) ListPlaygroundPlans() (*client.PlaygroundPlanCatalog, error) {
	return m.plansCatalog, m.plansError
}

func (m *playgroundMock) ResizePlayground(clusterID string, planID string) (*client.ResizePlaygroundResult, error) {
	m.resizeRequested = clusterID + ":" + planID
	return m.resizeResult, m.resizeError
}

func (m *playgroundMock) ResizePlaygroundDisk(clusterID string, diskGB int) (*client.ResizePlaygroundResult, error) {
	m.diskRequested = clusterID + ":" + strconv.Itoa(diskGB)
	return m.resizeResult, m.resizeError
}

func (m *playgroundMock) ListLimitRequests() (*client.LimitRequestList, error) {
	return &client.LimitRequestList{Requests: []client.LimitRequest{}}, nil
}

func (m *playgroundMock) SubmitLimitRequest(string, int64, string) (*client.LimitRequest, error) {
	return nil, errors.New("not implemented")
}

func (m *playgroundMock) GetPlaygroundStatus(clusterID string) (*client.PlaygroundStatus, error) {
	m.statusRequested = clusterID
	return m.status, m.statusError
}

func (m *playgroundMock) DestroyPlayground(clusterID string) (*client.DestroyPlaygroundResult, error) {
	m.destroyRequested = clusterID
	return m.destroyResult, m.destroyError
}

func withPlaygroundMock(t *testing.T, mock *playgroundMock) {
	t.Helper()
	previous := apiClient
	apiClient = adaptMockClient(mock)
	t.Cleanup(func() { apiClient = adaptMockClient(previous) })
}

func TestPlaygroundCreatePrintsTheClusterIDAndTheFollowUpCommand(t *testing.T) {
	withPlaygroundMock(t, &playgroundMock{
		createResult: &client.CreatePlaygroundResult{ClusterID: playgroundTestClusterID, Success: true},
	})
	output := captureStdout(t, func() {
		if err := clusterPlaygroundCreateCmd.RunE(clusterPlaygroundCreateCmd, nil); err != nil {
			t.Fatalf("create failed: %v", err)
		}
	})
	if !strings.Contains(output, playgroundTestClusterID) {
		t.Errorf("expected the cluster id in the output, got: %s", output)
	}
	// Provisioning is asynchronous, so the command has to tell the user how
	// to follow it rather than implying the playground is ready.
	if !strings.Contains(output, "ankra cluster playground status "+playgroundTestClusterID) {
		t.Errorf("expected the follow-up command in the output, got: %s", output)
	}
}

// The --size flag is the order: it must reach the client verbatim, and its
// absence must order the free trial (an empty plan on the wire).
func TestPlaygroundCreatePassesTheOrderedSizeThrough(t *testing.T) {
	mock := &playgroundMock{
		createResult: &client.CreatePlaygroundResult{ClusterID: playgroundTestClusterID, Success: true},
	}
	withPlaygroundMock(t, mock)
	clusterPlaygroundCreateSize = "medium"
	t.Cleanup(func() { clusterPlaygroundCreateSize = "" })
	captureStdout(t, func() {
		if err := clusterPlaygroundCreateCmd.RunE(clusterPlaygroundCreateCmd, nil); err != nil {
			t.Fatalf("create failed: %v", err)
		}
	})
	if mock.createRequestedPlan != "medium" {
		t.Errorf("ordered size %q did not reach the client, got %q", "medium", mock.createRequestedPlan)
	}
}

func TestPlaygroundPlansListsSizesWithPricesAndAvailability(t *testing.T) {
	withPlaygroundMock(t, &playgroundMock{
		plansCatalog: &client.PlaygroundPlanCatalog{
			DefaultPlanID: "trial",
			Currency:      "eur",
			// Neither the billing plan nor the memory budget decides what a
			// playground on Ankra Cloud can be ordered at, so the listing
			// must not print a line about either.
			OrganisationHasPaidPlan: false,
			Quota:                   client.PlaygroundMemoryQuota{LimitMiB: 8192},
			Plans: []client.PlaygroundPlan{
				{ID: "trial", DisplayName: "Trial", Vcpus: 1, MemoryGB: 2, StorageGB: 20, PriceMonthlyCents: 0, Currency: "eur", Available: true},
				{ID: "small", DisplayName: "Small", Vcpus: 2, MemoryGB: 4, StorageGB: 50, PriceMonthlyCents: 1350, Currency: "eur", Available: true},
				{ID: "large", DisplayName: "Large", Vcpus: 8, MemoryGB: 16, StorageGB: 200, PriceMonthlyCents: 7200, Currency: "eur", Available: false},
			},
		},
	})
	buffer := &strings.Builder{}
	clusterPlaygroundPlansCmd.SetOut(buffer)
	t.Cleanup(func() { clusterPlaygroundPlansCmd.SetOut(nil) })
	if err := clusterPlaygroundPlansCmd.RunE(clusterPlaygroundPlansCmd, nil); err != nil {
		t.Fatalf("plans failed: %v", err)
	}
	output := buffer.String()
	for _, expected := range []string{"trial", "free", "small", "€13.50/mo", "large", "at capacity right now",
		"create --size"} {
		if !strings.Contains(output, expected) {
			t.Errorf("expected %q in the listing, got: %s", expected, output)
		}
	}
	for _, unexpected := range []string{"billing plan", "Memory budget", "playground-memory"} {
		if strings.Contains(output, unexpected) {
			t.Errorf("did not expect %q in the listing, got: %s", unexpected, output)
		}
	}
}

func TestPlaygroundResizePassesTheSizeAndPrintsTheOutcome(t *testing.T) {
	mock := &playgroundMock{
		resizeResult: &client.ResizePlaygroundResult{
			ClusterID: playgroundTestClusterID,
			Plan: client.PlaygroundOrderedPlan{
				ID: "medium", DisplayName: "Medium", Vcpus: 4, MemoryGB: 8,
				PriceMonthlyCents: 2880, Currency: "eur",
			},
		},
	}
	withPlaygroundMock(t, mock)
	clusterPlaygroundResizeSize = "medium"
	t.Cleanup(func() { clusterPlaygroundResizeSize = "" })
	buffer := &strings.Builder{}
	clusterPlaygroundResizeCmd.SetOut(buffer)
	t.Cleanup(func() { clusterPlaygroundResizeCmd.SetOut(nil) })
	if err := clusterPlaygroundResizeCmd.RunE(clusterPlaygroundResizeCmd, []string{playgroundTestClusterID}); err != nil {
		t.Fatalf("resize failed: %v", err)
	}
	if mock.resizeRequested != playgroundTestClusterID+":medium" {
		t.Errorf("resize call = %q, want "+playgroundTestClusterID+":medium", mock.resizeRequested)
	}
	output := buffer.String()
	for _, expected := range []string{"resize started", "Medium", "€28.80/mo", "bills it to your Ankra Cloud account from the change"} {
		if !strings.Contains(output, expected) {
			t.Errorf("expected %q in output, got: %s", expected, output)
		}
	}
	if strings.Contains(output, "pro-rata") {
		t.Errorf("Ankra Cloud does not bill a resize pro-rata, got: %s", output)
	}
}

func TestPlaygroundResizeSaysWhatHappensForEachShape(t *testing.T) {
	for name, testCase := range map[string]struct {
		status      *client.PlaygroundStatus
		statusError error
		expected    string
		unexpected  string
	}{
		"a dev cluster restarts its server": {
			status:     &client.PlaygroundStatus{Shape: stringPointer(client.PlaygroundShapeDevCluster)},
			expected:   "restarts the server",
			unexpected: "node",
		},
		"Ankra Cloud Kubernetes moves its node": {
			status:     &client.PlaygroundStatus{Shape: stringPointer(client.PlaygroundShapeManaged)},
			expected:   "moves the playground's node",
			unexpected: "server",
		},
		"a platform that does not say is read as a dev cluster": {
			status:   &client.PlaygroundStatus{},
			expected: "restarts the server",
		},
		"an unreadable status is read as a dev cluster": {
			statusError: errors.New("unavailable"),
			expected:    "restarts the server",
		},
	} {
		t.Run(name, func(t *testing.T) {
			withPlaygroundMock(t, &playgroundMock{
				status:      testCase.status,
				statusError: testCase.statusError,
				resizeResult: &client.ResizePlaygroundResult{
					ClusterID: playgroundTestClusterID,
					Plan:      client.PlaygroundOrderedPlan{ID: "medium", DisplayName: "Medium", Vcpus: 4, MemoryGB: 8},
				},
			})
			clusterPlaygroundResizeSize = "medium"
			t.Cleanup(func() { clusterPlaygroundResizeSize = "" })
			buffer := &strings.Builder{}
			clusterPlaygroundResizeCmd.SetOut(buffer)
			t.Cleanup(func() { clusterPlaygroundResizeCmd.SetOut(nil) })
			if runError := clusterPlaygroundResizeCmd.RunE(clusterPlaygroundResizeCmd, []string{playgroundTestClusterID}); runError != nil {
				t.Fatalf("resize failed: %v", runError)
			}
			firstLine, _, _ := strings.Cut(buffer.String(), "\n")
			if !strings.Contains(firstLine, testCase.expected) {
				t.Errorf("expected %q in %q", testCase.expected, firstLine)
			}
			if testCase.unexpected != "" && strings.Contains(firstLine, testCase.unexpected) {
				t.Errorf("did not expect %q in %q", testCase.unexpected, firstLine)
			}
		})
	}
}

func TestPlaygroundResizeHelpNamesNoEngine(t *testing.T) {
	help := strings.ToLower(clusterPlaygroundResizeCmd.Long)
	for _, engine := range []string{"vcluster", "kamaji", "k3s"} {
		if strings.Contains(help, engine) {
			t.Errorf("the resize help names %q", engine)
		}
	}
	if !strings.Contains(clusterPlaygroundResizeCmd.Long, "Ankra Cloud Kubernetes cannot be resized yet") {
		t.Errorf("the resize help does not say an Ankra Cloud Kubernetes playground cannot be resized yet")
	}
}

func TestPlaygroundStatusShowsWhatItRunsOnAndWhenItIsUsuallyReady(t *testing.T) {
	expectedReadySeconds := 360
	withPlaygroundMock(t, &playgroundMock{status: &client.PlaygroundStatus{
		ClusterID:            playgroundTestClusterID,
		Phase:                "provisioning",
		ExpiresAt:            "2026-08-14T09:00:00Z",
		Shape:                stringPointer(client.PlaygroundShapeManaged),
		ExpectedReadySeconds: &expectedReadySeconds,
	}})
	output := captureStdout(t, func() {
		if runError := clusterPlaygroundStatusCmd.RunE(clusterPlaygroundStatusCmd, []string{playgroundTestClusterID}); runError != nil {
			t.Fatalf("status failed: %v", runError)
		}
	})
	for _, expected := range []string{"Runs on:    Ankra Cloud Kubernetes", "Ready in:   usually about 6 minutes from order"} {
		if !strings.Contains(output, expected) {
			t.Errorf("expected %q in the output, got: %s", expected, output)
		}
	}
}

func TestPlaygroundStatusOmitsTheUsualStartOnceReadyAndAnUnknownShape(t *testing.T) {
	expectedReadySeconds := 150
	withPlaygroundMock(t, &playgroundMock{status: &client.PlaygroundStatus{
		ClusterID:            playgroundTestClusterID,
		Phase:                "ready",
		ExpiresAt:            "2026-08-14T09:00:00Z",
		Shape:                stringPointer("something_new"),
		ExpectedReadySeconds: &expectedReadySeconds,
	}})
	output := captureStdout(t, func() {
		if runError := clusterPlaygroundStatusCmd.RunE(clusterPlaygroundStatusCmd, []string{playgroundTestClusterID}); runError != nil {
			t.Fatalf("status failed: %v", runError)
		}
	})
	for _, unexpected := range []string{"Ready in:", "Runs on:"} {
		if strings.Contains(output, unexpected) {
			t.Errorf("did not expect %q in the output, got: %s", unexpected, output)
		}
	}
}

func TestFormatUsualStart(t *testing.T) {
	for seconds, expected := range map[int]string{
		150: "usually about 2.5 minutes from order",
		360: "usually about 6 minutes from order",
		60:  "usually about 1 minute from order",
		10:  "usually about 1 minute from order",
	} {
		if formatted := formatUsualStart(seconds); formatted != expected {
			t.Errorf("formatUsualStart(%d) = %q, want %q", seconds, formatted, expected)
		}
	}
}

// `plans` lists what a new playground is created at, not the plans an
// existing one can move to, so the refusal must not send the reader there.
func TestPlaygroundResizeRequiresTheSizeFlag(t *testing.T) {
	withPlaygroundMock(t, &playgroundMock{})
	clusterPlaygroundResizeSize = ""
	err := clusterPlaygroundResizeCmd.RunE(clusterPlaygroundResizeCmd, []string{playgroundTestClusterID})
	if err == nil {
		t.Fatal("resize without --size must refuse")
	}
	if strings.Contains(err.Error(), "playground plans") {
		t.Errorf("the refusal points at `plans`, which does not list resize sizes: %v", err)
	}
}

func TestPlaygroundCreateSurfacesTheServerError(t *testing.T) {
	withPlaygroundMock(t, &playgroundMock{createError: errors.New("A playground already exists for this organisation.")})
	runError := clusterPlaygroundCreateCmd.RunE(clusterPlaygroundCreateCmd, nil)
	if runError == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(runError.Error(), "already exists") {
		t.Errorf("expected the server detail to survive, got: %v", runError)
	}
}

func TestPlaygroundStatusPrintsThePhaseAndMessage(t *testing.T) {
	message := "waiting for the agent"
	mock := &playgroundMock{status: &client.PlaygroundStatus{
		ClusterID:     playgroundTestClusterID,
		Phase:         "provisioning",
		StatusMessage: &message,
		ExpiresAt:     "2026-08-14T09:00:00Z",
	}}
	withPlaygroundMock(t, mock)
	output := captureStdout(t, func() {
		if err := clusterPlaygroundStatusCmd.RunE(clusterPlaygroundStatusCmd, []string{playgroundTestClusterID}); err != nil {
			t.Fatalf("status failed: %v", err)
		}
	})
	if mock.statusRequested != playgroundTestClusterID {
		t.Errorf("expected the cluster id to be passed through, got %q", mock.statusRequested)
	}
	for _, expected := range []string{"provisioning", "2026-08-14T09:00:00Z", "waiting for the agent"} {
		if !strings.Contains(output, expected) {
			t.Errorf("expected %q in the output, got: %s", expected, output)
		}
	}
}

// An absent status_message must not print an empty Message line.
func TestPlaygroundStatusOmitsAnAbsentMessage(t *testing.T) {
	withPlaygroundMock(t, &playgroundMock{status: &client.PlaygroundStatus{
		ClusterID: playgroundTestClusterID,
		Phase:     "ready",
		ExpiresAt: "2026-08-14T09:00:00Z",
	}})
	output := captureStdout(t, func() {
		if err := clusterPlaygroundStatusCmd.RunE(clusterPlaygroundStatusCmd, []string{playgroundTestClusterID}); err != nil {
			t.Fatalf("status failed: %v", err)
		}
	})
	if strings.Contains(output, "Message:") {
		t.Errorf("expected no Message line, got: %s", output)
	}
}

func TestPlaygroundDestroyPrintsTheClusterIDAndPhase(t *testing.T) {
	mock := &playgroundMock{
		destroyResult: &client.DestroyPlaygroundResult{ClusterID: playgroundTestClusterID, Phase: "deprovisioning"},
	}
	withPlaygroundMock(t, mock)
	output := new(bytes.Buffer)
	clusterPlaygroundDestroyCmd.SetOut(output)
	clusterPlaygroundDestroyCmd.SetErr(output)
	clusterPlaygroundDestroyCmd.SetIn(strings.NewReader("y\n"))
	t.Cleanup(func() {
		clusterPlaygroundDestroyCmd.SetOut(nil)
		clusterPlaygroundDestroyCmd.SetErr(nil)
		clusterPlaygroundDestroyCmd.SetIn(nil)
	})

	if runError := clusterPlaygroundDestroyCmd.RunE(
		clusterPlaygroundDestroyCmd, []string{playgroundTestClusterID}); runError != nil {
		t.Fatalf("destroy failed: %v", runError)
	}
	if mock.destroyRequested != playgroundTestClusterID {
		t.Errorf("destroy asked for %q, want "+playgroundTestClusterID, mock.destroyRequested)
	}
	// The phase is what tells the caller teardown was scheduled rather than
	// finished, so it has to be in the output, not just the cluster id.
	for _, expected := range []string{playgroundTestClusterID, "deprovisioning"} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("expected %q in the output, got: %s", expected, output.String())
		}
	}
}

// Destroy is irreversible - the tenant's storage goes with it - so it has to
// ask like every other destructive verb does (ankra-stril). Declining is the
// shared cancelled error (exit 4) and must not reach the API at all.
func TestPlaygroundDestroyAsksFirstAndADeclineNeverReachesTheAPI(t *testing.T) {
	mock := &playgroundMock{
		destroyResult: &client.DestroyPlaygroundResult{ClusterID: playgroundTestClusterID, Phase: "deprovisioning"},
	}
	withPlaygroundMock(t, mock)
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	clusterPlaygroundDestroyCmd.SetOut(stdout)
	clusterPlaygroundDestroyCmd.SetErr(stderr)
	clusterPlaygroundDestroyCmd.SetIn(strings.NewReader("n\n"))
	t.Cleanup(func() {
		clusterPlaygroundDestroyCmd.SetOut(nil)
		clusterPlaygroundDestroyCmd.SetErr(nil)
		clusterPlaygroundDestroyCmd.SetIn(nil)
	})

	runError := clusterPlaygroundDestroyCmd.RunE(clusterPlaygroundDestroyCmd, []string{playgroundTestClusterID})
	if !errors.Is(runError, errCancelled) {
		t.Fatalf("a declined prompt must return errCancelled, got %v", runError)
	}
	if mock.destroyRequested != "" {
		t.Errorf("a declined destroy must not call the API, but it asked for %q", mock.destroyRequested)
	}
	// The prompt is human text, so it belongs on stderr: a `-o json` caller
	// must never find it mixed into the document on stdout.
	if !strings.Contains(stderr.String(), "Destroy playground") || !strings.Contains(stderr.String(), "[y/N]") {
		t.Errorf("expected the confirmation prompt on stderr, got: %s", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("a declined destroy must leave stdout empty, got: %s", stdout.String())
	}
}

// A name is resolved to an id before the request, so the prompt has to name
// the resolved cluster too: what the user confirms must be what the API is
// asked to destroy, not just the word they typed.
func TestPlaygroundDestroyPromptNamesTheResolvedClusterID(t *testing.T) {
	mock := &playgroundMock{
		clusters: []client.ClusterListItem{{ID: playgroundTestClusterID, Name: "playground"}},
	}
	withPlaygroundMock(t, mock)
	output := new(bytes.Buffer)
	clusterPlaygroundDestroyCmd.SetErr(output)
	clusterPlaygroundDestroyCmd.SetIn(strings.NewReader("n\n"))
	t.Cleanup(func() {
		clusterPlaygroundDestroyCmd.SetErr(nil)
		clusterPlaygroundDestroyCmd.SetIn(nil)
	})

	runError := clusterPlaygroundDestroyCmd.RunE(clusterPlaygroundDestroyCmd, []string{"playground"})
	if !errors.Is(runError, errCancelled) {
		t.Fatalf("expected the declined prompt, got %v", runError)
	}
	for _, expected := range []string{`"playground"`, "cluster " + playgroundTestClusterID} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("expected %s in the prompt, got: %s", expected, output.String())
		}
	}
}

// --yes is the scripting escape hatch: no prompt is printed and stdin is
// never read, so a script with a closed stdin still tears down.
func TestPlaygroundDestroyYesSkipsThePrompt(t *testing.T) {
	mock := &playgroundMock{
		destroyResult: &client.DestroyPlaygroundResult{ClusterID: playgroundTestClusterID, Phase: "deprovisioning"},
	}
	withPlaygroundMock(t, mock)
	output := new(bytes.Buffer)
	clusterPlaygroundDestroyCmd.SetOut(output)
	// An empty stdin would read as a decline if the prompt ran.
	clusterPlaygroundDestroyCmd.SetIn(strings.NewReader(""))
	if err := clusterPlaygroundDestroyCmd.Flags().Set("yes", "true"); err != nil {
		t.Fatalf("setting --yes: %v", err)
	}
	t.Cleanup(func() {
		clusterPlaygroundDestroyCmd.SetOut(nil)
		clusterPlaygroundDestroyCmd.SetIn(nil)
		_ = clusterPlaygroundDestroyCmd.Flags().Set("yes", "false")
	})

	if runError := clusterPlaygroundDestroyCmd.RunE(clusterPlaygroundDestroyCmd, []string{playgroundTestClusterID}); runError != nil {
		t.Fatalf("destroy --yes failed: %v", runError)
	}
	if mock.destroyRequested != playgroundTestClusterID {
		t.Errorf("destroy --yes asked for %q, want "+playgroundTestClusterID, mock.destroyRequested)
	}
	if strings.Contains(output.String(), "[y/N]") {
		t.Errorf("--yes must not print the prompt, got: %s", output.String())
	}
}

// Status is the command a script polls in a loop, so it is the one that most
// needs a parseable shape: -o json emits the API's status document verbatim
// and none of the human labels.
func TestPlaygroundStatusRendersJSONOnRequest(t *testing.T) {
	withPlaygroundMock(t, &playgroundMock{status: &client.PlaygroundStatus{
		ClusterID: playgroundTestClusterID,
		Phase:     "ready",
		ExpiresAt: "2026-08-14T09:00:00Z",
		Plan:      &client.PlaygroundOrderedPlan{ID: "trial", DisplayName: "Trial", Vcpus: 1, MemoryGB: 2},
	}})
	if err := clusterPlaygroundStatusCmd.Flags().Set("output", "json"); err != nil {
		t.Fatalf("setting -o json: %v", err)
	}
	// The structured renderer writes to the command's own writer, which
	// falls back to whatever a parent command last had set - so capture it
	// here rather than on os.Stdout, or the test depends on run order.
	buffer := &strings.Builder{}
	clusterPlaygroundStatusCmd.SetOut(buffer)
	t.Cleanup(func() {
		clusterPlaygroundStatusCmd.SetOut(nil)
		_ = clusterPlaygroundStatusCmd.Flags().Set("output", "")
	})

	if err := clusterPlaygroundStatusCmd.RunE(clusterPlaygroundStatusCmd, []string{playgroundTestClusterID}); err != nil {
		t.Fatalf("status -o json failed: %v", err)
	}
	output := buffer.String()
	var decoded struct {
		ClusterID string `json:"cluster_id"`
		Phase     string `json:"phase"`
		Plan      *struct {
			ID string `json:"id"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(output), &decoded); err != nil {
		t.Fatalf("-o json must emit a JSON document, got %v from: %s", err, output)
	}
	if decoded.ClusterID != playgroundTestClusterID || decoded.Phase != "ready" || decoded.Plan == nil || decoded.Plan.ID != "trial" {
		t.Errorf("unexpected JSON document: %s", output)
	}
	if strings.Contains(output, "Cluster ID:") {
		t.Errorf("-o json must not mix in the human labels, got: %s", output)
	}
}

func TestPlaygroundDestroySurfacesTheServerError(t *testing.T) {
	withPlaygroundMock(t, &playgroundMock{destroyError: errors.New("Playground not found.")})
	clusterPlaygroundDestroyCmd.SetIn(strings.NewReader("y\n"))
	t.Cleanup(func() { clusterPlaygroundDestroyCmd.SetIn(nil) })
	runError := clusterPlaygroundDestroyCmd.RunE(clusterPlaygroundDestroyCmd, []string{playgroundTestClusterID})
	if runError == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(runError.Error(), "Playground not found.") {
		t.Errorf("the server detail must survive: %v", runError)
	}
}

// A playground on Ankra Cloud is paid for through the organisation's Ankra
// Cloud account, never through a card on Ankra's own billing page, so the
// listing asks for no card whatever the billing plan answers.
func TestPlaygroundPlansNeverAsksForACardOnTheBillingPage(t *testing.T) {
	requiresCard := true
	exemptFromCard := false

	for _, testCase := range []struct {
		name          string
		requiresField *bool
	}{
		{name: "custom plan", requiresField: &exemptFromCard},
		{name: "Stripe-collected plan", requiresField: &requiresCard},
		{name: "server predating the field", requiresField: nil},
	} {
		withPlaygroundMock(t, &playgroundMock{
			plansCatalog: &client.PlaygroundPlanCatalog{
				DefaultPlanID:                   "trial",
				Currency:                        "eur",
				OrganisationHasPaidPlan:         true,
				OrganisationHasPaymentCard:      false,
				OrganisationRequiresPaymentCard: testCase.requiresField,
				Plans: []client.PlaygroundPlan{
					{ID: "small", DisplayName: "Small", Vcpus: 2, MemoryGB: 4, StorageGB: 50, PriceMonthlyCents: 1350, Currency: "eur", Available: true},
				},
			},
		})
		buffer := &strings.Builder{}
		clusterPlaygroundPlansCmd.SetOut(buffer)
		if err := clusterPlaygroundPlansCmd.RunE(clusterPlaygroundPlansCmd, nil); err != nil {
			clusterPlaygroundPlansCmd.SetOut(nil)
			t.Fatalf("%s: plans failed: %v", testCase.name, err)
		}
		output := buffer.String()
		clusterPlaygroundPlansCmd.SetOut(nil)
		if strings.Contains(output, "payment card on file") {
			t.Errorf("%s: the listing asks for a card on the billing page; output: %s", testCase.name, output)
		}
	}
}

// The playground routes take the cluster id; the CLI used to pass a name
// straight through and relay the route's bare 404 (ankra-y8l44.35). A name
// from `ankra cluster list` now resolves to the id for status, destroy and
// resize alike.
func TestPlaygroundCommandsResolveAClusterName(t *testing.T) {
	mock := &playgroundMock{
		clusters: []client.ClusterListItem{
			{ID: "0b7c4d0c-5f6a-4b8c-9d0e-1f2a3b4c5d6f", Name: "other"},
			{ID: playgroundTestClusterID, Name: "playground"},
		},
		status:        &client.PlaygroundStatus{ClusterID: playgroundTestClusterID, Phase: "ready", ExpiresAt: "2026-08-14T09:00:00Z"},
		destroyResult: &client.DestroyPlaygroundResult{ClusterID: playgroundTestClusterID, Phase: "deprovisioning"},
		resizeResult:  &client.ResizePlaygroundResult{ClusterID: playgroundTestClusterID},
	}
	withPlaygroundMock(t, mock)

	captureStdout(t, func() {
		if err := clusterPlaygroundStatusCmd.RunE(clusterPlaygroundStatusCmd, []string{"Playground"}); err != nil {
			t.Fatalf("status by name failed: %v", err)
		}
	})
	if mock.statusRequested != playgroundTestClusterID {
		t.Errorf("status must resolve the name to the id, requested %q", mock.statusRequested)
	}
	clusterPlaygroundDestroyCmd.SetIn(strings.NewReader("y\n"))
	t.Cleanup(func() { clusterPlaygroundDestroyCmd.SetIn(nil) })
	captureStdout(t, func() {
		if err := clusterPlaygroundDestroyCmd.RunE(clusterPlaygroundDestroyCmd, []string{"playground"}); err != nil {
			t.Fatalf("destroy by name failed: %v", err)
		}
	})
	if mock.destroyRequested != playgroundTestClusterID {
		t.Errorf("destroy must resolve the name to the id, requested %q", mock.destroyRequested)
	}
	clusterPlaygroundResizeSize = "small"
	t.Cleanup(func() { clusterPlaygroundResizeSize = "" })
	captureStdout(t, func() {
		if err := clusterPlaygroundResizeCmd.RunE(clusterPlaygroundResizeCmd, []string{"playground"}); err != nil {
			t.Fatalf("resize by name failed: %v", err)
		}
	})
	if !strings.HasPrefix(mock.resizeRequested, playgroundTestClusterID+":") {
		t.Errorf("resize must resolve the name to the id, requested %q", mock.resizeRequested)
	}
}

func TestPlaygroundCommandsNameAnUnknownClusterInsteadOfA404(t *testing.T) {
	mock := &playgroundMock{clusters: []client.ClusterListItem{{ID: playgroundTestClusterID, Name: "playground"}}}
	withPlaygroundMock(t, mock)

	err := clusterPlaygroundStatusCmd.RunE(clusterPlaygroundStatusCmd, []string{"sandbox"})
	if err == nil {
		t.Fatal("an unknown name must be refused before the request")
	}
	for _, expected := range []string{`cluster "sandbox" not found`, "ankra cluster list"} {
		if !strings.Contains(err.Error(), expected) {
			t.Errorf("expected %q in the error, got %q", expected, err.Error())
		}
	}
	if mock.statusRequested != "" {
		t.Errorf("no request must be made for an unresolved name, got %q", mock.statusRequested)
	}
}

// An Ankra Cloud playground has no idle expiry, so the API sends an empty
// expires_at; the status must leave the line out rather than print a bare
// "Expires at:" label (seen in the product film audit, 2026-11-07).
func TestPlaygroundStatusOmitsAnEmptyExpiry(t *testing.T) {
	trialEnd := time.Now().Add(50 * time.Hour).UTC().Format(time.RFC3339)
	withPlaygroundMock(t, &playgroundMock{status: &client.PlaygroundStatus{
		ClusterID:      playgroundTestClusterID,
		Phase:          "ready",
		IsTrial:        true,
		TrialExpiresAt: &trialEnd,
	}})
	output := captureStdout(t, func() {
		if err := clusterPlaygroundStatusCmd.RunE(clusterPlaygroundStatusCmd, []string{playgroundTestClusterID}); err != nil {
			t.Fatalf("status failed: %v", err)
		}
	})
	if strings.Contains(output, "Expires at:") {
		t.Errorf("expected no Expires at line for an empty expiry, got: %s", output)
	}
	if !strings.Contains(output, "Trial ends: "+trialEnd+" (in 2d 1h)") &&
		!strings.Contains(output, "Trial ends: "+trialEnd+" (in 2d 2h)") {
		t.Errorf("expected the trial end with the time left, got: %s", output)
	}
}

func TestFormatPlaygroundDeadline(t *testing.T) {
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	testCases := []struct {
		name      string
		timestamp string
		want      string
	}{
		{"absent", "", ""},
		{"days ahead", "2026-11-09T15:30:00Z", "2026-11-09T15:30:00Z (in 2d 3h)"},
		{"hours ahead", "2026-11-07T15:20:00Z", "2026-11-07T15:20:00Z (in 3h 20m)"},
		{"minutes ahead", "2026-11-07T12:09:00Z", "2026-11-07T12:09:00Z (in 9m)"},
		{"seconds ahead", "2026-11-07T12:00:30Z", "2026-11-07T12:00:30Z (in under a minute)"},
		{"passed", "2026-11-07T11:00:00Z", "2026-11-07T11:00:00Z (expired)"},
		{"unparseable is kept", "tomorrow", "tomorrow"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := formatPlaygroundDeadline(testCase.timestamp, now); got != testCase.want {
				t.Errorf("formatPlaygroundDeadline(%q) = %q, want %q", testCase.timestamp, got, testCase.want)
			}
		})
	}
}

// setPlaygroundResizeDisk sets --disk as the command line would, and
// clears it after the test so the next one reads no disk.
func setPlaygroundResizeDisk(t *testing.T, value string) {
	t.Helper()
	if setError := clusterPlaygroundResizeCmd.Flags().Set("disk", value); setError != nil {
		t.Fatalf("set --disk: %v", setError)
	}
	t.Cleanup(func() {
		clusterPlaygroundResizeDisk = 0
		clusterPlaygroundResizeCmd.Flags().Lookup("disk").Changed = false
	})
}

func TestPlaygroundResizeDiskGrowsTheDiskAndSaysTheServerRestarts(t *testing.T) {
	mock := &playgroundMock{resizeResult: &client.ResizePlaygroundResult{
		ClusterID: playgroundTestClusterID, RestartsServer: true,
		Plan: client.PlaygroundOrderedPlan{ID: "starter-8c-16g", DisplayName: "starter-8c-16g", Vcpus: 8, MemoryGB: 16},
		Disk: &client.PlaygroundDiskGrowth{FromGB: 20, ToGB: 160, OperationID: "op-grow"},
	}}
	withPlaygroundMock(t, mock)
	setPlaygroundResizeDisk(t, "160")
	buffer := &strings.Builder{}
	clusterPlaygroundResizeCmd.SetOut(buffer)
	t.Cleanup(func() { clusterPlaygroundResizeCmd.SetOut(nil) })
	if runError := clusterPlaygroundResizeCmd.RunE(clusterPlaygroundResizeCmd, []string{playgroundTestClusterID}); runError != nil {
		t.Fatalf("grow disk failed: %v", runError)
	}
	if mock.diskRequested != playgroundTestClusterID+":160" || mock.resizeRequested != "" {
		t.Fatalf("disk call = %q, plan call = %q; want only the disk growth to 160 GB", mock.diskRequested, mock.resizeRequested)
	}
	for _, expected := range []string{"disk growth started", "restarts the server", "20 GB to 160 GB", "op-grow", "beyond what the plan includes"} {
		if !strings.Contains(buffer.String(), expected) {
			t.Errorf("expected %q in output, got: %s", expected, buffer.String())
		}
	}
}

func TestPlaygroundResizeDiskRefusesBadAsksBeforeCallingThePlatform(t *testing.T) {
	for name, testCase := range map[string]struct {
		disk     string
		size     string
		expected string
	}{
		"both a size and a disk": {disk: "160", size: "starter-8c-16g", expected: "not both"},
		"a disk of no size":      {disk: "0", expected: "whole number of GB"},
		"a negative disk":        {disk: "-20", expected: "whole number of GB"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &playgroundMock{}
			withPlaygroundMock(t, mock)
			setPlaygroundResizeDisk(t, testCase.disk)
			clusterPlaygroundResizeSize = testCase.size
			t.Cleanup(func() { clusterPlaygroundResizeSize = "" })
			runError := clusterPlaygroundResizeCmd.RunE(clusterPlaygroundResizeCmd, []string{playgroundTestClusterID})
			if runError == nil || !strings.Contains(runError.Error(), testCase.expected) || exitCodeFor(runError) != exitUsage {
				t.Fatalf("resize = %v (exit %d), want a usage error saying %q", runError, exitCodeFor(runError), testCase.expected)
			}
			if mock.diskRequested != "" || mock.resizeRequested != "" {
				t.Fatalf("a refused ask reached the platform: disk %q, plan %q", mock.diskRequested, mock.resizeRequested)
			}
		})
	}
}

func TestPlaygroundResizeDiskRefusesAnAnswerThatDoesNotConfirmTheGrowth(t *testing.T) {
	for name, disk := range map[string]*client.PlaygroundDiskGrowth{
		"no growth in the answer":    nil,
		"a growth to another size":   {FromGB: 20, ToGB: 80, OperationID: "op-grow"},
		"a growth to no size at all": {FromGB: 20, OperationID: "op-grow"},
	} {
		t.Run(name, func(t *testing.T) {
			withPlaygroundMock(t, &playgroundMock{resizeResult: &client.ResizePlaygroundResult{
				ClusterID: playgroundTestClusterID, Plan: client.PlaygroundOrderedPlan{ID: "starter-1c-2g"}, Disk: disk,
			}})
			setPlaygroundResizeDisk(t, "160")
			buffer := &strings.Builder{}
			clusterPlaygroundResizeCmd.SetOut(buffer)
			t.Cleanup(func() { clusterPlaygroundResizeCmd.SetOut(nil) })
			runError := clusterPlaygroundResizeCmd.RunE(clusterPlaygroundResizeCmd, []string{playgroundTestClusterID})
			if !errors.Is(runError, errPlaygroundDiskGrowthUnconfirmed) || strings.Contains(buffer.String(), "started") {
				t.Fatalf("answer = %v, output %q; want it refused and nothing reported as started", runError, buffer.String())
			}
		})
	}
}
