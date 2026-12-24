package kibotos

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/moby/patternmatcher"
	"github.com/moby/patternmatcher/ignorefile"
)

// ArchiveDir writes the tar file that a build of dir uploads, without holding
// it in memory. [BuildRequest] does this by itself; use it with
// [BuildsService.Upload] or to look at what is sent.
//
// containerfile is the path of the Containerfile inside dir. When it is empty,
// there must be a Containerfile or Dockerfile at the root. What the ignore file
// names is left out, except for the Containerfile and that file itself. It is
// the first that exists of <containerfile>.dockerignore, .containerignore and
// .dockerignore. Everything belongs to root, symbolic links stay links, and
// sockets, pipes and devices are left out.
func ArchiveDir(ctx context.Context, w io.Writer, dir fs.FS, containerfile string) error {
	containerfile, err := findContainerfile(dir, containerfile)
	if err != nil {
		return err
	}
	needed := []string{containerfile}
	var patterns []string
	ignoreFile := ""
	for _, name := range []string{containerfile + ".dockerignore", ".containerignore", ".dockerignore"} {
		file, err := dir.Open(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		patterns, err = ignorefile.ReadAll(file)
		file.Close()
		if err != nil {
			return fmt.Errorf("kibotos: read %s: %w", name, err)
		}
		ignoreFile = name
		needed = append(needed, name)
		break
	}
	ignored, err := patternmatcher.New(patterns)
	if err != nil {
		return fmt.Errorf("kibotos: %s: %w", ignoreFile, err)
	}

	a := &archive{dir: dir, tar: tar.NewWriter(contextWriter{ctx, w}), dirs: map[string]bool{".": true}}
	matches := map[string]patternmatcher.MatchInfo{} // of the directories
	err = fs.WalkDir(dir, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		skip, match, err := ignored.MatchesUsingParentResults(name, matches[path.Dir(name)])
		if err != nil {
			return fmt.Errorf("kibotos: %s: %w", ignoreFile, err)
		}
		if entry.IsDir() {
			matches[name] = match
		}
		if skip {
			for _, file := range needed {
				if name == file {
					return a.add(name)
				}
			}
			if entry.IsDir() && !ignored.Exclusions() && !contains(name, needed) {
				return fs.SkipDir
			}
			return nil // something in it may be needed all the same
		}
		return a.add(name)
	})
	if err != nil {
		return err
	}
	return a.tar.Close()
}

// findContainerfile returns the path as [fs.FS] wants it.
func findContainerfile(dir fs.FS, name string) (string, error) {
	names := []string{"Containerfile", "Dockerfile"}
	if name != "" {
		names = []string{path.Clean(name)}
	}
	for _, name := range names {
		if info, err := fs.Stat(dir, name); err == nil && !info.IsDir() {
			return name, nil
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	return "", fmt.Errorf("kibotos: there is no %s to build from: %w", strings.Join(names, " or "), fs.ErrNotExist)
}

// contains reports whether one of the files is in the directory.
func contains(dir string, files []string) bool {
	for _, file := range files {
		if strings.HasPrefix(file, dir+"/") {
			return true
		}
	}
	return false
}

// archive writes files into a tar file.
type archive struct {
	dir  fs.FS
	tar  *tar.Writer
	dirs map[string]bool // those that were written
}

// add writes a file, after the directories it is in.
func (a *archive) add(name string) error {
	if a.dirs[name] {
		return nil
	}
	if parent := path.Dir(name); !a.dirs[parent] {
		if err := a.add(parent); err != nil {
			return err
		}
	}
	info, err := fs.Lstat(a.dir, name)
	if err != nil {
		return err
	}
	target := ""
	switch {
	case info.IsDir():
		a.dirs[name] = true
	case info.Mode()&fs.ModeSymlink != 0:
		if target, err = fs.ReadLink(a.dir, name); err != nil {
			return err
		}
	case !info.Mode().IsRegular():
		return nil
	}
	header, err := tar.FileInfoHeader(info, target)
	if err != nil {
		return err
	}
	header.Name = name
	if info.IsDir() {
		header.Name += "/"
	}
	header.Uid, header.Gid, header.Uname, header.Gname = 0, 0, "", ""
	if !info.Mode().IsRegular() {
		return a.tar.WriteHeader(header)
	}
	file, err := a.dir.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := a.tar.WriteHeader(header); err != nil {
		return err
	}
	if _, err := io.CopyN(a.tar, file, header.Size); err == io.EOF {
		return fmt.Errorf("kibotos: %s became shorter while it was read", name)
	} else if err != nil {
		return err
	}
	return nil
}

// contextWriter ends with its context.
type contextWriter struct {
	ctx context.Context
	w   io.Writer
}

func (w contextWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.w.Write(p)
}
