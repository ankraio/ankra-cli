package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

type clusterUpdateCall struct {
	clusterID   string
	environment string
	criticality string
	reason      string
}

type clusterUpdateMock struct {
	cluster          client.ClusterListItem
	calls            []clusterUpdateCall
	updateError      error
	descriptions     []string
	descriptionError error
}

func (mock *clusterUpdateMock) GetClusterByID(clusterID string) (client.ClusterListItem, error) {
	if mock.cluster.ID == clusterID {
		return mock.cluster, nil
	}
	return client.ClusterListItem{}, errors.New("not found")
}

func (mock *clusterUpdateMock) GetCluster(name string) (client.ClusterListItem, error) {
	if mock.cluster.Name == name || mock.cluster.ID == name {
		return mock.cluster, nil
	}
	return client.ClusterListItem{}, errors.New("not found")
}

// SetClusterEnvironment answers the way the platform does: the criticality
// comes back only when the request carried one.
func (mock *clusterUpdateMock) SetClusterEnvironment(_ context.Context, clusterID string, environment string,
	criticality string, reason string) (*client.ClusterEnvironmentResult, error) {
	mock.calls = append(mock.calls, clusterUpdateCall{clusterID: clusterID, environment: environment,
		criticality: criticality, reason: reason})
	if mock.updateError != nil {
		return nil, mock.updateError
	}
	result := &client.ClusterEnvironmentResult{Environment: environment}
	if criticality != "" {
		result.Criticality = &criticality
	}
	return result, nil
}

// SetClusterDescription answers the way the platform does: the description
// comes back trimmed.
func (mock *clusterUpdateMock) SetClusterDescription(_ context.Context, clusterID string,
	description string) (*client.ClusterDescriptionResult, error) {
	mock.descriptions = append(mock.descriptions, description)
	if mock.descriptionError != nil {
		return nil, mock.descriptionError
	}
	return &client.ClusterDescriptionResult{ClusterID: clusterID, Description: strings.TrimSpace(description), Changed: true}, nil
}

func newClusterUpdateMock() *clusterUpdateMock {
	return &clusterUpdateMock{cluster: client.ClusterListItem{
		ID: "0b7c4d10-5f6a-4b8c-9d0e-1f2a3b4c5d6e", Name: "so-infrastructure"}}
}

func runClusterUpdateCommand(t *testing.T, mock any, arguments ...string) (string, error) {
	t.Helper()
	return runConfirmCommand(t, mock, "", []*cobra.Command{clusterUpdateCmd}, append([]string{"cluster", "update"}, arguments...)...)
}

// The ticket's own command: an imported cluster moved from production to
// development by name, graded as development like the same move in the portal.
func TestClusterUpdateMovesTheClusterToAPresetEnvironment(t *testing.T) {
	mock := newClusterUpdateMock()

	output, runError := runClusterUpdateCommand(t, mock, "so-infrastructure", "--environment", "development")
	if runError != nil {
		t.Fatalf("expected success, got %v", runError)
	}
	want := clusterUpdateCall{clusterID: mock.cluster.ID, environment: "development", criticality: "development"}
	if len(mock.calls) != 1 || mock.calls[0] != want {
		t.Fatalf("calls = %+v, want one %+v", mock.calls, want)
	}
	for _, line := range []string{
		"Cluster 'so-infrastructure' environment set to 'development'.",
		"Reporting level: development.",
	} {
		if !strings.Contains(output, line) {
			t.Errorf("output missing %q:\n%s", line, output)
		}
	}
}

// The cluster may be named by id, which is how the ticket identified it.
func TestClusterUpdateAcceptsAClusterID(t *testing.T) {
	mock := newClusterUpdateMock()

	if _, runError := runClusterUpdateCommand(t, mock, mock.cluster.ID, "--environment", "staging"); runError != nil {
		t.Fatalf("expected success, got %v", runError)
	}
	if len(mock.calls) != 1 || mock.calls[0].clusterID != mock.cluster.ID {
		t.Fatalf("expected one write to the cluster by id, got %+v", mock.calls)
	}
}

