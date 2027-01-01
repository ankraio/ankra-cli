package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestBoxWritesCarryProjectIdentityAndReplayKeys(t *testing.T) {
	project, org, box := uuid.NewString(), uuid.NewString(), uuid.New()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic" || r.Header.Get(projectOverrideHeader) != project || r.Header.Get(orgOverrideHeader) != org {
			t.Error("lost organisation, project or bearer identity")
		}
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("wrong request method or content type: %s %s", r.Method, r.Header.Get("Content-Type"))
		}
		switch r.URL.Path {
		case boxesPath:
			if _, err := uuid.Parse(r.Header.Get("Idempotency-Key")); err != nil {
				t.Error("expected a fresh replay key")
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"box":{"id":"` + box.String() + `"},"warnings":[{"code":"credit_runway_short"}]}`))
		case boxesPath + "/" + box.String() + "/fork":
			if r.Header.Get("Idempotency-Key") != "retry-key" {
				t.Error("expected caller's replay key")
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"boxes":[],"copies_saved_secrets":true}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	api := New("synthetic", server.URL)
	api.SetOrganisationOverride(org)
	api.SetProjectOverride(project)
	reply, err := api.CreateBox(t.Context(), BoxCreate{Name: "demo", Template: "node", Location: "ankra-cloud", Size: "4c-8g", Zone: "se-sto1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if reply.Box.ID != box || !json.Valid(reply.RawJSON()) || !strings.Contains(string(reply.RawJSON()), "credit_runway_short") {
		t.Fatalf("missing box or warning: %s", reply.RawJSON())
	}
	fork, err := api.ForkBox(t.Context(), box, "copy", 1, "retry-key")
	if err != nil || !fork.CopiesSavedSecrets {
		t.Fatalf("fork: %+v, %v", fork, err)
	}
}

func TestBoxClientCancelsBeforeSending(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("cancelled request was sent") }))
	defer server.Close()
	api := New("synthetic", server.URL)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := api.ListBoxes(ctx, BoxQuery{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("list: %v", err)
	}
	if _, err := api.CreateBox(ctx, BoxCreate{}, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("create: %v", err)
	}
}
