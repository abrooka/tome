//go:build !windows

package fsinfo

// Locked always reports false: POSIX systems can replace a path while another
// process has the old file open.
func Locked(string) bool {
	return false
}
