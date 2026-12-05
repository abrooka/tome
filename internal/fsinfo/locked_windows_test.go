//go:build windows

package fsinfo

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestLockedDetectsOpenWithoutDeleteSharing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "asset.bin")
	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if Locked(path) {
		t.Fatal("Locked = true before the file is opened")
	}

	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(p, windows.GENERIC_READ,
		windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = windows.CloseHandle(handle) }()

	if !Locked(path) {
		t.Error("Locked = false while another handle lacks delete sharing")
	}
}
