package cmd

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

var stackProfilesCmd = &cobra.Command{
	Use:     "stack-profiles",
	Aliases: []string{"stack-profile", "stackprofiles", "stackprofile"},
	Short:   "Manage reusable stack profiles",
	Long: "Manage organisation-level stack profiles: create them from deployed " +
		"stacks, list and describe them, apply them to clusters, version and " +
		"share them, and export or import them as infrastructure-as-code.",
}

// maxProfileLookupPageSize is the largest page_size the profiles endpoint
// accepts. Asking for more is rejected outright ("Input should be less than
// or equal to 100"), which - because the lookup falls back to the raw
// reference when listing fails - turned every name resolution back into the
// uuid_parsing error it exists to prevent. The `search` filter runs
// server-side on the name, so one page is more than enough to find an exact
// match.
const maxProfileLookupPageSize = 100

// stackProfileIDPattern matches the canonical UUID form the API expects for a
// profile id. Anything else is treated as a profile name to resolve.
var stackProfileIDPattern = regexp.MustCompile(
	`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// resolveStackProfileID accepts either a profile id or a profile name.
//
// `stack-profiles list` prints a NAME column, so a name is the obvious thing
// to pass to the next command; before this the API answered with a raw
// pydantic uuid_parsing dump, which tells the user nothing about what to do
// instead (ankra-ql3t).
func resolveStackProfileID(profiles APIClient, reference string) (string, error) {
	if stackProfileIDPattern.MatchString(reference) {
		return reference, nil
	}
	listing, listError := profiles.ListStackProfiles(1, maxProfileLookupPageSize, reference, "")
	if listError != nil {
		// The lookup is a convenience, not the operation. If listing is
		// unavailable, hand the reference to the API unchanged and let the
		// real call decide - failing here would turn a working id into an
		// error just because the search endpoint was unhappy.
		return reference, nil
	}
	matched := []client.StackProfileSummary{}
	for _, profile := range listing.Result {
		if profile.Name == reference {
			matched = append(matched, profile)
		}
	}
	switch len(matched) {
	case 1:
		return matched[0].ID, nil
	case 0:
		return "", fmt.Errorf(
			"no stack profile named %q - run 'ankra stack-profiles list' to see the available profiles", reference)
	default:
		identifiers := make([]string, 0, len(matched))
		for _, profile := range matched {
			identifiers = append(identifiers, profile.ID)
		}
		return "", fmt.Errorf("%d stack profiles are named %q - pass the id instead (%s)",
			len(matched), reference, strings.Join(identifiers, ", "))
	}
}

// parseProfileVersionFlag accepts both the bare integer and the v-prefixed
// form every Ankra surface prints ("Latest version: v1", and a LATEST column
// reading v1), so a version copied straight out of `list` or `get` works.
// An empty value means "use the profile's current version".
func parseProfileVersionFlag(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	// "0" kept its old meaning from when this was an int flag: unset, i.e.
	// fall back to the profile's current version.
	if trimmed == "" || trimmed == "0" {
		return 0, nil
	}
	trimmed = strings.TrimPrefix(strings.TrimPrefix(trimmed, "v"), "V")
	version, parseError := strconv.Atoi(trimmed)
	if parseError != nil {
		return 0, fmt.Errorf("invalid --version %q: use a version number such as 1 or v1", raw)
	}
	if version <= 0 {
		return 0, fmt.Errorf("invalid --version %q: profile versions start at 1", raw)
	}
	return version, nil
}

var stackProfilesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List stack profiles in the active organisation",
	RunE: func(cmd *cobra.Command, args []string) error {
		page, _ := cmd.Flags().GetInt("page")
		pageSize, _ := cmd.Flags().GetInt("page-size")
		search, _ := cmd.Flags().GetString("search")
		category, _ := cmd.Flags().GetString("category")

		response, err := apiClient.ListStackProfiles(page, pageSize, search, category)
		if err != nil {
			return fmt.Errorf("listing stack profiles: %w", err)
		}
		if rendered, err := renderStructured(cmd, response); rendered || err != nil {
			return err
		}
		if len(response.Result) == 0 {
			fmt.Println("No stack profiles found.")
			return nil
		}

		writer := table.NewWriter()
		writer.SetOutputMirror(os.Stdout)
		writer.SetStyle(table.StyleRounded)
		writer.AppendHeader(table.Row{"Name", "Category", "Latest", "ID"})
		for _, profile := range response.Result {
			writer.AppendRow(table.Row{
				profile.Name,
				profile.Category,
				fmt.Sprintf("v%d", profile.LatestVersion),
				profile.ID,
			})
		}
		writer.Render()
		fmt.Print(stackProfileListingFooter(len(response.Result), response.TotalCount, page, pageSize))
		return nil
	},
}

// stackProfileListingFooter is the "showing this page, not the catalogue"
// line under the table. Without it a default `list` prints 25 rows of a
// 35-profile catalogue with nothing saying the other 10 exist, and both the
// user and anything reading the table take page 1 for the whole set
// (PLA-824). Empty when the page already covers every profile; table mode
// only, because renderStructured returns before this and -o json/yaml stdout
// must stay parseable.
func stackProfileListingFooter(shown int, totalCount int, page int, pageSize int) string {
	// total_count absent from the response unmarshals to 0, which is "unknown",
	// not "empty" - and treating it as a total would suppress the footer on
	// exactly the page that needs it. A full page with no reported total is
	// indistinguishable from a truncated one, so say the size is unknown rather
	// than let the page pass for the catalogue again. A short page is the whole
	// remainder either way, so it stays quiet.
	if totalCount <= 0 {
		if pageSize > 0 && shown >= pageSize {
			return fmt.Sprintf("Showing %d stack profiles (page %d; catalogue size unknown); use --page/--page-size to check for more.\n",
				shown, page)
		}
		return ""
	}
	if totalCount <= shown {
		return ""
	}
	pageSuffix := ""
	if pageSize > 0 {
		totalPages := (totalCount + pageSize - 1) / pageSize
		pageSuffix = fmt.Sprintf(" (page %d of %d)", page, totalPages)
	}
	return fmt.Sprintf("Showing %d of %d stack profiles%s; use --page/--page-size to see the rest.\n",
		shown, totalCount, pageSuffix)
}

var stackProfilesExportIacCmd = &cobra.Command{
	Use:   "export-iac [profile-id|profile-name]",
	Short: "Export a profile version as ClusterInfrastructureAsCode YAML",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		profileID, resolveError := resolveStackProfileID(apiClient, args[0])
		if resolveError != nil {
			return resolveError
		}
		versionRaw, _ := cmd.Flags().GetString("version")
		version, versionError := parseProfileVersionFlag(versionRaw)
		if versionError != nil {
			return versionError
		}
		outputPath, _ := cmd.Flags().GetString("output")

		if version <= 0 {
			detail, detailErr := apiClient.GetStackProfile(profileID)
			if detailErr != nil {
				return fmt.Errorf("loading profile: %w", detailErr)
			}
			version = detail.Profile.CurrentVersion
			if version <= 0 && detail.LatestVersionDetail != nil {
				version = detail.LatestVersionDetail.Version
			}
			if version <= 0 {
				return fmt.Errorf("profile %s has no published versions to export", profileID)
			}
		}

		export, err := apiClient.ExportStackProfileIac(profileID, version)
		if err != nil {
			return fmt.Errorf("exporting profile: %w", err)
		}

		decoded, err := base64.StdEncoding.DecodeString(export.ContentBase64)
		if err != nil {
			return fmt.Errorf("decoding export: %w", err)
		}

		if outputPath == "" {
			fmt.Print(string(decoded))
			return nil
		}
		if writeError := os.WriteFile(outputPath, decoded, 0o600); writeError != nil {
			return fmt.Errorf("writing %s: %w", outputPath, writeError)
		}
		fmt.Printf("Exported profile v%d to %s\n", export.Version, outputPath)
		return nil
	},
}

var stackProfilesImportCmd = &cobra.Command{
	Use:   "import [file]",
	Short: "Import a profile from a ClusterInfrastructureAsCode YAML file",
	Long: "Import a ClusterInfrastructureAsCode YAML file as a stack profile, publishing its " +
		"first version immediately.\n\nWith --as-draft the document opens as a builder draft " +
		"instead, so a file-authored candidate can be reviewed before anything is published: " +
		"when your organisation already has a profile with the document's name (or the --name " +
		"override) the draft attaches to it as the next-version candidate, and otherwise it " +
		"opens as a new-profile draft. Review it with 'ankra stack-profiles drafts validate' " +
		"and ship it with 'ankra stack-profiles drafts publish'.",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		filePath := args[0]
		name, _ := cmd.Flags().GetString("name")
		category, _ := cmd.Flags().GetString("category")
		asDraft, _ := cmd.Flags().GetBool("as-draft")

		content, err := os.ReadFile(filePath)
		if err != nil {
			return fmt.Errorf("reading file: %w", err)
		}
		if multipleStacksError := refuseMultipleStackImport(content); multipleStacksError != nil {
			return multipleStacksError
		}

		var profileName *string
		if name != "" {
			profileName = &name
		}

		if asDraft {
			draftRequest := client.ImportStackProfileDraftRequest{
				Name:          profileName,
				ContentBase64: base64.StdEncoding.EncodeToString(content),
			}
			// Only a category the caller explicitly set rides the draft: a
			// draft attaching to an existing profile applies non-null
			// metadata at publish, so sending the flag default would
			// overwrite the profile's own category.
			if cmd.Flags().Changed("category") {
				draftRequest.Category = &category
			}
			result, importError := apiClient.ImportStackProfileAsDraft(draftRequest)
			if importError != nil {
				return fmt.Errorf("importing profile as draft: %w", importError)
			}
			for _, warning := range result.Warnings {
				fmt.Printf("Warning: %s\n", warning)
			}
			if result.Draft.ProfileID != nil && result.Draft.BaseVersion != nil {
				fmt.Printf("Opened draft %s on existing profile %q (id=%s, base version v%d). Nothing is published yet.\n",
					result.Draft.ID, result.Draft.Name, *result.Draft.ProfileID, *result.Draft.BaseVersion)
			} else {
				fmt.Printf("Opened new-profile draft %s for %q. Nothing is published yet.\n",
					result.Draft.ID, result.Draft.Name)
			}
			fmt.Printf("Review and publish:\n  ankra stack-profiles drafts validate %s\n  ankra stack-profiles drafts publish %s\n",
				result.Draft.ID, result.Draft.ID)
			return nil
		}

		importRequest := client.ImportStackProfileRequest{
			Name:          profileName,
			Category:      category,
			ContentBase64: base64.StdEncoding.EncodeToString(content),
		}

		result, err := apiClient.ImportStackProfile(importRequest)
		if err != nil {
			return fmt.Errorf("importing profile: %w", err)
		}
		fmt.Printf("Imported profile %q (id=%s, latest v%d)\n",
			result.Profile.Name, result.Profile.ID, result.Profile.LatestVersion)
		return nil
	},
}

var stackProfilesGetCmd = &cobra.Command{
	Use:   "get [profile-id|profile-name]",
	Short: "Show a stack profile's versions and parameters",
	Long:  "Describe a stack profile: its metadata, published versions, and the parameters you can bind when applying it.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		profileID, resolveError := resolveStackProfileID(apiClient, args[0])
		if resolveError != nil {
			return resolveError
		}
		versionRaw, _ := cmd.Flags().GetString("version")
		versionFlag, versionError := parseProfileVersionFlag(versionRaw)
		if versionError != nil {
			return versionError
		}

		detail, err := apiClient.GetStackProfile(profileID)
		if err != nil {
			return fmt.Errorf("getting stack profile: %w", err)
		}

		if rendered, err := renderStructured(cmd, detail); rendered || err != nil {
			return err
		}

		parameters, shownVersion, err := selectProfileParameters(detail, versionFlag, profileID)
		if err != nil {
			return err
		}

		fmt.Println("Stack Profile:")
		fmt.Printf("  Name:            %s\n", detail.Profile.Name)
		fmt.Printf("  ID:              %s\n", detail.Profile.ID)
		fmt.Printf("  Category:        %s\n", detail.Profile.Category)
		if detail.Profile.Description != nil && *detail.Profile.Description != "" {
			fmt.Printf("  Description:     %s\n", *detail.Profile.Description)
		}
		fmt.Printf("  Visibility:      %s\n", detail.Profile.Visibility)
		fmt.Printf("  Latest version:  v%d\n", detail.Profile.LatestVersion)
		fmt.Printf("  Current version: v%d\n", detail.Profile.CurrentVersion)

		if len(detail.Versions) > 0 {
			fmt.Println("\nVersions:")
			versionsTable := table.NewWriter()
			versionsTable.SetOutputMirror(os.Stdout)
			versionsTable.SetStyle(table.StyleRounded)
			versionsTable.AppendHeader(table.Row{"Version", "Channel", "Status", "Created", "Changelog"})
			for _, profileVersion := range detail.Versions {
				changelog := "-"
				if profileVersion.Changelog != nil && *profileVersion.Changelog != "" {
					changelog = *profileVersion.Changelog
				}
				versionsTable.AppendRow(table.Row{
					fmt.Sprintf("v%d", profileVersion.Version),
					profileVersion.Channel,
					stackProfileVersionStatusCell(profileVersion.Deprecation),
					profileVersion.CreatedAt,
					changelog,
				})
			}
			versionsTable.Render()
		}

		fmt.Printf("\nParameters (v%d):\n", shownVersion)
		if len(parameters) == 0 {
			fmt.Println("  (none)")
			return nil
		}
		parametersTable := table.NewWriter()
		parametersTable.SetOutputMirror(os.Stdout)
		parametersTable.SetStyle(table.StyleRounded)
		parametersTable.AppendHeader(table.Row{"Name", "Type", "Required", "Default", "Description"})
		for _, parameter := range parameters {
			required := "no"
			if parameter.Required {
				required = "yes"
			}
			defaultValue := "-"
			if parameter.Type != "secret" && parameter.Default != nil && *parameter.Default != "" {
				defaultValue = *parameter.Default
			}
			description := ""
			if parameter.Description != nil {
				description = *parameter.Description
			}
			parametersTable.AppendRow(table.Row{parameter.Name, parameter.Type, required, defaultValue, description})
		}
		parametersTable.Render()
		printParameterChoices(parameters)
		return nil
	},
}

// printParameterChoices lists, for every parameter that offers choices, what
// each choice sets on the other parameters - so a reader of `get` can tell
// that `--set model_size=32b` also moves the model id and the context
// length before they bind anything.
func printParameterChoices(parameters []client.StackProfileParameter) {
	for _, parameter := range parameters {
		if len(parameter.Options) == 0 {
			continue
		}
		fmt.Printf("\nChoices for %s (--set %s=<value>):\n", parameter.Name, parameter.Name)
		for _, option := range parameter.Options {
			label := option.Value
			if option.Title != nil && *option.Title != "" && *option.Title != option.Value {
				label = fmt.Sprintf("%s  %s", option.Value, *option.Title)
			}
			fmt.Printf("  %s\n", label)
			if option.Description != nil && *option.Description != "" {
				fmt.Printf("    %s\n", *option.Description)
			}
			targets := make([]string, 0, len(option.Sets))
			for target := range option.Sets {
				targets = append(targets, target)
			}
			sort.Strings(targets)
			for _, target := range targets {
				fmt.Printf("    sets %s=%s\n", target, option.Sets[target])
			}
		}
	}
}

var stackProfilesApplyCmd = &cobra.Command{
	Use:   "apply [profile-id|profile-name]",
	Short: "Apply a stack profile to a cluster as a draft (optionally deploy)",
	Long: `Apply (instantiate) a stack profile onto a cluster.

By default this creates a reviewable stack DRAFT on the target cluster - nothing is
deployed until you review it in the Ankra dashboard or pass --deploy.

Repeat --cluster to apply the same version and bindings to several clusters in
one command; a summary table reports each cluster at the end.

Bind profile parameters with --set name=value. For secret parameters prefer
--set-file name=path or --set-env name=ENV_VAR so the value never appears in your
shell history or process list, or --set-secret name=<secret> to bind an
organisation secret ('ankra secrets list', by name or id): the parameter then
carries the secret's ${SECRET_SLOT:<id>} sentinel and the value never leaves
Ankra, which substitutes it only when it seals the manifest for delivery. Use 'ankra stack-profiles get <profile-id>' to see
which parameters a profile expects.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		profileID, resolveError := resolveStackProfileID(apiClient, args[0])
		if resolveError != nil {
			return resolveError
		}
		clusterFlags, _ := cmd.Flags().GetStringArray("cluster")
		stackName, _ := cmd.Flags().GetString("stack-name")
		versionRaw, _ := cmd.Flags().GetString("version")
		versionFlag, versionError := parseProfileVersionFlag(versionRaw)
		if versionError != nil {
			return versionError
		}
		deploy, _ := cmd.Flags().GetBool("deploy")
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		setValues, _ := cmd.Flags().GetStringArray("set")
		setFiles, _ := cmd.Flags().GetStringArray("set-file")
		setEnvs, _ := cmd.Flags().GetStringArray("set-env")

		parameters, err := buildParameterBindings(setValues, setFiles, setEnvs)
		if err != nil {
			return err
		}
		setSecrets, _ := cmd.Flags().GetStringArray("set-secret")
		secretBindings, secretBindingsError := secretSlotParameterBindings(cmd.Context(), setSecrets)
		if secretBindingsError != nil {
			return secretBindingsError
		}
		parameters = append(parameters, secretBindings...)

		if dryRun {
			return previewApply(cmd, profileID, versionFlag, parameters)
		}

		request := client.InstantiateStackProfileRequest{
			ProfileID:    profileID,
			NewStackName: stackName,
			Parameters:   parameters,
			Deploy:       deploy,
		}
		if versionFlag > 0 {
			version := versionFlag
			request.Version = &version
		}

		format, err := structuredFormatFromFlags(cmd)
		if err != nil {
			return err
		}

		if len(clusterFlags) > 1 {
			return applyProfileToClusters(cmd, format, clusterFlags, request)
		}
		clusterFlag := ""
		if len(clusterFlags) == 1 {
			clusterFlag = clusterFlags[0]
		}
		clusterID, clusterLabel, err := resolveApplyTargetCluster(clusterFlag)
		if err != nil {
			return err
		}

		if format == outputDefault {
			fmt.Printf("Applying stack profile to cluster '%s'...\n", clusterLabel)
		}

		result, err := instantiateProfileOnCluster(clusterID, request)
		if err != nil {
			return err
		}

		if format != outputDefault {
			return encodeStructured(cmd.OutOrStdout(), format, result)
		}

		printApplyResult(os.Stdout, result)
		return nil
	},
}

