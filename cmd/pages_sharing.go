package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ankra/internal/client"
	"ankra/internal/pages"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// The prefixes a share subject is named with; a subject with none is a
// member. A domain is named by an @ before it.
const (
	pagesSubjectRolePrefix    = "role:"
	pagesSubjectProjectPrefix = "project:"
	pagesSubjectGroupPrefix   = "group:"
	pagesSubjectGuestPrefix   = "guest:"
	pagesSubjectDomainPrefix  = "@"
)

// pagesMaxGroupLength is the longest group value the platform takes, in
// characters.
const pagesMaxGroupLength = 256

// pagesMaxShareSubjects is how many subjects one share may name: the
// platform's limit for one request.
const pagesMaxShareSubjects = 50

// pagesSharingHistoryDefault is how many History lines 'ankra pages sharing'
// prints.
const pagesSharingHistoryDefault = 10

const pagesShareSubjectsHelp = `A subject is one of:

  <address>          a member of your organisation, by their address, by
                     the id 'ankra org members -o json' lists, or by their
                     sign-in user id (such as auth0|...)
  role:<name>        every member who holds the organisation role, by its
                     name or slug (role:admin, role:"Release managers")
  project:<name>     every member who can reach the project, by its name
                     or id
  group:<name>       the members your single sign-on put in the group at
                     their last sign-in, named as your identity provider
                     sends it (group:Finance)
  guest:<address>    one person outside your organisation, who opens the
                     site with a one-time code sent to that address
  @<domain>          everyone who proves an address at the domain with
                     such a code (@partner.example)`

var pagesShareCmd = &cobra.Command{
	Use:   "share <site> <subject>...",
	Short: "Share a site with members, groups, roles, projects, guests or domains",
	Long: `Share a site with members of your organisation, a single sign-on group,
everyone holding an organisation role, everyone who can reach a project, or
people outside the organisation: guests by address and whole email domains.
A site set to named ('ankra pages access <site> named') opens only to the
people it is shared with, and a site with a password opens to them without
it, after Ankra sign-in. Sharing a site set to organisation or public changes
who can open it only once it is set to named; a guest or a domain opens a
site set to organisation or named, and a site with a password takes none.

` + pagesShareSubjectsHelp + `

Several subjects can be shared with at once (at most 50): all of them are
shared with, or none, and a refusal names each subject it refused.

--until gives every grant of the share an end: a date (access ends when that
day ends, in your time zone) or an RFC 3339 time. Without it the grants never
end; 'ankra pages unshare' ends one at any time.

A guest's or a domain's access always ends: a share that names one needs
--until, at most your organisation's longest from now (90 days unless
'ankra pages rules' says 30). The rules can also limit who may add guests and
which domains they come from. A plain address is always a member: someone
outside the organisation is shared with only when named guest:<address>, and
an address a member holds is shared with as that member. A share with a guest
or a domain opens the site outside your organisation, so it asks first;
--yes skips the question, and a run with no terminal needs it.

Ankra emails each member and guest shared with a link to the site, unless
they stopped these emails, and the command says when an email did not go; a
group, role, project or domain is emailed to nobody. Sharing needs the
permission to deploy the site.`,
	Example: `  ankra pages share docs ada@example.com
  ankra pages share docs role:admin project:Marketing
  ankra pages share docs ada@example.com --until 2026-12-31
  ankra pages share docs group:Finance
  ankra pages share docs guest:pat@partner.example --until 2027-01-31
  ankra pages share docs @partner.example --until 2027-01-31 --yes
  ankra pages share docs role:viewer -o json`,
	Args: cobra.RangeArgs(2, pagesMaxShareSubjects+1),
	RunE: runPagesShare,
}

var pagesUnshareCmd = &cobra.Command{
	Use:   "unshare <site> <subject>",
	Short: "Stop sharing a site with a member, group, role, project, guest or domain",
	Long: `Stop sharing a site with one subject: the people it named lose access on
their next request, unless another grant or the site's audience still lets
them in. The site's History keeps the removed grant.

` + pagesShareSubjectsHelp + `

A grant can also be named by its id, as 'ankra pages sharing <site> -o json'
lists it; that is the way to remove a grant whose member has left. A guest's
address finds their grant with or without guest: in front.

The command asks first; --yes skips the question, and a run with no terminal
needs it.`,
	Example: `  ankra pages unshare docs ada@example.com
  ankra pages unshare docs role:admin --yes
  ankra pages unshare docs guest:pat@partner.example --yes
  ankra pages unshare docs 0b7c4d92-5f6a-4b8c-9d0e-1f2a3b4c5d6e`,
	Args: cobra.ExactArgs(2),
	RunE: runPagesUnshare,
}

var pagesSharingCmd = &cobra.Command{
	Use:   "sharing <site>",
	Short: "Show who can open a site, who it is shared with and its History",
	Long: `Show who can open a site: its audience and where that comes from, whether it
is open to people outside the organisation and since when, everyone it is
shared with (with when each grant ends and who added it), and the newest
lines of the site's History.

--history sets how many History lines are printed (default 10, at most 100,
0 for none). -o json and -o yaml print the platform's documents under
"sharing" and "history".

Reading needs the permission to read the site. Addresses of members are shown
to people who may list the organisation's members, and guests' addresses to
people who may share the site; others see names, or "A guest".`,
	Example: `  ankra pages sharing docs
  ankra pages sharing docs --history 0
  ankra pages sharing docs -o json`,
	Args: cobra.ExactArgs(1),
	RunE: runPagesSharing,
}

// pagesSharingDocument is what 'ankra pages sharing -o json|yaml' prints.
type pagesSharingDocument struct {
	Sharing any `json:"sharing" yaml:"sharing"`
	History any `json:"history,omitempty" yaml:"history,omitempty"`
}

