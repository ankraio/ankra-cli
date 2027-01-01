package cmd

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"ankra/internal/client"
)

// A rollout to several stacks asks first; a declined (or unanswerable)
// question writes nothing and exits with the cancellation code (ankra-sgqurr).
func TestStackProfilesRolloutAsksBeforeAMultiStackWrite(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock := newRolloutMock()
	output, executeError := runStackProfilesCommand(t, mock, "n\n", "rollout", "hello-fleet", "--all")
	if !errors.Is(executeError, errCancelled) {
		t.Fatalf("a declined rollout must cancel, got %v\n%s", executeError, output)
	}
	if len(mock.upgraded) != 0 {
		t.Fatalf("a declined rollout wrote: %+v", mock.upgraded)
	}
	if !strings.Contains(output, "to 2 stacks on 2 clusters?") {
		t.Errorf("the question must name the scope:\n%s", output)
	}

	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	if _, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--all"); !errors.Is(executeError, errCancelled) {
		t.Fatalf("with no answer (no terminal) the rollout must cancel, got %v", executeError)
	}
	if len(mock.upgraded) != 0 {
		t.Fatalf("an unanswered rollout wrote: %+v", mock.upgraded)
	}

	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	if _, executeError := runStackProfilesCommand(t, mock, "y\n", "rollout", "hello-fleet", "--all"); executeError != nil {
		t.Fatalf("a confirmed rollout failed: %v", executeError)
	}
	if len(mock.upgraded) != 2 {
		t.Fatalf("a confirmed rollout should write both stacks: %+v", mock.upgraded)
	}
}

// One target is the operator's direct instruction and is not asked about.
func TestStackProfilesRolloutDoesNotAskForOneStack(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock := newRolloutMock()
	if _, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--cluster", "prod-eu"); executeError != nil {
		t.Fatalf("rollout failed: %v", executeError)
	}
	if len(mock.upgraded) != 1 {
		t.Fatalf("upgraded = %+v", mock.upgraded)
	}
}

// The dry run reports what the platform says each stack would lose, marks the
// removals that need a confirmation, and says so when it could not be asked.
func TestStackProfilesRolloutDryRunListsWhatEachStackWouldLose(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock := newRolloutMock()
	mock.previewRemovals = map[string][]client.PlannedMemberRemoval{"0b7c4d0c-1111-1111-1111-111111111111": {
		{Kind: "manifest", Name: "old-config", DeployedByProfile: true},
		{Kind: "addon", Name: "team-exporter"},
	}}
	mock.previewWarnings = []string{"The stack keeps its backup schedule."}
	mock.failCluster = "prod-us"
	const untold = "what the rollout would do to 1 of 2 stacks could not be told"
	output, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--all", "--dry-run")
	if executeError == nil || executeError.Error() != untold {
		t.Fatalf("a dry run that could not be told for one stack: %v", executeError)
	}
	if len(mock.upgraded) != 0 || len(mock.applied) != 0 {
		t.Fatalf("a dry run wrote: upgraded=%+v applied=%+v", mock.upgraded, mock.applied)
	}
	for _, want := range []string{"WOULD REMOVE", "addon/team-exporter (needs --confirm-removal), manifest/old-config ",
		"unknown (previewing the update on prod-us: cluster is offline)", "prod-eu / hello-fleet: The stack keeps its backup schedule."} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}

	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	output, executeError = runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--all", "--dry-run", "-o", "json")
	if executeError == nil || executeError.Error() != untold {
		t.Fatalf("a structured dry run that could not be told for one stack: %v", executeError)
	}
	var report struct {
		Targets []rolloutOutcome `json:"targets"`
	}
	if decodeError := json.NewDecoder(strings.NewReader(output)).Decode(&report); decodeError != nil {
		t.Fatalf("decoding the dry run: %v\n%s", decodeError, output)
	}
	if len(report.Targets) != 2 || strings.Join(report.Targets[0].Removes, ",") != "addon/team-exporter,manifest/old-config" ||
		strings.Join(report.Targets[0].RemovesUnconfirmed, ",") != "addon/team-exporter" ||
		report.Targets[0].Status != "planned" || report.Targets[1].Status != "unknown" ||
		report.Targets[1].RemovesUnknown != "previewing the update on prod-us: cluster is offline" {
		t.Errorf("structured dry run = %+v", report.Targets)
	}
}

