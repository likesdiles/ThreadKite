package antigravity

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Only this short-lived local exchange carries proposed tool inputs. They
// never enter the result journal, hook status files or notification payload.
type hookInput struct {
	HookEventName, ConversationID, RootConversationID, TerminationReason string
	WorkspacePaths                                                       []string
	TranscriptPath, LastUserInput                                        string
	FullyIdle                                                            *bool
	InvocationNum                                                        *int
	ToolCall                                                             struct {
		ID, Name string
		Args     json.RawMessage
	}
}

type injectedStep struct {
	UserMessage string `json:"userMessage"`
}
type hookOutput struct {
	InjectSteps         *[1]injectedStep `json:"injectSteps,omitempty"`
	Decision            string           `json:"decision,omitempty"`
	TerminationBehavior string           `json:"terminationBehavior,omitempty"`
	Reason              string           `json:"reason,omitempty"`
}
type hookFrame struct {
	Event, Root, Thread   string
	Invocation            *int
	Call, Tool, Args      string
	NativeOnly            bool
	Completed, Background bool
	UserStep              string
	TaskResume            bool
	Owners                map[string]string // device -> local grant generation
}
type hookReply struct {
	Decision string
	Text     string
	Device   string
}

type Proposal struct {
	ID      string `json:"id"`
	Tool    string `json:"tool"`
	Args    string `json:"args"`
	Expires int64  `json:"expires"`
}

// QueueID may survive a background task, while each model turn gets a
// fresh ticket for stop and steer. Older sidecars only provide Turn.
func (c Control) QueueID() string {
	if c.QueueTurn != "" {
		return c.QueueTurn
	}
	return c.Turn
}

type Control struct {
	QueueTurn  string     `json:"queueTurn,omitempty"`
	Background bool       `json:"background,omitempty"`
	Steering   bool       `json:"steering,omitempty"`
	Turn       string     `json:"turn"`
	Stopping   bool       `json:"stopping,omitempty"`
	Pending    []Proposal `json:"pending,omitempty"`
}

const reviewWait = 50 * time.Second
const turnLimit = 30 * time.Minute

func (l Local) appTranscript(h hookInput) bool {
	// App 2.43 supplies the full-log path in hooks. This is only an
	// origin check. Never open a path supplied by the event.
	if !uuid.MatchString(h.ConversationID) {
		return false
	}
	for _, name := range []string{"transcript.jsonl", "transcript_full.jsonl"} {
		path := filepath.Join(".gemini/antigravity/brain", h.ConversationID, ".system_generated/logs", name)
		if h.TranscriptPath == filepath.Join(l.Home, path) || h.TranscriptPath == filepath.Join("~", path) {
			return true
		}
	}
	return false
}

