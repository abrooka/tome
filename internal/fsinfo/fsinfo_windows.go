//go:build windows

package fsinfo

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fileBasicInfo mirrors FILE_BASIC_INFO. x/sys/windows does not declare it.
type fileBasicInfo struct {
	CreationTime   windows.Filetime
	LastAccessTime windows.Filetime
	LastWriteTime  windows.Filetime
	ChangeTime     windows.Filetime
	FileAttributes uint32
	_              uint32
}

func signature(path string, _ os.FileInfo, info *Info) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	handle := windows.Handle(f.Fd())

	var basic fileBasicInfo
	err = windows.GetFileInformationByHandleEx(
		handle,
		windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&basic)),
		uint32(unsafe.Sizeof(basic)),
	)
	if err != nil {
		return
	}

	var raw windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &raw); err != nil {
		return
	}

	info.CTimeNS = basic.ChangeTime.Nanoseconds()
	info.FileID = fmt.Sprintf("%x:%08x%08x", raw.VolumeSerialNumber, raw.FileIndexHigh, raw.FileIndexLow)
}
