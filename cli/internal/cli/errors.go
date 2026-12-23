package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"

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
	Code       string          `json:"code"`
	Message    string          `json:"message"`
	ExitCode   int             `json:"exit_code"`
	Status     int             `json:"status,omitempty"`
	RequestID  string          `json:"request_id,omitempty"`
	Retryable  bool            `json:"retryable,omitempty"`
	Hint       string          `json:"hint,omitempty"`
	Usage      string          `json:"usage,omitempty"`
	Resource   *jsonResource   `json:"resource,omitempty"`
	Transition *transitionInfo `json:"transition,omitempty"`
	Details    map[string]any  `json:"details,omitempty"`

	// humanMessage and humanDetails replace the Error and scalar Details lines
	// in terminal output; JSON keeps Message and Details as reported.
	humanMessage string
	humanDetails string
}

// jsonResource is the resource a failed wait or operation refers to.
type jsonResource struct {
	Kind    kibotos.ResourceKind `json:"kind"`
	ID      string               `json:"id"`
	Status  string               `json:"status,omitempty"`
	Zone    string               `json:"zone,omitempty"`
	Failure *kibotos.Failure     `json:"failure,omitempty"`
}

// waitTarget describes the resource and statuses a command is waiting for.
type waitTarget struct {
	Kind     kibotos.ResourceKind
	ID       string
	Statuses []string
}

// hintContext carries the invocation facts hints depend on.
type hintContext struct {
	Cmd        *cobra.Command
	AuthSource string
	Wait       *waitTarget
}

// transitionInfo records how far an implicit stop/apply/start sequence got.
type transitionInfo struct {
	Phase          string `json:"phase"` // stop|apply|start
	ChangesApplied bool   `json:"changes_applied"`
}

// errorWithHint attaches an explicit hint and context to an error.
type errorWithHint struct {
	Err        error
	Hint       string
	Resource   *kibotos.ResourceSnapshot
	Transition *transitionInfo
}

func (e *errorWithHint) Error() string {
	if e.Err == nil {
		return "error"
	}
	return e.Err.Error()
}

func (e *errorWithHint) Unwrap() error { return e.Err }

func toJSONResource(res *kibotos.ResourceSnapshot) *jsonResource {
	if res == nil {
		return nil
	}
	return &jsonResource{Kind: res.Kind, ID: res.ID, Status: res.Status, Zone: res.Zone, Failure: res.Failure}
}

// classifyError converts any error into an exit code and structured detail payload.
func classifyError(err error, hc hintContext) (int, jsonErrorDetail) {
	code, d := classifyErrorInner(err, hc)
	if d.Code == "invalid_usage" && d.Usage == "" && hc.Cmd != nil && hc.Cmd.HasParent() {
		d.Usage = hc.Cmd.UseLine()
		if hc.Cmd.Annotations[groupAnnotation] != "" {
			d.Usage = hc.Cmd.CommandPath() + " [command]"
		}
	}
	return code, d
}

func cancelledDetail(hc hintContext) jsonErrorDetail {
	d := jsonErrorDetail{Code: "cancelled", Message: "operation cancelled", ExitCode: ExitError}
	if hc.Wait != nil && hc.Wait.ID != "" {
		d.Hint = fmt.Sprintf("The %s change continues in Kibotos. Check it with `kibo %s get %s`.", hc.Wait.Kind, hc.Wait.Kind, hc.Wait.ID)
	}
	return d
}

