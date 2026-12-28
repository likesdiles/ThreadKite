package codex

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// The phone receives only display fields. The unexported fields are used
// exclusively by the compatibility queue on older servers.
type Prompt struct {
	Origin        string `json:"origin,omitempty"`
	Locked        bool   `json:"locked,omitempty"`
	CanStart      bool   `json:"canStart,omitempty"`
	Key           string `json:"key"`
	Text          string `json:"text"`
	Paused        bool   `json:"paused,omitempty"`
	Uncertain     bool   `json:"uncertain,omitempty"`
	device, after string
	active        func(string) bool
}

func (s *Session) prompts(device string) []Prompt {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Prompt
	for _, q := range s.queue {
		if q.device == device {
			out = append(out, q)
		}
	}
	return out
}

func (s *Session) invalidate() {
	if s.changed != nil {
		close(s.changed)
		s.changed = make(chan struct{})
		s.revision++
	}
}

func (w *Workspace) DropPrompts(device string) {
	w.mu.Lock()
	sessions := make([]*Session, 0, len(w.sessions))
	for _, s := range w.sessions {
		sessions = append(sessions, s)
	}
	w.mu.Unlock()
	for _, s := range sessions {
		s.mu.Lock()
		n := len(s.queue)
		s.queue = slices.DeleteFunc(s.queue, func(q Prompt) bool { return q.device == device })
		if len(s.queue) != n {
			s.invalidate()
		}
		native := s.nativeSenders[device]
		s.mu.Unlock()
		if native {
			s.dropNative(device)
		}
	}
}

func (s *Session) matchesTurn(ctx context.Context, id, status string) bool {
	if id == "" {
		return false
	}
	if _, err := s.metadata(ctx); err != nil {
		return false
	}
	turns, err := s.client.lastTurn(ctx, s.id)
	return err == nil && len(turns) == 1 && turns[0].ID == id && turns[0].Status == status
}

// Called with write held, so cancellation/edit cannot race a dispatch.
func (s *Session) changeQueue(ctx context.Context, a Action, actor QueueAccess, active func(string) bool) error {
	device := actor.Device
	if device == "" || active == nil || !active(device) {
		return ErrStale
	}
	text := strings.TrimSpace(a.Text)
	if (a.Kind == "queue" || a.Kind == "edit") && (text == "" || len(text) > 4096 || a.Image != "" || a.Model != "" || a.Effort != "" || a.ApprovalPolicy != "") {
		return ErrStale
	}
	if a.Kind == "queue" && !s.matchesTurn(ctx, a.Turn, "inProgress") {
		return ErrStale
	}
	if a.Kind != "queue" {
		if _, err := s.metadata(ctx); err != nil {
			return err
		}
	}
	page, mode := s.readQueue(ctx)
	switch mode {
	case "native":
		return s.changeNative(ctx, a, actor, active, page)
	case "local":
		// Only an explicit method-not-found may select the old agent FIFO.
	default:
		return ErrStale
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.writable {
		return ErrStale
	}
	if a.Kind == "queue" {
		if len(s.queue) >= queueLimit || s.finished == a.Turn {
			return ErrStale
		}
		s.queue = append(s.queue, Prompt{Key: RandomKey(), Text: text, device: device, after: a.Turn, active: active})
	} else {
		idx := slices.IndexFunc(s.queue, func(p Prompt) bool { return p.device == device && p.Key == a.Key })
		if idx < 0 {
			return ErrStale
		}
		q := &s.queue[idx]
		switch a.Kind {
		case "remove":
			s.queue = slices.Delete(s.queue, idx, idx+1)
		case "edit":
			if q.Paused {
				return ErrStale
			}
			q.Text, q.Key = text, RandomKey()
		case "first":
			if q.Paused {
				return ErrStale
			}
			// Reorder only the requesting device's slots.
			for i := idx - 1; i >= 0; i-- {
				p := s.queue[i]
				if p.device == device && p.after == q.after && !p.Paused {
					s.queue[idx], s.queue[i] = p, *q
					idx, q = i, &s.queue[i]
				}
			}
		default:
			return ErrStale
		}
	}
	s.invalidate()
	return nil
}

// Never wait for a Call on the event reader. Holding write through the
// acknowledgement also serializes a very fast next completion.
func (s *Session) advanceQueue(turn string) {
	s.write.Lock()
	defer s.write.Unlock()
	s.mu.Lock()
	idx := slices.IndexFunc(s.queue, func(p Prompt) bool { return p.after == turn && !p.Paused })
	if idx < 0 {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	ok := s.matchesTurn(ctx, turn, "completed")
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.invalidate()
	var next string
	defer func() {
		for i := range s.queue {
			p := &s.queue[i]
			if p.after == turn && !p.Paused {
				p.after = next
				p.Paused = next == ""
			}
		}
	}()
	if !ok || !s.writable || len(s.desktop)+len(s.approvals) != 0 {
		return
	}
	for i := 0; i < len(s.queue); i++ {
		p := s.queue[i]
		if p.after != turn || p.Paused {
			continue
		}
		if !p.active(p.device) {
			s.queue = slices.Delete(s.queue, i, i+1)
			i--
			continue
		}
		s.mu.Unlock()
		raw, err := s.client.Call(ctx, "turn/start", M{"threadId": s.id, "input": Text(p.Text)})
		s.mu.Lock()
		var result struct{ Turn struct{ ID string } }
		confirmed := err == nil && json.Unmarshal(raw, &result) == nil && result.Turn.ID != "" && result.Turn.ID != turn
		if confirmed {
			next = result.Turn.ID
		}
		for j, item := range s.queue {
			if item.Key != p.Key {
				continue
			}
			if confirmed {
				s.queue = slices.Delete(s.queue, j, j+1)
			} else {
				s.queue[j].Uncertain = true
			}
			break
		}
		return
	}
}
