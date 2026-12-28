package codex

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
	"threadline/internal/platform"
)

// A nonblocking shared probe conflicts with an exclusive writer even on an
// empty file. Never create, write, remove, or take over Codex's lock. The
// App Server arbitrates any race between this check and an explicit resume.
func (c *Client) writer(id string) writerState {
	if c.writerDir == "" || !threadUUID.MatchString(id) {
		return writerUnknown
	}
	dir, e := os.Lstat(c.writerDir)
	if e != nil || !dir.IsDir() || !platform.Private(c.writerDir, dir) {
		return writerUnknown
	}
	path := filepath.Join(c.writerDir, id+".lock")
	info, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return writerFree
	}
	if e != nil || !info.Mode().IsRegular() || !platform.Private(path, info) {
		return writerUnknown
	}
	name, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return writerUnknown
	}
	h, e := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if e == windows.ERROR_SHARING_VIOLATION {
		return writerHeld
	}
	if e != nil {
		return writerUnknown
	}
	defer windows.CloseHandle(h)
	var ov windows.Overlapped
	e = windows.LockFileEx(h, windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &ov)
	if e == windows.ERROR_LOCK_VIOLATION {
		return writerHeld
	}
	if e != nil || windows.UnlockFileEx(h, 0, 1, 0, &ov) != nil {
		return writerUnknown
	}
	return writerFree
}
