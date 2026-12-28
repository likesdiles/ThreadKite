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
	Device   string
	Root     string
	Mode     string
	Sessions int
}
type Status struct {
	Configured bool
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
	for _, a := range l.Accesses() {
		out.Rules = append(out.Rules, Rule{a.Device, a.Root, a.Mode, len(l.registered(a))})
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
