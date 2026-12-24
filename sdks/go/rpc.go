package kibotos

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	connect "connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
	ctrlv1 "github.com/felinics/kibotos-sdk/sdks/go/rpc/kibotos/ctrl/v1"
	"github.com/felinics/kibotos-sdk/sdks/go/rpc/kibotos/ctrl/v1/ctrlv1connect"
)

// RPCClients are the clients that are generated from the contracts of the
// services inside a workspace. The packages below
// github.com/felinics/kibotos-sdk/sdks/go/rpc hold the messages.
//
// Their calls use the credential of the session and get a new one when they
// need it, but beyond that nothing is repeated. Errors are the same as those of
// the rest of this package.
type RPCClients struct {
	// Processes runs and controls processes.
	Processes ctrlv1connect.ProcessServiceClient
	// Filesystem works with directories; the content of files goes over HTTP.
	Filesystem ctrlv1connect.FilesystemServiceClient
	// Desktop controls the desktop.
	Desktop ctrlv1connect.DesktopServiceClient
}

func newRPCClients(client *connect.Client) RPCClients {
	return RPCClients{
		Processes:  ctrlv1connect.NewProcessServiceClient(client),
		Filesystem: ctrlv1connect.NewFilesystemServiceClient(client),
		Desktop:    ctrlv1connect.NewDesktopServiceClient(client),
	}
}

// rpcTransport carries the calls of [Session.RPC].
type rpcTransport struct{ session *Session }

func (t rpcTransport) NewClientStream(ctx context.Context, spec connect.Spec) (connect.ClientStream, error) {
	ctx, cancel := context.WithCancel(ctx)
	return &rpcCall{session: t.session, ctx: ctx, cancel: cancel, spec: spec}, nil
}

// rpcCall is a call with one request, which all methods have. It is sent again
// with a new credential when the workspace refuses the first one.
type rpcCall struct {
	connect.ClientStream // of the last attempt

	session  *Session
	ctx      context.Context
	cancel   context.CancelFunc
	spec     connect.Spec
	request  any
	grant    *grant
	answered bool
}

// Send implements [connect.ClientStream].
func (c *rpcCall) Send(request any) error {
	c.request = request
	return nil
}

// CloseSend implements [connect.ClientStream]. The request is complete, so this
// sends it.
func (c *rpcCall) CloseSend() (err error) {
	if c.grant, err = c.session.grant(c.ctx, v1.ServiceTarget{}, false); err != nil {
		return err
	}
	if c.ClientStream, err = c.grant.transport.NewClientStream(c.ctx, c.spec); err != nil {
		return rpcError(c.ctx, err)
	}
	if err = c.ClientStream.Send(c.request); err != nil && !errors.Is(err, io.EOF) { // Receive knows why it ended
		return rpcError(c.ctx, err)
	}
	return rpcError(c.ctx, c.ClientStream.CloseSend())
}

// Receive implements [connect.ClientStream].
func (c *rpcCall) Receive(answer any) error {
	err := rpcError(c.ctx, c.ClientStream.Receive(answer))
	first := !c.answered
	c.answered = true
	if !sessionRejected(err) {
		return err
	}
	c.session.drop(v1.ServiceTarget{}, c.grant)
	if !first || c.spec.Procedure == ctrlv1connect.DesktopServicePerformActionsProcedure && !IsUnauthenticated(err) {
		return err // see Desktop.send for the exception
	}
	c.ClientStream.Close()
	if err := c.CloseSend(); err != nil {
		return err
	}
	return rpcError(c.ctx, c.ClientStream.Receive(answer))
}

// Close implements [connect.ClientStream]. It may interrupt Receive.
func (c *rpcCall) Close() error {
	c.cancel()
	return nil
}

const (
	reasonPrefix         = "FAILURE_REASON_"
	reasonSessionExpired = reasonPrefix + "SESSION_EXPIRED"
	reasonSessionRevoked = reasonPrefix + "SESSION_REVOKED"

	// stageAuthorizing is the stage of a call that has not reached the
	// workspace yet.
	stageAuthorizing = "FAILURE_STAGE_AUTHORIZING_DATA_PLANE"
)

// workspaceFailure is a failure as the RPCs, the file API and the service
// connections of a workspace describe it.
type workspaceFailure struct {
	code      string // the name of the Connect code
	status    int
	reason    string
	stage     string
	retryable *bool
	message   string
	packID    string
}

func (f workspaceFailure) err() *APIError {
	status := f.status
	if status == 0 {
		status = codeStatus(f.code)
	}
	e := &APIError{
		Code: failureCode(f.code, f.reason), Status: status, Message: f.message, Reason: f.reason,
		Details: map[string]any{}, retryAfter: -1, sessionCall: true,
	}
	flag := f.retryable
	if flag == nil {
		again := f.code == "unavailable" || isRetryableStatus(status) && status != http.StatusInternalServerError
		flag = &again
	}
	e.Retryable = retryableResponse(status, e.Code, flag)
	if e.Message == "" {
		e.Message = strings.ReplaceAll(e.Code, "_", " ")
	}
	if f.stage != "" {
		e.Details["stage"] = f.stage
	}
	if f.packID != "" {
		e.Details["pack_id"] = f.packID
	}
	return e
}

