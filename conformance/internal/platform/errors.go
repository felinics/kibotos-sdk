package platform

import (
	"encoding/json"
	"errors"
	"net/http"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"

	"github.com/felinics/kibotos-sdk/conformance/internal/control"
)

// problem is an error answer of the v1 API.
type problem v1.APIError

func (p *problem) Error() string { return p.Code + ": " + p.Message }

// fail returns an error answer. Whether it is retryable follows from the
// status unless a caller changes it.
func fail(status int, code, message string) *problem {
	return &problem{Status: status, Code: code, Message: message, Details: map[string]any{}, Retryable: retryable(status)}
}

func retryable(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func (p *problem) with(key string, value any) *problem {
	p.Details[key] = value
	return p
}

// invalid refuses a request because of one field.
func invalid(field, message string) *problem {
	p := fail(http.StatusBadRequest, "invalid_request", message)
	if field != "" {
		p.Details["field"] = field
	}
	return p
}

func notFound(kind string) *problem {
	return fail(http.StatusNotFound, kind+"_not_found", "The "+kind+" was not found.")
}

func invalidState(status any) *problem {
	return fail(http.StatusConflict, "invalid_state", "The current status does not allow this operation.").with("current_status", status)
}

func conflict(message string) *problem { return fail(http.StatusConflict, "conflict", message) }

func inUse(message string) *problem { return fail(http.StatusConflict, "resource_in_use", message) }

// failure renders an error as the envelope of the contract.
func (s *Server) failure(c *call, err error) (int, []byte) {
	var p *problem
	if !errors.As(err, &p) {
		p = fail(http.StatusInternalServerError, "internal_error", err.Error())
	}
	body := v1.ErrorResponse{Error: v1.APIError(*p)}
	body.Error.RequestID = c.requestID
	data, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return p.Status, data
}

// codes are the error codes of an injected fault that only names a status.
var codes = map[int]string{
	http.StatusBadRequest: "invalid_request", http.StatusUnauthorized: "unauthenticated", http.StatusForbidden: "permission_denied",
	http.StatusNotFound: "not_found", http.StatusRequestTimeout: "wait_timeout", http.StatusConflict: "conflict",
	http.StatusTooManyRequests: "rate_limited", http.StatusInternalServerError: "internal_error",
	http.StatusNotImplemented: "capability_unavailable", http.StatusServiceUnavailable: "zone_unavailable", http.StatusInsufficientStorage: "storage_full",
}

// injected answers with the error of a fault.
func (s *Server) injected(w http.ResponseWriter, c *call, fault *control.Fault) {
	status := fault.Status
	if status == 0 {
		status = http.StatusServiceUnavailable
	}
	if fault.RetryAfter != "" {
		w.Header().Set("Retry-After", fault.RetryAfter)
	}
	if fault.RawBody != "" {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(fault.RawBody))
		return
	}
	p := fail(status, fault.Code, fault.Message)
	if p.Code == "" {
		p.Code = codes[status]
	}
	if p.Code == "" {
		p.Code = "internal_error"
	}
	if p.Message == "" {
		p.Message = "This error was injected by a test."
	}
	if fault.Retryable != nil {
		p.Retryable = *fault.Retryable
	}
	for key, value := range fault.Details {
		p.Details[key] = value
	}
	status, body := s.failure(c, p)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
