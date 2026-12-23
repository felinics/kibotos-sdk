package kibotos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

const (
	// uploadPart is the largest part of a resumable upload. Each one is held
	// in memory, so that it can be sent again.
	uploadPart = 16 << 20
	// uploadVersion is the version of the resumable upload protocol.
	uploadVersion = "11"

	cancelTimeout = 10 * time.Second
)

// errUploadShrunk is a file that got shorter while it was sent.
var errUploadShrunk = errors.New("kibotos: the source became shorter while it was uploaded")

// uploadTarget is where a file goes. The workspaces have one for every file,
// and a build has one for its archive.
type uploadTarget struct {
	url        *url.URL
	credential string
	maxBody    int64 // the largest request body, or 0
}

// upload sends one file.
type upload struct {
	client *Client
	// with calls the target, and again with a new credential when the first
	// one was not accepted.
	with func(ctx context.Context, call func(uploadTarget) error) error
	// repeatable says that writing the file twice does no harm.
	repeatable bool

	sum hash.Hash // of everything that was sent
}

func (u *upload) run(ctx context.Context, r io.Reader) error {
	var maxBody int64
	if err := u.with(ctx, func(target uploadTarget) error {
		maxBody = target.maxBody
		return nil
	}); err != nil {
		return err
	}
	size, seeker := sizeOf(r)
	if seeker != nil && (maxBody == 0 || size <= maxBody) {
		start, err := seeker.Seek(0, io.SeekCurrent)
		if err != nil {
			return err
		}
		return u.put(ctx, u.repeatable, size, func() (io.Reader, error) {
			_, err := seeker.Seek(start, io.SeekStart)
			return r, err
		})
	}

	part := make([]byte, 0, uploadPart)
	if maxBody > 0 && maxBody < uploadPart {
		part = part[:0:maxBody]
	}
	part, err := fill(part, r)
	if err != nil && err != io.EOF {
		return err
	}
	if err == io.EOF {
		return u.put(ctx, u.repeatable, int64(len(part)), func() (io.Reader, error) { return bytes.NewReader(part), nil })
	}
	location, err := u.create(ctx, size)
	if err != nil {
		if maxBody == 0 && isUploadUnsupported(err) {
			// The source cannot be read twice, so there is only one attempt.
			return u.put(ctx, false, size, func() (io.Reader, error) {
				return io.MultiReader(bytes.NewReader(part), r), nil
			})
		}
		return err
	}
	if err := u.parts(ctx, location, part, r); err != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cancelTimeout)
		defer cancel()
		_, _ = u.send(ctx, http.MethodDelete, location, nil, nil)
		return err
	}
	return nil
}

// put sends the file in one request.
func (u *upload) put(ctx context.Context, repeatable bool, size int64, open func() (io.Reader, error)) error {
	return u.client.retry(ctx, func() error {
		return u.with(ctx, func(target uploadTarget) error {
			source, err := open()
			if err != nil {
				return err
			}
			u.sum = sha256.New()
			body := &uploadBody{r: source, sum: u.sum, remaining: size}
			req, err := http.NewRequestWithContext(ctx, http.MethodPut, target.url.String(), body)
			if err != nil {
				return err
			}
			if req.ContentLength = size; size == 0 {
				req.Body = http.NoBody
			}
			req.Header.Set("Content-Type", "application/octet-stream")
			response, err := u.client.exchange(req, target.credential)
			if sourceErr := body.release(repeatable); sourceErr != nil {
				if err == nil {
					response.Body.Close()
				}
				return sourceErr
			}
			if err != nil {
				return err
			}
			return u.verify(response, body.sent)
		})
	}, func(err error) bool {
		return !isSessionError(err) && retryable(err) && (repeatable || !ambiguous(err))
	})
}

