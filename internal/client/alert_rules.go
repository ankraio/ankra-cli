package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	neturl "net/url"
	"strconv"
	"time"
)

// alertRulesBasePath is the bearer surface of the organisation's alert
// definitions: the rules Ankra evaluates and opens incidents from.
const alertRulesBasePath = "/api/v1/org/alerts/alerts"

// alertActionsBasePath carries the per-alert actions a member with
// alerts.write may take: muting an alert and acting on its triggers. It ends
// in a slash because an alert id always follows it.
const alertActionsBasePath = "/api/v1/org/alerts/"

// AlertRule is one alert definition as the list, get, create and update
// routes return it.
type AlertRule struct {
	ID              string  `json:"id" yaml:"id"`
	Name            string  `json:"name" yaml:"name"`
	Description     *string `json:"description" yaml:"description"`
	Enabled         bool    `json:"enabled" yaml:"enabled"`
	State           string  `json:"state" yaml:"state"`
	Status          string  `json:"status,omitempty" yaml:"status,omitempty"`
	Severity        string  `json:"severity,omitempty" yaml:"severity,omitempty"`
	RuleCount       int     `json:"rule_count" yaml:"rule_count"`
	TriggerCount    int     `json:"trigger_count" yaml:"trigger_count"`
	LastTriggeredAt *string `json:"last_triggered_at" yaml:"last_triggered_at"`
	LastEvaluatedAt *string `json:"last_evaluated_at" yaml:"last_evaluated_at"`
	CreatedAt       string  `json:"created_at" yaml:"created_at"`
	UpdatedAt       string  `json:"updated_at" yaml:"updated_at"`
	Source          *string `json:"source,omitempty" yaml:"source,omitempty"`
}

// AlertRuleList is the GET /api/v1/org/alerts/alerts body.
type AlertRuleList struct {
	Items      []AlertRule    `json:"items" yaml:"items"`
	Pagination Pagination     `json:"pagination" yaml:"pagination"`
	Metrics    map[string]any `json:"metrics,omitempty" yaml:"metrics,omitempty"`
}

// AlertRuleDetail is the GET /api/v1/org/alerts/alerts/{alert_id} body: the
// alert and the tickets its incidents opened.
type AlertRuleDetail struct {
	Item    AlertRule        `json:"item" yaml:"item"`
	Tickets []map[string]any `json:"tickets" yaml:"tickets"`
}

// AlertRuleDeleteResult is the delete route's answer.
type AlertRuleDeleteResult struct {
	Success bool   `json:"success" yaml:"success"`
	Message string `json:"message" yaml:"message"`
}

// AlertRuleTestOutcome is what one place answered to a test of an alert.
// Success is the place taking the message (an HTTP answer from 200 to 299):
// it never says a person saw it. StatusCode is nil when the place gave no
// HTTP answer, and Error then says why.
type AlertRuleTestOutcome struct {
	DestinationID   string  `json:"webhook_id" yaml:"webhook_id"`
	DestinationName string  `json:"webhook_name" yaml:"webhook_name"`
	Success         bool    `json:"success" yaml:"success"`
	StatusCode      *int    `json:"status_code" yaml:"status_code"`
	Error           *string `json:"error" yaml:"error"`
}

// AlertRuleTestSkipped is a place linked to the alert that the test was not
// sent to. Reason is a fixed code; "disabled" is a place that is switched
// off.
type AlertRuleTestSkipped struct {
	DestinationID   string `json:"webhook_id" yaml:"webhook_id"`
	DestinationName string `json:"webhook_name" yaml:"webhook_name"`
	Reason          string `json:"reason" yaml:"reason"`
}

// AlertRuleTestResult is the POST /api/v1/org/alerts/alerts/{alert_id}/test
// body. Results holds one row for each place the test was sent to, Skipped
// one for each place it was not. Recorded is nil from a platform that keeps
// no tests; otherwise it says whether this one was kept as the alert's last
// test.
type AlertRuleTestResult struct {
	Success             bool                   `json:"success" yaml:"success"`
	Message             string                 `json:"message" yaml:"message"`
	NotificationsSent   int                    `json:"notifications_sent" yaml:"notifications_sent"`
	NotificationsFailed int                    `json:"notifications_failed" yaml:"notifications_failed"`
	Errors              []string               `json:"errors" yaml:"errors"`
	Results             []AlertRuleTestOutcome `json:"results" yaml:"results"`
	Skipped             []AlertRuleTestSkipped `json:"skipped" yaml:"skipped"`
	Recorded            *bool                  `json:"recorded,omitempty" yaml:"recorded,omitempty"`
}

// ListAlertRulesOptions narrows the alert listing. Enabled nil lists both
// enabled and muted alerts; an empty string filter is not sent.
type ListAlertRulesOptions struct {
	Page         int
	PageSize     int
	Search       string
	Enabled      *bool
	Severity     string
	ResourceType string
	ClusterID    string
}

