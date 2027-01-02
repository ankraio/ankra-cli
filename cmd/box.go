package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

var boxCmd = &cobra.Command{
	Use:   "box",
	Short: "Manage Linux development boxes in the selected project",
	Long: `Manage Linux development boxes in the selected project where Boxes is enabled.
Use a box name in this project. A write reports the state the platform accepted.
Use get to check a transition, such as a restart, before sending another change.`,
	Example: "  ankra box create checkout --template node\n  ankra box list -o json",
}

var boxNamePattern = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,37}[a-z0-9])?$")

func boxUsageError(message string) error {
	return withExitCode(exitUsage, errors.New(message))
}

func validateBoxName(name string) error {
	if !boxNamePattern.MatchString(name) {
		return boxUsageError("use 1 to 39 lowercase letters, digits or hyphens, starting and ending with a letter or digit")
	}
	return nil
}

func boxCommandError(err error) error {
	if errors.Is(err, client.ErrBoxKeyReused) {
		return withExitCode(exitUsage, err)
	}
	var refusal *client.UnexpectedResponseError
	if errors.As(err, &refusal) {
		switch refusal.StatusCode {
		case http.StatusBadRequest:
			return withExitCode(exitUsage, err)
		case http.StatusPaymentRequired, http.StatusConflict, http.StatusUnprocessableEntity:
			return withExitCode(exitBlocked, err)
		}
	}
	return err
}

type boxAction func(ctx context.Context, cmd *cobra.Command, args []string) (any, error)

// Validate output before even resolving a target. Every write is submitted
// once, and callers see the response document even when work is asynchronous.
func boxLeaf(parent *cobra.Command, use, short, example string, action boxAction) *cobra.Command {
	command := &cobra.Command{
		Use: use, Short: short, Example: "  ankra box " + example,
		Args: cobra.ExactArgs(len(strings.Fields(use)) - 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := structuredFormatFromFlags(cmd); err != nil {
				return err
			}
			if len(args) > 0 {
				if err := validateBoxName(args[0]); err != nil {
					return err
				}
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), time.Minute)
			defer cancel()
			result, err := action(ctx, cmd, args)
			if err != nil {
				return boxCommandError(err)
			}
			if written, err := renderStructured(cmd, result); written || err != nil {
				return err
			}
			return printBoxResult(cmd, result)
		},
	}
	registerStructuredOutputFlags(command)
	parent.AddCommand(command)
	return command
}

type boxConfirmation struct {
	box           client.Box
	question      string
	checkCommand  string
	snapshotCount *int // Only box deletion warns about deleting all snapshots.
}

// Keep the original UUID and check it in the same project after a prompt.
// Neither the prompt nor this check can consume the write's own time budget.
func (c boxConfirmation) apply(cmd *cobra.Command, write func(context.Context) (any, error)) (any, error) {
	yes := mustFlagBool(cmd, "yes")
	if err := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(), c.question+" [y/N]: ", yes); err != nil {
		return nil, err
	}
	parent := cmd.Context()
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if !yes {
		ctx, cancel := context.WithTimeout(parent, time.Minute)
		current, err := currentBox(ctx, c.box)
		cancel()
		if err != nil {
			return nil, err
		}
		if c.snapshotCount != nil && (current.SnapshotCount == nil || *current.SnapshotCount != *c.snapshotCount) {
			return nil, withExitCode(exitBlocked, errors.New("the snapshot count changed or could not be verified, nothing deleted"))
		}
	}
	ctx, cancel := context.WithTimeout(parent, time.Minute)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := write(ctx)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return nil, fmt.Errorf("the change may have been accepted. Check with `ankra box %s %s` before trying again. %w", c.checkCommand, c.box.Name, err)
	}
	return result, err
}

func currentBox(ctx context.Context, selected client.Box) (client.Box, error) {
	current, err := apiClient.GetBox(ctx, selected.ID)
	if err != nil {
		return client.Box{}, err
	}
	if current.Box.ID != selected.ID || current.Box.Name != selected.Name {
		return client.Box{}, withExitCode(exitBlocked, errors.New("the selected box changed, check its name before continuing"))
	}
	return current.Box, nil
}

func boxPageFlags(cmd *cobra.Command) {
	cmd.Flags().Int("limit", 0, "Maximum number of results in this page")
	cmd.Flags().String("cursor", "", "Continue from the previous page's next_cursor")
}

func boxPage(cmd *cobra.Command) (client.BoxQuery, error) {
	query := client.BoxQuery{Limit: mustFlagInt(cmd, "limit")}
	query.Cursor, _ = cmd.Flags().GetString("cursor")
	if cmd.Flags().Changed("limit") && query.Limit < 1 {
		return query, boxUsageError("--limit must be positive")
	}
	return query, nil
}

