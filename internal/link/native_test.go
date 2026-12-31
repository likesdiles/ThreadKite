package link

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func readBatch(t *testing.T, f *Feed, d Device, prev Batch) Batch {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"epoch": prev.Epoch, "after": prev.After})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, err := f.Next(ctx, d, "native.wait", raw, func(id string) bool { return id == "extra" })
	if err != nil {
		t.Fatal(err)
	}
	return out.(Batch)
}

func TestNativeScopeAndRecovery(t *testing.T) {
	f := new(Feed)
	owner := Device{ID: "a", Role: "owner"}
	operator := Device{ID: "b", Role: "operator"}
	for _, op := range []string{"native.wait", "native.test", "unknown"} {
		if _, e := f.Next(context.Background(), Device{Role: "reader"}, op, json.RawMessage("{}"), nil); e != Denied {
			t.Fatal("reader admitted")
		}
	}
	shared, private := f.Sender("common", false), f.Sender("extra", true)
	shared("done", "before")
	start := readBatch(t, f, owner, Batch{})
	if len(start.Events) != 0 || start.After != 1 {
		t.Fatal("initial backlog")
	}
	if _, e := f.Next(context.Background(), owner, "native.test", nil, nil); e != nil {
		t.Fatal(e)
	}
	private("question", "secret")
	f.Sender("hidden", true)("failed", "hidden")
	shared("approval", "shared")
	a, b := readBatch(t, f, owner, start), readBatch(t, f, operator, start)
	if a.After != 5 || len(a.Events) != 3 || a.Events[0].Kind != "test" || a.Events[1].Thread != "secret" || len(b.Events) != 1 || b.Events[0].Thread != "shared" {
		t.Fatal(a, b)
	}
	f.RemoveProject("extra")
	if len(readBatch(t, f, owner, start).Events) != 2 {
		t.Fatal("removed project leaked")
	}
	next := new(Feed)
	next.Sender("", false)("failed", "new")
	if r := readBatch(t, next, owner, a); !r.Gap || len(r.Events) != 1 || r.Events[0].Thread != "new" {
		t.Fatal("restart", r)
	}
	f.events[len(f.events)-1].At = time.Now().Add(-11 * time.Minute).UnixMilli()
	if r := readBatch(t, f, operator, start); !r.Gap || len(r.Events) > 0 {
		t.Fatal("expired", r)
	}
	if _, err := f.Next(context.Background(), owner, "native.wait", json.RawMessage(`{"after":-1}`), nil); err != Denied {
		t.Fatal("invalid cursor")
	}
}

func TestNativeBurstAndGap(t *testing.T) {
	f := new(Feed)
	d := Device{Role: "owner"}
	cursor := readBatch(t, f, d, Batch{})
	send := f.Sender("", false)
	for i := 1; i <= 1000; i++ {
		send("approval", strconv.Itoa(i))
	}
	for n := 1; n <= 1000; {
		cursor = readBatch(t, f, d, cursor)
		if len(cursor.Events) == 0 || len(cursor.Events) > 64 || cursor.Gap {
			t.Fatal("batch")
		}
		for _, v := range cursor.Events {
			if v.Seq != int64(n) || v.Thread != strconv.Itoa(n) {
				t.Fatal("lost event", n)
			}
			n++
		}
	}
	for i := 0; i < depth+5; i++ {
		send("done", "buffer")
	}
	if b := readBatch(t, f, d, cursor); !b.Gap || b.Events[0].Seq != 1006 {
		t.Fatal("missing overflow indication")
	}
}

