package codex

import (
	"context"
	"slices"
	"sync"
	"time"
)

// ProjectlessSet takes a single local index snapshot for one scan or batch.
// Never reuse this snapshot to authorize a later command or notification.
func (w *Workspace) ProjectlessSet() map[string]bool {
	if w.Projectless == nil {
		return nil
	}
	ids := w.Projectless()
	if len(ids) > 8192 {
		return nil
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !threadUUID.MatchString(id) {
			return nil
		}
		set[id] = true
	}
	return set
}

// A desktop may omit older IDs from thread/list, even with an explicit
// includedThreadIds filter. Only the local opt-in index can supply IDs to
// recover. Never use pins, browser input, or a parent directory as a source.
func (w *Workspace) projectlessRows(ctx context.Context, call threadCall, args M) ([]threadRow, error) {
	version := w.Client.accountVersion.Load()
	ids := w.Projectless()
	if len(ids) > 8192 {
		return nil, ErrStale
	}
	missing := make(map[string]bool, len(ids))
	var unique []string
	for _, id := range ids {
		if !threadUUID.MatchString(id) {
			return nil, ErrStale
		}
		if !missing[id] {
			missing[id] = true
			unique = append(unique, id)
		}
	}

	var rows []threadRow
	for batch := range slices.Chunk(unique, 100) {
		args["includedThreadIds"] = batch
		page, err := threadRows(ctx, call, args, func(t threadRow) *Workspace {
			if slices.Contains(batch, t.ID) {
				return w
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		for _, t := range page {
			delete(missing, t.ID)
		}
		rows = append(rows, page...)
	}
	if w.Client.accountVersion.Load() != version {
		return nil, ErrStale
	}
	extra := w.unfiledHistory.recover(ctx, call, version, unique, missing)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Membership may change while waiting for reads or another device.
	allowed := w.ProjectlessSet()
	if w.Client.accountVersion.Load() != version {
		return nil, ErrStale
	}
	return slices.DeleteFunc(append(rows, extra...), func(t threadRow) bool { return !allowed[t.ID] }), nil
}

type historyEntry struct {
	summary Summary
	retry   time.Time
}

// Cache just display metadata across overview, health and phone refreshes.
// A normal list result always wins. Removed IDs and account changes invalidate
// cached rows. Neither the cache nor a successful read grants permission to open.
type projectlessHistory struct {
	mu      sync.Mutex
	version uint64
	rows    map[string]historyEntry
}

func (h *projectlessHistory) recover(ctx context.Context, call threadCall, version uint64, ids []string, missing map[string]bool) []threadRow {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rows == nil || h.version != version {
		h.rows = make(map[string]historyEntry)
		h.version = version
	}
	for id := range h.rows {
		if !missing[id] {
			delete(h.rows, id)
		}
	}
	now := time.Now()
	var pending []string
	for _, id := range ids {
		if missing[id] && !h.rows[id].retry.After(now) {
			pending = append(pending, id)
		}
	}
	// Bound work even for thousands of stale IDs. Try unseen IDs first,
	// then refresh the oldest entries so a bad ID cannot block later ones.
	if len(pending) > 0 {
		slices.SortStableFunc(pending, func(a, b string) int { return h.rows[a].retry.Compare(h.rows[b].retry) })
		h.fetch(ctx, call, pending[:min(len(pending), 64)])
	}
	var extra []threadRow
	for _, id := range ids {
		if e, ok := h.rows[id]; ok && e.summary.ID != "" && e.retry.After(now) {
			extra = append(extra, threadRow{Summary: e.summary})
		}
	}
	return extra
}

func (h *projectlessHistory) fetch(ctx context.Context, call threadCall, ids []string) {
	parent := ctx
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	results := make([]historyEntry, len(ids))
	var wg sync.WaitGroup
	workers := min(4, len(ids))
	for i := range workers {
		wg.Go(func() {
			for k := i; k < len(ids) && ctx.Err() == nil; k += workers {
				t, ok := readThreadRow(ctx, call, ids[k])
				if !ok {
					results[k].retry = time.Now().Add(15 * time.Second)
					continue
				}
				results[k] = historyEntry{
					summary: Summary{ID: t.ID, Name: t.title(), Status: t.Status, Updated: t.Updated},
					retry:   time.Now().Add(2 * time.Minute),
				}
			}
		})
	}
	wg.Wait()
	if parent.Err() != nil {
		return
	}
	for i, e := range results {
		if !e.retry.IsZero() {
			h.rows[ids[i]] = e
		}
	}
}
