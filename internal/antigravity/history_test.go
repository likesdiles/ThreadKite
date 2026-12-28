//go:build !windows

package antigravity

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestAutomaticHistory(t *testing.T) {
	l, q, _ := fixture(t)
	db, err := sql.Open("sqlite", filepath.Join(l.Home, ".gemini/antigravity/conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE conversation_summaries(conversation_id, workspace_uris, title, last_modified_time,
  parent_conversation_id, nesting_depth, agent_name, app_data_dir, step_count);
 CREATE TABLE conversation_parents(conversation_id,parent_id);
 CREATE VIRTUAL TABLE conversations_fts USING fts5(conversation_id UNINDEXED, archived UNINDEXED,
  chunk_index UNINDEXED, title,user_body,agent_body,user_step_byte_offsets UNINDEXED,agent_step_byte_offsets UNINDEXED);`)
	uri := (&url.URL{Scheme: "file", Path: q.Root}).String()
	raw, _ := json.Marshal([]string{uri})
	exec(`INSERT INTO conversation_summaries VALUES(?,?,'recent',2,'',0,'','antigravity',2),(?,?,'',1,'',0,'','antigravity',4)`, q.Thread, string(raw), discoveredID, string(raw))
	exec(`INSERT INTO conversations_fts VALUES(?,0,-1,'older','','','',''),
 (?,0,0,'','最早','','[[0,0]]','[]'),
 (?,0,1,'','你好'||char(10)||'再见','回复','[[2,0],[4,7]]','[[3,0]]'),
 (?,0,2,'',' ',char(10),'[]','[]')`, discoveredID, discoveredID, discoveredID, discoveredID)
	configure := func(root, mode string) {
		t.Helper()
		if _, e := l.Configure(testExe, root, q.Device, mode); e != nil {
			t.Fatal(e)
		}
	}
	configure(AllProjects, "all")
	policy, _ := l.policy(q.Device, AllProjects)
	if e := l.SyncProjects(testExe, policy, []string{q.Root}); e != nil {
		t.Fatal(e)
	}
	roots := map[string]bool{q.Root: true}
	catalog := func() []Grant { return l.Catalog(q.Device, roots) }
	if gs := catalog(); len(gs) != 2 || gs[0].Name != "test" || gs[1].Name != "older" {
		t.Fatal(gs)
	}
	write(t, filepath.Join(l.dir(), "grants.json"), []byte("[]"))
	if gs := catalog(); len(gs) != 2 || gs[0].Name != "recent" || !gs[0].Send || gs[1].Send || !gs[1].indexed {
		t.Fatal(gs)
	}
	if len(l.Catalog(q.Device, nil)) != 0 || len(l.Catalog(strings.Repeat("a", 32), roots)) != 0 || len(l.Grants()) != 0 {
		t.Fatal("history escaped automatic scope")
	}
	s := server{local: l, writable: true, run: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] != "get-conversation-metadata" {
			t.Fatal("unexpected dispatch")
		}
		return metadata(q), nil
	}}
	if snap := s.handle(t.Context(), q).Snapshot; snap == nil || !snap.Writable || len(snap.Items) != 3 {
		t.Fatal(snap)
	}
	q.Thread = discoveredID
	snap := s.handle(t.Context(), q).Snapshot
	if snap == nil || snap.State != "indexed" || snap.Writable || snap.Before != "index:1" || len(snap.Items) != 3 || snap.Items[1].Role != "assistant" || snap.Items[2].Text != "再见" {
		t.Fatal(snap)
	}
	q.Cursor = snap.Before
	if prev := s.handle(t.Context(), q).Snapshot; prev == nil || prev.Before != "" || prev.Items[0].Text != "最早" {
		t.Fatal(prev)
	}
	q.Cursor = ""
	if l.CanAttach(q.Device, q.Root, q.Thread) {
		t.Fatal("index allowed a write")
	}
	reject := func() {
		t.Helper()
		if _, ok := l.grant(q); ok || len(catalog()) != 1 {
			t.Fatal("invalid history candidate")
		}
	}
	exec("INSERT INTO conversation_parents VALUES(?,?)", q.Thread, testThread)
	reject()
	exec("DELETE FROM conversation_parents")
	exec("UPDATE conversations_fts SET archived=1 WHERE chunk_index=-1")
	reject()
	exec("UPDATE conversations_fts SET archived=0")
	exec("UPDATE conversation_summaries SET agent_name='research' WHERE conversation_id=?", q.Thread)
	reject()
	exec("UPDATE conversation_summaries SET agent_name='',workspace_uris=? WHERE conversation_id=?", `["`+uri+`/private"]`, q.Thread)
	reject()
	exec("UPDATE conversation_summaries SET workspace_uris=? WHERE conversation_id=?", string(raw), q.Thread)
	if len(catalog()) != 2 {
		t.Fatal("did not resync")
	}
	configure(q.Root, "read")
	if len(catalog()) != 0 {
		t.Fatal("single-project override exposed history")
	}
	configure(q.Root, "off")
	if _, ok := l.grant(q); ok || len(catalog()) != 0 {
		t.Fatal("revoked history")
	}
}

func TestHistoryHookPromotion(t *testing.T) {
	g := Grant{Device: "owner", Root: "root", Thread: "thread", Send: true, historyKey: "generation"}
	next := Grant{Device: g.Device, Root: g.Root, Thread: g.Thread, Send: true, registered: true, turnKey: g.historyKey}
	if !g.stillValid(g) || !g.stillValid(next) {
		t.Fatal("lost valid receipt")
	}
	for _, change := range []func(*Grant){
		func(n *Grant) { n.Device = "other" }, func(n *Grant) { n.Thread = "other" }, func(n *Grant) { n.Root = "other" },
		func(n *Grant) { n.turnKey = "renewed" }, func(n *Grant) { n.Send = false }, func(n *Grant) { n.dedicated = true },
	} {
		n := next
		change(&n)
		if g.stillValid(n) {
			t.Fatal("accepted unrelated grant")
		}
	}
	g.indexed = true
	if g.stillValid(next) || next.stillValid(g) {
		t.Fatal("invalid transition")
	}
}
