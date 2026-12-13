package client

// The Ankra merge train routes (cluster ankra-q573dh.11,
// go/internal/pipelineapi/mergetrain.go): a repository's train, its settings,
// and putting a pull request in or taking one out.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	neturl "net/url"
)

// PipelineMergeTrainSettings is a repository's train configuration.
// AutoAdmit is "off", "shadow" or "on" (cluster ankra-ld8mcv.1): whether the
// train puts green pull requests in by itself, and AutoAdmitBy and
// AutoAdmitSince name who switched it to that mode and when. A platform older
// than auto-admit sends none of the three, and AutoAdmit is then empty.
//
// AutoAdmitCriterion says what auto-admit waits for before it admits a pull
// request (cluster ankra-q573dh.79.2), one of PipelineMergeTrainCriteria.
// AutoAdmitProtectedPaths are the patterns that keep the green rule at ready,
// the effective list whichever way it was set, and
// AutoAdmitProtectedPathsIsDefault says the list is the platform's default. A
// platform older than the criterion sends none of the three: the criterion is
// then empty and the two pointers nil, which is "not reported", never "green"
// or "nothing protected". The list is a pointer so that an empty one, which
// protects nothing, survives into -o json as [] rather than being omitted.
//
// InfrastructureRecovery says whether the train recovers from infrastructure
// outcomes itself (cluster ankra-s0aetf): it parks a passed car whose own
// required check timed out, was cancelled or never got a CI node, re-runs that
// check once and puts the car back at its place when it passes; it rebuilds a
// car whose run gave no verdict, paced and bounded, instead of failing it
// (cluster ankra-4koi3l); and it builds no new car while the organisation's
// runs keep ending untested (cluster ankra-37dvzm). nil is a platform that
// predates it, which is "not reported", never "off".
//
// TrustedHeadRun says whether the front car may merge on its pull request's own
// run when the car is exactly that head (cluster ankra-8jp0tv.114). nil is a
// platform that predates it, which is "not reported", never "off".
//
// TreeVerifiedCars says whether a car's run counts on a pull request's own run
// only when that run tested exactly the car's tree (cluster
// ankra-q573dh.79.49): the stages a car skips for verified pull requests then
// run in full on every batch and on a car whose base moved since. nil is a
// platform that predates it, which is "not reported", never "off".
//
// ParallelCars is how many batches of max_cars the train tests at once
// (cluster ankra-8tks8v.8). ParallelCarsAuto says the train chooses that
// number itself from free CI step slots, up to ParallelCarsCeiling (cluster
// ankra-8tks8v.13); ParallelCars is then the number last set by hand, and
// ParallelCarsDecision the number in use with its reason, nil until the
// train's first pass in auto. nil is a platform that predates them, which is
// "not reported", never "off".
//
// BatchWhenCongested is "on" or "off" (cluster ankra-8tks8v.20): on, while the
// organisation's CI queue is long, auto-admit boards a ready pull request
// before its own run passed and lets its car run be its test. Empty is a
// platform that predates it, which is "not reported", never "off".
//
// SideLanes is how many suspects of a failed car run the train tests alone at
// once on the base branch head, beside the train (cluster ankra-8tks8v.2): 0
// is no side lane, and a failed batch is split in two as before. nil is a
// platform that predates it, which is "not reported", never "off".
//
// MaxCarsAuto and SideLanesAuto say whether the train picks max_cars and
// side_lanes itself on every pass (cluster ankra-8tks8v.7); MaxCars and
// SideLanes are then the numbers it uses on its next pass, and MaxCarsReason
// and SideLanesReason say why, as in "8: 2 of the last 30 pull requests to
// leave the train failed on their own work". The reasons are nil while the
// setting is a number. nil auto flags are a platform that predates auto, which
// is "not reported", never "off". These are read-only: a write never echoes an
// effective number back, which would take the setting out of auto.
//
// AutoAdmitExcludedPaths, AutoAdmitExcludedLabels and AutoAdmitMaxChangedFiles
// are the classes of pull request auto-admit never takes (cluster
// ankra-ld8mcv.6): one that changes a matching path, carries one of the labels,
// or changes more files than the bound. A platform that has them always sends
// both lists, empty while nothing is excluded, and a null bound while there is
// none; one that predates them sends none of the three. The lists are pointers
// so that an empty one survives into -o json as [] and a missing one stays
// missing. A nil bound is "no bound" on a platform that sent the lists and "not
// reported" on one that did not.
//
// AutoAdmitMaxChangedLines is the changed-line bound (cluster
// ankra-ld8mcv.6.1): auto-admit never takes a pull request whose additions
// plus deletions are more than it. It arrived after the other three, so a nil
// bound is "no bound" or "not reported" alike; a write that named a bound and
// reads nil back was not stored (pipelineTrainMaxChangedLinesNotStored).
//
// AutoAdmitStaleGreen is one of PipelineMergeTrainStaleGreenRules (cluster
// ankra-ld8mcv.8): what auto-admit does with a pull request whose own run
// passed more than 24 hours ago. Empty is a platform that predates the rule,
// where such a pull request is held.
//
// IsolateFailures is one of PipelineMergeTrainIsolateFailuresModes (cluster
// ankra-rctc5p.42): what the train does with the cars built behind a car that
// failed on its own work. Empty is a platform that predates the setting, where
// they are always rebuilt behind the cars that remain.
type PipelineMergeTrainSettings struct {
	Enabled                          bool                                    `json:"enabled"`
	MaxCars                          int                                     `json:"max_cars"`
	AutoAdmit                        string                                  `json:"auto_admit,omitempty"`
	AutoAdmitBy                      *string                                 `json:"auto_admit_by,omitempty"`
	AutoAdmitSince                   *string                                 `json:"auto_admit_since,omitempty"`
	AutoAdmitCriterion               string                                  `json:"auto_admit_criterion,omitempty" yaml:"auto_admit_criterion,omitempty"`
	AutoAdmitProtectedPaths          *[]string                               `json:"auto_admit_protected_paths,omitempty" yaml:"auto_admit_protected_paths,omitempty"`
	AutoAdmitProtectedPathsIsDefault *bool                                   `json:"auto_admit_protected_paths_is_default,omitempty" yaml:"auto_admit_protected_paths_is_default,omitempty"`
	InfrastructureRecovery           *bool                                   `json:"infrastructure_recovery,omitempty" yaml:"infrastructure_recovery,omitempty"`
	TrustedHeadRun                   *bool                                   `json:"trusted_head_run,omitempty" yaml:"trusted_head_run,omitempty"`
	TreeVerifiedCars                 *bool                                   `json:"tree_verified_cars,omitempty" yaml:"tree_verified_cars,omitempty"`
	RedMainMode                      *bool                                   `json:"red_main_mode,omitempty" yaml:"red_main_mode,omitempty"`
	SideLanes                        *int                                    `json:"side_lanes,omitempty" yaml:"side_lanes,omitempty"`
	MaxCarsAuto                      *bool                                   `json:"max_cars_auto,omitempty" yaml:"max_cars_auto,omitempty"`
	MaxCarsReason                    *string                                 `json:"max_cars_reason,omitempty" yaml:"max_cars_reason,omitempty"`
	SideLanesAuto                    *bool                                   `json:"side_lanes_auto,omitempty" yaml:"side_lanes_auto,omitempty"`
	SideLanesReason                  *string                                 `json:"side_lanes_reason,omitempty" yaml:"side_lanes_reason,omitempty"`
	AutoAdmitExcludedPaths           *[]string                               `json:"auto_admit_excluded_paths,omitempty" yaml:"auto_admit_excluded_paths,omitempty"`
	AutoAdmitExcludedLabels          *[]string                               `json:"auto_admit_excluded_labels,omitempty" yaml:"auto_admit_excluded_labels,omitempty"`
	AutoAdmitMaxChangedFiles         *int                                    `json:"auto_admit_max_changed_files,omitempty" yaml:"auto_admit_max_changed_files,omitempty"`
	AutoAdmitMaxChangedLines         *int                                    `json:"auto_admit_max_changed_lines,omitempty" yaml:"auto_admit_max_changed_lines,omitempty"`
	AutoAdmitStaleGreen              string                                  `json:"auto_admit_stale_green,omitempty" yaml:"auto_admit_stale_green,omitempty"`
	ParallelCars                     *int                                    `json:"parallel_cars,omitempty" yaml:"parallel_cars,omitempty"`
	ParallelCarsAuto                 *bool                                   `json:"parallel_cars_auto,omitempty" yaml:"parallel_cars_auto,omitempty"`
	ParallelCarsCeiling              *int                                    `json:"parallel_cars_ceiling,omitempty" yaml:"parallel_cars_ceiling,omitempty"`
	ParallelCarsDecision             *PipelineMergeTrainParallelCarsDecision `json:"parallel_cars_decision,omitempty" yaml:"parallel_cars_decision,omitempty"`
	BatchWhenCongested               string                                  `json:"batch_when_congested,omitempty" yaml:"batch_when_congested,omitempty"`
	IsolateFailures                  string                                  `json:"isolate_failures,omitempty" yaml:"isolate_failures,omitempty"`
}

