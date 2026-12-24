package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

const (
	defaultExecutionsPageSize = 50
	// maxExecutionsPageSize is the largest page the executions API serves.
	// A listing that wants more than one page's worth - because --name has
	// to be matched client-side, or because --limit asks for more - walks
	// the pages instead of asking for an oversized one, which the API
	// refuses.
	maxExecutionsPageSize = 100
	// maxExecutionsPagesWalked bounds that walk, so a filter matching
	// nothing costs a known number of calls rather than every execution the
	// cluster has ever run.
	maxExecutionsPagesWalked = 20
	// collapsedRunLoopThreshold is the length of a run of identical
	// successful executions at which the listing says out loud that it looks
	// like a reconcile loop rather than that many real changes.
	collapsedRunLoopThreshold = 5
	executionRequestTimeout   = 30 * time.Second
	defaultWatchInterval      = 5 * time.Second
	// minWatchInterval keeps a misconfigured --interval from hammering the API
	// with a tight polling loop.
	minWatchInterval = 1 * time.Second
)

// isTerminalExecutionStatus reports whether an execution (or step) status will
// not change again, so a --watch loop knows when to stop polling.
func isTerminalExecutionStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "success", "succeeded", "failed", "critical", "error", "cancelled", "canceled", "timeout", executionRefusedStatus:
		return true
	default:
		return false
	}
}

// executionIntentClusterCreate is the intent of the execution that creates
// a cluster.
const executionIntentClusterCreate = "cluster_create"

// createRefusalPrefix opens the step error of a create the provider refused
// before it created anything (no room in the region, or a region that does
// not offer the cluster). Such a create is shown as refused rather than as a
// platform failure.
const createRefusalPrefix = "Refused by the provider"

// executionRefusedStatus is the status shown for a refused create.
const executionRefusedStatus = "refused"

// isRefusedClusterCreate reports whether an execution is a cluster create
// the provider refused: its intent is cluster_create, it failed, and its own
// error excerpt or one of its steps' errors starts with createRefusalPrefix.
// steps may be nil, as in a listing, which carries only the execution's own
// excerpt.
func isRefusedClusterCreate(execution client.ExecutionSummary, steps []client.ExecutionStep) bool {
	if execution.Intent == nil || *execution.Intent != executionIntentClusterCreate {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(execution.Status)) {
	case "failed", "critical", "error":
	default:
		return false
	}
	if isCreateRefusalError(execution.ErrorExcerpt) {
		return true
	}
	for _, step := range steps {
		if isCreateRefusalError(step.ErrorExcerpt) {
			return true
		}
	}
	return false
}

func isCreateRefusalError(errorExcerpt *string) bool {
	return errorExcerpt != nil && strings.HasPrefix(strings.TrimSpace(*errorExcerpt), createRefusalPrefix)
}

// displayedExecutionStatus is the status a person reads for an execution:
// "refused" for a create the provider refused, the recorded status
// otherwise.
func displayedExecutionStatus(execution client.ExecutionSummary, steps []client.ExecutionStep) string {
	if isRefusedClusterCreate(execution, steps) {
		return executionRefusedStatus
	}
	return execution.Status
}

// clampWatchInterval keeps the watch poll cadence at a sane floor: non-positive
// values fall back to the default, and anything below minWatchInterval is
// raised to it so a stray --interval cannot tight-loop the API.
func clampWatchInterval(interval time.Duration) time.Duration {
	if interval <= 0 {
		return defaultWatchInterval
	}
	if interval < minWatchInterval {
		return minWatchInterval
	}
	return interval
}

// clearScreen emits the ANSI clear sequence only when stdout is an interactive
// terminal, so piping --watch output to a file or pager does not litter it with
// escape codes.
func clearScreen() {
	info, err := os.Stdout.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return
	}
	fmt.Print("\033[H\033[2J")
}

var clusterOperationsCmd = &cobra.Command{
	Use:     "operations",
	Aliases: []string{"executions"},
	Short:   "Manage executions (deployments and platform writes)",
	Long: `Commands to list, inspect, retry, and cancel executions and their steps.

Every command that takes an execution id also accepts its first 6 or more
characters. A short id is looked up among the most recent executions of the
active cluster, or of the organisation when no cluster is selected.`,
}

