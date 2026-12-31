package cmd

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"ankra/internal/client"
)

// registryRetentionRead is one answer of the latest-cleanup read.
type registryRetentionRead struct {
	projects []client.RegistryRetentionRunOutcome
	failure  error
}

func startedRegistryCleanup(project string, runID *string) client.RegistryRetentionRunProject {
	return client.RegistryRetentionRunProject{Project: project, Started: true, RunID: runID}
}

func endedRegistryCleanup(project string, runID string, state string, removed int64, kept int64, failed int64) client.RegistryRetentionRunOutcome {
	return client.RegistryRetentionRunOutcome{Project: project, State: state, RunID: &runID,
		Trigger:   stringPointer(client.RegistryRetentionTriggerManual),
		StartedAt: stringPointer("2026-12-31T00:50:00Z"), FinishedAt: stringPointer("2026-12-31T00:52:00Z"),
		ImagesRemoved: &removed, ImagesKept: &kept, RepositoriesFailed: &failed}
}

func runningRegistryCleanup(project string, runID string) client.RegistryRetentionRunOutcome {
	return client.RegistryRetentionRunOutcome{Project: project, State: client.RegistryRetentionRunRunning, RunID: &runID,
		Trigger: stringPointer(client.RegistryRetentionTriggerSchedule), StartedAt: stringPointer("2026-12-31T00:50:00Z")}
}

func registryCleanupRun(projects ...client.RegistryRetentionRunProject) *client.RegistryRetentionRun {
	return &client.RegistryRetentionRun{Projects: projects, SpaceFreedAt: "when the cleanup finishes"}
}

func pollRegistryCleanupQuickly(t *testing.T) {
	t.Helper()
	previous := registryRetentionRunPollInterval
	registryRetentionRunPollInterval = time.Millisecond
	t.Cleanup(func() { registryRetentionRunPollInterval = previous })
}

func TestRegistryRetentionRunSaysWhereToSeeTheResult(t *testing.T) {
	mock := &registryStorageMock{run: registryCleanupRun(
		startedRegistryCleanup("org-1", stringPointer("2141")),
		client.RegistryRetentionRunProject{Project: "org-1-staging", Reason: stringPointer("a cleanup is already running")},
	)}
	output, runError := runRegistryCommand(t, mock, "", "storage", "retention", "run")
	if runError != nil {
		t.Fatalf("run: %v", runError)
	}
	mustContain(t, output, "org-1: cleanup started", "org-1-staging: not started: a cleanup is already running",
		"stop counting against the storage limit when the cleanup finishes", registryRetentionStatusHint)
	if mock.outcomeReads != 0 {
		t.Fatalf("without --wait nothing is followed, got %d reads", mock.outcomeReads)
	}

	stdout, _, runError := runRegistryCommandSplit(t, mock, "", "storage", "retention", "run", "-o", "json")
	var decoded client.RegistryRetentionRun
	if runError != nil || json.Unmarshal([]byte(stdout), &decoded) != nil || len(decoded.Projects) != 2 {
		t.Fatalf("run -o json: %v\n%s", runError, stdout)
	}
}

func TestRegistryRetentionRunPromisesNothingWhenNothingStarted(t *testing.T) {
	mock := &registryStorageMock{run: registryCleanupRun(
		client.RegistryRetentionRunProject{Project: "org-1", Reason: stringPointer("no retention policy yet")})}
	output, runError := runRegistryCommand(t, mock, "", "storage", "retention", "run")
	if runError != nil {
		t.Fatalf("run: %v", runError)
	}
	mustContain(t, output, "org-1: not started: no retention policy yet")
	if strings.Contains(output, "storage limit") || strings.Contains(output, registryRetentionStatusHint) {
		t.Fatalf("no cleanup started, so nothing is promised:\n%s", output)
	}
}