func runPagesShare(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	siteName := args[0]
	endsAt, untilError := pagesUntilFlag(cmd, time.Now())
	if untilError != nil {
		return untilError
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	action := "share site " + siteName
	subjects := make([]client.PagesGrantSubject, 0, len(args)-1)
	labelOf := map[client.PagesGrantSubject]string{}
	var outside []string
	for _, argument := range args[1:] {
		subject, label, resolveError := resolvePagesShareSubject(ctx, argument)
		if resolveError != nil {
			return pagesSubjectError(action, siteName, resolveError)
		}
		if _, isNamed := labelOf[subject]; isNamed {
			continue
		}
		labelOf[subject] = label
		subjects = append(subjects, subject)
		if pagesIsOutsideKind(subject.Kind) {
			outside = append(outside, label)
		}
	}
	until := "with no end"
	if endsAt != nil {
		until = "until " + pagesTimestamp(*endsAt)
	}
	if len(outside) > 0 {
		if endsAt == nil {
			return withExitCode(exitUsage, fmt.Errorf(
				"%s: a guest's or a domain's access always ends, so sharing with %s needs --until, at most your organisation's longest from now (90 days unless 'ankra pages rules' says 30); nothing was shared",
				action, strings.Join(outside, ", ")))
		}
		if confirmError := confirmOrganisationChange(cmd, fmt.Sprintf(
			"Site %s will open to people outside your organisation: %s, %s. They sign in with a one-time code sent to their address, and each guest gets an email from you with a link.",
			siteName, strings.Join(outside, ", "), until)); confirmError != nil {
			return confirmError
		}
	}
	writeContext, cancelWrite := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancelWrite()
	result, shareError := apiClient.AddPagesGrants(writeContext, siteName, client.PagesAddGrantsRequest{
		Subjects: subjects, EndsAt: endsAt})
	if shareError != nil {
		return pagesError(action, siteName, pagesShareRefusalNamingSubjects(shareError, siteName, labelOf))
	}
	if written, renderError := renderStructured(cmd, result); written || renderError != nil {
		return renderError
	}
	labels := pagesSharedLabels(subjects, labelOf, result.Grants)
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "Shared site %s with %s, %s.\n", siteName, strings.Join(labels, ", "), until)
	renderPagesShareEmails(out, result)
	renderPagesShareReach(cmd, siteName, result.Grants)
	return nil
}

// pagesSharedLabels names what a share shared with, as the command was
// given it. A guest whose address a member of the organisation holds was
// shared with as that member (the platform answers a member grant for them,
// and no guest grant with their address), which is said.
func pagesSharedLabels(subjects []client.PagesGrantSubject, labelOf map[client.PagesGrantSubject]string,
	grants []client.PagesGrant) []string {
	guestAddresses := map[string]bool{}
	for _, grant := range grants {
		if grant.Kind == client.PagesGrantGuest {
			guestAddresses[strings.ToLower(grant.Email)] = true
		}
	}
	labels := make([]string, 0, len(subjects))
	for _, subject := range subjects {
		if subject.Kind == client.PagesGrantGuest && len(grants) == len(subjects) &&
			!guestAddresses[strings.ToLower(subject.Email)] {
			labels = append(labels, subject.Email+" (a member of your organisation, so shared with as that member)")
			continue
		}
		labels = append(labels, labelOf[subject])
	}
	return labels
}

// renderPagesShareEmails says which share emails went and which did not:
// the grant is made either way, and someone whose email did not go needs
// the link from the sharer.
func renderPagesShareEmails(out io.Writer, result *client.PagesAddGrantsResult) {
	labelOf := map[string]string{}
	for _, grant := range result.Grants {
		labelOf[grant.ID] = pagesGrantLabel(grant)
	}
	for _, email := range result.Emails {
		label := labelOf[email.GrantID]
		if label == "" {
			label = "grant " + email.GrantID
		}
		if email.Outcome == client.PagesShareEmailQueued {
			_, _ = fmt.Fprintf(out, "Ankra emails %s a link to the site.\n", label)
			continue
		}
		message := email.Message
		if message == "" {
			message = "send them the link yourself"
		}
		_, _ = fmt.Fprintf(out, "No email went to %s: %s\n", label, message)
	}
}

// pagesShareRefusalNamingSubjects rewrites a refused share so each refusal
// names the subject it refers to, as this command was given it: the
// platform echoes the subject's ids, which say nothing to the person who
// typed an address or a role's name. Any other error is answered as it is.
func pagesShareRefusalNamingSubjects(shareError error, siteName string,
	labelOf map[client.PagesGrantSubject]string) error {
	refusal, isRefusal := client.AsPagesError(shareError)
	if !isRefusal || len(refusal.Refusals) == 0 {
		return shareError
	}
	named := *refusal
	named.Refusals = make([]client.PagesGrantRefusal, 0, len(refusal.Refusals))
	var builder strings.Builder
	builder.WriteString("the site could not be shared, and nothing was shared:")
	for _, subjectRefusal := range refusal.Refusals {
		label := labelOf[subjectRefusal.Subject]
		if label == "" {
			echoed := subjectRefusal.Subject
			label = strings.TrimSpace(echoed.Kind + " " + echoed.UserID + echoed.Role + echoed.ProjectID + echoed.Group +
				echoed.Email + echoed.Domain)
		}
		builder.WriteString("\n  - " + label + ": " + subjectRefusal.Message)
		if next := pagesGuestRefusalNextStep(subjectRefusal.Code, siteName); next != "" {
			builder.WriteString(" " + next)
		}
	}
	named.Message = builder.String()
	return &named
}

// pagesGuestRefusalNextStep is what to do about a refusal of a guest or a
// domain, or "" when the platform's own sentence says it.
func pagesGuestRefusalNextStep(code string, siteName string) string {
	switch code {
	case client.PagesCodeGuestsNotAllowed:
		return "An owner or admin can add them, or change who may with 'ankra pages rules set guests_by'."
	case client.PagesCodeGuestDomainNotAllowed:
		return "An owner or admin can change where guests come from with 'ankra pages rules set guest_domains'."
	case client.PagesCodeOpenMailDomain:
		return "Name each person as guest:<address> instead."
	case client.PagesCodeGrantEndRequired, client.PagesCodeGrantEndTooLate:
		return "Give an earlier --until."
	case client.PagesCodeGuestsNeedAudience:
		return fmt.Sprintf("'ankra pages access %s organisation' or 'ankra pages access %s named' does that.",
			siteName, siteName)
	}
	return ""
}