func classifyErrorInner(err error, hc hintContext) (int, jsonErrorDetail) {
	if err == nil {
		return ExitOK, jsonErrorDetail{}
	}

	if errors.Is(err, prompt.ErrCancelled) {
		return ExitError, cancelledDetail(hc)
	}

	var hinted *errorWithHint
	if errors.As(err, &hinted) {
		code, d := ExitError, jsonErrorDetail{Code: "error", Message: "error", ExitCode: ExitError}
		if hinted.Err != nil {
			code, d = classifyError(hinted.Err, hc)
		}
		if hinted.Hint != "" {
			d.Hint = hinted.Hint
		}
		if hinted.Resource != nil {
			d.Resource = toJSONResource(hinted.Resource)
		}
		if hinted.Transition != nil {
			d.Transition = hinted.Transition
		}
		return code, d
	}

	var wte *kibotos.WaitTimeoutError
	if errors.As(err, &wte) {
		res := wte.Resource
		if res == nil {
			res = &kibotos.ResourceSnapshot{Kind: wte.Kind, ID: wte.ID, Status: wte.LastStatus}
		}
		d := jsonErrorDetail{
			Code:      "wait_timeout",
			Message:   waitTimeoutMessage(wte),
			ExitCode:  ExitError,
			Status:    http.StatusRequestTimeout,
			RequestID: wte.RequestID,
			Retryable: true,
			Hint:      waitTimeoutHint(wte, hc),
			Resource:  toJSONResource(res),
		}
		var last *kibotos.APIError
		if errors.As(wte.Err, &last) {
			d.Details = last.Details
		}
		return ExitError, d
	}

	if errors.Is(err, context.Canceled) {
		return ExitError, cancelledDetail(hc)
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
		if kibotos.IsUnauthenticated(apiErr) {
			exitCode = ExitUnauthenticated
		}
		code := apiErr.Code
		if code == "" {
			code = "api_error"
		}
		d := jsonErrorDetail{
			Code:      code,
			Message:   apiErr.Message,
			ExitCode:  exitCode,
			Status:    apiErr.Status,
			RequestID: apiErr.RequestID,
			Retryable: apiErr.Retryable,
			Details:   apiErr.Details,
		}
		res, hasRes := kibotos.ResourceFromError(apiErr)
		if hasRes {
			d.Resource = toJSONResource(res)
			if code == "unexpected_status" {
				d.humanMessage, d.humanDetails = summarizeResource(res)
			}
		}
		d.Hint = hintFor(code, d, res, hc)
		// Status-based predicates cover responses whose code is empty or unknown.
		if pc := predicateCode(apiErr); pc != "" && pc != code && (apiErr.Code == "" || d.Hint == "" || d.Hint == retryableHint) {
			d.Hint = hintFor(pc, d, res, hc)
		}
		return exitCode, d
	}

	var buildErr *kibotos.BuildError
	if errors.As(err, &buildErr) && buildErr.Build != nil {
		return ExitError, buildErrorDetail(buildErr.Build)
	}

	var devErr *auth.DeviceAuthError
	if errors.As(err, &devErr) {
		code := devErr.Code
		if code == "" {
			code = "device_auth_error"
		}
		d := jsonErrorDetail{
			Code:      code,
			Message:   devErr.Error(),
			ExitCode:  ExitError,
			Status:    devErr.Status,
			RequestID: devErr.RequestID,
		}
		d.Hint = hintFor(code, d, nil, hc)
		return ExitError, d
	}

	if isCobraUsageError(err) {
		return ExitUsage, jsonErrorDetail{
			Code:     "invalid_usage",
			Message:  err.Error(),
			ExitCode: ExitUsage,
		}
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return ExitError, jsonErrorDetail{
			Code:      "request_timeout",
			Message:   "The request to Kibotos timed out.",
			ExitCode:  ExitError,
			Retryable: true,
			Hint:      "Check your network connection and retry.",
		}
	}

	return ExitError, jsonErrorDetail{
		Code:     "error",
		Message:  err.Error(),
		ExitCode: ExitError,
	}
}

// predicateCode maps an API error to the hint code implied by the SDK's
// status-aware predicates, or "" when none matches.
func predicateCode(e *kibotos.APIError) string {
	switch {
	case kibotos.IsUnauthenticated(e):
		return "unauthenticated"
	case kibotos.IsRateLimited(e):
		return "rate_limited"
	case kibotos.IsStorageFull(e):
		return "storage_full"
	case kibotos.IsCapabilityUnavailable(e):
		return "capability_unavailable"
	}
	return ""
}

