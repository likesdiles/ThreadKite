package antigravity

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"path/filepath"
	"strings"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

// Antigravity passes this string through cmd.exe. Do not expand environment
// variables or accept delayed expansion from an executable's path.
func hookCommand(exe string) string {
	if !filepath.IsAbs(exe) || len(filepath.VolumeName(exe)) != 2 || strings.ContainsAny(exe, "\"%!\r\n") {
		return ""
	}
	return "@\"" + exe + "\" -antigravity-hook"
}

// file:///C:/... metadata and native paths must resolve to the same local
// volume. Keep the path's case and reject UNC or device aliases.
func workspacePath(path string) string {
	p := filepath.FromSlash(path)
	if len(p) > 3 && p[0] == '\\' && p[2] == ':' && p[3] == '\\' {
		p = p[1:]
	}
	if strings.HasPrefix(p, "~\\") {
		return p
	}
	if len(p) < 3 || p[1] != ':' || p[2] != '\\' || strings.Contains(p[2:], ":") {
		return ""
	}
	return strings.ToUpper(p[:1]) + p[1:]
}

func (l Local) pipe() (string, *windows.SID, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", nil, err
	}
	sid := u.User.Sid
	key := sha256.Sum256([]byte(sid.String() + "\x00" + l.dir()))
	return fmt.Sprintf("\\\\.\\pipe\\ThreadKite-AG-%x", key[:16]), sid, nil
}

func (l Local) listen() (net.Listener, error) {
	path, sid, err := l.pipe()
	if err != nil {
		return nil, err
	}
	// go-winio rejects remote clients and takes the first pipe instance.
	return winio.ListenPipe(path, &winio.PipeConfig{SecurityDescriptor: "O:" + sid.String() + "D:P(A;;GA;;;" + sid.String() + ")", InputBufferSize: 65536, OutputBufferSize: 65536})
}

func (l Local) dial(ctx context.Context) (net.Conn, error) {
	path, sid, err := l.pipe()
	if err != nil {
		return nil, err
	}
	c, err := winio.DialPipeContext(ctx, path)
	if err != nil {
		return nil, err
	}
	// A second user may have reserved the same pipe name before startup.
	// Verify the actual open handle before sending any data to that endpoint.
	if f, ok := c.(interface{ Fd() uintptr }); ok {
		sd, e := windows.GetSecurityInfo(windows.Handle(f.Fd()), windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
		if e == nil {
			if owner, _, e := sd.Owner(); e == nil && owner != nil && owner.Equals(sid) {
				return c, nil
			}
		}
	}
	c.Close()
	return nil, unavailable
}
