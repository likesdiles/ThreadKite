//go:build darwin && nativeqa

package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The real desktop creates the blank thread. A separate App Server client
// submits the first turn. This does not simulate a click inside the desktop.
func TestNativeDesktopHandoff(t *testing.T) {
	if os.Getenv("THREADLINE_NATIVE") != "1" {
		t.Skip("explicitly opt in with make verify-native")
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	const app = "/Applications/ChatGPT.app/Contents"
	cli := app + "/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex"
	root, err := os.MkdirTemp("/private/tmp", "tl-native-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	proj := filepath.Join(root, "project")
	home := filepath.Join(root, ".codex")
	gui := filepath.Join(root, "desktop")
	for _, path := range []string{proj, home, gui, root + "/tmp", root + "/config"} {
		if err = os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	env := []string{"HOME=" + root, "CFFIXED_USER_HOME=" + root, "CODEX_HOME=" + home, "CODEX_ELECTRON_USER_DATA_PATH=" + gui,
		"PATH=" + filepath.Dir(cli) + ":/usr/bin:/bin:/usr/sbin:/sbin", "LANG=en_US.UTF-8", "TMPDIR=" + root + "/tmp", "XDG_CONFIG_HOME=" + root + "/config",
		"NO_PROXY=127.0.0.1,localhost", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "RUST_LOG=info"}
	if path := os.Getenv("PLAYWRIGHT_BROWSERS_PATH"); path != "" {
		env = append(env, "PLAYWRIGHT_BROWSERS_PATH="+path)
	}
	cmd := func(name string, args ...string) *exec.Cmd {
		c := exec.Command(name, args...)
		c.Dir = proj
		c.Env = append([]string{}, env...)
		return c
	}
	start := func(c *exec.Cmd, name string) <-chan error {
		f, e := os.OpenFile(root+"/"+name+".log", os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		c.Stdout, c.Stderr = f, f
		if e = c.Start(); e != nil {
			t.Fatal(e)
		}
		done := make(chan error, 1)
		go func() { done <- c.Wait(); close(done) }()
		t.Cleanup(func() {
			select {
			case <-done:
				return
			default:
			}
			c.Process.Signal(syscall.SIGTERM)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				c.Process.Kill()
				<-done
			}
		})
		return done
	}
	read := func(file string) string { b, _ := os.ReadFile(root + "/" + file); return string(b) }
	wait := func(label string, fn func() bool) {
		for n := 0; n < 160; n++ {
			if fn() {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		logs := read("server.log")
		t.Log("desktop connected", strings.Contains(logs, "Codex Desktop"), "thread/start observed", strings.Contains(logs, `"thread/start"`))
		t.Fatal("timeout waiting for", label)
	}
	if err = cmd("/usr/bin/git", "init", "-q").Run(); err != nil {
		t.Fatal(err)
	}
	phone := start(cmd("node", repo+"/web/tests/native-flow.cjs"), "phone")
	wait("mock Responses listener", func() bool { return read("port") != "" })
	port, err := strconv.Atoi(read("port"))
	if err != nil || port < 1024 || port > 65535 {
		t.Fatal("invalid fixture port")
	}
	origin := "http://127.0.0.1:" + strconv.Itoa(port)
	config := fmt.Sprintf(`cli_auth_credentials_store = "file"
approval_policy = "on-request"
sandbox_mode = "workspace-write"
model_provider = "fixture"
model = "gpt-5.4"
[model_providers.fixture]
name = "fixture"
base_url = %q
wire_api = "responses"
[analytics]
enabled = false
[projects.%q]
trust_level = "trusted"
`, origin+"/v1", proj)
	if err = os.WriteFile(home+"/config.toml", []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(home+"/auth.json", []byte(`{"OPENAI_API_KEY":"local-fixture-placeholder-only"}`), 0600); err != nil {
		t.Fatal(err)
	}
	start(cmd(cli, "app-server", "--listen", "unix://"), "server")
	socket := home + "/app-server-control/app-server-control.sock"
	wait("test socket", func() bool { info, e := os.Stat(socket); return e == nil && info.Mode()&os.ModeSocket != 0 })
	url, err := cmd(repo+"/scripts/native.sh", "url").Output()
	if err != nil || strings.TrimSpace(string(url)) != "ws+unix://localhost"+socket+":/rpc" {
		t.Fatal("native launcher address check", err)
	}
	agent := cmd(repo+"/.local/threadline", "-project", proj, "-socket", "auto", "-control", "-data", root+"/private")
	agent.Env = append(agent.Env, "THREADLINE_WEBHOOK="+origin+"/notify")
	start(agent, "agent")
	wait("phone enrollment", func() bool { return read("paired") == "yes" })
	desktop := cmd(app+"/MacOS/ChatGPT", "--user-data-dir="+gui, "--proxy-server=http://127.0.0.1:1", "--disable-background-networking", "--no-first-run", "codex://threads/new?path="+proj+"&prompt=TL_DESKTOP_START")
	desktop.Env = append(desktop.Env, "CODEX_APP_SERVER_WS_URL="+strings.TrimSpace(string(url)))
	ui := start(desktop, "desktop-client")
	ctx, stop := context.WithTimeout(context.Background(), 85*time.Second)
	defer stop()
	c, err := Dial(ctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	go func() {
		for range c.Events() {
		}
	}()
	call := func(method string, params M) json.RawMessage {
		b, e := c.Call(ctx, method, params)
		if e != nil {
			t.Fatal(method, e)
		}
		return b
	}
	var id string
	wait("one native thread", func() bool {
		ids, e := c.loadedIDs(ctx)
		if e != nil || len(ids) != 1 {
			return false
		}
		for v := range ids {
			id = v
		}
		return id != ""
	})
	view := func() []Turn {
		var d struct {
			Thread struct {
				ID, Cwd, Source, ModelProvider string
				Turns                          []Turn
			}
		}
		b := call("thread/read", M{"threadId": id, "includeTurns": true})
		if json.Unmarshal(b, &d) != nil || d.Thread.ID != id || d.Thread.Cwd != proj || d.Thread.Source != "vscode" || d.Thread.ModelProvider != "fixture" {
			t.Fatal("unexpected project, thread, source or provider")
		}
		return d.Thread.Turns
	}
	// Let the background watcher see the empty thread before it has a first turn.
	time.Sleep(4 * time.Second)
	nativeStart := false
	for _, line := range strings.Split(read("server.log"), "\n") {
		if strings.Contains(line, "Codex Desktop") && strings.Contains(line, `"thread/start"`) && strings.Contains(line, "unix_socket") {
			nativeStart = true
			break
		}
	}
	if !nativeStart || len(view()) != 0 {
		t.Fatal("desktop did not create exactly one blank native thread")
	}
	t.Log("desktop created empty project thread over the private Unix socket")
	status, err := cmd(repo+"/scripts/native.sh", "check", proj).Output()
	if err != nil || !strings.Contains(string(status), "已加载 1 条会话") {
		t.Fatal("read-only project diagnostics failed")
	}
	call("thread/resume", M{"threadId": id})
	if len(view()) != 0 {
		t.Fatal("unexpected activity")
	}
	call("turn/start", M{"threadId": id, "input": Text("TL_DESKTOP_START"), "approvalPolicy": "on-request"})
	select {
	case <-ui:
		t.Fatal("desktop exited early")
	case <-ctx.Done():
		t.Fatal("phone timed out", read("phone.log"))
	case e := <-phone:
		t.Log(read("phone.log"))
		if e != nil {
			t.Fatal("mobile assertions failed", e)
		}
	}
	turns := view()
	if len(turns) != 4 {
		t.Fatal("unexpected turn count", len(turns))
	}
	for i, want := range []string{"completed", "completed", "interrupted", "completed"} {
		if turns[i].Status != want {
			t.Fatal("wrong status", i, turns[i].Status)
		}
	}
	last, _ := json.Marshal(turns[3].Items)
	if !strings.Contains(string(last), "TL_SUPPLEMENT") || read("project/proof.txt") != "threadline-once" {
		t.Fatal("missing steer or duplicate side effect")
	}
	if ids, e := c.loadedIDs(ctx); e != nil || len(ids) != 1 || !ids[id] {
		t.Fatal("unexpected extra thread")
	}
	t.Log("verified the original ID after 4 turns and exactly one marker")
	// Restart only the isolated process that this test spawned. Keep both
	// the agent and the shared server connected throughout the restart.
	if err := desktop.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ui:
	case <-time.After(8 * time.Second):
		t.Fatal("test desktop did not quit")
	}
	before := len(read("server.log"))
	reopened := cmd(app+"/MacOS/ChatGPT", "--user-data-dir="+gui, "--proxy-server=http://127.0.0.1:1", "--disable-background-networking", "--no-first-run", "codex://threads/"+id)
	reopened.Env = append(reopened.Env, "CODEX_APP_SERVER_WS_URL="+strings.TrimSpace(string(url)))
	start(reopened, "reopened-client")
	wait("restarted desktop on the same socket", func() bool {
		log := read("server.log")
		if len(log) <= before {
			return false
		}
		for _, line := range strings.Split(log[before:], "\n") {
			if strings.Contains(line, "Codex Desktop") && strings.Contains(line, "unix_socket") &&
				(strings.Contains(line, `"thread/read"`) || strings.Contains(line, `"thread/resume"`)) {
				return true
			}
		}
		return false
	})
	ids, lookupErr := c.loadedIDs(ctx)
	n := len(view())
	once := read("project/proof.txt") == "threadline-once"
	if lookupErr != nil || len(ids) > 2 || !ids[id] || n != 4 || !once {
		t.Fatalf("restart loaded=%d original=%t turns=%d markerOnce=%t error=%v", len(ids), ids[id], n, once, lookupErr)
	}
	// A desktop launch can prime one empty composer in the current project.
	for other := range ids {
		if other == id {
			continue
		}
		var info struct {
			Thread struct {
				Turns                    []Turn
				ID, Cwd, Preview, Source string
			}
		}
		if json.Unmarshal(call("thread/read", M{"threadId": other, "includeTurns": true}), &info) != nil ||
			info.Thread.ID != other || info.Thread.Cwd != proj || info.Thread.Source != "vscode" ||
			len(info.Thread.Turns) != 0 || info.Thread.Preview != "" {
			t.Fatal("restart created another non-empty or unrelated thread")
		}
	}
	wait("desktop re-open of the original ID", func() bool {
		return strings.Contains(read("reopened-client.log"), id)
	})
	t.Log("restarted isolated desktop connected to the same server, four turns and a single marker retained")
}
