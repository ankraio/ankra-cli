package cmd

import (
	"strings"
	"testing"

	"ankra/internal/client"
)

const refusedCreateError = "Refused by the provider: No room for another control plane in se-sto1. Nothing was created; try again later or in another region. (Ankra Cloud API 503: capacity_unavailable)"

func refusedCreateFixture(id string, errorExcerpt *string) client.ExecutionSummary {
	execution := executionSummaryFixture(id, "Create cluster demo", "failed", "2026-11-30T08:00:00Z")
	intent := executionIntentClusterCreate
	execution.Intent = &intent
	execution.ErrorExcerpt = errorExcerpt
	execution.StepSummary = client.StepSummary{Total: 1, Failed: 1}
	return execution
}

func TestIsRefusedClusterCreate(t *testing.T) {
	refusal := refusedCreateError
	otherFailure := "Ankra Cloud API 500: internal error"
	deleteIntent := "cluster_delete"

	refusedByExcerpt := refusedCreateFixture("execution-1", &refusal)
	refusedByStep := refusedCreateFixture("execution-2", nil)
	failedForAnotherReason := refusedCreateFixture("execution-3", &otherFailure)
	noIntent := refusedCreateFixture("execution-4", &refusal)
	noIntent.Intent = nil
	wrongIntent := refusedCreateFixture("execution-5", &refusal)
	wrongIntent.Intent = &deleteIntent
	stillRunning := refusedCreateFixture("execution-6", &refusal)
	stillRunning.Status = "running"

	refusedStep := []client.ExecutionStep{{ID: "step-1", Status: "failed", ErrorExcerpt: &refusal}}
	cases := []struct {
		name      string
		execution client.ExecutionSummary
		steps     []client.ExecutionStep
		want      bool
	}{
		{name: "refusal in the execution's excerpt", execution: refusedByExcerpt, want: true},
		{name: "refusal in a step error", execution: refusedByStep, steps: refusedStep, want: true},
		{name: "another failure", execution: failedForAnotherReason, want: false},
		{name: "older platform without intent", execution: noIntent, want: false},
		{name: "a delete", execution: wrongIntent, want: false},
		{name: "not failed", execution: stillRunning, want: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := isRefusedClusterCreate(testCase.execution, testCase.steps); got != testCase.want {
				t.Errorf("isRefusedClusterCreate = %v, want %v", got, testCase.want)
			}
		})
	}
}

func TestClusterOperationsListShowsARefusedCreateAsRefused(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetExecutionsListFlags(t)
	refusal := refusedCreateError
	otherFailure := "Ankra Cloud API 500: internal error"
	mock := &executionsPageMock{pages: [][]client.ExecutionSummary{{
		refusedCreateFixture("execution-refused", &refusal),
		refusedCreateFixture("execution-failed", &otherFailure),
	}}}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "operations", "list", "--no-collapse")
	})
	var refusedLine, failedLine string
	for _, line := range strings.Split(output, "\n") {
		switch {
		case strings.Contains(line, "execution-refused"):
			refusedLine = line
		case strings.Contains(line, "execution-failed"):
			failedLine = line
		}
	}
	if !strings.Contains(refusedLine, "refused") || strings.Contains(refusedLine, "failed") {
		t.Errorf("refused create row = %q, want it shown as refused", refusedLine)
	}
	if !strings.Contains(failedLine, "failed") {
		t.Errorf("other failure row = %q, want it still shown as failed", failedLine)
	}
}

type refusedExecutionDetailMock struct{}

func (refusedExecutionDetailMock) GetExecution(executionID string) (client.ExecutionDetail, error) {
	refusal := refusedCreateError
	execution := refusedCreateFixture(executionID, nil)
	return client.ExecutionDetail{
		Execution: execution,
		Steps:     []client.ExecutionStep{{ID: "step-1", Name: "create_cluster", Status: "failed", ErrorExcerpt: &refusal}},
	}, nil
}

func (refusedExecutionDetailMock) EnrichExecutionDetailWithDrift(_ *client.ExecutionDetail) error {
	return nil
}

func TestClusterOperationsListOneRefusedCreateReadsTheStepError(t *testing.T) {
	resetExecutionsListFlags(t)
	setMockClient(t, refusedExecutionDetailMock{})

	output := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "operations", "list", "aaaaaaaa-1111-4222-8333-444444444444")
	})
	if !strings.Contains(output, "Status: ") || !strings.Contains(output, "refused") {
		t.Errorf("output = %q, want the create shown as refused", output)
	}
}
