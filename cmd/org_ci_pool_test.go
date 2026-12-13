package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// orgCIPoolMock records the pool writes and answers a fixed pool.
type orgCIPoolMock struct {
	orgCISettingsMock

	pool             client.OrganisationCIPool
	poolError        error
	setClusterIDs    []string
	setWeights       []*int
	setPriorities    []*int
	setOpportunistic []*bool
	removed          []string
}

func (m *orgCIPoolMock) GetOrganisationCIPool(ctx context.Context) (*client.OrganisationCIPool, error) {
	if m.poolError != nil {
		return nil, m.poolError
	}
	pool := m.pool
	return &pool, nil
}

func (m *orgCIPoolMock) SetOrganisationCIPoolMember(ctx context.Context, clusterID string,
	weight *int, priority *int, opportunistic *bool) (*client.OrganisationCIPool, error) {
	if m.poolError != nil {
		return nil, m.poolError
	}
	m.setClusterIDs = append(m.setClusterIDs, clusterID)
	m.setWeights = append(m.setWeights, weight)
	m.setPriorities = append(m.setPriorities, priority)
	m.setOpportunistic = append(m.setOpportunistic, opportunistic)
	pool := m.pool
	return &pool, nil
}

func (m *orgCIPoolMock) RemoveOrganisationCIPoolMember(ctx context.Context,
	clusterID string) (*client.OrganisationCIPool, error) {
	if m.poolError != nil {
		return nil, m.poolError
	}
	m.removed = append(m.removed, clusterID)
	pool := m.pool
	return &pool, nil
}

const (
	poolPrimaryID = "4b1f0f8e-9c1a-4c2f-9e6f-2a1d8b3c4d5e"
	poolSecondID  = "7c2a1b3d-1111-4c2f-9e6f-2a1d8b3c4d5e"
)

func twoMemberPool() client.OrganisationCIPool {
	return client.OrganisationCIPool{IsPooled: true, Members: []client.OrganisationCIPoolMember{
		{ClusterID: poolPrimaryID, ClusterName: "ci-hel1", Weight: 100, IsPrimary: true},
		{ClusterID: poolSecondID, ClusterName: "ci-hel1-b", Weight: 200, IsListed: true},
	}}
}

// tieredPool is a pool whose listed member is filled first: the shape a
// customer (Support ticket 1353) asked for, an imported cluster at priority
// 10 and a cloud cluster at the default 0 for the overflow.
func tieredPool() client.OrganisationCIPool {
	preferred, overflow := 10, 0
	return client.OrganisationCIPool{IsPooled: true, Members: []client.OrganisationCIPoolMember{
		{ClusterID: poolPrimaryID, ClusterName: "ci-cloud", Weight: 100, Priority: &overflow, IsPrimary: true},
		{ClusterID: poolSecondID, ClusterName: "ci-office", Weight: 100, Priority: &preferred, IsListed: true},
	}}
}

// runOrgCIPoolWith installs the pool mock and drives rootCmd with it.
func runOrgCIPoolWith(t *testing.T, mock *orgCIPoolMock, args ...string) (string, error) {
	t.Helper()
	setMockClient(t, mock)
	return runOrgCIPoolInstalled(t, mock, args...)
}

func runOrgCIPoolInstalled(t *testing.T, mock *orgCIPoolMock, args ...string) (string, error) {
	t.Helper()
	resetOrgCISettingsFlags(t)
	for _, command := range []*cobra.Command{orgCIPoolListCmd, orgCIPoolAddCmd, orgCIPoolRemoveCmd} {
		command.Flags().VisitAll(func(flag *pflag.Flag) {
			_ = flag.Value.Set(flag.DefValue)
			flag.Changed = false
		})
	}
	output := new(strings.Builder)
	rootCmd.SetOut(output)
	rootCmd.SetErr(output)
	rootCmd.SetArgs(args)
	executeError := rootCmd.Execute()
	return output.String(), executeError
}

func TestRunOrgCIPoolList_ShowsEveryMemberAndThePrimary(t *testing.T) {
	mock := &orgCIPoolMock{pool: twoMemberPool()}
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "list")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	for _, fragment := range []string{"ci-hel1", "ci-hel1-b", "primary", "200"} {
		if !strings.Contains(output, fragment) {
			t.Errorf("expected %q in %s", fragment, output)
		}
	}
}

func TestRunOrgCIPoolList_SaysWhenNoMemberIsListed(t *testing.T) {
	mock := &orgCIPoolMock{pool: client.OrganisationCIPool{Members: []client.OrganisationCIPoolMember{
		{ClusterID: poolPrimaryID, ClusterName: "ci-hel1", Weight: 100, IsPrimary: true},
	}}}
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "list")
	if executeError != nil {
		t.Fatalf("execute failed: %v", executeError)
	}
	if !strings.Contains(output, "every run goes to the pipeline cluster") {
		t.Errorf("an unpooled organisation is told how runs are placed, got %s", output)
	}
}

