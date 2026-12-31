package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	registryRetentionRunDefaultTimeout = 30 * time.Minute

	// registryRetentionRunReadAttempts is how many reads in a row may fail
	// before --wait gives up. The cleanup runs on the registry whether or
	// not one read of it succeeds.
	registryRetentionRunReadAttempts = 3

	registryRetentionStatusHint = "ankra registry storage retention status"
)

// registryRetentionRunPollInterval is how often --wait reads the cleanup.
// Tests shorten it.
var registryRetentionRunPollInterval = 5 * time.Second

// registryRetentionWaitedRun is what `retention run --wait -o json` prints:
// the answer of `retention run`, with each project's outcome added.
type registryRetentionWaitedRun struct {
	Projects     []registryRetentionWaitedProject `json:"projects" yaml:"projects"`
	SpaceFreedAt string                           `json:"space_freed_at" yaml:"space_freed_at"`
}

// registryRetentionWaitedProject is one project's start and outcome. Outcome
// is the started cleanup's own, nil when none started and when it could not be
// followed to its end. LaterOutcome is set instead when another cleanup had
// ended before the started one's result was read: the started one is over then,
// and the later one's counts say nothing about what it removed.
type registryRetentionWaitedProject struct {
	client.RegistryRetentionRunProject `yaml:",inline"`
	Outcome                            *client.RegistryRetentionRunOutcome `json:"outcome" yaml:"outcome"`
	LaterOutcome                       *client.RegistryRetentionRunOutcome `json:"later_outcome,omitempty" yaml:"later_outcome,omitempty"`

	// UnreadReason is why the registry could not be read the last time, empty
	// when it could. It tells a cleanup nothing is known about from one that
	// had not finished when the wait ended.
	UnreadReason string `json:"unread_reason,omitempty" yaml:"unread_reason,omitempty"`
}

// ended is the cleanup that ended the wait for this project, nil while there
// is none.
func (project registryRetentionWaitedProject) ended() *client.RegistryRetentionRunOutcome {
	if project.Outcome != nil {
		return project.Outcome
	}
	return project.LaterOutcome
}

func newRegistryRetentionRunCommand() *cobra.Command {
	runCommand := &cobra.Command{
		Use:   "run",
		Short: "Clean up now instead of at the daily run",
		Long: `Start the retention cleanup now instead of at its daily time: images the policy
does not keep are deleted. They stop counting against the storage limit when
the cleanup finishes.

With --wait the command follows the cleanup to its end and says how many images
it removed and kept. It then exits non-zero if a registry project was not
cleaned up: 1 when a cleanup did not start or failed, 5 when --timeout expired
first, 9 when the registry did not name the run, so it cannot be followed. The
cleanup keeps running either way; '` + registryRetentionStatusHint + `'
shows the latest one.`,
		Example: "  ankra registry storage retention run\n  ankra registry storage retention run --wait",
		Args:    cobra.NoArgs,
		RunE:    runRegistryRetentionRun,
	}
	runCommand.Flags().Bool("wait", false, "Follow the cleanup until it finishes and say what it removed and kept")
	runCommand.Flags().Duration("timeout", registryRetentionRunDefaultTimeout, "How long --wait waits before giving up on the cleanup")
	registerStructuredOutputFlags(runCommand)
	return runCommand
}

func newRegistryRetentionStatusCommand() *cobra.Command {
	statusCommand := &cobra.Command{
		Use:   "status",
		Short: "Show what the latest cleanup removed and kept",
		Long: `Show the latest retention cleanup of every registry project: when it ran,
whether the daily schedule or a person started it, and how many images it
removed and kept.`,
		Example: "  ankra registry storage retention status\n  ankra registry storage retention status -o json",
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			outcomes, readError := apiClient.GetRegistryRetentionRun(command.Context())
			if readError != nil {
				return registryRetentionStatusRouteError(readError)
			}
			if outcomes.Projects == nil {
				outcomes.Projects = []client.RegistryRetentionRunOutcome{}
			}
			if rendered, renderError := renderStructured(command, outcomes); rendered || renderError != nil {
				return renderError
			}
			out := command.OutOrStdout()
			if len(outcomes.Projects) == 0 {
				_, _ = fmt.Fprintln(out, "No registry project to clean up.")
				return nil
			}
			for _, outcome := range outcomes.Projects {
				_, _ = fmt.Fprintf(out, "  %s: %s%s\n", outcome.Project, describeRegistryRetentionOutcome(outcome),
					describeRegistryRetentionRunOrigin(outcome))
			}
			return nil
		},
	}
	registerStructuredOutputFlags(statusCommand)
	return statusCommand
}