var clusterOperationsListCmd = &cobra.Command{
	Use:     "list [execution ID]",
	Aliases: []string{"ls"},
	Short:   "List executions for the active cluster, or show one by ID (no cluster needed)",
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		executionID := ""
		if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
			resolved, resolveError := resolveExecutionReference(cmd, args[0])
			if resolveError != nil {
				return resolveError
			}
			executionID = resolved
		}
		// One execution is read by its id alone, so it needs no cluster: an
		// organisation-level operation, such as a background cluster apply
		// that refused to create the cluster, has none to select.
		clusterID := ""
		if executionID == "" {
			cluster, err := resolveActiveCluster(cmd)
			if err != nil {
				return err
			}
			clusterID = cluster.ID
		}

		statusFlag, _ := cmd.Flags().GetStringSlice("status")
		failedOnly, _ := cmd.Flags().GetBool("failed")
		attentionFlag, _ := cmd.Flags().GetString("attention")
		attentionState, err := normaliseAttentionFlag(attentionFlag)
		if err != nil {
			return err
		}
		includeInternal, _ := cmd.Flags().GetBool("include-internal")
		includePipelineSteps, _ := cmd.Flags().GetBool("include-pipeline-steps")
		limit, _ := cmd.Flags().GetInt("limit")
		if limit <= 0 {
			limit = defaultExecutionsPageSize
		}

		format, err := structuredFormatFromFlags(cmd)
		if err != nil {
			return err
		}

		watch, _ := cmd.Flags().GetBool("watch")
		intervalFlag, _ := cmd.Flags().GetDuration("interval")
		interval := clampWatchInterval(intervalFlag)

		if watch && format != outputDefault {
			return fmt.Errorf("--watch cannot be combined with -o %s; structured output is rendered once", format)
		}

		statusList := statusFlag
		if failedOnly {
			statusList = append(statusList, "failed", "critical")
		}
		nameFilter, _ := cmd.Flags().GetString("name")
		noCollapse, _ := cmd.Flags().GetBool("no-collapse")
		query := executionsQuery{
			options: client.ListExecutionsOptions{
				ClusterID:                 clusterID,
				StatusList:                statusList,
				IncludeInternalExecutions: includeInternal,
				IncludePipelineSteps:      includePipelineSteps,
				AttentionState:            attentionState,
				Page:                      1,
				PageSize:                  limit,
			},
			nameFilter: strings.TrimSpace(nameFilter),
			limit:      limit,
		}

		if format != outputDefault {
			return renderExecutionsStructured(format, query, executionID)
		}

		if !watch {
			_, err := renderExecutionsOnce(query, executionID, true, !noCollapse)
			return err
		}

		for {
			clearScreen()
			fmt.Printf("Watching executions (every %s, press Ctrl+C to stop) - %s\n\n",
				interval, time.Now().Format("15:04:05"))
			keepWatching, err := renderExecutionsOnce(query, executionID, false, !noCollapse)
			if err != nil {
				return err
			}
			if !keepWatching {
				fmt.Println("\nAll executions have reached a terminal state. Stopping watch.")
				return nil
			}
			time.Sleep(interval)
		}
	},
}

// executionsQuery is one listing request: the API options, plus the parts of
// it the API cannot answer. The executions API takes no name filter, so a
// --name listing that read only the first page would hide exactly what the
// filter is for - on a cluster where one add-on reconciles every two minutes,
// the executions a person is looking for are hundreds of rows back (PLA-863).
type executionsQuery struct {
	options    client.ListExecutionsOptions
	nameFilter string
	limit      int
}

// needsPageWalk reports whether this query cannot be served by a single API
// call: a name filter has to be matched here, and a limit above one page has
// to be collected across pages, because an oversized page_size is refused.
func (query executionsQuery) needsPageWalk() bool {
	return query.nameFilter != "" || query.limit > maxExecutionsPageSize
}

// executionsPage is what one listing read: the executions it selected, and
// whether the page walk stopped at its cap with pages still unread. The
// second is the difference between "nothing matched" and "nothing matched in
// what was read", and a capped read must never be reported as the first.
type executionsPage struct {
	executions   []client.ExecutionSummary
	stoppedAtCap bool
}

// fetch returns the executions this query selects, newest first, at most
// `limit` of them.
func (query executionsQuery) fetch() (executionsPage, error) {
	if !query.needsPageWalk() {
		response, listError := apiClient.ListExecutions(query.options)
		if listError != nil {
			return executionsPage{}, fmt.Errorf("listing executions: %w", listError)
		}
		return executionsPage{executions: response.Result}, nil
	}

	pageOptions := query.options
	pageOptions.PageSize = maxExecutionsPageSize
	page := executionsPage{executions: make([]client.ExecutionSummary, 0, query.limit)}
	for pageNumber := 1; pageNumber <= maxExecutionsPagesWalked; pageNumber++ {
		pageOptions.Page = pageNumber
		response, listError := apiClient.ListExecutions(pageOptions)
		if listError != nil {
			return executionsPage{}, fmt.Errorf("listing executions: %w", listError)
		}
		for _, execution := range response.Result {
			if !executionMatchesName(execution, query.nameFilter) {
				continue
			}
			page.executions = append(page.executions, execution)
			if len(page.executions) >= query.limit {
				return page, nil
			}
		}
		if response.Pagination.TotalPages > 0 {
			if pageNumber >= response.Pagination.TotalPages {
				return page, nil
			}
		} else if len(response.Result) < maxExecutionsPageSize {
			// A platform that sends no pagination totals is out of rows once
			// it sends a short page.
			return page, nil
		}
		if pageNumber == maxExecutionsPagesWalked {
			page.stoppedAtCap = true
		}
	}
	return page, nil
}

// executionsReadCap is how many executions a capped walk got through, which
// is what a listing that stopped there has to say instead of "none".
func executionsReadCap() int {
	return maxExecutionsPagesWalked * maxExecutionsPageSize
}