func TestRunOrgCIPoolList_JSONIsThePool(t *testing.T) {
	mock := &orgCIPoolMock{pool: twoMemberPool()}
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "list", "-o", "json")
	if executeError != nil {
		t.Fatalf("execute failed: %v", executeError)
	}
	var decoded client.OrganisationCIPool
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("stdout is not the pool as JSON: %v\n%s", decodeError, output)
	}
	if !decoded.IsPooled || len(decoded.Members) != 2 || decoded.Members[1].Weight != 200 {
		t.Errorf("decoded = %+v", decoded)
	}
}

func TestRunOrgCIPoolAdd_ResolvesTheClusterNameAndSendsTheWeight(t *testing.T) {
	mock := &orgCIPoolMock{pool: twoMemberPool()}
	mock.clusters = []client.ClusterListItem{{ID: poolSecondID, Name: "ci-hel1-b"}}
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "add", "ci-hel1-b",
		"--weight", "200")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if len(mock.setClusterIDs) != 1 || mock.setClusterIDs[0] != poolSecondID {
		t.Fatalf("expected the resolved cluster id, got %v", mock.setClusterIDs)
	}
	if mock.setWeights[0] == nil || *mock.setWeights[0] != 200 {
		t.Errorf("expected weight 200, got %v", mock.setWeights[0])
	}
}

// An add without --weight must not send one: a member already listed keeps
// its weight, and a default sent by the CLI would reset it. The same holds
// for --priority.
func TestRunOrgCIPoolAdd_WithoutAWeightSendsNone(t *testing.T) {
	mock := &orgCIPoolMock{pool: twoMemberPool()}
	_, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "add", poolSecondID)
	if executeError != nil {
		t.Fatalf("execute failed: %v", executeError)
	}
	if len(mock.setWeights) != 1 || mock.setWeights[0] != nil {
		t.Errorf("expected no weight sent, got %v", mock.setWeights)
	}
	if len(mock.setPriorities) != 1 || mock.setPriorities[0] != nil {
		t.Errorf("expected no priority sent, got %v", mock.setPriorities)
	}
}

func TestRunOrgCIPoolAdd_SendsThePriorityAlone(t *testing.T) {
	mock := &orgCIPoolMock{pool: tieredPool()}
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "add", poolSecondID,
		"--priority", "10")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if mock.setPriorities[0] == nil || *mock.setPriorities[0] != 10 {
		t.Errorf("expected priority 10, got %v", mock.setPriorities[0])
	}
	if mock.setWeights[0] != nil {
		t.Errorf("a priority-only add sends no weight, got %v", *mock.setWeights[0])
	}
}

// A priority 0 is a value to send, not an absent flag: it is how a member is
// moved back to the default tier.
func TestRunOrgCIPoolAdd_SendsAnExplicitPriorityZero(t *testing.T) {
	mock := &orgCIPoolMock{pool: tieredPool()}
	_, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "add", poolSecondID,
		"--priority", "0", "--weight", "150")
	if executeError != nil {
		t.Fatalf("execute failed: %v", executeError)
	}
	if mock.setPriorities[0] == nil || *mock.setPriorities[0] != 0 || mock.setWeights[0] == nil ||
		*mock.setWeights[0] != 150 {
		t.Errorf("expected priority 0 and weight 150, got %v and %v", mock.setPriorities[0], mock.setWeights[0])
	}
}

func TestRunOrgCIPoolList_ShowsEachMembersPriority(t *testing.T) {
	mock := &orgCIPoolMock{pool: tieredPool()}
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "list")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if !strings.Contains(output, "PRIORITY") {
		t.Errorf("expected a priority column in %s", output)
	}
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "ci-office") && !strings.Contains(line, " 10 ") {
			t.Errorf("expected ci-office at priority 10, got %q", line)
		}
	}
}

// A platform that predates priorities answers no priority, which is shown as
// unknown rather than as priority 0.
func TestRunOrgCIPoolList_AnOlderPlatformShowsNoPriority(t *testing.T) {
	mock := &orgCIPoolMock{pool: twoMemberPool()}
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "list")
	if executeError != nil {
		t.Fatalf("execute failed: %v", executeError)
	}
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "ci-hel1-b") && !strings.Contains(line, " - ") {
			t.Errorf("expected an unknown priority for ci-hel1-b, got %q", line)
		}
	}
	jsonOutput, jsonError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "list", "-o", "json")
	if jsonError != nil {
		t.Fatalf("execute failed: %v", jsonError)
	}
	if strings.Contains(jsonOutput, "priority") {
		t.Errorf("an older platform's pool must not grow a priority key: %s", jsonOutput)
	}
}

