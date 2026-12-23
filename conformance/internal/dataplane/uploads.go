package dataplane

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/felinics/kibotos-sdk/conformance/internal/control"
	"github.com/felinics/kibotos-sdk/conformance/internal/guest"
)

const partialUpload = "application/partial-upload"

// An answer about an upload tells its state in header fields. Those are set as
// soon as they are known, so that an error carries them too.

func (e *exchange) complete(done bool) {
	value := "?0"
	if done {
		value = "?1"
	}
	e.w.Header().Set("Upload-Complete", value)
}

// state adds the offset to resume from.
func (e *exchange) state(upload *guest.Upload) {
	header := e.w.Header()
	header.Set("Upload-Offset", strconv.FormatInt(upload.Offset(), 10))
	header.Set("Upload-Limit", fmt.Sprintf("max-age=%d", int64(math.Ceil(upload.Left().Seconds()))))
}

// uploadHeader is what a request says about its upload.
type uploadHeader struct {
	complete bool
	offset   int64
	length   int64 // -1 when it is absent
}

var sfInteger = regexp.MustCompile(`^[0-9]{1,15}$`)

// readUploadHeader checks the header fields of a request that carries content.
func (e *exchange) readUploadHeader(needsOffset bool) (uploadHeader, error) {
	header := uploadHeader{length: -1}
	switch e.Header.Get("Upload-Complete") {
	case "?0":
	case "?1":
		header.complete = true
	default:
		return header, e.wrong("Upload-Complete must be ?0 or ?1")
	}
	for name, target := range map[string]*int64{"Upload-Offset": &header.offset, "Upload-Length": &header.length} {
		value := e.Header.Get(name)
		if value == "" {
			if needsOffset && name == "Upload-Offset" {
				return header, e.wrong("Upload-Offset is required")
			}
			continue
		}
		if !sfInteger.MatchString(value) {
			return header, e.wrong(name + " must be an integer")
		}
		*target, _ = strconv.ParseInt(value, 10, 64)
	}
	if e.Header.Get("Content-Encoding") != "" {
		return header, e.wrongType("an upload must not have a Content-Encoding")
	}
	return header, nil
}

// wrong refuses a request that breaks the contract.
func (e *exchange) wrong(message string) error {
	e.violate(message)
	return badRequest(message)
}

func (e *exchange) wrongType(message string) error {
	e.violate(message)
	return &withStatus{badRequest(message), http.StatusUnsupportedMediaType}
}

func (s *Server) createUpload(e *exchange) error {
	write, err := writeOf(e.URL.Query())
	if err != nil {
		return err
	}
	e.complete(false)
	header, err := e.readUploadHeader(false)
	if err != nil {
		return err
	}
	if header.complete && header.length >= 0 && e.ContentLength >= 0 && header.length != e.ContentLength {
		return e.wrong("Upload-Length and the length of the body disagree")
	}
	upload, err := e.session.execution.Uploads.Create(write, header.length)
	if err != nil {
		return err
	}
	defer upload.Acquire(e.interrupt)()
	if err := e.take(upload); err != nil {
		upload.Remove() // a creation that does not succeed leaves nothing behind
		return err
	}
	if header.complete {
		return s.finish(e, upload)
	}
	upload.Renew()
	e.state(upload)
	e.w.Header().Set("Location", uploadPrefix+upload.ID)
	e.status = http.StatusCreated
	e.w.WriteHeader(http.StatusCreated)
	return nil
}

func (s *Server) appendUpload(e *exchange) error {
	e.complete(false)
	upload, err := e.session.execution.Uploads.Find(e.PathValue("upload_id"))
	if err != nil {
		return err
	}
	header, err := e.readUploadHeader(true)
	if err != nil {
		return err
	}
	if e.Header.Get("Content-Type") != partialUpload {
		return e.wrongType("the media type of a part must be " + partialUpload)
	}
	defer upload.Acquire(e.interrupt)()
	if upload.Complete() {
		replay := header.complete && header.offset == upload.Offset() && e.ContentLength == 0 && (header.length < 0 || header.length == upload.Length())
		if !replay {
			return badRequest("the upload is complete")
		}
		upload.Renew()
		e.complete(true)
		e.answer(http.StatusOK, upload.Result())
		return nil
	}
	e.state(upload)
	if header.offset != upload.Offset() {
		return guest.Fail(connect.CodeAborted, writing, fmt.Sprintf("Upload-Offset is %d, the upload has %d bytes", header.offset, upload.Offset()))
	}
	if header.length >= 0 {
		if err := upload.SetLength(header.length); err != nil {
			return err
		}
	}
	err = e.take(upload)
	if _, gone := e.session.execution.Uploads.Find(upload.ID); gone != nil {
		e.w.Header().Del("Upload-Offset")
		e.w.Header().Del("Upload-Limit")
	}
	if err != nil {
		return err
	}
	if header.complete {
		return s.finish(e, upload)
	}
	upload.Renew()
	e.state(upload)
	e.status = http.StatusNoContent
	e.w.WriteHeader(http.StatusNoContent)
	return nil
}

// take appends the body of the request to the upload.
func (e *exchange) take(upload *guest.Upload) error {
	err := upload.Append(e.Body)
	var failure *guest.Failure
	switch {
	case err == nil, errors.As(err, &failure), errors.Is(err, errTooLarge), errors.Is(err, control.ErrBroken):
		return err
	}
	return errInterrupted // the client went away, or a newer request took over
}

// interrupt ends a request that waits for its body.
func (e *exchange) interrupt() {
	_ = http.NewResponseController(e.w).SetReadDeadline(time.Now())
}

// finish writes the file of an upload whose last part has arrived.
func (s *Server) finish(e *exchange, upload *guest.Upload) error {
	if length := upload.Length(); length >= 0 && length != upload.Offset() {
		e.state(upload)
		return badRequest("the content ends short of Upload-Length")
	}
	header := e.w.Header()
	header.Del("Upload-Offset")
	header.Del("Upload-Limit")
	e.complete(true)
	if err := upload.Finish(); err != nil {
		return err
	}
	upload.Renew()
	e.answer(http.StatusOK, upload.Result())
	return nil
}

func (s *Server) getUploadOffset(e *exchange) error {
	e.complete(false)
	upload, err := e.session.execution.Uploads.Find(e.PathValue("upload_id"))
	if err != nil {
		return err
	}
	defer upload.Acquire(e.interrupt)()
	upload.Renew()
	e.complete(upload.Complete())
	e.state(upload)
	if upload.Length() >= 0 {
		e.w.Header().Set("Upload-Length", strconv.FormatInt(upload.Length(), 10))
	}
	e.status = http.StatusNoContent
	e.w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) cancelUpload(e *exchange) error {
	upload, err := e.session.execution.Uploads.Find(e.PathValue("upload_id"))
	if err != nil {
		e.complete(false)
		return err
	}
	defer upload.Acquire(e.interrupt)()
	upload.Remove()
	e.status = http.StatusNoContent
	e.w.WriteHeader(http.StatusNoContent)
	return nil
}