// executionMatchesName reports whether an execution's name contains the
// filter, case-insensitively. Both the display name and the stored name are
// matched, because an add-on's name reaches the listing through either
// depending on what the execution was created by.
func executionMatchesName(execution client.ExecutionSummary, nameFilter string) bool {
	if nameFilter == "" {
		return true
	}
	lowered := strings.ToLower(nameFilter)
	return strings.Contains(strings.ToLower(execution.DisplayName), lowered) ||
		strings.Contains(strings.ToLower(execution.Name), lowered)
}

// renderExecutionsOnce prints either the executions table or a single
// execution detail, returning whether any rendered execution is still active
// (used to decide whether a --watch loop keeps polling). Drift enrichment is
// skipped in watch mode to avoid fetching full step results every poll tick.
func renderExecutionsOnce(
	query executionsQuery,
	executionID string,
	includeDrift bool,
	collapseRepeats bool,
) (keepWatching bool, err error) {
	if executionID != "" {
		var detail client.ExecutionDetail
		if includeDrift {
			detail, err = loadExecutionDetailWithDrift(executionID)
		} else {
			detail, err = apiClient.GetExecution(executionID)
		}
		if err != nil {
			return false, err
		}
		printExecutionDetail(detail)
		printExecutionStepDrift(detail)
		return !isTerminalExecutionStatus(detail.Execution.Status), nil
	}

	page, err := query.fetch()
	if err != nil {
		return false, err
	}
	executions := page.executions
	if len(executions) == 0 {
		switch {
		case query.nameFilter != "" && page.stoppedAtCap:
			fmt.Printf("No executions matching %q in the %d most recent executions, which is as far back as this listing reads. Narrow it with --failed or --status, or search for a shorter name.\n",
				query.nameFilter, executionsReadCap())
		case query.nameFilter != "":
			fmt.Printf("No executions matching %q for the active cluster.\n", query.nameFilter)
		default:
			fmt.Println("No executions found for the active cluster.")
		}
		return false, nil
	}
	renderExecutionsTable(executions, collapseRepeats)
	printExecutionsReadCapNotice(os.Stdout, query, page)

	for _, execution := range executions {
		if !isTerminalExecutionStatus(execution.Status) {
			return true, nil
		}
	}
	return false, nil
}

// renderExecutionsStructured prints the list response (or a single execution
// detail) using a structured -o format (json or yaml). --name narrows the
// rows here too, because it is a filter; collapsing repeats does not apply,
// because it is a way of reading the table and a script wants every row it
// asked for.
func renderExecutionsStructured(format outputFormat, query executionsQuery, executionID string) error {
	if executionID != "" {
		detail, err := loadExecutionDetailWithDrift(executionID)
		if err != nil {
			return err
		}
		return encodeStructured(os.Stdout, format, detail)
	}
	page, err := query.fetch()
	if err != nil {
		return err
	}
	// The cap notice is a hint about what was read, not part of the
	// document, so it goes to stderr and leaves stdout parseable.
	printExecutionsReadCapNotice(os.Stderr, query, page)
	return encodeStructured(os.Stdout, format, page.executions)
}

// printExecutionsReadCapNotice says when a listing stopped at the page cap
// with executions still unread, so rows that were never looked at are not
// mistaken for rows that do not exist.
func printExecutionsReadCapNotice(out io.Writer, query executionsQuery, page executionsPage) {
	if !page.stoppedAtCap {
		return
	}
	_, _ = fmt.Fprintf(out, "\nRead the %d most recent executions and stopped there; older ones may also match.\n",
		executionsReadCap())
	if query.nameFilter != "" {
		_, _ = fmt.Fprintf(out, "Narrow the listing with --failed or --status to reach further back for %q.\n", query.nameFilter)
	}
}

var clusterOperationsCancelCmd = &cobra.Command{
	Use:     "cancel <execution_id> [<execution_id>...]",
	Short:   "Cancel one or more running executions",
	Aliases: []string{"stop"},
	Args:    cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		executionIDs, resolveError := resolveExecutionReferences(cmd, args)
		if resolveError != nil {
			return resolveError
		}

		ctx, cancel := context.WithTimeout(context.Background(), executionRequestTimeout)
		defer cancel()

		if len(executionIDs) == 1 {
			result, err := apiClient.CancelExecution(ctx, executionIDs[0])
			if err != nil {
				return fmt.Errorf("cancelling execution: %w", err)
			}
			if rendered, err := renderStructured(cmd, result); rendered || err != nil {
				return err
			}
			fmt.Printf("Execution '%s' cancelled (status: %s)\n", result.ExecutionID, result.Status)
			return nil
		}

		result, err := apiClient.BatchCancelExecutions(ctx, executionIDs)
		if err != nil {
			return fmt.Errorf("cancelling executions: %w", err)
		}
		if rendered, err := renderStructured(cmd, result); rendered || err != nil {
			if err == nil && len(result.NotFound) > 0 {
				return fmt.Errorf("%d execution(s) not found", len(result.NotFound))
			}
			return err
		}
		if len(result.Cancelled) > 0 {
			fmt.Printf("Cancelled (%d):\n", len(result.Cancelled))
			for _, id := range result.Cancelled {
				fmt.Printf("  ✓ %s\n", id)
			}
		}
		if len(result.NotRunning) > 0 {
			fmt.Printf("Not running (%d):\n", len(result.NotRunning))
			for _, id := range result.NotRunning {
				fmt.Printf("  - %s\n", id)
			}
		}
		if len(result.NotFound) > 0 {
			fmt.Printf("Not found (%d):\n", len(result.NotFound))
			for _, id := range result.NotFound {
				fmt.Printf("  ✗ %s\n", id)
			}
			return fmt.Errorf("%d execution(s) not found", len(result.NotFound))
		}
		return nil
	},
}