// formatWaitDuration renders d like time.Duration.String with zero units trimmed.
func formatWaitDuration(d time.Duration) string {
	s := d.Truncate(time.Second).String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

func waitTimeoutMessage(e *kibotos.WaitTimeoutError) string {
	msg := fmt.Sprintf("Timed out after %s waiting for %s %s to reach %s",
		formatWaitDuration(e.Timeout), e.Kind, e.ID, strings.Join(e.Statuses, " or "))
	if e.LastStatus != "" {
		msg += fmt.Sprintf(" (last status: %s)", e.LastStatus)
	}
	return msg + "."
}

func waitTimeoutHint(e *kibotos.WaitTimeoutError, hc hintContext) string {
	for _, st := range e.Statuses {
		if st == "deleted" || strings.HasPrefix(st, "network") {
			return fmt.Sprintf("Kibotos is still working on it. Check progress with `kibo %s get %s`.", e.Kind, e.ID)
		}
	}
	if h := settledStatusHint(e, hc); h != "" {
		return h
	}
	next := 2 * e.Timeout
	if next < 10*time.Minute {
		next = 10 * time.Minute
	}
	return fmt.Sprintf("Kibotos is still working on it. Keep waiting with `kibo %s wait %s --status %s --wait-timeout %s`, or re-run with a longer `--wait-timeout`.",
		e.Kind, e.ID, strings.Join(e.Statuses, ","), formatWaitDuration(next))
}

// settledStatuses are the statuses a resource stays in until someone acts.
// The wait endpoint fails fast only on failed/deleted (workspace) and
// failed/lost (volume), so a wait for another status runs to its timeout.
var settledStatuses = map[kibotos.ResourceKind][]string{
	kibotos.ResourceKindWorkspace: {string(kibotos.WorkspaceStatusAvailable), string(kibotos.WorkspaceStatusStopped)},
	kibotos.ResourceKindVolume:    {string(kibotos.VolumeStatusAvailable), string(kibotos.VolumeStatusAttached)},
}

// settledStatusHint tells the caller to act, not wait again, when the last
// status is settled and not one of the targets. It returns "" otherwise.
func settledStatusHint(e *kibotos.WaitTimeoutError, hc hintContext) string {
	last := e.LastStatus
	if last == "" || slices.Contains(e.Statuses, last) || !slices.Contains(settledStatuses[e.Kind], last) {
		return ""
	}
	noun := "Workspace"
	if e.Kind == kibotos.ResourceKindVolume {
		noun = "Volume"
	}
	other := ""
	if hc.Cmd != nil && hc.Cmd.Flag("status") != nil {
		other = ", or wait for another status with `--status`"
	}
	wants := func(st string) bool { return slices.Contains(e.Statuses, st) }
	var action string
	switch {
	case e.Kind == kibotos.ResourceKindWorkspace && last == "stopped" && wants("available"):
		action = fmt.Sprintf("Start it with `kibo ws start %s`", e.ID)
	case e.Kind == kibotos.ResourceKindWorkspace && last == "available" && wants("stopped"):
		action = fmt.Sprintf("Stop it with `kibo ws stop %s`", e.ID)
	case e.Kind == kibotos.ResourceKindVolume && last == "attached" && wants("available"):
		workspace := "<workspace>"
		if r := e.Resource; r != nil && r.Volume != nil && r.Volume.WorkspaceID != nil && *r.Volume.WorkspaceID != "" {
			workspace = *r.Volume.WorkspaceID
		}
		action = fmt.Sprintf("Detach it with `kibo ws volume detach %s %s`", workspace, e.ID)
		if other != "" {
			other = ", or wait with `--status attached` instead"
		}
	case e.Kind == kibotos.ResourceKindVolume && last == "available" && wants("attached"):
		action = fmt.Sprintf("Attach it with `kibo ws volume attach <workspace> %s`", e.ID)
	default:
		action = fmt.Sprintf("Check it with `kibo %s get %s`", e.Kind, e.ID)
	}
	return fmt.Sprintf("%s %s is %s and will not reach %s on its own. %s%s.",
		noun, e.ID, last, strings.Join(e.Statuses, " or "), action, other)
}

// summarizeResource renders a one-line message and a scalar details line for a resource snapshot.
func summarizeResource(res *kibotos.ResourceSnapshot) (message, details string) {
	if res == nil {
		return "", ""
	}
	noun := "Workspace"
	if res.Kind == kibotos.ResourceKindVolume {
		noun = "Volume"
	}
	switch {
	case res.Failure != nil && res.Failure.Message != "" && res.Status == "failed":
		message = fmt.Sprintf("%s %s failed: %s", noun, res.ID, res.Failure.Message)
	case res.Failure != nil && res.Failure.Message != "":
		message = fmt.Sprintf("%s %s entered %s: %s", noun, res.ID, res.Status, res.Failure.Message)
	default:
		message = fmt.Sprintf("%s %s entered %s and can no longer reach the requested status.", noun, res.ID, res.Status)
	}

	parts := []string{}
	if res.Status != "" {
		parts = append(parts, "status="+res.Status)
	}
	if res.Failure != nil && res.Failure.Code != "" {
		f := "failure=" + res.Failure.Code
		if res.Failure.Retryable {
			f += " (retryable)"
		}
		parts = append(parts, f)
	}
	if res.Zone != "" {
		parts = append(parts, "zone="+res.Zone)
	}
	switch {
	case res.Kind == kibotos.ResourceKindWorkspace && res.Workspace != nil:
		ws := res.Workspace
		if ws.Template.ID != "" {
			parts = append(parts, "template="+ws.Template.ID)
		}
		if ws.Resources.Vcpus > 0 || ws.Resources.MemoryMib > 0 {
			r := fmt.Sprintf("%d vCPU / %d MiB", ws.Resources.Vcpus, ws.Resources.MemoryMib)
			if ws.Resources.DiskMib > 0 {
				r += fmt.Sprintf(" / %d MiB disk", ws.Resources.DiskMib)
			}
			parts = append(parts, r)
		}
	case res.Kind == kibotos.ResourceKindVolume && res.Volume != nil:
		vol := res.Volume
		if vol.SizeGib > 0 {
			parts = append(parts, fmt.Sprintf("size=%d GiB", vol.SizeGib))
		}
		if vol.WorkspaceID != nil && *vol.WorkspaceID != "" {
			parts = append(parts, "workspace="+*vol.WorkspaceID)
		}
	}
	return message, strings.Join(parts, "; ")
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

// formatErrorDetails renders only scalar details (strings, booleans, numbers and
// short string lists) as key=value pairs. The stage at which a call to a
// workspace failed is only of use in JSON.
func formatErrorDetails(details map[string]any) string {
	if len(details) == 0 {
		return ""
	}
	keys := make([]string, 0, len(details))
	for k := range details {
		switch k {
		case "missing_flags", "candidates", "workspace", "volume", "suggestions", "available_commands", "stage":
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		switch tv := details[k].(type) {
		case string:
			if strings.TrimSpace(tv) != "" {
				parts = append(parts, fmt.Sprintf("%s=%s", k, tv))
			}
		case bool:
			parts = append(parts, fmt.Sprintf("%s=%t", k, tv))
		case float64, float32, int, int32, int64, uint, uint32, uint64, json.Number:
			raw, err := json.Marshal(tv)
			if err != nil {
				raw = []byte(fmt.Sprint(tv))
			}
			parts = append(parts, fmt.Sprintf("%s=%s", k, raw))
		case []string:
			if len(tv) > 0 && len(tv) <= maxDetailListItems {
				parts = append(parts, fmt.Sprintf("%s=%s", k, strings.Join(tv, ",")))
			}
		case []any:
			if items, ok := stringItems(tv); ok && len(items) > 0 && len(items) <= maxDetailListItems {
				parts = append(parts, fmt.Sprintf("%s=%s", k, strings.Join(items, ",")))
			}
		}
	}
	return strings.Join(parts, "; ")
}

const maxDetailListItems = 5

func stringItems(in []any) ([]string, bool) {
	out := make([]string, 0, len(in))
	for _, v := range in {
		s, ok := v.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}
