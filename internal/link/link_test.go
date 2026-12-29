package link

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func pairTestDevice(tb testing.TB, s *Store) (string, string) {
	tb.Helper()
	invite, err := s.Invite("Alice", "owner")
	if err != nil {
		tb.Fatal(err)
	}
	id, key, _ := strings.Cut(invite, ".")
	wire := sealTestRequest(tb, id, key, "claim", `{"name":"phone"}`)
	if _, err := s.serve(context.Background(), id, wire, nil); err != nil {
		tb.Fatal(err)
	}
	if err := s.db.QueryRow("SELECT secret FROM devices WHERE id=?", id).Scan(&key); err != nil {
		tb.Fatal(err)
	}
	return id, key
}

func sealTestRequest(tb testing.TB, id, key, op, body string) []byte {
	tb.Helper()
	a, err := box(key)
	if err != nil {
		tb.Fatal(err)
	}
	b, err := json.Marshal(Request{Op: op, At: time.Now().Unix(), Body: json.RawMessage(body)})
	if err != nil {
		tb.Fatal(err)
	}
	return a.Seal(nil, nil, b, []byte("tl1:request:"+id))
}

func TestOpenDiskPragmasAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.sqlite")
	s, err := Open(path, "project-a")
	if err != nil {
		t.Fatal(err)
	}

	var journalMode string
	if err := s.db.QueryRow("PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Fatalf("journal_mode = %q, want wal", journalMode)
	}

	var syncMode int
	if err := s.db.QueryRow("PRAGMA synchronous").Scan(&syncMode); err != nil {
		t.Fatal(err)
	}
	if syncMode != 2 {
		t.Fatalf("synchronous = %d, want 2 (FULL)", syncMode)
	}

	var busyTimeout int
	if err := s.db.QueryRow("PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatal(err)
	}
	if busyTimeout != 4000 {
		t.Fatalf("busy_timeout = %d, want 4000", busyTimeout)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("db permissions = %o, want 0600", perm)
	}

	// Write a record, then close and ensure WAL checkpointing leaves no growing sidecar.
	if _, err := s.Invite("Alice", "owner"); err != nil {
		t.Fatal(err)
	}
	s.Close()

	if walInfo, err := os.Stat(path + "-wal"); err == nil && walInfo.Size() != 0 {
		t.Fatalf("expected checkpointed/empty WAL after Close, got size %d", walInfo.Size())
	}

	// Verify :memory: still opens and closes cleanly.
	mem, err := Open(":memory:", "project-a")
	if err != nil {
		t.Fatal(err)
	}
	mem.Close()
}

func TestRevocationBeforeDispatch(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "device.sqlite"), "project-a")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	id, secret := pairTestDevice(t, s)
	// Simulate a concurrent revocation after authentication, before dispatch.
	if _, err := s.db.Exec("CREATE TRIGGER revoke_before_dispatch AFTER INSERT ON seen BEGIN DELETE FROM devices WHERE id=NEW.id; END"); err != nil {
		t.Fatal(err)
	}
	_, err = s.serve(t.Context(), id, sealTestRequest(t, id, secret, "home", "{}"),
		func(context.Context, Device, string, json.RawMessage) (any, error) {
			t.Fatal("revoked device reached the action handler")
			return nil, nil
		})
	if err != Denied {
		t.Fatalf("expected denied, got %v", err)
	}
}

func TestDiskReplayAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "replay.sqlite")
	s, err := Open(path, "project-a")
	if err != nil {
		t.Fatal(err)
	}
	id, key := pairTestDevice(t, s)
	wire := sealTestRequest(t, id, key, "home", `{}`)
	fn := func(context.Context, Device, string, json.RawMessage) (any, error) {
		return "ok", nil
	}

	if _, err := s.serve(context.Background(), id, wire, fn); err != nil {
		t.Fatalf("first serve failed: %v", err)
	}
	if _, err := s.serve(context.Background(), id, wire, fn); err == nil {
		t.Fatal("expected immediate replay to fail")
	}
	s.Close()

	reopened, err := Open(path, "project-a")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if _, err := reopened.serve(context.Background(), id, wire, fn); err == nil {
		t.Fatal("expected replay after reopen to fail")
	}
}

func TestDiskDualHandleRevokeAndReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dual.sqlite")
	s1, err := Open(path, "project-a")
	if err != nil {
		t.Fatal(err)
	}
	defer s1.Close()

	s2, err := Open(path, "project-a")
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()

	fn := func(context.Context, Device, string, json.RawMessage) (any, error) {
		return "ok", nil
	}

	// Test Revoke from second handle immediately rejects requests on first handle.
	id1, key1 := pairTestDevice(t, s1)
	if _, err := s1.serve(context.Background(), id1, sealTestRequest(t, id1, key1, "home", `{}`), fn); err != nil {
		t.Fatalf("serve before revoke failed: %v", err)
	}
	if err := s2.Revoke(id1); err != nil {
		t.Fatalf("revoke on second handle failed: %v", err)
	}
	if _, err := s1.serve(context.Background(), id1, sealTestRequest(t, id1, key1, "home", `{}`), fn); err == nil {
		t.Fatal("expected request on first handle to fail immediately after Revoke on second handle")
	}

	// Test Reset from second handle immediately rejects requests on first handle.
	id2, key2 := pairTestDevice(t, s1)
	if _, err := s1.serve(context.Background(), id2, sealTestRequest(t, id2, key2, "home", `{}`), fn); err != nil {
		t.Fatalf("serve before reset failed: %v", err)
	}
	if err := s2.Reset(); err != nil {
		t.Fatalf("reset on second handle failed: %v", err)
	}
	if _, err := s1.serve(context.Background(), id2, sealTestRequest(t, id2, key2, "home", `{}`), fn); err == nil {
		t.Fatal("expected request on first handle to fail immediately after Reset on second handle")
	}
}

