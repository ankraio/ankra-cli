package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
)

type remediationPlanImage struct {
	Image             string   `json:"image"`
	InstalledVersions []string `json:"installed_versions"`
	FixedVersions     []string `json:"fixed_versions"`
	Workloads         int      `json:"workloads"`
	Clusters          int      `json:"clusters"`
	Placements        []struct {
		ClusterName  string  `json:"cluster_name"`
		Namespace    *string `json:"namespace"`
		WorkloadKind *string `json:"workload_kind"`
		WorkloadName *string `json:"workload_name"`
	} `json:"placements"`
	PlacementsNotListed int    `json:"placements_not_listed"`
	Route               string `json:"route"`
	Addon               *struct {
		AddonSlug           string   `json:"addon_slug"`
		ReleaseNames        []string `json:"release_names"`
		TargetChartVersion  *string  `json:"target_chart_version"`
		TargetVerdict       string   `json:"target_verdict"`
		TargetVerdictReason string   `json:"target_verdict_reason"`
	} `json:"addon"`
	Platform []struct {
		ClusterName           string  `json:"cluster_name"`
		AddonName             string  `json:"addon_name"`
		InstalledChartVersion string  `json:"installed_chart_version"`
		TargetChartVersion    *string `json:"target_chart_version"`
	} `json:"platform"`
	Rebuild *struct {
		State                  string  `json:"state"`
		ApplicationName        *string `json:"application_name"`
		Repository             *string `json:"repository"`
		ExistingPullRequestURL *string `json:"existing_pull_request_url"`
		Reason                 string  `json:"reason"`
	} `json:"rebuild"`
	Declarations *remediationPlanDeclarations `json:"declarations"`
	Candidate    *struct {
		State  string `json:"state"`
		Answer *struct {
			Summary string `json:"summary"`
		} `json:"answer"`
		Detail string `json:"detail"`
	} `json:"candidate"`
}

type remediationPlanDeclarations struct {
	State string `json:"state"`
	Items []struct {
		ClusterName string `json:"cluster_name"`
		StackName   string `json:"stack_name"`
		MemberKind  string `json:"member_kind"`
		MemberName  string `json:"member_name"`
		GitOps      *struct {
			Repository string `json:"repository"`
			FilePath   string `json:"file_path"`
			Line       *int   `json:"line"`
		} `json:"gitops"`
	} `json:"items"`
	ItemsNotListed int    `json:"items_not_listed"`
	Detail         string `json:"detail"`
}

func newSecurityFindingRemediationPlanCommand() *cobra.Command {
	return newOperationCommand(operationCommand{
		use:   "remediation-plan <finding-id>",
		short: "Show what clears a finding, image by image",
		long: `Show what clears a vulnerability in container images, image by image: where the
image runs, and whether an add-on upgrade, a rebuild of your application or a
newer image clears it, with the stack or file that names the image today. A
read: nothing is opened or changed. It reads your repositories and registries,
so it can take half a minute.

A finding that is not in a container image has no plan and is refused.`,
		example: `  ankra security finding remediation-plan 0b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e
  ankra security finding remediation-plan 0b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e -o json`,
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			findingID, argumentError := requiredArgument(arguments, 0, "the finding id")
			if argumentError != nil {
				return nil, argumentError
			}
			document, readError := apiClient.GetSecurityFindingRemediationPlan(command.Context(), findingID)
			if readError != nil {
				return nil, fmt.Errorf("reading the remediation plan: %w", readError)
			}
			return document, nil
		},
		human: printRemediationPlan,
	})
}

func printRemediationPlan(out io.Writer, document json.RawMessage) error {
	var plan struct {
		CVEID       string `json:"cve_id"`
		PackageName string `json:"package_name"`
		Totals      struct {
			Images             int `json:"images"`
			Workloads          int `json:"workloads"`
			Clusters           int `json:"clusters"`
			ImagesNotListed    int `json:"images_not_listed"`
			OccurrencesNotRead int `json:"occurrences_not_read"`
		} `json:"totals"`
		Images []remediationPlanImage `json:"images"`
	}
	if decodeError := decodeDocument(document, &plan); decodeError != nil {
		return decodeError
	}
	_, _ = fmt.Fprintf(out, "%s in %s: %d images, %d workloads, %d clusters\n", plan.CVEID, plan.PackageName,
		plan.Totals.Images, plan.Totals.Workloads, plan.Totals.Clusters)
	if len(plan.Images) == 0 {
		if plan.Totals.ImagesNotListed > 0 || plan.Totals.OccurrencesNotRead > 0 {
			_, _ = fmt.Fprintln(out, "No image is listed, but this answer is incomplete, so it may still be live somewhere.")
		} else {
			_, _ = fmt.Fprintln(out, "It is not live in any image now.")
		}
	}
	for _, image := range plan.Images {
		printRemediationPlanImage(out, image)
	}
	if plan.Totals.ImagesNotListed > 0 {
		_, _ = fmt.Fprintf(out, "\n%d more images are not listed.\n", plan.Totals.ImagesNotListed)
	}
	if plan.Totals.OccurrencesNotRead > 0 {
		_, _ = fmt.Fprintf(out, "\n%d more places were not read, so the counts above are too low.\n", plan.Totals.OccurrencesNotRead)
	}
	return nil
}

