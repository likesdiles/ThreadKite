package antigravity

import (
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// AllProjects is a local policy, never a path accepted by the Sidecar.
// Only a host with this paired owner can expand it into concrete roots.
const AllProjects = "*"

type projectSet struct {
	Keys    map[string]string
	Skipped []string
}

func (l Local) index(a Access) string {
	return filepath.Join(l.records(a), "projects.json")
}

func (l Local) projects(a Access) projectSet {
	var set projectSet
	path := l.index(a)
	if !private(l.records(a), true) || !private(path, false) {
		return projectSet{}
	}
	f, err := os.Open(path)
	if err != nil {
		return projectSet{}
	}
	defer f.Close()
	const limit = 4 << 20
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) > limit || json.Unmarshal(b, &set) != nil || len(set.Keys)+len(set.Skipped) > 256 {
		return projectSet{}
	}
	return set
}

func (l Local) policy(device, root string) (Access, bool) {
	a, ok := l.rule((Access{Device: device, Root: root}).filename())
	return a, ok && a.Device == device && a.Root == root
}

// A missing specific rule can inherit. An unreadable one must never turn a
// read-only override or explicit exclusion into broader access.
func (l Local) inherits(device, root string) bool {
	_, err := os.Lstat(filepath.Join(l.rules(), (Access{Device: device, Root: root}).filename()))
	return os.IsNotExist(err)
}

func (l Local) Accesses() []Access {
	var out []Access
	for _, a := range l.Policies() {
		if a.Root != AllProjects {
			if a.Mode != "off" {
				out = append(out, a)
			}
			continue
		}
		set := l.projects(a)
		for _, root := range slices.Sorted(maps.Keys(set.Keys)) {
			p := Access{automatic: true, Device: a.Device, Mode: a.Mode, Root: root, Key: set.Keys[root]}
			if p.valid() && l.inherits(a.Device, root) {
				out = append(out, p)
			}
		}
	}
	return out
}

// SyncProjects publishes a generation-specific snapshot for other processes
// (Hooks and Sidecar). A delayed sync cannot recreate a revoked policy. Roots
// that leave the host catalog lose their session keys on the next sync.
func (l Local) SyncProjects(exe string, a Access, roots []string) error {
	if a.Root != AllProjects || len(roots) > 256 || !filepath.IsAbs(exe) || hookCommand(exe) == "" {
		return unavailable
	}
	if current, ok := l.policy(a.Device, AllProjects); !ok || current != a || !private(l.records(a), true) {
		return unavailable
	}
	old := l.projects(a)
	next := projectSet{Keys: make(map[string]string)}
	for _, root := range roots {
		if !l.inherits(a.Device, root) {
			continue
		}
		p := Access{Device: a.Device, Root: root, Mode: a.Mode, Key: old.Keys[root]}
		if p.Key == "" {
			key, err := newKey()
			if err != nil {
				return err
			}
			p.Key = key
		}
		if !p.valid() || !l.ValidateProject(root) ||
			(p.Discover() && l.installHooks(root, exe, p.reviews()) != nil) ||
			os.MkdirAll(l.records(p), 0700) != nil || !private(l.records(p), true) {
			next.Skipped = append(next.Skipped, root)
			continue
		}
		next.Keys[root] = p.Key
	}
	if old.Keys != nil && maps.Equal(old.Keys, next.Keys) && slices.Equal(old.Skipped, next.Skipped) {
		return nil
	}
	return l.store(l.index(a), next)
}
