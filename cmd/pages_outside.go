package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

func newPagesOutsideCommand() *cobra.Command {
	outsideCommand := &cobra.Command{
		Use:   "outside",
		Short: "See and close what your sites open to people outside your organisation",
		Long: `See what your organisation's sites open to people outside it: the sites that
are public, behind a password or shared with guests, and every guest. Close
them all in one go, or only the ones you name, and put a closed site back as
it was.`,
		Example: `  ankra pages outside list
  ankra pages outside guests
  ankra pages outside close handbook roadmap
  ankra pages outside close --all`,
	}
	outsideCommand.AddCommand(newPagesOutsideListCommand(), newPagesOutsideGuestsCommand(), newPagesOutsideCloseCommand(),
		newPagesOutsideReopenCommand(), newPagesOutsideRecordCommand())
	return outsideCommand
}

// pagesOutsideError adds the refusals of the outside and sharing routes to the
// ones every Pages command knows.
func pagesOutsideError(action string, siteName string, requestError error) error {
	refusal, isRefusal := client.AsPagesError(requestError)
	if !isRefusal {
		return pagesError(action, siteName, requestError)
	}
	switch refusal.Code {
	case client.PagesCodeOutsideOrganisationOnly, client.PagesCodeAccessRecordForbidden:
		return withExitCode(exitForbidden, fmt.Errorf("%s: %s", action, refusal))
	case client.PagesCodeAskNotFound, client.PagesCodeClosureNotFound:
		return withExitCode(exitNotFound, fmt.Errorf("%s: %s", action, refusal))
	case client.PagesCodeAskAnswered, client.PagesCodeClosureSettled, client.PagesCodeClosureUndecided:
		return withExitCode(exitBlocked, fmt.Errorf("%s: %s", action, refusal))
	default:
		return pagesError(action, siteName, requestError)
	}
}

// pagesWriteError is pagesOutsideError for a request that changes something,
// whose outcome can be unknown. check is the command that shows it.
func pagesWriteError(action string, check string, siteName string, requestError error) error {
	refusal, isRefusal := client.AsPagesError(requestError)
	if !isRefusal || refusal.StatusCode == http.StatusInternalServerError {
		if unconfirmed := unconfirmedWrite(action, check, requestError); unconfirmed != nil {
			return unconfirmed
		}
	}
	return pagesOutsideError(action, siteName, requestError)
}

// pagesWriteAnswer hands on the answer of a write that was accepted. An answer
// that does not say what was done, by isRead over target, leaves the outcome
// open.
func pagesWriteAnswer(document json.RawMessage, action string, check string, target any, isRead func() bool) (json.RawMessage, error) {
	decodeError := decodeDocument(document, target)
	if decodeError == nil && !isRead() {
		decodeError = errors.New("the answer does not say what was done")
	}
	if decodeError != nil {
		return nil, unconfirmedWrite(action, check, decodeError)
	}
	return document, nil
}

func pagesHistoryCommandOf(siteName string) string {
	return "ankra pages history " + siteName
}

func registerPagesPageFlags(command *cobra.Command) {
	command.Flags().Int("limit", 0, "How many to list (the platform's default when left out)")
	command.Flags().String("cursor", "", "Where the page before stopped")
}

func pagesPageFlags(command *cobra.Command) (int, string) {
	limit, _ := command.Flags().GetInt("limit")
	cursor, _ := command.Flags().GetString("cursor")
	return limit, cursor
}

func printPagesNextCursor(out io.Writer, cursor *string) {
	if next := stringValue(cursor); next != "" {
		_, _ = fmt.Fprintf(out, "There are more: add --cursor %s\n", next)
	}
}

type pagesOutsidePerson struct {
	client.PagesPublisher
	HasLeft *bool `json:"has_left"`
}

func (person *pagesOutsidePerson) says() string {
	if person == nil {
		return "-"
	}
	name := pagesPublisherName(person.PagesPublisher)
	if person.HasLeft != nil && *person.HasLeft {
		name += " (left)"
	}
	return name
}

func pagesOutsideMoment(moment *time.Time, absent string) string {
	if moment == nil {
		return absent
	}
	return pagesTimestamp(*moment)
}

