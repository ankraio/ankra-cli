package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// The onboarding member `ankra application get` adds to the application's
// detail: the platform's onboarding stop record (GET
// /api/v1/org/applications/{id}/onboarding-stop) exactly as it is served, so
// a person or an agent reads why an onboarding stopped, who acts next and
// what they do from the platform rather than working it out from runs.

// applicationOnboardingMember is the member name the record is folded in
// under, the name the platform's MCP get_application uses too.
const applicationOnboardingMember = "onboarding"

// onboardingStatusUnavailable is the onboarding member's status when the
// record could not be read. It says nothing about the onboarding: an
// unavailable record is not a live one and not one without a stop.
const onboardingStatusUnavailable = "unavailable"

// applicationOnboardingStop is the slice of the stop record the
// human-readable summary prints.
type applicationOnboardingStop struct {
	Status string  `json:"status"`
	Stage  *string `json:"stage"`
	Reason string  `json:"reason"`
	Stop   *struct {
		Cause      string `json:"cause"`
		NextActor  string `json:"next_actor"`
		NextAction struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		} `json:"next_action"`
	} `json:"stop"`
}

func newApplicationGetCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "get <application-id>",
		Short: "Show an application's detail",
		Long: `Show an application's detail, with where its onboarding stands.

The detail carries an "onboarding" member: the platform's onboarding stop
record, as GET /api/v1/org/applications/{id}/onboarding-stop serves it. Its
status is live, moving, stopped or not_onboarding, with the stage the
onboarding is at, and a stopped onboarding names its cause, who acts next
(next_actor) and what they do (next_action). Status unavailable means the
record could not be read, not that nothing stopped. A platform that does not
serve the record yet leaves the member out.

Without -o, the detail is printed as JSON on stdout and the onboarding is
summarised on stderr, so the output stays parseable.`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return resolveError
			}
			detail, getError := apiClient.GetApplicationRaw(command.Context(), applicationID)
			if getError != nil {
				return getError
			}
			onboarding, hasOnboarding := applicationOnboardingRecord(detail, func() (json.RawMessage, error) {
				return apiClient.GetApplicationOnboardingStop(command.Context(), applicationID)
			})
			document := detail
			if hasOnboarding {
				folded, foldError := withApplicationOnboarding(detail, onboarding)
				if foldError != nil {
					return foldError
				}
				document = folded
			}
			if renderError := renderApplicationPayload(command, document); renderError != nil {
				return renderError
			}
			if format == outputDefault && hasOnboarding {
				printApplicationOnboarding(command.ErrOrStderr(), onboarding)
			}
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

// applicationOnboardingRecord answers the onboarding member for one
// application: the member the detail already carries, else the record read,
// else the unavailable member naming why it could not be read. It answers
// false only for a platform that does not serve the record (404 or 405), the
// one case where nothing is shown.
func applicationOnboardingRecord(detail json.RawMessage,
	read func() (json.RawMessage, error)) (json.RawMessage, bool) {
	var members map[string]json.RawMessage
	if json.Unmarshal(detail, &members) == nil {
		if carried, isCarried := members[applicationOnboardingMember]; isCarried && string(carried) != "null" {
			return carried, true
		}
	}
	record, readError := read()
	if readError != nil {
		if client.IsOnboardingStopNotServed(readError) {
			return nil, false
		}
		return unavailableOnboarding(readError), true
	}
	var decoded map[string]any
	if json.Unmarshal(record, &decoded) != nil {
		return unavailableOnboarding(errors.New("the platform answered something that is not a record")), true
	}
	return record, true
}

// unavailableOnboarding is the onboarding member for a record that could not
// be read: status unavailable and why.
func unavailableOnboarding(readError error) json.RawMessage {
	encoded, _ := json.Marshal(map[string]string{
		"status": onboardingStatusUnavailable,
		"reason": "The onboarding stop record could not be read: " + readError.Error(),
	})
	return encoded
}

// withApplicationOnboarding appends the onboarding member to the detail
// object, keeping every member the platform sent in its order. A detail that
// already carries the member, or that is not a JSON object at all (a null),
// is returned as it is: the member is only ever spliced in before the
// closing brace of an object.
func withApplicationOnboarding(detail json.RawMessage, onboarding json.RawMessage) (json.RawMessage, error) {
	var members map[string]json.RawMessage
	if unmarshalError := json.Unmarshal(detail, &members); unmarshalError != nil {
		return nil, fmt.Errorf("parsing response: %w", unmarshalError)
	}
	if _, isCarried := members[applicationOnboardingMember]; isCarried {
		return detail, nil
	}
	trimmed := bytes.TrimSpace(detail)
	if members == nil || len(trimmed) < 2 || trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return detail, nil
	}
	var document bytes.Buffer
	document.Write(trimmed[:len(trimmed)-1])
	if len(members) > 0 {
		document.WriteByte(',')
	}
	document.WriteString(`"` + applicationOnboardingMember + `":`)
	document.Write(onboarding)
	document.WriteByte('}')
	return document.Bytes(), nil
}

// printApplicationOnboarding summarises the onboarding for a person: its
// status and stage, and for a stop the cause, who acts next and what they
// do.
func printApplicationOnboarding(output io.Writer, onboarding json.RawMessage) {
	var record applicationOnboardingStop
	if json.Unmarshal(onboarding, &record) != nil || record.Status == "" {
		return
	}
	if record.Status == onboardingStatusUnavailable {
		_, _ = fmt.Fprintf(output, "\nOnboarding:   unavailable - %s\n", record.Reason)
		return
	}
	stage := "-"
	if record.Stage != nil && *record.Stage != "" {
		stage = *record.Stage
	}
	_, _ = fmt.Fprintf(output, "\nOnboarding:   %s\nStage:        %s\n", record.Status, stage)
	if record.Stop == nil {
		return
	}
	_, _ = fmt.Fprintf(output, "Cause:        %s\nNext actor:   %s\nNext action:  %s\n",
		record.Stop.Cause, record.Stop.NextActor, record.Stop.NextAction.Text)
}
