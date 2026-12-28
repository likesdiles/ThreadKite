package codex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCompatibilityShapeAndCache(t *testing.T) {
	c := &Client{done: make(chan struct{}), version: serverVersion(json.RawMessage(`{"userAgent":"codex/0.180.0-alpha.5.1 private-host"}`))}
	replies := map[string]M{
		"thread/loaded/list": {"data": []string{"private-id"}},
		"thread/list":        {"items": []M{}},
		"model/list":         {"data": []M{{"name": "private"}}},
		"account/read":       {"requiresOpenaiAuth": false},
	}
	mock := &compatRPC{client: c, replies: replies}
	c.ws = mock
	v := c.Compatibility(context.Background())
	if v.Version != "0.180.0-alpha.5.1" || !v.Loaded || v.Models || !v.Account || v.History || v.Report() == nil {
		t.Fatal(v)
	}
	payload, _ := json.Marshal(v)
	if strings.Contains(string(payload), "private") {
		t.Fatal("metadata leak")
	}
	if c.Compatibility(context.Background()) != v || mock.calls != 4 {
		t.Fatal("duplicate probe")
	}
}

type compatRPC struct {
	client  *Client
	replies map[string]M
	calls   int
}

func (*compatRPC) Close() error                     { return nil }
func (*compatRPC) SetWriteDeadline(time.Time) error { return nil }
func (*compatRPC) ReadJSON(any) error               { return nil }
func (s *compatRPC) WriteJSON(value any) error {
	s.calls++
	q := value.(M)
	id, _ := json.Marshal(q["id"])
	result, _ := json.Marshal(s.replies[q["method"].(string)])
	ch, _ := s.client.pending.Load(string(id))
	ch.(chan Message) <- Message{ID: id, Result: result}
	return nil
}

func TestDesktopCLIResolution(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	previous := BundledCLI
	t.Cleanup(func() { BundledCLI = previous })

	store := filepath.Join(dir, "Store install", "codex.exe")
	if err := os.Mkdir(filepath.Dir(store), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store, nil, 0700); err != nil {
		t.Fatal(err)
	}
	BundledCLI = func() (string, error) { return store, nil }
	cmd, err := CLI("app-server", "--listen", "stdio://")
	if err != nil || cmd.Path != store || strings.Join(cmd.Args[1:], " ") != "app-server --listen stdio://" {
		t.Fatalf("desktop CLI fallback: %v, %v", cmd, err)
	}
	if os.Getenv("PATH") != dir {
		t.Fatal("desktop CLI leaked into the environment")
	}

	name := "codex"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	preferred := filepath.Join(dir, name)
	if err := os.WriteFile(preferred, nil, 0700); err != nil {
		t.Fatal(err)
	}
	BundledCLI = func() (string, error) {
		t.Fatal("queried Store despite a CLI on PATH")
		return "", os.ErrNotExist
	}
	if cmd, err := CLI(); err != nil || !strings.EqualFold(cmd.Path, preferred) {
		t.Fatalf("PATH CLI: %v, %v", cmd, err)
	}
}
