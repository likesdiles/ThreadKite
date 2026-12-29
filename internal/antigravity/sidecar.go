package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"threadline/internal/platform"
)

// Only the authenticated host constructs requests. Never decode a phone body
// into this struct: Device, Root and Send are trusted host-side selections.
type Request struct {
	Device, Root, Thread       string
	Action, Ticket, AfterTurn  string
	Send, Start, Workspace     bool
	Text, Model, Stamp, Cursor string
	Revision                   uint64
}

func validSupplement(text string) bool {
	return len(text) <= 16384 && strings.TrimSpace(text) != "" && !strings.ContainsRune(text, 0) && utf8.ValidString(text)
}

func (q Request) Valid() bool {
	if q.Workspace && !q.Start {
		return false
	}
	if !deviceID.MatchString(q.Device) || (!q.Start && !uuid.MatchString(q.Thread)) || (q.Start && (!q.Send || q.Thread != "" || q.Revision != 0 || q.Stamp != "")) {
		return false
	}
	if q.Action == "steer" {
		return !q.Start && q.Send && deviceID.MatchString(q.Ticket) && validSupplement(q.Text) && q.Model == "" && q.Cursor == "" && q.Stamp == "" && q.Revision == 0
	}
	if q.Action != "" || q.Ticket != "" {
		return !q.Start && q.Send && deviceID.MatchString(q.Ticket) && (q.Action == "approve" || q.Action == "deny" || q.Action == "stop") &&
			q.Text == "" && q.Model == "" && q.Cursor == "" && q.Stamp == "" && q.Revision == 0
	}
	if !q.Send {
		return q.Text == "" && q.Model == "" && len(q.Cursor) <= 40
	}
	switch q.Model {
	case "", "flash", "pro", "flash_lite":
	default:
		return false
	}
	return q.Cursor == "" && (q.Start || q.Revision > 0 && len(q.Stamp) == 32) && len(q.Text) <= 16384 && strings.TrimSpace(q.Text) != "" && !strings.HasPrefix(q.Text, "-") && !strings.ContainsRune(q.Text, 0) && utf8.ValidString(q.Text)
}

type response struct {
	Created  string
	Snapshot *Snapshot
	Accepted bool
	Changed  bool
	Refused  bool
}

// Only a known pre-dispatch refusal can be marked rejected in the receipt.
// Transport errors and missing AgentAPI acknowledgements stay unconfirmed.
type NotSubmitted struct{}

func (NotSubmitted) Error() string             { return "desktop request not submitted" }
func (e NotSubmitted) RejectionReason() string { return e.Error() }

