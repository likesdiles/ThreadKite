package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"threadline/internal/codex"
	"threadline/internal/link"
	"threadline/internal/preview"
	"threadline/internal/workspace"
)

func TestOnlyRegisteredProjects(t *testing.T) {
	a := App{Preview: &preview.Hub{}, Push: &link.Notifier{}}
	for _, id := range []string{"project-a", "project-b"} {
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "info.txt"), []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
		a.Projects = append(a.Projects, Project{ID: id, Name: id, Space: &codex.Workspace{Root: root, Control: true}, Tools: &workspace.Tools{Root: root, Terminal: true}})
	}
	owner := link.Device{Role: "owner"}
	ctx := context.Background()
	home, err := a.Process(ctx, owner, "home", json.RawMessage("{}"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(home)
	if strings.Contains(string(b), a.Projects[0].Space.Root) || !strings.Contains(string(b), "project-b") {
		t.Fatal("incorrect catalog")
	}
	for _, id := range []string{"project-a", "project-b", "", "../outside", "unknown"} {
		body, _ := json.Marshal(map[string]string{"projectId": id, "path": "info.txt"})
		v, err := a.Process(ctx, owner, "files", body)
		if id == "project-a" || id == "project-b" {
			if err != nil || v != id {
				t.Fatal("wrong project")
			}
		} else if err == nil {
			t.Fatal("invalid project accepted")
		}
		if _, err := a.Process(ctx, link.Device{Role: "operator"}, "files", body); err == nil {
			t.Fatal("operator gained tools")
		}
	}
}

func TestOnlyScopedPost(t *testing.T) {
	s, e := link.Open(":memory:", "fixture")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	h := s.Handler("https://phone.example", http.NotFoundHandler(), nil)
	for _, tt := range []struct{ host, origin, path string }{
		{"phone.example", "https://phone.example", "/api/link/fake"},
		{"phone.example", "https://other.example", "/api/link/fake"},
		{"other.example", "https://phone.example", "/api/link/fake"},
		{"phone.example", "https://phone.example", "/api/action"},
	} {
		r := httptest.NewRequest(http.MethodPost, "https://"+tt.host+tt.path, strings.NewReader("{}"))
		r.Header.Set("Origin", tt.origin)
		r.Header.Set("Content-Type", "application/octet-stream")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(tt)
		}
	}
}
func TestReaderCannotWrite(t *testing.T) {
	for _, op := range []string{"peer.offer", "preview.asset", "codex.compatibility", "upload.status", "connection.health", "operation.receipt", "codex.usage", "codex.usage.alerts", "thread.restore"} {
		for _, role := range []string{"operator", "reader"} {
			if _, err := (&App{}).Process(context.Background(), link.Device{Role: role}, op, json.RawMessage(`{"enabled":true}`)); !errors.Is(err, link.Denied) {
				t.Fatal("usage exposed", role, op)
			}
		}
	}
	for _, role := range []string{"operator", "reader"} {
		if _, e := (&App{}).Process(context.Background(), link.Device{Role: role}, "codex.account", json.RawMessage("{}")); !errors.Is(e, link.Denied) {
			t.Fatal("account exposed to", role)
		}
	}
	for _, op := range []string{"machines", "audit", "reopen", "close", "open", "action", "start", "revoke", "devices", "invite", "shell", "git", "git.summary", "git.file", "files", "files.search", "subscribe", "push.test", "push.active", "push.status", "models"} {
		if _, e := (&App{}).Process(context.Background(), link.Device{Role: "reader"}, op, json.RawMessage("{}")); !errors.Is(e, link.Denied) {
			t.Fatal(op)
		}
	}
}

func TestProjectImageRequiresOwner(t *testing.T) {
	root := t.TempDir()
	app := App{Tools: &workspace.Tools{Root: root}, Space: &codex.Workspace{Root: root}}
	ctx := context.Background()
	for _, role := range []string{"reader", "operator"} {
		for _, body := range []string{`{"path":"image.png"}`, `{"toolIndex":0}`, `{"inputIndex":0,"thumbnail":true}`, `{"path":"example.png","thumbnail":true}`, `{"path":"/.local/screen.png","thread":"t","turn":"u","id":"v"}`} {
			if _, err := app.Process(ctx, link.Device{Role: role}, "image", json.RawMessage(body)); !errors.Is(err, link.Denied) {
				t.Fatal("exposed file or tool", role)
			}
		}
	}
}

