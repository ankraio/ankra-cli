package cmd

import (
	"context"
	"encoding/json"

	"ankra/internal/client"
)

// The baseMock stubs of purchasedDomainsAPIClient. Every one refuses, so a
// test that reaches a call it did not mock fails on it.

func (m baseMock) SearchDomainNames(context.Context, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) CheckDomainName(context.Context, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) ListPurchasedDomains(context.Context) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) PurchaseDomain(context.Context, client.DomainPurchaseRequest) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) UpdatePurchasedDomain(context.Context, string, map[string]any) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) ResendDomainVerificationEmail(context.Context, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) GetDomainLandingPage(context.Context) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) SetDomainLandingPage(context.Context, json.RawMessage) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) PreviewDomainLandingPage(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) SetDomainLandingLogo(context.Context, string, []byte) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) DeleteDomainLandingLogo(context.Context) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) GetDomainLandingLogo(context.Context) ([]byte, error) {
	return nil, errOperationParityNotMocked
}
