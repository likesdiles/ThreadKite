package codex

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const mobileItems = 24

// App Server limits count raw items. A single group of collapsed tool calls
// can fill many such windows without any messages for a reader.
const (
	historyMessages = 12
	historyWindows  = 24
)

type ItemDetail struct {
	Cursor string `json:"cursor"`
	Turn   string `json:"turn"`
	Tag    string `json:"tag"`
}
type HistoryPage struct {
	Items  []Item `json:"items"`
	Before string `json:"before,omitempty"`
}
type row struct {
	TurnID string `json:"turnId"`
	Item   Item   `json:"item"`
}
type page struct {
	Data       []row
	NextCursor string
}
type threadMetadata struct {
	ID, Name, Cwd, Model, ModelProvider string
	ApprovalPolicy                      json.RawMessage
	Status                              struct{ Type string }
}

func (c *Client) lastTurn(ctx context.Context, id string) ([]Turn, error) {
	return c.turnHeaders(ctx, id, 1, "summary")
}

func (c *Client) turnHeaders(ctx context.Context, id string, limit int, view string) ([]Turn, error) {
	b, err := c.Call(ctx, "thread/turns/list", M{"threadId": id, "sortDirection": "desc", "limit": limit, "itemsView": view, "deferImages": true})
	if err != nil {
		if view == "notLoaded" && strings.Contains(err.Error(), "(-32602)") {
			return c.lastTurn(ctx, id)
		}
		if strings.Contains(err.Error(), "(-32600)") && strings.Contains(err.Error(), "not materialized yet") {
			return nil, nil
		}
		return nil, err
	}
	var response struct{ Data []Turn }
	if err = json.Unmarshal(b, &response); err != nil {
		return nil, err
	}
	return response.Data, nil
}

func (s *Session) metadata(ctx context.Context) (threadMetadata, error) {
	var m struct{ Thread threadMetadata }
	b, err := s.client.Call(ctx, "thread/read", M{"threadId": s.id, "includeTurns": false})
	if err != nil {
		return threadMetadata{}, err
	}
	if json.Unmarshal(b, &m) != nil || m.Thread.ID != s.id || s.allowed == nil || !s.allowed(m.Thread.ID, m.Thread.Cwd) {
		return threadMetadata{}, ErrStale
	}
	return m.Thread, nil
}

func (s *Session) page(ctx context.Context, cursor string, limit int) (page, error) {
	var p page
	args := M{"threadId": s.id, "limit": limit, "sortDirection": "desc", "deferImages": true}
	if cursor != "" {
		args["cursor"] = cursor
	}
	b, err := s.client.Call(ctx, "thread/items/list", args)
	if err != nil {
		return p, err
	}
	if json.Unmarshal(b, &p) != nil || len(p.Data) > limit || cursor != "" && p.NextCursor == cursor {
		return page{}, ErrStale
	}
	slices.Reverse(p.Data)
	return p, nil
}

