package client

import (
	"encoding/json"
	"net/http"
	neturl "net/url"
	"strconv"
)

const (
	alertDestinationsBasePath  = "/api/v1/org/alerts/integrations"
	notificationRoutesBasePath = "/api/v1/org/notifications/routes"
)

// AlertDestination mirrors the backend's IntegrationItem for the alert
// webhook integrations under /api/v1/org/alerts/integrations. The URL is
// masked ("https://***") on every read so a webhook secret never round-trips
// through the CLI; a channel-based Slack or Teams destination carries a
// channel_id instead and answers a null URL.
type AlertDestination struct {
	ID          string  `json:"id" yaml:"id"`
	Name        string  `json:"name" yaml:"name"`
	URL         *string `json:"url" yaml:"url"`
	ChannelID   *string `json:"channel_id" yaml:"channel_id"`
	ChannelName *string `json:"channel_name" yaml:"channel_name"`
	// IntegrationType is the receiver (slack, teams, discord, pagerduty,
	// custom); empty from a backend that predates the field. TeamsTenantID
	// travels with Teams channel destinations.
	IntegrationType string  `json:"integration_type,omitempty" yaml:"integration_type,omitempty"`
	TeamsTenantID   *string `json:"teams_tenant_id" yaml:"teams_tenant_id"`
	Description     *string `json:"description" yaml:"description"`
	Template        *string `json:"template" yaml:"template"`
	Enabled         bool    `json:"enabled" yaml:"enabled"`
	OrganisationID  *string `json:"organisation_id" yaml:"organisation_id"`
	CreatedAt       string  `json:"created_at" yaml:"created_at"`
	UpdatedAt       string  `json:"updated_at" yaml:"updated_at"`
	// Health is whether the destination is delivering, as the platform's
	// destination health check last judged it. Nil from a platform that
	// predates the field, which says nothing either way.
	Health *AlertDestinationHealth `json:"health,omitempty" yaml:"health,omitempty"`
}

// Destination health states. Unknown is not healthy: a destination with no
// evidence either way, one not judged yet, or one whose verdict is more than
// an hour old. A client must not count it as delivering.
const (
	AlertDestinationHealthy = "healthy"
	AlertDestinationFailing = "failing"
	AlertDestinationUnknown = "unknown"
)

// AlertDestinationHealth is the platform's verdict on one destination.
// Reason is set only while State is failing; LastFailureAt is the latest
// failed delivery the check saw, whatever the current State.
type AlertDestinationHealth struct {
	State         string  `json:"state" yaml:"state"`
	Reason        *string `json:"reason" yaml:"reason"`
	LastFailureAt *string `json:"last_failure_at" yaml:"last_failure_at"`
	JudgedAt      *string `json:"judged_at" yaml:"judged_at"`
}

// AlertDestinationPagination is the page envelope of the destinations list.
type AlertDestinationPagination struct {
	Page       int `json:"page" yaml:"page"`
	PageSize   int `json:"page_size" yaml:"page_size"`
	TotalCount int `json:"total_count" yaml:"total_count"`
	TotalPages int `json:"total_pages" yaml:"total_pages"`
}

// AlertDestinationList is the GET /api/v1/org/alerts/integrations body.
type AlertDestinationList struct {
	Items      []AlertDestination         `json:"items" yaml:"items"`
	Pagination AlertDestinationPagination `json:"pagination" yaml:"pagination"`
}

// ListAlertDestinationsOptions narrows the destinations list. Enabled nil
// lists both enabled and disabled destinations.
type ListAlertDestinationsOptions struct {
	Page     int
	PageSize int
	Search   string
	Enabled  *bool
}

// CreateAlertDestinationRequest is the POST body. URL is required unless
// ChannelID is set (a channel-based Slack or Teams destination); a Teams
// channel additionally needs TeamsTenantID. IntegrationType defaults to
// "slack" and Enabled to true when omitted.
type CreateAlertDestinationRequest struct {
	Name            string  `json:"name"`
	URL             *string `json:"url,omitempty"`
	ChannelID       *string `json:"channel_id,omitempty"`
	ChannelName     *string `json:"channel_name,omitempty"`
	TeamsTenantID   *string `json:"teams_tenant_id,omitempty"`
	IntegrationType *string `json:"integration_type,omitempty"`
	Description     *string `json:"description,omitempty"`
	Template        *string `json:"template,omitempty"`
	Enabled         *bool   `json:"enabled,omitempty"`
}

