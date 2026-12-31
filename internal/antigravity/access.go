package antigravity

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"threadline/internal/platform"
)

// Each local opt-in is bound to one owner and a project or the host catalog.
// Only the desktop can change it. Revocation retires the record directory.
type Access struct {
	automatic bool
	Device    string
	Root      string
	Key       string
	Mode      string
}

func (a Access) CanStart() bool {
	return a.Mode == "create" || a.Mode == "all" || a.Mode == "review-all"
}
func (a Access) Discover() bool {
	return a.Mode == "read" || a.Mode == "send" || a.Mode == "all" || a.reviews()
}
func (a Access) reviews() bool { return a.Mode == "review" || a.Mode == "review-all" }
func (a Access) filename() string {
	d := sha256.Sum256([]byte(a.Device + "\x00" + a.Root))
	return hex.EncodeToString(d[:]) + ".json"
}
func (a Access) valid() bool {
	return deviceID.MatchString(a.Device) && deviceID.MatchString(a.Key) && (a.Discover() || a.CanStart()) && a.validRoot()
}
func (a Access) validRoot() bool {
	return filepath.IsAbs(a.Root) && filepath.Clean(a.Root) == a.Root && filepath.Dir(a.Root) != a.Root
}
func (a Access) validPolicy() bool {
	if a.Root == AllProjects {
		return deviceID.MatchString(a.Device) && deviceID.MatchString(a.Key) && (a.Discover() || a.CanStart())
	}
	return deviceID.MatchString(a.Device) && deviceID.MatchString(a.Key) &&
		(a.Mode == "off" || a.Discover() || a.CanStart()) && a.validRoot()
}
func (l Local) rules() string           { return filepath.Join(l.dir(), "access") }
func (l Local) records(a Access) string { return filepath.Join(l.dir(), "sessions-"+a.Key) }
func (l Local) rule(name string) (Access, bool) {
	var a Access
	path := filepath.Join(l.rules(), name)
	if !l.ready() || !private(l.rules(), true) || !private(path, false) {
		return a, false
	}
	f, err := os.Open(path)
	if err != nil {
		return a, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil || len(b) > 16384 || json.Unmarshal(b, &a) != nil || !a.validPolicy() || name != a.filename() {
		return Access{}, false
	}
	return a, true
}
func (l Local) Policies() []Access {
	if !l.ready() || !private(l.rules(), true) {
		return nil
	}
	files, err := os.ReadDir(l.rules())
	if err != nil {
		return nil
	}
	var out []Access
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		if a, ok := l.rule(f.Name()); ok {
			out = append(out, a)
		}
	}
	return out
}

func (l Local) access(q Request) (Access, bool) {
	a, ok := l.policy(q.Device, q.Root)
	if !ok && l.inherits(q.Device, q.Root) {
		if all, found := l.policy(q.Device, AllProjects); found {
			a = Access{automatic: true, Device: q.Device, Root: q.Root, Mode: all.Mode, Key: l.projects(all).Keys[q.Root]}
		}
	}
	if !a.valid() {
		return Access{}, false
	}
	real, e := filepath.EvalSymlinks(q.Root)
	return a, e == nil && real == q.Root
}

func newKey() (string, error) {
	key := make([]byte, 16)
	_, err := rand.Read(key)
	return hex.EncodeToString(key), err
}

// Configure is only called from a local user action. Preserve existing hooks,
// including configurations that contain comments or third-party commands.
func (l Local) Configure(exe, root, device, mode string) (string, error) {
	a := Access{Device: device, Root: root, Mode: mode}
	if !filepath.IsAbs(l.Home) || (root != AllProjects && !filepath.IsAbs(root)) || !deviceID.MatchString(device) {
		return "", unavailable
	}
	path := filepath.Join(l.rules(), a.filename())
	if mode == "off" || mode == "follow" {
		if !l.ready() || !private(l.rules(), true) {
			return "", unavailable
		}
		if mode == "follow" {
			prior, ok := l.policy(device, root)
			if !ok || prior.Mode != "off" {
				return "", unavailable
			}
		} else if _, auto := l.policy(device, AllProjects); root != AllProjects && auto {
			key, err := newKey()
			if err != nil {
				return "", err
			}
			a.Key = key
			if !a.validPolicy() {
				return "", unavailable
			}
			return "该项目已排除，不再自动授权。单会话授权仍独立生效。", l.store(path, a)
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return "", err
		}
		if mode == "follow" {
			return "已取消排除。", nil
		}
		if root == AllProjects {
			return "已关闭自动授权，单独设置的项目和会话不变。", nil
		}
		return "已撤销项目授权。单独配置的会话授权仍由 grants.json 管理。", nil
	}
	key, err := newKey()
	if err != nil {
		return "", err
	}
	a.Key = key
	if !a.validPolicy() || (root != AllProjects && !l.ValidateProject(root)) {
		return "", unavailable
	}
	if err := l.setup(exe, true); err != nil {
		return "", err
	}
	if err := os.MkdirAll(l.rules(), 0700); err != nil || !private(l.rules(), true) {
		return "", unavailable
	}
	if old, ok := l.rule(a.filename()); ok && old.Mode == mode {
		a.Key = old.Key
	}
	if err := os.MkdirAll(l.records(a), 0700); err != nil || !private(l.records(a), true) {
		return "", unavailable
	}
	note := "请在 Antigravity App 的「自动化」中确认并开启 ThreadKite，再刷新手机工作台。"
	if root == AllProjects {
		note += " 主机会自动同步这台机主设备的全部 Codex 共享项目。单独设置的项目优先。"
	} else if a.Discover() {
		if err := l.installHooks(root, exe, a.reviews()); err != nil {
			if a.reviews() {
				return "", errors.New("未更改授权。请将 ~/.threadkite-ag/hooks.review.json 的 threadkite 项合并到项目 .agents/hooks.json，保留其他配置后重试")
			}
			return "", errors.New("未更改项目授权。请检查 .agents/hooks.json，已有配置需手动合并 ~/.threadkite-ag/hooks.example.json 后再试")
		}
		note += " 在所选项目中打开或继续对话后即可发现。"
		if a.reviews() {
			note += " 已启用项目主会话逐次审批，等待约 50 秒无人答复会拒绝本次工具调用。"
		}
	}
	if err := l.store(path, a); err != nil {
		return "", err
	}
	return note, nil
}

