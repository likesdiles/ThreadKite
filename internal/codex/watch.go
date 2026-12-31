package codex

import (
	"context"
	"encoding/json"
	"time"
)

// Watch subscribes to tasks already loaded by the shared server, including
// tasks opened after pairing. It never starts a new task or resumes history
// from another process. An unconfirmed resume is not retried by this loop.
func (w *Workspace) Watch(ctx context.Context) {
	if !w.Control || (w.Only == "" && w.Root == "") {
		return
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	previous := map[string]*Workspace{}
	var version, account uint64
	var timeouts int
	var nextSweep time.Time
	interval := 3 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.Client.Done():
			return
		case <-w.rescan:
			interval = 3 * time.Second
			// Coalesce a close/update/start burst into a single fresh read.
			timer.Reset(90 * time.Millisecond)
			select {
			case <-ctx.Done():
				return
			case <-w.Client.Done():
				return
			case <-timer.C:
			}
		case <-timer.C:
		}
		timer.Reset(interval)
		interval = min(interval*2, 12*time.Second)
		w.groupMu.RLock()
		current := w.groupVersion
		w.groupMu.RUnlock()
		if version != current {
			// A thread previously outside the catalog may now be authorized.
			clear(previous)
			version = current
		}
		login := w.Client.accountVersion.Load()
		// Snapshot before the RPC so a thread opened after the response
		// cannot be detached by that response.
		var prior map[*Session]*Workspace
		if login != account {
			prior = make(map[*Session]*Workspace)
			for _, project := range w.projects() {
				project.mu.Lock()
				for _, s := range project.sessions {
					prior[s] = project
				}
				project.mu.Unlock()
			}
		}
		poll, cancel := context.WithTimeout(ctx, 8*time.Second)
		loaded, e := w.Client.loadedIDs(poll)
		// Only retire our own unresponsive connection. The menu will
		// reattach to the official service without stopping its work.
		if w.RecoverOnTimeout && e != nil && poll.Err() == context.DeadlineExceeded && ctx.Err() == nil {
			timeouts++
			if timeouts >= 3 {
				cancel()
				w.Client.Close()
				return
			}
		} else {
			timeouts = 0
		}
		if e == nil && login == w.Client.accountVersion.Load() {
			if login != account {
				clear(previous)
				account = login
				for s, project := range prior {
					if !loaded[s.id] {
						project.unloaded(s)
					}
				}
			}
			// The desktop may update its ID index after thread/started.
			// Revisit cached misses without rereading every unrelated thread.
			var loose *Workspace
			var indexed map[string]bool
			if len(loaded) > 0 {
				for _, p := range w.projects() {
					if p.Projectless != nil {
						loose, indexed = p, p.ProjectlessSet()
						break
					}
				}
			}
			for id := range loaded {
				if w.Client.accountVersion.Load() != login {
					break
				}
				if poll.Err() != nil || (w.Only != "" && id != w.Only) {
					continue
				}
				project, known := previous[id]
				if known && loose != nil && (project == nil && indexed[id] || project == loose && !indexed[id]) {
					delete(previous, id)
					known = false
				}
				if known {
					if project == nil {
						continue
					}
					project.mu.Lock()
					s := project.sessions[id]
					project.mu.Unlock()
					if s != nil {
						s.mu.Lock()
						await := s.awaitLoad
						s.mu.Unlock()
						if !await {
							continue
						}
					}
				} else {
					project = w
					if len(w.projects()) > 1 {
						var err error
						project, err = w.ProjectForThread(poll, id)
						// Exact directory grants take precedence. open rechecks
						// both the ID grant and the server's thread metadata.
						if err == ErrStale && indexed[id] {
							project, err = loose, nil
						}
						if err == ErrStale {
							previous[id] = nil
						}
						if err != nil {
							continue
						}
					}
				}
				// A just-started task may already be awaiting approval before it has
				// reached the disk-backed thread list. Open checks metadata and cwd first.
				_, err := project.open(poll, id, accessLoaded)
				if err == ErrStale {
					previous[id] = nil
				} else if err == nil {
					previous[id] = project
				}
			}
			for id := range previous {
				if !loaded[id] {
					delete(previous, id)
				}
			}
			if now := time.Now(); !now.Before(nextSweep) && login == w.Client.accountVersion.Load() {
				for _, project := range w.projects() {
					project.reclaim(now, loaded)
				}
				nextSweep = now.Add(time.Minute)
			}
			if w.Activity != nil && login == w.Client.accountVersion.Load() {
				w.Activity(runningCount(previous))
			}
		}
		cancel()
	}
}

func runningCount(attached map[string]*Workspace) int {
	count := 0
	for id, project := range attached {
		if project == nil {
			continue
		}
		project.mu.Lock()
		s := project.sessions[id]
		project.mu.Unlock()
		if s == nil {
			continue
		}
		s.mu.Lock()
		if s.writable && (s.running || len(s.approvals)+len(s.desktop) > 0) {
			count++
		}
		s.mu.Unlock()
	}
	return count
}

// Some versions report account/updated without a matching thread/closed.
// Only detach a previously joined, now absent session. Never load history
// or retry a write after a change of account.
func (w *Workspace) unloaded(s *Session) {
	w.gate.Lock()
	defer w.gate.Unlock()
	w.mu.Lock()
	same := w.sessions[s.id] == s
	w.mu.Unlock()
	s.mu.Lock()
	if !same || !s.writable {
		s.mu.Unlock()
		return
	}
	s.detach()
	s.invalidate()
	s.mu.Unlock()
	if w.Native != nil {
		w.Native("clear", s.id)
	}
}

// ProjectForThread only reads metadata. Never select a project by prefix,
// including when the user's home is itself a registered Codex project.
func (w *Workspace) ProjectForThread(ctx context.Context, id string) (*Workspace, error) {
	if id == "" {
		return nil, ErrStale
	}
	raw, err := w.Client.Call(ctx, "thread/read", M{"threadId": id, "includeTurns": false})
	if err != nil {
		return nil, err
	}
	var v struct{ Thread struct{ ID, Cwd string } }
	if json.Unmarshal(raw, &v) != nil || v.Thread.ID != id {
		return nil, ErrStale
	}
	root := Root(v.Thread.Cwd)
	for _, project := range w.projects() {
		if root != "" && root == project.Root {
			return project, nil
		}
	}
	return nil, ErrStale
}

func (c *Client) loadedIDs(ctx context.Context) (map[string]bool, error) {
	ids := make(map[string]bool)
	var cursor *string
	for {
		raw, err := c.Call(ctx, "thread/loaded/list", M{"cursor": cursor, "limit": 100})
		if err != nil {
			return nil, err
		}
		var page struct {
			Data       []string
			NextCursor *string
		}
		if err = json.Unmarshal(raw, &page); err != nil {
			return nil, err
		}
		for _, id := range page.Data {
			ids[id] = true
		}
		if page.NextCursor == nil || *page.NextCursor == "" {
			return ids, nil
		}
		if cursor != nil && *cursor == *page.NextCursor {
			return nil, ErrStale
		}
		cursor = page.NextCursor
	}
}
