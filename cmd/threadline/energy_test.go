package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func TestSleepPolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "energy.json")
	job := newEnergy(path)
	var power, starts, ends atomic.Int32
	job.power = func(context.Context) bool { return power.Load() == 1 }
	job.start = func() (func(), <-chan struct{}, error) {
		starts.Add(1)
		return func() { ends.Add(1) }, make(chan struct{}), nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	closed := make(chan struct{})
	go func() { defer close(closed); job.watch(ctx) }()
	set := func(mode string, count int, want string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("\""+mode+"\""), 0600); err != nil {
			t.Fatal(err)
		}
		job.update(count)
		for i := 0; i < 120; i++ {
			if job.status() == want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("%s/%d: got %s want %s", mode, count, job.status(), want)
	}
	if job.policy() != "off" {
		t.Fatal("must be opt-in")
	}
	set("ac", 1, "battery")
	if starts.Load() != 0 {
		t.Fatal("battery assertion")
	}
	set("off", 1, "off")
	power.Store(1)
	set("ac", 2, "awake")
	set("ac", 1, "awake")
	set("ac", 0, "ac")
	if starts.Load() != 1 || ends.Load() != 1 {
		t.Fatal("unbalanced concurrent tasks")
	}
	power.Store(0)
	set("always", 1, "awake")
	set("off", 1, "off")
	set("always", 1, "awake")
	cancel()
	<-closed
	if starts.Load() != 3 || ends.Load() != 3 {
		t.Fatal("leaked after stop")
	}
	if err := os.Chmod(path, 0644); err != nil || job.policy() != "off" {
		t.Fatal("accepted untrusted policy")
	}
}

func TestLocalIdleAssertion(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("macOS only")
	}
	if !externalPower(context.Background()) {
		t.Skip("unplugged")
	}
	stop, done, err := startAssertion()
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
		t.Fatal("assertion exited early")
	case <-time.After(180 * time.Millisecond):
	}
	stop()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("assertion still held")
	}
}
