package kibotos

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"slices"
	"strings"
	"time"
)

// APIError is a request that Kibotos refused or could not carry out. Calls
// into a workspace fail with it as well.
type APIError struct {
	// Code names the failure and does not change between versions.
	Code string `json:"code"`
	// Message describes the failure to a person.
	Message string `json:"message"`
	// Status is the HTTP status.
	Status int `json:"status"`
	// RequestID identifies the request when you ask for support.
	RequestID string `json:"request_id"`
	// Retryable reports whether the same request can succeed later.
	Retryable bool `json:"retryable"`
	// Reason is the detailed reason of a failure inside a workspace, such as
	// "FAILURE_REASON_STORAGE_FULL". It is empty for other failures.
	Reason string `json:"reason,omitempty"`
	// Details holds what else the server said.
	Details map[string]any `json:"details,omitempty"`

	retryAfter  time.Duration // -1 without
	sessionCall bool          // the workspace answered, not the API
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
	switch {
	case e.Code != "" && e.Message != "":
		b.WriteString(e.Code + ": " + e.Message)
	case e.Code+e.Message != "":
		b.WriteString(e.Code + e.Message)
	default:
		b.WriteString("API error")
	}
	if e.RequestID != "" {
		fmt.Fprintf(&b, " (request_id=%s)", e.RequestID)
	}
	return b.String()
}

// Is makes [errors.Is] work with [ErrWorkspaceRestarted] and with the errors of
// package fs: [fs.ErrNotExist], [fs.ErrExist] and [fs.ErrPermission].
func (e *APIError) Is(target error) bool {
	switch target {
	case fs.ErrNotExist:
		return IsNotFound(e)
	case fs.ErrExist:
		return e.Code == codeAlreadyExists
	case fs.ErrPermission:
		return IsPermissionDenied(e)
	case ErrWorkspaceRestarted:
		return e.Code == codeWorkspaceRestarted
	}
	return false
}

// ConnectionError is a request that got no answer: the connection could not be
// made, broke, or was too slow. Whether the server acted on it is unknown.
type ConnectionError struct {
	// Err is the cause.
	Err error
}

// Error implements the error interface.
func (e *ConnectionError) Error() string { return "kibotos: connection failed: " + e.Err.Error() }

// Unwrap returns the cause.
func (e *ConnectionError) Unwrap() error { return e.Err }

// connectionError wraps an error of the transport. A canceled context is not
// a failure of the connection.
func connectionError(ctx context.Context, err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	if ctx.Err() != nil && !errors.Is(err, ctx.Err()) {
		err = fmt.Errorf("%w: %w", ctx.Err(), err)
	}
	return &ConnectionError{Err: err}
}

const (
	codeAlreadyExists         = "already_exists"
	codeCapabilityUnavailable = "capability_unavailable"
	codeConflict              = "conflict"
	codeHTTPError             = "http_error"
	codeInvalidState          = "invalid_state"
	codeStorageFull           = "storage_full"
	codeUnauthenticated       = "unauthenticated"
	codeUnexpectedStatus      = "unexpected_status"
	codeWaitTimeout           = "wait_timeout"
	codeWorkspaceRestarted    = "workspace_restarted"
)

func parseAPIError(status int, header http.Header, body []byte) *APIError {
	var envelope struct {
		Error *struct {
			APIError
			Retryable *bool `json:"retryable"`
		} `json:"error"`
	}
	var e *APIError
	if json.Unmarshal(body, &envelope) == nil && envelope.Error != nil {
		e = &envelope.Error.APIError
		e.Retryable = retryableResponse(status, e.Code, envelope.Error.Retryable)
	} else {
		// Something between the client and the API answered.
		message := strings.TrimSpace(string(body))
		if len(message) > 512 {
			message = message[:512] + "..."
		}
		e = &APIError{Message: message, Retryable: retryableResponse(status, "", nil)}
		switch status {
		case http.StatusInsufficientStorage:
			e.Code = codeStorageFull
		case http.StatusNotImplemented:
			e.Code = codeCapabilityUnavailable
		}
	}
	if e.Status == 0 {
		e.Status = status
	}
	if e.RequestID == "" {
		e.RequestID = header.Get("Request-Id")
	}
	if e.Code == "" {
		e.Code = codeHTTPError
	}
	if e.Message == "" {
		e.Message = http.StatusText(status)
	}
	e.retryAfter = parseRetryAfter(header.Get("Retry-After"), time.Now())
	return e
}

func retryableResponse(status int, code string, flag *bool) bool {
	switch {
	case status == http.StatusNotImplemented, status == http.StatusInsufficientStorage,
		code == codeStorageFull, code == codeCapabilityUnavailable:
		return false
	case status == http.StatusConflict && slices.Contains([]string{"template_unavailable", "pack_unavailable", "resource_exhausted"}, code):
		return false
	case flag != nil:
		return *flag
	}
	return isRetryableStatus(status)
}

func isRetryableStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// retryable reports whether sending the same request again makes sense.
func retryable(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Retryable
	}
	var connErr *ConnectionError
	if !errors.As(err, &connErr) {
		return false
	}
	var certErr *tls.CertificateVerificationError
	return !errors.As(err, &certErr)
}

func matches(err error, match func(*APIError) bool) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && match(apiErr)
}

// HasCode reports whether err is an [APIError] with one of the codes. A
// [WaitTimeoutError] has the code "wait_timeout".
func HasCode(err error, codes ...string) bool {
	var timeout *WaitTimeoutError
	if errors.As(err, &timeout) {
		return slices.Contains(codes, codeWaitTimeout)
	}
	return matches(err, func(e *APIError) bool { return slices.Contains(codes, e.Code) })
}

// IsNotFound reports whether what the request names does not exist.
func IsNotFound(err error) bool {
	return matches(err, func(e *APIError) bool {
		return e.Status == http.StatusNotFound || strings.HasSuffix(e.Code, "not_found")
	})
}

// IsUnauthenticated reports whether the credential is missing or invalid.
func IsUnauthenticated(err error) bool {
	return matches(err, func(e *APIError) bool {
		return e.Status == http.StatusUnauthorized || e.Code == codeUnauthenticated
	})
}

// IsPermissionDenied reports whether the credential, or the user inside the
// workspace, may not do this.
func IsPermissionDenied(err error) bool {
	return matches(err, func(e *APIError) bool {
		return e.Status == http.StatusForbidden || e.Code == "permission_denied"
	})
}

// IsConflict reports whether the state of the resource does not allow the
// request, or somebody else changed it first.
func IsConflict(err error) bool {
	return matches(err, func(e *APIError) bool { return e.Status == http.StatusConflict })
}

// IsRateLimited reports whether there were too many requests.
func IsRateLimited(err error) bool {
	return matches(err, func(e *APIError) bool {
		return e.Status == http.StatusTooManyRequests || e.Code == "rate_limited"
	})
}

// IsRetryable reports whether the same request can succeed later. That is what
// [APIError] says in Retryable. It is also true for a [ConnectionError], unless
// the certificate is wrong, and for a [WaitTimeoutError].
func IsRetryable(err error) bool {
	var timeout *WaitTimeoutError
	return errors.As(err, &timeout) || retryable(err)
}

// IsConnectionError reports whether the request got no answer.
func IsConnectionError(err error) bool {
	var connErr *ConnectionError
	return errors.As(err, &connErr)
}

// IsWaitTimeout reports whether a resource did not reach a status in time.
func IsWaitTimeout(err error) bool {
	return HasCode(err, codeWaitTimeout) ||
		matches(err, func(e *APIError) bool { return e.Status == http.StatusRequestTimeout })
}

// IsUnexpectedStatus reports whether waiting ended because the resource can no
// longer reach the status, for example because it failed. [ResourceFromError]
// tells why.
func IsUnexpectedStatus(err error) bool { return HasCode(err, codeUnexpectedStatus) }

// IsStorageFull reports whether a disk is full.
func IsStorageFull(err error) bool {
	return matches(err, func(e *APIError) bool {
		return e.Status == http.StatusInsufficientStorage || e.Code == codeStorageFull
	})
}

// IsCapabilityUnavailable reports whether the zone or the workspace does not
// offer what the request needs.
func IsCapabilityUnavailable(err error) bool {
	return matches(err, func(e *APIError) bool {
		return e.Status == http.StatusNotImplemented || e.Code == codeCapabilityUnavailable
	})
}

// IsTemplateUnavailable reports whether the template revision cannot be used.
func IsTemplateUnavailable(err error) bool { return HasCode(err, "template_unavailable") }

// IsPackUnavailable reports whether a Pack revision cannot be used.
func IsPackUnavailable(err error) bool { return HasCode(err, "pack_unavailable") }

// IsResourceInUse reports whether something else still uses the resource.
func IsResourceInUse(err error) bool { return HasCode(err, "resource_in_use") }

// IsInvalidState reports whether the resource is in the wrong status.
func IsInvalidState(err error) bool { return HasCode(err, codeInvalidState) }

// IsResourceExhausted reports whether a limit of the organization or the zone
// is reached.
func IsResourceExhausted(err error) bool { return HasCode(err, "resource_exhausted") }

// IsOperationInProgress reports whether another change has to end first.
func IsOperationInProgress(err error) bool { return HasCode(err, "operation_in_progress") }

// IsCapacityUnavailable reports whether the zone has no room at the moment.
func IsCapacityUnavailable(err error) bool { return HasCode(err, "capacity_unavailable") }
