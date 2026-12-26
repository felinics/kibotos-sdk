package update

import (
	"os"
	"path/filepath"
	"time"
)

const checkInterval = 24 * time.Hour

// ClaimCheck records the attempt before any request, including one that later
// times out. The common path is a single stat, without starting a worker.
// An explicit check always proceeds, even if the marker cannot be written.
func ClaimCheck(dir string, manual bool) bool {
	path := filepath.Join(dir, ".last-update-check")
	if !manual && recent(path) {
		return false
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return manual
	}

	// Only one concurrent invocation can advance a stale timestamp. Recheck
	// after taking the lock in case a previous owner has already finished.
	lock := path + ".lock"
	if err := os.Mkdir(lock, 0o700); err != nil {
		if info, statErr := os.Lstat(lock); statErr == nil && info.IsDir() && time.Since(info.ModTime()) >= checkInterval {
			_ = os.Remove(lock)
		}
		return manual
	}
	defer os.Remove(lock)
	if !manual && recent(path) {
		return false
	}
	f, err := os.CreateTemp(dir, ".update-check-*")
	if err != nil {
		return manual
	}
	defer os.Remove(f.Name())
	if err = f.Close(); err != nil {
		return manual
	}
	return os.Rename(f.Name(), path) == nil || manual
}

func recent(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return !os.IsNotExist(err)
	}
	age := time.Since(info.ModTime())
	return age >= 0 && age < checkInterval
}
