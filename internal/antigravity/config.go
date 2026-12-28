// Package antigravity bridges explicitly shared desktop conversations.
// The App supplies agentapi to its Sidecar. The normal host never invokes it.
package antigravity

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"threadline/internal/platform"
)

type Local struct{ Home string }

type Grant struct {
	updated             int64
	registered, indexed bool
	historyKey, turnKey string
	dedicated           bool
	reviewKey           string
	Device              string `json:"device"`
	Root                string `json:"root"`
	Thread              string `json:"thread"`
	Name                string `json:"name"`
	Send                bool   `json:"send"`
}

var deviceID = regexp.MustCompile("^[0-9a-f]{32}$")
var uuid = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
var unavailable = errors.New("Antigravity desktop unavailable or access not granted")

func Default() Local {
	home, _ := os.UserHomeDir()
	return Local{Home: home}
}

func (l Local) dir() string { return filepath.Join(l.Home, ".threadkite-ag") }

func private(path string, dir bool) bool {
	st, err := os.Lstat(path)
	return err == nil && ((dir && st.IsDir()) || (!dir && st.Mode().IsRegular())) && platform.Private(path, st)
}

func (l Local) ready() bool { return filepath.IsAbs(l.Home) && private(l.dir(), true) }

func (l Local) individual() []Grant {
	path := filepath.Join(l.dir(), "grants.json")
	if !l.ready() || !private(path, false) {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil || len(b) > 65536 {
		return nil
	}
	var grants []Grant
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if dec.Decode(&grants) != nil || dec.Decode(new(any)) != io.EOF || len(grants) > 128 {
		return nil
	}
	seen := map[string]bool{}
	for _, g := range grants {
		key := g.Device + g.Thread
		if seen[key] || !deviceID.MatchString(g.Device) || !uuid.MatchString(g.Thread) || len(g.Name) > 128 || strings.TrimSpace(g.Name) == "" || !filepath.IsAbs(g.Root) || filepath.Clean(g.Root) != g.Root || g.Root == "/" {
			return nil
		}
		seen[key] = true
	}
	return grants
}
func (l Local) Grants() []Grant {
	grants := l.individual()
	if grants == nil {
		return nil
	}
	seen := map[string]bool{}
	for _, g := range grants {
		seen[g.Device+g.Thread] = true
	}
	for _, a := range l.Accesses() {
		for _, g := range l.registered(a) {
			key := g.Device + g.Thread
			if !seen[key] {
				grants = append(grants, g)
				seen[key] = true
			}
		}
	}
	return grants
}

func (l Local) grant(q Request) (Grant, bool) {
	// The transfer and timeline paths can run many times per second. Check
	// only this device's registration instead of listing every shared project.
	if !deviceID.MatchString(q.Device) || !uuid.MatchString(q.Thread) {
		return Grant{}, false
	}
	manual := l.individual()
	if manual == nil {
		return Grant{}, false
	}
	for _, g := range manual {
		if g.Device != q.Device || g.Thread != q.Thread {
			continue
		}
		root, err := filepath.EvalSymlinks(g.Root)
		return g, err == nil && g.Root == q.Root && root == g.Root && (!q.Send || g.Send)
	}
	a, ok := l.access(q)
	if !ok || !private(l.records(a), true) {
		return Grant{}, false
	}
	for _, prefix := range []string{"new-", "project-"} {
		if g, ok := l.registration(a, prefix+q.Thread); ok {
			return g, !q.Send || g.Send
		}
	}
	if a.automatic && a.Discover() {
		if list := l.history(q.Device, map[string]Access{q.Root: a}, q.Thread); len(list) == 1 {
			g := list[0]
			return g, !q.Send || g.Send
		}
	}
	return Grant{}, false
}

func create(path string, data any) error {
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return errors.Join(err, f.Close())
}

// Setup is local and explicit. Never enable a sidecar, modify a project,
// overwrite a prior grant, or grant unattended tool permissions.
func (l Local) Setup(exe string) error { return l.setup(exe, false) }
func (l Local) setup(exe string, existingOK bool) error {
	if !filepath.IsAbs(l.Home) || !filepath.IsAbs(exe) || hookCommand(exe) == "" {
		return unavailable
	}
	if err := platform.MakePrivateDir(l.dir()); err != nil {
		return err
	}
	if !l.ready() {
		return unavailable
	}
	path := filepath.Join(l.dir(), "grants.json")
	if err := create(path, []Grant{}); err != nil && !os.IsExist(err) {
		return err
	}
	if l.Grants() == nil {
		return unavailable
	}
	if err := create(filepath.Join(l.dir(), "hooks.example.json"), hookConfig(exe)); err != nil && !os.IsExist(err) {
		return err
	}
	dir := filepath.Join(l.Home, ".gemini/config/sidecars/threadkite")
	if err := platform.MakePrivateDir(dir); err != nil {
		return err
	}
	if !private(dir, true) {
		return unavailable
	}
	file := filepath.Join(dir, "sidecar.json")
	cfg := map[string]any{
		"display_name": "ThreadKite", "description": "Resume explicitly shared desktop conversations from paired owner devices.",
		"command": exe, "args": []string{"-antigravity-sidecar"}, "restart_policy": "on-failure",
	}
	if err := create(file, cfg); !existingOK || !os.IsExist(err) {
		return err
	}
	if !private(file, false) {
		return unavailable
	}
	b, e := os.ReadFile(file)
	var current map[string]any
	if e != nil || json.Unmarshal(b, &current) != nil {
		return unavailable
	}
	want, _ := json.Marshal(cfg)
	got, _ := json.Marshal(current)
	if string(want) != string(got) {
		return errors.New("已有不同的 ThreadKite 自动化配置，请先在电脑核对 sidecar.json")
	}
	return nil
}

func hookConfig(exe string) map[string]any   { return hookSettings(exe, false) }
func reviewConfig(exe string) map[string]any { return hookSettings(exe, true) }

// Legacy hooks keep their original timeout and capabilities. Explicit review
// mode leaves enough time for an answer before Antigravity's own timeout.
func hookSettings(exe string, review bool) map[string]any {
	command := hookCommand(exe)
	events := map[string]any{}
	names := []string{"SessionStart", "PreInvocation", "PreToolUse", "PostToolUse", "Stop", "PostInvocation"}
	for _, name := range names {
		timeout := 3
		if name == "PreToolUse" && review {
			timeout = 60
		}
		var entry any = map[string]any{"type": "command", "command": command, "timeout": timeout}
		if strings.HasSuffix(name, "ToolUse") {
			entry = map[string]any{"matcher": "*", "hooks": []any{entry}}
		}
		events[name] = []any{entry}
	}
	return map[string]any{"threadkite": events}
}

// This hook never intercepts tool calls or changes workspace trust.
func userHookConfig(exe string) map[string]any {
	command := strings.TrimSuffix(hookCommand(exe), " -antigravity-hook") + " -antigravity-user-hook"
	events := map[string]any{}
	for _, name := range []string{"SessionStart", "PreInvocation", "PostInvocation", "Stop"} {
		events[name] = []any{map[string]any{"type": "command", "command": command, "timeout": 3}}
	}
	return map[string]any{"threadkite_user": events}
}
func (l Local) userHookFile() string { return filepath.Join(l.Home, ".gemini/config/hooks.json") }
func (l Local) InstallUserHook(exe string) error {
	path := l.userHookFile()
	if !l.ready() || !filepath.IsAbs(exe) || hookCommand(exe) == "" {
		return unavailable
	}
	if real, err := filepath.EvalSymlinks(filepath.Dir(path)); err != nil || real != filepath.Dir(path) {
		return unavailable
	}
	return create(path, userHookConfig(exe))
}

func (l Local) UserHookInstalled() bool {
	path := l.userHookFile()
	if !private(path, false) {
		return false
	}
	exe, e := os.Executable()
	if e != nil {
		return false
	}
	f, e := os.Open(path)
	if e != nil {
		return false
	}
	defer f.Close()
	var cfg map[string]json.RawMessage
	if json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&cfg) != nil {
		return false
	}
	var v map[string]any
	if json.Unmarshal(cfg["threadkite_user"], &v) != nil {
		return false
	}
	got, _ := json.Marshal(v)
	want, _ := json.Marshal(userHookConfig(exe)["threadkite_user"])
	return bytes.Equal(got, want)
}

func (l Local) userHookFor(root string) bool {
	if !l.ValidateProject(root) || !l.UserHookInstalled() {
		return false
	}
	for _, a := range l.Accesses() {
		if a.Root == root && a.Discover() && a.automatic {
			return true
		}
	}
	return false
}
