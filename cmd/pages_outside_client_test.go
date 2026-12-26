package cmd

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"ankra/internal/client"
)

// The baseMock stubs of pagesOutsideAPIClient. Every one refuses, so a
// test that reaches a call it did not mock fails on it.

func (m baseMock) ListPagesOutsideSites(context.Context, int, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) ListPagesOutsideGuests(context.Context, int, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) ClosePagesOutside(context.Context, client.PagesCloseOutsideRequest) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) ReopenPagesSite(context.Context, string, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) WritePagesAccessRecord(context.Context, string, string, io.Writer) error {
	return errOperationParityNotMocked
}

func (m baseMock) ListPagesSiteHistory(context.Context, string, int, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) GetPagesSharingDocument(context.Context, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) ChangePagesGrantEnd(context.Context, string, string, *time.Time) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) ResendPagesShareEmail(context.Context, string, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) TakeOverPagesGrant(context.Context, string, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) LetInPagesAsk(context.Context, string, string, *time.Time) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) TurnDownPagesAsks(context.Context, string, []string, bool) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) EndPagesGuestSessions(context.Context, string, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}
