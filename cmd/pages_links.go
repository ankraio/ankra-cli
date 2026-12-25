package cmd

import (
	"context"
	"errors"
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
	Long: `Show what the pages and stylesheets of a site's production version link to and
load: the paths of the site that lead nowhere, and the other hosts a page loads
scripts, styles, fonts, images, media, frames or other files from. A link a
visitor follows to another site is not listed, and neither is anything a script
does while a page runs.

Ankra reads a version in the background while an alias serves it, usually
within a few minutes. When nothing is known about a version's links the command
says so, and why. The check only informs: it holds no version and changes no
site.

--alias looks at the version another alias serves, and --deployment at a
version by its id from 'ankra pages deployments'.`,
	Example: `  ankra pages links handbook
  ankra pages links handbook --alias preview
  ankra pages links handbook --deployment <deployment-id> -o json`,
	Args: cobra.ExactArgs(1),
	RunE: runPagesLinks,
}

// pagesLinks is the structured answer of 'ankra pages links'. LinkCheck is
// null while nothing is known about the version's links, which is not a
// version without broken ones: a version is read only while it is ready and
// Aliases, the aliases that serve it now, names one.
type pagesLinks struct {
	SiteName     string                 `json:"site_name" yaml:"site_name"`
	DeploymentID string                 `json:"deployment_id" yaml:"deployment_id"`
	Status       string                 `json:"status" yaml:"status"`
	Aliases      []string               `json:"aliases" yaml:"aliases"`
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
	aliasName, _ := cmd.Flags().GetString("alias")
	switch isNamed, isAliasNamed := cmd.Flags().Changed("deployment"), cmd.Flags().Changed("alias"); {
	case isNamed && isAliasNamed:
		return withExitCode(exitUsage, errors.New("--deployment and --alias each name a version; use one of them"))
	case isNamed && strings.TrimSpace(deploymentID) == "":
		return withExitCode(exitUsage, fmt.Errorf("--deployment takes a deployment id from 'ankra pages deployments %s'", siteName))
	case isAliasNamed && strings.TrimSpace(aliasName) == "":
		return withExitCode(exitUsage, fmt.Errorf("--alias takes an alias from 'ankra pages get %s'", siteName))
	}

	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	site, getError := apiClient.GetPagesSite(ctx, siteName)
	if getError != nil {
		return pagesError("show the links of site "+siteName, siteName, getError)
	}
	if deploymentID == "" {
		for _, alias := range site.Aliases {
			if alias.Name == aliasName {
				deploymentID = alias.DeploymentID
			}
		}
		if deploymentID == "" && cmd.Flags().Changed("alias") {
			return withExitCode(exitNotFound, fmt.Errorf("site %s has no alias %s; 'ankra pages get %s' lists the ones it has",
				siteName, pagesTerminalText(aliasName), siteName))
		}
	}
	links := pagesLinks{SiteName: siteName, Aliases: []string{}}
	if deploymentID != "" {
		deployment, findError := apiClient.FindPagesDeployment(ctx, siteName, deploymentID)
		if findError != nil {
			return pagesError("show the links of site "+siteName, siteName, findError)
		}
		if deployment == nil {
			return withExitCode(exitNotFound, fmt.Errorf("site %s has no deployment %s; an erased one is no longer listed",
				siteName, pagesTerminalText(deploymentID)))
		}
		links.DeploymentID, links.Status, links.LinkCheck = deployment.ID, deployment.Status, deployment.LinkCheck
		for _, alias := range site.Aliases {
			if strings.EqualFold(alias.DeploymentID, deployment.ID) {
				links.Aliases = append(links.Aliases, alias.Name)
			}
		}
	}
	if written, renderError := renderStructured(cmd, links); written || renderError != nil {
		return renderError
	}
	renderPagesLinks(cmd.OutOrStdout(), links, site.Aliases)
	return nil
}

// pagesLinksUnknown says why nothing is known about a version's links.
func pagesLinksUnknown(links pagesLinks) string {
	switch {
	case links.Status != client.PagesDeploymentReady:
		return fmt.Sprintf("not known: the version is %s, and only one an alias serves is read", pagesTerminalText(links.Status))
	case len(links.Aliases) == 0:
		return "not known: a version is read only while an alias serves it, and none serves this one"
	default:
		return "not known yet: Ankra reads a version in the background, usually within a few minutes of an alias serving it"
	}
}

func renderPagesLinks(out io.Writer, links pagesLinks, aliases []client.PagesAlias) {
	_, _ = fmt.Fprintf(out, "Site:          %s\n", links.SiteName)
	if links.DeploymentID == "" {
		_, _ = fmt.Fprintf(out, "Version:       the alias %s serves none yet\n", client.PagesDefaultAlias)
		if len(aliases) > 0 {
			_, _ = fmt.Fprintf(out, "               --alias looks at another one, such as %s\n", pagesTerminalText(aliases[0].Name))
		}
		return
	}
	_, _ = fmt.Fprintf(out, "Version:       %s\n", links.DeploymentID)
	servedBy := "no alias"
	if len(links.Aliases) > 0 {
		servedBy = pagesTerminalText(strings.Join(links.Aliases, ", "))
	}
	_, _ = fmt.Fprintf(out, "Served by:     %s\n", servedBy)
	check := links.LinkCheck
	if check == nil {
		_, _ = fmt.Fprintf(out, "Links:         %s\n", pagesLinksUnknown(links))
		return
	}
	_, _ = fmt.Fprintf(out, "Read:          %d %s, %s\n", check.ReadFileCount,
		pluralise(check.ReadFileCount, "page or stylesheet", "pages and stylesheets"), check.CheckedAt)
	if check.ReadFileCount == 0 && check.UnreadFileCount > 0 && check.BrokenLinkCount == 0 && check.OutsideHostCount == 0 {
		_, _ = fmt.Fprintf(out, "Links:         not known: none of its %d could be read whole\n", check.UnreadFileCount)
		return
	}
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
	pagesLinksCmd.Flags().String("alias", client.PagesDefaultAlias, "Alias whose version to look at")
	pagesLinksCmd.Flags().String("deployment", "", "Deployment id to look at, instead of an alias's version")
	pagesCmd.AddCommand(pagesLinksCmd)
}
