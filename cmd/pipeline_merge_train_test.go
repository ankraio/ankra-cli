package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"ankra/internal/client"
)

// pipelineTrainMock records the merge train calls on top of pipelineLaneMock.
type pipelineTrainMock struct {
	pipelineLaneMock

	train           *client.PipelineMergeTrain
	settingsRequest *client.SetPipelineMergeTrainSettingsRequest
	enqueueRequest  *client.EnqueuePipelineMergeTrainRequest
	dequeuedEntryID string
	movedEntryID    string
	frontOptions    client.PipelineMergeTrainFrontOptions
	front           *client.PipelineMergeTrainFront

	// settingsAnswer, when set, is what a settings write answers, and
	// settingsError refuses the write after recording it.
	settingsAnswer *client.PipelineMergeTrainSettings
	settingsError  error

	// repositoryPages answers ListPipelineRepositories one page per call, in
	// order; repositoryListings records what each call asked for.
	repositoryPages    []client.PipelineRepositoryList
	repositoryError    error
	repositoryListings []client.ListPipelineRepositoriesOptions
}

func (mock *pipelineTrainMock) ListPipelineRepositories(_ context.Context,
	options client.ListPipelineRepositoriesOptions) (*client.PipelineRepositoryList, error) {
	mock.repositoryListings = append(mock.repositoryListings, options)
	if mock.repositoryError != nil {
		return nil, mock.repositoryError
	}
	index := len(mock.repositoryListings) - 1
	if index >= len(mock.repositoryPages) {
		return &client.PipelineRepositoryList{Repositories: []client.PipelineRepository{}}, nil
	}
	page := mock.repositoryPages[index]
	return &page, nil
}

// noApplicationsListing is an applications listing read to its end that binds
// nothing, the shape of the cluster and ankra-cli repositories today.
const noApplicationsListing = `{"result":[],"pagination":{"total_pages":1}}`

func pipelineRepositoryRow(id string, owner string, name string) client.PipelineRepository {
	return client.PipelineRepository{ID: id, Provider: "github", Owner: owner, Name: name}
}

func (mock *pipelineTrainMock) GetPipelineMergeTrain(_ context.Context,
	selector client.PipelineSelector) (*client.PipelineMergeTrain, error) {
	mock.lastSelector = selector
	return mock.train, nil
}

func (mock *pipelineTrainMock) SetPipelineMergeTrainSettings(_ context.Context, selector client.PipelineSelector,
	request client.SetPipelineMergeTrainSettingsRequest) (*client.PipelineMergeTrainSettings, error) {
	mock.lastSelector = selector
	mock.settingsRequest = &request
	if mock.settingsError != nil {
		return nil, mock.settingsError
	}
	if mock.settingsAnswer != nil {
		return mock.settingsAnswer, nil
	}
	maxCars := 1
	if request.MaxCars != nil && !request.MaxCars.IsAuto {
		maxCars = request.MaxCars.Number
	}
	autoAdmit := "off"
	if request.AutoAdmit != nil {
		autoAdmit = *request.AutoAdmit
	}
	return &client.PipelineMergeTrainSettings{Enabled: request.Enabled, MaxCars: maxCars, AutoAdmit: autoAdmit}, nil
}

func (mock *pipelineTrainMock) EnqueuePipelineMergeTrain(_ context.Context, selector client.PipelineSelector,
	request client.EnqueuePipelineMergeTrainRequest) (*client.PipelineMergeTrainEntry, error) {
	mock.lastSelector = selector
	mock.enqueueRequest = &request
	return &client.PipelineMergeTrainEntry{ID: "entry-1", PullRequestNumber: request.PullRequestNumber,
		Status: "queued"}, nil
}

func (mock *pipelineTrainMock) DequeuePipelineMergeTrain(_ context.Context, selector client.PipelineSelector,
	entryID string) (*client.PipelineMergeTrainEntry, error) {
	mock.lastSelector = selector
	mock.dequeuedEntryID = entryID
	return &client.PipelineMergeTrainEntry{ID: entryID, PullRequestNumber: 7, Status: "cancelled"}, nil
}