// instantiateProfileTimeout bounds one instantiation or one preview of it.
const instantiateProfileTimeout = 180 * time.Second

func instantiateProfileOnCluster(clusterID string, request client.InstantiateStackProfileRequest) (*client.InstantiateStackProfileResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), instantiateProfileTimeout)
	defer cancel()
	result, err := apiClient.InstantiateStackProfile(ctx, clusterID, request)
	if err != nil {
		return nil, fmt.Errorf("applying stack profile: %w", err)
	}
	return result, nil
}

func printApplyResult(out io.Writer, result *client.InstantiateStackProfileResult) {
	_, _ = fmt.Fprintf(out, "\nStack profile applied successfully!\n")
	_, _ = fmt.Fprintf(out, "  Draft ID:    %s\n", result.DraftID)
	_, _ = fmt.Fprintf(out, "  Stack Name:  %s\n", result.StackName)
	_, _ = fmt.Fprintf(out, "  Version:     v%d\n", result.ProfileVersion)
	_, _ = fmt.Fprintf(out, "  Addons:      %d\n", result.AddonsCount)
	_, _ = fmt.Fprintf(out, "  Manifests:   %d\n", result.ManifestsCount)

	if len(result.Warnings) > 0 {
		_, _ = fmt.Fprintln(out, "\nWarnings:")
		for _, warning := range result.Warnings {
			_, _ = fmt.Fprintf(out, "  - %s\n", warning)
		}
	}

	if result.Deployed {
		_, _ = fmt.Fprintf(out, "\nThe stack has been deployed. %d job(s) scheduled.\n", result.JobCount)
		if result.OperationID != nil {
			_, _ = fmt.Fprintf(out, "  Operation ID: %s\n", *result.OperationID)
		}
	} else {
		_, _ = fmt.Fprintf(out, "\nThe stack was created as a draft. Review and deploy it in the Ankra dashboard, or re-run with --deploy.\n")
	}
}

