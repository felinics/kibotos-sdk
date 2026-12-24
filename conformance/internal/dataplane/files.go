package dataplane

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"connectrpc.com/connect/v2"

	"github.com/felinics/kibotos-sdk/conformance/internal/contract"
	"github.com/felinics/kibotos-sdk/conformance/internal/control"
	"github.com/felinics/kibotos-sdk/conformance/internal/guest"
)

// fileHandler serves one operation of the file API. An error it returns
// becomes the answer.
type fileHandler func(*exchange) error

const uploadPrefix = "/v1/uploads/"

func (s *Server) fileOperations() map[string]fileHandler {
	return map[string]fileHandler{
		"readFile": s.readFile, "writeFile": s.writeFile, "createUpload": s.createUpload,
		"appendUpload": s.appendUpload, "getUploadOffset": s.getUploadOffset, "cancelUpload": s.cancelUpload,
	}
}

// routeFile finds the operation of the file API a request names. A path the
// contract has with another method answers 405 before the credential is
// checked.
func (s *Server) routeFile(e *exchange) func(*exchange) {
	path := e.URL.Path
	if id, ok := strings.CutPrefix(path, uploadPrefix); ok && id != "" && !strings.Contains(id, "/") {
		e.SetPathValue("upload_id", id)
		path = uploadPrefix + "{upload_id}"
	}
	known := false
	for _, operation := range s.contracts.Files.Operations {
		if operation.Path != path {
			continue
		}
		if known = true; operation.Method == e.Method {
			e.operation = operation.ID
			return func(e *exchange) { s.serveFile(e, operation) }
		}
	}
	if !known {
		return nil
	}
	return func(e *exchange) {
		if path != "/v1/files" {
			e.w.Header().Set("Allow", "PATCH, HEAD, DELETE")
		}
		e.violate(e.Method + " " + path + " is not part of the contract")
		e.fail(guest.Fail(connect.CodeUnimplemented, validating, "method not allowed"))
	}
}

func (s *Server) serveFile(e *exchange, operation *contract.Operation) {
	if e.fault.Before() {
		e.failInjected()
		return
	}
	answer := &capture{ResponseWriter: e.w}
	if e.fault.Fails() || e.fault != nil && e.fault.Disconnect {
		answer.ResponseWriter = &swallow{header: http.Header{}}
	}
	inner := *e
	inner.w = answer
	err := s.runFile(&inner, operation)
	switch {
	case errors.Is(err, control.ErrBroken), errors.Is(err, errInterrupted):
		s.record.Fail(e.operation)
		control.Drop()
	case inner.aborted:
		s.record.Fail(e.operation)
		control.Abort(e.w)
	case errors.Is(err, errTooLarge):
		s.record.Fail(e.operation)
		e.tooLarge()
		return
	case err != nil:
		status := 0
		var special *withStatus
		if errors.As(err, &special) {
			status = special.status
		}
		inner.failWith(err, status)
	}
	e.status = answer.status
	if answer.status < 400 {
		s.record.Hit(e.operation)
	} else {
		s.record.Fail(e.operation)
	}
	header := answer.Header()
	if err := s.contracts.Files.CheckResponse(e.Request, operation, answer.status, header, answer.json()); err != nil && !s.control.Settings().Future {
		e.blame("server", err.Error())
	}
	if e.fault.Fails() || e.fault != nil && e.fault.Disconnect { // the fault comes after the effect
		if e.fault.Disconnect {
			control.Drop()
		}
		if !e.rawFault() {
			e.failInjected()
		}
	}
}

func (s *Server) runFile(e *exchange, operation *contract.Operation) error {
	scope := FilesWrite
	if operation.ID == "readFile" {
		scope = FilesRead
	}
	if err := s.authorize(e, scope); err != nil {
		return err
	}
	if err := s.contracts.Files.CheckRequest(e.Request, operation, nil); err != nil {
		e.violate(err.Error())
		if operation.Path != "/v1/files" || operation.ID == "createUpload" {
			e.w.Header().Set("Upload-Complete", "?0")
		}
		return guest.Fail(connect.CodeInvalidArgument, validating, err.Error())
	}
	s.record.Sent(e.operation, contract.Sent(e.URL.Query(), nil))
	return s.files[operation.ID](e)
}

// withStatus is a failure whose status does not follow from its code.
type withStatus struct {
	*guest.Failure
	status int
}

func (w *withStatus) Unwrap() error { return w.Failure }

func badRequest(message string) *guest.Failure {
	return guest.Fail(connect.CodeInvalidArgument, validating, message)
}