func printRemediationPlanImage(out io.Writer, image remediationPlanImage) {
	_, _ = fmt.Fprintf(out, "\n%s\n  Installed %s, fixed in %s; %d workloads on %d clusters\n", image.Image,
		orDash(strings.Join(image.InstalledVersions, ", ")), orDash(strings.Join(image.FixedVersions, ", ")), image.Workloads, image.Clusters)
	_, _ = fmt.Fprintf(out, "  Fix: %s\n", remediationPlanRoute(image))
	if image.Candidate != nil {
		switch {
		case image.Candidate.State == "read" && image.Candidate.Answer != nil && image.Candidate.Answer.Summary != "":
			_, _ = fmt.Fprintf(out, "  Newer image: %s\n", image.Candidate.Answer.Summary)
		default:
			_, _ = fmt.Fprintf(out, "  Newer image: unknown. %s\n", image.Candidate.Detail)
		}
	}
	if image.Declarations != nil {
		printRemediationPlanDeclarations(out, *image.Declarations)
	}
	for _, placement := range image.Placements {
		_, _ = fmt.Fprintf(out, "  Runs on %s: %s/%s %s\n", placement.ClusterName, orDash(stringValue(placement.Namespace)),
			orDash(stringValue(placement.WorkloadKind)), orDash(stringValue(placement.WorkloadName)))
	}
	if image.PlacementsNotListed > 0 {
		_, _ = fmt.Fprintf(out, "  and in %d more places\n", image.PlacementsNotListed)
	}
}

// remediationPlanRoute says how an image is cleared.
func remediationPlanRoute(image remediationPlanImage) string {
	switch {
	case image.Route == "addon_upgrade" && image.Addon != nil:
		return remediationPlanAddonRoute(image)
	case image.Route == "platform":
		upgrades := make([]string, 0, len(image.Platform))
		for _, component := range image.Platform {
			target := stringValue(component.TargetChartVersion)
			if target == "" {
				target = "no known version"
			}
			upgrades = append(upgrades, fmt.Sprintf("%s on %s from %s to %s", component.AddonName, component.ClusterName,
				orDash(component.InstalledChartVersion), target))
		}
		return "upgrade what Ankra installed: " + orDash(strings.Join(upgrades, "; "))
	case image.Route == "application_rebuild" && image.Rebuild != nil:
		name := orDash(stringValue(image.Rebuild.ApplicationName))
		return remediationPlanRebuildRoute(name, image)
	case image.Route == "image_update":
		return "move to a newer image where it is declared"
	case image.Route == "image_owner_unknown":
		return "move to a newer image; what installed it is unknown"
	case image.Route == "no_fix":
		return "no fixed version is published yet"
	default:
		return orDash(strings.ReplaceAll(image.Route, "_", " "))
	}
}

// remediationPlanRebuildRoute says whether Ankra can rebuild the application.
// Only the platform's own "blocked" is a no; any state but that and "planned"
// is one this CLI cannot read, so it is unknown.
func remediationPlanRebuildRoute(name string, image remediationPlanImage) string {
	switch image.Rebuild.State {
	case "planned":
		if link := stringValue(image.Rebuild.ExistingPullRequestURL); link != "" {
			return fmt.Sprintf("rebuild application %s: merge %s", name, link)
		}
		return fmt.Sprintf("rebuild application %s from %s: 'ankra security finding rebuild' opens the pull request", name,
			orDash(stringValue(image.Rebuild.Repository)))
	case "blocked":
		return fmt.Sprintf("rebuild application %s, which Ankra cannot do: %s", name, image.Rebuild.Reason)
	default:
		return strings.TrimSpace(fmt.Sprintf("rebuild application %s; whether Ankra can do it is unknown. %s", name, image.Rebuild.Reason))
	}
}

func remediationPlanAddonRoute(image remediationPlanImage) string {
	name := image.Addon.AddonSlug
	if len(image.Addon.ReleaseNames) > 0 {
		name += " (" + strings.Join(image.Addon.ReleaseNames, ", ") + ")"
	}
	target := stringValue(image.Addon.TargetChartVersion)
	if target == "" {
		return fmt.Sprintf("upgrade add-on %s; no version that clears it is known. %s", name, image.Addon.TargetVerdictReason)
	}
	return fmt.Sprintf("upgrade add-on %s to %s (%s)", name, target, orDash(strings.ReplaceAll(image.Addon.TargetVerdict, "_", " ")))
}

func printRemediationPlanDeclarations(out io.Writer, declarations remediationPlanDeclarations) {
	switch declarations.State {
	case "unknown", "not_looked_up":
		_, _ = fmt.Fprintf(out, "  Declared in: unknown. %s\n", declarations.Detail)
	case "undeclared":
		_, _ = fmt.Fprintln(out, "  Declared in: no stack names it.")
	case "by_application":
		_, _ = fmt.Fprintln(out, "  Declared in: an application deploys it.")
	case "declared":
	default:
		_, _ = fmt.Fprintf(out, "  Declared in: unknown. The platform answered a state this CLI does not know (%s). %s\n",
			orDash(declarations.State), declarations.Detail)
	}
	for _, item := range declarations.Items {
		_, _ = fmt.Fprintf(out, "  Declared in: %s, stack %s, %s %s", item.ClusterName, item.StackName, item.MemberKind, item.MemberName)
		if item.GitOps != nil {
			_, _ = fmt.Fprintf(out, " (%s %s", item.GitOps.Repository, item.GitOps.FilePath)
			if item.GitOps.Line != nil {
				_, _ = fmt.Fprintf(out, ":%d", *item.GitOps.Line)
			}
			_, _ = fmt.Fprint(out, ")")
		}
		_, _ = fmt.Fprintln(out)
	}
	if declarations.ItemsNotListed > 0 {
		_, _ = fmt.Fprintf(out, "  and %d more declarations\n", declarations.ItemsNotListed)
	}
}

func init() {
	securityFindingCmd.AddCommand(newSecurityFindingRemediationPlanCommand())
}
