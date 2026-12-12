package cmd

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

// `ankra pipeline get` says whether each step started warm (CACHE), and
// --step prints why a cache did not restore (ankra-alhkef.4, PLA-900).
func TestPipelineRunDetailPrintsEachStepsCacheResult(t *testing.T) {
	var output bytes.Buffer
	printPipelineRunDetail(&output, client.PipelineRunDetail{
		PipelineRun: client.PipelineRun{RunNumber: 11, ID: "run-11", Status: "running"},
		Steps: []client.PipelineStep{
			{StepKey: "install", Status: "concluded", CacheResult: "restore_failed",
				Caches: []client.PipelineStepCache{{Path: "/workspace/.pnpm-store", Outcome: "failed"}}},
			{StepKey: "lint", Status: "concluded", CacheResult: "unknown"},
		},
	}, client.PipelineSelector{})
	rendered := output.String()
	if !strings.Contains(rendered, "CACHE") {
		t.Fatalf("the step table has no CACHE column:\n%s", rendered)
	}
	for _, line := range strings.Split(rendered, "\n") {
		if strings.Contains(line, "install") && !strings.Contains(line, "restore_failed") {
			t.Errorf("the install row does not say its restore failed: %q", line)
		}
		if strings.Contains(line, "lint") && strings.Contains(line, "unknown") {
			t.Errorf("a step with no cache report claims a cache answer: %q", line)
		}
	}
}

func TestPipelineStepCachesTableNamesWhyACacheDidNotRestore(t *testing.T) {
	detail := client.PipelineRunDetail{
		PipelineRun: client.PipelineRun{RunNumber: 12},
		Steps: []client.PipelineStep{
			{StepKey: "install", Attempt: 1, CacheResult: "restore_failed"},
			{StepKey: "install", Attempt: 2, CacheResult: "partial", Caches: []client.PipelineStepCache{
				{Path: "/workspace/.pnpm-store", Outcome: "failed", Reason: "download_failed",
					Error: "the download or extraction failed: HTTP 403", DurationMilliseconds: 1500},
				{Path: "/workspace/node_modules", Outcome: "hit", Reason: "none", Bytes: 3 << 20,
					Saved: true, SavedBytes: 2048},
			}},
		},
	}
	var output bytes.Buffer
	if printError := printPipelineStepCaches(&output, detail, "install"); printError != nil {
		t.Fatalf("printing: %v", printError)
	}
	rendered := output.String()
	for _, expected := range []string{
		"Caches of install (attempt 2): partial",
		"download_failed", "HTTP 403", "1.5s",
		"3.0 MiB", "yes (2.0 KiB)",
	} {
		if !strings.Contains(rendered, expected) {
			t.Errorf("output missing %q:\n%s", expected, rendered)
		}
	}

	var missing bytes.Buffer
	printError := printPipelineStepCaches(&missing, detail, "deploy")
	if printError == nil || exitCodeFor(printError) != exitUsage {
		t.Errorf("a step the run does not have is a usage error, got %v", printError)
	}
	var unreported bytes.Buffer
	detail.Steps = detail.Steps[:1]
	if printError := printPipelineStepCaches(&unreported, detail, "install"); printError != nil ||
		!strings.Contains(unreported.String(), "No per-cache report was recorded") {
		t.Errorf("a step without a report says so (%v):\n%s", printError, unreported.String())
	}
}

func TestFormatPipelineCacheBytes(t *testing.T) {
	for sizeBytes, expected := range map[int64]string{512: "512 B", 2048: "2.0 KiB", 5 << 30: "5.0 GiB"} {
		if formatted := formatPipelineCacheBytes(sizeBytes); formatted != expected {
			t.Errorf("formatPipelineCacheBytes(%d) = %q, want %q", sizeBytes, formatted, expected)
		}
	}
}

