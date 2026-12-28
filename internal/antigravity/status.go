package antigravity

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

// Status is for the local management UI only. Do not expose generation keys,
// pending decisions, transcript paths, or tool inputs to the control panel.
type Rule struct {
	Device     string
	Root       string
	Mode       string
	Sessions   int
	Projects   int
	Workspaces int
	Skipped    []string `json:",omitempty"`
}
type Status struct {
	Configured bool
	UserHook   bool
	Online     bool
	Rules      []Rule
}

func (l Local) Status() Status {
	out := Status{Rules: []Rule{}}
	if !l.ready() {
		return out
	}
	path := filepath.Join(l.Home, ".gemini/config/sidecars/threadkite/sidecar.json")
	out.Configured = private(path, false)
	out.UserHook = l.UserHookInstalled()
	for _, a := range l.Policies() {
		r := Rule{Device: a.Device, Root: a.Root, Mode: a.Mode}
		if a.Root == AllProjects {
			set := l.projects(a)
			r.Skipped = set.Skipped
			roots := map[string]bool{}
			for root, key := range set.Keys {
				p := Access{Device: a.Device, Root: root, Mode: a.Mode, Key: key}
				if p.valid() && l.inherits(a.Device, root) {
					r.Projects++
					if p.Discover() && p.CanStart() && l.WorkspaceOnline(root) {
						r.Workspaces++
					}
					roots[root] = true
				}
			}
			for _, g := range l.Catalog(a.Device, roots) {
				if g.registered || g.historyKey != "" {
					r.Sessions++
				}
			}
		} else if a.Mode != "off" {
			r.Sessions = len(l.registered(a))
		}
		out.Rules = append(out.Rules, r)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 450*time.Millisecond)
	defer cancel()
	if c, e := l.dial(ctx); e == nil {
		out.Online = true
		c.Close()
	}
	return out
}

func (l Local) ValidateProject(root string) bool {
	if workspacePath(root) != root || filepath.Dir(root) == root || !filepath.IsAbs(root) {
		return false
	}
	real, err := filepath.EvalSymlinks(root)
	info, statErr := os.Stat(root)
	return err == nil && real == root && statErr == nil && info.IsDir()
}