func TestRegistryRetentionRunWaitFollowsItsOwnRun(t *testing.T) {
	pollRegistryCleanupQuickly(t)
	unread := client.RegistryRetentionRunOutcome{Project: "org-1", State: client.RegistryRetentionRunUnknown,
		Reason: stringPointer("the registry timed out")}
	mock := &registryStorageMock{
		run: registryCleanupRun(startedRegistryCleanup("org-1", stringPointer("2141"))),
		outcomes: []registryRetentionRead{
			// The registry still answers with yesterday's run.
			{projects: []client.RegistryRetentionRunOutcome{
				endedRegistryCleanup("org-1", "999", client.RegistryRetentionRunFinished, 77, 1, 0)}},
			{failure: errors.New("connection reset")},
			{projects: []client.RegistryRetentionRunOutcome{unread}},
			{projects: []client.RegistryRetentionRunOutcome{runningRegistryCleanup("org-1", "2141")}},
			{projects: []client.RegistryRetentionRunOutcome{
				endedRegistryCleanup("org-1", "2141", client.RegistryRetentionRunFinished, 14, 212, 0)}},
		}}
	stdout, stderr, runError := runRegistryCommandSplit(t, mock, "", "storage", "retention", "run", "--wait")
	if runError != nil {
		t.Fatalf("run --wait: %v", runError)
	}
	mustContain(t, stdout, "org-1: removed 14 images, kept 212")
	mustContain(t, stderr, "Cleaning up 1 registry project...")
	if strings.Contains(stdout, "77") || mock.outcomeReads != 5 {
		t.Fatalf("an earlier run is not this one's result (%d reads):\n%s", mock.outcomeReads, stdout)
	}
}

func TestRegistryRetentionRunWaitSaysWhyNothingWasRemoved(t *testing.T) {
	pollRegistryCleanupQuickly(t)
	mock := &registryStorageMock{
		run: registryCleanupRun(startedRegistryCleanup("org-1", stringPointer("7"))),
		outcomes: []registryRetentionRead{{projects: []client.RegistryRetentionRunOutcome{
			endedRegistryCleanup("org-1", "7", client.RegistryRetentionRunFinished, 0, 1, 0)}}},
	}
	output, runError := runRegistryCommand(t, mock, "", "storage", "retention", "run", "--wait")
	if runError != nil {
		t.Fatalf("run --wait: %v", runError)
	}
	mustContain(t, output, "org-1: removed nothing, the policy keeps 1 image\n",
		"See what the policy keeps: ankra registry storage retention")
}

func TestRegistryRetentionRunWaitTellsALaterRunFromItsOwn(t *testing.T) {
	pollRegistryCleanupQuickly(t)
	mock := &registryStorageMock{
		run: registryCleanupRun(startedRegistryCleanup("org-1", stringPointer("7"))),
		outcomes: []registryRetentionRead{{projects: []client.RegistryRetentionRunOutcome{
			endedRegistryCleanup("org-1", "8", client.RegistryRetentionRunFinished, 0, 9, 0)}}},
	}
	output, runError := runRegistryCommand(t, mock, "", "storage", "retention", "run", "--wait")
	if runError != nil {
		t.Fatalf("run --wait: %v", runError)
	}
	mustContain(t, output, "org-1: another cleanup has run since, latest result: removed nothing, the policy keeps 9 images\n")
	if strings.Contains(output, "See what the policy keeps") {
		t.Fatalf("a later run that removed nothing does not say this one did:\n%s", output)
	}

	mock.outcomeReads = 0
	stdout, _, jsonError := runRegistryCommandSplit(t, mock, "", "storage", "retention", "run", "--wait", "-o", "json")
	var decoded registryRetentionWaitedRun
	if jsonError != nil || json.Unmarshal([]byte(stdout), &decoded) != nil || len(decoded.Projects) != 1 {
		t.Fatalf("run --wait -o json: %v\n%s", jsonError, stdout)
	}
	if project := decoded.Projects[0]; project.Outcome != nil || project.LaterOutcome == nil || *project.LaterOutcome.RunID != "8" {
		t.Fatalf("a later run's counts are not the started one's outcome:\n%s", stdout)
	}
}

func TestRegistryRetentionRunWaitSaysWhyTheResultCouldNotBeRead(t *testing.T) {
	pollRegistryCleanupQuickly(t)
	mock := &registryStorageMock{
		run: registryCleanupRun(startedRegistryCleanup("org-1", stringPointer("7"))),
		outcomes: []registryRetentionRead{{projects: []client.RegistryRetentionRunOutcome{{Project: "org-1",
			State: client.RegistryRetentionRunUnknown, Reason: stringPointer("too many repositories to read")}}}},
	}
	stdout, _, runError := runRegistryCommandSplit(t, mock, "", "storage", "retention", "run", "--wait", "--timeout", "20ms")
	if exitCodeFor(runError) != exitWaitTimeout || strings.Contains(runError.Error(), "keeps running") {
		t.Fatalf("a result that could not be read does not say the cleanup runs: %v", runError)
	}
	mustContain(t, stdout, "org-1: cleanup started, its result could not be read: too many repositories to read")
}