// pagesOutsideReasons says why a site is open outside.
func pagesOutsideReasons(reasons []string, guests int, domains int) string {
	words := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		switch reason {
		case "public":
			words = append(words, "public")
		case "password":
			words = append(words, "password")
		case "guests":
			words = append(words, fmt.Sprintf("%d guests", guests))
		case "domains":
			words = append(words, fmt.Sprintf("%d email domains", domains))
		case "undecided":
			words = append(words, "may be open: who opens it could not be read")
		default:
			words = append(words, reason)
		}
	}
	return orDash(strings.Join(words, ", "))
}

func newPagesOutsideListCommand() *cobra.Command {
	listCommand := newOperationCommand(operationCommand{
		use:     "list",
		aliases: []string{"ls"},
		short:   "List the sites people outside your organisation can open, and why",
		long: `List the sites people outside your organisation can open: why, since when, until
when and who opened them. Published canvases are listed too, because anyone
with their link can open them.`,
		example:   "  ankra pages outside list\n  ankra pages outside list -o json",
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, _ []string) (json.RawMessage, error) {
			limit, cursor := pagesPageFlags(command)
			document, listError := apiClient.ListPagesOutsideSites(command.Context(), limit, cursor)
			if listError != nil {
				return nil, pagesOutsideError("list what is open outside", "", listError)
			}
			return document, nil
		},
		human: printPagesOutsideSites,
	})
	registerPagesPageFlags(listCommand)
	return listCommand
}

func printPagesOutsideSites(out io.Writer, document json.RawMessage) error {
	var page struct {
		Summary struct {
			Sites int `json:"sites"`
		} `json:"summary"`
		Sites []struct {
			Name           string              `json:"name"`
			Reasons        []string            `json:"reasons"`
			Guests         int                 `json:"guests"`
			Domains        int                 `json:"domains"`
			OutsideSince   *time.Time          `json:"outside_since"`
			OutsideSinceBy *pagesOutsidePerson `json:"outside_since_by"`
			OpenUntil      *time.Time          `json:"open_until"`
			Owner          *pagesOutsidePerson `json:"owner"`
		} `json:"sites"`
		Canvases []struct {
			Title     string    `json:"title"`
			URL       string    `json:"url"`
			ExpiresAt time.Time `json:"expires_at"`
		} `json:"canvases"`
		NextCursor *string `json:"next_cursor"`
	}
	if decodeError := decodeDocument(document, &page); decodeError != nil {
		return decodeError
	}
	if len(page.Sites) == 0 && len(page.Canvases) == 0 && stringValue(page.NextCursor) == "" {
		_, _ = fmt.Fprintf(out, "Nothing listed here is open outside your organisation (%d sites in all).\n", page.Summary.Sites)
		return nil
	}
	if len(page.Sites) > 0 {
		rows := make([]table.Row, 0, len(page.Sites))
		for _, site := range page.Sites {
			rows = append(rows, table.Row{site.Name, pagesOutsideReasons(site.Reasons, site.Guests, site.Domains), pagesOutsideMoment(site.OutsideSince, "not recorded"),
				site.OutsideSinceBy.says(), pagesOutsideMoment(site.OpenUntil, "no end"), site.Owner.says()})
		}
		renderRoundedTable(out, table.Row{"Site", "Open because", "Since", "Opened by", "Until", "Owner"}, rows)
	}
	if len(page.Canvases) > 0 {
		rows := make([]table.Row, 0, len(page.Canvases))
		for _, canvas := range page.Canvases {
			rows = append(rows, table.Row{pagesTerminalText(canvas.Title), orDash(canvas.URL), pagesTimestamp(canvas.ExpiresAt)})
		}
		_, _ = fmt.Fprintln(out, "Published canvases, open to anyone with the link:")
		renderRoundedTable(out, table.Row{"Canvas", "Link", "Until"}, rows)
	}
	printPagesNextCursor(out, page.NextCursor)
	return nil
}