// renderPagesShareReach says, after a share, whether the grants decide who
// opens the site yet. A named site opens only to the people it is shared
// with; a site with a password opens to the members its grants name as well
// as to anyone with the password; a site open to the organisation opens to
// its guests and domains at once, and to the rest of its grants once it is
// named. It goes by the grants the platform made, so a guest whose address a
// member holds counts as the member. A read that fails says so on stderr, as
// not known rather than as nothing to report; the share itself succeeded
// either way.
func renderPagesShareReach(cmd *cobra.Command, siteName string, grants []client.PagesGrant) {
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	sharing, sharingError := apiClient.GetPagesSharing(ctx, siteName)
	if sharingError != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
			"The share is saved, but whether it opens the site yet could not be read (%v); 'ankra pages sharing %s' shows it.\n",
			sharingError, siteName)
		return
	}
	out := cmd.OutOrStdout()
	hasOutside, hasInside := false, false
	for _, grant := range grants {
		if pagesIsOutsideKind(grant.Kind) {
			hasOutside = true
		} else {
			hasInside = true
		}
	}
	switch sharing.Access.Mode {
	case client.PagesAccessNamed:
		_, _ = fmt.Fprintf(out, "They can open it now. 'ankra pages sharing %s' shows everyone who can.\n", siteName)
		return
	case client.PagesAccessPassword:
		_, _ = fmt.Fprintf(out, "They can open it now, signed in to Ankra, without its password. 'ankra pages sharing %s' shows who it is shared with.\n", siteName)
		return
	case client.PagesAccessOrganisation:
		if hasOutside {
			_, _ = fmt.Fprintln(out, "The guests can open it now, with a one-time code sent to their address.")
		}
		if !hasInside {
			return
		}
	}
	which := "the grants"
	if hasOutside {
		which = "the grants for people in your organisation"
	}
	_, _ = fmt.Fprintf(out, "Site %s is open to %s, so %s change nothing yet; 'ankra pages access %s named' opens it only to the people it is shared with.\n",
		siteName, pages.DescribeAudience(sharing.Access.Mode), which, siteName)
}

func runPagesUnshare(cmd *cobra.Command, args []string) error {
	siteName, argument := args[0], strings.TrimSpace(args[1])
	action := "unshare site " + siteName
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	sharing, sharingError := apiClient.GetPagesSharing(ctx, siteName)
	if sharingError != nil {
		return pagesError(action, siteName, sharingError)
	}
	grant, findError := findPagesGrant(ctx, sharing.Grants, argument)
	if findError != nil {
		return pagesSubjectError(action, siteName, findError)
	}
	label := pagesGrantLabel(grant)
	if confirmError := confirmOrganisationChange(cmd, fmt.Sprintf(
		"Site %s will no longer be shared with %s; the people it named lose access on their next request unless something else lets them in.",
		siteName, label)); confirmError != nil {
		return confirmError
	}
	writeContext, cancelWrite := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancelWrite()
	if removeError := apiClient.RemovePagesGrant(writeContext, siteName, grant.ID); removeError != nil {
		return pagesError(action, siteName, removeError)
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Site %s is no longer shared with %s.\n", siteName, label)
	return nil
}

func runPagesSharing(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	siteName := args[0]
	historyLimit, _ := cmd.Flags().GetInt("history")
	if historyLimit < 0 || historyLimit > 100 {
		return withExitCode(exitUsage, fmt.Errorf("--history takes 0 to 100 lines, not %d", historyLimit))
	}
	action := "show the sharing of site " + siteName
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	sharing, sharingError := apiClient.GetPagesSharing(ctx, siteName)
	if sharingError != nil {
		return pagesError(action, siteName, sharingError)
	}
	var history *client.PagesSiteHistory
	if historyLimit > 0 {
		read, historyError := apiClient.GetPagesSiteHistory(ctx, siteName, historyLimit)
		if historyError != nil {
			return pagesError("read the History of site "+siteName, siteName, historyError)
		}
		history = read
	}
	if format, _ := structuredFormatFromFlags(cmd); format != outputDefault {
		document := pagesSharingDocument{Sharing: structuredDocumentFor(format, sharing)}
		if history != nil {
			document.History = structuredDocumentFor(format, history)
		}
		_, renderError := renderStructured(cmd, document)
		return renderError
	}
	renderPagesSharing(cmd.OutOrStdout(), siteName, sharing, history)
	return nil
}

func renderPagesSharing(out io.Writer, siteName string, sharing *client.PagesSharing, history *client.PagesSiteHistory) {
	access := sharing.Access
	mode := access.Mode
	if mode == "" {
		mode = "unknown"
	}
	_, _ = fmt.Fprintf(out, "Site:      %s\n", siteName)
	_, _ = fmt.Fprintf(out, "Access:    %s (%s)\n", mode, pages.DescribeAudience(access.Mode))
	_, _ = fmt.Fprintf(out, "Set by:    %s\n", pagesAccessDecidedBy(access.DecidedBy))
	_, _ = fmt.Fprintf(out, "Outside:   %s\n", pagesOutsideLine(sharing))
	_, _ = fmt.Fprintln(out)
	switch {
	case len(sharing.Grants) == 0 && access.Mode == client.PagesAccessNamed:
		_, _ = fmt.Fprintf(out, "Site %s is shared with nobody yet, so nobody can open it. Share it with 'ankra pages share %s <subject>'.\n",
			siteName, siteName)
	case len(sharing.Grants) == 0:
		_, _ = fmt.Fprintf(out, "Site %s is shared with nobody. Share it with 'ankra pages share %s <subject>'.\n", siteName, siteName)
	default:
		switch access.Mode {
		case client.PagesAccessNamed:
			_, _ = fmt.Fprintln(out, "Only these can open it:")
		case client.PagesAccessPassword:
			_, _ = fmt.Fprintln(out, pagesPasswordSharedWithHeader(sharing.Grants))
		case client.PagesAccessOrganisation:
			_, _ = fmt.Fprintf(out, "Shared with (guests and domains open it now; the others once the site is set to named with 'ankra pages access %s named'):\n",
				siteName)
		default:
			_, _ = fmt.Fprintf(out, "Shared with (this decides who can open it once the site is set to named with 'ankra pages access %s named'):\n",
				siteName)
		}
		renderPagesGrants(out, sharing.Grants)
	}
	if history == nil {
		return
	}
	_, _ = fmt.Fprintln(out)
	if len(history.Items) == 0 {
		_, _ = fmt.Fprintln(out, "History: nothing recorded yet.")
		return
	}
	_, _ = fmt.Fprintln(out, "History, newest first:")
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"WHEN", "WHO", "WHAT"})
	for _, item := range history.Items {
		writer.AppendRow(table.Row{pagesTimestamp(item.At), pagesPublisherName(item.Actor), pagesHistoryWhat(item)})
	}
	writer.Render()
	if history.NextCursor != nil {
		_, _ = fmt.Fprintln(out, "Older lines are not shown; --history prints up to 100.")
	}
}

