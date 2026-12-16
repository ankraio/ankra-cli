package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

const (
	channelSlackID   = "0b7c4d94-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	channelWebhookID = "1c5a2caf-7d2e-4d9f-8b62-3a8e4f9b2c31"
	channelTeamsID   = "2d6b3db0-8e3f-4ea0-9c73-4b9f5a0c3d42"
)

type aiRemediationChannelWrite struct {
	slackWebhookID *string
	reason         string
}

// aiRemediationChannelMock serves the destinations list a page at a time, the
// policy read, and the channel write, recording every write.
type aiRemediationChannelMock struct {
	destinations []client.AlertDestination
	listError    error
	pagesRead    int
	policy       *client.AIRemediationPolicy
	setError     error
	writes       []aiRemediationChannelWrite
}

func (mock *aiRemediationChannelMock) ListAlertDestinations(options client.ListAlertDestinationsOptions) (*client.AlertDestinationList, error) {
	mock.pagesRead++
	if mock.listError != nil {
		return nil, mock.listError
	}
	pageSize := options.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	page := options.Page
	if page <= 0 {
		page = 1
	}
	start := (page - 1) * pageSize
	end := start + pageSize
	if start > len(mock.destinations) {
		start = len(mock.destinations)
	}
	if end > len(mock.destinations) {
		end = len(mock.destinations)
	}
	totalPages := (len(mock.destinations) + pageSize - 1) / pageSize
	if totalPages == 0 {
		totalPages = 1
	}
	return &client.AlertDestinationList{
		Items: append([]client.AlertDestination{}, mock.destinations[start:end]...),
		Pagination: client.AlertDestinationPagination{
			Page: page, PageSize: pageSize, TotalCount: len(mock.destinations), TotalPages: totalPages,
		},
	}, nil
}

func (mock *aiRemediationChannelMock) GetAIRemediationPolicy() (*client.AIRemediationPolicy, error) {
	policy := *mock.policy
	return &policy, nil
}

func (mock *aiRemediationChannelMock) SetAIRemediationSlackWebhook(slackWebhookID *string, reason string) (*client.AIRemediationPolicy, error) {
	write := aiRemediationChannelWrite{reason: reason}
	if slackWebhookID != nil {
		id := *slackWebhookID
		write.slackWebhookID = &id
	}
	mock.writes = append(mock.writes, write)
	if mock.setError != nil {
		return nil, mock.setError
	}
	policy := channelPolicy(write.slackWebhookID)
	return &policy, nil
}

func channelPolicy(slackWebhookID *string) client.AIRemediationPolicy {
	updatedAt := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	return client.AIRemediationPolicy{
		Enabled:               true,
		AutonomyLevel:         "propose",
		TierOverrides:         map[string]string{},
		SlackWebhookID:        slackWebhookID,
		ApproverUserIDs:       []string{},
		MaxActionsPerIncident: 5,
		CooldownMinutes:       30,
		UpdatedAt:             &updatedAt,
	}
}

func channelDestinations() []client.AlertDestination {
	channelID := "C0PLATFORM"
	channelName := "platform-alerts"
	maskedURL := "https://***"
	teamsChannel := "19:abc@thread.tacv2"
	return []client.AlertDestination{
		{ID: channelSlackID, Name: "ops-slack", IntegrationType: "slack", ChannelID: &channelID,
			ChannelName: &channelName, Enabled: true},
		{ID: channelWebhookID, Name: "legacy-hook", IntegrationType: "slack", URL: &maskedURL, Enabled: true},
		{ID: channelTeamsID, Name: "ops-teams", IntegrationType: "teams", ChannelID: &teamsChannel, Enabled: true},
	}
}

func runAIRemediationChannelCommand(t *testing.T, mock any, input string, args ...string) (string, string, error) {
	t.Helper()
	withTempHome(t)
	setMockClient(t, mock)
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(stderr)
	rootCmd.SetIn(strings.NewReader(input))
	rootCmd.SetArgs(args)
	commands := []*cobra.Command{aiRemediationChannelCmd, aiRemediationChannelSetCmd, aiRemediationChannelClearCmd}
	resetTreeFlags(t, commands...)
	t.Cleanup(func() { resetTreeFlags(t, commands...) })
	executeError := rootCmd.Execute()
	return stdout.String(), stderr.String(), executeError
}

