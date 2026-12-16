package client

import (
	"context"
	"errors"
	"net/http"
)

// Rotating the shared owner credential of a managed service, the one every
// application connected with it reads (cluster ankra-8yhza3). It is two steps
// on the platform, like a retirement or a disconnection: a prepare that
// resolves and stores a plan with a digest and a ten-minute expiry and changes
// nothing, and a confirm that carries that digest and is the only effect. A
// PostgreSQL rotation deletes the owner credential Secret and the operator
// writes it again with a new password; a basic engine's (Valkey, NATS,
// OpenSearch, SeaweedFS, VictoriaLogs, VictoriaMetrics, each once the platform
// offers it) raises the credential generation its credentials template
// renders. Confirming again with the same digest answers where the rotation
// has got to; it never rotates twice.
//
// Every statement in a plan is the platform's own sentence. Enumerations
// (state, effect, credential, outcome, method) are kept as plain strings, so
// a value a newer platform adds decodes and prints as it was sent. Nothing
// here carries a value of the credential: a plan names the Secret, never what
// it holds.

// The states ServiceOwnerCredentialRotation.State takes.
const (
	ServiceOwnerCredentialRotationPending    = "pending"
	ServiceOwnerCredentialRotationExpired    = "expired"
	ServiceOwnerCredentialRotationInProgress = "in_progress"
	ServiceOwnerCredentialRotationSettled    = "settled"
)

// The effects a confirmed ServiceOwnerCredentialRotation reads.
const (
	// ServiceOwnerCredentialRotationAwaiting: the platform has not seen the new
	// Secret yet, and the rotation may still take effect.
	ServiceOwnerCredentialRotationAwaiting = "awaiting"
	// ServiceOwnerCredentialRotationTaken: the new Secret is there; each
	// application on the owner credential needs a deploy to copy it.
	ServiceOwnerCredentialRotationTaken = "taken"
	// ServiceOwnerCredentialRotationLapsed: the rotation never takes effect.
	ServiceOwnerCredentialRotationLapsed = "lapsed"
)

// ServiceOwnerCredentialRotationGenerationBump is the plan method of a basic
// engine's rotation; a PostgreSQL plan names no method.
const ServiceOwnerCredentialRotationGenerationBump = "generation_bump"

// ServiceOwnerCredentialRotationRequest is what a person states when preparing a
// rotation: the generation of the service they read.
type ServiceOwnerCredentialRotationRequest struct {
	ExpectedGeneration int64 `json:"expected_generation"`
}

// ServiceOwnerCredentialRotationConsumer is one connected application environment
// and what the rotation does to it.
type ServiceOwnerCredentialRotationConsumer struct {
	ID               string `json:"id" yaml:"id"`
	ApplicationID    string `json:"application_id" yaml:"application_id"`
	ApplicationName  string `json:"application_name" yaml:"application_name"`
	ClusterID        string `json:"cluster_id" yaml:"cluster_id"`
	Namespace        string `json:"namespace" yaml:"namespace"`
	OnServiceCluster bool   `json:"on_service_cluster" yaml:"on_service_cluster"`
	// Credential is owner, own_role, not_delivered, other_cluster or unknown.
	Credential string `json:"credential" yaml:"credential"`
	RoleState  string `json:"role_state,omitempty" yaml:"role_state,omitempty"`
	// Breaks: the environment cannot connect from the rotation until its
	// next deploy (or, on another cluster, until the new credential is
	// copied to it).
	Breaks    bool   `json:"breaks" yaml:"breaks"`
	Statement string `json:"statement" yaml:"statement"`
}

// ServiceOwnerCredentialRotationStatements are the review's sentences.
type ServiceOwnerCredentialRotationStatements struct {
	WhatHappens string `json:"what_happens" yaml:"what_happens"`
	Breaks      string `json:"breaks" yaml:"breaks"`
	NotAffected string `json:"not_affected" yaml:"not_affected"`
	OtherCopies string `json:"other_copies" yaml:"other_copies"`
	Heal        string `json:"heal" yaml:"heal"`
}

