package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"threadline/internal/antigravity"
	"threadline/internal/bridge"
	"threadline/internal/codex"
	"threadline/internal/link"
	"threadline/internal/platform"
	"threadline/internal/workspace"
)

// Only this subset of the resident profile may cross the native UI boundary.
// A saved site is reused by identity, never by returning its key to the view.
type PanelSettings struct {
	Shared      bool
	Terminal    bool
	Projectless bool
	Sync        bool
	Energy      string
	Folders     []string
	Ports       string
	Network     string
	SiteHost    string
	Contact     string
}
type PanelState struct {
	TerminalAvailable                                    bool
	DesktopConnected                                     bool
	RelayPending                                         bool
	Synced                                               []string
	SyncIssue                                            bool
	Settings                                             PanelSettings
	SavedSite                                            string
	Configured, Managed, Login, Running, Starting, Codex bool
	Address, Problem                                     string
	Devices                                              []link.Device
	Gravity                                              antigravity.Status
}
type Ready struct {
	RelayPending  bool
	Synced        []string
	SyncIssue     bool
	Scope, Origin string
}

func residentDir() (string, error) {
	dir, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(dir, "Threadline", "Resident"), nil
}
func loadProfile(base string) (profile, error) {
	var p profile
	st, e := os.Lstat(base)
	if e != nil {
		return p, e
	}
	if !st.IsDir() || !platform.Private(base, st) {
		return p, os.ErrPermission
	}
	file := filepath.Join(base, "profile.json")
	info, e := os.Lstat(file)
	if e != nil {
		return p, e
	}
	if !info.Mode().IsRegular() || info.Size() > 65536 || !platform.Private(file, info) {
		return p, os.ErrPermission
	}
	data, e := os.ReadFile(file)
	if e != nil || json.Unmarshal(data, &p) != nil {
		return profile{}, errors.New("无法读取已有配置")
	}
	// v0.10 did not persist the opt-in date. Its last settings write is a
	// conservative lower bound for discovering newly created projects.
	if p.Sync && p.SyncSince == 0 {
		p.SyncSince = info.ModTime().UnixMilli()
	}
	return p, nil
}
func storeProfile(base string, p profile) error {
	if !p.valid() {
		return errors.New("请核对本地项目目录、站点和端口")
	}
	if err := platform.MakePrivateDir(base); err != nil {
		return err
	}
	data, e := json.Marshal(p)
	if e != nil || len(data) > 65536 {
		return errors.New("配置过大")
	}
	f, e := os.CreateTemp(base, ".profile-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(data)
	e = errors.Join(e, f.Sync(), f.Close())
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), filepath.Join(base, "profile.json"))
}
func (p profile) settings() PanelSettings {
	mode := p.Energy
	if mode == "" {
		mode = "off"
	}
	s := PanelSettings{Contact: p.Contact, Shared: p.Socket == "auto", Terminal: p.Terminal, Sync: p.Sync, Projectless: p.Projectless, Energy: mode, Folders: []string{}, Ports: p.Ports, Network: "lan"}
	if p.Project != "" {
		s.Folders = append([]string{p.Project}, p.Extra...)
	}
	if p.Host != "" {
		s.Network = "saved"
	}
	return s
}
func (s PanelSettings) prepare(previous profile) (profile, error) {
	return s.prepareWithSite(previous, profile{})
}

// The native file picker holds the validated credentials. A WebView request
// may confirm its displayed host, but cannot ask the backend to open a path.
func (s PanelSettings) prepareWithSite(previous, selected profile) (profile, error) {
	if len(s.Folders) < 1 || len(s.Folders) > 256 {
		return profile{}, errors.New("请选择 1 至 256 个项目")
	}
	paths := make([]string, len(s.Folders))
	home, _ := os.UserHomeDir()
	for i, path := range s.Folders {
		if !localVolume(path) {
			return profile{}, errors.New("请选择本机磁盘上的项目")
		}
		root := codex.Root(path)
		st, e := os.Stat(root)
		if e != nil || root == "" || !st.IsDir() || filepath.Dir(root) == root || strings.EqualFold(root, home) || !localVolume(root) {
			return profile{}, fmt.Errorf("第 %d 个项目需要是本地文件夹，不能共享整个磁盘或用户主目录", i+1)
		}
		for _, other := range paths[:i] {
			if strings.EqualFold(other, root) {
				return profile{}, errors.New("请勿重复添加同一目录")
			}
		}
		paths[i] = root
	}
	p := profile{Projectless: s.Projectless, Contact: strings.TrimSpace(s.Contact), Energy: s.Energy, Project: paths[0], Extra: paths[1:], Socket: "stdio", Ports: strings.TrimSpace(s.Ports), Managed: true}
	if p.Contact != "" && (len(p.Contact) > 254 || !contactRE.MatchString(p.Contact)) {
		return profile{}, errors.New("请检查 Web Push 联系邮箱")
	}
	if s.Shared {
		p.Socket = "auto"
	}
	p.Terminal = s.Terminal
	if p.Terminal && !workspace.TerminalAvailable() {
		return profile{}, errors.New("完整终端需要 Windows 10 1809 或更高版本以及 Windows PowerShell")
	}
	// Returning to a previous mode must not reactivate that mode's old
	// devices or unused QR codes. Ordinary saves and legacy upgrades retain
	// the same pairing scope.
	p.PairingEpoch = previous.PairingEpoch
	if previous.Terminal != p.Terminal || previous.Socket != "" && previous.Socket != p.Socket {
		p.PairingEpoch = codex.RandomKey()
	}
	if !validEnergy(s.Energy) {
		return profile{}, errors.New("请选择任务防休眠方式")
	}
	if s.Sync {
		if e := p.enableSync(previous); e != nil {
			return profile{}, e
		}
	}
	switch s.Network {
	case "lan":
	case "saved":
		if previous.Host == "" {
			return profile{}, errors.New("请重新导入站点文件")
		}
		p.Host, p.Preview, p.Key = previous.Host, previous.Preview, previous.Key
	case "file":
		if selected.Host == "" || selected.Host != s.SiteHost || !selected.validEndpoint() {
			return profile{}, errors.New("站点选择已变化，请重新导入并核对域名")
		}
		p.Host, p.Key, p.Preview = selected.Host, selected.Key, selected.Preview
	default:
		return profile{}, errors.New("请选择连接方式")
	}
	if !p.valid() {
		return profile{}, errors.New("端口请填写 1024 到 65535 之间的数字，多个端口用逗号分隔")
	}
	return p, nil
}
func (p profile) hasRoot(path string) bool {
	return path != "" && (path == p.Project || slices.Contains(p.Extra, path))
}

