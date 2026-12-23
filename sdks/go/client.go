package kibotos

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the address of the Kibotos API.
	DefaultBaseURL = "https://api.kibo.to/v1"
	// DefaultTimeout limits one attempt of a request.
	DefaultTimeout = 30 * time.Second
	// DefaultMaxRetries is how often a request is repeated after a failure
	// that can pass.
	DefaultMaxRetries = 3
	// Version is the version of this SDK.
	Version = "0.2.0"

	defaultMinBackoff = 500 * time.Millisecond
	defaultMaxBackoff = 8 * time.Second
)

// Client talks to the Kibotos API. It is safe for concurrent use; create one
// and keep it.
type Client struct {
	apiKey     string
	server     string // the base URL without /v1
	header     http.Header
	timeout    time.Duration
	maxRetries int
	userAgent  string
	minBackoff time.Duration
	maxBackoff time.Duration

	// waitChunk is how long the server holds a request open that waits for a
	// status, and waitGrace how much later the client gives up.
	waitChunk time.Duration
	waitGrace time.Duration
	// resumeWindow is how long a broken connection to a process is given to
	// come back. A process can run for hours, so this is longer than for a
	// request.
	resumeWindow time.Duration

	// http serves requests that end by themselves; stream serves those that
	// may go on for hours. Neither follows redirects.
	http   *http.Client
	stream *http.Client

	// Workspaces creates and finds workspaces.
	Workspaces *WorkspacesService
	// Volumes manages disks that outlive a workspace.
	Volumes *VolumesService
	// Templates manages the images workspaces start from.
	Templates *TemplatesService
	// Packs manages the software that is added to workspaces.
	Packs *PacksService
	// Exposures finds and revokes the public addresses of workspace ports.
	// [Workspace.Expose] creates them.
	Exposures *ExposuresService
	// Egresses manages outbound proxies.
	Egresses *EgressesService
	// Resolvers manages custom DNS servers.
	Resolvers *ResolversService
	// Zones lists the availability zones.
	Zones *ZonesService
	// Registry issues credentials for pushing images.
	Registry *RegistryService
	// Builds builds templates and Packs step by step. [TemplatesService.Build]
	// and [PacksService.Build] do it in one call.
	Builds *BuildsService
}

// ClientOption configures a [Client].
type ClientOption func(*clientConfig)

type clientConfig struct {
	baseURL    string
	httpClient *http.Client
	header     http.Header
	timeout    time.Duration
	maxRetries int
	userAgent  string
	minBackoff time.Duration
	maxBackoff time.Duration
}

// WithBaseURL sets the address of the API. It may end with /v1 or not.
func WithBaseURL(baseURL string) ClientOption {
	return func(c *clientConfig) { c.baseURL = baseURL }
}

// WithHTTPClient sets the HTTP client for all connections, those into
// workspaces included. Its Timeout does not apply to connections that carry
// the output of a process, the content of a file or a tunnel.
func WithHTTPClient(client *http.Client) ClientOption {
	return func(c *clientConfig) { c.httpClient = client }
}

// WithOrganization names the organization that requests are for. It is needed
// only when the credential belongs to a user instead of an organization.
func WithOrganization(id string) ClientOption {
	return WithDefaultHeader("X-Kibotos-Organization", id)
}

// WithDefaultHeader adds a header to every request to the API. It is not sent
// to workspaces.
func WithDefaultHeader(key, value string) ClientOption {
	return func(c *clientConfig) { c.header.Set(key, value) }
}

// WithMaxRetries sets how often a request is repeated after a failure that can
// pass. Zero turns retries off.
func WithMaxRetries(n int) ClientOption {
	return func(c *clientConfig) { c.maxRetries = max(n, 0) }
}

// WithTimeout limits one attempt of a request; zero means no limit. Use a
// context to limit a whole call. Transfers of files and the output of
// processes are not limited.
func WithTimeout(d time.Duration) ClientOption {
	return func(c *clientConfig) { c.timeout = d }
}

// WithUserAgent replaces the User-Agent header.
func WithUserAgent(userAgent string) ClientOption {
	return func(c *clientConfig) { c.userAgent = userAgent }
}