func TestOperatorBoundaries(t *testing.T) {
	for _, op := range []string{"peer.offer", "preview.asset", "codex.compatibility", "upload.status", "connection.health", "shell", "git", "git.summary", "git.file", "files", "files.search", "member.add", "member.revoke", "machines", "devices", "invite", "revoke", "audit", "open", "ports"} {
		if _, err := (&App{}).Process(context.Background(), link.Device{Role: "operator"}, op, json.RawMessage("{}")); !errors.Is(err, link.Denied) {
			t.Fatal(op)
		}
	}
	for _, op := range []string{"git.summary", "git.file"} {
		a := &App{Tools: &workspace.Tools{}}
		if _, err := a.Process(context.Background(), link.Device{Role: "owner"}, op, json.RawMessage(`{"path":"a.txt"}`)); !errors.Is(err, link.Denied) {
			t.Fatalf("empty root allowed %s: %v", op, err)
		}
	}
}

func TestFilesSearchPermissions(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "App.vue"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	app := App{Tools: &workspace.Tools{Root: root}, Space: &codex.Workspace{Root: root}}
	ctx := context.Background()
	for _, role := range []string{"reader", "operator"} {
		if _, err := app.Process(ctx, link.Device{Role: role}, "files.search", json.RawMessage(`{"input":"app"}`)); !errors.Is(err, link.Denied) {
			t.Fatalf("expected denied for %s, got %v", role, err)
		}
	}
	res, err := app.Process(ctx, link.Device{Role: "owner"}, "files.search", json.RawMessage(`{"input":"app"}`))
	if err != nil {
		t.Fatal(err)
	}
	paths, ok := res.([]string)
	if !ok || len(paths) != 1 || paths[0] != "App.vue" {
		t.Fatalf("unexpected search result: %#v", res)
	}
	emptyApp := App{Tools: &workspace.Tools{}, Space: &codex.Workspace{}}
	if _, err := emptyApp.Process(ctx, link.Device{Role: "owner"}, "files.search", json.RawMessage(`{"input":"app"}`)); !errors.Is(err, link.Denied) {
		t.Fatalf("expected denied when tools.Root is empty, got %v", err)
	}
}

func TestOperatorDeniedSessionBatchAndPolicy(t *testing.T) {
	root := t.TempDir()
	app := App{Space: &codex.Workspace{Root: root, Control: true}}
	op := link.Device{ID: "op-1", Role: "operator"}
	ctx := context.Background()
	cases := []struct {
		op   string
		body string
	}{
		{"start", `{"action":{"kind":"send","text":"hi","approvalPolicy":"on-request"}}`},
		{"action", `{"thread":"t1","action":{"kind":"acceptForSession","key":"k1"}}`},
		{"action", `{"thread":"t1","action":{"kind":"acceptAll","batch":[{"key":"k1"}]}}`},
		{"action", `{"thread":"t1","action":{"kind":"declineAll","batch":[{"key":"k1"}]}}`},
		{"action", `{"thread":"t1","action":{"kind":"send","text":"hi","approvalPolicy":"never"}}`},
	}
	for _, tc := range cases {
		if _, err := app.Process(ctx, op, tc.op, json.RawMessage(tc.body)); !errors.Is(err, link.Denied) {
			t.Fatalf("%s %s: got %v, want link.Denied", tc.op, tc.body, err)
		}
	}
}

