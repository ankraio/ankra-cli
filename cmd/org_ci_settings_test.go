package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// orgCISettingsMock captures the reads and writes, keeping the exact change
// map so the present-vs-absent contract can be asserted: the endpoint
// distinguishes "not in the body" from "null", and a set that quietly restated
// a neighbouring setting would clobber it.
type orgCISettingsMock struct {
	settings   client.OrganisationCISettings
	updateSeen []map[string]any
	clusters   []client.ClusterListItem

	// capacity is what the capacity read answers; nil with no
	// capacityError is a platform that predates the endpoint.
	capacity      *client.OrganisationCICapacity
	capacityError error

	// gpus is what the GPU read answers; nil with no gpusError is a platform
	// that predates the GPU figures.
	gpus      []client.OrganisationCIMemberGPUs
	gpusError error
}

func (m *orgCISettingsMock) GetOrganisationCIGPUs(
	ctx context.Context) ([]client.OrganisationCIMemberGPUs, error) {
	if m.gpusError != nil {
		return nil, m.gpusError
	}
	if m.gpus == nil {
		return nil, client.ErrCIGPUsUnavailable
	}
	return m.gpus, nil
}

func (m *orgCISettingsMock) GetOrganisationCICapacity(
	ctx context.Context) (*client.OrganisationCICapacity, error) {
	if m.capacityError != nil {
		return nil, m.capacityError
	}
	if m.capacity == nil {
		return nil, client.ErrCICapacityUnavailable
	}
	capacity := *m.capacity
	return &capacity, nil
}

func (m *orgCISettingsMock) GetOrganisationCISettings(
	ctx context.Context) (*client.OrganisationCISettings, error) {
	settings := m.settings
	return &settings, nil
}

func (m *orgCISettingsMock) UpdateOrganisationCISettings(ctx context.Context,
	changes map[string]any) (*client.OrganisationCISettings, error) {
	m.updateSeen = append(m.updateSeen, changes)
	settings := m.settings
	return &settings, nil
}

func (m *orgCISettingsMock) ListClusters(page int, pageSize int) (*client.ClusterListResponse, error) {
	response := &client.ClusterListResponse{Result: m.clusters}
	response.Pagination.TotalPages = 1
	return response, nil
}

func resetOrgCISettingsFlags(t *testing.T) {
	t.Helper()
	for _, command := range []*cobra.Command{orgCISettingsGetCmd, orgCISettingsSetCmd} {
		command.Flags().VisitAll(func(flag *pflag.Flag) {
			_ = flag.Value.Set(flag.DefValue)
			if sliceValue, isSlice := flag.Value.(pflag.SliceValue); isSlice {
				_ = sliceValue.Replace(nil)
			}
			flag.Changed = false
		})
	}
}

func runOrgCISettings(t *testing.T, mock *orgCISettingsMock, args ...string) (string, error) {
	t.Helper()
	setMockClient(t, mock)
	resetOrgCISettingsFlags(t)
	output := new(bytes.Buffer)
	rootCmd.SetOut(output)
	rootCmd.SetErr(output)
	rootCmd.SetArgs(args)
	executeError := rootCmd.Execute()
	return output.String(), executeError
}

func defaultCISettings() client.OrganisationCISettings {
	return client.OrganisationCISettings{
		BuildFallback:         client.CIBuildFallbackPlatformBuilders,
		MaxParallelRuns:       4,
		MaxParallelSteps:      8,
		ArtifactRetentionDays: 30,
		CacheRetentionDays:    14,
		ImageGate:             client.CIImageGateApplicationDependencies,
		IsDefault:             true,
	}
}

// The gap this command exists to close: the settings that decide whether a
// pipeline can start were unreadable from the CLI, so an operator whose runs
// all failed had no way to see what the build fallback was set to (PLA-825).
func TestRunOrgCISettingsGet_ShowsTheBuildFallbackAndPipelineCluster(t *testing.T) {
	clusterName := "launch-week-2026"
	clusterID := "4b1f0f8e-9c1a-4c2f-9e6f-2a1d8b3c4d5e"
	mock := &orgCISettingsMock{settings: client.OrganisationCISettings{
		ClusterID:             &clusterID,
		ClusterName:           &clusterName,
		BuildFallback:         client.CIBuildFallbackNone,
		MaxParallelRuns:       4,
		MaxParallelSteps:      8,
		ArtifactRetentionDays: 30,
		CacheRetentionDays:    14,
		ImageGate:             client.CIImageGateApplicationDependencies,
	}}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if !strings.Contains(output, "launch-week-2026") {
		t.Errorf("the pipeline cluster must be named, got %s", output)
	}
	if !strings.Contains(output, "Build fallback:          none") {
		t.Errorf("the build fallback must be shown verbatim, got %s", output)
	}
}

func TestRunOrgCISettingsGet_SaysWhenNoPipelineClusterIsChosen(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if !strings.Contains(output, "nowhere to run") {
		t.Errorf("an unset pipeline cluster must say what that costs, got %s", output)
	}
	if !strings.Contains(output, "Ankra's default") {
		t.Errorf("settings nobody has changed must say so, got %s", output)
	}
}

// A cluster id with no name is the deleted-cluster case. Printing the id alone
// would read as a healthy setting; the run that fails for it never says the
// target stopped existing.
func TestRunOrgCISettingsGet_CallsOutAPipelineClusterThatNoLongerExists(t *testing.T) {
	clusterID := "4b1f0f8e-9c1a-4c2f-9e6f-2a1d8b3c4d5e"
	settings := defaultCISettings()
	settings.ClusterID = &clusterID
	settings.IsDefault = false
	mock := &orgCISettingsMock{settings: settings}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if !strings.Contains(output, "deleted") {
		t.Errorf("a cluster id with no name must be called out, got %s", output)
	}
}

// The contradiction that cost PLA-825 its thread: opting into the fallback is
// necessary but not sufficient, and the step's own failure message names the
// setting rather than the capability that is actually missing. Reading
// platform_builders here must not read as "the fallback will run".
func TestRunOrgCISettingsGet_WarnsThatPlatformBuildersNeedsTheCapabilityToo(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if !strings.Contains(output, "platform-builders capability") {
		t.Errorf("the capability gate must be named, got %s", output)
	}
}

// PLA-868: the note quotes the sentence a dark-grant build step concludes
// with, so a reader can match it against the step in front of them. The
// platform stopped emitting "build fallback is 'none'" for a missing grant -
// that sentence is now reserved for an organisation whose setting really is
// none - and a note quoting it sent people looking for text no step carries.
func TestRunOrgCISettingsGet_QuotesTheSentenceTheStepActuallyFailsWith(t *testing.T) {
	isDenied := false
	for name, grant := range map[string]*bool{"unreported": nil, "denied": &isDenied} {
		t.Run(name, func(t *testing.T) {
			settings := defaultCISettings()
			settings.PlatformBuildsEnabled = grant
			mock := &orgCISettingsMock{settings: settings}
			output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
			if executeError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
			}
			// The note wraps, so the quote is matched with its line breaks
			// collapsed rather than pinning where the wrap happens to fall.
			unwrapped := strings.Join(strings.Fields(output), " ")
			if !strings.Contains(unwrapped,
				`"Ankra's platform-operated build fallback is not enabled for this organisation yet"`) {
				t.Errorf("the note must quote the sentence the platform emits today, got %s", output)
			}
			if strings.Contains(unwrapped, `build fallback is 'none'`) {
				t.Errorf("the retired sentence must not be quoted for a missing grant, got %s", output)
			}
		})
	}
}

// On a platform that predates platform_builds_enabled the grant is unknown,
// not denied: the caveat stays, it names the read that does reveal the grant,
// and nothing prints a line claiming an answer the platform never gave.
func TestRunOrgCISettingsGet_KeepsTheCaveatWhenThePlatformDoesNotReportTheGrant(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if !strings.Contains(output, "ankra application build list") {
		t.Errorf("the caveat must name the read that reveals the grant, got %s", output)
	}
	if strings.Contains(output, "Platform builds enabled:") {
		t.Errorf("an unreported grant must not be printed as an answer, got %s", output)
	}
}

// PLA-850: a platform that reports the grant replaces the caveat with the
// answer, so an administrator reading platform_builders knows the lane is on.
func TestRunOrgCISettingsGet_ShowsAGrantedPlatformBuildsCapabilityInsteadOfTheCaveat(t *testing.T) {
	settings := defaultCISettings()
	isGranted := true
	settings.PlatformBuildsEnabled = &isGranted
	mock := &orgCISettingsMock{settings: settings}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if !strings.Contains(output, "Platform builds enabled: yes") {
		t.Errorf("the grant must be shown, got %s", output)
	}
	if strings.Contains(output, "Note:") {
		t.Errorf("nothing is left to warn about once the grant is reported, got %s", output)
	}
}

func TestRunOrgCISettingsGet_SaysWhoseGrantIsMissingWhenPlatformBuildsIsOff(t *testing.T) {
	settings := defaultCISettings()
	isGranted := false
	settings.PlatformBuildsEnabled = &isGranted
	mock := &orgCISettingsMock{settings: settings}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if !strings.Contains(output, "Platform builds enabled: no") {
		t.Errorf("the denial must be shown, got %s", output)
	}
	if !strings.Contains(output, "Ankra has not granted this organisation") {
		t.Errorf("a denial beside platform_builders must say whose grant is missing, got %s", output)
	}
	if strings.Contains(output, "which these\nsettings do not show") {
		t.Errorf("the settings do show the grant now; the old caveat must not print, got %s", output)
	}
}

// -o json carries the grant as the platform reported it: true and false as
// themselves, and an unreported grant left out rather than invented as false.
func TestRunOrgCISettingsGet_StructuredOutputCarriesThePlatformBuildsGrant(t *testing.T) {
	isGranted := true
	isDenied := false
	for name, testCase := range map[string]struct {
		grant       *bool
		wantPresent bool
		wantValue   bool
	}{
		"granted":    {grant: &isGranted, wantPresent: true, wantValue: true},
		"denied":     {grant: &isDenied, wantPresent: true, wantValue: false},
		"unreported": {grant: nil, wantPresent: false},
	} {
		t.Run(name, func(t *testing.T) {
			settings := defaultCISettings()
			settings.PlatformBuildsEnabled = testCase.grant
			mock := &orgCISettingsMock{settings: settings}
			output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
			if executeError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
			}
			var decoded map[string]any
			if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
				t.Fatalf("stdout is not parseable JSON (%v):\n%s", decodeError, output)
			}
			value, isPresent := decoded["platform_builds_enabled"]
			if isPresent != testCase.wantPresent {
				t.Fatalf("platform_builds_enabled present = %v, want %v:\n%s",
					isPresent, testCase.wantPresent, output)
			}
			if testCase.wantPresent && value != testCase.wantValue {
				t.Errorf("platform_builds_enabled = %v, want %v", value, testCase.wantValue)
			}
		})
	}
}

