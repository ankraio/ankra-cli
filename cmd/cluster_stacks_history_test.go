package cmd

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"ankra/internal/client"
)

type stackHistoryMock struct {
	history      *client.GetStackHistoryResponse
	historyError error
}

func (mock stackHistoryMock) GetStackHistory(_ string, _ string) (*client.GetStackHistoryResponse, error) {
	return mock.history, mock.historyError
}

const stackHistoryCommit = "4f2a9c1e7b3d5a6f8091a2b3c4d5e6f708192a3b"

// stackHistoryFixture is a stack as the platform answers it: a manifest whose
// versions carry no change type, one written by a GitOps sync and one from
// before provenance was recorded, and an addon whose versions do carry one.
func stackHistoryFixture() *client.GetStackHistoryResponse {
	createdAt := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	userName := "ada@example.com"
	configuration := "configuration"
	return &client.GetStackHistoryResponse{History: []client.StackHistoryItem{
		{
			ResourceName: "sample-service", ResourceType: "manifest", ResourceID: "res-1",
			VersionHistory: []client.StackVersionHistoryEntry{
				{
					VersionID: "0b7c4d06-5f6a-4b8c-9d0e-1f2a3b4c5d6e", CreatedAt: &createdAt,
					Provenance: map[string]any{
						"actor":   map[string]any{"kind": "system"},
						"channel": "gitops_sync",
						"reason":  map[string]any{"kind": "git_commit", "reference": stackHistoryCommit},
					},
				},
				{VersionID: "1c8d5e17-6a7b-4c9d-8e1f-2a3b4c5d6e7f", CreatedAt: &createdAt, UserName: &userName},
			},
		},
		{
			ResourceName: "ingress", ResourceType: "addon", ResourceID: "res-2",
			VersionHistory: []client.StackVersionHistoryEntry{
				{
					VersionID: "2d9e6f28-7b8c-4d0e-9f2a-3b4c5d6e7f80", CreatedAt: &createdAt, ChangeType: &configuration,
					Provenance: map[string]any{"actor": map[string]any{"kind": "user"}, "channel": "cli"},
				},
			},
		},
	}}
}

func TestStacksHistoryShowsTheVersionAndWhereItCameFrom(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetCommandFlags(t, clusterStacksHistoryCmd)
	setMockClient(t, stackHistoryMock{history: stackHistoryFixture()})

	output := captureStdout(t, func() {
		if _, executeError := executeCommand("cluster", "stacks", "history", "sample"); executeError != nil {
			t.Fatalf("stacks history failed: %v", executeError)
		}
	})

	for _, expected := range []string{
		"VERSION", "SOURCE",
		"0b7c4d06-5f6a-4b8c-9d0e-1f2a3b4c5d6e", "gitops_sync commit 4f2a9c1e7b3d",
		"1c8d5e17-6a7b-4c9d-8e1f-2a3b4c5d6e7f", "ada@example.com",
		"configuration", "cli",
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("stacks history output is missing %q\n%s", expected, output)
		}
	}
	if strings.Contains(output, stackHistoryCommit) {
		t.Errorf("the table should print the short commit, got the whole SHA\n%s", output)
	}
}

func TestStacksHistoryJSONCarriesTheWholeProvenance(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetCommandFlags(t, clusterStacksHistoryCmd)
	setMockClient(t, stackHistoryMock{history: stackHistoryFixture()})

	output, executeError := executeCommand("cluster", "stacks", "history", "sample", "-o", "json")
	if executeError != nil {
		t.Fatalf("stacks history -o json failed: %v", executeError)
	}

	var decoded client.GetStackHistoryResponse
	if unmarshalError := json.Unmarshal([]byte(output), &decoded); unmarshalError != nil {
		t.Fatalf("stacks history -o json must emit parseable JSON: %v\n%s", unmarshalError, output)
	}
	if got := getNestedString(decoded.History[0].VersionHistory[0].Provenance, "reason", "reference"); got != stackHistoryCommit {
		t.Errorf("commit in the structured output = %q, want the whole SHA", got)
	}
}

func TestStackVersionSource(t *testing.T) {
	cases := []struct {
		name       string
		provenance map[string]any
		want       string
	}{
		{name: "not_recorded", provenance: nil, want: "-"},
		{name: "channel_only", provenance: map[string]any{"channel": "web"}, want: "web"},
		{
			name: "git_commit",
			provenance: map[string]any{
				"channel": "gitops_sync",
				"reason":  map[string]any{"kind": "git_commit", "reference": stackHistoryCommit},
			},
			want: "gitops_sync commit 4f2a9c1e7b3d",
		},
		{
			name: "other_reason_keeps_its_reference_whole",
			provenance: map[string]any{
				"channel": "chat",
				"reason":  map[string]any{"kind": "confirmed_action", "reference": "0b7c4d06-5f6a-4b8c-9d0e-1f2a3b4c5d6e"},
			},
			want: "chat (confirmed_action 0b7c4d06-5f6a-4b8c-9d0e-1f2a3b4c5d6e)",
		},
		{
			name:       "reason_without_a_reference",
			provenance: map[string]any{"channel": "cli", "reason": map[string]any{"kind": "rollback"}},
			want:       "cli (rollback)",
		},
		{name: "empty_record", provenance: map[string]any{}, want: "-"},
		{
			name:       "reason_without_a_channel",
			provenance: map[string]any{"reason": map[string]any{"kind": "rollback"}},
			want:       "rollback",
		},
		{
			name: "commit_without_a_channel",
			provenance: map[string]any{
				"reason": map[string]any{"kind": "git_commit", "reference": stackHistoryCommit},
			},
			want: "commit 4f2a9c1e7b3d",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := stackVersionSource(testCase.provenance); got != testCase.want {
				t.Errorf("stackVersionSource() = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestStacksHistoryReportsAReadThatFailed(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetCommandFlags(t, clusterStacksHistoryCmd)
	setMockClient(t, stackHistoryMock{historyError: errors.New("stack not found")})

	_, executeError := executeCommand("cluster", "stacks", "history", "ghost")
	if executeError == nil || !strings.Contains(executeError.Error(), "stack not found") {
		t.Errorf("error = %v, want the platform's reason", executeError)
	}
}
