package antigravity

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const AttachmentMarker = "ThreadKite 附件（电脑临时文件，请按需读取）"

type Item struct {
	Step int    `json:"step"`
	Role string `json:"role"`
	Text string `json:"text"`
}

type Snapshot struct {
	// Local continuity evidence, excluded from JSON and phone snapshots.
	userStep      string
	taskResume    bool
	CompletedTurn string   `json:"completedTurn,omitempty"`
	Control       *Control `json:"control,omitempty"`
	Created       string   `json:"-"`
	Before        string   `json:"before,omitempty"`
	Items         []Item   `json:"items"`
	Revision      uint64   `json:"revision"`
	Stamp         string   `json:"stamp"`
	State         string   `json:"state"`
	Model         string   `json:"model,omitempty"`
	Truncated     bool     `json:"truncated,omitempty"`
	Writable      bool     `json:"writable"`
}

type event struct {
	State string
	At    time.Time
}

func (l Local) eventPath(id string) string { return filepath.Join(l.dir(), id+".json") }

// Status collection remains independent from opt-in tool decisions.
func (l Local) Hook(in io.Reader) hookOutput     { return l.handleHook(in, false) }
func (l Local) UserHook(in io.Reader) hookOutput { return l.handleHook(in, true) }

func (l Local) handleHook(in io.Reader, global bool) hookOutput {
	var h hookInput
	empty := hookOutput{}
	if !l.ready() || json.NewDecoder(io.LimitReader(in, 4<<20)).Decode(&h) != nil || !uuid.MatchString(h.ConversationID) || len(h.WorkspacePaths) != 1 || h.RootConversationID != "" && h.RootConversationID != h.ConversationID {
		return empty
	}
	h.WorkspacePaths[0] = workspacePath(h.WorkspacePaths[0])
	h.TranscriptPath = workspacePath(h.TranscriptPath)
	// A user hook sees events from CLI, IDE and unrelated folders. Filter
	// before registering a conversation, handling markers or storing events.
	// Keep tool approval strictly in the per-project hook.
	if global && (!l.appTranscript(h) || h.HookEventName == "PreToolUse" || h.HookEventName == "PostToolUse" || strings.TrimSpace(h.LastUserInput) == identify) {
		return empty
	}
	if global || (l.appTranscript(h) && h.HookEventName != "PreToolUse" && h.HookEventName != "PostToolUse" && strings.TrimSpace(h.LastUserInput) != identify) {
		if global != l.userHookFor(h.WorkspacePaths[0]) {
			return empty
		}
	}
	// A deliberate, exact marker only identifies a candidate. It cannot grant
	// access. Never scan the App's conversation directory for other threads.
	if h.HookEventName == "PreInvocation" && strings.TrimSpace(h.LastUserInput) == identify && uuid.MatchString(h.ConversationID) && filepath.IsAbs(h.WorkspacePaths[0]) {
		l.save(filepath.Join(l.dir(), "selected.json"), map[string]string{"root": h.WorkspacePaths[0], "thread": h.ConversationID})
		return empty
	}
	if (h.HookEventName == "SessionStart" || h.HookEventName == "PreInvocation") && uuid.MatchString(h.ConversationID) {
		for _, a := range l.Accesses() {
			if a.Root == h.WorkspacePaths[0] && a.Discover() {
				_ = l.remember(a, h.ConversationID, false)
			}
		}
	}
	state := "running"
	switch h.HookEventName {
	case "SessionStart", "PostInvocation":
		state = ""
	case "PreInvocation", "PostToolUse":
	case "PreToolUse":
		state = "tool"
	case "Stop":
		if h.FullyIdle != nil && *h.FullyIdle {
			switch h.TerminationReason {
			case "NO_TOOL_CALL", "TERMINAL_STEP_TYPE":
				state = "done"
			case "USER_CANCELED":
				state = "canceled"
			case "TERMINAL_CUSTOM_HOOK":
				state = "stopped"
			case "ERROR":
				state = "failed"
			default:
				state = "check"
			}
		}
	default:
		return empty
	}
	controllers := make(map[string]string)
	owners := make(map[string]string)
	shared := false
	for _, g := range l.Grants() {
		if g.Thread != h.ConversationID || g.Root != h.WorkspacePaths[0] || g.dedicated {
			continue
		}
		shared = true
		if g.controller() != "" {
			controllers[g.Device] = g.controller()
		}
		if g.reviewKey != "" {
			owners[g.Device] = g.reviewKey
		}
	}
	if shared && state != "" {
		l.save(l.eventPath(h.ConversationID), event{state, time.Now()})
	}
	if len(owners) == 0 && h.HookEventName == "PreToolUse" && l.appTranscript(h) {
		// A full registration list or unreadable record must not silently
		// turn review off. An explicit individual grant still takes priority.
		manual := make(map[string]bool)
		for _, g := range l.individual() {
			if g.Thread == h.ConversationID {
				manual[g.Device] = true
			}
		}
		for _, a := range l.Accesses() {
			if a.Root == h.WorkspacePaths[0] && a.reviews() && !manual[a.Device] {
				return hookOutput{Decision: "deny", Reason: "ThreadKite could not register this conversation for review."}
			}
		}
	}
	if h.HookEventName != "PreToolUse" {
		owners = controllers
	}
	if len(owners) == 0 || h.HookEventName == "PostToolUse" {
		return empty
	}
	return l.consult(h, owners)
}