func (l Local) consult(h hookInput, owners map[string]string) hookOutput {
	empty := hookOutput{}
	isTool := h.HookEventName == "PreToolUse"
	fail := empty
	timeout := 1800 * time.Millisecond
	if isTool {
		timeout = reviewWait + 3*time.Second
		fail = hookOutput{Decision: "deny", Reason: "ThreadKite did not receive a valid decision for this tool call."}
	}
	// The same workspace hook can run in CLI and IDE too. Never delegate a
	// decision outside the App's own top-level conversation.
	if !l.appTranscript(h) {
		if isTool && h.TranscriptPath == "" {
			return hookOutput{Decision: "force_ask"}
		}
		return empty
	}
	frame := hookFrame{Event: h.HookEventName, Root: h.WorkspacePaths[0], Thread: h.ConversationID, Invocation: h.InvocationNum, Owners: owners}
	if frame.Event == "Stop" && h.FullyIdle != nil && (h.TerminationReason == "NO_TOOL_CALL" || h.TerminationReason == "TERMINAL_STEP_TYPE") {
		frame.Completed = *h.FullyIdle
		frame.Background = !*h.FullyIdle
	}
	// Only link an explicit non-idle stop to a system task result with the
	// same user step. A missing or truncated log cannot prove continuity.
	if frame.Background || (frame.Event == "PreInvocation" && h.InvocationNum != nil && *h.InvocationNum == 0) {
		if snap, err := l.snapshot(frame.Thread); err == nil {
			frame.UserStep = snap.userStep
			frame.TaskResume = snap.taskResume
		}
	}
	if isTool {
		c := h.ToolCall
		if c.ID == "" || len(c.ID) > 512 || c.Name == "" || len(c.Name) > 200 || len(c.Args) == 0 || len(c.Args) > 8192 || c.Args[0] != '{' {
			// Never send a partial preview. Still check for a pending stop.
			frame.NativeOnly = true
		} else {
			frame.Call, frame.Tool, frame.Args = c.ID, c.Name, string(c.Args)
		}
	}
	deadline := time.Now().Add(timeout)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := l.dial(ctx)
	if err != nil {
		return fail
	}
	defer conn.Close()
	conn.SetDeadline(deadline)
	var reply hookReply
	if json.NewEncoder(conn).Encode(struct{ Hook *hookFrame }{&frame}) != nil ||
		json.NewDecoder(io.LimitReader(conn, 112<<10)).Decode(&reply) != nil {
		return fail
	}
	if reply.Decision == "steer" && frame.Event == "PreInvocation" && validSupplement(reply.Text) && l.liveController(frame, reply.Device) {
		return hookOutput{InjectSteps: &[1]injectedStep{{UserMessage: reply.Text}}}
	}
	if reply.Decision == "terminate" && (frame.Event == "PreInvocation" || frame.Event == "PostInvocation") && l.liveController(frame, reply.Device) {
		return hookOutput{TerminationBehavior: "terminate"}
	}
	if !isTool {
		return empty
	}
	if frame.NativeOnly {
		if reply.Decision == "force_ask" {
			return hookOutput{Decision: "force_ask"}
		}
		return fail
	}
	if reply.Decision == "auto_approve" && time.Now().Before(deadline) {
		g, ok := l.grant(Request{Root: frame.Root, Thread: frame.Thread, Device: reply.Device, Send: true})
		if ok && g.reviewKey != "" && g.reviewKey == owners[reply.Device] {
			return hookOutput{Decision: "auto_approve"}
		}
	}
	return fail
}

type reviewQueue struct {
	mu        sync.Mutex
	completed map[string]*liveTurn
	turns     map[string]*liveTurn // one active generation per App conversation
}
type liveTurn struct {
	root, id                  string
	queueTurn, backgroundUser string
	invocation                int
	owners                    map[string]string
	until                     time.Time
	supplement                hookReply
	stopping                  string // device requesting the stop
	waiting                   map[string]*waitingCall
	seen                      map[string]bool
}
type waitingCall struct {
	proposal Proposal
	owners   map[string]string
	result   chan hookReply
}

func randomTicket() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (t *liveTurn) owns(g Grant) bool {
	return t != nil && g.controller() != "" && g.Root == t.root && t.owners[g.Device] == g.controller() && time.Now().Before(t.until)
}
func (t *liveTurn) rejectPending() {
	for id, p := range t.waiting {
		delete(t.waiting, id)
		p.result <- hookReply{Decision: "deny"}
	}
}

func (b *reviewQueue) status(g Grant) (*Control, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.turns[g.Thread]
	if t == nil || t.root != g.Root || !time.Now().Before(t.until) {
		return nil, false
	}
	busy := t.stopping != "" || len(t.waiting) > 0
	if !t.owns(g) {
		return nil, busy
	}
	out := &Control{Turn: t.id, QueueTurn: t.queueTurn, Background: t.backgroundUser != "", Stopping: t.stopping != "", Steering: t.supplement.Device == g.Device}
	for _, p := range t.waiting {
		if g.reviewKey != "" && p.owners[g.Device] == g.reviewKey && p.proposal.Expires > time.Now().UnixMilli() {
			out.Pending = append(out.Pending, p.proposal)
		}
	}
	sort.Slice(out.Pending, func(i, j int) bool { return out.Pending[i].ID < out.Pending[j].ID })
	return out, busy
}

