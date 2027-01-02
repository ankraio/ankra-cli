package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
)

// These are the fields used for display and name resolution. Structured output
// retains the entire platform response, including new fields unknown to this CLI.
type Box struct {
	ID                 uuid.UUID `json:"id"`
	Name               string    `json:"name"`
	Zone               string    `json:"zone"`
	Location           string    `json:"location"`
	Size               string    `json:"size"`
	Template           string    `json:"template"`
	SourceSnapshotName string    `json:"source_snapshot_name,omitempty"`
	State              string    `json:"state"`
	KeepsMemory        bool      `json:"keeps_memory"`
	SnapshotCount      *int      `json:"snapshot_count"`
	CreatedBy          string    `json:"created_by"`
	CreatedAt          string    `json:"created_at"`
	LastUsedAt         string    `json:"last_used_at,omitempty"`
	FailureReason      string    `json:"failure_reason,omitempty"`
	Recovery           string    `json:"recovery,omitempty"`
	Settings           struct {
		IdleMinutes   int    `json:"idle_minutes"`
		WakeOnConnect bool   `json:"wake_on_connect"`
		Reach         string `json:"reach"`
		NetworkID     string `json:"network_id,omitempty"`
	} `json:"settings"`
}

type BoxResponse struct {
	RawDocument `json:"-" yaml:"-"`
	Box         Box `json:"box"`
}

type BoxList struct {
	RawDocument `json:"-" yaml:"-"`
	Boxes       []Box          `json:"boxes"`
	NextCursor  string         `json:"next_cursor,omitempty"`
	Placements  []BoxPlacement `json:"placements"`
}

type BoxPlacement struct {
	Location string `json:"location"`
	Zone     string `json:"zone"`
	Rates    []struct {
		Size             string `json:"size"`
		HourlyMillicents int    `json:"hourly_millicents"`
		MonthlyCapCents  int    `json:"monthly_cap_cents"`
	} `json:"rates"`
}

type BoxCreate struct {
	Name       string    `json:"name"`
	Zone       string    `json:"zone"`
	Location   string    `json:"location"`
	Size       string    `json:"size"`
	Template   string    `json:"template,omitempty"`
	SnapshotID uuid.UUID `json:"snapshot_id,omitzero"`
}

type BoxChange struct {
	IdleMinutes   *int      `json:"idle_minutes,omitempty"`
	WakeOnConnect *bool     `json:"wake_on_connect,omitempty"`
	Reach         string    `json:"reach,omitempty"`
	NetworkID     uuid.UUID `json:"network_id,omitzero"`
}

type BoxFork struct {
	RawDocument        `json:"-" yaml:"-"`
	Boxes              []Box `json:"boxes"`
	CopiesSavedSecrets bool  `json:"copies_saved_secrets"`
}

type BoxPort struct {
	RawDocument `json:"-" yaml:"-"`
	Port        int    `json:"port"`
	Access      string `json:"access"`
	URL         string `json:"url"`
}

type BoxPortList struct {
	RawDocument `json:"-" yaml:"-"`
	Ports       []BoxPort `json:"ports"`
}

type BoxSnapshot struct {
	RawDocument `json:"-" yaml:"-"`
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	CreatedAt   string    `json:"created_at"`
	SizeBytes   int64     `json:"size_bytes,omitempty"`
	State       string    `json:"state"`
}

type BoxSnapshotList struct {
	RawDocument `json:"-" yaml:"-"`
	Snapshots   []BoxSnapshot `json:"snapshots"`
}

type BoxHistory struct {
	RawDocument `json:"-" yaml:"-"`
	Events      []struct {
		OccurredAt string `json:"occurred_at"`
		Actor      string `json:"actor"`
		Via        string `json:"via"`
		Action     string `json:"action"`
		Detail     string `json:"detail"`
	} `json:"events"`
	NextCursor string `json:"next_cursor,omitempty"`
}

type BoxUsage struct {
	RawDocument      `json:"-" yaml:"-"`
	Month            string `json:"month"`
	AwakeSeconds     int64  `json:"awake_seconds"`
	HourlyMillicents int    `json:"hourly_millicents"`
	MonthlyCapCents  int    `json:"monthly_cap_cents"`
	CostMillicents   int64  `json:"cost_millicents"`
}

type BoxQuery struct {
	Name, State, Cursor string
	Limit               int
}

func (query BoxQuery) suffix() string {
	values := url.Values{}
	for name, value := range map[string]string{"name": query.Name, "state": query.State, "cursor": query.Cursor} {
		if value != "" {
			values.Set(name, value)
		}
	}
	if query.Limit > 0 {
		values.Set("limit", strconv.Itoa(query.Limit))
	}
	if len(values) == 0 {
		return ""
	}
	return "?" + values.Encode()
}

const boxesPath = "/api/v1/org/boxes"

