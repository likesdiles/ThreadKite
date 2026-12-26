package codex

import (
	"encoding/json"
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
