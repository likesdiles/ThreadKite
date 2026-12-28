package workspace

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var kernel = windows.NewLazySystemDLL("kernel32.dll")
var setAttribute = kernel.NewProc("UpdateProcThreadAttribute")

func TerminalAvailable() bool {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return false
	}
	info, err := os.Stat(filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"))
	return err == nil && info.Mode().IsRegular() && kernel.NewProc("CreatePseudoConsole").Find() == nil && kernel.NewProc("ClosePseudoConsole").Find() == nil
}

// The console and its job belong to one paired device in one project.
// Close the job before closing ConPTY. ClosePseudoConsole can block until a
// concurrent reader has drained all of the remaining terminal output.
type winTerminal struct {
	input, output *os.File
	console, job  windows.Handle
	once          sync.Once
}

func (p *winTerminal) Read(b []byte) (int, error) { return p.output.Read(b) }
func (p *winTerminal) Write(b []byte) (int, error) {
	data := bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	data = bytes.ReplaceAll(data, []byte("\n"), []byte("\r"))
	if n, e := p.input.Write(data); e != nil {
		return 0, e
	} else if n != len(data) {
		return 0, io.ErrShortWrite
	}
	return len(b), nil
}
func (p *winTerminal) Close() error {
	p.once.Do(func() {
		windows.CloseHandle(p.job)
		go func() {
			p.input.Close()
			windows.ClosePseudoConsole(p.console)
			p.output.Close()
		}()
	})
	return nil
}

func startTerminal(dir string) (io.ReadWriteCloser, error) {
	if !TerminalAvailable() {
		return nil, errors.New("ConPTY 需要 Windows 10 1809 或更高版本")
	}
	system, e := windows.GetSystemDirectory()
	if e != nil {
		return nil, e
	}
	shell := filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe")
	exe, e := windows.UTF16PtrFromString(shell)
	if e != nil {
		return nil, e
	}
	cwd, e := windows.UTF16PtrFromString(dir)
	if e != nil {
		return nil, e
	}
	// The web client sends complete lines. Keep Windows PowerShell from
	// auto-loading PSReadLine and redrawing the input via cursor movements
	// that require a local terminal emulator.
	const initShell = `Remove-Module PSReadLine -ErrorAction SilentlyContinue; function global:PSConsoleHostReadLine { [Console]::ReadLine() }; [Console]::InputEncoding = [Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)`
	line, e := windows.UTF16PtrFromString(windows.ComposeCommandLine([]string{
		shell, "-NoLogo", "-NoProfile", "-NoExit", "-Command", initShell,
	}))
	if e != nil {
		return nil, e
	}
	job, e := windows.CreateJobObject(nil, nil)
	if e != nil {
		return nil, e
	}
	ready := false
	defer func() {
		if !ready {
			windows.CloseHandle(job)
		}
	}()
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, e = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); e != nil {
		return nil, e
	}

	// Only ConPTY receives the console ends. Neither the shell nor its
	// children should inherit handles that could keep a pipe alive.
	pipe := func() (*os.File, *os.File, error) {
		var r, w windows.Handle
		if err := windows.CreatePipe(&r, &w, nil, 0); err != nil {
			return nil, nil, err
		}
		return os.NewFile(uintptr(r), "conpty-read"), os.NewFile(uintptr(w), "conpty-write"), nil
	}
	inRead, inWrite, e := pipe()
	if e != nil {
		return nil, e
	}
	defer inRead.Close()
	defer func() {
		if !ready {
			inWrite.Close()
		}
	}()
	outRead, outWrite, e := pipe()
	if e != nil {
		return nil, e
	}
	defer outWrite.Close()
	defer func() {
		if !ready {
			outRead.Close()
		}
	}()
	var console windows.Handle
	e = windows.CreatePseudoConsole(windows.Coord{X: 120, Y: 36}, windows.Handle(inRead.Fd()), windows.Handle(outWrite.Fd()), 0, &console)
	if e != nil {
		return nil, e
	}
	defer func() {
		if !ready {
			outRead.Close()
			windows.ClosePseudoConsole(console)
		}
	}()

	attrs, e := windows.NewProcThreadAttributeList(1)
	if e != nil {
		return nil, e
	}
	defer attrs.Delete()
	// This particular attribute takes the HPCON value, not a pointer to it.
	ok, _, err := setAttribute.Call(uintptr(unsafe.Pointer(attrs.List())), 0, windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, uintptr(console), unsafe.Sizeof(console), 0, 0)
	if ok == 0 {
		return nil, err
	}
	var info windows.StartupInfoEx
	info.Cb = uint32(unsafe.Sizeof(info))
	// Do not copy the resident worker's redirected standard handles.
	// Console initialization supplies the handles for this HPCON.
	info.Flags = windows.STARTF_USESTDHANDLES
	info.ProcThreadAttributeList = attrs.List()
	var child windows.ProcessInformation
	e = windows.CreateProcess(exe, line, nil, nil, false, windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_SUSPENDED, nil, cwd, &info.StartupInfo, &child)
	runtime.KeepAlive(attrs)
	if e != nil {
		return nil, e
	}
	defer windows.CloseHandle(child.Thread)
	// Do not run user input before the full child tree is under job control.
	if e = windows.AssignProcessToJobObject(job, child.Process); e == nil {
		_, e = windows.ResumeThread(child.Thread)
	}
	if e != nil {
		windows.TerminateProcess(child.Process, 1)
		windows.CloseHandle(child.Process)
		return nil, e
	}
	ready = true
	p := &winTerminal{input: inWrite, output: outRead, job: job, console: console}
	go func() {
		windows.WaitForSingleObject(child.Process, windows.INFINITE)
		windows.CloseHandle(child.Process)
		p.Close()
	}()
	return p, nil
}