// UpdateAlertDestinationRequest is the PUT body; every member is optional
// and an omitted member keeps its current value.
type UpdateAlertDestinationRequest struct {
	Name          *string `json:"name,omitempty"`
	URL           *string `json:"url,omitempty"`
	ChannelID     *string `json:"channel_id,omitempty"`
	ChannelName   *string `json:"channel_name,omitempty"`
	TeamsTenantID *string `json:"teams_tenant_id,omitempty"`
	Description   *string `json:"description,omitempty"`
	Template      *string `json:"template,omitempty"`
	Enabled       *bool   `json:"enabled,omitempty"`
}

// DeleteAlertDestinationResult is the DELETE body.
type DeleteAlertDestinationResult struct {
	Success bool   `json:"success" yaml:"success"`
	Message string `json:"message" yaml:"message"`
}

// AlertDestinationTestResult is the outcome of firing a sample payload at a
// destination (POST .../{id}/test) or at an ad-hoc URL (POST .../test-url).
// StatusCode and ResponseTimeMS are null when the request never completed.
type AlertDestinationTestResult struct {
	Success        bool     `json:"success" yaml:"success"`
	StatusCode     *int     `json:"status_code" yaml:"status_code"`
	ResponseTimeMS *float64 `json:"response_time_ms" yaml:"response_time_ms"`
	Error          *string  `json:"error" yaml:"error"`
}

// TestAlertDestinationURLRequest is the POST .../test-url body.
type TestAlertDestinationURLRequest struct {
	URL      string  `json:"url"`
	Template *string `json:"template,omitempty"`
}

// SlackChannel is one conversation the Ankra Slack bot can post to.
type SlackChannel struct {
	ID        string `json:"id" yaml:"id"`
	Name      string `json:"name" yaml:"name"`
	IsPrivate bool   `json:"is_private" yaml:"is_private"`
}

// SlackChannelList is the GET .../integrations/slack/channels body. The
// endpoint answers 404 when no Slack workspace is connected to the
// organisation and 503 when the Slack bot service is not configured.
type SlackChannelList struct {
	TeamID   string         `json:"team_id" yaml:"team_id"`
	TeamName *string        `json:"team_name" yaml:"team_name"`
	Channels []SlackChannel `json:"channels" yaml:"channels"`
}

// TeamsChannel is one channel of a team the Ankra Teams bot is installed in.
type TeamsChannel struct {
	ID       string `json:"id" yaml:"id"`
	Name     string `json:"name" yaml:"name"`
	TeamID   string `json:"team_id" yaml:"team_id"`
	TeamName string `json:"team_name" yaml:"team_name"`
	TenantID string `json:"tenant_id" yaml:"tenant_id"`
}

// TeamsChannelList is the GET .../integrations/teams/channels body. The
// endpoint answers 404 when no Teams tenant is connected and 503 when the
// Teams bot service is not configured.
type TeamsChannelList struct {
	Channels []TeamsChannel `json:"channels" yaml:"channels"`
}

// NotificationRoute mirrors one routing rule under
// /api/v1/org/notifications/routes: a notification matching every non-null
// filter (kind, severity, cluster_id, source_id, application_id,
// reference_pattern) is delivered to (mode
// "include") or withheld from (mode "exclude") the destination. Routes are
// evaluated in ascending priority; StopOnMatch ends the walk at this rule.
type NotificationRoute struct {
	ID             string   `json:"id" yaml:"id"`
	OrganisationID string   `json:"organisation_id" yaml:"organisation_id"`
	Kind           *string  `json:"kind" yaml:"kind"`
	Kinds          []string `json:"kinds" yaml:"kinds"`
	KindsNegated   bool     `json:"kinds_negated" yaml:"kinds_negated"`
	Severity       *string  `json:"severity" yaml:"severity"`
	ClusterID      *string  `json:"cluster_id" yaml:"cluster_id"`
	SourceID       *string  `json:"source_id" yaml:"source_id"`
	// ApplicationID limits the route to one application's notifications,
	// and ReferencePattern to the branches, tags or pull requests a glob
	// matches ("main", "release/*", "pull/*").
	ApplicationID    *string `json:"application_id" yaml:"application_id"`
	ReferencePattern *string `json:"reference_pattern" yaml:"reference_pattern"`
	DestinationID    string  `json:"destination_id" yaml:"destination_id"`
	// ProjectID is the project whose notifications the route delivers; nil
	// means organisation-wide (every project's notifications and the
	// organisation's own).
	ProjectID   *string `json:"project_id" yaml:"project_id"`
	Priority    int     `json:"priority" yaml:"priority"`
	StopOnMatch bool    `json:"stop_on_match" yaml:"stop_on_match"`
	Mode        string  `json:"mode" yaml:"mode"`
	Enabled     bool    `json:"enabled" yaml:"enabled"`
	CreatedAt   string  `json:"created_at" yaml:"created_at"`
	UpdatedAt   string  `json:"updated_at" yaml:"updated_at"`
}