// PipelineMergeTrainParallelCarsDecision is the number of batches a train in
// parallel_cars auto chose on its last pass (cluster ankra-8tks8v.13), what
// it read about the CI pool, and why.
type PipelineMergeTrainParallelCarsDecision struct {
	ParallelCars        int    `json:"parallel_cars" yaml:"parallel_cars"`
	Reason              string `json:"reason" yaml:"reason"`
	BatchesInFlight     int    `json:"batches_in_flight" yaml:"batches_in_flight"`
	Ceiling             int    `json:"ceiling" yaml:"ceiling"`
	IsCapacityRead      bool   `json:"is_capacity_read" yaml:"is_capacity_read"`
	StepSlots           int    `json:"step_slots" yaml:"step_slots"`
	FreeStepSlots       int    `json:"free_step_slots" yaml:"free_step_slots"`
	ReservedStepSlots   int    `json:"reserved_step_slots" yaml:"reserved_step_slots"`
	OwedSteps           int    `json:"owed_steps" yaml:"owed_steps"`
	StepsWaitingOnSlots int    `json:"steps_waiting_on_slots" yaml:"steps_waiting_on_slots"`
	RunSlotsFree        *int   `json:"run_slots_free" yaml:"run_slots_free"`
	PeakStepsPerCarRun  int    `json:"peak_steps_per_car_run" yaml:"peak_steps_per_car_run"`
	MeasuredCarRuns     int    `json:"measured_car_runs" yaml:"measured_car_runs"`
	IsPoolHolding       bool   `json:"is_pool_holding" yaml:"is_pool_holding"`
	DecidedAt           string `json:"decided_at" yaml:"decided_at"`
}