func TestRegistryRetentionRunWaitExitCodes(t *testing.T) {
	pollRegistryCleanupQuickly(t)
	notStarted := client.RegistryRetentionRunProject{Project: "org-1-staging", Reason: stringPointer("no retention policy yet")}
	finished := registryRetentionRead{projects: []client.RegistryRetentionRunOutcome{
		endedRegistryCleanup("org-1", "7", client.RegistryRetentionRunFinished, 3, 9, 0)}}
	cases := []struct {
		name      string
		run       *client.RegistryRetentionRun
		outcomes  []registryRetentionRead
		arguments []string
		exitCode  int
		want      []string
	}{
		{"a project that did not start", registryCleanupRun(startedRegistryCleanup("org-1", stringPointer("7")), notStarted),
			[]registryRetentionRead{finished}, nil, exitError,
			[]string{"org-1: removed 3 images, kept 9", "org-1-staging: not started: no retention policy yet"}},
		{"a cleanup that failed", registryCleanupRun(startedRegistryCleanup("org-1", stringPointer("7"))),
			[]registryRetentionRead{{projects: []client.RegistryRetentionRunOutcome{
				endedRegistryCleanup("org-1", "7", client.RegistryRetentionRunFailed, 3, 9, 1)}}}, nil, exitError,
			[]string{"org-1: 1 repository could not be cleaned up, removed at least 3 images"}},
		{"a run the registry did not name", registryCleanupRun(startedRegistryCleanup("org-1", nil)),
			nil, nil, exitWaiting, []string{"org-1: cleanup started, its result is not known yet"}},
		{"a timeout", registryCleanupRun(startedRegistryCleanup("org-1", stringPointer("7"))),
			[]registryRetentionRead{{projects: []client.RegistryRetentionRunOutcome{runningRegistryCleanup("org-1", "7")}}},
			[]string{"--timeout", "20ms"}, exitWaitTimeout, []string{"org-1: cleanup started, its result is not known yet"}},
		{"reads that keep failing", registryCleanupRun(startedRegistryCleanup("org-1", stringPointer("7"))),
			[]registryRetentionRead{{failure: errors.New("connection reset")}}, nil, exitError,
			[]string{"org-1: cleanup started, its result is not known yet"}},
		{"no registry project", registryCleanupRun(), nil, nil, exitOK, []string{"No registry project to clean up."}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			mock := &registryStorageMock{run: testCase.run, outcomes: testCase.outcomes}
			arguments := append([]string{"storage", "retention", "run", "--wait"}, testCase.arguments...)
			stdout, _, runError := runRegistryCommandSplit(t, mock, "", arguments...)
			if exitCode := exitCodeFor(runError); exitCode != testCase.exitCode {
				t.Fatalf("exit code = %d, want %d (%v)", exitCode, testCase.exitCode, runError)
			}
			mustContain(t, stdout, testCase.want...)
		})
	}
}

// refusingWriter is a stdout that takes nothing, such as a pipe whose reader left.
type refusingWriter struct{}

