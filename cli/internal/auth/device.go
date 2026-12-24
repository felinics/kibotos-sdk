package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	// ClientName is the client identifier sent to the Kibotos Console Device Authorization endpoint.
	ClientName = "kibo"

	defaultPollInterval = 5 * time.Second
	defaultExpiresIn    = 600 * time.Second
)

// DeviceStartResponse is returned by POST /api/auth/device/start.
type DeviceStartResponse struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURL         string `json:"verification_url"`
	VerificationURLComplete string `json:"verification_url_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

// OrganizationSummary describes an organization returned by Console API or device login.
type OrganizationSummary struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	Region      string `json:"region"`
	Role        string `json:"role"`
	Status      string `json:"status"`
}

// DeviceTokenResponse is returned by POST /api/auth/device/token on approval.
type DeviceTokenResponse struct {
	Status string `json:"status"`
	// AccessToken is a user session token (kbs_...).
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	SessionID   string `json:"session_id"`
	UserID      string `json:"user_id"`
	UserName    string `json:"user_name,omitempty"`
	UserEmail   string `json:"user_email"`
	// OrganizationID is the organization to use by default: the first active
	// one, or the first one when none is active. It is empty without any.
	OrganizationID   string                `json:"organization_id,omitempty"`
	OrganizationName string                `json:"organization_name,omitempty"`
	Organizations    []OrganizationSummary `json:"organizations,omitempty"`
	APIURL           string                `json:"api_url"`
}

// DeviceAuthError is an error returned by the Console API.
type DeviceAuthError struct {
	// Action is what failed, by default device authorization.
	Action    string
	Code      string
	Message   string
	Status    int
	RequestID string
}

func (e *DeviceAuthError) Error() string {
	action := e.Action
	if action == "" {
		action = "device authorization"
	}
	switch {
	case e.Message != "":
		return fmt.Sprintf("%s failed (%s): %s", action, e.Code, e.Message)
	case e.Code != "":
		return fmt.Sprintf("%s failed: %s", action, e.Code)
	}
	return fmt.Sprintf("%s failed with HTTP %d", action, e.Status)
}

// DeviceClient drives the Kibotos CLI Device Authorization Flow against the Console API.
type DeviceClient struct {
	ConsoleURL           string
	HTTPClient           *http.Client
	UserAgent            string
	PollIntervalOverride time.Duration
}

// NewDeviceClient constructs a DeviceClient normalized for consoleURL.
func NewDeviceClient(consoleURL string, hc *http.Client, userAgent string) (*DeviceClient, error) {
	normalized, err := NormalizeConsoleURL(consoleURL)
	if err != nil {
		return nil, err
	}
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	return &DeviceClient{
		ConsoleURL: normalized,
		HTTPClient: hc,
		UserAgent:  userAgent,
	}, nil
}

// NormalizeConsoleURL trims trailing slashes and any trailing "/api" suffix.
func NormalizeConsoleURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("console URL is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid console URL %q: %w", raw, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("console URL %q must use http or https scheme", raw)
	}
	if u.Host == "" {
		return "", fmt.Errorf("console URL %q must include a host", raw)
	}
	u.RawQuery = ""
	u.Fragment = ""
	u.Path = strings.TrimRight(u.Path, "/")
	u.Path = strings.TrimSuffix(u.Path, "/api")
	return u.String(), nil
}

// call sends a request to the Console API and returns the whole answer.
func (c *DeviceClient) call(ctx context.Context, method, path, token string, payload any) (*http.Response, []byte, error) {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.ConsoleURL+path, body)
	if err != nil {
		return nil, nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if token = strings.TrimSpace(token); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("read the answer: %w", err)
	}
	return resp, data, nil
}

// Start initiates a new CLI device authorization session.
func (c *DeviceClient) Start(ctx context.Context, deviceName string) (*DeviceStartResponse, error) {
	payload := map[string]string{"client_name": ClientName}
	if name := strings.TrimSpace(deviceName); name != "" {
		payload["device_name"] = name
	}
	resp, body, err := c.call(ctx, http.MethodPost, "/api/auth/device/start", "", payload)
	if err != nil {
		return nil, fmt.Errorf("request device start: %w", err)
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, parseDeviceError(resp.StatusCode, body)
	}
	var start DeviceStartResponse
	if err := json.Unmarshal(body, &start); err != nil {
		return nil, fmt.Errorf("decode device start response: %w", err)
	}
	if start.DeviceCode == "" || start.UserCode == "" {
		return nil, errors.New("invalid device start response: missing device_code or user_code")
	}
	if start.VerificationURLComplete == "" {
		start.VerificationURLComplete = start.VerificationURL
	}
	return &start, nil
}

// Poll polls POST /api/auth/device/token until the session is approved, denied, expired, or canceled.
func (c *DeviceClient) Poll(ctx context.Context, start *DeviceStartResponse) (*DeviceTokenResponse, error) {
	if start == nil || start.DeviceCode == "" {
		return nil, errors.New("device_code is required to poll")
	}

	interval := defaultPollInterval
	if start.Interval > 0 {
		interval = time.Duration(start.Interval) * time.Second
	}
	if c.PollIntervalOverride > 0 {
		interval = c.PollIntervalOverride
	}

	expiresIn := defaultExpiresIn
	if start.ExpiresIn > 0 {
		expiresIn = time.Duration(start.ExpiresIn) * time.Second
	}

	pollCtx, cancel := context.WithTimeout(ctx, expiresIn)
	defer cancel()

	expired := &DeviceAuthError{
		Code:    "expired_token",
		Message: "device login code expired before authorization completed",
		Status:  http.StatusGone,
	}
	for {
		if err := sleepWithContext(pollCtx, interval); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return nil, expired
			}
			return nil, err
		}
		resp, respBody, err := c.call(pollCtx, http.MethodPost, "/api/auth/device/token", "", map[string]string{"device_code": start.DeviceCode})
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				return nil, expired
			}
			return nil, fmt.Errorf("poll device token: %w", err)
		}

		switch resp.StatusCode {
		case http.StatusOK:
			var tok DeviceTokenResponse
			if err := json.Unmarshal(respBody, &tok); err != nil {
				return nil, fmt.Errorf("decode device token response: %w", err)
			}
			if tok.AccessToken == "" {
				return nil, errors.New("device authorization approved without a credential token")
			}
			return &tok, nil

		case http.StatusAccepted:
			// Still awaiting user approval in the browser.
			continue

		case http.StatusTooManyRequests:
			if c.PollIntervalOverride <= 0 {
				if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
					if secs, err := strconv.Atoi(ra); err == nil && secs > 0 {
						interval = time.Duration(secs) * time.Second
					}
				} else {
					interval += 2 * time.Second
				}
			}
			continue

		case http.StatusForbidden:
			devErr := parseDeviceError(resp.StatusCode, respBody)
			if devErr.Code == "http_error" {
				devErr.Code = "access_denied"
			}
			return nil, devErr

		case http.StatusGone:
			devErr := parseDeviceError(resp.StatusCode, respBody)
			if devErr.Code == "http_error" {
				devErr.Code = "expired_token"
			}
			return nil, devErr

		default:
			return nil, parseDeviceError(resp.StatusCode, respBody)
		}
	}
}

func parseDeviceError(status int, body []byte) *DeviceAuthError {
	var envelope struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	out := &DeviceAuthError{Code: "http_error", Status: status}
	if json.Unmarshal(body, &envelope) == nil && (envelope.Error.Code != "" || envelope.Error.Message != "") {
		if envelope.Error.Code != "" {
			out.Code = envelope.Error.Code
		}
		out.Message, out.RequestID = envelope.Error.Message, envelope.Error.RequestID
		return out
	}
	// Not an answer of the Console API, but for example of a proxy.
	if out.Message = strings.TrimSpace(string(body)); out.Message == "" {
		out.Message = fmt.Sprintf("server returned HTTP %d", status)
	}
	return out
}

// ListOrganizations fetches the organizations of the signed-in user.
func (c *DeviceClient) ListOrganizations(ctx context.Context, accessToken string) ([]OrganizationSummary, error) {
	resp, body, err := c.call(ctx, http.MethodGet, "/api/organizations", accessToken, nil)
	if err != nil {
		return nil, fmt.Errorf("list organizations: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		err := parseDeviceError(resp.StatusCode, body)
		err.Action = "listing organizations"
		return nil, err
	}
	var orgs []OrganizationSummary
	if err := json.Unmarshal(body, &orgs); err != nil {
		return nil, fmt.Errorf("decode organizations response: %w", err)
	}
	return orgs, nil
}

// LogoutSession ends a user session. One that has already ended is no error.
func (c *DeviceClient) LogoutSession(ctx context.Context, accessToken string) error {
	resp, body, err := c.call(ctx, http.MethodPost, "/api/auth/logout", accessToken, nil)
	if err != nil {
		return fmt.Errorf("logout session: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusOK, http.StatusUnauthorized:
		return nil
	}
	failed := parseDeviceError(resp.StatusCode, body)
	failed.Action = "sign-out"
	return failed
}

// OpenBrowser opens targetURL in the user's default browser on a best-effort basis.
func OpenBrowser(targetURL string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", targetURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", targetURL)
	default:
		cmd = exec.Command("xdg-open", targetURL)
	}
	return cmd.Start()
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
