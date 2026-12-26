package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

type aiCodeReview struct {
	ID                string  `json:"id"`
	RepositoryOwner   string  `json:"repo_owner"`
	RepositoryName    string  `json:"repo_name"`
	PullRequestNumber int     `json:"pull_request_number"`
	PullRequestTitle  *string `json:"pull_request_title"`
	PullRequestURL    *string `json:"pull_request_url"`
	Verdict           string  `json:"verdict"`
	FindingsCount     int     `json:"findings_count"`
	CreatedAt         string  `json:"created_at"`
}

func (review aiCodeReview) pullRequest() string {
	return fmt.Sprintf("%s/%s#%d", review.RepositoryOwner, review.RepositoryName, review.PullRequestNumber)
}

func newOrgAIReviewReviewsCommand() *cobra.Command {
	reviewsCommand := &cobra.Command{
		Use:     "reviews",
		Aliases: []string{"review"},
		Short:   "See the AI code reviews of your pull requests and what came of their findings",
		Example: `  ankra org ai-review reviews list --repository my-org/portal
  ankra org ai-review reviews get <review-id>
  ankra org ai-review reviews summary --period 90d`,
	}
	reviewsCommand.AddCommand(newOrgAIReviewReviewsListCommand(), newOrgAIReviewReviewsGetCommand(), newOrgAIReviewReviewsSummaryCommand())
	return reviewsCommand
}

func registerAIReviewFilterFlags(command *cobra.Command) {
	command.Flags().String("repository", "", "Only this repository (owner/name)")
	command.Flags().String("period", "", "7d, 30d, 90d or all (the platform's default when left out)")
}

func newOrgAIReviewReviewsListCommand() *cobra.Command {
	listCommand := newOperationCommand(operationCommand{
		use:     "list",
		aliases: []string{"ls"},
		short:   "List the AI code reviews, newest first",
		example: `  ankra org ai-review reviews list
  ankra org ai-review reviews list --repository my-org/portal --verdict request_changes --period 30d`,
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, _ []string) (json.RawMessage, error) {
			var options client.AICodeReviewsOptions
			options.Repository, _ = command.Flags().GetString("repository")
			options.Verdict, _ = command.Flags().GetString("verdict")
			options.Period, _ = command.Flags().GetString("period")
			options.Cursor, _ = command.Flags().GetString("cursor")
			options.Limit, _ = command.Flags().GetInt("limit")
			document, listError := apiClient.ListAICodeReviews(command.Context(), options)
			if listError != nil {
				return nil, fmt.Errorf("listing the AI code reviews: %w", listError)
			}
			return document, nil
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var page struct {
				Reviews    []aiCodeReview `json:"reviews"`
				NextCursor *string        `json:"next_cursor"`
			}
			if decodeError := decodeDocument(document, &page); decodeError != nil {
				return decodeError
			}
			if len(page.Reviews) == 0 {
				_, _ = fmt.Fprintln(out, "No AI code reviews match.")
				return nil
			}
			rows := make([]table.Row, 0, len(page.Reviews))
			for _, review := range page.Reviews {
				rows = append(rows, table.Row{applicationAlertMoment(review.CreatedAt), review.pullRequest(), orDash(stringValue(review.PullRequestTitle)),
					review.Verdict, review.FindingsCount, review.ID})
			}
			renderRoundedTable(out, table.Row{"Reviewed", "Pull request", "Title", "Verdict", "Findings", "Review ID"}, rows)
			if cursor := stringValue(page.NextCursor); cursor != "" {
				_, _ = fmt.Fprintf(out, "There are more: add --cursor %s\n", cursor)
			}
			return nil
		},
	})
	registerAIReviewFilterFlags(listCommand)
	listCommand.Flags().String("verdict", "", "approve, comment or request_changes")
	listCommand.Flags().String("cursor", "", "Where the page before stopped")
	listCommand.Flags().Int("limit", 0, "How many reviews to list (1 to 100, 25 when left out)")
	return listCommand
}

func newOrgAIReviewReviewsGetCommand() *cobra.Command {
	return newOperationCommand(operationCommand{
		use:   "get <review-id>",
		short: "Show one AI code review: its summary, its findings and what came of each",
		long: `Show one AI code review: its summary, its findings and what came of each one.
A finding is addressed when the code it names was changed afterwards, and
unknown when that could not be told.`,
		example:   "  ankra org ai-review reviews get 0b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e",
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			reviewID, argumentError := requiredArgument(arguments, 0, "the review id")
			if argumentError != nil {
				return nil, argumentError
			}
			document, readError := apiClient.GetAICodeReview(command.Context(), reviewID)
			if readError != nil {
				return nil, fmt.Errorf("reading the AI code review: %w", readError)
			}
			return document, nil
		},
		human: printAICodeReview,
	})
}

