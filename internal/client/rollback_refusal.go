package client

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"unicode"
)

// RollbackDetails identifies the version and resources behind a restore refusal.
type RollbackDetails struct {
	Version     string   `json:"version"`
	ResourceIDs []string `json:"resource_ids"`
}

// Remove a complete terminal control sequence before replacing any stray
// control characters. Both ESC [ and the single CSI character can start it.
var rollbackCSI = regexp.MustCompile(`(?:\x1b\[|\x{009b})[0-?]*[ -/]*[@-~]`)

// Conflicts carry a string detail and a sibling details object. Validation
// errors nest both the message and the identifiers under detail. Only known
// refusals use this path. Other responses retain the bounded, redacted diagnostic.
func rollbackRefusal(status int, body []byte) *UnexpectedResponseError {
	if status != http.StatusConflict && status != http.StatusUnprocessableEntity {
		return nil
	}
	var response struct {
		Code    string           `json:"error_code"`
		Detail  json.RawMessage  `json:"detail"`
		Details *RollbackDetails `json:"details"`
	}
	if json.Unmarshal(body, &response) != nil {
		return nil
	}
	var message string
	switch response.Code {
	case "ROLLBACK_NAME_TAKEN", "ROLLBACK_PARKED_REMOVAL_REFUSED", "ROLLBACK_ADDON_RELEASE_REFUSED":
		if status != http.StatusConflict || json.Unmarshal(response.Detail, &message) != nil {
			return nil
		}
	case "ROLLBACK_GRAPH_UNRECORDED", "ROLLBACK_INFRASTRUCTURE_REFUSED", "ROLLBACK_BACKUP_ARCHIVER_NOT_KEPT":
		var detail struct {
			Code    string           `json:"code"`
			Message string           `json:"message"`
			Details *RollbackDetails `json:"details"`
		}
		if status != http.StatusUnprocessableEntity || json.Unmarshal(response.Detail, &detail) != nil || detail.Code != response.Code {
			return nil
		}
		message, response.Details = detail.Message, detail.Details
	default:
		return nil
	}
	// The message includes resource names. Decoding the JSON must not let
	// control sequences in those names reach the terminal.
	message = rollbackCSI.ReplaceAllString(message, "")
	message = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, message))
	if message == "" {
		return nil
	}
	// These six codes carry server-authored guidance. Only its text is
	// displayed, so no other JSON keys (including secrets or IDs) enter
	// the diagnostic. Bound a very large list while preserving the remedy.
	const maxRunes = 4096
	if len(message) > maxRunes {
		if text := []rune(message); len(text) > maxRunes {
			const tail = 512
			message = string(text[:maxRunes-tail-3]) + " … " + string(text[len(text)-tail:])
		}
	}
	refusal := newBackendDetailError(status, message)
	refusal.ErrorCode = response.Code
	refusal.Rollback = response.Details
	return refusal
}