// pagesPasswordSharedWithHeader introduces the grants of a site with a
// password. They let members in past the password; a guest or a domain has no
// way in but the password while the site has one. The platform adds neither
// to such a site, but a site that has them can be given a password.
func pagesPasswordSharedWithHeader(grants []client.PagesGrant) string {
	for _, grant := range grants {
		if pagesIsOutsideKind(grant.Kind) {
			return "Shared with (guests and domains need the password while the site has one; the others open it signed in to Ankra, without the password):"
		}
	}
	return "Shared with (they open it signed in to Ankra, without the password):"
}

// pagesIsOutsideKind reports whether a grant kind opens a site to people
// outside the organisation.
func pagesIsOutsideKind(kind string) bool {
	return kind == client.PagesGrantGuest || kind == client.PagesGrantDomain
}

func renderPagesGrants(out io.Writer, grants []client.PagesGrant) {
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"KIND", "WHO", "ENDS", "ADDED BY", "ADDED"})
	for _, grant := range grants {
		writer.AppendRow(table.Row{grant.Kind, pagesGrantWho(grant), pagesGrantEnds(grant),
			pagesPublisherName(grant.CreatedBy), pagesTimestamp(grant.CreatedAt)})
	}
	writer.Render()
}

// pagesOutsideLine says whether people outside the organisation can open the
// site, and since when.
func pagesOutsideLine(sharing *client.PagesSharing) string {
	switch {
	case sharing.IsOpenOutside == nil:
		return "not known: Ankra could not read who opens the site"
	case !*sharing.IsOpenOutside:
		return "no, only people in your organisation can open it"
	case sharing.OutsideSince == nil:
		return "yes, since before Ankra recorded it"
	case sharing.OutsideSinceBy != nil && pagesPublisherName(*sharing.OutsideSinceBy) != "-":
		return fmt.Sprintf("yes, since %s (opened by %s)", pagesTimestamp(*sharing.OutsideSince),
			pagesPublisherName(*sharing.OutsideSinceBy))
	}
	return "yes, since " + pagesTimestamp(*sharing.OutsideSince)
}

// pagesGrantWho names a grant's subject, saying when it no longer exists.
func pagesGrantWho(grant client.PagesGrant) string {
	name := grant.Name
	if name == "" {
		switch grant.Kind {
		case client.PagesGrantMember:
			name = grant.UserID
		case client.PagesGrantRole:
			name = grant.Role
		case client.PagesGrantProject:
			name = grant.ProjectID
		case client.PagesGrantGroup:
			name = grant.Group
		case client.PagesGrantGuest:
			name = grant.Email
		case client.PagesGrantDomain:
			name = grant.Domain
		}
	}
	switch grant.SubjectState {
	case client.PagesSubjectGone:
		return name + " (gone: opens nothing)"
	case client.PagesSubjectUnknown:
		return name + " (unknown)"
	}
	return name
}

func pagesGrantEnds(grant client.PagesGrant) string {
	switch {
	case grant.EndsAt == nil:
		return "never"
	case grant.HasEnded:
		return "ended " + pagesTimestamp(*grant.EndsAt)
	}
	return pagesTimestamp(*grant.EndsAt)
}

// pagesGrantLabel names a grant the way a sentence does.
func pagesGrantLabel(grant client.PagesGrant) string {
	who := pagesGrantWho(grant)
	switch grant.Kind {
	case client.PagesGrantRole:
		return "role " + who
	case client.PagesGrantProject:
		return "project " + who
	case client.PagesGrantGroup:
		return "group " + who
	case client.PagesGrantGuest:
		return "guest " + who
	case client.PagesGrantDomain:
		return "everyone at " + who
	}
	return who
}

func pagesPublisherName(publisher client.PagesPublisher) string {
	switch {
	case publisher.Name != "":
		return publisher.Name
	case publisher.Kind == "pipeline":
		return "a pipeline"
	case publisher.Kind == "ankra":
		return "Ankra"
	}
	return "-"
}

// pagesHistoryWhat says what a History line records.
func pagesHistoryWhat(item client.PagesHistoryItem) string {
	what := strings.TrimPrefix(item.Action, "pages.")
	what = strings.ReplaceAll(what, "_", " ")
	if item.From != nil || item.To != nil {
		what += fmt.Sprintf(": %s -> %s", pagesHistoryValue(item.From), pagesHistoryValue(item.To))
	}
	return what
}

func pagesHistoryValue(value any) string {
	if value == nil {
		return "none"
	}
	return fmt.Sprint(value)
}

func pagesTimestamp(moment time.Time) string {
	return moment.Local().Format("2006-01-02 15:04 MST")
}

// pagesUntilFlag reads --until: a date, which ends when that day ends in the
// local time zone, or an RFC 3339 time. Nil when the flag is not given. A
// moment that is not after now is refused before anything is sent.
func pagesUntilFlag(cmd *cobra.Command, now time.Time) (*time.Time, error) {
	if !cmd.Flags().Changed("until") {
		return nil, nil
	}
	raw, _ := cmd.Flags().GetString("until")
	raw = strings.TrimSpace(raw)
	var endsAt time.Time
	if day, dayError := time.ParseInLocation("2006-01-02", raw, time.Local); dayError == nil {
		endsAt = day.AddDate(0, 0, 1)
	} else if moment, momentError := time.Parse(time.RFC3339, raw); momentError == nil {
		endsAt = moment
	} else {
		return nil, withExitCode(exitUsage, fmt.Errorf(
			"--until takes a date such as 2026-12-31 or an RFC 3339 time such as 2026-12-31T17:00:00+01:00, not %q", raw))
	}
	if !endsAt.After(now) {
		return nil, withExitCode(exitUsage, fmt.Errorf("--until %s has already passed: give a moment in the future", raw))
	}
	endsAt = endsAt.UTC()
	return &endsAt, nil
}

