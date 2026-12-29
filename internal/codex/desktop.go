package codex

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"runtime"
	"time"
)

type writerState int

const (
	writerUnknown writerState = iota
	writerFree
	writerHeld
)

var threadUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Only the default local control socket shares a known CODEX_HOME with the
// desktop. Never inspect the user's lock directory for a custom or lab server.
func localWriterDirectory(socket string) string {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		return ""
	}
	home, err := homeDirectory()
	if err != nil || socket != filepath.Join(home, "app-server-control", "app-server-control.sock") {
		return ""
	}
	return filepath.Join(home, "thread-writer-locks")
}

// When another App Server owns the writer, the local history reader labels
// an unfinished turn interrupted. An actual interrupt has a completion time.
func externalRunning(t Turn) bool {
	return t.ID != "" && t.CompletedAt == nil && (t.Status == "inProgress" ||
		(t.Status == "interrupted" && t.StartedAt > 0))
}

func (c *Client) externalStatus(ctx context.Context, rows []Summary) {
	if c.writerDir == "" {
		return
	}
	ctx, stop := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer stop()
	for i := range rows {
		t := &rows[i]
		if t.Joined || t.Status.Type != "notLoaded" || c.writer(t.ID) != writerHeld {
			continue
		}
		t.External = true
		if ctx.Err() != nil {
			continue
		}
		// Metadata only. Do not read history for ordinary offline rows.
		raw, err := c.Call(ctx, "thread/turns/list", M{"threadId": t.ID, "limit": 1, "sortDirection": "desc", "itemsView": "notLoaded", "deferImages": true})
		var latest struct{ Data []Turn }
		if err == nil && json.Unmarshal(raw, &latest) == nil && len(latest.Data) == 1 &&
			externalRunning(latest.Data[0]) && c.writer(t.ID) == writerHeld {
			t.Status.Type = "active"
		}
	}
}

// An explicit owner action may load released local history. Never resume a
// thread still owned by another process. Codex remains the final lock arbiter.
func (w *Workspace) Restore(ctx context.Context, id string) error {
	if !w.Shared || !w.Control || w.Lab || (w.Root == "" && !w.Includes(id)) || w.Client == nil || w.Client.writer(id) != writerFree {
		return ErrStale
	}
	// Only restore an unarchived, interactive thread in the approved project.
	// Don't let an old browser tab re-open a different ChatGPT account's task.
	version := w.Client.accountVersion.Load()
	mode := w.Client.AccountMode(ctx)
	if mode == AccountUnknown || mode == AccountRequired {
		return ErrStale
	}
	params := M{"cwd": w.Root, "modelProviders": []string{}, "includedThreadIds": []string{id}, "limit": 1}
	if w.Projectless != nil {
		delete(params, "cwd")
	}
	if mode == AccountChatGPT {
		params["currentAccountOnly"] = true
	}
	raw, err := w.Client.Call(ctx, "thread/list", params)
	var result struct{ Data []struct{ ID, Cwd string } }
	if err != nil || json.Unmarshal(raw, &result) != nil || len(result.Data) != 1 || result.Data[0].ID != id ||
		!w.allowed(id, result.Data[0].Cwd) || w.Client.accountVersion.Load() != version {
		return ErrStale
	}
	s, err := w.open(ctx, id, accessRestore)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.writable {
		return ErrStale
	}
	return nil
}
