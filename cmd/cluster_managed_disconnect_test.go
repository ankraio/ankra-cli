package cmd

import (
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestManagedDisconnect_AsksFirstAndSaysTheClusterKeepsRunning(t *testing.T) {
	for _, testCase := range []struct {
		answer    string
		wantExit  int
		wantCalls int
	}{
		{answer: "n\n", wantExit: exitCancelled, wantCalls: 0},
		{answer: "y\n", wantExit: 0, wantCalls: 1},
	} {
		resetConfirmFlag(t, managedDisconnectCmd)
		mock := &transIPManagedMock{}
		var runError error
		var prompt string
		output := captureStdout(t, func() {
			prompt, runError = runWithInput(t, mock, testCase.answer, "cluster", "managed", "disconnect", testClusterID, "--provider", "eks")
		})
		if exitCodeFor(runError) != testCase.wantExit {
			t.Fatalf("answer %q: exit %d (%v), want %d", testCase.answer, exitCodeFor(runError), runError, testCase.wantExit)
		}
		if len(mock.calls) != testCase.wantCalls {
			t.Errorf("answer %q: calls = %v, want %d", testCase.answer, mock.calls, testCase.wantCalls)
		}
		if !strings.Contains(prompt, "keeps running at the provider, which keeps charging for it") {
			t.Errorf("the question %q does not say the cluster keeps running and keeps costing", prompt)
		}
		if testCase.wantCalls == 1 && !strings.Contains(output, "It keeps running at the provider") {
			t.Errorf("output %q does not say the cluster keeps running", output)
		}
	}
}

// disconnectRefusalMock answers a disconnect with the platform's refusal.
type disconnectRefusalMock struct{}

func (disconnectRefusalMock) DisconnectManagedCluster(client.ManagedK8sProvider, string, bool) (*client.DeprovisionManagedClusterResponse, error) {
	return nil, client.NewUnexpectedResponseError(409, "Applications still use a managed service on this cluster")
}

func TestManagedDisconnect_PassesOnTheRefusal(t *testing.T) {
	resetConfirmFlag(t, managedDisconnectCmd)
	_, runError := runWithInput(t, disconnectRefusalMock{}, "", "cluster", "managed", "disconnect", testClusterID, "--provider", "eks", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "disconnecting managed cluster") ||
		!strings.Contains(runError.Error(), "Applications still use a managed service") {
		t.Fatalf("error = %v, want the platform's refusal", runError)
	}
}
