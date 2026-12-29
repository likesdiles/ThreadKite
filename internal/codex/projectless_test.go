package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func historyIDs(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("01234567-89ab-cdef-0123-%012x", i)
	}
	return ids
}

// Run on Windows (TestDesktop suite) as well as the Mac and Linux jobs.
func TestDesktopProjectlessHistory(t *testing.T) {
	ids := historyIDs(57)
	w := &Workspace{Client: &Client{}, Projectless: func() []string { return append(slices.Clone(ids[:56]), ids[0]) }}
	var reads atomic.Int32
	call := func(_ context.Context, method string, args M) (json.RawMessage, error) {
		switch method {
		case "thread/list":
			if !slices.Equal(args["includedThreadIds"].([]string), ids[:56]) || args["cwd"] != nil {
				t.Error("list escaped its ID filter")
			}
			rows := []M{{"id": ids[56]}, {"id": ids[0]}}
			start, end := 0, 20
			response := M{"nextCursor": "second"}
			if args["cursor"] != nil {
				start, end = 20, 35
				response = M{}
			}
			for _, id := range ids[start:end] {
				rows = append(rows, M{"id": id})
			}
			response["data"] = rows
			return json.Marshal(response)
		case "thread/read":
			id := args["threadId"].(string)
			if !slices.Contains(ids[35:56], id) || len(args) != 2 || args["includeTurns"] != false {
				t.Error("read outside missing metadata")
			}
			reads.Add(1)
			return json.Marshal(M{"thread": M{"id": id, "preview": "older", "cwd": "private", "updatedAt": 12, "joined": true, "projectId": "wrong", "turns": []string{"private"}}})
		default:
			t.Errorf("unexpected RPC %s", method)
			return nil, ErrStale
		}
	}
	refresh := func() {
		rows, err := w.projectlessRows(t.Context(), call, M{})
		if err != nil || len(rows) != 56 {
			t.Errorf("got %d rows, %v", len(rows), err)
			return
		}
		seen := map[string]bool{}
		for _, r := range rows {
			if seen[r.ID] || !slices.Contains(ids[:56], r.ID) {
				t.Error("unexpected row")
			}
			seen[r.ID] = true
			if slices.Contains(ids[35:56], r.ID) && (r.Name != "older" || r.Updated != 12 || r.Joined || r.ProjectID != "" || r.Cwd != "" || r.Preview != "") {
				t.Error("invalid fallback metadata")
			}
		}
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(refresh)
	}
	wg.Wait()
	if reads.Load() != 21 {
		t.Fatal("repeated lookups across concurrent refreshes", reads.Load())
	}
	w.Client.accountVersion.Add(1)
	refresh()
	if reads.Load() != 42 {
		t.Fatal("old account cache reused")
	}
}

func TestDesktopProjectlessHistoryBoundaries(t *testing.T) {
	ids := historyIDs(5)
	index := slices.Clone(ids[:4])
	w := &Workspace{Client: &Client{}, Projectless: func() []string { return index }}
	var reads atomic.Int32
	call := func(_ context.Context, method string, args M) (json.RawMessage, error) {
		if method == "thread/list" {
			return json.Marshal(M{"data": []M{{"id": ids[0]}}})
		}
		reads.Add(1)
		switch args["threadId"] {
		case ids[1]:
			return json.Marshal(M{"thread": M{"id": ids[4]}})
		case ids[2]:
			return nil, errors.New("removed")
		case ids[3]:
			return json.Marshal(M{"thread": M{"id": ids[3], "name": "old"}})
		}
		t.Error("unexpected read")
		return nil, ErrStale
	}
	check := func(count int) {
		t.Helper()
		rows, err := w.projectlessRows(t.Context(), call, M{})
		if err != nil || len(rows) != count || (count == 2 && rows[1].ID != ids[3]) {
			t.Fatal(count, len(rows), err)
		}
	}
	check(2)
	check(2)
	if reads.Load() != 3 {
		t.Fatal("did not back off failed reads")
	}
	for id, entry := range w.unfiledHistory.rows {
		entry.retry = time.Time{}
		w.unfiledHistory.rows[id] = entry
	}
	check(2)
	if reads.Load() != 6 {
		t.Fatal("did not refresh expired entries")
	}
	index = nil
	check(0)
	index = ids[:4]
	check(2)
	if reads.Load() != 9 {
		t.Fatal("cache outlived removal")
	}
	index = []string{"invalid"}
	if _, e := w.projectlessRows(t.Context(), call, M{}); e != ErrStale {
		t.Fatal("invalid index")
	}
	index = ids[:2]
	if _, e := w.projectlessRows(t.Context(), func(context.Context, string, M) (json.RawMessage, error) { return nil, ErrStale }, M{}); e != ErrStale {
		t.Fatal("list failure reused cached metadata")
	}
}

func TestDesktopProjectlessRevocationDuringRead(t *testing.T) {
	id := historyIDs(1)[0]
	for _, mode := range []string{"withdraw", "account", "cancel"} {
		index := []string{id}
		w := &Workspace{Client: &Client{}, Projectless: func() []string { return index }}
		ctx, cancel := context.WithCancel(t.Context())
		rows, err := w.projectlessRows(ctx, func(_ context.Context, method string, args M) (json.RawMessage, error) {
			if method == "thread/list" {
				return json.RawMessage(`{}`), nil
			}
			switch mode {
			case "withdraw":
				index = nil
			case "account":
				w.Client.accountVersion.Add(1)
			case "cancel":
				cancel()
			}
			return json.Marshal(M{"thread": M{"id": id}})
		}, M{})
		cancel()
		if len(rows) > 0 || mode == "account" && err != ErrStale || mode == "cancel" && !errors.Is(err, context.Canceled) {
			t.Fatal(mode, err)
		}
	}
}

func TestDesktopProjectlessLargeIndex(t *testing.T) {
	ids := historyIDs(130)
	w := &Workspace{Client: &Client{}, Projectless: func() []string { return ids }}
	var reads, active atomic.Int32
	call := func(ctx context.Context, method string, args M) (json.RawMessage, error) {
		if method == "thread/list" {
			if n := len(args["includedThreadIds"].([]string)); n == 0 || n > 100 {
				t.Error("unbounded list")
			}
			return json.RawMessage(`{}`), nil
		}
		if active.Add(1) > 4 {
			t.Error("unbounded reads")
		}
		defer active.Add(-1)
		if _, ok := ctx.Deadline(); !ok {
			t.Error("missing deadline")
		}
		reads.Add(1)
		time.Sleep(time.Millisecond)
		return json.Marshal(M{"thread": M{"id": args["threadId"]}})
	}
	for _, want := range []int{64, 128, 130, 130} {
		got, err := w.projectlessRows(t.Context(), call, M{})
		if err != nil || len(got) != want || int(reads.Load()) != want {
			t.Fatal(want, len(got), reads.Load(), err)
		}
	}
}
