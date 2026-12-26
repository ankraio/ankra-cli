package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// The family is `log-store`, not `logs query`, for the reason `cluster
// logs-ship` is not `cluster logs ship`: `cluster logs` takes a pod name, so a
// pod named "query" would become a subcommand.

const logStoreWindowHelp = `The window is the last hour unless --since, or --start and --end, say otherwise.
Lines come from the cluster's own connected log source, or from Ankra's hosted
logs when it has none; --source chooses one.`

func newClusterLogStoreCommand() *cobra.Command {
	logStoreCommand := &cobra.Command{
		Use:   "log-store",
		Short: "Search and count the logs kept for a cluster",
		Long: `Search and count the logs kept for a cluster, those of pods that are gone too.
'ankra cluster logs' reads a running pod instead.

` + logStoreWindowHelp,
		Example: `  ankra cluster log-store query --namespace shop --level error --since 6h
  ankra cluster log-store fields --field level --field pod
  ankra cluster log-store patterns --namespace shop
  ankra cluster log-store volume --since 24h --step 1h`,
	}
	logStoreCommand.AddCommand(newLogStoreQueryCommand(), newLogStoreFieldsCommand(), newLogStorePatternsCommand(), newLogStoreVolumeCommand())
	return logStoreCommand
}

func registerLogStoreFlags(command *cobra.Command) {
	flags := command.Flags()
	flags.String("cluster", "", "The cluster, by name or id (the selected one when left out)")
	flags.String("source", "", "auto, connected (the cluster's own log source) or ankra_hosted")
	flags.String("since", "", "How far back to read: 30s, 15m, 6h, 7d or 2w (1h when left out)")
	flags.String("start", "", "Where the window starts, in RFC 3339, instead of --since")
	flags.String("end", "", "Where the window ends, in RFC 3339 (now when left out)")
	flags.StringArrayP("namespace", "n", nil, "Only lines of this namespace (repeatable)")
	flags.StringArray("pod", nil, "Only lines of this pod (repeatable)")
	flags.StringArrayP("container", "c", nil, "Only lines of this container (repeatable)")
	flags.String("search", "", "Only lines that hold these words")
	flags.StringArray("level", nil, "Only lines of this level: error, warn, info, debug or other (repeatable)")
	flags.StringArray("route", nil, "Only lines of this HTTP route, on Ankra's hosted logs (repeatable)")
	flags.StringArray("status", nil, "Only lines of this HTTP status, on Ankra's hosted logs (repeatable)")
	flags.StringArray("exclude-pod", nil, "Leave out lines of this pod (repeatable)")
	flags.StringArray("exclude-level", nil, "Leave out lines of this level (repeatable)")
	flags.StringArray("exclude-word", nil, "Leave out lines that hold this word (repeatable)")
	flags.StringArray("exclude-route", nil, "Leave out lines of this HTTP route (repeatable)")
	flags.StringArray("exclude-status", nil, "Leave out lines of this HTTP status (repeatable)")
}

// logStoreRequestFromFlags reads the window and the filters the four reads
// share. The platform checks every value and refuses in its own words.
func logStoreRequestFromFlags(command *cobra.Command) (client.LogStoreRequest, error) {
	flags := command.Flags()
	if flags.Changed("since") && flags.Changed("start") {
		return client.LogStoreRequest{}, withExitCode(exitUsage, errors.New("pass --since or --start, not both"))
	}
	text := func(name string) string {
		value, _ := flags.GetString(name)
		return strings.TrimSpace(value)
	}
	list := func(name string) []string {
		values, _ := flags.GetStringArray(name)
		return trimmedValues(values)
	}
	request := client.LogStoreRequest{Source: text("source"), Since: text("since"), Start: text("start"), End: text("end"),
		Namespaces: list("namespace"), Pods: list("pod"), Containers: list("container"), Search: text("search"),
		Levels: list("level"), Routes: list("route"), Statuses: list("status")}
	exclusions := client.LogStoreExclusions{Pods: list("exclude-pod"), Levels: list("exclude-level"),
		Words: list("exclude-word"), Routes: list("exclude-route"), Statuses: list("exclude-status")}
	if len(exclusions.Pods)+len(exclusions.Levels)+len(exclusions.Words)+len(exclusions.Routes)+len(exclusions.Statuses) > 0 {
		request.Exclude = &exclusions
	}
	return request, nil
}

