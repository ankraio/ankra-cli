package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

type BoxCommand struct {
	Argv             []string `json:"argv"`
	WorkingDirectory string   `json:"working_directory,omitempty"`
}

type BoxCommandControl struct {
	Input  []byte `json:"stdin_base64,omitempty"`
	EOF    bool   `json:"eof,omitempty"`
	Signal string `json:"signal,omitempty"`
}

func boxCommandEndpoint(box uuid.UUID) string { return boxesPath + "/" + box.String() + "/exec" }

func refuseBoxRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// A rejected or ambiguous POST must never turn into another launch or another
// input chunk. In particular Go treats requests with Idempotency-Key as replayable
// when it can rewind the request body.
func (c *Client) boxCommandPost(ctx context.Context, path string, input any, key string) (int, []byte, error) {
	data, err := json.Marshal(input)
	if err != nil {
		return 0, nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(data))
	if err != nil {
		return 0, nil, err
	}
	request.GetBody = nil
	request.Header.Set("Content-Type", "application/json")
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	httpClient := *c.HTTP
	httpClient.CheckRedirect = refuseBoxRedirect
	return c.exchangeAuthenticated(&httpClient, request)
}

func (c *Client) StartBoxCommand(ctx context.Context, box uuid.UUID, command BoxCommand) (uuid.UUID, error) {
	status, body, err := c.boxCommandPost(ctx, boxCommandEndpoint(box), command, uuid.NewString())
	if err != nil {
		return uuid.Nil, fmt.Errorf("command may have started. Check before running it again. %w", err)
	}
	var reply struct {
		ID     uuid.UUID `json:"id"`
		State  string    `json:"state"`
		Reason string    `json:"reason"`
		RunID  uuid.UUID `json:"run_id"`
	}
	if json.Unmarshal(body, &reply) == nil {
		if status == http.StatusAccepted && reply.ID != uuid.Nil && (reply.State == "starting" || reply.State == "running") {
			return reply.ID, nil
		}
		if status == http.StatusServiceUnavailable && reply.Reason == "delivery_unknown" && reply.RunID != uuid.Nil {
			return reply.RunID, nil
		}
	}
	if status >= 400 && status < 500 {
		return uuid.Nil, errorFromResponse(status, body)
	}
	return uuid.Nil, errors.New("command may have started without a usable run ID. Check before running it again")
}

func (c *Client) ControlBoxCommand(ctx context.Context, box, run uuid.UUID, control BoxCommandControl) error {
	path := boxCommandEndpoint(box) + "/" + run.String() + "/control"
	status, body, err := c.boxCommandPost(ctx, path, control, "")
	if err != nil {
		return fmt.Errorf("control may have arrived. %w", err)
	}
	if status == http.StatusNoContent {
		return nil
	}
	if status >= 400 && status < 500 {
		return errorFromResponse(status, body)
	}
	return errors.New("control may have arrived. Do not send it again automatically")
}

// ErrBoxStreamDropped marks only a failed read. Never retry a write on this signal.
var ErrBoxStreamDropped = errors.New("command stream disconnected")
var ErrBoxStreamReconnect = errors.New("command stream requested reconnection")
var ErrBoxRunNotFound = errors.New("command is unavailable. It may still be starting or have expired")

// StreamBoxCommand reads one attachment. The consumer owns the cursor and
// advances it only after writing the entire event to the correct destination.
func (c *Client) StreamBoxCommand(ctx context.Context, box, run uuid.UUID, offsets WorkspaceRunOffsets, attached func(), consume func(WorkspaceRunEvent) error) error {
	ctx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	path := boxCommandEndpoint(box) + "/" + run.String() + "/stream"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+c.Token)
	request.Header.Set("Accept", "text/event-stream")
	request.Header.Set("Last-Event-ID", offsets.ID())
	httpClient := c.workspaceStreamHTTP()
	httpClient.CheckRedirect = refuseBoxRedirect
	request.Close = true
	response, err := httpClient.Do(request)
	if err != nil {
		if isTransientRequestError(err) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return ErrBoxStreamDropped
		}
		return err
	}
	defer closeBody(response)
	if response.StatusCode != http.StatusOK {
		if response.StatusCode == http.StatusNotFound {
			return ErrBoxRunNotFound
		}
		if response.StatusCode >= 200 && response.StatusCode < 300 {
			return errors.New("missing command event stream")
		}
		if response.StatusCode >= 500 {
			return ErrBoxStreamDropped
		}
		body, _ := readResponseBody(response)
		return errorFromResponse(response.StatusCode, body)
	}
	media, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || media != "text/event-stream" {
		return errors.New("expected a command event stream")
	}
	attached()
	return readBoxCommandEvents(response.Body, offsets, consume)
}

var errBoxFrame = errors.New("invalid or incomplete command event")

func readBoxCommandEvents(input io.Reader, offsets WorkspaceRunOffsets, consume func(WorkspaceRunEvent) error) error {
	// Output is at most 32 KiB before base64 encoding. Bound each line, and
	// store at most the three fields in the Box SSE contract.
	reader := bufio.NewReaderSize(input, 64<<10)
	fields := map[string]string{}
	for {
		raw, err := reader.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			return errBoxFrame
		}
		if err != nil {
			return ErrBoxStreamDropped
		}
		line := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
		if strings.HasPrefix(line, ":") {
			continue
		}
		if line != "" {
			key, value, ok := strings.Cut(line, ":")
			if key != "event" && key != "id" && key != "data" {
				continue
			}
			if _, seen := fields[key]; seen || !ok {
				return errBoxFrame
			}
			fields[key] = strings.TrimPrefix(value, " ")
			continue
		}
		if len(fields) == 0 {
			continue
		}
		kind, id, data := fields["event"], fields["id"], fields["data"]
		clear(fields)
		switch kind {
		case WorkspaceRunEventReconnect:
			return ErrBoxStreamReconnect
		case WorkspaceRunEventError:
			return errors.New("the command can no longer be followed")
		case WorkspaceRunEventStdout, WorkspaceRunEventStderr:
			event, ok := decodeWorkspaceRunFrame(kind, id, data)
			if !ok || event.Type != kind || len(event.Data) == 0 || len(event.Data) > 32<<10 {
				return errBoxFrame
			}
			if kind == WorkspaceRunEventStdout {
				offsets.Stdout += int64(len(event.Data))
			} else {
				offsets.Stderr += int64(len(event.Data))
			}
			if offsets.ID() != id || offsets.Stdout+offsets.Stderr > 4<<20 {
				return errBoxFrame
			}
			if err := consume(event); err != nil {
				return err
			}
		case WorkspaceRunEventExit:
			var exit struct {
				Code    *int   `json:"code"`
				Started *bool  `json:"started"`
				State   string `json:"state"`
			}
			if json.Unmarshal([]byte(data), &exit) != nil || exit.Started == nil || exit.Code == nil || *exit.Code < 0 || *exit.Code > 255 || exit.State != "finished" {
				return errBoxFrame
			}
			if !*exit.Started {
				return errors.New("the command did not start")
			}
			return consume(WorkspaceRunEvent{Type: kind, Started: true, ExitCode: *exit.Code})
		default:
			return errBoxFrame
		}
	}
}
