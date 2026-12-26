package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// These pin the method, path and body of the alert test route, the answer's
// three-state members, and that a refusal arrives as the platform's own.

func TestTestAlertRuleTargetsTheRouteAndKeepsTheAnswer(t *testing.T) {
	answer := `{"success": false, "message": "Sent 1 of 2 test notifications", "notifications_sent": 1,
	  "notifications_failed": 1, "errors": ["#gone: channel_not_found"],
	  "results": [
	    {"webhook_id": "dest-1", "webhook_name": "#platform", "success": true, "status_code": 200, "error": null},
	    {"webhook_id": "dest-2", "webhook_name": "#gone", "success": false, "status_code": null, "error": "channel_not_found"}],
	  "skipped": [{"webhook_id": "dest-3", "webhook_name": "#old", "reason": "disabled"}],
	  "recorded": true, "a_newer_field": 1}`
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", request.Method)
		}
		if request.URL.Path != "/api/v1/org/alerts/alerts/alert-1/test" {
			t.Errorf("path = %s", request.URL.Path)
		}
		body, _ := io.ReadAll(request.Body)
		if strings.TrimSpace(string(body)) != "{}" {
			t.Errorf("body = %s, want an empty object", body)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(answer))
	})

	result, testError := testClient.TestAlertRule(context.Background(), "alert-1")

	if testError != nil {
		t.Fatalf("TestAlertRule error = %v", testError)
	}
	if result.Success || result.NotificationsSent != 1 || result.NotificationsFailed != 1 || len(result.Results) != 2 {
		t.Fatalf("result = %+v", result)
	}
	if accepted := result.Results[0]; !accepted.Success || accepted.StatusCode == nil || *accepted.StatusCode != 200 ||
		accepted.DestinationName != "#platform" {
		t.Errorf("first place = %+v", accepted)
	}
	if silent := result.Results[1]; silent.Success || silent.StatusCode != nil || silent.Error == nil ||
		*silent.Error != "channel_not_found" {
		t.Errorf("second place = %+v", silent)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].Reason != "disabled" || result.Skipped[0].DestinationID != "dest-3" {
		t.Errorf("skipped = %+v", result.Skipped)
	}
	if result.Recorded == nil || !*result.Recorded {
		t.Errorf("recorded = %v, want true", result.Recorded)
	}
}

func TestTestAlertRuleTellsNotSaidFromSaid(t *testing.T) {
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"success": true, "message": "", "notifications_sent": 0, "notifications_failed": 0,
		  "errors": [], "results": []}`))
	})

	result, testError := testClient.TestAlertRule(context.Background(), "alert-1")

	if testError != nil {
		t.Fatalf("TestAlertRule error = %v", testError)
	}
	if result.Skipped != nil {
		t.Errorf("skipped = %v, want nil from a platform that named no skipped place", result.Skipped)
	}
	if result.Recorded != nil {
		t.Errorf("recorded = %v, want nil from a platform that keeps no tests", *result.Recorded)
	}
}

func TestTestAlertRulePassesOnTheRefusal(t *testing.T) {
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusNotFound)
		_, _ = writer.Write([]byte(`{"detail": "Alert not found"}`))
	})

	_, testError := testClient.TestAlertRule(context.Background(), "alert-1")

	var unexpected *UnexpectedResponseError
	if !errors.As(testError, &unexpected) || unexpected.StatusCode != http.StatusNotFound ||
		unexpected.Detail != "Alert not found" {
		t.Fatalf("error = %v, want the platform's 404 with its detail", testError)
	}
}

func TestTestAlertRuleNeverReadsALostAnswerAsNotSent(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"a server error": func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(http.StatusBadGateway)
			_, _ = writer.Write([]byte(`{"detail": "upstream gone"}`))
		},
		"an answer that is not the document": func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`<html>`))
		},
	} {
		attempts := 0
		testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
			attempts++
			handler(writer, request)
		})

		_, testError := testClient.TestAlertRule(context.Background(), "alert-1")

		var unconfirmed *AlertRuleTestUnconfirmedError
		if !errors.As(testError, &unconfirmed) {
			t.Errorf("%s: error = %v, want an AlertRuleTestUnconfirmedError", name, testError)
		}
		if attempts != 1 {
			t.Errorf("%s: the test was requested %d times, want once: a repeat sends the messages again", name, attempts)
		}
	}
}

func TestTestAlertRuleStopsWithItsContext(t *testing.T) {
	released := make(chan struct{})
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		<-released
	})
	defer close(released)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, testError := testClient.TestAlertRule(ctx, "alert-1")

	var unconfirmed *AlertRuleTestUnconfirmedError
	if !errors.As(testError, &unconfirmed) || !errors.Is(testError, context.Canceled) {
		t.Fatalf("error = %v, want an unconfirmed test that names the cancellation", testError)
	}
}

func TestGetAlertRuleLastTestReadsTheRecordAndNeverGuessesAtAMissingField(t *testing.T) {
	answer := `{"last_test": {"tested_at": "2026-12-23T21:04:11Z", "tested_by_user_id": "u1", "tested_by_email": "mira@example.test",
		"success": true, "notifications_sent": 1, "notifications_failed": 0,
		"results": [{"webhook_id": "w1", "webhook_name": "on-call", "success": true, "status_code": 200, "error": null}],
		"skipped": [{"webhook_id": "w2", "webhook_name": "old-pager", "reason": "disabled"}]}}`
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/org/alerts/alerts/alert-1/test" {
			t.Errorf("request = %s %s, want GET on the alert's test path", request.Method, request.URL.Path)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(answer))
	})

	lastTest, readError := testClient.GetAlertRuleLastTest("alert-1")
	if readError != nil {
		t.Fatal(readError)
	}
	record := lastTest.LastTest
	if record == nil || record.TestedAt != "2026-12-23T21:04:11Z" || record.TestedByEmail == nil ||
		*record.TestedByEmail != "mira@example.test" || len(record.Results) != 1 || record.Results[0].DestinationName != "on-call" ||
		len(record.Skipped) != 1 || record.Skipped[0].Reason != "disabled" {
		t.Fatalf("record = %+v", record)
	}

	answer = `{"last_test": null}`
	none, noneError := testClient.GetAlertRuleLastTest("alert-1")
	if noneError != nil || none.LastTest != nil {
		t.Fatalf("null last_test: %+v, %v; want no record and no error", none, noneError)
	}

	for _, body := range []string{`{}`, `{"detail": "ok"}`, `{"last_test": "yesterday"}`} {
		answer = body
		if got, unreadableError := testClient.GetAlertRuleLastTest("alert-1"); !errors.Is(unreadableError, ErrAlertRuleLastTestUnreadable) {
			t.Errorf("%s: %+v, %v; want ErrAlertRuleLastTestUnreadable and never \"none on record\"", body, got, unreadableError)
		}
	}
}
