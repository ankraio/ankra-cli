package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestPagesRulesShowsTheDefaultsUntilAChangeIsSaved(t *testing.T) {
	fake := sharingFake(t)
	stdout, _, runError := runPages(t, fake, "", "rules")
	if runError != nil {
		t.Fatal(runError)
	}
	for _, line := range []string{
		"Pages rules: the defaults. No site is held to them until an owner or admin saves the first change.",
		"public_by",
		"Anyone who can publish",
		"guest_longest_days",
		"90 days",
		"Everyone in the organisation",
		"Nothing breaks the rules.",
	} {
		if !strings.Contains(stdout, line) {
			t.Errorf("stdout lacks %q:\n%s", line, stdout)
		}
	}
}

func TestPagesRulesSetDryRunListsWhatATighteningBreaksAndSavesNothing(t *testing.T) {
	fake := sharingFake(t)
	fake.SetAccess("docs", client.PagesAccessPublic, false, "")

	stdout, _, runError := runPages(t, fake, "", "rules", "set", "public-by", "Nobody", "--dry-run")
	if runError != nil {
		t.Fatalf("dry run: %v", runError)
	}
	for _, line := range []string{
		"Dry run, nothing was changed. Changed public_by: from Anyone who can publish to Nobody.",
		"With this change, these would break the rules:",
		"site docs (public): the rules let nobody open a site to anyone; close it with 'ankra pages access docs organisation'",
	} {
		if !strings.Contains(stdout, line) {
			t.Errorf("stdout lacks %q:\n%s", line, stdout)
		}
	}
	if rules, version := fake.Rules(); version != 0 || rules.PublicBy != "publishers" {
		t.Errorf("a dry run saved: version %d, %+v", version, rules)
	}
	bodies := fake.RuleBodies()
	if len(bodies) != 1 || bodies[0]["dry_run"] != true || bodies[0]["value"] != "nobody" ||
		bodies[0]["expected_version"] != float64(0) {
		t.Errorf("bodies = %v", bodies)
	}
}

func TestPagesRulesSetAsksThenChangesAtTheVersionItRead(t *testing.T) {
	fake := sharingFake(t)

	_, _, declined := runPages(t, fake, "", "rules", "set", "guest_longest_days", "30")
	if declined == nil || exitCodeFor(declined) != exitUsage || !strings.Contains(declined.Error(), "re-run with --yes") {
		t.Fatalf("no terminal and no --yes: %v (exit %d)", declined, exitCodeFor(declined))
	}
	if _, version := fake.Rules(); version != 0 {
		t.Fatal("an unconfirmed change was saved")
	}

	stdout, _, runError := runPages(t, fake, "", "rules", "set", "guest_longest_days", "30", "--yes")
	if runError != nil {
		t.Fatalf("set: %v", runError)
	}
	rules, version := fake.Rules()
	if version != 1 || rules.GuestLongestDays != 30 {
		t.Fatalf("rules = %+v, version %d", rules, version)
	}
	for _, line := range []string{
		"Changed guest_longest_days: from 90 days to 30 days (version 1).",
		"Undo it with: ankra pages rules undo ",
	} {
		if !strings.Contains(stdout, line) {
			t.Errorf("stdout lacks %q:\n%s", line, stdout)
		}
	}
}

func TestPagesRulesSetSendsListsAndClearsThem(t *testing.T) {
	fake := sharingFake(t)
	if _, _, runError := runPages(t, fake, "", "rules", "set", "networks", "203.0.113.0/24, 198.51.100.0/24", "--yes"); runError != nil {
		t.Fatal(runError)
	}
	if rules, _ := fake.Rules(); len(rules.Networks) != 2 || rules.Networks[1] != "198.51.100.0/24" {
		t.Fatalf("networks = %v", rules.Networks)
	}
	if _, _, runError := runPages(t, fake, "", "rules", "set", "networks", "", "--yes"); runError != nil {
		t.Fatal(runError)
	}
	if rules, _ := fake.Rules(); len(rules.Networks) != 0 {
		t.Fatalf("networks = %v", rules.Networks)
	}
	bodies := fake.RuleBodies()
	if encoded, _ := json.Marshal(bodies[len(bodies)-1]["value"]); string(encoded) != "[]" {
		t.Errorf("clearing sent %s", encoded)
	}
}

func TestPagesRulesSetToTheValueItHasChangesNothing(t *testing.T) {
	fake := sharingFake(t)
	stdout, _, runError := runPages(t, fake, "", "rules", "set", "public_by", "publishers", "--yes")
	if runError != nil {
		t.Fatal(runError)
	}
	if !strings.Contains(stdout, "The rule public_by is Anyone who can publish already; nothing was changed.") {
		t.Errorf("stdout = %s", stdout)
	}
	for _, body := range fake.RuleBodies() {
		if body["dry_run"] != true {
			t.Errorf("a change to the same value was sent for real: %v", body)
		}
	}
	jsonOut, _, jsonError := runPages(t, fake, "", "rules", "set", "public_by", "publishers", "--yes", "-o", "json")
	var answer map[string]any
	if jsonError != nil || json.Unmarshal([]byte(jsonOut), &answer) != nil || answer["dry_run"] != false {
		t.Errorf("a no-op change without --dry-run must not print a dry run: %v\n%s", jsonError, jsonOut)
	}
}

func TestPagesRulesSetRefusesAnUnknownRuleOrValueBeforeSending(t *testing.T) {
	for _, args := range [][]string{
		{"rules", "set", "who_may_dance", "admins"},
		{"rules", "set", "public_by", "everyone"},
		{"rules", "set", "guest_longest_days", "a month"},
		{"rules", "set", "default_audience", "public"},
	} {
		fake := sharingFake(t)
		_, _, runError := runPages(t, fake, "", args...)
		if runError == nil || exitCodeFor(runError) != exitUsage {
			t.Errorf("%v: %v (exit %d)", args, runError, exitCodeFor(runError))
		}
		if len(fake.Requests()) != 0 {
			t.Errorf("%v sent %v", args, fake.Requests())
		}
	}
}

