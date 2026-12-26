package codex

import (
	"context"
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"
)

func (i *Item) markImage(turn string) {
	i.ArtifactTurn = ""
	if i.Type == "agentMessage" && i.ID != "" && strings.Contains(i.Text, ".local/packages/") {
		i.ArtifactTurn = turn
	}
	i.ImageTurn = ""
	i.ViewTurn = ""
	if i.Type == "imageView" && i.ID != "" && i.Text != "" {
		i.ViewTurn = turn
	}
	if i.Type == "userMessage" && i.InputImages > 0 && i.ID != "" {
		i.ImageTurn = turn
	}
	tool := i.ToolImages > 0 && (i.Type == "mcpToolCall" || i.Type == "dynamicToolCall" || i.Type == "functionCallOutput")
	if (tool || i.Type == "imageGeneration") && i.ID != "" && completeImage(i.Type, i.Status) {
		i.ImageTurn = turn
	}
}

// Permit a packaged deliverable only when a dated assistant message links
// that exact file in this workspace. Other hidden paths stay inaccessible.
func (w *Workspace) PackageTime(ctx context.Context, id, turn, item, path string) (int64, error) {
	relative, err := filepath.Rel(w.Root, path)
	if w.Root == "" || err != nil || !filepath.IsLocal(relative) || filepath.Clean(path) != path ||
		!strings.HasSuffix(filepath.Dir(path), "/.local/packages") ||
		turn == "" || item == "" || len(turn) > 512 || len(item) > 512 || w.CheckImageThread(ctx, id) != nil {
		return 0, ErrStale
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".zip", ".gz", ".tar", ".dmg", ".apk", ".pkg", ".pdf", ".sha256", ".xlsx", ".pptx", ".docx":
	default:
		return 0, ErrStale
	}
	raw, at, err := w.imageItem(ctx, id, turn, item)
	var message struct{ Type, Text string }
	if err != nil || at <= 0 || json.Unmarshal(raw, &message) != nil || message.Type != "agentMessage" {
		return 0, ErrStale
	}
	for _, part := range strings.Split(message.Text, "](")[1:] {
		dest, _, ok := strings.Cut(part, ")")
		if decoded, e := url.PathUnescape(dest); ok && e == nil && decoded == path {
			return at, nil
		}
	}
	return 0, ErrStale
}

// Recheck the conversation's current workspace even for a previously loaded
// item. Image reads are passive and never join a session or resume a turn.
func (w *Workspace) CheckImageThread(ctx context.Context, id string) error {
	if id == "" || w.Only != "" && w.Only != id {
		return ErrStale
	}
	s := Session{client: w.Client, id: id, allowed: w.allowed}
	_, err := s.metadata(ctx)
	return err
}

// GeneratedImage accepts only generated results, never an upload URL. On
// servers storing images as attachments the item may instead name a saved
// file, which still needs the owner's file access checks in the bridge.
func (w *Workspace) GeneratedImage(ctx context.Context, id, turn, item string) (result, path string, err error) {
	if turn == "" || item == "" || len(turn) > 512 || len(item) > 512 || w.CheckImageThread(ctx, id) != nil {
		return "", "", ErrStale
	}
	raw, err := w.Client.Call(ctx, "thread/images/read", M{"threadId": id, "turnId": turn, "itemId": item, "index": 0})
	if err == nil {
		var reply struct{ Result string }
		if json.Unmarshal(raw, &reply) == nil && reply.Result != "" {
			return reply.Result, "", nil
		}
	}
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}
	raw, _, err = w.imageItem(ctx, id, turn, item)
	if err != nil {
		return "", "", err
	}
	var generated struct{ Type, Result, SavedPath string }
	if json.Unmarshal(raw, &generated) != nil || generated.Type != "imageGeneration" {
		return "", "", ErrStale
	}
	return generated.Result, generated.SavedPath, nil
}

func (w *Workspace) imageItem(ctx context.Context, id, turn, item string) (json.RawMessage, int64, error) {
	raw, err := w.Client.Call(ctx, "thread/items/read", M{"threadId": id, "turnId": turn, "itemIds": []string{item}, "deferImages": false})
	var candidates []json.RawMessage
	var completedAt int64
	if err != nil && strings.Contains(err.Error(), "(-32601)") {
		raw, err = w.Client.Call(ctx, "thread/read", M{"threadId": id, "includeTurns": true})
		var page struct {
			Thread struct {
				ID, Cwd string
				Turns   []struct {
					ID    string
					Items []json.RawMessage
				}
			}
		}
		if err != nil || json.Unmarshal(raw, &page) != nil || page.Thread.ID != id || !w.allowed(id, page.Thread.Cwd) {
			return nil, 0, ErrStale
		}
		for _, t := range page.Thread.Turns {
			if t.ID == turn {
				candidates = t.Items
				break
			}
		}
	} else {
		var page struct {
			Data []struct {
				TurnID        string
				Item          json.RawMessage
				CompletedAtMs int64
			}
		}
		if err != nil || json.Unmarshal(raw, &page) != nil || len(page.Data) != 1 || page.Data[0].TurnID != turn {
			return nil, 0, ErrStale
		}
		completedAt = page.Data[0].CompletedAtMs
		candidates = []json.RawMessage{page.Data[0].Item}
	}
	for _, r := range candidates {
		var head struct{ ID string }
		if json.Unmarshal(r, &head) == nil && head.ID == item {
			return r, completedAt, nil
		}
	}
	return nil, 0, ErrStale
}