func runRegistryRetentionRun(command *cobra.Command, _ []string) error {
	if _, formatError := structuredFormatFromFlags(command); formatError != nil {
		return formatError
	}
	wait, _ := command.Flags().GetBool("wait")
	timeout, _ := command.Flags().GetDuration("timeout")
	if command.Flags().Changed("timeout") && !wait {
		return withExitCode(exitUsage, errors.New("--timeout needs --wait"))
	}
	if timeout <= 0 {
		return withExitCode(exitUsage, errors.New("--timeout must be longer than 0"))
	}
	run, runError := apiClient.RunRegistryRetention(command.Context())
	if runError != nil {
		return registryStorageRouteError(runError)
	}
	if run.Projects == nil {
		run.Projects = []client.RegistryRetentionRunProject{}
	}
	if wait {
		return followRegistryRetentionRun(command, run, timeout)
	}
	if rendered, renderError := renderStructured(command, run); rendered || renderError != nil {
		return renderError
	}
	out := command.OutOrStdout()
	if len(run.Projects) == 0 {
		_, _ = fmt.Fprintln(out, "No registry project to clean up.")
		return nil
	}
	hasStarted := false
	for _, project := range run.Projects {
		if project.Started {
			hasStarted = true
			_, _ = fmt.Fprintf(out, "  %s: cleanup started\n", project.Project)
			continue
		}
		_, _ = fmt.Fprintf(out, "  %s: %s\n", project.Project, describeRegistryRetentionNotStarted(project))
	}
	if !hasStarted {
		return nil
	}
	if run.SpaceFreedAt != "" {
		_, _ = fmt.Fprintf(out, "Deleted images stop counting against the storage limit %s.\n", run.SpaceFreedAt)
	}
	_, _ = fmt.Fprintf(out, "See what it removed: %s\n", registryRetentionStatusHint)
	return nil
}

// followRegistryRetentionRun waits for every cleanup the run started, prints
// what each came to, and fails when a project was not cleaned up. What is
// known is printed before the failure, a timeout included.
func followRegistryRetentionRun(command *cobra.Command, run *client.RegistryRetentionRun, timeout time.Duration) error {
	waited := registryRetentionWaitedRun{SpaceFreedAt: run.SpaceFreedAt,
		Projects: make([]registryRetentionWaitedProject, 0, len(run.Projects))}
	for _, project := range run.Projects {
		waited.Projects = append(waited.Projects, registryRetentionWaitedProject{RegistryRetentionRunProject: project})
	}
	waitContext, cancelWait := context.WithTimeout(command.Context(), timeout)
	defer cancelWait()
	outcomeError := awaitRegistryRetentionOutcomes(waitContext, command.ErrOrStderr(), waited.Projects)
	if outcomeError == nil {
		outcomeError = registryRetentionWaitedFailure(waited.Projects)
	}

	if rendered, renderError := renderStructured(command, waited); renderError != nil {
		// An answer that could not be written does not hide how the cleanup ended.
		return errors.Join(renderError, outcomeError)
	} else if !rendered {
		renderRegistryRetentionWaitedRun(command.OutOrStdout(), waited)
	}
	return outcomeError
}

// awaitRegistryRetentionOutcomes reads the latest cleanup of each project
// until every one that can be followed has ended, and sets the outcomes on
// projects as they come in.
func awaitRegistryRetentionOutcomes(waitContext context.Context, progress io.Writer,
	projects []registryRetentionWaitedProject) error {
	isAnnounced := false
	failedReads := 0
	for {
		following := registryRetentionProjectsToFollow(projects)
		if following == 0 {
			return nil
		}
		if !isAnnounced {
			// Progress goes to stderr so -o json stdout stays parseable.
			_, _ = fmt.Fprintf(progress, "Cleaning up %s...\n", pluralCount(following, "registry project"))
			isAnnounced = true
		}
		outcomes, readError := apiClient.GetRegistryRetentionRun(waitContext)
		switch {
		case waitContext.Err() != nil:
			return registryRetentionWaitExpired(waitContext)
		case readError != nil:
			failedReads++
			if failedReads >= registryRetentionRunReadAttempts {
				return fmt.Errorf("the cleanup started, but following it failed (see it with '%s'): %w",
					registryRetentionStatusHint, registryRetentionStatusRouteError(readError))
			}
		default:
			failedReads = 0
			recordRegistryRetentionOutcomes(projects, outcomes.Projects)
			if registryRetentionProjectsToFollow(projects) == 0 {
				return nil
			}
		}
		timer := time.NewTimer(registryRetentionRunPollInterval)
		select {
		case <-waitContext.Done():
			timer.Stop()
			return registryRetentionWaitExpired(waitContext)
		case <-timer.C:
		}
	}
}

