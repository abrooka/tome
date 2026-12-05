//go:build windows

package repo

import (
	"testing"

	"golang.org/x/sys/windows"
)

// lockFile opens path without delete sharing and returns its release.
func lockFile(t *testing.T, path string) func() {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(p, windows.GENERIC_READ,
		windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("lock %s: %v", path, err)
	}
	return func() { _ = windows.CloseHandle(handle) }
}
