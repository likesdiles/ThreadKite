//go:build ignore

// Build one synthetic paginated history in the disposable Playwright profile.
// A provider's raw image_generation_call alone isn't a visible Codex item.
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"threadline/internal/codex"
	"time"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func main() {
	temp := os.Args[1]
	if !strings.HasPrefix(filepath.Base(temp), "threadline-projects-") || filepath.Dir(temp) != codex.Root("/tmp") || codex.Root(temp) != temp {
		panic("expected isolated test directory")
	}
	project := filepath.Join(temp, "folder-0")
	png, err := os.ReadFile(filepath.Join(project, "样图 1.png"))
	check(err)
	screenshot := filepath.Join(project, "nested", ".local", "screens", "viewed.png")
	check(os.MkdirAll(filepath.Dir(screenshot), 0700))
	check(os.WriteFile(screenshot, png, 0600))
	check(os.WriteFile(filepath.Join(project, "invalid.png"), []byte("plain text"), 0600))
	large := filepath.Join(project, "large.png")
	check(os.WriteFile(large, png, 0600))
	check(os.Truncate(large, 12<<20+1))
	now := time.Now()
	root := filepath.Join(temp, "sessions", now.Format("2006/01/02"))
	check(os.MkdirAll(root, 0700))
	const id = "01941234-1234-7210-abcd-0123456789ab"
	const turn = "01941234-1234-7210-abcd-0123456789ac"
	path := filepath.Join(root, "rollout-"+now.Format("2006-01-02T15-04-05")+"-"+id+".jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	check(err)
	seq := 0
	add := func(kind string, payload codex.M) {
		check(json.NewEncoder(f).Encode(codex.M{"timestamp": now.UTC(), "ordinal": seq, "type": kind, "payload": payload}))
		seq++
	}
	add("session_meta", codex.M{"id": id, "timestamp": now.UTC(), "cwd": project, "cli_version": "0.180.0", "source": "vscode", "history_mode": "paginated", "originator": "codex_cli_rs", "model_provider": "demo"})
	add("event_msg", codex.M{"type": "task_started", "turn_id": turn, "started_at": now.Unix()})
	item := func(v codex.M) {
		add("event_msg", codex.M{"type": "item_completed", "thread_id": id, "turn_id": turn, "item": v, "started_at_ms": now.UnixMilli(), "completed_at_ms": now.UnixMilli()})
	}
	item(codex.M{"type": "UserMessage", "id": "test-user", "content": codex.Text("给我一张示例图")})
	item(codex.M{"type": "ImageGeneration", "id": "ig_demo", "status": "completed", "result": base64.StdEncoding.EncodeToString(png)})
	text := "![配色示例](样图%201.png)\n\n[查看原稿](<" + project + "/样图 1.png>)\n\n![不存在的图](missing.png)\n\n![外站](https://example.org/ignore.png)"
	text += "\n\n[直接引用隐藏路径](" + screenshot + ")\n\n![文件过大](large.png)\n\n![无效格式](invalid.png)"
	item(codex.M{"type": "AgentMessage", "id": "msg_demo", "content": []codex.M{{"type": "Text", "text": text}}})
	item(codex.M{"type": "ImageView", "id": "view_demo", "path": "file:" + screenshot})
	add("event_msg", codex.M{"type": "task_complete", "turn_id": turn, "completed_at": now.Unix()})
	check(f.Close())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := codex.Dial(ctx, filepath.Join(temp, "app-server-control/app-server-control.sock"))
	check(err)
	defer client.Close()
	_, err = client.Call(ctx, "thread/resume", codex.M{"threadId": id})
	check(err)
	fmt.Print(id)
}