// registryRetentionWaitExpired tells an expired --timeout from a command that
// was interrupted.
func registryRetentionWaitExpired(waitContext context.Context) error {
	if !errors.Is(waitContext.Err(), context.DeadlineExceeded) {
		return waitContext.Err()
	}
	return withExitCode(exitWaitTimeout, fmt.Errorf(
		"--timeout expired before the result of the cleanup was known - see it with '%s'", registryRetentionStatusHint))
}

// registryRetentionProjectsToFollow counts the projects whose cleanup started
// under a known run id and has no outcome yet.
func registryRetentionProjectsToFollow(projects []registryRetentionWaitedProject) int {
	following := 0
	for _, project := range projects {
		if project.Started && project.RunID != nil && project.ended() == nil {
			following++
		}
	}
	return following
}

// recordRegistryRetentionOutcomes sets the outcome of each project whose own
// run, or a later one, has ended. An answer about an earlier run, a run still
// going, and one the registry could not be read for all leave the project to be
// read again.
func recordRegistryRetentionOutcomes(projects []registryRetentionWaitedProject, outcomes []client.RegistryRetentionRunOutcome) {
	for index := range projects {
		project := &projects[index]
		if !project.Started || project.RunID == nil || project.ended() != nil {
			continue
		}
		for _, outcome := range outcomes {
			if outcome.Project != project.Project {
				continue
			}
			project.UnreadReason = registryRetentionUnreadReason(outcome)
			hasEnded := outcome.State == client.RegistryRetentionRunFinished || outcome.State == client.RegistryRetentionRunFailed
			if hasEnded && isRegistryRetentionRunOrLater(outcome.RunID, *project.RunID) {
				ended := outcome
				if *ended.RunID == *project.RunID {
					project.Outcome = &ended
				} else {
					project.LaterOutcome = &ended
				}
			}
			break
		}
	}
}

// isRegistryRetentionRunOrLater reports whether latest is the started run or
// one after it, so that nothing is left to wait for. Run ids count upwards; one
// that is not a number only matches itself.
func isRegistryRetentionRunOrLater(latest *string, started string) bool {
	if latest == nil {
		return false
	}
	if *latest == started {
		return true
	}
	latestNumber, latestError := strconv.ParseInt(*latest, 10, 64)
	startedNumber, startedError := strconv.ParseInt(started, 10, 64)
	return latestError == nil && startedError == nil && latestNumber > startedNumber
}

func renderRegistryRetentionWaitedRun(out io.Writer, waited registryRetentionWaitedRun) {
	if len(waited.Projects) == 0 {
		_, _ = fmt.Fprintln(out, "No registry project to clean up.")
		return
	}
	hasRemovedNothing := false
	for _, project := range waited.Projects {
		switch {
		case !project.Started:
			_, _ = fmt.Fprintf(out, "  %s: %s\n", project.Project, describeRegistryRetentionNotStarted(project.RegistryRetentionRunProject))
		case project.LaterOutcome != nil:
			_, _ = fmt.Fprintf(out, "  %s: another cleanup has run since, latest result: %s\n", project.Project,
				describeRegistryRetentionOutcome(*project.LaterOutcome))
		case project.Outcome == nil && project.UnreadReason != "":
			_, _ = fmt.Fprintf(out, "  %s: cleanup started, its result could not be read: %s\n", project.Project, project.UnreadReason)
		case project.Outcome == nil:
			_, _ = fmt.Fprintf(out, "  %s: cleanup started, its result is not known yet\n", project.Project)
		default:
			_, _ = fmt.Fprintf(out, "  %s: %s\n", project.Project, describeRegistryRetentionOutcome(*project.Outcome))
			removed := project.Outcome.ImagesRemoved
			hasRemovedNothing = hasRemovedNothing || (removed != nil && *removed == 0)
		}
	}
	if hasRemovedNothing {
		_, _ = fmt.Fprintln(out, "See what the policy keeps: ankra registry storage retention")
	}
}

// registryRetentionWaitedFailure is the error `run --wait` ends on once
// nothing is left to follow, nil when every project was cleaned up.
func registryRetentionWaitedFailure(projects []registryRetentionWaitedProject) error {
	notCleaned, notFollowed := 0, 0
	for _, project := range projects {
		switch {
		case !project.Started:
			notCleaned++
		case project.ended() == nil:
			notFollowed++
		case project.ended().State != client.RegistryRetentionRunFinished:
			notCleaned++
		}
	}
	if notCleaned > 0 {
		return withExitCode(exitError, fmt.Errorf("%d of %s not cleaned up", notCleaned,
			pluralCount(len(projects), "registry project")))
	}
	if notFollowed > 0 {
		return withExitCode(exitWaiting, fmt.Errorf(
			"the platform did not say which cleanup it started, so it cannot be followed - see it with '%s'", registryRetentionStatusHint))
	}
	return nil
}

