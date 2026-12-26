package codex

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

const queueLimit = 8
const phonePrefix = "tlq-"

// QueueAccess comes from the authenticated device, never from the action body.
// Operators can only inspect their own submissions. The owner can additionally
// manage native desktop submissions. Readers don't request a queue at all.
type QueueAccess struct {
	Device string
	Owner  bool
}

type submission struct {
	ID       string            `json:"id"`
	ClientID string            `json:"clientUserMessageId"`
	Input    []json.RawMessage `json:"input"`
}
type nativePage struct {
	Data []submission `json:"data"`
	Next string       `json:"nextCursor"`
}

func (s *Session) sender(device string) string {
	return phonePrefix + tag([]byte(s.id+"\x00"+device)) + "-"
}

// Use a content-bound handle instead of trusting a queued ID from a stale
// page. An edit in another client makes the old handle invalid.
func (q submission) prompt(actor QueueAccess, prefix string) (Prompt, bool) {
	if actor.Device == "" || q.ID == "" || q.ClientID == "" {
		return Prompt{}, false
	}
	origin := "desktop"
	if strings.HasPrefix(q.ClientID, prefix) {
		origin = "phone"
	} else if !actor.Owner || strings.HasPrefix(q.ClientID, phonePrefix) {
		return Prompt{}, false
	}
	b, _ := json.Marshal(q)
	p := Prompt{Key: tag(b), Origin: origin, Locked: true, Text: "含附件或特殊输入，请在电脑上查看"}
	if len(q.Input) == 1 {
		var part struct {
			Type, Text string
			Elements   []json.RawMessage `json:"text_elements"`
		}
		if json.Unmarshal(q.Input[0], &part) == nil && part.Type == "text" && len(part.Elements) == 0 && part.Text != "" {
			p.Text = excerpt(part.Text, 4096)
			p.Locked = len(part.Text) > 4096
		}
	}
	return p, true
}