func newPagesOutsideGuestsCommand() *cobra.Command {
	guestsCommand := newOperationCommand(operationCommand{
		use:       "guests",
		short:     "List every guest and email domain your sites are shared with",
		example:   "  ankra pages outside guests\n  ankra pages outside guests -o json",
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, _ []string) (json.RawMessage, error) {
			limit, cursor := pagesPageFlags(command)
			document, listError := apiClient.ListPagesOutsideGuests(command.Context(), limit, cursor)
			if listError != nil {
				return nil, pagesOutsideError("list the guests", "", listError)
			}
			return document, nil
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var page struct {
				Guests []struct {
					Site               string              `json:"site"`
					GrantID            string              `json:"grant_id"`
					Kind               string              `json:"kind"`
					Email              string              `json:"email"`
					Domain             string              `json:"domain"`
					Name               string              `json:"name"`
					AddedBy            *pagesOutsidePerson `json:"added_by"`
					LastOpened         *time.Time          `json:"last_opened"`
					IsLastOpenedHidden bool                `json:"is_last_opened_hidden"`
					EndsAt             *time.Time          `json:"ends_at"`
				} `json:"guests"`
				NextCursor *string `json:"next_cursor"`
			}
			if decodeError := decodeDocument(document, &page); decodeError != nil {
				return decodeError
			}
			if len(page.Guests) == 0 && stringValue(page.NextCursor) != "" {
				_, _ = fmt.Fprintln(out, "No guest is on this part of the list.")
				printPagesNextCursor(out, page.NextCursor)
				return nil
			}
			if len(page.Guests) == 0 {
				_, _ = fmt.Fprintln(out, "No site is shared with anyone outside your organisation.")
				return nil
			}
			rows := make([]table.Row, 0, len(page.Guests))
			for _, guest := range page.Guests {
				who := guest.Name
				switch {
				case guest.Kind == client.PagesGrantDomain:
					who = "everyone at " + guest.Domain
				case guest.Email != "" && guest.Email != guest.Name:
					who = guest.Name + " <" + guest.Email + ">"
				}
				lastOpened := pagesOutsideMoment(guest.LastOpened, "not recorded")
				if guest.IsLastOpenedHidden {
					lastOpened = "not shown to you"
				}
				rows = append(rows, table.Row{guest.Site, pagesTerminalText(who), guest.AddedBy.says(), lastOpened, pagesOutsideMoment(guest.EndsAt, "no end"), guest.GrantID})
			}
			renderRoundedTable(out, table.Row{"Site", "Guest", "Added by", "Last opened", "Ends", "Grant ID"}, rows)
			printPagesNextCursor(out, page.NextCursor)
			return nil
		},
	})
	registerPagesPageFlags(guestsCommand)
	return guestsCommand
}

type pagesClosedSite struct {
	Site          string `json:"site"`
	AuditID       string `json:"audit_id,omitempty"`
	PreviousMode  string `json:"previous_mode,omitempty"`
	Guests        int    `json:"guests"`
	Domains       int    `json:"domains"`
	SessionsEnded int    `json:"sessions_ended"`
	IsTakenDown   bool   `json:"is_taken_down"`
}

type pagesClosedCanvas struct {
	PublicationID string    `json:"publication_id"`
	Title         string    `json:"title"`
	URL           string    `json:"url"`
	Site          *string   `json:"site"`
	ExpiresAt     time.Time `json:"expires_at"`
	Guests        int       `json:"guests"`
	Domains       int       `json:"domains"`
	SessionsEnded int       `json:"sessions_ended"`
}

// pagesCloseOutsideAnswer is what one closing did, or what every request of it
// did together.
type pagesCloseOutsideAnswer struct {
	DryRun         bool                `json:"dry_run"`
	Closed         []pagesClosedSite   `json:"closed"`
	ClosedCanvases []pagesClosedCanvas `json:"closed_canvases"`
	NotClosed      []string            `json:"not_closed"`
	NextCursor     *string             `json:"next_cursor"`
}