// multiClusterApplyOutcome is one cluster's result when apply targets
// several clusters at once.
type multiClusterApplyOutcome struct {
	Cluster string                                `json:"cluster"`
	Status  string                                `json:"status"`
	Error   string                                `json:"error,omitempty"`
	Result  *client.InstantiateStackProfileResult `json:"result,omitempty"`
}

// applyProfileToClusters applies the same profile version and bindings to
// every cluster named, one after the other, and keeps going past a failure
// so one bad cluster does not stop the rest of the fleet. The exit status
// reports any failure.
func applyProfileToClusters(cmd *cobra.Command, format outputFormat, clusterFlags []string, request client.InstantiateStackProfileRequest) error {
	out := cmd.OutOrStdout()
	outcomes := make([]multiClusterApplyOutcome, 0, len(clusterFlags))
	failed := 0
	for _, clusterFlag := range clusterFlags {
		outcome := multiClusterApplyOutcome{Cluster: clusterFlag}
		clusterID, _, resolveError := resolveApplyTargetCluster(clusterFlag)
		if resolveError != nil {
			outcome.Status, outcome.Error = "failed", resolveError.Error()
		} else {
			if format == outputDefault {
				_, _ = fmt.Fprintf(out, "== %s\n", clusterFlag)
			}
			result, applyError := instantiateProfileOnCluster(clusterID, request)
			switch {
			case applyError != nil:
				outcome.Status, outcome.Error = "failed", applyError.Error()
			case result.Deployed:
				outcome.Status, outcome.Result = "deployed", result
			default:
				outcome.Status, outcome.Result = "draft", result
			}
			if format == outputDefault && result != nil {
				printApplyResult(out, result)
				_, _ = fmt.Fprintln(out)
			}
		}
		if outcome.Status == "failed" {
			failed++
			if format == outputDefault {
				_, _ = fmt.Fprintf(out, "== %s\n  failed: %s\n\n", clusterFlag, outcome.Error)
			}
		}
		outcomes = append(outcomes, outcome)
	}
	if format != outputDefault {
		if encodeError := encodeStructured(cmd.OutOrStdout(), format, outcomes); encodeError != nil {
			return encodeError
		}
		if failed > 0 {
			return fmt.Errorf("%d of %d clusters failed", failed, len(clusterFlags))
		}
		return nil
	}
	summary := table.NewWriter()
	summary.SetOutputMirror(out)
	summary.SetStyle(table.StyleRounded)
	summary.AppendHeader(table.Row{"CLUSTER", "STACK", "VERSION", "STATUS"})
	for _, outcome := range outcomes {
		stackName, version := "-", "-"
		if outcome.Result != nil {
			stackName = outcome.Result.StackName
			version = fmt.Sprintf("v%d", outcome.Result.ProfileVersion)
		}
		summary.AppendRow(table.Row{outcome.Cluster, stackName, version, outcome.Status})
	}
	summary.Render()
	if failed > 0 {
		return fmt.Errorf("%d of %d clusters failed", failed, len(clusterFlags))
	}
	return nil
}

