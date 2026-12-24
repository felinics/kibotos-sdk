package guest

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/felinics/kibotos-sdk/conformance/internal/control"
	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
)

const (
	maxPath      = 4096
	maxListDepth = 64
	maxLinks     = 40

	stageInspect = ctrlv1.FailureStage_FAILURE_STAGE_INSPECTING_FILE
	stageRead    = ctrlv1.FailureStage_FAILURE_STAGE_READING_FILE
	stageWrite   = ctrlv1.FailureStage_FAILURE_STAGE_WRITING_FILE
	stageMakeDir = ctrlv1.FailureStage_FAILURE_STAGE_CREATING_DIRECTORY
	stageMove    = ctrlv1.FailureStage_FAILURE_STAGE_MOVING_FILE
	stageRemove  = ctrlv1.FailureStage_FAILURE_STAGE_DELETING_FILE
	stageWatch   = ctrlv1.FailureStage_FAILURE_STAGE_WATCHING_DIRECTORY
)

// Files is the file system of a guest.
type Files struct {
	settings func() control.Settings
	mu       sync.Mutex
	root     *node
	used     int64 // bytes of content
	version  int64
	watchers map[*Watcher]bool
}

// node is one entry. A file's content is never changed in place, so a reader
// keeps what it opened.
type node struct {
	kind     ctrlv1.EntryType
	mode     uint32
	uid      uint32
	modified time.Time
	content  []byte
	version  int64
	link     string
	service  string // what listens on a Unix socket
	children map[string]*node
}

func (n *node) dir() bool { return n.kind == ctrlv1.EntryType_ENTRY_TYPE_DIRECTORY }

func newFiles(settings func() control.Settings) *Files {
	f := &Files{settings: settings, root: directory(0, 0o755), watchers: map[*Watcher]bool{}}
	home := f.plant("/home/"+User, directory(1000, 0o755))
	home.children["link"] = &node{kind: ctrlv1.EntryType_ENTRY_TYPE_SYMLINK, mode: 0o777, uid: 1000, modified: time.Now(), link: "/etc/hostname"}
	f.plant("/root", directory(0, 0o700))
	f.plant("/tmp", directory(0, 0o1777))
	f.plant("/workspace", directory(1000, 0o755))
	f.plant("/etc/hostname", &node{kind: ctrlv1.EntryType_ENTRY_TYPE_FILE, mode: 0o644, modified: time.Now(), content: []byte("conformance\n")})
	f.plant("/dev/null", &node{kind: ctrlv1.EntryType_ENTRY_TYPE_OTHER, mode: 0o666, modified: time.Now()})
	for _, name := range ports {
		f.plant(socketDirectory+"/"+name+".sock", &node{kind: ctrlv1.EntryType_ENTRY_TYPE_OTHER, mode: 0o600, modified: time.Now(), service: name})
	}
	return f
}

func directory(uid, mode uint32) *node {
	return &node{kind: ctrlv1.EntryType_ENTRY_TYPE_DIRECTORY, mode: mode, uid: uid, modified: time.Now(), children: map[string]*node{}}
}

// plant puts a node at a path when the file system is made.
func (f *Files) plant(at string, n *node) *node {
	dir := f.root
	names := strings.Split(strings.Trim(at, "/"), "/")
	for _, name := range names[:len(names)-1] {
		if dir.children[name] == nil {
			dir.children[name] = directory(0, 0o755)
		}
		dir = dir.children[name]
	}
	dir.children[names[len(names)-1]] = n
	return n
}

// absolute returns the cleaned absolute path a request names.
func absolute(name string, as account, rootAllowed bool) (string, error) {
	switch {
	case name == "":
		return "", invalid("path must not be empty")
	case len(name) > maxPath:
		return "", invalid("path is longer than 4096 bytes")
	case strings.ContainsRune(name, 0):
		return "", invalid("path must not contain NUL")
	}
	if !path.IsAbs(name) {
		name = path.Join(as.home, name)
	}
	name = path.Clean(name)
	if name == "/" && !rootAllowed {
		return "", invalid("path must not be /")
	}
	return name, nil
}

// place is where a path leads.
type place struct {
	path   string // with every symbolic link before the last name resolved
	parent *node
	name   string
	node   *node // nil when nothing is there
}

// find walks to a cleaned absolute path as an account. follow resolves a
// symbolic link at its end. A missing parent directory is an error of the code
// NotFound.
func (f *Files) find(at string, as account, stage ctrlv1.FailureStage, follow bool) (place, error) {
	return f.walk(at, as, stage, follow, 0)
}

