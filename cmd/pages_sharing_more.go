package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

func newPagesHistoryCommand() *cobra.Command {
	historyCommand := newOperationCommand(operationCommand{
		use:       "history <site>",
		short:     "Show everything that was done to a site, newest first",
		example:   "  ankra pages history handbook\n  ankra pages history handbook --limit 100 -o json",
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			limit, cursor := pagesPageFlags(command)
			document, readError := apiClient.ListPagesSiteHistory(command.Context(), arguments[0], limit, cursor)
			if readError != nil {
				return nil, pagesError("read the History of site "+arguments[0], arguments[0], readError)
			}
			return document, nil
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var history client.PagesSiteHistory
			if decodeError := decodeDocument(document, &history); decodeError != nil {
				return decodeError
			}
			if len(history.Items) == 0 && stringValue(history.NextCursor) == "" {
				_, _ = fmt.Fprintln(out, "Nothing recorded yet.")
				return nil
			}
			rows := make([]table.Row, 0, len(history.Items))
			for _, item := range history.Items {
				rows = append(rows, table.Row{pagesTimestamp(item.At), pagesPublisherName(item.Actor), pagesHistoryWhat(item)})
			}
			if len(rows) > 0 {
				renderRoundedTable(out, table.Row{"When", "Who", "What"}, rows)
			}
			printPagesNextCursor(out, history.NextCursor)
			return nil
		},
	})
	registerPagesPageFlags(historyCommand)
	return historyCommand
}

// pagesAsk is one person who waits to be let in. Its name and note are their
// own words, so both are printed as terminal-safe text beside the address.
type pagesAsk struct {
	ID           string     `json:"id"`
	Kind         string     `json:"kind"`
	Email        string     `json:"email"`
	Name         string     `json:"name"`
	Note         string     `json:"note"`
	CreatedAt    time.Time  `json:"created_at"`
	LetInUntil   *time.Time `json:"let_in_until"`
	LetInRefusal *struct {
		Message string `json:"message"`
	} `json:"let_in_refusal"`
}

func (ask pagesAsk) who() string {
	who := pagesTerminalText(ask.Email)
	if ask.Name != "" && ask.Name != ask.Email {
		who = strings.TrimSpace(fmt.Sprintf("%s (says they are %q)", who, ask.Name))
	}
	return orDash(who)
}

func readPagesAsks(command *cobra.Command, siteName string) (json.RawMessage, []pagesAsk, error) {
	document, readError := apiClient.GetPagesSharingDocument(command.Context(), siteName)
	if readError != nil {
		return nil, nil, pagesError("read who asks for site "+siteName, siteName, readError)
	}
	var sharing struct {
		Asks json.RawMessage `json:"asks"`
	}
	if decodeError := decodeDocument(document, &sharing); decodeError != nil {
		return nil, nil, decodeError
	}
	if len(sharing.Asks) == 0 {
		return nil, nil, errors.New("this Ankra platform does not say who asks to open a site yet")
	}
	var asks []pagesAsk
	if decodeError := decodeDocument(sharing.Asks, &asks); decodeError != nil {
		return nil, nil, decodeError
	}
	return sharing.Asks, asks, nil
}

func newPagesAsksCommand() *cobra.Command {
	asksCommand := &cobra.Command{
		Use:     "asks",
		Aliases: []string{"ask"},
		Short:   "Let in or turn down the people who ask to open a site",
		Example: `  ankra pages asks list handbook
  ankra pages asks let-in handbook <ask-id> --until 2027-01-31
  ankra pages asks turn-down handbook <ask-id>`,
	}
	asksCommand.AddCommand(newPagesAsksListCommand(), newPagesAsksLetInCommand(), newPagesAsksTurnDownCommand())
	return asksCommand
}