// pagesSubjectNotFoundError is a subject the organisation has no match for.
// inactiveMemberStatus is set when it is a member who is no longer active,
// whose grants unshare names by grant id.
type pagesSubjectNotFoundError struct {
	message              string
	inactiveMemberStatus string
}

func (notFound *pagesSubjectNotFoundError) Error() string { return notFound.message }

// pagesSubjectUsageError is a subject argument that cannot name anything.
type pagesSubjectUsageError struct{ message string }

func (usage *pagesSubjectUsageError) Error() string { return usage.message }

// pagesSubjectError reports a subject that could not be resolved: not found
// exits 3, a malformed or ambiguous one 2, and a platform refusal as
// pagesError says.
func pagesSubjectError(action string, siteName string, resolveError error) error {
	var notFound *pagesSubjectNotFoundError
	var usage *pagesSubjectUsageError
	switch {
	case errors.As(resolveError, &notFound):
		return withExitCode(exitNotFound, fmt.Errorf("%s: %s", action, notFound.message))
	case errors.As(resolveError, &usage):
		return withExitCode(exitUsage, fmt.Errorf("%s: %s", action, usage.message))
	}
	return pagesError(action, siteName, resolveError)
}

// splitPagesSubject answers a subject argument's kind and the name after its
// prefix.
func splitPagesSubject(argument string) (string, string, error) {
	argument = strings.TrimSpace(argument)
	lowered := strings.ToLower(argument)
	kind, name := client.PagesGrantMember, argument
	switch {
	case strings.HasPrefix(lowered, pagesSubjectRolePrefix):
		kind, name = client.PagesGrantRole, strings.TrimSpace(argument[len(pagesSubjectRolePrefix):])
	case strings.HasPrefix(lowered, pagesSubjectProjectPrefix):
		kind, name = client.PagesGrantProject, strings.TrimSpace(argument[len(pagesSubjectProjectPrefix):])
	case strings.HasPrefix(lowered, pagesSubjectGroupPrefix):
		kind, name = client.PagesGrantGroup, strings.TrimSpace(argument[len(pagesSubjectGroupPrefix):])
	case strings.HasPrefix(lowered, pagesSubjectGuestPrefix):
		kind, name = client.PagesGrantGuest, strings.TrimSpace(argument[len(pagesSubjectGuestPrefix):])
	case strings.HasPrefix(argument, pagesSubjectDomainPrefix):
		kind, name = client.PagesGrantDomain, strings.TrimSpace(argument[len(pagesSubjectDomainPrefix):])
	}
	if name == "" {
		return "", "", &pagesSubjectUsageError{fmt.Sprintf(
			"%q names no subject: give an address, role:<name>, project:<name>, group:<name>, guest:<address> or @<domain>",
			argument)}
	}
	return kind, name, nil
}

// pagesBuiltinRoleSlugs are the platform's built-in organisation roles, which
// a role grant names by slug.
var pagesBuiltinRoleSlugs = []string{"owner", "admin", "operator", "member", "viewer"}

// pagesShareCandidateCap is how many of each kind the share candidates answer
// at most: a full answer may have left the exact match out.
const pagesShareCandidateCap = 5

// resolvePagesShareSubject turns a subject argument into the subject a share
// names, and answers how to name it in a sentence. An id is sent as it is,
// and so is a built-in role's slug: the platform checks the subject exists.
// A name is matched whole, case aside, never as part of a longer one:
//
//   - a member by their whole address, through the share candidates (the
//     share box's lookup, which finds a member by whole address for anyone
//     who may share), by the id the organisation's member list gives them,
//     or by their sign-in user id (resolvePagesShareMember);
//   - a role by its name or slug: the built-in roles by slug or name, a
//     custom role by name from the share candidates, and by name or slug
//     from the organisation's role list when roles came back but none has
//     that name;
//   - a project by its name, from the projects the caller can see, or by
//     its id.
func resolvePagesShareSubject(ctx context.Context, argument string) (client.PagesGrantSubject, string, error) {
	kind, name, splitError := splitPagesSubject(argument)
	if splitError != nil {
		return client.PagesGrantSubject{}, "", splitError
	}
	switch kind {
	case client.PagesGrantRole:
		return resolvePagesShareRole(ctx, name)
	case client.PagesGrantProject:
		return resolvePagesShareProject(ctx, name)
	case client.PagesGrantGroup:
		return resolvePagesShareGroup(name)
	case client.PagesGrantGuest:
		return resolvePagesShareGuest(name)
	case client.PagesGrantDomain:
		return resolvePagesShareDomain(name)
	}
	return resolvePagesShareMember(ctx, name)
}

// resolvePagesShareGroup names a single sign-on group as it is given: the
// platform compares it exactly, as the identity provider sends it, and
// refuses a group no sign-in has asserted.
func resolvePagesShareGroup(group string) (client.PagesGrantSubject, string, error) {
	if utf8.RuneCountInString(group) > pagesMaxGroupLength || strings.ContainsFunc(group, unicode.IsControl) {
		return client.PagesGrantSubject{}, "", &pagesSubjectUsageError{fmt.Sprintf(
			"group:%s is not a group: a group is named as your identity provider sends it, at most %d characters",
			group, pagesMaxGroupLength)}
	}
	return client.PagesGrantSubject{Kind: client.PagesGrantGroup, Group: group}, "group " + group, nil
}