func TestRunOrgCIPoolRemove_AsksFirstAndRemovesWithYes(t *testing.T) {
	mock := &orgCIPoolMock{pool: twoMemberPool()}
	_, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "remove", poolSecondID, "--yes")
	if executeError != nil {
		t.Fatalf("execute failed: %v", executeError)
	}
	if len(mock.removed) != 1 || mock.removed[0] != poolSecondID {
		t.Errorf("expected the member removed, got %v", mock.removed)
	}
}

func TestRunOrgCIPool_APlatformWithoutPoolsExitsNotFound(t *testing.T) {
	mock := &orgCIPoolMock{poolError: client.ErrCIPoolUnavailable}
	_, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "list")
	if !errors.Is(executeError, client.ErrCIPoolUnavailable) {
		t.Fatalf("expected the unavailable sentence, got %v", executeError)
	}
	if exitCode := exitCodeFor(executeError); exitCode != exitNotFound {
		t.Errorf("exit code = %d, want %d", exitCode, exitNotFound)
	}
}

func TestRunOrgCISettingsGet_ShowsEveryPoolMembersLoad(t *testing.T) {
	clusterName := "ci-hel1"
	clusterID := poolPrimaryID
	mock := &orgCIPoolMock{}
	mock.settings = defaultCISettings()
	mock.capacity = &client.OrganisationCICapacity{
		ClusterID: &clusterID, ClusterName: &clusterName, CIWorkerCount: 4, StepsInFlightOnCluster: 4,
		IsPooled: true,
		PoolMembers: []client.OrganisationCICapacityMember{
			{ClusterID: poolPrimaryID, ClusterName: "ci-hel1", Weight: 100, IsPrimary: true, CIWorkerCount: 4,
				StepsInFlight: 4, CanRunSteps: true, IsFull: true},
			{ClusterID: poolSecondID, ClusterName: "ci-hel1-b", Weight: 200, IsListed: true, CIWorkerCount: 8,
				StepsInFlight: 1, CanRunSteps: true},
		},
	}
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v", executeError)
	}
	for _, fragment := range []string{"CI pool:", "2 clusters", "4 of 4 in use", "(full)", "1 of 8 in use"} {
		if !strings.Contains(output, fragment) {
			t.Errorf("expected %q in %s", fragment, output)
		}
	}
	if strings.Contains(output, "priority") {
		t.Errorf("a platform that predates priorities prints none: %s", output)
	}
}

func TestRunOrgCISettingsGet_SaysAPoolFillsItsHighestPriorityFirst(t *testing.T) {
	clusterName := "ci-cloud"
	clusterID := poolPrimaryID
	preferred, overflow := 10, 0
	mock := &orgCIPoolMock{}
	mock.settings = defaultCISettings()
	mock.capacity = &client.OrganisationCICapacity{
		ClusterID: &clusterID, ClusterName: &clusterName, CIWorkerCount: 4, IsPooled: true,
		PoolMembers: []client.OrganisationCICapacityMember{
			{ClusterID: poolPrimaryID, ClusterName: "ci-cloud", Weight: 100, Priority: &overflow, IsPrimary: true,
				CIWorkerCount: 4, CanRunSteps: true},
			{ClusterID: poolSecondID, ClusterName: "ci-office", Weight: 100, Priority: &preferred, IsListed: true,
				CIWorkerCount: 4, StepsInFlight: 3, CanRunSteps: true},
		},
	}
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v", executeError)
	}
	for _, fragment := range []string{"the highest priority with a free worker", "weight 100, priority 10",
		"weight 100, priority 0, primary"} {
		if !strings.Contains(output, fragment) {
			t.Errorf("expected %q in %s", fragment, output)
		}
	}
}