// The same caveat must not fire for an organisation that opted out: there is
// no contradiction to warn about when the fallback really is 'none'.
func TestRunOrgCISettingsGet_StaysQuietAboutTheCapabilityWhenTheFallbackIsNone(t *testing.T) {
	settings := defaultCISettings()
	settings.BuildFallback = client.CIBuildFallbackNone
	settings.IsDefault = false
	mock := &orgCISettingsMock{settings: settings}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if strings.Contains(output, "platform-builders capability") {
		t.Errorf("nothing to warn about when the fallback is refused, got %s", output)
	}
}

// Only what was passed may reach the body. The endpoint reads presence, so a
// set that restated its neighbours would let one flag overwrite settings the
// caller never mentioned.
func TestRunOrgCISettingsSet_SendsOnlyTheFlagsThatWerePassed(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock,
		"org", "ci-settings", "set", "--build-fallback", "none")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if len(mock.updateSeen) != 1 {
		t.Fatalf("expected exactly one write, got %d", len(mock.updateSeen))
	}
	changes := mock.updateSeen[0]
	if len(changes) != 1 {
		t.Fatalf("only the named setting may be written, got %v", changes)
	}
	if changes["ci_build_fallback"] != client.CIBuildFallbackNone {
		t.Errorf("expected ci_build_fallback none, got %v", changes["ci_build_fallback"])
	}
}

// --cluster takes a name, like every other cluster flag in the CLI, and the
// endpoint takes a uuid. The resolution happens here so a name is not the one
// form that silently fails.
func TestRunOrgCISettingsSet_ResolvesAClusterNameToItsID(t *testing.T) {
	mock := &orgCISettingsMock{
		settings: defaultCISettings(),
		clusters: []client.ClusterListItem{
			{ID: "4b1f0f8e-9c1a-4c2f-9e6f-2a1d8b3c4d5e", Name: "launch-week-2026"},
		},
	}
	output, executeError := runOrgCISettings(t, mock,
		"org", "ci-settings", "set", "--cluster", "launch-week-2026")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if len(mock.updateSeen) != 1 {
		t.Fatalf("expected exactly one write, got %d", len(mock.updateSeen))
	}
	if got := mock.updateSeen[0]["ci_cluster_id"]; got != "4b1f0f8e-9c1a-4c2f-9e6f-2a1d8b3c4d5e" {
		t.Errorf("expected the resolved cluster id, got %v", got)
	}
}

// Clearing has to be distinguishable from not naming the setting at all: the
// key must be present and null, not absent.
func TestRunOrgCISettingsSet_ClearsThePipelineClusterWithAnExplicitNull(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock,
		"org", "ci-settings", "set", "--cluster", "")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	changes := mock.updateSeen[0]
	value, isPresent := changes["ci_cluster_id"]
	if !isPresent {
		t.Fatalf("clearing must name the setting, got %v", changes)
	}
	if value != nil {
		t.Errorf("clearing must send null, got %v", value)
	}
}

// The list setting replaces rather than appends, and an empty list is a real
// value meaning "no restriction" - dropping it would make the clear a no-op.
func TestRunOrgCISettingsSet_ClearsTheImagePolicyWithAnEmptyList(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock,
		"org", "ci-settings", "set", "--allowed-image-prefix", "")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	prefixes, isList := mock.updateSeen[0]["ci_allowed_image_prefixes"].([]string)
	if !isList {
		t.Fatalf("the policy must be sent as a list, got %v", mock.updateSeen[0])
	}
	if len(prefixes) != 0 {
		t.Errorf("an empty value clears the list, got %v", prefixes)
	}
}

func TestRunOrgCISettingsSet_KeepsEveryPrefixThatWasPassed(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "set",
		"--allowed-image-prefix", "ghcr.io/ankraio", "--allowed-image-prefix", "docker.io/library")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	prefixes, _ := mock.updateSeen[0]["ci_allowed_image_prefixes"].([]string)
	if len(prefixes) != 2 || prefixes[0] != "ghcr.io/ankraio" || prefixes[1] != "docker.io/library" {
		t.Errorf("both prefixes must reach the body in order, got %v", prefixes)
	}
}

// A mistyped value is the case this whole command is about, so the refusal
// names what may be used rather than only which field was wrong.
func TestRunOrgCISettingsSet_NamesTheVocabularyForAnUnknownBuildFallback(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock,
		"org", "ci-settings", "set", "--build-fallback", "ankra_builders")
	if executeError == nil {
		t.Fatalf("an unknown build fallback must be refused, output: %s", output)
	}
	if !strings.Contains(executeError.Error(), client.CIBuildFallbackPlatformBuilders) {
		t.Errorf("the refusal must name the allowed values, got %v", executeError)
	}
	if len(mock.updateSeen) != 0 {
		t.Errorf("a refused value must not be written, got %v", mock.updateSeen)
	}
}

func TestRunOrgCISettingsSet_RefusesAWriteThatNamesNothing(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "set")
	if executeError == nil {
		t.Fatalf("a set naming no setting must be refused, output: %s", output)
	}
	if len(mock.updateSeen) != 0 {
		t.Errorf("nothing may be written, got %v", mock.updateSeen)
	}
}

// The platform stores eleven settings; a `get` that showed eight would read as
// the whole record to anyone who did not already know the other three existed,
// which is the discoverability gap this command exists to close.
func TestRunOrgCISettingsGet_ShowsEveryStoredSetting(t *testing.T) {
	settings := defaultCISettings()
	settings.IsDefault = false
	settings.RunRetentionDays = 180
	settings.IgnoreUnfixed = false
	settings.EgressAllowedCIDRs = []string{"10.0.0.0/8", "192.168.10.0/24"}
	mock := &orgCISettingsMock{settings: settings}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	for _, want := range []string{
		"Run retention:           180 days",
		"Egress allowed CIDRs:    10.0.0.0/8, 192.168.10.0/24",
		"Ignore unfixed findings: no",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("missing %q in:\n%s", want, output)
		}
	}
}

func TestRunOrgCISettingsGet_SaysWhatAnEmptyEgressListMeans(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if !strings.Contains(output, "public internet only") {
		t.Errorf("an empty egress list must say what it permits, got %s", output)
	}
}

// A bool flag has no absent state, so the write must come from Changed and
// carry the false: dropping it as a zero value would make "turn the floor off"
// silently a no-op.
func TestRunOrgCISettingsSet_SendsAnExplicitFalseForIgnoreUnfixed(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock,
		"org", "ci-settings", "set", "--ignore-unfixed=false")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	changes := mock.updateSeen[0]
	if len(changes) != 1 {
		t.Fatalf("only ci_ignore_unfixed may be written, got %v", changes)
	}
	if value, isPresent := changes["ci_ignore_unfixed"]; !isPresent || value != false {
		t.Errorf("expected ci_ignore_unfixed false, got %v", changes)
	}
}

func TestRunOrgCISettingsSet_DoesNotWriteIgnoreUnfixedWhenUntouched(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock,
		"org", "ci-settings", "set", "--run-retention-days", "30")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	changes := mock.updateSeen[0]
	if _, isPresent := changes["ci_ignore_unfixed"]; isPresent {
		t.Errorf("an untouched bool flag must not reach the body, got %v", changes)
	}
	if changes["ci_run_retention_days"] != 30 {
		t.Errorf("expected ci_run_retention_days 30, got %v", changes)
	}
}

// PLA-868: a cluster whose agent runs pipeline steps perfectly well can still
// be unable to build, because its node runtime confines the rootless builder
// (AppArmor or seccomp, as on k3s and Ubuntu nodes). Help that named only the
// agent cause read as "this does not apply to me" to exactly the customer the
// fallback exists for.
func TestOrgCISettingsHelp_NamesBothReasonsABuildLeavesTheCluster(t *testing.T) {
	help := orgCISettingsCmd.Long + "\n" +
		orgCISettingsSetCmd.Flags().Lookup("build-fallback").Usage
	for _, want := range []string{"does not run pipeline steps", "confines the rootless"} {
		if !strings.Contains(help, want) {
			t.Errorf("the --build-fallback help must name %q, got:\n%s", want, help)
		}
	}
}

// PLA-868: platform_builds_enabled is printed by `get` and is not a setting
// anyone here can write - the endpoint answers 422 for a body that names it.
// A `set` help that did not say so left the field looking like a flag that
// had been forgotten, and writing a `get` payload back wholesale is refused.
func TestOrgCISettingsSetHelp_SaysThePlatformBuildsGrantIsReadOnly(t *testing.T) {
	help := orgCISettingsSetCmd.Long
	if !strings.Contains(help, "platform_builds_enabled") {
		t.Fatalf("the set help must name the field it cannot write, got:\n%s", help)
	}
	if !strings.Contains(help, "422") {
		t.Errorf("the set help must say the endpoint refuses it, got:\n%s", help)
	}
	if !strings.Contains(help, "Ankra's grant") {
		t.Errorf("the set help must say whose decision it is, got:\n%s", help)
	}
	if orgCISettingsSetCmd.Flags().Lookup("platform-builds-enabled") != nil {
		t.Errorf("a read-only grant must not grow a flag")
	}
}

func TestRunOrgCISettingsSet_ClearsTheEgressListWithAnEmptyValue(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock,
		"org", "ci-settings", "set", "--egress-allowed-cidr", "")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	cidrs, isList := mock.updateSeen[0]["ci_egress_allowed_cidrs"].([]string)
	if !isList {
		t.Fatalf("the egress list must be sent as a list, got %v", mock.updateSeen[0])
	}
	if len(cidrs) != 0 {
		t.Errorf("an empty value clears the list, got %v", cidrs)
	}
}

