// Package platform is the v1 API with its state in memory. Each resource has a
// file of its own that adds its operations to the table in newOperations.
package platform

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/felinics/kibotos-sdk/conformance/internal/contract"
	"github.com/felinics/kibotos-sdk/conformance/internal/control"
	"github.com/felinics/kibotos-sdk/conformance/internal/dataplane"
	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
	"github.com/felinics/kibotos-sdk/conformance/internal/record"
)

const maxBody = 8 << 20

// Server is the v1 API.
type Server struct {
	document *contract.Document
	control  *control.Control
	record   *record.Recorder
	sessions *dataplane.Server
	apiKey   string

	mu sync.Mutex
	// changed is closed and replaced whenever a status may have changed.
	changed chan struct{}
	state
}

// state is everything a reset throws away.
type state struct {
	sequence    int64
	workspaces  []*workspace
	volumes     []*volume
	templates   []*template
	packs       []*pack
	egresses    []*egress
	resolvers   []*resolver
	exposures   []*exposure
	builds      []*build
	failures    []v1.BuildFailure // of the next builds
	idempotency map[string]*replay
}

// call is one request to an operation.
type call struct {
	*http.Request
	operation *contract.Operation
	body      []byte
	requestID string
}

// reply is the answer of an operation: a status of the contract and a body, or
// no body when it is nil.
type reply struct {
	status int
	body   any
}

// handler serves an operation. It runs with Server.mu locked and may only
// release it through Server.await.
type handler func(*call) (reply, error)

// New returns the v1 API described by document. It fails when document has
// operations this package does not implement.
func New(document *contract.Document, apiKey string, ctl *control.Control, rec *record.Recorder, sessions *dataplane.Server) (*Server, http.Handler, error) {
	s := &Server{document: document, control: ctl, record: rec, sessions: sessions, apiKey: apiKey, changed: make(chan struct{})}
	s.seed()
	handlers := s.newOperations()
	mux := http.NewServeMux()
	var missing []string
	for _, operation := range document.Operations {
		rec.Declare(contract.V1, operation.ID)
		rec.DeclareParameters(operation.ID, operation.Parameters)
		handle := handlers[operation.ID]
		if handle == nil {
			missing = append(missing, operation.ID)
			continue
		}
		delete(handlers, operation.ID)
		mux.HandleFunc(operation.Method+" "+operation.Path, func(w http.ResponseWriter, r *http.Request) { s.serve(w, r, operation, handle) })
	}
	if len(missing) > 0 {
		return nil, nil, fmt.Errorf("contracts/v1.yaml has operations the conformance server does not implement: %s; add them to conformance/internal/platform", strings.Join(missing, ", "))
	}
	if len(handlers) > 0 {
		return nil, nil, fmt.Errorf("the conformance server implements operations contracts/v1.yaml does not have: %s; remove them from conformance/internal/platform", strings.Join(slices.Sorted(maps.Keys(handlers)), ", "))
	}
	mux.HandleFunc("/", s.unknown)
	return s, mux, nil
}

func (s *Server) newOperations() map[string]handler {
	all := map[string]handler{}
	for _, operations := range []map[string]handler{
		s.workspaceOperations(), s.workspaceConfigOperations(), s.sessionOperations(), s.metricsOperations(),
		s.volumeOperations(), s.templateOperations(), s.packOperations(), s.exposureOperations(), s.buildOperations(),
		s.egressOperations(), s.resolverOperations(), s.registryOperations(), s.zoneOperations(), s.openAPIOperations(),
	} {
		maps.Copy(all, operations)
	}
	return all
}

// Reset throws away everything that was created.
func (s *Server) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.workspaces {
		w.end()
	}
	for _, b := range s.builds {
		b.EndedAt = pointer(time.Now().UTC())
		b.stop()
	}
	s.seed()
	s.notify()
}

func (s *Server) seed() {
	s.state = state{idempotency: map[string]*replay{}}
	s.templates = s.platformTemplates()
	s.packs = s.platformPacks()
}

func (s *Server) next() int64 {
	s.sequence++
	return s.sequence
}

func (s *Server) notify() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request, operation *contract.Operation, handle handler) {
	c := &call{Request: r, operation: operation, requestID: newID("req")}
	workspaceID := ""
	if strings.HasPrefix(operation.Path, "/v1/workspaces/{id}") {
		workspaceID = r.PathValue("id")
	}
	entry := s.begin(w, c, workspaceID)
	fault := s.control.Take(operation.ID, workspaceID)
	w, c.Request = fault.Wrap(w, r)
	fault.Delay(r)
	body, err := io.ReadAll(http.MaxBytesReader(w, c.Request.Body, maxBody))
	if errors.Is(err, control.ErrBroken) {
		s.finish(entry, c, 0)
		control.Drop()
	}
	c.body = body
	status, header, answer := 0, http.Header{}, []byte(nil)
	switch {
	case fault.Before():
	case err != nil:
		status, answer = s.failure(c, invalid("", "The request body could not be read: "+err.Error()))
	default:
		status, header, answer = s.run(c, handle)
	}
	if fault.Fails() || fault != nil && fault.Disconnect {
		s.finish(entry, c, fault.Status)
		if fault.Disconnect {
			control.Drop()
		}
		s.injected(w, c, fault)
		return
	}
	s.finish(entry, c, status)
	if status < 400 {
		answer = s.adjust(answer, fault)
	}
	maps.Copy(w.Header(), header)
	if len(answer) > 0 && w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	_, _ = w.Write(answer)
}

