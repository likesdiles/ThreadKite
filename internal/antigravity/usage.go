package antigravity

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"threadline/internal/platform"
	"time"
)

type Credits struct {
	Available int64 `json:"available"`
	Monthly   int64 `json:"monthly"`
}
type Plan struct {
	UpdatedAt time.Time `json:"updatedAt"`
	Prompt    *Credits  `json:"promptCredits,omitempty"`
	Flow      *Credits  `json:"flowCredits,omitempty"`
}

// The archive also contains account identifiers and unrelated usage. Only
// project the numeric plan fields and their original timestamp.
func (l Local) Usage(device string) *Plan {
	allowed := false
	for _, p := range l.Accesses() {
		if p.Device == device && p.automatic && p.Discover() {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil
	}
	path := filepath.Join(l.Home, ".gemini/antigravity/token_usage_archive_v2.json")
	if real, e := filepath.EvalSymlinks(path); e != nil || real != path {
		return nil
	}
	f, e := os.Open(path)
	if e != nil {
		return nil
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || !platform.Owned(path, info) || info.Size() > 8<<20 {
		return nil
	}
	type pair struct{ Available, Monthly *int64 }
	var v struct {
		PlanStatus struct {
			UpdatedAt                  time.Time
			PromptCredits, FlowCredits pair
		}
	}
	if json.NewDecoder(io.LimitReader(f, 8<<20)).Decode(&v) != nil {
		return nil
	}
	x := v.PlanStatus
	credits := func(c pair) *Credits {
		if c.Available == nil || c.Monthly == nil || *c.Monthly <= 0 || *c.Available < 0 {
			return nil
		}
		return &Credits{*c.Available, *c.Monthly}
	}
	p := &Plan{x.UpdatedAt, credits(x.PromptCredits), credits(x.FlowCredits)}
	if p.UpdatedAt.IsZero() || p.UpdatedAt.After(time.Now().Add(time.Minute)) || p.Prompt == nil && p.Flow == nil {
		return nil
	}
	return p
}
func (l Local) Activity(g Grant) (int64, string) {
	updated := g.updated
	if ev := l.latest(g.Thread); !ev.At.IsZero() && ev.At.Unix() >= updated {
		if l.ReviewPending(g) {
			return ev.At.Unix(), "pending"
		}
		return ev.At.Unix(), ev.State
	}
	if g.indexed {
		return updated, "indexed"
	}
	return updated, ""
}
