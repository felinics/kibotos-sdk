package kibotos

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/felinics/kibotos-sdk/sdks/go/internal/gen/files"
	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
	ctrlv1 "github.com/felinics/kibotos-sdk/sdks/go/rpc/kibotos/ctrl/v1"
)

// Files works with the files of a workspace. A path is absolute, or relative to
// the home directory of the account: the one of the template, or the one given
// to [Files.As]. Errors match [fs.ErrNotExist], [fs.ErrExist] and
// [fs.ErrPermission].
type Files struct {
	session *Session
	user    string
}

// FileType is the type of a file.
type FileType string

// The types of files.
const (
	FileTypeFile      FileType = "file"
	FileTypeDirectory FileType = "directory"
	FileTypeSymlink   FileType = "symlink"
	FileTypeOther     FileType = "other"
)

// FileInfo describes a file.
type FileInfo struct {
	// Path is the absolute path.
	Path string
	// Name is the last element of the path.
	Name string
	// Type is the type of the file.
	Type FileType
	// Size is the length of a regular file in bytes.
	Size int64
	// Mode holds the permissions.
	Mode fs.FileMode
	// ModTime is the time of the last change.
	ModTime time.Time
	// UID is the user the file belongs to.
	UID int
	// GID is the group the file belongs to.
	GID int
	// SymlinkTarget is where a symbolic link points to.
	SymlinkTarget string
}

// IsDir reports whether the file is a directory.
func (f *FileInfo) IsDir() bool { return f.Type == FileTypeDirectory }

// FileOption changes how a file is written.
type FileOption func(*fileOptions)

type fileOptions struct {
	mode       *fs.FileMode
	createOnly bool
}

// WithMode sets the permissions of the file. The default is 0600.
func WithMode(mode fs.FileMode) FileOption { return func(o *fileOptions) { o.mode = &mode } }

// WithCreateOnly makes writing fail if the file exists.
func WithCreateOnly() FileOption { return func(o *fileOptions) { o.createOnly = true } }

// FileEventType tells what happened to a file.
type FileEventType string

// What can happen to a file.
const (
	FileEventCreate FileEventType = "create"
	FileEventWrite  FileEventType = "write"
	FileEventRemove FileEventType = "remove"
	FileEventRename FileEventType = "rename"
	FileEventChmod  FileEventType = "chmod"
)

// FileEvent is a change in a watched directory.
type FileEvent struct {
	// Type tells what happened.
	Type FileEventType
	// Path is the file it happened to.
	Path string
	// Entry describes the file. It is nil when the file is gone.
	Entry *FileInfo
}

// As returns the same files as seen by another account: "root" or the account
// of the template, which is the default. New files belong to it.
func (f *Files) As(user string) *Files { return &Files{session: f.session, user: user} }

// ReadFile returns the content of a file.
func (f *Files) ReadFile(ctx context.Context, path string) ([]byte, error) {
	file, err := f.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var content bytes.Buffer
	content.Grow(int(min(file.Size, 64<<20)) + bytes.MinRead)
	if _, err := content.ReadFrom(file); err != nil {
		return nil, err
	}
	return content.Bytes(), nil
}

// Open opens a file for reading, without loading it into memory. A download
// that breaks is continued, unless the file changed. ctx must live as long as
// the file is read.
func (f *Files) Open(ctx context.Context, path string) (*File, error) {
	return f.OpenRange(ctx, path, 0, -1)
}

// OpenRange opens length bytes of a file from offset on. A negative length
// reads to the end. It fails if offset is behind the end of the file or, unless
// it is 0, at the end.
func (f *Files) OpenRange(ctx context.Context, path string, offset, length int64) (*File, error) {
	if offset < 0 {
		return nil, errors.New("kibotos: the offset is negative")
	}
	file := &File{files: f, ctx: ctx, path: path, position: offset}
	response, err := file.request(length)
	if err != nil {
		return nil, err
	}
	file.ETag, file.Size, file.TotalSize = response.Header.Get("ETag"), response.ContentLength, response.ContentLength
	if offset > 0 || length > 0 {
		var first, last int64
		_, err = fmt.Sscanf(response.Header.Get("Content-Range"), "bytes %d-%d/%d", &first, &last, &file.TotalSize)
		if response.StatusCode != http.StatusPartialContent || first != offset {
			err = errors.New("another part")
		}
	}
	if err != nil || file.Size < 0 {
		file.Close()
		return nil, errors.New("kibotos: the workspace did not send the part of the file that was requested")
	}
	if length == 0 {
		file.Size = 0 // only the properties of the file were wanted
	}
	file.end = offset + file.Size
	return file, nil
}