const identify = "ThreadKite: identify this conversation. Reply OK only. No tools."

func (l Local) save(path string, v any) {
	_ = l.store(path, v)
}
func (l Local) store(path string, v any) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".event-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(v)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (l Local) snapshot(id string) (Snapshot, error) { return l.page(id, "") }

// Cursor points to the first record of the next page. Validate the boundary
// even if the file has been truncated or rewritten since the previous read.
func (l Local) page(id, cursor string) (Snapshot, error) {
	var s Snapshot
	if !uuid.MatchString(id) {
		return s, unavailable
	}
	brain := filepath.Join(l.Home, ".gemini/antigravity/brain")
	path := filepath.Join(brain, id, ".system_generated/logs/transcript.jsonl")
	if real, err := filepath.EvalSymlinks(path); err != nil || real != path {
		return s, unavailable
	}
	root, err := os.OpenRoot(brain)
	if err != nil {
		return s, unavailable
	}
	defer root.Close()
	f, err := root.Open(filepath.Join(id, ".system_generated/logs/transcript.jsonl"))
	if err != nil {
		return s, unavailable
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return s, unavailable
	}
	const limit = 2 << 20
	until := info.Size()
	var upper uint64
	if cursor != "" {
		before, index, ok := strings.Cut(cursor, ":")
		if !ok || len(cursor) > 40 {
			return s, unavailable
		}
		until, err = strconv.ParseInt(before, 10, 64)
		if err != nil || until <= 0 || until >= info.Size() {
			return s, unavailable
		}
		upper, err = strconv.ParseUint(index, 10, 32)
		if err != nil || upper > 100000000 {
			return s, unavailable
		}
		var delimiter [1]byte
		if _, err = f.ReadAt(delimiter[:], until-1); err != nil || delimiter[0] != '\n' {
			return s, unavailable
		}
		var next struct {
			Index *int `json:"step_index"`
		}
		if json.NewDecoder(io.NewSectionReader(f, until, limit)).Decode(&next) != nil || next.Index == nil || *next.Index != int(upper) {
			return s, unavailable
		}
	}
	start := max(int64(0), until-limit)
	data, err := io.ReadAll(io.NewSectionReader(f, start, until-start))
	if err != nil {
		return s, unavailable
	}
	if start > 0 {
		_, data, _ = bytes.Cut(data, []byte{'\n'})
		s.Truncated = true
	}
	// Find the last 100 records before splitting. A tail full of short
	// lines must not allocate a slice header for each line in the file.
	trimmed := bytes.TrimRight(data, "\r\n")
	dataEnd := until - int64(len(data)-len(trimmed))
	data = trimmed
	end := len(data)
	for range 100 {
		end = bytes.LastIndexByte(data[:end], '\n')
		if end < 0 {
			break
		}
	}
	if end >= 0 {
		data = data[end+1:]
		s.Truncated = true
	}
	// Each decoded item retains its row boundary until applying the text
	// budget, so an oversized page never skips the displaced messages.
	offset := dataEnd - int64(len(data))
	pageStart := offset
	firstIndex := -1
	var boundaries []int64
	lines := bytes.Split(data, []byte{'\n'})
	s.Items = []Item{}
	total := 0
	for _, line := range lines {
		position := offset
		offset += int64(len(line) + 1)
		var r struct {
			Index                                *int `json:"step_index"`
			Type, Source, Status, Content, Model string
		}
		if json.Unmarshal(line, &r) != nil || r.Index == nil || *r.Index < 0 || *r.Index > 100000000 || uint64(*r.Index+1) <= s.Revision {
			return Snapshot{}, unavailable
		}
		if firstIndex < 0 {
			firstIndex = *r.Index
		}
		if cursor != "" && uint64(*r.Index) >= upper {
			return Snapshot{}, unavailable
		}
		s.Revision = uint64(*r.Index + 1)
		s.taskResume = r.Type == "SYSTEM_MESSAGE" && r.Source == "SYSTEM" && r.Status == "DONE" && strings.Contains(r.Content, " sender="+id+"/task-")
		s.State = "running"
		role, text := "", ""
		switch {
		case r.Status == "CANCELED":
			s.State = "canceled"
			role, text = "event", "已取消"
		case r.Status == "ERROR" || r.Status == "FAILED":
			s.State = "failed"
			role, text = "event", "执行失败"
		case r.Status != "DONE":
			continue
		case r.Type == "USER_INPUT" && r.Source == "USER_EXPLICIT":
			user := sha256.Sum256([]byte(r.Content))
			s.userStep = strconv.Itoa(*r.Index) + ":" + hex.EncodeToString(user[:])
			role, text = "user", "[请在电脑查看此输入]"
			if body, ok := strings.CutPrefix(r.Content, "<USER_REQUEST>"); ok {
				if input, _, ok := strings.Cut(body, "</USER_REQUEST>"); ok {
					text = strings.TrimSpace(input)
					if before, after, found := strings.Cut(text, "\n\n"+AttachmentMarker+"\n"); found {
						var files []string
						if json.Unmarshal([]byte(after), &files) == nil && len(files) > 0 {
							for i, path := range files {
								files[i] = filepath.Base(path)
							}
							text = before + "\n附件：" + strings.Join(files, "、")
						}
					}
				}
			}
		case r.Type == "PLANNER_RESPONSE" && r.Source == "MODEL":
			if len(r.Model) <= 100 {
				s.Model = r.Model
			}
			if strings.TrimSpace(r.Content) != "" {
				role, text = "assistant", r.Content
				s.State = "reply"
			}
		case r.Type == "GENERIC":
			role, text = "event", "工具步骤已完成"
		}
		if role == "" {
			continue
		}
		const maxText, ellipsis = 32 << 10, "…"
		if len(text) > maxText {
			text = strings.ToValidUTF8(text[:maxText-len(ellipsis)], "") + ellipsis
			s.Truncated = true
		}
		if !utf8.ValidString(text) {
			return Snapshot{}, unavailable
		}
		s.Items = append(s.Items, Item{*r.Index, role, text})
		boundaries = append(boundaries, position)
		total += len(text)
		for total > 160<<10 {
			total -= len(s.Items[0].Text)
			s.Items = s.Items[1:]
			boundaries = boundaries[1:]
			pageStart, firstIndex = boundaries[0], s.Items[0].Step
			s.Truncated = true
		}
	}
	if ev := l.latest(id); cursor == "" && ev.At.After(info.ModTime()) {
		switch ev.State {
		case "tool", "running", "done", "failed", "canceled", "stopped", "check":
			s.State = ev.State
		}
	}
	// A step may be rewritten in place. Bind sends to what was shown,
	// without including private transcript fields in the fingerprint.
	visible, err := json.Marshal(s)
	if err != nil {
		return Snapshot{}, unavailable
	}
	digest := sha256.Sum256(visible)
	s.Stamp = hex.EncodeToString(digest[:16])
	if pageStart > 0 && firstIndex >= 0 {
		s.Before = strconv.FormatInt(pageStart, 10) + ":" + strconv.Itoa(firstIndex)
	}
	return s, nil
}
