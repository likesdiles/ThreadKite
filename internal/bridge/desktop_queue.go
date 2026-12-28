package bridge

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strings"
	"sync"
	"time"

	"threadline/internal/antigravity"
	"threadline/internal/link"
)

// Queues live only in the paired host. Read and dispatch use the same
// device, canonical root, grant generation and conversation as the enqueue.
type desktopPrompt struct {
	Key       string `json:"key"`
	Text      string `json:"text"`
	Paused    bool   `json:"paused,omitempty"`
	Uncertain bool   `json:"uncertain,omitempty"`
	Locked    bool   `json:"locked,omitempty"`
}
type promptQueues struct {
	sync.Mutex
	lists map[string]*desktopQueue
}
type desktopQueue struct {
	grant                   antigravity.Grant
	query                   antigravity.Request
	turn, last              string
	revision                uint64
	deadline                time.Time
	items                   []desktopPrompt
	paused, uncertain, busy bool
}

func (a *App) queued(q antigravity.Request) []desktopPrompt {
	g, ok := a.Gravity.Controller(q)
	if !ok {
		return nil
	}
	b := &a.desktopQueue
	b.Lock()
	defer b.Unlock()
	l := b.lists[g.Reference()]
	if l == nil || l.grant != g {
		return nil
	}
	items := slices.Clone(l.items)
	for i := range items {
		items[i].Paused = l.paused
		items[i].Uncertain = l.uncertain
		items[i].Locked = l.busy
	}
	return items
}
func (a *App) changeQueue(ctx context.Context, q antigravity.Request, p request) bool {
	g, ok := a.Gravity.Controller(q)
	if !ok {
		return false
	}
	text := strings.TrimSpace(p.Input)
	if p.Name == "queue" || p.Name == "edit" {
		check := q
		check.Send = true
		check.Text = text
		check.Revision = 1
		check.Stamp = strings.Repeat("0", 32)
		if !check.Valid() {
			return false
		}
	}
	queueTurn := ""
	if p.Name == "queue" {
		snap, e := a.Gravity.Do(ctx, q)
		if e != nil || !snap.Writable || snap.Control == nil || snap.Control.Stopping || snap.Control.Turn != p.Turn || p.Turn == "" {
			return false
		}
		queueTurn = snap.Control.QueueID()
	}
	b := &a.desktopQueue
	b.Lock()
	defer b.Unlock()
	if b.lists == nil {
		b.lists = map[string]*desktopQueue{}
	}
	key := g.Reference()
	l := b.lists[key]
	if l != nil && (l.grant != g || l.busy) {
		return false
	}
	if p.Name == "queue" {
		if l == nil {
			if len(b.lists) >= 64 {
				return false
			}
			l = &desktopQueue{query: q, grant: g, turn: queueTurn, deadline: time.Now().Add(30 * time.Minute)}
			b.lists[key] = l
		}
		if l.turn != queueTurn || l.paused || len(l.items) >= 8 {
			return false
		}
		var id [16]byte
		rand.Read(id[:])
		l.items = append(l.items, desktopPrompt{Key: hex.EncodeToString(id[:]), Text: text})
		return true
	}
	if l == nil {
		return false
	}
	i := slices.IndexFunc(l.items, func(m desktopPrompt) bool { return m.Key == p.ID })
	if i < 0 {
		return false
	}
	switch p.Name {
	case "edit":
		l.items[i].Text = text
	case "first":
		item := l.items[i]
		copy(l.items[1:i+1], l.items[:i])
		l.items[0] = item
	case "remove":
		l.items = slices.Delete(l.items, i, i+1)
		if len(l.items) == 0 {
			delete(b.lists, key)
		}
	default:
		return false
	}
	return true
}

// Never infer completion from an interim model reply. After sending, bind
// remaining entries to the next turn only when its user input matches.
func (l *desktopQueue) ready(s antigravity.Snapshot) bool {
	if l.paused || l.busy || len(l.items) == 0 {
		return false
	}
	if !s.Writable || time.Now().After(l.deadline) || s.State == "failed" || s.State == "stopped" || s.State == "canceled" || (s.Control != nil && s.Control.Stopping) {
		l.paused = true
		return false
	}
	turn := s.CompletedTurn
	if s.Control != nil {
		turn = s.Control.QueueID()
	}
	if l.last != "" {
		if turn == l.turn || turn == "" || s.Revision <= l.revision {
			return false
		}
		var seen int
		for _, item := range s.Items {
			if item.Role == "user" && uint64(item.Step) >= l.revision {
				seen++
				if item.Text != l.last {
					l.paused = true
					return false
				}
			}
		}
		if seen != 1 {
			l.paused = true
			return false
		}
		l.turn = turn
		l.last = ""
	}
	if turn != l.turn {
		l.paused = true
		return false
	}
	return s.Control == nil && s.CompletedTurn == l.turn && s.State == "done"
}

func (a *App) watchQueues(ctx context.Context) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	b := &a.desktopQueue
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		b.Lock()
		var pending []*desktopQueue
		for k, l := range b.lists {
			if time.Now().After(l.deadline.Add(30 * time.Minute)) {
				delete(b.lists, k)
			} else if !l.paused {
				pending = append(pending, l)
			}
		}
		b.Unlock()
		if len(pending) == 0 {
			continue
		}
		ds, e := a.Store.Devices()
		if e != nil {
			continue
		}
		for _, l := range pending {
			if ctx.Err() != nil {
				return
			}
			g, ok := a.Gravity.Controller(l.query)
			key := l.grant.Reference()
			if !ok || g != l.grant || !a.canReview(g) || !slices.ContainsFunc(ds, func(d link.Device) bool { return d.ID == g.Device && d.Role == "owner" }) {
				b.Lock()
				if b.lists[key] == l {
					delete(b.lists, key)
				}
				b.Unlock()
				continue
			}
			s, e := a.Gravity.Do(ctx, l.query)
			b.Lock()
			if b.lists[key] != l {
				b.Unlock()
				continue
			}
			if e != nil {
				l.paused = true
				b.Unlock()
				continue
			}
			if !l.ready(s) {
				b.Unlock()
				continue
			}
			q := l.query
			q.Send, q.Text, q.Revision, q.Stamp, q.AfterTurn = true, l.items[0].Text, s.Revision, s.Stamp, l.turn
			l.busy = true
			b.Unlock()
			if a.Store.Active(q.Device) && a.canReview(g) && ctx.Err() == nil {
				_, e = a.Gravity.Do(ctx, q)
			} else {
				e = link.Denied
			}
			b.Lock()
			l.busy = false
			if e != nil {
				l.paused = true
				l.uncertain = true
			} else {
				l.last, l.revision = q.Text, q.Revision
				l.items = slices.Delete(l.items, 0, 1)
				if len(l.items) == 0 {
					delete(b.lists, key)
				}
			}
			b.Unlock()
		}
	}
}
