package kibotos

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	mathrand "math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	idempotencyHeader = "Idempotency-Key"
	jsonType          = "application/json"
)

// RequestOption changes a single call.
type RequestOption func(*requestOptions)

type requestOptions struct {
	idempotencyKey string
	headers        http.Header
	attemptTimeout time.Duration // instead of the timeout of the client
	waiting        bool          // a request that the server holds open

	// Options only some calls know. A call that does not know them fails, so
	// that nobody relies on an option without effect.
	special     []string
	skipWait    bool
	waitTimeout time.Duration
	force       bool
	timeout     Timeout
}

// WithIdempotencyKey sets the key that lets the server recognize a repeated
// request. Without it every call gets a random key, which its retries share.
// Set your own to make a call safe to repeat after your program restarted.
func WithIdempotencyKey(key string) RequestOption {
	return func(o *requestOptions) { o.idempotencyKey = key }
}

// WithHeader adds a header to the request.
func WithHeader(key, value string) RequestOption {
	return func(o *requestOptions) {
		if o.headers == nil {
			o.headers = make(http.Header)
		}
		o.headers.Set(key, value)
	}
}

const (
	optionWithoutWait  = "WithoutWait"
	optionWaitTimeout  = "WithWaitTimeout"
	optionForce        = "WithForce"
	optionStartTimeout = "WithStartTimeout"
)

// WithoutWait makes [WorkspacesService.Create], [Workspace.Start] and
// [Workspace.Stop] return as soon as the server accepted the request.
func WithoutWait() RequestOption {
	return func(o *requestOptions) {
		o.skipWait = true
		o.special = append(o.special, optionWithoutWait)
	}
}

// WithWaitTimeout limits how long [WorkspacesService.Create],
// [Workspace.Start] and [Workspace.Stop] wait for the workspace. The default
// is [DefaultWaitTimeout].
func WithWaitTimeout(d time.Duration) RequestOption {
	return func(o *requestOptions) {
		o.waitTimeout = d
		o.special = append(o.special, optionWaitTimeout)
	}
}

// WithForce makes [Workspace.Stop] stop the workspace without giving its
// processes time to end.
func WithForce() RequestOption {
	return func(o *requestOptions) {
		o.force = true
		o.special = append(o.special, optionForce)
	}
}

// WithStartTimeout makes [Workspace.Start] set when the workspace expires.
func WithStartTimeout(timeout Timeout) RequestOption {
	return func(o *requestOptions) {
		o.timeout = timeout
		o.special = append(o.special, optionStartTimeout)
	}
}

// collect applies the options. known names the special options the call
// understands.
func collect(opts []RequestOption, known ...string) (requestOptions, error) {
	var o requestOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	for _, name := range o.special {
		if !slices.Contains(known, name) {
			return o, fmt.Errorf("kibotos: %s has no effect on this call", name)
		}
	}
	return o, nil
}

// fetch sends a request to the API and decodes the answer:
//
//	fetch[Volume](ctx, c, opts)(v1.NewGetVolumeRequest(c.server, id))
func fetch[T any](ctx context.Context, c *Client, opts []RequestOption) func(*http.Request, error) (*T, error) {
	options, err := collect(opts)
	if err != nil {
		return func(*http.Request, error) (*T, error) { return nil, err }
	}
	return doRequest[T](ctx, c, options)
}

// doRequest is fetch with options that were collected before.
func doRequest[T any](ctx context.Context, c *Client, options requestOptions) func(*http.Request, error) (*T, error) {
	return func(req *http.Request, err error) (*T, error) {
		if err != nil {
			return nil, fmt.Errorf("kibotos: build request: %w", err)
		}
		return do[T](ctx, c, options, req)
	}
}

// send is fetch for an answer without content.
func send(ctx context.Context, c *Client, opts []RequestOption) func(*http.Request, error) error {
	return func(req *http.Request, err error) error {
		_, err = fetch[struct{}](ctx, c, opts)(req, err)
		return err
	}
}

func do[T any](ctx context.Context, c *Client, options requestOptions, req *http.Request) (*T, error) {
	response, err := c.roundTrip(ctx, options, req)
	if err != nil {
		return nil, err
	}
	out := new(T)
	if len(response.body) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(response.body, out); err != nil {
		return nil, fmt.Errorf("kibotos: decode response: %w", err)
	}
	return out, nil
}

