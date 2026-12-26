package codex

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAttachmentPresentation(t *testing.T) {
	text := "分析表格\n\n" + AttachmentMarker + "\n" + `["/tmp/ThreadlineAttachments/file-123/示例.xlsx"]`
	body, names := attachmentNames(text)
	if body != "分析表格" || len(names) != 1 || names[0] != "示例.xlsx" || attachmentTitle(text) != body {
		t.Fatal("unexpected attachment display")
	}
	legacy := strings.Replace(text, AttachmentMarker, "[Threadline 本机附件]", 1)
	if got, files := attachmentNames(legacy); got != body || len(files) != 1 || files[0] != names[0] || attachmentTitle(legacy) != body {
		t.Fatal("legacy attachment display")
	}
	if attachmentTitle(AttachmentMarker+` ["/tmp/Thread`) != "文件附件" {
		t.Fatal("truncated preview")
	}
	for _, msg := range []string{"解释 " + AttachmentMarker + " 的作用", AttachmentMarker + "\n[示例]", "普通正文"} {
		if body, names := attachmentNames(msg); body != msg || names != nil || attachmentTitle(msg) != msg {
			t.Fatal("ordinary text changed")
		}
	}
}

func TestAsyncQuestionProtocol(t *testing.T) {
	var form asyncQuestions
	form.reset("turn")
	decode := func(value M) Item {
		t.Helper()
		b, _ := json.Marshal(value)
		var item Item
		if err := json.Unmarshal(b, &item); err != nil {
			t.Fatal(err)
		}
		return item
	}
	ask := M{"type": "agentMessage", "delivery": "async", "id": "call_a", "text": "Which?\n- A\n- B", "questions": []M{{"title": "Which?", "options": []string{"A", "B"}}, {"title": "Why?"}}}
	first := decode(ask)
	form.add(first)
	form.add(first)
	if len(form.pending) != 2 || form.pending[0].ID != `["request_user_input_async","call_a",0]` || form.pending[0].Options[1].Label != "B" {
		t.Fatal("questions not normalized")
	}
	old := form.form()
	ask["id"] = "call_b"
	form.add(decode(ask))
	if len(form.pending) != 4 || form.form().Key == old.Key {
		t.Fatal("independent call IDs lost")
	}
	// Desktop clients can submit one batch spanning multiple calls.
	replies := []QuestionReply{{questionID("call_a", 1), "Why?", "literal " + replyClose + " & <tag>"}, {questionID("call_b", 0), "Which?", "B"}}
	data, _ := json.Marshal(replies)
	text := replyOpen + "\n" + string(data) + "\n" + replyClose + ". 还有这段正文"
	answer := decode(M{"type": "userMessage", "content": Text(text)})
	if len(answer.Replies) != 2 || answer.Replies[0] != replies[0] || answer.Content[0].Text != ". 还有这段正文" {
		t.Fatal("message boundary or answer lost")
	}
	form.add(answer)
	form.add(first)
	if len(form.pending) != 2 || form.pending[0].ID != questionID("call_a", 0) || form.pending[1].ID != questionID("call_b", 1) {
		t.Fatal("answered questions resurrected or mixed")
	}
	// Advancing the turn cannot mutate an already returned view.
	form.reset("next")
	if form.form() != nil || old.Questions[1].Question != "Why?" {
		t.Fatal("view not isolated")
	}
	for _, s := range []string{"Here is a sample: " + text, replyOpen + "[]" + replyClose, replyOpen + string(data), replyOpen + "oops" + replyClose, strings.Replace(text, asyncTool, "not_the_tool", 1)} {
		if rs, rest := parseReplies(s); len(rs) != 0 || rest != s {
			t.Fatal("ordinary text damaged")
		}
	}
	delete(ask, "delivery")
	if len(decode(ask).Questions) > 0 {
		t.Fatal("prose treated as form")
	}
	ask["delivery"] = "async"
	ask["questions"] = []M{{"title": "private", "isSecret": true}}
	ask["text"] = "private"
	secret := decode(ask)
	if len(secret.Questions) > 0 || strings.Contains(secret.Text, "private") {
		t.Fatal("secret question exposed")
	}
}