func busyCICapacity() *client.OrganisationCICapacity {
	clusterID := "4b1f0f8e-9c1a-4c2f-9e6f-2a1d8b3c4d5e"
	clusterName := "build-01"
	return &client.OrganisationCICapacity{
		ClusterID:                       &clusterID,
		ClusterName:                     &clusterName,
		CIWorkerCount:                   32,
		IsLiveResizeSupported:           true,
		StepsInFlightOnCluster:          32,
		OrganisationRunsQueued:          3,
		OrganisationRunsInFlight:        9,
		OrganisationStepsPending:        12,
		OrganisationStepsWaitingOnSlots: 4,
		MaxParallelRuns:                 16,
		MaxParallelSteps:                6,
	}
}

// The capacity block answers the question a slow pipeline raises: are the
// cluster's slots full, and how much of this organisation's work waits behind
// them. A full cluster names the command that adds slots, and the block says a
// slot is not a node, because the two are fixed in different places.
func TestRunOrgCISettingsGet_ShowsTheCapacityOfAFullCluster(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings(), capacity: busyCICapacity()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	for _, expected := range []string{
		"Capacity:",
		"CI slots:                32 of 32 in use on build-01",
		"Live resize:             supported",
		"Runs in flight:          9 of 16",
		"Runs queued:             3",
		"Steps pending:           12",
		"Steps waiting on a slot: 4",
		"not a node",
		"ankra cluster agent ci set --workers N --cluster build-01",
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("output missing %q:\n%s", expected, output)
		}
	}
}

// With no pipeline cluster there are no slots to report, and the block says so
// rather than printing "0 of 0 in use".
func TestRunOrgCISettingsGet_CapacityWithoutAPipelineClusterNamesNoSlots(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings(), capacity: &client.OrganisationCICapacity{
		OrganisationRunsQueued: 1, MaxParallelRuns: 16, MaxParallelSteps: 6,
	}}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if !strings.Contains(output, "(no pipeline cluster") || strings.Contains(output, "0 of 0 in use") {
		t.Errorf("no pipeline cluster must be said as such, got %s", output)
	}
	if strings.Contains(output, "--workers N") {
		t.Errorf("with nothing waiting on a slot there is nothing to raise, got %s", output)
	}
}

// A platform that predates the capacity read answers 404: the settings print
// exactly as before, with no capacity block, no warning and no error.
func TestRunOrgCISettingsGet_OlderPlatformOmitsTheCapacity(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("an older platform is not an error: %v\noutput: %s", executeError, output)
	}
	if strings.Contains(output, "Capacity") {
		t.Errorf("an older platform has no capacity block or warning, got %s", output)
	}

	jsonOutput, jsonError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
	if jsonError != nil {
		t.Fatalf("execute failed: %v", jsonError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(jsonOutput), &decoded); decodeError != nil {
		t.Fatalf("-o json must stay parseable: %v\n%s", decodeError, jsonOutput)
	}
	if _, hasCapacity := decoded["capacity"]; hasCapacity {
		t.Errorf("an older platform's capacity is absent, not zero: %s", jsonOutput)
	}
	if decoded["ci_build_fallback"] != client.CIBuildFallbackPlatformBuilders {
		t.Errorf("the settings stay at the top level: %s", jsonOutput)
	}
}

// -o json keeps every settings field where scripts already read it and adds
// the capacity under its own key.
func TestRunOrgCISettingsGet_JSONCarriesTheCapacityUnderItsOwnKey(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings(), capacity: busyCICapacity()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	var decoded struct {
		BuildFallback   string                         `json:"ci_build_fallback"`
		MaxParallelRuns int                            `json:"ci_max_parallel_runs"`
		Capacity        *client.OrganisationCICapacity `json:"capacity"`
	}
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("-o json must stay parseable: %v\n%s", decodeError, output)
	}
	if decoded.BuildFallback != client.CIBuildFallbackPlatformBuilders || decoded.MaxParallelRuns != 4 {
		t.Errorf("settings moved off the top level: %s", output)
	}
	if decoded.Capacity == nil || decoded.Capacity.CIWorkerCount != 32 ||
		decoded.Capacity.OrganisationStepsWaitingOnSlots != 4 || !decoded.Capacity.IsLiveResizeSupported {
		t.Errorf("capacity = %+v, want the platform's record", decoded.Capacity)
	}

	yamlOutput, yamlError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "yaml")
	if yamlError != nil {
		t.Fatalf("execute failed: %v", yamlError)
	}
	if !strings.Contains(yamlOutput, "\nci_build_fallback: platform_builders\n") ||
		!strings.Contains(yamlOutput, "\ncapacity:\n") ||
		!strings.Contains(yamlOutput, "  organisation_steps_waiting_on_slots: 4\n") {
		t.Errorf("-o yaml keeps the settings inline and nests the capacity:\n%s", yamlOutput)
	}
}

// A capacity read that fails costs the block, not the command: the settings
// still print, and the failure is said on stderr so -o json stays parseable
// and "no block" is never read as "nothing is queued".
func TestRunOrgCISettingsGet_ACapacityFailureIsReportedOnStderr(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings(), capacityError: errors.New("status 500")}
	setMockClient(t, mock)
	resetOrgCISettingsFlags(t)
	standardOutput := new(bytes.Buffer)
	standardError := new(bytes.Buffer)
	rootCmd.SetOut(standardOutput)
	rootCmd.SetErr(standardError)
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
	})
	rootCmd.SetArgs([]string{"org", "ci-settings", "get", "-o", "json"})
	if executeError := rootCmd.Execute(); executeError != nil {
		t.Fatalf("the settings were read, so the command succeeds: %v", executeError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal(standardOutput.Bytes(), &decoded); decodeError != nil {
		t.Fatalf("stdout must stay parseable: %v\n%s", decodeError, standardOutput.String())
	}
	if !strings.Contains(standardError.String(), "Pipeline capacity could not be read: status 500") {
		t.Errorf("stderr = %q, want the failure named", standardError.String())
	}
}

func TestRunOrgCISettingsSet_WritesThePathFilterSafetyNet(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock,
		"org", "ci-settings", "set",
		"--always-run-stage", "security-scan", "--always-run-stage", " lint ",
		"--full-run-on-default-branch", "--skip-markers", "never")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	changes := mock.updateSeen[0]
	stages, isList := changes["ci_always_run_stages"].([]string)
	if !isList || len(stages) != 2 || stages[0] != "security-scan" || stages[1] != "lint" {
		t.Errorf("ci_always_run_stages = %#v, want [security-scan lint]", changes["ci_always_run_stages"])
	}
	if changes["ci_full_run_on_default_branch"] != true {
		t.Errorf("ci_full_run_on_default_branch = %v, want true", changes["ci_full_run_on_default_branch"])
	}
	if changes["ci_skip_markers"] != client.CISkipMarkersNever {
		t.Errorf("ci_skip_markers = %v, want never", changes["ci_skip_markers"])
	}
	if len(changes) != 3 {
		t.Errorf("only the three passed settings may be written, got %v", changes)
	}
}

func TestRunOrgCISettingsSet_ClearsTheAlwaysRunStagesAndSendsAnExplicitFalse(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock,
		"org", "ci-settings", "set", "--always-run-stage", "", "--full-run-on-default-branch=false")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	changes := mock.updateSeen[0]
	stages, isList := changes["ci_always_run_stages"].([]string)
	if !isList || len(stages) != 0 {
		t.Errorf("ci_always_run_stages = %#v, want an empty list", changes["ci_always_run_stages"])
	}
	if value, isPresent := changes["ci_full_run_on_default_branch"]; !isPresent || value != false {
		t.Errorf("ci_full_run_on_default_branch = %v, want an explicit false", changes)
	}
}

func TestRunOrgCISettingsSet_NamesTheVocabularyForAnUnknownSkipMarkersValue(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	_, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "set", "--skip-markers", "sometimes")
	if executeError == nil || exitCodeFor(executeError) != exitUsage {
		t.Fatalf("expected a usage error, got %v", executeError)
	}
	if !strings.Contains(executeError.Error(), "everywhere, except_default_branch or never") {
		t.Errorf("error = %v, want the vocabulary named", executeError)
	}
	if len(mock.updateSeen) != 0 {
		t.Errorf("expected no write, got %v", mock.updateSeen)
	}
}

func TestRunOrgCISettingsGet_ShowsThePathFilterSafetyNet(t *testing.T) {
	settings := defaultCISettings()
	fullRun := true
	settings.AlwaysRunStages = []string{"security-scan"}
	settings.FullRunOnDefaultBranch = &fullRun
	settings.SkipMarkers = client.CISkipMarkersExceptDefaultBranch
	mock := &orgCISettingsMock{settings: settings}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	for _, want := range []string{
		"Always-run stages:       security-scan",
		"Full run on default:     yes",
		"Skip markers honoured:   except_default_branch",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("get output missing %q:\n%s", want, output)
		}
	}
}

func TestRunOrgCISettingsGet_OlderPlatformShowsNoSafetyNetLines(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	for _, unwanted := range []string{"Always-run stages", "Full run on default", "Skip markers"} {
		if strings.Contains(output, unwanted) {
			t.Errorf("a platform that sends none of these must not show %q:\n%s", unwanted, output)
		}
	}
}

// CI playgrounds are on by default and can be billed, so turning them off has
// to reach the body as an explicit false, and the idle time as its number:
// zero included, since zero tears a playground down as soon as it is idle.
// Both flags default to Ankra's own values, so a write that read the value
// instead of Changed would also send them unasked; the build-fallback test
// above catches that.
func TestRunOrgCISettingsSet_WritesTheCIPlaygroundSettings(t *testing.T) {
	for name, testCase := range map[string]struct {
		args        []string
		wantAuto    bool
		wantMinutes int
	}{
		"off, kept warm for half an hour": {
			args:     []string{"--auto-playground=false", "--playground-idle-minutes", "30"},
			wantAuto: false, wantMinutes: 30,
		},
		"on, torn down as soon as idle": {
			args:     []string{"--auto-playground", "--playground-idle-minutes", "0"},
			wantAuto: true, wantMinutes: 0,
		},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &orgCISettingsMock{settings: defaultCISettings()}
			args := append([]string{"org", "ci-settings", "set"}, testCase.args...)
			output, executeError := runOrgCISettings(t, mock, args...)
			if executeError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
			}
			if len(mock.updateSeen) != 1 {
				t.Fatalf("expected exactly one write, got %d", len(mock.updateSeen))
			}
			changes := mock.updateSeen[0]
			if len(changes) != 2 {
				t.Errorf("only the two playground settings may be written, got %v", changes)
			}
			if value, isPresent := changes["ci_auto_playground"]; !isPresent || value != testCase.wantAuto {
				t.Errorf("ci_auto_playground = %v (present %v), want %v", value, isPresent, testCase.wantAuto)
			}
			if value, isPresent := changes["ci_playground_idle_minutes"]; !isPresent || value != testCase.wantMinutes {
				t.Errorf("ci_playground_idle_minutes = %v (present %v), want %d",
					value, isPresent, testCase.wantMinutes)
			}
		})
	}
}