// closePagesOutside sends the closing until the platform has looked at every
// site, and answers what all its requests did. After a failure it answers what
// was closed before it. Every request names the sites again and answers for the
// part of the list it looked at, so a site is not closed only when each of them
// says so.
func closePagesOutside(command *cobra.Command, request client.PagesCloseOutsideRequest) (pagesCloseOutsideAnswer, error) {
	const action, check = "close what is open outside", "ankra pages outside list"
	total := pagesCloseOutsideAnswer{DryRun: request.DryRun, Closed: []pagesClosedSite{}, ClosedCanvases: []pagesClosedCanvas{}, NotClosed: []string{}}
	for isFirst := true; ; isFirst = false {
		document, closeError := apiClient.ClosePagesOutside(command.Context(), request)
		if closeError != nil && request.DryRun {
			return total, pagesOutsideError(action, "", closeError)
		}
		if closeError != nil {
			return total, pagesWriteError(action, check, "", closeError)
		}
		var answer pagesCloseOutsideAnswer
		decodeError := decodeDocument(document, &answer)
		if decodeError == nil && answer.Closed == nil {
			decodeError = errors.New("the answer does not list the sites")
		}
		if decodeError != nil && request.DryRun {
			return total, fmt.Errorf("%s: reading what would be closed: %w", action, decodeError)
		}
		if decodeError != nil {
			return total, unconfirmedWrite(action, check, decodeError)
		}
		total.Closed = append(total.Closed, answer.Closed...)
		total.ClosedCanvases = append(total.ClosedCanvases, answer.ClosedCanvases...)
		if isFirst {
			total.NotClosed = append(total.NotClosed, answer.NotClosed...)
		} else {
			total.NotClosed = slices.DeleteFunc(total.NotClosed, func(name string) bool { return !slices.Contains(answer.NotClosed, name) })
		}
		next := stringValue(answer.NextCursor)
		if next == "" {
			return total, nil
		}
		if next == request.Cursor {
			return total, errors.New("the platform answered the same place in the list twice, so the rest was not looked at; run the command again")
		}
		request.Cursor = next
	}
}

func newPagesOutsideCloseCommand() *cobra.Command {
	var notClosed []string
	closeCommand := newOperationCommand(operationCommand{
		use:   "close (<site>... | --all)",
		short: "Close sites to everyone outside your organisation",
		long: `Close sites to everyone outside your organisation: the sites you name, or every
one with --all. A public or password site opens to your organisation only, its
guests and email domains are removed, and every guest is signed out. A
published canvas is unpublished.

The command shows what would be closed and asks before it closes anything;
--yes skips the question and --dry-run stops after the preview. A closed site
can be put back with 'ankra pages outside reopen'. A canvas is published again
from the canvas.

A site you name that is not one of yours, or is not open outside, is not closed.
The command still closes the others and says what it did, then exits 3.

Closing needs the organisation.manage permission.`,
		example: `  ankra pages outside close handbook roadmap
  ankra pages outside close --all --dry-run
  ankra pages outside close --all --yes`,
		arguments: cobra.ArbitraryArgs,
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			all, _ := command.Flags().GetBool("all")
			request := client.PagesCloseOutsideRequest{All: all, Sites: trimmedValues(arguments), DryRun: true}
			if len(request.Sites) != len(arguments) {
				return nil, withExitCode(exitUsage, errors.New("a site name is empty"))
			}
			if all == (len(arguments) > 0) {
				return nil, withExitCode(exitUsage, errors.New("name the sites to close, or pass --all to close every one"))
			}
			preview, previewError := closePagesOutside(command, request)
			if previewError != nil {
				return nil, previewError
			}
			notClosed = preview.NotClosed
			isDryRun, _ := command.Flags().GetBool("dry-run")
			if isDryRun || len(preview.Closed)+len(preview.ClosedCanvases) == 0 {
				return json.Marshal(preview)
			}
			renderPagesCloseOutside(command.ErrOrStderr(), preview)
			if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
				"This closes %d sites and %d published canvases to everyone outside your organisation and signs their guests out.",
				len(preview.Closed), len(preview.ClosedCanvases))); confirmError != nil {
				return nil, confirmError
			}
			request.DryRun = false
			closed, closeError := closePagesOutside(command, request)
			if closeError != nil {
				if len(closed.Closed)+len(closed.ClosedCanvases) > 0 {
					renderPagesCloseOutside(command.ErrOrStderr(), closed)
					return nil, fmt.Errorf("%w. The sites above were closed before that; the rest may still be open", closeError)
				}
				return nil, closeError
			}
			notClosed = closed.NotClosed
			return json.Marshal(closed)
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var answer pagesCloseOutsideAnswer
			if decodeError := decodeDocument(document, &answer); decodeError != nil {
				return decodeError
			}
			renderPagesCloseOutside(out, answer)
			return nil
		},
	})
	closeAndPrint := closeCommand.RunE
	closeCommand.RunE = func(command *cobra.Command, arguments []string) error {
		if closeError := closeAndPrint(command, arguments); closeError != nil {
			return closeError
		}
		if len(notClosed) > 0 {
			return withExitCode(exitNotFound, fmt.Errorf("not a site of yours, or not open outside, so not closed: %s", strings.Join(notClosed, ", ")))
		}
		return nil
	}
	closeCommand.Flags().Bool("all", false, "Close every site that is open outside")
	closeCommand.Flags().Bool("dry-run", false, "Show what would be closed and close nothing")
	closeCommand.Flags().Bool("yes", false, "Skip the question before closing")
	return closeCommand
}

