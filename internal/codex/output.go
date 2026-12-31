package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
)

// Only the owner can request these fields. Keep tool arguments, hidden app
// state, raw provider responses and binary payloads out of timeline polling.
type OutputPart struct {
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`
	URL  string `json:"url,omitempty"`
	MIME string `json:"mime,omitempty"`
}

func (w *Workspace) ToolOutput(ctx context.Context, id, turn, item string) ([]OutputPart, error) {
	if w.Lab || w.Client == nil || turn == "" || item == "" || len(turn) > 512 || len(item) > 512 || w.CheckImageThread(ctx, id) != nil {
		return nil, ErrStale
	}
	raw, _, err := w.imageItem(ctx, id, turn, item)
	if err != nil {
		return nil, ErrStale
	}
	return publicOutput(raw), nil
}

func publicOutput(raw json.RawMessage) []OutputPart {
	type block struct {
		Type, Text, Data, MimeType, URL, URI, Title, Name, AudioURL string
		Resource                                                    *struct{ Text, MimeType, URI string }
	}
	var data struct {
		Type, Status string
		Result       struct {
			Content           []block
			StructuredContent json.RawMessage
		}
		ContentItems      []block
		Output            json.RawMessage
		Results           []json.RawMessage
		Action            block
		McpAppUi          *struct{ ResourceUri string }
		McpAppResourceUri string
		AppContext        *struct{ AppName string }
	}
	out := []OutputPart{}
	if json.Unmarshal(raw, &data) != nil {
		return out
	}
	budget := 768 << 10
	limited := false
	add := func(p OutputPart) {
		if len(out) >= 40 || len(p.Text)+len(p.URL) > budget {
			limited = true
			return
		}
		budget -= len(p.Text) + len(p.URL)
		out = append(out, p)
	}
	clean := func(s string) string {
		return errorToken.ReplaceAllString(errorCred.ReplaceAllString(s, "[已隐藏]"), "[已隐藏]")
	}
	seen := map[string]bool{}
	source := func(b block) {
		href := b.URL
		if href == "" {
			href = b.URI
		}
		u, err := url.Parse(href)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" || len(href) > 4096 || seen[href] || errorCred.MatchString(href) || errorToken.MatchString(href) {
			return
		}
		seen[href] = true
		title := b.Title
		if title == "" {
			title = b.Name
		}
		if title == "" {
			title = u.Hostname()
		}
		add(OutputPart{Kind: "source", Text: clean(title), URL: href})
	}
	if data.Type == "webSearch" {
		for _, v := range data.Results {
			var b block
			if json.Unmarshal(v, &b) == nil {
				source(b)
			}
		}
		source(data.Action)
		return out
	}
	if !completeImage(data.Type, data.Status) {
		return out
	}
	var blocks []block
	switch data.Type {
	case "mcpToolCall":
		blocks = data.Result.Content
		if data.McpAppUi != nil || data.McpAppResourceUri != "" {
			name := "MCP 应用"
			if data.AppContext != nil && data.AppContext.AppName != "" {
				name = clean(data.AppContext.AppName)
			}
			add(OutputPart{Kind: "app", Text: name})
		}
		if s := data.Result.StructuredContent; len(s) > 0 && string(s) != "null" {
			var value any
			d := json.NewDecoder(strings.NewReader(string(s)))
			d.UseNumber()
			if len(s) > 250000 {
				limited = true
			} else if d.Decode(&value) == nil {
				var scrub func(any, int) any
				scrub = func(v any, depth int) any {
					if depth >= 32 {
						return "…"
					}
					switch x := v.(type) {
					case map[string]any:
						for k, y := range x {
							if strings.HasPrefix(k, "_") || errorCred.MatchString(k+": x") || errorToken.MatchString(k) {
								delete(x, k)
							} else {
								x[k] = scrub(y, depth+1)
							}
						}
					case []any:
						for i, y := range x {
							x[i] = scrub(y, depth+1)
						}
					case string:
						return clean(x)
					}
					return v
				}
				b, err := json.Marshal(scrub(value, 0))
				if err == nil {
					add(OutputPart{Kind: "json", Text: string(b)})
				}
			}
		}
	case "dynamicToolCall":
		blocks = data.ContentItems
	case "functionCallOutput":
		var s string
		if json.Unmarshal(data.Output, &s) == nil {
			blocks = []block{{Type: "text", Text: s}}
		} else if json.Unmarshal(data.Output, &blocks) != nil {
			return out
		}
	default:
		return out
	}
	for _, b := range blocks {
		switch b.Type {
		case "resource_link":
			source(b)
		case "resource", "inputText", "text", "input_text":
			if b.Type == "resource" && b.Resource != nil {
				b.Text = b.Resource.Text
				b.MimeType = b.Resource.MimeType
				source(block{URI: b.Resource.URI})
			}
			if b.Text == "" {
				continue
			}
			kind := "text"
			switch strings.TrimSpace(strings.SplitN(b.MimeType, ";", 2)[0]) {
			case "text/html":
				kind = "html"
			case "application/json":
				kind = "json"
			case "text/csv":
				kind = "csv"
			}
			if len(b.Text) > 250000 {
				limited = true
				continue
			}
			add(OutputPart{Kind: kind, Text: clean(b.Text)})
		case "audio", "inputAudio":
			if b.Type == "inputAudio" {
				head, encoded, ok := strings.Cut(b.AudioURL, ";base64,")
				if !ok || !strings.HasPrefix(head, "data:audio/") {
					continue
				}
				b.MimeType = strings.TrimPrefix(head, "data:")
				b.Data = encoded
			}
			switch b.MimeType {
			case "audio/mpeg", "audio/ogg", "audio/wav", "audio/mp4", "audio/flac":
				if len(b.Data) > budget {
					limited = true
					continue
				}
				if _, err := base64.StdEncoding.DecodeString(b.Data); err == nil && b.Data != "" {
					add(OutputPart{Kind: "audio", MIME: b.MimeType, Text: b.Data})
				}
			}
		}
	}
	if limited {
		out = append(out, OutputPart{Kind: "notice", Text: "部分内容过大，请在电脑上查看完整结果。"})
	}
	return out
}
