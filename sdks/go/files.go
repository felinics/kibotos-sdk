package kibotos

import (
	"context"
	"io"
	"io/fs"
	"iter"
	"time"
)

// Files works with the files of a workspace. Paths are absolute. Errors match
// [fs.ErrNotExist], [fs.ErrExist] and [fs.ErrPermission].
type Files struct {
	ws   *Workspace
	user string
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

// File is an open file. Close it after reading.
type File struct {
	// Size is the length of the content that Read returns.
	Size int64
}

// Read implements [io.Reader].
func (f *File) Read(p []byte) (int, error) { panic(todo) }

// Close implements [io.Closer].
func (f *File) Close() error { panic(todo) }

// FileOption changes how a file is written.
type FileOption func(*fileOptions)

type fileOptions struct {
	mode       fs.FileMode
	createOnly bool
}

// WithMode sets the permissions of the file. The default is 0600.
func WithMode(mode fs.FileMode) FileOption { return func(o *fileOptions) { o.mode = mode } }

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
func (f *Files) As(user string) *Files { return &Files{ws: f.ws, user: user} }

// ReadFile returns the content of a file.
func (f *Files) ReadFile(ctx context.Context, path string) ([]byte, error) { panic(todo) }

// Open opens a file for reading, without loading it into memory. A download
// that breaks is continued, unless the file changed. ctx must live as long as
// the file is read.
func (f *Files) Open(ctx context.Context, path string) (*File, error) {
	return f.OpenRange(ctx, path, 0, -1)
}

// OpenRange opens length bytes of a file from offset on. A negative length
// reads to the end.
func (f *Files) OpenRange(ctx context.Context, path string, offset, length int64) (*File, error) {
	panic(todo)
}

// WriteFile writes data to a file and replaces what it contained. Readers see
// either the old or the new content.
func (f *Files) WriteFile(ctx context.Context, path string, data []byte, mode fs.FileMode, opts ...FileOption) error {
	panic(todo)
}

// Upload writes everything r returns to a file. Files of any size work: large
// ones are sent in parts and an upload that breaks is continued, without
// holding the file in memory.
func (f *Files) Upload(ctx context.Context, path string, r io.Reader, opts ...FileOption) error {
	panic(todo)
}

// Stat describes a file. It does not follow a symbolic link at the end of the
// path.
func (f *Files) Stat(ctx context.Context, path string) (*FileInfo, error) { panic(todo) }

// ReadDir returns the entries of a directory.
func (f *Files) ReadDir(ctx context.Context, path string) ([]FileInfo, error) {
	return f.ReadTree(ctx, path, 1)
}

// ReadTree returns the entries of a directory and of the directories in it, up
// to depth levels deep.
func (f *Files) ReadTree(ctx context.Context, path string, depth int) ([]FileInfo, error) {
	panic(todo)
}

// MkdirAll creates a directory and its missing parents.
func (f *Files) MkdirAll(ctx context.Context, path string, mode fs.FileMode) error { panic(todo) }

// Rename moves a file or directory.
func (f *Files) Rename(ctx context.Context, oldPath, newPath string) error { panic(todo) }

// Remove removes a file, or a directory with everything in it.
func (f *Files) Remove(ctx context.Context, path string) error { panic(todo) }

// Watch reports changes of the entries of a directory, not of those in
// directories below it. The watch exists when Watch returns, so no later
// change is missed. It ends with ctx, with the end of the loop or with an
// error; use the result for one loop only.
func (f *Files) Watch(ctx context.Context, path string) iter.Seq2[FileEvent, error] { panic(todo) }
