package client

import "time"

// ProxmoxLeftBehindVM is one Proxmox VE VM a forced deprovision could not
// delete because its host or jumphost could not be reached: it may still be
// running on the host, outside Ankra.
type ProxmoxLeftBehindVM struct {
	// ProxmoxVMID is the VM's id on its Proxmox VE node (qm's <vmid>).
	ProxmoxVMID string `json:"proxmox_vmid"`
	// Node is the Proxmox VE node the VM was on.
	Node string `json:"node"`
	// Reason is why the platform could not delete it.
	Reason string `json:"reason"`
	// RecordedAt is when the forced teardown gave up on the VM.
	RecordedAt time.Time `json:"recorded_at"`
}

// ProxmoxLeftBehindVMs is the platform's answer to GET
// /api/v1/clusters/proxmox/{id}/left-behind-vms: every VM a forced
// deprovision of the cluster left behind, newest first, readable after the
// cluster record is gone.
type ProxmoxLeftBehindVMs struct {
	ClusterID string                `json:"cluster_id"`
	VMs       []ProxmoxLeftBehindVM `json:"vms"`
	// Truncated is true when the cluster left more VMs behind than one
	// answer lists: VMs is then not the whole list.
	Truncated bool `json:"truncated"`
	// CleanupHint is the platform's sentence on deleting the VMs by hand;
	// empty when none was left behind.
	CleanupHint string `json:"cleanup_hint,omitempty"`
}

// ListProxmoxLeftBehindVMs reads the VMs a forced deprovision of a Proxmox
// VE cluster could not delete. It answers for a cluster whose record the
// deprovision already removed, so the cluster is named by its id.
func (c *Client) ListProxmoxLeftBehindVMs(clusterID string) (*ProxmoxLeftBehindVMs, error) {
	var result ProxmoxLeftBehindVMs
	if readError := c.getJSON(c.providerClusterURL(proxmoxKind, clusterID, "left-behind-vms"), &result); readError != nil {
		return nil, readError
	}
	return &result, nil
}