func TestPipelineRunDetailListsTheStepsAnsweredFromAnEarlierResult(t *testing.T) {
	runNumber, sourceNumber := int64(22300), int64(22243)
	otherRun := "go-test-enginekit"
	savedFirst, savedSecond := 5.3, 2.0
	sourceID := "5f3c0b64-6b9b-4f43-9a05-6d4d3d0e1c11"
	detail := client.PipelineRunDetail{
		PipelineRun: client.PipelineRun{RunNumber: 22300, ID: "run-22300", Status: "concluded"},
		Steps: []client.PipelineStep{
			{StepKey: "go-test-enginekit", Status: "concluded", ReusedFromRunID: &sourceID,
				ReusedFromRunNumber: &sourceNumber, ReusedFromStepKey: &otherRun, MinutesSaved: &savedFirst},
			{StepKey: "helm-lint", Status: "concluded", ReusedFromRunNumber: &runNumber, MinutesSaved: &savedSecond},
			{StepKey: "vet", Status: "concluded", ReusedFromRunNumber: &sourceNumber},
			{StepKey: "build", Status: "concluded"},
		},
	}
	var output bytes.Buffer
	printPipelineRunDetail(&output, detail, client.PipelineSelector{})
	rendered := output.String()
	for _, expected := range []string{
		"Reused results (these steps did not run):",
		"go-test-enginekit: from run #22243, saved 5.3 min",
		"helm-lint: from run #22300, saved 2.0 min",
		"vet: from run #22243, saving not measured",
		"Saved 7.3 min across 2 of 3 reused steps.",
	} {
		if !strings.Contains(rendered, expected) {
			t.Errorf("output missing %q:\n%s", expected, rendered)
		}
	}
	if strings.Contains(rendered, "build: from") {
		t.Errorf("a step that ran is not listed as reused:\n%s", rendered)
	}

	detail.Steps = detail.Steps[3:]
	var none bytes.Buffer
	printPipelineRunDetail(&none, detail, client.PipelineSelector{})
	if strings.Contains(none.String(), "Reused results") {
		t.Errorf("a run with no reused step prints no section:\n%s", none.String())
	}
}

func TestPipelineStepJSONCarriesTheReuseFieldsOnlyWhenReused(t *testing.T) {
	sourceNumber, saved := int64(22243), 5.3
	reused, marshalError := json.Marshal(client.PipelineStep{StepKey: "a", ReusedFromRunNumber: &sourceNumber,
		MinutesSaved: &saved})
	if marshalError != nil {
		t.Fatal(marshalError)
	}
	for _, expected := range []string{`"reused_from_run_number":22243`, `"minutes_saved":5.3`} {
		if !strings.Contains(string(reused), expected) {
			t.Errorf("expected %s in %s", expected, reused)
		}
	}
	ran, _ := json.Marshal(client.PipelineStep{StepKey: "a"})
	if strings.Contains(string(ran), "reused_from") || strings.Contains(string(ran), "minutes_saved") {
		t.Errorf("a step that ran carries no reuse fields, got %s", ran)
	}
}

func TestPipelineRunDetailListsTheCarProofDecisions(t *testing.T) {
	reason := "its scripts read what differs between a car and a push: scripts/x.sh runs a git history command"
	detail := client.PipelineRunDetail{
		PipelineRun: client.PipelineRun{RunNumber: 5, ID: "run-5", Status: "concluded"},
		Steps: []client.PipelineStep{
			{StepKey: "helm-lint", Status: "concluded", CarProof: &client.PipelineStepCarProof{Eligible: true}},
			{StepKey: "preflights", Status: "concluded", CarProof: &client.PipelineStepCarProof{Reason: &reason}},
			{StepKey: "build", Status: "concluded"},
		},
	}
	var output bytes.Buffer
	printPipelineRunDetail(&output, detail, client.PipelineSelector{})
	rendered := output.String()
	for _, expected := range []string{"Car proof", "helm-lint: would reuse", "preflights: refused: its scripts read"} {
		if !strings.Contains(rendered, expected) {
			t.Errorf("output missing %q:\n%s", expected, rendered)
		}
	}
	for _, line := range strings.Split(rendered, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "build:") {
			t.Errorf("a step with no decision is not listed, got %q in:\n%s", line, rendered)
		}
	}
	detail.Steps = detail.Steps[2:]
	var none bytes.Buffer
	printPipelineRunDetail(&none, detail, client.PipelineSelector{})
	if strings.Contains(none.String(), "Car proof") {
		t.Errorf("a run with no decision prints no section:\n%s", none.String())
	}
}