func (mock *pipelineTrainMock) MovePipelineMergeTrainToFront(_ context.Context, selector client.PipelineSelector,
	entryID string, options client.PipelineMergeTrainFrontOptions) (*client.PipelineMergeTrainFrontMove, error) {
	mock.lastSelector = selector
	mock.movedEntryID = entryID
	mock.frontOptions = options
	return &client.PipelineMergeTrainFrontMove{
		PipelineMergeTrainEntry: client.PipelineMergeTrainEntry{ID: entryID, PullRequestNumber: 776, Status: "queued"},
		Front:                   mock.front,
	}, nil
}

func runPipelineTrainCommand(t *testing.T, mock *pipelineTrainMock, arguments ...string) (string, error) {
	t.Helper()
	previous := apiClient
	apiClient = adaptMockClient(mock)
	t.Cleanup(func() { apiClient = adaptMockClient(previous) })
	command := newPipelineTrainCommand()
	output := &bytes.Buffer{}
	command.SetOut(output)
	command.SetErr(output)
	command.SetArgs(arguments)
	runError := command.ExecuteContext(context.Background())
	return output.String(), runError
}

func TestPipelineTrainAddPinsTheHeadAndAcceptsAHashPrefix(t *testing.T) {
	mock := &pipelineTrainMock{}
	sha := strings.Repeat("ab", 20)
	output, runError := runPipelineTrainCommand(t, mock, "add", "#42", "--repository", testPipelineRepositoryID,
		"--head-sha", sha)
	if runError != nil {
		t.Fatalf("add: %v", runError)
	}
	if mock.enqueueRequest == nil || mock.enqueueRequest.PullRequestNumber != 42 || mock.enqueueRequest.HeadSHA != sha {
		t.Fatalf("enqueue request = %+v", mock.enqueueRequest)
	}
	if mock.lastSelector.RepositoryID != testPipelineRepositoryID {
		t.Fatalf("selector = %+v", mock.lastSelector)
	}
	if !strings.Contains(output, "Pull request #42 is in the merge train") {
		t.Fatalf("output = %q", output)
	}
}

func TestPipelineTrainAddSendsTheReaddReasonOnlyWhenGiven(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "add", "7226", "--repository", testPipelineRepositoryID,
		"--readd-reason", "  main fixed the coverage gate in cluster#7380 "); runError != nil {
		t.Fatalf("add: %v", runError)
	}
	if mock.enqueueRequest == nil || mock.enqueueRequest.ReaddReason != "main fixed the coverage gate in cluster#7380" {
		t.Fatalf("the trimmed reason is sent: %+v", mock.enqueueRequest)
	}
	encoded, marshalError := json.Marshal(client.EnqueuePipelineMergeTrainRequest{PullRequestNumber: 7226})
	if marshalError != nil || strings.Contains(string(encoded), "readd_reason") {
		t.Fatalf("an add without a reason sends no readd_reason: %s %v", encoded, marshalError)
	}
}

func TestPipelineTrainAddRefusesANonNumber(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "add", "feature-branch", "--repository",
		testPipelineRepositoryID); runError == nil || exitCodeFor(runError) != exitUsage {
		t.Fatalf("expected a usage error, got %v", runError)
	}
	if mock.enqueueRequest != nil {
		t.Fatal("nothing is sent for an invalid pull request number")
	}
}

func TestPipelineTrainEnableSendsMaxCarsOnlyWhenGiven(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	if mock.settingsRequest == nil || !mock.settingsRequest.Enabled || mock.settingsRequest.MaxCars != nil {
		t.Fatalf("an enable without --max-cars keeps the current value, got %+v", mock.settingsRequest)
	}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--max-cars", "3", "--repository",
		testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable --max-cars: %v", runError)
	}
	if mock.settingsRequest.MaxCars == nil || *mock.settingsRequest.MaxCars != *client.PipelineMergeTrainNumber(3) {
		t.Fatalf("settings request = %+v", mock.settingsRequest)
	}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--max-cars", "16", "--repository",
		testPipelineRepositoryID); runError != nil {
		t.Fatalf("--max-cars 16 is the largest batch and is accepted: %v", runError)
	}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--max-cars", "17", "--repository",
		testPipelineRepositoryID); runError == nil || exitCodeFor(runError) != exitUsage {
		t.Fatalf("--max-cars 17 is a usage error, got %v", runError)
	}
	if _, runError := runPipelineTrainCommand(t, mock, "disable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("disable: %v", runError)
	}
	if mock.settingsRequest.Enabled {
		t.Fatal("disable switches the train off")
	}
}

