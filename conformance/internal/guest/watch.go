package guest

import (
	"path"
	"strings"

	"connectrpc.com/connect/v2"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
)

// watchQueue is how many events wait for a reader before the watch ends.
const watchQueue = 1024

// Watcher reports changes to the entries of one directory.
type Watcher struct {
	// Events is closed when the watch has ended; Err then tells why.
	Events    chan *ctrlv1.FilesystemEvent
	err       error
	files     *Files
	directory string // the directory itself
	requested string // the path events are reported under
	entries   bool
}

// Watch starts to watch a directory. A symbolic link to one is followed.
func (f *Files) Watch(name, user string, entries bool) (*Watcher, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, where, err := f.existing(name, user, stageWatch, true, true)
	if err != nil {
		return nil, err
	}
	as, _ := identity(user)
	switch {
	case !where.node.dir():
		return nil, Fail(connect.CodeInvalidArgument, stageWatch, at+" is not a directory")
	case !as.may(where.node, 4):
		return nil, Fail(connect.CodePermissionDenied, stageWatch, at+": permission denied")
	}
	watcher := &Watcher{Events: make(chan *ctrlv1.FilesystemEvent, watchQueue), files: f, directory: where.path, requested: at, entries: entries}
	f.watchers[watcher] = true
	return watcher, nil
}

// Close stops the watch.
func (w *Watcher) Close() {
	w.files.mu.Lock()
	defer w.files.mu.Unlock()
	w.files.unwatch(w, nil)
}

// Err is why the watch ended.
func (w *Watcher) Err() error {
	w.files.mu.Lock()
	defer w.files.mu.Unlock()
	return w.err
}

func (f *Files) unwatch(watcher *Watcher, err error) {
	if f.watchers[watcher] {
		delete(f.watchers, watcher)
		watcher.err = err
		close(watcher.Events)
	}
}

// emit reports one change to whoever watches the directory it happened in.
func (f *Files) emit(kind ctrlv1.FilesystemEventType, at string) {
	for watcher := range f.watchers {
		if watcher.directory != path.Dir(at) {
			continue
		}
		reported := path.Join(watcher.requested, path.Base(at))
		event := &ctrlv1.FilesystemEvent{Path: reported, Type: kind}
		gone := kind == ctrlv1.FilesystemEventType_FILESYSTEM_EVENT_TYPE_REMOVE || kind == ctrlv1.FilesystemEventType_FILESYSTEM_EVENT_TYPE_RENAME
		if watcher.entries && !gone {
			if where, err := f.find(at, account{}, stageWatch, false); err == nil && where.node != nil {
				event.Entry = where.node.info(reported)
			}
		}
		select {
		case watcher.Events <- event:
		default:
			f.unwatch(watcher, Fail(connect.CodeResourceExhausted, stageWatch, "too many changes wait to be read"))
		}
	}
}

// drop ends the watches of a directory that is gone and of those below it.
func (f *Files) drop(at string) {
	for watcher := range f.watchers {
		if watcher.directory == at || strings.HasPrefix(watcher.directory, at+"/") {
			f.unwatch(watcher, Fail(connect.CodeNotFound, stageWatch, watcher.requested+" is gone"))
		}
	}
}
