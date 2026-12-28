package antigravity

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"time"
)

// Keep desktop identifiers out of Android notification URLs and history.
func (g Grant) Reference() string {
	digest := sha256.Sum256([]byte(g.Device + "\x00" + g.Root + "\x00" + g.Thread))
	return "ag-" + hex.EncodeToString(digest[:16])
}

// ResultWatcher keeps only the original event time for deliveries that
// could not be confirmed. Rebuild the retry set from current grants each poll.
type pendingNotice struct {
	grant   Grant
	expires time.Time
}
type ResultWatcher struct {
	local   Local
	since   time.Time
	retry   map[string]time.Time
	alerted map[string]pendingNotice
}

func (l Local) WatchResults(start time.Time) *ResultWatcher {
	return &ResultWatcher{local: l, since: start}
}

func (w *ResultWatcher) Poll(until time.Time, confirm func(Grant, string) bool, emit func(Grant, string)) {
	next := make(map[string]time.Time)
	pending := make(map[string]pendingNotice)
	for _, g := range w.local.Grants() {
		if g.reviewKey != "" {
			ref := g.Reference()
			if expires := w.local.reviewDeadline(g); !expires.IsZero() {
				if old, ok := w.alerted[ref]; ok && old.grant == g && old.expires.Equal(expires) {
					pending[ref] = pendingNotice{g, expires}
				} else if confirm(g, "review") && w.local.ReviewPending(g) {
					emit(g, "review")
					pending[ref] = pendingNotice{g, expires}
				}
			}
		}
		ev := w.local.latest(g.Thread)
		if ev.State != "done" && ev.State != "failed" || ev.At.After(until) || until.Sub(ev.At) > time.Minute {
			continue
		}
		ref := g.Reference()
		if !ev.At.After(w.since) && !ev.At.Equal(w.retry[ref]) {
			continue
		}
		if !confirm(g, ev.State) {
			next[ref] = ev.At
			continue
		}
		// Metadata lookup can take seconds. The hook or grant may have
		// changed while the App was answering.
		if _, ok := w.local.grant(Request{Device: g.Device, Root: g.Root, Thread: g.Thread}); ok && w.local.latest(g.Thread) == ev {
			delete(w.alerted, ref)
			emit(g, ev.State)
		}
	}
	for ref, g := range w.alerted {
		if _, still := pending[ref]; !still {
			emit(g.grant, "clear")
		}
	}
	w.alerted = pending
	w.since, w.retry = until, next
}

func (l Local) ReviewPending(g Grant) bool { return !l.reviewDeadline(g).IsZero() }
func (l Local) reviewDeadline(g Grant) time.Time {
	ev := l.latest("review-" + g.Thread)
	if ev.State != "review" || !time.Now().Before(ev.At) {
		return time.Time{}
	}
	current, ok := l.grant(Request{Root: g.Root, Thread: g.Thread, Device: g.Device, Send: true})
	if !ok || current.reviewKey == "" || current.reviewKey != g.reviewKey {
		return time.Time{}
	}
	return ev.At
}

func (l Local) latest(id string) event {
	path := l.eventPath(id)
	if !private(path, false) {
		return event{}
	}
	var ev event
	f, e := os.Open(path)
	if e != nil {
		return event{}
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 513))
	if e != nil || len(b) > 512 || json.Unmarshal(b, &ev) != nil {
		return event{}
	}
	return ev
}