// Token consumption and resolving the call share the same critical section.
// A replay, another phone or a delayed click cannot decide a later request.
func (b *reviewQueue) decide(g Grant, action, ticket string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.turns[g.Thread]
	if !t.owns(g) || t.backgroundUser != "" || t.stopping != "" {
		return false
	}
	if action == "stop" {
		if t.id != ticket {
			return false
		}
		t.stopping = g.Device
		t.rejectPending()
		return true
	}
	p := t.waiting[ticket]
	if g.reviewKey == "" || p == nil || p.owners[g.Device] != g.reviewKey || p.proposal.Expires <= time.Now().UnixMilli() || (action != "approve" && action != "deny") {
		return false
	}
	decision := "deny"
	if action == "approve" {
		decision = "auto_approve"
	}
	delete(t.waiting, ticket)
	p.result <- hookReply{Decision: decision, Device: g.Device}
	return true
}

func (l Local) liveController(f hookFrame, device string) bool {
	g, ok := l.grant(Request{Root: f.Root, Thread: f.Thread, Device: device, Send: true})
	return ok && g.controller() != "" && f.Owners[device] == g.controller()
}

func (b *reviewQueue) steer(g Grant, ticket, text string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.turns[g.Thread]
	if !validSupplement(text) || !t.owns(g) || t.backgroundUser != "" || t.id != ticket || t.stopping != "" || t.supplement.Device != "" {
		return false
	}
	t.supplement = hookReply{Decision: "steer", Device: g.Device, Text: text}
	return true
}

// A normal idle Stop is the only event that releases a queued follow-up.
func (b *reviewQueue) completion(g Grant) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if t := b.completed[g.Thread]; t.owns(g) {
		return t.id
	}
	return ""
}

func (l Local) liveReviewer(f hookFrame, device string) bool {
	if f.Owners[device] == "" {
		return false
	}
	g, ok := l.grant(Request{Root: f.Root, Thread: f.Thread, Device: device, Send: true})
	return ok && g.reviewKey == f.Owners[device]
}