// Bind each session to one implementation. A dropped RPC, permission error,
// or malformed reply must never cause a second submission in a local queue.
func (s *Session) readQueue(ctx context.Context) (nativePage, string) {
	s.mu.Lock()
	mode := s.queueMode
	s.mu.Unlock()
	if mode == "local" {
		return nativePage{}, mode
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := s.client.Call(ctx, "thread/queue/list", M{"threadId": s.id, "limit": queueLimit})
	if err != nil {
		if strings.Contains(err.Error(), "thread/queue/list (-32601)") {
			s.mu.Lock()
			if s.queueMode == "" {
				s.queueMode = "local"
			}
			mode = s.queueMode
			s.mu.Unlock()
			if mode == "local" {
				return nativePage{}, mode
			}
		}
		return nativePage{}, "unavailable"
	}
	var page nativePage
	if json.Unmarshal(raw, &page) != nil || page.Data == nil || len(page.Data) > queueLimit {
		return nativePage{}, "unavailable"
	}
	seen := map[string]bool{}
	for _, item := range page.Data {
		if item.ID == "" || seen[item.ID] || item.ClientID == "" {
			return nativePage{}, "unavailable"
		}
		seen[item.ID] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.queueMode == "local" {
		return nativePage{}, "local"
	}
	s.queueMode = "native"
	return page, "native"
}

func (s *Session) showQueue(ctx context.Context, d *State, actor QueueAccess) {
	page, mode := s.readQueue(ctx)
	d.QueueMode = mode
	if mode == "local" {
		d.Queue = s.prompts(actor.Device)
		return
	}
	if mode != "native" {
		return
	}
	prefix := s.sender(actor.Device)
	idle := len(d.Turns) > 0 && d.Turns[len(d.Turns)-1].Status != "inProgress" && len(d.Approvals) == 0 && d.Desktop == 0
	d.QueueMore = page.Next != "" && actor.Owner
	d.QueueFull = len(page.Data) >= queueLimit || page.Next != ""
	for i, q := range page.Data {
		if p, ok := q.prompt(actor, prefix); ok {
			p.Paused = idle
			p.CanStart = idle && i == 0 && !p.Locked
			if p.Origin == "phone" {
				s.trackSender(actor.Device)
			}
			d.Queue = append(d.Queue, p)
		}
	}
}
func (s *Session) trackSender(device string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.nativeSenders == nil {
		s.nativeSenders = map[string]bool{}
	}
	s.nativeSenders[device] = true
}

// Codex drains the native list itself. Never mirror native text in s.queue,
// and never issue turn/start to consume a native item.
func (s *Session) changeNative(ctx context.Context, a Action, actor QueueAccess, active func(string) bool, page nativePage) error {
	prefix := s.sender(actor.Device)
	args := M{"threadId": s.id}
	var op, id string
	if a.Kind == "queue" {
		if len(page.Data) >= queueLimit || page.Next != "" {
			return ErrStale
		}
		op = "add"
		args["clientUserMessageId"] = prefix + tag([]byte(a.Nonce))
		args["input"] = Text(strings.TrimSpace(a.Text))
		s.trackSender(actor.Device)
	} else {
		idx := -1
		var positions []int
		var ids []string
		for i, q := range page.Data {
			ids = append(ids, q.ID)
			p, ok := q.prompt(actor, prefix)
			if !ok || p.Locked {
				continue
			}
			positions = append(positions, i)
			if p.Key == a.Key {
				idx = i
				id = q.ID
			}
		}
		if idx < 0 {
			return ErrStale
		}
		switch a.Kind {
		case "first":
			if page.Next != "" || positions[0] == idx {
				return ErrStale
			}
			// Keep every inaccessible or rich submission in its original slot.
			for j := slices.Index(positions, idx); j > 0; j-- {
				ids[positions[j]] = ids[positions[j-1]]
			}
			ids[positions[0]] = id
			args["queuedSubmissionIds"] = ids
			op = "reorder"
		case "remove":
			op = "delete"
			args["queuedSubmissionId"] = id
		case "edit":
			op = "update"
			args["queuedSubmissionId"] = id
			args["input"] = Text(strings.TrimSpace(a.Text))
		case "queueStart":
			if idx != 0 {
				return ErrStale
			}
			last, err := s.client.lastTurn(ctx, s.id)
			if err != nil || len(last) != 1 || last[0].ID != a.Turn || last[0].Status == "inProgress" {
				return ErrStale
			}
			args["queuedSubmissionId"] = id
			op = "start"
		default:
			return ErrStale
		}
	}
	s.mu.Lock()
	ok := s.writable && (op != "add" || s.finished != a.Turn) && (op != "start" || len(s.approvals)+len(s.desktop) == 0)
	s.mu.Unlock()
	if !ok || ctx.Err() != nil || !active(actor.Device) {
		return ErrStale
	}
	raw, err := s.client.Call(ctx, "thread/queue/"+op, args)
	if err != nil {
		return err
	}
	var r struct {
		QueuedSubmission submission
		Deleted          bool
		Turn             struct{ ID string }
	}
	if json.Unmarshal(raw, &r) != nil {
		return ErrStale
	}
	switch op {
	case "add":
		if r.QueuedSubmission.ID == "" || r.QueuedSubmission.ClientID != args["clientUserMessageId"] {
			return ErrStale
		}
	case "update":
		if r.QueuedSubmission.ID != id {
			return ErrStale
		}
	case "delete":
		if !r.Deleted {
			return ErrStale
		}
	case "start":
		if r.Turn.ID == "" {
			return ErrStale
		}
	}
	s.mu.Lock()
	s.invalidate()
	s.mu.Unlock()
	return nil
}

// Revocation can remove pending submissions, never a turn that Codex has
// already claimed. Don't remove desktop work or another phone's submissions.
func (s *Session) dropNative(device string) {
	s.write.Lock()
	defer s.write.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := s.metadata(ctx); err != nil {
		return
	}
	prefix := s.sender(device)
	args := M{"threadId": s.id, "limit": queueLimit}
	var ids []string
	for ctx.Err() == nil {
		raw, err := s.client.Call(ctx, "thread/queue/list", args)
		var page nativePage
		if err != nil || json.Unmarshal(raw, &page) != nil {
			return
		}
		for _, q := range page.Data {
			if q.ID != "" && strings.HasPrefix(q.ClientID, prefix) {
				ids = append(ids, q.ID)
			}
		}
		if page.Next == "" {
			break
		}
		if page.Next == args["cursor"] {
			return
		}
		args["cursor"] = page.Next
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.client.Call(ctx, "thread/queue/delete", M{"threadId": s.id, "queuedSubmissionId": id}); err != nil {
			return
		}
	}
	s.mu.Lock()
	delete(s.nativeSenders, device)
	s.invalidate()
	s.mu.Unlock()
}
