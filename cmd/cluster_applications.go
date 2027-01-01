package cmd

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

func newClusterApplicationsCommand() *cobra.Command {
	applicationsCommand := &cobra.Command{
		Use:     "applications",
		Aliases: []string{"application", "apps"},
		Short:   "See the applications deployed on a cluster",
		Long: `See the applications deployed on a cluster, and which environment of each one
runs there. 'ankra application' manages an application itself.`,
		Example: `  ankra cluster applications list --cluster production`,
	}
	applicationsCommand.AddCommand(newOperationCommand(operationCommand{
		use:     "list",
		aliases: []string{"ls"},
		short:   "List the applications deployed on a cluster",
		long: `List the applications deployed on a cluster, with the namespace and the
environment of each deployment.

The cluster is the one --cluster names, or the one 'ankra cluster select'
chose.`,
		example: `  ankra cluster applications list
  ankra cluster applications list --cluster production -o json`,
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, _ []string) (json.RawMessage, error) {
			cluster, resolveError := resolveActiveCluster(command)
			if resolveError != nil {
				return nil, resolveError
			}
			document, listError := apiClient.ListClusterApplications(command.Context(), cluster.ID)
			if listError != nil {
				return nil, fmt.Errorf("reading the applications of cluster '%s': %w", cluster.Name, listError)
			}
			return document, nil
		},
		human: printClusterApplications,
	}))
	return applicationsCommand
}

func printClusterApplications(out io.Writer, document json.RawMessage) error {
	var list struct {
		Applications []struct {
			ApplicationID string `json:"application_id"`
			Name          string `json:"name"`
			Namespace     string `json:"namespace"`
			Environment   *struct {
				Name string `json:"name"`
				Role string `json:"role"`
			} `json:"environment"`
		} `json:"applications"`
	}
	if decodeError := decodeDocument(document, &list); decodeError != nil {
		return decodeError
	}
	if len(list.Applications) == 0 {
		_, _ = fmt.Fprintln(out, "No applications are deployed on this cluster.")
		return nil
	}
	rows := make([]table.Row, 0, len(list.Applications))
	for _, application := range list.Applications {
		environment, role := "-", "-"
		if application.Environment != nil {
			environment, role = orDash(application.Environment.Name), orDash(application.Environment.Role)
		}
		rows = append(rows, table.Row{application.Name, orDash(application.Namespace), environment, role, application.ApplicationID})
	}
	renderRoundedTable(out, table.Row{"Name", "Namespace", "Environment", "Role", "Application ID"}, rows)
	return nil
}

func init() {
	clusterCmd.AddCommand(newClusterApplicationsCommand())
}
