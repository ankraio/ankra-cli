package cmd

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"

	"ankra/internal/client"
)

// unconfirmedWrite words a request that changes something and whose outcome
// is not known: it was sent, and no answer came back, or one that cannot be
// read. The change may have been made, so it is never reported as a failure.
// check is the command that shows what happened. It answers nil when the
// outcome is known: the platform refused, or the request never left.
func unconfirmedWrite(action string, check string, writeError error) error {
	if writeError == nil || isWriteOutcomeKnown(writeError) {
		return nil
	}
	return withExitCode(exitError, fmt.Errorf(
		"%s: the outcome is unknown, so it may or may not have been done (%w). Check with '%s' before you try again",
		action, writeError, check))
}

// isWriteOutcomeKnown reports whether writeError says by itself what became
// of the request: the platform's own refusal, a request that never reached
// it, or an error that already says the outcome is unknown.
func isWriteOutcomeKnown(writeError error) bool {
	var unexpected *client.UnexpectedResponseError
	if errors.As(writeError, &unexpected) {
		return unexpected.StatusCode < http.StatusInternalServerError ||
			(unexpected.Detail != "" && unexpected.StatusCode != http.StatusInternalServerError)
	}
	var denied *client.PermissionDeniedError
	var restricted *client.BillingRestrictedError
	var unsafePath *client.UnsafeRequestPathError
	var alreadyWorded *client.WriteOutcomeUnknownError
	var connection *net.OpError
	var name *net.DNSError
	var certificate *tls.CertificateVerificationError
	return errors.Is(writeError, client.ErrUnauthorized) || errors.As(writeError, &denied) ||
		errors.As(writeError, &restricted) || errors.As(writeError, &unsafePath) || errors.As(writeError, &alreadyWorded) ||
		(errors.As(writeError, &connection) && connection.Op == "dial") || errors.As(writeError, &name) ||
		errors.As(writeError, &certificate)
}