func TestNativeCatchUpAcrossPages(t *testing.T) {
	f := new(Feed)
	d := Device{ID: "device", Role: "operator"}
	start := readBatch(t, f, d, Batch{})
	send := f.Sender("shared", false)
	send("approval", "resolved")
	send("question", "pending")
	send("approval", "private-clear")
	for i := 0; i < 65; i++ {
		send("done", strconv.Itoa(i))
	}
	send("clear", "resolved")
	send("clear", "4")
	send("done", "pending")
	send("approval", "pending")
	f.Sender("extra", true)("clear", "private-clear")
	// Validate correlation without allowing unbounded or arbitrary test content.
	if _, err := f.Next(context.Background(), d, "native.test", json.RawMessage(`{"testId":"user text"}`), nil); err != Denied {
		t.Fatal("invalid test")
	}
	const testID = "1234567890abcdef01234567"
	if _, err := f.Next(context.Background(), d, "native.test", json.RawMessage(`{"testId":"`+testID+`"}`), nil); err != nil {
		t.Fatal(err)
	}
	cursor := start
	got := map[string]string{}
	for page := 0; page < 2; page++ {
		raw, _ := json.Marshal(map[string]any{"epoch": cursor.Epoch, "after": cursor.After, "latest": true})
		ctx, stop := context.WithTimeout(context.Background(), time.Second)
		b, err := f.Next(ctx, d, "native.wait", raw, nil)
		stop()
		if err != nil {
			t.Fatal(err)
		}
		cursor = b.(Batch)
		for _, ev := range cursor.Events {
			if got[ev.Thread] != "" {
				t.Fatal("superseded event", ev)
			}
			got[ev.Thread] = ev.Kind
			if ev.Kind == "test" && ev.TestID != testID {
				t.Fatal("wrong test id")
			}
		}
	}
	if len(got) != 69 || got["resolved"] != "clear" || got["pending"] != "approval" || got["private-clear"] != "approval" || got["4"] != "done" || got[""] != "test" || cursor.After != f.seq {
		t.Fatal(got, cursor.After)
	}
	if raw := readBatch(t, f, d, start); len(raw.Events) != 64 || raw.Events[0].Kind != "approval" {
		t.Fatal("legacy feed changed")
	}
}

func TestNativeImmediateReconnect(t *testing.T) {
	f := new(Feed)
	d := Device{ID: "phone", Role: "owner"}
	cursor := readBatch(t, f, d, Batch{})
	for i := 0; i < 2; i++ {
		raw, _ := json.Marshal(map[string]any{"epoch": cursor.Epoch, "after": cursor.After, "latest": true, "immediate": true})
		ctx, stop := context.WithTimeout(context.Background(), time.Second)
		reply, err := f.Next(ctx, d, "native.wait", raw, nil)
		stop()
		if err != nil {
			t.Fatal(err)
		}
		cursor = reply.(Batch)
		if len(cursor.Events) != i || cursor.After != int64(i) || cursor.Gap {
			t.Fatal("first probe missed pending work", cursor)
		}
		f.Sender("", false)("question", "q")
	}
}

func TestNativeSocketAuthAndReplay(t *testing.T) {
	store, err := Open(":memory:", "lab")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	token, _ := store.Invite("me", "owner")
	id, secret, _ := strings.Cut(token, ".")
	value, err := store.claim(Device{ID: id}, "android")
	if err != nil {
		t.Fatal(err)
	}
	_, secret, _ = strings.Cut(value.(map[string]string)["token"], ".")
	key, _ := box(secret)
	f := new(Feed)
	server := httptest.NewUnstartedServer(nil)
	origin := "http://" + server.Listener.Addr().String()
	begun := make(chan struct{}, 10)
	server.Config.Handler = store.Handler(origin, http.NotFoundHandler(), func(ctx context.Context, d Device, op string, raw json.RawMessage) (any, error) {
		begun <- struct{}{}
		return f.Next(ctx, d, op, raw, nil)
	})
	server.Start()
	defer server.Close()
	url := "ws" + strings.TrimPrefix(origin, "http") + "/api/native/" + id
	dial := func() *websocket.Conn {
		c, _, e := websocket.DefaultDialer.Dial(url, http.Header{"Origin": {origin}})
		if e != nil {
			t.Fatal(e)
		}
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		t.Cleanup(func() { c.Close() })
		return c
	}
	if c, _, e := websocket.DefaultDialer.Dial(url, http.Header{"Origin": {"https://invalid.test"}}); e == nil {
		c.Close()
		t.Fatal("cross-origin")
	}
	seal := func(op string, epoch string) []byte {
		raw, _ := json.Marshal(map[string]any{"epoch": epoch})
		req, _ := json.Marshal(Request{Op: op, Body: raw, At: time.Now().Unix()})
		return key.Seal(nil, nil, req, []byte("tl1:request:"+id))
	}
	send := func(c *websocket.Conn, p []byte) {
		if e := c.WriteMessage(websocket.BinaryMessage, p); e != nil {
			t.Fatal(e)
		}
	}
	denied := func(c *websocket.Conn) {
		if _, _, e := c.ReadMessage(); !websocket.IsCloseError(e, 4003) {
			t.Fatalf("expected denial: %v", e)
		}
	}
	read := func(c *websocket.Conn, p []byte) Batch {
		typ, wire, e := c.ReadMessage()
		if e != nil || typ != websocket.BinaryMessage || strings.Contains(string(wire), "demo-thread") {
			t.Fatal("unencrypted or failed response", e)
		}
		raw, e := key.Open(nil, nil, wire, []byte("tl1:response:"+id+":"+hex.EncodeToString(p[:12])))
		var v struct{ Value Batch }
		if e != nil || json.Unmarshal(raw, &v) != nil || v.Value.Epoch == "" {
			t.Fatal("invalid reply")
		}
		return v.Value
	}
	c := dial()
	first := seal("native.wait", "")
	send(c, first)
	start := read(c, first)
	<-begun
	send(c, first)
	denied(c)
	c = dial()
	send(c, seal("action", ""))
	denied(c)
	if len(begun) > 0 {
		t.Fatal("unexpected control operation")
	}
	c = dial()
	p := seal("native.wait", start.Epoch)
	send(c, p)
	select {
	case <-begun:
	case <-time.After(time.Second):
		t.Fatal("not waiting")
	}
	f.Sender("", false)("question", "demo-thread")
	batch := read(c, p)
	if len(batch.Events) != 1 || batch.Events[0].Kind != "question" {
		t.Fatal("no wakeup")
	}
	req, _ := json.Marshal(Request{Op: "native.wait", Body: json.RawMessage(`{"epoch":"` + batch.Epoch + `","after":1}`), At: time.Now().Unix()})
	send(c, key.Seal(nil, nil, req, []byte("tl1:request:"+id)))
	select {
	case <-begun:
	case <-time.After(time.Second):
		t.Fatal("not waiting")
	}
	if err = store.Revoke(id); err != nil {
		t.Fatal(err)
	}
	f.Sender("", false)("done", "demo-thread")
	denied(c)
}

