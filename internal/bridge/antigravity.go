package bridge

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"threadline/internal/antigravity"
	"threadline/internal/codex"
	"threadline/internal/link"
	"threadline/internal/workspace"
)

type desktopThread struct {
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
	for _, g := range a.Gravity.Grants() {
		if g.Device != d.ID {
			continue
		}
		if p, ok := allowed[g.Root]; ok && codex.Root(g.Root) == g.Root {
			t := desktopThread{Reference: g.Reference(), ProjectID: p.ID, Thread: g.Thread, Name: g.Name}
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
	switch op {
	case "antigravity.approve", "antigravity.deny", "antigravity.stop":
		if !space.Control || len(p.Files) > 0 {
			return nil, link.Denied
		}
		q.Send, q.Action, q.Ticket = true, strings.TrimPrefix(op, "antigravity."), p.ID
		if !q.Valid() {
			return nil, link.Denied
		}
		if _, err := a.Gravity.Do(ctx, q); err != nil {
			return nil, link.Denied
		}
		return true, nil
	}
	if !q.Valid() || (len(p.Files) > 0 && (!q.Send || q.Start || tools == nil || tools.Root != space.Root || !a.Gravity.CanAttach(d.ID, space.Root, q.Thread))) {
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
		return snap, nil
	}
	if !q.Send || !space.Control {
		return nil, link.Denied
	}
	return a.Store.TrackOperation(d.ID, selected, p.Nonce, op, raw, func() (any, error) {
		opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 14*time.Second)
		defer cancel()
		if len(p.Files) > 0 {
			scope := workspace.TransferScope{Device: d.ID, Project: tools, Thread: "desktop:" + q.Thread}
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

// Only idle Stop hooks generate a result. Never infer completion from a
// partial model reply or replay pre-start events to a newly paired device.
func (a *App) WatchDesktop(ctx context.Context) {
	if a.Gravity.Home == "" || a.Push == nil || a.Store == nil {
		return
	}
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
