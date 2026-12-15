package kibotos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const defaultWaitTimeout = 30 * time.Second

var (
	// maxWaitChunk caps the server-side timeout of a single wait request.
	maxWaitChunk = 60 * time.Second
	// waitRequestGrace is the slack added to each wait request's client-side
	// limit so the server's own 408 normally arrives before the client gives up.
	waitRequestGrace = 15 * time.Second
)

// ResourceKind identifies the kind of resource a wait or error refers to.
type ResourceKind string

const (
	ResourceKindWorkspace ResourceKind = "workspace"
	ResourceKindVolume    ResourceKind = "volume"
)

// ResourceSnapshot is the resource state embedded in an error's details.
type ResourceSnapshot struct {
	Kind      ResourceKind
	ID        string
	Status    string
	Zone      string
	Failure   *FailureInfo
	Workspace *Workspace
	Volume    *Volume
}

// WaitTimeoutError is returned when a Wait call runs out of time before the
// resource reaches a target status. It matches [context.DeadlineExceeded] via
// errors.Is and [IsWaitTimeout].
type WaitTimeoutError struct {
	Kind       ResourceKind
	ID         string
	Statuses   []string
	LastStatus string
	Timeout    time.Duration
	Resource   *ResourceSnapshot
	RequestID  string
	Err        error
}

// Error implements the error interface.
func (e *WaitTimeoutError) Error() string {
	msg := fmt.Sprintf("kibotos: wait_timeout: timed out after %s waiting for %s %s to reach %s",
		e.Timeout, e.Kind, e.ID, strings.Join(e.Statuses, " or "))
	if e.LastStatus != "" {
		msg += fmt.Sprintf(" (last status: %s)", e.LastStatus)
	}
	return msg
}

// Unwrap returns the underlying error, if any.
func (e *WaitTimeoutError) Unwrap() error { return e.Err }

// Is reports true for [context.DeadlineExceeded].
func (e *WaitTimeoutError) Is(target error) bool { return target == context.DeadlineExceeded }

// Code returns the stable error code "wait_timeout".
func (e *WaitTimeoutError) Code() string { return "wait_timeout" }

// ResourceFromError extracts the workspace or volume snapshot carried in an
// error's details (for example a 409 unexpected_status or a wait timeout).
func ResourceFromError(err error) (*ResourceSnapshot, bool) {
	var wte *WaitTimeoutError
	if errors.As(err, &wte) && wte.Resource != nil {
		return wte.Resource, true
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return nil, false
	}
	return snapshotFromDetails(apiErr.Details)
}

// snapshotFromDetails is best-effort: id, status, zone and failure come from
// the raw map, and the full Workspace or Volume is set only when it decodes.
func snapshotFromDetails(details map[string]any) (*ResourceSnapshot, bool) {
	if len(details) == 0 {
		return nil, false
	}
	if raw, ok := details["workspace"].(map[string]any); ok {
		snap := baseSnapshot(ResourceKindWorkspace, raw)
		var ws Workspace
		if remarshal(raw, &ws) {
			snap.Workspace = &ws
		}
		return snap, true
	}
	if raw, ok := details["volume"].(map[string]any); ok {
		snap := baseSnapshot(ResourceKindVolume, raw)
		var vol Volume
		if remarshal(raw, &vol) {
			snap.Volume = &vol
		}
		return snap, true
	}
	return nil, false
}

func baseSnapshot(kind ResourceKind, raw map[string]any) *ResourceSnapshot {
	snap := &ResourceSnapshot{Kind: kind}
	snap.ID, _ = raw["id"].(string)
	snap.Status, _ = raw["status"].(string)
	snap.Zone, _ = raw["zone"].(string)
	if f, ok := raw["failure"].(map[string]any); ok {
		var info FailureInfo
		if remarshal(f, &info) {
			snap.Failure = &info
		}
	}
	return snap
}

func remarshal(in map[string]any, out any) bool {
	b, err := json.Marshal(in)
	return err == nil && json.Unmarshal(b, out) == nil
}

// wait long-polls GET /{kind}s/{id}/wait until the resource reaches one of
// statuses, decoding it into out. Budget exhaustion yields *WaitTimeoutError;
// context cancellation is returned unchanged.
func (c *Client) wait(ctx context.Context, kind ResourceKind, id string, statuses []string, timeout time.Duration, out any, opts []RequestOption) error {
	if ctx == nil {
		ctx = context.Background()
	}
	budget := timeout
	if budget <= 0 {
		if dl, ok := ctx.Deadline(); ok {
			budget = max(time.Until(dl), 0)
		} else {
			budget = defaultWaitTimeout
		}
	}
	deadline := time.Now().Add(budget)
	path := "/" + string(kind) + "s/" + url.PathEscape(id) + "/wait"

	var last *ResourceSnapshot
	var lastErr *APIError
	timedOut := func() error {
		e := &WaitTimeoutError{Kind: kind, ID: id, Statuses: statuses, Timeout: budget, Resource: last}
		if last != nil {
			e.LastStatus = last.Status
		}
		if lastErr != nil {
			e.RequestID = lastErr.RequestID
			e.Err = lastErr
		}
		return e
	}

	for {
		if err := ctx.Err(); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return timedOut()
			}
			return err
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return timedOut()
		}
		chunk := time.Duration(clampInt(int(math.Ceil(remaining.Seconds())), 1, int(maxWaitChunk/time.Second))) * time.Second

		q := url.Values{}
		for _, st := range statuses {
			q.Add("status", st)
		}
		q.Set("timeout", strconv.Itoa(int(chunk/time.Second)))

		limit := min(chunk, remaining) + waitRequestGrace
		reqOpts := make([]RequestOption, 0, len(opts)+1)
		reqOpts = append(reqOpts, opts...)
		reqOpts = append(reqOpts, withWaitRequestConfig(limit))

		// Bound every transport attempt and retry backoff of this chunk, so a
		// hung server or retried 5xx cannot outlast the budget plus one grace.
		chunkCtx, cancel := context.WithTimeout(ctx, limit)
		err := c.do(chunkCtx, http.MethodGet, path, q, nil, out, reqOpts...)
		cancel()
		if err == nil {
			return nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			if errors.Is(ctxErr, context.DeadlineExceeded) {
				return timedOut()
			}
			return err
		}
		var apiErr *APIError
		if errors.As(err, &apiErr) && IsWaitTimeout(apiErr) {
			lastErr = apiErr
			if snap, ok := snapshotFromDetails(apiErr.Details); ok {
				last = snap
			}
			continue
		}
		if errors.Is(err, context.DeadlineExceeded) {
			// The chunk's limit elapsed without a server response; poll again
			// while budget remains, otherwise the loop head reports timeout.
			continue
		}
		return err
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
