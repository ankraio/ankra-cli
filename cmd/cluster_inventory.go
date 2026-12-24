package cmd

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// clusterInventoryCmd reads the namespace inventory of Namespaces to a
// Stack. It was hidden from help and the command tree while the platform's
// namespace_to_stack flag was closed to customers, and is listed now that
// the flag is on for every organisation (the flag-on checklist of
// ankra-ekcw03). An organisation an administrator switched the flag off
// for still gets "not found" (exit 3).
var clusterInventoryCmd = withClusterArgument(clusterSelectionAllowed, &cobra.Command{
	Use:   "inventory [cluster]",
	Short: "Show every object in chosen namespaces and how it would become part of a Stack",
	Long: `Read every object in the namespaces you name and give each one exactly one
verdict on how it would become part of a Stack:

  managed           a Stack already manages it
  other_owner       another tool manages it (Flux, Argo CD, OLM, or one named
                    by its managed-by label)
  data              it holds data, which moves with a backup, not a manifest
  part_of_release   a Helm release installed it
  generated         another object made it, or the cluster keeps it itself
  secret            a Secret nothing else claims: it travels as a secret slot
                    or an encrypted path, and its values are never shown
  shared            a cluster-wide CustomResourceDefinition the namespaces need
  loose             nothing claims it: it becomes a manifest

The verdict counts come first, then the objects grouped by verdict, each with
the evidence for its verdict, then the namespaces' Helm releases.

Objects are read live from the cluster; Secrets are read from the platform's
synced copy, which holds key names only, never values. A type that could not be
read is listed under "Not read" with the reason, and none of its objects is
listed: its absence there does not mean the namespace has none. Nothing on the
cluster changes.

The inventory is part of Namespaces to a Stack. Where the platform does
not offer it to your organisation, it answers not found (exit 3).

Name 1 to 20 namespaces with --namespace, repeated or comma-separated. Left
out, the cluster is --cluster or the one 'ankra cluster select' saved. Needs
kubernetes.read on the cluster.`,
	Example: `  ankra cluster inventory prod --namespace shop
  ankra cluster inventory --namespace shop --namespace billing -o json`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		namespaces, _ := cmd.Flags().GetStringSlice("namespace")
		namespaces = nonEmptyNamespaces(namespaces)
		if len(namespaces) == 0 {
			return withExitCode(exitUsage, errors.New("name the namespaces to read with --namespace"))
		}
		if len(namespaces) > namespaceInventoryMaximumNamespaces {
			return withExitCode(exitUsage, fmt.Errorf("name at most %d namespaces in one read; you named %d",
				namespaceInventoryMaximumNamespaces, len(namespaces)))
		}
		pageSize, _ := cmd.Flags().GetInt("page-size")
		if pageSize < 0 || pageSize > namespaceInventoryMaximumPageSize {
			return withExitCode(exitUsage, fmt.Errorf(
				"--page-size must be between 1 and %d; leave it out (or 0) for the platform's default",
				namespaceInventoryMaximumPageSize))
		}
		typed, clusterID, resolveError := resolveOptionalClusterArg(cmd, args)
		if resolveError != nil {
			return resolveError
		}
		inventory, readError := readWholeNamespaceInventory(clusterID, namespaces, pageSize)
		if readError != nil {
			return fmt.Errorf("reading the namespace inventory of %s: %w", typed, readError)
		}
		if rendered, renderError := renderStructured(cmd, inventory); rendered || renderError != nil {
			return renderError
		}
		printNamespaceInventory(cmd.OutOrStdout(), typed, inventory)
		return nil
	},
})

// namespaceInventoryMaximumPages bounds how many pages one run follows: at
// the platform's largest page that is far beyond any namespace set it
// serves, so reaching it means the cursor is not advancing.
const namespaceInventoryMaximumPages = 200

// The platform's bounds for one read (namespaceinventory.MaximumNamespaces
// and MaximumLimit in cluster), checked here so a mistake is a usage error
// before anything is sent.
const (
	namespaceInventoryMaximumNamespaces = 20
	namespaceInventoryMaximumPageSize   = 5000
)

// nonEmptyNamespaces drops blank entries a trailing comma leaves, and
// repeats, which the platform drops too before it counts the namespaces.
func nonEmptyNamespaces(namespaces []string) []string {
	kept := make([]string, 0, len(namespaces))
	seen := make(map[string]bool, len(namespaces))
	for _, namespace := range namespaces {
		trimmed := strings.TrimSpace(namespace)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		kept = append(kept, trimmed)
	}
	return kept
}

