package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"ankra/internal/client"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

func addBoxExec() {
	cmd := &cobra.Command{
		Use:     "exec <box> -- <command> [args...]",
		Short:   "Run a command in a box and stream its output",
		Long:    "Run a program with its arguments in a box in this project. A paused box wakes first. Output and errors use separate streams. The command's exit code is returned to the calling shell. Press Ctrl-C to interrupt the program. A connection loss can leave it running.",
		Example: "  ankra box exec checkout -- make test\n  ankra box exec checkout -i -- wc -c < input.txt",
		Args:    cobra.MinimumNArgs(2),
		RunE:    runBoxExec,
	}
	cmd.Flags().String("workdir", "", "Working directory inside the box")
	cmd.Flags().BoolP("stdin", "i", false, "Forward standard input and signal EOF when it ends")
	boxCmd.AddCommand(cmd)
}

func runBoxExec(cmd *cobra.Command, args []string) error {
	cmd.SilenceErrors = false
	if cmd.ArgsLenAtDash() != 1 || args[1] == "" {
		return boxUsageError("put a command after -- in ankra box exec <box> -- <command> [args...]")
	}
	workdir, _ := cmd.Flags().GetString("workdir")
	for _, text := range append([]string{workdir}, args[1:]...) {
		if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
			return boxUsageError("use valid UTF-8 without NUL in command arguments and working directory")
		}
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), time.Minute)
	selected, err := resolveBox(ctx, args[0])
	cancel()
	if err != nil {
		return boxCommandError(err)
	}
	interrupts := make(chan os.Signal, 2)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	ctx, cancel = context.WithTimeout(cmd.Context(), time.Minute)
	run, err := apiClient.StartBoxCommand(ctx, selected.ID, client.BoxCommand{Argv: args[1:], WorkingDirectory: workdir})
	cancel()
	if err != nil {
		return boxCommandError(err)
	}
	var input io.Reader
	if mustFlagBool(cmd, "stdin") {
		input = cmd.InOrStdin()
	}
	session := boxSession{api: apiClient, box: selected.ID, run: run, stdout: cmd.OutOrStdout(), stderr: cmd.ErrOrStderr()}
	code, err := session.follow(cmd.Context(), input, interrupts)
	if err != nil {
		return fmt.Errorf("box command %s: %w", run, boxCommandError(err))
	}
	if code != 0 {
		cmd.SilenceErrors = true
		return withExitCode(code, errExecSilent)
	}
	return nil
}

type boxSession struct {
	api            APIClient
	box, run       uuid.UUID
	stdout, stderr io.Writer
}

func (s boxSession) follow(parent context.Context, input io.Reader, interrupts <-chan os.Signal) (int, error) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	// Never read from stdin unless requested. A blocked terminal read must
	// not prevent delivery of an interrupt or the remote exit status.
	inputCtx, stopInput := context.WithCancel(ctx)
	var warning sync.WaitGroup
	defer warning.Wait()
	defer stopInput()
	inputResult := make(chan error, 1)
	// A starting or unconfirmed run may not yet be addressable. Send input
	// only after the first successful attachment, once across all reconnects.
	attached := func() {
		go func() { inputResult <- s.forwardInput(inputCtx, input) }()
	}
	type answer struct {
		code int
		err  error
	}
	done := make(chan answer, 1)
	// stdout and stderr may be backed by the same writer.
	writes := make(chan struct{}, 1)
	go func() {
		code, err := s.output(ctx, attached, writes)
		done <- answer{code, err}
	}()
	// Do not return while the output reader can still write to the caller.
	stop := func(err error) (int, error) {
		cancel()
		result := <-done
		if result.err == nil {
			return result.code, nil
		}
		return 0, err
	}
	var deadline <-chan time.Time
	var warnInput <-chan time.Time
	for {
		select {
		case result := <-done:
			return result.code, result.err
		case <-parent.Done():
			return stop(parent.Err())
		case err := <-inputResult:
			if err != nil && inputCtx.Err() == nil {
				// A short command can close its pipe before we deliver EOF.
				// Warn on longer runs, but never abandon the output stream or
				// retry input whose delivery is uncertain.
				warnInput = time.After(2 * time.Second)
			}
		case <-warnInput:
			warnInput = nil
			if s.stderr != nil {
				// Neither a full pipe nor a stalled diagnostic may delay Ctrl-C.
				warning.Go(func() {
					select {
					case writes <- struct{}{}:
						defer func() { <-writes }()
					case <-inputCtx.Done():
						return
					}
					if inputCtx.Err() == nil {
						_, _ = fmt.Fprintln(s.stderr, "Input was interrupted. Waiting for the command to exit. Press Ctrl-C to interrupt it.")
					}
				})
			}
		case <-interrupts:
			warnInput = nil
			if deadline != nil {
				return stop(withExitCode(130, errors.New("stopped waiting for the interrupted command")))
			}
			stopInput()
			err := s.control(ctx, client.BoxCommandControl{Signal: "INT"})
			if err != nil {
				return stop(fmt.Errorf("could not confirm interruption. %w", err))
			}
			deadline = time.After(10 * time.Second)
		case <-deadline:
			return stop(withExitCode(130, errors.New("the command has not confirmed exit after Ctrl-C")))
		}
	}
}