// logStoreSteps are the widths a read picks from when --step is left out.
var logStoreSteps = []time.Duration{10 * time.Second, 30 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute,
	time.Hour, 3 * time.Hour, 6 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour}

const logStoreMostSteps = 48

var logStoreSincePattern = regexp.MustCompile(`^(\d{1,6})([smhdw])$`)

var logStoreSinceUnits = map[string]time.Duration{"s": time.Second, "m": time.Minute, "h": time.Hour,
	"d": 24 * time.Hour, "w": 7 * 24 * time.Hour}

// logStoreStep reads --step, or picks the narrowest width that covers the
// window in at most logStoreMostSteps steps. A window it cannot read is taken
// as the default hour, and the platform refuses it.
func logStoreStep(command *cobra.Command, request client.LogStoreRequest, now time.Time) (int, error) {
	if command.Flags().Changed("step") {
		step, _ := command.Flags().GetDuration("step")
		if step < time.Second || step%time.Second != 0 {
			return 0, withExitCode(exitUsage, fmt.Errorf("--step takes a whole number of seconds, such as 30s, 5m or 1h, not %s", step))
		}
		return int(step / time.Second), nil
	}
	window := logStoreWindow(request, now)
	for _, step := range logStoreSteps {
		if window <= step*logStoreMostSteps {
			return int(step / time.Second), nil
		}
	}
	return int(logStoreSteps[len(logStoreSteps)-1] / time.Second), nil
}

func logStoreWindow(request client.LogStoreRequest, now time.Time) time.Duration {
	if start, startError := time.Parse(time.RFC3339, request.Start); startError == nil {
		end := now
		if parsed, endError := time.Parse(time.RFC3339, request.End); endError == nil {
			end = parsed
		}
		return end.Sub(start)
	}
	if match := logStoreSincePattern.FindStringSubmatch(request.Since); match != nil {
		amount, _ := strconv.Atoi(match[1])
		unit := logStoreSinceUnits[match[2]]
		return min(time.Duration(amount), math.MaxInt64/unit) * unit
	}
	return time.Hour
}

// logStoreAnswer is what every read says about where it read.
type logStoreAnswer struct {
	Provider string `json:"provider"`
	Source   string `json:"source"`
	Note     string `json:"note"`
	Start    string `json:"start"`
	End      string `json:"end"`
	KeptDays *int   `json:"kept_days"`
}

func (answer logStoreAnswer) print(out io.Writer) {
	store := answer.Provider
	if answer.Source == "ankra_hosted" {
		store = "Ankra's hosted logs"
	}
	_, _ = fmt.Fprintf(out, "%s to %s, from %s", answer.Start, answer.End, orDash(store))
	if answer.KeptDays != nil {
		_, _ = fmt.Fprintf(out, ", which keep a line for at most %d days", *answer.KeptDays)
	}
	_, _ = fmt.Fprintln(out)
	if answer.Note != "" {
		_, _ = fmt.Fprintln(out, answer.Note)
	}
}

type logStoreEntry struct {
	Timestamp time.Time         `json:"timestamp"`
	Line      string            `json:"line"`
	Labels    map[string]string `json:"labels"`
}

