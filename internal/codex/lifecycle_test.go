package codex

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestReclaimProtectsTasksAndRetries(t *testing.T) {
	w := &Workspace{}
	w.SetGroup(nil)
	now := time.Now()
	for _, id := range []string{"writing", "desktop", "running", "queued", "question", "approval", "loaded", "active", "joining", "idle", "native"} {
		s := w.register(id)
		s.touched = now.Add(-idleWindow - time.Minute)
		switch id {
		case "writing":
			s.write.Lock()
		case "desktop":
			s.desktop = map[string]string{"1": "q"}
		case "running":
			s.running = true
		case "queued":
			s.queue = []Prompt{{Key: "scheduled"}}
		case "question":
			s.async.pending = []Question{{ID: "ask"}}
		case "approval":
			s.approvals["1"] = Approval{}
		case "active":
			s.touched = now
		case "joining":
			s.joining = true
		case "native":
			s.nativeSenders = map[string]bool{"phone": true}
		}
	}
	s := w.sessions["idle"]
	nonce := RandomKey()
	if !s.operations.take(s.id, nonce) {
		t.Fatal("first operation")
	}
	w.reclaim(now, map[string]bool{"loaded": true})
	if len(w.sessions) != 10 || w.sessions["idle"] != nil {
		t.Fatal("wrong idle candidates", len(w.sessions))
	}
	w.sessions["writing"].write.Unlock()
	if w.register(s.id).operations.take(s.id, nonce) {
		t.Fatal("reopening lost the retry guard")
	}
	if !w.operations.take("other", nonce) {
		t.Fatal("unrelated conversation")
	}
	w.reclaim(now.Add(receiptWindow+time.Minute), nil)
	if len(w.operations.entries) != 0 {
		t.Fatal("expired receipts retained")
	}
}
func TestNonceLogDoesNotRejectLongLivedSessions(t *testing.T) {
	var log nonceLog
	var accepted atomic.Int32
	var group sync.WaitGroup
	for i := 0; i < 20; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			if log.take("one", "concurrent-nonce") {
				accepted.Add(1)
			}
		}()
	}
	group.Wait()
	if accepted.Load() != 1 {
		t.Fatal(accepted.Load())
	}
	for i := 0; i < 10001; i++ {
		if !log.take("", fmt.Sprintf("request-%09d", i)) {
			t.Fatal(i)
		}
	}
	log.expire(log.order[0].at.Add(receiptWindow))
	if log.take("one", "concurrent-nonce") {
		t.Fatal("expired too early")
	}
}
func TestThreadProviderSource(t *testing.T) {
	var d State
	d.source("openai", "idle")
	if d.Provider != "openai" || !d.ProviderLoaded {
		t.Fatal(d)
	}
	d.source("custom", "notLoaded")
	if d.Provider != "custom" || d.ProviderLoaded {
		t.Fatal(d)
	}
	for _, id := range []string{"https://secret.test", "sk-test", "user@host", "supplier-id"} {
		d.source(id, "active")
		if d.Provider != "other" {
			t.Fatal("identifier disclosed")
		}
	}
	d.source("", "active")
	if d.Provider != "" || d.ProviderLoaded {
		t.Fatal(d)
	}
}

func TestPictureOnly(t *testing.T) {
	args := M{}
	a := Action{Image: "data:image/png;base64,YQ=="}
	if err := a.attach(args); err != nil {
		t.Fatal(err)
	}
	input := args["input"].([]M)
	if len(input) != 1 || input[0]["type"] != "image" {
		t.Fatal(input)
	}
}