func TestAIRemediationChannelSetByIDWritesThatDestination(t *testing.T) {
	mock := &aiRemediationChannelMock{destinations: channelDestinations()}

	stdout, _, runError := runAIRemediationChannelCommand(t, mock, "",
		"ai", "remediation", "channel", "set", channelSlackID, "--reason", "approvals move to #platform-alerts")
	if runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	if len(mock.writes) != 1 || mock.writes[0].slackWebhookID == nil || *mock.writes[0].slackWebhookID != channelSlackID {
		t.Fatalf("writes = %+v", mock.writes)
	}
	if mock.writes[0].reason != "approvals move to #platform-alerts" {
		t.Fatalf("reason = %q", mock.writes[0].reason)
	}
	for _, fragment := range []string{
		"Approval cards now post to ops-slack (channel #platform-alerts).",
		"Only the approval channel changed",
	} {
		if !strings.Contains(stdout, fragment) {
			t.Fatalf("output lacks %q:\n%s", fragment, stdout)
		}
	}
}

func TestAIRemediationChannelSetByNameResolvesTheID(t *testing.T) {
	for _, argument := range []string{"ops-slack", "OPS-Slack"} {
		mock := &aiRemediationChannelMock{destinations: channelDestinations()}
		_, _, runError := runAIRemediationChannelCommand(t, mock, "",
			"ai", "remediation", "channel", "set", argument)
		if runError != nil {
			t.Fatalf("set %q failed: %v", argument, runError)
		}
		if len(mock.writes) != 1 || *mock.writes[0].slackWebhookID != channelSlackID {
			t.Fatalf("set %q: writes = %+v", argument, mock.writes)
		}
		if mock.writes[0].reason != "" {
			t.Fatalf("set %q: no --reason sends none, got %q", argument, mock.writes[0].reason)
		}
	}

	// A webhook-based Slack destination has no channel the platform knows.
	mock := &aiRemediationChannelMock{destinations: channelDestinations()}
	stdout, _, runError := runAIRemediationChannelCommand(t, mock, "",
		"ai", "remediation", "channel", "set", "legacy-hook")
	if runError != nil {
		t.Fatalf("set legacy-hook failed: %v", runError)
	}
	if !strings.Contains(stdout, "legacy-hook (a Slack incoming webhook, posting to the channel it was made for)") {
		t.Fatalf("output:\n%s", stdout)
	}
}

// The name is looked up across every page of destinations, not just the first.
func TestAIRemediationChannelSetFindsANameBeyondTheFirstPage(t *testing.T) {
	destinations := []client.AlertDestination{}
	for index := 0; index < 150; index++ {
		destinations = append(destinations, client.AlertDestination{
			ID: fmt.Sprintf("00000000-0000-4000-8000-%012d", index), Name: fmt.Sprintf("hook-%03d", index),
			IntegrationType: "slack",
		})
	}
	mock := &aiRemediationChannelMock{destinations: destinations}
	_, _, runError := runAIRemediationChannelCommand(t, mock, "",
		"ai", "remediation", "channel", "set", "hook-149")
	if runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	if mock.pagesRead != 2 {
		t.Fatalf("pages read = %d, want 2", mock.pagesRead)
	}
	if len(mock.writes) != 1 || *mock.writes[0].slackWebhookID != "00000000-0000-4000-8000-000000000149" {
		t.Fatalf("writes = %+v", mock.writes)
	}
}