func newLogStoreQueryCommand() *cobra.Command {
	queryCommand := newOperationCommand(operationCommand{
		use:   "query",
		short: "Read the lines that match",
		long: `Read the lines that match, newest first. One read answers at most 1000 lines;
--cursor goes on where the read before stopped.

` + logStoreWindowHelp + `

--raw-query sends a query in the store's own language (LogsQL, LogQL or an
Elasticsearch query string) and does not go with --level, --route, --status or
the --exclude flags.`,
		example: `  ankra cluster log-store query --namespace shop --level error --since 6h
  ankra cluster log-store query --search "connection refused" --exclude-pod shop-canary-0
  ankra cluster log-store query --start 2026-12-24T10:00:00Z --end 2026-12-24T11:00:00Z -o json`,
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, _ []string) (json.RawMessage, error) {
			request, requestError := logStoreRequestFromFlags(command)
			if requestError != nil {
				return nil, requestError
			}
			flags := command.Flags()
			request.RawQuery, _ = flags.GetString("raw-query")
			request.Cursor, _ = flags.GetString("cursor")
			request.IncludeRecord, _ = flags.GetBool("record")
			request.Limit, _ = flags.GetInt("limit")
			if request.Limit < 0 || (flags.Changed("limit") && request.Limit == 0) {
				return nil, withExitCode(exitUsage, errors.New("--limit takes 1 to 1000"))
			}
			if isOldestFirst, _ := flags.GetBool("oldest-first"); isOldestFirst {
				request.Direction = "forward"
			}
			return readLogStore(command, "reading the logs", request, apiClient.QueryClusterLogStore)
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var answer struct {
				logStoreAnswer
				Entries           []logStoreEntry `json:"entries"`
				TotalHits         int             `json:"total_hits"`
				TotalHitsRelation string          `json:"total_hits_relation"`
				Truncated         bool            `json:"truncated"`
				NextCursor        *string         `json:"next_cursor"`
			}
			if decodeError := decodeDocument(document, &answer); decodeError != nil {
				return decodeError
			}
			for _, entry := range answer.Entries {
				_, _ = fmt.Fprintf(out, "%s %s %s\n", entry.Timestamp.UTC().Format(time.RFC3339), logStoreWriter(entry.Labels), entry.Line)
			}
			switch {
			case len(answer.Entries) > 0:
			case answer.TotalHits > 0 || answer.Truncated || stringValue(answer.NextCursor) != "":
				_, _ = fmt.Fprintln(out, "This read answered no line, although lines match.")
			default:
				_, _ = fmt.Fprintln(out, "No line matches.")
			}
			atLeast := ""
			if answer.TotalHitsRelation == "gte" {
				atLeast = "at least "
			}
			_, _ = fmt.Fprintf(out, "%d of %s%d matching lines, ", len(answer.Entries), atLeast, answer.TotalHits)
			answer.print(out)
			if next := stringValue(answer.NextCursor); next != "" {
				_, _ = fmt.Fprintf(out, "There are more: add --cursor %s\n", next)
			} else if answer.Truncated {
				_, _ = fmt.Fprintln(out, "There are more lines than are shown: narrow the window or the filters.")
			}
			return nil
		},
	})
	registerLogStoreFlags(queryCommand)
	queryCommand.Flags().String("raw-query", "", "A query in the store's own language")
	queryCommand.Flags().Int("limit", 0, "The most lines to read, 1 to 1000 (100 when left out)")
	queryCommand.Flags().Bool("oldest-first", false, "Read the oldest lines first")
	queryCommand.Flags().String("cursor", "", "Where the read before stopped")
	queryCommand.Flags().Bool("record", false, "Answer each line's fields too, in -o json or yaml")
	return queryCommand
}

func readLogStore(command *cobra.Command, action string, request client.LogStoreRequest,
	read func(ctx context.Context, clusterID string, request client.LogStoreRequest) (json.RawMessage, error)) (json.RawMessage, error) {
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return nil, resolveError
	}
	document, readError := read(command.Context(), cluster.ID, request)
	if readError != nil {
		return nil, fmt.Errorf("%s: %w", action, readError)
	}
	return document, nil
}

// logStoreWriter names who wrote a line: namespace, pod and container, as far
// as the store kept them.
func logStoreWriter(labels map[string]string) string {
	parts := []string{}
	for _, key := range []string{"namespace", "pod", "container"} {
		if value := labels[key]; value != "" {
			parts = append(parts, value)
		}
	}
	return orDash(strings.Join(parts, "/"))
}

