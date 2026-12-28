//go:build !windows

package antigravity

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func (b *reviewQueue) snapshot(g Grant) *Control { c, _ := b.status(g); return c }

func reviewers(t *testing.T) (Local, Grant, hookFrame) {
	t.Helper()
	l, q, _ := fixture(t)
	write(t, filepath.Join(l.dir(), "grants.json"), []byte("[]"))
	if _, err := l.Configure(testExe, q.Root, q.Device, "review"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(q.Root, ".agents", "hooks.json")
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), `"timeout": 60`) || !strings.Contains(string(data), `"PostInvocation"`) {
		t.Fatal("wrong hook config")
	}
	a, ok := l.access(q)
	if !ok || l.remember(a, q.Thread, false) != nil {
		t.Fatal("registration")
	}
	g, ok := l.grant(q)
	if !ok || g.reviewKey == "" {
		t.Fatal("missing opt-in")
	}
	n := 0
	return l, g, hookFrame{Event: "PreInvocation", Thread: q.Thread, Root: q.Root, Invocation: &n, Owners: map[string]string{q.Device: g.reviewKey}}
}

func propose(t *testing.T, l Local, b *reviewQueue, g Grant, f hookFrame, id string) (Proposal, <-chan hookReply) {
	t.Helper()
	f.Event = "PreToolUse"
	f.Call, f.Tool, f.Args = id, "read_file", `{"Path":"secret-path.txt"}`
	out := make(chan hookReply, 1)
	go func() { out <- b.hook(t.Context(), l, f) }()
	until := time.Now().Add(2 * time.Second)
	for time.Now().Before(until) {
		if data := b.snapshot(g); data != nil && len(data.Pending) > 0 {
			return data.Pending[0], out
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("missing proposal")
	return Proposal{}, nil
}
func answer(t *testing.T, ch <-chan hookReply) hookReply {
	t.Helper()
	select {
	case response := <-ch:
		return response
	case <-time.After(2 * time.Second):
		t.Fatal("unresolved decision")
	}
	return hookReply{}
}

func TestLiveReviewOneShot(t *testing.T) {
	l, g, f := reviewers(t)
	var b reviewQueue
	b.hook(t.Context(), l, f)
	req, ch := propose(t, l, &b, g, f, "one")
	if !strings.Contains(req.Args, "secret-path") || !l.ReviewPending(g) {
		t.Fatal("missing live prompt")
	}
	for _, path := range []string{l.eventPath("review-" + g.Thread), filepath.Join(l.dir(), "grants.json")} {
		data, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(data), "secret-path") || strings.Contains(string(data), req.ID) {
			t.Fatal("persisted tool details")
		}
	}
	for _, change := range []string{"root", "other", "key", "thread", "manual"} {
		stranger := g
		switch change {
		case "root":
			stranger.Root = l.Home
		case "other":
			stranger.Device = strings.Repeat("c", 32)
		case "thread":
			stranger.Thread = independentID
		case "key":
			stranger.reviewKey = randomTicket()
		case "manual":
			stranger.reviewKey = ""
		}
		if b.snapshot(stranger) != nil || b.decide(stranger, "approve", req.ID) {
			t.Fatal("granted", change)
		}
	}
	if b.decide(g, "stop", req.ID) || b.decide(g, "anything", req.ID) {
		t.Fatal("bad action")
	}
	accepted := make(chan bool, 2)
	for range 2 {
		go func() { accepted <- b.decide(g, "approve", req.ID) }()
	}
	if (<-accepted) == (<-accepted) || answer(t, ch).Decision != "auto_approve" || l.ReviewPending(g) {
		t.Fatal("not one shot")
	}
	dup := f
	dup.Event, dup.Call = "PreToolUse", "one"
	if b.hook(t.Context(), l, dup).Decision != "deny" {
		t.Fatal("duplicate call ID accepted")
	}
	second, resolve := propose(t, l, &b, g, f, "two")
	if b.decide(g, "approve", req.ID) || !b.decide(g, "deny", second.ID) || answer(t, resolve).Decision != "deny" {
		t.Fatal("approval escaped scope")
	}
}

func TestStopAtInvocationBoundaries(t *testing.T) {
	for _, event := range []string{"PreInvocation", "PostInvocation", "Stop", "fresh", "skipped", "revoked"} {
		t.Run(event, func(t *testing.T) {
			l, g, f := reviewers(t)
			var b reviewQueue
			b.hook(t.Context(), l, f)
			old := b.snapshot(g).Turn
			pending, ch := propose(t, l, &b, g, f, "waiting")
			if !b.decide(g, "stop", old) || b.decide(g, "stop", old) || b.decide(g, "approve", pending.ID) || answer(t, ch).Decision != "deny" {
				t.Fatal("stop failed to close prompt")
			}
			e := f
			e.Event = event
			n := 0
			switch event {
			case "fresh":
				e.Event = "PreInvocation"
			case "skipped":
				e.Event = "PreInvocation"
				n = 4
			case "PreInvocation":
				n = 1
			case "revoked":
				if _, err := l.Configure(testExe, g.Root, g.Device, "off"); err != nil {
					t.Fatal(err)
				}
				e.Event = "PostInvocation"
			}
			e.Invocation = &n
			actual := b.hook(t.Context(), l, e).Decision
			if (actual == "terminate") != (event == "PreInvocation" || event == "PostInvocation") {
				t.Fatal("wrong termination", actual)
			}
			if b.hook(t.Context(), l, f).Decision != "" || b.decide(g, "stop", old) {
				t.Fatal("stopped subsequent turn")
			}
		})
	}
}

func TestReviewExpirationAndRevocation(t *testing.T) {
	l, g, f := reviewers(t)
	var b reviewQueue
	b.hook(t.Context(), l, f)
	w := l.WatchResults(time.Now())
	var notices []string
	poll := func() {
		w.Poll(time.Now(), func(Grant, string) bool { return true }, func(_ Grant, state string) { notices = append(notices, state) })
	}
	first, ch := propose(t, l, &b, g, f, "review")
	poll()
	poll()
	if _, err := l.Configure(testExe, g.Root, g.Device, "off"); err != nil {
		t.Fatal(err)
	}
	if answer(t, ch).Decision != "deny" || b.decide(g, "approve", first.ID) {
		t.Fatal("revoked during review")
	}
	poll()
	if !slices.Equal(notices, []string{"review", "clear"}) {
		t.Fatal(notices)
	}
	l, g, f = reviewers(t)
	b = reviewQueue{}
	b.hook(t.Context(), l, f)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	f.Event, f.Call = "PreToolUse", "ttl"
	if b.hook(ctx, l, f).Decision != "deny" || l.ReviewPending(g) || len(b.snapshot(g).Pending) > 0 {
		t.Fatal("expired prompt survived")
	}
}

func TestApprovalIsOptInAndAppOnly(t *testing.T) {
	l, g, _ := reviewers(t)
	app := filepath.Join(l.Home, ".gemini/antigravity/brain", g.Thread, ".system_generated/logs/transcript.jsonl")
	hook := func(path, args string) hookOutput {
		input, _ := json.Marshal(map[string]any{"hookEventName": "PreToolUse", "workspacePaths": []string{g.Root}, "conversationId": g.Thread, "rootConversationId": g.Thread, "transcriptPath": path, "toolCall": map[string]any{"id": "call", "name": "read_file", "args": map[string]string{"Path": args}}})
		return l.Hook(strings.NewReader(string(input)))
	}
	if hook(app, "test").Decision != "deny" {
		t.Fatal("offline allowed")
	}
	if hook(app, strings.Repeat("a", 8200)).Decision != "deny" {
		t.Fatal("oversized call escaped while offline")
	}
	if hook(strings.Replace(app, "antigravity/", "antigravity-cli/", 1), "test") != (hookOutput{}) {
		t.Fatal("interfered with CLI")
	}
	q := Request{Root: g.Root, Device: g.Device, Thread: g.Thread}
	a, _ := l.access(q)
	if err := os.Remove(filepath.Join(l.records(a), "project-"+g.Thread)); err != nil {
		t.Fatal(err)
	}
	if hook(app, "test").Decision != "deny" {
		t.Fatal("registration failure disabled review")
	}
	manual, _ := json.Marshal([]Grant{g})
	write(t, filepath.Join(l.dir(), "grants.json"), manual)
	if hook(app, "test") != (hookOutput{}) {
		t.Fatal("explicit single-conversation rule lost priority")
	}
	write(t, filepath.Join(l.dir(), "grants.json"), []byte("[]"))
	if _, err := l.Configure(testExe, g.Root, g.Device, "send"); err != nil {
		t.Fatal(err)
	}
	a, _ = l.access(q)
	if l.remember(a, g.Thread, false) != nil || hook(app, "test") != (hookOutput{}) {
		t.Fatal("legacy rule escalated")
	}
}

func TestCompetingReviewers(t *testing.T) {
	l, g, f := reviewers(t)
	var b reviewQueue
	b.hook(t.Context(), l, f)
	q := Request{Root: g.Root, Device: strings.Repeat("d", 32), Thread: g.Thread, Send: true}
	if _, err := l.Configure(testExe, q.Root, q.Device, "review-all"); err != nil {
		t.Fatal(err)
	}
	a, ok := l.access(q)
	if !ok || !a.CanStart() || l.remember(a, g.Thread, false) != nil {
		t.Fatal("second registration")
	}
	second, ok := l.grant(q)
	if !ok || second.reviewKey == "" || g.reviewKey == second.reviewKey {
		t.Fatal("second reviewer")
	}
	// A newly authorized device cannot see or decide an earlier turn.
	f.Owners = map[string]string{g.Device: g.reviewKey, second.Device: second.reviewKey}
	p, ch := propose(t, l, &b, g, f, "before")
	if c, busy := b.status(second); !busy || c != nil || b.decide(second, "approve", p.ID) {
		t.Fatal("late grant exposed a pending call")
	}
	b.hook(t.Context(), l, f)
	if answer(t, ch).Decision != "deny" {
		t.Fatal("new turn did not retire earlier request")
	}
	p, ch = propose(t, l, &b, g, f, "shared")
	if other := b.snapshot(second); other == nil || len(other.Pending) != 1 || other.Pending[0] != p {
		t.Fatal("reviewers saw different requests")
	}
	accepted := make(chan string, 2)
	decide := func(owner Grant, action string) {
		if b.decide(owner, action, p.ID) {
			accepted <- owner.Device
		} else {
			accepted <- ""
		}
	}
	go decide(g, "approve")
	go decide(second, "deny")
	one, two := <-accepted, <-accepted
	got := answer(t, ch)
	if (one == "") == (two == "") || got.Device != one+two || (got.Decision == "auto_approve") != (got.Device == g.Device) {
		t.Fatalf("competing responses: %q, %q, %+v", one, two, got)
	}
}

func TestUpgradeHooksRequiresManualMerge(t *testing.T) {
	l, q, _ := fixture(t)
	if _, err := l.Configure(testExe, q.Root, q.Device, "all"); err != nil {
		t.Fatal(err)
	}
	prev, _ := l.access(q)
	path := filepath.Join(q.Root, ".agents", "hooks.json")
	legacy := hookConfig(testExe)
	legacy["another"] = "untouched"
	prior, _ := json.Marshal(legacy)
	write(t, path, prior)
	if _, err := l.Configure(testExe, q.Root, q.Device, "review-all"); err == nil || !strings.Contains(err.Error(), "hooks.review.json") {
		t.Fatal("upgraded without explicit merge")
	}
	if current, ok := l.access(q); !ok || current != prev {
		t.Fatal("changed live permissions before merge")
	}
	if current, err := os.ReadFile(path); err != nil || string(current) != string(prior) {
		t.Fatal("replaced existing hooks")
	}
	example, err := os.ReadFile(filepath.Join(l.dir(), "hooks.review.json"))
	if err != nil || json.Unmarshal(example, &legacy) != nil || legacy["another"] != "untouched" {
		t.Fatal("missing upgrade example")
	}
	merged, _ := json.Marshal(legacy)
	write(t, path, merged)
	if _, err := l.Configure(testExe, q.Root, q.Device, "review-all"); err != nil {
		t.Fatal(err)
	}
	if current, ok := l.access(q); !ok || !current.reviews() || current.Key == prev.Key {
		t.Fatal("upgrade did not rotate grants")
	}
	if current, err := os.ReadFile(path); err != nil || string(current) != string(merged) {
		t.Fatal("modified merged hooks")
	}
}