// The owner-only manifest is a local grant, independent of paired collaborator capabilities.
func TestOwnerProjectCatalog(t *testing.T) {
	base, _ := filepath.EvalSymlinks(t.TempDir())
	extra, _ := filepath.EvalSymlinks(t.TempDir())
	if err := os.WriteFile(filepath.Join(extra, "note.txt"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	w := &codex.Workspace{Root: base, Control: true, Shared: true}
	a := App{Space: w, Tools: &workspace.Tools{Root: base}, Push: &link.Notifier{}, Preview: &preview.Hub{}, SyncProjects: true}
	a.Projects = []Project{{ID: "static", Name: "Base", Space: w, Tools: a.Tools}}
	grant := []LocalFolder{{ID: "new", Name: "Secret", Path: extra}}
	a.SetOwnerFolders(grant)
	ctx := context.Background()
	body := json.RawMessage(`{"projectId":"new","path":"note.txt"}`)
	for _, role := range []string{"reader", "operator", "owner"} {
		device := link.Device{Role: role, ID: "test"}
		want := role == "owner"
		home, err := a.Process(ctx, device, "home", json.RawMessage("{}"))
		if err != nil {
			t.Fatal(err)
		}
		blob, _ := json.Marshal(home)
		if strings.Contains(string(blob), "Secret") != want || strings.Contains(string(blob), extra) {
			t.Fatal("bad catalog", role)
		}
		for _, op := range []string{"home", "catalog", "files"} {
			result, err := a.Process(ctx, device, op, body)
			if (err == nil) != want || (op == "files" && want && result != "private") {
				t.Fatal("bad permissions", role, op)
			}
		}
		if !want {
			for _, op := range []string{"list", "timeline", "action", "start", "image", "shell", "open"} {
				if _, err := a.Process(ctx, device, op, body); err != codex.ErrStale {
					t.Fatal("cross-scope operation", role, op)
				}
			}
		}
	}
	first := a.catalog(true)[1].Space
	a.SetOwnerFolders(grant)
	if a.catalog(true)[1].Space != first {
		t.Fatal("reset a running workspace")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 80; i++ {
			a.SetOwnerFolders(nil)
			a.SetOwnerFolders(grant)
		}
	}()
	for i := 0; i < 100; i++ {
		if len(a.catalog(false)) != 1 || len(a.catalog(true)) < 1 {
			t.Fatal("invalid simultaneous update")
		}
	}
	<-done
	a.SetOwnerFolders(nil)
	if _, err := a.Process(ctx, link.Device{Role: "owner"}, "files", body); err == nil {
		t.Fatal("removed folder still accessible")
	}
}

func TestChannelManagementRequiresRealOwner(t *testing.T) {
	for _, op := range []string{"channels.list", "channels.save", "channels.test", "channels.delete"} {
		for _, role := range []string{"owner", "reader", "operator"} {
			a := App{Space: &codex.Workspace{Lab: role == "owner"}, Push: &link.Notifier{}}
			if _, err := a.Process(t.Context(), link.Device{Role: role}, op, json.RawMessage("{}")); !errors.Is(err, link.Denied) {
				t.Fatal(op, role, err)
			}
		}
	}
}

func TestAndroidChunk(t *testing.T) {
	const block = 192 * 1024
	a := App{APK: make([]byte, block+19), APKHash: "current"}
	a.APK[block] = 42
	for _, q := range []struct {
		role, body string
		size       int
	}{
		{"reader", `{"hash":"current"}`, 0},
		{"operator", `{"hash":"current"}`, 0},
		{"owner", `{"hash":"wrong"}`, 0},
		{"owner", `{"hash":"current","offset":-1}`, 0},
		{"owner", `{"hash":"current","offset":196627}`, 0},
		{"owner", `{"hash":"current"}`, block},
		{"owner", `{"hash":"current","offset":196608}`, 19},
	} {
		v, err := a.Process(t.Context(), link.Device{Role: q.role}, "android.chunk", json.RawMessage(q.body))
		if q.size == 0 {
			if err != link.Denied {
				t.Fatal(q, err)
			}
			continue
		}
		if err != nil || len(v.([]byte)) != q.size || q.size == 19 && v.([]byte)[0] != 42 {
			t.Fatal(q, err)
		}
	}
}

func TestProjectlessIsOwnerOnlyAndDoesNotGrantTools(t *testing.T) {
	const id = "01234567-89ab-cdef-0123-456789abcdef"
	ids := []string{id}
	root := codex.Root(t.TempDir())
	w := &codex.Workspace{Root: root}
	loose := &codex.Workspace{Projectless: func() []string { return ids }}
	a := App{Space: w, SyncProjects: true, Push: &link.Notifier{}, Preview: &preview.Hub{}, Projects: []Project{{ID: "fixed", Name: "fixed", Space: w, Tools: &workspace.Tools{Root: root}}}, Unfiled: &Project{ID: "loose", Name: "无项目会话", Space: loose, Tools: &workspace.Tools{}, OwnerOnly: true, Projectless: true}}
	a.SetOwnerFolders(nil)
	if len(a.catalog(false)) != 1 || len(a.catalog(true)) != 2 {
		t.Fatal("invalid owner catalog")
	}
	raw := json.RawMessage(`{"projectId":"loose"}`)
	for _, role := range []string{"operator", "reader", "owner"} {
		d := link.Device{ID: "test", Role: role}
		home, err := a.Process(t.Context(), d, "home", raw)
		if role != "owner" {
			if err == nil {
				t.Fatal("non-owner accessed group")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		fields := home.(codex.M)
		if fields["project"] != false || fields["folder"] != "无项目会话" || fields["terminal"] != false {
			t.Fatal("unexpected capabilities")
		}
		for _, op := range []string{"files", "files.search", "git", "shell", "ports", "start", "file.download", "tool.output", "upload.begin", "open", "antigravity.send", "timeline", "action"} {
			if _, err := a.Process(t.Context(), d, op, raw); err == nil {
				t.Fatal("unexpected grant", op)
			}
		}
		if !loose.Includes(id) {
			t.Fatal("missing ID")
		}
		ids = nil
		for _, op := range []string{"timeline", "action", "thread.restore", "retry", "history", "file.download", "tool.output"} {
			if _, err := a.Process(t.Context(), d, op, json.RawMessage(`{"projectId":"loose","thread":"`+id+`"}`)); err == nil {
				t.Fatal("stale membership", op)
			}
		}
	}
}

func TestDesktopProjectlessNativeReplay(t *testing.T) {
	const first = "01234567-89ab-cdef-0123-456789abcdef"
	const second = "01234567-89ab-cdef-0123-456789abcdee"
	path := filepath.Join(t.TempDir(), "events.sqlite")
	ids := []string{first, second}
	reads := 0
	open := func(t *testing.T) *App {
		store, err := link.Open(path, "fixture")
		if err != nil {
			t.Fatal(err)
		}
		push, err := store.Notifications("", "")
		if err != nil {
			t.Fatal(err)
		}
		a := &App{Space: &codex.Workspace{}, Store: store, Push: push, SyncProjects: true}
		a.Unfiled = ProjectlessGroup("loose", a.Space, func() []string { reads++; return ids }, push)
		return a
	}
	a := open(t)
	read := func(role, epoch string) link.Batch {
		t.Helper()
		raw, _ := json.Marshal(codex.M{"epoch": epoch, "immediate": true, "separate": true})
		result, err := a.Process(t.Context(), link.Device{Role: role}, "native.wait", raw)
		if err != nil {
			t.Fatal(err)
		}
		return result.(link.Batch)
	}
	baseline := read("owner", "")
	send := a.Unfiled.Space.Native
	send("approval", first)
	send("question", second)
	send("done", second)
	send("failed", "not-shared")
	reads = 0
	if b := read("operator", baseline.Epoch); len(b.Events) != 0 || reads != 0 {
		t.Fatal("collaborator received private events or queried owner index")
	}
	if b := read("owner", baseline.Epoch); len(b.Events) != 3 || b.After != 3 || reads != 1 {
		t.Fatal("unexpected live delivery", b, reads)
	}
	a.Store.Close()
	ids = []string{second}
	a = open(t)
	defer a.Store.Close()
	if b := read("owner", baseline.Epoch); len(b.Events) != 1 || b.Events[0].Thread != second || b.Events[0].Kind != "done" || len(b.Review) != 1 {
		t.Fatal("revoked conversation replayed or authorized result lost", b)
	}
	ids = nil
	a.Unfiled.Space.Native("done", second)
	if b := read("owner", baseline.Epoch); len(b.Events)+len(b.Review) != 0 || b.After != 3 {
		t.Fatal("missing index did not withdraw live and replayed events", b)
	}
}
