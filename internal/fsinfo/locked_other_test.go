//go:build !windows

package fsinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLockedIsAlwaysFalse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "asset.bin")
	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if Locked(path) {
		t.Error("Locked = true on a platform that replaces open files")
	}
}