func (l Local) Do(ctx context.Context, q Request) (Snapshot, error) {
	if !q.Valid() {
		return Snapshot{}, unavailable
	}
	var initial Grant
	if q.Start {
		if a, ok := l.access(q); !ok || !a.CanStart() || (q.Workspace && !a.Discover()) || l.individual() == nil {
			return Snapshot{}, NotSubmitted{}
		}
	} else if g, ok := l.grant(q); !ok {
		if q.Send {
			return Snapshot{}, NotSubmitted{}
		}
		return Snapshot{}, unavailable
	} else {
		initial = g
	}
	key := ""
	if q.Workspace {
		key = workspaceID(q.Root)
	}
	c, err := l.dialAt(ctx, key)
	if err != nil {
		if q.Send {
			return Snapshot{}, NotSubmitted{}
		}
		return Snapshot{}, unavailable
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	c.SetDeadline(time.Now().Add(13 * time.Second))
	var res response
	if json.NewEncoder(c).Encode(q) != nil || json.NewDecoder(io.LimitReader(c, 2<<20)).Decode(&res) != nil {
		return Snapshot{}, unavailable
	}
	if q.Send && (res.Changed || res.Refused) && !res.Accepted && res.Created == "" {
		return Snapshot{}, NotSubmitted{}
	}
	if q.Start {
		if !uuid.MatchString(res.Created) {
			return Snapshot{}, unavailable
		}
		g, ok := l.grant(Request{Device: q.Device, Root: q.Root, Thread: res.Created})
		if !ok || g.dedicated == q.Workspace || (q.Workspace && !g.registered) {
			return Snapshot{}, unavailable
		}
		return Snapshot{Created: res.Created}, nil
	}
	g, ok := l.grant(q)
	if !ok || !initial.stillValid(g) {
		return Snapshot{}, unavailable
	}
	if res.Snapshot != nil && g.controller() == "" {
		res.Snapshot.Control = nil
	}
	if q.Send && res.Accepted {
		return Snapshot{}, nil
	}
	if !q.Send && res.Snapshot != nil {
		return *res.Snapshot, nil
	}
	return Snapshot{}, unavailable
}

type executor func(context.Context, ...string) ([]byte, error)
type server struct {
	workspace          string
	local              Local
	run                executor
	writable, canStart bool
	reviews            reviewQueue
	threads            sync.Map // conversation ID -> *conversationGate
}

type conversationGate struct {
	mu      sync.Mutex
	pending uint64
}

func (s *server) matches(ctx context.Context, q Request, dedicated bool) bool {
	var out struct {
		Response struct {
			ConversationMetadata struct {
				Metadata struct {
					RootConversationID, ParentConversationID string
					WorkspaceURIs                            []string
					Workspaces                               []struct{ WorkspaceFolderAbsoluteURI string }
				}
			}
		}
	}
	b, err := s.run(ctx, "get-conversation-metadata", q.Thread)
	if err != nil || json.Unmarshal(b, &out) != nil {
		return false
	}
	m := out.Response.ConversationMetadata.Metadata
	if m.RootConversationID != q.Thread || m.ParentConversationID != "" {
		return false
	}
	if dedicated {
		// Only our own new-conversation receipt can select this path. Never
		// silently associate a workspace-free conversation with a project folder.
		return m.Workspaces != nil && len(m.Workspaces) == 0 && len(m.WorkspaceURIs) == 0
	}
	if len(m.Workspaces) != 1 {
		return false
	}
	return q.Root != "" && folderURI(m.Workspaces[0].WorkspaceFolderAbsoluteURI) == q.Root
}

func folderURI(raw string) string {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "file" || u.Host != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	return workspacePath(u.Path)
}

func (s *server) handle(ctx context.Context, q Request) response {
	if !q.Valid() || q.Workspace != (s.workspace != "") || (q.Workspace && q.Root != s.workspace) {
		return response{}
	}
	if q.Start {
		return s.start(ctx, q)
	}
	original, ok := s.local.grant(q)
	if !ok || !s.matches(ctx, q, original.dedicated) {
		return response{Refused: q.Send}
	}
	if q.Action != "" {
		g, still := s.local.grant(q)
		if !still || !s.writable || g != original || ctx.Err() != nil {
			return response{Refused: true}
		}
		if q.Action == "steer" {
			ok := s.reviews.steer(g, q.Ticket, q.Text)
			return response{Accepted: ok, Refused: !ok}
		}
		if !s.reviews.decide(g, q.Action, q.Ticket) {
			return response{Refused: true}
		}
		return response{Accepted: true}
	}
	// All devices sharing this conversation must serialize revision checks
	// and dispatch. Never tie up other conversations waiting for AgentAPI.
	entry, _ := s.threads.LoadOrStore(q.Thread, &conversationGate{})
	gate := entry.(*conversationGate)
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if ctx.Err() != nil {
		return response{Refused: q.Send}
	}
	var snap Snapshot
	var err error
	if original.indexed {
		snap, err = s.local.indexedPage(ctx, original, q.Cursor)
	} else {
		snap, err = s.local.page(q.Thread, q.Cursor)
	}
	g, ok := s.local.grant(q)
	if err != nil || !ok || g != original || ctx.Err() != nil {
		return response{Refused: q.Send}
	}
	if q.Cursor != "" {
		return response{Snapshot: &snap}
	}
	if pending := gate.pending; pending != 0 {
		if snap.Revision <= pending {
			snap.State = "check"
		} else {
			gate.pending = 0
		}
	}
	snap.Writable = g.Send && s.writable
	control, waiting := s.reviews.status(g)
	if snap.Writable {
		snap.Control = control
		snap.CompletedTurn = s.reviews.completion(g)
		if control != nil && snap.State == "reply" {
			snap.State = "running"
		}
	}
	if waiting {
		snap.State = "tool"
	}
	if !q.Send {
		return response{Snapshot: &snap}
	}
	if !snap.Writable {
		return response{Refused: true}
	}
	if q.AfterTurn != "" && (snap.CompletedTurn != q.AfterTurn || snap.State != "done" || control != nil) {
		return response{Changed: true}
	}
	if q.Revision != snap.Revision || q.Stamp != snap.Stamp {
		return response{Changed: true}
	}
	switch snap.State {
	case "reply", "done", "failed", "canceled", "stopped":
	default:
		return response{Refused: true}
	}
	args := []string{"send-message", "--as-user"}
	if q.Model != "" {
		args = append(args, "--model="+q.Model)
	}
	// No retries, including after a lost process response. A fresh transcript
	// step is required before accepting another request for this conversation.
	gate.pending = q.Revision
	b, err := s.run(ctx, append(args, q.Thread, q.Text)...)
	var result struct {
		Response struct {
			SendMessage struct{ RecipientID, Content string }
		}
	}
	if err != nil || json.Unmarshal(b, &result) != nil {
		return response{}
	}
	sent := result.Response.SendMessage
	return response{Accepted: sent.RecipientID == q.Thread && sent.Content == q.Text}
}

func (s *server) serve(ctx context.Context, l net.Listener) error {
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	slots := make(chan struct{}, 6)
	hookSlots := make(chan struct{}, 8)
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
		default:
			c.Close()
			continue
		}
		go func() {
			pool := slots
			defer func() { <-pool; c.Close() }()
			c.SetDeadline(time.Now().Add(12 * time.Second))
			var wire struct {
				Request
				Hook *hookFrame
			}
			if json.NewDecoder(io.LimitReader(c, 128<<10)).Decode(&wire) != nil {
				return
			}
			if wire.Hook != nil {
				if s.workspace != "" {
					return
				}
				if wire.Hook.Event == "PreToolUse" {
					select {
					case hookSlots <- struct{}{}:
						<-slots
						pool = hookSlots
					default:
						return
					}
				}
				s.serveHook(ctx, c, *wire.Hook)
				return
			}
			reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			_ = json.NewEncoder(c).Encode(s.handle(reqCtx, wire.Request))
		}()
	}
}

