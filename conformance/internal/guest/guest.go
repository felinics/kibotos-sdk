// Package guest is the inside of a fake workspace: a file system, processes,
// services and a desktop, all in memory. Nothing in it runs a program of the
// host or touches the host's files.
package guest

import (
	"context"
	"fmt"
	"sync"

	"connectrpc.com/connect/v2"

	"github.com/felinics/kibotos-sdk/conformance/internal/control"
	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
)

// Guest keeps its files and what was done to its desktop across executions of
// the workspace. Its processes, uploads and connections end with an execution.
type Guest struct {
	Files     *Files
	Desktop   *Desktop
	settings  func() control.Settings
	mu        sync.Mutex
	execution *Execution
}

// Execution is one run of a workspace.
type Execution struct {
	Processes *Processes
	Uploads   *Uploads
	ctx       context.Context
	end       context.CancelFunc
}

// Done is closed when the execution has ended.
func (e *Execution) Done() <-chan struct{} { return e.ctx.Done() }

// New returns a Guest that was not started yet.
func New(settings func() control.Settings) *Guest {
	return &Guest{Files: newFiles(settings), Desktop: &Desktop{}, settings: settings}
}

// Boot starts an execution.
func (g *Guest) Boot() {
	g.mu.Lock()
	defer g.mu.Unlock()
	ctx, end := context.WithCancel(context.Background())
	g.execution = &Execution{Processes: newProcesses(ctx, g.Files, g.settings), Uploads: &Uploads{files: g.Files, byID: map[string]*Upload{}}, ctx: ctx, end: end}
}

// Halt ends the current execution, if there is one.
func (g *Guest) Halt() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.execution != nil {
		g.execution.end()
		g.execution = nil
	}
}

// Execution returns the current execution, or nil.
func (g *Guest) Execution() *Execution {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.execution
}

// Failure is an error of the data plane in the terms of the contract.
type Failure struct {
	Code      connect.Code
	Reason    ctrlv1.FailureReason
	Stage     ctrlv1.FailureStage
	Retryable bool
	Message   string
	// AcceptedBytes and InputOffset are set by a SendInput that failed.
	AcceptedBytes, InputOffset *uint64
	// Limit marks a request beyond a limit of the platform. It is recorded like
	// a violation of the contract.
	Limit bool
}

func (f *Failure) Error() string { return f.Code.String() + ": " + f.Message }

// Fail returns a Failure whose reason follows from its code.
func Fail(code connect.Code, stage ctrlv1.FailureStage, message string) *Failure {
	return &Failure{Code: code, Reason: reasons[code], Stage: stage, Message: message, Retryable: code == connect.CodeUnavailable}
}

var reasons = map[connect.Code]ctrlv1.FailureReason{
	connect.CodeInvalidArgument:    ctrlv1.FailureReason_FAILURE_REASON_INVALID_REQUEST,
	connect.CodeNotFound:           ctrlv1.FailureReason_FAILURE_REASON_NOT_FOUND,
	connect.CodeAlreadyExists:      ctrlv1.FailureReason_FAILURE_REASON_CONFLICT,
	connect.CodeAborted:            ctrlv1.FailureReason_FAILURE_REASON_CONFLICT,
	connect.CodeFailedPrecondition: ctrlv1.FailureReason_FAILURE_REASON_CONFLICT,
	connect.CodeResourceExhausted:  ctrlv1.FailureReason_FAILURE_REASON_RESOURCE_EXHAUSTED,
	connect.CodeUnauthenticated:    ctrlv1.FailureReason_FAILURE_REASON_UNAUTHENTICATED,
	connect.CodePermissionDenied:   ctrlv1.FailureReason_FAILURE_REASON_PERMISSION_DENIED,
	connect.CodeUnavailable:        ctrlv1.FailureReason_FAILURE_REASON_UNAVAILABLE,
	connect.CodeDeadlineExceeded:   ctrlv1.FailureReason_FAILURE_REASON_TIMED_OUT,
	connect.CodeUnimplemented:      ctrlv1.FailureReason_FAILURE_REASON_UNSUPPORTED,
	connect.CodeCanceled:           ctrlv1.FailureReason_FAILURE_REASON_CANCELLED,
	connect.CodeInternal:           ctrlv1.FailureReason_FAILURE_REASON_INTERNAL,
}

const validating = ctrlv1.FailureStage_FAILURE_STAGE_VALIDATING

func invalid(message string) *Failure {
	return Fail(connect.CodeInvalidArgument, validating, message)
}

// beyond refuses a request because of a limit of the platform. The contracts do
// not mention these limits, README.md does.
func beyond(format string, values ...any) *Failure {
	failure := invalid(fmt.Sprintf(format, values...))
	failure.Limit = true
	return failure
}

// The accounts of a guest.
const (
	User = "user"
	root = "root"
)

// account is the identity an operation runs as.
type account struct {
	name  string
	uid   uint32
	home  string
	shell string
}

// identity resolves the user of a request: empty and User are the account of
// the Template.
func identity(name string) (account, error) {
	switch name {
	case "", User:
		return account{name: User, uid: 1000, home: "/home/" + User, shell: "/bin/sh"}, nil
	case root:
		return account{name: root, home: "/root", shell: "/bin/sh"}, nil
	}
	return account{}, invalid("user must be empty, " + User + " or root")
}