// failureCode names a failure in the words of the API: by its reason, and
// without one by its Connect code.
func failureCode(code, reason string) string {
	name := strings.ToLower(strings.TrimPrefix(reason, reasonPrefix))
	switch {
	case code == codeAlreadyExists:
		return code // the reason only says that there was a conflict
	case name == "cancelled":
		return "canceled"
	case name != "" && name != "unspecified":
		return name
	case code == "unimplemented":
		return codeCapabilityUnavailable
	case code == "invalid_argument":
		return "invalid_request"
	case code == "failed_precondition", code == "aborted":
		return codeConflict
	case code == "deadline_exceeded":
		return "timed_out"
	case code == "":
		return codeHTTPError
	}
	return code
}

// codeStatus is the HTTP status that belongs to a Connect code.
func codeStatus(code string) int {
	switch code {
	case "invalid_argument":
		return http.StatusBadRequest
	case "unauthenticated":
		return http.StatusUnauthorized
	case "permission_denied":
		return http.StatusForbidden
	case "not_found":
		return http.StatusNotFound
	case "unimplemented":
		return http.StatusNotImplemented
	case codeAlreadyExists, "failed_precondition", "aborted":
		return http.StatusConflict
	case "resource_exhausted":
		return http.StatusTooManyRequests
	case "canceled":
		return 499
	case "unavailable":
		return http.StatusServiceUnavailable
	case "deadline_exceeded":
		return http.StatusGatewayTimeout
	}
	return http.StatusInternalServerError
}

// rpcError turns an error of the RPC library into one of this package.
func rpcError(ctx context.Context, err error) error {
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		return err
	}
	if cause := connectErr.Unwrap(); cause != nil {
		// Only failures on this side have a cause.
		return connectionError(ctx, cause)
	}
	f := workspaceFailure{code: connectErr.Code().String(), message: connectErr.Message()}
	for _, raw := range connectErr.Details() {
		message, err := connectproto.UnmarshalErrorDetail(raw)
		detail, ok := message.(*ctrlv1.ErrorDetail)
		if err != nil || !ok {
			continue
		}
		f.reason, f.stage = enumName(detail.Reason.String(), detail.Reason == 0), enumName(detail.Stage.String(), detail.Stage == 0)
		f.retryable, f.packID = &detail.Retryable, detail.PackId
		if detail.Message != "" {
			f.message = detail.Message
		}
	}
	return f.err()
}

// rpcAnswer is what the errors of the RPC library do not tell about an answer.
type rpcAnswer struct{ retryAfter atomic.Pointer[string] }

type rpcAnswerKey struct{}

// noteAnswer makes [sessionDoer] note the answer to the call with this context.
func noteAnswer(ctx context.Context) (context.Context, *rpcAnswer) {
	answer := new(rpcAnswer)
	return context.WithValue(ctx, rpcAnswerKey{}, answer), answer
}

func (a *rpcAnswer) addTo(err error) error {
	e, ok := err.(*APIError)
	if header := a.retryAfter.Load(); ok && header != nil {
		e.retryAfter = parseRetryAfter(*header, time.Now())
	}
	return err
}

func enumName(name string, unspecified bool) string {
	if unspecified {
		return ""
	}
	return name
}

// fileError reads the error body of the file API and of a refused service
// connection.
func fileError(response *http.Response, body []byte) *APIError {
	var parsed struct {
		Code   string `json:"code"`
		Detail struct {
			Reason    string `json:"reason"`
			Stage     string `json:"stage"`
			Retryable bool   `json:"retryable"`
			Message   string `json:"message"`
		} `json:"detail"`
	}
	f := workspaceFailure{status: response.StatusCode}
	if json.Unmarshal(body, &parsed) == nil && parsed.Code != "" {
		f.code, f.reason, f.stage = parsed.Code, parsed.Detail.Reason, parsed.Detail.Stage
		f.message, f.retryable = parsed.Detail.Message, &parsed.Detail.Retryable
		if response.StatusCode == http.StatusMethodNotAllowed && f.reason == "" {
			f.code = "unimplemented"
		}
	} else {
		f.message = http.StatusText(response.StatusCode)
		switch response.StatusCode {
		case http.StatusUnauthorized:
			f.code = codeUnauthenticated
		case http.StatusForbidden:
			f.code = "permission_denied"
		case http.StatusNotFound:
			f.code = "not_found"
		case http.StatusRequestEntityTooLarge:
			f.code = "resource_exhausted"
		case http.StatusServiceUnavailable:
			f.code = "unavailable"
		case http.StatusGatewayTimeout:
			f.code = "deadline_exceeded"
		}
	}
	e := f.err()
	e.RequestID = response.Header.Get("Request-Id")
	e.retryAfter = parseRetryAfter(response.Header.Get("Retry-After"), time.Now())
	return e
}

// ambiguous reports whether a failed call into a workspace may have had an
// effect.
func ambiguous(err error) bool {
	var connErr *ConnectionError
	if errors.As(err, &connErr) {
		var opErr *net.OpError
		return !errors.As(err, &opErr) || opErr.Op != "dial"
	}
	return !matches(err, func(e *APIError) bool {
		return e.Status == http.StatusTooManyRequests || e.Details["stage"] == stageAuthorizing
	})
}