// NotificationRouteList is the GET /api/v1/org/notifications/routes body.
type NotificationRouteList struct {
	Items []NotificationRoute `json:"items" yaml:"items"`
}

// CreateNotificationRouteRequest is the POST body. Only DestinationID is
// required; the backend defaults priority to 100, stop_on_match to false,
// mode to "include", and enabled to true for omitted members.
//
// project_id is tri-state on the wire: absent scopes the route to the
// caller's current project, null makes it organisation-wide, and an id
// scopes it to that project. ProjectIDSet says whether the member is sent;
// with it set, a nil ProjectID is sent as null.
type CreateNotificationRouteRequest struct {
	DestinationID    string   `json:"destination_id"`
	Kind             *string  `json:"kind,omitempty"`
	Kinds            []string `json:"kinds,omitempty"`
	KindsNegated     *bool    `json:"kinds_negated,omitempty"`
	Severity         *string  `json:"severity,omitempty"`
	ClusterID        *string  `json:"cluster_id,omitempty"`
	SourceID         *string  `json:"source_id,omitempty"`
	ApplicationID    *string  `json:"application_id,omitempty"`
	ReferencePattern *string  `json:"reference_pattern,omitempty"`
	Priority         *int     `json:"priority,omitempty"`
	StopOnMatch      *bool    `json:"stop_on_match,omitempty"`
	Mode             *string  `json:"mode,omitempty"`
	Enabled          *bool    `json:"enabled,omitempty"`
	ProjectID        *string  `json:"-"`
	ProjectIDSet     bool     `json:"-"`
}

// MarshalJSON writes project_id only when ProjectIDSet, as null for an
// organisation-wide route; every other member keeps its omitempty tag.
func (request CreateNotificationRouteRequest) MarshalJSON() ([]byte, error) {
	type plainCreateNotificationRouteRequest CreateNotificationRouteRequest
	encoded, marshalError := json.Marshal(plainCreateNotificationRouteRequest(request))
	if marshalError != nil || !request.ProjectIDSet {
		return encoded, marshalError
	}
	var body map[string]json.RawMessage
	if unmarshalError := json.Unmarshal(encoded, &body); unmarshalError != nil {
		return nil, unmarshalError
	}
	projectID, projectMarshalError := json.Marshal(request.ProjectID)
	if projectMarshalError != nil {
		return nil, projectMarshalError
	}
	body["project_id"] = projectID
	return json.Marshal(body)
}

// UpdateNotificationRouteRequest is the PATCH body. The backend applies
// only the members present in the JSON document, so a nil member is left
// out of the wire body entirely rather than sent as null.
type UpdateNotificationRouteRequest struct {
	DestinationID    *string  `json:"destination_id,omitempty"`
	Kind             *string  `json:"kind,omitempty"`
	Kinds            []string `json:"kinds,omitempty"`
	KindsNegated     *bool    `json:"kinds_negated,omitempty"`
	Severity         *string  `json:"severity,omitempty"`
	ClusterID        *string  `json:"cluster_id,omitempty"`
	SourceID         *string  `json:"source_id,omitempty"`
	ApplicationID    *string  `json:"application_id,omitempty"`
	ReferencePattern *string  `json:"reference_pattern,omitempty"`
	Priority         *int     `json:"priority,omitempty"`
	StopOnMatch      *bool    `json:"stop_on_match,omitempty"`
	Mode             *string  `json:"mode,omitempty"`
	Enabled          *bool    `json:"enabled,omitempty"`
}

