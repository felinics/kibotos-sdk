package control

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

// Fault changes how the server treats the next calls of one operation.
type Fault struct {
	// Operation is a name from the report, such as createWorkspace,
	// ProcessService/Start or service.
	Operation string `json:"operation"`
	// WorkspaceID limits the fault to calls about one workspace.
	WorkspaceID string `json:"workspace_id,omitempty"`
	// Times is how many calls the fault applies to, 1 by default and -1 for
	// every call until a reset.
	Times int `json:"times,omitempty"`
	// Skip lets that many calls pass before the fault applies.
	Skip int `json:"skip,omitempty"`

	// DelayMillis waits before the call is served.
	DelayMillis int `json:"delay_ms,omitempty"`

	// Status, Code or Reason answer the call with an error. Code is an error
	// code of v1, or a Connect code such as unavailable on the data plane, where
	// Reason names the FailureReason. What is left out follows from the rest.
	Status     int            `json:"status,omitempty"`
	Code       string         `json:"code,omitempty"`
	Reason     string         `json:"reason,omitempty"`
	Message    string         `json:"message,omitempty"`
	Retryable  *bool          `json:"retryable,omitempty"`
	RetryAfter string         `json:"retry_after,omitempty"`
	Details    map[string]any `json:"details,omitempty"`
	// RawBody replaces the error body, as a proxy in front of the server would.
	RawBody string `json:"raw_body,omitempty"`

	// Disconnect closes the connection without an answer.
	Disconnect bool `json:"disconnect,omitempty"`
	// After lets the operation take effect before the error or the disconnect:
	// the client does not learn that the call succeeded.
	After bool `json:"after,omitempty"`

	// BreakAfterBytes closes the connection once that much of the answer's body
	// was sent, BreakAfterMessages once a stream sent that many messages.
	BreakAfterBytes    *int64 `json:"break_after_bytes,omitempty"`
	BreakAfterMessages *int   `json:"break_after_messages,omitempty"`
	// BreakRequestAfterBytes closes the connection once that much of the
	// request's body was read.
	BreakRequestAfterBytes *int64 `json:"break_request_after_bytes,omitempty"`

	// CloseCode ends a service connection with this close code; together with
	// BreakAfterBytes or BreakAfterMessages not before that point.
	CloseCode   int    `json:"close_code,omitempty"`
	CloseReason string `json:"close_reason,omitempty"`

	// Merge is a JSON merge patch for the body of a successful v1 answer.
	Merge json.RawMessage `json:"merge,omitempty"`
}

func (f *Fault) prepare() error {
	if f.Times == 0 {
		f.Times = 1
	}
	breaks := f.BreakAfterBytes != nil || f.BreakAfterMessages != nil || f.BreakRequestAfterBytes != nil
	switch {
	case f.Operation == "":
		return errors.New("a fault needs an operation")
	case !f.Fails() && !f.Disconnect && !breaks && f.CloseCode == 0 && f.DelayMillis == 0 && len(f.Merge) == 0:
		return errors.New("the fault has no effect: set status, code, reason, disconnect, delay_ms, merge, close_code or a break_ field")
	case f.After && !f.Fails() && !f.Disconnect:
		return errors.New("after needs status, code, reason or disconnect")
	}
	return nil
}

// Fails reports whether the fault answers with an error.
func (f *Fault) Fails() bool {
	return f != nil && (f.Status != 0 || f.Code != "" || f.Reason != "" || f.RawBody != "")
}

// Before reports whether the fault ends the call before it takes effect.
func (f *Fault) Before() bool { return f != nil && !f.After && (f.Fails() || f.Disconnect) }

// Delay waits as long as the fault asks for.
func (f *Fault) Delay(r *http.Request) {
	if f == nil || f.DelayMillis == 0 {
		return
	}
	select {
	case <-time.After(time.Duration(f.DelayMillis) * time.Millisecond):
	case <-r.Context().Done():
	}
}

// Drop closes the connection of the request being served without an answer.
func Drop() { panic(http.ErrAbortHandler) }

// Abort cuts the answer to the request being served: the status and what was
// written before are sent, but the answer has no proper end.
func Abort(w http.ResponseWriter) {
	_ = http.NewResponseController(w).Flush()
	Drop()
}

// Wrap applies the parts of the fault that break a transfer.
func (f *Fault) Wrap(w http.ResponseWriter, r *http.Request) (http.ResponseWriter, *http.Request) {
	if f == nil {
		return w, r
	}
	if f.BreakRequestAfterBytes != nil {
		clone := *r
		clone.Body = &breakingBody{ReadCloser: r.Body, left: *f.BreakRequestAfterBytes}
		r = &clone
	}
	if f.BreakAfterBytes != nil {
		w = &breakingWriter{ResponseWriter: w, left: *f.BreakAfterBytes}
	}
	return w, r
}

// ErrBroken is what a request body reports once a fault cut it.
var ErrBroken = errors.New("the connection was broken on purpose")

type breakingBody struct {
	io.ReadCloser
	left int64
}

func (b *breakingBody) Read(data []byte) (int, error) {
	if b.left <= 0 {
		return 0, ErrBroken
	}
	n, err := b.ReadCloser.Read(data[:min(int64(len(data)), b.left)])
	b.left -= int64(n)
	return n, err
}

type breakingWriter struct {
	http.ResponseWriter
	left int64
}

func (w *breakingWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *breakingWriter) Flush() { _ = http.NewResponseController(w.ResponseWriter).Flush() }

func (w *breakingWriter) Write(data []byte) (int, error) {
	n, err := w.ResponseWriter.Write(data[:min(int64(len(data)), w.left)])
	w.left -= int64(n)
	if err == nil && n < len(data) {
		Abort(w.ResponseWriter)
	}
	return n, err
}
