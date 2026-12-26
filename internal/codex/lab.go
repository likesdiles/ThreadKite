package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// Lab hosts a local scripted Responses fixture. The CLI and the approval are real.
type Lab struct {
	Client          *Client
	Socket, ID, Dir string
	Close           func()
}

func StartLab(ctx context.Context) (*Lab, error) {
	return startLab(ctx, true)
}

// A desktop may create an idle thread in advance, before any history exists.
func startLab(ctx context.Context, submit bool) (*Lab, error) {
	root, err := os.MkdirTemp("/tmp", "tl-")
	if err != nil {
		return nil, err
	}
	var closers []func()
	clean := func() {
		for i := len(closers) - 1; i >= 0; i-- {
			closers[i]()
		}
		os.RemoveAll(root)
	}
	success := false
	defer func() {
		if !success {
			clean()
		}
	}()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/responses") {
			http.NotFound(w, r)
			return
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		i := n.Add(1)
		id := fmt.Sprintf("resp_%d", i)
		if i > 100 {
			http.Error(w, "fixture loop", 400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		event := func(v M) { j, _ := json.Marshal(v); fmt.Fprintf(w, "event: %s\ndata: %s\n\n", v["type"], j) }
		event(M{"type": "response.created", "response": M{"id": id, "status": "in_progress", "output": []M{}}})
		reply := "已收到补充指令，电脑端可以在原会话看到这条消息。"
		if i == 3 {
			reply = "已收到补充指令。可以在电脑上查看 `proof.txt` 的内容。\n\n```sh\ncat proof.txt\n```"
		}
		if i == 3 && strings.Contains(string(b), "检查移动排版") {
			reply = "## 移动端布局已更新\n\n**首页**和 `/settings` 都已适配。~~旧版侧栏~~ 已移除。\n\n> 先在手机上确认表格和代码能左右滑动。\n\n1. 打开[预览说明](https://example.org/guide)\n2. 检查 *深色模式*\n\n- [x] 顶栏\n- [ ] 键盘\n\n| 页面 | 状态 | 视口宽度 | 验证设备 |\n| --- | --- | --- | --- |\n| 首页 | 通过 | 390 px | 手机 |\n\n```sh\nprintf '%s' 'the contents of a long command stay inside this code block'\n```\n\n---\n\n![示意图](https://example.org/tracker.png) <img src=x onerror=alert(1)> [拒绝](javascript:alert(2)) [本地](/private/test)"
		}
		if i == 3 && strings.Contains(string(b), "等待中断") {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(10 * time.Second):
			}
		}
		if i == 3 && strings.Contains(string(b), "给我两个选项") {
			reply = "你希望先验证哪个功能？\n\n1. 手机排版\n2. 消息队列"
		}
		if i == 4 && strings.Contains(string(b), "自定义验证") && strings.Contains(string(b), "手机优先") {
			reply = "已收到两项选择。"
		}
		if i == 4 && strings.Contains(string(b), "测试异步选项") && !strings.Contains(string(b), "先完成") {
			// Leave the turn steerable while the user answers on a second client.
			select {
			case <-r.Context().Done():
				return
			case <-time.After(12 * time.Second):
			}
		}
		if i >= 4 && strings.Contains(string(b), "send_user_message_question_reply") &&
			strings.Contains(string(b), "自定义网络") && strings.Contains(string(b), "没有任何提示") {
			reply = "已收到异步回答。"
		}
		if i == 2 {
			reply = "本次审批已结束。没有写入标记。"
			if data, _ := os.ReadFile(filepath.Join(root, "proof.txt")); string(data) == "threadline-once" {
				reply = "验证通过。标记只写入了一次。现在可以继续这段对话。"
			}
		}
		item := M{"type": "message", "id": "msg_" + id, "role": "assistant", "content": []M{{"type": "output_text", "text": reply}}}
		index := 0
		if i == 3 && strings.Contains(string(b), "测试异步选项") {
			raw, _ := json.Marshal(M{"questions": []M{
				{"title": "点「开启审批与任务通知」之后，页面有什么变化？", "options": []string{"没有任何提示", "显示注册超时", "已开启"}},
				{"title": "这台电脑目前使用什么网络？", "options": []string{"直接联网", "通过代理联网"}},
			}})
			item = M{"type": "function_call", "name": "request_user_input_async", "call_id": "call_async_fixture", "id": "fc_async", "arguments": string(raw)}
		}
		if i == 3 && strings.Contains(string(b), "确认设计选项") {
			raw, _ := json.Marshal(M{"questions": []M{
				{"id": "layout", "header": "布局", "question": "这次优先调整哪个端的排版？", "options": []M{
					{"label": "手机优先（推荐）", "description": "先优化小屏阅读和单手操作。"},
					{"label": "桌面优先", "description": "先优化宽屏的信息密度。"},
				}},
				{"id": "theme", "header": "外观", "question": "界面默认使用哪种外观？", "options": []M{
					{"label": "跟随系统", "description": "自动切换明暗模式。"},
					{"label": "浅色", "description": "始终使用浅色背景。"},
				}},
			}})
			item = M{"type": "function_call", "name": "request_user_input", "call_id": "call_questions", "id": "fc_questions", "arguments": string(raw)}
		}
		if i == 1 {
			info := M{"type": "message", "id": "msg_intro", "role": "assistant", "phase": "commentary", "content": []M{{"type": "output_text", "text": "我会在临时目录写入一条记录。你可以先刷新页面，再批准这条命令。我会检查文件里有几条记录。"}}}
			event(M{"type": "response.output_item.done", "output_index": 0, "item": info})
			index = 1
			tool := "shell_command"
			args := M{"command": "printf threadline-once >> proof.txt", "sandbox_permissions": "require_escalated", "justification": "在临时目录的 proof.txt 里追加一条测试记录。"}
			if !strings.Contains(string(b), `"name":"shell_command"`) {
				tool = "exec_command"
				args = M{"cmd": "printf threadline-once >> proof.txt", "sandbox_permissions": "require_escalated", "justification": "在临时目录的 proof.txt 里追加一条测试记录。"}
			}
			raw, _ := json.Marshal(args)
			item = M{"type": "function_call", "name": tool, "call_id": "call_check", "id": "fc_check", "arguments": string(raw)}
		}
		event(M{"type": "response.output_item.done", "output_index": index, "item": item})
		event(M{"type": "response.completed", "response": M{"id": id, "status": "completed", "output": []M{item}, "usage": M{"input_tokens": 1, "output_tokens": 1, "total_tokens": 2}}})
	}))
	closers = append(closers, srv.Close)
	config := fmt.Sprintf("model = \"gpt-5\"\nmodel_provider = \"probe\"\n[model_providers.probe]\nname = \"isolated\"\nbase_url = %q\nwire_api = \"responses\"\n", srv.URL+"/v1")
	// Advertise the async tool to the disposable lab model only.
	model := M{
		"slug": "gpt-5", "display_name": "Lab", "shell_type": "unified_exec",
		"visibility": "list", "supported_in_api": true, "priority": 1,
		"base_instructions": "Local fixture", "supported_reasoning_levels": []M{},
		"experimental_supported_tools": []string{"request_user_input_async"},
		"support_verbosity":            false, "truncation_policy": M{"mode": "tokens", "limit": 10000},
	}
	catalog, _ := json.Marshal(M{"models": []M{model}})
	if err := os.WriteFile(filepath.Join(root, "models.json"), catalog, 0600); err != nil {
		return nil, err
	}
	config = fmt.Sprintf("model_catalog_json = %q\n", filepath.Join(root, "models.json")) + config
	config += "\n[features]\ndefault_mode_request_user_input = true\n"
	if err := os.WriteFile(filepath.Join(root, "config.toml"), []byte(config), 0600); err != nil {
		return nil, err
	}
	sock := filepath.Join(root, "app-server-control", "app-server-control.sock")
	cmd := exec.CommandContext(ctx, "codex", "app-server", "--listen", "unix://")
	cmd.Dir = root
	cmd.Env = []string{"HOME=" + root, "CODEX_HOME=" + root, "PATH=" + os.Getenv("PATH"), "TMPDIR=" + root, "RUST_LOG=error", "GIT_ALLOW_PROTOCOL=file", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "NO_PROXY=127.0.0.1,localhost"}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	closers = append(closers, func() { cmd.Process.Kill(); cmd.Wait() })
	for i := 0; i < 150; i++ {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	a, err := Dial(ctx, sock)
	if err != nil {
		return nil, err
	}
	closers = append(closers, a.Close)
	b, err := a.Call(ctx, "thread/start", M{"cwd": root, "sandbox": "workspace-write", "approvalPolicy": "on-request"})
	if err != nil {
		return nil, err
	}
	var created struct{ Thread struct{ ID string } }
	if json.Unmarshal(b, &created) != nil || created.Thread.ID == "" {
		return nil, errors.New("missing fixture thread")
	}
	id := created.Thread.ID
	if submit {
		if _, err = a.Call(ctx, "turn/start", M{"threadId": id, "input": Text("请帮我验证手机接续。断线重连以后，同一条命令只能执行一次。")}); err != nil {
			return nil, err
		}
	}
	success = true
	return &Lab{Client: a, Socket: sock, ID: id, Dir: root, Close: clean}, nil
}