// previewApply is `apply --dry-run`: it reads the profile version's inputs,
// resolves the bindings the way the platform will (a --set value, then what
// the selected choice sets, then the input's default) and prints the
// result. Nothing is created, so no cluster is needed.
func previewApply(cmd *cobra.Command, profileID string, versionFlag int, bindings []client.ParameterBinding) error {
	detail, err := apiClient.GetStackProfile(profileID)
	if err != nil {
		return fmt.Errorf("reading stack profile: %w", err)
	}
	parameters, shownVersion, err := selectProfileParameters(detail, versionFlag, profileID)
	if err != nil {
		return err
	}
	rows := previewResolvedBindings(parameters, bindings)

	format, err := structuredFormatFromFlags(cmd)
	if err != nil {
		return err
	}
	if format != outputDefault {
		return encodeStructured(cmd.OutOrStdout(), format, map[string]any{
			"profile_id": profileID,
			"version":    shownVersion,
			"bindings":   rows,
		})
	}

	fmt.Printf("Dry run: inputs '%s' v%d would deploy with (nothing created):\n", detail.Profile.Name, shownVersion)
	previewTable := table.NewWriter()
	previewTable.SetOutputMirror(os.Stdout)
	previewTable.SetStyle(table.StyleRounded)
	previewTable.AppendHeader(table.Row{"Input", "Value", "Source"})
	for _, row := range rows {
		name := row.Name
		if row.Required {
			name += " *"
		}
		value := row.Value
		switch {
		case row.Source == "unset":
			value = "-"
		case value == "":
			value = `""`
		}
		previewTable.AppendRow(table.Row{name, value, row.Source})
	}
	previewTable.Render()
	if missing := unsetRequiredInputs(rows); len(missing) > 0 {
		fmt.Printf("\n%d required %s still unset: %s\n", len(missing), pluralise(len(missing), "input", "inputs"), strings.Join(missing, ", "))
		return nil
	}
	fmt.Println("\nEvery required input is set. Re-run without --dry-run to create the draft.")
	return nil
}

