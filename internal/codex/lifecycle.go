package codex

import (
	"sync"
	"time"
)

// Match the device operation receipt window. Never evict a live nonce
// because a thread is closed, reopened or replaced at login.
const receiptWindow = 24 * time.Hour
const idleWindow = 15 * time.Minute

type nonceKey struct{ thread, nonce string }
type claim struct {
	key nonceKey
	at  time.Time
}
type nonceLog struct {
	mu      sync.Mutex
	entries map[nonceKey]struct{}
	order   []claim
}

func (l *nonceLog) expire(now time.Time) {
	for len(l.order) > 0 && now.Sub(l.order[0].at) > receiptWindow {
		delete(l.entries, l.order[0].key)
		l.order[0] = claim{}
		l.order = l.order[1:]
	}
	if len(l.order) == 0 {
		l.order = nil
		l.entries = nil
	}
}
func (l *nonceLog) take(thread, nonce string) bool {
	if len(nonce) < 12 || len(nonce) > 96 {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.expire(now)
	k := nonceKey{thread, nonce}
	if _, ok := l.entries[k]; ok || len(l.entries) >= 100000 {
		return false
	}
	if l.entries == nil {
		l.entries = map[nonceKey]struct{}{}
	}
	l.entries[k] = struct{}{}
	l.order = append(l.order, claim{k, now})
	return true
}

// Called only after a successful loaded/list scan. Keep all shared-server
// subscriptions so a future desktop approval still reaches the phone.
func (w *Workspace) reclaim(now time.Time, loaded map[string]bool) {
	w.operations.mu.Lock()
	w.operations.expire(now)
	w.operations.mu.Unlock()
	if !w.gate.TryLock() {
		return
	}
	defer w.gate.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	for id, s := range w.sessions {
		if loaded[id] || !s.write.TryLock() {
			continue
		}
		s.mu.Lock()
		if now.Sub(s.touched) > idleWindow && !s.joining && !s.running &&
			len(s.approvals)+len(s.desktop)+len(s.async.pending)+len(s.queue)+len(s.nativeSenders) == 0 {
			s.detach()
			s.invalidate()
			delete(w.sessions, id)
		}
		s.mu.Unlock()
		s.write.Unlock()
	}
}
