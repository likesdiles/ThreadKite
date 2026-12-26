package codex

import (
	"context"
	"encoding/json"
)

const recentLimit = 8

// Overview never opens or resumes a thread. Pins only affect selection from
// authorized metadata; a caller-provided ID never causes a lookup.
func (w *Workspace) Overview(ctx context.Context, catalog map[*Workspace]string, pinned []string, operator bool, stamp string) (M, error) {
	if len(catalog) == 0 {
		return nil, ErrStale
	}
	list, err := w.list(ctx, catalog)
	if err != nil {
		return nil, err
	}
	items := overviewItems(list, pinned, operator)
	b, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}
	digest := tag(b)
	if digest == stamp {
		return M{"unchanged": true, "stamp": digest}, nil
	}
	return M{"items": items, "stamp": digest}, nil
}

// The list is newest first. Redact before selection so a reader can't infer
// an old thread has a pending approval from its presence in the result.
func overviewItems(list []Summary, pinned []string, operator bool) []Summary {
	pins := make(map[string]bool, len(pinned))
	for _, id := range pinned {
		pins[id] = true
	}
	items := []Summary{}
	recent := 0
	for _, t := range list {
		if !operator {
			t.Pending = 0
			t.Questions = 0
			t.Joined = false
		}
		if !pins[t.ID] && t.Pending == 0 && t.Status.Type != "active" {
			if recent >= recentLimit {
				continue
			}
			recent++
		}
		items = append(items, t)
	}
	return items
}
