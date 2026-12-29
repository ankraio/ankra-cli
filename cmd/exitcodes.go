package cmd

import (
	"errors"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// Exit codes are part of the CLI's scripting contract. 0 and 1 match the
// historical behavior; 2-8 let scripts and CI distinguish failures they can
// act on (re-run usage errors after fixing the invocation, treat not-found
// as idempotent success, re-authenticate on auth failures, retry on wait
// expiry, ask for a role on a permission refusal, hold a rollout a preflight
// blocked) without parsing error text. 9 is not a failure: the work is
// unfinished and is waiting on something other than this command.
const (
	exitOK          = 0
	exitError       = 1 // API or runtime failure
	exitUsage       = 2 // bad flags, arguments, or subcommand
	exitNotFound    = 3 // the targeted resource does not exist
	exitCancelled   = 4 // confirmation declined
	exitWaitTimeout = 5 // --wait/--timeout expired before completion
	exitAuth        = 6 // missing, expired, or rejected credentials
	exitForbidden   = 7 // authenticated but the role lacks the permission (RBAC)
	exitBlocked     = 8 // a preflight found a block, so nothing was changed
	exitWaiting     = 9 // nothing failed, but the work is not finished: it is waiting on a pause or a person's step
)

// codedError attaches an exit code to an error without changing its message.
type codedError struct {
	code int
	err  error
}

func (e *codedError) Error() string { return e.err.Error() }
func (e *codedError) Unwrap() error { return e.err }

// isRefusedBeforeSending reports whether the client refused to send a
// request at all (client.UnsafeRequestPathError, which reaches a caller
// inside the *url.Error http.Client wraps transport errors in). Nothing was
// sent and the same arguments build the same path, so a retry loop must not
// count it as a dropped connection: retried, it ends as a timeout or an
// "interrupted" exit 1 instead of the usage error (exit 2) it is.
func isRefusedBeforeSending(err error) bool {
	var refusal *client.UnsafeRequestPathError
	return errors.As(err, &refusal)
}

// withExitCode wraps err so Execute exits with code. A nil err stays nil, so
// call sites can wrap unconditionally.
func withExitCode(code int, err error) error {
	if err == nil {
		return nil
	}
	return &codedError{code: code, err: err}
}

// errCancelled is the shared confirmation-declined error. It carries
// exitCancelled so a declined [y/N] prompt is distinguishable from a real
// failure in scripts.
var errCancelled = withExitCode(exitCancelled, errors.New("cancelled"))

// exitCodeFor classifies an error returned by ExecuteC into an exit code.
// A request the client refused to send (client.UnsafeRequestPathError) is a
// usage error whatever wraps it; then explicit withExitCode wrapping wins;
// otherwise auth (401), permission
// (403) and not-found API responses map to their codes, and anything
// unclassified is a generic failure. exitWaitTimeout is never inferred here — internal fixed request
// deadlines also surface as context.DeadlineExceeded, so only call sites
// that know --wait was set tag it (see asyncWriteError).
func exitCodeFor(err error) int {
	if err == nil {
		return exitOK
	}
	// A request the client refused to send because an argument made a path
	// segment the platform's edge would rewrite ("..", ".", blank) is fixed
	// by changing the invocation, and nothing was sent. That holds whatever
	// code a caller wrapped the failure in, so it is matched first.
	var unsafePath *client.UnsafeRequestPathError
	if errors.As(err, &unsafePath) {
		return exitUsage
	}
	var coded *codedError
	if errors.As(err, &coded) {
		return coded.code
	}
	if errors.Is(err, client.ErrUnauthorized) {
		return exitAuth
	}
	if errors.Is(err, client.ErrCloudDNSZoneNotFound) {
		return exitNotFound
	}
	var invalidCloudPolicy *client.CloudDNSValidationError
	if errors.As(err, &invalidCloudPolicy) {
		return exitUsage
	}
	if errors.Is(err, client.ErrWAFNotFound) {
		return exitNotFound
	}
	var wafRefusal *client.WAFRefusalError
	if errors.As(err, &wafRefusal) {
		return exitUsage
	}
	if errors.Is(err, client.ErrTunnelsNotAvailable) {
		return exitNotFound
	}
	var tunnelRefusal *client.TunnelRefusalError
	if errors.As(err, &tunnelRefusal) {
		switch tunnelRefusal.StatusCode {
		case 404:
			return exitNotFound
		case 400, 409, 422:
			return exitUsage
		}
		return exitError
	}
	// A cluster access request the organisation access policy refused (a
	// role above the ceiling, a missing or too long --expires, a missing
	// --reason) is fixed by changing the invocation, not the caller's role:
	// an owner gets the same refusal. It arrives as a 403, so it is matched
	// before the RBAC and generic 403 cases below.
	var accessRefusal *client.ClusterAccessRefusalError
	if errors.As(err, &accessRefusal) && accessRefusal.PolicyRefusal() {
		return exitUsage
	}
	// A revoke the platform refused because the grant comes from the
	// member's organisation role (409) is the same class: retrying, logging
	// in again or a stronger role cannot change it, and the way out is a
	// different request (change the member's role), so it is a usage error
	// rather than the generic failure a script may retry.
	// A cluster access policy proposal the platform refused as invalid
	// (422: an unknown role, a bound out of range, a creator role above the
	// ceiling, a proposal identical to the live policy) is fixed by changing
	// the flags.
	var rejectedProposal *client.ClusterAccessPolicyProposalRejectedError
	if errors.As(err, &rejectedProposal) {
		return exitUsage
	}
	var roleGrant *client.ClusterAccessRoleGrantError
	if errors.As(err, &roleGrant) {
		return exitUsage
	}
	// An environment change the platform refused for want of a reason (422
	// ADDON_AUTOFIX_REASON_REQUIRED) is fixed by adding --reason. Sent again
	// as it is, it gets the same answer.
	if isEnvironmentReasonRequired(err) {
		return exitUsage
	}
	// RBAC denials (403 permission_denied, with or without a named
	// permission, and the cluster access routes' admin-only sentences) are a
	// role problem, not a credential problem: re-authenticating won't help,
	// so they get their own code. The match is on the error type alone.
	var permissionDenied *client.PermissionDeniedError
	if errors.As(err, &permissionDenied) {
		return exitForbidden
	}
	// Every other 403 is a refusal too, whatever its body: the platform
	// answers a missing, expired or rejected credential with 401, and keeps
	// 403 for an authenticated caller it will not let do this (an admin-only
	// route's bare {"detail": "..."}, an organisation the token may not act
	// in). Logging in again changes neither, so only 401 is exitAuth.
	var unexpected *client.UnexpectedResponseError
	if errors.As(err, &unexpected) {
		switch unexpected.StatusCode {
		case 401:
			return exitAuth
		case 403:
			return exitForbidden
		case 404:
			return exitNotFound
		}
	}
	// Cobra reports unknown subcommands, required-flag violations, and
	// flag-group violations as plain errors; they bypass both FlagErrorFunc
	// (parse errors only) and Args validators, so match their fixed shapes.
	message := err.Error()
	if strings.HasPrefix(message, "unknown command ") ||
		strings.HasPrefix(message, "required flag(s) ") ||
		strings.Contains(message, "flags in the group [") {
		return exitUsage
	}
	return exitError
}

// wrapArgsValidators decorates every registered Args validator in the tree so
// argument-count errors exit with exitUsage instead of the generic failure
// code. Called once from Execute after all commands are registered.
func wrapArgsValidators(cmd *cobra.Command) {
	if validate := cmd.Args; validate != nil {
		cmd.Args = func(c *cobra.Command, args []string) error {
			return withExitCode(exitUsage, validate(c, args))
		}
	}
	for _, sub := range cmd.Commands() {
		wrapArgsValidators(sub)
	}
}