// resolvePagesShareGuest names a guest by one plain address, lower-cased as
// the platform keeps it. Whether a member holds the address is the
// platform's to say: it shares with that member instead.
func resolvePagesShareGuest(address string) (client.PagesGrantSubject, string, error) {
	parsed, parseError := mail.ParseAddress(address)
	if parseError != nil || parsed.Name != "" || parsed.Address != address || strings.Count(address, "@") != 1 {
		return client.PagesGrantSubject{}, "", &pagesSubjectUsageError{fmt.Sprintf(
			"guest:%s is not one plain email address such as guest:pat@partner.example", address)}
	}
	address = strings.ToLower(address)
	return client.PagesGrantSubject{Kind: client.PagesGrantGuest, Email: address}, "guest " + address, nil
}

// resolvePagesShareDomain names an email domain, lower-cased. The platform
// checks it is a domain and refuses one anyone can get an address at.
func resolvePagesShareDomain(domain string) (client.PagesGrantSubject, string, error) {
	domain = strings.ToLower(domain)
	if strings.ContainsAny(domain, "@ /:") || !strings.Contains(domain, ".") {
		return client.PagesGrantSubject{}, "", &pagesSubjectUsageError{fmt.Sprintf(
			"@%s is not an email domain such as @partner.example", domain)}
	}
	return client.PagesGrantSubject{Kind: client.PagesGrantDomain, Domain: domain}, "everyone at " + domain, nil
}

// resolvePagesShareMember resolves a member subject: an address, the member
// id 'ankra org members -o json' lists, or a sign-in user id (such as
// auth0|...), which is sent as it is.
//
// A grant names a member by their sign-in user id, which only the share
// candidates answer; the organisation's member list names them by another
// id. A member id is therefore looked up in the member list for the member's
// address, and the address in the share candidates. An id the member list
// does not have is sent as it is: a sign-in user id may look like one, and
// the platform checks the subject exists.
func resolvePagesShareMember(ctx context.Context, name string) (client.PagesGrantSubject, string, error) {
	members := &pagesMemberList{}
	if strings.Contains(name, "@") {
		return resolvePagesShareMemberAddress(ctx, name, members)
	}
	asSent := client.PagesGrantSubject{Kind: client.PagesGrantMember, UserID: name}
	if !isPagesUUID(name) {
		return asSent, "member " + name, nil
	}
	listed, readError := members.read()
	if readError != nil {
		return client.PagesGrantSubject{}, "", fmt.Errorf("reading your organisation's members to find member %s: %w",
			name, readError)
	}
	var member *client.OrganisationMember
	for index := range listed {
		if strings.EqualFold(trimmedOptional(listed[index].ID), name) {
			member = &listed[index]
			break
		}
	}
	if member == nil {
		return asSent, "member " + name, nil
	}
	if status := trimmedOptional(member.Status); status != "active" {
		return client.PagesGrantSubject{}, "", &pagesSubjectNotFoundError{message: fmt.Sprintf(
			"member %s is not an active member of your organisation (%s), so a site cannot be shared with them",
			name, pagesMemberStatusWord(status)), inactiveMemberStatus: pagesMemberStatusWord(status)}
	}
	address := trimmedOptional(member.Email)
	if address == "" {
		return client.PagesGrantSubject{}, "", &pagesSubjectNotFoundError{message: fmt.Sprintf(
			"member %s has no address: a site is shared with people, not with service accounts", name)}
	}
	return resolvePagesShareMemberAddress(ctx, address, members)
}

// pagesMemberList reads the organisation's member list once, when it is
// first needed.
type pagesMemberList struct {
	members  []client.OrganisationMember
	readErr  error
	haveRead bool
}

func (list *pagesMemberList) read() ([]client.OrganisationMember, error) {
	if !list.haveRead {
		list.haveRead = true
		list.members, list.readErr = readPagesOrganisationMembers()
	}
	return list.members, list.readErr
}

// resolvePagesShareMemberAddress finds the member with the address in the
// share candidates, compared without case. The platform keeps addresses
// with their case, so two accounts can hold one address in two cases: a
// share then names neither, and asks for the sign-in user id.
//
// The candidates answer at most five members, by part of the name or the
// address. An answer with fewer is complete: every member with the address
// is in it. A full one may have left some out, so the organisation's member
// list says how many active members hold the address, and when one does and
// the search left them out, their name from the member list is asked too.
func resolvePagesShareMemberAddress(ctx context.Context, address string,
	members *pagesMemberList) (client.PagesGrantSubject, string, error) {
	found, isFull, lookupError := pagesShareCandidatesWithAddress(ctx, address, address)
	if lookupError != nil {
		return client.PagesGrantSubject{}, "", lookupError
	}
	switch {
	case len(found) > 1:
		return client.PagesGrantSubject{}, "", pagesMemberAddressAmbiguous(address, found, nil)
	case len(found) == 1 && !isFull:
		return pagesShareMemberSubject(found[0])
	case len(found) == 0 && !isFull:
		return client.PagesGrantSubject{}, "", pagesMemberAddressNotFound(address)
	}
	listed, readError := members.read()
	if readError != nil {
		return client.PagesGrantSubject{}, "", fmt.Errorf(
			"the platform's member search answers at most %d members, so your organisation's members were read to find %s: %w",
			pagesShareCandidateCap, address, readError)
	}
	var holders []client.OrganisationMember
	for _, member := range listed {
		if strings.EqualFold(trimmedOptional(member.Email), address) && trimmedOptional(member.Status) == "active" {
			holders = append(holders, member)
		}
	}
	switch {
	case len(holders) == 0:
		return client.PagesGrantSubject{}, "", pagesMemberAddressNotFound(address)
	case len(holders) > 1:
		return client.PagesGrantSubject{}, "", pagesMemberAddressAmbiguous(address, found, holders)
	case len(found) == 1:
		return pagesShareMemberSubject(found[0])
	}
	if displayName := holders[0].DisplayName(); displayName != "" && !strings.EqualFold(displayName, address) {
		byName, _, nameError := pagesShareCandidatesWithAddress(ctx, displayName, address)
		if nameError != nil {
			return client.PagesGrantSubject{}, "", nameError
		}
		switch len(byName) {
		case 1:
			return pagesShareMemberSubject(byName[0])
		case 0:
		default:
			return client.PagesGrantSubject{}, "", pagesMemberAddressAmbiguous(address, byName, holders)
		}
	}
	return client.PagesGrantSubject{}, "", &pagesSubjectUsageError{fmt.Sprintf(
		"the platform's member search answers at most %d members and left %s out, by address and by name: share with a role or project that holds them, or name them by their sign-in user id (such as auth0|...)",
		pagesShareCandidateCap, address)}
}

