package link

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Each feed belongs to one pairing scope. The device acknowledges by advancing After.
type Event struct {
	Seq       int64  `json:"seq"`
	Kind      string `json:"kind"`
	Thread    string `json:"thread"`
	At        int64  `json:"at"`
	TestID    string `json:"testId,omitempty"`
	ownerOnly bool
	project   string
	device    string
	redundant bool
	recovered bool
}
type Batch struct {
	Epoch   string  `json:"epoch"`
	After   int64   `json:"after"`
	Events  []Event `json:"events"`
	Running int     `json:"running,omitempty"`
	Pending int     `json:"pending,omitempty"`
	Gap     bool    `json:"gap,omitempty"`
	Review  []int64 `json:"review,omitempty"`
}
type Feed struct {
	mu        sync.Mutex
	epoch     string
	seq       int64
	events    []Event
	wake      chan struct{}
	store     *Store
	degraded  bool
	receivers map[string]time.Time
	restored  time.Time
}

const depth = 2048

func (f *Feed) init() {
	if f.epoch == "" {
		f.epoch = Random(12)
		f.wake = make(chan struct{})
	}
}

func (f *Feed) Sender(project string, ownerOnly bool) func(string, string) {
	return func(kind, thread string) {
		f.publish(Event{Kind: kind, Thread: thread, ownerOnly: ownerOnly, project: project})
	}
}

// Desktop notices are device-specific and ephemeral. The ordinary durable
// Codex journal cannot retain a device restriction across a restart.
func (f *Feed) DesktopResult(device, reference, state string) {
	if device == "" || reference == "" {
		return
	}
	var kind string
	switch state {
	case "done":
		kind = "agDone"
	case "failed":
		kind = "agFailed"
	case "review":
		kind = "agApproval"
	case "clear":
		kind = "agClear"
	default:
		return
	}
	f.publish(Event{Kind: kind, Thread: reference, device: device, project: "desktop:" + reference, ownerOnly: true})
}

func (f *Feed) publish(e Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.init()
	f.seq++
	e.Seq = f.seq
	e.At = time.Now().UnixMilli()
	// A completion already dismisses its request. Remember this on the
	// clear itself so a page boundary cannot hide the prior completion.
	if e.Kind == "clear" {
		for i := len(f.events) - 1; i >= 0; i-- {
			prev := f.events[i]
			if prev.Thread == e.Thread && prev.project == e.project && prev.ownerOnly == e.ownerOnly {
				e.redundant = prev.Kind == "done" || prev.Kind == "failed" || prev.redundant
				break
			}
		}
	}
	if len(f.events) >= depth {
		f.events[0] = Event{}
		f.events = f.events[1:]
	}
	f.events = append(f.events, e)
	f.persist(e)
	close(f.wake)
	f.wake = make(chan struct{})
}

func (f *Feed) RemoveProject(project string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s := f.store; s != nil {
		if _, err := s.db.Exec("DELETE FROM feed_event WHERE scope=? AND restricted=1 AND project=?", s.scope, project); err != nil {
			f.degraded = true
		}
	}
	for i, v := range f.events {
		if v.ownerOnly && v.project == project {
			f.events[i].Kind = ""
		}
	}
}

// Compact only events visible to this device, before splitting them into
// pages. Otherwise a resolved request can ring while page two is in flight.
// A clear cancels requests, but should not swallow an earlier completion.
func compactNative(events []Event) []Event {
	latest := make(map[string]int)
	for i, e := range events {
		if e.Kind == "test" {
			continue
		}
		key := e.Thread
		if e.Kind == "finished" {
			key = "\x00finished:" + e.Thread
		}
		if strings.HasPrefix(e.Kind, "quota") {
			key = "\x00" + strings.TrimRight(e.Kind, "0123456789")
		}
		if prev, ok := latest[key]; ok {
			if e.Kind == "clear" && (events[prev].Kind == "done" || events[prev].Kind == "failed" || events[prev].Kind == "agDone" || events[prev].Kind == "agFailed") {
				events[i].Kind = ""
				continue
			}
			events[prev].Kind = ""
		}
		latest[key] = i
	}
	out := events[:0]
	for _, e := range events {
		if e.Kind != "" {
			out = append(out, e)
		}
	}
	return out
}

