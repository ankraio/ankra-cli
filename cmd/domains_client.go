package cmd

import (
	"context"
	"encoding/json"

	"ankra/internal/client"
)

// purchasedDomainsAPIClient is the part of APIClient behind 'ankra domains'.
type purchasedDomainsAPIClient interface {
	SearchDomainNames(ctx context.Context, query string) (json.RawMessage, error)
	CheckDomainName(ctx context.Context, name string) (json.RawMessage, error)
	ListPurchasedDomains(ctx context.Context) (json.RawMessage, error)
	PurchaseDomain(ctx context.Context, request client.DomainPurchaseRequest) (json.RawMessage, error)
	UpdatePurchasedDomain(ctx context.Context, purchaseID string, change map[string]any) (json.RawMessage, error)
	ResendDomainVerificationEmail(ctx context.Context, domainID string) (json.RawMessage, error)
	GetDomainLandingPage(ctx context.Context) (json.RawMessage, error)
	SetDomainLandingPage(ctx context.Context, settings json.RawMessage) (json.RawMessage, error)
	PreviewDomainLandingPage(ctx context.Context, purchaseID string, settings json.RawMessage) (json.RawMessage, error)
	GetDomainLandingLogo(ctx context.Context) ([]byte, error)
	SetDomainLandingLogo(ctx context.Context, contentType string, image []byte) (json.RawMessage, error)
	DeleteDomainLandingLogo(ctx context.Context) (json.RawMessage, error)
}
