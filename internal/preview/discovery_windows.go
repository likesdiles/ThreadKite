package preview

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	psnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/windows"
)

// Discover uses the local TCP table, without trying any connections. The
// preview transport checks the process identity again before each new dial.
func Discover(ctx context.Context, root string) map[int]string {
	ports := map[int]string{}
	if !localPreviewPath(root) || filepath.Dir(root) == root {
		return ports
	}
	project, err := os.Stat(root)
	if err != nil || !project.IsDir() {
		return ports
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return ports
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ports
	}
	profile, err := os.Stat(home)
	if err != nil {
		return ports
	}
	listeners, err := psnet.ConnectionsWithContext(ctx, "tcp4")
	if err != nil {
		return ports
	}
	owners := map[int]int32{}
	for _, l := range listeners {
		if l.Status != "LISTEN" || l.Laddr.Port < 1024 || l.Laddr.Port > 65535 || (l.Laddr.IP != "127.0.0.1" && l.Laddr.IP != "0.0.0.0") {
			continue
		}
		port := int(l.Laddr.Port)
		if other, ok := owners[port]; ok && other != l.Pid {
			owners[port] = 0 // ambiguous listener
		} else {
			owners[port] = l.Pid
		}
	}
	checked := map[int32]string{}
	for port, pid := range owners {
		if ctx.Err() != nil {
			break
		}
		if pid <= 0 || int(pid) == os.Getpid() {
			continue
		}
		if _, ok := checked[pid]; !ok {
			checked[pid] = previewProcess(ctx, pid, user.User.Sid, project, !os.SameFile(project, profile))
		}
		if checked[pid] != "" {
			ports[port] = checked[pid]
		}
	}
	return ports
}

func localPreviewPath(path string) bool {
	vol := filepath.VolumeName(path)
	if len(vol) != 2 || vol[1] != ':' || !filepath.IsAbs(path) {
		return false
	}
	p, err := windows.UTF16PtrFromString(vol + `\`)
	return err == nil && windows.GetDriveType(p) == windows.DRIVE_FIXED
}

func previewProcess(ctx context.Context, pid int32, user *windows.SID, project os.FileInfo, allowChildren bool) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var token windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token) != nil {
		return ""
	}
	defer token.Close()
	owner, err := token.GetTokenUser()
	if err != nil || !owner.User.Sid.Equals(user) {
		return ""
	}
	// Do not inspect another user's working directory. Unreadable processes
	// are never candidates, and manual port selection remains available.
	proc := process.Process{Pid: pid}
	cwd, err := proc.CwdWithContext(ctx)
	if err != nil || !localPreviewPath(cwd) {
		return ""
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil || !localPreviewPath(cwd) {
		return ""
	}
	for ctx.Err() == nil {
		dir, err := os.Stat(cwd)
		if err != nil {
			return ""
		}
		if os.SameFile(dir, project) {
			var created, exited, kernel, cpu windows.Filetime
			if windows.GetProcessTimes(h, &created, &exited, &kernel, &cpu) != nil || exited != (windows.Filetime{}) {
				return ""
			}
			return fmt.Sprintf("%d:%d", pid, created.Nanoseconds())
		}
		parent := filepath.Dir(cwd)
		if !allowChildren || parent == cwd {
			break
		}
		cwd = parent
	}
	return ""
}