// PreInvocation number zero always starts a fresh turn, even if the App
// never sent Stop after cancellation. A stop is never carried to a new turn.
func (b *reviewQueue) hook(ctx context.Context, l Local, f hookFrame) hookReply {
	refuse := hookReply{Decision: "deny"}
	if !uuid.MatchString(f.Thread) || len(f.Owners) == 0 {
		return refuse
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.turns == nil {
		b.turns = make(map[string]*liveTurn)
		b.completed = make(map[string]*liveTurn)
	}
	now := time.Now()
	for id, t := range b.completed {
		if !now.Before(t.until) {
			delete(b.completed, id)
		}
	}
	for id, t := range b.turns {
		if !now.Before(t.until) {
			t.rejectPending()
			delete(b.turns, id)
		}
	}
	t := b.turns[f.Thread]
	if t != nil && t.root != f.Root {
		return refuse
	}
	closeTurn := func() {
		if t != nil {
			t.rejectPending()
		}
		delete(b.turns, f.Thread)
	}
	switch f.Event {
	case "Stop", "SessionStart":
		delete(b.completed, f.Thread)
		if f.Event == "Stop" && t != nil && t.stopping == "" && t.supplement.Device == "" && len(t.waiting) == 0 && maps.Equal(t.owners, f.Owners) {
			queue := t.queueTurn
			if queue == "" {
				queue = t.id
			}
			if f.Background && f.UserStep != "" && t.backgroundUser == "" {
				// No decisions, supplements or tool IDs cross this boundary.
				b.turns[f.Thread] = &liveTurn{root: t.root, id: randomTicket(), queueTurn: queue, backgroundUser: f.UserStep, owners: t.owners, until: now.Add(turnLimit)}
				return hookReply{}
			}
			if f.Completed && t.backgroundUser == "" {
				b.completed[f.Thread] = &liveTurn{root: t.root, id: queue, owners: t.owners, until: now.Add(time.Minute)}
			}
		}
		closeTurn()
		return hookReply{}
	case "PreInvocation", "PostInvocation":
		if f.Invocation == nil || *f.Invocation < 0 {
			closeTurn()
			return hookReply{}
		}
		delete(b.completed, f.Thread)
		n := *f.Invocation
		if f.Event == "PreInvocation" && (t == nil || t.backgroundUser != "" || n == 0 || n != t.invocation+1) {
			queue := ""
			if n == 0 && t != nil && t.backgroundUser != "" && f.TaskResume && t.backgroundUser == f.UserStep && maps.Equal(t.owners, f.Owners) {
				queue = t.queueTurn
			}
			closeTurn()
			t = &liveTurn{root: f.Root, id: randomTicket(), queueTurn: queue, owners: f.Owners, waiting: map[string]*waitingCall{}, seen: map[string]bool{}}
			b.turns[f.Thread] = t
		} else if t == nil || t.backgroundUser != "" || (f.Event == "PostInvocation" && t.invocation != n) {
			return hookReply{}
		}
		t.until, t.invocation = now.Add(turnLimit), n
		if d := t.stopping; d != "" {
			if f.Owners[d] == t.owners[d] && l.liveController(f, d) {
				closeTurn()
				return hookReply{Decision: "terminate", Device: d}
			}
			t.stopping = ""
		}
		if f.Event == "PreInvocation" && t.supplement.Device != "" {
			reply := t.supplement
			t.supplement = hookReply{}
			if f.Owners[reply.Device] == t.owners[reply.Device] && l.liveController(f, reply.Device) {
				return reply
			}
		}
		return hookReply{}
	case "PreToolUse":
		if t == nil || t.backgroundUser != "" || t.stopping != "" {
			return refuse
		}
		if f.NativeOnly {
			return hookReply{Decision: "force_ask"}
		}
		if f.Call == "" || t.seen[f.Call] || len(t.waiting) >= 8 || len(t.seen) >= 4096 {
			return refuse
		}
	default:
		return refuse
	}
	// Retain only reviewers authorized at both the turn and tool boundary.
	active := func() bool {
		for d, k := range t.owners {
			if f.Owners[d] == k && l.liveReviewer(f, d) {
				return true
			}
		}
		return false
	}
	if !active() {
		return refuse
	}
	token := randomTicket()
	t.seen[f.Call] = true
	p := &waitingCall{
		proposal: Proposal{token, f.Tool, f.Args, now.Add(reviewWait).UnixMilli()},
		owners:   f.Owners, result: make(chan hookReply, 1),
	}
	t.waiting[token] = p
	marker := l.eventPath("review-" + f.Thread)
	l.save(marker, event{"review", time.UnixMilli(p.proposal.Expires)})
	// Await only the specific caller. Other conversations and owner
	// requests continue to run while a person is reviewing the proposal.
	b.mu.Unlock()
	answer := p.wait(ctx, active)
	b.mu.Lock()
	delete(t.waiting, token)
	current := b.turns[f.Thread]
	if current == nil || len(current.waiting) == 0 {
		_ = os.Remove(marker)
	}
	if answer.Decision == "auto_approve" && (current != t || t.stopping != "" || !l.liveReviewer(f, answer.Device) || time.Now().UnixMilli() >= p.proposal.Expires) {
		return refuse
	}
	return answer
}

func (p *waitingCall) wait(ctx context.Context, active func() bool) hookReply {
	refuse := hookReply{Decision: "deny"}
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case answer := <-p.result:
			return answer
		case <-ctx.Done():
			return refuse
		case <-tick.C:
			if time.Now().UnixMilli() >= p.proposal.Expires || !active() {
				return refuse
			}
		}
	}
}

// Long waits use separate capacity so they cannot exhaust the connections
// needed for an owner to read, approve, deny or request a stop.
func (s *server) serveHook(ctx context.Context, c net.Conn, f hookFrame) {
	limit := 2 * time.Second
	if f.Event == "PreToolUse" {
		limit = reviewWait
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	c.SetDeadline(time.Now().Add(limit + time.Second))
	go func() {
		var b [1]byte
		c.Read(b[:])
		cancel()
	}()
	_ = json.NewEncoder(c).Encode(s.reviews.hook(ctx, s.local, f))
}