func TestResolveClusterUpdateInput(t *testing.T) {
	for name, testCase := range map[string]struct {
		environment, criticality         string
		wantEnvironment, wantCriticality string
	}{
		"preset brings its own level":           {"production", "", "production", "production"},
		"testing is graded as development":      {"testing", "", "testing", "development"},
		"local is graded as disposable":         {"local", "", "local", "disposable"},
		"preset is sent as the preset":          {"  Development ", "", "development", "development"},
		"criticality overrides the pairing":     {"production", "Staging", "production", "staging"},
		"own name leaves the level alone":       {"eu-qa", "", "eu-qa", ""},
		"own name is sent as typed":             {" EU QA ", "", "EU QA", ""},
		"own name with an explicit criticality": {"eu-qa", "disposable", "eu-qa", "disposable"},
	} {
		environment, criticality, inputError := resolveClusterUpdateInput(testCase.environment, testCase.criticality)
		if inputError != nil {
			t.Errorf("%s: unexpected error %v", name, inputError)
			continue
		}
		if environment != testCase.wantEnvironment || criticality != testCase.wantCriticality {
			t.Errorf("%s: got (%q, %q), want (%q, %q)", name, environment, criticality,
				testCase.wantEnvironment, testCase.wantCriticality)
		}
	}
}

// A custom environment without --criticality sends none, and the output says
// the level was left as it was rather than inventing one.
func TestClusterUpdateCustomEnvironmentLeavesTheLevelAlone(t *testing.T) {
	mock := newClusterUpdateMock()

	output, runError := runClusterUpdateCommand(t, mock, "so-infrastructure", "--environment", "eu-qa")
	if runError != nil {
		t.Fatalf("expected success, got %v", runError)
	}
	if len(mock.calls) != 1 || mock.calls[0].criticality != "" {
		t.Fatalf("a custom environment sent a criticality: %+v", mock.calls)
	}
	if !strings.Contains(output, "Reporting level unchanged; set one with --criticality.") {
		t.Errorf("output does not say the level is unchanged:\n%s", output)
	}
}

// Bad input is a usage error (exit 2) and nothing is written. Each case is a
// subtest so the flags one case sets are reset before the next runs.
func TestClusterUpdateRefusesBadInputBeforeWriting(t *testing.T) {
	for name, arguments := range map[string][]string{
		"no environment":       {"so-infrastructure"},
		"blank environment":    {"so-infrastructure", "--environment", "   "},
		"environment too long": {"so-infrastructure", "--environment", strings.Repeat("e", clusterEnvironmentNameLimit+1)},
		// 26 letters but 52 bytes: the platform counts bytes, so it would refuse this.
		"non-ASCII environment over the byte limit": {"so-infrastructure", "--environment", strings.Repeat("é", 26)},
		"unknown criticality":                       {"so-infrastructure", "--environment", "development", "--criticality", "loud"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := newClusterUpdateMock()
			_, runError := runClusterUpdateCommand(t, mock, arguments...)
			if runError == nil || exitCodeFor(runError) != exitUsage {
				t.Errorf("expected a usage error, got %v", runError)
			}
			if len(mock.calls) != 0 {
				t.Errorf("wrote despite the usage error: %+v", mock.calls)
			}
		})
	}
}

// A platform refusal reaches the user with the cluster named, and nothing
// prints as if it had worked.
func TestClusterUpdateRefusalReachesTheUser(t *testing.T) {
	mock := newClusterUpdateMock()
	mock.updateError = errors.New("Cluster not found")

	output, runError := runClusterUpdateCommand(t, mock, "so-infrastructure", "--environment", "development")
	if runError == nil || !strings.Contains(runError.Error(), `updating cluster "so-infrastructure": Cluster not found`) {
		t.Fatalf("expected the refusal, got %v", runError)
	}
	if strings.Contains(output, "environment set to") {
		t.Fatalf("a refused update printed success:\n%s", output)
	}
}

func TestClusterUpdateStructuredOutputStaysParseable(t *testing.T) {
	mock := newClusterUpdateMock()

	output, runError := runClusterUpdateCommand(t, mock, "so-infrastructure", "--environment", "development", "-o", "json")
	if runError != nil {
		t.Fatalf("expected success, got %v", runError)
	}
	var decoded clusterUpdateOutput
	if decodeError := json.Unmarshal([]byte(strings.TrimSpace(output)), &decoded); decodeError != nil {
		t.Fatalf("structured output is not JSON: %v\n%s", decodeError, output)
	}
	if decoded.ClusterID != mock.cluster.ID || decoded.Environment != "development" ||
		decoded.Criticality == nil || *decoded.Criticality != "development" {
		t.Fatalf("unexpected structured output %+v", decoded)
	}
}

func writeImportClusterWithEnvironment(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "so-infrastructure.yaml")
	if writeError := os.WriteFile(path, []byte(contents), 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	return path
}