// The members of a stack that launched beside another of the same profile
// carry other names than the version's, and the platform pairs them. Comparing
// names would report every one of them as removed (ankra-otrxtu.43.5.12), so
// the dry run never does.
func TestStackProfilesRolloutDryRunDoesNotCompareNames(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock := newRolloutMock()
	mock.extraLiveMembers = map[string][]string{"0b7c4d0c-1111-1111-1111-111111111111": {"addon/podinfo-hello-fleet"}}
	output, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--cluster", "prod-eu", "--dry-run")
	if executeError != nil {
		t.Fatalf("dry run failed: %v", executeError)
	}
	if strings.Contains(output, "podinfo-hello-fleet") || !strings.Contains(output, "nothing") {
		t.Errorf("a member the platform keeps is reported as removed:\n%s", output)
	}
}

// The preview is judged on what the rollout would send: the recorded inputs
// with the given ones over them, and the removals confirmed for the target.
func TestStackProfilesRolloutPreviewsTheRequestItWouldSend(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock := newRolloutMock()
	mock.deployments = `{"current_version": 2, "result": [
	  {"id": "i-1", "target_cluster_id": "0b7c4d0c-1111-1111-1111-111111111111", "cluster_name": "prod-eu", "stack_name": "web-blue", "stack_state": "up", "version": 1, "outdated": true,
	   "parameters": [{"name": "host", "value": "web.prod-eu.example"}, {"name": "replicas", "value": "2"}]}
	]}`
	mock.previewRemovals = map[string][]client.PlannedMemberRemoval{"0b7c4d0c-1111-1111-1111-111111111111": {{Kind: "addon", Name: "team-exporter"}}}
	arguments := []string{"rollout", "hello-fleet", "--cluster", "prod-eu", "--set", "replicas=3", "--confirm-removal", "addon/team-exporter"}
	output, executeError := runStackProfilesCommand(t, mock, "", append(arguments, "--dry-run")...)
	if executeError != nil {
		t.Fatalf("dry run failed: %v", executeError)
	}
	if strings.Contains(output, "(needs --confirm-removal)") {
		t.Errorf("a confirmed removal is marked as unconfirmed:\n%s", output)
	}

	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	if _, executeError = runStackProfilesCommand(t, mock, "", arguments...); executeError != nil {
		t.Fatalf("rollout failed: %v", executeError)
	}
	if len(mock.previewed) != 1 || len(mock.upgraded) != 1 {
		t.Fatalf("one dry run and one write: previewed=%+v upgraded=%+v", mock.previewed, mock.upgraded)
	}
	preview := mock.previewed[0]
	wantParameters := []client.ParameterBinding{{Name: "host", Value: "web.prod-eu.example"}, {Name: "replicas", Value: "3", Explicit: true}}
	if !reflect.DeepEqual(preview.Parameters, wantParameters) || !preview.UpgradeExisting || preview.NewStackName != "web-blue" {
		t.Errorf("previewed %+v, want the recorded inputs with --set over them on web-blue", preview)
	}
	preview.DryRun = false
	if !reflect.DeepEqual(preview, mock.upgraded[0]) {
		t.Errorf("previewed %+v, sent %+v", preview, mock.upgraded[0])
	}
}

// The question before a write to several stacks counts what the platform
// says; a rollout nobody is asked about does not preview.
func TestStackProfilesRolloutAsksWithThePlatformsCount(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock := newRolloutMock()
	mock.previewRemovals = map[string][]client.PlannedMemberRemoval{"0b7c4d0c-1111-1111-1111-111111111111": {{Kind: "manifest", Name: "old-config", DeployedByProfile: true}}}
	mock.failCluster = "prod-us"
	output, executeError := runStackProfilesCommand(t, mock, "n\n", "rollout", "hello-fleet", "--all")
	if !errors.Is(executeError, errCancelled) {
		t.Fatalf("a declined rollout must cancel, got %v", executeError)
	}
	if len(mock.upgraded) != 0 {
		t.Fatalf("a declined rollout wrote: %+v", mock.upgraded)
	}
	for _, want := range []string{"1 of them would lose members", "What 1 would lose could not be read"} {
		if !strings.Contains(output, want) {
			t.Errorf("question lacks %q:\n%s", want, output)
		}
	}

	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock.previewed, mock.failCluster = nil, ""
	if _, executeError = runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--all", "--yes"); executeError != nil {
		t.Fatalf("rollout failed: %v", executeError)
	}
	if len(mock.previewed) != 0 {
		t.Errorf("a rollout with --yes previewed: %+v", mock.previewed)
	}
}