func renderPagesCloseOutside(out io.Writer, answer pagesCloseOutsideAnswer) {
	verb := "Closed"
	if answer.DryRun {
		verb = "Would close"
	}
	if len(answer.Closed)+len(answer.ClosedCanvases) == 0 {
		_, _ = fmt.Fprintln(out, "Nothing to close: none of these is open outside your organisation.")
	}
	if len(answer.Closed) > 0 {
		rows := make([]table.Row, 0, len(answer.Closed))
		for _, site := range answer.Closed {
			was := orDash(site.PreviousMode)
			if site.PreviousMode == "" {
				was = "unknown, so it cannot be reopened as it was"
			}
			if site.IsTakenDown {
				was += " (taken down by Ankra)"
			}
			rows = append(rows, table.Row{site.Site, was, site.Guests, site.Domains, site.SessionsEnded, orDash(site.AuditID)})
		}
		_, _ = fmt.Fprintf(out, "%s %d sites:\n", verb, len(answer.Closed))
		renderRoundedTable(out, table.Row{"Site", "Was open to", "Guests", "Email domains", "Signed out", "Closing ID"}, rows)
	}
	if len(answer.ClosedCanvases) > 0 {
		_, _ = fmt.Fprintf(out, "%s %d published canvases:\n", verb, len(answer.ClosedCanvases))
		for _, canvas := range answer.ClosedCanvases {
			_, _ = fmt.Fprintf(out, "  %s  %s\n", pagesTerminalText(canvas.Title), canvas.URL)
		}
	}
	if len(answer.NotClosed) > 0 {
		_, _ = fmt.Fprintf(out, "Not a site of yours, or not open outside: %s\n", strings.Join(answer.NotClosed, ", "))
	}
}

// pagesClosing is what a closing recorded about the site before it.
type pagesClosing struct {
	PreviousMode string            `json:"previous_mode"`
	Subjects     []json.RawMessage `json:"subjects"`
}

// readPagesClosing finds a closing in the site's history, nil when it is not
// there.
func readPagesClosing(command *cobra.Command, siteName string, auditID string) (*pagesClosing, error) {
	cursor := ""
	for {
		document, historyError := apiClient.ListPagesSiteHistory(command.Context(), siteName, 0, cursor)
		if historyError != nil {
			return nil, historyError
		}
		var page struct {
			Items []struct {
				ID      string          `json:"id"`
				Details json.RawMessage `json:"details"`
			} `json:"items"`
			NextCursor *string `json:"next_cursor"`
		}
		if decodeError := decodeDocument(document, &page); decodeError != nil {
			return nil, decodeError
		}
		for _, item := range page.Items {
			if !strings.EqualFold(item.ID, auditID) {
				continue
			}
			var closing pagesClosing
			if decodeError := decodeDocument(item.Details, &closing); decodeError != nil {
				return nil, decodeError
			}
			return &closing, nil
		}
		next := stringValue(page.NextCursor)
		if next == "" {
			return nil, nil
		}
		if next == cursor {
			return nil, errors.New("the platform answered the same place in the History twice, so the rest was not looked at")
		}
		cursor = next
	}
}

// reopensTo says who can open the site once it is reopened.
func (closing pagesClosing) reopensTo(siteName string) string {
	guests := ""
	if len(closing.Subjects) > 0 {
		guests = fmt.Sprintf(" The %d guests and email domains it was shared with are let in again.", len(closing.Subjects))
	}
	switch closing.PreviousMode {
	case client.PagesAccessPublic:
		return fmt.Sprintf("Site %s becomes PUBLIC again: anyone with its address can open it.", siteName)
	case client.PagesAccessPassword:
		return fmt.Sprintf("Site %s opens again to anyone who has its password.%s", siteName, guests)
	case "":
		return fmt.Sprintf("Who could open site %s before it was closed is not known.%s", siteName, guests)
	default:
		return fmt.Sprintf("Site %s opens again to its guests only, and to nobody else outside your organisation.%s", siteName, guests)
	}
}

