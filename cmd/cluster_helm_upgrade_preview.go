package cmd

// `ankra cluster helm upgrade-preview` (ankra-ekcw03.100): what an upgrade of
// a running Helm release would change, tried on the cluster as a dry run. It
// is what a person reads before the first upgrade Ankra makes of a release it
// took over, so an object that could not be tried is always named: it is not
// an object that stays as it is.

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

var clusterHelmUpgradePreviewCmd = &cobra.Command{
	Use:   "upgrade-preview <release_name> --namespace <namespace> --registry <registry>",
	Short: "Show what an upgrade of a Helm release would change, without changing anything",
	Long: `Try an upgrade of a running Helm release on the cluster as a dry run and show what
it would change: each object it would create, update or delete and the fields it
would set, which changes replace running pods, what someone changed on the cluster
that the upgrade would undo, the hooks it would run, and the objects the cluster
would refuse. Nothing is changed.

The release keeps the values it was installed with. The chart comes from the
connected Helm registry --registry names ('ankra helm registries list'); without
--version it is the version the release runs, which shows what upgrading it as it
is would already change. For a release you take over ('ankra cluster stacks
take-over'), that is what Ankra's first upgrade of it would change.

Values that may be secret are not shown: a number, true or false, a resource
quantity and an image are, and every other value reads "value not shown". An
object that could not be tried is listed under "Not known".

The cluster's agent fetches the chart and asks the Kubernetes API about every
object, so the answer can take a few minutes. It exits 8 when the cluster would
refuse the upgrade. Needs kubernetes.write on the cluster, because it asks for the
change it tries.`,
	Example: `  ankra cluster helm upgrade-preview cache --namespace shop --registry bitnami
  ankra cluster helm upgrade-preview cache --namespace shop --registry bitnami --version 20.2.0 -o json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		releaseName := strings.TrimSpace(args[0])
		namespace, _ := cmd.Flags().GetString("namespace")
		registryName, _ := cmd.Flags().GetString("registry")
		chartVersion, _ := cmd.Flags().GetString("version")
		if releaseName == "" || strings.TrimSpace(namespace) == "" || strings.TrimSpace(registryName) == "" {
			return withExitCode(exitUsage, errors.New(
				"name the release, its --namespace and the --registry its chart comes from ('ankra helm registries list')"))
		}
		cluster, clusterError := resolveActiveCluster(cmd)
		if clusterError != nil {
			return clusterError
		}
		registry, registryError := connectedHelmRegistry(strings.TrimSpace(registryName))
		if registryError != nil {
			return registryError
		}
		preview, previewError := apiClient.PreviewHelmReleaseUpgrade(cmd.Context(), cluster.ID, strings.TrimSpace(namespace), releaseName,
			client.HelmUpgradePreviewRequest{RegistryName: registry.Name, RegistryURL: registry.URL, ChartVersion: strings.TrimSpace(chartVersion)})
		if previewError != nil {
			return fmt.Errorf("previewing the upgrade of %s/%s on cluster %s, so what it would change is not known: %w",
				strings.TrimSpace(namespace), releaseName, cluster.Name, previewError)
		}
		rendered, renderError := renderStructured(cmd, preview)
		if renderError != nil {
			return renderError
		}
		if !rendered {
			printHelmUpgradePreview(cmd.OutOrStdout(), strings.TrimSpace(namespace)+"/"+releaseName, registry.Name, preview)
		}
		if refusedCount := len(preview.Objects.Refusals); refusedCount > 0 {
			return withExitCode(exitBlocked, fmt.Errorf("the cluster would refuse this upgrade: %s", pluralCount(refusedCount, "object")))
		}
		return nil
	},
}

// printHelmUpgradePreview writes the preview for a person. It says that
// nothing changes only when every object was tried and none does.
func printHelmUpgradePreview(output io.Writer, release string, registryName string, preview *client.HelmUpgradePreview) {
	objects := preview.Objects
	_, _ = fmt.Fprintf(output, "Helm release %s, revision %d, upgraded with chart %s %s from registry %s.\n", release, preview.Revision,
		preview.ChartName, preview.ChartVersion, registryName)
	_, _ = fmt.Fprintf(output, "Tried on the cluster as a dry run: %s. Nothing was changed.\n\n", pluralCount(objects.CheckedCount, "object"))

	switch {
	case len(objects.Changes) > 0:
		_, _ = fmt.Fprintf(output, "The upgrade changes %s:\n", pluralCount(len(objects.Changes), "object"))
		for _, change := range objects.Changes {
			printHelmUpgradeChange(output, change)
		}
	case len(objects.Refusals) == 0 && len(objects.Unchecked) == 0 && !objects.Truncated:
		_, _ = fmt.Fprintln(output, "The upgrade changes none of them.")
	default:
		_, _ = fmt.Fprintln(output, "No change was found among the objects that could be tried.")
	}
	if preview.ChangesApplyMethod {
		_, _ = fmt.Fprintln(output, "\nThe release was last applied client-side. This upgrade applies it server-side.")
	}
	if len(objects.Refusals) > 0 {
		_, _ = fmt.Fprintf(output, "\nThe cluster refuses %s, so the upgrade would fail:\n", pluralCount(len(objects.Refusals), "object"))
		for _, refusal := range objects.Refusals {
			_, _ = fmt.Fprintf(output, "  %s: %s\n", helmUpgradeObjectName(refusal.HelmUpgradeObject), helmUpgradeRefusal(refusal))
		}
	}
	if len(objects.Unchecked) > 0 {
		_, _ = fmt.Fprintf(output, "\nNot known: %s could not be tried, and may change:\n", pluralCount(len(objects.Unchecked), "object"))
		for _, unchecked := range objects.Unchecked {
			_, _ = fmt.Fprintf(output, "  %s: %s\n", helmUpgradeObjectName(unchecked.HelmUpgradeObject), helmUpgradeUncheckedReason(unchecked.Reason))
		}
	}
	if len(preview.Hooks) > 0 {
		_, _ = fmt.Fprintf(output, "\nThe upgrade runs %s:\n", pluralCount(len(preview.Hooks), "hook"))
		for _, hook := range preview.Hooks {
			_, _ = fmt.Fprintf(output, "  %s %s (%s)\n", hook.Kind, hook.Name, strings.Join(hook.Events, ", "))
		}
	}
	if objects.Truncated {
		_, _ = fmt.Fprintln(output, "\nThere is more than the platform lists, so this is not everything the upgrade does.")
	}
}

func printHelmUpgradeChange(output io.Writer, change client.HelmUpgradeObjectChange) {
	notes := []string{}
	if change.RestartsPods {
		notes = append(notes, "replaces its pods")
	}
	if change.Generated {
		notes = append(notes, "the chart gives it a new name on every upgrade")
	}
	suffix := ""
	if len(notes) > 0 {
		suffix = " (" + strings.Join(notes, "; ") + ")"
	}
	_, _ = fmt.Fprintf(output, "  %s %s%s\n", change.Action, helmUpgradeObjectName(change.HelmUpgradeObject), suffix)
	for _, field := range change.Fields {
		_, _ = fmt.Fprintf(output, "    %s\n", helmUpgradeField(field))
	}
	if missing := change.FieldCount - len(change.Fields); missing > 0 {
		_, _ = fmt.Fprintf(output, "    and %s more\n", pluralCount(missing, "field"))
	}
}

// helmUpgradeObjectName names one object. A custom resource carries its API
// group, as in "Cluster.postgresql.cnpg.io shop/db": two groups can define the
// same kind, and an upgrade that moves an object between them lists both.
func helmUpgradeObjectName(object client.HelmUpgradeObject) string {
	kind := object.Kind
	if group, _, hasGroup := strings.Cut(object.APIVersion, "/"); hasGroup && strings.Contains(group, ".") && !strings.HasSuffix(group, ".k8s.io") {
		kind += "." + group
	}
	if object.Namespace == "" {
		return kind + " " + object.Name
	}
	return kind + " " + object.Namespace + "/" + object.Name
}

// helmUpgradeField writes one field's change. A value the platform does not
// answer is said to be hidden, never shown as empty.
func helmUpgradeField(field client.HelmUpgradeFieldChange) string {
	var change string
	switch {
	case field.Action == "add":
		change = "added, " + helmUpgradeValue(field.To)
	case field.Action == "remove":
		change = "removed, " + helmUpgradeValue(field.From)
	case field.From == nil && field.To == nil:
		change = "changes, " + helmUpgradeValue(nil)
	default:
		change = helmUpgradeValue(field.From) + " -> " + helmUpgradeValue(field.To)
	}
	line := field.Path + ": " + change
	if field.Generated {
		line += " (the chart makes a new value on every upgrade)"
	}
	if len(field.Managers) > 0 {
		line += " (undoes what " + strings.Join(field.Managers, ", ") + " set on the cluster)"
	}
	return line
}

func helmUpgradeValue(value any) string {
	if value == nil {
		return "value not shown"
	}
	return fmt.Sprint(value)
}

func helmUpgradeRefusal(refusal client.HelmUpgradeObjectRefusal) string {
	reason := refusal.Reason
	if reason == "" {
		reason = "refused"
	}
	if refusal.StatusCode > 0 {
		reason += fmt.Sprintf(" (HTTP %d)", refusal.StatusCode)
	}
	if len(refusal.Fields) > 0 {
		reason += " at " + strings.Join(refusal.Fields, ", ")
	}
	return reason
}

// helmUpgradeUncheckedReason says why an object could not be tried. A reason
// this version does not know is printed as the platform spells it.
func helmUpgradeUncheckedReason(reason string) string {
	switch reason {
	case "not_allowed":
		return "you may not change it"
	case "webhook_without_dry_run":
		return "an admission webhook cannot be tried without a real change"
	case "unavailable":
		return "the cluster did not answer for it"
	case "no_name":
		return "the chart gives it no name of its own, so there is nothing to look up"
	case "ownership_unreadable":
		return "which of its fields the upgrade removes could not be worked out"
	default:
		return reason
	}
}

func init() {
	clusterHelmCmd.AddCommand(clusterHelmUpgradePreviewCmd)
	clusterHelmUpgradePreviewCmd.Flags().StringP("namespace", "n", "", "Namespace of the release (required)")
	clusterHelmUpgradePreviewCmd.Flags().String("registry", "", "Connected Helm registry the chart comes from (required)")
	clusterHelmUpgradePreviewCmd.Flags().String("version", "", "Chart version to try (default: the version the release runs)")
	registerStructuredOutputFlags(clusterHelmUpgradePreviewCmd)
}