// An answer without the preview's mark is a write. The command says so and
// asks about no other stack.
func TestStackProfilesRolloutStopsWhenAPreviewWasTakenForTheUpdate(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock := newRolloutMock()
	mock.previewsAreWrites = true
	_, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--all", "--dry-run")
	if executeError == nil || !strings.Contains(executeError.Error(), "treated the request for stack 'hello-fleet' on prod-eu as the update itself") {
		t.Fatalf("error = %v", executeError)
	}
	if !strings.Contains(executeError.Error(), "it answered with stack 'hello-fleet'.") {
		t.Errorf("the error does not name what the platform made of the request: %v", executeError)
	}
	if len(mock.previewed) != 1 {
		t.Errorf("another stack was asked about: %+v", mock.previewed)
	}
	draft := describeUnmarkedPreview(&client.InstantiateStackProfileResult{StackName: "hello-fleet-copy", DraftID: "draft-9"})
	if draft != "draft 'hello-fleet-copy' (draft-9)" {
		t.Errorf("a draft reads %q", draft)
	}
}

// --via-apply matches members by name, so its dry run compares the names, and
// says so when it could not read them rather than reporting nothing.
func TestStackProfilesRolloutViaApplyDryRunComparesNames(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock := newRolloutMock()
	mock.extraLiveMembers = map[string][]string{"0b7c4d0c-1111-1111-1111-111111111111": {"addon/team-exporter", "manifest/team-config"}}
	mock.unlistableCluster = "22222222-2222-2222-2222-222222222222"
	output, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--all", "--via-apply", "--dry-run",
		"--confirm-removal", "prod-eu:manifest/team-config")
	if executeError == nil || !strings.Contains(executeError.Error(), "1 of 2 stacks could not be told") {
		t.Fatalf("a dry run that could not read one stack: %v", executeError)
	}
	if len(mock.previewed) != 0 || len(mock.upgraded) != 0 || len(mock.applied) != 0 {
		t.Fatalf("the via-apply dry run asked or wrote: previewed=%+v upgraded=%+v applied=%+v", mock.previewed, mock.upgraded, mock.applied)
	}
	for _, want := range []string{"addon/team-exporter (needs --confirm-removal), manifest/team-config ", "unknown (listing the stacks of prod-us"} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
}

// The platform's refusal of a removal it cannot attribute to the profile is
// reported with the flag that would confirm it, and stops the loop; the
// confirmation is sent on the next attempt.
func TestStackProfilesRolloutInPlaceReportsAndConfirmsARefusedRemoval(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock := newRolloutMock()
	mock.removalRefusedCluster = "prod-eu"
	output, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--all", "--yes")
	if executeError == nil {
		t.Fatal("a refused removal must fail the rollout")
	}
	if !strings.Contains(output, "refused") || !strings.Contains(output, "--confirm-removal prod-eu:addon/team-exporter") {
		t.Errorf("output = %s", output)
	}
	if len(mock.upgraded) != 1 {
		t.Fatalf("the loop must stop at the refusal: %+v", mock.upgraded)
	}

	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock.upgraded = nil
	if _, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--cluster", "prod-eu",
		"--confirm-removal", "addon/team-exporter"); executeError != nil {
		t.Fatalf("a confirmed removal failed: %v", executeError)
	}
	if len(mock.upgraded) != 1 || strings.Join(mock.upgraded[0].ConfirmedMemberRemovals, ",") != "addon/team-exporter" {
		t.Fatalf("the confirmation was not sent: %+v", mock.upgraded)
	}
}