// Keep the original primary-project scope for existing devices. Only owners
// receive additional roots. Phone requests can never extend this list.
func addResidentFolders(app *bridge.App, extras []string) {
	primary := app.Space.Root
	app.Projects = []bridge.Project{{ID: projectID(primary), Name: filepath.Base(primary), Space: app.Space, Tools: app.Tools}}
	app.SyncProjects = true
	setAdditionalFolders(app, extras)
}
func setAdditionalFolders(app *bridge.App, extras []string) {
	var owners []bridge.LocalFolder
	for _, path := range extras {
		owners = append(owners, bridge.LocalFolder{ID: projectID(path), Name: filepath.Base(path), Path: path})
	}
	app.SetOwnerFolders(owners)
}
func canGrant(p profile, devices []link.Device, device, root, mode string, existing []antigravity.Access) bool {
	if mode == "off" || mode == "follow" {
		return slices.ContainsFunc(existing, func(a antigravity.Access) bool {
			return a.Device == device && ((a.Root == root && (mode == "off" || a.Mode == "off")) ||
				(mode == "off" && a.Root == antigravity.AllProjects && p.hasRoot(root)))
		})
	}
	if (root != antigravity.AllProjects && !p.hasRoot(root)) || !slices.Contains([]string{"read", "send", "all", "review", "review-all", "create"}, mode) {
		return false
	}
	return slices.ContainsFunc(devices, func(d link.Device) bool { return d.ID == device && d.Role == "owner" })
}

type ownerChoice struct{ ID, Name string }

func ownerChoices(devices []link.Device) []ownerChoice {
	out := []ownerChoice{}
	for _, d := range devices {
		if d.Role == "owner" {
			out = append(out, ownerChoice{d.ID, d.Name})
		}
	}
	return out
}

// Desktop clients share the same scope and grant cleanup. Never treat an
// outstanding enrollment or a device from another scope as a paired device.
func revokePairedDevice(db *link.Store, local antigravity.Local, exe, device string) error {
	if !db.Active(device) {
		return link.Denied
	}
	if e := db.Revoke(device); e != nil {
		return e
	}
	return revokeGrants(local, exe, device)
}

// Reset invitations and paired devices together, then remove only the
// Antigravity grants belonging to those devices in this pairing scope.
func resetPairedDevices(db *link.Store, local antigravity.Local, exe string) error {
	devices, err := db.Devices()
	if err != nil {
		return err
	}
	if err = db.Reset(); err != nil {
		return err
	}
	var cleanup error
	for _, d := range devices {
		if err := revokeGrants(local, exe, d.ID); err != nil {
			cleanup = err
		}
	}
	return cleanup
}

func revokeGrants(local antigravity.Local, exe, device string) error {
	var e error
	if slices.ContainsFunc(local.Policies(), func(a antigravity.Access) bool { return a.Device == device && a.Root == antigravity.AllProjects }) {
		if _, e = local.Configure(exe, antigravity.AllProjects, device, "off"); e != nil {
			return errors.New("配对已撤销，请在 Antigravity 页关闭自动授权")
		}
	}
	for _, a := range local.Policies() {
		if a.Device == device {
			if _, e = local.Configure(exe, a.Root, a.Device, "off"); e != nil {
				return errors.New("配对已撤销，请在 Antigravity 页清理残留的项目授权")
			}
		}
	}
	return nil
}