func TestAIRemediationChannelSetRefusesAnAmbiguousName(t *testing.T) {
	destinations := channelDestinations()
	destinations = append(destinations, client.AlertDestination{
		ID: "3e7c4ec1-9f40-4fb1-8d84-5ca06b1d4e53", Name: "Ops-Slack", IntegrationType: "slack"})
	destinations[0].Name = "OPS-slack"
	mock := &aiRemediationChannelMock{destinations: destinations}

	_, _, runError := runAIRemediationChannelCommand(t, mock, "",
		"ai", "remediation", "channel", "set", "ops-slack")
	if runError == nil {
		t.Fatal("two destinations match: the name is ambiguous")
	}
	if got := exitCodeFor(runError); got != exitUsage {
		t.Fatalf("exit code = %d, want %d", got, exitUsage)
	}
	for _, fragment := range []string{"2 alert destinations are named", channelSlackID, "3e7c4ec1-9f40-4fb1-8d84-5ca06b1d4e53"} {
		if !strings.Contains(runError.Error(), fragment) {
			t.Fatalf("error lacks %q: %v", fragment, runError)
		}
	}
	if len(mock.writes) != 0 {
		t.Fatalf("an ambiguous name must not be written: %+v", mock.writes)
	}
}

func TestAIRemediationChannelSetRefusesAnUnknownNameListingTheSlackDestinations(t *testing.T) {
	mock := &aiRemediationChannelMock{destinations: channelDestinations()}

	_, _, runError := runAIRemediationChannelCommand(t, mock, "",
		"ai", "remediation", "channel", "set", "no-such-destination")
	if runError == nil {
		t.Fatal("an unknown name is an error")
	}
	if got := exitCodeFor(runError); got != exitNotFound {
		t.Fatalf("exit code = %d, want %d", got, exitNotFound)
	}
	message := runError.Error()
	for _, fragment := range []string{`no alert destination has the id or name "no-such-destination"`,
		"Slack alert destinations:", "ops-slack", "legacy-hook"} {
		if !strings.Contains(message, fragment) {
			t.Fatalf("error lacks %q: %v", fragment, runError)
		}
	}
	if strings.Contains(message, "ops-teams") {
		t.Fatalf("the list names only Slack destinations: %v", runError)
	}
	if len(mock.writes) != 0 {
		t.Fatalf("an unknown name must not be written: %+v", mock.writes)
	}

	none := &aiRemediationChannelMock{destinations: channelDestinations()[2:]}
	_, _, runError = runAIRemediationChannelCommand(t, none, "",
		"ai", "remediation", "channel", "set", "ops-slack")
	if runError == nil || !strings.Contains(runError.Error(), "This organisation has no Slack alert destination") {
		t.Fatalf("error = %v", runError)
	}
}

func TestAIRemediationChannelSetRefusesADestinationThatIsNotSlack(t *testing.T) {
	for _, argument := range []string{"ops-teams", channelTeamsID} {
		mock := &aiRemediationChannelMock{destinations: channelDestinations()}
		_, _, runError := runAIRemediationChannelCommand(t, mock, "",
			"ai", "remediation", "channel", "set", argument)
		if runError == nil {
			t.Fatalf("set %q: a Teams destination is refused", argument)
		}
		if got := exitCodeFor(runError); got != exitUsage {
			t.Fatalf("set %q: exit code = %d, want %d", argument, got, exitUsage)
		}
		if !strings.Contains(runError.Error(), "is not a Slack destination (its type is teams)") {
			t.Fatalf("set %q: error = %v", argument, runError)
		}
		if len(mock.writes) != 0 {
			t.Fatalf("set %q: nothing is sent for a destination that is not Slack: %+v", argument, mock.writes)
		}
	}
}

func TestAIRemediationChannelSetJSONIsTheAnsweredPolicyAndTheDestination(t *testing.T) {
	mock := &aiRemediationChannelMock{destinations: channelDestinations()}
	stdout, _, runError := runAIRemediationChannelCommand(t, mock, "",
		"ai", "remediation", "channel", "set", "ops-slack", "-o", "json")
	if runError != nil {
		t.Fatalf("set -o json failed: %v", runError)
	}
	var document aiRemediationChannelView
	if unmarshalError := json.Unmarshal([]byte(stdout), &document); unmarshalError != nil {
		t.Fatalf("output is not json: %v\n%s", unmarshalError, stdout)
	}
	if document.SlackWebhookID == nil || *document.SlackWebhookID != channelSlackID ||
		document.Destination == nil || document.Destination.Name != "ops-slack" ||
		document.Policy.SlackWebhookID == nil || *document.Policy.SlackWebhookID != channelSlackID {
		t.Fatalf("document = %s", stdout)
	}
}

