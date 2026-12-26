package cmd

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"ankra/internal/client"
)

// pagesOutsideAPIClient is the part of APIClient behind 'ankra pages outside',
// 'ankra pages history', 'ankra pages asks', 'ankra pages grants' and
// 'ankra pages end-sessions'.
type pagesOutsideAPIClient interface {
	ListPagesOutsideSites(ctx context.Context, limit int, cursor string) (json.RawMessage, error)
	ListPagesOutsideGuests(ctx context.Context, limit int, cursor string) (json.RawMessage, error)
	ClosePagesOutside(ctx context.Context, request client.PagesCloseOutsideRequest) (json.RawMessage, error)
	ReopenPagesSite(ctx context.Context, siteName string, auditID string) (json.RawMessage, error)
	WritePagesAccessRecord(ctx context.Context, from string, to string, out io.Writer) error
	ListPagesSiteHistory(ctx context.Context, siteName string, limit int, cursor string) (json.RawMessage, error)
	GetPagesSharingDocument(ctx context.Context, siteName string) (json.RawMessage, error)
	ChangePagesGrantEnd(ctx context.Context, siteName string, grantID string, endsAt *time.Time) (json.RawMessage, error)
	ResendPagesShareEmail(ctx context.Context, siteName string, grantID string) (json.RawMessage, error)
	TakeOverPagesGrant(ctx context.Context, siteName string, grantID string) (json.RawMessage, error)
	LetInPagesAsk(ctx context.Context, siteName string, askID string, endsAt *time.Time) (json.RawMessage, error)
	TurnDownPagesAsks(ctx context.Context, siteName string, askIDs []string, notify bool) (json.RawMessage, error)
	EndPagesGuestSessions(ctx context.Context, siteName string, grantID string) (json.RawMessage, error)
}
