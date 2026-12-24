package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// The values the who rules take.
const (
	pagesRuleWhoPublishers = "publishers"
	pagesRuleWhoAdmins     = "admins"
	pagesRuleWhoNobody     = "nobody"
)

const pagesRulesTable = `  public_by           who may open a site to anyone, with the link or a
                      password: publishers, admins or nobody
  guests_by           who may add guests: publishers, admins or nobody
  guest_domains       where guests may come from: a comma-separated list
                      of domains, or '' for any address
  guest_longest_days  the longest a guest keeps access: 30 or 90
  unhold_by           who may put a version with a secret live:
                      publishers, admins or nobody
  networks            the networks every site opens from: a
                      comma-separated list of CIDR ranges, or '' for
                      anywhere
  default_audience    who can open a new site: organisation or named

publishers is anyone who can deploy the site; admins is the organisation's
owners and admins. Releasing a held version always needs security.manage,
so for unhold_by publishers is anyone whose role manages security, admins
asks that they are an owner or admin too, and nobody refuses everyone,
owners included.`

var pagesRulesCmd = &cobra.Command{
	Use:   "rules",
	Short: "Show the organisation's Pages rules, what breaks them and the latest changes",
	Long: `Show the organisation's Pages rules: one rule set for every site of the
organisation. It also lists what breaks the rules as they stand (a site open
to anyone while the rules let nobody open one, a guest the rules no longer
allow), the sites nobody can open because their own networks ('ankra pages
networks') share no address with the rule's, and the latest five changes,
each with the id 'ankra pages rules undo' takes.

` + pagesRulesTable + `

Until an owner or admin saves the first change, the rules are the defaults
and no site is held to them, except that the three guest rules hold every
guest from the start. A tighter rule closes nothing by itself: it is
checked when a site is opened or shared from then on, and what already
breaks it is listed here to fix.

Change a rule with 'ankra pages rules set'. Reading needs the permission to
read the organisation's sites.`,
	Example: `  ankra pages rules
  ankra pages rules -o json`,
	Args: cobra.NoArgs,
	RunE: runPagesRules,
}

var pagesRulesSetCmd = &cobra.Command{
	Use:   "set <rule> <value>",
	Short: "Change one of the organisation's Pages rules",
	Long: `Change one of the organisation's Pages rules. Each change is one rule, from
one value to another, recorded with who made it, and can be put back with
'ankra pages rules undo'.

` + pagesRulesTable + `

Before it changes anything the command shows the change, every site and
guest the new value would break, and every member it would stop from
putting a held version live, and asks; --yes skips the question, and a run
with no terminal needs it. --dry-run shows the same and changes nothing.
Saving the first rule of any key puts every rule in force, unhold_by's
default (admins) included, so that change lists the members whose role
manages security and who are not owners or admins.
A tighter rule closes nothing by itself: fix what it lists, for example with
'ankra pages access <site> organisation'.

Changing the rules needs owner or admin, held organisation-wide (a member or
token held to one project is refused).`,
	Example: `  ankra pages rules set public_by admins --dry-run
  ankra pages rules set public_by nobody --yes
  ankra pages rules set guest_longest_days 30
  ankra pages rules set networks 203.0.113.0/24,198.51.100.0/24
  ankra pages rules set networks ''
  ankra pages rules set default_audience named`,
	Args: cobra.ExactArgs(2),
	RunE: runPagesRulesSet,
}

var pagesRulesUndoCmd = &cobra.Command{
	Use:   "undo <change>",
	Short: "Put back the value a rule change replaced",
	Long: `Undo a change to the organisation's Pages rules: the rule goes back to the
value the change replaced, as a new change of its own. Name the change by
the id 'ankra pages rules' lists (or a unique start of it).

Only the latest change of a rule can be undone, and only once: a change
another change of the same rule came after is refused, so the later change
keeps its own Undo. The command shows what the Undo changes and breaks and
asks; --yes skips the question, and a run with no terminal needs it.

Needs owner or admin, held organisation-wide.`,
	Example: `  ankra pages rules undo 0b7c4d91
  ankra pages rules undo 0b7c4d91-5f6a-4b8c-9d0e-1f2a3b4c5d6e --yes`,
	Args: cobra.ExactArgs(1),
	RunE: runPagesRulesUndo,
}