// PipelineMergeTrainParallelCarsAuto is the parallel_cars value that lets the
// train choose the number of batches itself from free CI.
const PipelineMergeTrainParallelCarsAuto = "auto"

// The auto-admit criteria. green admits a pull request once its own run has
// passed (every repository's default). ready_shadow does the same, and records
// which pull requests whose own run is still going ready would have admitted.
// ready admits a pull request whose own run is still going and has no failed
// step, except one that changes a protected path, which keeps the green rule.
const (
	PipelineMergeTrainCriterionGreen       = "green"
	PipelineMergeTrainCriterionReadyShadow = "ready_shadow"
	PipelineMergeTrainCriterionReady       = "ready"
)

// PipelineMergeTrainCriteria lists the criteria in the order a repository moves
// through them, which is also the order help text and refusals name them.
var PipelineMergeTrainCriteria = []string{
	PipelineMergeTrainCriterionGreen, PipelineMergeTrainCriterionReadyShadow, PipelineMergeTrainCriterionReady,
}

// The platform's bounds on a protected path list (cluster
// enginekit/mergetrain): how many patterns, and how long one may be once
// trimmed.
const (
	PipelineMergeTrainProtectedPathsLimit      = 50
	PipelineMergeTrainProtectedPathLengthLimit = 256
)

// The platform's bounds on auto-admit's exclusions (cluster
// enginekit/mergetrain): how many path patterns and labels, how long one may be
// once trimmed, and the largest changed-file and changed-line bounds.
const (
	PipelineMergeTrainExcludedPathsLimit       = 50
	PipelineMergeTrainExcludedPathLengthLimit  = 256
	PipelineMergeTrainExcludedLabelsLimit      = 20
	PipelineMergeTrainExcludedLabelLengthLimit = 50
	PipelineMergeTrainMaxChangedFilesLimit     = 100000
	PipelineMergeTrainMaxChangedLinesLimit     = 10000000
)

// The stale green rules. hold keeps a pull request whose own run passed more
// than 24 hours ago out until a newer run passes (every repository's default).
// admit puts it in the train anyway when every other rule holds, and its car
// tests it merged onto the base branch.
const (
	PipelineMergeTrainStaleGreenHold  = "hold"
	PipelineMergeTrainStaleGreenAdmit = "admit"
)