func newPagesOutsideReopenCommand() *cobra.Command {
	reopenCommand := newOperationCommand(operationCommand{
		use:   "reopen <site> <closing-id>",
		short: "Put a closed site back as it was before 'outside close'",
		long: `Put a site back as it was before 'ankra pages outside close': who opens it, its
password and its guests, with the ends they had. A guest whose access ended
meanwhile stays out. 'close' prints the closing id, and so does 'ankra pages
history <site> -o json', as the id of the pages.closed_outside line.

It opens the site to people outside your organisation again, so it says whether
the site becomes public, opens with its password or opens to its guests only,
and asks first; --yes skips the question.`,
		example:   "  ankra pages outside reopen handbook 0b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e",
		arguments: cobra.ExactArgs(2),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			auditID, argumentError := requiredArgument(arguments, 1, "the closing id")
			if argumentError != nil {
				return nil, argumentError
			}
			if isConfirmed, _ := command.Flags().GetBool("yes"); !isConfirmed {
				closing, historyError := readPagesClosing(command, arguments[0], auditID)
				if historyError != nil {
					return nil, pagesOutsideError("read how site "+arguments[0]+" was closed", arguments[0], historyError)
				}
				if closing == nil {
					return nil, withExitCode(exitNotFound, fmt.Errorf("site %s has no closing %s in its history", arguments[0], auditID))
				}
				if confirmError := confirmOrganisationChange(command, closing.reopensTo(arguments[0])); confirmError != nil {
					return nil, confirmError
				}
			}
			action, check := "reopen site "+arguments[0], pagesHistoryCommandOf(arguments[0])
			document, reopenError := apiClient.ReopenPagesSite(command.Context(), arguments[0], auditID)
			if reopenError != nil {
				return nil, pagesWriteError(action, check, arguments[0], reopenError)
			}
			var reopened struct {
				Access struct {
					Mode string `json:"mode"`
				} `json:"access"`
			}
			return pagesWriteAnswer(document, action, check, &reopened, func() bool { return reopened.Access.Mode != "" })
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var result struct {
				Access struct {
					Mode string `json:"mode"`
				} `json:"access"`
				GuestsRestored int `json:"guests_restored"`
				GuestsSkipped  int `json:"guests_skipped"`
			}
			if decodeError := decodeDocument(document, &result); decodeError != nil {
				return decodeError
			}
			_, _ = fmt.Fprintf(out, "Reopened. Access: %s, %d guests and email domains let in again.\n", orDash(result.Access.Mode), result.GuestsRestored)
			if result.GuestsSkipped > 0 {
				_, _ = fmt.Fprintf(out, "%d were not: their access ended meanwhile, or the site was shared with them again.\n", result.GuestsSkipped)
			}
			return nil
		},
	})
	reopenCommand.Flags().Bool("yes", false, "Skip the question before reopening")
	return reopenCommand
}

func newPagesOutsideRecordCommand() *cobra.Command {
	recordCommand := &cobra.Command{
		Use:   "record",
		Short: "Write the record of who could open what, as CSV",
		Long: `Write the record of who could open which site over a period, and who changed it,
as CSV. --from and --to are dates in UTC, both included, or RFC 3339 times. It
needs the audit.read permission, and it covers every site of the organisation.`,
		Example: "  ankra pages outside record --from 2026-10-01 --to 2026-12-31 > access-record.csv",
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			from, fromError := requiredTextFlag(command, "from", "the first day of the period")
			if fromError != nil {
				return fromError
			}
			to, toError := requiredTextFlag(command, "to", "the last day of the period")
			if toError != nil {
				return toError
			}
			if recordError := apiClient.WritePagesAccessRecord(command.Context(), from, to, command.OutOrStdout()); recordError != nil {
				return pagesOutsideError("write the access record", "", recordError)
			}
			return nil
		},
	}
	recordCommand.Flags().String("from", "", "First day of the period, such as 2026-10-01 (required)")
	recordCommand.Flags().String("to", "", "Last day of the period, such as 2026-12-31 (required)")
	return recordCommand
}

func init() {
	pagesCmd.AddCommand(newPagesOutsideCommand())
}