// PreviewNotificationRoutesRequest is the POST .../routes/preview body: the
// hypothetical notification to resolve. AlertID names the alert whose own
// destinations compete with the routing rules, and is what lets the preview
// report the de-duplication instead of over-promising deliveries.
type PreviewNotificationRoutesRequest struct {
	Kind      string  `json:"kind"`
	Severity  string  `json:"severity"`
	ClusterID *string `json:"cluster_id,omitempty"`
	SourceID  *string `json:"source_id,omitempty"`
	AlertID   *string `json:"alert_id,omitempty"`
	// ApplicationID and Reference describe what the hypothetical
	// notification is about, for routes scoped by application or reference
	// pattern. Reference is concrete: refs/heads/<branch>, pull/<number>.
	ApplicationID *string `json:"application_id,omitempty"`
	Reference     *string `json:"reference,omitempty"`
	// ProjectID evaluates the walk as a notification of that project;
	// omitted, the backend uses the caller's project scope.
	ProjectID *string `json:"project_id,omitempty"`
}

// NotificationRoutePreviewDelivery is one destination the notification
// would, or would not, reach.
type NotificationRoutePreviewDelivery struct {
	DestinationID   string  `json:"destination_id" yaml:"destination_id"`
	DestinationName string  `json:"destination_name" yaml:"destination_name"`
	Via             string  `json:"via" yaml:"via"`
	RouteID         *string `json:"route_id" yaml:"route_id"`
	Reason          string  `json:"reason" yaml:"reason"`
}

// NotificationRoutePreviewEvaluation is one routing rule's fate in the walk.
type NotificationRoutePreviewEvaluation struct {
	RouteID       string `json:"route_id" yaml:"route_id"`
	DestinationID string `json:"destination_id" yaml:"destination_id"`
	Priority      int    `json:"priority" yaml:"priority"`
	Mode          string `json:"mode" yaml:"mode"`
	StopOnMatch   bool   `json:"stop_on_match" yaml:"stop_on_match"`
	Matched       bool   `json:"matched" yaml:"matched"`
	Outcome       string `json:"outcome" yaml:"outcome"`
	Reason        string `json:"reason" yaml:"reason"`
}

// NotificationRoutePreview is the dry-run answer to "this notification would
// be delivered to: ...".
type NotificationRoutePreview struct {
	Kind          string  `json:"kind" yaml:"kind"`
	Severity      string  `json:"severity" yaml:"severity"`
	ClusterID     *string `json:"cluster_id" yaml:"cluster_id"`
	SourceID      *string `json:"source_id" yaml:"source_id"`
	AlertID       *string `json:"alert_id" yaml:"alert_id"`
	ApplicationID *string `json:"application_id" yaml:"application_id"`
	Reference     *string `json:"reference" yaml:"reference"`
	// ProjectID is the project the walk evaluated; nil is the organisation.
	ProjectID           *string                              `json:"project_id" yaml:"project_id"`
	Routable            bool                                 `json:"routable" yaml:"routable"`
	RoutableReason      string                               `json:"routable_reason" yaml:"routable_reason"`
	Deliveries          []NotificationRoutePreviewDelivery   `json:"deliveries" yaml:"deliveries"`
	Suppressed          []NotificationRoutePreviewDelivery   `json:"suppressed" yaml:"suppressed"`
	RouteEvaluations    []NotificationRoutePreviewEvaluation `json:"route_evaluations" yaml:"route_evaluations"`
	HomeDestinationUsed bool                                 `json:"home_destination_used" yaml:"home_destination_used"`
}

// NotificationRouteTestResult is the 202 body of POST .../routes/{id}/test:
// the id of the sample delivery queued through the notification outbox.
type NotificationRouteTestResult struct {
	DeliveryID string `json:"delivery_id" yaml:"delivery_id"`
}

type alertDestinationEnvelope struct {
	Item AlertDestination `json:"item"`
}

func (c *Client) alertDestinationURL(destinationID string) string {
	return c.BaseURL + alertDestinationsBasePath + "/" + neturl.PathEscape(destinationID)
}

func (c *Client) notificationRouteURL(routeID string) string {
	return c.BaseURL + notificationRoutesBasePath + "/" + neturl.PathEscape(routeID)
}

