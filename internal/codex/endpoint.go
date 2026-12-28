package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"threadline/internal/platform"
	"time"
)

func homeDirectory() (string, error) {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		user, e := os.UserHomeDir()
		if e != nil {
			return "", e
		}
		home = filepath.Join(user, ".codex")
	}
	if !filepath.IsAbs(home) {
		return "", errors.New("CODEX_HOME must be absolute")
	}
	return home, nil
}

// SharedSocket uses only the official Unix transport. Never treat a desktop
// tool broker, legacy IPC socket or browser integration as an App Server.
func SharedSocket() (string, error) {
	home, err := homeDirectory()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "app-server-control")
	socket := filepath.Join(dir, "app-server-control.sock")
	// Current macOS builds use an owner-only control directory and a
	// symlink to a shortened socket below a second owner-only directory.
	privateDir := func(path string) bool {
		info, e := os.Lstat(path)
		if e != nil || !info.IsDir() {
			return false
		}
		return platform.Private(path, info)
	}
	if _, e := os.Lstat(dir); e != nil {
		return "", e
	}
	if !privateDir(dir) {
		return "", errors.New("untrusted shared Codex directory")
	}
	if runtime.GOOS == "windows" {
		// UDS rendezvous points can appear as regular files on Windows.
		// Never open them for data. The official proxy performs the connection.
		st, e := os.Lstat(socket)
		if e != nil {
			return "", e
		}
		if (!st.Mode().IsRegular() && st.Mode()&os.ModeSocket == 0) || !platform.Owned(socket, st) {
			return "", errors.New("untrusted shared Codex endpoint")
		}
		return socket, nil
	}
	target, e := filepath.EvalSymlinks(socket)
	if e != nil {
		return "", e
	}
	if !privateDir(filepath.Dir(target)) {
		return "", errors.New("untrusted Codex socket directory")
	}
	info, e := os.Lstat(target)
	if e != nil {
		return "", e
	}
	if !platform.Owned(target, info) || info.Mode()&os.ModeSocket == 0 {
		return "", errors.New("untrusted shared Codex endpoint")
	}
	return socket, nil
}