// Do sends a request to the API, for operations and parameters that this
// package does not have yet. It has the credential, the retries and the errors
// of all other calls. The path is that of the API reference, such as
// "/v1/volumes?limit=10". The body is encoded as JSON and the answer decoded
// into result; both can be nil.
func (c *Client) Do(ctx context.Context, method, path string, body, result any, opts ...RequestOption) error {
	options, err := collect(opts)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(path, "/v1/") {
		return fmt.Errorf("kibotos: the path must begin with /v1/: %q", path)
	}
	var content io.Reader
	if body != nil {
		if content, err = jsonBody(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.server+path[1:], content)
	if err != nil {
		return fmt.Errorf("kibotos: build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", jsonType)
	}
	response, err := c.roundTrip(ctx, options, req)
	if err != nil || result == nil || len(response.body) == 0 {
		return err
	}
	if err := json.Unmarshal(response.body, result); err != nil {
		return fmt.Errorf("kibotos: decode response: %w", err)
	}
	return nil
}

type apiResponse struct {
	header http.Header
	body   []byte
}

// roundTrip sends a request until it succeeds, fails for good, or the retries
// are used up.
func (c *Client) roundTrip(ctx context.Context, options requestOptions, req *http.Request) (*apiResponse, error) {
	c.setHeaders(req, options)
	timeout := c.timeout
	if options.attemptTimeout > 0 {
		timeout = options.attemptTimeout
	}
	var response *apiResponse
	err := c.retry(ctx, func() error {
		attempt, cancel := ctx, context.CancelFunc(func() {})
		if timeout > 0 {
			attempt, cancel = context.WithTimeout(ctx, timeout)
		}
		defer cancel()
		var err error
		response, err = c.once(attempt, req)
		return err
	}, func(err error) bool {
		if options.waiting && (IsWaitTimeout(err) || errors.Is(err, context.DeadlineExceeded)) {
			return false // the caller asks again with what is left of its time
		}
		return retryable(err)
	})
	if err != nil {
		return nil, err
	}
	return response, nil
}

func (c *Client) setHeaders(req *http.Request, options requestOptions) {
	for key, values := range c.header {
		req.Header[key] = slices.Clone(values)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", jsonType)
	req.Header.Set("User-Agent", c.userAgent)
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		// One key for all attempts: the server answers a repeated request
		// with the result of the first instead of doing the work twice.
		key := options.idempotencyKey
		if key == "" {
			key = newIdempotencyKey()
		}
		req.Header.Set(idempotencyHeader, key)
	}
	for key, values := range options.headers {
		req.Header[key] = slices.Clone(values)
	}
}

func (c *Client) once(ctx context.Context, req *http.Request) (*apiResponse, error) {
	attempt := req.Clone(ctx)
	if req.GetBody != nil {
		body, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		attempt.Body = body
	}
	response, err := c.http.Do(attempt)
	if err != nil {
		return nil, connectionError(ctx, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	switch {
	case err != nil && response.StatusCode < 300:
		return nil, connectionError(ctx, err)
	case err != nil:
		body = nil // the status alone says enough
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, parseAPIError(response.StatusCode, response.Header, body)
	}
	return &apiResponse{response.Header, body}, nil
}

// retry calls attempt until it succeeds, fails with an error that again
// refuses, or the retries are used up.
func (c *Client) retry(ctx context.Context, attempt func() error, again func(error) bool) error {
	for n := 0; ; n++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := attempt()
		if err == nil || n >= c.maxRetries || ctx.Err() != nil || !again(err) {
			return err
		}
		if sleepErr := c.pause(ctx, n, err); sleepErr != nil {
			return sleepErr
		}
	}
}

// pause waits before the attempt after attempt n, which failed with err.
func (c *Client) pause(ctx context.Context, n int, err error) error {
	delay := c.backoff(n)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.retryAfter >= 0 && apiErr.Status == http.StatusTooManyRequests {
		delay = apiErr.retryAfter
	}
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// backoff grows with every attempt. The random part keeps clients that failed
// together from coming back together.
func (c *Client) backoff(attempt int) time.Duration {
	delay := math.Min(float64(c.minBackoff)*math.Pow(2, float64(attempt)), float64(c.maxBackoff))
	return time.Duration(delay * (0.5 + 0.5*mathrand.Float64()))
}

// parseRetryAfter returns -1 when the header says nothing.
func parseRetryAfter(header string, now time.Time) time.Duration {
	header = strings.TrimSpace(header)
	if seconds, err := strconv.ParseFloat(header, 64); err == nil {
		return time.Duration(max(seconds, 0) * float64(time.Second))
	}
	if at, err := http.ParseTime(header); err == nil {
		return max(at.Sub(now), 0)
	}
	return -1
}

func newIdempotencyKey() string {
	var b [16]byte
	rand.Read(b[:]) // never fails
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// jsonBody encodes a request the generated types cannot express.
func jsonBody(body any) (io.Reader, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("kibotos: encode request: %w", err)
	}
	return bytes.NewReader(data), nil
}

// needID reports an empty identifier before it turns into a request for
// something else: /v1/volumes/ is not a volume.
func needID(ids ...string) error {
	for _, id := range ids {
		if strings.Trim(id, ".") == "" {
			return errors.New("kibotos: an identifier is empty")
		}
	}
	return nil
}
