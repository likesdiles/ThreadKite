package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"threadline/internal/platform"
	"time"
)

// Every assertion is bounded both by the lifetime of this agent and a
// watchdog lease. A hung client cannot leave the machine awake indefinitely.
type energy struct {
	path    string
	fixed   string
	current chan int
	mu      sync.Mutex
	state   string
	start   func() (func(), <-chan struct{}, error)
	power   func(context.Context) bool
}

func newEnergy(path string) *energy {
	return &energy{path: path, current: make(chan int, 1), start: startAssertion, power: externalPower}
}

func (e *energy) status() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.state == "" {
		return e.policy()
	}
	return e.state
}

var desktopPower func(string) *energy

func validEnergy(mode string) bool {
	return mode == "" || mode == "off" || mode == "ac" || mode == "always"
}

func (e *energy) policy() string {
	if e.fixed != "" && validEnergy(e.fixed) {
		return e.fixed
	}
	st, err := os.Lstat(e.path)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 || st.Size() > 32 || !platform.Owned(e.path, st) {
		return "off"
	}
	data, err := os.ReadFile(e.path)
	var mode string
	if err != nil || json.Unmarshal(data, &mode) != nil || (mode != "ac" && mode != "always") {
		return "off"
	}
	return mode
}
func externalPower(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	p := exec.CommandContext(ctx, "/usr/bin/pmset", "-g", "batt")
	p.Env = []string{"LC_ALL=C"}
	b, err := p.Output()
	return err == nil && strings.Contains(strings.SplitN(string(b), "\n", 2)[0], "'AC Power'")
}
func startAssertion() (func(), <-chan struct{}, error) {
	p := exec.Command("/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()), "-t", "90")
	if err := p.Start(); err != nil {
		return nil, nil, err
	}
	done := make(chan struct{})
	go func() { p.Wait(); close(done) }()
	return func() { p.Process.Kill(); <-done }, done, nil
}
func (e *energy) update(n int) {
	select {
	case <-e.current:
	default:
	}
	e.current <- n
}
func (e *energy) watch(ctx context.Context) {
	var stop func()
	var done <-chan struct{}
	var until, timeToCheck time.Time
	var plugged bool
	release := func() {
		if stop != nil {
			stop()
			stop = nil
			done = nil
		}
	}
	defer release()
	watchdog := time.NewTimer(40 * time.Second)
	defer watchdog.Stop()
	for {
		count := 0
		select {
		case <-ctx.Done():
			return
		case <-watchdog.C:
		case <-done:
			stop, done = nil, nil
			e.mu.Lock()
			e.state = "failed"
			e.mu.Unlock()
			continue
		case count = <-e.current:
		}
		mode := e.policy()
		state := mode
		active := count > 0 && mode != "off"
		if active && mode == "ac" {
			if time.Now().After(timeToCheck) {
				plugged = e.power(ctx)
				timeToCheck = time.Now().Add(12 * time.Second)
			}
			if !plugged {
				active = false
				state = "battery"
			}
		} else {
			timeToCheck = time.Time{}
		}
		if !active || time.Now().After(until) {
			release()
		}
		if active && stop == nil {
			var err error
			stop, done, err = e.start()
			if err != nil {
				state = "failed"
			} else {
				until = time.Now().Add(65 * time.Second)
			}
		}
		if stop != nil {
			state = "awake"
		}
		e.mu.Lock()
		e.state = state
		e.mu.Unlock()
		if count > 0 {
			watchdog.Reset(40 * time.Second)
		} else {
			watchdog.Stop()
		}
	}
}

func managedEnergy(path string) bool { return runtime.GOOS == "darwin" && path != "" }
