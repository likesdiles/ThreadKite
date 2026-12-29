package bridge

import (
	"context"
	"threadline/internal/codex"
	"threadline/internal/workspace"
)

// The original list is immutable and determines the pairing scope. Only the
// local agent can publish additional folders, never a request from a phone.
func (a *App) catalog(owner bool) []Project {
	if !owner || !a.SyncProjects {
		return a.Projects
	}
	a.projectMu.RLock()
	defer a.projectMu.RUnlock()
	projects := a.withOwners
	if projects == nil {
		projects = a.Projects
	}
	if a.Unfiled != nil {
		return append(projects[:len(projects):len(projects)], *a.Unfiled)
	}
	return projects
}

type LocalFolder struct{ ID, Name, Path string }

func (a *App) SetOwnerFolders(folders []LocalFolder) {
	if !a.SyncProjects || len(a.Projects) == 0 {
		return
	}
	a.projectMu.Lock()
	old := map[string]Project{}
	for _, p := range a.withOwners {
		old[p.ID] = p
	}
	seen := map[string]bool{}
	next := append([]Project(nil), a.Projects...)
	for _, p := range next {
		seen[p.ID] = true
		delete(old, p.ID)
	}
	for _, f := range folders {
		if seen[f.ID] || len(next) >= 256 || f.Path == "" || f.Path == "/" || codex.Root(f.Path) != f.Path {
			continue
		}
		seen[f.ID] = true
		p, ok := old[f.ID]
		if !ok {
			w := a.Space
			p = Project{ID: f.ID, Space: &codex.Workspace{Root: f.Path, Client: w.Client, Control: w.Control, Shared: w.Shared, Host: w.Host, Notify: a.Push.NotifyOwners}, Tools: &workspace.Tools{Root: f.Path, Terminal: a.Tools.Terminal}}
			if a.Push != nil {
				p.Space.Native = a.Push.NativeSender(f.ID, true)
			}
		}
		p.Name = f.Name
		p.OwnerOnly = true
		next = append(next, p)
		delete(old, f.ID)
	}
	var others []*codex.Workspace
	for _, p := range next[1:] {
		others = append(others, p.Space)
	}
	if a.Unfiled != nil {
		others = append(others, a.Unfiled.Space)
	}
	a.Space.SetGroup(others)
	a.withOwners = next
	a.projectMu.Unlock()
	for _, p := range old {
		if a.Push != nil {
			a.Push.Native.RemoveProject(p.ID)
		}
		p.Tools.Close("")
		a.owners.Range(func(id, _ any) bool {
			p.Space.DropPrompts(id.(string))
			a.Preview.CloseOwner(id.(string) + ":" + p.ID)
			return true
		})
	}
}

// Recheck workspace membership after the agent has rejoined the desktop.
func (a *App) RestoreNotifications(ctx context.Context) {
	if a.Push == nil {
		return
	}
	a.Push.RestoreDeferred(ctx, func(project, thread, kind string) (bool, bool) {
		space := a.Space
		if project != "" {
			space = nil
			for _, p := range a.catalog(true) {
				if p.ID == project {
					space = p.Space
					break
				}
			}
		}
		if space == nil || !space.NoticeReady(thread) {
			return false, false
		}
		return true, space.PendingNotice(thread, kind)
	})
}