// create begins a resumable upload and returns its address.
func (u *upload) create(ctx context.Context, size int64) (*url.URL, error) {
	header := http.Header{"Upload-Complete": {"?0"}}
	if size >= 0 {
		header.Set("Upload-Length", strconv.FormatInt(size, 10))
	}
	var location *url.URL
	err := u.client.retry(ctx, func() error {
		return u.with(ctx, func(target uploadTarget) error {
			response, err := u.sendTo(ctx, target, http.MethodPost, target.url, header, nil)
			if err != nil {
				return err
			}
			location, err = target.url.Parse(response.Header.Get("Location"))
			if err != nil || response.Header.Get("Location") == "" || location.Host != target.url.Host || location.Scheme != target.url.Scheme {
				return errors.New("kibotos: the workspace did not say where to continue the upload")
			}
			return nil
		})
	}, func(err error) bool { return !isSessionError(err) && retryable(err) })
	return location, err
}

func isUploadUnsupported(err error) bool {
	return matches(err, func(e *APIError) bool {
		return e.Status == http.StatusMethodNotAllowed || e.Code == codeCapabilityUnavailable
	})
}

// parts sends the first part, which was read already, and the rest of r.
func (u *upload) parts(ctx context.Context, location *url.URL, part []byte, r io.Reader) error {
	u.sum = sha256.New()
	var offset int64
	for last := false; ; {
		u.sum.Write(part)
		if err := u.part(ctx, location, offset, part); err != nil {
			return err
		}
		offset += int64(len(part))
		if last {
			break
		}
		var err error
		part, err = fill(part[:0], r)
		if err != nil && err != io.EOF {
			return err
		}
		last = err == io.EOF
	}
	// Without content, the last step can be repeated until it is answered.
	return u.client.retry(ctx, func() error {
		response, err := u.send(ctx, http.MethodPatch, location, appendHeader(offset, true), nil)
		if err != nil {
			return err
		}
		return u.verify(response, offset)
	}, func(err error) bool { return !isSessionError(err) && retryable(err) })
}

// part sends one part. When that fails, the server knows how much arrived.
func (u *upload) part(ctx context.Context, location *url.URL, offset int64, data []byte) error {
	failures := 0
	for len(data) > 0 {
		_, err := u.send(ctx, http.MethodPatch, location, appendHeader(offset, false), data)
		if err == nil {
			return nil
		}
		conflict := matches(err, func(e *APIError) bool { return e.Status == http.StatusConflict })
		if isSessionError(err) || !retryable(err) && !conflict || failures >= u.client.maxRetries {
			return err
		}
		if err := u.client.pause(ctx, failures, err); err != nil {
			return err
		}
		failures++
		var arrived int64
		if err := u.client.retry(ctx, func() error {
			response, err := u.send(ctx, http.MethodHead, location, nil, nil)
			if err != nil {
				return err
			}
			arrived, err = strconv.ParseInt(response.Header.Get("Upload-Offset"), 10, 64)
			return err
		}, func(err error) bool { return !isSessionError(err) && retryable(err) }); err != nil {
			return err
		}
		if arrived < offset || arrived > offset+int64(len(data)) {
			return fmt.Errorf("kibotos: the upload cannot continue: the workspace has %d bytes", arrived)
		}
		if arrived > offset {
			failures = 0
		}
		data = data[arrived-offset:]
		offset = arrived
	}
	return nil
}

func appendHeader(offset int64, complete bool) http.Header {
	header := http.Header{
		"Content-Type":    {"application/partial-upload"},
		"Upload-Offset":   {strconv.FormatInt(offset, 10)},
		"Upload-Complete": {"?0"},
	}
	if complete {
		header.Set("Upload-Complete", "?1")
	}
	return header
}

// send sends a request for an upload that exists.
func (u *upload) send(ctx context.Context, method string, location *url.URL, header http.Header, data []byte) (response *http.Response, err error) {
	err = u.with(ctx, func(target uploadTarget) error {
		// A credential goes only to the origin it was issued for, also when a
		// new one belongs to another origin than the upload.
		address := *location
		address.Scheme, address.Host = target.url.Scheme, target.url.Host
		response, err = u.sendTo(ctx, target, method, &address, header, data)
		return err
	})
	if !isSessionError(err) && IsNotFound(err) {
		// It is the upload that is missing, not the file.
		return nil, fmt.Errorf("kibotos: the upload was lost, because the workspace was restarted or because it took too long (%v)", err)
	}
	return response, err
}

