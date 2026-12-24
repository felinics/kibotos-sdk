package kibotos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// DefaultWaitTimeout limits how long the SDK waits for a workspace or a
// volume when the context has no deadline.
const DefaultWaitTimeout = 5 * time.Minute

// ResourceKind is the kind of resource an error is about.
type ResourceKind string

// The kinds of resources.
const (
	ResourceKindWorkspace ResourceKind = "workspace"
	ResourceKindVolume    ResourceKind = "volume"
	ResourceKindBuild     ResourceKind = "build"
)

// ResourceSnapshot is the state of a resource when an error happened.
type ResourceSnapshot struct {
	// Kind is the kind of the resource.
	Kind ResourceKind
	// ID identifies the resource.
	ID string
	// Status is the status it had.
	Status string
	// Zone is the zone it is in.
	Zone string
	// Failure tells why the resource failed, if it did.
	Failure *Failure
	// Workspace is the resource if it is a workspace.
	Workspace *WorkspaceData
	// Volume is the resource if it is a volume.
	Volume *Volume
	// Build is the resource if it is a build.
	Build *Build
}

// WaitTimeoutError is a resource that did not reach a status in time.
// [errors.Is] matches it with [context.DeadlineExceeded].
type WaitTimeoutError struct {
	// Kind is the kind of the resource.
	Kind ResourceKind
	// ID identifies the resource.
	ID string
	// Statuses are those the call waited for.
	Statuses []string
	// LastStatus is the last known status.
	LastStatus string
	// Timeout is how long the call waited.
	Timeout time.Duration
	// Resource is the last known state, or nil.
	Resource *ResourceSnapshot
	// RequestID identifies the last request.
	RequestID string
	// Err is the last answer of the server, or nil.
	Err error
}

// Error implements the error interface.
func (e *WaitTimeoutError) Error() string {
	msg := fmt.Sprintf("kibotos: wait_timeout: %s %s did not become %s within %s",
		e.Kind, e.ID, strings.Join(e.Statuses, " or "), e.Timeout.Round(time.Millisecond))
	if e.LastStatus != "" {
		msg += fmt.Sprintf(" (last status: %s)", e.LastStatus)
	}
	return msg
}

// Unwrap returns the last answer of the server.
func (e *WaitTimeoutError) Unwrap() error { return e.Err }

// Is matches [context.DeadlineExceeded].
func (e *WaitTimeoutError) Is(target error) bool { return target == context.DeadlineExceeded }

// ResourceFromError returns the state of the resource an error is about, for
// example why a workspace failed that [WorkspacesService.Create] waited for.
func ResourceFromError(err error) (*ResourceSnapshot, bool) {
	var timeout *WaitTimeoutError
	if errors.As(err, &timeout) && timeout.Resource != nil {
		return timeout.Resource, true
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return nil, false
	}
	return snapshot(apiErr.Details)
}

func snapshot(details map[string]any) (*ResourceSnapshot, bool) {
	for _, kind := range []ResourceKind{ResourceKindWorkspace, ResourceKindVolume, ResourceKindBuild} {
		raw, ok := details[string(kind)].(map[string]any)
		if !ok {
			continue
		}
		data, err := json.Marshal(raw)
		if err != nil {
			return nil, false
		}
		// What a newer server sends may not fit the whole type. The common
		// fields are still worth having.
		s := &ResourceSnapshot{Kind: kind}
		s.ID, _ = raw["id"].(string)
		s.Status, _ = raw["status"].(string)
		s.Zone, _ = raw["zone"].(string)
		switch kind {
		case ResourceKindWorkspace:
			s.Workspace = decoded[WorkspaceData](data)
		case ResourceKindVolume:
			s.Volume = decoded[Volume](data)
		case ResourceKindBuild:
			s.Build = decoded[Build](data)
		}
		if common := decoded[struct{ Failure *Failure }](data); common != nil {
			s.Failure = common.Failure
		}
		return s, true
	}
	return nil, false
}

func decoded[T any](data []byte) *T {
	out := new(T)
	if json.Unmarshal(data, out) != nil {
		return nil
	}
	return out
}

// waiter waits until a resource has one of the statuses.
type waiter[S ~string] struct {
	kind     ResourceKind
	id       string
	statuses []S
	// limit is how long to wait when the context has no deadline; zero means
	// for ever.
	limit time.Duration
	// request asks the server to wait up to the given number of seconds.
	request func(statuses []S, seconds *int) (*http.Request, error)
	// load asks for the resource.
	load func() (*http.Request, error)
}

// explain adds to an error of the server why the resource cannot reach the
// status any more. The server says only that it cannot.
func (w waiter[S]) explain(ctx context.Context, c *Client, e *APIError) {
	last, ok := snapshot(e.Details)
	if !ok || last.Failure == nil && last.Status == "failed" {
		ctx, cancel := context.WithTimeout(ctx, c.waitGrace)
		defer cancel()
		req, err := w.load()
		if err != nil {
			return
		}
		raw, err := do[map[string]any](ctx, c, requestOptions{}, req)
		if err != nil {
			return // what the server said is still true
		}
		loaded, found := snapshot(map[string]any{string(w.kind): *raw})
		if !found || ok && loaded.Failure == nil {
			return
		}
		if e.Details == nil {
			e.Details = map[string]any{}
		}
		e.Details[string(w.kind)], last = *raw, loaded
	}
	e.Message = fmt.Sprintf("%s: %s %s is %s", strings.TrimSuffix(e.Message, "."), w.kind, w.id, last.Status)
	if last.Failure != nil {
		e.Message += ": " + last.Failure.Code + ": " + last.Failure.Message
	}
}

func wait[T any, S ~string](ctx context.Context, c *Client, w waiter[S]) (*T, error) {
	started := time.Now()
	deadline, limited := ctx.Deadline()
	if !limited && w.limit > 0 {
		deadline, limited = started.Add(w.limit), true
	}
	var last *APIError
	timedOut := func() error {
		e := &WaitTimeoutError{Kind: w.kind, ID: w.id, Timeout: time.Since(started)}
		for _, status := range w.statuses {
			e.Statuses = append(e.Statuses, string(status))
		}
		if last != nil {
			e.Err, e.RequestID = last, last.RequestID
			if s, ok := snapshot(last.Details); ok {
				e.Resource, e.LastStatus = s, s.Status
			}
		}
		return e
	}
	for {
		if err := ctx.Err(); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		chunk := c.waitChunk
		if limited {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return nil, timedOut()
			}
			chunk = min(chunk, remaining)
		}
		// Rounded down, so that the server answers with the status of the
		// resource before the context ends.
		seconds := max(int(chunk.Seconds()), 1)
		req, err := w.request(w.statuses, &seconds)
		if err != nil {
			return nil, fmt.Errorf("kibotos: build request: %w", err)
		}
		out, err := func() (*T, error) {
			// Retries of a server that hangs must not outlast the chunk.
			attempt, cancel := context.WithTimeout(ctx, chunk+c.waitGrace)
			defer cancel()
			return do[T](attempt, c, requestOptions{attemptTimeout: chunk + c.waitGrace, waiting: true}, req)
		}()
		if err == nil {
			return out, nil
		}
		if apiErr := (*APIError)(nil); errors.As(err, &apiErr) && IsWaitTimeout(err) {
			last = apiErr
			continue
		} else if apiErr != nil && IsUnexpectedStatus(err) {
			w.explain(ctx, c, apiErr)
			return nil, err
		}
		if ctx.Err() == nil && !errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
	}
}