func TestPipelineTrainListShowsTheQueueInOrderAndWhatLeft(t *testing.T) {
	commit := strings.Repeat("c", 40)
	runID := "run-1"
	reason := "Merged by the merge train."
	isMatch := true
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings: client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 2},
		Entries: []client.PipelineMergeTrainEntry{
			{ID: "entry-1", PullRequestNumber: 11, PullRequestTitle: "First", Status: "testing", Attempt: 1,
				CarCommitSHA: &commit, PipelineRunID: &runID},
			{ID: "entry-2", PullRequestNumber: 12, PullRequestTitle: "Second", Status: "queued"},
		},
		Recent: []client.PipelineMergeTrainEntry{
			{ID: "entry-0", PullRequestNumber: 10, Status: "merged", ReasonText: &reason, MergeCommitSHA: &commit,
				MergeTreeMatches: &isMatch},
		},
	}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	for _, want := range []string{"Merge train: on, 2 car(s)", "#11 First", "testing", "ccccccc", "#12 Second",
		"Recently left the train", "#10", "yes"} {
		if !strings.Contains(output, want) {
			t.Fatalf("output lacks %q:\n%s", want, output)
		}
	}
	if strings.Index(output, "#11") > strings.Index(output, "#12") {
		t.Fatalf("the first car is listed first:\n%s", output)
	}

	jsonOutput, jsonError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID,
		"-o", "json")
	if jsonError != nil {
		t.Fatalf("list -o json: %v", jsonError)
	}
	var decoded client.PipelineMergeTrain
	if unmarshalError := json.Unmarshal([]byte(jsonOutput), &decoded); unmarshalError != nil ||
		len(decoded.Entries) != 2 {
		t.Fatalf("json output = %q (%v)", jsonOutput, unmarshalError)
	}
}

func TestPipelineTrainRemoveNamesTheEntry(t *testing.T) {
	mock := &pipelineTrainMock{}
	output, runError := runPipelineTrainCommand(t, mock, "remove", "entry-9", "--repository", testPipelineRepositoryID)
	if runError != nil || mock.dequeuedEntryID != "entry-9" || !strings.Contains(output, "left the merge train") {
		t.Fatalf("remove = %q %v %q", mock.dequeuedEntryID, runError, output)
	}
}

// TestPipelineTrainFindsTheCheckoutsRepositoryWhenNoApplicationIsBound is
// ankra-q573dh.37: a connected repository with no application bound to it
// (cluster, ankra-cli) used to answer "one of --application or --repository
// is required" from inside its own checkout, so nobody could tell whether it
// had a train. The repository is now looked up by the origin's owner/name.
func TestPipelineTrainFindsTheCheckoutsRepositoryWhenNoApplicationIsBound(t *testing.T) {
	seedPipelineCheckout(t, "https://github.com/acme/platform.git")
	mock := &pipelineTrainMock{repositoryPages: []client.PipelineRepositoryList{{
		Repositories: []client.PipelineRepository{pipelineRepositoryRow(testPipelineRepositoryID, "Acme", "Platform")},
	}}}
	mock.applicationsListing = noApplicationsListing
	output, runError := runPipelineTrainCommand(t, mock, "add", "7")
	if runError != nil {
		t.Fatalf("add inside an unbound checkout = %v, want the repository looked up", runError)
	}
	if mock.lastSelector.RepositoryID != testPipelineRepositoryID || mock.lastSelector.ApplicationID != "" {
		t.Fatalf("selector = %+v, want the repository the origin names", mock.lastSelector)
	}
	if len(mock.repositoryListings) != 1 {
		t.Fatalf("repository listing read %d times, want once", len(mock.repositoryListings))
	}
	if asked := mock.repositoryListings[0]; asked.Provider != "github" || asked.Owner != "acme" || asked.Name != "platform" {
		t.Errorf("listing asked for %+v, want github acme/platform", asked)
	}
	if !strings.Contains(output, "Using the pipeline repository Acme/Platform") {
		t.Errorf("output = %q, want the repository it resolved to named", output)
	}
}