func (f *Files) walk(at string, as account, stage ctrlv1.FailureStage, follow bool, links int) (place, error) {
	if at == "/" {
		return place{path: "/", parent: f.root, node: f.root}, nil
	}
	if links > maxLinks {
		return place{}, invalid("too many symbolic links")
	}
	dir, at := f.root, strings.Trim(at, "/")
	walked := "/"
	for {
		name, rest, more := strings.Cut(at, "/")
		if !as.may(dir, 1) {
			return place{}, Fail(connect.CodePermissionDenied, stage, walked+": permission denied")
		}
		child := dir.children[name]
		full := path.Join(walked, name)
		if child != nil && child.link != "" && (more || follow) {
			target := child.link
			if !path.IsAbs(target) {
				target = path.Join(walked, target)
			}
			return f.walk(path.Join(target, rest), as, stage, follow, links+1)
		}
		if !more {
			return place{path: full, parent: dir, name: name, node: child}, nil
		}
		if child == nil || !child.dir() {
			return place{}, Fail(connect.CodeNotFound, stage, full+": no such directory")
		}
		dir, walked, at = child, full, rest
	}
}

// may checks the permission bits: 4 read, 2 write, 1 search.
func (a account) may(n *node, bit uint32) bool {
	switch {
	case a.uid == 0:
		return true
	case a.uid == n.uid:
		return n.mode>>6&bit != 0
	}
	return n.mode&bit != 0
}

// makeParents creates the directories above a path that are missing.
func (f *Files) makeParents(at string, as account, stage ctrlv1.FailureStage) error {
	parent := path.Dir(at)
	if parent == "/" {
		return nil
	}
	if err := f.makeParents(parent, as, stage); err != nil {
		return err
	}
	where, err := f.find(parent, as, stage, true)
	if err != nil {
		return err
	}
	if where.node == nil {
		if !as.may(where.parent, 2) {
			return Fail(connect.CodePermissionDenied, stage, parent+": permission denied")
		}
		where.parent.children[where.name] = directory(as.uid, 0o755)
		f.emit(ctrlv1.FilesystemEventType_FILESYSTEM_EVENT_TYPE_CREATE, where.path)
	} else if !where.node.dir() {
		return Fail(connect.CodeFailedPrecondition, stage, parent+" is not a directory")
	}
	return nil
}

// File is an opened file.
type File struct {
	Path     string
	Content  []byte
	Modified time.Time
	ETag     string
}

// Open reads a regular file.
func (f *Files) Open(name, user string) (File, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	as, err := identity(user)
	if err != nil {
		return File{}, err
	}
	at, err := absolute(name, as, false)
	if err != nil {
		return File{}, err
	}
	where, err := f.find(at, as, stageRead, true)
	switch {
	case err != nil:
		return File{}, err
	case where.node == nil:
		return File{}, Fail(connect.CodeNotFound, stageRead, at+": no such file")
	case where.node.kind != ctrlv1.EntryType_ENTRY_TYPE_FILE:
		return File{}, Fail(connect.CodeInvalidArgument, stageRead, at+" is not a regular file")
	case !as.may(where.node, 4):
		return File{}, Fail(connect.CodePermissionDenied, stageRead, at+": permission denied")
	}
	return File{Path: at, Content: where.node.content, Modified: where.node.modified, ETag: fmt.Sprintf("\"v%d\"", where.node.version)}, nil
}

// Write is a file to write.
type Write struct {
	Path       string
	User       string
	Mode       uint32 // 0 selects 0600
	CreateOnly bool
	// Follow writes to where a symbolic link leads, as a shell does. Uploads
	// replace the link.
	Follow bool
}

// Check reports whether the write could succeed now, before its content is
// known, and returns the path it goes to.
func (f *Files) Check(write Write) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, _, _, err := f.prepare(write)
	return at, err
}

func (f *Files) prepare(write Write) (string, account, place, error) {
	as, err := identity(write.User)
	if err != nil {
		return "", as, place{}, err
	}
	at, err := absolute(write.Path, as, false)
	if err != nil {
		return "", as, place{}, err
	}
	where, err := f.find(at, as, stageWrite, write.Follow)
	if err != nil {
		if failure := (*Failure)(nil); errors.As(err, &failure) && failure.Code == connect.CodeNotFound {
			return at, as, place{}, nil // the parents will be created
		}
		return at, as, where, err
	}
	switch {
	case where.node != nil && where.node.dir():
		return at, as, where, Fail(connect.CodeInvalidArgument, stageWrite, at+" is a directory")
	case where.node != nil && write.CreateOnly:
		return at, as, where, Fail(connect.CodeAlreadyExists, stageWrite, at+" exists")
	case !as.may(where.parent, 2):
		return at, as, where, Fail(connect.CodePermissionDenied, stageWrite, at+": permission denied")
	}
	return at, as, where, nil
}