func runPagesRules(cmd *cobra.Command, _ []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	answer, rulesError := apiClient.GetPagesRules(ctx)
	if rulesError != nil {
		return pagesError("show the Pages rules", "", rulesError)
	}
	if written, renderError := renderStructured(cmd, answer); written || renderError != nil {
		return renderError
	}
	renderPagesRules(cmd.OutOrStdout(), answer)
	return nil
}

func runPagesRulesSet(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	key, keyError := parsePagesRuleKey(args[0])
	if keyError != nil {
		return withExitCode(exitUsage, keyError)
	}
	value, valueError := parsePagesRuleValue(key, args[1])
	if valueError != nil {
		return withExitCode(exitUsage, valueError)
	}
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	return changePagesRule(cmd, "change the Pages rule "+key, client.PagesRuleRequest{Key: key, Value: value}, dryRun)
}

func runPagesRulesUndo(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	reference := strings.ToLower(strings.TrimSpace(args[0]))
	if reference == "" {
		return withExitCode(exitUsage, fmt.Errorf("name the change to undo by its id, as 'ankra pages rules' lists it"))
	}
	action := "undo the Pages rule change " + reference
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	answer, rulesError := apiClient.GetPagesRules(ctx)
	if rulesError != nil {
		return pagesError(action, "", rulesError)
	}
	var matches []client.PagesRuleChange
	for _, change := range answer.Changes {
		if strings.HasPrefix(strings.ToLower(change.ID), reference) {
			matches = append(matches, change)
		}
	}
	switch {
	case len(matches) == 0:
		return withExitCode(exitNotFound, fmt.Errorf(
			"%s: no change with that id is among the latest five changes 'ankra pages rules' lists, and only the latest change of a rule can be undone", action))
	case len(matches) > 1:
		return withExitCode(exitUsage, fmt.Errorf("%s: more than one change starts with %q; give more of its id", action, reference))
	}
	undone := matches[0]
	if undone.IsUndone {
		return withExitCode(exitUsage, fmt.Errorf("%s: that change was undone already", action))
	}
	for _, later := range answer.Changes {
		if later.Key == undone.Key && later.Version > undone.Version {
			return withExitCode(exitUsage, fmt.Errorf(
				"%s: a later change of %s came after it (%s, %s to %s); only the latest change of a rule can be undone",
				action, undone.Key, later.ID, later.FromWords, later.ToWords))
		}
	}
	if len(undone.From) == 0 {
		return fmt.Errorf("%s: the platform did not say what the change replaced, so it cannot be put back", action)
	}
	return changePagesRule(cmd, action, client.PagesRuleRequest{Key: undone.Key, Value: undone.From, Undoes: undone.ID},
		false)
}