// File is an open file. Close it after reading.
type File struct {
	// Size is the length of the content that Read returns.
	Size int64
	// TotalSize is the length of the whole file, also when only a part of it
	// was opened.
	TotalSize int64
	// ETag identifies the content of the file. It changes with the content.
	ETag string

	files    *Files
	ctx      context.Context
	path     string
	position int64 // of the next byte in the file
	end      int64
	body     io.ReadCloser
	cancel   context.CancelFunc
	failures int // since the last progress
	err      error
}

// request asks for the file from the position on.
func (f *File) request(length int64) (*http.Response, error) {
	s := f.files.session
	params := &files.ReadFileParams{Path: f.path, User: optional(f.files.user)}
	switch {
	case length > 0:
		params.Range = Ptr(fmt.Sprintf("bytes=%d-%d", f.position, f.position+length-1))
	case f.position > 0:
		params.Range = Ptr(fmt.Sprintf("bytes=%d-", f.position))
	}
	params.IfRange = optional(f.ETag)
	var response *http.Response
	err := s.client.retry(f.ctx, func() error {
		return s.withGrant(f.ctx, v1.ServiceTarget{}, func(g *grant) error {
			req, err := files.NewReadFileRequest(g.server, params)
			if err != nil {
				return fmt.Errorf("kibotos: build request: %w", err)
			}
			// The attempt has to answer in time, but the content may take as
			// long as it takes.
			ctx, cancel := context.WithCancelCause(f.ctx)
			var timer *time.Timer
			if s.client.timeout > 0 {
				timer = time.AfterFunc(s.client.timeout, func() { cancel(context.DeadlineExceeded) })
			}
			answer, err := s.client.exchange(req.WithContext(ctx), g.Credential)
			if timer != nil && !timer.Stop() && f.ctx.Err() == nil {
				if err == nil {
					answer.Body.Close()
				}
				err = &ConnectionError{Err: context.DeadlineExceeded}
			}
			if err != nil {
				cancel(nil)
				return err
			}
			response = answer
			f.body, f.cancel = answer.Body, func() { cancel(nil) }
			return nil
		})
	}, func(err error) bool { return !isSessionError(err) && retryable(err) })
	return response, err
}

// Read implements [io.Reader].
func (f *File) Read(p []byte) (int, error) {
	if f.err != nil || len(p) == 0 {
		return 0, f.err
	}
	for {
		if f.position == f.end {
			f.err = io.EOF
			return 0, f.err
		}
		n, err := f.body.Read(p[:min(int64(len(p)), f.end-f.position)])
		f.position += int64(n)
		if n > 0 {
			f.failures = 0
			return n, nil // an error comes back with the next Read
		}
		if err == nil {
			continue
		}
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		if f.err = f.resume(connectionError(f.ctx, err)); f.err != nil {
			return 0, f.err
		}
	}
}

// resume asks for the rest after the connection broke with cause.
func (f *File) resume(cause error) error {
	client := f.files.session.client
	if f.ctx.Err() != nil {
		return f.ctx.Err()
	}
	if f.ETag == "" || f.failures >= client.maxRetries {
		return cause
	}
	if err := client.pause(f.ctx, f.failures, cause); err != nil {
		return err
	}
	f.failures++
	f.Close()
	response, err := f.request(f.end - f.position)
	if err != nil {
		return err
	}
	if response.StatusCode != http.StatusPartialContent || response.ContentLength != f.end-f.position {
		f.Close()
		return fmt.Errorf("kibotos: %s changed while it was read", f.path)
	}
	return nil
}

// Close implements [io.Closer].
func (f *File) Close() error {
	f.cancel()
	f.body.Close()
	return nil
}

// WriteFile writes data to a file and replaces what it contained. Missing
// parent directories are created. Readers see either the old or the new
// content.
func (f *Files) WriteFile(ctx context.Context, path string, data []byte, mode fs.FileMode, opts ...FileOption) error {
	return f.Upload(ctx, path, bytes.NewReader(data), append([]FileOption{WithMode(mode)}, opts...)...)
}