func TestAIRemediationChannelSetSurfacesThePlatformRefusal(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		setError error
		wantCode int
		fragment string
	}{
		{name: "not an organisation admin",
			setError: client.NewUnexpectedResponseError(403, "Only organisation admins can change the approval channel."),
			wantCode: exitForbidden, fragment: "Only organisation admins can change the approval channel."},
		{name: "no ai.manage", setError: &client.PermissionDeniedError{Permission: "ai.manage"},
			wantCode: exitForbidden, fragment: "ai.manage"},
		{name: "not a Slack destination of the organisation",
			setError: client.NewUnexpectedResponseError(404, "Slack webhook not found."),
			wantCode: exitNotFound, fragment: "Slack webhook not found."},
		{name: "validation", setError: client.NewUnexpectedResponseError(422, "reason is too long"),
			wantCode: exitError, fragment: "reason is too long"},
	} {
		mock := &aiRemediationChannelMock{destinations: channelDestinations(), setError: testCase.setError}
		_, _, runError := runAIRemediationChannelCommand(t, mock, "",
			"ai", "remediation", "channel", "set", "ops-slack")
		if runError == nil {
			t.Fatalf("%s: expected an error", testCase.name)
		}
		if !strings.Contains(runError.Error(), testCase.fragment) {
			t.Fatalf("%s: error lacks %q: %v", testCase.name, testCase.fragment, runError)
		}
		if got := exitCodeFor(runError); got != testCase.wantCode {
			t.Fatalf("%s: exit code = %d, want %d", testCase.name, got, testCase.wantCode)
		}
	}
}

// A platform without the route is not "that destination does not exist", so
// it must not exit 3.
func TestAIRemediationChannelReportsAPlatformWithoutTheRoute(t *testing.T) {
	for _, args := range [][]string{
		{"ai", "remediation", "channel", "set", "ops-slack"},
		{"ai", "remediation", "channel", "clear", "--yes"},
	} {
		mock := &aiRemediationChannelMock{destinations: channelDestinations(),
			setError: client.ErrAIRemediationChannelRouteMissing}
		_, _, runError := runAIRemediationChannelCommand(t, mock, "", args...)
		if runError == nil || !strings.Contains(runError.Error(),
			"this platform does not support changing the approval channel yet") {
			t.Fatalf("%v: error = %v", args, runError)
		}
		if got := exitCodeFor(runError); got != exitError {
			t.Fatalf("%v: exit code = %d, want %d", args, got, exitError)
		}
	}
}

func TestAIRemediationChannelClearWithYesSendsNull(t *testing.T) {
	mock := &aiRemediationChannelMock{}
	stdout, _, runError := runAIRemediationChannelCommand(t, mock, "",
		"ai", "remediation", "channel", "clear", "--yes", "--reason", "the channel was archived")
	if runError != nil {
		t.Fatalf("clear --yes failed: %v", runError)
	}
	if len(mock.writes) != 1 || mock.writes[0].slackWebhookID != nil {
		t.Fatalf("clear sends a null id: %+v", mock.writes)
	}
	if mock.writes[0].reason != "the channel was archived" {
		t.Fatalf("reason = %q", mock.writes[0].reason)
	}
	if !strings.Contains(stdout, "Approval cards are no longer posted to Slack") ||
		!strings.Contains(stdout, `"Needs you"`) {
		t.Fatalf("output:\n%s", stdout)
	}
	if mock.pagesRead != 0 {
		t.Fatalf("clear needs no destination lookup, read %d page(s)", mock.pagesRead)
	}
}