// changePagesRule makes one rule change against the rules' current version:
// a dry run first, which shows the change and what it would break, then,
// unless dryRun, the question and the change itself under the same version,
// so a change someone else made in between is refused as stale rather than
// overwritten.
func changePagesRule(cmd *cobra.Command, action string, request client.PagesRuleRequest, dryRun bool) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	current, rulesError := apiClient.GetPagesRules(ctx)
	if rulesError != nil {
		return pagesError(action, "", rulesError)
	}
	request.ExpectedVersion = current.Version
	trial := request
	trial.DryRun = true
	preview, previewError := apiClient.SetPagesRule(ctx, trial)
	if previewError != nil {
		return pagesError(action, "", previewError)
	}
	out := cmd.OutOrStdout()
	// A platform that holds releasing to unhold_by lists who a change stops
	// (an empty list on a read), and says when it could not read them
	// (releasers_unknown). A list it leaves out, or sends as null, after a
	// read that listed them is not known either. Only a change of unhold_by,
	// or the first rule saved, can stop anybody.
	actsOnUnholdBy := current.Breaking.Releasers != nil || preview.Breaking.Releasers != nil
	canStopReleasing := request.Key == client.PagesRuleUnholdBy || !current.InForce
	isPreviewUnread := preview.Breaking.ReleasersUnknown ||
		(actsOnUnholdBy && canStopReleasing && preview.Breaking.Releasers == nil)
	if preview.Change == nil {
		// Nothing changes. Without --dry-run the answer is the rules as they
		// stand, not the dry run that found it out.
		answered := preview
		if !dryRun {
			answered = current
		}
		if written, renderError := renderStructured(cmd, answered); written || renderError != nil {
			return renderError
		}
		_, _ = fmt.Fprintf(out, "The rule %s is %s already; nothing was changed.\n", request.Key,
			pagesRuleValueWords(request.Key, preview.Rules))
		return nil
	}
	if dryRun {
		if written, renderError := renderStructured(cmd, preview); written || renderError != nil {
			return renderError
		}
		_, _ = fmt.Fprintf(out, "Dry run, nothing was changed. %s.\n", pagesRuleChangeSentence(*preview.Change))
		renderPagesBreaking(out, preview.Breaking, "With this change, these would break the rules:", isPreviewUnread)
		return nil
	}
	consequence := pagesRuleChangeSentence(*preview.Change) + " for every site of the organisation."
	if breaking := pagesBreakingCount(preview.Breaking); breaking > 0 {
		consequence += fmt.Sprintf(" %d site(s) or guest(s) would break the rules, and stay as they are until you change them (see --dry-run).", breaking)
	}
	if closed := pagesClosedSentence(newlyClosedSites(current.Breaking, preview.Breaking)); closed != "" {
		consequence += " " + closed
	}
	if releasers := pagesReleasersSentence(preview.Breaking, "could no longer"); releasers != "" {
		consequence += " " + releasers
	} else if isPreviewUnread {
		consequence += " " + pagesReleasersUnread
	}
	if confirmError := confirmOrganisationChange(cmd, consequence); confirmError != nil {
		return confirmError
	}
	writeContext, cancelWrite := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancelWrite()
	answer, setError := apiClient.SetPagesRule(writeContext, request)
	if setError != nil {
		return pagesError(action, "", setError)
	}
	if written, renderError := renderStructured(cmd, answer); written || renderError != nil {
		return renderError
	}
	if answer.Change == nil {
		_, _ = fmt.Fprintf(out, "The rule %s is %s already; nothing was changed.\n", request.Key,
			pagesRuleValueWords(request.Key, answer.Rules))
		return nil
	}
	_, _ = fmt.Fprintf(out, "%s (version %d).\n", pagesRuleChangeSentence(*answer.Change), answer.Version)
	if answer.Change.ID != "" {
		_, _ = fmt.Fprintf(out, "Undo it with: ankra pages rules undo %s\n", answer.Change.ID)
	}
	// A saved change's answer may not know whom it stopped, after the
	// question named them: that is said, never "nothing breaks".
	isSavedUnread := answer.Breaking.ReleasersUnknown || (actsOnUnholdBy && answer.Breaking.Releasers == nil &&
		(canStopReleasing || pagesReleasersCount(preview.Breaking) > 0))
	renderPagesBreaking(out, answer.Breaking, "These break the rules now, and stay as they are until you change them:",
		isSavedUnread)
	return nil
}

// parsePagesRuleKey answers the platform's name for a rule a person typed;
// dashes are taken for underscores.
func parsePagesRuleKey(raw string) (string, error) {
	key := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(raw)), "-", "_")
	for _, known := range client.PagesRuleKeys {
		if key == known {
			return key, nil
		}
	}
	return "", fmt.Errorf("%q is not a Pages rule: use %s", raw, strings.Join(client.PagesRuleKeys, ", "))
}