// A CI cluster that cannot add a node says why and what to do, the
// 2026-10-08 Hetzner refusal shape (ankra-q573dh.15).
func TestRunOrgCISettingsGet_ShowsWhatStopsAClusterGrowing(t *testing.T) {
	clusterName := "ankra-ci"
	clusterID := poolPrimaryID
	waiting, idle := 6, 0
	detail := "hetzner_create_server: Hetzner API 403 (resource_limit_exceeded): shared core limit exceeded"
	stale := "The cluster's events have not synced recently, so Ankra cannot say whether anything is stopping it from adding nodes."
	mock := &orgCIPoolMock{}
	mock.settings = defaultCISettings()
	mock.capacity = &client.OrganisationCICapacity{
		ClusterID: &clusterID, ClusterName: &clusterName, CIWorkerCount: 4, StepsInFlightOnCluster: 4,
		PoolMembers: []client.OrganisationCICapacityMember{
			{ClusterID: poolPrimaryID, ClusterName: "ankra-ci", CIWorkerCount: 4, StepsInFlight: 4, CanRunSteps: true,
				WaitingSteps: &waiting, ScaleUpBlockersState: "blocked",
				ScaleUpBlockers: []client.OrganisationCICapacityBlocker{{
					Code: "provider_quota_exceeded", Category: "waiting",
					Title:    "The cloud provider refused a new node: a quota is reached",
					NextStep: "Your Hetzner project's shared vCPU limit is reached, so no node can be added.",
					Detail:   &detail, Source: "platform", WaitingSteps: 6,
				}}},
			{ClusterID: poolSecondID, ClusterName: "idle-ci", WaitingSteps: &idle, ScaleUpBlockersState: "unknown",
				ScaleUpBlockersUnavailable: &stale},
		},
	}
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v", executeError)
	}
	for _, fragment := range []string{"Blocked:", "ankra-ci: The cloud provider refused a new node",
		"[provider_quota_exceeded]", "Holds 6 waiting step(s).", "shared vCPU limit is reached",
		"Reported: hetzner_create_server: Hetzner API 403"} {
		if !strings.Contains(output, fragment) {
			t.Errorf("expected %q in %s", fragment, output)
		}
	}
	if strings.Contains(output, "idle-ci:") {
		t.Errorf("a cluster with nothing waiting must not report its unread events: %s", output)
	}
}

// A platform that predates blockers prints no Blocked block.
func TestRunOrgCISettingsGet_AnOlderPlatformPrintsNoBlockers(t *testing.T) {
	clusterName := "ci-hel1"
	clusterID := poolPrimaryID
	mock := &orgCIPoolMock{}
	mock.settings = defaultCISettings()
	mock.capacity = &client.OrganisationCICapacity{ClusterID: &clusterID, ClusterName: &clusterName,
		PoolMembers: []client.OrganisationCICapacityMember{{ClusterID: poolPrimaryID, ClusterName: "ci-hel1"}}}
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v", executeError)
	}
	if strings.Contains(output, "Blocked:") {
		t.Errorf("an older platform's capacity printed a Blocked block: %s", output)
	}
}

// An unknown state with no sentence still says so when steps are waiting
// (review on ankra-cli#463).
func TestRunOrgCISettingsGet_AnUnknownStateWithoutASentenceStillSaysSo(t *testing.T) {
	clusterName := "ankra-ci"
	clusterID := poolPrimaryID
	waiting := 2
	mock := &orgCIPoolMock{}
	mock.settings = defaultCISettings()
	mock.capacity = &client.OrganisationCICapacity{ClusterID: &clusterID, ClusterName: &clusterName,
		PoolMembers: []client.OrganisationCICapacityMember{{ClusterID: poolPrimaryID, ClusterName: "ankra-ci",
			WaitingSteps: &waiting, ScaleUpBlockersState: "unknown"}}}
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v", executeError)
	}
	if !strings.Contains(output, "ankra-ci: "+scaleUpBlockersUnreadable) {
		t.Errorf("expected the unreadable sentence in %s", output)
	}
}

// olderPlatformPoolCapacity is a pooled capacity answer from a platform that
// predates the member state and the opportunistic flag: it sends neither.
func olderPlatformPoolCapacity() *client.OrganisationCICapacity {
	clusterName := "ci-hel1"
	clusterID := poolPrimaryID
	preferred, overflow := 10, 0
	return &client.OrganisationCICapacity{
		ClusterID: &clusterID, ClusterName: &clusterName, CIWorkerCount: 4, StepsInFlightOnCluster: 4,
		MaxParallelRuns: 16, IsPooled: true,
		PoolMembers: []client.OrganisationCICapacityMember{
			{ClusterID: poolPrimaryID, ClusterName: "ci-hel1", Weight: 100, Priority: &overflow, IsPrimary: true,
				CIWorkerCount: 4, StepsInFlight: 4, CanRunSteps: true, IsFull: true},
			{ClusterID: poolSecondID, ClusterName: "ci-office", Weight: 200, Priority: &preferred, IsListed: true,
				CIWorkerCount: 8, StepsInFlight: 1},
		},
	}
}