// ListAlertDestinations pages through the organisation's alert destinations.
func (c *Client) ListAlertDestinations(options ListAlertDestinationsOptions) (*AlertDestinationList, error) {
	query := neturl.Values{}
	if options.Page > 0 {
		query.Set("page", strconv.Itoa(options.Page))
	}
	if options.PageSize > 0 {
		query.Set("page_size", strconv.Itoa(options.PageSize))
	}
	if options.Search != "" {
		query.Set("search", options.Search)
	}
	if options.Enabled != nil {
		query.Set("enabled", strconv.FormatBool(*options.Enabled))
	}
	requestURL := c.BaseURL + alertDestinationsBasePath
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	var list AlertDestinationList
	if listError := c.sendJSON(http.MethodGet, requestURL, nil, &list); listError != nil {
		return nil, listError
	}
	return &list, nil
}

// GetAlertDestination fetches one destination by id.
func (c *Client) GetAlertDestination(destinationID string) (*AlertDestination, error) {
	var envelope alertDestinationEnvelope
	if getError := c.sendJSON(http.MethodGet, c.alertDestinationURL(destinationID), nil, &envelope); getError != nil {
		return nil, getError
	}
	return &envelope.Item, nil
}

// CreateAlertDestination registers a new destination. A duplicate name
// answers 400 with the backend's detail.
func (c *Client) CreateAlertDestination(request CreateAlertDestinationRequest) (*AlertDestination, error) {
	var envelope alertDestinationEnvelope
	if createError := c.sendJSON(http.MethodPost, c.BaseURL+alertDestinationsBasePath, request, &envelope); createError != nil {
		return nil, createError
	}
	return &envelope.Item, nil
}

// UpdateAlertDestination changes the members set on request and leaves the
// rest untouched.
func (c *Client) UpdateAlertDestination(destinationID string, request UpdateAlertDestinationRequest) (*AlertDestination, error) {
	var envelope alertDestinationEnvelope
	if updateError := c.sendJSON(http.MethodPut, c.alertDestinationURL(destinationID), request, &envelope); updateError != nil {
		return nil, updateError
	}
	return &envelope.Item, nil
}

// DeleteAlertDestination removes a destination.
func (c *Client) DeleteAlertDestination(destinationID string) (*DeleteAlertDestinationResult, error) {
	var result DeleteAlertDestinationResult
	if deleteError := c.sendJSON(http.MethodDelete, c.alertDestinationURL(destinationID), nil, &result); deleteError != nil {
		return nil, deleteError
	}
	return &result, nil
}

// TestAlertDestination fires a sample payload at a stored destination. A
// delivery failure is reported inside the result, not as an error.
func (c *Client) TestAlertDestination(destinationID string) (*AlertDestinationTestResult, error) {
	var result AlertDestinationTestResult
	if testError := c.sendJSON(http.MethodPost, c.alertDestinationURL(destinationID)+"/test", nil, &result); testError != nil {
		return nil, testError
	}
	return &result, nil
}

// TestAlertDestinationURL fires a sample payload at an ad-hoc webhook URL
// before it is stored as a destination.
func (c *Client) TestAlertDestinationURL(request TestAlertDestinationURLRequest) (*AlertDestinationTestResult, error) {
	var result AlertDestinationTestResult
	if testError := c.sendJSON(http.MethodPost, c.BaseURL+alertDestinationsBasePath+"/test-url", request, &result); testError != nil {
		return nil, testError
	}
	return &result, nil
}

// ListSlackChannels lists the conversations the Ankra Slack bot can post to
// in the organisation's connected workspace.
func (c *Client) ListSlackChannels() (*SlackChannelList, error) {
	var list SlackChannelList
	if listError := c.sendJSON(http.MethodGet, c.BaseURL+alertDestinationsBasePath+"/slack/channels", nil, &list); listError != nil {
		return nil, listError
	}
	return &list, nil
}

// ListTeamsChannels lists the channels of every team the Ankra Teams bot is
// installed in across the organisation's bound tenants.
func (c *Client) ListTeamsChannels() (*TeamsChannelList, error) {
	var list TeamsChannelList
	if listError := c.sendJSON(http.MethodGet, c.BaseURL+alertDestinationsBasePath+"/teams/channels", nil, &list); listError != nil {
		return nil, listError
	}
	return &list, nil
}

// ListNotificationRoutes lists the organisation's routing rules.
func (c *Client) ListNotificationRoutes() (*NotificationRouteList, error) {
	var list NotificationRouteList
	if listError := c.sendJSON(http.MethodGet, c.BaseURL+notificationRoutesBasePath, nil, &list); listError != nil {
		return nil, listError
	}
	return &list, nil
}

