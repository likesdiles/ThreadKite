//go:build desktop && production

package main

import (
	"bufio"
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/energye/systray"
	qr "github.com/skip2/go-qrcode"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wwin "github.com/wailsapp/wails/v2/pkg/options/windows"
	ui "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"threadline/internal/antigravity"
	"threadline/internal/codex"
	"threadline/internal/lan"
	"threadline/internal/link"
	"threadline/internal/platform"
	"threadline/internal/workspace"
)

//go:embed panel/dist
var panelAssets embed.FS

type Desktop struct {
	mu           sync.Mutex
	ctx          context.Context
	base, exe    string
	host         *worker
	problem      string
	closing      bool
	exiting      atomic.Bool
	shared       *desktopRoute
	pendingPair  string
	selectedSite profile
}

type worker struct {
	cmd   *exec.Cmd
	input io.WriteCloser
	done  chan struct{}
	mu    sync.RWMutex
	ready Ready
}

func (w *worker) snapshot() Ready {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.ready
}

func init() {
	launchDesktop = runPanel
	codex.BundledCLI = storeCLI
}

func runPanel() bool {
	check := len(os.Args) == 2 && os.Args[1] == "-panel-check"
	hidden := check || len(os.Args) == 2 && os.Args[1] == "-tray"
	if !hidden && len(os.Args) != 1 {
		return false
	}
	exe, err := os.Executable()
	base, e := residentDir()
	if err != nil || e != nil {
		os.Exit(1)
	}
	if check {
		tmp, err := os.MkdirTemp("", "ThreadKite-panel-")
		if err != nil {
			os.Exit(1)
		}
		defer os.RemoveAll(tmp)
		base = filepath.Join(tmp, "Resident")
		os.Setenv("USERPROFILE", tmp)
	}
	for _, key := range []string{"THREADLINE_RELAY_KEY", "THREADLINE_CONTACT", "THREADLINE_WEBHOOK"} {
		os.Unsetenv(key)
	}
	d := &Desktop{base: base, exe: exe}
	files, _ := fs.Sub(panelAssets, "panel/dist")
	icon, _ := fs.ReadFile(files, "favicon.ico")
	show := func() {
		d.mu.Lock()
		ctx := d.ctx
		d.mu.Unlock()
		if ctx != nil {
			ui.WindowShow(ctx)
			ui.WindowUnminimise(ctx)
			ui.EventsEmit(ctx, "desktop:changed")
		}
	}
	messages := wwin.DefaultMessages()
	messages.MissingRequirements = "ThreadKite · 运行环境"
	messages.InstallationRequired = "控制面板需要 Microsoft Edge WebView2。点击「确定」联网下载并安装，完成前请稍候。"
	messages.UpdateRequired = "需要更新 Microsoft Edge WebView2 才能打开控制面板。点击「确定」联网下载并更新。"
	messages.Webview2NotInstalled = "尚未安装 Microsoft Edge WebView2"
	messages.FailedToInstall = "WebView2 安装失败。请检查网络或联系系统管理员。"
	messages.Error = "ThreadKite · WebView2 安装出错"
	var verified atomic.Bool
	app := &options.App{
		Title: "ThreadKite", Width: 960, Height: 696, MinWidth: 640, MinHeight: 540,
		StartHidden: hidden,
		// A hidden Win32 window does not guarantee a WebView visibilitychange.
		// Explicitly retire a displayed or in-flight invitation on close-to-tray.
		OnBeforeClose: func(ctx context.Context) bool {
			if d.exiting.Load() {
				return false
			}
			ui.EventsEmit(ctx, "desktop:hidden")
			ui.WindowHide(ctx)
			return true
		},
		Windows:          &wwin.Options{Messages: messages, Theme: wwin.SystemDefault, WindowClassName: "ThreadKiteDesktop", DLLSearchPaths: wwin.DLLSearchSystem32},
		BackgroundColour: options.NewRGB(247, 248, 251),
		AssetServer:      &assetserver.Options{Assets: files}, Bind: []interface{}{d},
		SingleInstanceLock: &options.SingleInstanceLock{UniqueId: "ThreadKite-Desktop-v1", OnSecondInstanceLaunch: func(_ options.SecondInstanceData) { show() }},
		OnStartup: func(ctx context.Context) {
			d.mu.Lock()
			d.ctx = ctx
			if p, e := loadProfile(base); e == nil && p.Managed && !p.Paused {
				_ = d.startLocked()
			}
			d.mu.Unlock()
			go func() {
				runtime.LockOSThread()
				defer runtime.UnlockOSThread()
				systray.Run(func() {
					systray.SetIcon(icon)
					systray.SetTooltip("ThreadKite · 手机工作台")
					systray.SetOnClick(func(systray.IMenu) { show() })
					systray.AddMenuItem("打开 ThreadKite", "").Click(show)
					action := func(name, event string) *systray.MenuItem {
						item := systray.AddMenuItem(name, "")
						item.Click(func() { show(); ui.EventsEmit(ctx, event) })
						return item
					}
					systray.AddSeparator()
					pair := action("配对手机…", "desktop:pair")
					toggle := systray.AddMenuItem("启动手机入口", "")
					var pause atomic.Bool
					toggle.Click(func() {
						event := "desktop:resume"
						if pause.Load() {
							event = "desktop:pause"
						}
						show()
						ui.EventsEmit(ctx, event)
					})
					action("Codex 共享…", "desktop:codex")
					diagnose := action("连接诊断…", "desktop:diagnose")
					systray.SetOnRClick(func(menu systray.IMenu) {
						// Read only the current worker snapshot. Do not launch a
						// discovery process or wait on a save in the tray thread.
						var running, ready, managed, configured bool
						if d.mu.TryLock() {
							running = d.host != nil
							if running {
								r := d.host.snapshot()
								ready = r.Scope != "" && !r.RelayPending
							}
							if p, err := loadProfile(d.base); err == nil {
								managed, configured = p.Managed, p.Project != ""
							}
							d.mu.Unlock()
						}
						pause.Store(running)
						if running {
							toggle.SetTitle("暂停手机入口")
						} else {
							toggle.SetTitle("启动手机入口")
						}
						for item, enabled := range map[*systray.MenuItem]bool{pair: ready, toggle: managed, diagnose: configured} {
							if enabled {
								item.Enable()
							} else {
								item.Disable()
							}
						}
						_ = menu.ShowMenu()
					})
					systray.AddSeparator()
					systray.AddMenuItem("退出并停止手机入口", "").Click(d.Exit)
				}, func() {})
			}()
		},
		OnShutdown: func(context.Context) {
			d.mu.Lock()
			d.closing = true
			d.stopLocked()
			if d.shared != nil {
				d.shared.close()
			}
			d.mu.Unlock()
			systray.Quit()
		},
	}
	if check {
		// Packaged Windows smoke check. Load the actual Vue app and require a
		// round-trip through the Go binding, with no tray or resident startup.
		app.SingleInstanceLock = nil
		app.Windows.WebviewUserDataPath = filepath.Join(filepath.Dir(base), "webview")
		app.OnBeforeClose = nil
		app.OnStartup = func(ctx context.Context) { d.mu.Lock(); d.ctx = ctx; d.mu.Unlock() }
		app.OnShutdown = nil
		app.OnDomReady = func(ctx context.Context) {
			ui.EventsOnce(ctx, "panel:verified", func(...any) { verified.Store(true); ui.Quit(ctx) })
			ui.WindowExecJS(ctx, `(async()=>{for(let i=0;i<100;i++){
    if(document.querySelector('#projects') && document.querySelectorAll('nav button').length===6 && window.go?.main?.Desktop?.OpenCodex && window.go.main.Desktop.CancelPair){
     const state=await window.go.main.Desktop.State()
     if(state.Settings.Network==='lan' && !state.Managed && state.TerminalAvailable && !state.Settings.Terminal && !state.Settings.Shared)window.runtime.EventsEmit('panel:verified')
     return
    }
    await new Promise(resolve=>setTimeout(resolve,100))
   }})()`)
		}
		time.AfterFunc(30*time.Second, func() { os.Exit(2) })
	}
	err = wails.Run(app)
	if check {
		if err != nil || !verified.Load() {
			os.Exit(1)
		}
		return true
	}
	if err != nil {
		text, _ := windows.UTF16PtrFromString("无法打开控制面板，请检查 Microsoft Edge WebView2 运行环境。")
		title, _ := windows.UTF16PtrFromString("ThreadKite")
		windows.MessageBox(0, text, title, windows.MB_ICONERROR)
	}
	return true
}