func describeRegistryRetentionNotStarted(project client.RegistryRetentionRunProject) string {
	if project.Reason != nil && strings.TrimSpace(*project.Reason) != "" {
		return "not started: " + strings.TrimSpace(*project.Reason)
	}
	return "not started"
}

// describeRegistryRetentionOutcome says what a cleanup came to. A run that
// could not be read is said to be unknown, never to have removed nothing.
func describeRegistryRetentionOutcome(outcome client.RegistryRetentionRunOutcome) string {
	reason := registryRetentionReason(outcome)
	switch outcome.State {
	case client.RegistryRetentionRunNone:
		return fallbackMessage(reason, "no cleanup has run yet")
	case client.RegistryRetentionRunRunning:
		return "cleaning up now"
	case client.RegistryRetentionRunFinished:
		return describeRegistryRetentionCounts(outcome)
	case client.RegistryRetentionRunFailed:
		failure := "the cleanup did not finish"
		if outcome.RepositoriesFailed != nil && *outcome.RepositoriesFailed > 0 {
			failure = fmt.Sprintf("%d %s could not be cleaned up", *outcome.RepositoriesFailed,
				pluralise(int(*outcome.RepositoriesFailed), "repository", "repositories"))
		}
		if outcome.ImagesRemoved != nil && *outcome.ImagesRemoved > 0 {
			failure += fmt.Sprintf(", removed at least %s", pluralCount(int(*outcome.ImagesRemoved), "image"))
		}
		return failure
	default:
		return "not known: " + registryRetentionUnreadReason(outcome)
	}
}

func registryRetentionReason(outcome client.RegistryRetentionRunOutcome) string {
	if outcome.Reason == nil {
		return ""
	}
	return strings.TrimSpace(*outcome.Reason)
}

// registryRetentionUnreadReason is why the registry could not be read, empty
// for an outcome that was read.
func registryRetentionUnreadReason(outcome client.RegistryRetentionRunOutcome) string {
	switch outcome.State {
	case client.RegistryRetentionRunNone, client.RegistryRetentionRunRunning,
		client.RegistryRetentionRunFinished, client.RegistryRetentionRunFailed:
		return ""
	default:
		return fallbackMessage(registryRetentionReason(outcome), "the registry could not be read")
	}
}

// registryRetentionStatusRouteError turns the answer of a platform that starts
// cleanups but does not report them yet into a sentence saying so. Such a
// platform knows the path for starting one only, so it refuses the method.
func registryRetentionStatusRouteError(routeError error) error {
	var unexpected *client.UnexpectedResponseError
	if errors.As(routeError, &unexpected) && unexpected.StatusCode == http.StatusMethodNotAllowed {
		return withExitCode(exitError, errors.New("this platform does not report what a cleanup removed yet"))
	}
	return routeError
}

func describeRegistryRetentionCounts(outcome client.RegistryRetentionRunOutcome) string {
	if outcome.ImagesRemoved == nil || outcome.ImagesKept == nil {
		return "finished, but the registry did not say how many images it removed"
	}
	removed, kept := *outcome.ImagesRemoved, *outcome.ImagesKept
	switch {
	case removed > 0:
		return fmt.Sprintf("removed %s, kept %d", pluralCount(int(removed), "image"), kept)
	case kept > 0:
		return fmt.Sprintf("removed nothing, the policy keeps %s", pluralCount(int(kept), "image"))
	default:
		return "removed nothing, there are no images"
	}
}

// describeRegistryRetentionRunOrigin says when a cleanup ran and who started
// it, and nothing when no run is known.
func describeRegistryRetentionRunOrigin(outcome client.RegistryRetentionRunOutcome) string {
	moment, preposition := outcome.FinishedAt, ""
	if outcome.State == client.RegistryRetentionRunRunning {
		moment, preposition = outcome.StartedAt, "since "
	}
	var details []string
	if moment != nil && strings.TrimSpace(*moment) != "" {
		details = append(details, preposition+registryShortTime(moment))
	}
	if outcome.Trigger != nil {
		switch *outcome.Trigger {
		case client.RegistryRetentionTriggerManual:
			details = append(details, "started by hand")
		case client.RegistryRetentionTriggerSchedule:
			details = append(details, "daily run")
		}
	}
	if len(details) == 0 {
		return ""
	}
	return " (" + strings.Join(details, ", ") + ")"
}