// A platform that predates the member state and the opportunistic flag
// renders its pool to the byte as it did before the CLI knew either, and
// -o json grows neither key: an absent state is not "in placement".
func TestRunOrgCISettingsGet_AnOlderPlatformsPoolCapacityIsUnchanged(t *testing.T) {
	mock := &orgCIPoolMock{}
	mock.settings = defaultCISettings()
	mock.capacity = olderPlatformPoolCapacity()
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v", executeError)
	}
	want := "\nCapacity:\n" +
		"  CI slots:                4 of 4 in use on ci-hel1\n" +
		"  Live resize:             not supported (a new worker count re-renders the agent's release)\n" +
		"  CI pool:                 2 clusters, runs go to the least loaded of the highest priority with a free worker\n" +
		"    ci-hel1                4 of 4 in use, weight 100, priority 0, primary (full)\n" +
		"    ci-office              1 of 8 in use, weight 200, priority 10 (takes no runs: its agent is offline, " +
		"cannot reach its Kubernetes API, or does not run pipeline steps)\n" +
		"  Runs in flight:          0 of 16\n" +
		"  Runs queued:             0\n" +
		"  Steps pending:           0\n" +
		"  Steps waiting on a slot: 0\n"
	if !strings.Contains(output, want) {
		t.Errorf("an older platform's capacity block changed.\nwant:\n%s\ngot:\n%s", want, output)
	}

	jsonOutput, jsonError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "get", "-o", "json")
	if jsonError != nil {
		t.Fatalf("execute failed: %v", jsonError)
	}
	for _, key := range []string{"opportunistic", "member_state"} {
		if strings.Contains(jsonOutput, key) {
			t.Errorf("an older platform's capacity must not grow a %s key: %s", key, jsonOutput)
		}
	}
}

// The opportunistic flag is sent only when it was given on the command line:
// a re-weight or a priority change that sent a default false would clear the
// mark on a member already listed.
func TestRunOrgCIPoolAdd_SendsTheOpportunisticFlagOnlyWhenGiven(t *testing.T) {
	isOpportunistic, isOrdinary := true, false
	for name, testCase := range map[string]struct {
		args []string
		want *bool
	}{
		"no flag":               {},
		"a re-weight":           {args: []string{"--weight", "150"}},
		"a priority change":     {args: []string{"--priority", "10"}},
		"--opportunistic":       {args: []string{"--opportunistic"}, want: &isOpportunistic},
		"--opportunistic=true":  {args: []string{"--opportunistic=true", "--weight", "150"}, want: &isOpportunistic},
		"--opportunistic=false": {args: []string{"--opportunistic=false"}, want: &isOrdinary},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &orgCIPoolMock{pool: opportunisticPool()}
			args := append([]string{"org", "ci-settings", "pool", "add", poolSecondID}, testCase.args...)
			output, executeError := runOrgCIPoolWith(t, mock, args...)
			if executeError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
			}
			if len(mock.setOpportunistic) != 1 {
				t.Fatalf("expected one write, got %d", len(mock.setOpportunistic))
			}
			sent := mock.setOpportunistic[0]
			switch {
			case testCase.want == nil && sent != nil:
				t.Errorf("no flag on the command line sends none, got %t", *sent)
			case testCase.want != nil && (sent == nil || *sent != *testCase.want):
				t.Errorf("opportunistic sent = %v, want %t", sent, *testCase.want)
			}
		})
	}
}

// The same contract on the request itself, through the real client: the body
// of an add carries an opportunistic key only when the flag was given.
func TestRunOrgCIPoolAdd_TheRequestBodyCarriesOpportunisticOnlyWhenGiven(t *testing.T) {
	for name, testCase := range map[string]struct {
		args     []string
		wantBody string
	}{
		"no flag sends no body at all":     {},
		"a re-weight sends the weight":     {args: []string{"--weight", "150"}, wantBody: `{"weight":150}`},
		"a priority change sends it alone": {args: []string{"--priority", "10"}, wantBody: `{"priority":10}`},
		"--opportunistic sends true":       {args: []string{"--opportunistic"}, wantBody: `{"opportunistic":true}`},
		"--opportunistic=false sends false": {args: []string{"--opportunistic=false"},
			wantBody: `{"opportunistic":false}`},
	} {
		t.Run(name, func(t *testing.T) {
			var seenMethod, seenPath, seenBody string
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				seenMethod, seenPath = request.Method, request.URL.Path
				body, _ := io.ReadAll(request.Body)
				seenBody = string(body)
				_ = json.NewEncoder(writer).Encode(opportunisticPool())
			}))
			defer server.Close()
			mock := &orgCIPoolMock{}
			setMockClient(t, mock)
			previousClient := apiClient
			apiClient = client.New("test-token", server.URL)
			t.Cleanup(func() { apiClient = previousClient })

			args := append([]string{"org", "ci-settings", "pool", "add", poolSecondID}, testCase.args...)
			output, executeError := runOrgCIPoolInstalled(t, mock, args...)
			if executeError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
			}
			if seenMethod != http.MethodPut || seenPath != "/api/v1/org/ci-settings/pool/"+poolSecondID {
				t.Errorf("request = %s %s", seenMethod, seenPath)
			}
			if seenBody != testCase.wantBody {
				t.Errorf("body = %q, want %q", seenBody, testCase.wantBody)
			}
		})
	}
}

