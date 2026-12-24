package cmd

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// registryImagesMaximumPages bounds --all: a repository holding more than
// this many pages is shown up to there, and says so.
const registryImagesMaximumPages = 50

// registryDigestShownLength is how much of a digest the table shows:
// "sha256:" and twelve hex characters, the length docker prints.
const registryDigestShownLength = len("sha256:") + 12

// registryImagesListing is the structured answer without --repository: the
// repositories of the selected project, as the storage breakdown reads them.
type registryImagesListing struct {
	Status       string                             `json:"status" yaml:"status"`
	Repositories []client.RegistryStorageRepository `json:"repositories" yaml:"repositories"`
}

func newRegistryImagesCommand() *cobra.Command {
	imagesCommand := &cobra.Command{
		Use:     "images",
		Aliases: []string{"image"},
		Short:   "List the registry's repositories, or a repository's tags with size, push time and scan",
		Long: `List what the organisation's registry holds.

Without --repository it lists the repositories of the registry projects (or of
the one --project names), largest first, with how many images each holds and
when it was last pushed to.

With --repository it lists that repository's images, newest push first: their
tags, digest, size, when they were pushed and last pulled, and the summary of
their vulnerability scan where the registry has one. The size is the
compressed size of the image's layers, which is what a pull downloads, so it
is the number to look at when a pull is slow.

--project is default (the organisation's own project) or the name of one of its
extra projects ('ankra registry projects list'). Pages of images follow
--cursor, which the previous page prints; --all reads every page.`,
		Example: "  ankra registry images\n" +
			"  ankra registry images --project builds\n" +
			"  ankra registry images --repository storefront/api\n" +
			"  ankra registry images --repository ankra-ci/storefront/api --all -o json",
		Args: cobra.NoArgs,
		RunE: runRegistryImages,
	}
	imagesCommand.Flags().String("project", "", "Registry project: default or an extra project's name (default: every project without --repository, the default project with it)")
	imagesCommand.Flags().String("repository", "", "Repository inside the project to list the images of, e.g. storefront/api")
	imagesCommand.Flags().Int("limit", 0, "Images per page, 1 to 100 (default: the platform's, 50)")
	imagesCommand.Flags().String("cursor", "", "Continue from the page a previous listing printed")
	imagesCommand.Flags().Bool("all", false, "Read every page of the repository's images")
	registerStructuredOutputFlags(imagesCommand)
	return imagesCommand
}

func runRegistryImages(command *cobra.Command, _ []string) error {
	if _, formatError := structuredFormatFromFlags(command); formatError != nil {
		return formatError
	}
	project, _ := command.Flags().GetString("project")
	repository, _ := command.Flags().GetString("repository")
	limit, _ := command.Flags().GetInt("limit")
	cursor, _ := command.Flags().GetString("cursor")
	readAll, _ := command.Flags().GetBool("all")
	project = strings.TrimSpace(project)
	repository = strings.Trim(strings.TrimSpace(repository), "/")
	if limit < 0 || limit > 100 {
		return withExitCode(exitUsage, fmt.Errorf("--limit must be between 1 and 100, got %d", limit))
	}
	if repository == "" {
		if cursor != "" || readAll || command.Flags().Changed("limit") {
			return withExitCode(exitUsage, errors.New("--cursor, --limit and --all page through one repository's images: add --repository"))
		}
		return runRegistryImagesRepositories(command, project)
	}
	if readAll && cursor != "" {
		return withExitCode(exitUsage, errors.New("--all reads from the first page; drop --cursor"))
	}
	return runRegistryImagesOfRepository(command, client.RegistryImagesQuery{Project: project, Repository: repository,
		Limit: limit, Cursor: cursor}, readAll)
}