// PipelineMergeTrainStaleGreenRules lists the stale green rules, the default
// first, which is also the order help text and refusals name them.
var PipelineMergeTrainStaleGreenRules = []string{PipelineMergeTrainStaleGreenHold, PipelineMergeTrainStaleGreenAdmit}

// The isolate_failures modes. off rebuilds the cars behind a car that failed on
// its own work behind the cars that remain (every repository's default).
// shadow does the same and records what on would have done. on tests each car
// whose pull request changes none of the failed pull requests' files alone on
// the base branch head instead.
const (
	PipelineMergeTrainIsolateFailuresOff    = "off"
	PipelineMergeTrainIsolateFailuresShadow = "shadow"
	PipelineMergeTrainIsolateFailuresOn     = "on"
)

// PipelineMergeTrainIsolateFailuresModes lists the isolate_failures modes, the
// default first, which is also the order help text and refusals name them.
var PipelineMergeTrainIsolateFailuresModes = []string{PipelineMergeTrainIsolateFailuresOff,
	PipelineMergeTrainIsolateFailuresShadow, PipelineMergeTrainIsolateFailuresOn}

// PipelineMergeTrainEntry is one pull request in, or recently out of, a
// train. The car fields are null until the train built a car for it.
type PipelineMergeTrainEntry struct {
	ID                 string `json:"id"`
	PullRequestNumber  int64  `json:"pull_request_number"`
	PullRequestHeadSHA string `json:"pull_request_head_sha"`
	PullRequestTitle   string `json:"pull_request_title"`
	// PullRequestHeadBranch is the branch the pull request lives on, null
	// until the train read it.
	PullRequestHeadBranch *string `json:"pull_request_head_branch"`
	BaseBranch            string  `json:"base_branch"`
	// ParentEntryID and ParentPullRequestNumber name the entry a stacked pull
	// request rides on (cluster ankra-8tb4gu): it is based on that pull
	// request's branch and merges right after it. Both are null for a pull
	// request based on the default branch.
	ParentEntryID           *string `json:"parent_entry_id"`
	ParentPullRequestNumber *int64  `json:"parent_pull_request_number"`
	Status                  string  `json:"status"`
	Position                int64   `json:"position"`
	Attempt                 int     `json:"attempt"`
	CarBranch               *string `json:"car_branch"`
	CarBaseSHA              *string `json:"car_base_sha"`
	CarCommitSHA            *string `json:"car_commit_sha"`
	CarTreeSHA              *string `json:"car_tree_sha"`
	PredecessorEntryID      *string `json:"predecessor_entry_id"`
	PipelineRunID           *string `json:"pipeline_run_id"`
	MergeCommitSHA          *string `json:"merge_commit_sha"`
	MergeTreeMatches        *bool   `json:"merge_tree_matches"`
	Reason                  *string `json:"reason"`
	ReasonText              *string `json:"reason_text"`
	Detail                  *string `json:"detail"`
	RequestedBy             string  `json:"requested_by"`
	RequestedVia            string  `json:"requested_via"`
	EnqueuedAt              string  `json:"enqueued_at"`
	StartedAt               *string `json:"started_at"`
	FinishedAt              *string `json:"finished_at"`
	UpdatedAt               string  `json:"updated_at"`
	// BoardedWithoutOwnRun says why auto-admit boarded the entry before its own
	// run passed (cluster ankra-8tks8v.20), null for every other entry.
	BoardedWithoutOwnRun *string `json:"boarded_without_own_run,omitempty"`
}

// PipelineMergeTrainAdmissionDecision is one auto-admit decision about a
// green pull request: admitted, or the outcome that says why not.
type PipelineMergeTrainAdmissionDecision struct {
	PullRequestNumber int64   `json:"pull_request_number"`
	HeadSHA           string  `json:"head_sha"`
	PipelineRunID     *string `json:"pipeline_run_id"`
	Mode              string  `json:"mode"`
	Outcome           string  `json:"outcome"`
	Detail            *string `json:"detail"`
	DecidedAt         string  `json:"decided_at"`
}