// CreateNotificationRoute adds a routing rule. An unknown destination
// answers 404 with the backend's detail.
func (c *Client) CreateNotificationRoute(request CreateNotificationRouteRequest) (*NotificationRoute, error) {
	var route NotificationRoute
	if createError := c.sendJSON(http.MethodPost, c.BaseURL+notificationRoutesBasePath, request, &route); createError != nil {
		return nil, createError
	}
	return &route, nil
}

// UpdateNotificationRoute patches only the members set on request.
func (c *Client) UpdateNotificationRoute(routeID string, request UpdateNotificationRouteRequest) (*NotificationRoute, error) {
	var route NotificationRoute
	if updateError := c.sendJSON(http.MethodPatch, c.notificationRouteURL(routeID), request, &route); updateError != nil {
		return nil, updateError
	}
	return &route, nil
}

// DeleteNotificationRoute removes a routing rule; the backend answers 204
// with no body.
func (c *Client) DeleteNotificationRoute(routeID string) error {
	return c.sendJSON(http.MethodDelete, c.notificationRouteURL(routeID), nil, nil)
}

// PreviewNotificationRoutes resolves a hypothetical notification against the
// organisation's routing rules and alert destinations. It is a dry run: the
// backend delivers nothing and writes nothing.
func (c *Client) PreviewNotificationRoutes(request PreviewNotificationRoutesRequest) (*NotificationRoutePreview, error) {
	var preview NotificationRoutePreview
	if previewError := c.sendJSON(http.MethodPost, c.BaseURL+notificationRoutesBasePath+"/preview", request, &preview); previewError != nil {
		return nil, previewError
	}
	return &preview, nil
}

// TestNotificationRoute queues a sample delivery through the route's
// destination and returns the delivery id (202).
func (c *Client) TestNotificationRoute(routeID string) (*NotificationRouteTestResult, error) {
	var result NotificationRouteTestResult
	if testError := c.sendJSON(http.MethodPost, c.notificationRouteURL(routeID)+"/test", nil, &result); testError != nil {
		return nil, testError
	}
	return &result, nil
}

// Ingest credentials (ankra-z5cq5.28): the per-credential secrets external
// notifiers use to deliver alerts into the platform. The token is minted
// once, by the create call, and returned in that response only; listing and
// rebinding never touch it, and deleting a credential revokes it.
const alertIngestCredentialsBasePath = "/api/v1/org/alerts/ingest-credentials"

// AlertIngestCredential is one credential row on the wire; the token is
// never included. ClusterName is served even for a cluster that is no
// longer available, and ClusterUnavailable says the pin is broken (the
// cluster is deleted, archived, slated for deletion or gone).
type AlertIngestCredential struct {
	ID                 string  `json:"id" yaml:"id"`
	Name               string  `json:"name" yaml:"name"`
	ClusterID          *string `json:"cluster_id" yaml:"cluster_id"`
	ClusterName        *string `json:"cluster_name" yaml:"cluster_name"`
	ClusterUnavailable bool    `json:"cluster_unavailable" yaml:"cluster_unavailable"`
	Scope              string  `json:"scope" yaml:"scope"`
	Enabled            bool    `json:"enabled" yaml:"enabled"`
	CreatedAt          string  `json:"created_at" yaml:"created_at"`
	UpdatedAt          string  `json:"updated_at" yaml:"updated_at"`
	LastUsedAt         *string `json:"last_used_at" yaml:"last_used_at"`
}

// AlertIngestCredentialList is the list response body.
type AlertIngestCredentialList struct {
	Items []AlertIngestCredential `json:"items" yaml:"items"`
}

// RebindAlertIngestCredentialRequest moves a credential's cluster pin, or
// its scope, without minting a new token. ClusterIDSet distinguishes
// "unpin" (cluster_id sent as null) from "leave the pin alone" (absent).
type RebindAlertIngestCredentialRequest struct {
	ClusterID    *string
	ClusterIDSet bool
	Scope        *string
}

// MarshalJSON writes cluster_id only when it was set, as null for an
// unpin, and scope only when given: absent is not cleared.
func (request RebindAlertIngestCredentialRequest) MarshalJSON() ([]byte, error) {
	body := map[string]any{}
	if request.ClusterIDSet {
		body["cluster_id"] = request.ClusterID
	}
	if request.Scope != nil {
		body["scope"] = *request.Scope
	}
	return json.Marshal(body)
}