// The parent retains only its own worker's stdin. Closing that handle also
// terminates the worker if the GUI crashes. No process lookup or global kill.
func (d *Desktop) startLocked() error {
	if d.closing || d.host != nil {
		return errors.New("请先停止现有手机入口")
	}
	cmd := exec.Command(d.exe, "-resident", "managed")
	platform.HideConsole(cmd)
	cmd.Dir = filepath.Dir(d.exe)
	in, e := cmd.StdinPipe()
	if e != nil {
		return e
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		in.Close()
		return e
	}
	if e = cmd.Start(); e != nil {
		in.Close()
		out.Close()
		d.problem = "无法启动后台主机"
		return e
	}
	w := &worker{cmd: cmd, input: in, done: make(chan struct{})}
	d.host = w
	d.problem = ""
	go func() {
		scan := bufio.NewScanner(out)
		scan.Buffer(make([]byte, 4096), 1<<20)
		for scan.Scan() {
			var r Ready
			if json.Unmarshal(scan.Bytes(), &r) != nil || !keyRE.MatchString(r.Scope) || !strings.HasPrefix(r.Origin, "https://") {
				continue
			}
			// Keep draining stdout on shutdown even while stopLocked holds d.mu.
			w.mu.Lock()
			w.ready = r
			w.mu.Unlock()
			ui.EventsEmit(d.ctx, "desktop:changed")
		}
		_, _ = io.Copy(io.Discard, out)
		cmd.Wait()
		close(w.done)
		d.mu.Lock()
		if d.host != w {
			d.mu.Unlock()
			return
		}
		w.input.Close()
		_ = d.cancelPairLocked(d.pendingPair)
		d.host = nil
		d.problem = "主机未连接。请检查 Codex、项目目录、网络及 8787 端口。"
		d.mu.Unlock()
		ui.EventsEmit(d.ctx, "desktop:changed")
	}()
	return nil
}

