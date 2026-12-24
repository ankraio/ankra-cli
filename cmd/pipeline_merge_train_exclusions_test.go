package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"ankra/internal/client"
)

// pipelineTrainStoredExclusions answers a settings write as a platform that has
// the exclusions and the stale green rule does: both lists always, a nil bound
// while there is none, and the rule.
func pipelineTrainStoredExclusions(paths []string, labels []string, maxChangedFiles *int,
	staleGreen string) *client.PipelineMergeTrainSettings {
	return &client.PipelineMergeTrainSettings{Enabled: true, MaxCars: 1, AutoAdmit: "on",
		AutoAdmitExcludedPaths: &paths, AutoAdmitExcludedLabels: &labels, AutoAdmitMaxChangedFiles: maxChangedFiles,
		AutoAdmitStaleGreen: staleGreen}
}

func pipelineTrainNothingExcluded() *client.PipelineMergeTrainSettings {
	return pipelineTrainStoredExclusions([]string{}, []string{}, nil, "hold")
}

func TestPipelineTrainEnableSendsAnExclusionOnlyWhenNamed(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: pipelineTrainNothingExcluded()}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	if mock.settingsRequest.AutoAdmitExcludedPaths != nil || mock.settingsRequest.AutoAdmitExcludedLabels != nil ||
		mock.settingsRequest.AutoAdmitMaxChangedFiles != nil || mock.settingsRequest.AutoAdmitStaleGreen != nil {
		t.Fatalf("an enable naming none keeps all four, got %+v", mock.settingsRequest)
	}

	assertOnlyNamed := func(name string, namedFields int) {
		t.Helper()
		request := mock.settingsRequest
		sent := 0
		for _, isSent := range []bool{request.AutoAdmitExcludedPaths != nil, request.AutoAdmitExcludedLabels != nil,
			request.AutoAdmitMaxChangedFiles != nil, request.AutoAdmitStaleGreen != nil} {
			if isSent {
				sent++
			}
		}
		if sent != namedFields || request.AutoAdmit != nil || request.AutoAdmitCriterion != nil ||
			request.AutoAdmitProtectedPaths != nil || request.MaxCars != nil ||
			request.InfrastructureRecovery != nil || request.TrustedHeadRun != nil {
			t.Fatalf("%s sent something it did not name: %+v", name, request)
		}
	}

	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-excluded-paths",
		" src/signIn/** ,!src/signIn/docs/**", "--auto-admit-excluded-paths", "deploy/**", "--repository",
		testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable with excluded paths: %v", runError)
	}
	paths := mock.settingsRequest.AutoAdmitExcludedPaths
	if paths == nil || strings.Join(*paths, "|") != "src/signIn/**|!src/signIn/docs/**|deploy/**" {
		t.Fatalf("paths sent %v: want them trimmed and in order", paths)
	}
	assertOnlyNamed("--auto-admit-excluded-paths", 1)

	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-excluded-labels",
		" Security ,needs-review", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable with excluded labels: %v", runError)
	}
	labels := mock.settingsRequest.AutoAdmitExcludedLabels
	if labels == nil || strings.Join(*labels, "|") != "Security|needs-review" {
		t.Fatalf("labels sent %v: want them trimmed, in order and as typed", labels)
	}
	assertOnlyNamed("--auto-admit-excluded-labels", 1)

	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-max-changed-files", "40",
		"--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable with a bound: %v", runError)
	}
	bound := mock.settingsRequest.AutoAdmitMaxChangedFiles
	if bound == nil || *bound == nil || **bound != 40 {
		t.Fatalf("bound sent %v, want 40", bound)
	}
	assertOnlyNamed("--auto-admit-max-changed-files", 1)

	for named, want := range map[string]string{"hold": "hold", " Admit ": "admit", "ADMIT": "admit"} {
		if _, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-stale-green", named,
			"--repository", testPipelineRepositoryID); runError != nil {
			t.Fatalf("enable --auto-admit-stale-green %q: %v", named, runError)
		}
		if got := mock.settingsRequest.AutoAdmitStaleGreen; got == nil || *got != want {
			t.Fatalf("--auto-admit-stale-green %q sent %v, want %q", named, got, want)
		}
		assertOnlyNamed("--auto-admit-stale-green", 1)
	}

	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-excluded-paths", "deploy/**",
		"--auto-admit-excluded-labels", "security", "--auto-admit-max-changed-files", "100",
		"--auto-admit-stale-green", "admit", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable naming all four: %v", runError)
	}
	assertOnlyNamed("all four", 4)
}

func TestPipelineTrainEnableNoneFlagsClearEachExclusion(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: pipelineTrainNothingExcluded()}

	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-excluded-paths-none", "--repository",
		testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable --auto-admit-excluded-paths-none: %v", runError)
	}
	paths := mock.settingsRequest.AutoAdmitExcludedPaths
	if paths == nil || *paths == nil || len(*paths) != 0 {
		t.Fatalf("the none flag must send [], a pointer to an empty slice, got %v", paths)
	}
	if mock.settingsRequest.AutoAdmitExcludedLabels != nil || mock.settingsRequest.AutoAdmitMaxChangedFiles != nil {
		t.Fatalf("clearing the paths cleared something else: %+v", mock.settingsRequest)
	}

	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-excluded-labels-none", "--repository",
		testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable --auto-admit-excluded-labels-none: %v", runError)
	}
	labels := mock.settingsRequest.AutoAdmitExcludedLabels
	if labels == nil || *labels == nil || len(*labels) != 0 {
		t.Fatalf("the none flag must send [], a pointer to an empty slice, got %v", labels)
	}
	if mock.settingsRequest.AutoAdmitExcludedPaths != nil || mock.settingsRequest.AutoAdmitMaxChangedFiles != nil {
		t.Fatalf("clearing the labels cleared something else: %+v", mock.settingsRequest)
	}

	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-max-changed-files-none",
		"--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("enable --auto-admit-max-changed-files-none: %v", runError)
	}
	bound := mock.settingsRequest.AutoAdmitMaxChangedFiles
	if bound == nil || *bound != nil {
		t.Fatalf("the none flag must send null, a pointer to a nil bound, got %v", bound)
	}
	encoded, encodeError := json.Marshal(mock.settingsRequest)
	if encodeError != nil {
		t.Fatalf("encode: %v", encodeError)
	}
	if string(encoded) != `{"enabled":true,"auto_admit_max_changed_files":null}` {
		t.Fatalf("the platform refuses 0, so removing the bound is null and nothing else: %s", encoded)
	}
}

func TestPipelineTrainEnableRefusesBadExclusionsAndSendsNothing(t *testing.T) {
	tooManyPaths := strings.TrimSuffix(strings.Repeat("a/**,", 51), ",")
	tooManyLabels := strings.TrimSuffix(strings.Repeat("label,", 21), ",")
	cases := map[string][]string{
		"an empty paths value":       {"--auto-admit-excluded-paths", ""},
		"an empty pattern":           {"--auto-admit-excluded-paths", "deploy/**,,alembic/**"},
		"a trailing comma":           {"--auto-admit-excluded-paths", "deploy/**,"},
		"a blank pattern":            {"--auto-admit-excluded-paths", "deploy/**, "},
		"only an exclusion mark":     {"--auto-admit-excluded-paths", "!"},
		"51 patterns":                {"--auto-admit-excluded-paths", tooManyPaths},
		"a pattern of 257":           {"--auto-admit-excluded-paths", strings.Repeat("a", 257)},
		"paths and none":             {"--auto-admit-excluded-paths", "a", "--auto-admit-excluded-paths-none"},
		"an empty labels value":      {"--auto-admit-excluded-labels", ""},
		"an empty label":             {"--auto-admit-excluded-labels", "security,,docs"},
		"a blank label":              {"--auto-admit-excluded-labels", "security, "},
		"21 labels":                  {"--auto-admit-excluded-labels", tooManyLabels},
		"a label of 51":              {"--auto-admit-excluded-labels", strings.Repeat("a", 51)},
		"labels and none":            {"--auto-admit-excluded-labels", "a", "--auto-admit-excluded-labels-none"},
		"a bound of 0":               {"--auto-admit-max-changed-files", "0"},
		"a bound below 0":            {"--auto-admit-max-changed-files=-1"},
		"a bound above the limit":    {"--auto-admit-max-changed-files", "100001"},
		"a bound and none":           {"--auto-admit-max-changed-files", "40", "--auto-admit-max-changed-files-none"},
		"an empty stale green rule":  {"--auto-admit-stale-green", ""},
		"an unknown stale green":     {"--auto-admit-stale-green", "always"},
		"a mode as stale green rule": {"--auto-admit-stale-green", "on"},
	}
	for name, flags := range cases {
		t.Run(name, func(t *testing.T) {
			mock := &pipelineTrainMock{}
			arguments := append([]string{"enable", "--repository", testPipelineRepositoryID}, flags...)
			_, runError := runPipelineTrainCommand(t, mock, arguments...)
			if runError == nil || exitCodeFor(runError) != exitUsage {
				t.Fatalf("want a usage error, got %v", runError)
			}
			if mock.settingsRequest != nil {
				t.Fatalf("sent %+v", mock.settingsRequest)
			}
		})
	}
}

func TestPipelineTrainEnableRefusalsNameTheWayOut(t *testing.T) {
	cases := map[string]struct {
		flags []string
		want  string
	}{
		"an empty paths value":  {flags: []string{"--auto-admit-excluded-paths", ""}, want: "--auto-admit-excluded-paths-none"},
		"an empty labels value": {flags: []string{"--auto-admit-excluded-labels", ""}, want: "--auto-admit-excluded-labels-none"},
		"a bound of 0": {flags: []string{"--auto-admit-max-changed-files", "0"},
			want: "--auto-admit-max-changed-files-none"},
		"an unknown stale green rule": {flags: []string{"--auto-admit-stale-green", "always"}, want: "hold or admit"},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			arguments := append([]string{"enable", "--repository", testPipelineRepositoryID}, testCase.flags...)
			_, runError := runPipelineTrainCommand(t, &pipelineTrainMock{}, arguments...)
			if runError == nil || !strings.Contains(runError.Error(), testCase.want) {
				t.Fatalf("the refusal does not name %q: %v", testCase.want, runError)
			}
		})
	}
}

func TestPipelineTrainEnableAcceptsTheExclusionLimitsThePlatformAccepts(t *testing.T) {
	cases := map[string][]string{
		"50 patterns":          {"--auto-admit-excluded-paths", strings.TrimSuffix(strings.Repeat("a/**,", 50), ",")},
		"a pattern of 256":     {"--auto-admit-excluded-paths", strings.Repeat("a", 256)},
		"20 labels":            {"--auto-admit-excluded-labels", strings.TrimSuffix(strings.Repeat("label,", 20), ",")},
		"a label of 50":        {"--auto-admit-excluded-labels", strings.Repeat("a", 50)},
		"the smallest bound":   {"--auto-admit-max-changed-files", "1"},
		"the largest bound":    {"--auto-admit-max-changed-files", "100000"},
		"a label with a colon": {"--auto-admit-excluded-labels", "area:auth"},
	}
	for name, flags := range cases {
		t.Run(name, func(t *testing.T) {
			bound := 1
			mock := &pipelineTrainMock{settingsAnswer: pipelineTrainStoredExclusions([]string{"a"}, []string{"a"},
				&bound, "hold")}
			arguments := append([]string{"enable", "--repository", testPipelineRepositoryID}, flags...)
			if _, runError := runPipelineTrainCommand(t, mock, arguments...); runError != nil {
				t.Fatalf("%v", runError)
			}
			if mock.settingsRequest == nil {
				t.Fatal("nothing was sent")
			}
		})
	}
}

func TestPipelineTrainListShowsTheExclusionsAndTheStaleGreenRule(t *testing.T) {
	bound := 40
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings: *pipelineTrainStoredExclusions([]string{"src/signIn/**", "deploy/**"},
			[]string{"security", "needs-review"}, &bound, "admit"),
	}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	for _, want := range []string{
		"Excluded paths (auto-admit never adds a pull request that changes one): src/signIn/**, deploy/**\n",
		"Excluded labels (a pull request that carries one stays out of the train): security, needs-review\n",
		"Changed files bound: 40; auto-admit never adds a pull request that changes more files.",
		"Stale green: admit; a pull request whose own run passed more than 24 hours ago is added anyway",
		"its car tests it merged onto the base branch",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("output lacks %q:\n%s", want, output)
		}
	}

	jsonOutput, jsonError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID,
		"-o", "json")
	if jsonError != nil {
		t.Fatalf("list -o json: %v", jsonError)
	}
	var document struct {
		Settings map[string]any `json:"settings"`
	}
	if decodeError := json.Unmarshal([]byte(jsonOutput), &document); decodeError != nil {
		t.Fatalf("list -o json is not parseable: %v\n%s", decodeError, jsonOutput)
	}
	if document.Settings["auto_admit_max_changed_files"] != float64(40) ||
		document.Settings["auto_admit_stale_green"] != "admit" {
		t.Fatalf("settings = %v", document.Settings)
	}
	if paths, isList := document.Settings["auto_admit_excluded_paths"].([]any); !isList || len(paths) != 2 {
		t.Fatalf("auto_admit_excluded_paths = %v", document.Settings["auto_admit_excluded_paths"])
	}
	if labels, isList := document.Settings["auto_admit_excluded_labels"].([]any); !isList || len(labels) != 2 {
		t.Fatalf("auto_admit_excluded_labels = %v", document.Settings["auto_admit_excluded_labels"])
	}
	for _, kept := range []string{"enabled", "max_cars", "auto_admit"} {
		if _, isThere := document.Settings[kept]; !isThere {
			t.Fatalf("-o json lost the existing key %q: %v", kept, document.Settings)
		}
	}

	yamlOutput, yamlError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID,
		"-o", "yaml")
	if yamlError != nil {
		t.Fatalf("list -o yaml: %v", yamlError)
	}
	for _, want := range []string{"auto_admit_excluded_paths:", "- src/signIn/**", "auto_admit_excluded_labels:",
		"- needs-review", "auto_admit_max_changed_files: 40", "auto_admit_stale_green: admit"} {
		if !strings.Contains(yamlOutput, want) {
			t.Fatalf("yaml output lacks %q:\n%s", want, yamlOutput)
		}
	}
}

func TestPipelineTrainListStaysShortWhenNothingIsExcluded(t *testing.T) {
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{Settings: *pipelineTrainNothingExcluded()}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	for _, reject := range []string{"Excluded paths", "Excluded labels", "Changed files bound", "Stale green"} {
		if strings.Contains(output, reject) {
			t.Fatalf("a repository that excludes nothing and holds a stale green says nothing of %q:\n%s", reject,
				output)
		}
	}
	jsonOutput, jsonError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID,
		"-o", "json")
	if jsonError != nil {
		t.Fatalf("list -o json: %v", jsonError)
	}
	for _, want := range []string{`"auto_admit_excluded_paths": []`, `"auto_admit_excluded_labels": []`,
		`"auto_admit_stale_green": "hold"`} {
		if !strings.Contains(jsonOutput, want) {
			t.Fatalf("-o json lacks %s, which reads as an older platform:\n%s", want, jsonOutput)
		}
	}
	if strings.Contains(jsonOutput, "auto_admit_max_changed_files") {
		t.Fatalf("-o json names a bound the repository does not have:\n%s", jsonOutput)
	}
	yamlOutput, yamlError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID,
		"-o", "yaml")
	if yamlError != nil {
		t.Fatalf("list -o yaml: %v", yamlError)
	}
	for _, want := range []string{"auto_admit_excluded_paths: []", "auto_admit_excluded_labels: []",
		"auto_admit_stale_green: hold"} {
		if !strings.Contains(yamlOutput, want) {
			t.Fatalf("-o yaml lacks %q:\n%s", want, yamlOutput)
		}
	}
}

func TestPipelineTrainListClaimsNothingOnAPlatformWithoutTheExclusions(t *testing.T) {
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings: *pipelineTrainStoredRule("on", "green", pipelineTrainDefaultPaths, true),
	}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	for _, reject := range []string{"Excluded paths", "Excluded labels", "Changed files bound", "Stale green"} {
		if strings.Contains(output, reject) {
			t.Fatalf("a platform that sent none of them is not described:\n%s", output)
		}
	}
	jsonOutput, jsonError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID,
		"-o", "json")
	if jsonError != nil {
		t.Fatalf("list -o json: %v", jsonError)
	}
	for _, reject := range []string{"auto_admit_excluded_paths", "auto_admit_excluded_labels",
		"auto_admit_max_changed_files", "auto_admit_stale_green"} {
		if strings.Contains(jsonOutput, reject) {
			t.Fatalf("-o json invented %q:\n%s", reject, jsonOutput)
		}
	}
}

func TestPipelineTrainListShowsWhyAutoAdmitLeftAPullRequestOut(t *testing.T) {
	details := map[string]string{
		"excluded_path": "it changes src/signIn/form.tsx, a path auto-admit leaves to a person: add it with " +
			"ankra pipeline train add",
		"excluded_label": "it carries the security label, which auto-admit leaves to a person: add it with ankra " +
			"pipeline train add",
		"excluded_size": "it changes 212 files, more than the 40 auto-admit takes: add it with ankra pipeline " +
			"train add",
		"held":             "it carries the ankra:hold label until 2026-12-10: waiting for the security review",
		"held_unexplained": "it carries the ankra:hold label with no Hold-reason or no Hold-until line",
		"held_expired":     "its Hold-until date 2026-11-20 has passed",
	}
	outcomes := []string{"excluded_path", "excluded_label", "excluded_size", "held", "held_unexplained",
		"held_expired"}
	decisions := make([]client.PipelineMergeTrainAdmissionDecision, 0, len(outcomes))
	for index, outcome := range outcomes {
		detail := details[outcome]
		decisions = append(decisions, client.PipelineMergeTrainAdmissionDecision{PullRequestNumber: int64(60 + index),
			HeadSHA: strings.Repeat("b", 40), Mode: "on", Outcome: outcome, Detail: &detail,
			DecidedAt: "2026-12-01T09:00:00Z"})
	}
	mock := &pipelineTrainMock{train: &client.PipelineMergeTrain{
		Settings:           *pipelineTrainNothingExcluded(),
		AutoAdmitDecisions: decisions,
	}}
	output, runError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	for index, outcome := range outcomes {
		for _, want := range []string{outcome, details[outcome], fmt.Sprintf("#%d", 60+index)} {
			if !strings.Contains(output, want) {
				t.Fatalf("output lacks %q for %s:\n%s", want, outcome, output)
			}
		}
	}

	jsonOutput, jsonError := runPipelineTrainCommand(t, mock, "list", "--repository", testPipelineRepositoryID,
		"-o", "json")
	if jsonError != nil {
		t.Fatalf("list -o json: %v", jsonError)
	}
	for _, outcome := range outcomes {
		if !strings.Contains(jsonOutput, `"outcome": "`+outcome+`"`) {
			t.Fatalf("-o json lacks the %s decision:\n%s", outcome, jsonOutput)
		}
	}
}

func TestPipelineTrainEnableSaysWhatItStoredEvenWhenThatIsNothing(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: pipelineTrainNothingExcluded()}
	cases := map[string]struct {
		flags []string
		want  string
	}{
		"cleared paths":  {flags: []string{"--auto-admit-excluded-paths-none"}, want: "Excluded paths: none."},
		"cleared labels": {flags: []string{"--auto-admit-excluded-labels-none"}, want: "Excluded labels: none."},
		"a removed bound": {flags: []string{"--auto-admit-max-changed-files-none"},
			want: "Changed files bound: none; auto-admit takes a pull request of any size."},
		"hold": {flags: []string{"--auto-admit-stale-green", "hold"},
			want: "Stale green: hold; a pull request whose own run passed more than 24 hours ago stays out until a " +
				"newer run passes."},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			arguments := append([]string{"enable", "--repository", testPipelineRepositoryID}, testCase.flags...)
			output, runError := runPipelineTrainCommand(t, mock, arguments...)
			if runError != nil {
				t.Fatalf("enable: %v", runError)
			}
			if !strings.Contains(output, testCase.want) {
				t.Fatalf("output lacks %q:\n%s", testCase.want, output)
			}
		})
	}

	notNaming, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	for _, reject := range []string{"Excluded paths", "Excluded labels", "Changed files bound", "Stale green"} {
		if strings.Contains(notNaming, reject) {
			t.Fatalf("an enable naming none says nothing of %q:\n%s", reject, notNaming)
		}
	}
}

func TestPipelineTrainEnableSaysTheExclusionsItStored(t *testing.T) {
	bound := 40
	mock := &pipelineTrainMock{settingsAnswer: pipelineTrainStoredExclusions([]string{"deploy/**"},
		[]string{"security"}, &bound, "admit")}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-excluded-paths", "deploy/**",
		"--auto-admit-excluded-labels", "security", "--auto-admit-max-changed-files", "40",
		"--auto-admit-stale-green", "admit", "--repository", testPipelineRepositoryID)
	if runError != nil {
		t.Fatalf("enable: %v", runError)
	}
	for _, want := range []string{"changes one): deploy/**", "stays out of the train): security", "Changed files bound: 40",
		"Stale green: admit"} {
		if !strings.Contains(output, want) {
			t.Fatalf("output lacks %q:\n%s", want, output)
		}
	}
}

func TestPipelineTrainEnableFailsWhenThePlatformDidNotStoreAnExclusion(t *testing.T) {
	predates := func() *client.PipelineMergeTrainSettings {
		return pipelineTrainStoredRule("on", "green", pipelineTrainDefaultPaths, true)
	}
	cases := map[string]struct {
		flags []string
		want  string
	}{
		"excluded paths":  {flags: []string{"--auto-admit-excluded-paths", "a"}, want: "did not store the auto-admit exclusions"},
		"no paths":        {flags: []string{"--auto-admit-excluded-paths-none"}, want: "did not store the auto-admit exclusions"},
		"excluded labels": {flags: []string{"--auto-admit-excluded-labels", "a"}, want: "did not store the auto-admit exclusions"},
		"no labels":       {flags: []string{"--auto-admit-excluded-labels-none"}, want: "did not store the auto-admit exclusions"},
		"a bound":         {flags: []string{"--auto-admit-max-changed-files", "40"}, want: "did not store the auto-admit exclusions"},
		"no bound":        {flags: []string{"--auto-admit-max-changed-files-none"}, want: "did not store the auto-admit exclusions"},
		"admit":           {flags: []string{"--auto-admit-stale-green", "admit"}, want: "did not store --auto-admit-stale-green admit"},
		"hold":            {flags: []string{"--auto-admit-stale-green", "hold"}, want: "did not store --auto-admit-stale-green hold"},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			mock := &pipelineTrainMock{settingsAnswer: predates()}
			arguments := append([]string{"enable", "--repository", testPipelineRepositoryID}, testCase.flags...)
			output, runError := runPipelineTrainCommand(t, mock, arguments...)
			if runError == nil || !strings.Contains(runError.Error(), testCase.want) {
				t.Fatalf("want %q, got %v", testCase.want, runError)
			}
			if exitCodeFor(runError) != exitError {
				t.Fatalf("exit code = %d, want %d", exitCodeFor(runError), exitError)
			}
			for _, reject := range []string{"Excluded paths", "Excluded labels", "Changed files bound", "Stale green"} {
				if strings.Contains(output, reject) {
					t.Fatalf("output describes %q, which the platform never stored:\n%s", reject, output)
				}
			}
			if !strings.Contains(output, "Auto-admit criterion: green") {
				t.Fatalf("what the platform did store is still reported:\n%s", output)
			}

			jsonOutput, jsonError := runPipelineTrainCommand(t, mock, append(arguments, "-o", "json")...)
			if jsonError == nil || !strings.Contains(jsonError.Error(), testCase.want) {
				t.Fatalf("-o json: want %q, got %v", testCase.want, jsonError)
			}
			var document map[string]any
			if decodeError := json.NewDecoder(strings.NewReader(jsonOutput)).Decode(&document); decodeError != nil {
				t.Fatalf("-o json is not parseable: %v\n%s", decodeError, jsonOutput)
			}
			if document["auto_admit"] != "on" {
				t.Fatalf("-o json lost what the platform did store: %v", document)
			}
		})
	}

	mock := &pipelineTrainMock{settingsAnswer: predates()}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("an enable naming none is not refused on an older platform: %v", runError)
	}
}

// A platform with the exclusions and without the stale green rule stores the
// one and not the other, and the write says which.
func TestPipelineTrainEnableTellsAStoredExclusionFromAnUnstoredStaleGreenRule(t *testing.T) {
	answer := pipelineTrainStoredExclusions([]string{"deploy/**"}, []string{}, nil, "")
	mock := &pipelineTrainMock{settingsAnswer: answer}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-excluded-paths", "deploy/**",
		"--auto-admit-stale-green", "admit", "--repository", testPipelineRepositoryID)
	if runError == nil || !strings.Contains(runError.Error(), "did not store --auto-admit-stale-green admit") {
		t.Fatalf("want the stale green rule reported as not stored, got %v", runError)
	}
	if strings.Contains(runError.Error(), "auto-admit exclusions") {
		t.Fatalf("the exclusions were stored: %v", runError)
	}
	if !strings.Contains(output, "changes one): deploy/**") || strings.Contains(output, "Stale green") {
		t.Fatalf("output must say the stored paths and nothing of the rule:\n%s", output)
	}
}

// A bound the write removed reads null in the platform's answer, the same as a
// platform that never had one, so the lists beside it are what tells them apart.
func TestPipelineTrainEnableRemovingTheBoundIsStoredWhenTheListsAnswer(t *testing.T) {
	mock := &pipelineTrainMock{settingsAnswer: pipelineTrainNothingExcluded()}
	if _, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-max-changed-files-none",
		"--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("a removed bound on a platform that has the exclusions is not an error: %v", runError)
	}
}

func TestPipelineTrainEnableSurfacesThePlatformsExclusionRefusalInItsWords(t *testing.T) {
	sentence := "Merge train auto-admit's exclusions can only be changed by a human member, not a service account token."
	mock := &pipelineTrainMock{settingsError: errors.New(sentence)}
	output, runError := runPipelineTrainCommand(t, mock, "enable", "--auto-admit-excluded-labels", "security",
		"--repository", testPipelineRepositoryID)
	if runError == nil || runError.Error() != sentence {
		t.Fatalf("error = %v, want the platform's sentence as it reads", runError)
	}
	if strings.Contains(output, "The merge train is on") {
		t.Fatalf("a refused write is not reported as done:\n%s", output)
	}
}

func TestPipelineTrainStaleGreenSentenceNamesEachRule(t *testing.T) {
	cases := []struct {
		name    string
		rule    string
		isNamed bool
		want    string
	}{
		{name: "a platform that predates it", rule: "", isNamed: true, want: ""},
		{name: "hold on a read", rule: "hold", want: ""},
		{name: "hold on a write that named it", rule: "hold", isNamed: true, want: "Stale green: hold;"},
		{name: "admit on a read", rule: "admit", want: "Stale green: admit;"},
		{name: "a value this CLI does not know", rule: "later", want: "Stale green: later."},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			sentence := pipelineTrainStaleGreenSentence(client.PipelineMergeTrainSettings{
				AutoAdmitStaleGreen: testCase.rule}, testCase.isNamed)
			if testCase.want == "" && sentence != "" {
				t.Fatalf("want nothing said, got %q", sentence)
			}
			if !strings.HasPrefix(sentence, testCase.want) {
				t.Fatalf("sentence = %q, want it to start %q", sentence, testCase.want)
			}
		})
	}
}

func TestPipelineTrainDisableTakesNoExclusionOrStaleGreenRule(t *testing.T) {
	command := newPipelineTrainSettingsCommand("disable", "off", false)
	for _, name := range []string{"auto-admit-excluded-paths", "auto-admit-excluded-paths-none",
		"auto-admit-excluded-labels", "auto-admit-excluded-labels-none", "auto-admit-max-changed-files",
		"auto-admit-max-changed-files-none", "auto-admit-stale-green"} {
		if command.Flags().Lookup(name) != nil {
			t.Fatalf("disable takes no --%s: switching the train off stops admission anyway", name)
		}
	}
	mock := &pipelineTrainMock{}
	if _, runError := runPipelineTrainCommand(t, mock, "disable", "--repository", testPipelineRepositoryID); runError != nil {
		t.Fatalf("disable: %v", runError)
	}
	if mock.settingsRequest.Enabled || mock.settingsRequest.AutoAdmitExcludedPaths != nil ||
		mock.settingsRequest.AutoAdmitExcludedLabels != nil || mock.settingsRequest.AutoAdmitMaxChangedFiles != nil ||
		mock.settingsRequest.AutoAdmitStaleGreen != nil {
		t.Fatalf("settings request = %+v", mock.settingsRequest)
	}
}

func TestPipelineTrainHelpNamesTheExclusionsAndWhoMaySetThem(t *testing.T) {
	command := newPipelineTrainSettingsCommand("enable", "on", true)
	for _, want := range []string{"--auto-admit-excluded-paths <glob,...>", "--auto-admit-excluded-labels <label,...>",
		"--auto-admit-max-changed-files <n>", "--auto-admit-excluded-paths-none", "--auto-admit-excluded-labels-none",
		"--auto-admit-max-changed-files-none", "--auto-admit-stale-green hold|admit",
		"yourself with 'ankra pipeline train add'", "refused by 'add' too", "remove the label to add it",
		"excluded_path, excluded_label or excluded_size",
		"change an exclusion or set stale green to admit"} {
		if !strings.Contains(command.Long, want) {
			t.Errorf("enable help lacks %q", want)
		}
	}
	for _, name := range []string{"auto-admit-excluded-paths", "auto-admit-excluded-paths-none",
		"auto-admit-excluded-labels", "auto-admit-excluded-labels-none", "auto-admit-max-changed-files",
		"auto-admit-max-changed-files-none", "auto-admit-stale-green"} {
		if command.Flags().Lookup(name) == nil {
			t.Errorf("enable has no --%s", name)
		}
	}
	trainHelp := newPipelineTrainCommand().Long
	for _, want := range []string{"changes an excluded path", "excluded label", "'ankra pipeline train add'",
		"ankra:hold, needs-human or an excluded label", "hold_label", "Remove the label to add it"} {
		if !strings.Contains(trainHelp, want) {
			t.Errorf("train help lacks %q", want)
		}
	}
	addHelp := newPipelineTrainAddCommand().Long
	for _, want := range []string{"ankra:hold, needs-human", "refused, naming the label", "when it cannot, nothing changes"} {
		if !strings.Contains(addHelp, want) {
			t.Errorf("add help lacks %q", want)
		}
	}
}