func TestAIRemediationChannelClearAsksFirstAndIsCancelledWithoutYes(t *testing.T) {
	mock := &aiRemediationChannelMock{}
	_, stderr, runError := runAIRemediationChannelCommand(t, mock, "",
		"ai", "remediation", "channel", "clear")
	if !errors.Is(runError, errCancelled) {
		t.Fatalf("a non-interactive clear without --yes is cancelled, got %v", runError)
	}
	if got := exitCodeFor(runError); got != exitCancelled {
		t.Fatalf("exit code = %d, want %d", got, exitCancelled)
	}
	if !strings.Contains(stderr, "Stop posting Ankra AI's approval cards to Slack?") {
		t.Fatalf("the question goes to stderr, got %q", stderr)
	}
	if len(mock.writes) != 0 {
		t.Fatalf("a cancelled clear must not write: %+v", mock.writes)
	}

	_, _, runError = runAIRemediationChannelCommand(t, mock, "y\n", "ai", "remediation", "channel", "clear")
	if runError != nil {
		t.Fatalf("a confirmed clear failed: %v", runError)
	}
	if len(mock.writes) != 1 || mock.writes[0].slackWebhookID != nil {
		t.Fatalf("writes = %+v", mock.writes)
	}
}

func TestAIRemediationChannelShowsTheCurrentChannel(t *testing.T) {
	id := channelSlackID
	policy := channelPolicy(&id)
	mock := &aiRemediationChannelMock{destinations: channelDestinations(), policy: &policy}
	stdout, _, runError := runAIRemediationChannelCommand(t, mock, "", "ai", "remediation", "channel")
	if runError != nil {
		t.Fatalf("channel failed: %v", runError)
	}
	if !strings.Contains(stdout, "Approval cards post to ops-slack (channel #platform-alerts).") ||
		!strings.Contains(stdout, channelSlackID) {
		t.Fatalf("output:\n%s", stdout)
	}

	none := channelPolicy(nil)
	mock = &aiRemediationChannelMock{policy: &none}
	stdout, _, runError = runAIRemediationChannelCommand(t, mock, "", "ai", "remediation", "channel")
	if runError != nil {
		t.Fatalf("channel failed: %v", runError)
	}
	if !strings.Contains(stdout, "Approval cards are not posted to Slack") || mock.pagesRead != 0 {
		t.Fatalf("output (pages read %d):\n%s", mock.pagesRead, stdout)
	}

	gone := "4f8d5fd2-a051-4ac2-9e95-6db17c2e5f64"
	stale := channelPolicy(&gone)
	mock = &aiRemediationChannelMock{destinations: channelDestinations(), policy: &stale}
	stdout, _, runError = runAIRemediationChannelCommand(t, mock, "", "ai", "remediation", "channel")
	if runError != nil {
		t.Fatalf("channel failed: %v", runError)
	}
	if !strings.Contains(stdout, gone) || !strings.Contains(stdout, "No alert destination of this organisation has that id") {
		t.Fatalf("output:\n%s", stdout)
	}

	unlisted := &aiRemediationChannelMock{policy: &policy, listError: errors.New("permission denied")}
	stdout, stderr, runError := runAIRemediationChannelCommand(t, unlisted, "",
		"ai", "remediation", "channel", "-o", "json")
	if runError != nil {
		t.Fatalf("a failed name lookup still shows the channel: %v", runError)
	}
	if !strings.Contains(stderr, "shown by id only") {
		t.Fatalf("the lookup failure is a warning on stderr, got %q", stderr)
	}
	var document aiRemediationChannelView
	if unmarshalError := json.Unmarshal([]byte(stdout), &document); unmarshalError != nil {
		t.Fatalf("stdout stays json: %v\n%s", unmarshalError, stdout)
	}
	if document.SlackWebhookID == nil || *document.SlackWebhookID != channelSlackID || document.Destination != nil {
		t.Fatalf("document = %s", stdout)
	}
}