// opportunisticPool is a current platform's pool: every member carries the
// flag, and the listed laptop is marked.
func opportunisticPool() client.OrganisationCIPool {
	priority := 0
	isOpportunistic, isOrdinary := true, false
	return client.OrganisationCIPool{IsPooled: true, Members: []client.OrganisationCIPoolMember{
		{ClusterID: poolPrimaryID, ClusterName: "ci-hel1", Weight: 100, Priority: &priority,
			Opportunistic: &isOrdinary, IsPrimary: true},
		{ClusterID: poolSecondID, ClusterName: "ci-laptop", Weight: 100, Priority: &priority,
			Opportunistic: &isOpportunistic, IsListed: true},
	}}
}

func TestRunOrgCIPoolList_ShowsWhichMembersAreOpportunistic(t *testing.T) {
	mock := &orgCIPoolMock{pool: opportunisticPool()}
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "list")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if !strings.Contains(output, "OPPORTUNISTIC") {
		t.Errorf("expected an opportunistic column in %s", output)
	}
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "ci-laptop") && !strings.Contains(line, " yes ") {
			t.Errorf("expected ci-laptop marked opportunistic, got %q", line)
		}
		if strings.Contains(line, "ci-hel1") && !strings.Contains(line, " no ") {
			t.Errorf("expected ci-hel1 not marked, got %q", line)
		}
	}
	jsonOutput, jsonError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "list", "-o", "json")
	if jsonError != nil {
		t.Fatalf("execute failed: %v", jsonError)
	}
	var decoded client.OrganisationCIPool
	if decodeError := json.Unmarshal([]byte(jsonOutput), &decoded); decodeError != nil {
		t.Fatalf("stdout is not the pool as JSON: %v\n%s", decodeError, jsonOutput)
	}
	if decoded.Members[0].Opportunistic == nil || *decoded.Members[0].Opportunistic ||
		decoded.Members[1].Opportunistic == nil || !*decoded.Members[1].Opportunistic {
		t.Errorf("-o json carries each member's flag, false included: %s", jsonOutput)
	}
}

// A platform that predates the flag answers none, which is shown as unknown
// rather than as "no", and -o json grows no key.
func TestRunOrgCIPoolList_AnOlderPlatformShowsNoOpportunisticFlag(t *testing.T) {
	mock := &orgCIPoolMock{pool: tieredPool()}
	output, executeError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "list")
	if executeError != nil {
		t.Fatalf("execute failed: %v", executeError)
	}
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "ci-office") && (!strings.Contains(line, " - ") ||
			strings.Contains(line, " no ") || strings.Contains(line, " yes ")) {
			t.Errorf("expected an unknown flag for ci-office, got %q", line)
		}
	}
	jsonOutput, jsonError := runOrgCIPoolWith(t, mock, "org", "ci-settings", "pool", "list", "-o", "json")
	if jsonError != nil {
		t.Fatalf("execute failed: %v", jsonError)
	}
	if strings.Contains(jsonOutput, "opportunistic") {
		t.Errorf("an older platform's pool must not grow an opportunistic key: %s", jsonOutput)
	}
}

func TestOrgCIPoolAddHelp_ExplainsTheOpportunisticFlag(t *testing.T) {
	registered := orgCIPoolAddCmd.Flags().Lookup("opportunistic")
	if registered == nil {
		t.Fatalf("--opportunistic is not registered")
	}
	for _, want := range []string{"expected to come and go", "only the work no other member has room for",
		"never default branch work", "=false clears the mark"} {
		if !strings.Contains(registered.Usage, want) {
			t.Errorf("--opportunistic help must say %q, got %q", want, registered.Usage)
		}
	}
	if !strings.Contains(orgCIPoolAddCmd.Long, "changing a weight or a priority never clears it") {
		t.Errorf("the add help must say an untouched flag is kept, got:\n%s", orgCIPoolAddCmd.Long)
	}
}

