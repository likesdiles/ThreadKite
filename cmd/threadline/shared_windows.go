package main

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"

	"threadline/internal/codex"
	"threadline/internal/platform"
)

// Use the default local endpoint of the user's CLI. A new console gives the
// TUI real standard handles even when the parent is a windowsgui application.
func openSharedCLI(dir string) error {
	cmd, err := codex.CLI("--remote", "unix://")
	if err != nil || cmd.Err != nil || !filepath.IsAbs(cmd.Path) {
		return errors.New("未找到可用的 Codex CLI")
	}
	exe, err := windows.UTF16PtrFromString(cmd.Path)
	if err != nil {
		return err
	}
	args, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(cmd.Args))
	if err != nil {
		return err
	}
	cwd, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	if err = windows.CreateProcess(exe, args, nil, nil, false, windows.CREATE_NEW_CONSOLE, nil, cwd, &si, &pi); err != nil {
		return errors.New("无法打开 Codex 共享命令行")
	}
	windows.CloseHandle(pi.Thread)
	windows.CloseHandle(pi.Process)
	return nil
}

// Electron's ws+unix socketPath is a named pipe on Windows. Only the
// freshly launched app inherits this random, current-user-only endpoint.
// No TCP listener, persistent environment variable or desktop automation.
type desktopRoute struct {
	addr  string
	count atomic.Int32
	close context.CancelFunc
}

func newDesktopRoute(parent context.Context, changed func()) (*desktopRoute, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	sid := user.User.Sid.String()
	name := `\\.\pipe\ThreadKite-Codex-` + codex.RandomKey()
	ln, err := winio.ListenPipe(name, &winio.PipeConfig{SecurityDescriptor: "O:" + sid + "D:P(A;;GA;;;" + sid + ")", InputBufferSize: 65536, OutputBufferSize: 65536})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	// Keep a backslash after the dot. A WHATWG URL parser would strip
	// the dot segment from //./pipe/, losing the local device prefix.
	r := &desktopRoute{addr: "ws+unix://localhost//" + name[2:] + ":/rpc", close: cancel}
	context.AfterFunc(ctx, func() { ln.Close() })
	go func() {
		defer cancel()
		for {
			client, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				upstream, err := codex.ProxyConn()
				if err != nil {
					return
				}
				codex.ForwardDesktop(ctx, c, upstream, func(up bool) {
					if up {
						r.count.Add(1)
					} else {
						r.count.Add(-1)
					}
					changed()
				})
			}(client)
		}
	}()
	return r, nil
}

// Look up the Store installation only when no codex command is on PATH.
// Cache successes while the package exists. Failed lookups are short lived
// so an installation followed by Refresh works without restarting the GUI.
var bundled = struct {
	sync.Mutex
	path  string
	retry time.Time
}{}

func storeCLI() (string, error) {
	bundled.Lock()
	defer bundled.Unlock()
	if bundled.path != "" {
		if info, err := os.Lstat(bundled.path); err == nil && info.Mode().IsRegular() {
			return bundled.path, nil
		}
		bundled.path = ""
	}
	if time.Now().Before(bundled.retry) {
		return "", exec.ErrNotFound
	}
	path, err := storeExecutable(context.Background(), true)
	if err != nil {
		bundled.retry = time.Now().Add(5 * time.Second)
		return "", exec.ErrNotFound
	}
	bundled.path = path
	return path, nil
}

func storeDesktop(ctx context.Context) (string, error) {
	return storeExecutable(ctx, false)
}

func storeExecutable(ctx context.Context, cli bool) (string, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	// Resolve the installed Store application's actual manifest entry, for
	// both Codex and ChatGPT branded builds. Never run an installer or terminate
	// an existing process. No workspace path is interpolated into PowerShell.
	query := `$ErrorActionPreference='Stop'
[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false)
$p=Get-AppxPackage -Name OpenAI.Codex | Where-Object SignatureKind -eq 'Store' | Select-Object -First 1
if(!$p){exit 1}
$a=($p|Get-AppxPackageManifest).Package.Applications.Application | Where-Object Id -eq 'App' | Select-Object -First 1
if(!$a.Executable){exit 1}
$root=[IO.Path]::GetFullPath($p.InstallLocation).TrimEnd('\')+'\'
$exe=[IO.Path]::GetFullPath((Join-Path $root $a.Executable))
if(!$exe.StartsWith($root,[StringComparison]::OrdinalIgnoreCase)){exit 1}
`
	if cli {
		query += `$resources=Join-Path ([IO.Path]::GetDirectoryName($exe)) 'resources'
foreach($file in @('codex.exe','codex-cli\codex.exe','codex-cli\bin\codex.exe')){
 $bin=Join-Path $resources $file
 if(Test-Path -LiteralPath $bin -PathType Leaf){[Console]::Write($bin);exit 0}
}
exit 1`
	} else {
		query += `if(Get-Process -Name ([IO.Path]::GetFileNameWithoutExtension($exe)) -ErrorAction SilentlyContinue | Where-Object {$_.Path -eq $exe}){exit 2}
[Console]::Write($exe)`
	}
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", query)
	platform.HideConsole(cmd)
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 2 {
		return "", errors.New("桌面版已运行，请等当前任务结束并自行退出桌面版后再打开共享窗口")
	}
	path := strings.TrimSpace(string(out))
	if err != nil || !localVolume(path) || !strings.EqualFold(filepath.Ext(path), ".exe") || strings.ContainsAny(path, "\r\n") {
		return "", errors.New("未找到 Microsoft Store 安装的 Codex 桌面版，可打开共享 CLI")
	}
	if cli {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || !strings.EqualFold(filepath.Base(path), "codex.exe") {
			return "", exec.ErrNotFound
		}
	}
	return path, nil
}

func launchSharedDesktop(exe, dir, addr string) error {
	if os.Getenv("CODEX_APP_SERVER_WS_URL") != "" || os.Getenv("CODEX_APP_SERVER_FORCE_CLI") != "" || os.Getenv("CODEX_ELECTRON_USER_DATA_PATH") != "" {
		return errors.New("检测到已有桌面启动设置，已保留。请使用共享 CLI")
	}
	cmd := exec.Command(exe, "codex://threads/new?path="+url.QueryEscape(dir))
	cmd.Dir = filepath.Dir(exe)
	cmd.Env = append(os.Environ(), "CODEX_APP_SERVER_WS_URL="+addr)
	if cmd.Start() != nil {
		return errors.New("Windows 未允许直接启动该桌面版，请使用共享 CLI")
	}
	go cmd.Wait()
	return nil
}