func (s boxSession) control(ctx context.Context, control client.BoxCommandControl) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return s.api.ControlBoxCommand(ctx, s.box, s.run, control)
}

func (s boxSession) forwardInput(ctx context.Context, input io.Reader) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if input == nil {
		// The guest creates a pipe even when local stdin is not requested.
		return s.control(ctx, client.BoxCommandControl{EOF: true})
	}
	buf := make([]byte, 64<<10)
	for {
		n, err := input.Read(buf)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if n > 0 {
			if sendErr := s.control(ctx, client.BoxCommandControl{Input: buf[:n]}); sendErr != nil {
				return sendErr
			}
			// Keep space for stream attachments and signals under the token budget.
			select {
			case <-time.After(125 * time.Millisecond):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if errors.Is(err, io.EOF) {
			return s.control(ctx, client.BoxCommandControl{EOF: true})
		}
		if err != nil {
			return err
		}
	}
}

func (s boxSession) output(ctx context.Context, attached func(), writes chan struct{}) (int, error) {
	var cursor client.WorkspaceRunOffsets
	opened := false
	onOpen := func() {
		if !opened {
			opened = true
			attached()
		}
	}
	exit := -1
	consume := func(event client.WorkspaceRunEvent) error {
		if event.Type == client.WorkspaceRunEventExit {
			exit = event.ExitCode
			return nil
		}
		next, ok := client.ParseWorkspaceRunOffsets(event.ID)
		if !ok {
			return errors.New("invalid command output cursor")
		}
		writer := s.stdout
		if event.Type == client.WorkspaceRunEventStderr {
			writer = s.stderr
		}
		writes <- struct{}{}
		n, err := writer.Write(event.Data)
		<-writes
		if err != nil {
			return err
		}
		if n != len(event.Data) {
			return io.ErrShortWrite
		}
		cursor = next
		return nil
	}
	failures := 0
	for {
		initial := cursor
		began := time.Now()
		err := s.api.StreamBoxCommand(ctx, s.box, s.run, cursor, onOpen, consume)
		if err == nil && exit >= 0 {
			return exit, nil
		}
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if err == nil {
			return 0, errors.New("missing command exit status")
		}
		waiting := !opened && errors.Is(err, client.ErrBoxRunNotFound)
		if !waiting && !errors.Is(err, client.ErrBoxStreamDropped) && !errors.Is(err, client.ErrBoxStreamReconnect) {
			return 0, err
		}
		// A normal attachment expires after 40 seconds, even for a quiet
		// command. Only repeated rapid disconnects without progress count.
		if !waiting && (cursor != initial || time.Since(began) >= 10*time.Second) {
			failures = 0
		} else {
			failures++
		}
		if failures > 5 {
			if waiting {
				return 0, err
			}
			return 0, errors.New("lost the command stream. The command may still be running")
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After((100 * time.Millisecond) << failures):
		}
	}
}
