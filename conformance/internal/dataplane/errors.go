package dataplane

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"

	"connectrpc.com/connect/v2"

	"github.com/felinics/kibotos-sdk/conformance/internal/control"
	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
	"github.com/felinics/kibotos-sdk/conformance/internal/guest"
)

// statuses are the HTTP statuses of the Connect codes outside Connect itself.
var statuses = map[connect.Code]int{
	connect.CodeInvalidArgument: 400, connect.CodeUnauthenticated: 401, connect.CodePermissionDenied: 403,
	connect.CodeNotFound: 404, connect.CodeUnimplemented: 405, connect.CodeAlreadyExists: 409,
	connect.CodeFailedPrecondition: 409, connect.CodeAborted: 409, connect.CodeResourceExhausted: 413,
	connect.CodeCanceled: 499, connect.CodeUnknown: 500, connect.CodeOutOfRange: 500, connect.CodeInternal: 500,
	connect.CodeDataLoss: 500, connect.CodeUnavailable: 503, connect.CodeDeadlineExceeded: 504,
}

// asFailure turns any error into a Failure.
func asFailure(err error) *guest.Failure {
	var failure *guest.Failure
	if errors.As(err, &failure) {
		return failure
	}
	return guest.Fail(connect.CodeInternal, validating, err.Error())
}

// fail answers with the error body of the file endpoints.
func (e *exchange) fail(err error) { e.failWith(err, 0) }

// failWith answers with a status that does not follow from the code.
func (e *exchange) failWith(err error, status int) {
	failure := asFailure(err)
	if status == 0 {
		status = statuses[failure.Code]
	}
	e.answerError(status, failure.Code.String(), detailOf(failure.Reason.String(), failure.Stage.String(), failure.Message, failure.Retryable))
}

// detailOf leaves out the fields that have their default value.
func detailOf(reason, stage, message string, retryable bool) map[string]any {
	detail := map[string]any{}
	for name, value := range map[string]string{"reason": reason, "stage": stage, "message": message} {
		if value != "" {
			detail[name] = value
		}
	}
	if retryable {
		detail["retryable"] = true
	}
	return detail
}

func (e *exchange) answerError(status int, code string, detail map[string]any) {
	var body any = map[string]any{"code": code, "detail": detail}
	if e.server.control.Settings().Future {
		body = control.Future(body)
	}
	e.answer(status, body)
}

// answer writes a JSON body.
func (e *exchange) answer(status int, body any) {
	data, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	e.w.Header().Set("Content-Type", "application/json")
	e.status = status
	e.w.WriteHeader(status)
	if e.Method != http.MethodHead {
		_, _ = e.w.Write(data)
	}
}

// drained is how much of a refused body is read, so that a client that is
// still sending sees the answer instead of a broken connection.
const drained = 64 << 20

// tooLarge answers like a proxy in front of the data plane: not in the format
// of the contract.
func (e *exchange) tooLarge() {
	e.violate(errTooLarge.Error())
	_, _ = io.CopyN(io.Discard, e.underlying(), drained)
	e.raw(http.StatusRequestEntityTooLarge, "<html><head><title>413 Request Entity Too Large</title></head></html>\n")
}

func (e *exchange) underlying() io.Reader {
	if body, ok := e.Body.(*limitedBody); ok {
		return body.ReadCloser
	}
	return e.Body
}

func (e *exchange) raw(status int, body string) {
	e.w.Header().Set("Content-Type", "text/html")
	e.status = status
	e.w.WriteHeader(status)
	_, _ = io.WriteString(e.w, body)
}

// rawFault answers with a fault that only HTTP can express: a body of its own,
// or a status that no Connect code has. It reports whether it did.
func (e *exchange) rawFault() bool {
	status := e.fault.Status
	if e.fault.RetryAfter != "" {
		e.w.Header().Set("Retry-After", e.fault.RetryAfter)
	}
	known := status == 0 || status == http.StatusTooManyRequests || slices.Contains(slices.Collect(maps.Values(statuses)), status)
	if e.fault.RawBody == "" && (known || e.fault.Code != "") {
		return false
	}
	if status == 0 {
		status = http.StatusBadGateway
	}
	e.raw(status, e.fault.RawBody)
	return true
}

// injectedCode is the Connect code of a fault.
func injectedCode(fault *control.Fault) connect.Code {
	for code := range statuses {
		if code.String() == fault.Code {
			return code
		}
	}
	switch fault.Status {
	case 400:
		return connect.CodeInvalidArgument
	case 409:
		return connect.CodeFailedPrecondition
	case 429:
		return connect.CodeResourceExhausted
	case 500:
		return connect.CodeInternal
	}
	for code, status := range statuses {
		if fault.Status == status {
			return code
		}
	}
	switch ctrlv1.FailureReason_value[fault.Reason] {
	case int32(ctrlv1.FailureReason_FAILURE_REASON_SESSION_EXPIRED):
		return connect.CodeUnauthenticated
	case int32(ctrlv1.FailureReason_FAILURE_REASON_SESSION_REVOKED):
		return connect.CodePermissionDenied
	}
	return connect.CodeUnavailable
}

// injected is the error of a fault.
func injected(fault *control.Fault) *guest.Failure {
	message := fault.Message
	if message == "" {
		message = "this error was injected by a test"
	}
	failure := guest.Fail(injectedCode(fault), authorizing, message)
	if fault.Reason != "" {
		number, known := ctrlv1.FailureReason_value[fault.Reason]
		if !known {
			number = futureEnum
		}
		failure.Reason = ctrlv1.FailureReason(number)
	}
	if fault.Retryable != nil {
		failure.Retryable = *fault.Retryable
	}
	return failure
}

// failInjected answers with the error of a fault on the file endpoints and the
// service handshake.
func (e *exchange) failInjected() {
	failure := injected(e.fault)
	reason := failure.Reason.String()
	if e.fault.Reason != "" {
		reason = e.fault.Reason
	}
	status := e.fault.Status
	if status == 0 {
		status = statuses[failure.Code]
	}
	e.answerError(status, failure.Code.String(), detailOf(reason, failure.Stage.String(), failure.Message, failure.Retryable))
}
