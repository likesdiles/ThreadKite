//go:build !windows

package antigravity

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func hookCommand(exe string) string {
	return "'" + strings.ReplaceAll(exe, "'", "'\\''") + "' -antigravity-hook"
}
func workspacePath(path string) string                     { return path }
func (l Local) socket() string                             { return filepath.Join(l.dir(), "app.sock") }
func (l Local) dial(ctx context.Context) (net.Conn, error) { return l.dialAt(ctx, "") }
func (l Local) dialAt(ctx context.Context, key string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", l.socketAt(key))
}
func (l Local) socketAt(key string) string {
	if key == "" {
		return l.socket()
	}
	return filepath.Join(l.dir(), key+".sock")
}
func (l Local) listen() (net.Listener, error) { return l.listenAt("") }
func (l Local) listenAt(key string) (net.Listener, error) {
	path := l.socketAt(key)
	if st, e := os.Lstat(path); e == nil {
		if st.Mode()&os.ModeSocket == 0 {
			return nil, unavailable
		}
		c, err := net.DialTimeout("unix", path, time.Second)
		if err == nil {
			c.Close()
			return nil, errors.New("ThreadKite sidecar already running")
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return nil, err
		}
		if err = os.Remove(path); err != nil {
			return nil, err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}

	if err := os.Chmod(path, 0600); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}