// Upload writes everything r returns to a file. Files of any size work: large
// ones are sent in parts and an upload that breaks is continued, without
// holding the file in memory. Missing parent directories are created. Readers
// see either the old or the new content.
func (f *Files) Upload(ctx context.Context, path string, r io.Reader, opts ...FileOption) error {
	var options fileOptions
	for _, opt := range opts {
		opt(&options)
	}
	params := &files.WriteFileParams{Path: path, User: optional(f.user)}
	if options.mode != nil {
		params.Mode = Ptr(strconv.FormatUint(uint64(unixMode(*options.mode)), 8))
	}
	if options.createOnly {
		params.CreateOnly = Ptr(files.WriteFileParamsCreateOnly("true"))
	}
	u := &upload{
		client:     f.session.client,
		repeatable: !options.createOnly,
		with: func(ctx context.Context, call func(uploadTarget) error) error {
			return f.session.withGrant(ctx, v1.ServiceTarget{}, func(g *grant) error {
				req, err := files.NewWriteFileRequestWithBody(g.server, params, "", nil)
				if err != nil {
					return fmt.Errorf("kibotos: build request: %w", err)
				}
				return call(uploadTarget{url: req.URL, credential: g.Credential, maxBody: int64(g.MaxRequestBodyBytes)})
			})
		},
	}
	return u.run(ctx, r)
}

// Stat describes a file. It does not follow a symbolic link at the end of the
// path.
func (f *Files) Stat(ctx context.Context, path string) (*FileInfo, error) {
	var response *ctrlv1.StatResponse
	err := f.session.call(ctx, true, func(ctx context.Context, g *grant) (err error) {
		response, err = g.files.Stat(ctx, &ctrlv1.StatRequest{Path: path, User: f.user})
		return err
	})
	if err != nil {
		return nil, err
	}
	return fileInfo(response.Entry), nil
}

// ReadDir returns the entries of a directory.
func (f *Files) ReadDir(ctx context.Context, path string) ([]FileInfo, error) {
	return f.ReadTree(ctx, path, 1)
}

// maxDepth is how deep a workspace lists directories.
const maxDepth = 64

// ReadTree returns the entries of a directory and of the directories in it, up
// to depth levels deep, which is between 1 and 64.
func (f *Files) ReadTree(ctx context.Context, path string, depth int) ([]FileInfo, error) {
	if depth < 1 || depth > maxDepth {
		return nil, fmt.Errorf("kibotos: the depth must be between 1 and %d", maxDepth)
	}
	var response *ctrlv1.ListDirResponse
	err := f.session.call(ctx, true, func(ctx context.Context, g *grant) (err error) {
		response, err = g.files.ListDir(ctx, &ctrlv1.ListDirRequest{Path: path, Depth: uint32(depth), User: f.user})
		return err
	})
	if err != nil {
		return nil, err
	}
	entries := make([]FileInfo, 0, len(response.Entries))
	for _, entry := range response.Entries {
		entries = append(entries, *fileInfo(entry))
	}
	return entries, nil
}

// MkdirAll creates a directory and its missing parents. It is no error if the
// directory exists.
func (f *Files) MkdirAll(ctx context.Context, path string, mode fs.FileMode) error {
	err := f.session.call(ctx, true, func(ctx context.Context, g *grant) error {
		_, err := g.files.MakeDir(ctx, &ctrlv1.MakeDirRequest{Path: path, Mode: unixMode(mode), User: f.user})
		return err
	})
	if errors.Is(err, fs.ErrExist) {
		if info, statErr := f.Stat(ctx, path); statErr == nil && info.IsDir() {
			return nil
		}
	}
	return err
}

// Rename moves a file or directory. A file at the new path is replaced.
func (f *Files) Rename(ctx context.Context, oldPath, newPath string) error {
	return f.session.call(ctx, false, func(ctx context.Context, g *grant) error {
		_, err := g.files.Move(ctx, &ctrlv1.MoveRequest{Source: oldPath, Destination: newPath, User: f.user})
		return err
	})
}

// Remove removes a file, or a directory with everything in it.
func (f *Files) Remove(ctx context.Context, path string) error {
	return f.session.call(ctx, false, func(ctx context.Context, g *grant) error {
		_, err := g.files.Remove(ctx, &ctrlv1.RemoveRequest{Path: path, User: f.user})
		return err
	})
}

// Watch reports changes of the entries of a directory, not of those in
// directories below it. The watch exists when Watch returns, so no later
// change is missed. It ends with ctx, with the end of the loop or with an
// error; use the result for one loop only.
func (f *Files) Watch(ctx context.Context, path string) iter.Seq2[FileEvent, error] {
	receive, stop, err := f.watch(ctx, path)
	return func(yield func(FileEvent, error) bool) {
		if err != nil {
			yield(FileEvent{}, err)
			return
		}
		defer stop()
		for {
			response, err := receive()
			if err != nil {
				if ctx.Err() != nil {
					err = ctx.Err()
				} else if errors.Is(err, io.EOF) {
					err = &ConnectionError{Err: io.ErrUnexpectedEOF}
				} else {
					err = rpcError(ctx, err)
				}
				yield(FileEvent{}, err)
				return
			}
			event := response.GetFilesystem()
			if event == nil {
				continue // a sign of life
			}
			out := FileEvent{Type: fileEventType(event.Type), Path: event.Path}
			if event.Entry != nil {
				out.Entry = fileInfo(event.Entry)
			}
			if !yield(out, nil) {
				return
			}
		}
	}
}

