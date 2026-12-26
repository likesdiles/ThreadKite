package codex

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNativeQueueRedaction(t *testing.T) {
	s := Session{id: "example"}
	actor := QueueAccess{Device: "phone", Owner: true}
	prefix := s.sender(actor.Device)
	for _, input := range []string{
		`{"type":"image","url":"data:image/png;base64,not-for-the-phone"}`,
		`{"type":"text","text":"not-for-the-phone","text_elements":[{"kind":"file"}]}`,
		`{"type":"localImage","path":"not-for-the-phone"}`,
	} {
		q := submission{ClientID: "desktop", ID: "id", Input: []json.RawMessage{json.RawMessage(input)}}
		p, ok := q.prompt(actor, prefix)
		if !ok || !p.Locked || strings.Contains(p.Text, "not-for-the-phone") {
			t.Fatal("exposed rich input")
		}
		if _, ok := q.prompt(QueueAccess{Device: "user"}, s.sender("user")); ok {
			t.Fatal("operator saw a desktop draft")
		}
	}
}

// The second connection uses the public App Server API directly, without
// going through Threadline. Neither peer submits a real model request.
func TestLiveNativeQueueAcrossClients(t *testing.T) {
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("requires codex CLI")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	lab, err := StartLab(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lab.Close()
	var phone *Client
	var w *Workspace
	var s *Session
	connect := func() {
		t.Helper()
		c, e := Dial(ctx, lab.Socket)
		if e != nil {
			t.Fatal(e)
		}
		phone = c
		w = &Workspace{Client: c, Root: Root(lab.Dir), Control: true}
		w.Start()
		s, e = w.Open(ctx, lab.ID)
		if e != nil {
			t.Fatal(e)
		}
	}
	connect()
	defer func() { phone.Close() }()
	owner := QueueAccess{Device: "phone", Owner: true}
	operator := QueueAccess{Device: "guest"}
	read := func(actor QueueAccess) State {
		t.Helper()
		v, e := w.Timeline(ctx, lab.ID, 0, "", actor)
		if e != nil {
			t.Fatal(e)
		}
		return v.(State)
	}
	st := read(owner)
	for len(st.Approvals) == 0 && ctx.Err() == nil {
		time.Sleep(20 * time.Millisecond)
		st = read(owner)
	}
	if st.QueueMode != "native" {
		t.Fatalf("unexpected queue mode: %s", st.QueueMode)
	}
	before := st.Turns[len(st.Turns)-1].ID
	act := func(actor QueueAccess, kind, key, text string) error {
		return s.ActFor(ctx, Action{Kind: kind, Key: key, Text: text, Turn: before, Nonce: RandomKey()}, actor, func(string) bool { return true })
	}
	call := func(op string, p M) json.RawMessage {
		t.Helper()
		p["threadId"] = lab.ID
		raw, e := lab.Client.Call(ctx, "thread/queue/"+op, p)
		if e != nil {
			t.Fatal(e)
		}
		return raw
	}
	list := func() []submission {
		t.Helper()
		var p nativePage
		if json.Unmarshal(call("list", M{}), &p) != nil {
			t.Fatal("list")
		}
		return p.Data
	}
	if e := act(owner, "queue", "", "from phone"); e != nil {
		t.Fatal(e)
	}
	items := list()
	if len(items) != 1 || !strings.Contains(string(items[0].Input[0]), "from phone") || len(s.prompts(owner.Device)) != 0 {
		t.Fatal("phone submission not exclusive to native queue")
	}
	phoneID := items[0].ID
	call("add", M{"clientUserMessageId": "desktop-1", "input": Text("from desktop"), "responsesapiClientMetadata": M{"note": "private-marker"}})
	items = list()
	if len(items) != 2 {
		t.Fatal("desktop submit missing")
	}
	deskID := items[1].ID
	view := read(owner)
	b, _ := json.Marshal(view.Queue)
	if len(view.Queue) != 2 || view.Queue[1].Text != "from desktop" || view.Queue[1].Origin != "desktop" || strings.Contains(string(b), "private-marker") {
		t.Fatal("native queue display")
	}
	if len(read(operator).Queue) != 0 || len(read(QueueAccess{}).Queue) != 0 {
		t.Fatal("role leak")
	}
	if e := act(operator, "remove", view.Queue[1].Key, ""); e != ErrStale {
		t.Fatal("operator changed desktop")
	}
	if e := act(owner, "first", view.Queue[1].Key, ""); e != nil {
		t.Fatal(e)
	}
	if rows := list(); len(rows) != 2 || rows[0].ID != deskID || rows[1].ID != phoneID {
		t.Fatal("desktop did not see mobile reorder")
	}
	if e := act(owner, "edit", view.Queue[1].Key, "edited by phone"); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(list()[0].Input[0]), "edited by phone") {
		t.Fatal("desktop did not see edit")
	}
	if !strings.Contains(string(call("list", M{})), "private-marker") {
		t.Fatal("metadata lost")
	}
	view = read(owner)
	call("update", M{"queuedSubmissionId": phoneID, "input": Text("edited by desktop")})
	if e := act(owner, "edit", view.Queue[1].Key, "stale"); e != ErrStale {
		t.Fatal("stale overwrite")
	}
	now := read(owner)
	if now.Stamp == view.Stamp || now.Queue[1].Text != "edited by desktop" {
		t.Fatal("phone did not refresh")
	}
	// Restart just the phone connection while both messages are pending.
	phone.Close()
	connect()
	now = read(owner)
	if len(now.Queue) != 2 || now.Queue[1].Origin != "phone" {
		t.Fatal("lost native queue on reconnect")
	}
	call("reorder", M{"queuedSubmissionIds": []string{phoneID, deskID}})
	now = read(owner)
	if now.Queue[0].Origin != "phone" {
		t.Fatal("desktop reorder not reflected")
	}
	w.DropPrompts(owner.Device)
	if rows := list(); len(rows) != 1 || rows[0].ID != deskID {
		t.Fatal("revocation removed wrong entry")
	}
	if e := act(owner, "remove", now.Queue[1].Key, ""); e != nil {
		t.Fatal(e)
	}
	if len(list()) != 0 {
		t.Fatal("mobile delete not reflected")
	}
}
