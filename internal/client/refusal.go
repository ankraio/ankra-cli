package client

import "encoding/json"

// The kinds of remedy a structured refusal can name. The platform adds kinds
// over time, so a kind that is not here is not an error: the refusal's
// sentence still says what to do.
const (
	RemedyRequestQuota    = "request_quota"
	RemedyChangePlan      = "change_plan"
	RemedyFreeCapacity    = "free_capacity"
	RemedyWait            = "wait"
	RemedyFixInput        = "fix_input"
	RemedyGrantPermission = "grant_permission"
	RemedyUseMergeTrain   = "use_merge_train"
	RemedyNone            = "none"
)

// The accounts a request_quota remedy can be filed on. Unknown is the
// platform saying it could not tell, never the built-in account.
const (
	RefusalCredentialBuiltIn = "built_in"
	RefusalCredentialStored  = "stored"
	RefusalCredentialUnknown = "unknown"
)

// Refusal is the platform's "no" as data, sent under "refusal" beside the
// `detail` sentence of an error body: which limit stood in the way and what
// gets past it. Additional carries what else stands in the way of the same
// change.
type Refusal struct {
	Code       string        `json:"code"`
	Message    string        `json:"message"`
	Limit      *RefusalLimit `json:"limit,omitempty"`
	Remedy     RefusalRemedy `json:"remedy"`
	Additional []Refusal     `json:"additional,omitempty"`
}

// RefusalLimit is the limit a refused change ran into.
type RefusalLimit struct {
	Dimension string `json:"dimension"`
	Limit     int64  `json:"limit"`
	InUse     int64  `json:"in_use"`
	Needed    int64  `json:"needed"`
	Unit      string `json:"unit"`
}

// RefusalRemedy says how to get past a refusal. It never carries a command:
// each surface words its own from these fields.
type RefusalRemedy struct {
	Kind               string         `json:"kind"`
	Target             *RefusalTarget `json:"target,omitempty"`
	RequiredPermission string         `json:"required_permission,omitempty"`
	CredentialSource   string         `json:"credential_source,omitempty"`
	CredentialID       string         `json:"credential_id,omitempty"`
	Instruction        string         `json:"instruction,omitempty"`
}

// RefusalTarget is what a remedy acts on; only what its kind uses is set.
// Limits holds new totals by account quota, not increases.
type RefusalTarget struct {
	Limits            map[string]int64 `json:"limits,omitempty"`
	URL               string           `json:"url,omitempty"`
	PullRequestNumber int64            `json:"pull_request_number,omitempty"`
}

// refusalFromBody reads the structured refusal of an error body, nil when it
// carries none. Other routes answer a "refusal" of their own shape, so a
// document without a code and a remedy kind is not one.
func refusalFromBody(body []byte) *Refusal {
	var envelope struct {
		Refusal *Refusal `json:"refusal"`
	}
	if decodeError := json.Unmarshal(body, &envelope); decodeError != nil || envelope.Refusal == nil {
		return nil
	}
	if envelope.Refusal.Code == "" || envelope.Refusal.Remedy.Kind == "" {
		return nil
	}
	return envelope.Refusal
}

// newBackendRefusalError is newBackendDetailError that also keeps what the
// body says as data: its error_code and its structured refusal.
func newBackendRefusalError(statusCode int, detail string, body []byte) *UnexpectedResponseError {
	refused := newBackendDetailError(statusCode, detail)
	if decoded, isErrorBody := DecodeAPIErrorBody(body); isErrorBody {
		refused.ErrorCode = decoded.ErrorCode
		refused.OperationID = operationIDFromBody(body)
	}
	refused.Refusal = refusalFromBody(body)
	return refused
}