func newPagesAsksListCommand() *cobra.Command {
	return newOperationCommand(operationCommand{
		use:     "list <site>",
		aliases: []string{"ls"},
		short:   "List who waits to be let in to a site",
		long: `List who waits to be let in to a site, oldest first. The name and the note are
the person's own words, and anyone can claim any name: go by the address.`,
		example:   "  ankra pages asks list handbook",
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			document, _, readError := readPagesAsks(command, arguments[0])
			return document, readError
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var asks []pagesAsk
			if decodeError := decodeDocument(document, &asks); decodeError != nil {
				return decodeError
			}
			if len(asks) == 0 {
				_, _ = fmt.Fprintln(out, "Nobody waits to be let in.")
				return nil
			}
			rows := make([]table.Row, 0, len(asks))
			for _, ask := range asks {
				until := pagesOutsideMoment(ask.LetInUntil, "-")
				if ask.LetInRefusal != nil {
					until = "you cannot: " + ask.LetInRefusal.Message
				}
				rows = append(rows, table.Row{ask.who(), strings.ReplaceAll(ask.Kind, "_", " "), orDash(pagesTerminalText(ask.Note)), pagesTimestamp(ask.CreatedAt), until, ask.ID})
			}
			renderRoundedTable(out, table.Row{"Who", "Asks for", "Note", "Asked", "Let in until", "Ask ID"}, rows)
			return nil
		},
	})
}

func newPagesAsksLetInCommand() *cobra.Command {
	letInCommand := newOperationCommand(operationCommand{
		use:   "let-in <site> <ask-id>",
		short: "Let in someone who asked to open a site",
		long: `Let in someone who asked to open a site. Without --until they get the end that
'ankra pages asks list' shows. They are told by email. The command names the
address and asks first; --yes skips the question.`,
		example:   "  ankra pages asks let-in handbook 0b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e --until 2027-01-31",
		arguments: cobra.ExactArgs(2),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			endsAt, untilError := pagesUntilFlag(command, time.Now())
			if untilError != nil {
				return nil, untilError
			}
			ask, findError := findPagesAsk(command, arguments[0], arguments[1])
			if findError != nil {
				return nil, findError
			}
			until := "the end Ankra works out"
			if endsAt != nil {
				until = pagesTimestamp(*endsAt)
			} else if ask.LetInUntil != nil {
				until = pagesTimestamp(*ask.LetInUntil)
			}
			if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
				"%s will be able to open site %s until %s, and is told so by email.", ask.who(), arguments[0], until)); confirmError != nil {
				return nil, confirmError
			}
			action, check := "let someone in to site "+arguments[0], pagesHistoryCommandOf(arguments[0])
			document, letInError := apiClient.LetInPagesAsk(command.Context(), arguments[0], ask.ID, endsAt)
			if letInError != nil {
				return nil, pagesWriteError(action, check, arguments[0], letInError)
			}
			var letIn struct {
				Grant client.PagesGrant `json:"grant"`
			}
			return pagesWriteAnswer(document, action, check, &letIn, func() bool { return letIn.Grant.ID != "" })
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var result struct {
				Grant client.PagesGrant       `json:"grant"`
				Email *client.PagesShareEmail `json:"email"`
			}
			if decodeError := decodeDocument(document, &result); decodeError != nil {
				return decodeError
			}
			_, _ = fmt.Fprintf(out, "Let in: %s. Ends: %s.\n", pagesGrantLabel(result.Grant), pagesGrantEnds(result.Grant))
			if result.Email != nil {
				_, _ = fmt.Fprintln(out, result.Email.Message)
			}
			return nil
		},
	})
	letInCommand.Flags().String("until", "", "When their access ends: a date (through that day) or an RFC 3339 time")
	letInCommand.Flags().Bool("yes", false, "Skip the question before letting them in")
	return letInCommand
}

func findPagesAsk(command *cobra.Command, siteName string, askID string) (pagesAsk, error) {
	_, asks, readError := readPagesAsks(command, siteName)
	if readError != nil {
		return pagesAsk{}, readError
	}
	for _, ask := range asks {
		if strings.EqualFold(ask.ID, strings.TrimSpace(askID)) {
			return ask, nil
		}
	}
	return pagesAsk{}, withExitCode(exitNotFound, fmt.Errorf(
		"nobody waits for site %s with ask id %s; 'ankra pages asks list %s' lists them", siteName, askID, siteName))
}