// readWholeNamespaceInventory reads every page of the inventory and returns
// it as one answer with every object. The first page's summary, releases and
// notes already cover every object; a later page adds only objects, and the
// pages must add up to the total the platform counted, or the answer is
// refused rather than printed with counts its objects do not match. A page
// the platform cannot continue (its 409 or 503) is returned as is, and the
// whole read is run again by running the command again.
func readWholeNamespaceInventory(clusterID string, namespaces []string, pageSize int) (*client.NamespaceInventory, error) {
	options := client.NamespaceInventoryOptions{Namespaces: namespaces, Limit: pageSize}
	first, readError := apiClient.GetNamespaceInventory(clusterID, options)
	if readError != nil {
		return nil, readError
	}
	whole := *first
	whole.Objects = append([]client.NamespaceInventoryObject(nil), first.Objects...)
	page := first
	for pageCount := 1; page.Truncated; pageCount++ {
		if page.Continue == "" || pageCount >= namespaceInventoryMaximumPages {
			return nil, errors.New("the platform kept answering more objects without a way to read them; try again")
		}
		options.Continue = page.Continue
		next, pageError := apiClient.GetNamespaceInventory(clusterID, options)
		if pageError != nil {
			return nil, pageError
		}
		whole.Objects = append(whole.Objects, next.Objects...)
		page = next
	}
	if len(whole.Objects) != whole.TotalObjects {
		return nil, fmt.Errorf("the pages added up to %d objects, not the %d the platform counted; run the command again",
			len(whole.Objects), whole.TotalObjects)
	}
	whole.Truncated = false
	whole.Continue = ""
	return &whole, nil
}

// namespaceInventoryVerdicts are the verdicts in the platform's precedence
// order, each with the line its group is headed by.
var namespaceInventoryVerdicts = []struct {
	verdict string
	meaning string
}{
	{"managed", "a Stack already manages it"},
	{"other_owner", "another tool manages it"},
	{"data", "holds data: moves with a backup, not as a manifest"},
	{"part_of_release", "a Helm release installed it"},
	{"generated", "another object made it, or the cluster keeps it"},
	{"secret", "a Secret: travels as a secret slot or encrypted path, values never shown"},
	{"shared", "a cluster-wide definition the namespaces need"},
	{"loose", "nothing claims it: it becomes a manifest"},
}

// namespaceInventoryEvidenceWidth caps the evidence column so a long detail
// does not wrap a terminal line.
const namespaceInventoryEvidenceWidth = 96

// printNamespaceInventory writes the human-readable inventory: the verdict
// counts, the objects grouped by verdict, the releases, then what could not
// be read, so an unread type is never mistaken for an empty one.
func printNamespaceInventory(output io.Writer, clusterReference string, inventory *client.NamespaceInventory) {
	_, _ = fmt.Fprintf(output, "Cluster:     %s\n", clusterReference)
	_, _ = fmt.Fprintf(output, "Namespaces:  %s\n", strings.Join(inventory.Namespaces, ", "))
	_, _ = fmt.Fprintf(output, "Read at:     %s\n", inventory.ReadAt.UTC().Format("2006-01-02 15:04 UTC"))
	_, _ = fmt.Fprintf(output, "Objects:     %d\n\n", inventory.TotalObjects)

	writer := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(writer, "VERDICT\tOBJECTS\tMEANING")
	for _, entry := range namespaceInventoryVerdicts {
		_, _ = fmt.Fprintf(writer, "%s\t%d\t%s\n", entry.verdict, inventory.Summary[entry.verdict], entry.meaning)
	}
	_ = writer.Flush()

	objectsByVerdict := map[string][]client.NamespaceInventoryObject{}
	for _, object := range inventory.Objects {
		objectsByVerdict[object.Verdict] = append(objectsByVerdict[object.Verdict], object)
	}
	for _, entry := range namespaceInventoryVerdicts {
		printNamespaceInventoryGroup(output, entry.verdict, objectsByVerdict[entry.verdict])
		delete(objectsByVerdict, entry.verdict)
	}
	leftoverVerdicts := make([]string, 0, len(objectsByVerdict))
	for verdict := range objectsByVerdict {
		leftoverVerdicts = append(leftoverVerdicts, verdict)
	}
	sort.Strings(leftoverVerdicts)
	for _, verdict := range leftoverVerdicts {
		printNamespaceInventoryGroup(output, verdict, objectsByVerdict[verdict])
	}

	if len(inventory.Releases) > 0 {
		_, _ = fmt.Fprintf(output, "\nHelm releases (%d)\n", len(inventory.Releases))
		releaseWriter := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(releaseWriter, "NAMESPACE\tNAME\tSTATUS\tREVISION\tCHART\tAPP VERSION\tMANAGED BY")
		for _, release := range inventory.Releases {
			_, _ = fmt.Fprintf(releaseWriter, "%s\t%s\t%s\t%d\t%s\t%s\t%s\n", release.Namespace, release.Name,
				orDash(release.Status), release.Revision, orDash(release.Chart), orDash(release.AppVersion),
				namespaceInventoryReleaseManager(release))
		}
		_ = releaseWriter.Flush()
	}

	if len(inventory.ReadFromStoredCopy) > 0 {
		_, _ = fmt.Fprintln(output, "\nRead from the platform's synced copy:")
		for _, note := range inventory.ReadFromStoredCopy {
			listed := ""
			if note.ListedAt != nil {
				listed = " (last listed in full " + note.ListedAt.UTC().Format("2006-01-02 15:04 UTC") + ")"
			}
			_, _ = fmt.Fprintf(output, "  %s: %s%s\n", namespaceInventoryTypeName(note), note.Reason, listed)
		}
	}
	if len(inventory.NotRead) > 0 {
		_, _ = fmt.Fprintln(output, "\nNot read (none of these types' objects is listed above):")
		for _, note := range inventory.NotRead {
			where := "every namespace"
			if len(note.Namespaces) > 0 {
				where = strings.Join(note.Namespaces, ", ")
			}
			_, _ = fmt.Fprintf(output, "  %s in %s: %s\n", namespaceInventoryTypeName(note), where, note.Reason)
		}
	}
}

