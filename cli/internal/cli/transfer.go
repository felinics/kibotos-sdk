package cli

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

// maxTransfers is how many files of a directory are copied at the same time.
const maxTransfers = 8

type uploadOptions struct {
	mode       string
	createOnly bool
}

// fileOptions returns the options for one file. An empty --mode falls back to
// mode, and 0 leaves the choice to the workspace.
func (o uploadOptions) fileOptions(mode fs.FileMode) []kibotos.FileOption {
	var opts []kibotos.FileOption
	if o.mode != "" {
		mode = fileMode(o.mode)
	}
	if o.mode != "" || mode != 0 {
		opts = append(opts, kibotos.WithMode(mode))
	}
	if o.createOnly {
		opts = append(opts, kibotos.WithCreateOnly())
	}
	return opts
}

// uploadFile copies one local file, or stdin for "-", to an exact remote path.
func (a *App) uploadFile(ctx context.Context, files *kibotos.Files, local, remote string, opts uploadOptions, mode ...fs.FileMode) error {
	var input io.Reader
	if local == "-" {
		if a.stdinIsTerminal() {
			a.printer().Statusf("Reading stdin from the terminal; press Ctrl-D to finish.")
		}
		input = a.remainingStdin()
	} else {
		file, err := os.Open(local)
		if err != nil {
			return err
		}
		defer file.Close()
		input = file
	}
	var perm fs.FileMode
	if len(mode) > 0 {
		perm = mode[0]
	}
	digest := sha256.New()
	counted := &countingReader{Reader: io.TeeReader(input, digest)}
	if err := files.Upload(ctx, remote, counted, opts.fileOptions(perm)...); err != nil {
		return err
	}
	remote, err := absoluteRemotePath(ctx, files, remote)
	if err != nil {
		return err
	}
	sum := hex.EncodeToString(digest.Sum(nil))
	p := a.printer()
	if p.IsJSON() {
		return p.JSON(struct {
			Path      string `json:"path"`
			SizeBytes int64  `json:"size_bytes"`
			SHA256    string `json:"sha256"`
		}{remote, counted.n, sum})
	}
	if p.IsQuiet() {
		return p.ID(remote)
	}
	return p.Details([]output.KV{{Key: "Path", Value: remote}, {Key: "Bytes", Value: fmt.Sprint(counted.n)}, {Key: "SHA-256", Value: sum}})
}

type countingReader struct {
	io.Reader
	n int64
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.n += int64(n)
	return n, err
}

// absoluteRemotePath names an existing file by its absolute path.
func absoluteRemotePath(ctx context.Context, files *kibotos.Files, remote string) (string, error) {
	if path.IsAbs(remote) {
		return path.Clean(remote), nil
	}
	info, err := files.Stat(ctx, remote)
	if err != nil {
		return "", err
	}
	return info.Path, nil
}

// statTarget describes what a remote path leads to. Unlike Files.Stat it
// follows a symbolic link at the end.
func statTarget(ctx context.Context, files *kibotos.Files, remote string) (*kibotos.FileInfo, error) {
	info, err := files.Stat(ctx, remote)
	for range 40 { // like the limit of Linux
		if err != nil || info.Type != kibotos.FileTypeSymlink {
			return info, err
		}
		target := info.SymlinkTarget
		if !path.IsAbs(target) {
			target = path.Join(path.Dir(info.Path), target)
		}
		info, err = files.Stat(ctx, target)
	}
	return nil, fmt.Errorf("too many levels of symbolic links in %q", remote)
}

// downloadFile copies one remote file to an exact local path, or to stdout for
// "-". rawRange is a valid --range. perm 0 stands for 0644.
func (a *App) downloadFile(ctx context.Context, files *kibotos.Files, remote, local, rawRange string, perm fs.FileMode) error {
	body, contentRange, err := openRemote(ctx, files, remote, rawRange)
	if err != nil {
		return err
	}
	defer body.Close()
	p := a.printer()
	if local == "-" {
		_, err := io.Copy(p.Out, body)
		return err
	}
	dir, err := os.OpenRoot(filepath.Dir(local))
	if err != nil {
		return err
	}
	defer dir.Close()
	written, err := saveDownload(dir, filepath.Base(local), body, perm)
	if err != nil {
		return err
	}
	if p.IsJSON() {
		return p.JSON(map[string]any{
			"path": remote, "local_path": local, "size_bytes": written, "etag": body.ETag, "content_range": contentRange,
		})
	}
	return p.ID(local)
}

