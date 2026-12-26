package codex

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Async questions are delivered as messages. There is no pending JSON-RPC
// request to answer, and the rest of the turn can continue in the meantime.
const replyOpen = "<send_user_message_question_reply>"
const replyClose = "</send_user_message_question_reply>"
const asyncTool = "request_user_input_async"

type QuestionReply struct {
	ID       string `json:"questionItemId"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}
type AsyncInput struct {
	Key       string     `json:"key"`
	Questions []Question `json:"questions"`
}

func questionID(call string, index int) string {
	raw, _ := json.Marshal([]any{asyncTool, call, index})
	return string(raw)
}

func (i *Item) message(raw []byte) error {
	if i.Type == "userMessage" {
		var user struct {
			Content []struct {
				Text string `json:"text"`
			}
		}
		if err := json.Unmarshal(raw, &user); err != nil {
			return err
		}
		i.Content = user.Content
		i.InputImages = len(inputPictures(raw))
		for j, c := range i.Content {
			if body, names := attachmentNames(c.Text); len(names) > 0 {
				i.Content[j].Text = body
				i.Attachments = append(i.Attachments, names...)
			}
		}
		if len(i.Content) > 0 {
			i.Replies, i.Content[0].Text = parseReplies(i.Content[0].Text)
		}
		return nil
	}
	var a struct {
		Text, Delivery string
		Questions      json.RawMessage
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}
	i.Text = a.Text
	if a.Delivery != "async" || i.ID == "" || len(i.ID) > 256 || !safeText(i.ID) || len(a.Questions) > 24000 {
		return nil
	}
	var qs []struct {
		Title    string
		Options  []string
		IsSecret bool
	}
	if json.Unmarshal(a.Questions, &qs) != nil || len(qs) == 0 || len(qs) > 32 {
		return nil
	}
	questions := make([]Question, 0, len(qs))
	for n, q := range qs {
		if q.IsSecret {
			i.Text = "请在原电脑上查看此问题。"
			return nil
		}
		if strings.TrimSpace(q.Title) == "" || len(q.Title) > 4000 || len(q.Options) > 64 {
			return nil
		}
		question := Question{ID: questionID(i.ID, n), Question: q.Title}
		for _, o := range q.Options {
			if strings.TrimSpace(o) == "" || len(o) > 4000 {
				return nil
			}
			question.Options = append(question.Options, Choice{Label: o})
		}
		questions = append(questions, question)
	}
	i.Questions = questions
	return nil
}

// Only consume a complete, leading structured response. Quoted examples,
// invalid input and text appended after the closing tag remain user text.
func parseReplies(text string) ([]QuestionReply, string) {
	body, ok := strings.CutPrefix(strings.TrimLeft(text, " \t\r\n"), replyOpen)
	if !ok || len(body) > 128<<10 {
		return nil, text
	}
	dec := json.NewDecoder(strings.NewReader(body))
	var replies []QuestionReply
	if dec.Decode(&replies) != nil || len(replies) == 0 || len(replies) > 128 {
		return nil, text
	}
	tail, ok := strings.CutPrefix(strings.TrimLeft(body[dec.InputOffset():], " \t\r\n"), replyClose)
	if !ok {
		return nil, text
	}
	for n, r := range replies {
		var id []json.RawMessage
		var tool, call string
		var index int
		if json.Unmarshal([]byte(r.ID), &id) != nil || len(id) != 3 ||
			json.Unmarshal(id[0], &tool) != nil || tool != asyncTool ||
			json.Unmarshal(id[1], &call) != nil || call == "" || len(call) > 256 || !safeText(call) ||
			json.Unmarshal(id[2], &index) != nil || string(id[2]) == "null" || index < 0 ||
			strings.TrimSpace(r.Question) == "" || strings.TrimSpace(r.Answer) == "" {
			return nil, text
		}
		replies[n].ID = questionID(call, index)
	}
	return replies, strings.TrimLeft(tail, "\r\n")
}

// Only keep the current turn. An answer seen via another device must also
// suppress an older copy of the question when the timeline is read again.
type asyncQuestions struct {
	turn     string
	scanned  bool
	pending  []Question
	answered map[string]string
}

func (q *asyncQuestions) reset(turn string) {
	if q.turn != turn {
		*q = asyncQuestions{turn: turn}
	}
}
func (q *asyncQuestions) add(it Item) {
	for _, r := range it.Replies {
		if q.answered == nil {
			q.answered = map[string]string{}
		}
		q.answered[r.ID] = r.Question
		q.pending = slices.DeleteFunc(q.pending, func(p Question) bool { return p.ID == r.ID && p.Question == r.Question })
	}
	for _, p := range it.Questions {
		if q.answered[p.ID] == p.Question || slices.ContainsFunc(q.pending, func(o Question) bool { return o.ID == p.ID }) {
			continue
		}
		q.pending = append(q.pending, p)
	}
}
func (q *asyncQuestions) form() *AsyncInput {
	if len(q.pending) == 0 {
		return nil
	}
	questions := slices.Clone(q.pending[:min(len(q.pending), 32)])
	raw, _ := json.Marshal(questions)
	return &AsyncInput{Key: tag(raw), Questions: questions}
}

// A newly connected agent may have missed the original event. Recover older
// questions from the active turn without delaying the first page or sending
// extra transcript pages to the phone. Never rescan on every poll.
func (s *Session) recoverQuestions(turn, cursor string) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var found []Item
	for i := 0; i < 4 && cursor != ""; i++ {
		p, err := s.page(ctx, cursor, mobileItems*2)
		if err != nil {
			break
		}
		cursor = p.NextCursor
		for _, r := range slices.Backward(p.Data) {
			if r.TurnID != turn {
				cursor = ""
				break
			}
			if len(r.Item.Questions)+len(r.Item.Replies) > 0 {
				found = append(found, r.Item)
			}
		}
	}
	if len(found) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.writable || s.async.turn != turn {
		return
	}
	// Keep answers that may have arrived while the page reads were in flight.
	newer := s.async.pending
	s.async.pending = nil
	for _, item := range slices.Backward(found) {
		s.async.add(item)
	}
	s.async.add(Item{Questions: newer})
	s.invalidate()
}

func (s *Session) answerAsync(ctx context.Context, a Action) error {
	view, err := s.Mobile(ctx)
	if err != nil {
		return err
	}
	if !view.Writable || len(view.Turns) == 0 || view.AsyncInput == nil || view.AsyncInput.Key != a.Key {
		return ErrStale
	}
	last := view.Turns[len(view.Turns)-1]
	if last.ID != a.Turn || (a.SteerOnly && last.Status != "inProgress") || (!a.SteerOnly && last.Status != "completed") {
		return ErrStale
	}
	// The client sends only the selected values. Rebuild all IDs and questions
	// from the current authorized thread, including for a multi-call response.
	questions := view.AsyncInput.Questions
	if _, err := answers(questions, a.Answers); err != nil {
		return err
	}
	replies := make([]QuestionReply, len(questions))
	for n, q := range questions {
		replies[n] = QuestionReply{ID: q.ID, Question: q.Question, Answer: a.Answers[n]}
	}
	raw, _ := json.Marshal(replies)
	text := replyOpen + "\n" + string(raw) + "\n" + replyClose
	if len(text) > 32000 {
		return ErrStale
	}
	method := "turn/start"
	args := M{"threadId": s.id, "input": Text(text)}
	if a.SteerOnly {
		method = "turn/steer"
		args["expectedTurnId"] = last.ID
	}
	s.mu.Lock()
	current := s.async.form()
	valid := s.writable && s.async.turn == a.Turn && current != nil && current.Key == a.Key && len(s.approvals)+len(s.desktop) == 0
	s.mu.Unlock()
	if !valid {
		return ErrStale
	}
	if _, err = s.client.Call(ctx, method, args); err != nil {
		return err
	}
	s.mu.Lock()
	if s.async.turn == a.Turn {
		s.async.add(Item{Replies: replies})
		s.invalidate()
	}
	s.mu.Unlock()
	return nil
}

const AttachmentMarker = "[ThreadKite 本机附件]"

// Keep paths hidden in transcripts and titles created before the rename.
func lastAttachmentMarker(s, suffix string) (int, int) {
	const legacy = "[Threadline 本机附件]"
	i := strings.LastIndex(s, AttachmentMarker+suffix)
	if j := strings.LastIndex(s, legacy+suffix); j > i {
		return j, j + len(legacy)
	}
	return i, i + len(AttachmentMarker)
}

// The model needs absolute paths. In the remote timeline show only names.
// This marker is presentational and never used for permission checks.
func attachmentNames(text string) (string, []string) {
	i, end := lastAttachmentMarker(text, "\n")
	if i < 0 || (i > 0 && !strings.HasSuffix(text[:i], "\n\n")) {
		return text, nil
	}
	var paths []string
	if json.Unmarshal([]byte(text[end:]), &paths) != nil || len(paths) == 0 || len(paths) > 8 {
		return text, nil
	}
	for i, p := range paths {
		dir := filepath.Dir(p)
		if !filepath.IsAbs(p) || !strings.HasPrefix(filepath.Base(dir), "file-") || filepath.Base(filepath.Dir(dir)) != "ThreadlineAttachments" {
			return text, nil
		}
		paths[i] = filepath.Base(p)
	}
	return strings.TrimSpace(text[:i]), paths
}
func attachmentTitle(title string) string {
	i, end := lastAttachmentMarker(title, "")
	if i < 0 {
		return title
	}
	// Codex can collapse whitespace and truncate the preview mid-path.
	rest := strings.TrimSpace(title[end:])
	const prefix = `["/`
	if !strings.HasPrefix(rest, prefix) && !strings.HasPrefix(prefix, rest) {
		return title
	}
	if t := strings.TrimSpace(title[:i]); t != "" {
		return t
	}
	return "文件附件"
}