func (d *Desktop) stopLocked() {
	w := d.host
	if w == nil {
		return
	}
	_ = d.cancelPairLocked(d.pendingPair)
	d.host = nil
	w.input.Close()
	select {
	case <-w.done:
	case <-time.After(5 * time.Second):
		w.cmd.Process.Kill()
		<-w.done
	}
}

func (d *Desktop) readyDB() (*link.Store, error) {
	if d.host == nil || d.host.snapshot().Scope == "" {
		return nil, errors.New("请先启动手机入口")
	}
	return link.Open(filepath.Join(d.base, "devices.sqlite"), d.host.snapshot().Scope)
}

func (d *Desktop) State() (PanelState, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p, e := loadProfile(d.base)
	if e != nil && !os.IsNotExist(e) {
		return PanelState{}, errors.New("无法安全读取原设置，请检查配置文件权限")
	}
	_, cliErr := codex.CLI()
	state := PanelState{Settings: p.settings(), SavedSite: p.Host, Configured: p.Project != "", Managed: p.Managed, Codex: cliErr == nil, Login: d.login(), Problem: d.problem, Devices: []link.Device{}, Gravity: antigravity.Default().Status()}
	state.TerminalAvailable = workspace.TerminalAvailable()
	state.DesktopConnected = d.shared != nil && d.shared.count.Load() > 0
	if d.host != nil {
		r := d.host.snapshot()
		state.Address = r.Origin
		state.RelayPending = r.RelayPending
		state.Synced, state.SyncIssue = r.Synced, r.SyncIssue
		state.Running = state.Address != ""
		state.Starting = !state.Running
		if state.Running {
			db, e := d.readyDB()
			if e != nil {
				return state, e
			}
			defer db.Close()
			state.Devices, e = db.Devices()
			if e != nil {
				return state, e
			}
			for _, device := range state.Devices {
				if device.ID == d.pendingPair {
					d.pendingPair = ""
					break
				}
			}
		}
	}
	return state, nil
}