// openRemote opens the part of a file that a valid --range asks for. The
// second result describes it like the Content-Range of HTTP.
func openRemote(ctx context.Context, files *kibotos.Files, remote, rawRange string) (*kibotos.File, string, error) {
	part, err := parseByteRange(rawRange)
	if err != nil {
		return nil, "", err
	}
	if part == nil {
		body, err := files.Open(ctx, remote)
		return body, "", err
	}
	start, length := part.start, int64(-1)
	switch {
	case start < 0: // the last bytes; where they start depends on the size
		file, err := files.OpenRange(ctx, remote, 0, 0)
		if err != nil {
			return nil, "", err
		}
		_ = file.Close()
		start = max(0, file.TotalSize-part.end)
	case part.end >= 0:
		length = part.end - start + 1
	}
	body, err := files.OpenRange(ctx, remote, start, length)
	if err != nil {
		return nil, "", err
	}
	contentRange := ""
	if body.Size > 0 {
		contentRange = fmt.Sprintf("bytes %d-%d/%d", start, start+body.Size-1, body.TotalSize)
	}
	return body, contentRange, nil
}

// saveDownload writes a file completely or not at all. perm 0 stands for 0644
// regardless of the umask.
func saveDownload(dir *os.Root, name string, input io.Reader, perm fs.FileMode) (int64, error) {
	exact := perm == 0
	if exact {
		perm = 0o644
	}
	temp := path.Join(path.Dir(filepath.ToSlash(name)), ".kibo-download-"+rand.Text())
	file, err := dir.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return 0, err
	}
	defer dir.Remove(temp)
	n, err := io.Copy(file, input)
	if err == nil && exact {
		err = file.Chmod(perm)
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = dir.Rename(temp, name)
	}
	return n, err
}

// treeCount counts what a copy of a directory moved.
type treeCount struct {
	mu    sync.Mutex
	files int
	bytes int64
}

func (c *treeCount) add(bytes int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.files++
	c.bytes += bytes
}

// uploadTree copies what is in the local directory into the remote one, which
// is created if it is missing.
func (a *App) uploadTree(ctx context.Context, ws *kibotos.Workspace, user, local, remote string, opts uploadOptions) error {
	type entry struct {
		name string
		mode fs.FileMode
	}
	var dirs, regular []entry
	var links []string // target and name in turn
	filled := map[string]bool{}
	source, err := os.OpenRoot(local)
	if err != nil {
		return err
	}
	defer source.Close()
	err = fs.WalkDir(source.FS(), ".", func(name string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := item.Info()
		if err != nil {
			return err
		}
		filled[path.Dir(name)] = true
		switch mode := info.Mode(); {
		case mode.IsDir():
			dirs = append(dirs, entry{name, mode.Perm() | 0o700})
		case mode.IsRegular():
			regular = append(regular, entry{name, mode.Perm()})
		case mode&fs.ModeSymlink != 0:
			target, err := source.Readlink(filepath.FromSlash(name))
			if err != nil {
				return err
			}
			links = append(links, filepath.ToSlash(target), path.Join(remote, name))
		default:
			a.printer().Warnf("skipped %s: not a regular file", name)
		}
		return nil
	})
	if err != nil {
		return err
	}
	files := workspaceFiles(ws, user)
	stop := a.printer().StartSpinner(fmt.Sprintf("Copying %d files to %s...", len(regular)+len(links)/2, remote))
	defer stop("", true)
	for _, dir := range dirs {
		// Uploading a file creates missing directories, with mode 0755.
		if dir.name != "." && dir.mode == 0o755 && filled[dir.name] {
			continue
		}
		if err := files.MkdirAll(ctx, path.Join(remote, dir.name), dir.mode); err != nil {
			return copyError(dir.name, err)
		}
	}
	count := treeCount{files: len(links) / 2}
	err = inParallel(ctx, regular, func(ctx context.Context, item entry) error {
		file, err := source.Open(filepath.FromSlash(item.name))
		if err != nil {
			return err
		}
		defer file.Close()
		counted := &countingReader{Reader: file}
		if err := files.Upload(ctx, path.Join(remote, item.name), counted, opts.fileOptions(item.mode)...); err != nil {
			return copyError(item.name, err)
		}
		count.add(counted.n)
		return nil
	})
	if err != nil {
		return err
	}
	if err := createRemoteLinks(ctx, ws, user, links); err != nil {
		return err
	}
	stop("", true)
	if remote, err = absoluteRemotePath(ctx, files, remote); err != nil {
		return err
	}
	return a.renderTree(&count, remote, local, remote)
}

