package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
func response(body []byte) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body))}
}

func TestCheck(t *testing.T) {
	for _, tc := range []struct {
		current, body  string
		newer, invalid bool
	}{
		{"0.9.9", `{"tag_name":"v0.10.0"}`, true, false},
		{"v0.10.0", `{"tag_name":"v0.10.0"}`, false, false},
		{"1.0.0", `{"tag_name":"v0.10.0"}`, false, false},
		{"0.10.0-rc.1", `{"tag_name":"v0.10.0"}`, true, false},
		{"dev", `{"tag_name":"v0.10.0"}`, false, true},
		{"0.9.9", `{"tag_name":"v0.10.0","draft":true}`, false, true},
		{"0.9.9", `{"tag_name":"v0.10.0","prerelease":true}`, false, true},
		{"0.9.9", `{"tag_name":"v0.10.0-rc.2"}`, false, true},
		{"0.9.9", `{"tag_name":"v0.10.0/../other"}`, false, true},
		{"0.9.9", `{"tag_name":"v1"}`, false, true},
		{"0.9.9", `not JSON`, false, true},
	} {
		c := Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != latestURL || r.Method != "GET" {
				t.Fatalf("unexpected request %s", r.URL)
			}
			return response([]byte(tc.body)), nil
		})}
		got, err := c.Check(t.Context(), tc.current)
		if (err != nil) != tc.invalid || got.Available != tc.newer || !tc.invalid && got.Version != "0.10.0" {
			t.Errorf("%s %s: got %+v, %v", tc.current, tc.body, got, err)
		}
	}
}

func TestClaimCheck(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "kibo")
	burst := func(want int32) {
		t.Helper()
		var calls atomic.Int32
		var wg sync.WaitGroup
		for range 32 {
			wg.Go(func() {
				if ClaimCheck(dir, false) {
					calls.Add(1)
				}
			})
		}
		wg.Wait()
		if calls.Load() != want {
			t.Fatalf("%d simultaneous requests claimed, want %d", calls.Load(), want)
		}
	}
	burst(1)
	burst(0)
	path := filepath.Join(dir, ".last-update-check")
	for _, tc := range []struct {
		age  time.Duration
		want int32
	}{{23 * time.Hour, 0}, {24 * time.Hour, 1}, {-time.Hour, 1}} {
		at := time.Now().Add(-tc.age)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		burst(tc.want)
	}
	if !ClaimCheck(dir, true) || ClaimCheck(dir, false) {
		t.Fatal("manual check did not renew the interval")
	}
	if ClaimCheck(path, false) || !ClaimCheck(path, true) {
		t.Fatal("unwritable cache must disable only automatic checks")
	}
}

func archive(t *testing.T, goos, name string, body []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	if goos == "windows" {
		z := zip.NewWriter(&b)
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(body); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
	} else {
		g, err := gzip.NewWriterLevel(&b, gzip.BestSpeed)
		if err != nil {
			t.Fatal(err)
		}
		w := tar.NewWriter(g)
		if err := w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o755, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := g.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

func TestReleasePlatforms(t *testing.T) {
	for _, goos := range []string{"linux", "darwin", "windows"} {
		exe, suffix := "kibo", ".tar.gz"
		if goos == "windows" {
			exe += ".exe"
			suffix = ".zip"
		}
		for _, arch := range []string{"amd64", "arm64"} {
			name, err := archiveName("1.2.3", goos, arch)
			if err != nil || name != "kibo_1.2.3_"+goos+"_"+arch+suffix {
				t.Fatalf("archive %s, %v", name, err)
			}
		}
		var b bytes.Buffer
		if err := extract(&b, archive(t, goos, exe, []byte("test")), goos); err != nil || b.String() != "test" {
			t.Fatalf("%s: extract %q, %v", goos, b.String(), err)
		}
		if err := extract(io.Discard, archive(t, goos, "../"+exe, []byte("bad")), goos); err == nil {
			t.Fatalf("%s: accepted unexpected path", goos)
		}
	}
	if _, err := archiveName("1.2.3", "linux", "386"); err == nil {
		t.Fatal("accepted unsupported target")
	}
}

// The mock release transport must not need a live GitHub connection.
func mockRelease(t *testing.T, data []byte, sums string) Client {
	t.Helper()
	base := releasesURL + "v1.2.3/"
	name, err := archiveName("1.2.3", runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Skip(err)
	}
	if sums == "" {
		sums = fmt.Sprintf("%x  %s\n", sha256.Sum256(data), name)
	}
	return Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case base + "SHA256SUMS":
			return response([]byte(sums)), nil
		case base + name:
			return response(data), nil
		default:
			t.Fatalf("unexpected %s", req.URL)
			return nil, nil
		}
	})}
}

func TestInstallFailureLeavesExecutableIntact(t *testing.T) {
	name, err := archiveName("1.2.3", runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Skip(err)
	}
	entry := "kibo"
	if runtime.GOOS == "windows" {
		entry += ".exe"
	}
	bad := archive(t, runtime.GOOS, entry, []byte("not a Go executable"))
	line := fmt.Sprintf("%x  %s\n", sha256.Sum256(bad), name)
	for _, tc := range []struct {
		reason, sums, digest string
		data                 []byte
	}{
		{"does not list", strings.ReplaceAll(line, name, name+".bak"), "", bad},
		{"duplicate", line + line, "", bad},
		{"invalid", "abc  " + name, "", bad},
		{"digest", line, "sha256:other", bad},
		{"mismatch", line, "", []byte("corrupted")},
		{"executable", line, "", bad},
		{"stage", "", "", []byte("not an archive")},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, entry)
			if err := os.WriteFile(target, []byte("keep"), 0o755); err != nil {
				t.Fatal(err)
			}
			c := mockRelease(t, tc.data, tc.sums)
			err := c.Install(t.Context(), Release{Version: "1.2.3", Available: true, digest: tc.digest}, target)
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("err = %v", err)
			}
			got, err := os.ReadFile(target)
			entries, dirErr := os.ReadDir(dir)
			if err != nil || dirErr != nil || string(got) != "keep" || len(entries) != 1 {
				t.Fatalf("changed original or left temporary files: %q %v %v %v", got, entries, err, dirErr)
			}
		})
	}
}

func TestInstallVerifiedBinary(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a release binary")
	}
	dir := t.TempDir()
	exe := "kibo"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	target := filepath.Join(dir, exe)
	if err := os.WriteFile(target, []byte("old"), 0o750); err != nil {
		t.Fatal(err)
	}
	link := target
	if runtime.GOOS != "windows" {
		link = filepath.Join(dir, "shortcut")
		if err := os.Symlink(exe, link); err != nil {
			t.Fatal(err)
		}
	}
	binary := filepath.Join(dir, "release")
	build := exec.CommandContext(t.Context(), "go", "build", "-ldflags=-s -w -X main.version=1.2.3", "-o", binary, "../../cmd/kibo")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	c := mockRelease(t, archive(t, runtime.GOOS, exe, data), "")
	if err := c.Install(t.Context(), Release{Version: "1.2.3", Available: true}, link); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if _, err := os.Readlink(link); err != nil {
			t.Fatal("update replaced the link")
		}
		info, err := os.Stat(target)
		if err != nil || info.Mode().Perm() != 0o750 {
			t.Fatalf("permissions changed: %v %v", info, err)
		}
	}
	out, err := exec.CommandContext(t.Context(), link, "version", "-q").CombinedOutput()
	if err != nil || string(out) != "1.2.3\n" {
		t.Fatalf("new version: %s %v", out, err)
	}
}