func (f *Feed) Next(ctx context.Context, d Device, op string, body json.RawMessage, allowed func(string) bool) (any, error) {
	return f.Wait(ctx, d, op, body, projectAccess(allowed), nil)
}

// A long poll can span changes to the local index. Build a fresh check
// for each batch, outside the feed lock, and share it across its events.
type NoticeAccess func(project, thread string) bool

func projectAccess(allowed func(string) bool) func() NoticeAccess {
	if allowed == nil {
		return nil
	}
	return func() NoticeAccess {
		return func(project, _ string) bool { return allowed(project) }
	}
}

// An opt-in external fallback is delayed only while a notification-capable
// owner is polling. A heartbeat is never treated as proof of delivery.
func (f *Feed) available(now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, until := range f.receivers {
		if !now.Before(until) {
			delete(f.receivers, id)
		}
	}
	return len(f.receivers) > 0
}

func (f *Feed) Wait(ctx context.Context, d Device, op string, body json.RawMessage, access func() NoticeAccess, pending func(string, string, string) bool, ready ...func(string, string) bool) (any, error) {
	if d.Role != "owner" && d.Role != "operator" {
		return nil, Denied
	}
	if op == "native.test" {
		var test struct{ TestID string }
		if len(body) > 0 && json.Unmarshal(body, &test) != nil {
			return nil, Denied
		}
		if test.TestID != "" {
			if len(test.TestID) != 24 {
				return nil, Denied
			}
			if _, err := hex.DecodeString(test.TestID); err != nil {
				return nil, Denied
			}
		}
		f.publish(Event{Kind: "test", device: d.ID, TestID: test.TestID})
		return true, nil
	}
	var q struct {
		Antigravity bool
		Epoch       string
		After       int64
		Latest      bool
		Immediate   bool
		Receiving   bool
		Idle        bool
		Seconds     int
		Separate    bool
		Review      []int64
		Receipts    []struct {
			Seq   int64
			State string
		}
	}
	if op != "native.wait" || json.Unmarshal(body, &q) != nil || q.After < 0 || len(q.Review) > 32 || len(q.Receipts) > 64 {
		return nil, Denied
	}
	// A first connection takes a baseline. Do not disclose historical events
	// to a new device. On reconnect replay unacknowledged events only.
	f.mu.Lock()
	f.init()
	seconds := 10
	if q.Idle && ctx.Value(nativeStream{}) != nil {
		seconds = 24
		switch q.Seconds {
		case 36, 48:
			seconds = q.Seconds
		}
	}
	if d.Role == "owner" && d.ID != "" {
		if f.receivers == nil {
			f.receivers = map[string]time.Time{}
		}
		if q.Receiving {
			f.receivers[d.ID] = time.Now().Add(time.Duration(max(33, seconds+9)) * time.Second)
		} else {
			delete(f.receivers, d.ID)
		}
	}
	b := Batch{Epoch: f.epoch, After: q.After, Events: []Event{}}
	if q.Epoch == "" {
		b.After = f.seq
		f.mu.Unlock()
		return b, nil
	}
	if q.Epoch != f.epoch || q.After > f.seq {
		// The former process may have lost pending events. Still replay
		// eligible events queued by this process before the reconnect.
		b.Gap = true
		b.After = 0
	}
	review := map[int64]bool{}
	if q.Epoch == f.epoch && q.After <= f.seq {
		for _, id := range q.Review {
			if id > 0 && id <= q.After {
				review[id] = true
			}
		}
	}
	f.mu.Unlock()
	timeout := time.Duration(seconds) * time.Second
	if len(review) > 0 {
		timeout = 3 * time.Second
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		f.mu.Lock()
		wake := f.wake
		if b.After < f.seq-int64(len(f.events)) {
			b.Gap = true
			// Even a restart with only ephemeral events must advance the
			// cursor. Otherwise the next wait returns the same gap forever.
			b.After = f.seq - int64(len(f.events))
		}
		var copyEvents []Event
		if len(review) > 0 {
			for _, e := range f.events {
				if review[e.Seq] && (e.Kind == "approval" || e.Kind == "question") {
					copyEvents = append(copyEvents, e)
				}
			}
			clear(review)
		}
		if f.seq > b.After {
			from := len(f.events) - int(f.seq-b.After)
			if from < 0 {
				from = 0
			}
			copyEvents = append(copyEvents, f.events[from:]...)
		}
		f.mu.Unlock()
		cutoff := time.Now().Add(-10 * time.Minute).UnixMilli()
		completionCutoff := time.Now().Add(-24 * time.Hour).UnixMilli()
		var allowed NoticeAccess
		if len(copyEvents) > 0 && d.Role == "owner" && access != nil {
			allowed = access()
		}
		for _, e := range copyEvents {
			b.After = max(b.After, e.Seq)
			if strings.HasPrefix(e.project, "desktop:") && (!q.Antigravity || allowed == nil) {
				continue
			}
			if e.Kind == "finished" && !q.Separate {
				continue
			}
			if strings.HasPrefix(e.Kind, "quota") && (d.Role != "owner" || e.device != d.ID) {
				continue
			}
			if q.Latest && e.redundant {
				continue
			}
			if e.Kind == "" || (e.device != "" && e.device != d.ID) || e.At/1000 < d.Issued || (e.ownerOnly && (allowed == nil || !allowed(e.project, e.Thread))) {
				continue
			}
			if e.Kind == "agApproval" && (pending == nil || !pending(e.project, e.Thread, e.Kind)) {
				continue
			}
			if e.Kind == "agClear" {
				e.Kind = "clear"
			}
			// The shared server replays live requests when the agent joins.
			// Never ring for an old approval that may have been resolved offline.
			request := e.Kind == "approval" || e.Kind == "question"
			if request && (e.recovered || e.At < cutoff || e.Seq <= q.After && q.Epoch == b.Epoch) {
				if len(ready) > 0 && !ready[0](e.project, e.Thread) && q.Separate {
					if time.Since(f.restored) < 90*time.Second && len(b.Review) < 32 {
						b.Review = append(b.Review, e.Seq)
					} else {
						b.Gap = true
					}
					continue
				}
				if pending == nil || !pending(e.project, e.Thread, e.Kind) {
					if !e.recovered {
						b.Gap = true
					}
					continue
				}
			} else if e.At < cutoff && e.Kind != "clear" && ((e.Kind != "done" && e.Kind != "failed" && e.Kind != "finished") || e.At < completionCutoff) {
				b.Gap = true
				continue
			}
			b.Events = append(b.Events, e)
			if !q.Latest && len(b.Events) == 64 {
				break
			}
		}
		if q.Latest && len(b.Events) > 1 {
			b.Events = compactNative(b.Events)
		}
		if len(b.Events) > 64 {
			b.Events = b.Events[:64]
			b.After = b.Events[63].Seq
		}
		if len(b.Events) > 0 || b.Gap || q.Immediate || len(b.Review) > 0 && timeout > 3*time.Second {
			return b, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return b, nil
		case <-wake:
		}
	}
}

