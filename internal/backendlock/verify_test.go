package backendlock

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func lockFor(t *testing.T, content []byte) *Lock {
	t.Helper()
	l, err := Parse([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)
	p := l.Platforms["linux/amd64"]
	p.BinarySHA256 = hex.EncodeToString(sum[:])
	l.Platforms["linux/amd64"] = p
	return l
}

func TestVerifyFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "proton")
	if err := os.WriteFile(file, []byte("the locked executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	l := lockFor(t, []byte("the locked executable"))
	if err := l.VerifyFile("linux/amd64", file); err != nil {
		t.Fatalf("the locked file must verify: %v", err)
	}
	other := filepath.Join(dir, "other")
	if err := os.WriteFile(other, []byte("something else"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ platform, path, want string }{
		"another file":    {"linux/amd64", other, "the lock says"},
		"no such file":    {"linux/amd64", filepath.Join(dir, "absent"), "backend:"},
		"a directory":     {"linux/amd64", dir, "not a regular file"},
		"unlocked system": {"plan9/arm", file, "no entry for platform"},
	} {
		err := l.VerifyFile(c.platform, c.path)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want an error containing %q, got %v", name, c.want, err)
		}
	}
}