func TestPagesRulesSetAValueThePlatformRefusesIsAUsageError(t *testing.T) {
	fake := sharingFake(t)
	_, _, runError := runPages(t, fake, "", "rules", "set", "guest_longest_days", "45", "--yes")
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "must be 30 or 90") {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestPagesRulesUndoPutsBackTheLatestChangeOfARule(t *testing.T) {
	fake := sharingFake(t)
	if _, _, runError := runPages(t, fake, "", "rules", "set", "public_by", "admins", "--yes"); runError != nil {
		t.Fatal(runError)
	}
	if _, _, runError := runPages(t, fake, "", "rules", "set", "guest_longest_days", "30", "--yes"); runError != nil {
		t.Fatal(runError)
	}
	stdout, _, _ := runPages(t, fake, "", "rules", "-o", "json")
	var answer client.PagesRulesAnswer
	if decodeError := json.Unmarshal([]byte(stdout), &answer); decodeError != nil {
		t.Fatal(decodeError)
	}
	var publicByChange client.PagesRuleChange
	for _, change := range answer.Changes {
		if change.Key == client.PagesRulePublicBy {
			publicByChange = change
		}
	}

	stdout, _, runError := runPages(t, fake, "", "rules", "undo", publicByChange.ID, "--yes")
	if runError != nil {
		t.Fatalf("undo: %v", runError)
	}
	rules, version := fake.Rules()
	if rules.PublicBy != "publishers" || rules.GuestLongestDays != 30 || version != 3 {
		t.Fatalf("rules = %+v, version %d", rules, version)
	}
	if !strings.Contains(stdout, "Changed public_by: from Owners and admins to Anyone who can publish (version 3).") {
		t.Errorf("stdout = %s", stdout)
	}
	bodies := fake.RuleBodies()
	last := bodies[len(bodies)-1]
	if last["undoes"] != publicByChange.ID || last["value"] != "publishers" || last["expected_version"] != float64(2) ||
		last["dry_run"] != nil {
		t.Errorf("the Undo sent %v; it names the change, its from and the current version", last)
	}

	_, _, again := runPages(t, fake, "", "rules", "undo", publicByChange.ID, "--yes")
	if again == nil || exitCodeFor(again) != exitUsage || !strings.Contains(again.Error(), "undone already") {
		t.Errorf("undoing twice: %v (exit %d)", again, exitCodeFor(again))
	}
}

func TestPagesRulesUndoRefusesAChangeALaterOneReplaced(t *testing.T) {
	fake := sharingFake(t)
	for _, value := range []string{"admins", "nobody"} {
		if _, _, runError := runPages(t, fake, "", "rules", "set", "public_by", value, "--yes"); runError != nil {
			t.Fatal(runError)
		}
	}
	stdout, _, _ := runPages(t, fake, "", "rules", "-o", "json")
	var answer client.PagesRulesAnswer
	_ = json.Unmarshal([]byte(stdout), &answer)
	first := answer.Changes[len(answer.Changes)-1]
	if first.Version != 1 {
		t.Fatalf("changes = %+v", answer.Changes)
	}
	requestsBefore := len(fake.RuleBodies())
	_, _, runError := runPages(t, fake, "", "rules", "undo", first.ID, "--yes")
	if runError == nil || exitCodeFor(runError) != exitUsage ||
		!strings.Contains(runError.Error(), "only the latest change of a rule can be undone") {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
	if len(fake.RuleBodies()) != requestsBefore {
		t.Error("a refused Undo was sent")
	}

	_, _, unknown := runPages(t, fake, "", "rules", "undo", "ffffffff", "--yes")
	if unknown == nil || exitCodeFor(unknown) != exitNotFound {
		t.Errorf("an unknown change: %v (exit %d)", unknown, exitCodeFor(unknown))
	}
}

func TestPagesRulesSetIsMadeAgainstTheVersionItRead(t *testing.T) {
	fake := sharingFake(t)
	fake.ChangeRuleBehindTheCLI(client.PagesRuleGuestsBy, "admins")
	if _, _, runError := runPages(t, fake, "", "rules", "set", "public_by", "admins", "--yes"); runError != nil {
		t.Fatalf("set: %v", runError)
	}
	for _, body := range fake.RuleBodies() {
		if body["expected_version"] != float64(1) {
			t.Errorf("a request was not made against the version read: %v", body)
		}
	}
}

func TestPagesErrorMapsTheRulesCodes(t *testing.T) {
	for _, testCase := range []struct {
		code     string
		exitCode int
		message  string
	}{
		{client.PagesCodeRulesStale, exitError, "changed while this ran, and nothing was changed"},
		{client.PagesCodeRulesOrganisationOnly, exitForbidden, "held to one project"},
		{client.PagesCodeRuleInvalid, exitUsage, "refused"},
		{client.PagesCodeSharingUnavailable, exitError, "not available for your organisation yet"},
		{client.PagesCodeGrantNotFound, exitNotFound, "not shared with that grant"},
	} {
		mapped := pagesError("act", "docs", &client.PagesError{Code: testCase.code, Message: "refused"})
		if exitCodeFor(mapped) != testCase.exitCode || !strings.Contains(mapped.Error(), testCase.message) {
			t.Errorf("%s: %v (exit %d), want exit %d with %q", testCase.code, mapped, exitCodeFor(mapped),
				testCase.exitCode, testCase.message)
		}
	}
}