type alertRuleEnvelope struct {
	Item AlertRule `json:"item"`
}

// ListAlertRules lists the organisation's alert definitions, one page at a
// time.
func (c *Client) ListAlertRules(options ListAlertRulesOptions) (*AlertRuleList, error) {
	query := neturl.Values{}
	if options.Page > 0 {
		query.Set("page", strconv.Itoa(options.Page))
	}
	if options.PageSize > 0 {
		query.Set("page_size", strconv.Itoa(options.PageSize))
	}
	for key, value := range map[string]string{
		"search":        options.Search,
		"severity":      options.Severity,
		"resource_type": options.ResourceType,
		"cluster_id":    options.ClusterID,
	} {
		if value != "" {
			query.Set(key, value)
		}
	}
	if options.Enabled != nil {
		query.Set("enabled", strconv.FormatBool(*options.Enabled))
	}
	endpoint := c.BaseURL + alertRulesBasePath
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	var list AlertRuleList
	if listError := c.sendJSON(http.MethodGet, endpoint, nil, &list); listError != nil {
		return nil, listError
	}
	return &list, nil
}

// GetAlertRule reads one alert definition.
func (c *Client) GetAlertRule(alertID string) (*AlertRuleDetail, error) {
	var detail AlertRuleDetail
	if getError := c.sendJSON(http.MethodGet, c.alertRuleURL(alertID), nil, &detail); getError != nil {
		return nil, getError
	}
	return &detail, nil
}

// CreateAlertRule creates an alert definition from the platform's create
// body ({name, description, enabled, rules, integration_names}).
func (c *Client) CreateAlertRule(definition map[string]any) (*AlertRule, error) {
	var envelope alertRuleEnvelope
	if createError := c.sendJSON(http.MethodPost, c.BaseURL+alertRulesBasePath, definition, &envelope); createError != nil {
		return nil, createError
	}
	return &envelope.Item, nil
}

// UpdateAlertRule changes the members the body names and keeps the rest; a
// rules member replaces the alert's whole rule set.
func (c *Client) UpdateAlertRule(alertID string, changes map[string]any) (*AlertRule, error) {
	var envelope alertRuleEnvelope
	if updateError := c.sendJSON(http.MethodPut, c.alertRuleURL(alertID), changes, &envelope); updateError != nil {
		return nil, updateError
	}
	return &envelope.Item, nil
}

// DeleteAlertRule deletes an alert definition and its rules.
func (c *Client) DeleteAlertRule(alertID string) (*AlertRuleDeleteResult, error) {
	var result AlertRuleDeleteResult
	if deleteError := c.sendJSON(http.MethodDelete, c.alertRuleURL(alertID), nil, &result); deleteError != nil {
		return nil, deleteError
	}
	return &result, nil
}

// alertRuleTestTimeout bounds one test of an alert. The platform sends to
// the places one after the other and waits up to ten seconds for each, so a
// test can outlast the shared client's 30s wait for response headers.
const alertRuleTestTimeout = 2 * time.Minute

// AlertRuleTestUnconfirmedError is a test of an alert whose answer never
// came, came as a server error, or could not be read. The request may have
// reached the platform, so the test may or may not have been sent: it is
// never read as "not sent". Cause is what went wrong.
type AlertRuleTestUnconfirmedError struct {
	Cause error
}

func (unconfirmed *AlertRuleTestUnconfirmedError) Error() string {
	return fmt.Sprintf("the result of the alert test could not be confirmed: %v", unconfirmed.Cause)
}

func (unconfirmed *AlertRuleTestUnconfirmedError) Unwrap() error {
	return unconfirmed.Cause
}

// TestAlertRule sends a test notification of one alert to every place the
// alert sends to. These are real messages. A place that did not accept the
// test is reported inside the result, not as an error. It needs
// alerts.manage.
//
// The request is sent once: the client retries only bodyless reads. A
// refusal the platform answers before it sends anything (a 4xx) is returned
// as it is. Every other failure is an AlertRuleTestUnconfirmedError.
func (c *Client) TestAlertRule(ctx context.Context, alertID string) (*AlertRuleTestResult, error) {
	boundedContext, cancel := context.WithTimeout(ctx, alertRuleTestTimeout)
	defer cancel()
	var result AlertRuleTestResult
	testError := c.sendJSONSlow(boundedContext, http.MethodPost, c.alertRuleURL(alertID)+"/test", map[string]any{}, &result)
	if testError == nil {
		return &result, nil
	}
	if alertRuleTestWasRefused(testError) {
		return nil, testError
	}
	return nil, &AlertRuleTestUnconfirmedError{Cause: testError}
}

