package relay

import (
	"context"
	"github.com/gorilla/websocket"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestReverse(t *testing.T) {
	key := "abcdefghijklmnopqrstuvwxyz123456789"
	h := &Hub{Key: key}
	edge := httptest.NewTLSServer(h)
	dialer := websocket.Dialer{TLSClientConfig: edge.Client().Transport.(*http.Transport).TLSClientConfig.Clone(), HandshakeTimeout: 4 * time.Second}
	defer edge.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go connect(ctx, edge.URL, key, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws" {
			up := websocket.Upgrader{}
			c, err := up.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer c.Close()
			k, b, err := c.ReadMessage()
			if err == nil {
				c.WriteMessage(k, b)
			}
			return
		}
		io.WriteString(w, r.Host+r.URL.Path)
	}), dialer, nil)
	for i := 0; i < 80; i++ {
		h.mu.RLock()
		ok := h.active != nil
		h.mu.RUnlock()
		if ok {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, _ := http.NewRequest("GET", edge.URL+"/demo", nil)
			req.Host = "demo.example.org"
			r, e := edge.Client().Do(req)
			if e != nil {
				t.Error(e)
				return
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			if string(b) != "demo.example.org/demo" {
				t.Error(string(b))
			}
		}()
	}
	wg.Wait()
	ws, _, err := dialer.Dial("ws"+strings.TrimPrefix(edge.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err = ws.WriteMessage(websocket.TextMessage, []byte("hmr")); err != nil {
		t.Fatal(err)
	}
	_, b, err := ws.ReadMessage()
	if err != nil || string(b) != "hmr" {
		t.Fatal("relay upgrade", err)
	}
	if err := connect(ctx, edge.URL, key+"invalid", http.NotFoundHandler(), dialer, nil); err == nil {
		t.Fatal("wrong key accepted")
	}
}

func TestRelayReconnect(t *testing.T) {
	for i, want := range []int{1, 2, 4, 8, 15, 15} {
		if retryDelay(i) != time.Duration(want)*time.Second {
			t.Fatal("backoff", i)
		}
	}
	h := &Hub{Key: strings.Repeat("X", 32)}
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	states := make(chan bool, 8)
	expectState := func(want bool) {
		t.Helper()
		select {
		case got := <-states:
			if got != want {
				t.Fatal("wrong relay status", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("missing relay status", want)
		}
	}
	go Loop(ctx, srv.URL, h.Key, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(204)
	}), nil, "", func(connected bool) { states <- connected })
	await := func() {
		t.Helper()
		for i := 0; i < 100; i++ {
			resp, e := srv.Client().Get(srv.URL + "/ok")
			if e == nil {
				resp.Body.Close()
				if resp.StatusCode == 204 {
					return
				}
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatal("agent did not connect")
	}
	await()
	expectState(true)
	h.mu.RLock()
	old := h.active
	h.mu.RUnlock()
	old.Close()
	expectState(false)
	await()
	expectState(true)
	h.mu.RLock()
	same := h.active == old
	h.mu.RUnlock()
	if same {
		t.Fatal("did not replace disconnected tunnel")
	}
}

func TestRelayBuffersBoundedAndCleared(t *testing.T) {
	p := make(proxyBuffers, 1)
	b := p.Get()
	b[0], b[len(b)-1] = 11, 42
	p.Put(b[:1])
	p.Put(make([]byte, copyBlock))
	if len(p) != 1 {
		t.Fatal("unbounded pool")
	}
	a := p.Get()
	if len(a) != copyBlock || a[0] != 0 || a[copyBlock-1] != 0 {
		t.Fatal("retained preview bytes")
	}
}