// TestPipelineTrainMatchesTheRepositoryOnAPlatformThatIgnoresTheFilter pins
// the backward-compatible arm: a platform older than the owner/name filter
// answers the whole listing, a page at a time, and the CLI must still pick
// the checkout's repository out of it - not the first row it is handed.
func TestPipelineTrainMatchesTheRepositoryOnAPlatformThatIgnoresTheFilter(t *testing.T) {
	seedPipelineCheckout(t, "git@github.com:acme/platform.git")
	nextCursor := "cursor-2"
	mock := &pipelineTrainMock{repositoryPages: []client.PipelineRepositoryList{
		{Repositories: []client.PipelineRepository{
			pipelineRepositoryRow("repo-other", "acme", "platform-docs"),
			pipelineRepositoryRow("repo-elsewhere", "other", "platform"),
		}, NextCursor: &nextCursor},
		{Repositories: []client.PipelineRepository{
			pipelineRepositoryRow(testPipelineRepositoryID, "acme", "platform"),
		}},
	}}
	mock.applicationsListing = noApplicationsListing
	if _, runError := runPipelineTrainCommand(t, mock, "enable"); runError != nil {
		t.Fatalf("enable = %v", runError)
	}
	if mock.lastSelector.RepositoryID != testPipelineRepositoryID {
		t.Fatalf("selector = %+v, want the matching row from the second page", mock.lastSelector)
	}
	if len(mock.repositoryListings) != 2 || mock.repositoryListings[1].Cursor != nextCursor {
		t.Fatalf("listing calls = %+v, want the second page read by its cursor", mock.repositoryListings)
	}
}

// TestPipelineTrainSaysWhenTheCheckoutsRepositoryIsNotConnected pins the
// three answers: a listing read to its end without the repository is "not
// connected" (exitNotFound, which a caller may read as "no train"), and a
// listing that could not be read is an error that claims nothing about it.
func TestPipelineTrainSaysWhenTheCheckoutsRepositoryIsNotConnected(t *testing.T) {
	seedPipelineCheckout(t, "https://github.com/acme/platform.git")

	notConnected := &pipelineTrainMock{repositoryPages: []client.PipelineRepositoryList{{
		Repositories: []client.PipelineRepository{pipelineRepositoryRow("repo-other", "acme", "other")},
	}}}
	notConnected.applicationsListing = noApplicationsListing
	_, runError := runPipelineTrainCommand(t, notConnected, "add", "7")
	if runError == nil || exitCodeFor(runError) != exitNotFound ||
		!strings.Contains(runError.Error(), "acme/platform is not connected to Ankra Pipelines") {
		t.Fatalf("an unconnected repository = %v (exit %d), want a not-found naming it", runError, exitCodeFor(runError))
	}
	if notConnected.enqueueRequest != nil {
		t.Fatal("nothing is enqueued when the repository is not connected")
	}

	unreadable := &pipelineTrainMock{repositoryError: errors.New("Internal error")}
	unreadable.applicationsListing = noApplicationsListing
	_, runError = runPipelineTrainCommand(t, unreadable, "add", "7")
	if runError == nil || exitCodeFor(runError) == exitNotFound || !strings.Contains(runError.Error(), "Internal error") {
		t.Fatalf("an unreadable listing = %v (exit %d), want its error, never a not-found",
			runError, exitCodeFor(runError))
	}
}

// TestPipelineTrainStillPrefersTheBoundApplication pins that the repository
// lookup is a fallback: a checkout whose origin has one application bound
// keeps resolving to that application, and the repository listing is never
// read.
func TestPipelineTrainStillPrefersTheBoundApplication(t *testing.T) {
	seedPipelineCheckout(t, "https://github.com/acme/payments.git")
	mock := &pipelineTrainMock{}
	mock.applicationsListing = applicationBoundTo("acme", "payments")
	if _, runError := runPipelineTrainCommand(t, mock, "add", "7"); runError != nil {
		t.Fatalf("add = %v", runError)
	}
	if mock.lastSelector.ApplicationID != testApplicationID || mock.lastSelector.RepositoryID != "" {
		t.Fatalf("selector = %+v, want the bound application", mock.lastSelector)
	}
	if len(mock.repositoryListings) != 0 {
		t.Fatalf("repository listing read %d times, want never", len(mock.repositoryListings))
	}
}