// sendTo sends a request of a resumable upload. The body of the answer has
// been read into memory.
func (u *upload) sendTo(ctx context.Context, target uploadTarget, method string, address *url.URL, header http.Header, data []byte) (*http.Response, error) {
	if u.client.timeout > 0 && len(data) == 0 && method != http.MethodPatch {
		// Sending content and writing the file take as long as they take.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, u.client.timeout)
		defer cancel()
	}
	body := &uploadBody{r: bytes.NewReader(data), remaining: int64(len(data))}
	req, err := http.NewRequestWithContext(ctx, method, address.String(), body)
	if err != nil {
		return nil, err
	}
	if req.ContentLength = int64(len(data)); len(data) == 0 {
		req.Body = http.NoBody
	}
	for key, values := range header {
		req.Header[key] = values
	}
	req.Header.Set("Upload-Draft-Interop-Version", uploadVersion)
	response, err := u.client.exchange(req, target.credential)
	_ = body.release(true)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	content, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil {
		return nil, connectionError(ctx, err)
	}
	response.Body = io.NopCloser(bytes.NewReader(content))
	return response, nil
}

// verify compares what arrived with what was sent.
func (u *upload) verify(response *http.Response, size int64) error {
	defer response.Body.Close()
	content, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil {
		return connectionError(response.Request.Context(), err)
	}
	var result struct {
		Size *int64 `json:"size_bytes"`
		Sum  string `json:"sha256"`
	}
	if json.Unmarshal(content, &result) != nil {
		return nil // the status says that it worked
	}
	if result.Size != nil && *result.Size != size || result.Sum != "" && result.Sum != hex.EncodeToString(u.sum.Sum(nil)) {
		return errors.New("kibotos: the file was damaged on the way")
	}
	return nil
}

// sizeOf returns the length of what is left of r if r can be read again.
func sizeOf(r io.Reader) (int64, io.Seeker) {
	seeker, ok := r.(io.Seeker)
	if !ok {
		return -1, nil
	}
	current, err := seeker.Seek(0, io.SeekCurrent)
	if err != nil {
		return -1, nil // for example a pipe
	}
	end, err := seeker.Seek(0, io.SeekEnd)
	if err != nil {
		return -1, nil
	}
	if _, err := seeker.Seek(current, io.SeekStart); err != nil || end <= current {
		return -1, nil // devices and the files of /proc have no length either
	}
	return end - current, seeker
}

// fill reads until part is full. The error is io.EOF if r ended before.
func fill(part []byte, r io.Reader) ([]byte, error) {
	n, err := io.ReadFull(r, part[:cap(part)])
	if err == io.ErrUnexpectedEOF {
		err = io.EOF
	}
	return part[:n], err
}

// uploadBody is the body of a request. The HTTP client may read it for a
// while after the request failed; release puts an end to that, so that the
// source can be used again.
type uploadBody struct {
	mu        sync.Mutex
	r         io.Reader
	sum       hash.Hash
	remaining int64 // -1 if unknown
	sent      int64
	released  bool
	err       error // of the source
}

func (b *uploadBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.released {
		return 0, io.ErrClosedPipe
	}
	if b.err != nil {
		return 0, b.err
	}
	if b.remaining == 0 {
		return 0, io.EOF
	}
	if b.remaining > 0 && int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.r.Read(p)
	b.sent += int64(n)
	if b.sum != nil {
		b.sum.Write(p[:n])
	}
	if b.remaining > 0 {
		b.remaining -= int64(n)
		if err == io.EOF && b.remaining > 0 {
			err = errUploadShrunk
		}
	}
	if err != nil && err != io.EOF {
		b.err = err
	}
	return n, err
}

func (b *uploadBody) Close() error { return nil }

// release returns the error of the source. With wait it also waits for a Read
// that is still running.
func (b *uploadBody) release(wait bool) error {
	if wait {
		b.mu.Lock()
	} else if !b.mu.TryLock() {
		return nil // blocked in a source nobody is going to use again
	}
	defer b.mu.Unlock()
	b.released = true
	return b.err
}