// pagesShareCandidatesWithAddress asks the share candidates for the query
// and answers every member among them whose address is the address,
// compared without case. isFull is true when the answer held as many
// members as the platform answers at most.
func pagesShareCandidatesWithAddress(ctx context.Context, query string,
	address string) ([]client.PagesShareCandidateMember, bool, error) {
	candidates, candidatesError := apiClient.ListPagesShareCandidates(ctx, query)
	if candidatesError != nil {
		return nil, false, candidatesError
	}
	var found []client.PagesShareCandidateMember
	for _, candidate := range candidates.Members {
		if strings.EqualFold(strings.TrimSpace(candidate.Email), address) {
			found = append(found, candidate)
		}
	}
	return found, len(candidates.Members) >= pagesShareCandidateCap, nil
}

func pagesShareMemberSubject(member client.PagesShareCandidateMember) (client.PagesGrantSubject, string, error) {
	return client.PagesGrantSubject{Kind: client.PagesGrantMember, UserID: member.UserID}, member.Email, nil
}

// pagesMemberAddressAmbiguous refuses an address more than one member holds,
// in different cases. It names the sign-in user ids the share candidates
// answered, and the addresses of the members the member list has when the
// search did not answer every one of them.
func pagesMemberAddressAmbiguous(address string, found []client.PagesShareCandidateMember,
	holders []client.OrganisationMember) error {
	userIDs := make([]string, 0, len(found))
	for _, member := range found {
		userIDs = append(userIDs, member.UserID)
	}
	sort.Strings(userIDs)
	message := fmt.Sprintf("more than one member has the address %s: name them by their sign-in user id", address)
	if len(userIDs) > 0 {
		message += " (" + strings.Join(userIDs, ", ") + ")"
	}
	if len(holders) > len(found) {
		addresses := make([]string, 0, len(holders))
		for _, holder := range holders {
			addresses = append(addresses, trimmedOptional(holder.Email))
		}
		sort.Strings(addresses)
		message += fmt.Sprintf("; the member list has %d of them (%s)", len(holders), strings.Join(addresses, ", "))
	}
	return &pagesSubjectUsageError{message}
}

func pagesMemberAddressNotFound(address string) error {
	return &pagesSubjectNotFoundError{message: fmt.Sprintf(
		"no member of your organisation has the address %s; to share with someone outside it, name them guest:%s (with --until)",
		address, address)}
}

// readPagesOrganisationMembers reads the member list of the organisation
// this invocation acts in.
func readPagesOrganisationMembers() ([]client.OrganisationMember, error) {
	organisationID, resolveError := resolveOrganisationID()
	if resolveError != nil {
		return nil, resolveError
	}
	organisation, readError := apiClient.GetOrganisation(organisationID)
	if readError != nil {
		return nil, readError
	}
	return organisation.Members, nil
}

func pagesMemberStatusWord(status string) string {
	if status == "" {
		return "no status"
	}
	return status
}

func resolvePagesShareRole(ctx context.Context, name string) (client.PagesGrantSubject, string, error) {
	if isPagesUUID(name) {
		return client.PagesGrantSubject{Kind: client.PagesGrantRole, Role: strings.ToLower(name)}, "role " + name, nil
	}
	for _, slug := range pagesBuiltinRoleSlugs {
		if strings.EqualFold(slug, name) {
			return client.PagesGrantSubject{Kind: client.PagesGrantRole, Role: slug}, "role " + slug, nil
		}
	}
	candidates, candidatesError := apiClient.ListPagesShareCandidates(ctx, name)
	if candidatesError != nil {
		return client.PagesGrantSubject{}, "", candidatesError
	}
	matches := map[string]string{}
	for _, role := range candidates.Roles {
		if strings.EqualFold(role.Name, name) {
			matches[role.Role] = role.Name
		}
	}
	// The share box finds a custom role by its slug too but answers only its
	// id and name, and keeps five: roles that came back with none of that
	// name may hold the slug, or have left the exact one out. The role list
	// carries every role's slug.
	if len(matches) == 0 && len(candidates.Roles) > 0 {
		roles, rolesError := apiClient.ListOrganisationRoles(ctx)
		if rolesError != nil {
			found := make([]string, 0, len(candidates.Roles))
			for _, role := range candidates.Roles {
				found = append(found, role.Name+": "+role.Role)
			}
			return client.PagesGrantSubject{}, "", &pagesSubjectUsageError{fmt.Sprintf(
				"no role found is named %q, and the organisation's role list, which says their slugs, could not be read (%v): name the role by its id (%s)",
				name, rolesError, strings.Join(found, ", "))}
		}
		for _, role := range roles {
			if strings.EqualFold(role.Name, name) || strings.EqualFold(role.Slug, name) {
				identifier := role.ID
				if role.IsBuiltin {
					identifier = role.Slug
				}
				matches[identifier] = role.Name
			}
		}
	}
	switch len(matches) {
	case 0:
		return client.PagesGrantSubject{}, "", &pagesSubjectNotFoundError{message: fmt.Sprintf(
			"your organisation has no role named %q; 'ankra org roles' lists the built-in ones", name)}
	case 1:
		for identifier, roleName := range matches {
			return client.PagesGrantSubject{Kind: client.PagesGrantRole, Role: identifier}, "role " + roleName, nil
		}
	}
	identifiers := make([]string, 0, len(matches))
	for identifier := range matches {
		identifiers = append(identifiers, identifier)
	}
	sort.Strings(identifiers)
	return client.PagesGrantSubject{}, "", &pagesSubjectUsageError{fmt.Sprintf(
		"more than one role is named %q: name it by its id (%s)", name, strings.Join(identifiers, ", "))}
}