func newPagesAsksTurnDownCommand() *cobra.Command {
	turnDownCommand := newOperationCommand(operationCommand{
		use:   "turn-down <site> (<ask-id>... | --all)",
		short: "Turn down people who asked to open a site",
		long: `Turn down people who asked to open a site: the asks you name, or everyone who
waits with --all. They are told by email unless you pass --no-email. The
command names who is turned down and asks first; --yes skips the question.`,
		example: `  ankra pages asks turn-down handbook 0b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e
  ankra pages asks turn-down handbook --all --no-email`,
		arguments: cobra.MinimumNArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			siteName, askIDs := arguments[0], arguments[1:]
			all, _ := command.Flags().GetBool("all")
			withoutEmail, _ := command.Flags().GetBool("no-email")
			if all == (len(askIDs) > 0) {
				return nil, withExitCode(exitUsage, errors.New("name the asks to turn down, or pass --all to turn everyone down"))
			}
			turningDown := []pagesAsk{}
			if all {
				_, asks, readError := readPagesAsks(command, siteName)
				if readError != nil {
					return nil, readError
				}
				if len(asks) == 0 {
					return json.RawMessage(`{"items":[]}`), nil
				}
				turningDown = asks
			}
			for _, askID := range askIDs {
				ask, findError := findPagesAsk(command, siteName, askID)
				if findError != nil {
					return nil, findError
				}
				turningDown = append(turningDown, ask)
			}
			names, identifiers := make([]string, 0, len(turningDown)), make([]string, 0, len(turningDown))
			for _, ask := range turningDown {
				names, identifiers = append(names, ask.who()), append(identifiers, ask.ID)
			}
			told := "They are told by email."
			if withoutEmail {
				told = "They are not told."
			}
			if confirmError := confirmOrganisationChange(command, fmt.Sprintf("Turn down for site %s: %s. %s",
				siteName, strings.Join(names, ", "), told)); confirmError != nil {
				return nil, confirmError
			}
			action, check := "turn down asks for site "+siteName, pagesHistoryCommandOf(siteName)
			document, turnDownError := apiClient.TurnDownPagesAsks(command.Context(), siteName, identifiers, !withoutEmail)
			if turnDownError != nil {
				return nil, pagesWriteError(action, check, siteName, turnDownError)
			}
			var turnedDown struct {
				Items []json.RawMessage `json:"items"`
			}
			return pagesWriteAnswer(document, action, check, &turnedDown, func() bool { return len(turnedDown.Items) > 0 })
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var result struct {
				Items []struct {
					AskID  string `json:"ask_id"`
					Result string `json:"result"`
					Email  *struct {
						Message string `json:"message"`
					} `json:"email"`
				} `json:"items"`
			}
			if decodeError := decodeDocument(document, &result); decodeError != nil {
				return decodeError
			}
			if len(result.Items) == 0 {
				_, _ = fmt.Fprintln(out, "Nobody waits to be let in.")
			}
			for _, item := range result.Items {
				_, _ = fmt.Fprintf(out, "%s: %s.", item.AskID, strings.ReplaceAll(item.Result, "_", " "))
				if item.Email != nil && item.Email.Message != "" {
					_, _ = fmt.Fprint(out, " "+item.Email.Message)
				}
				_, _ = fmt.Fprintln(out)
			}
			return nil
		},
	})
	turnDownCommand.Flags().Bool("all", false, "Turn down everyone who waits")
	turnDownCommand.Flags().Bool("no-email", false, "Do not tell them")
	turnDownCommand.Flags().Bool("yes", false, "Skip the question before turning them down")
	return turnDownCommand
}

const pagesGrantSubjectHelp = `<subject> is who the grant names, as 'ankra pages share' takes it, or a grant id
from 'ankra pages sharing <site> -o json'.`

func newPagesGrantsCommand() *cobra.Command {
	grantsCommand := &cobra.Command{
		Use:     "grants",
		Aliases: []string{"grant"},
		Short:   "Change a grant's end, send its email again or take it over",
		Long: `Change what a site is shared with, one grant at a time. 'ankra pages share' adds
a grant and 'ankra pages unshare' removes one.

` + pagesGrantSubjectHelp,
		Example: `  ankra pages grants set-end handbook guest:ada@example.com --until 2027-01-31
  ankra pages grants resend handbook guest:ada@example.com
  ankra pages grants take-over handbook guest:ada@example.com`,
	}
	grantsCommand.AddCommand(newPagesGrantsSetEndCommand(), newPagesGrantsResendCommand(), newPagesGrantsTakeOverCommand())
	return grantsCommand
}