func runBoxList(ctx context.Context, cmd *cobra.Command, _ []string) (any, error) {
	query, err := boxPage(cmd)
	if err != nil {
		return nil, err
	}
	query.Name = mustFlagString(cmd, "name")
	if cmd.Flags().Changed("name") {
		if err := validateBoxName(query.Name); err != nil {
			return nil, err
		}
	}
	query.State = mustFlagString(cmd, "state")
	return apiClient.ListBoxes(ctx, query)
}

// Resolve a name exactly once in this project. Keep the UUID through prompts
// and multi-step changes, even if somebody reuses the name in the meantime.
func resolveBox(ctx context.Context, name string) (client.Box, error) {
	if err := validateBoxName(name); err != nil {
		return client.Box{}, err
	}
	matches, err := apiClient.ListBoxes(ctx, client.BoxQuery{Name: name})
	if err != nil {
		return client.Box{}, err
	}
	if len(matches.Boxes) == 0 {
		return client.Box{}, withExitCode(exitNotFound, fmt.Errorf("box %q was not found in this project", name))
	}
	if len(matches.Boxes) != 1 || matches.NextCursor != "" || matches.Boxes[0].Name != name || matches.Boxes[0].ID == uuid.Nil {
		return client.Box{}, fmt.Errorf("could not identify a unique box named %q", name)
	}
	return matches.Boxes[0], nil
}

type boxIDAction func(context.Context, uuid.UUID) (any, error)

func onBox(action boxIDAction) boxAction {
	return func(ctx context.Context, _ *cobra.Command, args []string) (any, error) {
		b, err := resolveBox(ctx, args[0])
		if err != nil {
			return nil, err
		}
		return action(ctx, b.ID)
	}
}

func runBoxHistory(ctx context.Context, cmd *cobra.Command, args []string) (any, error) {
	query, err := boxPage(cmd)
	if err != nil {
		return nil, err
	}
	b, err := resolveBox(ctx, args[0])
	if err != nil {
		return nil, err
	}
	return apiClient.GetBoxHistory(ctx, b.ID, query.Cursor, query.Limit)
}

func runBoxDelete(ctx context.Context, cmd *cobra.Command, args []string) (any, error) {
	b, err := resolveBox(ctx, args[0])
	if err != nil {
		return nil, err
	}
	current, err := currentBox(ctx, b)
	if err != nil {
		return nil, err
	}
	if current.SnapshotCount == nil || *current.SnapshotCount < 0 {
		return nil, errors.New("could not verify the snapshot count, nothing deleted")
	}
	count := *current.SnapshotCount
	noun := "snapshots"
	if count == 1 {
		noun = "snapshot"
	}
	confirmation := boxConfirmation{
		box: b, checkCommand: "get", snapshotCount: &count,
		question: fmt.Sprintf("Permanently delete box %q, its files and %d %s?", b.Name, count, noun),
	}
	return confirmation.apply(cmd, func(ctx context.Context) (any, error) {
		return apiClient.DeleteBox(ctx, b.ID)
	})
}

func init() {
	rootCmd.AddCommand(boxCmd)
	addBoxSSH()
	list := boxLeaf(boxCmd, "list", "List boxes in this project", "list --state running -o json", runBoxList)
	boxPageFlags(list)
	list.Flags().String("name", "", "Match one exact box name")
	list.Flags().String("state", "", "Filter by state, for example running or paused")
	boxLeaf(boxCmd, "get <box>", "Show one box and its current settings", "get checkout", onBox(func(ctx context.Context, id uuid.UUID) (any, error) {
		return apiClient.GetBox(ctx, id)
	}))
	boxLeaf(boxCmd, "pause <box>", "Pause a box", "pause checkout", onBox(func(ctx context.Context, id uuid.UUID) (any, error) {
		return apiClient.PauseBox(ctx, id)
	}))
	boxLeaf(boxCmd, "resume <box>", "Wake a paused box", "resume checkout", onBox(func(ctx context.Context, id uuid.UUID) (any, error) {
		return apiClient.ResumeBox(ctx, id)
	}))
	boxLeaf(boxCmd, "usage <box>", "Show awake time and cost this month", "usage checkout", onBox(func(ctx context.Context, id uuid.UUID) (any, error) {
		return apiClient.GetBoxUsage(ctx, id)
	}))
	history := boxLeaf(boxCmd, "history <box>", "List recent actions on a box", "history checkout --limit 10", runBoxHistory)
	boxPageFlags(history)
	remove := boxLeaf(boxCmd, "delete <box>", "Permanently delete a box and all its snapshots", "delete checkout", runBoxDelete)
	remove.Flags().Bool("yes", false, "Skip the confirmation prompt")
	addBoxExec()
	addBoxWrites()
	addBoxPorts()
	addBoxSnapshots()
}