// --description sets the description alone, without touching the
// environment, and --description "" clears it (ankra-ujbj6s.8).
func TestClusterUpdateSetsTheDescription(t *testing.T) {
	t.Run("alone", func(t *testing.T) {
		mock := newClusterUpdateMock()
		output, runError := runClusterUpdateCommand(t, mock, "so-infrastructure", "--description", "  Shared CI runners  ")
		if runError != nil {
			t.Fatalf("expected success, got %v", runError)
		}
		if len(mock.calls) != 0 {
			t.Fatalf("a description-only update wrote the environment: %+v", mock.calls)
		}
		if len(mock.descriptions) != 1 || mock.descriptions[0] != "Shared CI runners" {
			t.Fatalf("description sent = %q, want the trimmed text", mock.descriptions)
		}
		if !strings.Contains(output, "Cluster 'so-infrastructure' description set to 'Shared CI runners'.") ||
			strings.Contains(output, "environment set to") {
			t.Errorf("unexpected output:\n%s", output)
		}
	})
	t.Run("at the limit once trimmed", func(t *testing.T) {
		mock := newClusterUpdateMock()
		atLimit := strings.Repeat("d", clusterDescriptionLimit)
		if _, runError := runClusterUpdateCommand(t, mock, "so-infrastructure", "--description", "  "+atLimit+"\n"); runError != nil {
			t.Fatalf("surrounding whitespace is not counted, got %v", runError)
		}
		if len(mock.descriptions) != 1 || mock.descriptions[0] != atLimit {
			t.Fatalf("description sent = %d values, want the %d-character text", len(mock.descriptions), clusterDescriptionLimit)
		}
	})
	t.Run("cleared", func(t *testing.T) {
		mock := newClusterUpdateMock()
		output, runError := runClusterUpdateCommand(t, mock, "so-infrastructure", "--description", "")
		if runError != nil {
			t.Fatalf("expected success, got %v", runError)
		}
		if len(mock.descriptions) != 1 || mock.descriptions[0] != "" {
			t.Fatalf("description sent = %q, want an empty one", mock.descriptions)
		}
		if !strings.Contains(output, "description cleared.") {
			t.Errorf("unexpected output:\n%s", output)
		}
	})
	t.Run("with the environment, as json", func(t *testing.T) {
		mock := newClusterUpdateMock()
		output, runError := runClusterUpdateCommand(t, mock, "so-infrastructure", "--environment", "staging",
			"--description", "EU staging", "-o", "json")
		if runError != nil {
			t.Fatalf("expected success, got %v", runError)
		}
		var decoded clusterUpdateOutput
		if decodeError := json.Unmarshal([]byte(strings.TrimSpace(output)), &decoded); decodeError != nil {
			t.Fatalf("structured output is not JSON: %v\n%s", decodeError, output)
		}
		if decoded.Environment != "staging" || decoded.Description == nil || *decoded.Description != "EU staging" {
			t.Fatalf("unexpected structured output %+v", decoded)
		}
	})
	t.Run("a failed description after the environment says what was written", func(t *testing.T) {
		mock := newClusterUpdateMock()
		mock.descriptionError = errors.New("Cluster not found")
		_, runError := runClusterUpdateCommand(t, mock, "so-infrastructure", "--environment", "staging",
			"--description", "EU staging")
		if runError == nil || !strings.Contains(runError.Error(), `the environment was set to "staging", but setting the description failed`) {
			t.Fatalf("expected the partial failure named, got %v", runError)
		}
	})
}

// A description over the platform's limit, and --criticality without
// --environment, are usage errors and nothing is written.
func TestClusterUpdateRefusesABadDescriptionBeforeWriting(t *testing.T) {
	for name, arguments := range map[string][]string{
		"description too long":         {"so-infrastructure", "--description", strings.Repeat("d", clusterDescriptionLimit+1)},
		"criticality with description": {"so-infrastructure", "--description", "x", "--criticality", "staging"},
		"criticality alone":            {"so-infrastructure", "--criticality", "staging"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := newClusterUpdateMock()
			_, runError := runClusterUpdateCommand(t, mock, arguments...)
			if runError == nil || exitCodeFor(runError) != exitUsage {
				t.Fatalf("expected a usage error, got %v", runError)
			}
			if name == "description too long" && !strings.Contains(runError.Error(), "1001 characters without its surrounding whitespace") {
				t.Errorf("the refusal should say how long the trimmed text is: %v", runError)
			}
			if len(mock.calls) != 0 || len(mock.descriptions) != 0 {
				t.Errorf("wrote despite the usage error: %+v %q", mock.calls, mock.descriptions)
			}
		})
	}
}

