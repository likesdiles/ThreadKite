package link

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const channelLimit = 12
const channelTTL = 2 * time.Minute

var channelMessages = map[string]string{
	"approval": "Codex 正在等待你审批",
	"question": "Codex 有问题需要你回答",
	"failed":   "Codex 本轮任务失败，请打开会话查看原因",
	"done":     "Codex 本轮任务已结束",
	"test":     "这是一条测试通知",
	"quota":    "Codex 可用额度较低，请打开设备查看",
}

type channelInfo struct {
	ID       string   `json:"id"`
	Version  string   `json:"version"`
	Name     string   `json:"name"`
	Provider string   `json:"provider"`
	Fallback bool     `json:"fallback,omitempty"`
	Enabled  bool     `json:"enabled"`
	Events   []string `json:"events"`
	Event    string   `json:"event,omitempty"`
	Result   string   `json:"result,omitempty"`
	At       int64    `json:"at,omitempty"`
	Pending  int      `json:"pending,omitempty"`
	Sending  string   `json:"sending,omitempty"`
	ResumeAt int64    `json:"resumeAt,omitempty"`
}

type channelReceiptEntry struct {
	At      int64  `json:"at"`
	Event   string `json:"event"`
	Result  string `json:"result"`
	First   string `json:"first,omitempty"`
	Elapsed int64  `json:"elapsed"`
	Skipped int    `json:"skipped,omitempty"`
}

// Even a URL, topic or chat ID can be a credential. Never serialize these
// fields back to the client. Replacements must supply a complete destination.
type destination struct {
	Target, Secret, Sender, Recipient string
}
type channelSettings struct {
	Name, Provider    string
	Enabled, Fallback bool
	Events            []string
	destination
}
type channelRecord struct {
	channelInfo
	dest destination
}
type channelResponse struct {
	HostChannels bool                  `json:"hostChannels,omitempty"`
	Channels     []channelInfo         `json:"channels"`
	Issue        string                `json:"issue,omitempty"`
	Receipts     []channelReceiptEntry `json:"receipts,omitempty"`
	TestResult   string                `json:"testResult,omitempty"`
}

type channelHub struct {
	edit      sync.Mutex
	mu        sync.Mutex
	workers   map[string]*channelWorker
	tests     map[string]time.Time
	transport http.RoundTripper
}
type channelWorker struct {
	fallback      bool
	changed       chan struct{}
	version       string
	events        []string
	ctx           context.Context
	stop          context.CancelFunc
	queue         []pendingAlert
	running       bool
	dropped       int
	sending       string
	requestThread string
	resume        time.Time
}

type pendingAlert struct {
	allowed       func() bool
	seq           int64
	requestThread string
	kind          string
	created       time.Time
	due           time.Time
	first         string
}