// PipelineMergeTrain is GET …/merge-train: the settings, the train in order,
// the most recently settled entries and auto-admit's latest decisions.
type PipelineMergeTrain struct {
	RepositoryID       string                                `json:"repository_id"`
	Settings           PipelineMergeTrainSettings            `json:"settings"`
	Entries            []PipelineMergeTrainEntry             `json:"entries"`
	Recent             []PipelineMergeTrainEntry             `json:"recent"`
	AutoAdmitDecisions []PipelineMergeTrainAdmissionDecision `json:"auto_admit_decisions,omitempty"`
	// Main is the base branch as red main mode last read it; nil from a
	// platform that predates red main mode.
	Main *PipelineMergeTrainMain `json:"main,omitempty" yaml:"main,omitempty"`
	// Discards is the results the train threw away in the last 24 hours; nil
	// from a platform that does not record them, which is not the same as a
	// train that threw nothing away. Activity is its newest activity rows,
	// newest first: each result thrown away and each move to the front.
	Discards *PipelineMergeTrainDiscards  `json:"discards,omitempty" yaml:"discards,omitempty"`
	Activity []PipelineMergeTrainActivity `json:"activity,omitempty" yaml:"activity,omitempty"`
}

// PipelineMergeTrainDiscards is the results a merge train threw away since
// Since: how many pull requests lost a pass and how many car runs were
// stopped while testing, in total and by reason, the costliest reason first.
// A result is thrown away when the train takes the car from a pull request
// that had passed, or stops a run still testing it.
type PipelineMergeTrainDiscards struct {
	Since       string                             `json:"since" yaml:"since"`
	PassesLost  int                                `json:"passes_lost" yaml:"passes_lost"`
	RunsStopped int                                `json:"runs_stopped" yaml:"runs_stopped"`
	ByReason    []PipelineMergeTrainDiscardsReason `json:"by_reason" yaml:"by_reason"`
}

// PipelineMergeTrainDiscardsReason is the results thrown away for one reason:
// the reason the car was taken for, or "fronted" for a pull request moved
// ahead of the running cars.
type PipelineMergeTrainDiscardsReason struct {
	Reason      string `json:"reason" yaml:"reason"`
	PassesLost  int    `json:"passes_lost" yaml:"passes_lost"`
	RunsStopped int    `json:"runs_stopped" yaml:"runs_stopped"`
}

// PipelineMergeTrainActivity is one row of a merge train's activity record.
// Kind "discard" is a result thrown away: Reason says why, PassLost and
// RunStopped what was lost. Kind "front" is a move to the front: Reason is
// "keep_running" or "cancel_running", RequestedBy who asked, and the three
// counts what the move was worked out to cost when it was made.
type PipelineMergeTrainActivity struct {
	Kind              string  `json:"kind" yaml:"kind"`
	EntryID           string  `json:"entry_id" yaml:"entry_id"`
	PullRequestNumber int64   `json:"pull_request_number" yaml:"pull_request_number"`
	Reason            string  `json:"reason" yaml:"reason"`
	PassLost          bool    `json:"pass_lost" yaml:"pass_lost"`
	RunStopped        bool    `json:"run_stopped" yaml:"run_stopped"`
	PipelineRunID     *string `json:"pipeline_run_id" yaml:"pipeline_run_id"`
	RequestedBy       *string `json:"requested_by" yaml:"requested_by"`
	CarsRebuilt       int     `json:"cars_rebuilt" yaml:"cars_rebuilt"`
	RunsStopped       int     `json:"runs_stopped" yaml:"runs_stopped"`
	PassesLost        int     `json:"passes_lost" yaml:"passes_lost"`
	RecordedAt        string  `json:"recorded_at" yaml:"recorded_at"`
}

// PipelineMergeTrainMain is the base branch under red main mode: whether it
// is red, since when, the first failing commit and pull request, the failing
// steps and tests, how many entries wait for it, the queued pull requests
// titled as its fix, and the platform's one-line summary while it is red.
type PipelineMergeTrainMain struct {
	IsRed                    bool                                `json:"is_red" yaml:"is_red"`
	RedSince                 *string                             `json:"red_since" yaml:"red_since"`
	CommitSHA                *string                             `json:"commit_sha" yaml:"commit_sha"`
	PullRequestNumber        *int64                              `json:"pull_request_number" yaml:"pull_request_number"`
	PipelineRunID            *string                             `json:"pipeline_run_id" yaml:"pipeline_run_id"`
	FailingSteps             []string                            `json:"failing_steps" yaml:"failing_steps"`
	FailingTests             []PipelineMergeTrainMainFailingTest `json:"failing_tests" yaml:"failing_tests"`
	WaitingForMain           int                                 `json:"waiting_for_main" yaml:"waiting_for_main"`
	FixCandidatePullRequests []int64                             `json:"fix_candidate_pull_requests" yaml:"fix_candidate_pull_requests"`
	Summary                  *string                             `json:"summary" yaml:"summary"`
	RecoveredAt              *string                             `json:"recovered_at" yaml:"recovered_at"`
}