// ServiceOwnerCredentialRotationPlan is what a person reviews before rotating.
type ServiceOwnerCredentialRotationPlan struct {
	SchemaVersion  int    `json:"schema_version" yaml:"schema_version"`
	InstanceID     string `json:"instance_id" yaml:"instance_id"`
	OrganisationID string `json:"organisation_id" yaml:"organisation_id"`
	ActorID        string `json:"actor_id" yaml:"actor_id"`
	ServiceName    string `json:"service_name" yaml:"service_name"`
	ClusterID      string `json:"cluster_id" yaml:"cluster_id"`
	Generation     int64  `json:"generation" yaml:"generation"`
	ExpiresAt      string `json:"expires_at" yaml:"expires_at"`
	// SecretName is the owner credential Secret in the service's namespace;
	// OwnerRole the role or engine user whose credential changes.
	SecretName string `json:"secret_name" yaml:"secret_name"`
	OwnerRole  string `json:"owner_role" yaml:"owner_role"`
	SecretUID  string `json:"secret_uid" yaml:"secret_uid"`
	// Method is generation_bump for a basic engine's rotation, empty for
	// PostgreSQL's. CredentialGeneration is the generation such a rotation
	// raises the credential to, and StackName the stack it writes.
	Method               string                                   `json:"method,omitempty" yaml:"method,omitempty"`
	CredentialGeneration int64                                    `json:"credential_generation,omitempty" yaml:"credential_generation,omitempty"`
	StackResourceID      string                                   `json:"stack_resource_id,omitempty" yaml:"stack_resource_id,omitempty"`
	StackName            string                                   `json:"stack_name,omitempty" yaml:"stack_name,omitempty"`
	Rotations            int                                      `json:"rotations" yaml:"rotations"`
	Consumers            []ServiceOwnerCredentialRotationConsumer `json:"consumers" yaml:"consumers"`
	Breaking             int                                      `json:"breaking" yaml:"breaking"`
	Statements           ServiceOwnerCredentialRotationStatements `json:"statements" yaml:"statements"`
}

// ServiceOwnerCredentialRotationOutcome is what the confirmation observed: what a
// PostgreSQL delete came back with (deleted, not_found, refused,
// not_confirmed), or regenerated once a basic engine's readiness check
// passed with the new Secret.
type ServiceOwnerCredentialRotationOutcome struct {
	Secret     string `json:"secret" yaml:"secret"`
	Note       string `json:"note" yaml:"note"`
	ObservedAt string `json:"observed_at" yaml:"observed_at"`
}

// ServiceOwnerCredentialRotation is one rotation as its preparing person sees it.
type ServiceOwnerCredentialRotation struct {
	ID          string                                 `json:"id" yaml:"id"`
	InstanceID  string                                 `json:"instance_id" yaml:"instance_id"`
	Plan        ServiceOwnerCredentialRotationPlan     `json:"plan" yaml:"plan"`
	Digest      string                                 `json:"digest" yaml:"digest"`
	State       string                                 `json:"state" yaml:"state"`
	CreatedAt   string                                 `json:"created_at" yaml:"created_at"`
	ExpiresAt   string                                 `json:"expires_at" yaml:"expires_at"`
	ConfirmedAt *string                                `json:"confirmed_at" yaml:"confirmed_at"`
	SettledAt   *string                                `json:"settled_at" yaml:"settled_at"`
	Outcome     *ServiceOwnerCredentialRotationOutcome `json:"outcome" yaml:"outcome"`
	// Effect is null until confirmed, then awaiting, taken or lapsed;
	// EffectiveAt is when the platform saw the new Secret.
	Effect      *string `json:"effect" yaml:"effect"`
	EffectiveAt *string `json:"effective_at" yaml:"effective_at"`
}

// PrepareServiceOwnerCredentialRotation prepares a rotation review of a service's
// owner credential. Nothing changes; the review is open for ten minutes.
func (c *Client) PrepareServiceOwnerCredentialRotation(ctx context.Context, instanceID string, request ServiceOwnerCredentialRotationRequest) (*ServiceOwnerCredentialRotation, error) {
	if request.ExpectedGeneration < 1 {
		return nil, errors.New("rotating a service's credential needs the service generation that was read (1 or higher)")
	}
	var rotation ServiceOwnerCredentialRotation
	address := c.servicesURL("/api/v1/org/service-admission/instances/%s/credential-rotations", nil, instanceID)
	if requestError := c.sendJSONContext(ctx, http.MethodPost, address, request, &rotation); requestError != nil {
		return nil, requestError
	}
	return &rotation, nil
}

// ConfirmServiceOwnerCredentialRotation confirms a rotation review by the digest
// the person reviewed. The first confirmation is the call that rotates the
// credential; one repeated with the same digest answers where that rotation
// has got to and rotates nothing.
func (c *Client) ConfirmServiceOwnerCredentialRotation(ctx context.Context, instanceID string, rotationID string, digest string) (*ServiceOwnerCredentialRotation, error) {
	if digest == "" {
		return nil, errors.New("confirming a credential rotation needs the digest that was reviewed")
	}
	var rotation ServiceOwnerCredentialRotation
	address := c.servicesURL("/api/v1/org/service-admission/instances/%s/credential-rotations/%s/confirm", nil, instanceID, rotationID)
	if requestError := c.sendJSONContext(ctx, http.MethodPost, address, serviceConfirmRequest{Digest: digest}, &rotation); requestError != nil {
		return nil, requestError
	}
	return &rotation, nil
}