var clusterOperationsCancelStepCmd = &cobra.Command{
	Use:     "cancel-step <execution_id> <step_id>",
	Aliases: []string{"cancel-job"},
	Short:   "Cancel a specific step within an execution",
	Args:    cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		executionID, resolveError := resolveExecutionReference(cmd, args[0])
		if resolveError != nil {
			return resolveError
		}

		ctx, cancel := context.WithTimeout(context.Background(), executionRequestTimeout)
		defer cancel()

		result, err := apiClient.CancelExecutionStep(ctx, executionID, args[1])
		if err != nil {
			return fmt.Errorf("cancelling step: %w", err)
		}
		if rendered, err := renderStructured(cmd, result); rendered || err != nil {
			return err
		}
		fmt.Printf("Step '%s' cancelled (status: %s)\n", result.StepID, result.Status)
		return nil
	},
}

var clusterOperationsRetryCmd = &cobra.Command{
	Use:   "retry <execution_id>",
	Short: "Retry a failed, cancelled or critical execution",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		executionID, resolveError := resolveExecutionReference(cmd, args[0])
		if resolveError != nil {
			return resolveError
		}

		ctx, cancel := context.WithTimeout(context.Background(), executionRequestTimeout)
		defer cancel()

		result, err := apiClient.RetryExecution(ctx, executionID)
		if err != nil {
			return fmt.Errorf("retrying execution: %w", err)
		}
		if rendered, err := renderStructured(cmd, result); rendered || err != nil {
			return err
		}
		fmt.Printf("Retry queued: %s (status: %s)\n", result.ID, result.Status)
		return nil
	},
}