func tag(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}
func excerpt(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// Collapse large entries for transmission only. Never mutate an approval,
// pending patch or source item when preparing the phone display.
func compactItem(it Item, turn, cursor string) Item {
	b, _ := json.Marshal(it)
	limit := 1100
	if it.Type == "userMessage" || it.Type == "agentMessage" {
		limit = 3600
	}
	if len(b) <= limit || it.ID == "" {
		return it
	}
	it.Detail = &ItemDetail{Cursor: cursor, Turn: turn, Tag: tag(b)}
	if len(it.Replies) > 0 {
		it.Replies = []QuestionReply{{Question: excerpt(it.Replies[0].Question, 360), Answer: excerpt(it.Replies[0].Answer, 860)}}
	}
	it.Questions = nil
	it.Output = ""
	it.Command = excerpt(it.Command, 300)
	it.Text = excerpt(it.Text, limit-180)
	if len(it.Content) > 0 {
		content := slices.Clone(it.Content[:1])
		content[0].Text = excerpt(content[0].Text, limit-180)
		it.Content = content
	}
	if len(it.Changes) > 0 {
		it.Changes = []Change{{Path: excerpt(it.Changes[0].Path, 256), Diff: ""}}
	}
	return it
}

// History is always passive, including for the owner. Check the directory
// independently of the cursor and the requested item on every call.
func (w *Workspace) History(ctx context.Context, id, cursor, itemID, turn, digest string) (any, error) {
	return w.history(ctx, id, cursor, itemID, turn, digest, 1)
}

// PreviousPage batches only explicit backward navigation. Opening a thread,
// polling its live tail and expanding an excerpt still use small reads.
func (w *Workspace) PreviousPage(ctx context.Context, id, cursor string) (any, error) {
	if cursor == "" {
		return nil, ErrStale
	}
	return w.history(ctx, id, cursor, "", "", "", historyWindows)
}

func (w *Workspace) history(ctx context.Context, id, cursor, itemID, turn, digest string, windows int) (any, error) {
	if id == "" || w.Only != "" && w.Only != id || len(cursor) > 4096 {
		return nil, ErrStale
	}
	s := Session{client: w.Client, id: id, allowed: w.allowed}
	if _, err := s.metadata(ctx); err != nil {
		return nil, err
	}
	if itemID == "" {
		return collectHistory(ctx, cursor, windows, s.page)
	}
	p, err := s.page(ctx, cursor, mobileItems*3)
	if err != nil {
		return nil, err
	}
	for _, r := range p.Data {
		if itemID == r.Item.ID && turn == r.TurnID {
			r.Item.markImage(r.TurnID)
			b, _ := json.Marshal(r.Item)
			if tag(b) != digest {
				return nil, ErrStale
			}
			return r.Item, nil
		}
	}
	return nil, ErrStale
}

func collectHistory(ctx context.Context, cursor string, windows int, read func(context.Context, string, int) (page, error)) (HistoryPage, error) {
	out := HistoryPage{Items: []Item{}}
	seen := make(map[string]bool)
	messages, size := 0, 0
	started := time.Now()
	for len(seen) < windows {
		if err := ctx.Err(); err != nil {
			return HistoryPage{}, err
		}
		seen[cursor] = true
		p, err := read(ctx, cursor, mobileItems)
		if err != nil {
			return HistoryPage{}, err
		}
		if p.NextCursor != "" && (seen[p.NextCursor] || len(p.NextCursor) > 4096) {
			return HistoryPage{}, ErrStale
		}
		// Walk newest first and reverse only once. Each excerpt must keep
		// the cursor of its own source window for later expansion.
		for i := len(p.Data) - 1; i >= 0; i-- {
			r := p.Data[i]
			if r.Item.Type == "reasoning" && r.Item.Label == "" {
				continue
			}
			r.Item.markImage(r.TurnID)
			switch r.Item.Type {
			case "userMessage", "agentMessage", "plan":
				messages++
			}
			item := compactItem(r.Item, r.TurnID, cursor)
			if windows > 1 {
				b, _ := json.Marshal(item)
				size += len(b)
			}
			out.Items = append(out.Items, item)
		}
		cursor = p.NextCursor
		if cursor == "" || messages >= historyMessages || size >= 384<<10 || time.Since(started) >= 4*time.Second {
			break
		}
	}
	out.Before = cursor
	slices.Reverse(out.Items)
	return out, nil
}

func (s *Session) Mobile(ctx context.Context) (State, error) {
	s.mu.Lock()
	revision := s.revision
	s.mu.Unlock()
	meta, err := s.metadata(ctx)
	if err != nil {
		return State{}, err
	}
	// Fetch statuses for the visible page without loading older tool output.
	latest, err := s.client.turnHeaders(ctx, s.id, mobileItems, "notLoaded")
	if err != nil {
		if strings.Contains(err.Error(), "(-32601)") {
			return s.Snapshot(ctx)
		}
		return State{}, err
	}
	d := State{ID: s.id, Revision: revision, Name: meta.Name, Model: meta.Model, ApprovalPolicy: reportedPolicy(meta.ApprovalPolicy), Project: filepath.Base(meta.Cwd), Host: s.host, Lab: s.lab, Approvals: []Approval{}, Turns: []Turn{}}
	d.source(meta.ModelProvider, meta.Status.Type)
	if len(latest) > 0 {
		p, err := s.page(ctx, "", mobileItems)
		if err != nil {
			return State{}, err
		}
		d.Before = p.NextCursor
		for _, r := range p.Data {
			if r.Item.Type == "reasoning" && r.Item.Label == "" {
				continue
			}
			n := len(d.Turns)
			if n == 0 || d.Turns[n-1].ID != r.TurnID {
				d.Turns = append(d.Turns, Turn{ID: r.TurnID})
				n++
			}
			d.Turns[n-1].Items = append(d.Turns[n-1].Items, r.Item)
		}
		if n := len(d.Turns); n > 0 && d.Turns[n-1].ID != latest[0].ID {
			// A new turn may have started between the two paginated reads.
			latest, err = s.client.turnHeaders(ctx, s.id, mobileItems, "notLoaded")
			if err != nil || len(latest) == 0 {
				return State{}, ErrStale
			}
		}
		if n := len(d.Turns); n == 0 || d.Turns[n-1].ID != latest[0].ID {
			// Empty in-progress turns can precede the first visible response.
			latest[0].Items = nil
			d.Turns = append(d.Turns, latest[0])
		}
		for i := range d.Turns {
			for _, header := range latest {
				if header.ID == d.Turns[i].ID {
					d.Turns[i].Status, d.Turns[i].Error = header.Status, header.Error
					break
				}
			}
		}
	}
	if meta.Status.Type == "notLoaded" && len(d.Turns) > 0 {
		switch s.client.writer(s.id) {
		case writerHeld:
			d.External = true
			if len(latest) > 0 && externalRunning(latest[0]) && d.Turns[len(d.Turns)-1].ID == latest[0].ID {
				d.Turns[len(d.Turns)-1].Status = "inProgress"
			}
		case writerFree:
			d.Resumable = true
		}
	}
	return s.decorate(d)
}

func (w *Workspace) Timeline(ctx context.Context, id string, after uint64, stamp string, actor QueueAccess) (any, error) {
	if id == "" || w.Only != "" && w.Only != id {
		return nil, ErrStale
	}
	var s *Session
	var err error
	if actor.Device != "" {
		s, err = w.Open(ctx, id)
		if err != nil {
			return nil, err
		}
	} else {
		w.mu.Lock()
		s = w.sessions[id]
		w.mu.Unlock()
		if s == nil {
			s = &Session{client: w.Client, id: id, host: w.Host, lab: w.Lab, allowed: w.allowed, revision: 1, changed: make(chan struct{})}
		}
	}
	s.mu.Lock()
	s.touched = time.Now()
	s.mu.Unlock()
	s.Wait(ctx, after)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	w.mu.Lock()
	current := w.sessions[id]
	w.mu.Unlock()
	if current != nil && current != s {
		s = current
	}
	d, err := s.Mobile(ctx)
	if err != nil {
		if !strings.Contains(err.Error(), "(-32601)") {
			return nil, err
		}
		// Legacy servers only support thread/read. Do not silently drop their history.
		d, err = s.Snapshot(ctx)
		if err != nil {
			return nil, err
		}
	} else {
		for i, t := range d.Turns {
			for j, item := range t.Items {
				d.Turns[i].Items[j] = compactItem(item, t.ID, "")
			}
		}
	}
	d.Resumable = d.Resumable && actor.Device != "" && actor.Owner && w.Shared && w.Control && !w.Lab && (w.Root != "" || w.Includes(id)) && !d.Writable
	if actor.Device == "" {
		for i := range d.Turns {
			d.Turns[i].Error = nil
		}
		d.Writable = false
		d.AsyncInput = nil
		d.Approvals = []Approval{}
		d.Desktop = 0
	} else if d.Writable {
		s.showQueue(ctx, &d, actor)
	}
	if !actor.Owner {
		for i := range d.Approvals {
			if len(d.Approvals[i].AvailableDecisions) > 0 {
				d.Approvals[i].AvailableDecisions = slices.DeleteFunc(slices.Clone(d.Approvals[i].AvailableDecisions), func(v string) bool {
					return v == "acceptForSession"
				})
			}
		}
	}
	rev := d.Revision
	d.Revision = 0
	b, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	d.Revision = rev
	d.Stamp = tag(b)
	if after != 0 && stamp == d.Stamp {
		return M{"id": id, "revision": rev, "unchanged": true}, nil
	}
	return d, nil
}