type capped struct{ buf bytes.Buffer }

func (b *capped) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > 2<<20 {
		return 0, unavailable
	}
	return b.buf.Write(p)
}

func (l Local) Sidecar(ctx context.Context) error { return l.Worker(ctx, "") }
func (l Local) Worker(ctx context.Context, key string) error {
	root := ""
	if key != "" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		root = l.workerRoot(key, exe)
		if root == "" {
			return unavailable
		}
	}
	if !l.ready() {
		return unavailable
	}
	exe, err := exec.LookPath("agentapi")
	if err != nil {
		return unavailable
	}
	run := func(ctx context.Context, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, exe, args...)
		platform.HideConsole(cmd)
		var b capped
		cmd.Stdout = &b
		cmd.WaitDelay = time.Second
		err := cmd.Run()
		return b.buf.Bytes(), err
	}
	check, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	help, err := run(check, "--help")
	if err != nil || !bytes.Contains(help, []byte("get-conversation-metadata")) {
		return unavailable
	}
	ln, err := l.listenAt(key)
	if err != nil {
		return err
	}
	defer ln.Close()
	s := server{workspace: root, local: l, run: run, writable: bytes.Contains(help, []byte("--as-user")), canStart: bytes.Contains(help, []byte("new-conversation"))}
	return s.serve(ctx, ln)
}

// Workspace workers also verify the exact single folder on the creation receipt.
func (s *server) start(ctx context.Context, q Request) response {
	a, ok := s.local.access(q)
	if !s.canStart || !s.writable || !ok || !a.CanStart() || (q.Workspace && (!a.Discover() || !s.local.ValidateProject(q.Root))) || ctx.Err() != nil ||
		!private(s.local.records(a), true) || s.local.individual() == nil {
		return response{Refused: true}
	}
	entries, err := os.ReadDir(s.local.records(a))
	if err != nil || len(entries) >= maxSessions {
		return response{Refused: true}
	}
	args := []string{"new-conversation"}
	if q.Model != "" {
		args = append(args, "--model="+q.Model)
	}
	b, err := s.run(ctx, append(args, q.Text)...)
	var result struct {
		Response struct {
			NewConversation struct{ ConversationID, Prompt string }
		}
	}
	if err != nil || json.Unmarshal(b, &result) != nil {
		return response{}
	}
	created := result.Response.NewConversation
	if !uuid.MatchString(created.ConversationID) || created.Prompt != q.Text {
		return response{}
	}
	if current, ok := s.local.access(q); !ok || current != a {
		return response{}
	}
	if q.Workspace && !s.matches(ctx, Request{Thread: created.ConversationID, Root: q.Root}, false) {
		return response{}
	}
	if err := s.local.remember(a, created.ConversationID, !q.Workspace); err != nil {
		return response{}
	}
	return response{Created: created.ConversationID}
}