func (refusingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestRegistryRetentionRunWaitKeepsItsFailureWhenTheAnswerCannotBeWritten(t *testing.T) {
	pollRegistryCleanupQuickly(t)
	for name, testCase := range map[string]struct {
		outcome   client.RegistryRetentionRunOutcome
		arguments []string
		exitCode  int
	}{
		"a timeout": {runningRegistryCleanup("org-1", "7"), []string{"--timeout", "20ms"}, exitWaitTimeout},
		"a finished cleanup": {endedRegistryCleanup("org-1", "7", client.RegistryRetentionRunFinished, 3, 9, 0),
			nil, exitError},
	} {
		t.Run(name, func(t *testing.T) {
			previousClient := apiClient
			apiClient = adaptMockClient(&registryStorageMock{
				run:      registryCleanupRun(startedRegistryCleanup("org-1", stringPointer("7"))),
				outcomes: []registryRetentionRead{{projects: []client.RegistryRetentionRunOutcome{testCase.outcome}}},
			})
			t.Cleanup(func() { apiClient = adaptMockClient(previousClient) })
			registryCommand := newRegistryCommand()
			registryCommand.SetOut(refusingWriter{})
			registryCommand.SetErr(io.Discard)
			registryCommand.SetArgs(append([]string{"storage", "retention", "run", "--wait", "-o", "json"}, testCase.arguments...))
			runError := registryCommand.Execute()
			if !errors.Is(runError, io.ErrClosedPipe) || exitCodeFor(runError) != testCase.exitCode {
				t.Fatalf("exit code = %d, want %d (%v)", exitCodeFor(runError), testCase.exitCode, runError)
			}
		})
	}
}

func TestRegistryRetentionRunWaitJSONCarriesTheOutcome(t *testing.T) {
	pollRegistryCleanupQuickly(t)
	mock := &registryStorageMock{
		run: registryCleanupRun(startedRegistryCleanup("org-1", stringPointer("7")),
			client.RegistryRetentionRunProject{Project: "org-1-staging", Reason: stringPointer("no retention policy yet")}),
		outcomes: []registryRetentionRead{{projects: []client.RegistryRetentionRunOutcome{
			endedRegistryCleanup("org-1", "7", client.RegistryRetentionRunFinished, 3, 9, 0)}}},
	}
	stdout, _, runError := runRegistryCommandSplit(t, mock, "", "storage", "retention", "run", "--wait", "-o", "json")
	if exitCodeFor(runError) != exitError {
		t.Fatalf("a project that was not cleaned up fails the command: %v", runError)
	}
	var decoded struct {
		Projects []struct {
			Project string                              `json:"project"`
			Started bool                                `json:"started"`
			Outcome *client.RegistryRetentionRunOutcome `json:"outcome"`
		} `json:"projects"`
	}
	// The bare test command prints its usage after a failure, which the root command silences.
	if decodeError := json.NewDecoder(strings.NewReader(stdout)).Decode(&decoded); decodeError != nil || len(decoded.Projects) != 2 {
		t.Fatalf("decode: %v\n%s", decodeError, stdout)
	}
	if cleaned := decoded.Projects[0]; !cleaned.Started || cleaned.Outcome == nil || *cleaned.Outcome.ImagesRemoved != 3 {
		t.Fatalf("the cleaned project carries its outcome: %+v", cleaned)
	}
	if skipped := decoded.Projects[1]; skipped.Started || skipped.Outcome != nil {
		t.Fatalf("a project that did not start has no outcome: %+v", skipped)
	}
}

func TestRegistryRetentionRunWaitJSONTellsAnUnreadResultFromAnUnfinishedOne(t *testing.T) {
	pollRegistryCleanupQuickly(t)
	mock := &registryStorageMock{
		run: registryCleanupRun(startedRegistryCleanup("org-1", stringPointer("7")), startedRegistryCleanup("org-2", stringPointer("8"))),
		outcomes: []registryRetentionRead{{projects: []client.RegistryRetentionRunOutcome{
			{Project: "org-1", State: client.RegistryRetentionRunUnknown, Reason: stringPointer("too many repositories to read")},
			{Project: "org-2", State: client.RegistryRetentionRunRunning, RunID: stringPointer("8")}}}},
	}
	stdout, _, runError := runRegistryCommandSplit(t, mock, "", "storage", "retention", "run", "--wait", "--timeout", "20ms", "-o", "json")
	if exitCodeFor(runError) != exitWaitTimeout {
		t.Fatalf("neither result came in time: %v", runError)
	}
	var decoded struct {
		Projects []map[string]any `json:"projects"`
	}
	if decodeError := json.NewDecoder(strings.NewReader(stdout)).Decode(&decoded); decodeError != nil || len(decoded.Projects) != 2 {
		t.Fatalf("decode: %v\n%s", decodeError, stdout)
	}
	if reason := decoded.Projects[0]["unread_reason"]; reason != "too many repositories to read" {
		t.Fatalf("the unread project says why: %v", decoded.Projects[0])
	}
	if _, hasReason := decoded.Projects[1]["unread_reason"]; hasReason || decoded.Projects[1]["outcome"] != nil {
		t.Fatalf("the unfinished project was read: %v", decoded.Projects[1])
	}
}

func TestRegistryRetentionRunRefusesATimeoutItWouldIgnore(t *testing.T) {
	for _, arguments := range [][]string{{"--timeout", "5m"}, {"--wait", "--timeout", "0s"}} {
		mock := &registryStorageMock{run: registryCleanupRun()}
		_, runError := runRegistryCommand(t, mock, "", append([]string{"storage", "retention", "run"}, arguments...)...)
		if exitCodeFor(runError) != exitUsage {
			t.Fatalf("%v: %v", arguments, runError)
		}
	}
}

func TestIsRegistryRetentionRunOrLater(t *testing.T) {
	cases := []struct {
		latest  *string
		started string
		want    bool
	}{
		{nil, "7", false},
		{stringPointer("7"), "7", true},
		{stringPointer("10"), "9", true},
		{stringPointer("9"), "10", false},
		{stringPointer("run-b"), "run-a", false},
		{stringPointer("run-a"), "run-a", true},
	}
	for _, testCase := range cases {
		if got := isRegistryRetentionRunOrLater(testCase.latest, testCase.started); got != testCase.want {
			t.Errorf("latest %v, started %s: %v, want %v", testCase.latest, testCase.started, got, testCase.want)
		}
	}
}

func TestRegistryRetentionStatus(t *testing.T) {
	daily := endedRegistryCleanup("org-1", "7", client.RegistryRetentionRunFinished, 1, 212, 0)
	daily.Trigger = stringPointer(client.RegistryRetentionTriggerSchedule)
	unnamed := client.RegistryRetentionRunOutcome{Project: "org-1-odd", State: client.RegistryRetentionRunFinished}
	mock := &registryStorageMock{outcomes: []registryRetentionRead{{projects: []client.RegistryRetentionRunOutcome{
		daily,
		runningRegistryCleanup("org-1-now", "8"),
		endedRegistryCleanup("org-1-broken", "9", client.RegistryRetentionRunFailed, 0, 0, 0),
		endedRegistryCleanup("org-1-empty", "10", client.RegistryRetentionRunFinished, 0, 0, 0),
		{Project: "org-1-new", State: client.RegistryRetentionRunNone},
		{Project: "org-1-bare", State: client.RegistryRetentionRunNone, Reason: stringPointer("This project has no retention policy yet.")},
		{Project: "org-1-dark", State: client.RegistryRetentionRunUnknown, Reason: stringPointer("The registry timed out.")},
		{Project: "org-1-future", State: "paused"},
		unnamed,
	}}}}
	output, runError := runRegistryCommand(t, mock, "", "storage", "retention", "status")
	if runError != nil {
		t.Fatalf("status: %v", runError)
	}
	mustContain(t, output,
		"org-1: removed 1 image, kept 212 (2026-12-31 00:52 UTC, daily run)\n",
		"org-1-now: cleaning up now (since 2026-12-31 00:50 UTC, daily run)\n",
		"org-1-broken: the cleanup did not finish (2026-12-31 00:52 UTC, started by hand)\n",
		"org-1-empty: removed nothing, there are no images (",
		"org-1-new: no cleanup has run yet\n",
		"org-1-bare: This project has no retention policy yet.\n",
		"org-1-dark: not known: The registry timed out.\n",
		"org-1-future: not known: the registry could not be read\n",
		"org-1-odd: finished, but the registry did not say how many images it removed\n")

	stdout, _, runError := runRegistryCommandSplit(t, mock, "", "storage", "retention", "status", "-o", "json")
	var decoded client.RegistryRetentionRunOutcomes
	if runError != nil || json.Unmarshal([]byte(stdout), &decoded) != nil || len(decoded.Projects) != 9 {
		t.Fatalf("status -o json: %v\n%s", runError, stdout)
	}
}

func TestRegistryRetentionStatusOnAPlatformWithoutIt(t *testing.T) {
	mock := &registryStorageMock{outcomes: []registryRetentionRead{{
		failure: &client.UnexpectedResponseError{StatusCode: http.StatusMethodNotAllowed}}}}
	_, runError := runRegistryCommand(t, mock, "", "storage", "retention", "status")
	if runError == nil || !strings.Contains(runError.Error(), "does not report what a cleanup removed yet") {
		t.Fatalf("a platform without the read must not look like a registry with no cleanup: %v", runError)
	}

	// The platform gives each 404 of its own a message, so an empty one came
	// from somewhere else and says nothing about what the platform reports.
	mock = &registryStorageMock{outcomes: []registryRetentionRead{{
		failure: &client.UnexpectedResponseError{StatusCode: http.StatusNotFound}}}}
	_, runError = runRegistryCommand(t, mock, "", "storage", "retention", "status")
	if runError == nil || strings.Contains(runError.Error(), "does not report") {
		t.Fatalf("an empty 404 must be passed on as it is: %v", runError)
	}
}
