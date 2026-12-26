//go:build !windows

package platform

import (
	"fmt"
	"os"
	"syscall"
)

func Owned(_ string, info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Getuid())
}
func Private(path string, info os.FileInfo) bool {
	return info.Mode().Perm()&0077 == 0 && Owned(path, info)
}
func FileID(_ *os.File, info os.FileInfo) string {
	st := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%x-%x", st.Dev, st.Ino)
}
