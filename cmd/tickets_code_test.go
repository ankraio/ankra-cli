package cmd

import (
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

const codingAgentApplicationID = "5d1f6a2e-3c4b-4d5e-8f90-a1b2c3d4e5f6"

type ticketsCodeMock struct {
	*ticketsMock
	codingAgentTicketIDs []string
	codingAgentRequests  []client.TicketCodingAgentRequest
	codingAgentError     error
}

func (m *ticketsCodeMock) StartTicketCodingAgent(ticketID string, request client.TicketCodingAgentRequest) (*client.TicketCodingAgentStart, error) {
	m.codingAgentTicketIDs = append(m.codingAgentTicketIDs, ticketID)
	m.codingAgentRequests = append(m.codingAgentRequests, request)
	if m.codingAgentError != nil {
		return nil, m.codingAgentError
	}
	return &client.TicketCodingAgentStart{
		AgentTask:  client.TicketCodingAgentTask{ID: "task-1", URL: "/next/ai/agent-tasks/task-1"},
		Repository: "acme/shop-api",
		Branch:     "ankra/ticket-8-add-a-health-endpoint",
		BaseBranch: "main",
	}, nil
}

func TestTicketsCodeStartsTheCodingAgentAndNamesTheBranch(t *testing.T) {
	ticket := blockedTicketWithChoice()
	mock := &ticketsCodeMock{ticketsMock: &ticketsMock{tickets: []client.Ticket{ticket}}}

	output, runError := runConfirmCommand(t, mock, "", []*cobra.Command{ticketsCodeCmd},
		"tickets", "code", ticket.ID, "--application", codingAgentApplicationID,
		"--instructions", "  Reuse the existing router  ")
	if runError != nil {
		t.Fatalf("tickets code failed: %v", runError)
	}
	if len(mock.codingAgentRequests) != 1 {
		t.Fatalf("expected one start, got %d", len(mock.codingAgentRequests))
	}
	request := mock.codingAgentRequests[0]
	if mock.codingAgentTicketIDs[0] != ticket.ID || request.ApplicationID != codingAgentApplicationID ||
		request.Instructions != "Reuse the existing router" {
		t.Fatalf("start request = %s %+v", mock.codingAgentTicketIDs[0], request)
	}
	for _, expected := range []string{"acme/shop-api", "ankra/ticket-8-add-a-health-endpoint -> main", "task-1"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output lacks %q:\n%s", expected, output)
		}
	}
}

func TestTicketsCodeRequiresAnApplication(t *testing.T) {
	ticket := blockedTicketWithChoice()
	mock := &ticketsCodeMock{ticketsMock: &ticketsMock{tickets: []client.Ticket{ticket}}}

	_, runError := runConfirmCommand(t, mock, "", []*cobra.Command{ticketsCodeCmd}, "tickets", "code", ticket.ID)
	if runError == nil || !strings.Contains(runError.Error(), "--application is required") {
		t.Fatalf("expected a usage error naming --application, got %v", runError)
	}
	if len(mock.codingAgentRequests) != 0 {
		t.Fatal("nothing may be started without an application")
	}
}

func TestTicketsCodeTurnsARefusalIntoAUsageError(t *testing.T) {
	ticket := blockedTicketWithChoice()
	mock := &ticketsCodeMock{
		ticketsMock:      &ticketsMock{tickets: []client.Ticket{ticket}},
		codingAgentError: client.NewUnexpectedResponseError(400, "The coding agent works on GitHub repositories for now."),
	}

	_, runError := runConfirmCommand(t, mock, "", []*cobra.Command{ticketsCodeCmd},
		"tickets", "code", ticket.ID, "--application", codingAgentApplicationID)
	if runError == nil || exitCodeFor(runError) != exitUsage {
		t.Fatalf("a 400 must exit as a usage error, got %v", runError)
	}
}