// PipelineMergeTrainMainFailingTest is one test main's red run failed.
type PipelineMergeTrainMainFailingTest struct {
	Key     string  `json:"key" yaml:"key"`
	StepKey *string `json:"step_key" yaml:"step_key"`
	Name    *string `json:"name" yaml:"name"`
	File    *string `json:"file" yaml:"file"`
}

// PipelineMergeTrainAuto is the value that puts max_cars or side_lanes in auto.
const PipelineMergeTrainAuto = "auto"

// PipelineMergeTrainCount is a setting PUT …/merge-train/settings reads as a
// number or as auto (cluster ankra-8tks8v.7): max_cars and side_lanes. Auto
// sends the string "auto", which has the train pick the number on every pass;
// otherwise Number is sent, which takes the setting out of auto.
type PipelineMergeTrainCount struct {
	IsAuto bool
	Number int
}

// PipelineMergeTrainNumber is a count of exactly number.
func PipelineMergeTrainNumber(number int) *PipelineMergeTrainCount {
	return &PipelineMergeTrainCount{Number: number}
}

// PipelineMergeTrainAutoCount is a count the train picks itself.
func PipelineMergeTrainAutoCount() *PipelineMergeTrainCount {
	return &PipelineMergeTrainCount{IsAuto: true}
}

// MarshalJSON sends "auto" or the number.
func (count PipelineMergeTrainCount) MarshalJSON() ([]byte, error) {
	if count.IsAuto {
		return json.Marshal(PipelineMergeTrainAuto)
	}
	return json.Marshal(count.Number)
}

// String is "auto" or the number, for messages and test failures.
func (count PipelineMergeTrainCount) String() string {
	if count.IsAuto {
		return PipelineMergeTrainAuto
	}
	return fmt.Sprintf("%d", count.Number)
}

// SetPipelineMergeTrainSettingsRequest is the PUT …/merge-train/settings
// body; a nil MaxCars, AutoAdmit, AutoAdmitCriterion, AutoAdmitProtectedPaths,
// InfrastructureRecovery, TrustedHeadRun, TreeVerifiedCars, SideLanes,
// AutoAdmitExcludedPaths, AutoAdmitExcludedLabels, AutoAdmitMaxChangedFiles,
// AutoAdmitMaxChangedLines, AutoAdmitStaleGreen or IsolateFailures keeps the
// current value.
//
// AutoAdmitProtectedPaths is a pointer because the platform reads three things
// into the field. A nil pointer leaves it out, which keeps the list. A pointer
// to a nil slice sends null, which restores the default list. A pointer to a
// slice sends that list, and an empty one protects nothing.
//
// AutoAdmitExcludedPaths and AutoAdmitExcludedLabels are pointers the same way:
// nil keeps the list, and a pointer to an empty slice sends [], which excludes
// nothing by that class.
//
// AutoAdmitMaxChangedFiles is a pointer to a pointer because the platform
// reads three things into it as well. A nil outer pointer leaves it out, which
// keeps the bound. An outer pointer to a nil one sends null, which removes the
// bound: the platform refuses 0. An outer pointer to a number sends that bound.
// AutoAdmitMaxChangedLines is read the same way.
//
// MaxCars and SideLanes are set only from a flag the user named, never from a
// value read back: the effective number of a setting in auto, sent back,
// would take it out of auto.
//
// ParallelCars is nil to keep the current value, a number (1-4) to set it,
// which takes the train out of auto, or PipelineMergeTrainParallelCarsAuto.
// ParallelCarsCeiling is the most batches auto may choose (1-8).
type SetPipelineMergeTrainSettingsRequest struct {
	Enabled                  bool                     `json:"enabled"`
	MaxCars                  *PipelineMergeTrainCount `json:"max_cars,omitempty"`
	AutoAdmit                *string                  `json:"auto_admit,omitempty"`
	AutoAdmitCriterion       *string                  `json:"auto_admit_criterion,omitempty"`
	AutoAdmitProtectedPaths  *[]string                `json:"auto_admit_protected_paths,omitempty"`
	InfrastructureRecovery   *bool                    `json:"infrastructure_recovery,omitempty"`
	TrustedHeadRun           *bool                    `json:"trusted_head_run,omitempty"`
	TreeVerifiedCars         *bool                    `json:"tree_verified_cars,omitempty"`
	RedMainMode              *bool                    `json:"red_main_mode,omitempty"`
	SideLanes                *PipelineMergeTrainCount `json:"side_lanes,omitempty"`
	AutoAdmitExcludedPaths   *[]string                `json:"auto_admit_excluded_paths,omitempty"`
	AutoAdmitExcludedLabels  *[]string                `json:"auto_admit_excluded_labels,omitempty"`
	AutoAdmitMaxChangedFiles **int                    `json:"auto_admit_max_changed_files,omitempty"`
	AutoAdmitMaxChangedLines **int                    `json:"auto_admit_max_changed_lines,omitempty"`
	AutoAdmitStaleGreen      *string                  `json:"auto_admit_stale_green,omitempty"`
	ParallelCars             any                      `json:"parallel_cars,omitempty"`
	ParallelCarsCeiling      *int                     `json:"parallel_cars_ceiling,omitempty"`
	BatchWhenCongested       *string                  `json:"batch_when_congested,omitempty"`
	IsolateFailures          *string                  `json:"isolate_failures,omitempty"`
}

