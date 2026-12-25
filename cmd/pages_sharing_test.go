package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"ankra/internal/client"
	"ankra/internal/pages/pagestest"

	"github.com/spf13/cobra"
)

const (
	pagesTestMemberID  = "user-grace"
	pagesTestProjectID = "6f1d7c3a-1b2c-4d5e-8f90-123456789abc"
)

func sharingFake(t *testing.T) *pagestest.Server {
	t.Helper()
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.EnableSharing()
	fake.AddMember(pagesTestMemberID, "Grace Hopper", "grace@example.com")
	fake.AddBuiltinRole("admin", "Admin")
	fake.AddBuiltinRole("viewer", "Viewer")
	fake.AddProject(pagesTestProjectID, "Marketing")
	return fake
}

func TestPagesShareResolvesMembersRolesAndProjectsIntoOneShare(t *testing.T) {
	fake := sharingFake(t)
	fake.SetAccess("docs", client.PagesAccessNamed, false, "")

	stdout, stderr, runError := runPages(t, fake, "", "share", "docs", "GRACE@example.com", "role:admin",
		"project:marketing")
	if runError != nil {
		t.Fatalf("share: %v\n%s%s", runError, stdout, stderr)
	}
	bodies := fake.GrantBodies()
	if len(bodies) != 1 {
		t.Fatalf("one share request, got %v", bodies)
	}
	subjects, _ := json.Marshal(bodies[0]["subjects"])
	want := `[{"kind":"member","user_id":"user-grace"},{"kind":"role","role":"admin"},{"kind":"project","project_id":"` +
		pagesTestProjectID + `"}]`
	if string(subjects) != want {
		t.Errorf("subjects = %s, want %s", subjects, want)
	}
	if bodies[0]["ends_at"] != nil {
		t.Errorf("ends_at = %v, want null", bodies[0]["ends_at"])
	}
	for _, line := range []string{
		"Shared site docs with grace@example.com, role admin, project Marketing, with no end.",
		"They can open it now.",
	} {
		if !strings.Contains(stdout, line) {
			t.Errorf("stdout lacks %q:\n%s", line, stdout)
		}
	}
	if grants := fake.Grants("docs"); len(grants) != 3 {
		t.Errorf("grants = %v", grants)
	}
}

func TestPagesShareOfASiteThatIsNotNamedSaysTheGrantsChangeNothingYet(t *testing.T) {
	fake := sharingFake(t)

	stdout, _, runError := runPages(t, fake, "", "share", "docs", "role:viewer")
	if runError != nil {
		t.Fatalf("share: %v", runError)
	}
	if !strings.Contains(stdout, "so the grants change nothing yet; 'ankra pages access docs named'") {
		t.Errorf("stdout = %s", stdout)
	}
}

func TestPagesShareUntilADateEndsWhenThatDayEnds(t *testing.T) {
	fake := sharingFake(t)
	day := time.Now().AddDate(0, 0, 3).Format("2006-01-02")

	if _, _, runError := runPages(t, fake, "", "share", "docs", "role:admin", "--until", day); runError != nil {
		t.Fatalf("share: %v", runError)
	}
	bodies := fake.GrantBodies()
	sent, parseError := time.Parse(time.RFC3339, bodies[0]["ends_at"].(string))
	if parseError != nil {
		t.Fatalf("ends_at = %v", bodies[0]["ends_at"])
	}
	start, _ := time.ParseInLocation("2006-01-02", day, time.Local)
	if !sent.Equal(start.AddDate(0, 0, 1)) {
		t.Errorf("ends_at = %s, want the end of %s", sent, day)
	}
}

func TestPagesShareRefusesBeforeSendingWhatCannotBeShared(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		args     []string
		exitCode int
		message  string
	}{
		{"past end", []string{"role:admin", "--until", "2020-01-01"}, exitUsage, "has already passed"},
		{"bad end", []string{"role:admin", "--until", "next week"}, exitUsage, "--until takes a date"},
		{"unknown member", []string{"nobody@example.com"}, exitNotFound, "no member of your organisation has the address nobody@example.com"},
		{"unknown role", []string{"role:owner-of-everything"}, exitNotFound, "has no role named"},
		{"unknown project", []string{"project:Sales"}, exitNotFound, "no project named \"Sales\""},
		{"no domain", []string{"@"}, exitUsage, "names no subject"},
		{"domain with no dot", []string{"@partner", "--until", "2099-01-01"}, exitUsage, "is not an email domain"},
		{"guest that is no address", []string{"guest:pat at partner", "--until", "2099-01-01"}, exitUsage,
			"is not one plain email address"},
		{"guest with a display name", []string{"guest:Pat <pat@partner.example>"}, exitUsage,
			"is not one plain email address"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fake := sharingFake(t)
			_, _, runError := runPages(t, fake, "", append([]string{"share", "docs"}, testCase.args...)...)
			if runError == nil || exitCodeFor(runError) != testCase.exitCode ||
				!strings.Contains(runError.Error(), testCase.message) {
				t.Fatalf("error = %v (exit %d), want exit %d with %q", runError, exitCodeFor(runError), testCase.exitCode,
					testCase.message)
			}
			if bodies := fake.GrantBodies(); len(bodies) != 0 {
				t.Errorf("a refused share was sent: %v", bodies)
			}
		})
	}
}

