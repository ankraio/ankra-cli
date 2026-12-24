package cmd

import (
	"fmt"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

var ticketsCodeCmd = &cobra.Command{
	Use:   "code <ticket>",
	Short: "Hand a ticket to the Ankra AI coding agent, which opens a pull request",
	Long: `Hand a ticket to the Ankra AI coding agent. It works the change in the
application's Ankra Workspace, pushes a branch of its own (ankra/ticket-<n>)
and opens a pull request against the application's branch, which then gets
the Ankra AI review and the pipeline like any other. It never merges.

The agent acts as you, so it needs the applications.deploy permission and
can do no more than you can. Your organisation's AI pause, its daily AI spend
cap and its approval settings apply: if opening a pull request needs an
approval, the agent waits for one. --application names the application whose
GitHub repository it changes, by name or id. --instructions adds what the
agent should know beyond the ticket.

The coding agent is in preview: until it is enabled for your organisation
the platform answers that the ticket was not found.`,
	Example: `  ankra tickets code T-42 --application shop-api
  ankra tickets code 42 --application shop-api --instructions "Reuse the existing router"
  ankra tickets code T-42 --application shop-api -o json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		applicationReference, _ := cmd.Flags().GetString("application")
		instructions, _ := cmd.Flags().GetString("instructions")
		if strings.TrimSpace(applicationReference) == "" {
			return withExitCode(exitUsage, fmt.Errorf("--application is required: the application whose repository the agent changes"))
		}
		applicationID, resolveError := resolveApplicationID(cmd.Context(), apiClient, applicationReference)
		if resolveError != nil {
			return resolveError
		}
		ticket, ticketError := resolveTicketReference(args[0])
		if ticketError != nil {
			return ticketError
		}
		started, startError := apiClient.StartTicketCodingAgent(ticket.ID, client.TicketCodingAgentRequest{
			ApplicationID: applicationID,
			Instructions:  strings.TrimSpace(instructions),
		})
		if startError != nil {
			return ticketWriteError(startError)
		}
		handled, renderError := renderStructured(cmd, started)
		if renderError != nil || handled {
			return renderError
		}
		output := cmd.OutOrStdout()
		_, _ = fmt.Fprintf(output, "The coding agent is working on T-%d.\n", ticket.TicketNumber)
		_, _ = fmt.Fprintf(output, "  Repository: %s\n", started.Repository)
		_, _ = fmt.Fprintf(output, "  Branch:     %s -> %s\n", started.Branch, started.BaseBranch)
		_, _ = fmt.Fprintf(output, "  Agent task: %s\n", started.AgentTask.ID)
		if started.AgentTask.URL != "" {
			_, _ = fmt.Fprintf(output, "  Follow it:  %s\n", started.AgentTask.URL)
		}
		_, _ = fmt.Fprintf(output, "Its pull request and progress land on the ticket: ankra tickets get T-%d\n", ticket.TicketNumber)
		return nil
	},
}

func init() {
	ticketsCodeCmd.Flags().String("application", "", "The application whose GitHub repository the agent changes (name or id)")
	ticketsCodeCmd.Flags().String("instructions", "", "What the agent should know beyond the ticket (up to 1500 characters)")
	registerStructuredOutputFlags(ticketsCodeCmd)
	ticketsCmd.AddCommand(ticketsCodeCmd)
}