// reasonRequiredError is the platform's 422 for an environment change that
// would let Ankra upgrade the cluster's add-ons on its own and names no
// reason (cluster#7883).
func reasonRequiredError() error {
	refusal := client.NewUnexpectedResponseError(http.StatusUnprocessableEntity,
		"Say in one line why: after this change, Ankra upgrades this cluster's add-ons on its own "+
			"(ankra_runs_it), and the reason is kept in the audit log. Nothing was changed.")
	refusal.ErrorCode = client.AddonAutofixReasonRequiredErrorCode
	return refusal
}

// --reason reaches the platform trimmed, and is not sent unless it is given.
func TestClusterUpdateSendsTheReasonWhenGiven(t *testing.T) {
	for name, testCase := range map[string]struct {
		arguments []string
		want      string
	}{
		"given":     {[]string{"--reason", "  Moved to the staging pool. "}, "Moved to the staging pool."},
		"not given": {nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			mock := newClusterUpdateMock()
			arguments := append([]string{"so-infrastructure", "--environment", "staging"}, testCase.arguments...)
			if _, runError := runClusterUpdateCommand(t, mock, arguments...); runError != nil {
				t.Fatalf("expected success, got %v", runError)
			}
			if len(mock.calls) != 1 || mock.calls[0].reason != testCase.want {
				t.Fatalf("calls = %+v, want reason %q", mock.calls, testCase.want)
			}
		})
	}
}

// A refusal for want of a reason names the flag that gives one, says once that
// nothing was changed, and is a usage error, so a script does not send it
// again as it is; any other refusal is none of these.
func TestClusterUpdateNamesTheReasonFlagWhenThePlatformNeedsOne(t *testing.T) {
	mock := newClusterUpdateMock()
	mock.updateError = reasonRequiredError()
	_, runError := runClusterUpdateCommand(t, mock, "so-infrastructure", "--environment", "staging")
	if runError == nil || !strings.Contains(runError.Error(), `--reason "<one line>"`) {
		t.Fatalf("expected the refusal to name --reason, got %v", runError)
	}
	if said := strings.Count(strings.ToLower(runError.Error()), "nothing was changed"); said != 1 {
		t.Errorf("said %d times that nothing was changed, want once: %v", said, runError)
	}
	if code := exitCodeFor(runError); code != exitUsage {
		t.Errorf("exit code = %d, want %d (usage)", code, exitUsage)
	}
	var refusal *client.UnexpectedResponseError
	if !errors.As(runError, &refusal) || refusal.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("the platform's refusal is not kept: %v", runError)
	}
	mock.updateError = errors.New("Cluster not found")
	_, runError = runClusterUpdateCommand(t, mock, "so-infrastructure", "--environment", "staging")
	if runError == nil || strings.Contains(runError.Error(), "--reason") || exitCodeFor(runError) != exitError {
		t.Fatalf("expected the plain refusal, got %v", runError)
	}
}

// A reason the platform would refuse, and one with no environment change to
// explain, are usage errors and nothing is written.
func TestClusterUpdateRefusesABadReasonBeforeWriting(t *testing.T) {
	arguments := map[string][]string{
		"empty":            {"so-infrastructure", "--environment", "staging", "--reason", "  "},
		"too long":         {"so-infrastructure", "--environment", "staging", "--reason", strings.Repeat("r", clusterEnvironmentReasonLimit+1)},
		"alone":            {"so-infrastructure", "--reason", "Because."},
		"with description": {"so-infrastructure", "--description", "x", "--reason", "Because."},
	}
	for _, lineBreak := range clusterEnvironmentReasonBreaks {
		arguments[fmt.Sprintf("line break %U", lineBreak)] = []string{"so-infrastructure", "--environment", "staging",
			"--reason", "one" + string(lineBreak) + "two"}
	}
	for name, argument := range arguments {
		t.Run(name, func(t *testing.T) {
			mock := newClusterUpdateMock()
			_, runError := runClusterUpdateCommand(t, mock, argument...)
			if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--reason") {
				t.Fatalf("expected a usage error naming --reason, got %v", runError)
			}
			if len(mock.calls) != 0 || len(mock.descriptions) != 0 {
				t.Errorf("wrote despite the usage error: %+v %q", mock.calls, mock.descriptions)
			}
		})
	}
}
