package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// The application image commands. An application's one component publishes
// its images at a path named after the component; renaming the image copies
// what it published there to the path of the new name, then switches the
// application to it (ankra-hylt7a.3).

// imageRenameStalledAnswers is how many answers in a row may report the same
// number of copied images before the command stops repeating the request: a
// copy that did not move for that long is not going to finish now.
const imageRenameStalledAnswers = 3

// applicationNotFoundDetail is the platform's sentence for an application
// the caller cannot see, which tells it from a platform without the route.
const applicationNotFoundDetail = "Application not found"

func newApplicationImageCommand() *cobra.Command {
	imageCommand := &cobra.Command{
		Use:   "image",
		Short: "Rename the container image an application publishes",
		Long: `Rename the container image an application publishes.

An application's component publishes its images at a path named after the
component, in the registry the application publishes to. Renaming the image
gives the component a new name and moves the application to the path that
name gives, keeping every image it published before.`,
	}
	imageCommand.AddCommand(newApplicationImageRenameCommand())
	return imageCommand
}

func newApplicationImageRenameCommand() *cobra.Command {
	renameCommand := &cobra.Command{
		Use:   "rename <application> <new-name>",
		Short: "Give an application's image a new name, keeping every image it published",
		Long: `Give the image of an application's component a new name.

Ankra first copies every image the application published at its current path
to the path of the new name, in the same registry. Only when every image is
there does the application take the new name and publish at the new path. Its
id, its deployments, its rollback targets and its security history stay, and
the images at the earlier path stay where they are.

The copy can take several requests. The command repeats the request and shows
how many images are copied, until the rename is done. It stops when the count
has not moved for three answers in a row, and Ctrl-C stops it at any time.
Either way nothing is renamed until the copy is done, and running the same
command again continues the copy where it stopped.

It needs an application with one component, built on Ankra Pipelines from the
repository's root, that publishes to the organisation's own registry on Ankra,
and nothing running for it at that moment: no setup, pipeline run, build or
deploy. Otherwise nothing is renamed and the message says why.

Afterwards rename the component in the repository too; the command prints
what to change.

Exit codes: 0 when the image is renamed or already has the name, 2 for a name
an image cannot take, 3 when there is no such application, 4 when you decline,
8 when the rename is refused (nothing was renamed), 9 when the copy stopped
before it was done (the same command continues it), 1 when the registry could
not copy or answered too slowly.`,
		Example: "  ankra application image rename shop webshop\n" +
			"  ankra application image rename 0b7c4d06-5f6a-4b8c-9d0e-1f2a3b4c5d6e webshop --yes -o json",
		Args: cobra.ExactArgs(2),
		RunE: runApplicationImageRename,
	}
	renameCommand.Flags().Bool("yes", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(renameCommand)
	return renameCommand
}

func runApplicationImageRename(command *cobra.Command, arguments []string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	name := strings.TrimSpace(arguments[1])
	if name == "" {
		return withExitCode(exitUsage, errors.New("give the image's new name, for example webshop"))
	}
	skipConfirmation, _ := command.Flags().GetBool("yes")
	if format != outputDefault && !skipConfirmation {
		return withExitCode(exitUsage, errors.New("-o needs --yes: structured output cannot ask for confirmation"))
	}
	applicationID, resolveError := resolveApplicationArgument(command, arguments)
	if resolveError != nil {
		return resolveError
	}
	application := strings.TrimSpace(arguments[0])
	// The human lines go to stdout unless stdout carries the structured answer.
	notes := command.OutOrStdout()
	if format != outputDefault {
		notes = command.ErrOrStderr()
	}
	writeImageRenamePlan(notes, application, name)
	message := fmt.Sprintf("Rename the image of %s to %s? [y/N] ", application, name)
	if confirmError := confirmPrompt(command.InOrStdin(), command.ErrOrStderr(), message, skipConfirmation); confirmError != nil {
		return confirmError
	}

	ctx, stopSignals := signal.NotifyContext(command.Context(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	renaming := imageRenameRun{applicationID: applicationID, application: application, name: name, notes: notes}
	answer, renameError := renaming.repeat(ctx)
	if renameError != nil {
		if answer != nil && format != outputDefault {
			if _, renderError := renderStructured(command, answer.Document); renderError != nil {
				return renderError
			}
		}
		return renameError
	}
	if format != outputDefault {
		_, renderError := renderStructured(command, answer.Document)
		return renderError
	}
	var rename applicationImageRename
	if decodeError := json.Unmarshal(answer.Document, &rename); decodeError != nil {
		return fmt.Errorf("the platform answered the rename, but its answer could not be read: %w", decodeError)
	}
	writeApplicationImageRename(command.OutOrStdout(), application, rename)
	return nil
}

// writeImageRenamePlan says what the rename does before it starts.
func writeImageRenamePlan(output io.Writer, application string, name string) {
	_, _ = fmt.Fprintf(output, "Renaming the image of %s to %s:\n", application, name)
	_, _ = fmt.Fprintln(output, "  1. Ankra copies every image it published to the path of the new name, in the same registry.")
	_, _ = fmt.Fprintln(output, "     The application keeps its current name and path while they are copied.")
	_, _ = fmt.Fprintln(output, "  2. Once every image is there, it takes the new name and publishes at the new path.")
	_, _ = fmt.Fprintln(output, "     Its id, deployments, rollback targets and security history stay.")
	_, _ = fmt.Fprintln(output, "The copy can take several requests; this command repeats them until it is done.")
	_, _ = fmt.Fprintln(output, "Ctrl-C stops it, and running the same command again continues the copy.")
}

// imageRenameRun repeats the rename request while the platform answers that
// the copy is unfinished and its count moves.
type imageRenameRun struct {
	applicationID string
	application   string
	name          string
	notes         io.Writer
}

// repeat sends the request until the platform answers the rename or refuses
// it. When it stops early, because the count stood still or Ctrl-C, it
// answers the last progress the platform sent beside an exitWaiting error. An
// answer that arrived is never dropped for a Ctrl-C that came with it: the
// rename may be written. Any other error comes alone, since an earlier
// progress is not its answer.
func (renaming imageRenameRun) repeat(ctx context.Context) (*client.ApplicationImageRenameAnswer, error) {
	request := client.RenameApplicationImageRequest{Name: renaming.name}
	var last *client.ApplicationImageRenameAnswer
	lastProgress := applicationImageRenameCopy{ImagesCopied: -1}
	unmoved := 0
	for {
		answer, renameError := apiClient.RenameApplicationImage(ctx, renaming.applicationID, request)
		if renameError != nil && ctx.Err() != nil {
			return last, renaming.interrupted(lastProgress)
		}
		if renameError != nil {
			return nil, imageRenameError(renameError)
		}
		if !answer.IsUnfinished {
			return answer, nil
		}
		var progress applicationImageRenameCopy
		if decodeError := json.Unmarshal(answer.Document, &progress); decodeError != nil {
			return nil, fmt.Errorf("the platform answered that the copy goes on, but its answer could not be read: %w", decodeError)
		}
		_, _ = fmt.Fprintf(renaming.notes, "Copied %d of %d images to %s.\n", progress.ImagesCopied,
			progress.ImagesToCopy, progress.ImageRepository)
		if progress.ImagesCopied == lastProgress.ImagesCopied && progress.ImagesToCopy == lastProgress.ImagesToCopy {
			unmoved++
		} else {
			unmoved = 0
		}
		last, lastProgress = answer, progress
		if ctx.Err() != nil {
			return last, renaming.interrupted(lastProgress)
		}
		if unmoved >= imageRenameStalledAnswers {
			return last, withExitCode(exitWaiting, fmt.Errorf(
				"the copy has not moved for %d answers in a row, at %d of %d images. Nothing was renamed yet; "+
					"run the same command again later to continue it", imageRenameStalledAnswers,
				progress.ImagesCopied, progress.ImagesToCopy))
		}
	}
}

// interrupted is the error of a rename stopped by Ctrl-C. The platform stops
// where it was: the copy is continued, or the rename confirmed, by the same
// command.
func (renaming imageRenameRun) interrupted(lastProgress applicationImageRenameCopy) error {
	copied := ""
	if lastProgress.ImagesCopied >= 0 {
		copied = fmt.Sprintf(" after %d of %d images were copied", lastProgress.ImagesCopied, lastProgress.ImagesToCopy)
	}
	return withExitCode(exitWaiting, fmt.Errorf(
		"stopped%s. Run the same command again: it continues the copy, or says the image of %s is already named %s",
		copied, renaming.application, renaming.name))
}

// imageRenameError gives the platform's refusal its exit code and its own
// sentence. A name no image can take is a bad argument, a refusal renamed
// nothing, and a registry that could not copy or answered too slowly is a
// failure the same command can meet again later. A platform without the
// route says so instead of reading as a missing application.
func imageRenameError(renameError error) error {
	var unexpected *client.UnexpectedResponseError
	if !errors.As(renameError, &unexpected) {
		return renameError
	}
	detail := strings.TrimSpace(unexpected.Detail)
	switch {
	case unexpected.StatusCode == http.StatusMethodNotAllowed ||
		(unexpected.StatusCode == http.StatusNotFound && detail != applicationNotFoundDetail &&
			(detail == "" || strings.EqualFold(detail, "Not Found"))):
		return errors.New("this Ankra platform cannot rename application images yet. Nothing was changed")
	case detail == "":
		return renameError
	case unexpected.StatusCode == http.StatusBadRequest:
		return withExitCode(exitUsage, renameError)
	case unexpected.StatusCode == http.StatusConflict:
		return withExitCode(exitBlocked, renameError)
	case unexpected.StatusCode == http.StatusBadGateway || unexpected.StatusCode == http.StatusServiceUnavailable:
		// The registry's answer, not a platform bug: the sentence alone,
		// without the bug-report hint an unexpected 5xx gets.
		return errors.New(detail)
	}
	return renameError
}

// applicationImageRenameCopy is the progress of an unfinished copy (202).
type applicationImageRenameCopy struct {
	PreviousImageRepository string `json:"previous_image_repository"`
	ImageRepository         string `json:"image_repository"`
	ImagesCopied            int    `json:"images_copied"`
	ImagesToCopy            int    `json:"images_to_copy"`
}

// applicationImageRename is the part of the rename (200) the summary prints;
// -o json and -o yaml print the answer itself.
type applicationImageRename struct {
	AlreadyRenamed          bool   `json:"already_renamed"`
	PreviousComponent       string `json:"previous_component"`
	Component               string `json:"component"`
	PreviousImageRepository string `json:"previous_image_repository"`
	ImageRepository         string `json:"image_repository"`
	RepositoryFollowUp      string `json:"repository_follow_up"`
}

func writeApplicationImageRename(output io.Writer, application string, rename applicationImageRename) {
	if rename.AlreadyRenamed {
		_, _ = fmt.Fprintf(output, "The image of %s is already named %s, at %s. Nothing was renamed.\n",
			application, rename.Component, rename.ImageRepository)
		return
	}
	_, _ = fmt.Fprintf(output, "Renamed the image of %s from %s to %s.\n", application, rename.PreviousComponent,
		rename.Component)
	if rename.ImageRepository == rename.PreviousImageRepository {
		_, _ = fmt.Fprintf(output, "It still publishes at %s.\n", rename.ImageRepository)
	} else {
		_, _ = fmt.Fprintf(output, "It publishes at %s now; the images at %s stay there.\n", rename.ImageRepository,
			rename.PreviousImageRepository)
	}
	if followUp := strings.TrimSpace(rename.RepositoryFollowUp); followUp != "" {
		_, _ = fmt.Fprintf(output, "\nIn the repository: %s\n", followUp)
	}
}
