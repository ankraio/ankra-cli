package cmd

import (
	"encoding/base64"
	"fmt"
	"io"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// ankra org terminal-session: a recorded pod-terminal session, read behind
// audit.read. The session id comes from an open_pod_terminal audit row
// (details.terminal_session_id).

const terminalTranscriptPageLimit = 500

var orgTerminalSessionCmd = &cobra.Command{
	Use:   "terminal-session <session_id>",
	Short: "Read a recorded pod-terminal session from the audit log",
	Long: `Every pod-terminal session opened through Ankra, and every kubectl exec or
attach through the Ankra kube gateway, is recorded under the organisation's
terminal recording mode ('ankra security terminal-recording get'). The
open_pod_terminal audit row carries the session id in its details; this
command prints the session's facts (how it was opened, and the recording mode
it ran under and where that mode came from) and, with --transcript, replays
the recorded output as text (everything the container printed, in order).
--show-input lists what was typed as well, with control characters named.

A session that ran under metadata_only has no transcript: the organisation's
or the cluster's setting kept only its facts, and the command says so. That
is not a transcript the retention policy pruned, nor an empty one.

Needs the audit.read permission. A recording contains whatever the shell
printed, secrets included.

Examples:
  ankra org terminal-session 0b7c4d0c-5f6a-4b8c-9d0e-1f2a3b4c5d6f
  ankra org terminal-session 0b7c4d0c-5f6a-4b8c-9d0e-1f2a3b4c5d6f --transcript
  ankra org terminal-session 0b7c4d0c-5f6a-4b8c-9d0e-1f2a3b4c5d6f --transcript -o json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		withTranscript, _ := cmd.Flags().GetBool("transcript")
		showInput, _ := cmd.Flags().GetBool("show-input")

		session, err := apiClient.GetTerminalSession(args[0])
		if err != nil {
			return err
		}
		var chunks []client.TerminalTranscriptChunk
		isPruned := session.TranscriptPrunedAt != nil
		isMetadataOnly := session.IsMetadataOnly()
		if (withTranscript || showInput) && !isPruned && !isMetadataOnly {
			chunks, err = collectTerminalTranscript(args[0])
			if err != nil {
				return err
			}
		}
		if handled, renderError := renderStructured(cmd, map[string]any{
			"session":    session,
			"transcript": chunks,
		}); handled || renderError != nil {
			return renderError
		}

		out := cmd.OutOrStdout()
		renderTerminalSessionFacts(out, session)
		if isMetadataOnly && (withTranscript || showInput) {
			_, _ = fmt.Fprintf(out, "\nNo transcript was kept: %s.\n", metadataOnlySessionReason(session))
			return nil
		}
		if isPruned && (withTranscript || showInput) {
			_, _ = fmt.Fprintf(out, "\nThe transcript was pruned on %s under the retention policy; only the session facts remain.\n", *session.TranscriptPrunedAt)
			return nil
		}
		if withTranscript {
			_, _ = fmt.Fprintln(out, "\n--- recorded output ---")
			for _, chunk := range chunks {
				if chunk.Direction != "output" {
					continue
				}
				decoded, decodeError := base64.StdEncoding.DecodeString(chunk.Data)
				if decodeError != nil {
					continue
				}
				_, _ = out.Write(decoded)
			}
			_, _ = fmt.Fprintln(out, "\n--- end of recording ---")
		}
		if showInput {
			_, _ = fmt.Fprintln(out, "\n--- typed input ---")
			_, _ = fmt.Fprint(out, describeTypedInput(chunks))
			_, _ = fmt.Fprintln(out, "--- end of input ---")
		}
		return nil
	},
}

func collectTerminalTranscript(sessionID string) ([]client.TerminalTranscriptChunk, error) {
	chunks := []client.TerminalTranscriptChunk{}
	afterSequence := 0
	for {
		page, err := apiClient.GetTerminalTranscript(sessionID, afterSequence, terminalTranscriptPageLimit)
		if err != nil {
			return nil, err
		}
		chunks = append(chunks, page.Chunks...)
		if !page.HasMore || len(page.Chunks) == 0 {
			return chunks, nil
		}
		afterSequence = page.NextAfter
	}
}

func renderTerminalSessionFacts(out io.Writer, session *client.TerminalSession) {
	ended := "still open"
	if session.EndedAt != nil {
		ended = *session.EndedAt
		if session.EndReason != nil {
			ended += " (" + *session.EndReason + ")"
		}
	}
	flags := []string{}
	if session.IsTruncated {
		flags = append(flags, "truncated")
	}
	if session.RecordingDegraded {
		flags = append(flags, "recording degraded")
	}
	if session.TranscriptPrunedAt != nil {
		flags = append(flags, "transcript pruned "+*session.TranscriptPrunedAt)
	}
	_, _ = fmt.Fprintf(out, "Session:    %s\n", session.ID)
	_, _ = fmt.Fprintf(out, "User:       %s\n", session.UserEmail)
	_, _ = fmt.Fprintf(out, "Container:  %s/%s (%s), shell %s\n", session.Namespace, session.PodName, session.ContainerName, session.Shell)
	_, _ = fmt.Fprintf(out, "Cluster:    %s\n", session.ClusterID)
	_, _ = fmt.Fprintf(out, "Started:    %s\n", session.StartedAt)
	_, _ = fmt.Fprintf(out, "Ended:      %s\n", ended)
	if session.Via != nil && *session.Via != "" {
		_, _ = fmt.Fprintf(out, "Opened via: %s\n", terminalSessionViaLabel(*session.Via))
	}
	if session.RecordingMode != nil && *session.RecordingMode != "" {
		_, _ = fmt.Fprintf(out, "Recording:  %s%s\n", *session.RecordingMode, terminalSessionRecordingSourceSuffix(session))
	}
	if session.IsMetadataOnly() {
		_, _ = fmt.Fprintf(out, "Recorded:   no transcript kept (%s)\n", metadataOnlySessionReason(session))
		return
	}
	_, _ = fmt.Fprintf(out, "Recorded:   %d bytes", session.RecordedBytes)
	if len(flags) > 0 {
		_, _ = fmt.Fprintf(out, " [%s]", strings.Join(flags, ", "))
	}
	_, _ = fmt.Fprintln(out)
}

// terminalSessionViaLabel names how a session was opened.
func terminalSessionViaLabel(via string) string {
	switch via {
	case "pod_terminal":
		return "pod terminal (pod_terminal)"
	case "kube_gateway":
		return "kubectl exec or attach through the Ankra kube gateway (kube_gateway)"
	default:
		return via
	}
}

// terminalSessionRecordingSourceSuffix is ", from <source>" for a session
// that recorded where its mode came from, "" for one that did not.
func terminalSessionRecordingSourceSuffix(session *client.TerminalSession) string {
	if session.RecordingModeSource == nil || *session.RecordingModeSource == "" {
		return ""
	}
	switch *session.RecordingModeSource {
	case "default":
		return " (the platform's default)"
	case "organisation":
		return " (the organisation's setting)"
	case "cluster":
		return " (the cluster's own setting)"
	case "settings_unreadable":
		return " (the platform could not read the recording settings when the session opened)"
	default:
		return " (" + *session.RecordingModeSource + ")"
	}
}

// metadataOnlySessionReason says why a metadata_only session has no
// transcript, naming the setting that decided it when the session recorded
// it.
func metadataOnlySessionReason(session *client.TerminalSession) string {
	if session.RecordingModeSource != nil {
		switch *session.RecordingModeSource {
		case "cluster":
			return "the cluster's terminal recording setting was metadata_only when the session opened, so only its facts were recorded"
		case "settings_unreadable":
			return "the platform could not read the terminal recording settings when the session opened, so only its facts were recorded"
		}
	}
	return "the organisation's terminal recording setting was metadata_only when the session opened, so only its facts were recorded"
}

// describeTypedInput renders the input chunks as text with control
// characters named, so an edited command reads differently from a typed one.
func describeTypedInput(chunks []client.TerminalTranscriptChunk) string {
	var described strings.Builder
	for _, chunk := range chunks {
		if chunk.Direction != "input" {
			continue
		}
		decoded, decodeError := base64.StdEncoding.DecodeString(chunk.Data)
		if decodeError != nil {
			continue
		}
		for _, character := range string(decoded) {
			switch {
			case character == '\r' || character == '\n':
				described.WriteString("⏎\n")
			case character == 0x7f:
				described.WriteString("⌫")
			case character < 0x20:
				described.WriteString("^" + string(rune(character+0x40)))
			default:
				described.WriteRune(character)
			}
		}
	}
	return described.String()
}

func init() {
	orgTerminalSessionCmd.Flags().Bool("transcript", false, "Print the recorded output")
	orgTerminalSessionCmd.Flags().Bool("show-input", false, "List what was typed, with control characters named")
	registerStructuredOutputFlags(orgTerminalSessionCmd)
	orgCmd.AddCommand(orgTerminalSessionCmd)
}