// The bounds are the platform's (0 to 1440 minutes); a value outside them is
// a usage error naming them, and nothing is written.
func TestRunOrgCISettingsSet_RefusesAPlaygroundIdleTimeOutsideTheBounds(t *testing.T) {
	for _, minutes := range []string{"-1", "1441"} {
		t.Run(minutes, func(t *testing.T) {
			mock := &orgCISettingsMock{settings: defaultCISettings()}
			_, executeError := runOrgCISettings(t, mock,
				"org", "ci-settings", "set", "--playground-idle-minutes="+minutes)
			if executeError == nil || exitCodeFor(executeError) != exitUsage {
				t.Fatalf("expected a usage error, got %v", executeError)
			}
			if !strings.Contains(executeError.Error(), "--playground-idle-minutes must be between 0 and 1440") {
				t.Errorf("error = %v, want the bounds named", executeError)
			}
			if len(mock.updateSeen) != 0 {
				t.Errorf("expected no write, got %v", mock.updateSeen)
			}
		})
	}
}

func TestRunOrgCISettingsGet_ShowsTheCIPlaygroundSettings(t *testing.T) {
	settings := defaultCISettings()
	settings.IsDefault = false
	autoPlayground := false
	idleMinutes := 30
	settings.AutoPlayground = &autoPlayground
	settings.PlaygroundIdleMinutes = &idleMinutes
	mock := &orgCISettingsMock{settings: settings}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	for _, want := range []string{
		"CI playground:           no",
		"Playground idle time:    30 minutes",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("get output missing %q:\n%s", want, output)
		}
	}

	jsonOutput, jsonError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
	if jsonError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", jsonError, jsonOutput)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(jsonOutput), &decoded); decodeError != nil {
		t.Fatalf("-o json must stay parseable: %v\n%s", decodeError, jsonOutput)
	}
	if value, isPresent := decoded["ci_auto_playground"]; !isPresent || value != false {
		t.Errorf("ci_auto_playground = %v (present %v), want false", value, isPresent)
	}
	if value, isPresent := decoded["ci_playground_idle_minutes"]; !isPresent || value != float64(30) {
		t.Errorf("ci_playground_idle_minutes = %v (present %v), want 30", value, isPresent)
	}
	if decoded["ci_build_fallback"] != client.CIBuildFallbackPlatformBuilders {
		t.Errorf("the existing keys stay where they were: %s", jsonOutput)
	}
}

// A platform that predates CI playgrounds sends neither field: `get` prints no
// line for them and -o json leaves the keys out, rather than reading as "off"
// and zero minutes.
func TestRunOrgCISettingsGet_OlderPlatformShowsNoPlaygroundLines(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	for _, unwanted := range []string{"CI playground", "Playground idle time"} {
		if strings.Contains(output, unwanted) {
			t.Errorf("a platform that sends neither must not show %q:\n%s", unwanted, output)
		}
	}

	jsonOutput, jsonError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
	if jsonError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", jsonError, jsonOutput)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(jsonOutput), &decoded); decodeError != nil {
		t.Fatalf("-o json must stay parseable: %v\n%s", decodeError, jsonOutput)
	}
	for _, key := range []string{"ci_auto_playground", "ci_playground_idle_minutes"} {
		if _, isPresent := decoded[key]; isPresent {
			t.Errorf("an unreported %s must be absent, not invented: %s", key, jsonOutput)
		}
	}
}

// Both flags can cost money, so the one sentence `set --help` shows for each
// has to say so. Neither names a billing unit: the unit is Ankra Cloud's to
// state, and a copy of it here goes stale when Ankra Cloud changes it.
func TestOrgCISettingsSetHelp_SaysACIPlaygroundCanBeBilled(t *testing.T) {
	for _, flagName := range []string{"auto-playground", "playground-idle-minutes"} {
		registered := orgCISettingsSetCmd.Flags().Lookup(flagName)
		if registered == nil {
			t.Fatalf("--%s is not registered", flagName)
		}
		if !strings.Contains(registered.Usage, "billed") {
			t.Errorf("--%s help must say what it costs, got %q", flagName, registered.Usage)
		}
		if strings.Contains(registered.Usage, "by the minute") {
			t.Errorf("--%s help must not name a billing unit, got %q", flagName, registered.Usage)
		}
	}
}

// --run-admission is written alone and as typed: a set that also restated
// max parallel runs would turn "admit by capacity" into "and reset my ceiling".
func TestRunOrgCISettingsSet_WritesTheRunAdmission(t *testing.T) {
	for _, runAdmission := range []string{
		client.CIRunAdmissionFixed, client.CIRunAdmissionShadow, client.CIRunAdmissionCapacity,
		client.CIRunAdmissionResources,
	} {
		t.Run(runAdmission, func(t *testing.T) {
			stored := defaultCISettings()
			stored.RunAdmission = runAdmission
			mock := &orgCISettingsMock{settings: stored}
			output, executeError := runOrgCISettings(t, mock,
				"org", "ci-settings", "set", "--run-admission", " "+runAdmission+" ")
			if executeError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
			}
			if len(mock.updateSeen) != 1 {
				t.Fatalf("expected exactly one write, got %d", len(mock.updateSeen))
			}
			changes := mock.updateSeen[0]
			if changes["ci_run_admission"] != runAdmission {
				t.Errorf("ci_run_admission = %v, want %s", changes["ci_run_admission"], runAdmission)
			}
			if len(changes) != 1 {
				t.Errorf("only the run admission may be written, got %v", changes)
			}
		})
	}
}

func TestRunOrgCISettingsSet_DoesNotWriteTheRunAdmissionWhenUntouched(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock,
		"org", "ci-settings", "set", "--max-parallel-runs", "12")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if _, isPresent := mock.updateSeen[0]["ci_run_admission"]; isPresent {
		t.Errorf("an untouched --run-admission must not be written, got %v", mock.updateSeen[0])
	}
}

// A platform that predates run admission ignores the member when another
// setting rides along, stores that one and answers without ci_run_admission.
// The write must not read as "capacity is on": the answer is printed and the
// command fails naming the flag that was not stored.
func TestRunOrgCISettingsSet_SaysWhenThePlatformDidNotStoreTheRunAdmission(t *testing.T) {
	for name, testCase := range map[string]struct {
		outputArgs []string
		wantOutput string
	}{
		"text": {wantOutput: "Max parallel runs:       4"},
		"json": {outputArgs: []string{"-o", "json"}, wantOutput: `"ci_max_parallel_runs": 4`},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &orgCISettingsMock{settings: defaultCISettings()}
			args := append([]string{"org", "ci-settings", "set",
				"--run-admission", "capacity", "--max-parallel-runs", "12"}, testCase.outputArgs...)
			output, executeError := runOrgCISettings(t, mock, args...)
			if executeError == nil {
				t.Fatalf("a run admission the platform did not store must fail the command, output: %s", output)
			}
			if !strings.Contains(executeError.Error(), "the platform did not store --run-admission capacity") {
				t.Errorf("error = %v, want the unstored flag named", executeError)
			}
			if !strings.Contains(output, testCase.wantOutput) {
				t.Errorf("the platform's answer is still printed, want %q in:\n%s", testCase.wantOutput, output)
			}
			if strings.Contains(output, "Run admission:") {
				t.Errorf("a run admission the platform did not store must not be shown:\n%s", output)
			}
		})
	}
}

func TestRunOrgCISettingsSet_NamesTheVocabularyForAnUnknownRunAdmissionValue(t *testing.T) {
	for _, runAdmission := range []string{"dynamic", ""} {
		t.Run("value "+runAdmission, func(t *testing.T) {
			mock := &orgCISettingsMock{settings: defaultCISettings()}
			_, executeError := runOrgCISettings(t, mock,
				"org", "ci-settings", "set", "--run-admission", runAdmission)
			if executeError == nil || exitCodeFor(executeError) != exitUsage {
				t.Fatalf("expected a usage error, got %v", executeError)
			}
			if !strings.Contains(executeError.Error(), "--run-admission must be fixed, shadow, capacity or resources") {
				t.Errorf("error = %v, want the vocabulary named", executeError)
			}
			if len(mock.updateSeen) != 0 {
				t.Errorf("expected no write, got %v", mock.updateSeen)
			}
		})
	}
}

// `get` says beside each value what it does to a queued run, right under the
// two numbers it changes the meaning of, and -o json carries the value as the
// platform returned it.
func TestRunOrgCISettingsGet_ShowsTheRunAdmission(t *testing.T) {
	for runAdmission, wantLine := range map[string]string{
		client.CIRunAdmissionFixed: "Run admission:           fixed (a queued run starts under max parallel runs)",
		client.CIRunAdmissionShadow: "Run admission:           shadow (as fixed; what capacity would decide " +
			"is counted)",
		client.CIRunAdmissionCapacity: "Run admission:           capacity (max parallel runs is a ceiling; " +
			"a queued run also waits for free CI step capacity)",
		client.CIRunAdmissionResources: "Run admission:           resources (capacity counted in free node CPU " +
			"and memory; a step is sent only when a node has its requests free)",
		"a-later-value": "Run admission:           a-later-value",
	} {
		t.Run(runAdmission, func(t *testing.T) {
			settings := defaultCISettings()
			settings.RunAdmission = runAdmission
			mock := &orgCISettingsMock{settings: settings}
			output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
			if executeError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
			}
			if !strings.Contains(output, "Max parallel steps:      8\n"+wantLine+"\n") {
				t.Errorf("get output must show %q right after max parallel steps:\n%s", wantLine, output)
			}

			jsonOutput, jsonError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
			if jsonError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", jsonError, jsonOutput)
			}
			var decoded map[string]any
			if decodeError := json.Unmarshal([]byte(jsonOutput), &decoded); decodeError != nil {
				t.Fatalf("-o json must stay parseable: %v\n%s", decodeError, jsonOutput)
			}
			if decoded["ci_run_admission"] != runAdmission {
				t.Errorf("ci_run_admission = %v, want %s as the platform returned it",
					decoded["ci_run_admission"], runAdmission)
			}
		})
	}
}