// ProjectStatus uses read-only metadata and prints counts, never message text or IDs.
func ProjectStatus(ctx context.Context, project string) error {
	root := Root(project)
	if root == "" || root == "/" {
		return errors.New("请选择项目文件夹")
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	path, e := SharedSocket()
	if e != nil {
		return errors.New("未检测到可信的共享服务。已运行的独立窗口需要在任务结束后重新打开。")
	}
	c, e := Dial(ctx, path)
	if e != nil {
		return errors.New("无法连接共享服务")
	}
	defer c.Close()
	if err := c.Compatibility(ctx).Report(); err != nil {
		return err
	}
	ids, e := c.loadedIDs(ctx)
	if e != nil {
		return errors.New("无法读取共享服务状态")
	}
	count := 0
	for id := range ids {
		var v struct{ Thread struct{ ID, Cwd string } }
		raw, err := c.Call(ctx, "thread/read", M{"threadId": id, "includeTurns": false})
		if err != nil || json.Unmarshal(raw, &v) != nil || v.Thread.ID != id || Root(v.Thread.Cwd) != root {
			continue
		}
		count++
	}
	if ctx.Err() != nil {
		return errors.New("读取会话状态超时")
	}
	fmt.Printf("共享服务可用 · 当前项目已加载 %d 条会话（仅检查，不接续）\n", count)
	reportIndependent(ctx, c, []string{root})
	return nil
}

func reportIndependent(ctx context.Context, c *Client, roots []string) {
	if len(roots) == 0 || c.writerDir == "" {
		return
	}
	var group []*Workspace
	catalog := map[*Workspace]string{}
	for _, root := range roots {
		w := &Workspace{Client: c, Root: root}
		group = append(group, w)
		catalog[w] = root
	}
	group[0].SetGroup(group[1:])
	items, err := group[0].list(ctx, catalog)
	if err != nil {
		fmt.Println("暂时无法确认独立窗口状态")
		return
	}
	external, running := 0, 0
	for _, t := range items {
		if t.External {
			external++
			if t.Status.Type == "active" {
				running++
			}
		}
	}
	if external > 0 {
		fmt.Printf("独立窗口占用 %d 条会话，%d 条运行中。手机只能查看进度。请等任务结束后选择「一键启用 Codex 共享」。\n", external, running)
	}
}

func Doctor(ctx context.Context, roots ...string) error {
	if _, err := exec.LookPath("codex"); err != nil {
		return errors.New("未找到 codex CLI")
	}
	fmt.Println("Codex CLI 可用")
	path, e := SharedSocket()
	if errors.Is(e, os.ErrNotExist) {
		return errors.New("未发现官方共享服务。可用 -project 启动独立服务，或先运行 codex app-server --listen unix://")
	}
	if e != nil {
		return e
	}
	c, e := Dial(ctx, path)
	if e != nil {
		return errors.New("共享端点无法完成 App Server 握手")
	}
	defer c.Close()
	if err := c.Compatibility(ctx).Report(); err != nil {
		return err
	}
	fmt.Println("官方共享服务可用。可使用 -socket auto 连接。没有接续或修改会话。")
	fmt.Println("Codex 默认认证 · " + c.AccountMode(ctx).description())
	reportIndependent(ctx, c, roots)
	return nil
}

// CheckProvider sends one fixed prompt from an empty ephemeral workspace.
// No credential, raw provider diagnostic, conversation or model output is logged.
func CheckProvider(ctx context.Context) error {
	root, err := os.MkdirTemp("/tmp", "tl-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	path := filepath.Join(root, "check.sock")
	cmd := exec.CommandContext(ctx, "codex", "app-server", "--listen", "unix://"+path)
	cmd.Dir = root
	if e := cmd.Start(); e != nil {
		return e
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	for range 200 {
		if _, e := os.Stat(path); e == nil {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	c, e := Dial(ctx, path)
	if e != nil {
		return errors.New("无法连接临时 Codex 服务")
	}
	defer c.Close()
	cfg := M{"web_search": "disabled", "features": M{"shell_tool": false, "multi_agent": false, "memories": false}}
	raw, e := c.Call(ctx, "thread/start", M{"cwd": root, "ephemeral": true, "sandbox": "read-only", "approvalPolicy": "never", "config": cfg, "baseInstructions": "Answer only the fixed connectivity check. Do not use any tools."})
	if e != nil {
		return errors.New("无法创建只读临时会话")
	}
	var start struct {
		ModelProvider, Model string
		Thread               struct {
			ID        string
			Ephemeral bool
		}
	}
	if json.Unmarshal(raw, &start) != nil || start.Thread.ID == "" || !start.Thread.Ephemeral {
		return errors.New("当前 Codex 不支持临时会话，已停止检查")
	}
	const marker = "THREADLINE_OK"
	_, e = c.Call(ctx, "turn/start", M{"threadId": start.Thread.ID, "input": Text("Reply with exactly THREADLINE_OK. No tools.")})
	if e != nil {
		return errors.New("启动模型请求失败")
	}
	valid := false
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev, ok := <-c.Events():
			if !ok {
				return errors.New("Codex 服务断开")
			}
			var p struct {
				ThreadID string
				Item     Item
				Turn     Turn
			}
			if json.Unmarshal(ev.Params, &p) != nil || p.ThreadID != start.Thread.ID {
				continue
			}
			switch ev.Method {
			case "item/completed":
				if p.Item.Type == "agentMessage" {
					valid = strings.TrimSpace(p.Item.Text) == marker
				}
			case "turn/completed":
				if p.Turn.Status != "completed" || !valid {
					return errors.New("未获得预期回复，请检查本机供应商配置与可用额度")
				}
				fmt.Printf("已验证真实模型回复 · 自定义供应商 %t · 临时会话 %t\n", start.ModelProvider != "" && start.ModelProvider != "openai", start.Thread.Ephemeral)
				return nil
			}
		}
	}
}