func TestAsyncQuestionObservation(t *testing.T) {
	s := &Session{id: "t", writable: true}
	ask := M{"type": "agentMessage", "delivery": "async", "id": "call_xyz", "questions": []M{{"title": "Input?"}}}
	event := func(method, thread string, item M) string {
		raw, _ := json.Marshal(M{"threadId": thread, "turnId": "turn", "item": item})
		return s.observe(Message{Method: method, Params: raw})
	}
	if event("item/started", "other", ask) != "" || event("item/started", "t", ask) != "question" || event("item/completed", "t", ask) != "" {
		t.Fatal("cross thread or duplicate notification")
	}
	view, _ := s.decorate(State{Turns: []Turn{{ID: "turn", Status: "inProgress"}}})
	if view.AsyncInput == nil || len(view.Approvals) > 0 || view.Desktop != 0 {
		t.Fatal("nonblocking question lost or blocked input")
	}
	r, _ := json.Marshal([]QuestionReply{{questionID("call_xyz", 0), "Input?", "A"}})
	if event("item/completed", "t", M{"type": "userMessage", "content": Text(replyOpen + string(r) + replyClose)}) != "clear" {
		t.Fatal("desktop answer not reflected")
	}
	if s.async.form() != nil {
		t.Fatal("stale form")
	}
	s.writable = false
	if err := s.Act(context.Background(), Action{Kind: "asyncAnswer", Answers: []string{"A"}, Nonce: RandomKey()}); err != ErrStale {
		t.Fatal("readonly reply")
	}
}

func TestLiveAsyncReplyOnOriginalClient(t *testing.T) {
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("requires codex CLI")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	lab, err := StartLab(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lab.Close()
	wait := func() {
		t.Helper()
		for {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case msg, ok := <-lab.Client.Events():
				if !ok {
					t.Fatal("closed")
				}
				if msg.Method == "item/commandExecution/requestApproval" {
					if err := lab.Client.Decide(msg.ID, "accept"); err != nil {
						t.Fatal(err)
					}
				}
				if msg.Method == "turn/completed" {
					return
				}
			}
		}
	}
	wait()
	phone, err := Dial(ctx, lab.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	events := make(chan string, 16)
	w := Workspace{Client: phone, Root: Root(lab.Dir), Control: true, Native: func(kind, id string) {
		if id == lab.ID {
			events <- kind
		}
	}}
	w.Start()
	s, err := w.Open(ctx, lab.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lab.Client.Call(ctx, "turn/start", M{"threadId": lab.ID, "input": Text("测试异步选项，先完成")}); err != nil {
		t.Fatal(err)
	}
	wait()
	select {
	case e := <-events:
		if e != "question" {
			t.Fatalf("first event %s", e)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	st, err := s.Mobile(ctx)
	if err != nil || st.AsyncInput == nil || len(st.AsyncInput.Questions) != 2 {
		t.Fatal("missing questions", err)
	}
	reader, err := w.Timeline(ctx, lab.ID, 0, "", QueueAccess{})
	if err != nil || reader.(State).AsyncInput != nil {
		t.Fatal("reader received actionable form", err)
	}
	a := Action{Turn: st.Turns[len(st.Turns)-1].ID, Kind: "asyncAnswer", Key: st.AsyncInput.Key, Answers: []string{"没有任何提示", "自定义网络"}}
	attempt := func(a Action) error { a.Nonce = RandomKey(); return s.Act(ctx, a) }
	late := a
	late.SteerOnly = true
	if attempt(late) != ErrStale {
		t.Fatal("late steer started a new turn")
	}
	invalid := a
	invalid.Key = "forged"
	if attempt(invalid) != ErrStale {
		t.Fatal("forged key accepted")
	}
	if err := attempt(a); err != nil {
		t.Fatal(err)
	}
	wait()
	if attempt(a) != ErrStale {
		t.Fatal("second submit accepted")
	}
	raw, err := lab.Client.Call(ctx, "thread/read", M{"threadId": lab.ID, "includeTurns": true})
	if err != nil {
		t.Fatal(err)
	}
	var response struct{ Thread struct{ Turns []Turn } }
	if json.Unmarshal(raw, &response) != nil {
		t.Fatal("thread")
	}
	var rs []QuestionReply
	for _, turn := range response.Thread.Turns {
		for _, it := range turn.Items {
			rs = append(rs, it.Replies...)
		}
	}
	if len(rs) != 2 || rs[0].ID != questionID("call_async_fixture", 0) || rs[1].ID != questionID("call_async_fixture", 1) || rs[0].Answer != a.Answers[0] || rs[1].Answer != a.Answers[1] {
		t.Fatal("incorrect answers in original thread")
	}
}