// parsePagesRuleValue answers a rule's value as the platform takes it: a
// string, a number or a list. The platform checks the value itself; this
// only gives it its shape.
func parsePagesRuleValue(key string, raw string) (json.RawMessage, error) {
	raw = strings.TrimSpace(raw)
	var value any
	switch key {
	case client.PagesRulePublicBy, client.PagesRuleGuestsBy, client.PagesRuleUnholdBy:
		who := strings.ToLower(raw)
		if who != pagesRuleWhoPublishers && who != pagesRuleWhoAdmins && who != pagesRuleWhoNobody {
			return nil, fmt.Errorf("%s takes publishers, admins or nobody, not %q", key, raw)
		}
		value = who
	case client.PagesRuleGuestLongestDays:
		days, parseError := strconv.Atoi(strings.TrimSuffix(strings.ToLower(raw), "d"))
		if parseError != nil {
			return nil, fmt.Errorf("%s takes a number of days (30 or 90), not %q", key, raw)
		}
		value = days
	case client.PagesRuleDefaultAudience:
		audience := strings.ToLower(raw)
		if audience == "organization" {
			audience = client.PagesAccessOrganisation
		}
		if audience != client.PagesAccessOrganisation && audience != client.PagesAccessNamed {
			return nil, fmt.Errorf("%s takes organisation or named, not %q", key, raw)
		}
		value = audience
	case client.PagesRuleGuestDomains, client.PagesRuleNetworks:
		entries := []string{}
		for _, entry := range strings.Split(raw, ",") {
			if entry = strings.TrimSpace(entry); entry != "" {
				entries = append(entries, entry)
			}
		}
		value = entries
	}
	encoded, _ := json.Marshal(value)
	return encoded, nil
}

func pagesRuleChangeSentence(change client.PagesRuleChange) string {
	text := change.Text
	if text == "" {
		text = "Changed " + change.Key
	}
	return fmt.Sprintf("%s: from %s to %s", text, pagesDashIfEmpty(change.FromWords), pagesDashIfEmpty(change.ToWords))
}

func pagesBreakingCount(breaking client.PagesRulesBreaking) int {
	return len(breaking.Sites) + len(breaking.Guests)
}

// pagesReleasersShown is how many members a question names before it says
// how many more there are.
const pagesReleasersShown = 10

// pagesReleaserName is a member as the platform names them to the caller.
func pagesReleaserName(releaser client.PagesBreakingReleaser) string {
	if releaser.Member.Name != "" {
		return releaser.Member.Name
	}
	return "a member Ankra does not name to you"
}

// pagesReleasersCount is how many members a change stops from putting a held
// version live: those listed and those the platform left out of the list.
// Unknown counts none, since the empty list then says nothing about them.
func pagesReleasersCount(breaking client.PagesRulesBreaking) int {
	if breaking.ReleasersUnknown {
		return 0
	}
	return len(breaking.Releasers) + breaking.ReleasersLeftOut
}

// pagesReleasersUnread says that the platform, which holds releasing to
// unhold_by, did not say whom the change stops.
const pagesReleasersUnread = "Ankra could not read which members this change stops from putting a held version live."

// pagesReleasersSentence says how many members a change stops from putting
// a held version live, and names them; empty when it stops none.
func pagesReleasersSentence(breaking client.PagesRulesBreaking, verb string) string {
	releasers, total := breaking.Releasers, pagesReleasersCount(breaking)
	if total == 0 {
		return ""
	}
	names := make([]string, 0, pagesReleasersShown)
	for index, releaser := range releasers {
		if index == pagesReleasersShown {
			break
		}
		names = append(names, pagesReleaserName(releaser))
	}
	if more := total - len(names); more > 0 {
		names = append(names, fmt.Sprintf("and %d more", more))
	}
	return fmt.Sprintf("%d member(s) %s put a held version live: %s.", total, verb, strings.Join(names, ", "))
}

// renderPagesBreaking lists what breaks the rules under heading, then the
// members a change stops from releasing; releasersUnread says the platform
// did not say whom, which is said in place of "nothing breaks".
func renderPagesBreaking(out io.Writer, breaking client.PagesRulesBreaking, heading string, releasersUnread bool) {
	if pagesBreakingCount(breaking) == 0 && len(breaking.ClosedSites) == 0 && pagesReleasersCount(breaking) == 0 &&
		!releasersUnread {
		_, _ = fmt.Fprintln(out, "Nothing breaks the rules.")
		return
	}
	defer func() {
		renderPagesClosedSites(out, breaking)
		if releasersUnread {
			_, _ = fmt.Fprintln(out, pagesReleasersUnread)
			return
		}
		renderPagesReleasers(out, breaking)
	}()
	if pagesBreakingCount(breaking) == 0 {
		return
	}
	_, _ = fmt.Fprintln(out, heading)
	for _, site := range breaking.Sites {
		audience := site.Audience
		if audience == "" {
			audience = "unknown"
		}
		_, _ = fmt.Fprintf(out, "  - site %s (%s): %s; close it with 'ankra pages access %s organisation'\n", site.Name,
			audience, site.Why, site.Name)
	}
	for _, guest := range breaking.Guests {
		_, _ = fmt.Fprintf(out, "  - %s %s on site %s: %s\n", guest.Kind, guest.Subject, guest.Site, guest.Why)
	}
}