// A platform that predates the setting sends no ci_run_admission: `get`
// prints no line for it, never an empty value, and -o json leaves the key
// out rather than inventing one.
func TestRunOrgCISettingsGet_OlderPlatformShowsNoRunAdmissionLine(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if strings.Contains(output, "Run admission") {
		t.Errorf("a platform that sends no run admission must not show the line:\n%s", output)
	}

	jsonOutput, jsonError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
	if jsonError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", jsonError, jsonOutput)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(jsonOutput), &decoded); decodeError != nil {
		t.Fatalf("-o json must stay parseable: %v\n%s", decodeError, jsonOutput)
	}
	if _, isPresent := decoded["ci_run_admission"]; isPresent {
		t.Errorf("an unreported ci_run_admission must be absent, not invented: %s", jsonOutput)
	}
}

// The flag's one sentence and the set help both name all three values, and
// the help says what capacity never holds, so nobody turns it on expecting a
// default-branch push to wait.
func TestOrgCISettingsSetHelp_NamesEveryRunAdmissionValue(t *testing.T) {
	registered := orgCISettingsSetCmd.Flags().Lookup("run-admission")
	if registered == nil {
		t.Fatalf("--run-admission is not registered")
	}
	for _, want := range []string{
		client.CIRunAdmissionFixed, client.CIRunAdmissionShadow, client.CIRunAdmissionCapacity,
	} {
		if !strings.Contains(registered.Usage, want) {
			t.Errorf("--run-admission help must name %q, got %q", want, registered.Usage)
		}
	}
	help := orgCISettingsSetCmd.Long
	for _, want := range []string{
		"ankra org ci-settings set --run-admission capacity",
		"default branch and a merge train car are never held",
		"shadow starts runs as fixed does",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("the set help must say %q, got:\n%s", want, help)
		}
	}
}

// ciSettingsWithAgeingAndBudget is a current platform's answer: it carries
// both settings, so a write naming either is not reported as unstored.
func ciSettingsWithAgeingAndBudget(ageingMinutes int, isFromFirstDispatch bool) client.OrganisationCISettings {
	settings := defaultCISettings()
	settings.PullRequestAgeingMinutes = &ageingMinutes
	settings.RunBudgetFromFirstDispatch = &isFromFirstDispatch
	return settings
}

// Each flag is written alone and as typed: zero is "ageing off" and =false is
// "count from creation again", both real writes rather than omissions. Both
// flags default to Ankra's own values, so a write that read the value instead
// of Changed would either drop them or send them unasked.
func TestRunOrgCISettingsSet_WritesThePullRequestAgeingAndTheRunBudgetStart(t *testing.T) {
	for name, testCase := range map[string]struct {
		args      []string
		wantField string
		wantValue any
	}{
		"ageing after two hours": {
			args:      []string{"--pull-request-ageing-minutes", "120"},
			wantField: "ci_pull_request_ageing_minutes", wantValue: 120,
		},
		"ageing off": {
			args:      []string{"--pull-request-ageing-minutes=0"},
			wantField: "ci_pull_request_ageing_minutes", wantValue: 0,
		},
		"ageing at the bound": {
			args:      []string{"--pull-request-ageing-minutes", "1440"},
			wantField: "ci_pull_request_ageing_minutes", wantValue: 1440,
		},
		"budget from the first dispatch": {
			args:      []string{"--run-budget-from-first-dispatch"},
			wantField: "ci_run_budget_from_first_dispatch", wantValue: true,
		},
		"budget from creation again": {
			args:      []string{"--run-budget-from-first-dispatch=false"},
			wantField: "ci_run_budget_from_first_dispatch", wantValue: false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &orgCISettingsMock{settings: ciSettingsWithAgeingAndBudget(0, false)}
			args := append([]string{"org", "ci-settings", "set"}, testCase.args...)
			output, executeError := runOrgCISettings(t, mock, args...)
			if executeError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
			}
			if len(mock.updateSeen) != 1 {
				t.Fatalf("expected exactly one write, got %d", len(mock.updateSeen))
			}
			changes := mock.updateSeen[0]
			if len(changes) != 1 {
				t.Errorf("only %s may be written, got %v", testCase.wantField, changes)
			}
			if value, isPresent := changes[testCase.wantField]; !isPresent || value != testCase.wantValue {
				t.Errorf("%s = %v (present %v), want %v", testCase.wantField, value, isPresent, testCase.wantValue)
			}
		})
	}
}

// The bounds are the platform's (0 to 1440 minutes); a value outside them is
// a usage error naming them, and nothing is written.
func TestRunOrgCISettingsSet_RefusesAPullRequestAgeingOutsideTheBounds(t *testing.T) {
	for _, minutes := range []string{"-1", "1441"} {
		t.Run(minutes, func(t *testing.T) {
			mock := &orgCISettingsMock{settings: ciSettingsWithAgeingAndBudget(0, false)}
			_, executeError := runOrgCISettings(t, mock,
				"org", "ci-settings", "set", "--pull-request-ageing-minutes="+minutes)
			if executeError == nil || exitCodeFor(executeError) != exitUsage {
				t.Fatalf("expected a usage error, got %v", executeError)
			}
			if !strings.Contains(executeError.Error(),
				"--pull-request-ageing-minutes must be between 0 (off) and 1440") {
				t.Errorf("error = %v, want the bounds named", executeError)
			}
			if len(mock.updateSeen) != 0 {
				t.Errorf("expected no write, got %v", mock.updateSeen)
			}
		})
	}
}

func TestRunOrgCISettingsSet_DoesNotWriteTheAgeingOrTheRunBudgetWhenUntouched(t *testing.T) {
	mock := &orgCISettingsMock{settings: ciSettingsWithAgeingAndBudget(120, true)}
	output, executeError := runOrgCISettings(t, mock,
		"org", "ci-settings", "set", "--max-parallel-runs", "12")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	for _, field := range []string{"ci_pull_request_ageing_minutes", "ci_run_budget_from_first_dispatch"} {
		if _, isPresent := mock.updateSeen[0][field]; isPresent {
			t.Errorf("an untouched flag must not write %s, got %v", field, mock.updateSeen[0])
		}
	}
}

// A platform that predates the two settings ignores their members when another
// setting rides along and answers without them. The command prints that
// answer and fails naming every flag that was not stored, as for
// --run-admission.
func TestRunOrgCISettingsSet_SaysWhenThePlatformDidNotStoreTheAgeingOrTheRunBudget(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "set",
		"--pull-request-ageing-minutes", "120", "--run-budget-from-first-dispatch", "--max-parallel-runs", "12")
	if executeError == nil {
		t.Fatalf("settings the platform did not store must fail the command, output: %s", output)
	}
	for _, want := range []string{
		"the platform did not store --pull-request-ageing-minutes 120: it predates the pull request ageing setting",
		"the platform did not store --run-budget-from-first-dispatch true: it predates the run budget setting",
	} {
		if !strings.Contains(executeError.Error(), want) {
			t.Errorf("error = %v, want %q", executeError, want)
		}
	}
	if !strings.Contains(output, "Max parallel runs:       4") {
		t.Errorf("the platform's answer is still printed:\n%s", output)
	}
	for _, unwanted := range []string{"Pull request ageing:", "Run budget counts from:"} {
		if strings.Contains(output, unwanted) {
			t.Errorf("a setting the platform did not store must not be shown as %q:\n%s", unwanted, output)
		}
	}
}

// `get` shows both right under the run admission they reorder and time, with
// what the value does, and -o json carries them as the platform returned
// them, zero and false included.
func TestRunOrgCISettingsGet_ShowsThePullRequestAgeingAndTheRunBudgetStart(t *testing.T) {
	for name, testCase := range map[string]struct {
		ageingMinutes       int
		isFromFirstDispatch bool
		wantLines           string
	}{
		"both off": {
			ageingMinutes: 0, isFromFirstDispatch: false,
			wantLines: "Run admission:           capacity (max parallel runs is a ceiling; " +
				"a queued run also waits for free CI step capacity)\n" +
				"Pull request ageing:     off (default-branch pushes and merge train cars always go first)\n" +
				"Run budget counts from:  run creation (time queued spends the budget)\n",
		},
		"both on": {
			ageingMinutes: 120, isFromFirstDispatch: true,
			wantLines: "Run admission:           capacity (max parallel runs is a ceiling; " +
				"a queued run also waits for free CI step capacity)\n" +
				"Pull request ageing:     120 minutes (a run queued this long goes first with default-branch work)\n" +
				"Run budget counts from:  first dispatched step (time queued before it spends none of the budget)\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			settings := ciSettingsWithAgeingAndBudget(testCase.ageingMinutes, testCase.isFromFirstDispatch)
			settings.RunAdmission = client.CIRunAdmissionCapacity
			mock := &orgCISettingsMock{settings: settings}
			output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
			if executeError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
			}
			if !strings.Contains(output, testCase.wantLines) {
				t.Errorf("get output must show, right under the run admission:\n%s\ngot:\n%s",
					testCase.wantLines, output)
			}

			jsonOutput, jsonError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
			if jsonError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", jsonError, jsonOutput)
			}
			var decoded map[string]any
			if decodeError := json.Unmarshal([]byte(jsonOutput), &decoded); decodeError != nil {
				t.Fatalf("-o json must stay parseable: %v\n%s", decodeError, jsonOutput)
			}
			if value, isPresent := decoded["ci_pull_request_ageing_minutes"]; !isPresent ||
				value != float64(testCase.ageingMinutes) {
				t.Errorf("ci_pull_request_ageing_minutes = %v (present %v), want %d",
					value, isPresent, testCase.ageingMinutes)
			}
			if value, isPresent := decoded["ci_run_budget_from_first_dispatch"]; !isPresent ||
				value != testCase.isFromFirstDispatch {
				t.Errorf("ci_run_budget_from_first_dispatch = %v (present %v), want %v",
					value, isPresent, testCase.isFromFirstDispatch)
			}
		})
	}
}

