package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// The application repository commands. An application is bound to its GitHub
// repository by owner and name, so a repository renamed or transferred on
// GitHub leaves it at a name no push arrives under any more
// (ankra-fsrphk).

func newApplicationRepositoryCommand() *cobra.Command {
	repositoryCommand := &cobra.Command{
		Use:   "repository",
		Short: "Point an application at its GitHub repository's new name",
		Long: `Point an application at its GitHub repository's new name.

Ankra knows an application's repository by its owner and name. After a rename
or a transfer on GitHub, pushes and pull requests arrive under the new name,
so the application has to be moved to it.`,
	}
	repositoryCommand.AddCommand(newApplicationRepositoryMoveCommand())
	return repositoryCommand
}

func newApplicationRepositoryMoveCommand() *cobra.Command {
	moveCommand := &cobra.Command{
		Use:   "move <application-id> <owner/name>",
		Short: "Move an application to its GitHub repository's new owner and name",
		Long: `Move an application to its GitHub repository's new owner and name.

Rename or transfer the repository on GitHub first, then run this at once: until
the move, a push to the renamed repository starts nothing in Ankra. After a
transfer, the Ankra GitHub App has to be installed on the new owner too, or its
pushes do not reach Ankra.

The application moves only when GitHub itself says that its current repository
now has the name you give, so this cannot point an application at another
repository. Otherwise nothing is changed, the message says why, and the exit
code is 8; it is also refused while a job for the application is running, such
as its setup.

The application keeps its id, its deployments and its history. Its pipeline
repository moves with it, and its images keep the paths they have. The other
applications you can see in the same repository are listed, and each needs its
own move.`,
		Example: "  ankra application repository move shop acme/webshop\n" +
			"  ankra application repository move 0b7c4d06-5f6a-4b8c-9d0e-1f2a3b4c5d6e acme/webshop -o json",
		Args: cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			moveRequest, nameError := repositoryMoveRequestFromArgument(arguments[1])
			if nameError != nil {
				return withExitCode(exitUsage, nameError)
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return resolveError
			}
			payload, moveError := apiClient.MoveApplicationRepository(command.Context(), applicationID, moveRequest)
			if moveError != nil {
				return repositoryMoveError(moveError)
			}
			if format != outputDefault {
				return renderApplicationPayload(command, payload)
			}
			var move applicationRepositoryMove
			if decodeError := json.Unmarshal(payload, &move); decodeError != nil {
				return fmt.Errorf("the platform answered the move, but its answer could not be read: %w", decodeError)
			}
			writeApplicationRepositoryMove(command.OutOrStdout(), arguments[0], move)
			return nil
		},
	}
	registerStructuredOutputFlags(moveCommand)
	return moveCommand
}

// repositoryMoveError gives the platform's answer its exit code: a name GitHub
// could not have is a bad argument, and a refusal changed nothing. A GitHub that
// could not answer stays a failure that is worth trying again.
func repositoryMoveError(moveError error) error {
	var unexpected *client.UnexpectedResponseError
	if !errors.As(moveError, &unexpected) {
		return moveError
	}
	switch unexpected.StatusCode {
	case http.StatusBadRequest:
		return withExitCode(exitUsage, moveError)
	case http.StatusConflict:
		return withExitCode(exitBlocked, moveError)
	}
	return moveError
}

// applicationRepositoryMove is the part of the platform's answer the summary
// prints; -o json and -o yaml print the answer itself.
type applicationRepositoryMove struct {
	AlreadyMoved                     bool   `json:"already_moved"`
	PreviousRepository               string `json:"previous_repository"`
	Repository                       string `json:"repository"`
	PipelineRepositoryMoved          bool   `json:"pipeline_repository_moved"`
	ImageBase                        string `json:"image_base"`
	ApplicationsAtPreviousRepository []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"applications_at_previous_repository"`
}

// repositoryMoveRequestFromArgument splits <owner/name>. Which names GitHub
// allows is the platform's to say; this refuses only what is not one owner and
// one name, such as a URL.
func repositoryMoveRequestFromArgument(argument string) (client.MoveApplicationRepositoryRequest, error) {
	owner, name, isPair := strings.Cut(strings.TrimSpace(argument), "/")
	if !isPair || owner == "" || name == "" || strings.ContainsAny(name, "/ ") || strings.ContainsAny(owner, ": ") {
		return client.MoveApplicationRepositoryRequest{}, errors.New(
			"give the repository's new owner and name as GitHub shows them, for example acme/webshop")
	}
	return client.MoveApplicationRepositoryRequest{Owner: owner, Name: name}, nil
}

func writeApplicationRepositoryMove(output io.Writer, application string, move applicationRepositoryMove) {
	if move.AlreadyMoved {
		_, _ = fmt.Fprintf(output, "%s is already at %s. Nothing was changed.\n", application, move.Repository)
		return
	}
	_, _ = fmt.Fprintf(output, "Moved %s from %s to %s.\n", application, move.PreviousRepository, move.Repository)
	if move.PipelineRepositoryMoved {
		_, _ = fmt.Fprintln(output, "Its pipeline repository moved with it.")
	}
	if move.ImageBase != "" {
		_, _ = fmt.Fprintf(output, "Its images keep their paths, named after %s.\n", move.ImageBase)
	}
	if len(move.ApplicationsAtPreviousRepository) == 0 {
		return
	}
	_, _ = fmt.Fprintf(output, "\nStill at %s, each needs its own move:\n", move.PreviousRepository)
	for _, other := range move.ApplicationsAtPreviousRepository {
		_, _ = fmt.Fprintf(output, "  ankra application repository move %s %s  # %q\n", other.ID, move.Repository, other.Name)
	}
}
