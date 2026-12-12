package client

// The take-over of a custom domain's DNS records (cluster ankra-fqh6zh.26):
// when an application's custom domain sits in the organisation's connected
// Cloudflare and records Ankra does not own are already at the name, Ankra
// leaves them alone and offers a take-over. Taking over replaces them with
// Ankra's DNS-only CNAME and its _ankra-owner TXT, and only after the caller
// sends the exact confirmation the domain names ("replace <domain>"): the
// platform checks the text, so no client can skip it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// The error codes of the take-over refusals.
const (
	CustomDomainConfirmationMismatchErrorCode = "CONFIRMATION_MISMATCH"
	CustomDomainForeignOwnerErrorCode         = "FOREIGN_OWNER"
	CustomDomainTakeOverUnavailableErrorCode  = "TAKE_OVER_UNAVAILABLE"
)

// customDomainTakeOverRequest is the take-over's body.
type customDomainTakeOverRequest struct {
	Confirmation string `json:"confirmation"`
}

// TakeOverApplicationCustomDomainDNS replaces the DNS records at the custom
// domain whose DNS id is dnsID with Ankra's, sending confirmation as typed.
// It answers the domain's DNS state after the take-over. A refusal is an
// *UnexpectedResponseError whose message is the platform's sentence and whose
// ErrorCode is one of the CustomDomain*ErrorCode values when the platform
// named one.
//
// POST /api/v1/org/applications/{application_id}/custom-domain-dns/{dns_id}/take-over
func (c *Client) TakeOverApplicationCustomDomainDNS(requestContext context.Context, applicationID string,
	dnsID string, confirmation string) (json.RawMessage, error) {
	encoded, marshalError := json.Marshal(customDomainTakeOverRequest{Confirmation: confirmation})
	if marshalError != nil {
		return nil, fmt.Errorf("encode request: %w", marshalError)
	}
	path := applicationsAPIPath + "/" + url.PathEscape(applicationID) + "/custom-domain-dns/" +
		url.PathEscape(dnsID) + "/take-over"
	request, requestError := http.NewRequestWithContext(requestContext, http.MethodPost, c.BaseURL+path,
		bytes.NewReader(encoded))
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+c.Token)

	response, sendError := c.HTTP.Do(request)
	if sendError != nil {
		return nil, fmt.Errorf("request failed: %w", sendError)
	}
	defer closeBody(response)

	responseBody, readError := readResponseBody(response)
	if readError != nil {
		return nil, fmt.Errorf("read response: %w", readError)
	}
	if responseError := errorFromResponse(response.StatusCode, responseBody); responseError != nil {
		var unexpected *UnexpectedResponseError
		if errors.As(responseError, &unexpected) {
			if decoded, isAPIError := DecodeAPIErrorBody(responseBody); isAPIError {
				unexpected.ErrorCode = decoded.ErrorCode
			}
		}
		return nil, responseError
	}
	return json.RawMessage(responseBody), nil
}
