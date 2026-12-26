//go:build !windows

package codex

import (
	"os"
	"path/filepath"
	"syscall"
)

// On macOS F_GETLK observes Codex's exclusive writer without ever creating,
// taking, breaking or waiting on a lock. A leftover filename proves nothing.
func (c *Client) writer(id string) writerState {
	if c.writerDir == "" || !threadUUID.MatchString(id) {
		return writerUnknown
	}
	dir, err := os.Lstat(c.writerDir)
	if err != nil || !dir.IsDir() || dir.Mode().Perm()&0022 != 0 || dir.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return writerUnknown
	}
	f, err := os.OpenFile(filepath.Join(c.writerDir, id+".lock"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if os.IsNotExist(err) {
		return writerFree
	}
	if err != nil {
		return writerUnknown
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return writerUnknown
	}
	lk := syscall.Flock_t{Type: syscall.F_WRLCK}
	if syscall.FcntlFlock(f.Fd(), syscall.F_GETLK, &lk) != nil {
		return writerUnknown
	}
	switch lk.Type {
	case syscall.F_WRLCK:
		return writerHeld
	case syscall.F_UNLCK:
		return writerFree
	}
	return writerUnknown
}