// Put replaces or creates a file as a whole.
func (f *Files) Put(write Write, content []byte) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, as, _, err := f.prepare(write)
	if err != nil {
		return at, err
	}
	if err := f.makeParents(at, as, stageWrite); err != nil {
		return at, err
	}
	at, as, where, err := f.prepare(write)
	if err != nil {
		return at, err
	}
	previous := int64(0)
	if where.node != nil {
		previous = int64(len(where.node.content))
	}
	if f.used-previous+int64(len(content)) > f.settings().DiskBytes {
		failure := Fail(connect.CodeResourceExhausted, stageWrite, "no space left on the file system")
		failure.Reason = ctrlv1.FailureReason_FAILURE_REASON_STORAGE_FULL
		return at, failure
	}
	f.used += int64(len(content)) - previous
	f.version++
	mode := write.Mode
	if mode == 0 {
		mode = 0o600
	}
	where.parent.children[where.name] = &node{kind: ctrlv1.EntryType_ENTRY_TYPE_FILE, mode: mode, uid: as.uid, modified: time.Now(), content: content, version: f.version}
	if where.node == nil {
		f.emit(ctrlv1.FilesystemEventType_FILESYSTEM_EVENT_TYPE_CREATE, where.path)
	}
	f.emit(ctrlv1.FilesystemEventType_FILESYSTEM_EVENT_TYPE_WRITE, where.path)
	return at, nil
}

// Stat describes an entry without following a link at its end.
func (f *Files) Stat(name, user string) (*ctrlv1.EntryInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, where, err := f.existing(name, user, stageInspect, true, false)
	if err != nil {
		return nil, err
	}
	return where.node.info(at), nil
}

// existing finds an entry that has to be there.
func (f *Files) existing(name, user string, stage ctrlv1.FailureStage, rootAllowed, follow bool) (string, place, error) {
	as, err := identity(user)
	if err != nil {
		return "", place{}, err
	}
	at, err := absolute(name, as, rootAllowed)
	if err != nil {
		return "", place{}, err
	}
	where, err := f.find(at, as, stage, follow)
	if err == nil && where.node == nil {
		err = Fail(connect.CodeNotFound, stage, at+": no such file or directory")
	}
	return at, where, err
}

// List returns the entries below a directory, sorted by path.
func (f *Files) List(name, user string, depth uint32) ([]*ctrlv1.EntryInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if depth < 1 || depth > maxListDepth {
		return nil, beyond("depth is %d, but must be 1 to %d", depth, maxListDepth)
	}
	at, where, err := f.existing(name, user, stageInspect, true, true)
	if err != nil {
		return nil, err
	}
	as, _ := identity(user)
	switch {
	case !where.node.dir():
		return nil, Fail(connect.CodeInvalidArgument, stageInspect, at+" is not a directory")
	case !as.may(where.node, 4):
		return nil, Fail(connect.CodePermissionDenied, stageInspect, at+": permission denied")
	}
	entries := []*ctrlv1.EntryInfo{}
	var visit func(string, *node, uint32)
	visit = func(at string, n *node, depth uint32) {
		for name, child := range n.children {
			entries = append(entries, child.info(path.Join(at, name)))
			if child.dir() && depth > 1 && as.may(child, 4) {
				visit(path.Join(at, name), child, depth-1)
			}
		}
	}
	visit(at, where.node, depth)
	slices.SortFunc(entries, func(a, b *ctrlv1.EntryInfo) int { return strings.Compare(a.GetPath(), b.GetPath()) })
	return entries, nil
}

// MakeDir creates a directory and the ones above it.
func (f *Files) MakeDir(name, user string, mode uint32) (*ctrlv1.EntryInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	as, err := identity(user)
	if err != nil {
		return nil, err
	}
	at, err := absolute(name, as, false)
	if err != nil {
		return nil, err
	}
	if mode == 0 {
		mode = 0o755
	}
	if mode > 0o7777 {
		return nil, invalid("mode must contain permission bits only")
	}
	if err := f.makeParents(at, as, stageMakeDir); err != nil {
		return nil, err
	}
	where, err := f.find(at, as, stageMakeDir, true)
	if err == nil && where.node == nil { // the entry itself may be a link that leads nowhere
		where, err = f.find(at, as, stageMakeDir, false)
	}
	switch {
	case err != nil:
		return nil, err
	case where.node != nil && where.node.dir():
		return nil, Fail(connect.CodeAlreadyExists, stageMakeDir, "directory already exists")
	case where.node != nil:
		return nil, Fail(connect.CodeFailedPrecondition, stageMakeDir, "path exists and is not a directory")
	case !as.may(where.parent, 2):
		return nil, Fail(connect.CodePermissionDenied, stageMakeDir, at+": permission denied")
	}
	n := directory(as.uid, mode)
	where.parent.children[where.name] = n
	f.emit(ctrlv1.FilesystemEventType_FILESYSTEM_EVENT_TYPE_CREATE, where.path)
	return n.info(at), nil
}