func runRegistryImagesRepositories(command *cobra.Command, project string) error {
	repositories, listError := apiClient.ListRegistryStorageRepositories(command.Context())
	if listError != nil {
		return registryStorageRouteError(listError)
	}
	if repositories == nil {
		return errors.New("reading the registry repositories: the platform answered nothing")
	}
	listing := registryImagesListing{Status: repositories.Status, Repositories: []client.RegistryStorageRepository{}}
	for _, repository := range repositories.Repositories {
		if project == "" || strings.EqualFold(repository.Project, project) {
			listing.Repositories = append(listing.Repositories, repository)
		}
	}
	if rendered, renderError := renderStructured(command, listing); rendered || renderError != nil {
		return renderError
	}
	renderRegistryImagesRepositories(command.OutOrStdout(), listing, project)
	return nil
}

func renderRegistryImagesRepositories(out io.Writer, listing registryImagesListing, project string) {
	if listing.Status == client.RegistryStorageUsageUnknown {
		_, _ = fmt.Fprintln(out, "The registry could not be read just now, so the repositories are unknown (this does not mean empty). Try again in a minute.")
		return
	}
	if len(listing.Repositories) == 0 {
		if project != "" {
			_, _ = fmt.Fprintf(out, "The registry project %s holds no repositories.\n", project)
		} else {
			_, _ = fmt.Fprintln(out, "The registry holds no repositories yet.")
		}
		return
	}
	repositoryTable := table.NewWriter()
	repositoryTable.SetOutputMirror(out)
	repositoryTable.SetStyle(table.StyleRounded)
	repositoryTable.AppendHeader(table.Row{"Repository", "Project", "Images", "Size", "Last push"})
	for _, repository := range listing.Repositories {
		size := formatBytesGiB(repository.SizeBytes)
		switch {
		case repository.Unreadable:
			size = "unknown"
		case repository.Truncated:
			size = ">= " + size
		}
		lastPush := repository.LastPushedAt
		repositoryTable.AppendRow(table.Row{repository.Name, repository.Project, repository.ArtifactCount, size,
			registryShortTime(&lastPush)})
	}
	repositoryTable.Render()
	if listing.Status == client.RegistryStorageUsagePartial {
		_, _ = fmt.Fprintln(out, "Some of the registry could not be read, so this list may be incomplete.")
	}
	_, _ = fmt.Fprintln(out, "List a repository's tags, sizes and scans with: ankra registry images --repository <repository> [--project <project>]")
}

func runRegistryImagesOfRepository(command *cobra.Command, query client.RegistryImagesQuery, readAll bool) error {
	page, listError := apiClient.ListRegistryImages(command.Context(), query)
	if listError != nil {
		return registryImagesRouteError(listError, query)
	}
	if page == nil {
		return errors.New("reading the repository's images: the platform answered nothing")
	}
	if page.Images == nil {
		page.Images = []client.RegistryImage{}
	}
	isCapped := false
	for pagesRead := 1; readAll && page.NextCursor != nil; pagesRead++ {
		if pagesRead >= registryImagesMaximumPages {
			isCapped = true
			break
		}
		query.Cursor = *page.NextCursor
		next, nextError := apiClient.ListRegistryImages(command.Context(), query)
		if nextError != nil {
			return registryImagesRouteError(nextError, query)
		}
		if next == nil {
			return errors.New("reading the repository's images: the platform answered nothing")
		}
		page.Images = append(page.Images, next.Images...)
		page.NextCursor = next.NextCursor
		page.TotalCount = next.TotalCount
	}
	if isCapped {
		_, _ = fmt.Fprintf(command.ErrOrStderr(),
			"Stopped after %d pages; the listing is incomplete. Continue with --cursor %s.\n",
			registryImagesMaximumPages, *page.NextCursor)
	}
	if rendered, renderError := renderStructured(command, page); rendered || renderError != nil {
		return renderError
	}
	renderRegistryImages(command.OutOrStdout(), page, query)
	return nil
}

// registryImagesRouteError names a platform that does not serve the image
// listing yet, and leaves every other error as the platform worded it.
func registryImagesRouteError(routeError error, query client.RegistryImagesQuery) error {
	var unexpected *client.UnexpectedResponseError
	if errors.As(routeError, &unexpected) && unexpected.StatusCode == http.StatusNotFound {
		if unexpected.Detail == "" {
			return withExitCode(exitError, errors.New("this platform does not serve registry image listings yet: "+
				"its registry images route is not registered"))
		}
		return withExitCode(exitNotFound, fmt.Errorf("%s: no repository %q in the registry project %s "+
			"('ankra registry images' lists them)", unexpected.Detail, query.Repository, registryProjectLabel(query.Project)))
	}
	return routeError
}

