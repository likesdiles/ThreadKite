package main

import (
	"testing"
	"time"
)

func TestDesktopPower(t *testing.T) {
	e := desktopPower("ac")
	if e.policy() != "ac" || desktopPower("off").policy() != "off" {
		t.Fatal("bad Windows energy policy")
	}
	_ = e.power(t.Context())
	stop, done, err := e.start()
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
		t.Fatal("sleep assertion not held")
	case <-time.After(50 * time.Millisecond):
	}
	stop()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("sleep assertion not released")
	}
}
