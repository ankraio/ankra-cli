package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
)

func TestBoxCommandAddressingAndDeliveryUnknown(t *testing.T) {
	box, run := uuid.New(), uuid.New()
	org, project := uuid.NewString(), uuid.NewString()
	path := boxesPath + "/" + box.String() + "/exec"
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic" || r.Header.Get(orgOverrideHeader) != org || r.Header.Get(projectOverrideHeader) != project {
			t.Error("wrong credentials or project")
		}
		calls.Add(1)
		data, _ := io.ReadAll(r.Body)
		switch r.Method + " " + r.URL.Path {
		case "POST " + path:
			if string(data) != `{"argv":["tool","--opt","two words",""],"working_directory":"/work here"}` {
				t.Errorf("argv changed %s", data)
			}
			if _, err := uuid.Parse(r.Header.Get("Idempotency-Key")); err != nil {
				t.Error("missing launch key")
			}
			w.WriteHeader(503)
			_, _ = fmt.Fprintf(w, `{"reason":"delivery_unknown","run_id":%q}`, run.String())
		case "POST " + path + "/" + run.String() + "/control":
			if string(data) != `{"stdin_base64":"AP8="}` || r.Header.Get("Idempotency-Key") != "" {
				t.Error("unexpected input")
			}
			w.WriteHeader(204)
		case "GET " + path + "/" + run.String() + "/stream":
			if r.Header.Get("Last-Event-ID") != "3:0" || r.Header.Get("Accept") != "text/event-stream" {
				t.Error("lost offsets")
			}
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			_, _ = fmt.Fprint(w, ": keepalive\r\n\r\nid: 3:2\r\nevent: stderr\r\ndata: {\"data\":\"AP8=\"}\r\n\r\nevent: exit\ndata: {\"code\":9,\"state\":\"finished\",\"started\":true}\n\n")
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	c := New("synthetic", server.URL)
	c.SetOrganisationOverride(org)
	c.SetProjectOverride(project)
	id, err := c.StartBoxCommand(t.Context(), box, BoxCommand{Argv: []string{"tool", "--opt", "two words", ""}, WorkingDirectory: "/work here"})
	if err != nil || id != run {
		t.Fatalf("launch %s %v", id, err)
	}
	if err = c.ControlBoxCommand(t.Context(), box, id, BoxCommandControl{Input: []byte{0, 255}}); err != nil {
		t.Fatal(err)
	}
	var events []WorkspaceRunEvent
	err = c.StreamBoxCommand(t.Context(), box, id, WorkspaceRunOffsets{Stdout: 3}, func() {}, func(event WorkspaceRunEvent) error { events = append(events, event); return nil })
	if err != nil || len(events) != 2 || events[0].ID != "3:2" || string(events[0].Data) != "\x00\xff" || events[1].ExitCode != 9 || calls.Load() != 3 {
		t.Fatalf("events %+v, calls %d, %v", events, calls.Load(), err)
	}
}

func TestBoxCommandNoImplicitResubmission(t *testing.T) {
	for _, status := range []int{307, 308, 503, 502, 202, 401} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var calls atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Location", "/duplicate")
				w.WriteHeader(status)
				_, _ = fmt.Fprint(w, `{"reason":"delivery_unknown"}`)
			}))
			defer s.Close()
			c := New("synthetic", s.URL)
			id, err := c.StartBoxCommand(t.Context(), uuid.New(), BoxCommand{Argv: []string{"private-argument"}})
			if err == nil || id != uuid.Nil || strings.Contains(err.Error(), "private-argument") {
				t.Fatal("unconfirmed launch")
			}
			if err = c.ControlBoxCommand(t.Context(), uuid.New(), uuid.New(), BoxCommandControl{EOF: true}); err == nil {
				t.Fatal("unconfirmed input")
			}
			if calls.Load() != 2 {
				t.Fatalf("duplicate request %d", calls.Load())
			}
		})
	}
}

func TestBoxCommandRequiresCompleteMatchingFrames(t *testing.T) {
	for _, data := range []string{
		"event: stdout\nid: 1:0\ndata: {\"data\":\"YQ==\"}\n",
		"event: stdout\nid: 2:0\ndata: {\"data\":\"YQ==\"}\n\n",
		"event: stderr\nid: 1:0\ndata: {\"data\":\"YQ==\"}\n\n",
		"event: stdout\nid: 1:0\nid: 1:0\ndata: YQ==\n\n",
		"event: stdout\nid: 1:0\ndata: !!!\n\n",
		"event: error\ndata: {\"message\":\"private-argument\"}\n\n",
		"data: " + strings.Repeat("x", 70000) + "\n\n",
		"event: exit\ndata: {}\n\n",
		"event: exit\ndata: {\"state\":\"finished\",\"started\":false,\"code\":0}\n\n",
		"event: exit\ndata: {\"state\":\"lost\",\"started\":true,\"code\":0}\n\n",
		"event: exit\ndata: {\"state\":\"finished\",\"started\":true,\"code\":256}\n\n",
	} {
		err := readBoxCommandEvents(strings.NewReader(data), WorkspaceRunOffsets{}, func(WorkspaceRunEvent) error { t.Fatal("bad frame consumed"); return nil })
		if err == nil || strings.Contains(err.Error(), "private-argument") {
			t.Fatalf("unsafe result %v", err)
		}
	}
}

func TestBoxCommandCancelledAndRefused(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(401)
		_ = json.NewEncoder(w).Encode(map[string]string{"detail": "expired"})
	}))
	defer server.Close()
	c := New("synthetic", server.URL)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.StartBoxCommand(ctx, uuid.New(), BoxCommand{Argv: []string{"true"}}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := c.StreamBoxCommand(t.Context(), uuid.New(), uuid.New(), WorkspaceRunOffsets{}, nil, nil); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("unexpected requests %d", calls.Load())
	}
}