// A platform that predates the two settings sends neither: `get` prints no
// line for them and -o json leaves the keys out, rather than reading as "off".
func TestRunOrgCISettingsGet_OlderPlatformShowsNoAgeingOrRunBudgetLines(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	for _, unwanted := range []string{"Pull request ageing", "Run budget"} {
		if strings.Contains(output, unwanted) {
			t.Errorf("a platform that sends neither must not show %q:\n%s", unwanted, output)
		}
	}

	jsonOutput, jsonError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
	if jsonError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", jsonError, jsonOutput)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(jsonOutput), &decoded); decodeError != nil {
		t.Fatalf("-o json must stay parseable: %v\n%s", decodeError, jsonOutput)
	}
	for _, key := range []string{"ci_pull_request_ageing_minutes", "ci_run_budget_from_first_dispatch"} {
		if _, isPresent := decoded[key]; isPresent {
			t.Errorf("an unreported %s must be absent, not invented: %s", key, jsonOutput)
		}
	}
}

// The help names both flags with their example and says what neither does:
// ageing only reorders, and a run nothing started still ends after a day.
func TestOrgCISettingsSetHelp_ExplainsTheAgeingAndTheRunBudgetStart(t *testing.T) {
	for flagName, want := range map[string]string{
		"pull-request-ageing-minutes":    "0-1440",
		"run-budget-from-first-dispatch": "first dispatched step",
	} {
		registered := orgCISettingsSetCmd.Flags().Lookup(flagName)
		if registered == nil {
			t.Fatalf("--%s is not registered", flagName)
		}
		if !strings.Contains(registered.Usage, want) {
			t.Errorf("--%s help must say %q, got %q", flagName, want, registered.Usage)
		}
	}
	help := orgCISettingsSetCmd.Long
	for _, want := range []string{
		"ankra org ci-settings set --pull-request-ageing-minutes 120",
		"ankra org ci-settings set --run-budget-from-first-dispatch",
		"It only reorders",
		"A run nothing ever started still ends 24 hours after it\nwas created",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("the set help must say %q, got:\n%s", want, help)
		}
	}
}

func TestRunOrgCISettingsSet_SendsAutoForTheStepCapAsTheWord(t *testing.T) {
	for _, typed := range []string{"auto", " AUTO "} {
		t.Run(typed, func(t *testing.T) {
			mock := &orgCISettingsMock{settings: defaultCISettings()}
			output, executeError := runOrgCISettings(t, mock,
				"org", "ci-settings", "set", "--max-parallel-steps", typed)
			if executeError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
			}
			if len(mock.updateSeen) != 1 || len(mock.updateSeen[0]) != 1 {
				t.Fatalf("expected one write naming one setting, got %v", mock.updateSeen)
			}
			encoded, encodeError := json.Marshal(mock.updateSeen[0])
			if encodeError != nil {
				t.Fatalf("encode the request body: %v", encodeError)
			}
			if string(encoded) != `{"ci_max_parallel_steps":"auto"}` {
				t.Errorf("request body = %s, want the word auto", encoded)
			}
		})
	}
}

func TestRunOrgCISettingsSet_SendsANumberForTheStepCapAsANumber(t *testing.T) {
	for typed, wantBody := range map[string]string{
		"1":   `{"ci_max_parallel_steps":1}`,
		"12":  `{"ci_max_parallel_steps":12}`,
		"256": `{"ci_max_parallel_steps":256}`,
	} {
		t.Run(typed, func(t *testing.T) {
			mock := &orgCISettingsMock{settings: defaultCISettings()}
			output, executeError := runOrgCISettings(t, mock,
				"org", "ci-settings", "set", "--max-parallel-steps", typed)
			if executeError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
			}
			if len(mock.updateSeen) != 1 {
				t.Fatalf("expected exactly one write, got %d", len(mock.updateSeen))
			}
			encoded, encodeError := json.Marshal(mock.updateSeen[0])
			if encodeError != nil {
				t.Fatalf("encode the request body: %v", encodeError)
			}
			if string(encoded) != wantBody {
				t.Errorf("request body = %s, want %s", encoded, wantBody)
			}
		})
	}
}

func TestRunOrgCISettingsSet_RefusesAStepCapThatIsNeitherAutoNorInBounds(t *testing.T) {
	for _, typed := range []string{"automatic", "", "0", "-1", "257", "4.5"} {
		t.Run(typed, func(t *testing.T) {
			mock := &orgCISettingsMock{settings: defaultCISettings()}
			_, executeError := runOrgCISettings(t, mock,
				"org", "ci-settings", "set", "--max-parallel-steps="+typed)
			if executeError == nil || exitCodeFor(executeError) != exitUsage {
				t.Fatalf("expected a usage error, got %v", executeError)
			}
			if !strings.Contains(executeError.Error(), "--max-parallel-steps must be between 1 and 256 or auto") {
				t.Errorf("error = %v, want the bounds and auto named", executeError)
			}
			if len(mock.updateSeen) != 0 {
				t.Errorf("expected no write, got %v", mock.updateSeen)
			}
		})
	}
}

func TestRunOrgCISettingsSet_DoesNotWriteTheStepCapWhenUntouched(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock,
		"org", "ci-settings", "set", "--max-parallel-runs", "8")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if len(mock.updateSeen) != 1 {
		t.Fatalf("expected exactly one write, got %d", len(mock.updateSeen))
	}
	if _, isNamed := mock.updateSeen[0]["ci_max_parallel_steps"]; isNamed {
		t.Errorf("an untouched step cap must not be written, got %v", mock.updateSeen[0])
	}
	if mock.updateSeen[0]["ci_max_parallel_runs"] != 8 {
		t.Errorf("expected ci_max_parallel_runs 8, got %v", mock.updateSeen[0])
	}
}

func TestRunOrgCISettingsGet_ShowsAnAutomaticStepCapWithTheNumberInForce(t *testing.T) {
	isAuto := true
	isNumber := false
	reason := "12 slots over 3 runs; default-branch work gets 24."
	emptyReason := " "
	for name, testCase := range map[string]struct {
		auto     *bool
		reason   *string
		wantLine string
	}{
		"auto with a reason":     {&isAuto, &reason, "Max parallel steps:      4 (auto: 12 slots over 3 runs; default-branch work gets 24)\n"},
		"auto without a reason":  {&isAuto, nil, "Max parallel steps:      4 (auto)\n"},
		"auto with an empty one": {&isAuto, &emptyReason, "Max parallel steps:      4 (auto)\n"},
		"a number":               {&isNumber, nil, "Max parallel steps:      4\n"},
		"a platform before auto": {nil, nil, "Max parallel steps:      4\n"},
	} {
		t.Run(name, func(t *testing.T) {
			settings := defaultCISettings()
			settings.MaxParallelSteps = 4
			settings.MaxParallelStepsAuto = testCase.auto
			settings.MaxParallelStepsReason = testCase.reason
			mock := &orgCISettingsMock{settings: settings}
			output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
			if executeError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
			}
			if !strings.Contains(output, testCase.wantLine) {
				t.Errorf("want the line %q, got %s", testCase.wantLine, output)
			}
		})
	}
}

func TestRunOrgCISettingsGet_JSONCarriesTheAutomaticStepCap(t *testing.T) {
	isAuto := true
	reason := "12 slots over 3 runs; default-branch work gets 24."
	settings := defaultCISettings()
	settings.MaxParallelSteps = 4
	settings.MaxParallelStepsAuto = &isAuto
	settings.MaxParallelStepsReason = &reason
	mock := &orgCISettingsMock{settings: settings}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("stdout is not parseable JSON (%v):\n%s", decodeError, output)
	}
	if decoded["ci_max_parallel_steps"] != float64(4) || decoded["ci_max_parallel_steps_auto"] != true ||
		decoded["ci_max_parallel_steps_reason"] != reason {
		t.Errorf("the cap, its auto flag and its reason must pass through unchanged, got %s", output)
	}
}

func TestOrgCISettingsSetHelp_SaysTheStepCapTakesAuto(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "set", "--help")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	for _, want := range []string{
		"ankra org ci-settings set --max-parallel-steps auto",
		"or a number from 1 to 256, which switches auto off",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("help must say %q, got %s", want, output)
		}
	}
}

// A stage that sets resources.gpu is only run on a cluster that has a GPU, so
// the administrator whose GPU stage was refused reads here which clusters
// have none.
func TestRunOrgCISettingsGet_ShowsTheGPUsEachCICluster(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings(), gpus: []client.OrganisationCIMemberGPUs{
		{ClusterName: "ci-gpu", State: "known", Nodes: gpuCountPointer(2), Allocatable: gpuCountPointer(6),
			Capacity: gpuCountPointer(8), PendingNodes: gpuCountPointer(1), Types: []string{"NVIDIA-L4"}},
		{ClusterName: "ci-cpu", State: "known", Nodes: gpuCountPointer(0), Allocatable: gpuCountPointer(0),
			Capacity: gpuCountPointer(0), PendingNodes: gpuCountPointer(0)},
		{ClusterName: "ci-new", State: "unknown"},
	}}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	for _, expected := range []string{
		"GPUs (for stages that set resources.gpu):",
		"ci-gpu                 6 across 2 node(s), NVIDIA-L4; 1 GPU node(s) waiting for their device plugin",
		"ci-cpu                 none (a GPU stage cannot run here)",
		"ci-new                 unknown (its nodes could not be read)",
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("output lacks %q:\n%s", expected, output)
		}
	}
}

func TestRunOrgCISettingsGet_OlderPlatformOmitsTheGPUs(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if strings.Contains(output, "GPUs") {
		t.Errorf("a platform that does not report GPUs prints no block, got:\n%s", output)
	}
}