// Symlink makes a symbolic link. The target is kept as given and need not
// exist.
func (f *Files) Symlink(target, name, user string, replace bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	as, err := identity(user)
	if err != nil {
		return err
	}
	at, err := absolute(name, as, false)
	if err != nil {
		return err
	}
	where, err := f.find(at, as, stageWrite, false)
	switch {
	case err != nil:
		return err
	case target == "":
		return Fail(connect.CodeNotFound, stageWrite, "no such file or directory")
	case !as.may(where.parent, 2):
		return Fail(connect.CodePermissionDenied, stageWrite, "permission denied")
	case where.node != nil && (!replace || where.node.dir()):
		return Fail(connect.CodeAlreadyExists, stageWrite, "file exists")
	case where.node != nil:
		f.used -= where.node.size()
	}
	where.parent.children[where.name] = &node{kind: ctrlv1.EntryType_ENTRY_TYPE_SYMLINK, mode: 0o777, uid: as.uid, modified: time.Now(), link: target}
	f.emit(ctrlv1.FilesystemEventType_FILESYSTEM_EVENT_TYPE_CREATE, where.path)
	return nil
}

// Move renames an entry, as rename(2) does.
func (f *Files) Move(source, destination, user string) (*ctrlv1.EntryInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	as, err := identity(user)
	if err != nil {
		return nil, err
	}
	to, err := absolute(destination, as, false)
	if err != nil {
		return nil, err
	}
	at, from, err := f.existing(source, user, stageMove, false, false)
	if err != nil {
		return nil, err
	}
	if err := f.makeParents(to, as, stageMove); err != nil {
		return nil, err
	}
	into, err := f.find(to, as, stageMove, false)
	if err != nil {
		return nil, err
	}
	moved, replaced := from.node, into.node
	switch {
	case !as.may(from.parent, 2) || !as.may(into.parent, 2):
		return nil, Fail(connect.CodePermissionDenied, stageMove, "permission denied")
	case moved == replaced:
		return moved.info(to), nil
	case strings.HasPrefix(to, at+"/"):
		return nil, Fail(connect.CodeInvalidArgument, stageMove, "a directory cannot be moved into itself")
	case replaced != nil && replaced.dir() && !moved.dir():
		return nil, Fail(connect.CodeFailedPrecondition, stageMove, "destination is a directory but source is not")
	case replaced != nil && !replaced.dir() && moved.dir():
		return nil, Fail(connect.CodeFailedPrecondition, stageMove, "source is a directory but destination is not")
	case replaced != nil && len(replaced.children) > 0:
		return nil, Fail(connect.CodeFailedPrecondition, stageMove, "destination is a non-empty directory")
	}
	if replaced != nil {
		f.used -= replaced.size()
	}
	delete(from.parent.children, from.name)
	into.parent.children[into.name] = moved
	f.emit(ctrlv1.FilesystemEventType_FILESYSTEM_EVENT_TYPE_RENAME, from.path)
	f.emit(ctrlv1.FilesystemEventType_FILESYSTEM_EVENT_TYPE_CREATE, into.path)
	f.drop(from.path)
	return moved.info(to), nil
}

// Remove deletes an entry and everything below it.
func (f *Files) Remove(name, user string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, where, err := f.existing(name, user, stageRemove, false, false)
	if err != nil {
		return err
	}
	if as, _ := identity(user); !as.may(where.parent, 2) {
		return Fail(connect.CodePermissionDenied, stageRemove, at+": permission denied")
	}
	f.used -= where.node.size()
	delete(where.parent.children, where.name)
	f.emit(ctrlv1.FilesystemEventType_FILESYSTEM_EVENT_TYPE_REMOVE, where.path)
	f.drop(where.path)
	return nil
}

func (n *node) size() int64 {
	size := int64(len(n.content))
	for child := range maps.Values(n.children) {
		size += child.size()
	}
	return size
}

func (n *node) info(at string) *ctrlv1.EntryInfo {
	var target *string
	if n.link != "" {
		target = &n.link
	}
	return &ctrlv1.EntryInfo{
		Path: at, Name: path.Base(at), Type: n.kind, SizeBytes: uint64(len(n.content)), Mode: n.mode,
		ModifiedAt: timestamppb.New(n.modified), Uid: n.uid, Gid: n.uid, SymlinkTarget: target,
	}
}