// An exact id does not depend on the destination list: a token that cannot
// list destinations still changes the channel, and the platform checks the id.
func TestAIRemediationChannelSetByIDSendsTheIDWhenTheListFails(t *testing.T) {
	mock := &aiRemediationChannelMock{listError: errors.New("status 403: alerts.read is required")}

	stdout, stderr, runError := runAIRemediationChannelCommand(t, mock, "",
		"ai", "remediation", "channel", "set", channelSlackID)
	if runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	if len(mock.writes) != 1 || mock.writes[0].slackWebhookID == nil || *mock.writes[0].slackWebhookID != channelSlackID {
		t.Fatalf("writes = %+v", mock.writes)
	}
	if !strings.Contains(stderr, "could not be listed") {
		t.Fatalf("stderr lacks the warning:\n%s", stderr)
	}
	if !strings.Contains(stdout, "alert destination "+channelSlackID+" (not in the list this token can read)") {
		t.Fatalf("stdout = %s", stdout)
	}
}

// A name still needs the list, so a list that cannot be read stops it.
func TestAIRemediationChannelSetByNameFailsWhenTheListFails(t *testing.T) {
	mock := &aiRemediationChannelMock{listError: errors.New("status 403: alerts.read is required")}

	_, _, runError := runAIRemediationChannelCommand(t, mock, "",
		"ai", "remediation", "channel", "set", "ops-slack")
	if runError == nil || len(mock.writes) != 0 {
		t.Fatalf("a name with no list is refused before sending: err=%v writes=%+v", runError, mock.writes)
	}
}

// An id the list does not hold is sent as given: the platform answers a 404
// for anything that is not one of the organisation's Slack destinations.
func TestAIRemediationChannelSetByAnUnlistedIDLetsThePlatformDecide(t *testing.T) {
	unlisted := "0b7c4d95-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	mock := &aiRemediationChannelMock{destinations: channelDestinations()}

	_, _, runError := runAIRemediationChannelCommand(t, mock, "",
		"ai", "remediation", "channel", "set", unlisted)
	if runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	if len(mock.writes) != 1 || mock.writes[0].slackWebhookID == nil || *mock.writes[0].slackWebhookID != unlisted {
		t.Fatalf("writes = %+v", mock.writes)
	}
}

// A destination whose type the backend does not report is not refused here:
// the platform's own Slack check decides.
func TestAIRemediationChannelSetSendsADestinationWithNoReportedType(t *testing.T) {
	destinations := append(channelDestinations(), client.AlertDestination{
		ID: "0b7c4d96-5f6a-4b8c-9d0e-1f2a3b4c5d6e", Name: "old-hook", Enabled: true})
	mock := &aiRemediationChannelMock{destinations: destinations}

	_, _, runError := runAIRemediationChannelCommand(t, mock, "",
		"ai", "remediation", "channel", "set", "old-hook")
	if runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	if len(mock.writes) != 1 || *mock.writes[0].slackWebhookID != "0b7c4d96-5f6a-4b8c-9d0e-1f2a3b4c5d6e" {
		t.Fatalf("writes = %+v", mock.writes)
	}
}

// A disabled destination is accepted, because the channel may be set before
// it is enabled, but the user is told no card arrives until then.
func TestAIRemediationChannelSetWarnsAboutADisabledDestination(t *testing.T) {
	destinations := channelDestinations()
	destinations[0].Enabled = false
	mock := &aiRemediationChannelMock{destinations: destinations}

	stdout, stderr, runError := runAIRemediationChannelCommand(t, mock, "",
		"ai", "remediation", "channel", "set", "ops-slack")
	if runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	if len(mock.writes) != 1 {
		t.Fatalf("writes = %+v", mock.writes)
	}
	if !strings.Contains(stderr, "is disabled") || !strings.Contains(stderr, "--enabled") {
		t.Fatalf("stderr lacks the disabled warning:\n%s", stderr)
	}
	if !strings.Contains(stdout, "which is disabled: no card arrives until it is enabled") {
		t.Fatalf("stdout = %s", stdout)
	}
}