func TestDesktopNoticesOnlyOnOptedInOwnerDevice(t *testing.T) {
	f := new(Feed)
	d := Device{ID: "me", Role: "owner"}
	start := readBatch(t, f, d, Batch{})
	f.DesktopResult("me", "ag-one", "done")
	f.DesktopResult("them", "ag-two", "failed")
	f.DesktopResult("me", "ag-three", "running")
	for _, tc := range []struct {
		dev             Device
		supports, grant bool
		want            int
	}{
		{d, true, true, 1}, {d, false, true, 0}, {d, true, false, 0}, {Device{ID: "me", Role: "operator"}, true, true, 0},
	} {
		raw, _ := json.Marshal(map[string]any{"epoch": start.Epoch, "antigravity": tc.supports, "immediate": true})
		value, err := f.Next(t.Context(), tc.dev, "native.wait", raw, func(project string) bool { return tc.grant && project == "desktop:ag-one" })
		if err != nil {
			t.Fatal(err)
		}
		events := value.(Batch).Events
		if len(events) != tc.want || tc.want > 0 && (events[0].Kind != "agDone" || events[0].Thread != "ag-one") {
			t.Fatalf("unexpected desktop event %v", events)
		}
	}
}

func TestDesktopApprovalsRequireLiveGrant(t *testing.T) {
	f := new(Feed)
	d := Device{ID: "me", Role: "owner"}
	start := readBatch(t, f, d, Batch{})
	f.DesktopResult("me", "ag-pending", "review")
	raw, _ := json.Marshal(map[string]any{"epoch": start.Epoch, "antigravity": true, "immediate": true, "latest": true})
	read := func(live bool) []Event {
		res, err := f.Wait(t.Context(), d, "native.wait", raw, projectAccess(func(string) bool { return true }), func(project, thread, kind string) bool {
			return live && project == "desktop:ag-pending" && thread == "ag-pending" && kind == "agApproval"
		})
		if err != nil {
			t.Fatal(err)
		}
		return res.(Batch).Events
	}
	if len(read(false)) != 0 || len(read(true)) != 1 || read(true)[0].Kind != "agApproval" {
		t.Fatal("pending replay")
	}
	f.DesktopResult("me", "ag-pending", "clear")
	if got := read(false); len(got) != 1 || got[0].Kind != "clear" {
		t.Fatal(got)
	}
}
