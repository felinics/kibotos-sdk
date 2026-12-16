package kibotos

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// APIError represents an error response returned by the Kibotos v1 API.
type APIError struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Status    int            `json:"status"`
	RequestID string         `json:"request_id"`
	Retryable bool           `json:"retryable"`
	Details   map[string]any `json:"details,omitempty"`
}

// Error implements the error interface.
func (e *APIError) Error() string {
	if e == nil {
		return "<nil>"
	}
	var b strings.Builder
	b.WriteString("kibotos: ")
	if e.Status > 0 {
		fmt.Fprintf(&b, "%d ", e.Status)
	}
	if e.Code != "" {
		b.WriteString(e.Code)
		if e.Message != "" {
			b.WriteString(": ")
		}
	}
	if e.Message != "" {
		b.WriteString(e.Message)
	} else if e.Code == "" {
		b.WriteString("API error")
	}
	if e.RequestID != "" {
		fmt.Fprintf(&b, " (request_id=%s)", e.RequestID)
	}
	return b.String()
}

type errorEnvelope struct {
	Error *struct {
		APIError
		Retryable *bool `json:"retryable"`
	} `json:"error"`
}

func parseAPIError(status int, header http.Header, body []byte) *APIError {
	reqID := header.Get("Request-Id")

	var env errorEnvelope
	if len(body) > 0 && json.Unmarshal(body, &env) == nil && env.Error != nil {
		apiErr := &env.Error.APIError
		apiErr.Retryable = retryableResponse(status, apiErr.Code, env.Error.Retryable)
		if apiErr.Status == 0 {
			apiErr.Status = status
		}
		if apiErr.RequestID == "" {
			apiErr.RequestID = reqID
		}
		if apiErr.Code == "" {
			apiErr.Code = "http_error"
		}
		if apiErr.Message == "" {
			apiErr.Message = http.StatusText(status)
		}
		return apiErr
	}

	msg := strings.TrimSpace(string(body))
	if msg == "" {
		msg = http.StatusText(status)
	} else if len(msg) > 512 {
		msg = msg[:512] + "..."
	}

	code := "http_error"
	switch status {
	case http.StatusInsufficientStorage:
		code = "storage_full"
	case http.StatusNotImplemented:
		code = "capability_unavailable"
	}
	return &APIError{
		Code:      code,
		Message:   msg,
		Status:    status,
		RequestID: reqID,
		Retryable: isRetryableStatus(status),
	}
}

func retryableResponse(status int, code string, flag *bool) bool {
	switch {
	case status == http.StatusNotImplemented || status == http.StatusInsufficientStorage:
		return false
	case code == "storage_full" || code == "capability_unavailable":
		return false
	case status == http.StatusConflict:
		switch code {
		case "template_unavailable", "pack_unavailable", "resource_exhausted":
			return false
		}
	}
	if flag != nil {
		return *flag
	}
	return isRetryableStatus(status)
}

func isRetryableStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

// IsNotFound reports whether err is a Kibotos 404 / not-found error.
func IsNotFound(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	if apiErr.Status == http.StatusNotFound {
		return true
	}
	switch apiErr.Code {
	case "not_found",
		"workspace_not_found",
		"volume_not_found",
		"exposure_not_found",
		"template_not_found",
		"template_revision_not_found",
		"pack_not_found",
		"egress_not_found",
		"resolver_not_found",
		"file_not_found":
		return true
	default:
		return false
	}
}

// IsRetryable reports whether err is marked retryable by the Kibotos API or
// corresponds to a retryable HTTP status. A [WaitTimeoutError] is always retryable.
func IsRetryable(err error) bool {
	var wte *WaitTimeoutError
	if errors.As(err, &wte) {
		return true
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Retryable
}

// IsRateLimited reports whether err is a 429 rate-limit error.
func IsRateLimited(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Status == http.StatusTooManyRequests || apiErr.Code == "rate_limited"
}

// IsWaitTimeout reports whether err is a 408 wait_timeout error.
func IsWaitTimeout(err error) bool {
	var wte *WaitTimeoutError
	if errors.As(err, &wte) {
		return true
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Code == "wait_timeout" || apiErr.Status == http.StatusRequestTimeout
}

// IsUnauthenticated reports whether err is a 401 unauthenticated error.
func IsUnauthenticated(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Status == http.StatusUnauthorized || apiErr.Code == "unauthenticated"
}

// IsUnexpectedStatus reports whether err is a 409 unexpected_status error from a wait call.
func IsUnexpectedStatus(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Code == "unexpected_status"
}

// IsStorageFull reports whether err identifies storage_full.
func IsStorageFull(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && (apiErr.Status == http.StatusInsufficientStorage || apiErr.Code == "storage_full")
}

// IsCapabilityUnavailable reports whether err identifies capability_unavailable.
func IsCapabilityUnavailable(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && (apiErr.Status == http.StatusNotImplemented || apiErr.Code == "capability_unavailable")
}

// IsTemplateUnavailable reports whether err identifies template_unavailable.
func IsTemplateUnavailable(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == "template_unavailable"
}

// IsPackUnavailable reports whether err identifies pack_unavailable.
func IsPackUnavailable(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == "pack_unavailable"
}

// HasCode reports whether err is an [APIError] whose code matches any of codes.
// A [WaitTimeoutError] has the code "wait_timeout".
func HasCode(err error, codes ...string) bool {
	var wte *WaitTimeoutError
	if errors.As(err, &wte) && slices.Contains(codes, wte.Code()) {
		return true
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	for _, c := range codes {
		if apiErr.Code == c {
			return true
		}
	}
	return false
}

// IsResourceInUse reports whether err identifies resource_in_use.
func IsResourceInUse(err error) bool { return HasCode(err, "resource_in_use") }

// IsInvalidState reports whether err identifies invalid_state.
func IsInvalidState(err error) bool { return HasCode(err, "invalid_state") }

// IsResourceExhausted reports whether err identifies resource_exhausted.
func IsResourceExhausted(err error) bool { return HasCode(err, "resource_exhausted") }

// IsOperationInProgress reports whether err identifies operation_in_progress.
func IsOperationInProgress(err error) bool { return HasCode(err, "operation_in_progress") }

// IsCapacityUnavailable reports whether err identifies capacity_unavailable.
func IsCapacityUnavailable(err error) bool { return HasCode(err, "capacity_unavailable") }

// IsPermissionDenied reports whether err is a 403 permission error.
func IsPermissionDenied(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && (apiErr.Status == http.StatusForbidden || apiErr.Code == "permission_denied")
}

// IsConflict reports whether err is a 409 conflict error.
func IsConflict(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict
}