func (n *Notifier) records(id string) ([]channelRecord, error) {
	query := `SELECT c.id,c.version,c.settings,c.event,c.result,c.at FROM channels c
 WHERE c.scope=? AND (c.device='' OR EXISTS (SELECT 1 FROM devices d WHERE
 d.id=c.device AND d.scope=c.scope AND d.role='owner' AND d.invite=0))`
	args := []any{n.Store.channelScope}
	if id != "" {
		query += " AND c.id=?"
		args = append(args, id)
	}
	rows, err := n.Store.db.Query(query+" ORDER BY c.rowid", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []channelRecord
	for rows.Next() {
		var r channelRecord
		var raw string
		if err := rows.Scan(&r.ID, &r.Version, &raw, &r.Event, &r.Result, &r.At); err != nil {
			return nil, err
		}
		var s channelSettings
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			return nil, err
		}
		r.Fallback = s.Fallback
		r.Name, r.Provider, r.Enabled, r.Events, r.dest = s.Name, s.Provider, s.Enabled, s.Events, s.destination
		out = append(out, r)
	}
	return out, rows.Err()
}
func (n *Notifier) loadChannels() error {
	rows, err := n.records("")
	if err != nil {
		return err
	}
	h := &n.channels
	h.mu.Lock()
	defer h.mu.Unlock()
	next := map[string]*channelWorker{}
	for _, r := range rows {
		if !r.Enabled {
			continue
		}
		if w := h.workers[r.ID]; w != nil && w.version == r.Version {
			next[r.ID] = w
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		next[r.ID] = &channelWorker{ctx: ctx, stop: cancel, fallback: r.Fallback, changed: make(chan struct{}, 1), events: r.Events, version: r.Version}
	}
	for id, w := range h.workers {
		if next[id] != w {
			w.stop()
		}
	}
	h.workers = next
	return nil
}

func (n *Notifier) Channels(ctx context.Context, device Device, op string, raw json.RawMessage) (any, error) {
	if device.Role != "owner" || n.Store == nil || len(raw) > 16384 {
		return nil, Denied
	}
	var input struct {
		ID, Version, HistoryID string
		channelSettings
	}
	if json.Unmarshal(raw, &input) != nil {
		return nil, Denied
	}
	h := &n.channels
	h.edit.Lock()
	defer h.edit.Unlock()
	var active int
	if err := n.Store.db.QueryRowContext(ctx, `SELECT 1 FROM devices WHERE id=? AND scope=? AND role='owner' AND invite=0`, device.ID, n.Store.scope).Scan(&active); err != nil {
		return nil, Denied
	}
	rows, err := n.records("")
	if err != nil {
		return nil, err
	}
	var current channelRecord
	for _, r := range rows {
		if r.ID == input.ID {
			current = r
		}
	}
	fail := func(issue string) (any, error) { return channelResponse{Issue: issue}, nil }
	if op != "channels.list" && (input.ID != "" || op != "channels.save") && (current.ID == "" || current.Version != input.Version) {
		return fail("changed")
	}
	db, scope := n.Store.db, n.Store.channelScope
	out := channelResponse{Channels: []channelInfo{}, HostChannels: scope != n.Store.scope}
	switch op {
	case "channels.list":
	case "channels.delete":
		_, err = db.Exec("DELETE FROM channels WHERE id=? AND version=? AND scope=?", current.ID, current.Version, scope)
		delete(h.tests, current.ID)
	case "channels.save":
		s := input.channelSettings
		s.Name = strings.TrimSpace(s.Name)
		if s.Name == "" || utf8.RuneCountInString(s.Name) > 32 || strings.IndexFunc(s.Name, unicode.IsControl) >= 0 || len(s.Events) == 0 || len(s.Events) > 5 {
			return fail("fields")
		}
		for i, kind := range s.Events {
			if kind == "test" || channelMessages[kind] == "" || slices.Contains(s.Events[:i], kind) {
				return fail("fields")
			}
		}
		if current.ID != "" {
			if s.Provider != current.Provider {
				return fail("fields")
			}
			if s.destination == (destination{}) {
				s.destination = current.dest
			}
		} else if len(rows) >= channelLimit {
			return fail("limit")
		}
		if !s.valid() {
			return fail("destination")
		}
		b, e := json.Marshal(s)
		if e != nil {
			return nil, e
		}
		if current.ID == "" {
			creator := device.ID
			if scope != n.Store.scope {
				creator = ""
			}
			res, e := db.Exec(`INSERT INTO channels(id,scope,device,version,settings)
    SELECT ?,?,?,?,? FROM devices WHERE id=? AND scope=? AND role='owner' AND invite=0`,
				Random(12), scope, creator, Random(12), string(b), device.ID, n.Store.scope)
			if e != nil {
				return nil, e
			}
			if count, _ := res.RowsAffected(); count != 1 {
				return nil, Denied
			}
		} else {
			_, err = db.Exec(`UPDATE channels SET settings=?,version=?,event=CASE WHEN ? THEN '' ELSE event END,
     result=CASE WHEN ? THEN '' ELSE result END, at=CASE WHEN ? THEN 0 ELSE at END
     WHERE id=? AND version=? AND scope=?`, string(b), Random(12), s.destination != current.dest, s.destination != current.dest, s.destination != current.dest, current.ID, current.Version, scope)
		}
	case "channels.test":
		h.mu.Lock()
		w := h.workers[current.ID]
		waiting := w != nil && time.Now().Before(w.resume)
		h.mu.Unlock()
		if waiting {
			return fail("cooldown")
		}
		if h.tests == nil {
			h.tests = map[string]time.Time{}
		}
		if time.Since(h.tests[current.ID]) < 5*time.Second {
			return fail("wait")
		}
		h.tests[current.ID] = time.Now()
		// No lock while waiting on a remote service.
		h.edit.Unlock()
		started := time.Now()
		result, pause := n.deliverChannel(ctx, current, "test")
		h.edit.Lock()
		if pause > 0 && w != nil {
			h.mu.Lock()
			w.deferUntil(time.Now().Add(pause))
			h.mu.Unlock()
		}
		out.TestResult = result
		if !n.recordDelivery(current.ID, current.Version, channelReceiptEntry{Event: "test", Result: result, Elapsed: time.Since(started).Milliseconds()}) {
			return fail("changed")
		}
	default:
		return nil, Denied
	}
	if err != nil {
		return nil, err
	}
	if op != "channels.list" {
		if op != "channels.test" {
			if err := n.loadChannels(); err != nil {
				return nil, err
			}
		}
		rows, err = n.records("")
		if err != nil {
			return nil, err
		}
	}
	for _, r := range rows {
		h.mu.Lock()
		if w := h.workers[r.ID]; w != nil && w.version == r.Version {
			r.Pending = len(w.queue)
			r.Sending = w.sending
			if time.Now().Before(w.resume) {
				r.ResumeAt = w.resume.Unix()
			}
		}
		h.mu.Unlock()
		if r.ID == input.HistoryID {
			out.Receipts, err = n.history(ctx, r.ID)
			if err != nil {
				return nil, err
			}
		}
		out.Channels = append(out.Channels, r.channelInfo)
	}
	return out, nil
}

func (n *Notifier) history(ctx context.Context, id string) ([]channelReceiptEntry, error) {
	rows, err := n.Store.db.QueryContext(ctx, `SELECT r.event,r.result,r.first_result,r.elapsed,r.skipped,r.at
 FROM channel_receipts r JOIN channels c ON r.channel=c.id
 WHERE c.scope=? AND c.id=? ORDER BY r.seq DESC LIMIT 20`, n.Store.channelScope, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []channelReceiptEntry
	for rows.Next() {
		var item channelReceiptEntry
		if err := rows.Scan(&item.Event, &item.Result, &item.First, &item.Elapsed, &item.Skipped, &item.At); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// An insert and its summary update are one SQLite statement. Never
// attribute a late response to a replaced or revoked destination.
func (n *Notifier) recordDelivery(id, version string, item channelReceiptEntry) bool {
	res, err := n.Store.db.Exec(`INSERT INTO channel_receipts(channel,event,result,first_result,elapsed,skipped,at)
 SELECT id,?,?,?,?,?,unixepoch() FROM channels WHERE scope=? AND id=? AND version=?`,
		item.Event, item.Result, item.First, item.Elapsed, item.Skipped, n.Store.channelScope, id, version)
	if err != nil {
		return false
	}
	count, _ := res.RowsAffected()
	return count == 1
}

// The App Server event loop never waits for a remote provider.
// A paused, changed or revoked destination cannot drain a stale queue.
func (n *Notifier) enqueue(kind, thread string) {
	n.enqueueWhile(kind, thread, nil)
}

func (n *Notifier) enqueueWhile(kind, thread string, allowed func() bool) {
	preserve := kind == "finished"
	if preserve {
		kind = "done"
	}
	if kind == "test" || kind != "clear" && channelMessages[kind] == "" {
		return
	}
	h := &n.channels
	h.mu.Lock()
	defer h.mu.Unlock()
	online := n.Native.available(time.Now())
	for id, w := range h.workers {
		select {
		case w.changed <- struct{}{}:
		default:
		}
		if !preserve && thread != "" && (kind == "clear" || kind == "done" || kind == "failed") {
			w.queue = slices.DeleteFunc(w.queue, func(item pendingAlert) bool {
				if item.requestThread != thread {
					return false
				}
				n.forgetPending(id, w, item)
				return true
			})
			if w.requestThread == thread {
				w.requestThread = ""
			}
		}
		if !slices.Contains(w.events, kind) {
			continue
		}
		item := pendingAlert{kind: kind, created: time.Now(), allowed: allowed}
		if kind == "approval" || kind == "question" {
			item.requestThread = thread
			if w.fallback && online {
				item.seq = n.Native.lastRequest(thread, kind)
				// Coalesce an outstanding prompt class without pushing its
				// deadline back each time another question arrives.
				w.queue = slices.DeleteFunc(w.queue, func(old pendingAlert) bool {
					if thread == "" || old.requestThread != thread || old.kind != kind {
						return false
					}
					item.created = old.created
					n.forgetPending(id, w, old)
					return true
				})
				grace := time.Minute
				if kind == "question" {
					grace = 2 * time.Minute
				}
				item.due = item.created.Add(grace)
				if item.seq != 0 {
					if _, err := n.Store.db.Exec("INSERT OR REPLACE INTO channel_pending VALUES(?,?,?,?,?,?)", id, w.version, n.Native.epoch, item.seq, item.created.UnixMilli(), item.due.UnixMilli()); err != nil {
						item.due = time.Time{}
					}
				}
			}
		}
		if len(w.queue) >= 32 && item.kind != "done" && !slices.ContainsFunc(w.queue, func(q pendingAlert) bool { return q.kind == "done" }) {
			n.forgetPending(id, w, w.queue[0])
		}
		w.push(item)
		if !w.running {
			w.running = true
			go n.drain(id, w)
		}
	}
}

// Results must not crowd out time-sensitive approvals during a burst.
func (w *channelWorker) push(item pendingAlert) {
	firstResult := slices.IndexFunc(w.queue, func(queued pendingAlert) bool { return queued.kind == "done" })
	if len(w.queue) >= 32 {
		w.dropped++
		remove := firstResult
		if remove == -1 {
			if item.kind == "done" {
				return
			}
			remove = 0
		}
		w.queue = slices.Delete(w.queue, remove, remove+1)
	}
	if item.kind != "done" && firstResult >= 0 {
		w.queue = slices.Insert(w.queue, firstResult, item)
		return
	}
	w.queue = append(w.queue, item)
}

// A delayed question must not starve failures or other ready messages.
// Provider cooldowns still apply. TTL starts after the optional grace period.
func (w *channelWorker) next(now time.Time, online bool) (int, time.Duration) {
	index, wait := 0, time.Hour
	for i, item := range w.queue {
		ready := w.resume
		if online && item.due.After(ready) {
			ready = item.due
		}
		delay := min(ready.Sub(now), item.expires().Sub(now))
		if delay <= 0 {
			return i, 0
		}
		if delay < wait {
			index, wait = i, delay
		}
	}
	if w.fallback && online {
		wait = min(wait, 3*time.Second)
	}
	return index, wait
}

func (p pendingAlert) expires() time.Time {
	if p.due.After(p.created) {
		return p.due.Add(channelTTL)
	}
	return p.created.Add(channelTTL)
}

func (w *channelWorker) deferUntil(until time.Time) {
	if until.After(w.resume) {
		w.resume = until
	}
}

// Wait before selecting the next alert. Approvals arriving during a retry
// delay can overtake an ordinary result. No database locks while sleeping.
func (n *Notifier) drain(id string, w *channelWorker) {
	h := &n.channels
	for {
		h.mu.Lock()
		w.sending = ""
		w.requestThread = ""
		if len(w.queue) == 0 || w.ctx.Err() != nil {
			w.running = false
			h.mu.Unlock()
			return
		}
		// Evict aged entries even during a long provider cooldown. Priority
		// ordering means the oldest entry need not be first in the queue.
		now := time.Now()
		index, wait := w.next(now, w.fallback && n.Native.available(now))
		if wait > 0 {
			h.mu.Unlock()
			select {
			case <-w.ctx.Done():
				return
			case <-w.changed:
			case <-time.After(wait):
			}
			continue
		}
		item := w.queue[index]
		n.forgetPending(id, w, item)
		w.queue = slices.Delete(w.queue, index, index+1)
		w.sending = item.kind
		w.requestThread = item.requestThread
		h.mu.Unlock()

		rows, err := n.records(id)
		if err != nil {
			h.mu.Lock()
			w.dropped++
			h.mu.Unlock()
			continue
		}
		if len(rows) != 1 || rows[0].Version != w.version || !rows[0].Enabled {
			h.mu.Lock()
			if h.workers[id] == w {
				delete(h.workers, id)
			}
			h.mu.Unlock()
			w.stop()
			return
		}
		result := "expired"
		var pause time.Duration
		h.mu.Lock()
		resolved := item.requestThread != w.requestThread
		h.mu.Unlock()
		if resolved || (item.allowed != nil && !item.allowed()) {
			continue
		}
		if time.Now().Before(item.expires()) {
			result, pause = n.deliverChannel(w.ctx, rows[0], item.kind)
		}
		if w.ctx.Err() != nil {
			return
		}
		h.mu.Lock()
		if pause > 0 {
			w.deferUntil(time.Now().Add(pause))
			if item.first == "" && pause <= 15*time.Second && item.requestThread == w.requestThread {
				item.first = result
				w.push(item)
				h.mu.Unlock()
				continue
			}
		}
		dropped := w.dropped
		w.dropped = 0
		w.sending = ""
		h.mu.Unlock()
		n.recordDelivery(id, w.version, channelReceiptEntry{Event: item.kind, Result: result, First: item.first,
			Elapsed: time.Since(item.created).Milliseconds(), Skipped: dropped})
		if result != "expired" {
			select {
			case <-w.ctx.Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
		}
	}
}