// run checks the request, calls the operation and checks the answer.
func (s *Server) run(c *call, handle handler) (int, http.Header, []byte) {
	header := http.Header{}
	public := slices.Contains(c.operation.Tags, "OpenAPI")
	if !public {
		if err := s.authenticate(c); err != nil {
			status, body := s.failure(c, err)
			return status, header, body
		}
	}
	if err := s.document.CheckRequest(c.Request, c.operation, c.body); err != nil {
		s.record.Violate(record.Violation{Contract: contract.V1, Operation: c.operation.ID, Side: "client", Message: err.Error(), RequestID: c.requestID})
		status, body := s.failure(c, invalid("", "The request does not follow the contract: "+err.Error()))
		return status, header, body
	}
	s.record.Sent(c.operation.ID, contract.Sent(c.URL.Query(), c.body))
	status, body := s.call(c, handle)
	if c.operation.ID == "createWorkspaceSession" || c.operation.ID == "createBuildUpload" {
		header.Set("Cache-Control", "no-store")
	}
	checked := http.Header{"Content-Type": {"application/json"}}
	if public && strings.HasSuffix(c.operation.Path, ".yaml") {
		header.Set("Content-Type", "application/yaml")
		return status, header, body
	}
	maps.Copy(checked, header)
	// The client hung up, for example at a deadline of its own during a wait:
	// nobody reads this answer.
	if c.Context().Err() != nil {
		return status, header, body
	}
	if err := s.document.CheckResponse(c.Request, c.operation, status, checked, body); err != nil {
		log.Printf("BUG: %s answered against the contract: %v", c.operation.ID, err)
		s.record.Violate(record.Violation{Contract: contract.V1, Operation: c.operation.ID, Side: "server", Message: err.Error(), RequestID: c.requestID})
	}
	return status, header, body
}

// call runs the operation, or replays what it answered to the same
// Idempotency-Key before.
func (s *Server) call(c *call, handle handler) (int, []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := c.idempotencyKey()
	if err != nil {
		return s.failure(c, err)
	}
	if key != "" {
		if earlier := s.idempotency[key]; earlier != nil {
			if !earlier.matches(c) {
				return s.failure(c, fail(http.StatusConflict, "idempotency_key_reused", "The Idempotency-Key was already used with another request."))
			}
			if earlier.build != nil {
				earlier.answer, _ = json.Marshal(earlier.build)
			}
			return earlier.status, earlier.answer
		}
	}
	result, err := handle(c)
	if err != nil {
		return s.failure(c, err)
	}
	var answer []byte
	switch body := result.body.(type) {
	case nil:
	case []byte:
		answer = body
	default:
		if answer, err = json.Marshal(body); err != nil {
			return s.failure(c, err)
		}
	}
	if key != "" {
		again := newReplay(c, result.status, answer)
		again.build, _ = result.body.(*v1.Build)
		s.idempotency[key] = again
	}
	return result.status, answer
}

func (s *Server) authenticate(c *call) error {
	values := c.Header.Values("Authorization")
	if len(values) == 1 {
		token, ok := strings.CutPrefix(values[0], "Bearer ")
		if ok && token == s.apiKey {
			return nil
		}
		if s.sessions.Issued(token) {
			s.record.Violate(record.Violation{Contract: contract.V1, Operation: c.operation.ID, Side: "client", Message: "the credential of a session was sent to the v1 API", RequestID: c.requestID})
		}
	}
	return fail(http.StatusUnauthorized, "unauthenticated", "A valid Kibotos API key is required.")
}

// begin records the request and returns the record.
func (s *Server) begin(w http.ResponseWriter, c *call, workspaceID string) *record.Request {
	w.Header().Set("Request-Id", c.requestID)
	authorization := "none"
	if value := c.Header.Get("Authorization"); value == "Bearer "+s.apiKey {
		authorization = "api_key"
	} else if token, _ := strings.CutPrefix(value, "Bearer "); s.sessions.Issued(token) {
		authorization = "session"
	} else if value != "" {
		authorization = "other"
	}
	entry := &record.Request{
		Time: time.Now(), Contract: contract.V1, Operation: c.operation.ID, Method: c.Method, URL: c.URL.String(),
		RequestID: c.requestID, WorkspaceID: workspaceID, Authorization: authorization, Headers: record.Headers(c.Header),
	}
	s.record.Request(entry)
	return entry
}

func (s *Server) finish(entry *record.Request, c *call, status int) {
	s.record.Update(func() { entry.Status = status })
	if status >= 200 && status < 400 {
		s.record.Hit(c.operation.ID)
	} else {
		s.record.Fail(c.operation.ID)
	}
}

// adjust applies a merge patch and the look of a newer server to an answer.
func (s *Server) adjust(answer []byte, fault *control.Fault) []byte {
	future := s.control.Settings().Future
	merge := fault != nil && len(fault.Merge) > 0
	if len(answer) == 0 || !future && !merge {
		return answer
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(answer))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return answer
	}
	if future {
		value = control.Future(value)
	}
	if merge {
		var patch any
		if json.Unmarshal(fault.Merge, &patch) == nil {
			value = control.Merge(value, patch)
		}
	}
	changed, err := json.Marshal(value)
	if err != nil {
		return answer
	}
	return changed
}

func (s *Server) unknown(w http.ResponseWriter, r *http.Request) {
	c := &call{Request: r, operation: &contract.Operation{}, requestID: newID("req")}
	message := fmt.Sprintf("%s %s is not an operation of contracts/v1.yaml", r.Method, r.URL.Path)
	s.record.Violate(record.Violation{Contract: contract.V1, Side: "client", Message: message, RequestID: c.requestID})
	w.Header().Set("Request-Id", c.requestID)
	w.Header().Set("Content-Type", "application/json")
	status, body := s.failure(c, fail(http.StatusNotFound, "not_found", message))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
