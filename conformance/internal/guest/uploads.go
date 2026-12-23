package guest

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"sync"
	"time"

	"connectrpc.com/connect/v2"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
)

// UploadLifetime is how long an upload is kept after its last successful
// request.
const UploadLifetime = time.Hour

const maxUploads = 64

// Uploads are the resumable uploads of one execution.
type Uploads struct {
	files *Files
	mu    sync.Mutex
	byID  map[string]*Upload
}

// Upload is one resumable upload.
type Upload struct {
	ID     string
	owner  *Uploads
	write  Write
	expiry time.Time

	content []byte
	length  int64 // -1 until it is known
	result  *Written

	busy      sync.Mutex // held by the request that acts on the upload
	mu        sync.Mutex
	interrupt func() // ends the request that holds busy
}

// Written is the result of a write.
type Written struct {
	Path   string `json:"path"`
	Size   int64  `json:"size_bytes"`
	SHA256 string `json:"sha256"`
}

// Store writes a whole file and describes it.
func (f *Files) Store(write Write, content []byte) (*Written, error) {
	at, err := f.Put(write, content)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(content)
	return &Written{Path: at, Size: int64(len(content)), SHA256: hex.EncodeToString(digest[:])}, nil
}

// Create starts an upload. length is -1 when it is not known.
func (u *Uploads) Create(write Write, length int64) (*Upload, error) {
	if _, err := u.files.Check(write); err != nil {
		return nil, err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	for id, upload := range u.byID {
		if time.Now().After(upload.expiry) {
			delete(u.byID, id)
		}
	}
	if len(u.byID) >= maxUploads {
		failure := Fail(connect.CodeResourceExhausted, stageWrite, "the workspace already holds 64 uploads")
		failure.Retryable = true
		return nil, failure
	}
	random := make([]byte, 8)
	_, _ = rand.Read(random)
	upload := &Upload{ID: hex.EncodeToString(random), owner: u, write: write, length: length, expiry: time.Now().Add(UploadLifetime)}
	u.byID[upload.ID] = upload
	return upload, nil
}

// Find returns an upload that has not expired.
func (u *Uploads) Find(id string) (*Upload, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	upload := u.byID[id]
	if upload == nil || time.Now().After(upload.expiry) {
		return nil, Fail(connect.CodeNotFound, stageWrite, "the upload does not exist")
	}
	return upload, nil
}

// Acquire makes the caller the only request that acts on the upload. A request
// that still does is ended through the interrupt it passed.
func (u *Upload) Acquire(interrupt func()) (release func()) {
	u.mu.Lock()
	if u.interrupt != nil {
		u.interrupt()
	}
	u.mu.Unlock()
	u.busy.Lock()
	u.mu.Lock()
	u.interrupt = interrupt
	u.mu.Unlock()
	return func() {
		u.mu.Lock()
		u.interrupt = nil
		u.mu.Unlock()
		u.busy.Unlock()
	}
}

// The methods below need the upload to be acquired.

// Offset is the number of bytes the upload holds.
func (u *Upload) Offset() int64 { return int64(len(u.content)) }

// Length is the length of the whole file, or -1.
func (u *Upload) Length() int64 { return u.length }

// Complete reports whether the file was written.
func (u *Upload) Complete() bool { return u.result != nil }

// Result is what the completed upload wrote.
func (u *Upload) Result() *Written { return u.result }

// Left is how long the upload is kept from now on.
func (u *Upload) Left() time.Duration { return time.Until(u.expiry) }

// Renew starts the lifetime again.
func (u *Upload) Renew() { u.expiry = time.Now().Add(UploadLifetime) }

// SetLength records the length of the whole file, which cannot change.
func (u *Upload) SetLength(length int64) error {
	if length < u.Offset() || u.length >= 0 && u.length != length {
		return invalid("Upload-Length does not agree with the upload")
	}
	u.length = length
	return nil
}

// Append adds what body holds. What arrived before a read error is kept; the
// error is returned as it is.
func (u *Upload) Append(body io.Reader) error {
	buffer := make([]byte, 32<<10)
	for {
		n, err := body.Read(buffer)
		if n > 0 {
			if u.length >= 0 && u.Offset()+int64(n) > u.length {
				u.Remove()
				return invalid("the content goes past Upload-Length")
			}
			if u.Offset()+int64(n) > u.owner.files.free() {
				u.Remove()
				failure := Fail(connect.CodeResourceExhausted, stageWrite, "no space left on the file system")
				failure.Reason = ctrlv1.FailureReason_FAILURE_REASON_STORAGE_FULL
				return failure
			}
			u.content = append(u.content, buffer[:n]...)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// Finish writes the file. A failure ends the upload.
func (u *Upload) Finish() error {
	result, err := u.owner.files.Store(u.write, u.content)
	if err != nil {
		u.Remove()
		return err
	}
	u.result, u.length = result, u.Offset()
	return nil
}

// Remove forgets the upload.
func (u *Upload) Remove() {
	u.owner.mu.Lock()
	defer u.owner.mu.Unlock()
	delete(u.owner.byID, u.ID)
}

func (f *Files) free() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.settings().DiskBytes - f.used
}
