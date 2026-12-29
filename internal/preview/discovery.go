//go:build !windows

package preview

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Candidates are project-owned listening processes, not a subnet scan.
// A port still needs explicit selection and an HTTP handshake before publishing.
func Discover(ctx context.Context, root string) map[int]string {
	out := map[int]string{}
	if root == "" || root == "/" {
		return out
	}
	// A home-directory Codex project must not aggregate services running
	// inside all other workspaces and application support directories.
	home, _ := os.UserHomeDir()
	if home != "" {
		if canonical, err := filepath.EvalSymlinks(home); err == nil {
			home = canonical
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	output, _ := exec.CommandContext(ctx, "lsof", "-nP", "-a", "-u", strconv.Itoa(os.Getuid()), "-iTCP", "-sTCP:LISTEN", "-Fpn").Output()
	ports := map[string][]int{}
	var pid string
	var ids []string
	for _, l := range strings.Split(string(output), "\n") {
		if strings.HasPrefix(l, "p") {
			pid = l[1:]
			continue
		}
		if len(l) < 2 || l[0] != 'n' || pid == "" || pid == strconv.Itoa(os.Getpid()) {
			continue
		}
		host, p, e := net.SplitHostPort(l[1:])
		if e != nil || (host != "*" && host != "0.0.0.0" && host != "127.0.0.1") {
			continue
		}
		port, e := strconv.Atoi(p)
		if e != nil || port < 1024 {
			continue
		}
		if len(ports[pid]) == 0 {
			ids = append(ids, pid)
		}
		ports[pid] = append(ports[pid], port)
	}
	if len(ids) == 0 {
		return out
	}
	dirs, _ := exec.CommandContext(ctx, "lsof", "-nP", "-a", "-p", strings.Join(ids, ","), "-d", "cwd", "-Fpn").Output()
	for _, l := range strings.Split(string(dirs), "\n") {
		if strings.HasPrefix(l, "p") {
			pid = l[1:]
			continue
		}
		if !strings.HasPrefix(l, "n/") {
			continue
		}
		dir := filepath.Clean(l[1:])
		if dir == root || (root != home && strings.HasPrefix(dir, root+"/")) {
			for _, p := range ports[pid] {
				out[p] = pid
			}
		}
	}
	return out
}