// resolveOnePagesGrant finds the one grant a subject names. A person can be
// named by more than one, and then a grant id says which.
func resolveOnePagesGrant(command *cobra.Command, siteName string, argument string) (client.PagesGrant, error) {
	action := "find the grant on site " + siteName
	sharing, sharingError := apiClient.GetPagesSharing(command.Context(), siteName)
	if sharingError != nil {
		return client.PagesGrant{}, pagesError(action, siteName, sharingError)
	}
	argument = strings.TrimSpace(argument)
	address, isAddress := pagesUnshareAddress(sharing.Grants, argument)
	if !isAddress {
		grant, findError := findPagesGrant(command.Context(), sharing.Grants, argument)
		if findError != nil {
			return client.PagesGrant{}, pagesSubjectError(action, siteName, findError)
		}
		return grant, nil
	}
	grants, _, findError := findPagesPersonGrants(command.Context(), sharing.Grants, address)
	if findError != nil {
		return client.PagesGrant{}, pagesSubjectError(action, siteName, findError)
	}
	if len(grants) != 1 {
		identifiers := make([]string, 0, len(grants))
		for _, grant := range grants {
			identifiers = append(identifiers, grant.ID+" ("+grant.Kind+")")
		}
		return client.PagesGrant{}, withExitCode(exitUsage, fmt.Errorf("%s: %s has %d grants; name one by its id: %s",
			action, argument, len(grants), strings.Join(identifiers, ", ")))
	}
	return grants[0], nil
}

func newPagesGrantsSetEndCommand() *cobra.Command {
	setEndCommand := newOperationCommand(operationCommand{
		use:   "set-end <site> <subject>",
		short: "Change when a grant ends",
		long: `Change when a grant stops opening the site: --until a date or a time, or --never.
Your organisation's Pages rules can hold guests to an end.

` + pagesGrantSubjectHelp + `

The command says who it is about and asks first; --yes skips the question.`,
		example: `  ankra pages grants set-end handbook guest:ada@example.com --until 2027-01-31
  ankra pages grants set-end handbook role:viewer --never`,
		arguments: cobra.ExactArgs(2),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			never, _ := command.Flags().GetBool("never")
			if never == command.Flags().Changed("until") {
				return nil, withExitCode(exitUsage, errors.New("pass --until with a date, or --never"))
			}
			endsAt, untilError := pagesUntilFlag(command, time.Now())
			if untilError != nil {
				return nil, untilError
			}
			grant, findError := resolveOnePagesGrant(command, arguments[0], arguments[1])
			if findError != nil {
				return nil, findError
			}
			if confirmError := confirmOrganisationChange(command, fmt.Sprintf("The grant of site %s to %s ends: %s. It was: %s.",
				arguments[0], pagesGrantLabel(grant), pagesOutsideMoment(endsAt, "never"), pagesGrantEnds(grant))); confirmError != nil {
				return nil, confirmError
			}
			action, check := "change the end of a grant of site "+arguments[0], pagesHistoryCommandOf(arguments[0])
			document, changeError := apiClient.ChangePagesGrantEnd(command.Context(), arguments[0], grant.ID, endsAt)
			if changeError != nil {
				return nil, pagesWriteError(action, check, arguments[0], changeError)
			}
			var changed client.PagesGrant
			return pagesWriteAnswer(document, action, check, &changed, func() bool { return changed.ID != "" })
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var grant client.PagesGrant
			if decodeError := decodeDocument(document, &grant); decodeError != nil {
				return decodeError
			}
			_, _ = fmt.Fprintf(out, "The grant to %s ends: %s.\n", pagesGrantLabel(grant), pagesGrantEnds(grant))
			return nil
		},
	})
	setEndCommand.Flags().String("until", "", "When it ends: a date (through that day) or an RFC 3339 time")
	setEndCommand.Flags().Bool("never", false, "It never ends")
	setEndCommand.Flags().Bool("yes", false, "Skip the question before changing it")
	return setEndCommand
}

func newPagesGrantsResendCommand() *cobra.Command {
	return newOperationCommand(operationCommand{
		use:       "resend <site> <subject>",
		short:     "Send a member or guest the email with the site's link again",
		long:      "Send the member or guest a grant names the email with the site's link again.\n\n" + pagesGrantSubjectHelp,
		example:   "  ankra pages grants resend handbook guest:ada@example.com",
		arguments: cobra.ExactArgs(2),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			grant, findError := resolveOnePagesGrant(command, arguments[0], arguments[1])
			if findError != nil {
				return nil, findError
			}
			action, check := "send the share email of site "+arguments[0]+" again", pagesHistoryCommandOf(arguments[0])
			document, resendError := apiClient.ResendPagesShareEmail(command.Context(), arguments[0], grant.ID)
			if resendError != nil {
				return nil, pagesWriteError(action, check, arguments[0], resendError)
			}
			var email client.PagesShareEmail
			return pagesWriteAnswer(document, action, check, &email, func() bool { return email.Outcome != "" })
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var email client.PagesShareEmail
			if decodeError := decodeDocument(document, &email); decodeError != nil {
				return decodeError
			}
			_, _ = fmt.Fprintf(out, "Email %s. %s\n", strings.ReplaceAll(email.Outcome, "_", " "), email.Message)
			return nil
		},
	})
}

