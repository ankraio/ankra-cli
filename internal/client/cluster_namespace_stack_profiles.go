package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// NamespaceStackMap is how what runs in the chosen namespaces would become
// Stacks, and why.
type NamespaceStackMap struct {
	RawDocument `json:"-" yaml:"-"`

	Namespaces []string `json:"namespaces"`
	Summary    struct {
		Nodes int `json:"nodes"`
		Edges int `json:"edges"`
	} `json:"summary"`
	Stacks []struct {
		Name       string `json:"name"`
		DeployWave *int   `json:"deploy_wave"`
		Reason     string `json:"reason"`
		Members    []struct {
			Name      string `json:"name"`
			Kind      string `json:"kind"`
			Namespace string `json:"namespace"`
			Parents   []struct {
				Name string `json:"name"`
				Kind string `json:"kind"`
			} `json:"parents"`
		} `json:"members"`
	} `json:"stacks"`
	Groups []struct {
		Name   string   `json:"name"`
		Status string   `json:"status"`
		Reason string   `json:"reason"`
		Nodes  []string `json:"nodes"`
	} `json:"groups"`
	Questions []struct {
		Question string `json:"question"`
		Proposed string `json:"proposed"`
	} `json:"questions"`
	NotRead []NamespaceInventoryTypeNote `json:"not_read"`
}

// NamespaceStackMapQuery chooses the namespaces and, with Stack, one
// suggested Stack of them. IncludeGraph adds every object and connection.
type NamespaceStackMapQuery struct {
	Namespaces   []string
	Stack        string
	IncludeGraph bool
}

// GetNamespaceStackMap draws the relationship map. It changes nothing.
func (c *Client) GetNamespaceStackMap(ctx context.Context, clusterID string, mapQuery NamespaceStackMapQuery) (*NamespaceStackMap, error) {
	query := url.Values{"namespace": mapQuery.Namespaces, "include_graph": {fmt.Sprint(mapQuery.IncludeGraph)}}
	if mapQuery.Stack != "" {
		query.Set("stack", mapQuery.Stack)
	}
	requestURL := fmt.Sprintf("%s/api/v1/clusters/%s/namespace-stack-map?%s", c.BaseURL, url.PathEscape(clusterID), query.Encode())
	var relationshipMap NamespaceStackMap
	if getError := c.sendJSONSlow(ctx, http.MethodGet, requestURL, nil, &relationshipMap); getError != nil {
		return nil, getError
	}
	return &relationshipMap, nil
}

// NamespaceStackProfilesRequest writes a stack profile draft for each Stack
// of the plan PlanDigest names. ProfileNames is keyed by Stack.
type NamespaceStackProfilesRequest struct {
	NamespaceStackPlanRequest
	PlanDigest   string            `json:"plan_digest"`
	ProfileNames map[string]string `json:"profile_names,omitempty"`
}

// What became of one Stack's profile draft.
const (
	NamespaceStackProfileCreated      = "created"
	NamespaceStackProfileRefused      = "refused"
	NamespaceStackProfileFailed       = "failed"
	NamespaceStackProfileNotAttempted = "not_attempted"
)

// NamespaceStackProfiles is what became of each Stack's profile draft. Detail
// is set only when the writing stopped before the last one.
type NamespaceStackProfiles struct {
	RawDocument `json:"-" yaml:"-"`

	Profiles []struct {
		Stack             string `json:"stack"`
		Name              string `json:"name"`
		Outcome           string `json:"outcome"`
		DraftID           string `json:"draft_id"`
		ExistingProfileID string `json:"existing_profile_id"`
		Parameters        []struct {
			Name     string `json:"name"`
			Type     string `json:"type"`
			Required bool   `json:"required"`
		} `json:"parameters"`
		WaitsOutside []struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
		} `json:"waits_outside"`
		Warnings []string `json:"warnings"`
		Refusal  string   `json:"refusal"`
		Failure  string   `json:"failure"`
	} `json:"profiles"`
	Detail string `json:"detail"`
}

// CreateNamespaceStackProfiles writes the profile drafts. Each draft is a
// write of its own, so a write that stopped part way is answered like a
// finished one, with every Stack's outcome and Detail set.
func (c *Client) CreateNamespaceStackProfiles(ctx context.Context, clusterID string, profilesRequest NamespaceStackProfilesRequest) (*NamespaceStackProfiles, error) {
	encoded, marshalError := json.Marshal(profilesRequest)
	if marshalError != nil {
		return nil, fmt.Errorf("marshal request: %w", marshalError)
	}
	requestURL := fmt.Sprintf("%s/api/v1/clusters/%s/namespace-stack-profiles", c.BaseURL, url.PathEscape(clusterID))
	request, requestError := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, bytes.NewReader(encoded))
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Content-Type", "application/json")
	statusCode, body, exchangeError := c.exchangeAuthenticated(c.httpClientForSlowWrite(), request)
	if exchangeError != nil {
		return nil, exchangeError
	}
	var written NamespaceStackProfiles
	if statusCode == http.StatusInternalServerError &&
		decodeKeepingRawDocument(body, &written) == nil && len(written.Profiles) > 0 {
		return &written, nil
	}
	if responseError := errorFromResponse(statusCode, body); responseError != nil {
		return nil, responseError
	}
	if decodeError := decodeKeepingRawDocument(body, &written); decodeError != nil {
		return nil, fmt.Errorf("parse response: %w", decodeError)
	}
	return &written, nil
}