func resolveApplyTargetCluster(clusterFlag string) (string, string, error) {
	if clusterFlag != "" {
		clusterID, err := resolveClusterID(clusterFlag)
		if err != nil {
			return "", "", fmt.Errorf("resolving cluster: %w", err)
		}
		return clusterID, clusterFlag, nil
	}
	selected, err := loadSelectedCluster()
	if err != nil {
		return "", "", errNoClusterSelected{}
	}
	return selected.ID, selected.Name, nil
}

func buildParameterBindings(setValues, setFiles, setEnvs []string) ([]client.ParameterBinding, error) {
	bindings := []client.ParameterBinding{}

	for _, entry := range setValues {
		name, value, err := splitParameterAssignment(entry, "--set")
		if err != nil {
			return nil, err
		}
		bindings = append(bindings, client.ParameterBinding{Name: name, Value: value, Explicit: true})
	}

	for _, entry := range setFiles {
		name, path, err := splitParameterAssignment(entry, "--set-file")
		if err != nil {
			return nil, err
		}
		contents, readError := os.ReadFile(path)
		if readError != nil {
			return nil, fmt.Errorf("--set-file %q: %w", name, readError)
		}
		bindings = append(bindings, client.ParameterBinding{Name: name, Value: string(contents), Explicit: true})
	}

	for _, entry := range setEnvs {
		name, rawEnvName, err := splitParameterAssignment(entry, "--set-env")
		if err != nil {
			return nil, err
		}
		environmentVariable := strings.TrimSpace(rawEnvName)
		value, present := os.LookupEnv(environmentVariable)
		if !present {
			return nil, fmt.Errorf("--set-env %q: environment variable %q is not set", name, environmentVariable)
		}
		bindings = append(bindings, client.ParameterBinding{Name: name, Value: value, Explicit: true})
	}

	return bindings, nil
}