func (d *Desktop) OpenCodexGuide() {
	ui.BrowserOpenURL(d.ctx, "https://developers.openai.com/codex/windows/")
}

// An explicit retry should see a newly installed Store package immediately.
// Keep the worker's environment and the user's unsaved settings intact.
func (d *Desktop) RetryCodex() {
	bundled.Lock()
	bundled.retry = time.Time{}
	bundled.Unlock()
}

func (d *Desktop) Discover() ([]string, error) {
	return (profile{}).suggestions()
}

func (d *Desktop) ChooseFolder() (string, error) {
	return ui.OpenDirectoryDialog(d.ctx, ui.OpenDialogOptions{Title: "选择要与机主设备共享的本地项目"})
}
func (d *Desktop) ChooseSite() (string, error) {
	path, err := ui.OpenFileDialog(d.ctx, ui.OpenDialogOptions{Title: "选择 ThreadKite 站点文件", Filters: []ui.FileFilter{{DisplayName: "站点文件", Pattern: "*.threadline;*.env"}, {DisplayName: "全部文件", Pattern: "*.*"}}})
	if err != nil || path == "" {
		return "", err
	}
	var site profile
	if err = site.importSite(path); err != nil {
		return "", err
	}
	d.mu.Lock()
	d.selectedSite = site
	d.mu.Unlock()
	return site.Host, nil
}

