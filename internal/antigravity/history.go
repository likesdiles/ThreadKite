package antigravity

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"threadline/internal/platform"

	_ "modernc.org/sqlite"
)

// The App's local summary index supplies candidates, never project permissions.
// Do not copy transcripts, run the model or manufacture SessionStart events.
func (l Local) historyDB() (*sql.DB, error) {
	path := filepath.Join(l.Home, ".gemini", "antigravity", "conversation_summaries.db")
	real, err := filepath.EvalSymlinks(path)
	if err != nil || real != path {
		return nil, unavailable
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		f := path + suffix
		st, err := os.Lstat(f)
		if suffix != "" && os.IsNotExist(err) {
			continue
		}
		if err != nil || !st.Mode().IsRegular() || !platform.Owned(f, st) || (runtime.GOOS != "windows" && st.Mode().Perm()&0022 != 0) {
			return nil, unavailable
		}
	}
	p := filepath.ToSlash(path)
	if runtime.GOOS == "windows" {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=trusted_schema(0)&_pragma=busy_timeout(200)"}
	return sql.Open("sqlite", u.String())
}

// Filter background agents and nested sessions even when an older App recorded
// no parent ID. Read only labels and scope here. Body columns are read on demand.
const historySQL = `
SELECT s.conversation_id, s.workspace_uris, substr(s.title,1,120), CAST(s.last_modified_time AS TEXT),
       f.old_title, coalesce(f.messages, 0)
FROM conversation_summaries s
LEFT JOIN (
  SELECT conversation_id, max(archived) AS archived, max(chunk_index>=0) AS messages,
         max(CASE WHEN chunk_index=-1 THEN substr(title,1,120) END) AS old_title
  FROM conversations_fts GROUP BY conversation_id
) f ON f.conversation_id=s.conversation_id
WHERE s.parent_conversation_id='' AND s.nesting_depth=0 AND s.agent_name=''
  AND s.app_data_dir='antigravity' AND s.step_count>0 AND length(s.workspace_uris) BETWEEN 3 AND 16384
  AND NOT EXISTS (SELECT 1 FROM conversation_parents p WHERE p.conversation_id=s.conversation_id AND p.parent_id!='')
  AND coalesce(f.archived, 0)=0
`

func (l Local) history(device string, roots map[string]Access, thread string) []Grant {
	if len(roots) == 0 {
		return nil
	}
	db, err := l.historyDB()
	if err != nil {
		return nil
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	query := historySQL
	var args []any
	if thread != "" {
		query = strings.Replace(query, "FROM conversations_fts GROUP", "FROM conversations_fts WHERE conversation_id=? GROUP", 1)
		query += " AND s.conversation_id=?"
		args = append(args, thread, thread)
	}
	rows, err := db.QueryContext(ctx, query+" ORDER BY s.last_modified_time DESC, s.conversation_id", args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Grant
	for rows.Next() {
		var id, raw, title, stamp string
		var oldTitle sql.NullString
		var messages bool
		if rows.Scan(&id, &raw, &title, &stamp, &oldTitle, &messages) != nil || !uuid.MatchString(id) {
			continue
		}
		var paths []string
		if json.Unmarshal([]byte(raw), &paths) != nil || len(paths) != 1 {
			continue
		}
		root := folderURI(paths[0])
		a, ok := roots[root]
		if !ok || !a.Discover() || a.Device != device {
			continue
		}
		name := strings.Join(strings.Fields(title), " ")
		if name == "" {
			name = strings.Join(strings.Fields(oldTitle.String), " ")
		}
		if name == "" {
			name = "桌面对话 · " + id[len(id)-6:]
		}
		var updated int64
		if t, e := time.Parse("2006-01-02 15:04:05Z07:00", stamp); e == nil {
			updated = t.Unix()
			name = t.Local().Format("01/02 15:04") + " · " + name
		}
		missing := false
		log := filepath.Join(l.Home, ".gemini/antigravity/brain", id, ".system_generated/logs/transcript.jsonl")
		if info, e := os.Lstat(log); os.IsNotExist(e) && messages {
			missing = true
		} else if e != nil || !info.Mode().IsRegular() {
			continue
		}
		// A title or timestamp can change while a send is in flight.
		if thread != "" {
			name = ""
			updated = 0
		}
		g := Grant{updated: updated, Device: device, Root: root, Thread: id, Name: name, Send: a.Mode != "read" && !missing, historyKey: a.Key, indexed: missing}
		out = append(out, g)
	}
	if rows.Err() != nil {
		return nil
	}
	return out
}

// Keep per-conversation grants authoritative. Only the automatic catalog
// includes past conversations. A single-folder opt-in stays prospective.
func (l Local) Catalog(device string, allowed map[string]bool) []Grant {
	grants := l.Grants()
	if grants == nil {
		return nil
	}
	grants = slices.DeleteFunc(grants, func(g Grant) bool { return g.Device != device || !allowed[g.Root] })
	roots := map[string]Access{}
	for _, a := range l.Accesses() {
		if a.Device == device && a.automatic && a.Discover() && allowed[a.Root] && l.ValidateProject(a.Root) {
			roots[a.Root] = a
		}
	}
	if len(roots) == 0 {
		return grants
	}
	known := map[string]Grant{}
	for _, g := range grants {
		known[g.Thread] = g
	}
	var out []Grant
	seen := map[string]bool{}
	for _, g := range l.history(device, roots, "") {
		if existing, ok := known[g.Thread]; ok {
			if existing.Root != g.Root || existing.dedicated {
				continue
			}
			if existing.registered {
				existing.Name = g.Name
				existing.updated = g.updated
			}
			g = existing
		}
		out = append(out, g)
		seen[g.Thread] = true
	}
	for _, g := range grants {
		if !seen[g.Thread] {
			out = append(out, g)
		}
	}
	return out
}

// Older versions retain only search chunks. Offsets refer to UTF-8 bytes,
// not characters. Never send the search index itself or allow writes from it.
func (l Local) indexedPage(ctx context.Context, g Grant, cursor string) (Snapshot, error) {
	var snap Snapshot
	db, err := l.historyDB()
	if err != nil {
		return snap, unavailable
	}
	defer db.Close()
	before := int64(1 << 31)
	if cursor != "" {
		n, ok := strings.CutPrefix(cursor, "index:")
		before, err = strconv.ParseInt(n, 10, 32)
		if !ok || err != nil || before < 1 {
			return snap, unavailable
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT chunk_index, user_step_byte_offsets,agent_step_byte_offsets,user_body,agent_body
		FROM conversations_fts WHERE conversation_id=? AND archived=0 AND chunk_index>=0 AND chunk_index<?
		AND length(CAST(user_body AS BLOB))+length(CAST(agent_body AS BLOB))<=163840
		AND (length(trim(user_body, char(10,13,9,32)))>0 OR length(trim(agent_body, char(10,13,9,32)))>0)
		ORDER BY chunk_index DESC LIMIT 2`, g.Thread, before)
	if err != nil {
		return snap, unavailable
	}
	defer rows.Close()
	var chunk int
	var offsets, body [2][]byte
	if !rows.Next() || rows.Scan(&chunk, &offsets[0], &offsets[1], &body[0], &body[1]) != nil {
		return snap, unavailable
	}
	if rows.Next() {
		snap.Before = "index:" + strconv.Itoa(chunk)
	}
	if rows.Err() != nil {
		return Snapshot{}, unavailable
	}
	for i, role := range []string{"user", "assistant"} {
		if len(body[i]) == 0 {
			continue
		}
		var positions [][]int
		if len(offsets[i]) > 256<<10 || json.Unmarshal(offsets[i], &positions) != nil || len(positions) == 0 {
			return Snapshot{}, unavailable
		}
		end := len(body[i])
		for _, p := range slices.Backward(positions) {
			if len(p) != 2 || p[0] < 0 || p[0] > 100000000 || p[1] < 0 || p[1] > end {
				return Snapshot{}, unavailable
			}
			text := body[i][p[1]:end]
			end = p[1]
			if !utf8.Valid(text) {
				return Snapshot{}, unavailable
			}
			if len(text) > 32<<10 {
				snap.Truncated = true
				text = []byte(strings.ToValidUTF8(string(text[:32<<10]), "") + "…")
			}
			if trimmed := strings.TrimSpace(string(text)); trimmed != "" {
				if len(snap.Items) >= 1024 {
					return Snapshot{}, unavailable
				}
				snap.Items = append(snap.Items, Item{Step: p[0], Role: role, Text: trimmed})
			}
		}
	}
	slices.SortFunc(snap.Items, func(a, b Item) int { return a.Step - b.Step })
	if len(snap.Items) == 0 {
		return Snapshot{}, unavailable
	}
	snap.State = "indexed"
	snap.Revision = uint64(snap.Items[len(snap.Items)-1].Step + 1)
	return snap, nil
}