func splitParameterAssignment(entry, flagName string) (string, string, error) {
	separatorIndex := strings.Index(entry, "=")
	if separatorIndex < 0 {
		return "", "", fmt.Errorf("invalid %s entry %q: expected name=value", flagName, entry)
	}
	name := strings.TrimSpace(entry[:separatorIndex])
	value := entry[separatorIndex+1:]
	if name == "" {
		return "", "", fmt.Errorf("invalid %s entry %q: empty parameter name", flagName, entry)
	}
	return name, value, nil
}

func selectProfileParameters(detail *client.StackProfileDetail, versionFlag int, profileID string) ([]client.StackProfileParameter, int, error) {
	if versionFlag <= 0 {
		if detail.CurrentVersionDetail != nil {
			return detail.CurrentVersionDetail.Parameters, detail.CurrentVersionDetail.Version, nil
		}
		if detail.LatestVersionDetail != nil {
			return detail.LatestVersionDetail.Parameters, detail.LatestVersionDetail.Version, nil
		}
		return nil, detail.Profile.CurrentVersion, nil
	}
	if detail.CurrentVersionDetail != nil && detail.CurrentVersionDetail.Version == versionFlag {
		return detail.CurrentVersionDetail.Parameters, versionFlag, nil
	}
	if detail.LatestVersionDetail != nil && detail.LatestVersionDetail.Version == versionFlag {
		return detail.LatestVersionDetail.Parameters, versionFlag, nil
	}
	export, err := apiClient.ExportStackProfileIac(profileID, versionFlag)
	if err != nil {
		return nil, 0, fmt.Errorf("loading version %d parameters: %w", versionFlag, err)
	}
	return export.Parameters, versionFlag, nil
}

