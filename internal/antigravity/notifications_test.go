//go:build !windows

package antigravity

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecoverResultOncePerDevice(t *testing.T) {
	l, q, _ := fixture(t)
	grants := l.Grants()
	other := grants[0]
	other.Device = "11111111111111111111111111111111"
	l.save(filepath.Join(l.dir(), "grants.json"), append(grants, other))
	start := time.Now()
	w := l.WatchResults(start)
	ev := event{"done", start.Add(time.Second)}
	l.save(l.eventPath(q.Thread), ev)
	var attempts, delivered []string
	available := false
	check := func(g Grant, state string) bool {
		attempts = append(attempts, g.Device)
		return g.Device == q.Device || available
	}
	emit := func(g Grant, state string) {
		if state != "done" {
			t.Fatal(state)
		}
		delivered = append(delivered, g.Device)
	}
	w.Poll(start.Add(4*time.Second), check, emit)
	if len(delivered) != 1 || delivered[0] != q.Device {
		t.Fatal(delivered)
	}
	available = true
	w.Poll(start.Add(8*time.Second), check, emit)
	w.Poll(start.Add(12*time.Second), check, emit)
	if len(attempts) != 3 || len(delivered) != 2 || delivered[1] != other.Device {
		t.Fatal(attempts, delivered)
	}
	restarted := l.WatchResults(start.Add(13 * time.Second))
	restarted.Poll(start.Add(16*time.Second), check, emit)
	if len(delivered) != 2 {
		t.Fatal("replayed a pre-start notification")
	}
}

func TestDropStaleResult(t *testing.T) {
	for _, reason := range []string{"expired", "new round", "unshared", "changed during check", "revoked during check"} {
		t.Run(reason, func(t *testing.T) {
			l, q, _ := fixture(t)
			grants := l.Grants()
			path := filepath.Join(l.dir(), "grants.json")
			start := time.Now()
			w := l.WatchResults(start)
			ev := event{"failed", start.Add(time.Second)}
			l.save(l.eventPath(q.Thread), ev)
			checked := 0
			check := func(g Grant, state string) bool {
				checked++
				if checked == 1 {
					return false
				}
				switch reason {
				case "changed during check":
					l.save(l.eventPath(q.Thread), event{"running", start.Add(9 * time.Second)})
				case "revoked during check":
					write(t, path, []byte("[]"))
				default:
					t.Error("unexpected retry")
				}
				return true
			}
			emit := func(Grant, string) { t.Fatal("stale notification") }
			w.Poll(start.Add(4*time.Second), check, emit)
			if checked != 1 {
				t.Fatal("missed event")
			}
			next := start.Add(8 * time.Second)
			switch reason {
			case "expired":
				next = start.Add(2 * time.Minute)
			case "new round":
				l.save(l.eventPath(q.Thread), event{"running", start.Add(5 * time.Second)})
			case "unshared":
				write(t, path, []byte("[]"))
			}
			w.Poll(next, check, emit)
			l.save(path, grants)
			w.Poll(next.Add(4*time.Second), check, emit)
		})
	}
}

func TestOversizedEventIgnored(t *testing.T) {
	l, q, _ := fixture(t)
	path := l.eventPath(q.Thread)
	write(t, path, []byte(`{"State":"done"}`))
	if err := os.Truncate(path, 2<<20); err != nil {
		t.Fatal(err)
	}
	if ev := l.latest(q.Thread); ev.State != "" {
		t.Fatal("accepted oversized event")
	}
}