func printAICodeReview(out io.Writer, document json.RawMessage) error {
	var review struct {
		aiCodeReview
		Summary  *string `json:"summary"`
		Findings []struct {
			Severity  string  `json:"severity"`
			File      *string `json:"file"`
			Line      *int    `json:"line"`
			StartLine *int    `json:"start_line"`
			Title     string  `json:"title"`
			Detail    *string `json:"detail"`
			Outcome   string  `json:"outcome"`
		} `json:"findings"`
		FindingsUnreadable bool `json:"findings_unreadable"`
	}
	if decodeError := decodeDocument(document, &review); decodeError != nil {
		return decodeError
	}
	_, _ = fmt.Fprintf(out, "%s  %s\nVerdict: %s, %d findings, reviewed %s\n", review.pullRequest(), stringValue(review.PullRequestTitle),
		review.Verdict, review.FindingsCount, applicationAlertMoment(review.CreatedAt))
	if link := stringValue(review.PullRequestURL); link != "" {
		_, _ = fmt.Fprintln(out, link)
	}
	if summary := strings.TrimSpace(stringValue(review.Summary)); summary != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n", summary)
	}
	if review.FindingsUnreadable {
		_, _ = fmt.Fprintln(out, "\nThe findings of this review could not be read.")
	}
	for _, finding := range review.Findings {
		place := orDash(stringValue(finding.File))
		if finding.Line != nil {
			if finding.StartLine != nil && *finding.StartLine != *finding.Line {
				place += fmt.Sprintf(":%d-%d", *finding.StartLine, *finding.Line)
			} else {
				place += fmt.Sprintf(":%d", *finding.Line)
			}
		}
		_, _ = fmt.Fprintf(out, "\n[%s] %s (%s)\n  %s\n", finding.Severity, finding.Title, strings.ReplaceAll(finding.Outcome, "_", " "), place)
		if detail := strings.TrimSpace(stringValue(finding.Detail)); detail != "" {
			_, _ = fmt.Fprintf(out, "  %s\n", strings.ReplaceAll(detail, "\n", "\n  "))
		}
	}
	return nil
}

type aiCodeReviewTotals struct {
	PullRequestsReviewed int      `json:"pull_requests_reviewed"`
	Reviews              int      `json:"reviews"`
	FindingsRaised       int      `json:"findings_raised"`
	FindingsAddressed    int      `json:"findings_addressed"`
	FindingsUnaddressed  int      `json:"findings_unaddressed"`
	FindingsNotJudged    int      `json:"findings_not_judged"`
	ActedOnShare         *float64 `json:"acted_on_share"`
}

// actedOn says the share of judged findings that were addressed, or a dash
// when none has been judged.
func (totals aiCodeReviewTotals) actedOn() string {
	if totals.ActedOnShare == nil {
		return "-"
	}
	return fmt.Sprintf("%.0f%%", *totals.ActedOnShare*100)
}

func (totals aiCodeReviewTotals) row(name string) table.Row {
	return table.Row{name, totals.PullRequestsReviewed, totals.Reviews, totals.FindingsRaised, totals.FindingsAddressed,
		totals.FindingsUnaddressed, totals.FindingsNotJudged, totals.actedOn()}
}

func newOrgAIReviewReviewsSummaryCommand() *cobra.Command {
	summaryCommand := newOperationCommand(operationCommand{
		use:       "summary",
		short:     "Count the AI code reviews of a period and how many findings were addressed",
		example:   "  ankra org ai-review reviews summary\n  ankra org ai-review reviews summary --repository my-org/portal --period 90d",
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, _ []string) (json.RawMessage, error) {
			repository, _ := command.Flags().GetString("repository")
			period, _ := command.Flags().GetString("period")
			document, readError := apiClient.GetAICodeReviewSummary(command.Context(), repository, period)
			if readError != nil {
				return nil, fmt.Errorf("reading the summary of the AI code reviews: %w", readError)
			}
			return document, nil
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var summary struct {
				aiCodeReviewTotals
				Period       string `json:"period"`
				Repositories []struct {
					aiCodeReviewTotals
					RepositoryOwner string `json:"repo_owner"`
					RepositoryName  string `json:"repo_name"`
				} `json:"repositories"`
			}
			if decodeError := decodeDocument(document, &summary); decodeError != nil {
				return decodeError
			}
			if summary.Reviews == 0 {
				_, _ = fmt.Fprintf(out, "No AI code reviews in this period (%s).\n", summary.Period)
				return nil
			}
			rows := make([]table.Row, 0, len(summary.Repositories)+1)
			for _, repository := range summary.Repositories {
				rows = append(rows, repository.row(repository.RepositoryOwner+"/"+repository.RepositoryName))
			}
			rows = append(rows, summary.row("All"))
			_, _ = fmt.Fprintf(out, "Period: %s\n", summary.Period)
			renderRoundedTable(out, table.Row{"Repository", "Pull requests", "Reviews", "Findings", "Addressed", "Not addressed", "Not judged", "Acted on"}, rows)
			return nil
		},
	})
	registerAIReviewFilterFlags(summaryCommand)
	return summaryCommand
}

func init() {
	orgAIReviewCmd.AddCommand(newOrgAIReviewReviewsCommand())
}
