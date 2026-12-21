//go:build !windows

package video

import "syscall"

// Free is the disk free in dir, in bytes (-1: not known).
func Free(dir string) int64 {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize)
}