// printNamespaceInventoryGroup writes one verdict's objects, with the first
// piece of evidence for each and the release, owner or stack it names.
func printNamespaceInventoryGroup(output io.Writer, verdict string, objects []client.NamespaceInventoryObject) {
	if len(objects) == 0 {
		return
	}
	_, _ = fmt.Fprintf(output, "\n%s (%d)\n", verdict, len(objects))
	writer := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(writer, "KIND\tNAMESPACE\tNAME\tCARRIED\tWHY")
	for _, object := range objects {
		carried := "yes"
		if !object.Carried {
			carried = "no"
		}
		_, _ = fmt.Fprintf(writer, "%s\t%s\t%s\t%s\t%s\n", object.Kind, orDash(object.Namespace), object.Name, carried,
			truncateCell(namespaceInventoryWhy(object), namespaceInventoryEvidenceWidth))
	}
	_ = writer.Flush()
}

// namespaceInventoryWhy is the one line that explains an object's verdict:
// its first piece of evidence, then why it is not carried when it is not,
// then a Secret's key names.
func namespaceInventoryWhy(object client.NamespaceInventoryObject) string {
	parts := []string{}
	if len(object.Evidence) > 0 {
		parts = append(parts, object.Evidence[0].Detail)
	}
	if object.Reason != "" {
		parts = append(parts, object.Reason)
	}
	if len(object.SecretKeys) > 0 {
		parts = append(parts, "keys: "+strings.Join(object.SecretKeys, ", "))
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, "; ")
}

// namespaceInventoryReleaseManager names what manages a release: its stack,
// Ankra without a stack the platform could name, or nothing.
func namespaceInventoryReleaseManager(release client.NamespaceInventoryRelease) string {
	switch {
	case release.Stack != nil:
		return "stack " + release.Stack.Name
	case release.ManagedByAnkra:
		return "Ankra"
	default:
		return "-"
	}
}

// namespaceInventoryTypeName names a type note's kind with its apiVersion,
// when it has one.
func namespaceInventoryTypeName(note client.NamespaceInventoryTypeNote) string {
	if note.APIVersion == "" {
		return note.Kind
	}
	return note.Kind + " (" + note.APIVersion + ")"
}

func init() {
	clusterCmd.AddCommand(clusterInventoryCmd)
	clusterInventoryCmd.Flags().StringSliceP("namespace", "n", nil, "Namespace to read (repeat or comma-separate, 1 to 20)")
	clusterInventoryCmd.Flags().Int("page-size", 0, "Objects per request while reading every page (default: the platform's)")
	registerStructuredOutputFlags(clusterInventoryCmd)
}