// createRemoteLinks creates symbolic links. The files API of a workspace
// cannot, so this runs ln there. links holds target and name in turn.
func createRemoteLinks(ctx context.Context, ws *kibotos.Workspace, user string, links []string) error {
	const script = `while [ $# -gt 1 ]; do ln -sfn -- "$1" "$2" || exit; shift 2; done`
	for len(links) > 0 {
		n := min(len(links), 400)
		command := ws.Command("sh", append([]string{"-c", script, "sh"}, links[:n]...)...)
		command.User = user
		links = links[n:]
		_, err := command.Output(ctx)
		if exit := (*kibotos.ExitError)(nil); errors.As(err, &exit) {
			return &CLIError{ExitCode: ExitError, Code: "copy_failed",
				Message: "cannot create symbolic links in the workspace: " + strings.TrimSpace(string(exit.Stderr))}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// downloadTree copies what is in the remote directory into the local one,
// which is created if it is missing. Nothing is written outside of it.
func (a *App) downloadTree(ctx context.Context, files *kibotos.Files, remote, local string) error {
	if err := os.MkdirAll(local, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(local)
	if err != nil {
		return err
	}
	defer root.Close()
	stop := a.printer().StartSpinner(fmt.Sprintf("Copying %s to %s...", remote, local))
	defer stop("", true)

	type entry struct {
		name string
		info kibotos.FileInfo
	}
	var mu sync.Mutex
	var regular, links, skipped []entry
	for level := []string{"."}; len(level) > 0; {
		var next []string
		err := inParallel(ctx, level, func(ctx context.Context, dir string) error {
			entries, err := files.ReadDir(ctx, path.Join(remote, dir))
			if err != nil {
				return copyError(dir, err)
			}
			mu.Lock()
			defer mu.Unlock()
			for _, info := range entries {
				item := entry{path.Join(dir, path.Base(info.Path)), info}
				switch info.Type {
				case kibotos.FileTypeDirectory:
					if err := root.Mkdir(filepath.FromSlash(item.name), info.Mode.Perm()|0o700); err != nil && !errors.Is(err, fs.ErrExist) {
						return err
					}
					next = append(next, item.name)
				case kibotos.FileTypeFile:
					regular = append(regular, item)
				case kibotos.FileTypeSymlink:
					links = append(links, item)
				default:
					skipped = append(skipped, item)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		level = next
	}
	var count treeCount
	err = inParallel(ctx, regular, func(ctx context.Context, item entry) error {
		body, err := files.Open(ctx, path.Join(remote, item.name))
		if err != nil {
			return copyError(item.name, err)
		}
		defer body.Close()
		n, err := saveDownload(root, filepath.FromSlash(item.name), body, item.info.Mode.Perm()|0o400)
		if err != nil {
			return copyError(item.name, err)
		}
		count.add(n)
		return nil
	})
	if err != nil {
		return err
	}
	// Links come last, so that no file is written through one.
	stop("", true)
	for _, item := range links {
		name := filepath.FromSlash(item.name)
		if info, err := root.Lstat(name); err == nil && !info.IsDir() {
			_ = root.Remove(name)
		}
		if err := root.Symlink(item.info.SymlinkTarget, name); err != nil {
			a.printer().Warnf("skipped symbolic link %s: %v", item.name, err)
			continue
		}
		count.add(0)
	}
	for _, item := range skipped {
		a.printer().Warnf("skipped %s: not a regular file", item.name)
	}
	return a.renderTree(&count, remote, local, local)
}

func (a *App) renderTree(count *treeCount, remote, local, target string) error {
	p := a.printer()
	if p.IsJSON() {
		return p.JSON(map[string]any{"path": remote, "local_path": local, "files": count.files, "size_bytes": count.bytes})
	}
	if p.IsQuiet() {
		return p.ID(target)
	}
	return p.Details([]output.KV{{Key: "Path", Value: target}, {Key: "Files", Value: fmt.Sprint(count.files)}, {Key: "Bytes", Value: fmt.Sprint(count.bytes)}})
}

// copyError names the file of a directory that could not be copied.
func copyError(name string, err error) error {
	if name == "." {
		return err
	}
	var apiErr *kibotos.APIError
	if errors.As(err, &apiErr) {
		named := *apiErr
		named.Message = name + ": " + apiErr.Message
		return &named
	}
	return fmt.Errorf("%s: %w", name, err)
}

// inParallel calls do for all items, a few at a time. The first error ends it.
func inParallel[T any](ctx context.Context, items []T, do func(context.Context, T) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	slots := make(chan struct{}, maxTransfers)
	var running sync.WaitGroup
	for _, item := range items {
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		running.Go(func() {
			defer func() { <-slots }()
			if err := do(ctx, item); err != nil {
				cancel(err)
			}
		})
	}
	running.Wait()
	return context.Cause(ctx)
}
