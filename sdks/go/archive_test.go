package kibotos

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func archiveNames(t *testing.T, dir fs.FS, containerfile string) []string {
	t.Helper()
	var out bytes.Buffer
	if err := ArchiveDir(t.Context(), &out, dir, containerfile); err != nil {
		t.Fatal(err)
	}
	var names []string
	for r := tar.NewReader(&out); ; {
		header, err := r.Next()
		if err == io.EOF {
			slices.Sort(names)
			return names
		}
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(names, header.Name) {
			t.Errorf("%s is in the archive twice", header.Name)
		}
		names = append(names, header.Name)
	}
}

func TestArchiveDirIgnores(t *testing.T) {
	files := func(names ...string) fstest.MapFS {
		out := fstest.MapFS{}
		for _, name := range names {
			name, content, _ := strings.Cut(name, "=")
			out[name] = &fstest.MapFile{Data: []byte(content), Mode: 0o644}
		}
		return out
	}
	for name, tt := range map[string]struct {
		dir           fstest.MapFS
		containerfile string
		want          string
	}{
		"everything": {files("Dockerfile", "a/b/c"), "", "Dockerfile a/ a/b/ a/b/c"},
		"Containerfile comes first": {
			files("Dockerfile", "Containerfile", "Containerfile.dockerignore=Dockerfile"), "", "Containerfile Containerfile.dockerignore",
		},
		"patterns": {
			files("Dockerfile", ".dockerignore=# comment\nnode_modules\n**/*.log\n/secret", "node_modules/x/y", "a/x.log", "a/x.txt", "secret", "a/secret"),
			"", ".dockerignore Dockerfile a/ a/secret a/x.txt",
		},
		"exception in an ignored directory": {
			files("Dockerfile", ".dockerignore=docs\n!docs/api/keep.md", "docs/a.md", "docs/api/keep.md", "docs/api/b.md"),
			"", ".dockerignore Dockerfile docs/ docs/api/ docs/api/keep.md",
		},
		"the needed files stay": {
			files("deploy/Containerfile", "deploy/x", "src", ".dockerignore=*"), "./deploy/Containerfile", ".dockerignore deploy/ deploy/Containerfile",
		},
		"own ignore file": {
			files("deploy/app", "deploy/app.dockerignore=b", ".dockerignore=a", "a", "b"), "deploy/app", ".dockerignore a deploy/ deploy/app deploy/app.dockerignore",
		},
	} {
		if got := strings.Join(archiveNames(t, tt.dir, tt.containerfile), " "); got != tt.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, tt.want)
		}
	}
}

// The SDKs for TypeScript and Python have the same test.
func TestArchiveDirIgnoreFile(t *testing.T) {
	for name, tt := range map[string]struct {
		files         map[string]string
		containerfile string
		left          string // out of the archive
	}{
		"the one of the Containerfile": {
			map[string]string{"deploy/app": "", "deploy/app.dockerignore": "a", ".containerignore": "b", ".dockerignore": "c"}, "deploy/app", "a",
		},
		"the one of the default Containerfile": {
			map[string]string{"Containerfile": "", "Dockerfile": "", "Containerfile.dockerignore": "a", "Dockerfile.dockerignore": "b", ".containerignore": "c"}, "", "a",
		},
		"the one of the default Dockerfile": {
			map[string]string{"Dockerfile": "", "Dockerfile.dockerignore": "a", ".containerignore": "b", ".dockerignore": "c"}, "", "a",
		},
		"not the one of another Containerfile": {
			map[string]string{"deploy/app": "", "Dockerfile": "", "Dockerfile.dockerignore": "a", ".containerignore": "b"}, "deploy/app", "b",
		},
		".containerignore": {map[string]string{"Dockerfile": "", ".containerignore": "b", ".dockerignore": "c"}, "", "b"},
		".dockerignore":    {map[string]string{"Dockerfile": "", ".dockerignore": "c"}, "", "c"},
		"an empty one":     {map[string]string{"Dockerfile": "", ".containerignore": "", ".dockerignore": "c"}, "", ""},
		"what the build needs": {
			map[string]string{"deploy/app": "", "deploy/app.dockerignore": "*"}, "./deploy/app", "a b c",
		},
	} {
		dir := fstest.MapFS{"a": {}, "b": {}, "c": {}}
		for file, content := range tt.files {
			dir[file] = &fstest.MapFile{Data: []byte(content)}
		}
		var want []string
		for file := range dir {
			if !slices.Contains(strings.Fields(tt.left), file) {
				want = append(want, file)
			}
		}
		slices.Sort(want)
		got := slices.DeleteFunc(archiveNames(t, dir, tt.containerfile), func(name string) bool { return strings.HasSuffix(name, "/") })
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
	}
}

func TestArchiveDirOfADirectory(t *testing.T) {
	dir, err := os.MkdirTemp("", "kibotos") // a socket needs a short path
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	content := randomBytes(100_000)
	for name, mode := range map[string]fs.FileMode{"Containerfile": 0o644, "run.sh": 0o755} {
		if err := errors.Join(os.WriteFile(filepath.Join(dir, name), content, mode), os.Chmod(filepath.Join(dir, name), mode)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../outside", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	socket, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()

	var out bytes.Buffer
	if err := ArchiveDir(t.Context(), &out, os.DirFS(dir), ""); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for r := tar.NewReader(&out); ; seen++ {
		header, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Uid != 0 || header.Gid != 0 || header.Uname != "" || header.Gname != "" {
			t.Errorf("%s belongs to %d %q", header.Name, header.Uid, header.Uname)
		}
		switch header.Name {
		case "link":
			if header.Typeflag != tar.TypeSymlink || header.Linkname != "../outside" {
				t.Errorf("link: %+v", header)
			}
		case "run.sh":
			data, err := io.ReadAll(r)
			if err != nil || header.Mode != 0o755 || !bytes.Equal(data, content) {
				t.Errorf("run.sh: mode %o, %d bytes, %v", header.Mode, len(data), err)
			}
		case "Containerfile":
		default:
			t.Errorf("%s is in the archive", header.Name)
		}
	}
	if seen != 3 {
		t.Errorf("%d entries, want 3", seen)
	}
}

func TestArchiveDirErrors(t *testing.T) {
	dir := fstest.MapFS{"Dockerfile": {}, "dir/x": {}, "bad/Dockerfile": {}, "bad/Dockerfile.dockerignore": {Data: []byte("[")}}
	for _, name := range []string{"missing", "dir", "../Dockerfile", "/Dockerfile", "bad/Dockerfile"} {
		if err := ArchiveDir(t.Context(), io.Discard, dir, name); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if err := ArchiveDir(t.Context(), io.Discard, fstest.MapFS{"x": {}}, ""); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("without a Containerfile: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := ArchiveDir(ctx, io.Discard, dir, ""); err != context.Canceled {
		t.Errorf("canceled: %v", err)
	}
}
