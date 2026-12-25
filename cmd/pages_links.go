package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"

	"ankra/internal/client"
	"ankra/internal/pages"

	"github.com/spf13/cobra"
)

var pagesLinksCmd = &cobra.Command{
	Use:   "links <site>",
	Short: "Show a site's broken links and the other hosts its pages load files from",
	Long: `Show what the pages and stylesheets of a site's live version link to and load:
the paths of the site that lead nowhere, and the other hosts a page loads
scripts, styles, fonts, images, media or frames from. A link a visitor follows
to another site is not listed, and neither is anything a script does while a
page runs.

Ankra reads a version in the background, usually within a few minutes of it
going live. Until then the command says that nothing is known about its links.
The check only informs: it holds no version and changes no site.

--deployment looks at another version, by its id from 'ankra pages
deployments'. A version no alias has served is not read.`,
	Example: `  ankra pages links handbook
  ankra pages links handbook --deployment <deployment-id>
  ankra pages links handbook -o json`,
	Args: cobra.ExactArgs(1),
	RunE: runPagesLinks,
}

// pagesLinks is the structured answer of 'ankra pages links'. LinkCheck is
// null while nothing is known about the version's links, which is not a
// version without broken ones.
type pagesLinks struct {
	SiteName     string                 `json:"site_name" yaml:"site_name"`
	DeploymentID string                 `json:"deployment_id" yaml:"deployment_id"`
	IsLive       bool                   `json:"is_live" yaml:"is_live"`
	LinkCheck    *client.PagesLinkCheck `json:"link_check" yaml:"link_check"`
}

func runPagesLinks(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	siteName := args[0]
	if validationError := pages.ValidateSiteName(siteName); validationError != nil {
		return withExitCode(exitUsage, validationError)
	}
	deploymentID, _ := cmd.Flags().GetString("deployment")
	if cmd.Flags().Changed("deployment") && strings.TrimSpace(deploymentID) == "" {
		return withExitCode(exitUsage, fmt.Errorf("--deployment takes a deployment id from 'ankra pages deployments %s'", siteName))
	}

	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	site, getError := apiClient.GetPagesSite(ctx, siteName)
	if getError != nil {
		return pagesError("show the links of site "+siteName, siteName, getError)
	}
	liveDeploymentID := ""
	for _, alias := range site.Aliases {
		if alias.Name == client.PagesDefaultAlias {
			liveDeploymentID = alias.DeploymentID
		}
	}
	if deploymentID == "" {
		deploymentID = liveDeploymentID
	}
	links := pagesLinks{SiteName: siteName, DeploymentID: deploymentID}
	if deploymentID != "" {
		list, listError := apiClient.ListPagesDeployments(ctx, siteName, pages.DeploymentListLimit)
		if listError != nil {
			return pagesError("show the links of site "+siteName, siteName, listError)
		}
		deployment := findPagesDeployment(list.Items, deploymentID)
		if deployment == nil {
			return withExitCode(exitNotFound, fmt.Errorf("deployment %s is not among the newest %d of site %s, so what is known about its links cannot be shown",
				pagesTerminalText(deploymentID), pages.DeploymentListLimit, siteName))
		}
		links.DeploymentID, links.LinkCheck = deployment.ID, deployment.LinkCheck
		links.IsLive = strings.EqualFold(deployment.ID, liveDeploymentID)
	}
	if written, renderError := renderStructured(cmd, links); written || renderError != nil {
		return renderError
	}
	renderPagesLinks(cmd.OutOrStdout(), links)
	return nil
}

func findPagesDeployment(deployments []client.PagesDeployment, deploymentID string) *client.PagesDeployment {
	for index := range deployments {
		if strings.EqualFold(deployments[index].ID, deploymentID) {
			return &deployments[index]
		}
	}
	return nil
}

func renderPagesLinks(out io.Writer, links pagesLinks) {
	_, _ = fmt.Fprintf(out, "Site:          %s\n", links.SiteName)
	if links.DeploymentID == "" {
		_, _ = fmt.Fprintln(out, "Version:       none is live yet")
		return
	}
	liveness := "not live"
	if links.IsLive {
		liveness = "live"
	}
	_, _ = fmt.Fprintf(out, "Version:       %s (%s)\n", links.DeploymentID, liveness)
	check := links.LinkCheck
	if check == nil {
		_, _ = fmt.Fprintln(out, "Links:         not known, Ankra has not read this version's pages")
		return
	}
	_, _ = fmt.Fprintf(out, "Read:          %d %s, %s\n", check.ReadFileCount,
		pluralise(check.ReadFileCount, "page or stylesheet", "pages and stylesheets"), check.CheckedAt)
	if check.UnreadFileCount > 0 {
		_, _ = fmt.Fprintf(out, "Not read:      %d, so there may be more than is listed here\n", check.UnreadFileCount)
	}
	_, _ = fmt.Fprintf(out, "Broken links:  %d\n", check.BrokenLinkCount)
	for _, link := range check.BrokenLinks {
		named := "in " + pagesTerminalText(link.Page)
		if link.PageCount > 1 {
			named += fmt.Sprintf(" and %d more", link.PageCount-1)
		}
		_, _ = fmt.Fprintf(out, "  %s  %s\n", pagesTerminalText(link.Path), named)
	}
	renderPagesLinksOmitted(out, check.BrokenLinkCount-len(check.BrokenLinks))
	_, _ = fmt.Fprintf(out, "Other hosts:   %d\n", check.OutsideHostCount)
	for _, host := range check.OutsideHosts {
		_, _ = fmt.Fprintf(out, "  %s  %s\n", pagesTerminalText(host.Host), pagesTerminalText(strings.Join(host.Loads, ", ")))
	}
	renderPagesLinksOmitted(out, check.OutsideHostCount-len(check.OutsideHosts))
}

// renderPagesLinksOmitted says how many more there are than the platform
// lists, so a list that was cut does not read as a whole one.
func renderPagesLinksOmitted(out io.Writer, count int) {
	if count > 0 {
		_, _ = fmt.Fprintf(out, "  and %d more\n", count)
	}
}

func init() {
	registerStructuredOutputFlags(pagesLinksCmd)
	pagesLinksCmd.Flags().String("deployment", "", "Deployment id to look at (default: the one that is live)")
	pagesCmd.AddCommand(pagesLinksCmd)
}