func (f *Files) watch(ctx context.Context, path string) (receive func() (*ctrlv1.WatchDirResponse, error), stop func(), err error) {
	s := f.session
	err = s.client.retry(ctx, func() error {
		return s.withGrant(ctx, v1.ServiceTarget{}, func(g *grant) error {
			life, answer := noteAnswer(ctx)
			life, cancel := context.WithCancelCause(life)
			var timer *time.Timer
			if s.client.timeout > 0 {
				timer = time.AfterFunc(s.client.timeout, func() { cancel(context.DeadlineExceeded) })
			}
			stream, err := g.files.WatchDir(life, &ctrlv1.WatchDirRequest{Path: path, User: f.user, IncludeEntry: true})
			if err == nil {
				_, err = stream.Receive() // the first event says that the watch exists
			}
			if timer != nil && !timer.Stop() && ctx.Err() == nil {
				err = &ConnectionError{Err: context.DeadlineExceeded}
			}
			if err != nil {
				cancel(nil)
				if errors.Is(err, io.EOF) {
					err = &ConnectionError{Err: io.ErrUnexpectedEOF}
				}
				return answer.addTo(rpcError(ctx, err))
			}
			receive, stop = stream.Receive, func() {
				cancel(nil)
				stream.Close()
			}
			return nil
		})
	}, func(err error) bool { return !isSessionError(err) && retryable(err) })
	return receive, stop, err
}

func fileInfo(entry *ctrlv1.EntryInfo) *FileInfo {
	info := &FileInfo{
		Path: entry.GetPath(), Name: entry.GetName(), Size: int64(entry.GetSizeBytes()), Mode: fileMode(entry.GetMode()),
		UID: int(entry.GetUid()), GID: int(entry.GetGid()), SymlinkTarget: entry.GetSymlinkTarget(),
	}
	if entry.GetModifiedAt() != nil {
		info.ModTime = entry.GetModifiedAt().AsTime()
	}
	switch entry.GetType() {
	case ctrlv1.EntryType_ENTRY_TYPE_FILE:
		info.Type = FileTypeFile
	case ctrlv1.EntryType_ENTRY_TYPE_DIRECTORY:
		info.Type = FileTypeDirectory
	case ctrlv1.EntryType_ENTRY_TYPE_SYMLINK:
		info.Type = FileTypeSymlink
	default:
		info.Type = FileTypeOther
	}
	return info
}

func fileEventType(event ctrlv1.FilesystemEventType) FileEventType {
	return FileEventType(strings.ToLower(strings.TrimPrefix(event.String(), "FILESYSTEM_EVENT_TYPE_")))
}

// The special permission bits have other places in Go than in Linux.
var specialModes = map[uint32]fs.FileMode{0o4000: fs.ModeSetuid, 0o2000: fs.ModeSetgid, 0o1000: fs.ModeSticky}

func unixMode(mode fs.FileMode) uint32 {
	out := uint32(mode.Perm())
	for bit, special := range specialModes {
		if mode&special != 0 {
			out |= bit
		}
	}
	return out
}

func fileMode(mode uint32) fs.FileMode {
	out := fs.FileMode(mode) & fs.ModePerm
	for bit, special := range specialModes {
		if mode&bit != 0 {
			out |= special
		}
	}
	return out
}

// sendWith sends one request with the credential of a session.
func (c *Client) sendWith(req *http.Request, credential string) (*http.Response, error) {
	req.Header.Set("Authorization", "Bearer "+credential)
	req.Header.Set("User-Agent", c.userAgent)
	response, err := c.stream.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err // the address says nothing to the reader
		}
		return nil, connectionError(req.Context(), err)
	}
	return response, nil
}

// exchange is sendWith for a request that has to succeed. Any other answer
// becomes an error.
func (c *Client) exchange(req *http.Request, credential string) (*http.Response, error) {
	response, err := c.sendWith(req, credential)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		defer response.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
		return nil, fileError(response, body)
	}
	return response, nil
}