func newPagesGrantsTakeOverCommand() *cobra.Command {
	return newOperationCommand(operationCommand{
		use:   "take-over <site> <subject>",
		short: "Become the one who answers for a grant whose owner left",
		long: `Become the owner of a grant whose owner left your organisation. The grant opens
the site as before; you answer for it from now on.

` + pagesGrantSubjectHelp,
		example:   "  ankra pages grants take-over handbook guest:ada@example.com",
		arguments: cobra.ExactArgs(2),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			grant, findError := resolveOnePagesGrant(command, arguments[0], arguments[1])
			if findError != nil {
				return nil, findError
			}
			action, check := "take over a grant of site "+arguments[0], pagesHistoryCommandOf(arguments[0])
			document, takeOverError := apiClient.TakeOverPagesGrant(command.Context(), arguments[0], grant.ID)
			if takeOverError != nil {
				return nil, pagesWriteError(action, check, arguments[0], takeOverError)
			}
			var takenOver client.PagesGrant
			return pagesWriteAnswer(document, action, check, &takenOver, func() bool { return takenOver.ID != "" })
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var grant client.PagesGrant
			if decodeError := decodeDocument(document, &grant); decodeError != nil {
				return decodeError
			}
			_, _ = fmt.Fprintf(out, "%s now answers for the grant to %s.\n", pagesPublisherName(grant.Owner), pagesGrantLabel(grant))
			return nil
		},
	})
}

func newPagesEndSessionsCommand() *cobra.Command {
	endCommand := newOperationCommand(operationCommand{
		use:   "end-sessions <site> (<subject> | --all)",
		short: "Sign a site's guests out",
		long: `Sign a site's guests out: the guest or email domain you name, or every guest
with --all. They need a new code for their next page. Their grants stay; to
keep someone out, use 'ankra pages unshare'.

The command asks first; --yes skips the question.`,
		example: `  ankra pages end-sessions handbook guest:ada@example.com
  ankra pages end-sessions handbook --all`,
		arguments: cobra.RangeArgs(1, 2),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			all, _ := command.Flags().GetBool("all")
			if all == (len(arguments) == 2) {
				return nil, withExitCode(exitUsage, errors.New("name the guest to sign out, or pass --all to sign every guest out"))
			}
			grantID, who := "", "Every guest"
			if !all {
				grant, findError := resolveOnePagesGrant(command, arguments[0], arguments[1])
				if findError != nil {
					return nil, findError
				}
				if !pagesIsOutsideKind(grant.Kind) {
					return nil, withExitCode(exitUsage, fmt.Errorf("only a guest or an email domain has guest sessions, not %s", pagesGrantLabel(grant)))
				}
				grantID, who = grant.ID, pagesGrantLabel(grant)
			}
			if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
				"%s will be signed out of site %s and needs a new code to open it again.", who, arguments[0])); confirmError != nil {
				return nil, confirmError
			}
			action, check := "sign guests out of site "+arguments[0], pagesHistoryCommandOf(arguments[0])
			document, endError := apiClient.EndPagesGuestSessions(command.Context(), arguments[0], grantID)
			if endError != nil {
				return nil, pagesWriteError(action, check, arguments[0], endError)
			}
			var signedOut struct {
				Ended *int64 `json:"ended"`
			}
			return pagesWriteAnswer(document, action, check, &signedOut, func() bool { return signedOut.Ended != nil })
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var result struct {
				Ended int64 `json:"ended"`
			}
			if decodeError := decodeDocument(document, &result); decodeError != nil {
				return decodeError
			}
			_, _ = fmt.Fprintf(out, "Ended %d guest sessions.\n", result.Ended)
			return nil
		},
	})
	endCommand.Flags().Bool("all", false, "Sign every guest out")
	endCommand.Flags().Bool("yes", false, "Skip the question before signing them out")
	return endCommand
}

func init() {
	pagesCmd.AddCommand(newPagesHistoryCommand(), newPagesAsksCommand(), newPagesGrantsCommand(), newPagesEndSessionsCommand())
}