func TestRunOrgCISettingsGet_JSONCarriesTheGPUsUnderTheirOwnKey(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings(), gpus: []client.OrganisationCIMemberGPUs{
		{ClusterName: "ci-gpu", State: "known", Nodes: gpuCountPointer(1), Allocatable: gpuCountPointer(1),
			Capacity: gpuCountPointer(1), PendingNodes: gpuCountPointer(0), Types: []string{"NVIDIA-L4"}},
	}}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	var decoded struct {
		BuildFallback string                            `json:"ci_build_fallback"`
		GPUs          []client.OrganisationCIMemberGPUs `json:"gpus"`
	}
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("-o json must stay parseable: %v\n%s", decodeError, output)
	}
	if decoded.BuildFallback != client.CIBuildFallbackPlatformBuilders || len(decoded.GPUs) != 1 ||
		decoded.GPUs[0].ClusterName != "ci-gpu" || *decoded.GPUs[0].Allocatable != 1 {
		t.Errorf("got %+v", decoded)
	}
}

func TestRunOrgCISettingsGet_AGPUReadFailureIsReportedOnStderr(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings(), gpusError: errors.New("status 500")}
	setMockClient(t, mock)
	resetOrgCISettingsFlags(t)
	standardOutput := new(bytes.Buffer)
	standardError := new(bytes.Buffer)
	rootCmd.SetOut(standardOutput)
	rootCmd.SetErr(standardError)
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
	})
	rootCmd.SetArgs([]string{"org", "ci-settings", "get", "-o", "json"})
	if executeError := rootCmd.Execute(); executeError != nil {
		t.Fatalf("the settings were read, so the command succeeds: %v", executeError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal(standardOutput.Bytes(), &decoded); decodeError != nil {
		t.Fatalf("stdout must stay parseable: %v\n%s", decodeError, standardOutput.String())
	}
	if !strings.Contains(standardError.String(), "CI GPU capacity could not be read: status 500") {
		t.Errorf("stderr = %q, want the failure named", standardError.String())
	}
	if decoded["gpus_error"] != "status 500" {
		t.Errorf("gpus_error = %v, want the failure carried in the structured output", decoded["gpus_error"])
	}
}

func gpuCountPointer(value int) *int { return &value }

// --step-placement is written alone and as typed: a set that also restated
// another setting would turn "let held steps move" into a second change.
func TestRunOrgCISettingsSet_WritesTheStepPlacement(t *testing.T) {
	for _, stepPlacement := range client.CIStepPlacementModes {
		t.Run(stepPlacement, func(t *testing.T) {
			stored := defaultCISettings()
			stored.StepPlacement = stepPlacement
			mock := &orgCISettingsMock{settings: stored}
			output, executeError := runOrgCISettings(t, mock,
				"org", "ci-settings", "set", "--step-placement", " "+stepPlacement+" ")
			if executeError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
			}
			if len(mock.updateSeen) != 1 {
				t.Fatalf("expected exactly one write, got %d", len(mock.updateSeen))
			}
			changes := mock.updateSeen[0]
			if changes["ci_step_placement"] != stepPlacement {
				t.Errorf("ci_step_placement = %v, want %s", changes["ci_step_placement"], stepPlacement)
			}
			if len(changes) != 1 {
				t.Errorf("only the step placement may be written, got %v", changes)
			}
		})
	}
}

func TestRunOrgCISettingsSet_DoesNotWriteTheStepPlacementWhenUntouched(t *testing.T) {
	stored := defaultCISettings()
	stored.StepPlacement = client.CIStepPlacementOn
	mock := &orgCISettingsMock{settings: stored}
	output, executeError := runOrgCISettings(t, mock,
		"org", "ci-settings", "set", "--max-parallel-runs", "12")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if _, isPresent := mock.updateSeen[0]["ci_step_placement"]; isPresent {
		t.Errorf("an untouched --step-placement must not be written, got %v", mock.updateSeen[0])
	}
}

// A platform that predates step placement ignores the member when another
// setting rides along and answers without ci_step_placement: the command
// prints the answer and fails naming the flag that was not stored.
func TestRunOrgCISettingsSet_SaysWhenThePlatformDidNotStoreTheStepPlacement(t *testing.T) {
	for name, testCase := range map[string]struct {
		outputArgs []string
		wantOutput string
	}{
		"text": {wantOutput: "Max parallel runs:       4"},
		"json": {outputArgs: []string{"-o", "json"}, wantOutput: `"ci_max_parallel_runs": 4`},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &orgCISettingsMock{settings: defaultCISettings()}
			args := append([]string{"org", "ci-settings", "set",
				"--step-placement", "on", "--max-parallel-runs", "12"}, testCase.outputArgs...)
			output, executeError := runOrgCISettings(t, mock, args...)
			if executeError == nil {
				t.Fatalf("a step placement the platform did not store must fail the command, output: %s", output)
			}
			if !strings.Contains(executeError.Error(), "the platform did not store --step-placement on") {
				t.Errorf("error = %v, want the unstored flag named", executeError)
			}
			if !strings.Contains(output, testCase.wantOutput) {
				t.Errorf("the platform's answer is still printed, want %q in:\n%s", testCase.wantOutput, output)
			}
			if strings.Contains(output, "Step placement:") {
				t.Errorf("a step placement the platform did not store must not be shown:\n%s", output)
			}
		})
	}
}

func TestRunOrgCISettingsSet_NamesTheVocabularyForAnUnknownStepPlacementValue(t *testing.T) {
	for _, stepPlacement := range []string{"auto", ""} {
		t.Run("value "+stepPlacement, func(t *testing.T) {
			mock := &orgCISettingsMock{settings: defaultCISettings()}
			_, executeError := runOrgCISettings(t, mock,
				"org", "ci-settings", "set", "--step-placement", stepPlacement)
			if executeError == nil || exitCodeFor(executeError) != exitUsage {
				t.Fatalf("expected a usage error, got %v", executeError)
			}
			if !strings.Contains(executeError.Error(), "--step-placement must be off, shadow or on") {
				t.Errorf("error = %v, want the vocabulary named", executeError)
			}
			if len(mock.updateSeen) != 0 {
				t.Errorf("expected no write, got %v", mock.updateSeen)
			}
		})
	}
}

// `get` says beside each value where a held step goes, and -o json carries
// the value as the platform returned it.
func TestRunOrgCISettingsGet_ShowsTheStepPlacement(t *testing.T) {
	for stepPlacement, wantLine := range map[string]string{
		client.CIStepPlacementOff: "Step placement:          off (a later step waits for room on its run's " +
			"CI pool member)",
		client.CIStepPlacementShadow: "Step placement:          shadow (as off; the member on would choose " +
			"is recorded)",
		client.CIStepPlacementOn: "Step placement:          on (a later step with no room on its run's member " +
			"goes to another CI pool member)",
		"a-later-value": "Step placement:          a-later-value",
	} {
		t.Run(stepPlacement, func(t *testing.T) {
			settings := defaultCISettings()
			settings.StepPlacement = stepPlacement
			mock := &orgCISettingsMock{settings: settings}
			output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
			if executeError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
			}
			if !strings.Contains(output, wantLine+"\n") {
				t.Errorf("get output must show %q:\n%s", wantLine, output)
			}

			jsonOutput, jsonError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
			if jsonError != nil {
				t.Fatalf("execute failed: %v\noutput: %s", jsonError, jsonOutput)
			}
			var decoded map[string]any
			if decodeError := json.Unmarshal([]byte(jsonOutput), &decoded); decodeError != nil {
				t.Fatalf("-o json must stay parseable: %v\n%s", decodeError, jsonOutput)
			}
			if decoded["ci_step_placement"] != stepPlacement {
				t.Errorf("ci_step_placement = %v, want %s as the platform returned it",
					decoded["ci_step_placement"], stepPlacement)
			}
		})
	}
}

// A platform that predates the setting sends no ci_step_placement: `get`
// prints no line for it, and -o json leaves the key out.
func TestRunOrgCISettingsGet_OlderPlatformShowsNoStepPlacementLine(t *testing.T) {
	mock := &orgCISettingsMock{settings: defaultCISettings()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if strings.Contains(output, "Step placement") {
		t.Errorf("a platform that sends no step placement must not show the line:\n%s", output)
	}

	jsonOutput, jsonError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
	if jsonError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", jsonError, jsonOutput)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(jsonOutput), &decoded); decodeError != nil {
		t.Fatalf("-o json must stay parseable: %v\n%s", decodeError, jsonOutput)
	}
	if _, isPresent := decoded["ci_step_placement"]; isPresent {
		t.Errorf("an unreported ci_step_placement must be absent, not invented: %s", jsonOutput)
	}
}

func TestOrgCISettingsSetHelp_NamesEveryStepPlacementValue(t *testing.T) {
	registered := orgCISettingsSetCmd.Flags().Lookup("step-placement")
	if registered == nil {
		t.Fatalf("--step-placement is not registered")
	}
	for _, want := range client.CIStepPlacementModes {
		if !strings.Contains(registered.Usage, want) {
			t.Errorf("--step-placement help must name %q, got %q", want, registered.Usage)
		}
	}
	help := orgCISettingsSetCmd.Long
	for _, want := range []string{
		"ankra org ci-settings set --step-placement shadow",
		"shadow\nplaces as off does",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("the set help must say %q, got:\n%s", want, help)
		}
	}
}