func (s *Server) readFile(e *exchange) error {
	query := e.URL.Query()
	file, err := e.session.Guest.Files.Open(query.Get("path"), query.Get("user"))
	if err != nil {
		return err
	}
	header := e.w.Header()
	size := int64(len(file.Content))
	first, length, status := int64(0), size, http.StatusOK
	if value := e.Header.Get("Range"); value != "" {
		condition := e.Header.Get("If-Range")
		if condition == "" || condition == file.ETag {
			from, count, err := parseRange(value, size)
			if errors.Is(err, errUnsatisfiable) {
				header.Set("Content-Range", fmt.Sprintf("bytes */%d", size))
				return &withStatus{badRequest(err.Error()), http.StatusRequestedRangeNotSatisfiable}
			}
			if err != nil {
				return badRequest(err.Error())
			}
			first, length, status = from, count, http.StatusPartialContent
			header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", first, first+length-1, size))
		}
	}
	header.Set("Accept-Ranges", "bytes")
	header.Set("ETag", file.ETag)
	header.Set("Last-Modified", file.Modified.UTC().Format(http.TimeFormat))
	header.Set("Content-Type", "application/octet-stream")
	header.Set("Content-Length", strconv.FormatInt(length, 10))
	e.w.WriteHeader(status)
	content := file.Content[first : first+length]
	for len(content) > 0 {
		if e.session.over() { // the transfer ends early, without an error body
			e.aborted = true
			return nil
		}
		part := content[:min(len(content), 64<<10)]
		content = content[len(part):]
		if _, err := e.w.Write(part); err != nil {
			return nil
		}
	}
	return nil
}

var (
	rangePattern     = regexp.MustCompile(`^bytes=([0-9]*)-([0-9]*)$`)
	errUnsatisfiable = errors.New("the range is not satisfiable")
)

// parseRange returns the first byte and the length of a range.
func parseRange(value string, size int64) (first, length int64, err error) {
	match := rangePattern.FindStringSubmatch(value)
	if match == nil || match[1] == "" && match[2] == "" {
		return 0, 0, errors.New("Range must be one range in bytes")
	}
	if match[1] == "" {
		suffix, err := strconv.ParseInt(match[2], 10, 64)
		if err != nil {
			return 0, 0, errors.New("Range is out of bounds")
		}
		if suffix = min(suffix, size); suffix == 0 {
			return 0, 0, errUnsatisfiable
		}
		return size - suffix, suffix, nil
	}
	first, err = strconv.ParseInt(match[1], 10, 64)
	if err != nil {
		return 0, 0, errors.New("Range is out of bounds")
	}
	last := size - 1
	if match[2] != "" {
		end, err := strconv.ParseInt(match[2], 10, 64)
		if err != nil || end < first {
			return 0, 0, errors.New("Range ends before it starts")
		}
		last = min(end, last)
	}
	if first >= size {
		return 0, 0, errUnsatisfiable
	}
	return first, last - first + 1, nil
}

// writeOf reads the query of a write.
func writeOf(query url.Values) (guest.Write, error) {
	write := guest.Write{Path: query.Get("path"), User: query.Get("user")}
	if mode := query.Get("mode"); mode != "" {
		value, err := strconv.ParseUint(mode, 8, 32)
		if err != nil || value > 0o7777 {
			return write, badRequest("mode must contain permission bits only")
		}
		write.Mode = uint32(value)
	}
	switch query.Get("create_only") {
	case "true", "1":
		write.CreateOnly = true
	case "", "false", "0":
	default:
		return write, badRequest("create_only must be true or false")
	}
	return write, nil
}

func (s *Server) writeFile(e *exchange) error {
	write, err := writeOf(e.URL.Query())
	if err != nil {
		return err
	}
	files := e.session.Guest.Files
	if _, err := files.Check(write); err != nil {
		return err
	}
	content, err := io.ReadAll(e.Body)
	switch {
	case errors.Is(err, errTooLarge), errors.Is(err, control.ErrBroken):
		return err
	case err != nil: // the client went away; the file stays as it is
		return errInterrupted
	case e.session.over():
		return revoked()
	}
	written, err := files.Store(write, content)
	if err != nil {
		return err
	}
	e.answer(http.StatusOK, written)
	return nil
}

// errInterrupted says that the connection is of no use any more.
var errInterrupted = errors.New("the request was interrupted")

// capture remembers the status of an answer and a JSON body.
type capture struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (c *capture) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c *capture) WriteHeader(status int) {
	c.status = status
	c.ResponseWriter.WriteHeader(status)
}

func (c *capture) Write(data []byte) (int, error) {
	if c.isJSON() {
		c.body.Write(data)
	}
	return c.ResponseWriter.Write(data)
}

func (c *capture) isJSON() bool { return c.Header().Get("Content-Type") == "application/json" }

// json returns the JSON body, or nil when the body is something else.
func (c *capture) json() []byte {
	if c.body.Len() == 0 {
		return nil
	}
	return c.body.Bytes()
}

// swallow is where the answer goes that a fault replaces.
type swallow struct{ header http.Header }

func (s *swallow) Header() http.Header            { return s.header }
func (s *swallow) Write(data []byte) (int, error) { return len(data), nil }
func (s *swallow) WriteHeader(int)                {}