// TestPipelineTrainOutsideACheckoutStillAsksForAFlag pins that nothing is
// guessed without an origin to read.
func TestPipelineTrainOutsideACheckoutStillAsksForAFlag(t *testing.T) {
	chdirOutsideGitDiscovery(t, t.TempDir())
	mock := &pipelineTrainMock{}
	_, runError := runPipelineTrainCommand(t, mock, "add", "7")
	if runError == nil || exitCodeFor(runError) != exitUsage ||
		runError.Error() != "one of --application or --repository is required" {
		t.Fatalf("outside a checkout = %v, want the usage error", runError)
	}
	if len(mock.repositoryListings) != 0 {
		t.Fatal("the repository listing must not be read without an origin")
	}
}

func TestPipelineTrainFrontFindsThePullRequestsEntryByNumber(t *testing.T) {
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{Entries: []client.PipelineMergeTrainEntry{
		{ID: "entry-767", PullRequestNumber: 767, Status: "testing"},
		{ID: "entry-776", PullRequestNumber: 776, Status: "queued"},
	}}}
	output, runError := runPipelineTrainCommand(t, mock, "front", "#776", "--repository", testPipelineRepositoryID)
	if runError != nil || mock.movedEntryID != "entry-776" {
		t.Fatalf("front = %q %v", mock.movedEntryID, runError)
	}
	if mock.lastSelector.RepositoryID != testPipelineRepositoryID {
		t.Fatalf("selector = %+v", mock.lastSelector)
	}
	if mock.frontOptions != (client.PipelineMergeTrainFrontOptions{}) {
		t.Fatalf("no flag asks for the default move, got %+v", mock.frontOptions)
	}
	for _, sentence := range []string{"Pull request #776 is at the front of the merge train",
		"does not report what a move costs yet", "ahead of every car still queued, building or testing"} {
		if !strings.Contains(output, sentence) {
			t.Fatalf("a platform that answers no cost is named as one that moved ahead of the cars, output = %q", output)
		}
	}
}

