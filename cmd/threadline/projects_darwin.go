package main

import (
	"context"
	"golang.org/x/sys/unix"
	"path/filepath"
)

// Observe both in-place edits and atomic replacement of the owner list.
// Re-open descriptors after every change. Fall back to polling on any error.
func projectChanges(ctx context.Context, path string) <-chan bool {
	changes := make(chan bool, 1)
	go func() {
		defer close(changes)
		for ctx.Err() == nil {
			if !waitForProjectChange(ctx, path) {
				return
			}
			select {
			case changes <- true:
			default:
			}
		}
	}()
	return changes
}

func waitForProjectChange(ctx context.Context, path string) bool {
	k, err := unix.Kqueue()
	if err != nil {
		return false
	}
	defer unix.Close(k)
	unix.CloseOnExec(k)
	var watch []unix.Kevent_t
	for _, name := range []string{filepath.Dir(path), path} {
		fd, err := unix.Open(name, unix.O_EVTONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if err == unix.ENOENT && name == path {
			continue
		}
		if err != nil {
			return false
		}
		defer unix.Close(fd)
		watch = append(watch, unix.Kevent_t{Ident: uint64(fd), Filter: unix.EVFILT_VNODE, Flags: unix.EV_ADD | unix.EV_CLEAR, Fflags: unix.NOTE_WRITE | unix.NOTE_ATTRIB | unix.NOTE_DELETE | unix.NOTE_RENAME | unix.NOTE_REVOKE})
	}
	for ctx.Err() == nil {
		var event [1]unix.Kevent_t
		timeout := unix.Timespec{Sec: 12}
		n, err := unix.Kevent(k, watch, event[:], &timeout)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return false
		}
		if n > 0 {
			return event[0].Flags&unix.EV_ERROR == 0
		}
		watch = nil
	}
	return false
}
