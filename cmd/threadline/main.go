// ThreadKite runs either the project agent or its dedicated forwarder.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	qr "github.com/skip2/go-qrcode"
	"threadline/internal/antigravity"
	"threadline/internal/bridge"
	"threadline/internal/codex"
	"threadline/internal/lan"
	"threadline/internal/link"
	"threadline/internal/platform"
	"threadline/internal/preview"
	"threadline/internal/relay"
	"threadline/internal/workspace"
	"threadline/web"
)

// Set only by a local release build bundling a signed Android package.
var androidSHA string

func bundledAPK() []byte {
	if len(androidSHA) != 64 {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	path := filepath.Join(filepath.Dir(exe), "ThreadKite-android.apk")
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != androidSHA {
		return nil
	}
	return b
}

var launchDesktop func() bool

func main() {
	if launchDesktop != nil && launchDesktop() {
		return
	}
	if e := run(); e != nil {
		log.Fatal(e)
	}
}
func run() error {
	agStatus := flag.Bool("antigravity-status", false, "local Antigravity Sidecar and project grant status")
	agAccess := flag.String("antigravity-access", "", "local access (-project '*' follows all shared projects): read, send, create, all, review, review-all, off, follow")
	agDevice := flag.String("antigravity-device", "", "owner device ID for project access")
	agSetup := flag.Bool("antigravity-setup", false, "create a disabled Antigravity App sidecar and empty local grants")
	agWorker := flag.String("antigravity-worker", "", "run a single-folder Antigravity Sidecar")
	agWorkspace := flag.Bool("antigravity-workspace", false, "prepare a single-folder Antigravity Sidecar for -project DIR")
	agSidecar := flag.Bool("antigravity-sidecar", false, "run inside Antigravity App")
	agUserHook := flag.Bool("antigravity-user-hook", false, "handle user-level events only for authorized App workspaces")
	agInstallHook := flag.Bool("antigravity-install-user-hook", false, "install an optional user hook without replacing existing configuration")
	agHook := flag.Bool("antigravity-hook", false, "handle status and opt-in review hooks for shared Antigravity conversations")
	residentMode := flag.String("resident", "", "per-user service: setup, start, check, pair")
	site := flag.String("site", "", "ThreadKite deployment file for -resident setup")
	discover := flag.Bool("discover", false, "discover LAN HTTPS agents via DNS-SD")
	announce := flag.Bool("announce", true, "advertise LAN HTTPS address with DNS-SD")
	doctor := flag.Bool("doctor", false, "check the official local App Server without joining any thread")
	provider := flag.Bool("check-provider", false, "send one minimal paid model request from an ephemeral read-only thread")
	lab := flag.Bool("lab", false, "use an isolated real CLI with a scripted Responses server")
	labNames := flag.String("lab-preview-labels", "", "single-use TLS preview host labels for a lab with a multi-name certificate")
	names := flag.String("preview-labels", "", "single-use preview labels on a multi-name certificate for a relay project")
	labPair := flag.String("lab-pair-dir", "", "create a private local pairing page for an isolated five-hour relay demo")
	project := flag.String("project", "", "exact authorized workspace directory")
	projectsFile := flag.String("projects", "", "private JSON list of authorized local projects on one shared server")
	projectless := flag.Bool("projectless", false, "share Codex projectless conversations with owners only")
	ownerProjects := flag.String("owner-projects", "", "private live list of additional projects for owner devices only")
	sock := flag.String("socket", "", "shared App Server socket (optional with -project)")
	thread := flag.String("thread", "", "authorize one loaded thread only, instead of a project")
	initial := flag.String("initial-thread", "", "attach to this thread on startup; multi-project phones still open the overview")
	control := flag.Bool("control", false, "enable control of loaded threads")
	shell := flag.Bool("terminal", false, "grant owner devices a full local shell (not sandboxed)")
	port := flag.Int("port", 0, "local port")
	origin := flag.String("origin", "", "trusted external HTTPS origin, without trailing slash")
	localNet := flag.Bool("lan", false, "detect LAN IP, create one-device TLS certificate and use private preview ports")
	lanInfo := flag.Bool("lan-certificate", false, "show an existing public LAN certificate and fingerprint")
	bind := flag.String("bind", "127.0.0.1", "listen IP; LAN mode needs -cert, -key and -origin")
	cert := flag.String("cert", "", "TLS certificate chain")
	tlsKey := flag.String("key", "", "TLS key")
	domain := flag.String("preview-domain", "", "reserved preview wildcard base under the same site")
	list := flag.String("ports", "", "explicit authorized HTTP ports, comma separated")
	adminPort := flag.Int("admin-port", 9081, "loopback port for managed site administration")
	server := flag.Bool("relay-server", false, "run dedicated relay behind TLS")
	relayIP := flag.String("relay-ip", "", "optional fixed dial IP for private DNS, still verify TLS hostname")
	ca := flag.String("relay-ca", "", "PEM trust root for a private HTTPS relay")
	stun := flag.String("stun", os.Getenv("THREADLINE_STUN"), "own ICE server as stun:hostname:port, host for local candidates only, off to disable direct data")
	remote := flag.Bool("relay", false, "connect outbound to the relay at -origin")
	dbdir := flag.String("data", "", "private enrollment directory")
	dist := flag.String("web", "", "static web build directory")
	printSocket := flag.Bool("print-socket", false, "print the socket of this running project agent for codex --remote")
	inviteOnly := flag.Bool("invite-only", false, "print a fresh enrollment for an existing service with the same scope")
	requireRunning := flag.Bool("require-running", false, "only pair against the registered shared project endpoint")
	hostChannels := flag.Bool("host-channels", false, "persist desktop notification channels per site in the host database")
	menuEpoch := flag.String("menu-pairing-epoch", "", "macOS menu pairing generation after a terminal permission change")
	quiet := flag.Bool("quiet", false, "start without printing or creating an enrollment")
	energyPath := flag.String("energy-policy", "", "local macOS idle sleep policy file (managed menu)")
	owners := flag.Bool("list-owners", false, "list paired owner devices in the local project scope")
	devices := flag.Bool("list-devices", false, "list paired devices for this project scope")
	revoke := flag.String("revoke-device", "", "revoke a paired device in this project scope")
	reset := flag.Bool("reset-devices", false, "revoke all paired devices in this scope and exit")
	flag.Parse()
	revokeRequested := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "revoke-device" {
			revokeRequested = true
		}
	})
	if revokeRequested && (len(*revoke) != 32 || strings.Trim(*revoke, "0123456789abcdef") != "") {
		return errors.New("expected a paired device ID")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *agWorkspace {
		if flag.NFlag() != 2 || flag.NArg() != 0 || *project == "" {
			return errors.New("use -antigravity-workspace -project DIR")
		}
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		name, e := antigravity.Default().SetupWorkspace(exe, *project)
		if e != nil {
			return e
		}
		fmt.Println(name)
		return nil
	}
	if *agWorker != "" {
		if flag.NFlag() != 1 || flag.NArg() != 0 {
			return errors.New("unexpected worker arguments")
		}
		return antigravity.Default().Worker(ctx, *agWorker)
	}
	if *agAccess != "" || *agDevice != "" {
		if flag.NFlag() != 3 || flag.NArg() != 0 || *project == "" || *agDevice == "" || *agAccess == "" {
			return errors.New("use -antigravity-access MODE -antigravity-device ID -project DIR")
		}
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		msg, e := antigravity.Default().Configure(exe, *project, *agDevice, *agAccess)
		if e != nil {
			return e
		}
		fmt.Println(msg)
		return nil
	}
	if *agSetup || *agSidecar || *agHook || *agStatus || *agUserHook || *agInstallHook {
		if len(os.Args) != 2 {
			return errors.New("run the Antigravity command without other arguments")
		}
		local := antigravity.Default()
		if *agStatus {
			return json.NewEncoder(os.Stdout).Encode(local.Status())
		}
		if *agUserHook {
			return json.NewEncoder(os.Stdout).Encode(local.UserHook(os.Stdin))
		}
		if *agInstallHook {
			exe, e := os.Executable()
			if e != nil {
				return e
			}
			return local.InstallUserHook(exe)
		}
		if *agHook {
			return json.NewEncoder(os.Stdout).Encode(local.Hook(os.Stdin))
		}
		if *agSidecar {
			return local.Sidecar(ctx)
		}
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		if e = local.Setup(exe); e != nil {
			return e
		}
		fmt.Println("Sidecar created. Configure ~/.threadkite-ag/grants.json and enable ThreadKite in Antigravity Automations.")
		return nil
	}
	var managed profile
	if *residentMode != "" {
		if *residentMode != "setup" && len(os.Args) != 3 {
			return errors.New("use -resident start, check or pair without other options")
		}
		var args []string
		var e error
		if *residentMode == "managed" {
			base, err := residentDir()
			if err != nil {
				return err
			}
			managed, err = loadProfile(base)
			if err != nil || !managed.Managed || managed.Paused || !managed.valid() {
				return errors.New("请检查桌面项目授权")
			}
			if managed.Terminal && !workspace.TerminalAvailable() {
				return errors.New("本机不支持交互式终端")
			}
			args, e = managed.launchArgs(base, "managed")
			go func() { var b [1]byte; _, _ = os.Stdin.Read(b[:]); stop() }()
		} else {
			args, e = resident(ctx, *residentMode, *project, *site, *list, *sock)
		}
		if e != nil || len(args) == 0 {
			return e
		}
		if e = flag.CommandLine.Parse(args); e != nil {
			return e
		}
	}
	if *discover {
		return lan.Browse(ctx, func(addr string) { fmt.Println(addr) })
	}
	var projects []projectEntry
	if *ownerProjects != "" && (*projectsFile == "" || *ownerProjects == *projectsFile) {
		return errors.New("-owner-projects requires a separate, fixed -projects list")
	}
	if *projectsFile != "" {
		if *project != "" || *thread != "" || *sock == "" || *lab || *server || *list != "" || *provider {
			return errors.New("-projects requires a shared -socket without -project, -thread, -lab, -relay-server or manual ports")
		}
		var err error
		projects, err = readProjects(*projectsFile)
		if err != nil {
			return err
		}
		*project = projects[0].Path
		if *doctor {
			fmt.Printf("本机授权清单有效 · %d 个项目\n", len(projects))
			check, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			roots := make([]string, len(projects))
			for i, p := range projects {
				roots[i] = p.Path
			}
			return codex.Doctor(check, roots...)
		}
	}
	if *labPair != "" {
		if !*lab || !*remote || *server || *provider || *doctor {
			return errors.New("-lab-pair-dir requires an isolated -lab -relay")
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Hour)
		defer cancel()
	}
	secret := os.Getenv("THREADLINE_RELAY_KEY")
	contact := os.Getenv("THREADLINE_CONTACT")
	if managed.Managed {
		contact = managed.Contact
	}
	hook := os.Getenv("THREADLINE_WEBHOOK")
	for _, k := range []string{"THREADLINE_RELAY_KEY", "THREADLINE_CONTACT", "THREADLINE_WEBHOOK"} {
		os.Unsetenv(k)
	}
	if *doctor || *provider {
		check, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		if *doctor {
			if *project != "" {
				return codex.ProjectStatus(check, *project)
			}
			return codex.Doctor(check)
		}
		return codex.CheckProvider(check)
	}
	if *lanInfo {
		addr, e := lan.Address("")
		if e != nil {
			return e
		}
		dir, e := os.UserConfigDir()
		if e != nil {
			return e
		}
		base := filepath.Join(dir, "Threadline")
		if _, e = os.Lstat(filepath.Join(base, "lan-"+addr, "Threadline-LAN.cer")); e != nil {
			return e
		}
		b, e := lan.Prepare(base, addr)
		if e != nil {
			return e
		}
		fmt.Println(b.Root)
		fmt.Println(b.Fingerprint)
		return nil
	}
	adminDir, siteDomain := os.Getenv("THREADLINE_ADMIN_DIR"), os.Getenv("THREADLINE_SITE_DOMAIN")
	if *server && (adminDir != "" || siteDomain != "") {
		if secret != "" || os.Getenv("THREADLINE_ROUTES_DIR") != "" || os.Getenv("DESK_HOST") != "" || *bind != "127.0.0.1" || adminDir == "" || siteDomain == "" {
			return errors.New("use a dedicated loopback relay with THREADLINE_ADMIN_DIR and THREADLINE_SITE_DOMAIN")
		}
		if *port == 0 {
			*port = 18080
		}
		managed, e := relay.OpenManaged(adminDir, siteDomain, os.Getenv("THREADLINE_SITE_HOSTS"))
		if e != nil {
			return e
		}
		return managed.Listen(ctx, *port, *adminPort)
	}
	if (*server || *remote) && len(secret) < 32 {
		return errors.New("set a private THREADLINE_RELAY_KEY of 32+ characters")
	}
	if *server {
		addr := net.JoinHostPort(*bind, strconv.Itoa(*port))
		if *port == 0 {
			addr = net.JoinHostPort(*bind, "8080")
		}
		routes, e := relay.ReadRoutes(os.Getenv("THREADLINE_ROUTES_DIR"), os.Getenv("DESK_HOST"), secret)
		if e != nil {
			return e
		}
		srv := &http.Server{Addr: addr, Handler: routes, ReadHeaderTimeout: 7 * time.Second, IdleTimeout: 60 * time.Second}
		defer context.AfterFunc(ctx, func() { srv.Close() })()
		log.Print("relay listening behind TLS proxy on ", addr)
		if e := srv.ListenAndServe(); e != http.ErrServerClosed {
			return e
		}
		return nil
	}
	assets := web.Assets()
	if *dist != "" {
		assets = os.DirFS(*dist)
	}
	if assets == nil {
		return errors.New("web assets missing, run make build")
	}
	if _, e := fs.Stat(assets, "index.html"); e != nil {
		return e
	}
	if *relayIP != "" && (!*remote || net.ParseIP(*relayIP) == nil) {
		return errors.New("-relay-ip requires -relay and an IP address")
	}
	if *ca != "" && !*remote {
		return errors.New("-relay-ca requires -relay")
	}
	if *localNet {
		if *origin != "" || *domain != "" || *remote || *cert != "" || *tlsKey != "" {
			return errors.New("-lan configures its own origin, certificate and private preview addresses")
		}
		chosen := ""
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "bind" {
				chosen = *bind
			}
		})
		addr, e := lan.Address(chosen)
		if e != nil {
			return e
		}
		*bind = addr
		if *port == 0 {
			*port = 8787
		}
		if *port < 1024 || *port > 65535 {
			return errors.New("invalid LAN port")
		}
		*origin = "https://" + net.JoinHostPort(addr, strconv.Itoa(*port))
	}
	if *origin != "" {
		u, e := url.Parse(*origin)
		if e != nil || u.Host == "" || u.User != nil || "https://"+u.Host != *origin {
			return errors.New("expected https://hostname")
		}
		if *domain != "" && (strings.ContainsAny(*domain, "/:* ") || !strings.Contains(*domain, ".") || strings.HasSuffix(u.Hostname(), "."+*domain) || *domain == u.Hostname()) {
			return errors.New("use a separate preview domain")
		}
	} else if *remote || *domain != "" || *cert != "" {
		return errors.New("configure a stable https -origin")
	}
	if !*localNet && *bind != "127.0.0.1" && (*origin == "" || *cert == "" || *tlsKey == "") {
		return errors.New("LAN access requires TLS")
	}
	deviceCommand := *owners || *devices || revokeRequested
	if (*devices && revokeRequested) || ((*devices || revokeRequested) && (*owners || *printSocket || *inviteOnly || *reset)) {
		return errors.New("use a single device management command")
	}
	if *lab && (deviceCommand || *printSocket || *inviteOnly || *reset || *quiet || *project != "" || *thread != "" || *sock != "" || *shell || *list != "") {
		return errors.New("lab cannot use real workspace resources")
	}
	if *sock == "stdio" && (*thread != "" || *initial != "" || *requireRunning || *printSocket) {
		return errors.New("stdio requires a project and manages a separate Codex process")
	}
	if *sock == "auto" {
		if managed.Managed {
			if err := codex.EnsureShared(ctx); err != nil {
				return err
			}
		}
		path, e := codex.SharedSocket()
		if e != nil {
			return errors.New("官方共享端点不可用，请执行 -doctor 检查。不会切换至其他会话。")
		}
		*sock = path
	}
	if *thread != "" && (*project != "" || *sock == "") {
		return errors.New("single thread requires -socket and no project")
	}
	if *initial != "" && (*project == "" || *sock == "" || *thread != "") {
		return errors.New("-initial-thread requires -project and -socket")
	}
	if *names != "" && (!*remote || *project == "" || *domain == "" || *lab) {
		return errors.New("-preview-labels requires -relay, -project and -preview-domain")
	}
	if *shell && (!*control || *project == "") {
		return errors.New("terminal requires explicit project and control")
	}
	space := &codex.Workspace{Only: *thread, Initial: *thread, Control: *control, Lab: *lab, Shared: *sock != "" && *sock != "stdio"}
	space.Host, _ = os.Hostname()
	ph := &preview.Hub{Domain: *domain}
	if *labNames != "" {
		if !*lab || !*remote {
			return errors.New("-lab-preview-labels requires -lab and -relay")
		}
		if err := ph.UseCertificateNames(*labNames, nil); err != nil {
			return err
		}
	}
	if *list != "" {
		for _, t := range strings.Split(*list, ",") {
			p, e := strconv.Atoi(t)
			if e != nil || p < 1024 || p > 65535 {
				return errors.New("invalid service port")
			}
			ph.Ports = append(ph.Ports, p)
		}
	}
	if *lab {
		contact, hook = "", ""
		fixture, e := codex.StartLab(ctx)
		if e != nil {
			return e
		}
		defer fixture.Close()
		go func() {
			for range fixture.Client.Events() {
			}
		}()
		space.Root = codex.Root(fixture.Dir)
		space.Initial = fixture.ID
		space.Host = "本机演练"
		space.Control = true
		*sock = fixture.Socket
		demo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><html lang="zh-CN"><meta name="viewport" content="width=device-width,initial-scale=1"><style>body{background:#e8f1eb;color:#18322d;font:16px system-ui;margin:12% 8%}h1{font-size:42px;letter-spacing:-2px}button{border:none;background:#21594d;color:white;border-radius:12px;padding:15px 22px;font-size:16px}</style><body><p>ThreadKite / 本地预览</p><h1>雨后的小径</h1><p>这是一页运行在本机独立端口的示例。打开点选，试着选中下面的按钮。</p><button id="explore" onclick="this.innerText='已打开'">沿途探索</button></body></html>`)
		}))
		defer demo.Close()
		ph.Ports = []int{demo.Listener.Addr().(*net.TCPAddr).Port}
	} else if *project != "" {
		p, e := filepath.Abs(*project)
		if e != nil {
			return e
		}
		space.Root = codex.Root(p)
		info, e := os.Stat(space.Root)
		if e != nil || !info.IsDir() || filepath.Dir(space.Root) == space.Root {
			return errors.New("project directory required")
		}
		ph.Root = space.Root
	} else if *thread == "" {
		return errors.New("select -lab, -project DIR, or -socket PATH -thread ID")
	}
	var l net.Listener
	if deviceCommand || *printSocket || *inviteOnly || *reset {
		if *origin == "" {
			if *port == 0 {
				return errors.New("specify the original stable origin or loopback port")
			}
			*origin = "http://127.0.0.1:" + strconv.Itoa(*port)
		}
	} else if !*remote {
		var e error
		l, e = net.Listen("tcp", net.JoinHostPort(*bind, strconv.Itoa(*port)))
		if e != nil {
			return e
		}
		defer l.Close()
		if *origin == "" {
			*origin = "http://" + l.Addr().String()
		}
	}
	ph.Origin = *origin
	defer ph.CloseOwner("")
	database := ":memory:"
	if !*lab || *localNet {
		if *dbdir == "" {
			cfg, e := os.UserConfigDir()
			if e != nil {
				return e
			}
			*dbdir = filepath.Join(cfg, "Threadline")
		}
		if e := os.MkdirAll(*dbdir, 0700); e != nil {
			return e
		}
		info, e := os.Lstat(*dbdir)
		if e != nil || !info.IsDir() || !platform.Private(*dbdir, info) {
			return errors.New("private data directory must have mode 0700")
		}
		if !*lab {
			database = filepath.Join(*dbdir, "devices.sqlite")
		}
		if *localNet && (!*inviteOnly || *residentMode == "pair") && !*printSocket && !*reset && !deviceCommand {
			bundle, e := lan.Prepare(*dbdir, *bind)
			if e != nil {
				return e
			}
			*cert = bundle.Cert
			*tlsKey = bundle.Key
			ph.LANIP = *bind
			ph.Cert = bundle.Cert
			ph.Key = bundle.Key
			fmt.Fprintf(os.Stderr, "首次使用请通过可信渠道传输并信任这份公开证书  %s\nSHA-256  %s\n", bundle.Root, bundle.Fingerprint)
		}
	}
	scope := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%q %q %q %q %t %t %q %q", *origin, space.Root, *thread, *sock, *control, *shell, *domain, *list))))
	epoch := managed.PairingEpoch
	if *menuEpoch != "" {
		if _, err := hex.DecodeString(*menuEpoch); err != nil || len(*menuEpoch) != 32 || *residentMode != "" {
			return errors.New("invalid menu pairing generation")
		}
		epoch = *menuEpoch
	}
	if epoch != "" {
		scope = fmt.Sprintf("%x", sha256.Sum256([]byte(scope+"/"+epoch)))
	}
	if len(projects) > 0 {
		keys := []string{scope, "projects"}
		for _, v := range projects {
			keys = append(keys, v.ID)
		}
		scope = fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(keys, "/"))))
	}
	db, e := link.Open(database, scope)
	if e != nil {
		return e
	}
	defer db.Close()
	if *names != "" {
		if err := ph.UseCertificateNames(*names, db.ReservePreviewHost); err != nil {
			return err
		}
	}
	if revokeRequested {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		return revokePairedDevice(db, antigravity.Default(), exe, *revoke)
	}
	if *owners || *devices {
		devices, err := db.Devices()
		if err != nil {
			return err
		}
		if *owners {
			return json.NewEncoder(os.Stdout).Encode(ownerChoices(devices))
		}
		return json.NewEncoder(os.Stdout).Encode(devices)
	}
	if *reset {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		return resetPairedDevices(db, antigravity.Default(), exe)
	}
	if *printSocket {
		path, e := db.Socket()
		if e != nil {
			return errors.New("no active socket for this scope")
		}
		fmt.Println(path)
		return nil
	}
	if *inviteOnly {
		if *requireRunning {
			path, err := db.Socket()
			if err != nil || path != *sock || *sock == "" {
				return errors.New("此项目未连接共享服务")
			}
		}
		return enrollment(db, *origin)
	}
	if *sock == "" {
		dir, err := os.MkdirTemp("", "tl-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		*sock = filepath.Join(dir, "server.sock")
		cmd := exec.CommandContext(ctx, "codex", "app-server", "--listen", "unix://"+*sock)
		cmd.Dir = space.Root
		cmd.Stderr = os.Stderr
		if err = cmd.Start(); err != nil {
			return err
		}
		defer func() { cmd.Process.Kill(); cmd.Wait() }()
		for i := 0; i < 160; i++ {
			if _, e := os.Stat(*sock); e == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		fmt.Fprintf(os.Stderr, "电脑端可连接  codex --remote 'unix://%s'\n", *sock)
	}
	initCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if *sock == "stdio" {
		space.Client, e = codex.StartStdio(initCtx, space.Root)
	} else {
		space.Client, e = codex.Dial(initCtx, *sock)
	}
	if e != nil {
		return e
	}
	defer space.Client.Close()
	if !*lab && *sock != "stdio" {
		cleanup, e := db.RegisterSocket(*sock)
		if e != nil {
			return e
		}
		defer cleanup()
	}
	if !*lab && *thread == "" && (*hostChannels || managed.Managed) {
		site := *origin
		if *localNet {
			site = "lan"
		}
		if err := db.UseHostChannels(site); err != nil {
			return err
		}
	}
	push, e := db.Notifications(contact, hook)
	if e != nil {
		return e
	}
	space.Notify = push.Notify
	space.Native = push.NativeSender("", false)
	if !*lab {
		space.Usage = codex.NewUsageMonitor(space.Client, push.WantsQuota, push.NotifyQuota, push.ClearQuotas)
	}
	var others []*codex.Workspace
	var catalog []bridge.Project
	for i, entry := range projects {
		s := space
		if i > 0 {
			s = &codex.Workspace{Root: entry.Path, Host: space.Host, Control: *control, Shared: space.Shared, Client: space.Client, Notify: push.Notify}
			s.Native = push.NativeSender(entry.ID, false)
			others = append(others, s)
		}
		t := &workspace.Tools{Root: entry.Path, Terminal: *shell}
		defer t.Close("")
		catalog = append(catalog, bridge.Project{ID: entry.ID, Name: entry.Name, Space: s, Tools: t})
	}
	space.RecoverOnTimeout = *quiet && space.Shared
	var energyState func() string
	var power *energy
	if managedEnergy(*energyPath) && space.Shared && space.Control && !*lab {
		power = newEnergy(*energyPath)
	} else if managed.Managed && desktopPower != nil && space.Control {
		power = desktopPower(managed.settings().Energy)
	}
	if power != nil {
		space.Activity = power.update
		energyState = power.status
		go power.watch(ctx)
	}
	space.StartGroup(others)
	if *initial != "" {
		space.Initial = *initial
	}
	if space.Initial != "" {
		// Open validates the exact project before joining or reporting an ID.
		if _, e = space.Open(initCtx, space.Initial); e != nil {
			if *initial == "" {
				return e
			}
			space.Initial = ""
			log.Print("暂时无法读取指定会话。请在共享桌面打开原对话，然后在手机会话列表选择。")
		}
	}
	tools := &workspace.Tools{Terminal: *shell}
	if !*lab {
		tools.Root = space.Root
	}
	defer tools.Close("")
	app := &bridge.App{Remote: *remote, Origin: *origin, Store: db, Push: push, Space: space, Preview: ph, Tools: tools, Projects: catalog}
	if !*lab && *thread == "" && space.Root != "" {
		app.Gravity = antigravity.Default()
	}
	app.Energy = energyState
	if apk := bundledAPK(); len(apk) != 0 {
		app.APK, app.APKHash = apk, androidSHA
	}
	if *remote && *stun != "off" {
		if *stun == "" {
			u, _ := url.Parse(*origin)
			*stun = "stun:" + net.JoinHostPort(u.Hostname(), "3478")
		}
		if *stun == "host" {
			*stun = ""
		}
		if *stun != "" {
			host, port, e := net.SplitHostPort(strings.TrimPrefix(*stun, "stun:"))
			n, err := strconv.Atoi(port)
			if !strings.HasPrefix(*stun, "stun:") || e != nil || err != nil || n < 1 || n > 65535 || host == "" || strings.ContainsAny(host, "/@?# ") {
				return errors.New("invalid STUN endpoint")
			}
		}
		app.Peers = &link.Peers{STUN: *stun}
		defer app.Peers.Close()
	}
	watchCtx, endWatch := context.WithCancel(ctx)
	defer endWatch()
	ready := Ready{Scope: scope, Origin: *origin, RelayPending: *remote}
	if (*projectless || managed.Managed && managed.Projectless) && !*lab && space.Only == "" && space.Root != "" {
		if len(app.Projects) == 0 {
			addResidentFolders(app, nil)
		}
		app.SyncProjects = true
		app.Unfiled = bridge.ProjectlessGroup(projectID("threadkite:projectless"), space, projectlessIDs, push)
		space.SetGroup(append(others, app.Unfiled.Space))
	}
	if managed.Managed && (len(managed.Extra) > 0 || managed.Sync) {
		addResidentFolders(app, managed.Extra)
		defer app.SetOwnerFolders(nil)
		if managed.Sync {
			managed.syncFolders(app, &ready)
		}
	}
	if *ownerProjects != "" {
		app.SyncProjects = true
		watchOwnerFolders(watchCtx, app, *ownerProjects)
	}
	go app.WatchRevocation(watchCtx)
	go app.WatchDesktop(watchCtx)
	if !*lab {
		go app.MaintainUploads(watchCtx)
	}
	if space.Usage != nil {
		go space.Usage.Watch(watchCtx)
	}
	go space.Watch(watchCtx)
	go app.RestoreNotifications(watchCtx)
	handler := app.Handler(web.Static(assets))
	if *labPair != "" {
		if err := startLabPairing(ctx, db, *origin, *labPair); err != nil {
			return err
		}
	} else if !*quiet {
		if e := enrollment(db, *origin); e != nil {
			return e
		}
	}
	if *localNet && *announce && !*lab && !net.ParseIP(*bind).IsLoopback() {
		if shutdown, err := lan.Announce(*bind, *port); err == nil {
			defer shutdown()
		} else {
			log.Print("局域网发现不可用，仍可扫码配对")
		}
	}
	done := make(chan error, 1)
	var tunnel chan bool
	var changes chan Ready
	var paired <-chan struct{}
	if managed.Managed {
		paired = db.Paired()
	}
	if *remote {
		roots, e := relay.RootCAs(*ca)
		if e != nil {
			return e
		}
		var connected func(bool)
		if managed.Managed {
			tunnel = make(chan bool, 2)
			connected = func(up bool) {
				select {
				case tunnel <- up:
				case <-ctx.Done():
				}
			}
		}
		go relay.Loop(ctx, *origin, secret, handler, roots, *relayIP, connected)
	} else {
		srv := &http.Server{Handler: handler, ReadHeaderTimeout: 6 * time.Second, IdleTimeout: 45 * time.Second}
		defer srv.Close()
		go func() {
			if *cert != "" {
				done <- srv.ServeTLS(l, *cert, *tlsKey)
			} else {
				done <- srv.Serve(l)
			}
		}()
	}
	if managed.Managed && managed.Sync {
		changes = make(chan Ready)
		finished := make(chan struct{})
		go func(initial Ready) {
			defer close(finished)
			managed.watchFolders(watchCtx, app, initial, func(r Ready) error {
				select {
				case changes <- r:
					return nil
				case <-watchCtx.Done():
					return watchCtx.Err()
				}
			})
		}(ready)
		defer func() { endWatch(); <-finished }()
	}
	// Only the main loop writes the private worker stream. Relay and folder
	// updates can race, but neither can overwrite the other's latest state.
	for {
		if managed.Managed {
			if err := json.NewEncoder(os.Stdout).Encode(ready); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-space.Client.Done():
			return errors.New("App Server disconnected")
		case e := <-done:
			return e
		case connected := <-tunnel:
			ready.RelayPending = !connected
		case update := <-changes:
			ready.SyncIssue, ready.Synced = update.SyncIssue, update.Synced
		case <-paired:
			// Re-emit readiness so the panel refreshes devices without polling.
		}
	}
}

func enrollment(db *link.Store, origin string) error {
	token, e := db.Invite("机主", "owner")
	if e != nil {
		return e
	}
	address := origin + "/#" + token
	fmt.Println("ThreadKite · 五分钟内仅可配对一次，请勿转发")
	fmt.Println(address)
	if info, e := os.Stdout.Stat(); e == nil && info.Mode()&os.ModeCharDevice != 0 {
		if code, e := qr.New(address, qr.Medium); e == nil {
			fmt.Print(code.ToSmallString(false))
		}
	}
	return nil
}
