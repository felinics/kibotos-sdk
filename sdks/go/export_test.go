package kibotos

import (
	"context"
	"net/http"
	"time"
)

// SetWaitRequestGraceForTest overrides waitRequestGrace and returns a restore func.
func SetWaitRequestGraceForTest(d time.Duration) func() {
	old := waitRequestGrace
	waitRequestGrace = d
	return func() { waitRequestGrace = old }
}

// SetMaxWaitChunkForTest overrides maxWaitChunk and returns a restore func.
func SetMaxWaitChunkForTest(d time.Duration) func() {
	old := maxWaitChunk
	maxWaitChunk = d
	return func() { maxWaitChunk = old }
}

// WaitRequestForTest sends one wait-configured GET through do() with the
// given per-attempt limit.
func (c *Client) WaitRequestForTest(ctx context.Context, path string, perAttempt time.Duration) error {
	return c.do(ctx, http.MethodGet, path, nil, nil, nil, withWaitRequestConfig(perAttempt))
}
