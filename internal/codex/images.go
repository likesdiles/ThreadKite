package codex

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

func (i *Item) markImage(turn string) {
	i.OutputTurn = ""
	if i.ID != "" {
		switch i.Type {
		case "webSearch":
			i.OutputTurn = turn
		case "mcpToolCall", "dynamicToolCall", "functionCallOutput":
			if completeImage(i.Type, i.Status) {
				i.OutputTurn = turn
			}
		}
	}
	i.ArtifactTurn = ""
	if i.Type == "agentMessage" && i.ID != "" && strings.Contains(i.Text, "](") {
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

// An ID-only pairing never grants directory access. Resolve the directory on
// the host and require a dated link from this exact assistant item. The same
// evidence is required for the narrow .local/packages exception in projects.
func (w *Workspace) LinkedFile(ctx context.Context, id, turn, item, path string) (string, int64, error) {
	if w.Lab || w.Client == nil || id == "" || turn == "" || item == "" || len(turn) > 512 || len(item) > 512 ||
		path == "" || len(path) > 4096 || filepath.Clean(path) != filepath.FromSlash(path) {
		return "", 0, ErrStale
	}
	session := Session{client: w.Client, id: id, allowed: w.allowed}
	meta, err := session.metadata(ctx)
	if err != nil {
		return "", 0, ErrStale
	}
	root := Root(meta.Cwd)
	if root == "" || filepath.Dir(root) == root || (w.Root != "" && root != w.Root) {
		return "", 0, ErrStale
	}
	relative := filepath.FromSlash(path)
	if filepath.IsAbs(relative) {
		relative, err = filepath.Rel(root, relative)
		// An extra export directory is an explicit host setting. It is
		// never added to the project catalog or exposed to directory tools.
		if err != nil || !filepath.IsLocal(relative) {
			export := filepath.Clean(os.Getenv("THREADKITE_EXPORT_DIR"))
			if !filepath.IsAbs(export) || export == filepath.Dir(export) || Root(export) != export {
				return "", 0, ErrStale
			}
			root = export
			relative, err = filepath.Rel(root, path)
		}
	}
	if err != nil || !filepath.IsLocal(relative) {
		return "", 0, ErrStale
	}
	if strings.HasSuffix("/"+filepath.ToSlash(filepath.Dir(relative)), "/.local/packages") {
		switch strings.ToLower(filepath.Ext(relative)) {
		case ".zip", ".gz", ".tar", ".dmg", ".apk", ".pkg", ".pdf", ".sha256", ".xlsx", ".pptx", ".docx":
		default:
			return "", 0, ErrStale
		}
	}
	raw, at, err := w.imageItem(ctx, id, turn, item)
	var message struct{ Type, Text string }
	if err != nil || at <= 0 || json.Unmarshal(raw, &message) != nil || message.Type != "agentMessage" ||
		!linksFile(message.Text, filepath.ToSlash(path)) {
		return "", 0, ErrStale
	}
	return root, at, nil
}

// Parse Markdown instead of granting paths mentioned in examples or code.
// Accept unquoted spaces only in the exact local destination being checked.
func linksFile(message, path string) bool {
	if len(message) > 512<<10 || strings.ContainsAny(path, "\r\n\x00") || strings.HasPrefix(path, "//") {
		return false
	}
	if strings.Contains(path, " ") {
		uriPath := path
		if filepath.Separator == '\\' && filepath.IsAbs(path) {
			uriPath = "/" + path
		}
		for _, dest := range []string{path, filepath.FromSlash(path), "./" + path, "file://" + uriPath, "sandbox:" + uriPath} {
			message = strings.ReplaceAll(message, "]("+dest+")", "](<"+dest+">)")
		}
	}
	doc := goldmark.DefaultParser().Parse(text.NewReader([]byte(message)))
	found := false
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var destination []byte
		switch n := node.(type) {
		case *ast.Link:
			destination = n.Destination
		case *ast.Image:
			switch strings.ToLower(filepath.Ext(path)) {
			case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".avif", ".svg", ".heic", ".heif", ".mp4", ".m4v", ".webm", ".mov", ".mp3", ".wav", ".m4a", ".flac", ".ogg", ".aac", ".opus":
				destination = n.Destination
			default:
				return ast.WalkContinue, nil
			}
		default:
			return ast.WalkContinue, nil
		}
		raw, _, _ := strings.Cut(string(destination), "#")
		raw, _, _ = strings.Cut(raw, "?")
		dest, err := url.PathUnescape(raw)
		if err != nil {
			return ast.WalkContinue, nil
		}
		switch {
		case strings.HasPrefix(strings.ToLower(dest), "file:///"):
			dest = dest[len("file://"):]
		case strings.HasPrefix(strings.ToLower(dest), "sandbox:/"):
			dest = dest[len("sandbox:"):]
		}
		dest = filepath.ToSlash(strings.TrimPrefix(dest, "./"))
		if filepath.Separator == '\\' && strings.HasPrefix(dest, "/") && filepath.IsAbs(dest[1:]) {
			dest = dest[1:]
		}
		if dest == path {
			found = true
			return ast.WalkStop, nil
		}
		return ast.WalkContinue, nil
	})
	return found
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
	path = filepath.FromSlash(path)
	if turn == "" || item == "" || len(turn) > 512 || len(item) > 512 ||
		!filepath.IsAbs(path) || filepath.Clean(path) != path || w.Root == "" ||
		w.CheckImageThread(ctx, id) != nil {
		return 0, ErrStale
	}
	raw, at, err := w.imageItem(ctx, id, turn, item)
	var view struct{ Type, Path string }
	if err != nil || at <= 0 || json.Unmarshal(raw, &view) != nil || view.Type != "imageView" || filepath.FromSlash(view.Path) != path {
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
	path = filepath.FromSlash(path)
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
