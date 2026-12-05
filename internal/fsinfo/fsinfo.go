// Package fsinfo reads the stat signature TOME uses to decide whether a file
// must be re-hashed. The change time and file identity catch edits that
// preserve size and mtime.
package fsinfo

import (
	"os"
	"time"
)

// Info is a filesystem signature. CTimeNS is the POSIX change time or Windows
// ChangeTime, and FileID identifies the file within its volume. Both are set
// to zero when the platform or filesystem cannot provide them.
type Info struct {
	Size    int64
	Mode    uint32
	MTimeNS int64
	CTimeNS int64
	FileID  string
}

// Reliable reports whether the signature includes a change time and file id.
func (i Info) Reliable() bool {
	return i.CTimeNS > 0 && i.FileID != ""
}

// MTime returns the modification time with nanosecond precision.
func (i Info) MTime() time.Time {
	return time.Unix(0, i.MTimeNS)
}

// Stat returns the signature for path without following symlinks.
func Stat(path string) (Info, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return Info{}, err
	}

	info := Info{
		Size:    fi.Size(),
		Mode:    uint32(fi.Mode().Perm()),
		MTimeNS: fi.ModTime().UnixNano(),
	}
	signature(path, fi, &info)
	return info, nil
}