// EnqueuePipelineMergeTrainRequest is the POST …/merge-train/entries body.
type EnqueuePipelineMergeTrainRequest struct {
	PullRequestNumber int64  `json:"pull_request_number"`
	HeadSHA           string `json:"head_sha,omitempty"`
	// ReaddReason is why a head that already left the train for a reason the
	// same head meets again will pass now; without it the server refuses
	// such a head with 409 naming the departure.
	ReaddReason string `json:"readd_reason,omitempty"`
}

// GetPipelineMergeTrain reads the selected repository's train.
func (c *Client) GetPipelineMergeTrain(ctx context.Context, selector PipelineSelector) (*PipelineMergeTrain, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result PipelineMergeTrain
	if requestError := c.doPipelineRequest(ctx, http.MethodGet, c.BaseURL+base+"/merge-train",
		nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// SetPipelineMergeTrainSettings switches the train on or off and sets what the
// request names: its max cars, auto-admit's mode, criterion, protected paths,
// exclusions and stale green rule.
func (c *Client) SetPipelineMergeTrainSettings(ctx context.Context, selector PipelineSelector,
	request SetPipelineMergeTrainSettingsRequest) (*PipelineMergeTrainSettings, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result PipelineMergeTrainSettings
	if requestError := c.doPipelineRequest(ctx, http.MethodPut, c.BaseURL+base+"/merge-train/settings",
		request, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// EnqueuePipelineMergeTrain puts a pull request in the train, or answers the
// entry it already has there.
func (c *Client) EnqueuePipelineMergeTrain(ctx context.Context, selector PipelineSelector,
	request EnqueuePipelineMergeTrainRequest) (*PipelineMergeTrainEntry, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result PipelineMergeTrainEntry
	if requestError := c.doPipelineRequest(ctx, http.MethodPost, c.BaseURL+base+"/merge-train/entries",
		request, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// DequeuePipelineMergeTrain takes an entry out of the train and answers it.
func (c *Client) DequeuePipelineMergeTrain(ctx context.Context, selector PipelineSelector,
	entryID string) (*PipelineMergeTrainEntry, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result PipelineMergeTrainEntry
	if requestError := c.doPipelineRequest(ctx, http.MethodDelete,
		fmt.Sprintf("%s%s/merge-train/entries/%s", c.BaseURL, base, neturl.PathEscape(entryID)),
		nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// MovePipelineMergeTrainToFront puts an entry ahead of every car in the train
// that is still queued, building or testing, and answers it. The platform
// allows it to organisation administrators only.
func (c *Client) MovePipelineMergeTrainToFront(ctx context.Context, selector PipelineSelector,
	entryID string) (*PipelineMergeTrainEntry, error) {
	base, selectorError := selector.basePath()
	if selectorError != nil {
		return nil, selectorError
	}
	var result PipelineMergeTrainEntry
	if requestError := c.doPipelineRequest(ctx, http.MethodPost,
		fmt.Sprintf("%s%s/merge-train/entries/%s/front", c.BaseURL, base, neturl.PathEscape(entryID)),
		nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}
