package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// The setup pull request is the one Ankra opens on an application's repository
// with its generated Dockerfile, chart and .ankra files. `ankra application
// setup-pr status` reads it through Ankra and `merge` merges it through the
// application's GitHub credential, so neither needs the caller's own GitHub
// access to the repository.

// setupPullRequestStatus is the part of GET .../setup-pull-request the human
// rendering prints; -o json|yaml carries the whole answer.
type setupPullRequestStatus struct {
	State              string                  `json:"state"`
	PullRequestURL     *string                 `json:"pull_request_url"`
	Number             *int64                  `json:"number"`
	IsDraft            bool                    `json:"is_draft"`
	HeadBranch         *string                 `json:"head_branch"`
	BaseBranch         *string                 `json:"base_branch"`
	HeadSHA            *string                 `json:"head_sha"`
	Mergeable          *bool                   `json:"mergeable"`
	MergeableState     *string                 `json:"mergeable_state"`
	Checks             []setupPullRequestCheck `json:"checks"`
	IsChecksTruncated  bool                    `json:"checks_truncated"`
	AnkraBuild         *string                 `json:"ankra_build"`
	MergesThroughTrain bool                    `json:"merges_through_train"`
	SetupAutoMerge     bool                    `json:"setup_auto_merge"`
	CanMerge           bool                    `json:"can_merge"`
	MergeRefusal       *string                 `json:"merge_refusal"`
	Refusal            *client.Refusal         `json:"refusal"`
}

// setupPullRequestCheck is one check run on the setup pull request's head.
type setupPullRequestCheck struct {
	Name       string  `json:"name"`
	Status     string  `json:"status"`
	Conclusion *string `json:"conclusion"`
}

// setupPullRequestMerge is the answer of POST .../setup-pull-request/merge.
type setupPullRequestMerge struct {
	Outcome        string  `json:"outcome"`
	PullRequestURL string  `json:"pull_request_url"`
	HeadSHA        string  `json:"head_sha"`
	MergeCommitSHA *string `json:"merge_commit_sha"`
	MergedAt       string  `json:"merged_at"`
}

func newApplicationSetupPullRequestCommand() *cobra.Command {
	setupPullRequestCommand := &cobra.Command{
		Use:   "setup-pr",
		Short: "Read and merge the setup pull request Ankra opened for an application",
		Long: `Read and merge the setup pull request Ankra opened on an application's
repository. Both go through Ankra and the application's GitHub credential, so
neither needs your own GitHub access to the repository.`,
	}
	setupPullRequestCommand.AddCommand(
		newApplicationSetupPullRequestStatusCommand(),
		newApplicationSetupPullRequestMergeCommand(),
	)
	return setupPullRequestCommand
}

func newApplicationSetupPullRequestStatusCommand() *cobra.Command {
	return newApplicationDocumentCommand("status",
		"Show an application's setup pull request: checks, mergeability and whether Ankra would merge it",
		`Show the setup pull request Ankra opened for the application: its URL, draft
state, GitHub's mergeability, the latest check run per name on its head,
Ankra's own build of that head, and whether 'ankra application setup-pr merge'
would merge it, with the reason when it would not. A merged or closed setup
pull request is answered from Ankra's record. Needs applications.read.`,
		func(command *cobra.Command, applicationID string) (json.RawMessage, error) {
			document, readError := apiClient.GetApplicationSetupPullRequest(command.Context(), applicationID)
			return document, setupPullRequestRouteError("reading the setup pull request", readError)
		},
		printSetupPullRequestStatus)
}

func newApplicationSetupPullRequestMergeCommand() *cobra.Command {
	return newApplicationDocumentCommand("merge",
		"Merge an application's setup pull request through Ankra",
		`Merge the application's setup pull request through the application's GitHub
credential: a squash merge pinned to the head Ankra built, after taking the
pull request out of draft. Ankra refuses, and nothing changes, while it has not
built and passed that head, while GitHub reports a conflict, or while the
repository's merge train owns the merge; the refusal says which, and the exit
code is 8. GitHub's branch protection still decides the merge itself, so a
required check that has not passed refuses it there.

Needs applications.write, and an organisation administrator, the pull
request's author, or a member whose verified GitHub login can push to the
repository. Run 'ankra application setup-pr status' first to see what a merge
would do.`,
		func(command *cobra.Command, applicationID string) (json.RawMessage, error) {
			document, mergeError := apiClient.MergeApplicationSetupPullRequest(command.Context(), applicationID)
			return document, setupPullRequestRouteError("merging the setup pull request", mergeError)
		},
		printSetupPullRequestMerge)
}