func newLogStoreFieldsCommand() *cobra.Command {
	fieldsCommand := newOperationCommand(operationCommand{
		use:   "fields",
		short: "Count the matching lines by the values of a field",
		long: `Count the matching lines by the values of one to eight fields: level, pod, route,
status, health_checks, or record.<key> for a field of the application's own
log record. A field the store cannot count says why instead of showing no
values.

` + logStoreWindowHelp,
		example: `  ankra cluster log-store fields --field level --field pod --namespace shop
  ankra cluster log-store fields --field record.logger --since 24h`,
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, _ []string) (json.RawMessage, error) {
			request, requestError := logStoreRequestFromFlags(command)
			if requestError != nil {
				return nil, requestError
			}
			fields, _ := command.Flags().GetStringArray("field")
			request.Fields = trimmedValues(fields)
			if len(request.Fields) == 0 {
				return nil, withExitCode(exitUsage, errors.New("--field is required: level, pod, route, status, health_checks or record.<key>"))
			}
			return readLogStore(command, "counting the log fields", request, apiClient.CountClusterLogStoreFields)
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var answer struct {
				logStoreAnswer
				Fields []struct {
					Field  string  `json:"field"`
					State  string  `json:"state"`
					Note   *string `json:"note"`
					Values []struct {
						Value string `json:"value"`
						Count int64  `json:"count"`
					} `json:"values"`
					ValuesCapped      bool   `json:"values_capped"`
					DistinctValues    *int64 `json:"distinct_values"`
					LinesWithoutValue *int64 `json:"lines_without_value"`
					CountsAreExact    bool   `json:"counts_are_exact"`
				} `json:"fields"`
			}
			if decodeError := decodeDocument(document, &answer); decodeError != nil {
				return decodeError
			}
			for _, field := range answer.Fields {
				_, _ = fmt.Fprintf(out, "%s\n", field.Field)
				if field.State != "counted" {
					_, _ = fmt.Fprintf(out, "  Not counted: %s\n", orDash(stringValue(field.Note)))
					continue
				}
				if len(field.Values) == 0 {
					_, _ = fmt.Fprintln(out, "  No matching line has a value.")
				}
				for _, value := range field.Values {
					_, _ = fmt.Fprintf(out, "  %8d  %s\n", value.Count, value.Value)
				}
				if field.LinesWithoutValue != nil && *field.LinesWithoutValue > 0 {
					_, _ = fmt.Fprintf(out, "  %8d  (no value)\n", *field.LinesWithoutValue)
				}
				if field.ValuesCapped {
					more := "more values than are shown"
					if field.DistinctValues != nil {
						more = strconv.FormatInt(*field.DistinctValues, 10) + " values in all"
					}
					_, _ = fmt.Fprintf(out, "  The most frequent %d are shown; there are %s.\n", len(field.Values), more)
				}
				if !field.CountsAreExact {
					_, _ = fmt.Fprintln(out, "  The store estimates these counts.")
				}
			}
			answer.print(out)
			return nil
		},
	})
	registerLogStoreFlags(fieldsCommand)
	fieldsCommand.Flags().StringArray("field", nil, "The field to count by (repeatable, at most eight; required)")
	return fieldsCommand
}