func resolvePagesShareProject(ctx context.Context, name string) (client.PagesGrantSubject, string, error) {
	if isPagesUUID(name) {
		return client.PagesGrantSubject{Kind: client.PagesGrantProject, ProjectID: strings.ToLower(name)},
			"project " + name, nil
	}
	projects, projectsError := apiClient.ListProjects()
	if projectsError != nil {
		return client.PagesGrantSubject{}, "", fmt.Errorf("reading your projects to find %q: %w", name, projectsError)
	}
	var matches []client.ProjectSummary
	for _, project := range projects {
		if strings.EqualFold(project.Name, name) {
			matches = append(matches, project)
		}
	}
	switch len(matches) {
	case 0:
		return client.PagesGrantSubject{}, "", &pagesSubjectNotFoundError{message: fmt.Sprintf(
			"no project named %q can be shared with by you; 'ankra project list' lists the projects you reach", name)}
	case 1:
		return client.PagesGrantSubject{Kind: client.PagesGrantProject, ProjectID: matches[0].ID},
			"project " + matches[0].Name, nil
	}
	ids := make([]string, 0, len(matches))
	for _, project := range matches {
		ids = append(ids, project.ID)
	}
	return client.PagesGrantSubject{}, "", &pagesSubjectUsageError{fmt.Sprintf(
		"more than one project is named %q: name it by its id (%s)", name, strings.Join(ids, ", "))}
}

// isPagesUUID reports whether text is a uuid, which names a custom role or a
// project directly.
func isPagesUUID(text string) bool {
	return pagesUUIDPattern.MatchString(text)
}

var pagesUUIDPattern = regexp.MustCompile(`^(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// pagesGrantSubjectMatches reports whether a grant's subject id or name is
// the name an argument gives. A member's sign-in user id and address are
// compared with their case: the platform keeps both as they are, and two
// accounts can hold one address in two cases. Anything else is compared
// without case.
func pagesGrantSubjectMatches(kind string, subjectID string, grantName string, name string) bool {
	if kind == client.PagesGrantMember {
		if subjectID == name {
			return true
		}
		if strings.Contains(name, "@") {
			return grantName != "" && grantName == name
		}
		return grantName != "" && strings.EqualFold(grantName, name)
	}
	return strings.EqualFold(subjectID, name) || (grantName != "" && strings.EqualFold(grantName, name))
}

// findPagesGrant finds the site's grant a subject argument names: a grant id,
// a grant whose subject's id or name is the argument, or, for an address or
// a role or project name the grants do not show, the subject the share
// candidates resolve it to.
func findPagesGrant(ctx context.Context, grants []client.PagesGrant, argument string) (client.PagesGrant, error) {
	for _, grant := range grants {
		if strings.EqualFold(grant.ID, argument) {
			return grant, nil
		}
	}
	kind, name, splitError := splitPagesSubject(argument)
	if splitError != nil {
		return client.PagesGrant{}, splitError
	}
	var matches []client.PagesGrant
	for _, grant := range grants {
		if grant.Kind != kind {
			continue
		}
		subjectID := map[string]string{client.PagesGrantMember: grant.UserID, client.PagesGrantRole: grant.Role,
			client.PagesGrantProject: grant.ProjectID, client.PagesGrantGroup: grant.Group,
			client.PagesGrantGuest: grant.Email, client.PagesGrantDomain: grant.Domain}[kind]
		if pagesGrantSubjectMatches(kind, subjectID, grant.Name, name) {
			matches = append(matches, grant)
		}
	}
	// A guest typed as a plain address: removing a grant opens nothing, so
	// the guest's grant is found without guest: in front, when no member's
	// grant has the address.
	if len(matches) == 0 && kind == client.PagesGrantMember && strings.Contains(name, "@") {
		for _, grant := range grants {
			if grant.Kind == client.PagesGrantGuest && strings.EqualFold(grant.Email, name) {
				matches = append(matches, grant)
			}
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return client.PagesGrant{}, &pagesSubjectUsageError{fmt.Sprintf(
			"more than one grant matches %q: name the grant by its id, as 'ankra pages sharing <site> -o json' lists it", argument)}
	}
	subject, _, resolveError := resolvePagesShareSubject(ctx, argument)
	var notFound *pagesSubjectNotFoundError
	if errors.As(resolveError, &notFound) && notFound.inactiveMemberStatus != "" {
		return client.PagesGrant{}, &pagesSubjectNotFoundError{message: fmt.Sprintf(
			"member %s is no longer an active member of your organisation (%s), so their grant is not found by member: remove it by its grant id, as 'ankra pages sharing <site> -o json' lists it",
			name, notFound.inactiveMemberStatus)}
	}
	if errors.As(resolveError, &notFound) {
		return client.PagesGrant{}, &pagesSubjectNotFoundError{message: fmt.Sprintf(
			"the site is not shared with %s; 'ankra pages sharing <site>' lists its grants", name)}
	}
	if resolveError != nil {
		return client.PagesGrant{}, resolveError
	}
	for _, grant := range grants {
		if grant.Kind == subject.Kind && grant.UserID == subject.UserID && grant.Role == subject.Role &&
			grant.ProjectID == subject.ProjectID && grant.Group == subject.Group &&
			strings.EqualFold(grant.Email, subject.Email) && strings.EqualFold(grant.Domain, subject.Domain) {
			return grant, nil
		}
	}
	return client.PagesGrant{}, &pagesSubjectNotFoundError{message: fmt.Sprintf(
		"the site is not shared with %s; 'ankra pages sharing <site>' lists its grants", name)}
}

func init() {
	registerStructuredOutputFlags(pagesShareCmd, pagesSharingCmd)
	pagesShareCmd.Flags().String("until", "",
		"When the grants end: a date (through that day) or an RFC 3339 time; default never, and required for a guest or a domain")
	pagesShareCmd.Flags().Bool("yes", false, "Skip the question before sharing with guests or a domain")
	pagesUnshareCmd.Flags().Bool("yes", false, "Skip the question before unsharing")
	pagesSharingCmd.Flags().Int("history", pagesSharingHistoryDefault, "How many History lines to print (0 to 100)")
	pagesCmd.AddCommand(pagesShareCmd, pagesUnshareCmd, pagesSharingCmd)
}
