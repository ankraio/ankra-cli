package cmd

import (
	"context"

	"ankra/internal/client"
)

// organisationSSOAPIClient is the part of APIClient behind 'ankra org sso'.
type organisationSSOAPIClient interface {
	GetOrganisationSSO(ctx context.Context, organisationID string) (*client.OrganisationSSO, error)
	ConfigureOrganisationSSO(ctx context.Context, organisationID string, request client.ConfigureOrganisationSSORequest) (*client.OrganisationSSO, error)
	UpdateOrganisationSSOPolicy(ctx context.Context, organisationID string, change client.OrganisationSSOPolicyChange) (*client.OrganisationSSO, error)
	DeleteOrganisationSSO(ctx context.Context, organisationID string) (*client.OrganisationSSODeletion, error)
	AddOrganisationSSODomain(ctx context.Context, organisationID string, domain string) (*client.OrganisationSSO, error)
	VerifyOrganisationSSODomain(ctx context.Context, organisationID string, domainID string) (*client.OrganisationSSO, error)
	RemoveOrganisationSSODomain(ctx context.Context, organisationID string, domainID string) (*client.OrganisationSSO, error)
	SetOrganisationSSOGroupMappings(ctx context.Context, organisationID string, mappings []client.OrganisationSSOGroupMapping) (*client.OrganisationSSO, error)
}
