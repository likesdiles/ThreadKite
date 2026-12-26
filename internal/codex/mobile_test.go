package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestMobileExcerptDoesNotChangePatch(t *testing.T) {
	source := Item{ID: "a", Type: "fileChange", Changes: []Change{{Path: "file", Diff: strings.Repeat("数据", 3000)}}}
	short := compactItem(source, "turn", "before")
	if short.Detail == nil || short.Changes[0].Diff != "" || source.Changes[0].Diff == "" {
		t.Fatal("display changed the approval source")
	}
	if !utf8.ValidString(excerpt("测试", 4)) {
		t.Fatal("truncated rune")
	}
}

func TestHistoryCollectsMessagesAcrossToolWindows(t *testing.T) {
	calls := 0
	read := func(ctx context.Context, cursor string, limit int) (page, error) {
		calls++
		if cursor != fmt.Sprint(calls) || limit != mobileItems {
			t.Fatalf("unexpected cursor %q or limit %d", cursor, limit)
		}
		p := page{NextCursor: fmt.Sprint(calls + 1)}
		if calls == 2 {
			return p, nil
		}
		p.Data = []row{
			{Item: Item{Type: "reasoning"}},
			{TurnID: cursor, Item: Item{Type: "commandExecution", ID: "tool-" + cursor}},
			{TurnID: cursor, Item: Item{Type: "agentMessage", ID: cursor, Text: strings.Repeat("长", 2000)}},
		}
		return p, nil
	}
	out, err := collectHistory(t.Context(), "1", historyWindows, read)
	if err != nil || calls != historyMessages+1 || out.Before != fmt.Sprint(calls+1) || len(out.Items) != 2*historyMessages {
		t.Fatalf("calls=%d, before=%q items=%d err=%v", calls, out.Before, len(out.Items), err)
	}
	for i := 0; i < historyMessages; i++ {
		want := calls - i
		if want == 2 {
			want = 1
		}
		m := out.Items[2*i+1]
		if m.ID != fmt.Sprint(want) || out.Items[2*i].ID != "tool-"+m.ID || m.Detail == nil || m.Detail.Cursor != m.ID || m.Detail.Turn != m.ID {
			t.Fatal("lost source cursor or order", i)
		}
	}
	calls = 0
	if _, err := collectHistory(t.Context(), "1", 1, read); err != nil || calls != 1 {
		t.Fatal("automatic context must stay small")
	}
}

func TestHistoryBoundsAndRetry(t *testing.T) {
	calls := 0
	out, err := collectHistory(t.Context(), "start", historyWindows, func(context.Context, string, int) (page, error) {
		calls++
		return page{NextCursor: fmt.Sprint(calls)}, nil
	})
	if err != nil || calls != historyWindows || out.Before != fmt.Sprint(calls) {
		t.Fatal("did not preserve cursor at safety limit")
	}
	for _, want := range []error{ErrStale, context.Canceled} {
		out, err = collectHistory(t.Context(), "start", historyWindows, func(_ context.Context, cursor string, _ int) (page, error) {
			if cursor == "start" {
				return page{Data: []row{{Item: Item{Type: "agentMessage", ID: "one"}}}, NextCursor: "next"}, nil
			}
			if want == ErrStale {
				return page{NextCursor: "start"}, nil
			}
			return page{}, want
		})
		if err != want || out.Before != "" || len(out.Items) != 0 {
			t.Fatal("partial page committed on failure or cursor loop")
		}
	}
}

func TestLiveMobileHistory(t *testing.T) {
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("requires codex CLI")
	}
	ctx, stop := context.WithTimeout(context.Background(), 40*time.Second)
	defer stop()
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
			case ev, ok := <-lab.Client.Events():
				if !ok {
					t.Fatal("server exited")
				}
				if ev.Method == "item/commandExecution/requestApproval" {
					if err := lab.Client.Decide(ev.ID, "decline"); err != nil {
						t.Fatal(err)
					}
				}
				if ev.Method == "turn/completed" {
					return
				}
			}
		}
	}
	wait()
	for i := 0; i < 15; i++ {
		prompt := fmt.Sprintf("%02d", i) + strings.Repeat("历史", 2400) + "END"
		_, err := lab.Client.Call(ctx, "turn/start", M{"threadId": lab.ID, "input": Text(prompt)})
		if err != nil {
			t.Fatal(err)
		}
		wait()
	}
	phone, err := Dial(ctx, lab.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	w := &Workspace{Client: phone, Root: Root(lab.Dir)}
	w.Start()
	got, err := w.Timeline(ctx, lab.ID, 0, "", QueueAccess{})
	if err != nil {
		t.Fatal(err)
	}
	st := got.(State)
	body, _ := json.Marshal(st)
	if st.Before == "" || st.Writable || st.Stamp == "" || len(body) > 60000 {
		t.Fatalf("bad summary, %d bytes", len(body))
	}
	same, err := w.Timeline(ctx, lab.ID, st.Revision+1, st.Stamp, QueueAccess{})
	if err != nil {
		t.Fatal(err)
	}
	if entry, ok := same.(M); !ok || entry["unchanged"] != true {
		t.Fatal("idle poll repeated content")
	}
	prev, err := w.History(ctx, lab.ID, st.Before, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	older := prev.(HistoryPage)
	if len(older.Items) == 0 {
		t.Fatal("previous page empty")
	}
	var found bool
	for _, it := range older.Items {
		if it.Type != "userMessage" || it.Detail == nil {
			continue
		}
		d := it.Detail
		if _, e := w.History(ctx, lab.ID, d.Cursor, it.ID, d.Turn, "invalid"); e == nil {
			t.Fatal("stale item tag accepted")
		}
		v, e := w.History(ctx, lab.ID, d.Cursor, it.ID, d.Turn, d.Tag)
		if e != nil || !strings.HasSuffix(v.(Item).Content[0].Text, "END") {
			t.Fatal("failed to expand original message", e)
		}
		found = true
		break
	}
	if !found {
		t.Fatal("missing older long prompt")
	}
	other := &Workspace{Client: phone, Root: Root(t.TempDir())}
	if _, e := other.PreviousPage(ctx, lab.ID, st.Before); e == nil {
		t.Fatal("cross-project page accepted")
	}
	full, err := w.PreviousPage(ctx, lab.ID, st.Before)
	if err != nil || full.(HistoryPage).Before != "" || len(full.(HistoryPage).Items) != len(older.Items) {
		t.Fatal("short last page was lost", err)
	}
	if _, e := other.History(ctx, lab.ID, st.Before, "", "", ""); e == nil {
		t.Fatal("cross-project cursor returned history")
	}
}
