//go:build !windows

package antigravity

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBoundedTranscript(t *testing.T) {
	l, q, path := fixture(t)
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	step := func(i int, text string) {
		t.Helper()
		if err := enc.Encode(map[string]any{"step_index": i, "type": "PLANNER_RESPONSE", "source": "MODEL", "status": "DONE", "content": text}); err != nil {
			t.Fatal(err)
		}
	}
	step(0, strings.Repeat("x", 2<<20))
	for i := 1; i <= 105; i++ {
		step(i, "short")
	}
	write(t, path, data.Bytes())
	snap, err := l.snapshot(q.Thread)
	if err != nil || !snap.Truncated || len(snap.Items) != 100 || snap.Items[0].Step != 6 || snap.Revision != 106 {
		t.Fatalf("unexpected history window: %v, %d items, revision %d", err, len(snap.Items), snap.Revision)
	}
	data.Reset()
	for i := 0; i < 8; i++ {
		step(i, strings.Repeat("🙂", 9000))
	}
	write(t, path, data.Bytes())
	snap, err = l.snapshot(q.Thread)
	if err != nil || !snap.Truncated || len(snap.Items) == 0 || snap.Revision != 8 || snap.Items[len(snap.Items)-1].Step != 7 {
		t.Fatalf("lost latest item: %v", err)
	}
	size := 0
	for _, item := range snap.Items {
		if !utf8.ValidString(item.Text) || !strings.HasSuffix(item.Text, "…") || len(item.Text) > 32<<10 {
			t.Fatalf("invalid clipped message: %d bytes", len(item.Text))
		}
		size += len(item.Text)
	}
	if size > 160<<10 {
		t.Fatalf("messages too large: %d", size)
	}
}

func TestPrivateFieldsDoNotChangePhoneStamp(t *testing.T) {
	l, q, path := fixture(t)
	initial := currentStamp(t, l, q)
	write(t, path, []byte(strings.ReplaceAll(transcript, "private", "internal annotation")))
	if currentStamp(t, l, q) != initial {
		t.Fatal("hidden fields changed visible conversation stamp")
	}
}

func TestHistoryPages(t *testing.T) {
	l, q, path := fixture(t)
	for _, wide := range []bool{false, true} {
		var data bytes.Buffer
		for i := 0; i < 215; i++ {
			body := "text"
			if wide && i%3 == 1 {
				body = strings.Repeat("字", 9500)
			}
			line, _ := json.Marshal(map[string]any{"step_index": i, "type": "PLANNER_RESPONSE", "source": "MODEL", "status": "DONE", "content": body})
			data.Write(line)
			data.WriteString("\r\n")
		}
		write(t, path, data.Bytes())
		cursor := ""
		next := 214
		for range 216 {
			page, err := l.page(q.Thread, cursor)
			if err != nil || len(page.Items) == 0 || len(page.Items) > 100 {
				t.Fatal("page", cursor, err)
			}
			for i := len(page.Items) - 1; i >= 0; i-- {
				if page.Items[i].Step != next {
					t.Fatalf("lost or duplicated step %d", next)
				}
				next--
			}
			if page.Before == "" {
				break
			}
			cursor = page.Before
		}
		if next != -1 {
			t.Fatalf("incomplete history, %d missing", next+1)
		}
		for _, v := range []string{"1:0", "../../file", "-1:1", "9999999999999:5", "1:2:3"} {
			if _, err := l.page(q.Thread, v); err == nil {
				t.Fatal("accepted invalid cursor", v)
			}
		}
		write(t, path, []byte(transcript))
		if _, err := l.page(q.Thread, cursor); err == nil {
			t.Fatal("accepted stale cursor")
		}
	}
}
