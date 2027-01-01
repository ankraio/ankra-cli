package client

import (
	"context"
	"net/http"
)

// BastionHardenRequest names the hardening actions to run. No actions means
// the whole hardening set.
type BastionHardenRequest struct {
	Actions                    []string `json:"actions,omitempty"`
	AcknowledgePasswordLockout bool     `json:"acknowledge_password_lockout,omitempty"`
}

// BastionHardenReport is what a hardening run did.
type BastionHardenReport struct {
	Applied              bool   `json:"applied"`
	Refused              bool   `json:"refused"`
	RefusalReason        string `json:"refusal_reason"`
	Detail               string `json:"detail"`
	FullyEffective       *bool  `json:"fully_effective"`
	FreshConnectionCheck *struct {
		Passed bool   `json:"passed"`
		Detail string `json:"detail"`
	} `json:"fresh_connection_check"`
	Validation *struct {
		Passed bool   `json:"passed"`
		Detail string `json:"detail"`
	} `json:"validation"`
	PrivateRoute *struct {
		Outcome string `json:"outcome"`
	} `json:"private_route"`
}

// BastionHardenResult is a dispatched hardening run. Report is set once the
// job reported within the time the platform waits for it.
type BastionHardenResult struct {
	RawDocument `json:"-" yaml:"-"`

	OperationID  string               `json:"operation_id"`
	Status       string               `json:"status"`
	Completed    bool                 `json:"completed"`
	Report       *BastionHardenReport `json:"report"`
	ErrorExcerpt string               `json:"error_excerpt"`
}

// HardenBastion runs the hardening job on the bastion of a cluster of the
// given kind and waits for its report as long as the platform holds the call.
func (c *Client) HardenBastion(ctx context.Context, kind string, clusterID string, request BastionHardenRequest) (*BastionHardenResult, error) {
	var result BastionHardenResult
	if postError := c.sendJSONSlow(ctx, http.MethodPost, c.providerClusterURL(kind, clusterID, "bastion/harden"), request, &result); postError != nil {
		return nil, postError
	}
	return &result, nil
}
