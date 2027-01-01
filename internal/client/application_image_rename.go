package client

// Renaming the image of an application's one component: the platform copies
// the images at the path the application publishes at now to the path the new
// name gives, then switches the application to it. One request copies what
// fits in its time; the same request continues a copy that did not finish.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// RenameApplicationImageRequest mirrors the image-rename request body: the
// image's new name, as the person typed it.
type RenameApplicationImageRequest struct {
	Name string `json:"name"`
}

// ApplicationImageRenameAnswer is one answer of the image-rename route that
// is not a refusal. IsUnfinished is a 202: the copy did not finish within one
// request, Document is its progress, and the same request continues it.
// Otherwise it is the 200, and Document is the rename.
type ApplicationImageRenameAnswer struct {
	IsUnfinished bool
	Document     json.RawMessage
}

// RenameApplicationImage asks the platform to rename the image of the
// application's one component. A request can take most of a minute, so it
// rides the slow-write client and is bounded by ctx. A refusal is the error
// errorFromResponse answers: a 400, 404, 409, 502 or 503 carries the
// platform's sentence as its Detail.
// POST /api/v1/org/applications/{application_id}/image-rename
func (c *Client) RenameApplicationImage(ctx context.Context, applicationID string, renameRequest RenameApplicationImageRequest) (*ApplicationImageRenameAnswer, error) {
	encoded, marshalError := json.Marshal(renameRequest)
	if marshalError != nil {
		return nil, fmt.Errorf("marshal request: %w", marshalError)
	}
	request, requestError := http.NewRequestWithContext(ctx, http.MethodPost,
		c.BaseURL+applicationPagePath(applicationID, "/image-rename"), bytes.NewReader(encoded))
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Content-Type", "application/json")
	statusCode, body, exchangeError := c.exchangeAuthenticated(c.httpClientForSlowWrite(), request)
	if exchangeError != nil {
		return nil, exchangeError
	}
	if responseError := errorFromResponse(statusCode, body); responseError != nil {
		return nil, responseError
	}
	if !json.Valid(body) {
		return nil, fmt.Errorf("parse response: the platform answered %d with a body that is not JSON", statusCode)
	}
	return &ApplicationImageRenameAnswer{IsUnfinished: statusCode == http.StatusAccepted, Document: body}, nil
}