type alertIngestCredentialEnvelope struct {
	Item AlertIngestCredential `json:"item"`
}

// ListAlertIngestCredentials lists the organisation's ingest credentials.
func (c *Client) ListAlertIngestCredentials() (*AlertIngestCredentialList, error) {
	var list AlertIngestCredentialList
	if listError := c.sendJSON(http.MethodGet, c.BaseURL+alertIngestCredentialsBasePath, nil, &list); listError != nil {
		return nil, listError
	}
	return &list, nil
}

// RebindAlertIngestCredential moves the credential's cluster pin or scope.
func (c *Client) RebindAlertIngestCredential(credentialID string, request RebindAlertIngestCredentialRequest) (*AlertIngestCredential, error) {
	var envelope alertIngestCredentialEnvelope
	if rebindError := c.sendJSON(http.MethodPatch, c.BaseURL+alertIngestCredentialsBasePath+"/"+neturl.PathEscape(credentialID),
		request, &envelope); rebindError != nil {
		return nil, rebindError
	}
	return &envelope.Item, nil
}

// CreateAlertIngestCredentialRequest mints a credential. ClusterID pins it
// to one cluster; Scope is cluster (the server default when empty),
// platform (never pinned) or mixed (always pinned).
type CreateAlertIngestCredentialRequest struct {
	Name      string  `json:"name"`
	ClusterID *string `json:"cluster_id,omitempty"`
	Scope     string  `json:"scope,omitempty"`
}

// CreatedAlertIngestCredential is the create response: the new row, the
// token (returned here and never again) and the path a notifier posts to,
// relative to the platform's address.
type CreatedAlertIngestCredential struct {
	Item        AlertIngestCredential `json:"item" yaml:"item"`
	Token       string                `json:"token" yaml:"token"`
	WebhookPath string                `json:"webhook_path" yaml:"webhook_path"`
}

// RotatedAlertIngestCredential is the rotate response: the same credential
// with a new token (returned here and never again), the path its notifier
// already posts to, and when the replaced token stops being accepted.
type RotatedAlertIngestCredential struct {
	Item               AlertIngestCredential `json:"item" yaml:"item"`
	Token              string                `json:"token" yaml:"token"`
	WebhookPath        string                `json:"webhook_path" yaml:"webhook_path"`
	OldTokenValidUntil string                `json:"old_token_valid_until" yaml:"old_token_valid_until"`
}

// DeleteAlertIngestCredentialResult is the delete response body.
type DeleteAlertIngestCredentialResult struct {
	Success bool   `json:"success" yaml:"success"`
	Message string `json:"message" yaml:"message"`
}

// CreateAlertIngestCredential mints a credential and returns its token once.
func (c *Client) CreateAlertIngestCredential(request CreateAlertIngestCredentialRequest) (*CreatedAlertIngestCredential, error) {
	var created CreatedAlertIngestCredential
	if createError := c.sendJSON(http.MethodPost, c.BaseURL+alertIngestCredentialsBasePath, request, &created); createError != nil {
		return nil, createError
	}
	return &created, nil
}

// RotateAlertIngestCredential replaces a credential's token and returns the
// new one once. overlapHours is how long the replaced token keeps being
// accepted; nil leaves the platform default.
func (c *Client) RotateAlertIngestCredential(credentialID string, overlapHours *int) (*RotatedAlertIngestCredential, error) {
	var payload any
	if overlapHours != nil {
		payload = rotateTokenRequest{OverlapHours: *overlapHours}
	}
	var rotated RotatedAlertIngestCredential
	if rotateError := c.sendJSON(http.MethodPost, c.BaseURL+alertIngestCredentialsBasePath+"/"+neturl.PathEscape(credentialID)+"/rotate",
		payload, &rotated); rotateError != nil {
		return nil, rotateError
	}
	return &rotated, nil
}

// DeleteAlertIngestCredential revokes a credential: its notifier's
// deliveries are refused from then on.
func (c *Client) DeleteAlertIngestCredential(credentialID string) (*DeleteAlertIngestCredentialResult, error) {
	var result DeleteAlertIngestCredentialResult
	if deleteError := c.sendJSON(http.MethodDelete, c.BaseURL+alertIngestCredentialsBasePath+"/"+neturl.PathEscape(credentialID),
		nil, &result); deleteError != nil {
		return nil, deleteError
	}
	return &result, nil
}