// renderPagesClosedSites lists the sites nobody can open, because their own
// networks share no address with the networks the rules allow.
func renderPagesClosedSites(out io.Writer, breaking client.PagesRulesBreaking) {
	if len(breaking.ClosedSites) == 0 {
		return
	}
	_, _ = fmt.Fprintf(out, "%d site(s) nobody can open, because no address is in both their own networks and the rule's:\n",
		len(breaking.ClosedSites))
	for _, site := range breaking.ClosedSites {
		_, _ = fmt.Fprintf(out, "  - site %s opens only from %s; change its list with 'ankra pages networks %s'\n", site.Name,
			pagesNetworksWords(site.AllowedNetworks), site.Name)
	}
}

// newlyClosedSites are the sites a change would leave open to nobody that the
// rules in force do not: a site that is closed already is closed whatever rule
// changes, and this change is not why.
func newlyClosedSites(before client.PagesRulesBreaking, after client.PagesRulesBreaking) []client.PagesClosedSite {
	closed := []client.PagesClosedSite{}
	for _, site := range after.ClosedSites {
		if !slices.ContainsFunc(before.ClosedSites, func(one client.PagesClosedSite) bool { return one.Name == site.Name }) {
			closed = append(closed, site)
		}
	}
	return closed
}

// pagesClosedSentence says which sites a change leaves open to nobody, the
// first pagesReleasersShown by name; empty when there are none.
func pagesClosedSentence(closed []client.PagesClosedSite) string {
	if len(closed) == 0 {
		return ""
	}
	names := []string{}
	for _, site := range closed[:min(len(closed), pagesReleasersShown)] {
		names = append(names, site.Name)
	}
	if more := len(closed) - len(names); more > 0 {
		names = append(names, fmt.Sprintf("and %d more", more))
	}
	return fmt.Sprintf("%d site(s) list networks of their own that share no address with these, so nobody could open them: %s.",
		len(closed), strings.Join(names, ", "))
}

// renderPagesReleasers lists the members a change stops from putting a held
// version live, with how many there are.
func renderPagesReleasers(out io.Writer, breaking client.PagesRulesBreaking) {
	total := pagesReleasersCount(breaking)
	if total == 0 {
		return
	}
	_, _ = fmt.Fprintf(out, "%d member(s) could no longer put a held version live:\n", total)
	defer func() {
		if more := total - len(breaking.Releasers); more > 0 {
			_, _ = fmt.Fprintf(out, "  - and %d more\n", more)
		}
	}()
	for _, releaser := range breaking.Releasers {
		why := releaser.Why
		if why == "" {
			why = "the rules would refuse them"
		}
		_, _ = fmt.Fprintf(out, "  - %s: %s\n", pagesReleaserName(releaser), why)
	}
}

// pagesWhoWords says a who rule's value as the Rules page does.
func pagesWhoWords(who string) string {
	switch who {
	case pagesRuleWhoPublishers:
		return "Anyone who can publish"
	case pagesRuleWhoAdmins:
		return "Owners and admins"
	case pagesRuleWhoNobody:
		return "Nobody"
	}
	return who
}

