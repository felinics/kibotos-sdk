package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"debug/buildinfo"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const maxBinarySize = 128 << 20

// Install stages a verified release on the same filesystem as the executable.
// Resolve symlinks so a link on PATH remains a link.
func (c Client) Install(ctx context.Context, release Release, executable string) error {
	target, err := filepath.EvalSymlinks(executable)
	if err != nil {
		return err
	}
	original, err := os.Stat(target)
	if err != nil {
		return err
	}
	if !original.Mode().IsRegular() || original.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
		return fmt.Errorf("cannot update non-regular or privileged executable %s", target)
	}
	dir, err := os.MkdirTemp(filepath.Dir(target), ".kibo-update-*")
	if err != nil {
		return fmt.Errorf("cannot stage an update beside %s: %w", target, err)
	}
	defer os.Remove(dir)

	data, err := c.download(ctx, release)
	if err != nil {
		return err
	}
	staged := filepath.Join(dir, filepath.Base(target))
	defer os.Remove(staged)
	if err = stage(staged, data, original.Mode().Perm()); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	current, err := os.Stat(target)
	if err != nil {
		return err
	}
	if !os.SameFile(original, current) {
		return fmt.Errorf("%s changed during the update; check 'kibo version' before retrying", target)
	}
	return replace(staged, target)
}

func stage(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	err = extract(f, data, runtime.GOOS)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("stage kibo executable: %w", err)
	}

	// Check the Go main package and build target without running the download.
	info, err := buildinfo.ReadFile(path)
	if err != nil || info.Path != "github.com/"+repo+"/cli/cmd/kibo" {
		return errors.New("release does not contain a kibo executable")
	}
	var goos, arch string
	for _, s := range info.Settings {
		switch s.Key {
		case "GOOS":
			goos = s.Value
		case "GOARCH":
			arch = s.Value
		}
	}
	if goos != runtime.GOOS || arch != runtime.GOARCH {
		return errors.New("kibo executable is for a different platform")
	}
	return nil
}

// Only copy the expected regular file to the already-open destination.
// Archive names are never used as filesystem paths.
func extract(dst io.Writer, data []byte, goos string) error {
	src := bytes.NewReader(data)
	if goos == "windows" {
		z, err := zip.NewReader(src, src.Size())
		if err != nil {
			return err
		}
		for _, entry := range z.File {
			if strings.TrimPrefix(entry.Name, "./") != "kibo.exe" || !entry.Mode().IsRegular() {
				continue
			}
			r, err := entry.Open()
			if err != nil {
				return err
			}
			defer r.Close()
			return copyBinary(dst, r)
		}
	} else {
		gz, err := gzip.NewReader(src)
		if err != nil {
			return err
		}
		defer gz.Close()
		tr := tar.NewReader(io.LimitReader(gz, maxBinarySize+1<<20))
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			if strings.TrimPrefix(h.Name, "./") == "kibo" && h.Typeflag == tar.TypeReg {
				return copyBinary(dst, tr)
			}
		}
	}
	return errors.New("missing regular kibo executable in archive")
}

func copyBinary(dst io.Writer, src io.Reader) error {
	n, err := io.Copy(dst, io.LimitReader(src, maxBinarySize+1))
	if err != nil {
		return err
	}
	if n == 0 || n > maxBinarySize {
		return errors.New("invalid kibo executable size")
	}
	return nil
}

func replace(staged, target string) error {
	if runtime.GOOS != "windows" {
		return os.Rename(staged, target)
	}
	// Windows cannot overwrite a running executable. Move it aside first
	// and put it back if the second rename fails. Never delete a failed backup.
	backup := staged + ".old"
	if err := os.Rename(target, backup); err != nil {
		return err
	}
	if err := os.Rename(staged, target); err != nil {
		if restore := os.Rename(backup, target); restore != nil {
			return fmt.Errorf("install: %w; restore %s from %s: %v", err, target, backup, restore)
		}
		return err
	}
	_ = os.Remove(backup)
	return nil
}