var clusterOperationsStepsCmd = &cobra.Command{
	Use:     "steps <execution_id>",
	Aliases: []string{"jobs"},
	Short:   "List steps for a specific execution",
	Long: `List the steps of an execution with their status and error excerpt.

--results additionally fetches each step's job result - the structured
payload the scheduler recorded when the step finished (for example the
resources a teardown deleted, skipped, or failed to reclaim). Results are
printed under each step, and merged into the steps in -o json|yaml output.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		executionID, resolveError := resolveExecutionReference(cmd, args[0])
		if resolveError != nil {
			return resolveError
		}
		includeResults, _ := cmd.Flags().GetBool("results")

		format, err := structuredFormatFromFlags(cmd)
		if err != nil {
			return err
		}

		detail, err := loadExecutionDetailWithDrift(executionID)
		if err != nil {
			return fmt.Errorf("fetching execution: %w", err)
		}

		var resultsByStep map[string]client.StepResult
		if includeResults {
			resultsByStep, err = loadExecutionStepResults(executionID)
			if err != nil {
				return err
			}
		}

		if format != outputDefault {
			if includeResults {
				return encodeStructured(os.Stdout, format, executionDetailWithResults{
					ExecutionDetail: detail,
					StepResults:     orderedStepResults(detail, resultsByStep),
				})
			}
			return encodeStructured(os.Stdout, format, detail)
		}

		fmt.Printf("Execution: %s  Status: %s\n",
			detail.Execution.DisplayName,
			renderColouredStatus(displayedExecutionStatus(detail.Execution, detail.Steps)),
		)
		if detail.Execution.ErrorExcerpt != nil && *detail.Execution.ErrorExcerpt != "" {
			fmt.Printf("Error: %s\n", *detail.Execution.ErrorExcerpt)
		}
		fmt.Println()

		if len(detail.Steps) == 0 {
			fmt.Println("No steps found for this execution.")
			return nil
		}

		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.SetStyle(table.StyleRounded)
		t.AppendHeader(table.Row{"ID", "Name", "Status", "Error", "Created At", "Updated At"})
		t.SetColumnConfigs([]table.ColumnConfig{
			{Number: 1, WidthMin: 30},
			{Number: 2, WidthMin: 25},
			{Number: 3, WidthMin: 12},
			{Number: 4, WidthMin: 30, WidthMax: 60},
			{Number: 5, WidthMin: 20},
			{Number: 6, WidthMin: 20},
		})

		errorsCutShort := []errorCutShort{}
		for _, step := range detail.Steps {
			shownError := ""
			if step.ErrorExcerpt != nil {
				shownError = truncateString(*step.ErrorExcerpt, errorColumnLimit)
				if shownError != *step.ErrorExcerpt {
					errorsCutShort = append(errorsCutShort, errorCutShort{subject: step.ID + "  " + step.Name, text: *step.ErrorExcerpt})
				}
			}
			t.AppendRow(table.Row{
				step.ID,
				step.Name,
				renderColouredStatus(step.Status),
				shownError,
				formatOptionalTime(step.CreatedAt),
				formatOptionalTime(step.UpdatedAt),
			})
		}
		t.Render()
		printErrorsCutShort(os.Stdout, errorsCutShort)
		printExecutionStepDrift(detail)
		if includeResults {
			printExecutionStepResults(detail, resultsByStep)
		}
		return nil
	},
}

// executionDetailWithResults is the -o json|yaml shape of `steps --results`:
// the execution detail plus each step's recorded result, keyed by step id
// in step order, so scripts can join them without a second call.
type executionDetailWithResults struct {
	client.ExecutionDetail
	StepResults []client.StepResult `json:"step_results" yaml:"step_results"`
}

// loadExecutionStepResults fetches the execution's step results and indexes
// them by step id. A step that has not finished has no result row.
func loadExecutionStepResults(executionID string) (map[string]client.StepResult, error) {
	response, resultError := apiClient.GetExecutionResult(executionID)
	if resultError != nil {
		return nil, fmt.Errorf("fetching execution results %s: %w", executionID, resultError)
	}
	resultsByStep := make(map[string]client.StepResult, len(response.Results))
	for _, stepResult := range response.Results {
		resultsByStep[stepResult.StepID] = stepResult
	}
	return resultsByStep, nil
}

// orderedStepResults returns the results in the execution's step order,
// dropping steps without one.
func orderedStepResults(detail client.ExecutionDetail, resultsByStep map[string]client.StepResult) []client.StepResult {
	ordered := make([]client.StepResult, 0, len(resultsByStep))
	for _, step := range detail.Steps {
		if stepResult, found := resultsByStep[step.ID]; found {
			ordered = append(ordered, stepResult)
		}
	}
	return ordered
}

// printExecutionStepResults renders each step's result payload as indented
// JSON under a per-step heading; steps without a result are listed as such
// so a missing sweep is visible rather than silently absent.
func printExecutionStepResults(detail client.ExecutionDetail, resultsByStep map[string]client.StepResult) {
	fmt.Println()
	fmt.Println("Step results:")
	for _, step := range detail.Steps {
		stepResult, found := resultsByStep[step.ID]
		if !found || len(stepResult.Result) == 0 {
			fmt.Printf("  %s (%s): no result recorded\n", step.Name, step.ID)
			continue
		}
		encoded, marshalError := json.MarshalIndent(stepResult.Result, "    ", "  ")
		if marshalError != nil {
			fmt.Printf("  %s (%s): result could not be rendered: %v\n", step.Name, step.ID, marshalError)
			continue
		}
		fmt.Printf("  %s (%s):\n    %s\n", step.Name, step.ID, encoded)
	}
}

// normaliseAttentionFlag validates --attention: "open" keeps the failures
// that still need a person, "resolved" the ones a later run or the
// resource's own recovery already cleared; empty lists everything.
func normaliseAttentionFlag(value string) (string, error) {
	normalised := strings.ToLower(strings.TrimSpace(value))
	switch normalised {
	case "", "open", "resolved":
		return normalised, nil
	}
	return "", fmt.Errorf("--attention must be 'open' or 'resolved', got %q", value)
}

// renderAttention renders the derived attention state beside the status:
// nothing for an execution that did not fail (or a platform predating the
// field), "open" while a failure still needs a person, and "resolved"
// naming the later execution that cleared it when there is one.
func renderAttention(execution client.ExecutionSummary) string {
	switch execution.AttentionState {
	case "open":
		return text.FgYellow.Sprint("open")
	case "resolved":
		if execution.ResolvedByExecutionID != nil && *execution.ResolvedByExecutionID != "" {
			return text.FgGreen.Sprintf("resolved by %s", *execution.ResolvedByExecutionID)
		}
		return text.FgGreen.Sprint("resolved")
	}
	return ""
}

// collapsedExecutionRun is a run of consecutive executions the listing
// returned with the same name and a successful outcome, kept as one row.
// Count is 1 for every execution that stands on its own, which is every
// failure and anything with a different name beside it.
type collapsedExecutionRun struct {
	execution client.ExecutionSummary
	count     int
	earliest  *string
	latest    *string
}

// isCollapsibleExecution reports whether an execution says nothing a person
// needs row by row: it succeeded, so the only thing repeating it carries is
// that it happened again.
func isCollapsibleExecution(execution client.ExecutionSummary) bool {
	switch strings.ToLower(strings.TrimSpace(execution.Status)) {
	case "success", "succeeded":
		return true
	}
	return false
}

// isSameExecutionOperation reports whether two executions are the same piece
// of work repeated. The display name is what a person reads, but two
// different operations can carry the same one (and an older platform may send
// none at all), so the stored name and the type have to agree as well before
// a row is allowed to speak for another.
func isSameExecutionOperation(first client.ExecutionSummary, second client.ExecutionSummary) bool {
	return first.DisplayName == second.DisplayName &&
		first.Name == second.Name &&
		first.Type == second.Type
}

// collapseRepeatedExecutions folds each run of consecutive identical
// successful executions into a single row carrying how many there were and
// the window they span. An add-on reconciling every two minutes used to push
// the failures that explain an outage off the first page of the listing
// (PLA-863); collapsed, those 16 rows are one, and nothing that failed or
// differs from its neighbour is ever merged away.
func collapseRepeatedExecutions(executions []client.ExecutionSummary) []collapsedExecutionRun {
	runs := make([]collapsedExecutionRun, 0, len(executions))
	for _, execution := range executions {
		if len(runs) > 0 {
			previous := &runs[len(runs)-1]
			if isCollapsibleExecution(execution) && isCollapsibleExecution(previous.execution) &&
				isSameExecutionOperation(previous.execution, execution) {
				previous.count++
				previous.earliest = earlierTimestamp(previous.earliest, execution.CreatedAt)
				previous.latest = laterTimestamp(previous.latest, execution.UpdatedAt)
				continue
			}
		}
		runs = append(runs, collapsedExecutionRun{
			execution: execution,
			count:     1,
			earliest:  execution.CreatedAt,
			latest:    execution.UpdatedAt,
		})
	}
	return runs
}

// earlierTimestamp and laterTimestamp widen a collapsed row's window, so it
// spans its whole run whichever way the listing was ordered. A missing
// timestamp never wins.
func earlierTimestamp(current *string, candidate *string) *string {
	return chooseTimestamp(current, candidate, true)
}

func laterTimestamp(current *string, candidate *string) *string {
	return chooseTimestamp(current, candidate, false)
}

// chooseTimestamp picks the earlier or the later of two API timestamps.
// They are parsed rather than compared as text, because comparing RFC 3339
// as text only orders correctly while every timestamp carries the same
// offset; a mix of "Z" and "+02:00" would order wrong and give a collapsed
// row the wrong window. A timestamp that will not parse falls back to the
// text comparison rather than being dropped.
func chooseTimestamp(current *string, candidate *string, wantEarlier bool) *string {
	if candidate == nil || *candidate == "" {
		return current
	}
	if current == nil || *current == "" {
		return candidate
	}
	currentTime, currentError := time.Parse(time.RFC3339, *current)
	candidateTime, candidateError := time.Parse(time.RFC3339, *candidate)
	if currentError == nil && candidateError == nil {
		if candidateTime.Before(currentTime) == wantEarlier && !candidateTime.Equal(currentTime) {
			return candidate
		}
		return current
	}
	if (*candidate < *current) == wantEarlier && *candidate != *current {
		return candidate
	}
	return current
}

func renderExecutionsTable(executions []client.ExecutionSummary, collapseRepeats bool) {
	runs := make([]collapsedExecutionRun, 0, len(executions))
	if collapseRepeats {
		runs = collapseRepeatedExecutions(executions)
	} else {
		for _, execution := range executions {
			runs = append(runs, collapsedExecutionRun{
				execution: execution,
				count:     1,
				earliest:  execution.CreatedAt,
				latest:    execution.UpdatedAt,
			})
		}
	}

	t := table.NewWriter()
	t.SetOutputMirror(os.Stdout)
	t.SetStyle(table.StyleRounded)
	t.AppendHeader(table.Row{"ID", "Name", "Status", "Attention", "Steps (✓/✗/⟳)", "Error", "Created At", "Updated At"})
	t.SetColumnConfigs([]table.ColumnConfig{
		{Number: 1, WidthMin: 30},
		{Number: 2, WidthMin: 30},
		{Number: 3, WidthMin: 12},
		{Number: 4, WidthMin: 10},
		{Number: 5, WidthMin: 16},
		{Number: 6, WidthMin: 30, WidthMax: 60},
		{Number: 7, WidthMin: 20},
		{Number: 8, WidthMin: 20},
	})

	errorsCutShort := []errorCutShort{}
	for _, run := range runs {
		execution := run.execution
		summary := fmt.Sprintf("%d/%d/%d",
			execution.StepSummary.Succeeded,
			execution.StepSummary.Failed,
			execution.StepSummary.Running,
		)
		shownError := ""
		if execution.ErrorExcerpt != nil {
			shownError = truncateString(*execution.ErrorExcerpt, errorColumnLimit)
			if shownError != *execution.ErrorExcerpt {
				errorsCutShort = append(errorsCutShort, errorCutShort{subject: execution.ID + "  " + execution.DisplayName, text: *execution.ErrorExcerpt})
			}
		}
		displayName := execution.DisplayName
		if run.count > 1 {
			displayName = fmt.Sprintf("%s (x%d)", displayName, run.count)
		}
		t.AppendRow(table.Row{
			execution.ID,
			displayName,
			renderColouredStatus(displayedExecutionStatus(execution, nil)),
			renderAttention(execution),
			summary,
			shownError,
			formatOptionalTime(run.earliest),
			formatOptionalTime(run.latest),
		})
	}
	t.Render()
	printErrorsCutShort(os.Stdout, errorsCutShort)
	printCollapsedExecutionsNotice(os.Stdout, runs)
}

// errorColumnLimit is how much of an error the Error column of the
// executions and steps tables shows before cutting it short.
const errorColumnLimit = 80

// errorCutShort is one error a table cut short: the row it belongs to and
// the whole text the platform sent.
type errorCutShort struct {
	subject string
	text    string
}

// printErrorsCutShort prints, under a table, the whole text of every error
// its Error column cut short, so the part that says what failed is readable
// without -o json. Rows that failed with the same text are named together
// and the text is printed once: a reconcile loop fails the same way every
// time, and repeating it would bury the table.
func printErrorsCutShort(out io.Writer, entries []errorCutShort) {
	if len(entries) == 0 {
		return
	}
	subjectsByText := map[string][]string{}
	texts := []string{}
	isCutByPlatform := false
	for _, entry := range entries {
		if _, isSeen := subjectsByText[entry.text]; !isSeen {
			texts = append(texts, entry.text)
		}
		subjectsByText[entry.text] = append(subjectsByText[entry.text], entry.subject)
		if strings.HasSuffix(entry.text, "…") {
			isCutByPlatform = true
		}
	}
	_, _ = fmt.Fprintln(out, "\nErrors the table cut short, in full:")
	for _, errorText := range texts {
		for _, subject := range subjectsByText[errorText] {
			_, _ = fmt.Fprintf(out, "  %s\n", subject)
		}
		for _, line := range strings.Split(errorText, "\n") {
			_, _ = fmt.Fprintf(out, "    %s\n", line)
		}
	}
	if isCutByPlatform {
		_, _ = fmt.Fprintln(out, "\nAn error ending in … is as much as the platform keeps of it. "+
			"'ankra cluster operations steps <execution id> --results' prints what each step recorded.")
	}
}

// printCollapsedExecutionsNotice says what the table folded away and names
// the repeats long enough to be a reconcile loop rather than that many real
// changes - the add-on updating successfully every two minutes the customer
// had to spot by counting rows.
func printCollapsedExecutionsNotice(out io.Writer, runs []collapsedExecutionRun) {
	foldedAway := 0
	loopingNames := make([]collapsedExecutionRun, 0, len(runs))
	for _, run := range runs {
		if run.count > 1 {
			foldedAway += run.count - 1
		}
		if run.count >= collapsedRunLoopThreshold {
			loopingNames = append(loopingNames, run)
		}
	}
	if foldedAway == 0 {
		return
	}
	_, _ = fmt.Fprintf(out, "\n%d repeated successful execution(s) collapsed into the rows marked (xN). --no-collapse lists every one.\n",
		foldedAway)
	for _, run := range loopingNames {
		_, _ = fmt.Fprintf(out, "%q succeeded %d times with nothing else between them, which usually means it is reapplying without a change in desired state rather than %d real changes.\n",
			run.execution.DisplayName, run.count, run.count)
	}
}

// loadExecutionDetailWithDrift enriches best-effort: older platforms without
// the /result route (or permission failures) must not break the base command.
func loadExecutionDetailWithDrift(executionID string) (client.ExecutionDetail, error) {
	detail, detailError := apiClient.GetExecution(executionID)
	if detailError != nil {
		return client.ExecutionDetail{}, fmt.Errorf("fetching execution %s: %w", executionID, detailError)
	}
	if enrichError := apiClient.EnrichExecutionDetailWithDrift(&detail); enrichError != nil {
		fmt.Fprintf(os.Stderr, "Note: drift details unavailable: %v\n", enrichError)
	}
	return detail, nil
}

func printExecutionStepDrift(detail client.ExecutionDetail) {
	hasDrift := false
	for _, step := range detail.Steps {
		if len(step.DriftResources) > 0 {
			hasDrift = true
			break
		}
	}
	if !hasDrift {
		return
	}
	fmt.Println()
	fmt.Println("Drift detected:")
	for _, step := range detail.Steps {
		for _, driftResource := range step.DriftResources {
			resourceLabel := driftResource.Kind + "/" + driftResource.Name
			if driftResource.Namespace != "" {
				resourceLabel = driftResource.Kind + "/" + driftResource.Namespace + "/" + driftResource.Name
			}
			fmt.Printf("  step %s: %s (%s)\n", step.ID, resourceLabel, driftResource.DriftType)
			for _, path := range driftResource.Paths {
				fmt.Printf("    %s\n", path)
			}
		}
	}
}

func printExecutionDetail(detail client.ExecutionDetail) {
	fmt.Printf("Execution Details:\n")
	fmt.Printf("  ID: %s\n", detail.Execution.ID)
	fmt.Printf("  Name: %s\n", detail.Execution.DisplayName)
	fmt.Printf("  Type: %s\n", detail.Execution.Type)
	fmt.Printf("  Scope: %s\n", detail.Execution.Scope)
	fmt.Printf("  Initiated By: %s\n", executionInitiator(detail.Execution))
	fmt.Printf("  Status: %s\n", renderColouredStatus(displayedExecutionStatus(detail.Execution, detail.Steps)))
	if attention := renderAttention(detail.Execution); attention != "" {
		fmt.Printf("  Attention: %s\n", attention)
	}
	if detail.Execution.ErrorExcerpt != nil && *detail.Execution.ErrorExcerpt != "" {
		fmt.Printf("  Error: %s\n", *detail.Execution.ErrorExcerpt)
	}
	fmt.Printf("  Steps: %d total (✓ %d / ✗ %d / ⟳ %d / pending %d)\n",
		detail.StepSummary.Total,
		detail.StepSummary.Succeeded,
		detail.StepSummary.Failed,
		detail.StepSummary.Running,
		detail.StepSummary.Pending,
	)
	fmt.Printf("  Created At: %s\n", formatOptionalTime(detail.Execution.CreatedAt))
	fmt.Printf("  Updated At: %s\n", formatOptionalTime(detail.Execution.UpdatedAt))
	printExecutionStepErrors(os.Stdout, detail.Steps)
}

// printExecutionStepErrors names each step that recorded an error, with the
// whole text. The execution's own Error line carries only the first failing
// step's, and does not say which step that was.
func printExecutionStepErrors(out io.Writer, steps []client.ExecutionStep) {
	hasHeading := false
	for _, step := range steps {
		if step.ErrorExcerpt == nil || strings.TrimSpace(*step.ErrorExcerpt) == "" {
			continue
		}
		if !hasHeading {
			_, _ = fmt.Fprintln(out, "  Step errors:")
			hasHeading = true
		}
		_, _ = fmt.Fprintf(out, "    %s (%s):\n", step.Name, step.Status)
		for _, line := range strings.Split(*step.ErrorExcerpt, "\n") {
			_, _ = fmt.Fprintf(out, "      %s\n", line)
		}
	}
}

// executionInitiator says who started an execution, as far as the platform
// says: the name it gives for a member or one of the organisation's service
// principals, otherwise the recorded user id (someone the platform does not
// name to this organisation), otherwise that no user was recorded, which an
// automated run, an older operation and an older platform all report.
func executionInitiator(execution client.ExecutionSummary) string {
	if execution.InitiatedBy != nil && *execution.InitiatedBy != "" {
		return *execution.InitiatedBy
	}
	if execution.UserID != nil && *execution.UserID != "" {
		return "user " + *execution.UserID
	}
	return "not recorded (an automated run or an older operation)"
}

func renderColouredStatus(status string) string {
	switch strings.ToLower(status) {
	case "success":
		return text.FgGreen.Sprint("✓ " + status)
	case "failed", "critical":
		return text.FgRed.Sprint("✗ " + status)
	case "cancelled", "cancelling", "stopping":
		return text.FgHiBlack.Sprint("⊘ " + status)
	case executionRefusedStatus:
		return text.FgYellow.Sprint("⊘ " + status)
	default:
		return text.FgYellow.Sprint("⟳ " + status)
	}
}

func formatOptionalTime(value *string) string {
	if value == nil || *value == "" {
		return "-"
	}
	return formatTimeAgo(*value)
}

func truncateString(value string, maxLen int) string {
	if len(value) <= maxLen {
		return value
	}
	return value[:maxLen-1] + "…"
}

func init() {
	clusterOperationsListCmd.Flags().StringSlice("status", nil, "Filter by execution status (repeatable). Examples: failed, critical, running")
	clusterOperationsListCmd.Flags().Bool("failed", false, "Shortcut for --status failed --status critical")
	clusterOperationsListCmd.Flags().String("attention", "", "Keep only executions in this attention state: 'open' (a failure that still needs you) or 'resolved' (a later run or the resource's own recovery cleared it)")
	clusterOperationsListCmd.Flags().String("name", "",
		"Keep only executions whose name contains this text, case-insensitive: an add-on, manifest or stack name, for example 'kyverno'")
	clusterOperationsListCmd.Flags().Bool("no-collapse", false,
		"List every execution, instead of folding a run of identical successful ones into one row with a count")
	clusterOperationsListCmd.Flags().Int("limit", defaultExecutionsPageSize,
		"Maximum number of executions to return. Above 100, or with --name, the listing walks the API's pages instead of asking for one oversized page")
	clusterOperationsListCmd.Flags().Bool("include-internal", false,
		"Also list the platform's internal maintenance executions, such as the GitOps reconcile snapshot push, which the default listing hides")
	clusterOperationsListCmd.Flags().Bool("include-pipeline-steps", false,
		"Also list the steps and workspace cleanups of the Ankra Pipelines runs a CI cluster hosts, which the default listing leaves out because they are not changes to the cluster")
	clusterOperationsListCmd.Flags().BoolP("watch", "w", false,
		"Continuously poll and refresh until all executions reach a terminal state")
	clusterOperationsListCmd.Flags().Duration("interval", defaultWatchInterval,
		"Polling interval used when --watch is set")
	clusterOperationsListCmd.Flags().StringP("output", "o", "",
		"Output format: json or yaml (default: human-readable)")
	clusterOperationsStepsCmd.Flags().StringP("output", "o", "",
		"Output format: json or yaml (default: human-readable)")
	clusterOperationsStepsCmd.Flags().Bool("results", false,
		"Also fetch and show each step's recorded job result (what the step created, deleted, skipped, or failed to reclaim)")
	registerStructuredOutputFlags(
		clusterOperationsCancelCmd,
		clusterOperationsCancelStepCmd,
		clusterOperationsRetryCmd,
	)

	clusterOperationsCmd.AddCommand(clusterOperationsListCmd)
	clusterOperationsCmd.AddCommand(clusterOperationsCancelCmd)
	clusterOperationsCmd.AddCommand(clusterOperationsCancelStepCmd)
	clusterOperationsCmd.AddCommand(clusterOperationsStepsCmd)
	clusterOperationsCmd.AddCommand(clusterOperationsRetryCmd)

	clusterCmd.AddCommand(clusterOperationsCmd)
}
