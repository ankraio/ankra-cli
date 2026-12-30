package client

import (
	"context"
	"net/http"
)

// MachineRecord is one of the platform's records of a machine of a cluster:
// in an inventory with what the cloud provider and the Node list say about
// it, after a retirement with whether it was retired.
type MachineRecord struct {
	Name           string `json:"name"`
	ResourceID     string `json:"resource_id"`
	Role           string `json:"role"`
	NodeGroup      string `json:"node_group"`
	State          string `json:"state"`
	MachineID      string `json:"machine_id"`
	ProviderAnswer string `json:"provider_answer"`
	Node           string `json:"node"`
	Classification string `json:"classification"`
	Retired        *bool  `json:"retired"`
	Reason         string `json:"reason"`
}

// MachineReport is what a finished inventory or retirement found.
type MachineReport struct {
	RowsTotal            *int            `json:"rows_total"`
	RowsListed           int             `json:"rows_listed"`
	NodeList             string          `json:"node_list"`
	Rows                 []MachineRecord `json:"rows"`
	RetirableResourceIDs []string        `json:"retirable_resource_ids"`
	NodesWithoutRow      []string        `json:"nodes_without_row"`
}

// MachineRunResult is a dispatched inventory or retirement. Report is set
// once the run ended within the time the platform waits for it.
type MachineRunResult struct {
	RawDocument `json:"-" yaml:"-"`

	OperationID  string         `json:"operation_id"`
	Status       string         `json:"status"`
	Completed    bool           `json:"completed"`
	Report       *MachineReport `json:"report"`
	ErrorExcerpt string         `json:"error_excerpt"`
}

type retireMachinesRequest struct {
	ResourceIDs []string `json:"resource_ids"`
}

// GetMachineInventory compares the platform's machine records of a cluster of
// the given kind with its cloud provider and its Node list.
func (c *Client) GetMachineInventory(ctx context.Context, kind string, clusterID string) (*MachineRunResult, error) {
	var result MachineRunResult
	if postError := c.sendJSONSlow(ctx, http.MethodPost, c.providerClusterURL(kind, clusterID, "machine-inventory"), nil, &result); postError != nil {
		return nil, postError
	}
	return &result, nil
}

// RetireGoneMachines retires the named machine records whose machine the
// cloud provider no longer has. The platform proves that again for each one.
func (c *Client) RetireGoneMachines(ctx context.Context, kind string, clusterID string, resourceIDs []string) (*MachineRunResult, error) {
	var result MachineRunResult
	request := retireMachinesRequest{ResourceIDs: resourceIDs}
	if postError := c.sendJSONSlow(ctx, http.MethodPost, c.providerClusterURL(kind, clusterID, "machine-inventory/retire"), request, &result); postError != nil {
		return nil, postError
	}
	return &result, nil
}