func (l Local) installHooks(root, exe string, review bool) error {
	dir := filepath.Join(root, ".agents")
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return unavailable
	}
	path := filepath.Join(dir, "hooks.json")
	expected := hookConfig(exe)
	extended := reviewConfig(exe)
	if review {
		expected = extended
		if err := create(filepath.Join(l.dir(), "hooks.review.json"), expected); err != nil && !os.IsExist(err) {
			return err
		}
	}
	if err := create(path, expected); !os.IsExist(err) {
		return err
	}
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return unavailable
	}
	b, err := os.ReadFile(path)
	var actual map[string]any
	if err != nil || json.Unmarshal(b, &actual) != nil {
		return unavailable
	}
	want, _ := json.Marshal(expected["threadkite"])
	got, _ := json.Marshal(actual["threadkite"])
	v2, _ := json.Marshal(extended["threadkite"])
	if !bytes.Equal(want, got) && !bytes.Equal(v2, got) {
		// Older standard hooks only support stopping before the next invocation.
		if !review {
			legacy := hookConfig(exe)["threadkite"].(map[string]any)
			delete(legacy, "PostInvocation")
			old, _ := json.Marshal(legacy)
			if bytes.Equal(old, got) {
				return nil
			}
		}
		return unavailable
	}
	return nil
}

const maxSessions = 128

// A Hook can report a project thread, never a workspace-free conversation.
// The latter must be returned by our own new-conversation invocation.
func (l Local) remember(a Access, thread string, dedicated bool) error {
	if !a.valid() || !uuid.MatchString(thread) || (dedicated && !a.CanStart()) || (!dedicated && !a.Discover()) {
		return unavailable
	}
	dir := l.records(a)
	if !private(dir, true) {
		return unavailable
	}
	name := "project-" + thread
	if dedicated {
		name = "new-" + thread
	}
	file := filepath.Join(dir, name)
	if private(file, false) {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) >= maxSessions {
		return unavailable
	}
	return create(file, time.Now().UTC())
}

func (l Local) registered(a Access) []Grant {
	dir := l.records(a)
	if !private(dir, true) {
		return nil
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Grant
	for _, f := range files {
		if g, ok := l.registration(a, f.Name()); ok {
			out = append(out, g)
		}
	}
	return out
}

func (l Local) registration(a Access, name string) (Grant, bool) {
	id, independent := strings.CutPrefix(name, "new-")
	if independent {
		if !a.CanStart() {
			return Grant{}, false
		}
	} else {
		var ok bool
		id, ok = strings.CutPrefix(name, "project-")
		if !ok || !a.Discover() {
			return Grant{}, false
		}
	}
	if !uuid.MatchString(id) {
		return Grant{}, false
	}
	path := filepath.Join(l.records(a), name)
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || !platform.Private(path, st) {
		return Grant{}, false
	}
	title := "桌面对话"
	if independent {
		title = "独立对话"
	}
	label := title + " · " + st.ModTime().Local().Format("01/02 15:04") + " · " + id[len(id)-4:]
	g := Grant{updated: st.ModTime().Unix(), registered: true, Device: a.Device, Root: a.Root, Thread: id, Name: label, Send: independent || a.Mode != "read", dedicated: independent}
	if !independent && g.Send && !a.reviews() {
		g.turnKey = a.Key
	}
	if !independent && a.reviews() {
		g.reviewKey = a.Key
	}
	return g, true
}

// A first invocation can register a history thread while AgentAPI is
// acknowledging a send. Allow only this promotion in the same grant generation.
func (g Grant) stillValid(next Grant) bool {
	return g == next || (g.historyKey != "" && g.Send && !g.indexed && !g.registered && !g.dedicated &&
		next.registered && next.Send && !next.dedicated && !next.indexed && next.controller() == g.historyKey &&
		g.Device == next.Device && g.Thread == next.Thread && g.Root == next.Root)
}

func (g Grant) controller() string {
	if g.reviewKey != "" {
		return g.reviewKey
	}
	return g.turnKey
}
func (l Local) Controller(q Request) (Grant, bool) {
	g, ok := l.grant(q)
	return g, ok && g.controller() != ""
}

func (g Grant) Independent() bool { return g.dedicated }

const WorkspaceUpload = "workspace"

// Check the selected device, conversation and canonical project for every
// read. Independent automations have no project files.
func (l Local) CanReadFiles(device, root, thread string) bool {
	g, ok := l.grant(Request{Device: device, Root: root, Thread: thread})
	return ok && !g.dedicated
}

func (l Local) CanAttach(device, root, thread string) bool {
	if thread == WorkspaceUpload {
		a, ok := l.access(Request{Device: device, Root: root})
		return ok && a.CanStart() && a.Discover() && l.WorkspaceOnline(root)
	}
	g, ok := l.grant(Request{Device: device, Root: root, Thread: thread, Send: true})
	return ok && !g.dedicated
}