// --via-apply cannot tell whose a member is, so it applies nothing that would
// remove a member nobody named, nor anything whose members it cannot read.
func TestStackProfilesRolloutViaApplyRefusesUnconfirmedRemovals(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock := newRolloutMock()
	mock.extraLiveMembers = map[string][]string{"0b7c4d0c-1111-1111-1111-111111111111": {"manifest/team-config"}}
	output, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--cluster", "prod-eu", "--via-apply")
	if executeError == nil {
		t.Fatal("an unconfirmed removal must fail the via-apply rollout")
	}
	if len(mock.applied) != 0 {
		t.Fatalf("nothing may be applied over an unconfirmed removal: %+v", mock.applied)
	}
	if !strings.Contains(output, "--confirm-removal prod-eu:manifest/team-config") {
		t.Errorf("output = %s", output)
	}

	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	if _, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--cluster", "prod-eu", "--via-apply",
		"--confirm-removal", "manifest/team-config"); executeError != nil {
		t.Fatalf("a confirmed via-apply rollout failed: %v", executeError)
	}
	if len(mock.applied) != 1 {
		t.Fatalf("the confirmed rollout should apply: %+v", mock.applied)
	}

	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock.applied = nil
	mock.unlistableCluster = "0b7c4d0c-1111-1111-1111-111111111111"
	if _, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--cluster", "prod-eu", "--via-apply"); executeError == nil {
		t.Fatal("unreadable members must fail the via-apply rollout")
	}
	if len(mock.applied) != 0 {
		t.Fatalf("nothing may be applied when the members cannot be read: %+v", mock.applied)
	}
}

func TestStackProfilesRolloutRefusesAMalformedRemovalConfirmation(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock := newRolloutMock()
	_, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--cluster", "prod-eu", "--confirm-removal", "team-exporter")
	if executeError == nil || !strings.Contains(executeError.Error(), "kind/name") {
		t.Fatalf("expected a usage error, got %v", executeError)
	}
	if len(mock.upgraded) != 0 {
		t.Fatalf("nothing should be sent: %+v", mock.upgraded)
	}
}

// A confirmation is for one stack: in a multi-stack rollout it must name the
// cluster, and it reaches only that cluster's request.
func TestStackProfilesRolloutScopesRemovalConfirmationsToTheirCluster(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	mock := newRolloutMock()
	_, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--all", "--yes",
		"--confirm-removal", "addon/team-exporter")
	if executeError == nil || !strings.Contains(executeError.Error(), "name the cluster the removal is for") {
		t.Fatalf("an unscoped confirmation in a multi-stack rollout must be a usage error, got %v", executeError)
	}
	if len(mock.upgraded) != 0 {
		t.Fatalf("nothing should be sent: %+v", mock.upgraded)
	}

	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	if _, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--all", "--yes",
		"--confirm-removal", "staging:addon/team-exporter"); executeError == nil || !strings.Contains(executeError.Error(), "not one of this rollout's targets") {
		t.Fatalf("a confirmation for a cluster outside the rollout must be refused, got %v", executeError)
	}

	resetStackProfileCommandFlags(t, stackProfilesRolloutCmd)
	if _, executeError := runStackProfilesCommand(t, mock, "", "rollout", "hello-fleet", "--all", "--yes",
		"--confirm-removal", "prod-eu:addon/team-exporter"); executeError != nil {
		t.Fatalf("rollout failed: %v", executeError)
	}
	if len(mock.upgraded) != 2 {
		t.Fatalf("upgraded = %+v", mock.upgraded)
	}
	for index, clusterID := range mock.upgradeClusters {
		confirmed := strings.Join(mock.upgraded[index].ConfirmedMemberRemovals, ",")
		if clusterID == "0b7c4d0c-1111-1111-1111-111111111111" && confirmed != "addon/team-exporter" {
			t.Errorf("prod-eu's request carries %q, want its confirmation", confirmed)
		}
		if clusterID == "22222222-2222-2222-2222-222222222222" && confirmed != "" {
			t.Errorf("prod-us's request carries %q, want none", confirmed)
		}
	}
}
