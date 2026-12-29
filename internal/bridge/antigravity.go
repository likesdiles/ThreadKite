package bridge

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"threadline/internal/antigravity"
	"threadline/internal/codex"
	"threadline/internal/link"
	"threadline/internal/workspace"
)

type desktopThread struct {
	UpdatedAt int64  `json:"updatedAt,omitempty"`
	State     string `json:"state,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Reference string `json:"reference"`
	ProjectID string `json:"projectId"`
	Thread    string `json:"thread"`
	Name      string `json:"name"`
}

func (a *App) desktopThreads(d link.Device, projects []Project) []desktopThread {
	if d.Role != "owner" || a.Space == nil || a.Space.Only != "" || a.Space.Lab {
		return nil
	}
	if len(projects) == 0 {
		projects = []Project{{Space: a.Space}}
	}
	var out []desktopThread
	allowed := map[string]Project{}
	for _, p := range projects {
		if p.Space != nil && p.Space.Root != "" && p.Space.Only == "" && !p.Space.Lab {
			allowed[p.Space.Root] = p
		}
	}
	present := map[string]bool{}
	roots := map[string]bool{}
	for root := range allowed {
		roots[root] = true
	}
	for _, g := range a.Gravity.Catalog(d.ID, roots) {
		if g.Device != d.ID {
			continue
		}
		if p, ok := allowed[g.Root]; ok && codex.Root(g.Root) == g.Root {
			t := desktopThread{Reference: g.Reference(), ProjectID: p.ID, Thread: g.Thread, Name: g.Name}
			t.UpdatedAt, t.State = a.Gravity.Activity(g)
			if g.Independent() {
				t.Kind = "independent"
			}
			out = append(out, t)
			present[g.Root] = true
		}
	}
	for _, r := range a.Gravity.Accesses() {
		p, ok := allowed[r.Root]
		if !ok || r.Device != d.ID || codex.Root(r.Root) != r.Root {
			continue
		}
		kind, title := "waiting", "等待项目对话"
		if r.CanStart() && p.Space.Control {
			if r.Discover() && a.Gravity.WorkspaceOnline(r.Root) {
				key := "workspace:" + p.ID
				out = append(out, desktopThread{Kind: "workspace", Name: "新建项目对话", Thread: key, Reference: key, ProjectID: p.ID})
			}
			kind, title = "create", "新建独立对话"
		} else if present[r.Root] || !r.Discover() {
			continue
		}
		key := kind + ":" + p.ID
		out = append(out, desktopThread{Kind: kind, Name: title, Thread: key, Reference: key, ProjectID: p.ID})
	}
	return out
}

func (a *App) desktop(ctx context.Context, d link.Device, op string, p request, raw json.RawMessage, space *codex.Workspace, tools *workspace.Tools, selected string) (any, error) {
	if d.Role != "owner" || space == nil || space.Only != "" || space.Lab || space.Root == "" || a.Store == nil || !a.Store.Active(d.ID) {
		return nil, link.Denied
	}
	q := antigravity.Request{Device: d.ID, Root: space.Root, Thread: p.Thread, Text: p.Input, Model: p.Mode, Revision: p.Revision, Cursor: p.Cursor, Stamp: p.Stamp, Send: op == "antigravity.send" || op == "antigravity.start", Start: op == "antigravity.start"}
	if op == "antigravity.start" && p.Name == "workspace" {
		q.Workspace = true
	}
	switch op {
	case "antigravity.queue":
		q.Text = ""
		if !space.Control || len(p.Files) > 0 || !q.Valid() || p.Mode != "" || p.Cursor != "" {
			return nil, link.Denied
		}
		return a.Store.TrackOperation(d.ID, selected, p.Nonce, op, raw, func() (any, error) {
			if !a.changeQueue(ctx, q, p) {
				return nil, antigravity.NotSubmitted{}
			}
			return true, nil
		})
	case "antigravity.steer", "antigravity.approve", "antigravity.deny", "antigravity.stop":
		if !space.Control || len(p.Files) > 0 || (op != "antigravity.steer" && p.Input != "") {
			return nil, link.Denied
		}
		q.Send, q.Action, q.Ticket = true, strings.TrimPrefix(op, "antigravity."), p.ID
		if !q.Valid() {
			return nil, link.Denied
		}
		dispatch := func() (any, error) {
			if _, err := a.Gravity.Do(ctx, q); err != nil {
				return nil, link.Denied
			}
			return true, nil
		}
		if op == "antigravity.steer" {
			return a.Store.TrackOperation(d.ID, selected, p.Nonce, op, raw, dispatch)
		}
		return dispatch()
	}
	uploadThread := q.Thread
	if q.Workspace {
		uploadThread = antigravity.WorkspaceUpload
	}
	if !q.Valid() || (len(p.Files) > 0 && (!q.Send || (q.Start && !q.Workspace) || tools == nil || tools.Root != space.Root || !a.Gravity.CanAttach(d.ID, space.Root, uploadThread))) {
		return nil, link.Denied
	}
	if op == "antigravity.read" {
		snap, err := a.Gravity.Do(ctx, q)
		if err != nil {
			return nil, link.Denied
		}
		snap.Writable = snap.Writable && space.Control
		if !snap.Writable {
			snap.Control = nil
		}
		if snap.Writable && q.Cursor == "" {
			return struct {
				antigravity.Snapshot
				Queue []desktopPrompt `json:"queue,omitempty"`
			}{snap, a.queued(q)}, nil
		}
		return snap, nil
	}
	if !q.Send || !space.Control {
		return nil, link.Denied
	}
	return a.Store.TrackOperation(d.ID, selected, p.Nonce, op, raw, func() (any, error) {
		opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 14*time.Second)
		defer cancel()
		if len(p.Files) > 0 {
			scope := workspace.TransferScope{Device: d.ID, Project: tools, Thread: "desktop:" + uploadThread}
			files, err := a.uploads.Take(scope, p.Files)
			if err != nil {
				return nil, antigravity.NotSubmitted{}
			}
			paths := make([]string, 0, len(files))
			for _, f := range files {
				paths = append(paths, f.Path)
			}
			encoded, _ := json.Marshal(paths)
			q.Text = strings.TrimSpace(q.Text) + "\n\n" + antigravity.AttachmentMarker + "\n" + string(encoded)
			if !q.Valid() {
				return nil, antigravity.NotSubmitted{}
			}
		}
		result, err := a.Gravity.Do(opCtx, q)
		if err != nil {
			return nil, err
		}
		if q.Start {
			return result.Created, nil
		}
		return true, nil
	})
}

func (a *App) allowsDesktop(d link.Device, ref string) bool {
	for _, t := range a.desktopThreads(d, a.catalog(true)) {
		if strings.HasPrefix(ref, "ag-") && t.Reference == ref {
			return true
		}
	}
	return false
}

func (a *App) canReview(g antigravity.Grant) bool {
	projects := a.catalog(true)
	if len(projects) == 0 {
		projects = []Project{{Space: a.Space}}
	}
	for _, p := range projects {
		if p.Space != nil && p.Space.Root == g.Root && p.Space.Control && !p.Space.Lab && p.Space.Only == "" {
			return true
		}
	}
	return false
}

// The project host is authoritative for both the catalog and device roles.
// Never accept a project list from a client, a Hook or the Sidecar.
type desktopSync struct {
	policies []antigravity.Access
	active   []antigravity.Access
	roots    []string
	refresh  time.Time
}

func (a *App) watchDesktopProjects(ctx context.Context, exe string) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var state desktopSync
	for ctx.Err() == nil {
		policies := a.Gravity.Policies()
		if slices.ContainsFunc(policies, func(p antigravity.Access) bool { return p.Root == antigravity.AllProjects }) {
			if devices, err := a.Store.Devices(); err == nil {
				state.sync(a.Gravity, exe, policies, devices, a.desktopRoots())
			}
		} else {
			state = desktopSync{}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *desktopSync) sync(local antigravity.Local, exe string, policies []antigravity.Access, devices []link.Device, roots []string) {
	var active []antigravity.Access
	for _, p := range policies {
		if p.Root == antigravity.AllProjects && slices.ContainsFunc(devices, func(d link.Device) bool {
			return d.ID == p.Device && d.Role == "owner"
		}) {
			active = append(active, p)
		}
	}
	if slices.Equal(s.policies, policies) && slices.Equal(s.active, active) && slices.Equal(s.roots, roots) && time.Now().Before(s.refresh) {
		return
	}
	// Other hosts can use the same home directory with a separate pairing
	// scope. Only retire devices this host previously served.
	for _, old := range s.active {
		if !slices.Contains(active, old) && slices.Contains(policies, old) {
			if err := local.SyncProjects(exe, old, nil); err != nil {
				log.Print("无法清除已撤销设备的 Antigravity 自动授权")
				return
			}
		}
	}
	for _, p := range active {
		if err := local.SyncProjects(exe, p, roots); err != nil {
			log.Print("无法同步 Antigravity 项目授权，请检查本机配置")
			return
		}
	}
	*s = desktopSync{policies: policies, active: active, roots: roots, refresh: time.Now().Add(time.Minute)}
}

func (a *App) desktopRoots() []string {
	if a.Space == nil || a.Space.Lab || a.Space.Only != "" {
		return nil
	}
	projects := a.catalog(true)
	if len(projects) == 0 {
		projects = []Project{{Space: a.Space}}
	}
	var roots []string
	for _, p := range projects {
		if p.Space != nil && p.Space.Root != "" && !p.Space.Lab && p.Space.Only == "" {
			roots = append(roots, p.Space.Root)
		}
	}
	return roots
}

// Only idle Stop hooks generate a result. Never infer completion from a
// partial model reply or replay pre-start events to a newly paired device.
func (a *App) WatchDesktop(ctx context.Context) {
	if a.Gravity.Home == "" || a.Push == nil || a.Store == nil {
		return
	}
	if exe, err := os.Executable(); err == nil {
		go a.watchDesktopProjects(ctx, exe)
	}
	go a.watchQueues(ctx)
	results := a.Gravity.WatchResults(time.Now())
	tick := time.NewTicker(4 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			var owners map[string]link.Device
			results.Poll(time.Now(), func(g antigravity.Grant, state string) bool {
				if ctx.Err() != nil {
					return false
				}
				if owners == nil {
					owners = make(map[string]link.Device)
					devices, err := a.Store.Devices()
					if err != nil {
						return false
					}
					for _, d := range devices {
						if d.Role == "owner" {
							owners[d.ID] = d
						}
					}
				}
				if d, ok := owners[g.Device]; !ok || !a.allowsDesktop(d, g.Reference()) {
					return false
				}
				snap, err := a.Gravity.Do(ctx, antigravity.Request{Device: g.Device, Root: g.Root, Thread: g.Thread})
				if state == "review" {
					return err == nil && snap.Control != nil && len(snap.Control.Pending) > 0 && a.canReview(g)
				}
				return err == nil && snap.State == state
			}, func(g antigravity.Grant, state string) {
				if ctx.Err() == nil && a.Store.Active(g.Device) {
					a.Push.Native.DesktopResult(g.Device, g.Reference(), state)
				}
			})
		}
	}
}