func newLogStorePatternsCommand() *cobra.Command {
	patternsCommand := newOperationCommand(operationCommand{
		use:   "patterns",
		short: "Group the newest matching lines into patterns",
		long: `Group the newest matching lines into patterns, the most frequent first, and say
which are new. The answer says when more lines match than were grouped: the
counts are then of the newest lines only.

` + logStoreWindowHelp,
		example:   "  ankra cluster log-store patterns --namespace shop --level error --since 24h",
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, _ []string) (json.RawMessage, error) {
			request, requestError := logStoreRequestFromFlags(command)
			if requestError != nil {
				return nil, requestError
			}
			step, stepError := logStoreStep(command, request, time.Now())
			if stepError != nil {
				return nil, stepError
			}
			request.StepSeconds = step
			request.RawQuery, _ = command.Flags().GetString("raw-query")
			return readLogStore(command, "reading the log patterns", request, apiClient.ReadClusterLogStorePatterns)
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var answer struct {
				logStoreAnswer
				Patterns []struct {
					Level     string    `json:"level"`
					Namespace string    `json:"namespace"`
					Container string    `json:"container"`
					Pattern   string    `json:"pattern"`
					Count     int       `json:"count"`
					LastSeen  time.Time `json:"last_seen"`
					History   string    `json:"history"`
				} `json:"patterns"`
				DistinctPatterns  int    `json:"distinct_patterns"`
				PatternsTruncated bool   `json:"patterns_truncated"`
				SampledLines      int    `json:"sampled_lines"`
				TotalHits         int    `json:"total_hits"`
				TotalHitsRelation string `json:"total_hits_relation"`
				CountsAreExact    bool   `json:"counts_are_exact"`
			}
			if decodeError := decodeDocument(document, &answer); decodeError != nil {
				return decodeError
			}
			switch {
			case len(answer.Patterns) == 0 && answer.TotalHits > 0:
				_, _ = fmt.Fprintln(out, "This read grouped no line, although lines match.")
			case len(answer.Patterns) == 0:
				_, _ = fmt.Fprintln(out, "No line matches.")
			default:
				rows := make([]table.Row, 0, len(answer.Patterns))
				for _, pattern := range answer.Patterns {
					rows = append(rows, table.Row{pattern.Count, pattern.Level, orDash(strings.Trim(pattern.Namespace+"/"+pattern.Container, "/")),
						pattern.History, pattern.LastSeen.UTC().Format(time.RFC3339), pattern.Pattern})
				}
				renderRoundedTable(out, table.Row{"Lines", "Level", "Written by", "History", "Last seen", "Pattern"}, rows)
			}
			if answer.PatternsTruncated {
				_, _ = fmt.Fprintf(out, "The most frequent %d of %d patterns are shown.\n", len(answer.Patterns), answer.DistinctPatterns)
			}
			if !answer.CountsAreExact {
				atLeast := ""
				if answer.TotalHitsRelation == "gte" {
					atLeast = "at least "
				}
				_, _ = fmt.Fprintf(out, "Only the newest %d of %s%d matching lines were grouped, so the counts are of those.\n", answer.SampledLines, atLeast, answer.TotalHits)
			}
			answer.print(out)
			return nil
		},
	})
	registerLogStoreFlags(patternsCommand)
	patternsCommand.Flags().String("raw-query", "", "A query in the store's own language")
	patternsCommand.Flags().Duration("step", 0, "The width of each pattern's bars in -o json, such as 5m (fits the window when left out)")
	return patternsCommand
}

func newLogStoreVolumeCommand() *cobra.Command {
	volumeCommand := newOperationCommand(operationCommand{
		use:       "volume",
		short:     "Count the matching lines over time, by level",
		long:      "Count the matching lines per step of the window, by level.\n\n" + logStoreWindowHelp,
		example:   "  ankra cluster log-store volume --namespace shop --since 24h --step 1h",
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, _ []string) (json.RawMessage, error) {
			request, requestError := logStoreRequestFromFlags(command)
			if requestError != nil {
				return nil, requestError
			}
			step, stepError := logStoreStep(command, request, time.Now())
			if stepError != nil {
				return nil, stepError
			}
			request.StepSeconds = step
			return readLogStore(command, "counting the log lines", request, apiClient.CountClusterLogStoreVolume)
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var answer struct {
				logStoreAnswer
				StepSeconds int  `json:"step_seconds"`
				Exact       bool `json:"exact"`
				Buckets     []struct {
					Start  time.Time        `json:"start"`
					Total  int64            `json:"total"`
					Levels map[string]int64 `json:"levels"`
				} `json:"buckets"`
			}
			if decodeError := decodeDocument(document, &answer); decodeError != nil {
				return decodeError
			}
			rows := make([]table.Row, 0, len(answer.Buckets))
			total := int64(0)
			for _, bucket := range answer.Buckets {
				total += bucket.Total
				rows = append(rows, table.Row{bucket.Start.UTC().Format(time.RFC3339), bucket.Total, bucket.Levels["error"], bucket.Levels["warn"],
					bucket.Levels["info"], bucket.Levels["debug"], bucket.Levels["other"]})
			}
			if len(rows) > 0 {
				renderRoundedTable(out, table.Row{"From", "Lines", "Error", "Warn", "Info", "Debug", "Other"}, rows)
			}
			_, _ = fmt.Fprintf(out, "%d lines in steps of %s, ", total, time.Duration(answer.StepSeconds)*time.Second)
			answer.print(out)
			if !answer.Exact {
				_, _ = fmt.Fprintln(out, "The store estimates these counts.")
			}
			return nil
		},
	})
	registerLogStoreFlags(volumeCommand)
	volumeCommand.Flags().Duration("step", 0, "The width of a step, such as 5m or 1h (fits the window when left out)")
	return volumeCommand
}

func init() {
	clusterCmd.AddCommand(newClusterLogStoreCommand())
}
