package link

import (
	"context"
	"encoding/json"
	"slices"
	"time"
)

// Only store a reference to the existing, scoped feed journal. Re-read the
// destination version, authorization and live request before sending on restart.
func (f *Feed) lastRequest(thread, kind string) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.events) - 1; i >= 0; i-- {
		e := f.events[i]
		if e.Thread != thread || e.Kind == "finished" {
			continue
		}
		if e.Kind == kind {
			return e.Seq
		}
		break
	}
	return 0
}

// A conversation may still need an answer after the last approval or vice
// versa. Cancel only the resolved class, keeping the original fallback deadline.
func (n *Notifier) retainRequest(thread string, question bool) {
	h := &n.channels
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, w := range h.workers {
		w.queue = slices.DeleteFunc(w.queue, func(item pendingAlert) bool {
			if item.requestThread != thread || (item.kind == "question") == question {
				return false
			}
			n.forgetPending(id, w, item)
			return true
		})
		select {
		case w.changed <- struct{}{}:
		default:
		}
	}
}

func (n *Notifier) forgetPending(id string, w *channelWorker, p pendingAlert) {
	if p.seq > 0 {
		n.Store.db.Exec("DELETE FROM channel_pending WHERE channel=? AND version=? AND seq=?", id, w.version, p.seq)
	}
}

// A receipt reports an OS submission, not user attention. Never let an
// acknowledgment suppress delivery. Negative results may only accelerate it.
func (n *Notifier) ReceiveNotices(d Device, raw json.RawMessage) {
	if d.Role != "owner" {
		return
	}
	var v struct {
		Epoch    string
		After    int64
		Receipts []struct {
			Seq   int64
			State string
		}
	}
	if json.Unmarshal(raw, &v) != nil || len(v.Receipts) == 0 || len(v.Receipts) > 64 {
		return
	}
	h := &n.channels
	h.mu.Lock()
	defer h.mu.Unlock()
	if v.Epoch != n.Native.epoch {
		return
	}
	for _, r := range v.Receipts {
		if r.Seq <= 0 || r.Seq > v.After || (r.State != "muted" && r.State != "failed") {
			continue
		}
		for _, w := range h.workers {
			if !w.fallback {
				continue
			}
			for i := range w.queue {
				if w.queue[i].seq == r.Seq {
					w.queue[i].due = time.Time{}
					select {
					case w.changed <- struct{}{}:
					default:
					}
				}
			}
		}
	}
}

type deferredRequest struct {
	id, version  string
	event        Event
	created, due int64
}

func (n *Notifier) deferredRequests() ([]deferredRequest, error) {
	rows, err := n.Store.db.Query(`SELECT q.channel,q.version,q.seq,q.created,q.due,e.project,e.thread,e.kind,e.restricted
 FROM channel_pending q JOIN channels c ON q.channel=c.id AND q.version=c.version
 JOIN feed_head h ON h.scope=? AND h.epoch=q.epoch
 JOIN feed_event e ON e.scope=h.scope AND e.seq=q.seq
 WHERE c.scope=? AND e.kind IN ('approval','question') AND NOT EXISTS
 (SELECT 1 FROM feed_event newer WHERE newer.scope=h.scope AND newer.seq>q.seq
 AND newer.thread=e.thread AND newer.project=e.project AND newer.kind IN ('clear','failed','done'))
 ORDER BY q.created LIMIT 384`, n.Store.scope, n.Store.channelScope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var requests []deferredRequest
	for rows.Next() {
		var q deferredRequest
		e := &q.event
		if err = rows.Scan(&q.id, &q.version, &e.Seq, &q.created, &q.due, &e.project, &e.Thread, &e.Kind, &e.ownerOnly); err != nil {
			return nil, err
		}
		requests = append(requests, q)
	}
	return requests, rows.Err()
}

// Keep unresolved work separate, so a slow project never blocks a ready one.
func (n *Notifier) RestoreDeferred(ctx context.Context, check func(string, string, string) (bool, bool)) {
	items, err := n.deferredRequests()
	if err != nil {
		return
	}
	for len(items) > 0 && ctx.Err() == nil {
		remaining := items[:0]
		for _, q := range items {
			e := q.event
			ready, pending := check(e.project, e.Thread, e.Kind)
			item := pendingAlert{seq: e.Seq, kind: e.Kind, requestThread: e.Thread, created: time.UnixMilli(q.created), due: time.UnixMilli(q.due)}
			if e.ownerOnly {
				item.allowed = func() bool {
					ready, pending := check(e.project, e.Thread, e.Kind)
					return ready && pending
				}
			}
			if !ready && time.Now().Before(item.expires()) {
				remaining = append(remaining, q)
				continue
			}
			h := &n.channels
			h.mu.Lock()
			w := h.workers[q.id]
			if w != nil && w.version == q.version && w.fallback {
				var present int
				if n.Store.db.QueryRow("SELECT 1 FROM channel_pending WHERE channel=? AND version=? AND seq=?", q.id, q.version, e.Seq).Scan(&present) == nil {
					switch {
					case !pending || time.Now().After(item.expires()):
						n.forgetPending(q.id, w, item)
					case !slices.ContainsFunc(w.queue, func(a pendingAlert) bool {
						return a.seq == e.Seq || a.requestThread == item.requestThread && a.kind == item.kind
					}):
						w.push(item)
						if !w.running {
							w.running = true
							go n.drain(q.id, w)
						} else {
							select {
							case w.changed <- struct{}{}:
							default:
							}
						}
					}
				}
			}
			h.mu.Unlock()
		}
		items = remaining
		if len(items) > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}
}
