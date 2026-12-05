//go:build windows

package fsinfo

import (
	"errors"

	"golang.org/x/sys/windows"
)

// Locked reports whether an existing file cannot be replaced right now because
// another handle does not share delete access or the file itself.
func Locked(path string) bool {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	handle, err := windows.CreateFile(
		p,
		windows.GENERIC_READ|windows.DELETE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err == nil {
		_ = windows.CloseHandle(handle)
		return false
	}
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return false
	}
	return true
}