// --automatic-memory-requests is written alone, shown by `get` with what it
// means, refused outside its vocabulary before anything is sent, and reported
// when a platform that predates it did not store it (ankra-jkb3it.4).
func TestRunOrgCISettings_AutomaticMemoryRequests(t *testing.T) {
	for memoryRequests, wantLine := range map[string]string{
		client.CIAutomaticMemoryRequestsOff:    "Memory requests:         off (a step requests the memory it declares)\n",
		client.CIAutomaticMemoryRequestsShadow: "Memory requests:         shadow (as off; the request on would make is recorded)\n",
		client.CIAutomaticMemoryRequestsOn: "Memory requests:         on (a step requests what its recent runs used, " +
			"with its limit as declared)\n",
	} {
		stored := defaultCISettings()
		stored.AutomaticMemoryRequests = memoryRequests
		mock := &orgCISettingsMock{settings: stored}
		output, executeError := runOrgCISettings(t, mock,
			"org", "ci-settings", "set", "--automatic-memory-requests", memoryRequests)
		if executeError != nil || !strings.Contains(output, wantLine) {
			t.Errorf("%s: error = %v, want %q in:\n%s", memoryRequests, executeError, wantLine, output)
		}
		if len(mock.updateSeen) != 1 || len(mock.updateSeen[0]) != 1 ||
			mock.updateSeen[0]["ci_automatic_memory_requests"] != memoryRequests {
			t.Errorf("%s: wrote %v, want the memory requests alone", memoryRequests, mock.updateSeen)
		}
	}

	unstored := &orgCISettingsMock{settings: defaultCISettings()}
	output, unstoredError := runOrgCISettings(t, unstored,
		"org", "ci-settings", "set", "--automatic-memory-requests", "on", "--max-parallel-runs", "12")
	if unstoredError == nil ||
		!strings.Contains(unstoredError.Error(), "the platform did not store --automatic-memory-requests on") {
		t.Errorf("error = %v, want the unstored flag named", unstoredError)
	}
	if strings.Contains(output, "Memory requests:") {
		t.Errorf("a value the platform did not store must not be shown:\n%s", output)
	}

	unknown := &orgCISettingsMock{settings: defaultCISettings()}
	_, usageError := runOrgCISettings(t, unknown, "org", "ci-settings", "set", "--automatic-memory-requests", "auto")
	if usageError == nil || exitCodeFor(usageError) != exitUsage ||
		!strings.Contains(usageError.Error(), "--automatic-memory-requests must be off, shadow or on") {
		t.Errorf("error = %v, want a usage error naming the vocabulary", usageError)
	}
	if len(unknown.updateSeen) != 0 {
		t.Errorf("expected no write, got %v", unknown.updateSeen)
	}
}

// runOrgCISettingsSplit runs the command with stdout and stderr kept apart,
// for the lines that must go to one and not the other.
func runOrgCISettingsSplit(t *testing.T, mock *orgCISettingsMock, args ...string) (string, string, error) {
	t.Helper()
	setMockClient(t, mock)
	resetOrgCISettingsFlags(t)
	standardOutput := new(bytes.Buffer)
	standardError := new(bytes.Buffer)
	rootCmd.SetOut(standardOutput)
	rootCmd.SetErr(standardError)
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
	})
	rootCmd.SetArgs(args)
	executeError := rootCmd.Execute()
	return standardOutput.String(), standardError.String(), executeError
}

// stepPlacementSettingsWith answers step placement on with the given members
// reported as taking no part in it.
func stepPlacementSettingsWith(members ...client.CIStepPlacementIneligibleMember) client.OrganisationCISettings {
	settings := defaultCISettings()
	settings.StepPlacement = client.CIStepPlacementOn
	reported := append([]client.CIStepPlacementIneligibleMember{}, members...)
	settings.StepPlacementIneligibleMembers = &reported
	return settings
}

const sharedWorkspacesMemberLine = "  ci-hetzner-fsn1: not used by step placement, its step workspaces are off, " +
	"so runs that start there keep every step there, and no step moves to it. " +
	"Fix: ankra cluster agent ci set --step-workspaces on --cluster ci-hetzner-fsn1\n"

// The 2026-12-16 ticket: placement on, one pool member with step workspaces
// off. `get` names that member under the Step placement line, with the fix,
// and says why for every other reason the platform reports.
func TestRunOrgCISettingsGet_NamesTheMembersStepPlacementCannotUse(t *testing.T) {
	mock := &orgCISettingsMock{settings: stepPlacementSettingsWith(
		client.CIStepPlacementIneligibleMember{ClusterID: "c1", ClusterName: "ci-hetzner-fsn1",
			Reason: client.CIStepPlacementIneligibleStepWorkspacesOff},
		client.CIStepPlacementIneligibleMember{ClusterID: "c2", ClusterName: "ci-old",
			Reason: client.CIStepPlacementIneligibleAgentWithoutStepWorkspaces},
		client.CIStepPlacementIneligibleMember{ClusterID: "c3", ClusterName: "ci-bare",
			Reason: client.CIStepPlacementIneligibleNoAgent},
		client.CIStepPlacementIneligibleMember{ClusterID: "c4", ClusterName: "ci-unread",
			Reason: client.CIStepPlacementIneligibleUnknown},
		client.CIStepPlacementIneligibleMember{ClusterID: "c5", ClusterName: "ci-later",
			Reason: "a_later_reason"},
	)}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	placementLine := "Step placement:          on (a later step with no room on its run's member " +
		"goes to another CI pool member)\n"
	if !strings.Contains(output, placementLine+sharedWorkspacesMemberLine) {
		t.Errorf("the member with step workspaces off must follow the Step placement line, with its fix:\n%s",
			output)
	}
	for _, wantLine := range []string{
		"  ci-old: not used by step placement, its agent does not run per-step workspaces, so runs that start " +
			"there keep every step there, and no step moves to it. Upgrade the agent first\n",
		"  ci-bare: not used by step placement, it has no agent\n",
		"  ci-unread: not known to be used by step placement, its step workspaces could not be read\n",
		"  ci-later: not used by step placement (a_later_reason)\n",
	} {
		if !strings.Contains(output, wantLine) {
			t.Errorf("get output must show %q:\n%s", wantLine, output)
		}
	}
	if strings.Count(output, "--step-workspaces on") != 1 {
		t.Errorf("only step_workspaces_off has a one-command fix:\n%s", output)
	}

	jsonOutput, jsonError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
	if jsonError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", jsonError, jsonOutput)
	}
	var decoded struct {
		Members []client.CIStepPlacementIneligibleMember `json:"ci_step_placement_ineligible_members"`
	}
	if decodeError := json.Unmarshal([]byte(jsonOutput), &decoded); decodeError != nil {
		t.Fatalf("-o json must stay parseable: %v\n%s", decodeError, jsonOutput)
	}
	if len(decoded.Members) != 5 || decoded.Members[0].ClusterName != "ci-hetzner-fsn1" ||
		decoded.Members[0].Reason != client.CIStepPlacementIneligibleStepWorkspacesOff {
		t.Errorf("-o json must carry the members as the platform returned them: %s", jsonOutput)
	}

	yamlOutput, yamlError := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "yaml")
	if yamlError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", yamlError, yamlOutput)
	}
	if !strings.Contains(yamlOutput, "ci_step_placement_ineligible_members:") ||
		!strings.Contains(yamlOutput, "reason: step_workspaces_off") {
		t.Errorf("-o yaml must carry the members: %s", yamlOutput)
	}
}

// Every member taking part prints nothing under the line, and -o json keeps
// the empty list: the platform said every member takes part.
func TestRunOrgCISettingsGet_PrintsNothingWhenEveryMemberTakesPart(t *testing.T) {
	mock := &orgCISettingsMock{settings: stepPlacementSettingsWith()}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if strings.Contains(output, "not used by step placement") {
		t.Errorf("no member is reported, so none may be named:\n%s", output)
	}
	jsonOutput, _ := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
	if !strings.Contains(jsonOutput, `"ci_step_placement_ineligible_members": []`) {
		t.Errorf("-o json must keep the empty list the platform sent: %s", jsonOutput)
	}
}

// A platform that predates the field says nothing about the members: `get`
// prints nothing extra and -o json leaves the key out, rather than claiming
// every member takes part.
func TestRunOrgCISettingsGet_OlderPlatformClaimsNothingAboutTheMembers(t *testing.T) {
	settings := defaultCISettings()
	settings.StepPlacement = client.CIStepPlacementOn
	mock := &orgCISettingsMock{settings: settings}
	output, executeError := runOrgCISettings(t, mock, "org", "ci-settings", "get")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if strings.Contains(output, "step placement,") || strings.Contains(output, "--step-workspaces") {
		t.Errorf("an older platform must print no member line:\n%s", output)
	}
	jsonOutput, _ := runOrgCISettings(t, mock, "org", "ci-settings", "get", "-o", "json")
	if strings.Contains(jsonOutput, "ci_step_placement_ineligible_members") {
		t.Errorf("an unreported list must be absent, not invented: %s", jsonOutput)
	}
}

// `set --step-placement on|shadow` names the members it leaves out on stderr
// after the write, under -o json too, where stdout stays parseable. A write
// that does not turn placement on, or sets it off, says nothing.
func TestRunOrgCISettingsSet_WarnsOnStderrAboutTheMembersStepPlacementCannotUse(t *testing.T) {
	member := client.CIStepPlacementIneligibleMember{ClusterID: "c1", ClusterName: "ci-hetzner-fsn1",
		Reason: client.CIStepPlacementIneligibleStepWorkspacesOff}
	for _, placement := range []string{client.CIStepPlacementOn, client.CIStepPlacementShadow} {
		for name, outputArgs := range map[string][]string{"text": nil, "json": {"-o", "json"}} {
			t.Run(placement+" "+name, func(t *testing.T) {
				settings := stepPlacementSettingsWith(member)
				settings.StepPlacement = placement
				mock := &orgCISettingsMock{settings: settings}
				args := append([]string{"org", "ci-settings", "set", "--step-placement", placement}, outputArgs...)
				standardOutput, standardError, executeError := runOrgCISettingsSplit(t, mock, args...)
				if executeError != nil {
					t.Fatalf("execute failed: %v\nstderr: %s", executeError, standardError)
				}
				if !strings.Contains(standardError, "Step placement cannot use every CI pool member:\n"+
					sharedWorkspacesMemberLine) {
					t.Errorf("stderr must name the member and its fix:\n%s", standardError)
				}
				if strings.Contains(standardOutput, "not used by step placement") {
					t.Errorf("the member must be named once, on stderr, not on stdout:\n%s", standardOutput)
				}
				if name == "json" {
					var decoded map[string]any
					if decodeError := json.Unmarshal([]byte(standardOutput), &decoded); decodeError != nil {
						t.Fatalf("-o json must stay parseable: %v\n%s", decodeError, standardOutput)
					}
				}
			})
		}
	}

	for name, args := range map[string][]string{
		"placement off":         {"--step-placement", "off"},
		"placement not written": {"--max-parallel-runs", "6"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &orgCISettingsMock{settings: stepPlacementSettingsWith(member)}
			_, standardError, executeError := runOrgCISettingsSplit(t, mock,
				append([]string{"org", "ci-settings", "set"}, args...)...)
			if executeError != nil {
				t.Fatalf("execute failed: %v\nstderr: %s", executeError, standardError)
			}
			if strings.Contains(standardError, "Step placement cannot use") {
				t.Errorf("only a write turning placement on or shadow warns:\n%s", standardError)
			}
		})
	}
}