func BenchmarkServeDisk(b *testing.B) {
	noop := func(context.Context, Device, string, json.RawMessage) (any, error) {
		return map[string]any{"ok": true}, nil
	}

	b.Run("Read", func(b *testing.B) {
		path := filepath.Join(b.TempDir(), "bench-read.sqlite")
		s, err := Open(path, "project-a")
		if err != nil {
			b.Fatal(err)
		}
		defer s.Close()
		id, key := pairTestDevice(b, s)
		a, err := box(key)
		if err != nil {
			b.Fatal(err)
		}
		payload, err := json.Marshal(Request{Op: "timeline", At: time.Now().Unix(), Body: json.RawMessage(`{}`)})
		if err != nil {
			b.Fatal(err)
		}
		aad := []byte("tl1:request:" + id)
		ctx := context.Background()

		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			wire := a.Seal(nil, nil, payload, aad)
			if _, err := s.serve(ctx, id, wire, noop); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("AuditedFiles", func(b *testing.B) {
		path := filepath.Join(b.TempDir(), "bench-audit.sqlite")
		s, err := Open(path, "project-a")
		if err != nil {
			b.Fatal(err)
		}
		defer s.Close()
		id, key := pairTestDevice(b, s)
		a, err := box(key)
		if err != nil {
			b.Fatal(err)
		}
		payload, err := json.Marshal(Request{Op: "files", At: time.Now().Unix(), Body: json.RawMessage(`{}`)})
		if err != nil {
			b.Fatal(err)
		}
		aad := []byte("tl1:request:" + id)
		ctx := context.Background()

		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			wire := a.Seal(nil, nil, payload, aad)
			if _, err := s.serve(ctx, id, wire, noop); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("Concurrent4", func(b *testing.B) {
		path := filepath.Join(b.TempDir(), "bench-concurrent.sqlite")
		s, err := Open(path, "project-a")
		if err != nil {
			b.Fatal(err)
		}
		defer s.Close()
		id, key := pairTestDevice(b, s)
		a, err := box(key)
		if err != nil {
			b.Fatal(err)
		}
		payload, err := json.Marshal(Request{Op: "timeline", At: time.Now().Unix(), Body: json.RawMessage(`{}`)})
		if err != nil {
			b.Fatal(err)
		}
		aad := []byte("tl1:request:" + id)
		ctx := context.Background()

		var idx atomic.Int64
		var firstErr atomic.Value
		var wg sync.WaitGroup

		b.ResetTimer()
		for g := 0; g < 4; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					if idx.Add(1) > int64(b.N) {
						return
					}
					wire := a.Seal(nil, nil, payload, aad)
					if _, err := s.serve(ctx, id, wire, noop); err != nil {
						firstErr.CompareAndSwap(nil, err)
						return
					}
				}
			}()
		}
		wg.Wait()
		b.StopTimer()
		if errVal := firstErr.Load(); errVal != nil {
			b.Fatal(errVal.(error))
		}
	})
}

func TestPairOnceReplayAndRevoke(t *testing.T) {
	s, e := Open(":memory:", "project-a")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	invite, e := s.Invite("Alice", "owner")
	if e != nil {
		t.Fatal(e)
	}
	id, key, _ := strings.Cut(invite, ".")
	seal := func(key, op string) []byte {
		a, _ := box(key)
		b, _ := json.Marshal(Request{Op: op, At: time.Now().Unix(), Body: json.RawMessage(`{"name":"phone"}`)})
		return a.Seal(nil, nil, b, []byte("tl1:request:"+id))
	}
	ctx := context.Background()
	b := seal(key, "claim")
	if _, e = s.serve(ctx, id, b, nil); e != nil {
		t.Fatal(e)
	}
	if _, e = s.serve(ctx, id, seal(key, "claim"), nil); e == nil {
		t.Fatal("claim reuse")
	}
	if e = s.db.QueryRow("select secret from devices where id=?", id).Scan(&key); e != nil {
		t.Fatal(e)
	}
	data := seal(key, "home")
	called := 0
	fn := func(context.Context, Device, string, json.RawMessage) (any, error) {
		called++
		return "private results", nil
	}
	s.scope = "project-b"
	if _, e = s.serve(ctx, id, data, fn); e == nil {
		t.Fatal("scope")
	}
	s.scope = "project-a"
	out, e := s.serve(ctx, id, data, fn)
	if e != nil || strings.Contains(string(out), "private results") {
		t.Fatal("encryption")
	}
	if _, e = s.serve(ctx, id, data, fn); e == nil {
		t.Fatal("replay")
	}
	if e = s.Revoke(id); e != nil {
		t.Fatal(e)
	}
	if _, e = s.serve(ctx, id, seal(key, "home"), fn); e == nil || called != 1 {
		t.Fatal("revocation")
	}
}

func TestCancelInviteOnlyPendingInScope(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.sqlite")
	open := func(scope string) *Store {
		s, err := Open(path, scope)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	worker, panel, other := open("desk"), open("desk"), open("elsewhere")
	invite := func() (string, []byte) {
		code, err := panel.Invite("owner", "owner")
		if err != nil {
			t.Fatal(err)
		}
		id, key, _ := strings.Cut(code, ".")
		return id, sealTestRequest(t, id, key, "claim", `{"name":"test phone"}`)
	}
	id, wire := invite()
	if err := panel.CancelInvite(id); err != nil {
		t.Fatal(err)
	}
	if _, err := worker.serve(context.Background(), id, wire, nil); err == nil {
		t.Fatal("dismissed invitation accepted")
	}
	select {
	case <-worker.Paired():
		t.Fatal("failed claim emitted a notification")
	default:
	}
	id, wire = invite()
	if err := other.CancelInvite(id); err != nil {
		t.Fatal(err)
	}
	if _, err := worker.serve(context.Background(), id, wire, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-worker.Paired():
	default:
		t.Fatal("missing pairing notification")
	}
	if err := panel.CancelInvite(id); err != nil || !panel.Active(id) {
		t.Fatal("late cancellation affected a paired device", err)
	}
}

func TestPendingOwnerInvite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.sqlite")
	s, err := Open(path, "first")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	other, err := Open(path, "other")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	for _, mode := range []string{"cancel", "expired", "claimed", "reader"} {
		role := "owner"
		if mode == "reader" {
			role = mode
		}
		token, err := s.Invite("test", role)
		if err != nil {
			t.Fatal(err)
		}
		id, _, _ := strings.Cut(token, ".")
		if v, e := other.PendingOwnerInvite(id); v != "" || e != Denied {
			t.Fatal("cross-scope invite")
		}
		if role == "owner" {
			if v, e := s.PendingOwnerInvite(id); v != token || e != nil {
				t.Fatal("copy must reuse the active invitation")
			}
		}
		switch mode {
		case "cancel":
			err = s.CancelInvite(id)
		case "expired":
			_, err = s.db.Exec("UPDATE devices SET issued=unixepoch()-301 WHERE id=?", id)
		case "claimed":
			_, err = s.claim(Device{ID: id, Role: role}, "phone")
		}
		if err != nil {
			t.Fatal(err)
		}
		if v, e := s.PendingOwnerInvite(id); v != "" || e != Denied {
			t.Fatal(mode)
		}
	}
}