// pagesRuleValueWords says the current value of one rule in words.
func pagesRuleValueWords(key string, rules client.PagesRules) string {
	switch key {
	case client.PagesRulePublicBy:
		return pagesWhoWords(rules.PublicBy)
	case client.PagesRuleGuestsBy:
		return pagesWhoWords(rules.GuestsBy)
	case client.PagesRuleUnholdBy:
		return pagesWhoWords(rules.UnholdBy)
	case client.PagesRuleGuestLongestDays:
		return fmt.Sprintf("%d days", rules.GuestLongestDays)
	case client.PagesRuleDefaultAudience:
		switch rules.DefaultAudience {
		case client.PagesAccessOrganisation:
			return "Everyone in the organisation"
		case client.PagesAccessNamed:
			return "Only people you add"
		}
		return rules.DefaultAudience
	case client.PagesRuleGuestDomains:
		if len(rules.GuestDomains) == 0 {
			return "Any address"
		}
		return strings.Join(rules.GuestDomains, ", ")
	case client.PagesRuleNetworks:
		if len(rules.Networks) == 0 {
			return "Anywhere"
		}
		return strings.Join(rules.Networks, ", ")
	}
	return ""
}

// pagesRuleQuestions is what each rule decides, as the rules table says it.
var pagesRuleQuestions = map[string]string{
	client.PagesRulePublicBy:         "Who may open a site to anyone",
	client.PagesRuleGuestsBy:         "Who may add guests",
	client.PagesRuleGuestDomains:     "Where guests may come from",
	client.PagesRuleGuestLongestDays: "The longest a guest keeps access",
	client.PagesRuleUnholdBy:         "Who may put a version with a secret live",
	client.PagesRuleNetworks:         "The networks every site opens from",
	client.PagesRuleDefaultAudience:  "Who can open a new site",
}

func renderPagesRules(out io.Writer, answer *client.PagesRulesAnswer) {
	if answer.InForce {
		updated := ""
		if answer.UpdatedAt != nil {
			updated = ", changed " + pagesTimestamp(*answer.UpdatedAt)
		}
		_, _ = fmt.Fprintf(out, "Pages rules (version %d%s), in force for every site of the organisation:\n",
			answer.Version, updated)
	} else {
		_, _ = fmt.Fprintln(out, "Pages rules: the defaults. No site is held to them until an owner or admin saves the first change.")
	}
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"RULE", "VALUE", "DECIDES"})
	for _, key := range client.PagesRuleKeys {
		writer.AppendRow(table.Row{key, pagesRuleValueWords(key, answer.Rules), pagesRuleQuestions[key]})
	}
	writer.Render()
	_, _ = fmt.Fprintln(out)
	renderPagesBreaking(out, answer.Breaking, "These break the rules, and stay as they are until you change them:", false)
	if len(answer.Changes) == 0 {
		return
	}
	changes := append([]client.PagesRuleChange(nil), answer.Changes...)
	sort.SliceStable(changes, func(left, right int) bool { return changes[left].Version > changes[right].Version })
	_, _ = fmt.Fprintln(out, "\nLatest changes, newest first:")
	changeTable := table.NewWriter()
	changeTable.SetOutputMirror(out)
	changeTable.SetStyle(table.StyleRounded)
	changeTable.AppendHeader(table.Row{"ID", "WHEN", "WHO", "CHANGE"})
	for _, change := range changes {
		sentence := pagesRuleChangeSentence(change)
		if change.IsUndone {
			sentence += " (undone)"
		}
		changeTable.AppendRow(table.Row{change.ID, pagesTimestamp(change.At), pagesDashIfEmpty(change.Actor), sentence})
	}
	changeTable.Render()
	_, _ = fmt.Fprintln(out, "Put a change back with 'ankra pages rules undo <id>'.")
}

func init() {
	registerStructuredOutputFlags(pagesRulesCmd, pagesRulesSetCmd, pagesRulesUndoCmd)
	pagesRulesSetCmd.Flags().Bool("dry-run", false, "Show the change and what it would break, and change nothing")
	pagesRulesSetCmd.Flags().Bool("yes", false, "Skip the question before changing the rule")
	pagesRulesUndoCmd.Flags().Bool("yes", false, "Skip the question before undoing the change")
	pagesRulesCmd.AddCommand(pagesRulesSetCmd, pagesRulesUndoCmd)
	pagesCmd.AddCommand(pagesRulesCmd)
}