func boxRequest[T any](ctx context.Context, c *Client, method, path string, payload any) (*T, error) {
	var out T
	if err := c.sendJSONContext(ctx, method, c.BaseURL+path, payload, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ErrBoxKeyReused distinguishes a changed request from a quota refusal.
// Both are HTTP 422, but only one can be fixed by changing the invocation.
var ErrBoxKeyReused = errors.New("use a new idempotency key for a different request")

// Create and fork accept an idempotency key. Command launches use a separate run receipt.
func boxCreateRequest[T any](ctx context.Context, c *Client, path string, payload any, key string) (*T, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if key == "" {
		key = uuid.NewString()
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", key)
	status, response, err := c.exchangeAuthenticated(c.HTTP, request)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnprocessableEntity {
		var problem struct {
			Reason string `json:"reason"`
		}
		if json.Unmarshal(response, &problem) == nil && problem.Reason == "idempotency_key_reused" {
			return nil, ErrBoxKeyReused
		}
	}
	if err := errorFromResponse(status, response); err != nil {
		return nil, err
	}
	var out T
	if err = decodeKeepingRawDocument(response, &out); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &out, nil
}

func (c *Client) ListBoxes(ctx context.Context, query BoxQuery) (*BoxList, error) {
	return boxRequest[BoxList](ctx, c, http.MethodGet, boxesPath+query.suffix(), nil)
}

func (c *Client) CreateBox(ctx context.Context, input BoxCreate, key string) (*BoxResponse, error) {
	return boxCreateRequest[BoxResponse](ctx, c, boxesPath, input, key)
}

func (c *Client) GetBox(ctx context.Context, id uuid.UUID) (*BoxResponse, error) {
	return boxRequest[BoxResponse](ctx, c, http.MethodGet, boxesPath+"/"+id.String(), nil)
}

func (c *Client) DeleteBox(ctx context.Context, id uuid.UUID) (*BoxResponse, error) {
	return boxRequest[BoxResponse](ctx, c, http.MethodDelete, boxesPath+"/"+id.String(), nil)
}

func (c *Client) PauseBox(ctx context.Context, id uuid.UUID) (*BoxResponse, error) {
	return boxRequest[BoxResponse](ctx, c, http.MethodPost, boxesPath+"/"+id.String()+"/pause", nil)
}

func (c *Client) ResumeBox(ctx context.Context, id uuid.UUID) (*BoxResponse, error) {
	return boxRequest[BoxResponse](ctx, c, http.MethodPost, boxesPath+"/"+id.String()+"/resume", nil)
}

func (c *Client) ResizeBox(ctx context.Context, id uuid.UUID, size string) (*BoxResponse, error) {
	return boxRequest[BoxResponse](ctx, c, http.MethodPost, boxesPath+"/"+id.String()+"/resize", map[string]string{"size": size})
}

func (c *Client) UpdateBox(ctx context.Context, id uuid.UUID, change BoxChange) (*BoxResponse, error) {
	return boxRequest[BoxResponse](ctx, c, http.MethodPatch, boxesPath+"/"+id.String(), change)
}

func (c *Client) ForkBox(ctx context.Context, id uuid.UUID, name string, count int, key string) (*BoxFork, error) {
	return boxCreateRequest[BoxFork](ctx, c, boxesPath+"/"+id.String()+"/fork", map[string]any{"name": name, "count": count}, key)
}

func (c *Client) ListBoxPorts(ctx context.Context, id uuid.UUID) (*BoxPortList, error) {
	return boxRequest[BoxPortList](ctx, c, http.MethodGet, boxesPath+"/"+id.String()+"/ports", nil)
}

func (c *Client) PublishBoxPort(ctx context.Context, id uuid.UUID, port int, access string) (*BoxPort, error) {
	return boxRequest[BoxPort](ctx, c, http.MethodPost, boxesPath+"/"+id.String()+"/ports", map[string]any{"port": port, "access": access})
}

func (c *Client) UnpublishBoxPort(ctx context.Context, id uuid.UUID, port int) error {
	return c.sendJSONContext(ctx, http.MethodDelete, c.BaseURL+boxesPath+"/"+id.String()+"/ports/"+strconv.Itoa(port), nil, nil)
}

func (c *Client) ListBoxSnapshots(ctx context.Context, id uuid.UUID) (*BoxSnapshotList, error) {
	return boxRequest[BoxSnapshotList](ctx, c, http.MethodGet, boxesPath+"/"+id.String()+"/snapshots", nil)
}

func (c *Client) SaveBoxSnapshot(ctx context.Context, id uuid.UUID, name string) (*BoxSnapshot, error) {
	return boxRequest[BoxSnapshot](ctx, c, http.MethodPost, boxesPath+"/"+id.String()+"/snapshots", map[string]string{"name": name})
}

func (c *Client) DeleteBoxSnapshot(ctx context.Context, id uuid.UUID, snapshotID uuid.UUID) (*BoxSnapshot, error) {
	return boxRequest[BoxSnapshot](ctx, c, http.MethodDelete, boxesPath+"/"+id.String()+"/snapshots/"+snapshotID.String(), nil)
}

func (c *Client) RestoreBoxSnapshot(ctx context.Context, id uuid.UUID, snapshotID uuid.UUID) (*BoxResponse, error) {
	return boxRequest[BoxResponse](ctx, c, http.MethodPost, boxesPath+"/"+id.String()+"/snapshots/"+snapshotID.String()+"/restore", nil)
}

func (c *Client) GetBoxHistory(ctx context.Context, id uuid.UUID, cursor string, limit int) (*BoxHistory, error) {
	return boxRequest[BoxHistory](ctx, c, http.MethodGet, boxesPath+"/"+id.String()+"/history"+(BoxQuery{Cursor: cursor, Limit: limit}).suffix(), nil)
}

func (c *Client) GetBoxUsage(ctx context.Context, id uuid.UUID) (*BoxUsage, error) {
	return boxRequest[BoxUsage](ctx, c, http.MethodGet, boxesPath+"/"+id.String()+"/usage", nil)
}