func TestPagesShareWithASubjectItHasAlreadyIsAUsageError(t *testing.T) {
	fake := sharingFake(t)
	if _, _, runError := runPages(t, fake, "", "share", "docs", "role:admin"); runError != nil {
		t.Fatal(runError)
	}
	_, _, runError := runPages(t, fake, "", "share", "docs", "role:admin")
	if runError == nil || exitCodeFor(runError) != exitUsage ||
		!strings.Contains(runError.Error(), "nothing was shared:\n  - role admin: The site is already shared with Admin.") ||
		!strings.Contains(runError.Error(), "'ankra pages sharing docs' lists who it is shared with") {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestPagesSharingCommandsSayInWordsWhenSharingIsOff(t *testing.T) {
	for _, args := range [][]string{
		{"share", "docs", "role:admin"},
		{"unshare", "docs", "role:admin", "--yes"},
		{"sharing", "docs"},
		{"rules"},
		{"rules", "set", "public_by", "admins", "--yes"},
		{"rules", "undo", "0000", "--yes"},
		{"access", "docs", "named"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			fake := pagestest.New(t)
			fake.AddSite("docs")
			_, _, runError := runPages(t, fake, "", args...)
			if runError == nil || exitCodeFor(runError) != exitError ||
				!strings.Contains(runError.Error(), "not available for your organisation yet") {
				t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
			}
		})
	}
}

func TestPagesSharingOnAPlatformWithoutTheRoutesIsNotAvailableNotNoPages(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.LackSharingRoutes()
	_, _, runError := runPages(t, fake, "", "sharing", "docs")
	if runError == nil || exitCodeFor(runError) != exitError ||
		!strings.Contains(runError.Error(), "not available for your organisation yet") {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestPagesUnshareFindsTheGrantByAddressAndAsksFirst(t *testing.T) {
	fake := sharingFake(t)
	if _, _, runError := runPages(t, fake, "", "share", "docs", "grace@example.com", "role:admin"); runError != nil {
		t.Fatal(runError)
	}

	_, _, declined := runPages(t, fake, "", "unshare", "docs", "grace@example.com")
	if declined == nil || exitCodeFor(declined) != exitUsage || !strings.Contains(declined.Error(), "re-run with --yes") {
		t.Fatalf("no terminal and no --yes: %v (exit %d)", declined, exitCodeFor(declined))
	}
	if len(fake.Grants("docs")) != 2 {
		t.Fatal("an unconfirmed unshare removed a grant")
	}

	stdout, _, runError := runPages(t, fake, "", "unshare", "docs", "grace@example.com", "--yes")
	if runError != nil {
		t.Fatalf("unshare: %v", runError)
	}
	if !strings.Contains(stdout, "Site docs is no longer shared with grace@example.com.") {
		t.Errorf("stdout = %s", stdout)
	}
	grants := fake.Grants("docs")
	if len(grants) != 1 || grants[0].Kind != client.PagesGrantRole {
		t.Errorf("grants = %v", grants)
	}

	_, _, missing := runPages(t, fake, "", "unshare", "docs", "project:Marketing", "--yes")
	if missing == nil || exitCodeFor(missing) != exitNotFound || !strings.Contains(missing.Error(), "not shared with Marketing") {
		t.Errorf("unsharing a subject it is not shared with: %v (exit %d)", missing, exitCodeFor(missing))
	}
}

func TestPagesUnshareTakesAGrantID(t *testing.T) {
	fake := sharingFake(t)
	if _, _, runError := runPages(t, fake, "", "share", "docs", "role:viewer"); runError != nil {
		t.Fatal(runError)
	}
	grantID := fake.Grants("docs")[0].ID
	if _, _, runError := runPages(t, fake, "", "unshare", "docs", grantID, "--yes"); runError != nil {
		t.Fatalf("unshare by id: %v", runError)
	}
	if len(fake.Grants("docs")) != 0 {
		t.Error("the grant is still there")
	}
}

func TestPagesSharingShowsWhoCanOpenItGrantsAndHistory(t *testing.T) {
	fake := sharingFake(t)
	fake.SetAccess("docs", client.PagesAccessNamed, false, "")

	stdout, _, runError := runPages(t, fake, "", "sharing", "docs")
	if runError != nil {
		t.Fatal(runError)
	}
	if !strings.Contains(stdout, "shared with nobody yet, so nobody can open it") {
		t.Errorf("an unshared named site must say nobody can open it:\n%s", stdout)
	}

	if _, _, shareError := runPages(t, fake, "", "share", "docs", "grace@example.com"); shareError != nil {
		t.Fatal(shareError)
	}
	stdout, _, runError = runPages(t, fake, "", "sharing", "docs")
	if runError != nil {
		t.Fatal(runError)
	}
	for _, line := range []string{
		"Access:    named (only the people it is shared with)",
		"Outside:   no, only people in your organisation can open it",
		"Only these can open it:",
		"grace@example.com",
		"never",
		"History, newest first:",
		"shared",
	} {
		if !strings.Contains(stdout, line) {
			t.Errorf("stdout lacks %q:\n%s", line, stdout)
		}
	}
}

func TestPagesSharingPrintsBothDocumentsAsJSON(t *testing.T) {
	fake := sharingFake(t)
	if _, _, shareError := runPages(t, fake, "", "share", "docs", "role:admin"); shareError != nil {
		t.Fatal(shareError)
	}
	stdout, _, runError := runPages(t, fake, "", "sharing", "docs", "-o", "json")
	if runError != nil {
		t.Fatal(runError)
	}
	var document struct {
		Sharing client.PagesSharing     `json:"sharing"`
		History client.PagesSiteHistory `json:"history"`
	}
	if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil {
		t.Fatalf("not JSON: %v\n%s", decodeError, stdout)
	}
	if len(document.Sharing.Grants) != 1 || document.Sharing.Grants[0].Role != "admin" || len(document.History.Items) != 1 {
		t.Errorf("document = %+v", document)
	}
	stdout, _, runError = runPages(t, fake, "", "sharing", "docs", "--history", "0", "-o", "json")
	if runError != nil || strings.Contains(stdout, `"history"`) {
		t.Errorf("--history 0 must leave the History out: %v\n%s", runError, stdout)
	}
	if requests := fake.Requests(); strings.Contains(requests[len(requests)-1], "/history") {
		t.Errorf("--history 0 read the History: %v", requests)
	}
}

func TestPagesAccessNamedAsksFirstWhenTheSiteIsSharedWithNobody(t *testing.T) {
	fake := sharingFake(t)
	_, _, refused := runPages(t, fake, "", "access", "docs", "named")
	if refused == nil || exitCodeFor(refused) != exitUsage ||
		!strings.Contains(refused.Error(), "Site docs is shared with nobody, so once it is named nobody can open it") ||
		!strings.Contains(refused.Error(), "re-run with --yes") {
		t.Fatalf("named with no grant and no terminal: %v (exit %d)", refused, exitCodeFor(refused))
	}
	if state := fake.Access("docs"); state.Mode == client.PagesAccessNamed {
		t.Fatal("an unconfirmed change was made")
	}
	if _, _, runError := runPages(t, fake, "", "access", "docs", "named", "--yes"); runError != nil {
		t.Fatalf("named --yes: %v", runError)
	}
	if state := fake.Access("docs"); state.Mode != client.PagesAccessNamed {
		t.Errorf("mode = %q", state.Mode)
	}
}

func TestPagesAccessNamedSetsTheModeWithoutAQuestionWhenSomeoneCanOpenIt(t *testing.T) {
	fake := sharingFake(t)
	if _, _, shareError := runPages(t, fake, "", "share", "docs", "role:admin"); shareError != nil {
		t.Fatal(shareError)
	}
	stdout, _, runError := runPages(t, fake, "", "access", "docs", "named")
	if runError != nil {
		t.Fatalf("access named: %v", runError)
	}
	if state := fake.Access("docs"); state.Mode != client.PagesAccessNamed {
		t.Errorf("mode = %q", state.Mode)
	}
	for _, line := range []string{
		"Site docs is open to only the people it is shared with.",
		"Share it with 'ankra pages share docs",
	} {
		if !strings.Contains(stdout, line) {
			t.Errorf("stdout lacks %q:\n%s", line, stdout)
		}
	}
}

func TestPagesShareNamesSubjectsByIDWithoutTheShareBox(t *testing.T) {
	fake := sharingFake(t)
	const customRoleID = "0b7c4d93-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	fake.AddCustomRole(customRoleID, "release-managers", "Release managers")
	if _, _, runError := runPages(t, fake, "", "share", "docs", pagesTestMemberID, "role:"+customRoleID,
		"project:"+strings.ToUpper(pagesTestProjectID), "role:VIEWER"); runError != nil {
		t.Fatalf("share by id: %v", runError)
	}
	subjects, _ := json.Marshal(fake.GrantBodies()[0]["subjects"])
	want := `[{"kind":"member","user_id":"user-grace"},{"kind":"role","role":"` + customRoleID +
		`"},{"kind":"project","project_id":"` + pagesTestProjectID + `"},{"kind":"role","role":"viewer"}]`
	if string(subjects) != want {
		t.Errorf("subjects = %s, want %s", subjects, want)
	}
	for _, request := range fake.Requests() {
		if strings.Contains(request, "share-candidates") {
			t.Errorf("an id or a built-in slug must not be looked up in the share box: %s", request)
		}
	}
}

func TestPagesShareFindsAnExactNameTheShareBoxLeavesOut(t *testing.T) {
	fake := sharingFake(t)
	for index, prefix := range []string{"a", "b", "c", "d", "e"} {
		fake.AddProject(fmt.Sprintf("0b7c4d0%d-5f6a-4b8c-9d0e-1f2a3b4c5d6e", index), prefix+" marketing")
		fake.AddCustomRole(fmt.Sprintf("0b7c4d1%d-5f6a-4b8c-9d0e-1f2a3b4c5d6e", index), prefix+"-release",
			prefix+" release managers")
	}
	const exactRoleID = "0b7c4d20-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	fake.AddCustomRole(exactRoleID, "release-managers", "Release managers")
	if _, _, runError := runPages(t, fake, "", "share", "docs", "project:Marketing", "role:release managers"); runError != nil {
		t.Fatalf("share by exact name: %v", runError)
	}
	subjects, _ := json.Marshal(fake.GrantBodies()[0]["subjects"])
	want := `[{"kind":"project","project_id":"` + pagesTestProjectID + `"},{"kind":"role","role":"` + exactRoleID + `"}]`
	if string(subjects) != want {
		t.Errorf("subjects = %s, want %s", subjects, want)
	}

	fake.RefuseRoleList()
	_, _, refused := runPages(t, fake, "", "share", "docs", "role:release managers")
	if refused == nil || exitCodeFor(refused) != exitUsage || !strings.Contains(refused.Error(), "name the role by its id") {
		t.Errorf("a role the share box left out, with the role list refused: %v (exit %d)", refused, exitCodeFor(refused))
	}
}
func TestPagesDeployDoesNotTakeNamed(t *testing.T) {
	fake := sharingFake(t)
	root := writePagesSite(t, "docs", map[string]string{"index.html": "<h1>docs</h1>"})
	_, _, runError := runPages(t, fake, "", "deploy", root, "--site", "docs", "--access", "named")
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.HasSuffix(runError.Error(), "use public, organisation, password") {
		t.Fatalf("deploy --access named: %v (exit %d)", runError, exitCodeFor(runError))
	}
}

// pagesSharingReadFails answers every sharing read with a server error, and
// shares as the platform does.
type pagesSharingReadFails struct{}

func (pagesSharingReadFails) ListPagesShareCandidates(context.Context, string) (*client.PagesShareCandidates, error) {
	return &client.PagesShareCandidates{Roles: []client.PagesShareCandidateRole{{Role: "admin", Name: "Admin"}}}, nil
}

func (pagesSharingReadFails) AddPagesGrants(context.Context, string, client.PagesAddGrantsRequest) (*client.PagesAddGrantsResult, error) {
	return &client.PagesAddGrantsResult{Grants: []client.PagesGrant{{ID: "g-1", Kind: client.PagesGrantRole}}}, nil
}

func (pagesSharingReadFails) GetPagesSharing(context.Context, string) (*client.PagesSharing, error) {
	return nil, &client.PagesError{StatusCode: 500, Message: "boom"}
}

func TestPagesShareSaysWhenWhetherItOpensTheSiteIsNotKnown(t *testing.T) {
	setMockClient(t, pagesSharingReadFails{})
	resetPagesFlags(t)
	stdout, stderr := new(strings.Builder), new(strings.Builder)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(stderr)
	t.Cleanup(func() { rootCmd.SetOut(nil); rootCmd.SetErr(nil) })
	rootCmd.SetArgs([]string{"pages", "share", "docs", "role:admin"})
	if runError := rootCmd.Execute(); runError != nil {
		t.Fatalf("a share that succeeded must exit 0: %v", runError)
	}
	if !strings.Contains(stdout.String(), "Shared site docs with role admin, with no end.") ||
		!strings.Contains(stderr.String(), "whether it opens the site yet could not be read (boom)") {
		t.Errorf("stdout = %q\nstderr = %q", stdout.String(), stderr.String())
	}
}

// TestPagesSharingCommandsAreListed pins that the sharing and rules commands
// are in 'ankra pages --help' and the command tree, and that 'ankra pages
// access' names named in its help and its refusal: sharing is on for every
// organisation.
func TestPagesSharingCommandsAreListed(t *testing.T) {
	inTree := map[string]bool{}
	for _, path := range runnableCommandPaths(rootCmd) {
		inTree[path] = true
	}
	for _, command := range []*cobra.Command{pagesShareCmd, pagesUnshareCmd, pagesSharingCmd, pagesRulesCmd,
		pagesRulesSetCmd, pagesRulesUndoCmd} {
		if command.Hidden || !inTree[command.CommandPath()] {
			t.Errorf("%s must be listed in help and the command tree", command.CommandPath())
		}
	}
	for _, text := range []string{pagesAccessCmd.Use, pagesAccessCmd.Long, pagesAccessCmd.Example} {
		if !strings.Contains(text, client.PagesAccessNamed) {
			t.Errorf("'ankra pages access' help must name %q:\n%s", client.PagesAccessNamed, text)
		}
	}
	_, _, refused := runPages(t, pagestest.New(t), "", "access", "docs", "everyone")
	if refused == nil || exitCodeFor(refused) != exitUsage ||
		!strings.Contains(refused.Error(), "use public, organisation, password, named") {
		t.Errorf("a mode refusal must list every mode: %v (exit %d)", refused, exitCodeFor(refused))
	}
}

// A site with a password opens to the members its grants name without the
// password too, so a share of one does change who can open it.
func TestPagesShareOfASiteWithAPasswordSaysTheyCanOpenItNow(t *testing.T) {
	fake := sharingFake(t)
	fake.SetAccess("docs", client.PagesAccessPassword, false, "")

	stdout, _, runError := runPages(t, fake, "", "share", "docs", "role:viewer")
	if runError != nil {
		t.Fatalf("share: %v", runError)
	}
	if !strings.Contains(stdout, "They can open it now, signed in to Ankra, without its password.") ||
		strings.Contains(stdout, "change nothing yet") {
		t.Errorf("stdout = %s", stdout)
	}
	stdout, _, runError = runPages(t, fake, "", "sharing", "docs", "--history", "0")
	if runError != nil {
		t.Fatalf("sharing: %v", runError)
	}
	if !strings.Contains(stdout, "Shared with (they open it signed in to Ankra, without the password):") {
		t.Errorf("stdout = %s", stdout)
	}
}

// TestPagesSharingOfASiteWithAPasswordSaysGuestsNeedThePassword pins that a
// guest or a domain the site had before it was given a password is not said
// to open it without: such a site has no door for them (cluster
// pagesedge/server.go protectionFor, and guestSiteSQL).
func TestPagesSharingOfASiteWithAPasswordSaysGuestsNeedThePassword(t *testing.T) {
	for _, kind := range []string{client.PagesGrantGuest, client.PagesGrantDomain} {
		fake := sharingFake(t)
		if _, _, runError := runPages(t, fake, "", "share", "docs", "role:viewer"); runError != nil {
			t.Fatal(runError)
		}
		fake.PutGrant("docs", client.PagesGrant{Kind: kind, Name: "partner.example"})
		fake.SetAccess("docs", client.PagesAccessPassword, false, "")

		stdout, _, runError := runPages(t, fake, "", "sharing", "docs", "--history", "0")
		if runError != nil {
			t.Fatalf("sharing: %v", runError)
		}
		if !strings.Contains(stdout, "Shared with (the people in your organisation these grants name open it signed in to Ankra, without the password; anyone outside it needs the password):") ||
			strings.Contains(stdout, "(they open it") {
			t.Errorf("%s: stdout = %s", kind, stdout)
		}
	}
}

func TestPagesShareRefusalNamesEachSubjectAsItWasGiven(t *testing.T) {
	fake := sharingFake(t)
	if _, _, runError := runPages(t, fake, "", "share", "docs", "role:admin"); runError != nil {
		t.Fatal(runError)
	}
	_, _, refused := runPages(t, fake, "", "share", "docs", "role:admin", "nobody-user")
	if refused == nil || exitCodeFor(refused) != exitUsage {
		t.Fatalf("a refused share: %v (exit %d)", refused, exitCodeFor(refused))
	}
	for _, line := range []string{"  - role admin: The site is already shared with Admin.",
		"  - member nobody-user: No such member in the organisation."} {
		if !strings.Contains(refused.Error(), line) {
			t.Errorf("refusal lacks %q:\n%v", line, refused)
		}
	}
}

func TestPagesShareAndUnshareTakeACustomRolesSlug(t *testing.T) {
	const customRoleID = "0b7c4d93-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	fake := sharingFake(t)
	fake.AddCustomRole(customRoleID, "release-managers", "Release managers")
	if _, _, runError := runPages(t, fake, "", "share", "docs", "role:Release-Managers"); runError != nil {
		t.Fatalf("share by slug: %v", runError)
	}
	if grants := fake.Grants("docs"); len(grants) != 1 || grants[0].Role != customRoleID {
		t.Fatalf("grants = %+v", grants)
	}
	if _, _, runError := runPages(t, fake, "", "unshare", "docs", "role:release-managers", "--yes"); runError != nil {
		t.Fatalf("unshare by slug: %v", runError)
	}
	if grants := fake.Grants("docs"); len(grants) != 0 {
		t.Errorf("grants after unshare = %+v", grants)
	}

	fake.RefuseRoleList()
	_, _, refused := runPages(t, fake, "", "share", "docs", "role:release-managers")
	if refused == nil || exitCodeFor(refused) != exitUsage ||
		!strings.Contains(refused.Error(), "name the role by its id (Release managers: "+customRoleID+")") {
		t.Errorf("a slug with the role list refused: %v (exit %d)", refused, exitCodeFor(refused))
	}
}

func TestPagesAccessNamedAsksFirstWhenEveryGrantsSubjectIsGone(t *testing.T) {
	fake := sharingFake(t)
	if _, _, shareError := runPages(t, fake, "", "share", "docs", "role:admin"); shareError != nil {
		t.Fatal(shareError)
	}
	fake.LoseGrantSubjects("docs")
	_, _, refused := runPages(t, fake, "", "access", "docs", "named")
	if refused == nil || exitCodeFor(refused) != exitUsage || !strings.Contains(refused.Error(), "nobody can open it") ||
		!strings.Contains(refused.Error(), "re-run with --yes") {
		t.Fatalf("named with only gone subjects: %v (exit %d)", refused, exitCodeFor(refused))
	}
	if state := fake.Access("docs"); state.Mode == client.PagesAccessNamed {
		t.Error("an unconfirmed change was made")
	}
}

// TestPagesShareAndUnshareTakeTheIDOrgMembersLists pins that a member can be
// named by the id 'ankra org members -o json' prints, which is not their
// sign-in user id: the share sends it as the platform's user_id, and unshare
// finds the grant by it.
func TestPagesShareAndUnshareTakeTheIDOrgMembersLists(t *testing.T) {
	fake := sharingFake(t)
	fake.SetAccess("docs", client.PagesAccessNamed, false, "")
	memberID := fake.OrganisationMemberID(pagesTestMemberID)
	if memberID == "" || memberID == pagesTestMemberID {
		t.Fatalf("the fake must list members by another id than the grant's, got %q", memberID)
	}
	stdout, stderr, runError := runPages(t, fake, "", "share", "docs", strings.ToUpper(memberID))
	if runError != nil {
		t.Fatalf("share by the member list's id: %v\n%s%s", runError, stdout, stderr)
	}
	subjects, _ := json.Marshal(fake.GrantBodies()[0]["subjects"])
	if want := `[{"kind":"member","user_id":"` + memberID + `"}]`; string(subjects) != want {
		t.Errorf("subjects = %s, want %s", subjects, want)
	}
	if !strings.Contains(stdout, "Shared site docs with grace@example.com, with no end.") {
		t.Errorf("stdout = %s", stdout)
	}

	stdout, _, runError = runPages(t, fake, "", "unshare", "docs", memberID, "--yes")
	if runError != nil {
		t.Fatalf("unshare by the member list's id: %v", runError)
	}
	if !strings.Contains(stdout, "Site docs is no longer shared with") || len(fake.Grants("docs")) != 0 {
		t.Errorf("stdout = %s, grants = %v", stdout, fake.Grants("docs"))
	}
}

// TestPagesShareNamesByMemberIDAMemberTheAddressSearchLeavesOut pins that a
// member is shared with though five others' addresses hold theirs and fill
// the search: the member list has them, and their id there names them.
func TestPagesShareNamesByMemberIDAMemberTheAddressSearchLeavesOut(t *testing.T) {
	fake := sharingFake(t)
	for index, prefix := range []string{"a", "b", "c", "d", "e"} {
		fake.AddMember(fmt.Sprintf("user-%d", index), prefix, prefix+"zoe@example.com")
	}
	fake.AddMember("user-zoe", "Zoe Ward", "zoe@example.com")
	for _, subject := range []string{"ZOE@example.com", fake.OrganisationMemberID("user-zoe")} {
		before := len(fake.GrantBodies())
		if _, _, runError := runPages(t, fake, "", "share", "docs", subject); runError != nil {
			t.Fatalf("share %s: %v", subject, runError)
		}
		bodies := fake.GrantBodies()
		if len(bodies) != before+1 {
			t.Fatalf("share %s sent %d requests", subject, len(bodies)-before)
		}
		subjects, _ := json.Marshal(bodies[before]["subjects"])
		if want := `[{"kind":"member","user_id":"` + fake.OrganisationMemberID("user-zoe") + `"}]`; string(subjects) != want {
			t.Errorf("share %s: subjects = %s, want %s", subject, subjects, want)
		}
		if grants := fake.Grants("docs"); len(grants) != 1 || grants[0].UserID != "user-zoe" {
			t.Fatalf("share %s: grants = %v", subject, grants)
		}
		if _, _, unshareError := runPages(t, fake, "", "unshare", "docs", subject, "--yes"); unshareError != nil {
			t.Fatalf("unshare %s: %v", subject, unshareError)
		}
	}
}

func TestPagesShareSaysAnAddressNoMemberHasIsNotFoundWhenTheSearchIsFull(t *testing.T) {
	fake := sharingFake(t)
	for index, prefix := range []string{"a", "b", "c", "d", "e"} {
		fake.AddMember(fmt.Sprintf("user-%d", index), prefix, prefix+"zoe@example.com")
	}
	_, _, refused := runPages(t, fake, "", "share", "docs", "zoe@example.com")
	if refused == nil || exitCodeFor(refused) != exitNotFound ||
		!strings.Contains(refused.Error(), "no member of your organisation has the address zoe@example.com") {
		t.Fatalf("an address the member list does not have: %v (exit %d)", refused, exitCodeFor(refused))
	}
}

func TestPagesShareSendsAnIDTheMemberListDoesNotHaveAsItIs(t *testing.T) {
	fake := sharingFake(t)
	const unlisted = "0b7c4d99-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	_, _, runError := runPages(t, fake, "", "share", "docs", unlisted)
	if runError == nil || !strings.Contains(runError.Error(), "member "+unlisted) {
		t.Fatalf("an id the member list does not have is the platform's to refuse: %v", runError)
	}
	subjects, _ := json.Marshal(fake.GrantBodies()[0]["subjects"])
	if want := `[{"kind":"member","user_id":"` + unlisted + `"}]`; string(subjects) != want {
		t.Errorf("subjects = %s, want %s", subjects, want)
	}
}

// TestPagesShareAndUnshareRefuseAnAddressTwoAccountsHoldInTwoCases pins that
// an address two accounts hold in two cases (the platform keeps an address's
// case, and its unique index is on the address as written) names neither:
// sharing or unsharing by it exits 2, naming both sign-in user ids, and sends
// nothing. Either member's id names that one account.
func TestPagesShareAndUnshareRefuseAnAddressTwoAccountsHoldInTwoCases(t *testing.T) {
	fake := sharingFake(t)
	fake.AddMember("user-a", "Zoe A", "Zoe@example.com")
	fake.AddMember("user-b", "Zoe B", "zoe@example.com")
	for _, subject := range []string{"zoe@example.com", "ZOE@example.com"} {
		_, _, refused := runPages(t, fake, "", "share", "docs", subject)
		if refused == nil || exitCodeFor(refused) != exitUsage ||
			!strings.Contains(refused.Error(), "more than one member has the address") ||
			!strings.Contains(refused.Error(), "the id 'ankra org members -o json' lists") ||
			!strings.Contains(refused.Error(), "(user-a, user-b)") {
			t.Errorf("share %s: %v (exit %d)", subject, refused, exitCodeFor(refused))
		}
	}
	if bodies := fake.GrantBodies(); len(bodies) != 0 {
		t.Fatalf("an ambiguous address sent a share: %v", bodies)
	}

	if _, _, runError := runPages(t, fake, "", "share", "docs", fake.OrganisationMemberID("user-a")); runError != nil {
		t.Fatalf("share by member id: %v", runError)
	}
	_, _, notTheirs := runPages(t, fake, "", "unshare", "docs", fake.OrganisationMemberID("user-b"), "--yes")
	if notTheirs == nil || exitCodeFor(notTheirs) != exitNotFound ||
		!strings.Contains(notTheirs.Error(), "the site is not shared with") {
		t.Errorf("unshare the other account by member id: %v (exit %d)", notTheirs, exitCodeFor(notTheirs))
	}
	for _, subject := range []string{"zoe@example.com", "ZOE@example.com"} {
		_, _, refused := runPages(t, fake, "", "unshare", "docs", subject, "--yes")
		if refused == nil || exitCodeFor(refused) != exitUsage ||
			!strings.Contains(refused.Error(), "more than one member has the address") {
			t.Errorf("unshare %s: %v (exit %d)", subject, refused, exitCodeFor(refused))
		}
		if grants := fake.Grants("docs"); len(grants) != 1 || grants[0].UserID != "user-a" {
			t.Fatalf("unshare %s removed a grant: %v", subject, grants)
		}
	}
	if _, _, runError := runPages(t, fake, "", "unshare", "docs", "Zoe@example.com", "--yes"); runError != nil ||
		len(fake.Grants("docs")) != 0 {
		t.Errorf("unshare by the grant's address as written: %v, grants %v", runError, fake.Grants("docs"))
	}
}

// TestPagesShareRefusesACaseTwinTheFullSearchLeftOut pins that a full member
// search is not taken as complete: the member list says two accounts hold
// the address, though the search answered neither.
func TestPagesShareRefusesACaseTwinTheFullSearchLeftOut(t *testing.T) {
	fake := sharingFake(t)
	for index, prefix := range []string{"a", "b", "c", "d", "e"} {
		fake.AddMember(fmt.Sprintf("user-%d", index), prefix, prefix+"zoe@example.com")
	}
	fake.AddMember("user-a", "Zoe A", "Zoe@example.com")
	fake.AddMember("user-b", "Zoe B", "zoe@example.com")
	_, _, refused := runPages(t, fake, "", "share", "docs", "zoe@example.com")
	if refused == nil || exitCodeFor(refused) != exitUsage ||
		!strings.Contains(refused.Error(), "the member list has 2 of them (Zoe@example.com, zoe@example.com)") {
		t.Errorf("share: %v (exit %d)", refused, exitCodeFor(refused))
	}
	if bodies := fake.GrantBodies(); len(bodies) != 0 {
		t.Fatalf("an ambiguous address sent a share: %v", bodies)
	}
}

// TestPagesShareByAddressIsNotDecidedByAName pins that another member of the
// same name is never taken for the one with the address.
func TestPagesShareByAddressIsNotDecidedByAName(t *testing.T) {
	fake := sharingFake(t)
	for index, prefix := range []string{"a", "b", "c", "d", "e"} {
		fake.AddMember(fmt.Sprintf("user-%d", index), prefix, prefix+"zoe@example.com")
	}
	fake.AddMember("user-other", "Zoe Ward", "zoe.ward@other.example")
	fake.AddMember("user-zoe", "Zoe Ward", "zoe@example.com")
	if _, _, runError := runPages(t, fake, "", "share", "docs", "zoe@example.com"); runError != nil {
		t.Fatalf("share: %v", runError)
	}
	if grants := fake.Grants("docs"); len(grants) != 1 || grants[0].UserID != "user-zoe" {
		t.Errorf("grants = %v", grants)
	}
}

func TestPagesShareAndUnshareByTheIDOfAMemberWhoIsNoLongerActive(t *testing.T) {
	fake := sharingFake(t)
	fake.AddMember("user-left", "Lee", "lee@example.com")
	if _, _, runError := runPages(t, fake, "", "share", "docs", "user-left"); runError != nil {
		t.Fatal(runError)
	}
	fake.SetMemberStatus("user-left", "left")
	memberID := fake.OrganisationMemberID("user-left")
	_, _, refused := runPages(t, fake, "", "share", "docs", memberID)
	if refused == nil || exitCodeFor(refused) != exitNotFound || !strings.Contains(refused.Error(), "not an active member") {
		t.Errorf("share an inactive member: %v (exit %d)", refused, exitCodeFor(refused))
	}
	_, _, refused = runPages(t, fake, "", "unshare", "docs", memberID, "--yes")
	if refused == nil || exitCodeFor(refused) != exitNotFound ||
		!strings.Contains(refused.Error(), "no longer an active member of your organisation (left)") ||
		!strings.Contains(refused.Error(), "remove it by its grant id") ||
		strings.Contains(refused.Error(), "not shared with") {
		t.Errorf("unshare an inactive member: %v (exit %d)", refused, exitCodeFor(refused))
	}
	if len(fake.Grants("docs")) != 1 {
		t.Error("the inactive member's grant was removed")
	}
}

// TestPagesUnshareByMemberIDWhenMemberIDsAreHidden pins that a member id
// finds the member's grant for a caller the platform shows no member id or
// address of a grant to, and that it never finds another account's: not the
// one that holds the address in another case.
func TestPagesUnshareByMemberIDWhenMemberIDsAreHidden(t *testing.T) {
	fake := sharingFake(t)
	fake.AddMember("user-a", "Zoe A", "Zoe@example.com")
	fake.AddMember("user-b", "Zoe B", "zoe@example.com")
	fake.HideMembers()
	if _, _, runError := runPages(t, fake, "", "share", "docs", fake.OrganisationMemberID("user-a")); runError != nil {
		t.Fatalf("share by member id: %v", runError)
	}
	_, _, notTheirs := runPages(t, fake, "", "unshare", "docs", fake.OrganisationMemberID("user-b"), "--yes")
	if notTheirs == nil || exitCodeFor(notTheirs) != exitNotFound ||
		!strings.Contains(notTheirs.Error(), "the site is not shared with") {
		t.Errorf("unshare the other account: %v (exit %d)", notTheirs, exitCodeFor(notTheirs))
	}
	if grants := fake.Grants("docs"); len(grants) != 1 || grants[0].UserID != "user-a" {
		t.Fatalf("grants = %v", grants)
	}
	if _, _, runError := runPages(t, fake, "", "unshare", "docs", fake.OrganisationMemberID("user-a"),
		"--yes"); runError != nil || len(fake.Grants("docs")) != 0 {
		t.Errorf("unshare by member id: %v, grants %v", runError, fake.Grants("docs"))
	}
}

// TestPagesShareNamesAMemberOnceByAddressAndByMemberID pins that a member
// given twice, by address and by member id in either order, is shared with
// once: the platform refuses a request that names one member twice.
func TestPagesShareNamesAMemberOnceByAddressAndByMemberID(t *testing.T) {
	for _, isIDFirst := range []bool{false, true} {
		fake := sharingFake(t)
		fake.AddMember("user-zoe", "Zoe Ward", "Zoe@example.com")
		subjects := []string{"zoe@example.com", fake.OrganisationMemberID("user-zoe")}
		if isIDFirst {
			subjects[0], subjects[1] = subjects[1], subjects[0]
		}
		if _, _, runError := runPages(t, fake, "", append([]string{"share", "docs"}, subjects...)...); runError != nil {
			t.Fatalf("share %v: %v", subjects, runError)
		}
		if grants := fake.Grants("docs"); len(grants) != 1 || grants[0].UserID != "user-zoe" {
			t.Errorf("share %v: grants = %v", subjects, grants)
		}
	}
}

func TestPagesShareByTheIDOfAMemberWithNoAddress(t *testing.T) {
	fake := sharingFake(t)
	fake.AddMember("svc-1", "Board agent", "")
	_, _, refused := runPages(t, fake, "", "share", "docs", fake.OrganisationMemberID("svc-1"))
	if refused == nil || exitCodeFor(refused) != exitNotFound || !strings.Contains(refused.Error(), "has no address") {
		t.Errorf("a member with no address: %v (exit %d)", refused, exitCodeFor(refused))
	}
}

func TestPagesShareTakesAPlusTagAddress(t *testing.T) {
	fake := sharingFake(t)
	fake.AddMember("user-plus", "Ada Plus", "ada+pages@example.com")
	for _, subject := range []string{"ada+pages@example.com", fake.OrganisationMemberID("user-plus")} {
		if _, _, runError := runPages(t, fake, "", "share", "docs", subject); runError != nil {
			t.Fatalf("share %s: %v", subject, runError)
		}
		if grants := fake.Grants("docs"); len(grants) != 1 || grants[0].UserID != "user-plus" {
			t.Errorf("share %s: grants = %v", subject, grants)
		}
		if _, _, runError := runPages(t, fake, "", "unshare", "docs", subject, "--yes"); runError != nil {
			t.Fatalf("unshare %s: %v", subject, runError)
		}
	}
}

func TestPagesShareReportsAFailedMemberListRead(t *testing.T) {
	fake := sharingFake(t)
	for index, prefix := range []string{"a", "b", "c", "d", "e"} {
		fake.AddMember(fmt.Sprintf("user-%d", index), prefix, prefix+"zoe@example.com")
	}
	fake.AddMember("user-zoe", "Zoe Ward", "zoe@example.com")
	fake.RefuseMemberList()
	_, _, refused := runPages(t, fake, "", "share", "docs", "zoe@example.com")
	if refused == nil || !strings.Contains(refused.Error(), "your organisation's members were read to find zoe@example.com") ||
		strings.Contains(refused.Error(), "left zoe@example.com out") {
		t.Errorf("a failed member list read: %v", refused)
	}
	if bodies := fake.GrantBodies(); len(bodies) != 0 {
		t.Errorf("sent a share: %v", bodies)
	}
}

// pagesShareDay is a date --until takes, days from now.
func pagesShareDay(days int) string {
	return time.Now().AddDate(0, 0, days).Format("2006-01-02")
}

func TestPagesShareTakesGroupsGuestsAndDomains(t *testing.T) {
	fake := sharingFake(t)
	fake.SetAccess("docs", client.PagesAccessNamed, false, "")
	fake.AddGroup("Finance")

	stdout, stderr, runError := runPages(t, fake, "", "share", "docs", "group:Finance", "guest:Pat@Partner.example",
		"@Partner.Example", "--until", pagesShareDay(30), "--yes")
	if runError != nil {
		t.Fatalf("share: %v\n%s%s", runError, stdout, stderr)
	}
	bodies := fake.GrantBodies()
	if len(bodies) != 1 {
		t.Fatalf("one share request, got %v", bodies)
	}
	subjects, _ := json.Marshal(bodies[0]["subjects"])
	want := `[{"group":"Finance","kind":"group"},{"email":"pat@partner.example","kind":"guest"},` +
		`{"domain":"partner.example","kind":"domain"}]`
	if string(subjects) != want {
		t.Errorf("subjects = %s, want %s", subjects, want)
	}
	for _, line := range []string{
		"Shared site docs with group Finance, guest pat@partner.example, everyone at partner.example, until ",
		"Ankra emails guest pat@partner.example a link to the site.",
		"They can open it now.",
	} {
		if !strings.Contains(stdout, line) {
			t.Errorf("stdout lacks %q:\n%s", line, stdout)
		}
	}

	stdout, _, runError = runPages(t, fake, "", "sharing", "docs", "--history", "0")
	if runError != nil {
		t.Fatalf("sharing: %v", runError)
	}
	for _, row := range []string{"group  ", "Finance", "guest  ", "pat@partner.example", "domain ", "partner.example"} {
		if !strings.Contains(stdout, row) {
			t.Errorf("sharing lacks %q:\n%s", row, stdout)
		}
	}
}

// An address outside the organisation is never shared with by accident:
// without guest: it is a member who is not found, and nothing is sent.
func TestPagesShareNeverTakesAPlainAddressAsAGuest(t *testing.T) {
	fake := sharingFake(t)
	_, _, runError := runPages(t, fake, "", "share", "docs", "pat@partner.example", "--until", pagesShareDay(3), "--yes")
	if runError == nil || exitCodeFor(runError) != exitNotFound ||
		!strings.Contains(runError.Error(), "no member of your organisation has the address pat@partner.example") ||
		!strings.Contains(runError.Error(), "name them guest:pat@partner.example (with --until)") {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
	if bodies := fake.GrantBodies(); len(bodies) != 0 {
		t.Errorf("a plain address outside the organisation was sent: %v", bodies)
	}
}

func TestPagesShareWithAGuestNeedsAnEndAndAsksFirst(t *testing.T) {
	fake := sharingFake(t)

	_, _, noEnd := runPages(t, fake, "", "share", "docs", "guest:pat@partner.example", "role:admin", "--yes")
	if noEnd == nil || exitCodeFor(noEnd) != exitUsage ||
		!strings.Contains(noEnd.Error(), "sharing with guest pat@partner.example needs --until") {
		t.Fatalf("no --until: %v (exit %d)", noEnd, exitCodeFor(noEnd))
	}
	_, _, unasked := runPages(t, fake, "", "share", "docs", "@partner.example", "--until", pagesShareDay(3))
	if unasked == nil || exitCodeFor(unasked) != exitUsage ||
		!strings.Contains(unasked.Error(), "Site docs will open to people outside your organisation: everyone at partner.example, until ") ||
		!strings.Contains(unasked.Error(), "re-run with --yes") {
		t.Fatalf("no terminal and no --yes: %v (exit %d)", unasked, exitCodeFor(unasked))
	}
	if bodies := fake.GrantBodies(); len(bodies) != 0 {
		t.Errorf("a share that was not confirmed was sent: %v", bodies)
	}
}

// A guest whose address a member holds is shared with as that member, and
// the command says so rather than calling them a guest.
func TestPagesShareSaysAGuestAddressAMemberHoldsWasSharedWithAsTheMember(t *testing.T) {
	fake := sharingFake(t)
	stdout, _, runError := runPages(t, fake, "", "share", "docs", "guest:grace@example.com", "--until", pagesShareDay(3),
		"--yes")
	if runError != nil {
		t.Fatalf("share: %v", runError)
	}
	if !strings.Contains(stdout, "grace@example.com (an address a member of your organisation holds, so shared with as that member)") ||
		strings.Contains(stdout, "The guests can open it now") ||
		!strings.Contains(stdout, "so the grants change nothing yet") {
		t.Errorf("stdout = %s", stdout)
	}
	if grants := fake.Grants("docs"); len(grants) != 1 || grants[0].Kind != client.PagesGrantMember {
		t.Errorf("grants = %v", grants)
	}
}

func TestPagesShareRefusalsOfGuestsSayWhatToDo(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		setUp    func(*pagestest.Server)
		args     []string
		exitCode int
		says     []string
	}{
		{"guests not allowed", func(fake *pagestest.Server) {
			fake.RefuseGuestsAt("partner.example", client.PagesCodeGuestsNotAllowed,
				"Your organisation's rules let only owners and admins add guests.")
		}, []string{"guest:pat@partner.example"}, exitForbidden,
			[]string{"guest pat@partner.example: Your organisation's rules let only owners and admins add guests.",
				"The guests_by rule decides that, and an owner or admin can change it with 'ankra pages rules set guests_by'."}},
		{"no guests at all", func(fake *pagestest.Server) {
			fake.RefuseGuestsAt("partner.example", client.PagesCodeGuestsNotAllowed,
				"Your organisation's rules allow no guests.")
		}, []string{"guest:pat@partner.example"}, exitForbidden,
			[]string{"Your organisation's rules allow no guests. The guests_by rule decides that"}},
		{"two refused by one rule", func(fake *pagestest.Server) {
			fake.RefuseGuestsAt("partner.example", client.PagesCodeGuestsNotAllowed,
				"Your organisation's rules allow no guests.")
		}, []string{"guest:pat@partner.example", "@partner.example"}, exitForbidden,
			[]string{"guest pat@partner.example: Your organisation's rules allow no guests.",
				"everyone at partner.example: Your organisation's rules allow no guests."}},
		{"two refused by the two guest rules", func(fake *pagestest.Server) {
			fake.RefuseGuestsAt("partner.example", client.PagesCodeGuestsNotAllowed,
				"Your organisation's rules allow no guests.")
			fake.RefuseGuestsAt("acme.example", client.PagesCodeGuestDomainNotAllowed,
				"Your organisation's rules allow guests from partner.example only.")
		}, []string{"guest:pat@partner.example", "@acme.example"}, exitForbidden,
			[]string{"'ankra pages rules set guest_domains'"}},
		{"two sites with a password", func(fake *pagestest.Server) {
			fake.SetAccess("docs", client.PagesAccessPassword, false, "")
		}, []string{"guest:pat@partner.example", "@partner.example"}, exitBlocked, []string{"takes no guests yet"}},
		{"domain not allowed", func(fake *pagestest.Server) {
			fake.RefuseGuestsAt("partner.example", client.PagesCodeGuestDomainNotAllowed,
				"Your organisation's rules allow guests from acme.example only.")
		}, []string{"@partner.example"}, exitForbidden, []string{"'ankra pages rules set guest_domains'"}},
		{"open mail domain", nil, []string{"@gmail.com"}, exitUsage,
			[]string{"Anyone can get a gmail.com address", "Name each person as guest:<address> instead."}},
		{"throwaway address", func(fake *pagestest.Server) {
			fake.RefuseGuestsAt("mailinator.example", client.PagesCodeDisposableAddress,
				"mailinator.example is a throwaway mailbox service; Ankra shares with no one there.")
		}, []string{"guest:x@mailinator.example"}, exitUsage, []string{"throwaway mailbox service"}},
		{"site with a password", func(fake *pagestest.Server) {
			fake.SetAccess("docs", client.PagesAccessPassword, false, "")
		}, []string{"guest:pat@partner.example"}, exitBlocked,
			[]string{"takes no guests yet", "'ankra pages access docs named' does that"}},
		{"end past the rules", nil, []string{"guest:pat@partner.example", "--until", pagesShareDay(120)}, exitUsage,
			[]string{"90 days at most", "Give an earlier --until."}},
		{"several", func(fake *pagestest.Server) {
			fake.RefuseGuestsAt("partner.example", client.PagesCodeGuestsNotAllowed,
				"Your organisation's rules allow no guests.")
		}, []string{"guest:pat@partner.example", "@gmail.com"}, exitUsage,
			[]string{"guest pat@partner.example: Your organisation's rules allow no guests.",
				"everyone at gmail.com: Anyone can get a gmail.com address"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fake := sharingFake(t)
			if testCase.setUp != nil {
				testCase.setUp(fake)
			}
			args := append([]string{"share", "docs"}, testCase.args...)
			if !slices.Contains(args, "--until") {
				args = append(args, "--until", pagesShareDay(3))
			}
			_, _, runError := runPages(t, fake, "", append(args, "--yes")...)
			if runError == nil || exitCodeFor(runError) != testCase.exitCode {
				t.Fatalf("error = %v (exit %d), want exit %d", runError, exitCodeFor(runError), testCase.exitCode)
			}
			for _, says := range append(testCase.says, "nothing was shared") {
				if !strings.Contains(runError.Error(), says) {
					t.Errorf("error lacks %q:\n%v", says, runError)
				}
			}
			if strings.Contains(runError.Error(), "An owner or admin can add them") {
				t.Errorf("an owner or admin cannot add guests the rules refuse:\n%v", runError)
			}
			if grants := fake.Grants("docs"); len(grants) != 0 {
				t.Errorf("a refused share made grants: %v", grants)
			}
		})
	}
}

func TestPagesShareSaysWhenAShareEmailDidNotGo(t *testing.T) {
	fake := sharingFake(t)
	fake.LimitShareEmails()
	stdout, _, runError := runPages(t, fake, "", "share", "docs", "guest:pat@partner.example", "--until", pagesShareDay(3),
		"--yes")
	if runError != nil {
		t.Fatalf("a share whose email was held back still succeeded: %v", runError)
	}
	if !strings.Contains(stdout, "No email went to guest pat@partner.example: Ankra sent no email: the daily limit") {
		t.Errorf("stdout = %s", stdout)
	}
}

// A guest or a domain opens a site set to organisation at once; the grants
// for people in the organisation wait for named.
func TestPagesShareOfAnOrganisationSiteSaysGuestsOpenItNow(t *testing.T) {
	fake := sharingFake(t)
	stdout, _, runError := runPages(t, fake, "", "share", "docs", "guest:pat@partner.example", "role:admin",
		"--until", pagesShareDay(3), "--yes")
	if runError != nil {
		t.Fatalf("share: %v", runError)
	}
	for _, line := range []string{"The guests can open it now, with a one-time code sent to their address.",
		"so the grants for people in your organisation change nothing yet"} {
		if !strings.Contains(stdout, line) {
			t.Errorf("stdout lacks %q:\n%s", line, stdout)
		}
	}
	stdout, _, _ = runPages(t, fake, "", "share", "docs", "@partner.example", "--until", pagesShareDay(3), "--yes")
	if strings.Contains(stdout, "change nothing yet") {
		t.Errorf("a share with a domain alone changes who can open the site now:\n%s", stdout)
	}
	stdout, _, _ = runPages(t, fake, "", "sharing", "docs", "--history", "0")
	if !strings.Contains(stdout, "guests and domains open it now; the others once the site is set to named") {
		t.Errorf("sharing = %s", stdout)
	}
}

func TestPagesShareJSONIsThePlatformsAnswerWithTheEmails(t *testing.T) {
	fake := sharingFake(t)
	stdout, _, runError := runPages(t, fake, "", "share", "docs", "guest:pat@partner.example", "--until", pagesShareDay(3),
		"--yes", "-o", "json")
	if runError != nil {
		t.Fatalf("share: %v", runError)
	}
	var document struct {
		Grants []map[string]any `json:"grants"`
		Emails []map[string]any `json:"emails"`
	}
	if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", decodeError, stdout)
	}
	if len(document.Grants) != 1 || document.Grants[0]["email"] != "pat@partner.example" ||
		len(document.Emails) != 1 || document.Emails[0]["outcome"] != "queued" {
		t.Errorf("document = %s", stdout)
	}
}

func TestPagesUnshareFindsGuestsDomainsAndGroups(t *testing.T) {
	fake := sharingFake(t)
	fake.AddGroup("Finance")
	if _, _, runError := runPages(t, fake, "", "share", "docs", "group:Finance", "guest:pat@partner.example",
		"@partner.example", "--until", pagesShareDay(3), "--yes"); runError != nil {
		t.Fatal(runError)
	}
	for _, testCase := range []struct{ argument, says string }{
		{"Pat@partner.example", "Site docs is no longer shared with guest pat@partner.example."},
		{"@Partner.example", "Site docs is no longer shared with everyone at partner.example."},
		{"group:Finance", "Site docs is no longer shared with group Finance."},
	} {
		stdout, _, runError := runPages(t, fake, "", "unshare", "docs", testCase.argument, "--yes")
		if runError != nil || !strings.Contains(stdout, testCase.says) {
			t.Errorf("unshare %s: %v\n%s", testCase.argument, runError, stdout)
		}
	}
	if grants := fake.Grants("docs"); len(grants) != 0 {
		t.Errorf("grants left: %v", grants)
	}
	_, _, runError := runPages(t, fake, "", "unshare", "docs", "guest:pat@partner.example", "--yes")
	if runError == nil || exitCodeFor(runError) != exitNotFound ||
		!strings.Contains(runError.Error(), "the site is not shared with pat@partner.example") {
		t.Errorf("unshare of a guest already removed: %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestPagesGuestRefusalNextStepOfAMissingEndAsksForOne(t *testing.T) {
	if next := pagesGuestRefusalNextStep(client.PagesCodeGrantEndRequired, "docs"); next != "Give the share an end with --until." {
		t.Errorf("next step = %q", next)
	}
}

// TestPagesShareNeverCallsAGuestWhoseAddressIsHiddenAMember pins that a
// guest is said to have been shared with as a member only from the kinds of
// the grants made, never from an address the platform left out: it shows
// guests' addresses only to people who may share sites across the
// organisation.
func TestPagesShareNeverCallsAGuestWhoseAddressIsHiddenAMember(t *testing.T) {
	fake := sharingFake(t)
	fake.HideGuestAddresses()
	stdout, _, runError := runPages(t, fake, "", "share", "docs", "guest:pat@partner.example", "--until",
		pagesShareDay(3), "--yes")
	if runError != nil {
		t.Fatalf("share: %v", runError)
	}
	if !strings.Contains(stdout, "Shared site docs with guest pat@partner.example,") || strings.Contains(stdout, "member") {
		t.Errorf("stdout = %s", stdout)
	}
	if !strings.Contains(stdout, "Ankra emails guest pat@partner.example a link to the site.") ||
		strings.Contains(stdout, "does not show you") {
		t.Errorf("the email line does not name the guest by the address given: %s", stdout)
	}

	stdout, _, runError = runPages(t, fake, "", "share", "docs", "guest:grace@example.com", "guest:lee@partner.example",
		"--until", pagesShareDay(3), "--yes")
	if runError != nil {
		t.Fatalf("share: %v", runError)
	}
	if strings.Contains(stdout, "(an address a member") ||
		!strings.Contains(stdout, "1 of the 2 addresses named as guests belong to members of your organisation") ||
		!strings.Contains(stdout, "which ones cannot be told here") {
		t.Errorf("stdout = %s", stdout)
	}
}

// TestPagesShareSaysWhichGuestsBecameMembersWithoutRelyingOnOrder pins that
// the guests shared with as members are told apart by the addresses of the
// guest grants, whatever order the grants come back in.
func TestPagesShareSaysWhichGuestsBecameMembersWithoutRelyingOnOrder(t *testing.T) {
	fake := sharingFake(t)
	stdout, _, runError := runPages(t, fake, "", "share", "docs", "guest:lee@partner.example", "guest:grace@example.com",
		"role:admin", "--until", pagesShareDay(3), "--yes")
	if runError != nil {
		t.Fatalf("share: %v", runError)
	}
	if !strings.Contains(stdout, "guest lee@partner.example, grace@example.com (an address a member of your organisation holds, so shared with as that member), role admin") {
		t.Errorf("stdout = %s", stdout)
	}
}

func TestPagesShareOfAPublicSiteWithGuestsOnlyNamesNoGrantsForTheOrganisation(t *testing.T) {
	fake := sharingFake(t)
	fake.SetAccess("docs", client.PagesAccessPublic, false, "")
	stdout, _, runError := runPages(t, fake, "", "share", "docs", "@partner.example", "--until", pagesShareDay(3), "--yes")
	if runError != nil {
		t.Fatalf("share: %v", runError)
	}
	if strings.Contains(stdout, "people in your organisation") ||
		!strings.Contains(stdout, "Site docs is open to everyone with the address, so the grants change nothing while it is; set to organisation or named, it opens to the guests") {
		t.Errorf("stdout = %s", stdout)
	}
}

// TestPagesUnshareOfAGuestWhoseAddressIsHiddenSaysItCannotBeTold pins that
// unshare never answers "not shared" when the platform did not show the
// guests' addresses, and removes nothing.
func TestPagesUnshareOfAGuestWhoseAddressIsHiddenSaysItCannotBeTold(t *testing.T) {
	fake := sharingFake(t)
	if _, _, runError := runPages(t, fake, "", "share", "docs", "guest:pat@partner.example", "--until",
		pagesShareDay(3), "--yes"); runError != nil {
		t.Fatal(runError)
	}
	grantID := fake.Grants("docs")[0].ID
	fake.HideGuestAddresses()
	for _, argument := range []string{"guest:pat@partner.example", "pat@partner.example"} {
		_, _, runError := runPages(t, fake, "", "unshare", "docs", argument, "--yes")
		if runError == nil || exitCodeFor(runError) != exitBlocked || strings.Contains(runError.Error(), "not shared") ||
			!strings.Contains(runError.Error(), "whether one is theirs cannot be told here") ||
			!strings.Contains(runError.Error(), grantID) {
			t.Errorf("unshare %s: %v (exit %d)", argument, runError, exitCodeFor(runError))
		}
	}
	if len(fake.Grants("docs")) != 1 {
		t.Error("an unshare that could not tell removed a grant")
	}
	if _, _, runError := runPages(t, fake, "", "unshare", "docs", grantID, "--yes"); runError != nil {
		t.Errorf("unshare by the grant's id: %v", runError)
	}
}

// TestPagesUnshareOfAPersonRemovesEveryGrantThatNamesThem pins that
// unsharing someone by address removes their member grant and their guest
// grant, and says what may still let them in.
func TestPagesUnshareOfAPersonRemovesEveryGrantThatNamesThem(t *testing.T) {
	fake := sharingFake(t)
	fake.SetAccess("docs", client.PagesAccessNamed, false, "")
	if _, _, runError := runPages(t, fake, "", "share", "docs", "grace@example.com", "role:admin"); runError != nil {
		t.Fatal(runError)
	}
	ends := time.Now().Add(72 * time.Hour)
	fake.PutGrant("docs", client.PagesGrant{Kind: client.PagesGrantGuest, Email: "grace@example.com",
		Name: "grace@example.com", EndsAt: &ends})
	fake.PutGrant("docs", client.PagesGrant{Kind: client.PagesGrantDomain, Domain: "example.com", Name: "example.com",
		EndsAt: &ends})

	for _, argument := range []string{"guest:grace@example.com", "grace@example.com"} {
		stdout, _, runError := runPages(t, fake, "", "unshare", "docs", argument, "--yes")
		if runError != nil {
			t.Fatalf("unshare %s: %v", argument, runError)
		}
		for _, line := range []string{
			"Site docs is no longer shared with grace@example.com (their guest grant and their member grant).",
			"They may still open it through:",
			"everyone at example.com; 'ankra pages unshare docs @example.com' ends that",
			"role Admin, if they hold it",
		} {
			if !strings.Contains(stdout, line) {
				t.Errorf("unshare %s: stdout lacks %q:\n%s", argument, line, stdout)
			}
		}
		left := fake.Grants("docs")
		if len(left) != 2 || left[0].Kind != client.PagesGrantRole || left[1].Kind != client.PagesGrantDomain {
			t.Errorf("unshare %s: grants left %v", argument, left)
		}
		fake.PutGrant("docs", client.PagesGrant{Kind: client.PagesGrantGuest, Email: "grace@example.com",
			Name: "grace@example.com", EndsAt: &ends})
		fake.PutGrant("docs", client.PagesGrant{Kind: client.PagesGrantMember, UserID: pagesTestMemberID,
			Name: "Grace Hopper"})
	}
}

func TestPagesUnshareOfADomainSaysWhichGuestsThereKeepAGrant(t *testing.T) {
	fake := sharingFake(t)
	if _, _, runError := runPages(t, fake, "", "share", "docs", "@partner.example", "guest:pat@partner.example",
		"--until", pagesShareDay(3), "--yes"); runError != nil {
		t.Fatal(runError)
	}
	stdout, _, runError := runPages(t, fake, "", "unshare", "docs", "@partner.example", "--yes")
	if runError != nil {
		t.Fatalf("unshare: %v", runError)
	}
	if !strings.Contains(stdout, "They may still open it through:\n  - guest pat@partner.example, by a grant of their own") {
		t.Errorf("stdout = %s", stdout)
	}
}

// TestPagesShareEmailLinesNameHiddenGuestsByTheAddressesGiven pins that
// guests whose addresses the platform withholds are named in the email lines
// by the addresses the caller typed when the share tells which those are,
// and by the withheld wording only when it cannot.
func TestPagesShareEmailLinesNameHiddenGuestsByTheAddressesGiven(t *testing.T) {
	fake := sharingFake(t)
	fake.HideGuestAddresses()
	stdout, _, runError := runPages(t, fake, "", "share", "docs", "guest:pat@partner.example", "guest:lee@partner.example",
		"--until", pagesShareDay(3), "--yes")
	if runError != nil {
		t.Fatalf("share: %v", runError)
	}
	if !strings.Contains(stdout, "Ankra emails guest pat@partner.example, guest lee@partner.example a link to the site.\n") ||
		strings.Count(stdout, "Ankra emails") != 1 || strings.Contains(stdout, "does not show you") {
		t.Errorf("stdout = %s", stdout)
	}

	stdout, _, runError = runPages(t, fake, "", "share", "docs", "guest:grace@example.com", "guest:kim@partner.example",
		"--until", pagesShareDay(3), "--yes")
	if runError != nil {
		t.Fatalf("share: %v", runError)
	}
	if !strings.Contains(stdout, "Ankra emails Grace Hopper a link to the site.") && !strings.Contains(stdout, "Ankra emails grace@example.com a link") {
		t.Errorf("the member's email line: %s", stdout)
	}
	if !strings.Contains(stdout, "Ankra emails a guest whose address Ankra does not show you (grant ") {
		t.Errorf("a guest that cannot be told apart from a member is named by an address: %s", stdout)
	}
}

// A side of a move the platform leaves out is a project the caller cannot see,
// which is not the same as no project.
func TestPagesHistoryNamesTheProjectsOfAMove(t *testing.T) {
	for _, testCase := range []struct {
		from, to any
		want     string
	}{
		{"Website", "Internal", "move to project: Website -> Internal"},
		{nil, "Internal", "move to project: a project you cannot see -> Internal"},
		{"", "Internal", "move to project: the whole organisation -> Internal"},
	} {
		item := client.PagesHistoryItem{Action: "move_to_project", From: testCase.from, To: testCase.to}
		if what := pagesHistoryWhat(item); what != testCase.want {
			t.Errorf("%v to %v: %q, want %q", testCase.from, testCase.to, what, testCase.want)
		}
	}
	hostile := client.PagesHistoryItem{Action: "move_to_project", From: "\x1b[2JWebsite", To: "Internal",
		Actor: client.PagesPublisher{Name: "Grace\x1b[1A"}}
	if what := pagesHistoryWhat(hostile) + pagesPublisherName(hostile.Actor); strings.Contains(what, "\x1b") ||
		!strings.Contains(what, `\x1b[2JWebsite`) {
		t.Errorf("a name that carries an escape sequence: %q", what)
	}
	networks := client.PagesHistoryItem{Action: "pages.networks_changed", From: []any{"203.0.113.0/24", "2001:db8::/32"}, To: []any{}}
	if what := pagesHistoryWhat(networks); what != "networks changed: 203.0.113.0/24, 2001:db8::/32 -> anywhere" {
		t.Errorf("a change of networks: %q", what)
	}
	if what := pagesHistoryWhat(client.PagesHistoryItem{Action: "pages.grant_end_changed", To: "2026-12-31"}); what !=
		"grant end changed: none -> 2026-12-31" {
		t.Errorf("another action's missing side: %q", what)
	}
}
