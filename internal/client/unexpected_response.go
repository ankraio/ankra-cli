package client

import (
	"errors"
	"fmt"
)

// UnexpectedResponseError marks an API response the CLI has no specific
// handling for (the default branch of a status-code switch). cmd.Execute
// pattern-matches on it to suggest filing a bug via `ankra support create`.
// The message preserves the historical "<operation>: status <code>, body:
// <body>" shape so existing output and tests are unaffected.
type UnexpectedResponseError struct {
	StatusCode int
	message    string
	// Detail is the backend's JSON `detail` string when the response carried
	// one, and empty when the body was not the API's error shape (a bare
	// router 404, a proxy page). Callers that must tell "the route does not
	// exist" from "the route answered not-found" key on it instead of on
	// message text.
	Detail string
	// ErrorCode is the backend's JSON `error_code` when the response carried
	// one: the stable code a caller branches on instead of the detail's
	// wording. Empty when the body had none.
	ErrorCode string
	// Refusal is the backend's "no" as data when the response carried one
	// beside its detail: the limit in the way and the remedy, which the CLI
	// words as a command. nil when the body had none.
	Refusal *Refusal
	// OperationID is the backend's JSON `operation_id` when the response
	// carried one: the operation a write started although its push to Git did
	// not go through (UnpushedWriteFrom).
	OperationID string
	// body is the raw body of a 409 answer without a detail, kept because
	// ResolveCloudWasteBatch's 409 is itself the document to show. Other
	// statuses never keep it, and it is never part of Error(): bodies can
	// carry secrets, and the message shows a redacted copy.
	body []byte
}

func (e *UnexpectedResponseError) Error() string {
	if e == nil {
		return ""
	}
	return e.message
}

func newUnexpectedResponseError(operation string, statusCode int, bodyForDisplay string) *UnexpectedResponseError {
	return &UnexpectedResponseError{
		StatusCode: statusCode,
		message:    fmt.Sprintf("%s: status %d, body: %s", operation, statusCode, bodyForDisplay),
	}
}

// newBackendDetailError wraps an API error body's `detail` string: the
// message is the detail itself (what users see) and Detail records that the
// backend, not a router or proxy, produced the status.
func newBackendDetailError(statusCode int, detail string) *UnexpectedResponseError {
	return &UnexpectedResponseError{
		StatusCode: statusCode,
		message:    detail,
		Detail:     detail,
	}
}

func newUnexpectedResponseErrorWithMessage(statusCode int, message string) *UnexpectedResponseError {
	return &UnexpectedResponseError{
		StatusCode: statusCode,
		message:    message,
	}
}

// NewUnexpectedResponseError builds an *UnexpectedResponseError carrying the
// given status code and message. It is the exported entry point for callers
// outside this package (e.g. cmd's PATCH error mapper) that need the CLI's
// support-hint machinery to fire on an otherwise plain error message.
func NewUnexpectedResponseError(statusCode int, message string) *UnexpectedResponseError {
	return newUnexpectedResponseErrorWithMessage(statusCode, message)
}

// ErrUnauthorized is returned for 401 API responses so callers — and the
// CLI's exit-code classification — can detect authentication failures with
// errors.Is instead of matching message text.
var ErrUnauthorized = errors.New("unauthorized. Run `ankra login` to re-authenticate")

// PermissionDeniedError marks the platform RBAC 403
// (`{"detail": "permission_denied", "permission": ...}`): the caller is
// authenticated but their role lacks the named permission. Distinct from
// ErrUnauthorized so scripts can tell "re-login" from "ask an admin for a
// role change" (exit code 7 vs 6).
type PermissionDeniedError struct {
	Permission string
	// Detail is the platform's own refusal sentence, for routes whose admin
	// gate writes `{"detail": "..."}` rather than the RBAC shape above. It is
	// relayed verbatim when set: the platform already says what the caller
	// lacks, and it stays an exit-7 refusal rather than a re-login prompt.
	Detail string
}

func (e *PermissionDeniedError) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail != "" {
		return "permission denied: " + e.Detail
	}
	if e.Permission == "" {
		return "permission denied: your role does not permit this action. Ask an organisation admin to change your role"
	}
	return fmt.Sprintf("permission denied: this action requires the %q permission. Ask an organisation admin to change your role", e.Permission)
}