type nativeStream struct{}

// Native clients send the existing encrypted request envelope as one binary
// frame on each round trip. Each batch is bound to that request's nonce.
// The only operation on this socket is native.wait, never a control action.
func (s *Store) nativeSocket(w http.ResponseWriter, r *http.Request, id string, fn Process) {
	if len(id) != 32 || strings.Contains(id, "/") || !s.Active(id) {
		http.Error(w, "denied", 403)
		return
	}
	up := websocket.Upgrader{HandshakeTimeout: 5 * time.Second}
	conn, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(8192)
	for {
		conn.SetReadDeadline(time.Now().Add(18 * time.Second))
		k, wire, err := conn.ReadMessage()
		if err != nil || k != websocket.BinaryMessage {
			return
		}
		ctx, cancel := context.WithTimeout(context.WithValue(r.Context(), nativeStream{}, true), 55*time.Second)
		out, err := s.serve(ctx, id, wire, func(ctx context.Context, d Device, op string, raw json.RawMessage) (any, error) {
			if op != "native.wait" {
				return nil, Denied
			}
			return fn(ctx, d, op, raw)
		})
		cancel()
		if err != nil {
			conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4003, "denied"), time.Now().Add(time.Second))
			return
		}
		conn.SetWriteDeadline(time.Now().Add(6 * time.Second))
		if conn.WriteMessage(websocket.BinaryMessage, out) != nil {
			return
		}
	}
}
