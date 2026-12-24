// Package record remembers what a test run did: which operations it reached,
// which requests or answers broke a contract, and every request in order.
package record

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Operation is the coverage of one operation of a contract.
type Operation struct {
	Contract string `json:"contract"`
	Name     string `json:"name"`
	// Hits counts the calls the operation itself answered with success.
	Hits int `json:"hits"`
	// Failures counts the calls that ended in an error, injected ones included.
	Failures int `json:"failures"`
	// Parameters counts for each query parameter and each property of the body
	// the requests that sent it and followed the contract. They need not have
	// had success.
	Parameters map[string]int `json:"parameters,omitempty"`
}

// Violation is one thing that does not follow a contract.
type Violation struct {
	Contract  string `json:"contract"`
	Operation string `json:"operation"`
	// Side is "client" for a mistake of the SDK under test and "server" for a
	// bug of this server.
	Side      string `json:"side"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

// Request is one HTTP request, without the credential it carried.
type Request struct {
	Time          time.Time         `json:"time"`
	Contract      string            `json:"contract"`
	Operation     string            `json:"operation"`
	Method        string            `json:"method"`
	URL           string            `json:"url"`
	Status        int               `json:"status"`
	RequestID     string            `json:"request_id"`
	WorkspaceID   string            `json:"workspace_id,omitempty"`
	Authorization string            `json:"authorization"` // api_key, session, other or none
	Headers       map[string]string `json:"headers"`
}

// Report is the answer to GET /report.
type Report struct {
	Operations []Operation `json:"operations"`
	Violations []Violation `json:"violations"`
}

// Recorder is safe for concurrent use.
type Recorder struct {
	mu         sync.Mutex
	operations map[string]*Operation
	order      []string
	violations []Violation
	requests   []*Request
}

// New returns an empty Recorder.
func New() *Recorder { return &Recorder{operations: map[string]*Operation{}} }

// Declare adds an operation to the report, with no hits yet.
func (r *Recorder) Declare(contract string, names ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, name := range names {
		r.operations[name] = &Operation{Contract: contract, Name: name}
		r.order = append(r.order, name)
	}
}

// DeclareParameters adds what a client can send to a declared operation.
func (r *Recorder) DeclareParameters(operation string, names []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	parameters := map[string]int{}
	for _, name := range names {
		parameters[name] = 0
	}
	r.operations[operation].Parameters = parameters
}

// Knows reports whether an operation of that name was declared.
func (r *Recorder) Knows(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.operations[name] != nil
}

// Sent counts the parameters of a request that follows the contract. Names that
// were not declared do not count.
func (r *Recorder) Sent(name string, parameters []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	declared := r.operations[name].Parameters
	for _, parameter := range parameters {
		if _, ok := declared[parameter]; ok {
			declared[parameter]++
		}
	}
}

// Hit counts a call the operation answered with success.
func (r *Recorder) Hit(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if operation := r.operations[name]; operation != nil {
		operation.Hits++
	}
}

// Fail counts a call that ended in an error.
func (r *Recorder) Fail(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if operation := r.operations[name]; operation != nil {
		operation.Failures++
	}
}

// Violate records a violation.
func (r *Recorder) Violate(violation Violation) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.violations = append(r.violations, violation)
}

// Request records a request. The caller may fill in Status, Operation and
// WorkspaceID later, through Update.
func (r *Recorder) Request(request *Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests = append(r.requests, request)
}

// Update changes a recorded request.
func (r *Recorder) Update(change func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	change()
}

// Report returns the coverage and the violations.
func (r *Recorder) Report() Report {
	r.mu.Lock()
	defer r.mu.Unlock()
	report := Report{Operations: []Operation{}, Violations: slices.Clone(r.violations)}
	if report.Violations == nil {
		report.Violations = []Violation{}
	}
	for _, name := range r.order {
		operation := *r.operations[name]
		operation.Parameters = maps.Clone(operation.Parameters)
		report.Operations = append(report.Operations, operation)
	}
	return report
}

// Requests returns the recorded requests, oldest first.
func (r *Recorder) Requests() []Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	requests := make([]Request, len(r.requests))
	for i, request := range r.requests {
		requests[i] = *request
	}
	return requests
}

// ForgetRequests empties the list of requests and keeps the report.
func (r *Recorder) ForgetRequests() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests = nil
}

// ForgetReport sets every count to zero and removes the violations.
func (r *Recorder) ForgetReport() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.violations = nil
	for _, operation := range r.operations {
		operation.Hits, operation.Failures = 0, 0
		for name := range operation.Parameters {
			operation.Parameters[name] = 0
		}
	}
}

// Headers copies the headers of a request without the ones that carry
// credentials.
func Headers(header http.Header) map[string]string {
	headers := map[string]string{}
	for name, values := range header {
		switch name {
		case "Authorization", "Sec-Websocket-Protocol", "Cookie":
			continue
		}
		headers[strings.ToLower(name)] = strings.Join(values, ", ")
	}
	return headers
}
