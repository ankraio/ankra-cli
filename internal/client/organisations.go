package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type OrganisationSummary struct {
	OrganisationID string  `json:"organisation_id"`
	Name           *string `json:"name"`
	Slug           *string `json:"slug"`
	UserCurrent    bool    `json:"user_current"`
	Status         *string `json:"status"`
	Role           *string `json:"role"`
}

// OrganisationMember mirrors the backend's OrganisationUser: every field is
// nullable (pending invites have an invite_id but no user id).
type OrganisationMember struct {
	ID          *string `json:"id"`
	InviteID    *string `json:"invite_id"`
	Email       *string `json:"email"`
	Status      *string `json:"status"`
	Role        *string `json:"role"`
	UserCurrent *bool   `json:"user_current"`
	// displayName is the sign-in provider's name the platform sends as
	// display_name. It is read but not printed: 'ankra org members -o json'
	// keeps the fields it has always shown.
	displayName string
}

// DisplayName answers the member's name from their sign-in provider, empty
// when the platform sent none.
func (member OrganisationMember) DisplayName() string { return member.displayName }

// UnmarshalJSON reads the member's fields and display_name.
func (member *OrganisationMember) UnmarshalJSON(data []byte) error {
	type plainMember OrganisationMember
	var wire struct {
		plainMember
		DisplayName *string `json:"display_name"`
	}
	if decodeError := json.Unmarshal(data, &wire); decodeError != nil {
		return decodeError
	}
	*member = OrganisationMember(wire.plainMember)
	if wire.DisplayName != nil {
		member.displayName = strings.TrimSpace(*wire.DisplayName)
	}
	return nil
}

// OrganisationFull mirrors the backend's OrganisationFull: the member list
// arrives under the users key.
type OrganisationFull struct {
	OrganisationID string               `json:"organisation_id"`
	Name           *string              `json:"name"`
	Slug           *string              `json:"slug"`
	Members        []OrganisationMember `json:"users"`
	CreatedAt      string               `json:"created_at"`
}

type SwitchOrganisationRequest struct {
	OrganisationID string `json:"organisation_id"`
}

type SwitchOrganisationResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

type CreateOrganisationRequest struct {
	Name    string  `json:"name"`
	Country *string `json:"country,omitempty"`
}

type CreateOrganisationResponse struct {
	OrganisationID string `json:"organisation_id"`
	Slug           string `json:"slug"`
	Message        string `json:"message"`
}

func (c *Client) ListOrganisations() ([]OrganisationSummary, error) {
	url := c.BaseURL + "/api/v1/org/organisation"
	var orgs []OrganisationSummary
	if err := c.getJSON(url, &orgs); err != nil {
		return nil, err
	}
	return orgs, nil
}

func (c *Client) GetOrganisation(orgID string) (*OrganisationFull, error) {
	url := fmt.Sprintf("%s/api/v1/org/organisation/%s", c.BaseURL, url.PathEscape(orgID))
	var org OrganisationFull
	if err := c.getJSON(url, &org); err != nil {
		return nil, err
	}
	return &org, nil
}

func (c *Client) SwitchOrganisation(orgID string) (*SwitchOrganisationResponse, error) {
	url := c.BaseURL + "/api/v1/org/organisation/switch"
	reqBody := SwitchOrganisationRequest{OrganisationID: orgID}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newUnexpectedResponseError("switch failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var switchResp SwitchOrganisationResponse
	if err := json.Unmarshal(body, &switchResp); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &switchResp, nil
}

type InviteUserRequest struct {
	OrganisationID string `json:"organisation_id"`
	InviteeEmail   string `json:"invitee_email"`
	Role           string `json:"role"`
	// ProjectID and ProjectRoleSlug make a project-only membership (role
	// "project"): the member reaches that one project with the project role
	// (admin, operator, member or viewer) and nothing else of the
	// organisation. Both are omitted for every other role.
	ProjectID       *string `json:"project_id,omitempty"`
	ProjectRoleSlug string  `json:"project_role_slug,omitempty"`
}

type InviteUserResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

type RemoveUserRequest struct {
	UserID         string `json:"user_id"`
	OrganisationID string `json:"organisation_id"`
}

type RemoveUserResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

func (c *Client) InviteUserToOrganisation(inviteReq InviteUserRequest) (*InviteUserResponse, error) {
	url := c.BaseURL + "/api/v1/org/organisation/invite"
	payload, err := json.Marshal(inviteReq)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, inviteError(resp.StatusCode, body)
	}

	var inviteResp InviteUserResponse
	if err := json.Unmarshal(body, &inviteResp); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &inviteResp, nil
}

// inviteError keeps the platform's own sentence for a refused invite: a 403
// (not an admin, or a role past the inviter's grant ceiling) is a role
// refusal, a 404 ("Project not found in this organisation") a missing
// target, anything else carrying a detail string that string. A body with no
// string detail (a 422 validation list) is shown redacted, as before.
func inviteError(statusCode int, body []byte) error {
	if statusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if denied := PermissionDeniedFromResponse(statusCode, body); denied != nil {
		return denied
	}
	if detail := detailFromBody(body); detail != "" {
		if statusCode == http.StatusForbidden {
			return &PermissionDeniedError{Detail: detail}
		}
		return newBackendDetailError(statusCode, detail)
	}
	return newUnexpectedResponseError("invite failed", statusCode, redactedBodyForError(body, 500))
}

func (c *Client) RemoveUserFromOrganisation(removeReq RemoveUserRequest) (*RemoveUserResponse, error) {
	url := c.BaseURL + "/api/v1/org/organisation/user"
	payload, err := json.Marshal(removeReq)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequest(http.MethodDelete, url, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newUnexpectedResponseError("remove failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var removeResp RemoveUserResponse
	if err := json.Unmarshal(body, &removeResp); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &removeResp, nil
}

func (c *Client) CreateOrganisation(name string, country *string) (*CreateOrganisationResponse, error) {
	url := c.BaseURL + "/api/v1/org/organisation"
	reqBody := CreateOrganisationRequest{Name: name, Country: country}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, newUnexpectedResponseError("create failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var createResp CreateOrganisationResponse
	if err := json.Unmarshal(body, &createResp); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &createResp, nil
}