// AlertRuleLastTestRecord is the last test of an alert the platform has on
// record: when its sends had finished, who sent it, and what each place
// answered or why it was not sent to.
type AlertRuleLastTestRecord struct {
	TestedAt            string                 `json:"tested_at"`
	TestedByUserID      *string                `json:"tested_by_user_id"`
	TestedByEmail       *string                `json:"tested_by_email"`
	Success             bool                   `json:"success"`
	NotificationsSent   int                    `json:"notifications_sent"`
	NotificationsFailed int                    `json:"notifications_failed"`
	Results             []AlertRuleTestOutcome `json:"results"`
	Skipped             []AlertRuleTestSkipped `json:"skipped"`
}

// AlertRuleLastTest is the platform's answer to reading an alert's last
// test. LastTest is nil when none is on record, which is not "never tested":
// a test sent before the platform kept them left no record.
type AlertRuleLastTest struct {
	LastTest *AlertRuleLastTestRecord `json:"last_test"`
}

// ErrAlertRuleLastTestUnreadable is an answer to reading an alert's last test
// that does not say whether one is on record: it carries no last_test field.
// It is never read as "none on record".
var ErrAlertRuleLastTestUnreadable = errors.New("the platform's answer does not say whether a test is on record")

// GetAlertRuleLastTest reads the last test of one alert on record, without
// sending anything. It needs alerts.read.
func (c *Client) GetAlertRuleLastTest(alertID string) (*AlertRuleLastTest, error) {
	var answer map[string]json.RawMessage
	if getError := c.sendJSON(http.MethodGet, c.alertRuleURL(alertID)+"/test", nil, &answer); getError != nil {
		return nil, getError
	}
	encoded, isPresent := answer["last_test"]
	if !isPresent {
		return nil, ErrAlertRuleLastTestUnreadable
	}
	lastTest := &AlertRuleLastTest{}
	if decodeError := json.Unmarshal(encoded, &lastTest.LastTest); decodeError != nil {
		return nil, fmt.Errorf("%w: %v", ErrAlertRuleLastTestUnreadable, decodeError)
	}
	return lastTest, nil
}

// alertRuleTestWasRefused reports whether testError is an answer that came
// before anything was sent: the platform's own refusal with a status under
// 500, or a request this client refused to send at all.
func alertRuleTestWasRefused(testError error) bool {
	var unexpected *UnexpectedResponseError
	if errors.As(testError, &unexpected) {
		return unexpected.StatusCode < http.StatusInternalServerError
	}
	var denied *PermissionDeniedError
	var restricted *BillingRestrictedError
	var unsafePath *UnsafeRequestPathError
	return errors.Is(testError, ErrUnauthorized) || errors.As(testError, &denied) ||
		errors.As(testError, &restricted) || errors.As(testError, &unsafePath)
}

// SetAlertRuleEnabled mutes (false) or re-enables (true) an alert. Muting
// keeps its history and settles any open incident; it needs alerts.write,
// not the alerts.manage an edit of the definition needs.
func (c *Client) SetAlertRuleEnabled(alertID string, enabled bool) (*AlertRule, error) {
	var envelope alertRuleEnvelope
	endpoint := c.BaseURL + alertActionsBasePath + neturl.PathEscape(alertID) + "/enabled"
	if setError := c.sendJSON(http.MethodPut, endpoint, map[string]any{"enabled": enabled}, &envelope); setError != nil {
		return nil, setError
	}
	return &envelope.Item, nil
}

// AcknowledgeAlertTrigger acknowledges one firing of an alert, with optional
// notes recorded on the trigger.
func (c *Client) AcknowledgeAlertTrigger(alertID string, triggerID string, notes string) (map[string]any, error) {
	payload := map[string]any{}
	if notes != "" {
		payload["notes"] = notes
	}
	var result map[string]any
	if actionError := c.sendJSON(http.MethodPost, c.alertTriggerURL(alertID, triggerID, "acknowledge"), payload, &result); actionError != nil {
		return nil, actionError
	}
	return result, nil
}

// SnoozeAlertTrigger silences one firing of an alert for durationMinutes.
func (c *Client) SnoozeAlertTrigger(alertID string, triggerID string, durationMinutes int, notes string) (map[string]any, error) {
	payload := map[string]any{"duration_minutes": durationMinutes}
	if notes != "" {
		payload["notes"] = notes
	}
	var result map[string]any
	if actionError := c.sendJSON(http.MethodPost, c.alertTriggerURL(alertID, triggerID, "snooze"), payload, &result); actionError != nil {
		return nil, actionError
	}
	return result, nil
}

func (c *Client) alertRuleURL(alertID string) string {
	return c.BaseURL + alertRulesBasePath + "/" + neturl.PathEscape(alertID)
}

func (c *Client) alertTriggerURL(alertID string, triggerID string, action string) string {
	return c.BaseURL + alertActionsBasePath + neturl.PathEscape(alertID) + "/triggers/" +
		neturl.PathEscape(triggerID) + "/" + action
}