func registryProjectLabel(project string) string {
	if project == "" {
		return client.RegistryDefaultProjectName
	}
	return project
}

func renderRegistryImages(out io.Writer, page *client.RegistryImagePage, query client.RegistryImagesQuery) {
	if len(page.Images) == 0 {
		_, _ = fmt.Fprintf(out, "%s holds no images.\n", page.Path)
		return
	}
	_, _ = fmt.Fprintf(out, "%s\n", page.Path)
	imageTable := table.NewWriter()
	imageTable.SetOutputMirror(out)
	imageTable.SetStyle(table.StyleRounded)
	imageTable.AppendHeader(table.Row{"Tags", "Digest", "Size", "Pushed", "Last pull", "Scan"})
	for _, image := range page.Images {
		tags := strings.Join(image.Tags, ", ")
		if tags == "" {
			tags = "(untagged)"
		}
		digest := image.Digest
		if len(digest) > registryDigestShownLength {
			digest = digest[:registryDigestShownLength]
		}
		pushedAt := image.PushedAt
		lastPull := "never"
		if image.PulledAt != nil {
			lastPull = registryShortTime(image.PulledAt)
		}
		imageTable.AppendRow(table.Row{tags, digest, formatBytesGiB(image.SizeBytes), registryShortTime(&pushedAt),
			lastPull, registryImageScanCell(image.Scan)})
	}
	imageTable.Render()
	if page.TotalCount != nil {
		_, _ = fmt.Fprintf(out, "Showing %d of %d images. Sizes are compressed: what a pull downloads.\n",
			len(page.Images), *page.TotalCount)
	} else {
		_, _ = fmt.Fprintln(out, "Sizes are compressed: what a pull downloads.")
	}
	if page.NextCursor != nil {
		projectFlag := ""
		if query.Project != "" {
			projectFlag = " --project " + query.Project
		}
		_, _ = fmt.Fprintf(out, "More images: ankra registry images --repository %s%s --cursor %s (or --all)\n",
			query.Repository, projectFlag, *page.NextCursor)
	}
}

// registryImageSeverityOrder lists the severities the scan cell names, most
// severe first.
var registryImageSeverityOrder = []string{"Critical", "High", "Medium", "Low", "Unknown"}

// registryImageScanCell summarises a scan in one cell: the highest severity
// and the count per severity once it succeeded, or where it stands.
func registryImageScanCell(scan *client.RegistryImageScan) string {
	if scan == nil {
		return "not scanned"
	}
	switch scan.Status {
	case client.RegistryImageScanSucceeded:
	case client.RegistryImageScanRunning:
		return "scanning"
	case client.RegistryImageScanFailed:
		return "scan failed"
	case client.RegistryImageScanNotStarted:
		return "not scanned"
	default:
		return scan.Status
	}
	if scan.Total == 0 {
		return "clean"
	}
	counts := make([]string, 0, len(scan.SeverityCounts))
	seen := map[string]bool{}
	for _, severity := range registryImageSeverityOrder {
		if count := scan.SeverityCounts[severity]; count > 0 {
			counts = append(counts, fmt.Sprintf("%d %s", count, strings.ToLower(severity)))
		}
		seen[severity] = true
	}
	var others []string
	for severity, count := range scan.SeverityCounts {
		if !seen[severity] && count > 0 {
			others = append(others, fmt.Sprintf("%d %s", count, strings.ToLower(severity)))
		}
	}
	sort.Strings(others)
	counts = append(counts, others...)
	cell := strings.Join(counts, ", ")
	if scan.Fixable > 0 {
		cell += fmt.Sprintf(" (%d fixable)", scan.Fixable)
	}
	return cell
}
