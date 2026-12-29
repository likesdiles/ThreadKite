package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOverviewVisibility(t *testing.T) {
	list := []Summary{{ID: "pin", Joined: true, Questions: 2}}
	for i := 0; i < 14; i++ {
		list = append(list, Summary{ID: fmt.Sprint(i)})
	}
	list = append(list, Summary{ID: "waiting", Pending: 2, Joined: true}, Summary{ID: "old"})
	for i := 0; i < 12; i++ {
		item := Summary{ID: fmt.Sprintf("run-%d", i)}
		item.Status.Type = "active"
		list = append(list, item)
	}
	pins := []string{"pin", "run-3", "old", "old", "outside"}
	for _, operator := range []bool{true, false} {
		items := overviewItems(list, pins, operator)
		got := map[string]bool{}
		for _, v := range items {
			if got[v.ID] || (!operator && (v.Pending != 0 || v.Questions != 0 || v.Joined)) {
				t.Fatal("duplicate or unredacted", v.ID)
			}
			got[v.ID] = true
		}
		if !got["pin"] || !got["old"] || !got["7"] || got["8"] || got["outside"] || got["waiting"] != operator {
			t.Fatal(got)
		}
		for i := 0; i < 12; i++ {
			if !got[fmt.Sprintf("run-%d", i)] {
				t.Fatal("running task clipped")
			}
		}
	}
}

func TestLiveOverviewScope(t *testing.T) {
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("requires codex CLI")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	lab, err := StartLab(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lab.Close()
	client, err := Dial(ctx, lab.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	parent := &Workspace{Client: client, Root: Root(filepath.Dir(lab.Dir)), Control: true}
	inner := &Workspace{Client: client, Root: Root(lab.Dir), Control: true}
	ignored := &Workspace{Client: client, Root: Root(t.TempDir())}
	parent.StartGroup([]*Workspace{inner})
	catalog := map[*Workspace]string{parent: "parent", inner: "inner", ignored: "other"}
	var first M
	for {
		first, err = parent.Overview(ctx, catalog, []string{lab.ID}, true, "")
		if err != nil {
			t.Fatal(err)
		}
		items := first["items"].([]Summary)
		if len(items) > 0 {
			if len(items) != 1 || items[0].ID != lab.ID || items[0].ProjectID != "inner" || items[0].Joined || items[0].Status.Type != "active" {
				t.Fatal("bad overview")
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(parent.sessions) != 0 || len(inner.sessions) != 0 {
		t.Fatal("overview attached to the session")
	}
	next, err := parent.Overview(ctx, catalog, nil, true, first["stamp"].(string))
	if err != nil || next["unchanged"] != true || next["items"] != nil {
		t.Fatal("unchanged overview retransmitted", err)
	}
	delete(catalog, inner)
	ids := []string{lab.ID}
	loose := &Workspace{Client: client, Control: true, Projectless: func() []string { return ids }}
	parent.SetGroup([]*Workspace{inner, loose})
	catalog[loose] = "projectless"
	result, e := parent.Overview(ctx, catalog, nil, true, "")
	if e != nil {
		t.Fatal(e)
	}
	if items := result["items"].([]Summary); len(items) != 1 || items[0].ProjectID != "projectless" || items[0].ID != lab.ID {
		t.Fatal("projectless mapping", len(items))
	}
	if _, e := loose.Open(ctx, lab.ID); e != nil {
		t.Fatal(e)
	}
	ids = nil
	if _, e := loose.Open(ctx, lab.ID); e == nil {
		t.Fatal("cached session retained access")
	}
	if items, e := loose.List(ctx); e != nil || len(items) != 0 {
		t.Fatal("empty scope listed threads")
	}
	delete(catalog, loose)
	hidden, err := parent.Overview(ctx, catalog, []string{lab.ID}, true, "")
	if err != nil || len(hidden["items"].([]Summary)) != 0 {
		t.Fatal("pin reached an unregistered child", err)
	}
	if _, err := parent.Overview(ctx, map[*Workspace]string{ignored: "other"}, nil, true, ""); err == nil {
		t.Fatal("unregistered workspace accepted")
	}
}

func TestThreadRowsPreferCurrentProject(t *testing.T) {
	projects := map[string]*Workspace{"old": {Root: "old"}, "new": {Root: "new"}}
	resolve := func(t threadRow) *Workspace { return projects[t.Cwd] }
	for _, owner := range []bool{true, false} {
		if !owner {
			delete(projects, "new")
		}
		reads := map[string]int{}
		call := func(_ context.Context, method string, args M) (json.RawMessage, error) {
			switch method {
			case "thread/list":
				if args["useStateDbOnly"] == true {
					if args["cursor"] == nil {
						return json.Marshal(M{"nextCursor": "page2"})
					}
					return json.Marshal(M{"data": []M{{"id": "moved", "cwd": "new"}}})
				}
				if args["cursor"] != nil {
					t.Fatal("cursor from another index")
				}
				return json.Marshal(M{"data": []M{{"id": "moved", "cwd": "old"}, {"id": "moved", "cwd": "old"}, {"id": "legacy", "cwd": "old"}, {"id": "hidden", "cwd": "old"}, {"id": "other", "cwd": "elsewhere"}}})
			case "thread/read":
				id := args["threadId"].(string)
				reads[id]++
				if args["includeTurns"] != false {
					t.Fatal("read history during overview")
				}
				cwd := "new"
				if id == "legacy" {
					cwd = "old"
				} else if id == "hidden" {
					cwd = "elsewhere"
				}
				return json.Marshal(M{"thread": M{"id": id, "cwd": cwd}})
			}
			t.Fatal(method)
			return nil, nil
		}
		rows, err := threadRows(context.Background(), call, M{}, resolve)
		if err != nil || len(rows) != len(projects) || rows[len(rows)-1].ID != "legacy" || reads["other"] != 0 || reads["legacy"] != 1 || reads["hidden"] != 1 {
			t.Fatal(rows, reads, err)
		}
		if owner && (rows[0].ID != "moved" || rows[0].Cwd != "new" || reads["moved"] != 0) || !owner && reads["moved"] != 1 {
			t.Fatal(rows, reads)
		}
	}
}
