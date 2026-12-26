package codex

import (
	"context"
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
	hidden, err := parent.Overview(ctx, catalog, []string{lab.ID}, true, "")
	if err != nil || len(hidden["items"].([]Summary)) != 0 {
		t.Fatal("pin reached an unregistered child", err)
	}
	if _, err := parent.Overview(ctx, map[*Workspace]string{ignored: "other"}, nil, true, ""); err == nil {
		t.Fatal("unregistered workspace accepted")
	}
}