// memberStateCapacity is a current platform's capacity for a three-member
// pool: one in placement, one away and one the platform read no state for.
func memberStateCapacity(states ...*client.OrganisationCICapacityMemberState) *client.OrganisationCICapacity {
	clusterName := "ci-hel1"
	clusterID := poolPrimaryID
	priority := 0
	isOpportunistic, isOrdinary := true, false
	capacity := &client.OrganisationCICapacity{
		ClusterID: &clusterID, ClusterName: &clusterName, CIWorkerCount: 4, MaxParallelRuns: 16, IsPooled: true,
		PoolMembers: []client.OrganisationCICapacityMember{
			{ClusterID: poolPrimaryID, ClusterName: "ci-hel1", Weight: 100, Priority: &priority, IsPrimary: true,
				CIWorkerCount: 4, CanRunSteps: true, Opportunistic: &isOrdinary},
			{ClusterID: poolSecondID, ClusterName: "ci-laptop", Weight: 100, Priority: &priority, IsListed: true,
				CIWorkerCount: 8, Opportunistic: &isOpportunistic},
			{ClusterID: "9d3b2c4e-2222-4c2f-9e6f-2a1d8b3c4d5e", ClusterName: "ci-spot", Weight: 100,
				Priority: &priority, IsListed: true, CIWorkerCount: 8, CanRunSteps: true,
				Opportunistic: &isOrdinary},
		},
	}
	for index, state := range states {
		capacity.PoolMembers[index].MemberState = state
	}
	return capacity
}

func runOrgCISettingsGetWithCapacity(t *testing.T, capacity *client.OrganisationCICapacity,
	outputArgs ...string) string {
	t.Helper()
	mock := &orgCIPoolMock{}
	mock.settings = defaultCISettings()
	mock.capacity = capacity
	output, executeError := runOrgCIPoolWith(t, mock, append([]string{"org", "ci-settings", "get"}, outputArgs...)...)
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	return output
}

// An away member says so with why, since when, the share it may hold, the
// steps that ran elsewhere and what happens next; a member in placement is
// one line; a member with a null state prints nothing.
func TestRunOrgCISettingsGet_ShowsAnAwayMember(t *testing.T) {
	reason := client.CIMemberAwayReasonAgentSilent
	since := "2026-12-13T10:02:00Z"
	next := "It takes work again once its agent checks in, on a ramp."
	output := runOrgCISettingsGetWithCapacity(t, memberStateCapacity(
		&client.OrganisationCICapacityMemberState{State: client.CIMemberStateInPlacement, SharePercent: 100,
			IsEnforced: true},
		&client.OrganisationCICapacityMemberState{State: client.CIMemberStateAway, Reason: &reason, Since: &since,
			SharePercent: 0, RescuedSteps: 3, Next: &next, IsEnforced: true},
		nil,
	))
	for _, fragment := range []string{
		"  Member state:\n",
		"    ci-hel1: in placement\n",
		"    ci-laptop: away (its agent stopped checking in) since 2026-12-13T10:02:00Z (",
		"      Share of its CI workers it may hold: 0%\n",
		"      Steps it held that ran on another member: 3\n",
		"      Next: It takes work again once its agent checks in, on a ramp.\n",
		"    ci-laptop              0 of 8 in use, weight 100, priority 0, opportunistic (takes no runs:",
		"    ci-hel1                0 of 4 in use, weight 100, priority 0, primary\n",
	} {
		if !strings.Contains(output, fragment) {
			t.Errorf("expected %q in:\n%s", fragment, output)
		}
	}
	if strings.Contains(output, "ci-spot:") {
		t.Errorf("a member with a null state must print no state:\n%s", output)
	}
	if strings.Contains(output, "shadow") || strings.Contains(output, "ci-hel1: in placement\n      ") {
		t.Errorf("an enforced reading is not marked, and a member in placement has no detail:\n%s", output)
	}
}

// A returning member shows the share of its workers it holds while it ramps,
// and why it had been away.
func TestRunOrgCISettingsGet_ShowsAReturningMemberWithItsShare(t *testing.T) {
	reason := client.CIMemberAwayReasonStepsNotStarting
	since := "2026-12-13T10:20:00Z"
	next := "It takes all of its workers again after ten minutes of clean steps."
	output := runOrgCISettingsGetWithCapacity(t, memberStateCapacity(nil,
		&client.OrganisationCICapacityMemberState{State: client.CIMemberStateReturning, Reason: &reason,
			Since: &since, SharePercent: 25, Next: &next, IsEnforced: true}))
	for _, fragment := range []string{
		"    ci-laptop: returning (was away: its steps stopped starting) since 2026-12-13T10:20:00Z (",
		"      Share of its CI workers it may hold: 25%\n",
		"      Next: It takes all of its workers again after ten minutes of clean steps.\n",
	} {
		if !strings.Contains(output, fragment) {
			t.Errorf("expected %q in:\n%s", fragment, output)
		}
	}
	if strings.Contains(output, "Steps it held") || strings.Contains(output, "ci-hel1:") {
		t.Errorf("no rescued steps and no state print neither line:\n%s", output)
	}
}

