package codex

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestImageItemsRemainDeferred(t *testing.T) {
	for _, v := range []struct {
		json      string
		count     int
		clickable bool
	}{
		{`{"type":"imageGeneration","id":"i","status":"completed","result":"secret","savedPath":"/secret","inputImages":[{"url":"secret"}]}`, 0, true},
		{`{"type":"imageGeneration","id":"i","status":"completed","imageRef":{"turnId":"secret","itemId":"secret","index":0}}`, 0, true},
		{`{"type":"imageGeneration","id":"i","status":"failed","result":"secret"}`, 0, false},
		{`{"type":"mcpToolCall","id":"i","status":"completed","result":{"content":[{"type":"text","data":"secret"},{"type":"image","data":"secret1"},{"type":"image","data":"secret2"}]}}`, 2, true},
		{`{"type":"functionCallOutput","id":"i","output":[{"type":"input_image","image_url":"data:image/png;base64,secret"},{"type":"input_image","image_url":"https://secret"}]}`, 1, true},
		{`{"type":"functionCallOutput","id":"i","output":"secret"}`, 0, false},
		{`{"type":"dynamicToolCall","id":"i","status":"completed","contentItems":[{"type":"inputImage","imageUrl":"https://secret"},{"type":"inputImage","imageUrl":"data:image/png;base64,secret"}]}`, 1, true},
		{`{"type":"userMessage","id":"i","content":[{"type":"image","url":"secret"}]}`, 0, false},
	} {
		var i Item
		if err := json.Unmarshal([]byte(v.json), &i); err != nil {
			t.Fatal(err)
		}
		i.markImage("turn")
		b, err := json.Marshal(compactItem(i, "turn", "before"))
		if err != nil || strings.Contains(string(b), "secret") || i.ToolImages != v.count || (i.ImageTurn == "turn") != v.clickable {
			t.Fatal(string(b), err)
		}
	}
}

func TestImageViewCarriesItsTurnOnlyForNativeRecord(t *testing.T) {
	var i Item
	if err := json.Unmarshal([]byte(`{"type":"imageView","id":"view","path":"/p/.local/screen.png"}`), &i); err != nil {
		t.Fatal(err)
	}
	i.markImage("turn")
	if i.ImageTurn != "" || i.ViewTurn != "turn" || i.Text != "/p/.local/screen.png" {
		t.Fatal(i)
	}
	i.Type = "agentMessage"
	i.markImage("turn")
	if i.ViewTurn != "" {
		t.Fatal("a Markdown link must not inherit a view")
	}
}

func TestUserPicturesStayOutOfTimeline(t *testing.T) {
	raw := []byte(`{"type":"userMessage","id":"u","content":[
 {"type":"text","text":"prompt","path":"secret"},
 {"type":"image","url":"https://secret/image.png"},
 {"type":"localImage","path":"/secret/project.png"},
 {"type":"image","url":"data:image/png;base64,secret"},
 {"type":"image","imageRef":{"index":4,"sourceKey":"secret"}},
 {"type":"image","url":"file:///secret.png"}
 ]}`)
	var i Item
	if err := json.Unmarshal(raw, &i); err != nil {
		t.Fatal(err)
	}
	i.markImage("turn")
	b, err := json.Marshal(compactItem(i, "turn", ""))
	if err != nil || strings.Contains(string(b), "secret") || i.ImageTurn != "turn" || i.InputImages != 3 || !strings.Contains(string(b), "prompt") {
		t.Fatalf("unexpected summary %s (%v)", b, err)
	}
	inputs := inputPictures(raw)
	if len(inputs) != 3 || inputs[0].Path != "/secret/project.png" || inputs[1].URL != "data:image/png;base64,secret" || inputs[2].ImageRef == nil {
		t.Fatal("wrong image order")
	}
	if len(inputPictures([]byte(strings.Replace(string(raw), "userMessage", "agentMessage", 1)))) != 0 {
		t.Fatal("non-user payload")
	}
}

