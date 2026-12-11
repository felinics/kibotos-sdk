package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"

	"github.com/felinics/kibotos-sdk/cli/internal/auth"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
)

const (
	// ExitOK indicates successful command execution.
	ExitOK = 0
	// ExitError indicates an API or runtime error.
	ExitError = 1
	// ExitUsage indicates a CLI usage, argument, or flag validation error.
	ExitUsage = 2
	// ExitUnauthenticated indicates missing, invalid, or expired authentication credentials.
	ExitUnauthenticated = 3
)

// CLIError wraps an error with an explicit CLI exit code and machine-readable code.
type CLIError struct {
	ExitCode int
	Code     string
	Message  string
	Hint     string
	Details  map[string]any
	Err      error
}

func (e *CLIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Code
}

func (e *CLIError) Unwrap() error {
	return e.Err
}

func usageError(format string, args ...any) *CLIError {
	return &CLIError{
		ExitCode: ExitUsage,
		Code:     "invalid_usage",
		Message:  fmt.Sprintf(format, args...),
	}
}

func usageErrorWithHint(hint, format string, args ...any) *CLIError {
	return &CLIError{
		ExitCode: ExitUsage,
		Code:     "invalid_usage",
		Message:  fmt.Sprintf(format, args...),
		Hint:     hint,
	}
}

func missingFlagError(flag, hint string) *CLIError {
	return &CLIError{
		ExitCode: ExitUsage,
		Code:     "invalid_usage",
		Message:  fmt.Sprintf("%s is required", flag),
		Hint:     hint,
		Details: map[string]any{
			"missing_flags": []string{flag},
		},
	}
}

func wrapUsageError(err error) *CLIError {
	if err == nil {
		return nil
	}
	var ce *CLIError
	if errors.As(err, &ce) {
		return ce
	}
	return &CLIError{
		ExitCode: ExitUsage,
		Code:     "invalid_usage",
		Message:  err.Error(),
		Err:      err,
	}
}

func unauthenticatedError(msg, hint string) *CLIError {
	return &CLIError{
		ExitCode: ExitUnauthenticated,
		Code:     "unauthenticated",
		Message:  msg,
		Hint:     hint,
	}
}

type jsonErrorEnvelope struct {
	Error jsonErrorDetail `json:"error"`
}

type jsonErrorDetail struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	ExitCode  int            `json:"exit_code"`
	Status    int            `json:"status,omitempty"`
	RequestID string         `json:"request_id,omitempty"`
	Retryable bool           `json:"retryable,omitempty"`
	Hint      string         `json:"hint,omitempty"`
	Details   map[string]any `json:"details,omitempty"`
}

// classifyError converts any error into an exit code and structured detail payload.
func classifyError(err error) (int, jsonErrorDetail) {
	if err == nil {
		return ExitOK, jsonErrorDetail{}
	}

	if errors.Is(err, prompt.ErrCancelled) {
		return ExitError, jsonErrorDetail{
			Code:     "cancelled",
			Message:  "operation cancelled",
			ExitCode: ExitError,
		}
	}

	var cliErr *CLIError
	if errors.As(err, &cliErr) {
		code := cliErr.Code
		if code == "" {
			code = "error"
		}
		return cliErr.ExitCode, jsonErrorDetail{
			Code:     code,
			Message:  cliErr.Error(),
			ExitCode: cliErr.ExitCode,
			Hint:     cliErr.Hint,
			Details:  cliErr.Details,
		}
	}

	var apiErr *kibotos.APIError
	if errors.As(err, &apiErr) {
		exitCode := ExitError
		hint := ""
		switch {
		case kibotos.IsUnauthenticated(apiErr):
			exitCode = ExitUnauthenticated
			hint = "Run `kibo login` or set KIBOTOS_API_KEY to authenticate."
		case kibotos.IsStorageFull(apiErr):
			hint = "Free disk space inside the workspace or resize its root disk or attached volume."
		case kibotos.IsCapabilityUnavailable(apiErr):
			hint = "This capability is not enabled in the target zone; check zone support or choose another zone."
		case kibotos.IsTemplateUnavailable(apiErr):
			hint = "The template or revision is unavailable in this zone; check available templates with `kibo template list`."
		case kibotos.IsPackUnavailable(apiErr):
			hint = "A selected Pack is unavailable in this zone; check available Packs with `kibo pack list`."
		}
		code := apiErr.Code
		if code == "" {
			code = "api_error"
		}
		return exitCode, jsonErrorDetail{
			Code:      code,
			Message:   apiErr.Message,
			ExitCode:  exitCode,
			Status:    apiErr.Status,
			RequestID: apiErr.RequestID,
			Retryable: apiErr.Retryable,
			Hint:      hint,
			Details:   apiErr.Details,
		}
	}

	var devErr *auth.DeviceAuthError
	if errors.As(err, &devErr) {
		code := devErr.Code
		if code == "" {
			code = "device_auth_error"
		}
		return ExitError, jsonErrorDetail{
			Code:     code,
			Message:  devErr.Error(),
			ExitCode: ExitError,
			Status:   devErr.Status,
		}
	}

	if isCobraUsageError(err) {
		return ExitUsage, jsonErrorDetail{
			Code:     "invalid_usage",
			Message:  err.Error(),
			ExitCode: ExitUsage,
		}
	}

	return ExitError, jsonErrorDetail{
		Code:     "error",
		Message:  err.Error(),
		ExitCode: ExitError,
	}
}

func isCobraUsageError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	patterns := []string{
		"unknown command ",
		"unknown flag:",
		"unknown shorthand flag:",
		"flag needs an argument:",
		"invalid argument ",
		"required flag(s) ",
		"accepts ",
		"requires at least ",
		"requires at most ",
		"accepts at most ",
		"accepts between ",
	}
	for _, p := range patterns {
		if strings.Contains(msg, p) {
			return true
		}
	}
	return false
}

func formatErrorDetails(details map[string]any) string {
	if len(details) == 0 {
		return ""
	}
	keys := make([]string, 0, len(details))
	for k := range details {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := details[k]
		if v == nil {
			continue
		}
		switch tv := v.(type) {
		case string:
			if strings.TrimSpace(tv) == "" {
				continue
			}
			parts = append(parts, fmt.Sprintf("%s=%s", k, tv))
		case []string:
			if len(tv) == 0 {
				continue
			}
			parts = append(parts, fmt.Sprintf("%s=%s", k, strings.Join(tv, ",")))
		default:
			raw, err := json.Marshal(tv)
			if err != nil {
				parts = append(parts, fmt.Sprintf("%s=%v", k, tv))
			} else {
				parts = append(parts, fmt.Sprintf("%s=%s", k, string(raw)))
			}
		}
	}
	return strings.Join(parts, "; ")
}