func TestPipelineTrainFrontPrintsWhatTheMoveCostAndWhatCancellingWouldCost(t *testing.T) {
	entries := &client.PipelineMergeTrain{Entries: []client.PipelineMergeTrainEntry{
		{ID: "entry-776", PullRequestNumber: 776, Status: "queued"}}}
	aheadOfTheCars := client.PipelineMergeTrainFrontPlan{Place: 1, CarsRebuilt: 15, RunsStopped: 2, PassesLost: 5}
	cases := []struct {
		name      string
		arguments []string
		front     client.PipelineMergeTrainFront
		options   client.PipelineMergeTrainFrontOptions
		want      []string
		unwanted  string
	}{
		{name: "the default move goes behind the cars and takes nothing",
			front: client.PipelineMergeTrainFront{Moved: true, PlaceBefore: 18,
				PipelineMergeTrainFrontPlan: client.PipelineMergeTrainFrontPlan{Place: 16}, IfCancelRunning: aheadOfTheCars},
			want: []string{"Pull request #776 moved from place 18 to place 16 of the merge train, behind the last car",
				"Cost: nothing rebuilt, no running test stopped, no pass lost.",
				"With --cancel-running it would stand at place 1, at the cost of 15 cars rebuilt, 2 running tests " +
					"stopped, 5 passes lost."}},
		{name: "cancelling what runs says what it took",
			arguments: []string{"--cancel-running"},
			options:   client.PipelineMergeTrainFrontOptions{CancelRunning: true},
			front: client.PipelineMergeTrainFront{CancelRunning: true, Moved: true, PlaceBefore: 18,
				PipelineMergeTrainFrontPlan: aheadOfTheCars, IfCancelRunning: aheadOfTheCars},
			want: []string{"moved from place 18 to place 1 of the merge train, ahead of every car still queued, " +
				"building or testing", "Cost: 15 cars rebuilt, 2 running tests stopped, 5 passes lost."},
			unwanted: "With --cancel-running"},
		{name: "a dry run says what would happen and that nothing moved",
			arguments: []string{"--dry-run", "--cancel-running"},
			options:   client.PipelineMergeTrainFrontOptions{CancelRunning: true, DryRun: true},
			front: client.PipelineMergeTrainFront{CancelRunning: true, DryRun: true, PlaceBefore: 18,
				PipelineMergeTrainFrontPlan: client.PipelineMergeTrainFrontPlan{Place: 1, CarsRebuilt: 1, RunsStopped: 1,
					PassesLost: 1}, IfCancelRunning: aheadOfTheCars},
			want: []string{"Dry run, nothing moved. Pull request #776 would go from place 18 to place 1",
				"It would cost: 1 car rebuilt, 1 running test stopped, 1 pass lost."}},
		{name: "a dry run of a move that goes nowhere says so",
			arguments: []string{"--dry-run"},
			options:   client.PipelineMergeTrainFrontOptions{DryRun: true},
			front: client.PipelineMergeTrainFront{DryRun: true, PlaceBefore: 3,
				PipelineMergeTrainFrontPlan: client.PipelineMergeTrainFrontPlan{Place: 3}, IfCancelRunning: aheadOfTheCars},
			want: []string{"Dry run, nothing moved. Pull request #776 would stay at place 3 of the merge train."}},
		{name: "a pull request that already stands behind the last car stays",
			front: client.PipelineMergeTrainFront{PlaceBefore: 3,
				PipelineMergeTrainFrontPlan: client.PipelineMergeTrainFrontPlan{Place: 3}, IfCancelRunning: aheadOfTheCars},
			want: []string{"Pull request #776 stays at place 3 of the merge train",
				"With --cancel-running it would stand at place 1"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			front := testCase.front
			mock := &pipelineTrainMock{train: entries, front: &front}
			arguments := append([]string{"front", "776", "--repository", testPipelineRepositoryID}, testCase.arguments...)
			output, runError := runPipelineTrainCommand(t, mock, arguments...)
			if runError != nil || mock.frontOptions != testCase.options {
				t.Fatalf("front %v sent %+v: %v", testCase.arguments, mock.frontOptions, runError)
			}
			for _, sentence := range testCase.want {
				if !strings.Contains(output, sentence) {
					t.Fatalf("output lacks %q:\n%s", sentence, output)
				}
			}
			if testCase.unwanted != "" && strings.Contains(output, testCase.unwanted) {
				t.Fatalf("output must not say %q:\n%s", testCase.unwanted, output)
			}
		})
	}
}

func TestPipelineTrainFrontPrintsTheMoveAsJSON(t *testing.T) {
	mock := &pipelineTrainMock{front: &client.PipelineMergeTrainFront{Moved: true, PlaceBefore: 4,
		PipelineMergeTrainFrontPlan: client.PipelineMergeTrainFrontPlan{Place: 2}}}
	output, runError := runPipelineTrainCommand(t, mock, "front", "0b7c4d1f-5f6a-4b8c-9d0e-1f2a3b4c5d6e",
		"--repository", testPipelineRepositoryID, "-o", "json")
	if runError != nil || !strings.Contains(output, `"front"`) || !strings.Contains(output, `"place_before": 4`) ||
		!strings.Contains(output, `"pull_request_number": 776`) {
		t.Fatalf("the structured answer carries the entry and the move, got %v:\n%s", runError, output)
	}
}

func TestPipelineTrainFrontPassesAnEntryIDThrough(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "front", "0b7c4d1f-5f6a-4b8c-9d0e-1f2a3b4c5d6e",
		"--repository", testPipelineRepositoryID); runError != nil ||
		mock.movedEntryID != "0b7c4d1f-5f6a-4b8c-9d0e-1f2a3b4c5d6e" {
		t.Fatalf("front = %q %v", mock.movedEntryID, runError)
	}
}

func TestPipelineTrainFrontSaysWhenThePullRequestIsNotInTheTrain(t *testing.T) {
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{Entries: []client.PipelineMergeTrainEntry{
		{ID: "entry-767", PullRequestNumber: 767, Status: "testing"},
	}}}
	_, runError := runPipelineTrainCommand(t, mock, "front", "776", "--repository", testPipelineRepositoryID)
	if runError == nil || exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "not in the merge train") {
		t.Fatalf("expected not found, got %v", runError)
	}
	if mock.movedEntryID != "" {
		t.Fatal("nothing is moved for a pull request outside the train")
	}
}

