//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"path"
	"slices"
	"testing"
	"testing/iotest"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

func TestFiles(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), shared(t)
	files, dir := ws.Files, directory(t, ws)
	name := path.Join(dir, "new", "a b ü.txt")
	need(t, files.WriteFile(ctx, name, []byte("hello"), 0o640))
	data, err := files.ReadFile(ctx, name)
	check(t, err == nil && string(data) == "hello", "ReadFile = %q, %v", data, err)
	info, err := files.Stat(ctx, name)
	need(t, err)
	check(t, info.Size == 5 && info.Mode == 0o640 && info.Type == kibotos.FileTypeFile && !info.IsDir() && info.Name == "a b ü.txt" && info.Path == name && !info.ModTime.IsZero(),
		"Stat = %+v", info)

	err = files.WriteFile(ctx, name, nil, 0o600, kibotos.WithCreateOnly())
	check(t, errors.Is(err, fs.ErrExist), "WithCreateOnly: %v", err)
	_, err = files.ReadFile(ctx, path.Join(dir, "missing"))
	check(t, errors.Is(err, fs.ErrNotExist) && kibotos.IsNotFound(err), "a missing file: %v", err)

	need(t, files.MkdirAll(ctx, path.Join(dir, "x/y/z"), 0o700))
	need(t, files.MkdirAll(ctx, path.Join(dir, "x/y/z"), 0o700))
	check(t, files.MkdirAll(ctx, name, 0o700) != nil, "MkdirAll on a file")
	need(t, files.Rename(ctx, name, path.Join(dir, "x/moved")))
	names := func(entries []kibotos.FileInfo) (out []string) {
		for _, entry := range entries {
			rel := entry.Path[len(dir)+1:]
			out = append(out, rel)
		}
		slices.Sort(out)
		return out
	}
	entries, err := files.ReadDir(ctx, dir)
	check(t, err == nil && slices.Equal(names(entries), []string{"new", "x"}), "ReadDir = %+v, %v", entries, err)
	entries, err = files.ReadTree(ctx, dir, 3)
	check(t, err == nil && slices.Equal(names(entries), []string{"new", "x", "x/moved", "x/y", "x/y/z"}), "ReadTree = %+v, %v", entries, err)
	need(t, files.Remove(ctx, path.Join(dir, "x")))
	check(t, errors.Is(files.Remove(ctx, path.Join(dir, "x")), fs.ErrNotExist), "a second Remove")

	root := files.As("root")
	need(t, root.Upload(ctx, path.Join(dir, "root"), bytes.NewReader([]byte("x")), kibotos.WithMode(0o600)))
	info, err = files.Stat(ctx, path.Join(dir, "root"))
	check(t, err == nil && info.UID == 0 && info.Mode == 0o600, "a file of root: %+v, %v", info, err)

	err = files.WriteFile(ctx, "/etc/hosts", nil, 0o600)
	check(t, errors.Is(err, fs.ErrPermission) && kibotos.IsPermissionDenied(err), "a file of root: %v", err)

	// A relative path begins at the home directory of the account.
	relative := run + "-" + randomHex(4)
	need(t, files.WriteFile(ctx, relative, []byte("home"), 0o600))
	cleanup(t, func(ctx context.Context) error { return files.Remove(ctx, relative) })
	out, err := ws.Command("cat", relative).Output(ctx)
	check(t, err == nil && string(out) == "home", "a relative path: %q, %v", out, err)
}

func TestLargeFiles(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), shared(t)
	dir := directory(t, ws)
	content := make([]byte, 20<<20+11)
	rand.Read(content)
	for name, source := range map[string]io.Reader{
		"seekable": bytes.NewReader(content), "stream": io.MultiReader(bytes.NewReader(content)),
	} {
		file := path.Join(dir, name)
		need(t, ws.Files.Upload(ctx, file, source, kibotos.WithMode(0o640), kibotos.WithCreateOnly()))
		got, err := ws.Files.As("root").ReadFile(ctx, file)
		check(t, err == nil && bytes.Equal(got, content), "%s: read %d bytes, %v", name, len(got), err)
	}
	// An upload whose source breaks leaves nothing behind.
	broken := errors.New("the source is broken")
	err := ws.Files.Upload(ctx, path.Join(dir, "broken"), io.MultiReader(bytes.NewReader(content), iotest.ErrReader(broken)))
	check(t, errors.Is(err, broken), "an upload with a broken source: %v", err)
	_, err = ws.Files.Stat(ctx, path.Join(dir, "broken"))
	check(t, kibotos.IsNotFound(err), "after the broken upload: %v", err)

	file := path.Join(dir, "stream")
	part, err := ws.Files.OpenRange(ctx, file, 1<<20, 1000)
	need(t, err)
	defer part.Close()
	got, err := io.ReadAll(part)
	check(t, err == nil && bytes.Equal(got, content[1<<20:][:1000]) && part.Size == 1000 && part.TotalSize == int64(len(content)) && part.ETag != "",
		"a part: %d bytes, %+v, %v", len(got), part, err)
	whole, err := ws.Files.Open(ctx, file)
	need(t, err)
	defer whole.Close()
	check(t, whole.ETag == part.ETag && whole.Size == int64(len(content)), "ETags %q and %q", whole.ETag, part.ETag)
	_, err = ws.Files.OpenRange(ctx, file, int64(len(content)), -1)
	check(t, err != nil, "a range behind the end was opened")
}

func TestWatch(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), shared(t)
	dir := directory(t, ws)
	watch := ws.Files.Watch(ctx, dir)
	file := path.Join(dir, "watched")
	need(t, ws.Files.WriteFile(ctx, file, []byte("x"), 0o600))
	need(t, ws.Files.Remove(ctx, file))
	appeared := false
	for event, err := range watch {
		need(t, err)
		check(t, event.Type != "", "event %+v", event)
		if event.Path != file {
			continue // a temporary name
		}
		if event.Type == kibotos.FileEventRemove {
			break
		}
		appeared = true
	}
	check(t, appeared, "the new file was not reported")
	for _, err := range ws.Files.Watch(ctx, path.Join(dir, "missing")) {
		check(t, kibotos.IsNotFound(err), "watching a missing directory: %v", err)
	}
}