// setupPullRequestRouteError classifies what the platform answered: a 409 is
// a refusal before anything changed (exitBlocked), and a route the platform
// does not serve is said as such rather than as a missing application.
func setupPullRequestRouteError(operation string, routeError error) error {
	if routeError == nil {
		return nil
	}
	var unexpected *client.UnexpectedResponseError
	if !errors.As(routeError, &unexpected) {
		return routeError
	}
	detail := strings.TrimSpace(unexpected.Detail)
	switch {
	case unexpected.StatusCode == http.StatusConflict && detail != "":
		return withExitCode(exitBlocked, routeError)
	case unexpected.StatusCode == http.StatusMethodNotAllowed ||
		(unexpected.StatusCode == http.StatusNotFound && (detail == "" || strings.EqualFold(detail, "Not Found"))):
		return fmt.Errorf("%s: this Ankra platform does not serve the setup pull request routes yet", operation)
	}
	return routeError
}

func printSetupPullRequestStatus(out io.Writer, document json.RawMessage) error {
	var status setupPullRequestStatus
	if decodeError := decodeDocument(document, &status); decodeError != nil {
		return decodeError
	}
	if status.State == "none" {
		_, _ = fmt.Fprintln(out, "No setup pull request is recorded for this application.")
		return nil
	}
	_, _ = fmt.Fprintf(out, "State:          %s\n", status.State)
	_, _ = fmt.Fprintf(out, "Pull request:   %s\n", valueOrDash(status.PullRequestURL))
	if status.State != "open" {
		return nil
	}
	_, _ = fmt.Fprintf(out, "Draft:          %s\n", yesNo(status.IsDraft))
	_, _ = fmt.Fprintf(out, "Branch:         %s -> %s\n", valueOrDash(status.HeadBranch), valueOrDash(status.BaseBranch))
	_, _ = fmt.Fprintf(out, "Head:           %s\n", shortCommit(status.HeadSHA))
	_, _ = fmt.Fprintf(out, "Mergeable:      %s\n", describeMergeable(status.Mergeable, status.MergeableState))
	_, _ = fmt.Fprintf(out, "Ankra build:    %s\n", valueOrDash(status.AnkraBuild))
	_, _ = fmt.Fprintf(out, "Merge train:    %s\n", yesNo(status.MergesThroughTrain))
	_, _ = fmt.Fprintf(out, "Auto-merge:     %s\n", map[bool]string{true: "on", false: "off"}[status.SetupAutoMerge])
	if len(status.Checks) == 0 {
		_, _ = fmt.Fprintln(out, "Checks:         none reported on the head")
	} else {
		_, _ = fmt.Fprintln(out, "Checks:")
		for _, check := range status.Checks {
			outcome := check.Status
			if check.Conclusion != nil && *check.Conclusion != "" {
				outcome = *check.Conclusion
			}
			_, _ = fmt.Fprintf(out, "  %-40s %s\n", check.Name, outcome)
		}
		if status.IsChecksTruncated {
			_, _ = fmt.Fprintln(out, "  (more check runs than listed)")
		}
	}
	if status.CanMerge {
		_, _ = fmt.Fprintln(out, "Ankra would merge it: run 'ankra application setup-pr merge'.")
		return nil
	}
	_, _ = fmt.Fprintf(out, "Ankra would not merge it: %s\n", valueOrDash(status.MergeRefusal))
	if status.Refusal != nil {
		// The pull request's address is printed above.
		printed := stringValue(status.MergeRefusal) + "\n" + stringValue(status.PullRequestURL)
		for _, line := range refusalRemedyLines(status.Refusal, printed) {
			_, _ = fmt.Fprintln(out, line)
		}
	}
	return nil
}

func printSetupPullRequestMerge(out io.Writer, document json.RawMessage) error {
	var merge setupPullRequestMerge
	if decodeError := decodeDocument(document, &merge); decodeError != nil {
		return decodeError
	}
	if merge.Outcome == "already_merged" {
		_, _ = fmt.Fprintf(out, "The setup pull request was already merged: %s\n", merge.PullRequestURL)
	} else {
		_, _ = fmt.Fprintf(out, "Merged the setup pull request: %s\n", merge.PullRequestURL)
	}
	_, _ = fmt.Fprintf(out, "Head:         %s\n", shortCommit(&merge.HeadSHA))
	_, _ = fmt.Fprintf(out, "Merge commit: %s\n", shortCommit(merge.MergeCommitSHA))
	_, _ = fmt.Fprintf(out, "Merged at:    %s\n", merge.MergedAt)
	return nil
}

// describeMergeable says GitHub's three answers apart: a null is GitHub still
// measuring the pull request against its base, never a conflict.
func describeMergeable(mergeable *bool, mergeableState *string) string {
	answer := "unknown (GitHub is still measuring it)"
	if mergeable != nil {
		answer = map[bool]string{true: "yes", false: "no (conflict)"}[*mergeable]
	}
	if mergeableState != nil && *mergeableState != "" {
		answer += " [" + *mergeableState + "]"
	}
	return answer
}

// shortCommit prints the seven characters GitHub shows for a commit.
func shortCommit(commitSHA *string) string {
	if commitSHA == nil || *commitSHA == "" {
		return "-"
	}
	if len(*commitSHA) > 7 {
		return (*commitSHA)[:7]
	}
	return *commitSHA
}