func TestPipelineTrainFrontRefusesAPullRequestNumberBelowOne(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "front", "0", "--repository",
		testPipelineRepositoryID); runError == nil || exitCodeFor(runError) != exitUsage {
		t.Fatalf("expected a usage error, got %v", runError)
	}
}

func TestPipelineTrainEnableSendsAutoAdmitOnlyWhenGiven(t *testing.T) {
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	if mock.settingsRequest.AutoAdmit != nil {
		t.Fatalf("an enable without --auto-admit keeps the current mode, got %q", *mock.settingsRequest.AutoAdmit)
	}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit", " Shadow ", "--repository",
		testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("enable --auto-admit shadow: %v", runError)
	}
	if mock.settingsRequest.AutoAdmit == nil || *mock.settingsRequest.AutoAdmit != "shadow" {
		t.Fatalf("settings request = %+v", mock.settingsRequest)
	}
	if !strings.Contains(output, "Auto-admit: shadow") {
		t.Fatalf("output does not say the mode:\n%s", output)
	}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit", "always", "--repository",
		testPipelineRepositoryID); runError == nil || exitCodeFor(runError) != exitUsage {
		t.Fatalf("an unknown mode is a usage error, got %v", runError)
	}
	if command := newPipelineTrainSettingsCommand("disable", "off", false); command.Flags().Lookup("auto-admit") != nil {
		t.Fatal("disable takes no --auto-admit: switching the train off stops admission anyway")
	}
}

func TestPipelineTrainListShowsAStackedEntrysParentAndAutoAdmit(t *testing.T) {
	parentNumber := int64(41)
	parentID := "entry-41"
	headBranch := "feature/child"
	by := "user:auth0|abc"
	since := "2026-10-29T07:01:00Z"
	detail := "run #12 passed 30h0m0s ago, more than 24h0m0s"
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings: client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 4, AutoAdmit: "on",
			AutoAdmitBy: &by, AutoAdmitSince: &since},
		Entries: []client.PipelineMergeTrainEntry{
			{ID: parentID, PullRequestNumber: 41, PullRequestTitle: "Parent", Status: "testing"},
			{ID: "entry-42", PullRequestNumber: 42, PullRequestTitle: "Child", Status: "testing",
				PullRequestHeadBranch: &headBranch, ParentEntryID: &parentID, ParentPullRequestNumber: &parentNumber},
		},
		AutoAdmitDecisions: []client.PipelineMergeTrainAdmissionDecision{
			{PullRequestNumber: 50, HeadSHA: strings.Repeat("a", 40), Mode: "on", Outcome: "stale_green",
				Detail: &detail, DecidedAt: "2026-10-29T07:02:25Z"},
		},
	}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	for _, want := range []string{"Auto-admit: on", "Set by user:auth0|abc", "#42 Child (on #41)",
		"Auto-admit's latest decisions", "#50", "aaaaaaa", "stale_green"} {
		if !strings.Contains(output, want) {
			t.Fatalf("output lacks %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "#41 Parent (on") {
		t.Fatalf("an entry based on the default branch rides on nothing:\n%s", output)
	}

	jsonOutput, jsonError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID,
		"-o", "json")
	if jsonError != nil {
		t.Fatalf("list -o json: %v", jsonError)
	}
	for _, want := range []string{`"parent_entry_id": "entry-41"`, `"parent_pull_request_number": 41`,
		`"pull_request_head_branch": "feature/child"`, `"auto_admit": "on"`, `"auto_admit_decisions"`} {
		if !strings.Contains(jsonOutput, want) {
			t.Fatalf("json output lacks %s:\n%s", want, jsonOutput)
		}
	}
}

func TestPipelineTrainListSaysNothingAboutAutoAdmitOnAnOlderPlatform(t *testing.T) {
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings: client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1},
	}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	if strings.Contains(output, "Auto-admit") {
		t.Fatalf("a platform that sent no mode is not described as off:\n%s", output)
	}
}
