package client

import (
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// NamespaceInventory is GET /api/v1/clusters/{cluster_id}/namespace-inventory:
// every object in the chosen namespaces with one verdict on how it becomes
// part of a Stack, the Helm releases of those namespaces, and every type the
// platform could not read. Summary counts every object on every page;
// Objects is one page of them.
type NamespaceInventory struct {
	ClusterID  string    `json:"cluster_id"`
	Namespaces []string  `json:"namespaces"`
	ReadAt     time.Time `json:"read_at"`
	// Digest identifies every object version the platform read in the
	// namespaces (uid and resourceVersion of each), not only this page's
	// objects. 'ankra cluster inventory' keeps the first page's digest and
	// ReadAt; a later page whose object set changed is the platform's 409.
	Digest             string                       `json:"digest"`
	Summary            map[string]int               `json:"summary"`
	Releases           []NamespaceInventoryRelease  `json:"releases"`
	Objects            []NamespaceInventoryObject   `json:"objects"`
	TotalObjects       int                          `json:"total_objects"`
	NotRead            []NamespaceInventoryTypeNote `json:"not_read"`
	ReadFromStoredCopy []NamespaceInventoryTypeNote `json:"read_from_stored_copy"`
	Truncated          bool                         `json:"truncated"`
	Continue           string                       `json:"continue,omitempty"`
}

// NamespaceInventoryObject is one object and its verdict. Release, Owner and
// Stack are set whenever their rule matched, whichever verdict won.
type NamespaceInventoryObject struct {
	APIVersion string                       `json:"api_version"`
	Kind       string                       `json:"kind"`
	Namespace  string                       `json:"namespace"`
	Name       string                       `json:"name"`
	UID        string                       `json:"uid"`
	Verdict    string                       `json:"verdict"`
	Carried    bool                         `json:"carried"`
	Reason     string                       `json:"reason,omitempty"`
	Evidence   []NamespaceInventoryEvidence `json:"evidence"`
	Release    *NamespaceInventoryReleaseID `json:"release,omitempty"`
	Owner      *NamespaceInventoryOwner     `json:"owner,omitempty"`
	Stack      *NamespaceInventoryStack     `json:"stack,omitempty"`
	SecretKeys []string                     `json:"secret_keys,omitempty"`
}

// NamespaceInventoryEvidence is one rule that matched, and what it saw.
type NamespaceInventoryEvidence struct {
	Rule   string `json:"rule"`
	Detail string `json:"detail"`
}

// NamespaceInventoryReleaseID names one Helm release.
type NamespaceInventoryReleaseID struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
}

// NamespaceInventoryOwner is the other tool that owns an object: flux,
// argocd, olm, or unknown with the manager label's value as the name.
type NamespaceInventoryOwner struct {
	Tool      string `json:"tool"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
}

// NamespaceInventoryStack names the stack member that owns an object or a
// release.
type NamespaceInventoryStack struct {
	Name       string `json:"name"`
	Member     string `json:"member"`
	MemberKind string `json:"member_kind"`
}

// NamespaceInventoryRelease is one Helm release of the chosen namespaces.
type NamespaceInventoryRelease struct {
	Name           string                   `json:"name"`
	Namespace      string                   `json:"namespace"`
	Status         string                   `json:"status"`
	Revision       int                      `json:"revision"`
	Chart          string                   `json:"chart"`
	AppVersion     string                   `json:"app_version"`
	ManagedByAnkra bool                     `json:"managed_by_ankra"`
	Stack          *NamespaceInventoryStack `json:"stack,omitempty"`
}

// NamespaceInventoryTypeNote is a type the answer says something about: one
// it could not read, or one it read from the platform's synced copy.
// Namespaces is empty when the note holds for every chosen namespace.
type NamespaceInventoryTypeNote struct {
	APIVersion string   `json:"api_version"`
	Kind       string   `json:"kind"`
	Namespaces []string `json:"namespaces,omitempty"`
	Reason     string   `json:"reason"`
	// ListedAt is when the platform's synced copy last completed a full
	// listing of the type; set on a type read from that copy.
	ListedAt *time.Time `json:"listed_at,omitempty"`
}

// NamespaceInventoryOptions selects what one page of the inventory reads.
// Limit 0 is the platform's default page; Continue is the previous page's
// cursor, empty for the first page.
type NamespaceInventoryOptions struct {
	Namespaces []string
	Limit      int
	Continue   string
}

// GetNamespaceInventory reads one page of the namespace inventory of a
// cluster. The platform answers 404 for an organisation the feature is not
// open to, and 409 when the namespaces changed between pages.
func (c *Client) GetNamespaceInventory(clusterID string, options NamespaceInventoryOptions) (*NamespaceInventory, error) {
	query := url.Values{}
	for _, namespace := range options.Namespaces {
		query.Add("namespace", namespace)
	}
	if options.Limit > 0 {
		query.Set("limit", strconv.Itoa(options.Limit))
	}
	if options.Continue != "" {
		query.Set("continue", options.Continue)
	}
	requestURL := fmt.Sprintf("%s/api/v1/clusters/%s/namespace-inventory?%s", c.BaseURL, url.PathEscape(clusterID), query.Encode())
	var response NamespaceInventory
	if err := c.getJSON(requestURL, &response); err != nil {
		return nil, err
	}
	return &response, nil
}
