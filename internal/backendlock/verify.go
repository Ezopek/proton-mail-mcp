package backendlock

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"runtime"
)

// CurrentPlatform returns the "os/arch" key of the running program.
func CurrentPlatform() string { return runtime.GOOS + "/" + runtime.GOARCH }

// VerifyFile checks that the regular file at path is the executable the lock
// names for the platform ("" means the running platform): its SHA-256 must equal
// the lock's binary_sha256. It never runs the file.
func (l *Lock) VerifyFile(platform, path string) error {
	if platform == "" {
		platform = CurrentPlatform()
	}
	entry, ok := l.Platforms[platform]
	if !ok {
		return fmt.Errorf("backend lock: no entry for platform %s", show(platform))
	}
	f, err := os.Open(path) // #nosec G304 -- reading the executable the caller names is the purpose: it is hashed and compared with the lock
	if err != nil {
		return fmt.Errorf("backend: %w", err)
	}
	defer func() { _ = f.Close() }() // read only; nothing depends on this error
	fi, err := f.Stat()
	if err != nil {
		return fmt.Errorf("backend: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("backend: %s is not a regular file", show(path))
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("backend: %w", err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != entry.BinarySHA256 {
		return fmt.Errorf("backend: %s has sha256 %s, the lock says %s (version %s)", show(path), got, entry.BinarySHA256, l.Version)
	}
	return nil
}
