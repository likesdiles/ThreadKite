package main

import (
	"context"
	"errors"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var kernelPower = windows.NewLazySystemDLL("kernel32.dll")
var getPower = kernelPower.NewProc("GetSystemPowerStatus")
var executionState = kernelPower.NewProc("SetThreadExecutionState")

func init() {
	localVolume = func(path string) bool {
		if len(path) < 3 || path[1] != ':' || path[2] != '\\' {
			return false
		}
		root, err := windows.UTF16PtrFromString(path[:3])
		return err == nil && windows.GetDriveType(root) == windows.DRIVE_FIXED
	}
	desktopPower = func(mode string) *energy {
		e := newEnergy("")
		e.fixed = mode
		e.power = windowsPluggedIn
		e.start = windowsAssertion
		return e
	}
}

func windowsPluggedIn(context.Context) bool {
	// SYSTEM_POWER_STATUS. Unknown AC status must behave like battery.
	var status struct {
		ACLineStatus, BatteryFlag, BatteryLifePercent, SystemStatusFlag byte
		BatteryLifeTime, BatteryFullLifeTime                            uint32
	}
	ok, _, _ := getPower.Call(uintptr(unsafe.Pointer(&status)))
	return ok != 0 && status.ACLineStatus == 1
}

// SetThreadExecutionState is per OS thread. Release it on the same thread,
// even if the task watcher stalls. Do not force the screen to stay on.
func windowsAssertion() (func(), <-chan struct{}, error) {
	const continuous = 0x80000000
	const systemRequired = 0x1
	started := make(chan bool, 1)
	done, stop := make(chan struct{}), make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer close(done)
		prev, _, _ := executionState.Call(continuous | systemRequired)
		started <- prev != 0
		if prev != 0 {
			select {
			case <-time.After(90 * time.Second):
			case <-stop:
			}
			if ok, _, _ := executionState.Call(continuous); ok == 0 {
				// Exit with the thread still locked so Go retires it.
				return
			}
		}
		runtime.UnlockOSThread()
	}()
	if !<-started {
		return nil, nil, errors.New("无法申请阻止自动睡眠")
	}
	return func() { close(stop); <-done }, done, nil
}