// WithRetryBackoff sets the shortest and the longest pause between attempts.
func WithRetryBackoff(minDelay, maxDelay time.Duration) ClientOption {
	return func(c *clientConfig) {
		if minDelay > 0 {
			c.minBackoff = minDelay
		}
		if maxDelay > 0 {
			c.maxBackoff = maxDelay
		}
	}
}

// NewClient creates a client for the given API key.
func NewClient(apiKey string, opts ...ClientOption) (*Client, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, errors.New("kibotos: API key is required")
	}
	cfg := clientConfig{
		baseURL:    DefaultBaseURL,
		header:     make(http.Header),
		timeout:    DefaultTimeout,
		maxRetries: DefaultMaxRetries,
		userAgent:  "kibotos-go/" + Version,
		minBackoff: defaultMinBackoff,
		maxBackoff: defaultMaxBackoff,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	baseURL, err := NormalizeBaseURL(cfg.baseURL)
	if err != nil {
		return nil, err
	}
	if cfg.httpClient == nil {
		cfg.httpClient = &http.Client{Transport: defaultTransport()}
	}
	short := *cfg.httpClient
	short.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	long := short
	long.Timeout = 0

	c := &Client{
		apiKey:     apiKey,
		server:     strings.TrimSuffix(baseURL, "v1"),
		header:     cfg.header,
		timeout:    cfg.timeout,
		maxRetries: cfg.maxRetries,
		userAgent:  cfg.userAgent,
		minBackoff: cfg.minBackoff,
		maxBackoff: max(cfg.maxBackoff, cfg.minBackoff),
		http:       &short,
		stream:     &long,

		waitChunk:    time.Minute,
		waitGrace:    15 * time.Second,
		resumeWindow: 2 * time.Minute,
	}
	c.Workspaces = &WorkspacesService{c}
	c.Volumes = &VolumesService{c}
	c.Templates = &TemplatesService{c}
	c.Packs = &PacksService{c}
	c.Exposures = &ExposuresService{c}
	c.Egresses = &EgressesService{c}
	c.Resolvers = &ResolversService{c}
	c.Zones = &ZonesService{c}
	c.Registry = &RegistryService{c}
	c.Builds = &BuildsService{c}
	return c, nil
}

// NewClientFromEnv creates a client from the environment variables
// KIBOTOS_API_KEY and, if set, KIBOTOS_API_URL. The options win over the
// environment.
func NewClientFromEnv(opts ...ClientOption) (*Client, error) {
	apiKey := strings.TrimSpace(os.Getenv("KIBOTOS_API_KEY"))
	if apiKey == "" {
		return nil, errors.New("kibotos: KIBOTOS_API_KEY environment variable is not set")
	}
	if baseURL := strings.TrimSpace(os.Getenv("KIBOTOS_API_URL")); baseURL != "" {
		opts = append([]ClientOption{WithBaseURL(baseURL)}, opts...)
	}
	return NewClient(apiKey, opts...)
}

// BaseURL returns the address of the API, ending with /v1.
func (c *Client) BaseURL() string { return c.server + "v1" }

// NormalizeBaseURL returns the address of an API in the form the client uses:
// without a trailing slash and ending with /v1. An empty address is
// [DefaultBaseURL].
func NormalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = DefaultBaseURL
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("kibotos: invalid base URL %q: %w", raw, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("kibotos: base URL %q must use http or https scheme", raw)
	}
	if u.Host == "" {
		return "", fmt.Errorf("kibotos: base URL %q must include a host", raw)
	}
	u.RawQuery, u.Fragment = "", ""
	u.Path = strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(u.Path, "/v1") {
		u.Path += "/v1"
	}
	return u.String(), nil
}

// defaultTransport notices within half a minute that the other side of a quiet
// connection is gone. The output of a process can be silent for hours.
func defaultTransport() http.RoundTripper {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return http.DefaultTransport
	}
	transport := base.Clone()
	transport.HTTP2 = &http.HTTP2Config{SendPingTimeout: 15 * time.Second, PingTimeout: 15 * time.Second}
	return transport
}
