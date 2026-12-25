package cmd

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"ankra/internal/client"
)

type disasterRecoveryMock struct {
	pair            *client.DisasterRecoveryPair
	listError       error
	failoverRequest *client.DisasterRecoveryFailoverRequest
	failoverCalls   int
}

func (mock *disasterRecoveryMock) ListDisasterRecoveryPairs(clusterID string) (*client.DisasterRecoveryPairList, error) {
	if mock.listError != nil {
		return nil, mock.listError
	}
	return &client.DisasterRecoveryPairList{Pairs: []client.DisasterRecoveryPair{*mock.pair}}, nil
}

func (mock *disasterRecoveryMock) GetDisasterRecoveryPair(pairID string) (*client.DisasterRecoveryPair, error) {
	return mock.pair, nil
}

func (mock *disasterRecoveryMock) FailOverDisasterRecoveryPair(pairID string,
	request client.DisasterRecoveryFailoverRequest) (*client.DisasterRecoveryFailover, error) {
	mock.failoverCalls++
	mock.failoverRequest = &request
	recoveryTime := int64(42)
	return &client.DisasterRecoveryFailover{
		ID:                  "failover-1",
		PairID:              pairID,
		Status:              "completed",
		DNSMoved:            true,
		RecoveryTimeSeconds: &recoveryTime,
	}, nil
}

func resetDisasterRecoveryFailoverFlags(t *testing.T) {
	t.Helper()
	reset := func() {
		flags := backupDisasterRecoveryFailoverCmd.Flags()
		_ = flags.Set("yes", "false")
		_ = flags.Set("reason", "")
		flags.Lookup("yes").Changed = false
		flags.Lookup("reason").Changed = false
	}
	reset()
	t.Cleanup(func() {
		reset()
		rootCmd.SetIn(nil)
	})
}

func disasterRecoveryTestPair() *client.DisasterRecoveryPair {
	return &client.DisasterRecoveryPair{
		ID:               "pair-1",
		StackName:        "shop",
		ActiveSide:       "primary",
		StandbyClusterID: "standby-cluster",
		Readiness:        client.DisasterRecoveryReadiness{SyncStatus: "succeeded", IsFailoverReady: true},
	}
}

func TestDisasterRecoveryFailoverSendsTheRetypedStackName(t *testing.T) {
	mock := &disasterRecoveryMock{pair: disasterRecoveryTestPair()}
	setMockClient(t, mock)
	resetDisasterRecoveryFailoverFlags(t)
	rootCmd.SetIn(strings.NewReader("shop\n"))

	_, executeError := executeCommand("backup", "dr", "failover", "pair-1", "--reason", "region outage")

	if executeError != nil {
		t.Fatalf("failover failed: %v", executeError)
	}
	if mock.failoverCalls != 1 {
		t.Fatalf("expected one failover call, got %d", mock.failoverCalls)
	}
	if mock.failoverRequest.Confirm != "shop" || mock.failoverRequest.Reason != "region outage" {
		t.Fatalf("unexpected failover request: %+v", mock.failoverRequest)
	}
}

func TestDisasterRecoveryFailoverWithTheWrongStackNameChangesNothing(t *testing.T) {
	mock := &disasterRecoveryMock{pair: disasterRecoveryTestPair()}
	setMockClient(t, mock)
	resetDisasterRecoveryFailoverFlags(t)
	rootCmd.SetIn(strings.NewReader("shopp\n"))

	_, executeError := executeCommand("backup", "dr", "failover", "pair-1")

	if !errors.Is(executeError, errCancelled) {
		t.Fatalf("expected the declined confirmation, got %v", executeError)
	}
	if mock.failoverCalls != 0 {
		t.Fatalf("a mistyped stack name must not fail over, got %d calls", mock.failoverCalls)
	}
}

func TestDisasterRecoveryDarkLaneNamesTheFeature(t *testing.T) {
	mock := &disasterRecoveryMock{
		listError: client.NewUnexpectedResponseError(http.StatusForbidden, disasterRecoveryNotEnabledDetail),
	}
	setMockClient(t, mock)

	_, executeError := executeCommand("backup", "dr", "list")

	if executeError == nil {
		t.Fatal("a dark lane must fail the command")
	}
	for _, expected := range []string{"stack_disaster_recovery", "ankra org current"} {
		if !strings.Contains(executeError.Error(), expected) {
			t.Errorf("expected the error to contain %q, got: %s", expected, executeError)
		}
	}
}
