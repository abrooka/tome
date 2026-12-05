//go:build linux

package fsinfo

import (
	"fmt"
	"os"
	"syscall"
)

func signature(_ string, fi os.FileInfo, info *Info) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	info.CTimeNS = st.Ctim.Sec*1e9 + st.Ctim.Nsec
	info.FileID = fmt.Sprintf("%x:%x", st.Dev, st.Ino)
}