func init() {
	stackProfilesListCmd.Flags().Int("page", 1, "Page number")
	stackProfilesListCmd.Flags().Int("page-size", 25, "Page size")
	stackProfilesListCmd.Flags().String("search", "", "Filter profiles by name")
	stackProfilesListCmd.Flags().String("category", "", "Filter profiles by category (e.g. 'monitoring')")
	registerStructuredOutputFlags(stackProfilesListCmd)

	stackProfilesExportIacCmd.Flags().String("version", "", "Profile version to export, as 1 or v1 (defaults to the profile's current version)")
	stackProfilesExportIacCmd.Flags().StringP("output", "o", "", "Write YAML to this file instead of stdout")

	stackProfilesImportCmd.Flags().String("name", "", "Profile name (defaults to metadata.name in the file)")
	stackProfilesImportCmd.Flags().String("category", "general", "Profile category")
	stackProfilesImportCmd.Flags().Bool("as-draft", false,
		"Open the document as a builder draft for review instead of publishing (attaches to your existing profile of the same name when one exists)")

	stackProfilesGetCmd.Flags().String("version", "", "Profile version to describe, as 1 or v1 (defaults to the current version)")
	registerStructuredOutputFlags(stackProfilesGetCmd)

	stackProfilesApplyCmd.Flags().StringArray("cluster", nil, "Target cluster name or ID (repeatable: apply the same profile to several clusters in one go; defaults to the selected cluster)")
	stackProfilesApplyCmd.Flags().String("version", "", "Profile version to apply, as 1 or v1 (defaults to the profile's current version)")
	stackProfilesApplyCmd.Flags().String("stack-name", "", "Name for the new stack (defaults to the profile's stack name)")
	stackProfilesApplyCmd.Flags().StringArray("set", nil, "Bind a parameter: name=value (repeatable; not for secrets)")
	stackProfilesApplyCmd.Flags().StringArray("set-file", nil, "Bind a parameter from a file: name=path (repeatable; secret-safe)")
	stackProfilesApplyCmd.Flags().StringArray("set-env", nil, "Bind a parameter from an environment variable: name=ENV_VAR (repeatable; secret-safe)")
	stackProfilesApplyCmd.Flags().StringArray("set-secret", nil, "Bind a secret parameter to an organisation secret: name=<secret name or id> (repeatable; the value never leaves Ankra)")
	stackProfilesApplyCmd.Flags().Bool("deploy", false, "Deploy the stack immediately instead of leaving a draft for review")
	stackProfilesApplyCmd.Flags().Bool("dry-run", false, "Show the value every input would deploy with (your --set, the selected choice, or the default) without creating anything")
	registerStructuredOutputFlags(stackProfilesApplyCmd)

	stackProfilesCmd.AddCommand(stackProfilesListCmd)
	stackProfilesCmd.AddCommand(stackProfilesExportIacCmd)
	stackProfilesCmd.AddCommand(stackProfilesImportCmd)
	stackProfilesCmd.AddCommand(stackProfilesGetCmd)
	stackProfilesCmd.AddCommand(stackProfilesApplyCmd)

	rootCmd.AddCommand(stackProfilesCmd)
}
