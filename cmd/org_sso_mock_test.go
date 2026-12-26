package cmd

import (
	"context"

	"ankra/internal/client"
)

func (m baseMock) GetOrganisationSSO(ctx context.Context, organisationID string) (*client.OrganisationSSO, error) {
	return nil, nil
}

func (m baseMock) ConfigureOrganisationSSO(ctx context.Context, organisationID string, request client.ConfigureOrganisationSSORequest) (*client.OrganisationSSO, error) {
	return nil, nil
}

func (m baseMock) UpdateOrganisationSSOPolicy(ctx context.Context, organisationID string, change client.OrganisationSSOPolicyChange) (*client.OrganisationSSO, error) {
	return nil, nil
}

func (m baseMock) DeleteOrganisationSSO(ctx context.Context, organisationID string) (*client.OrganisationSSODeletion, error) {
	return nil, nil
}

func (m baseMock) AddOrganisationSSODomain(ctx context.Context, organisationID string, domain string) (*client.OrganisationSSO, error) {
	return nil, nil
}

func (m baseMock) VerifyOrganisationSSODomain(ctx context.Context, organisationID string, domainID string) (*client.OrganisationSSO, error) {
	return nil, nil
}

func (m baseMock) RemoveOrganisationSSODomain(ctx context.Context, organisationID string, domainID string) (*client.OrganisationSSO, error) {
	return nil, nil
}

func (m baseMock) SetOrganisationSSOGroupMappings(ctx context.Context, organisationID string, mappings []client.OrganisationSSOGroupMapping) (*client.OrganisationSSO, error) {
	return nil, nil
}
