//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd

package fsinfo

import "os"

func signature(_ string, _ os.FileInfo, _ *Info) {}