// Only migrate a scheduled task created by our previous installer. No
// user-provided paths, IDs, or project names are interpolated into commands.
func retireLegacyTask() error {
	sys, e := windows.GetSystemDirectory()
	if e != nil {
		return e
	}
	const script = `$ErrorActionPreference='Stop'
$name='Threadline-'+[System.Security.Principal.WindowsIdentity]::GetCurrent().User.Value
$task=Get-ScheduledTask -TaskPath '\' | Where-Object TaskName -eq $name
if(!$task){exit 0}
if($task.Actions.Count -ne 1 -or $task.Actions[0].Execute -ne (Join-Path $env:LOCALAPPDATA 'Threadline\Resident\threadline.exe') -or $task.Actions[0].Arguments -ne '-resident start'){exit 2}
$task | Disable-ScheduledTask | Out-Null
$task | Stop-ScheduledTask
for($i=0;$i -lt 20;$i++){if((Get-ScheduledTask -TaskName $name -TaskPath '\').State -ne 'Running'){exit 0};Start-Sleep -Milliseconds 250}
exit 3`
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(sys, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", script)
	platform.HideConsole(cmd)
	if cmd.Run() != nil {
		return errors.New("无法确认旧登录任务已停止，已保留原配置。请检查任务计划程序。")
	}
	return nil
}

func (d *Desktop) Save(s PanelSettings, migrate bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	previous, e := loadProfile(d.base)
	if e != nil && !os.IsNotExist(e) {
		return errors.New("已有配置读取失败，未覆盖")
	}
	p, e := s.prepareWithSite(previous, d.selectedSite)
	if e != nil {
		return e
	}
	if _, e = codex.CLI(); e != nil {
		return errors.New("未找到可用的 Codex CLI，请检查桌面版或安装官方 CLI 后重试")
	}
	for _, a := range antigravity.Default().Policies() {
		if a.Mode != "off" && previous.hasRoot(a.Root) && !p.hasRoot(a.Root) {
			return errors.New("请先在 Antigravity 页撤销将移除项目的授权")
		}
	}
	if previous.Project != "" && !previous.Managed && !migrate {
		return errors.New("请确认接管原有登录任务")
	}
	// Do not retire an existing host or publish a new profile before the
	// official endpoint is verified. Never silently fall back to stdio.
	if s.Shared && (previous.Socket != "auto" || d.host == nil) {
		if e = codex.EnsureShared(d.ctx); e != nil {
			return e
		}
	}
	if previous.Project != "" && !previous.Managed {
		if e = retireLegacyTask(); e != nil {
			return e
		}
	}
	if e = storeProfile(d.base, p); e != nil {
		return errors.New("无法写入个人配置，请检查目录权限")
	}
	d.selectedSite = profile{}
	d.stopLocked()
	return d.startLocked()
}

func (d *Desktop) Enable(enabled bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	p, e := loadProfile(d.base)
	if e != nil || !p.Managed {
		return errors.New("请保存共享设置")
	}
	p.Paused = !enabled
	if e = storeProfile(d.base, p); e != nil {
		return e
	}
	if !enabled {
		d.stopLocked()
		d.problem = ""
		return nil
	}
	if d.host != nil {
		return nil
	}
	return d.startLocked()
}

const runKey = "Software\\Microsoft\\Windows\\CurrentVersion\\Run"

func (d *Desktop) loginCommand() string { return "\"" + d.exe + "\" -tray" }
func (d *Desktop) login() bool {
	key, e := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if e != nil {
		return false
	}
	defer key.Close()
	cmd, _, e := key.GetStringValue("ThreadKite")
	return e == nil && strings.EqualFold(cmd, d.loginCommand())
}
func (d *Desktop) Login(enabled bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	key, _, e := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if e != nil {
		return e
	}
	defer key.Close()
	old, _, e := key.GetStringValue("ThreadKite")
	if e != nil && !errors.Is(e, registry.ErrNotExist) {
		return e
	}
	if old != "" && !strings.EqualFold(old, d.loginCommand()) {
		return errors.New("已有其他路径的启动项，请先从原客户端关闭登录启动")
	}
	if enabled {
		return key.SetStringValue("ThreadKite", d.loginCommand())
	}
	if old == "" {
		return nil
	}
	return key.DeleteValue("ThreadKite")
}

type Pairing struct{ ID, Image, Fingerprint string }

func (d *Desktop) CancelPair(id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cancelPairLocked(id)
}

func (d *Desktop) cancelPairLocked(id string) error {
	if id == "" || id != d.pendingPair {
		return nil
	}
	db, err := d.readyDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.CancelInvite(id); err != nil {
		return err
	}
	d.pendingPair = ""
	return nil
}

func (d *Desktop) CopyPairLink(id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if id == "" || id != d.pendingPair {
		return link.Denied
	}
	db, err := d.readyDB()
	if err != nil {
		return err
	}
	defer db.Close()
	token, err := db.PendingOwnerInvite(id)
	if err != nil {
		return err
	}
	return ui.ClipboardSetText(d.ctx, d.host.snapshot().Origin+"/#"+token)
}

func (d *Desktop) Pair() (Pairing, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	db, e := d.readyDB()
	if e != nil {
		return Pairing{}, e
	}
	defer db.Close()
	r := d.host.snapshot()
	if r.RelayPending {
		return Pairing{}, errors.New("中继尚未连接，请稍后再配对")
	}
	address := r.Origin
	var info Pairing
	if u, _ := url.Parse(address); u != nil && u.Port() == "8787" {
		cert, e := lan.Prepare(d.base, u.Hostname())
		if e != nil {
			return info, e
		}
		info.Fingerprint = cert.Fingerprint
	}
	token, e := db.Invite("机主", "owner")
	if e != nil {
		return info, e
	}
	info.ID, _, _ = strings.Cut(token, ".")
	image, e := qr.Encode(address+"/#"+token, qr.Medium, 320)
	if e != nil {
		_ = db.CancelInvite(info.ID)
		return info, e
	}
	if d.pendingPair != "" {
		if e := db.CancelInvite(d.pendingPair); e != nil {
			_ = db.CancelInvite(info.ID)
			return Pairing{}, e
		}
	}
	d.pendingPair = info.ID
	info.Image = "data:image/png;base64," + base64.StdEncoding.EncodeToString(image)
	return info, nil
}

// Export only the verified public certificate, never the LAN key directory.
func (d *Desktop) ExportCertificate() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.host == nil {
		return errors.New("请先启动手机入口")
	}
	u, e := url.Parse(d.host.snapshot().Origin)
	if e != nil || u.Port() != "8787" {
		return errors.New("仅局域网模式提供证书")
	}
	cert, e := lan.Prepare(d.base, u.Hostname())
	if e != nil {
		return e
	}
	path, e := ui.SaveFileDialog(d.ctx, ui.SaveDialogOptions{Title: "保存局域网公开证书", DefaultFilename: "Threadline-LAN.cer"})
	if e != nil || path == "" {
		return e
	}
	if !strings.EqualFold(filepath.Ext(path), ".cer") {
		return errors.New("请选择 .cer 文件")
	}
	data, e := os.ReadFile(cert.Root)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return errors.New("无法新建证书文件，请选择未使用的文件名")
	}
	_, e = f.Write(data)
	return errors.Join(e, f.Close())
}