func TestDesktopLinkedFileScope(t *testing.T) {
	t.Setenv("THREADKITE_EXPORT_DIR", "")
	const id = "01234567-89ab-cdef-0123-456789abcdef"
	dir := Root(t.TempDir())
	client := &Client{done: make(chan struct{})}
	row := M{"id": "item", "type": "agentMessage"}
	entry := M{"turnId": "turn", "completedAtMs": 1234, "item": row}
	client.ws = &compatRPC{client: client, replies: map[string]M{
		"thread/read":       {"thread": M{"id": id, "cwd": dir}},
		"thread/items/read": {"data": []M{entry}},
	}}
	ids := []string{id}
	w := Workspace{Client: client, Projectless: func() []string { return ids }}
	check := func(path string, want bool) {
		t.Helper()
		root, at, err := w.LinkedFile(t.Context(), id, "turn", "item", path)
		if (err == nil) != want || want && (root != dir || at != 1234) {
			t.Fatalf("linked %q: root %q time %d err %v", path, root, at, err)
		}
	}
	path := filepath.ToSlash(filepath.Join(dir, "数据 表.csv"))
	uriPath := path
	if filepath.Separator == '\\' {
		uriPath = "/" + path
	}
	row["text"] = "[下载](file://" + strings.ReplaceAll(uriPath, " ", "%20") + ")"
	check(path, true)
	check("数据 表.csv", false)
	check(filepath.Join(dir, "other.csv"), false)
	row["text"] = "[下载](./数据 表.csv)"
	check("数据 表.csv", true)
	row["text"] = "[下载](sandbox:" + uriPath + ")"
	check(path, true)
	row["text"] = "[下载](" + filepath.FromSlash(path) + ")"
	check(path, true)
	view := filepath.Join(dir, ".local", "截图.png")
	row["type"], row["path"] = "imageView", view
	if _, err := w.ViewedAt(t.Context(), id, "turn", "item", view); err == nil {
		t.Fatal("projectless view granted hidden directory access")
	}
	project := Workspace{Client: client, Root: dir}
	if at, err := project.ViewedAt(t.Context(), id, "turn", "item", filepath.ToSlash(view)); err != nil || at != 1234 {
		t.Fatalf("mobile path did not match native image record: %d %v", at, err)
	}
	if _, err := project.ViewedAt(t.Context(), id, "turn", "item", filepath.ToSlash(view)+"2"); err == nil {
		t.Fatal("different image matched native record")
	}
	row["type"] = "agentMessage"
	delete(row, "path")
	for _, other := range []string{"../outside.txt", filepath.ToSlash(filepath.Join(filepath.Dir(dir), "outside.txt")), ".local/packages/config.json"} {
		row["text"] = "[下载](" + other + ")"
		check(other, false)
	}
	for _, example := range []string{"report.pdf", "![alt](report.pdf)", "`[x](report.pdf)`", "```\n[x](report.pdf)\n```", "[x](https://example.org/report.pdf)"} {
		row["text"] = example
		check("report.pdf", false)
	}
	row["text"] = "![绘图](test.svg)"
	check("test.svg", true)
	check("other.svg", false)
	export := Root(t.TempDir())
	external := filepath.ToSlash(filepath.Join(export, "result.csv"))
	row["text"] = "[下载](" + external + ")"
	check(external, false)
	t.Setenv("THREADKITE_EXPORT_DIR", export)
	if got, at, err := w.LinkedFile(t.Context(), id, "turn", "item", external); err != nil || got != export || at != 1234 {
		t.Fatalf("export %s %d %v", got, at, err)
	}
	check(filepath.ToSlash(filepath.Join(export, "other.csv")), false)
	t.Setenv("THREADKITE_EXPORT_DIR", "")
	check(external, false)
	row["text"] = "[下载](report.pdf)"
	row["type"] = "userMessage"
	check("report.pdf", false)
	row["type"] = "agentMessage"
	entry["completedAtMs"] = 0
	check("report.pdf", false)
	entry["completedAtMs"] = 1234
	entry["turnId"] = "different"
	check("report.pdf", false)
	entry["turnId"] = "turn"
	check("report.pdf", true)
	ids = nil
	check("report.pdf", false)
}

func TestToolProjection(t *testing.T) {
	audio := publicOutput([]byte(`{"type":"dynamicToolCall","status":"completed","contentItems":[{"type":"inputAudio","audioUrl":"data:audio/wav;base64,AQID"},{"type":"inputAudio","audioUrl":"https://example.org/audio.wav"}]}`))
	if len(audio) != 1 || audio[0].Kind != "audio" || audio[0].Text != "AQID" {
		t.Fatal(audio)
	}
	data := []byte(`{"type":"mcpToolCall","status":"completed","arguments":{"password":"PRIVATE"},"result":{"_meta":{"example":"PRIVATE"},"content":[{"type":"text","text":"OK\nAuthorization: PRIVATE"},{"type":"resource_link","uri":"https://example.org/reference","name":"Docs"},{"type":"resource_link","uri":"https://user:PRIVATE@example.org/secret"},{"type":"resource","resource":{"mimeType":"text/html","text":"<p>html</p>"}},{"type":"audio","mimeType":"audio/wav","data":"AQID"},{"type":"image","data":"PRIVATE"}],"structuredContent":{"amount":3,"token":"PRIVATE","_meta":{"hidden":"PRIVATE"},"rows":[{"api_key":"PRIVATE"}]}}}`)
	parts := publicOutput(data)
	encoded, _ := json.Marshal(parts)
	if len(parts) != 5 || parts[0].Kind != "json" || !strings.Contains(parts[0].Text, "amount") || parts[2].Kind != "source" || parts[3].Kind != "html" || parts[4].Kind != "audio" || strings.Contains(string(encoded), "PRIVATE") {
		t.Fatal(string(encoded))
	}
	for _, raw := range []string{
		`{"type":"reasoning","status":"completed","result":{"content":[{"type":"text","text":"private"}]}}`,
		`{"type":"dynamicToolCall","status":"inProgress","contentItems":[{"type":"inputText","text":"private"}]}`,
		`{"type":"webSearch","results":[{"url":"file:///tmp/test"},{"url":"javascript:foo"},{"url":"https://example.org/?token=abc"}]}`,
	} {
		if parts := publicOutput([]byte(raw)); len(parts) != 0 {
			t.Fatal(parts)
		}
	}
	for _, raw := range []string{
		`{"type":"functionCallOutput","output":[{"type":"input_text","text":"ok"}]}`,
		`{"type":"functionCallOutput","output":"ok"}`,
		`{"type":"dynamicToolCall","status":"completed","contentItems":[{"type":"inputText","text":"ok"}]}`,
		`{"type":"webSearch","results":[{"url":"https://example.org","title":"ok"}],"action":{"url":"https://example.org"}}`,
	} {
		if parts := publicOutput([]byte(raw)); len(parts) != 1 || parts[0].Text != "ok" {
			t.Fatal(parts)
		}
	}
}