// Under shadow the reading is recorded and nothing is changed, and the
// output says so instead of reading as a member that was taken out.
func TestRunOrgCISettingsGet_MarksAMemberStateThatIsNotEnforced(t *testing.T) {
	reason := client.CIMemberAwayReasonAgentSilent
	since := "2026-12-13T10:02:00Z"
	output := runOrgCISettingsGetWithCapacity(t, memberStateCapacity(nil,
		&client.OrganisationCICapacityMemberState{State: client.CIMemberStateAway, Reason: &reason, Since: &since,
			SharePercent: 0, RescuedSteps: 2}))
	for _, fragment := range []string{
		") [shadow: recorded only, nothing was changed]\n",
		"      Steps it held that would have run on another member: 2\n",
	} {
		if !strings.Contains(output, fragment) {
			t.Errorf("expected %q in:\n%s", fragment, output)
		}
	}
}

// The states the member health rule writes, an unknown reading and a state a
// later platform adds all print; a timestamp that is not one is shown as sent.
func TestRunOrgCISettingsGet_ShowsEveryOtherMemberState(t *testing.T) {
	since := "a while ago"
	laterReason := "a-later-reason"
	output := runOrgCISettingsGetWithCapacity(t, memberStateCapacity(
		&client.OrganisationCICapacityMemberState{State: client.CIMemberStateFailing, Since: &since,
			SharePercent: 100, IsEnforced: true},
		&client.OrganisationCICapacityMemberState{State: client.CIMemberStateUnknown, SharePercent: 100,
			IsEnforced: true},
		&client.OrganisationCICapacityMemberState{State: "a-later-state", Reason: &laterReason,
			SharePercent: 100, IsEnforced: true}))
	for _, fragment := range []string{
		"    ci-hel1: failing since a while ago\n",
		"    ci-laptop: unknown (no fresh reading)\n",
		"    ci-spot: a-later-state (a-later-reason)\n",
	} {
		if !strings.Contains(output, fragment) {
			t.Errorf("expected %q in:\n%s", fragment, output)
		}
	}
}

// A member state is shown for an organisation that lists no pool members
// too: the capacity read carries its one cluster as a member.
func TestRunOrgCISettingsGet_ShowsTheMemberStateOfAnUnpooledCluster(t *testing.T) {
	capacity := memberStateCapacity(&client.OrganisationCICapacityMemberState{
		State: client.CIMemberStateProbing, SharePercent: 100, IsEnforced: true})
	capacity.IsPooled = false
	capacity.PoolMembers = capacity.PoolMembers[:1]
	output := runOrgCISettingsGetWithCapacity(t, capacity)
	if !strings.Contains(output, "  Member state:\n    ci-hel1: probing\n") || strings.Contains(output, "CI pool:") {
		t.Errorf("expected the state without a pool block:\n%s", output)
	}
}

// -o json passes the flag and the state through as the platform sent them,
// and leaves a null state out.
func TestRunOrgCISettingsGet_JSONCarriesTheMemberState(t *testing.T) {
	reason := client.CIMemberAwayReasonAgentSilent
	since := "2026-12-13T10:02:00Z"
	next := "It takes work again once its agent checks in, on a ramp."
	output := runOrgCISettingsGetWithCapacity(t, memberStateCapacity(nil,
		&client.OrganisationCICapacityMemberState{State: client.CIMemberStateAway, Reason: &reason, Since: &since,
			SharePercent: 0, RescuedSteps: 3, Next: &next, IsEnforced: true}), "-o", "json")
	var decoded struct {
		Capacity struct {
			PoolMembers []map[string]any `json:"pool_members"`
		} `json:"capacity"`
	}
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("-o json must stay parseable: %v\n%s", decodeError, output)
	}
	primary, laptop := decoded.Capacity.PoolMembers[0], decoded.Capacity.PoolMembers[1]
	if _, hasState := primary["member_state"]; hasState || primary["opportunistic"] != false {
		t.Errorf("a null state is left out beside an explicit false flag, got %v", primary)
	}
	state, isObject := laptop["member_state"].(map[string]any)
	if !isObject || laptop["opportunistic"] != true {
		t.Fatalf("the away member carries its flag and state, got %v", laptop)
	}
	want := map[string]any{"state": "away", "reason": "agent_silent", "since": since, "share_percent": float64(0),
		"rescued_steps": float64(3), "next": next, "is_enforced": true}
	for key, wantValue := range want {
		if state[key] != wantValue {
			t.Errorf("member_state.%s = %v, want %v", key, state[key], wantValue)
		}
	}
}
