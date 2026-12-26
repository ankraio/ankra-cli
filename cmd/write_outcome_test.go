package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestUnconfirmedWriteTellsAnUnknownOutcomeFromARefusal(t *testing.T) {
	var target struct{}
	unknown := map[string]error{
		"an empty answer":       fmt.Errorf("parse response: %w", json.Unmarshal(nil, &target)),
		"an answer of no shape": fmt.Errorf("parsing response: %w", json.Unmarshal([]byte(`"done"`), &target)),
		"a lost answer":         fmt.Errorf("request failed: %w", io.ErrUnexpectedEOF),
		"a timeout":             fmt.Errorf("request failed: %w", context.DeadlineExceeded),
		"a reset connection":    fmt.Errorf("request failed: %w", &net.OpError{Op: "read", Err: errors.New("reset")}),
		"a proxy's 502":         client.NewUnexpectedResponseError(http.StatusBadGateway, "Bad Gateway"),
		"an internal error":     &client.UnexpectedResponseError{StatusCode: http.StatusInternalServerError, Detail: "Internal server error"},
	}
	for name, writeError := range unknown {
		outcome := unconfirmedWrite("deleting it", "ankra things list", writeError)
		if outcome == nil || exitCodeFor(outcome) != exitError || !errors.Is(outcome, writeError) ||
			!strings.Contains(outcome.Error(), "may or may not have been done") || !strings.Contains(outcome.Error(), "'ankra things list'") {
			t.Errorf("%s: %v (exit %d)", name, outcome, exitCodeFor(outcome))
		}
	}
	known := map[string]error{
		"no error":                  nil,
		"a refusal":                 client.NewUnexpectedResponseError(http.StatusConflict, "in use"),
		"a refusal with its reason": &client.UnexpectedResponseError{StatusCode: http.StatusServiceUnavailable, Detail: "This is off."},
		"no login":                  client.ErrUnauthorized,
		"no permission":             &client.PermissionDeniedError{Permission: "alerts.manage"},
		"no connection":             fmt.Errorf("request failed: %w", &net.OpError{Op: "dial", Err: errors.New("refused")}),
		"already said":              &client.WriteOutcomeUnknownError{Operation: "publish"},
	}
	for name, writeError := range known {
		if outcome := unconfirmedWrite("deleting it", "ankra things list", writeError); outcome != nil {
			t.Errorf("%s reads as unknown: %v", name, outcome)
		}
	}
}
