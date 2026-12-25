package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
)

// A path, method or body typo here fails against a real platform and passes
// every command-wiring test, so each call is pinned on the request itself. A
// node name is one path segment, escaped, and an absent hold-off sends no body
// at all so the platform's own default applies.
func TestAgentCINodesLaneParity(t *testing.T) {
	zero, ninety := 0, 90
	lanes := []struct {
		name       string
		wantMethod string
		wantPath   string
		wantBody   string
		call       func(testClient *Client) error
	}{
		{
			name:       "list reads the cluster's CI nodes",
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/org/clusters/cluster-1/agent/ci-nodes",
			call: func(testClient *Client) error {
				_, listError := testClient.ListAgentCINodes(context.Background(), "cluster-1")
				return listError
			},
		},
		{
			name:       "undegrade without a hold-off sends no body",
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/org/clusters/cluster-1/agent/ci-nodes/ci-large-16c-0/undegrade",
			call: func(testClient *Client) error {
				_, undegradeError := testClient.UndegradeAgentCINode(context.Background(), "cluster-1", "ci-large-16c-0", nil)
				return undegradeError
			},
		},
		{
			name:       "undegrade names the hold-off in minutes",
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/org/clusters/cluster-1/agent/ci-nodes/ci-large-16c-0/undegrade",
			wantBody:   `{"hold_off_minutes":90}`,
			call: func(testClient *Client) error {
				_, undegradeError := testClient.UndegradeAgentCINode(context.Background(), "cluster-1", "ci-large-16c-0", &ninety)
				return undegradeError
			},
		},
		{
			name:       "a hold-off of zero is sent, not dropped",
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/org/clusters/cluster-1/agent/ci-nodes/ci-large-16c-0/undegrade",
			wantBody:   `{"hold_off_minutes":0}`,
			call: func(testClient *Client) error {
				_, undegradeError := testClient.UndegradeAgentCINode(context.Background(), "cluster-1", "ci-large-16c-0", &zero)
				return undegradeError
			},
		},
	}
	for _, lane := range lanes {
		t.Run(lane.name, func(t *testing.T) {
			var seenMethod, seenPath, seenBody string
			testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
				seenMethod, seenPath = request.Method, request.URL.EscapedPath()
				body, readError := io.ReadAll(request.Body)
				if readError != nil {
					t.Errorf("reading the request body: %v", readError)
				}
				seenBody = string(body)
				jsonResponse(t, writer, http.StatusOK, map[string]any{"nodes": []any{}})
			})
			if callError := lane.call(testClient); callError != nil {
				t.Fatalf("call error = %v", callError)
			}
			if seenMethod != lane.wantMethod || seenPath != lane.wantPath || seenBody != lane.wantBody {
				t.Errorf("sent %s %s %q, want %s %s %q", seenMethod, seenPath, seenBody, lane.wantMethod,
					lane.wantPath, lane.wantBody)
			}
		})
	}
}

func TestAgentCINodesDecodeTheAnswer(t *testing.T) {
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		jsonResponse(t, writer, http.StatusOK, map[string]any{"nodes": []any{
			map[string]any{"name": "ci-large-16c-0", "is_degraded": true, "reason": "cpu-steal", "marked_by": "loop",
				"marked_at": "2026-12-07T09:00:00Z", "evidence": "CPU steal 43%", "hold_off_until": nil, "hold_off_by": nil},
			map[string]any{"name": "ci-large-16c-1", "is_degraded": false, "reason": nil, "marked_by": nil,
				"marked_at": nil, "evidence": nil, "hold_off_until": "2026-12-07T14:00:00Z", "hold_off_by": "user:x"},
		}})
	})
	list, listError := testClient.ListAgentCINodes(context.Background(), "cluster-1")
	if listError != nil || len(list.Nodes) != 2 {
		t.Fatalf("list = %+v, %v", list, listError)
	}
	first, second := list.Nodes[0], list.Nodes[1]
	if !first.IsDegraded || *first.Reason != "cpu-steal" || *first.MarkedBy != "loop" || first.HoldOffUntil != nil {
		t.Errorf("first = %+v", first)
	}
	if second.IsDegraded || second.Reason != nil || *second.HoldOffUntil != "2026-12-07T14:00:00Z" {
		t.Errorf("second = %+v", second)
	}
}

func TestAgentCINodeUndegradeKeepsThePlatformsRefusal(t *testing.T) {
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		jsonResponse(t, writer, http.StatusConflict, map[string]any{"detail": "The node is not marked degraded"})
	})
	_, undegradeError := testClient.UndegradeAgentCINode(context.Background(), "cluster-1", "ci-large-16c-1", nil)
	var unexpected *UnexpectedResponseError
	if !errors.As(undegradeError, &unexpected) || unexpected.StatusCode != http.StatusConflict ||
		undegradeError.Error() != "The node is not marked degraded" {
		t.Fatalf("error = %v, want the platform's 409 sentence", undegradeError)
	}
}