func (d *Desktop) Revoke(device string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	db, e := d.readyDB()
	if e != nil {
		return e
	}
	defer db.Close()
	return revokePairedDevice(db, antigravity.Default(), d.exe, device)
}
func (d *Desktop) RevokeAll() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	db, err := d.readyDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if err = resetPairedDevices(db, antigravity.Default(), d.exe); err != nil {
		return err
	}
	d.pendingPair = ""
	return nil
}
func (d *Desktop) Gravity(root, device, mode string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	local := antigravity.Default()
	p, e := loadProfile(d.base)
	var devices []link.Device
	if mode != "off" {
		if e != nil || !p.Managed {
			return "", errors.New("请先保存项目设置")
		}
		db, e := d.readyDB()
		if e != nil {
			return "", e
		}
		defer db.Close()
		devices, e = db.Devices()
		if e != nil {
			return "", e
		}
	}
	if !canGrant(p, devices, device, root, mode, local.Policies()) {
		return "", errors.New("请重新选择当前项目和已配对的机主设备")
	}
	return local.Configure(d.exe, root, device, mode)
}

func (d *Desktop) Diagnose() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 17*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, d.exe, "-resident", "check")
	platform.HideConsole(cmd)
	b, e := cmd.Output()
	if e != nil || len(b) > 4096 {
		if p, err := loadProfile(d.base); err == nil && p.Socket == "auto" {
			return "", errors.New("请以普通用户运行，检查 codex app-server daemon version 和 app-server proxy，或切回独立模式")
		}
		return "", errors.New("请检查 Codex CLI 的安装、登录状态和项目目录")
	}
	return strings.TrimSpace(string(b)), nil
}
func (d *Desktop) Exit() {
	d.exiting.Store(true)
	ui.Quit(d.ctx)
}

// These are local panel actions only. Neither the executable nor the
// project or socket path comes from a browser argument.
func (d *Desktop) OpenCodex(mode string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p, e := loadProfile(d.base)
	if e != nil || !p.Managed || !p.valid() || p.Paused || p.Socket != "auto" || d.host == nil || d.host.snapshot().Scope == "" || d.closing {
		return "", errors.New("请先保存并启动 Codex 共享服务")
	}
	if _, e = codex.SharedSocket(); e != nil {
		return "", errors.New("共享服务不可用，请运行连接诊断")
	}
	switch mode {
	case "cli":
		if e = openSharedCLI(p.Project); e != nil {
			return "", e
		}
		return "已请求打开主项目的共享 CLI。可用 /resume 选择会话。", nil
	case "desktop":
		if d.shared != nil && d.shared.count.Load() > 0 {
			return "", errors.New("桌面版已连接")
		}
		path, e := storeDesktop(d.ctx)
		if e != nil {
			return "", e
		}
		route, e := newDesktopRoute(d.ctx, func() { ui.EventsEmit(d.ctx, "desktop:changed") })
		if e != nil {
			return "", errors.New("无法创建当前用户的本机共享管道")
		}
		if e = launchSharedDesktop(path, p.Project, route.addr); e != nil {
			route.close()
			return "", e
		}
		if d.shared != nil {
			d.shared.close()
		}
		d.shared = route
		return "已请求打开桌面版。若未显示已连接，请改用共享 CLI。", nil
	default:
		return "", errors.New("未知的 Codex 客户端")
	}
}
