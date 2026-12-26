package bridge

import (
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"syscall"
	"time"
)

// Only check after image activity. Coalesce a burst into one check instead
// of polling an idle Mac or forcing collection for each 512 KiB part.
var pressureCheck atomic.Bool
var nextReclaim atomic.Int64

func (a *App) afterImage() {
	if time.Now().Unix() < nextReclaim.Load() || !pressureCheck.CompareAndSwap(false, true) {
		return
	}
	time.AfterFunc(3*time.Second, func() {
		defer pressureCheck.Store(false)
		level, err := syscall.SysctlUint32("kern.memorystatus_vm_pressure_level")
		if err != nil || level&6 == 0 {
			return
		}
		nextReclaim.Store(time.Now().Unix() + 30)
		a.previews.close()
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		if stats.HeapSys-stats.HeapReleased >= 32<<20 {
			debug.FreeOSMemory()
		}
	})
}