func TestPipelineRunDetailSumsWhatTheCachesCostEachStep(t *testing.T) {
	var output bytes.Buffer
	printPipelineRunDetail(&output, client.PipelineRunDetail{
		PipelineRun: client.PipelineRun{RunNumber: 13, ID: "run-13", Status: "concluded"},
		Steps: []client.PipelineStep{
			{StepKey: "build", Attempt: 1, CacheResult: "partial", Caches: []client.PipelineStepCache{
				{Path: "/workspace/.cache", Outcome: "hit", Bytes: 30 << 20, DurationMilliseconds: 3000,
					Saved: true, SavedBytes: 2048, SaveDurationMilliseconds: 1500},
				{Path: "/workspace/mod", Outcome: "miss"},
			}},
			{StepKey: "lint", Attempt: 1, CacheResult: "unknown"},
		},
	}, client.PipelineSelector{})
	rendered := output.String()
	for _, expected := range []string{
		"Cache time per step:",
		"build (attempt 1): 1 hit, 1 miss; restore 3s (30.0 MiB, 10.0 MiB/s), save 1.5s",
	} {
		if !strings.Contains(rendered, expected) {
			t.Errorf("output missing %q:\n%s", expected, rendered)
		}
	}
	if strings.Contains(rendered, "lint (attempt") {
		t.Errorf("a step with no cache time is listed:\n%s", rendered)
	}

	var withoutTimes bytes.Buffer
	printPipelineRunDetail(&withoutTimes, client.PipelineRunDetail{
		PipelineRun: client.PipelineRun{RunNumber: 14, ID: "run-14", Status: "concluded"},
		Steps: []client.PipelineStep{{StepKey: "build", Attempt: 1, CacheResult: "hit",
			Caches: []client.PipelineStepCache{{Path: "/workspace/.cache", Outcome: "hit"}}}},
	}, client.PipelineSelector{})
	if strings.Contains(withoutTimes.String(), "Cache time per step") {
		t.Errorf("a run with no reported cache time prints a cache time section:\n%s", withoutTimes.String())
	}
}

func TestPipelineStepCachesTableShowsTheRateAndTheSaveTime(t *testing.T) {
	detail := client.PipelineRunDetail{
		PipelineRun: client.PipelineRun{RunNumber: 15},
		Steps: []client.PipelineStep{{StepKey: "build", Attempt: 1, CacheResult: "hit", Caches: []client.PipelineStepCache{
			{Path: "/workspace/.cache", Outcome: "hit", Reason: "none", Bytes: 30 << 20, DurationMilliseconds: 3000,
				Saved: true, SavedBytes: 2048, SaveDurationMilliseconds: 1500},
		}}},
	}
	var output bytes.Buffer
	if printError := printPipelineStepCaches(&output, detail, "build"); printError != nil {
		t.Fatalf("printing: %v", printError)
	}
	for _, expected := range []string{"RATE", "SAVE TOOK", "10.0 MiB/s", "1.5s"} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("output missing %q:\n%s", expected, output.String())
		}
	}
	if formatPipelineCacheRate(0, 1000) != "-" || formatPipelineCacheRate(1000, 0) != "-" {
		t.Errorf("a rate with an unreported size or time must read -")
	}
}

func TestPipelineRunDetailNamesUnlistedOutcomesAndUnreportedSaveTimes(t *testing.T) {
	var output bytes.Buffer
	printPipelineRunDetail(&output, client.PipelineRunDetail{
		PipelineRun: client.PipelineRun{RunNumber: 15, ID: "run-15", Status: "concluded"},
		Steps: []client.PipelineStep{
			{StepKey: "build", Attempt: 1, Caches: []client.PipelineStepCache{
				{Path: "/workspace/a", Outcome: "skipped", DurationMilliseconds: 3000},
				{Path: "/workspace/b", Outcome: "hit", DurationMilliseconds: 1000},
			}},
		},
	}, client.PipelineSelector{})
	expected := "build (attempt 1): 1 hit, 1 skipped; restore 4s, save unknown"
	if !strings.Contains(output.String(), expected) {
		t.Errorf("output missing %q:\n%s", expected, output.String())
	}
	if strings.Contains(output.String(), "save 0s") {
		t.Errorf("an unreported save time is printed as a measured 0s:\n%s", output.String())
	}
}

func TestPipelineRunDetailDoesNotPresentPartialCacheFiguresAsTotals(t *testing.T) {
	var output bytes.Buffer
	printPipelineRunDetail(&output, client.PipelineRunDetail{
		PipelineRun: client.PipelineRun{RunNumber: 16, ID: "run-16", Status: "concluded"},
		Steps: []client.PipelineStep{
			{StepKey: "build", Attempt: 1, Caches: []client.PipelineStepCache{
				{Path: "/a", Outcome: "hit", Bytes: 20 << 20, DurationMilliseconds: 2000, Saved: true,
					SaveDurationMilliseconds: 1000},
				{Path: "/b", Outcome: "hit", Bytes: 10 << 20, Saved: true},
			}},
		},
	}, client.PipelineSelector{})
	expected := "build (attempt 1): 2 hit; restore 2s (30.0 MiB, -), save 1s (partial)"
	if !strings.Contains(output.String(), expected) {
		t.Errorf("output missing %q:\n%s", expected, output.String())
	}
}