// A filename in Markdown or supplied by the device is not evidence that
// Codex viewed the file. Only a dated native imageView in this workspace is.
func (w *Workspace) ViewedAt(ctx context.Context, id, turn, item, path string) (int64, error) {
	if turn == "" || item == "" || len(turn) > 512 || len(item) > 512 ||
		!filepath.IsAbs(path) || filepath.Clean(path) != path || w.Root == "" ||
		w.CheckImageThread(ctx, id) != nil {
		return 0, ErrStale
	}
	raw, at, err := w.imageItem(ctx, id, turn, item)
	var view struct{ Type, Path string }
	if err != nil || at <= 0 || json.Unmarshal(raw, &view) != nil || view.Type != "imageView" || view.Path != path {
		return 0, ErrStale
	}
	return at, nil
}

// Only typed image blocks from tool outputs are eligible. Do not expose
// arguments, arbitrary text, remote URLs or structured result objects.
func completeImage(kind, status string) bool {
	return status == "completed" || status == "succeeded" || (kind == "functionCallOutput" && status == "")
}

func toolImages(raw []byte) []string {
	var output struct {
		Type, Status string
		Result       struct{ Content []json.RawMessage }
		ContentItems []struct{ Type, ImageURL string }
		Output       json.RawMessage
	}
	if json.Unmarshal(raw, &output) != nil || !completeImage(output.Type, output.Status) {
		return nil
	}
	var images []string
	switch output.Type {
	case "functionCallOutput":
		var blocks []struct {
			Type string
			URL  string `json:"image_url"`
		}
		if json.Unmarshal(output.Output, &blocks) != nil {
			return nil
		}
		for _, block := range blocks {
			if block.Type == "input_image" && strings.HasPrefix(block.URL, "data:image/") {
				images = append(images, block.URL)
			}
		}
	case "mcpToolCall":
		for _, block := range output.Result.Content {
			var v struct{ Type, Data string }
			if json.Unmarshal(block, &v) == nil && v.Type == "image" && v.Data != "" {
				images = append(images, v.Data)
			}
		}
	case "dynamicToolCall":
		for _, v := range output.ContentItems {
			if v.Type == "inputImage" && strings.HasPrefix(v.ImageURL, "data:image/") {
				images = append(images, v.ImageURL)
			}
		}
	}
	return images
}

func (w *Workspace) ToolImage(ctx context.Context, id, turn, item string, index int) (string, error) {
	if index < 0 || turn == "" || item == "" || len(turn) > 512 || len(item) > 512 || w.CheckImageThread(ctx, id) != nil {
		return "", ErrStale
	}
	raw, _, err := w.imageItem(ctx, id, turn, item)
	if err != nil {
		return "", err
	}
	images := toolImages(raw)
	if index >= len(images) {
		return "", ErrStale
	}
	return images[index], nil
}

// A Markdown link may refer to the original under CODEX_HOME. Never grant
// access to the rest of that directory or another thread's generated files.
func (w *Workspace) ImageDirectory(ctx context.Context, id, path string) (string, error) {
	if id == "" || strings.ContainsAny(id, "/\\.") || !filepath.IsAbs(path) {
		return "", ErrStale
	}
	home, err := homeDirectory()
	if err != nil {
		return "", err
	}
	root := filepath.Join(home, "generated_images", id)
	if filepath.Dir(path) != root || filepath.Clean(path) != path || Root(root) != root || w.CheckImageThread(ctx, id) != nil {
		return "", ErrStale
	}
	return root, nil
}

// Only the number of pictures is sent with the timeline. Resolve the actual
// input from the original item on demand, without accepting a device path.
type inputPicture struct {
	Type, URL, Path string
	ImageRef        *struct{ Index int }
}

func inputPictures(raw []byte) []inputPicture {
	var message struct {
		Type    string
		Content []inputPicture
	}
	if json.Unmarshal(raw, &message) != nil || message.Type != "userMessage" {
		return nil
	}
	var out []inputPicture
	for _, c := range message.Content {
		switch c.Type {
		case "image":
			if strings.HasPrefix(c.URL, "data:image/") {
				out = append(out, inputPicture{URL: c.URL})
			} else if c.ImageRef != nil {
				// Paged lists defer image data. Count the placeholder, then
				// re-read the exact item with deferImages=false on demand.
				out = append(out, inputPicture{ImageRef: c.ImageRef})
			}
		case "localImage":
			if c.Path != "" {
				out = append(out, inputPicture{Path: c.Path})
			}
		}
	}
	return out
}

func (w *Workspace) InputPicture(ctx context.Context, id, turn, item string, index int) (string, string, int64, error) {
	if index < 0 || turn == "" || item == "" || len(turn) > 512 || len(item) > 512 || w.CheckImageThread(ctx, id) != nil {
		return "", "", 0, ErrStale
	}
	raw, at, err := w.imageItem(ctx, id, turn, item)
	if err != nil {
		return "", "", 0, err
	}
	pictures := inputPictures(raw)
	if index >= len(pictures) {
		return "", "", 0, ErrStale
	}
	p := pictures[index]
	if p.ImageRef != nil {
		return "", "", 0, ErrStale
	}
	return p.URL, p.Path, at, nil
}
