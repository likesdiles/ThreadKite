package codex

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"
)

type Summary struct {
	Outcome   string `json:"outcome,omitempty"`
	External  bool   `json:"external,omitempty"`
	ProjectID string `json:"projectId,omitempty"`
	Pending   int    `json:"pending,omitempty"`
	Questions int    `json:"questions,omitempty"`
	Joined    bool   `json:"joined,omitempty"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Updated   int64  `json:"updatedAt"`
	Status    struct {
		Type string `json:"type"`
	} `json:"status"`
}
type Model struct {
	Fast         *bool  `json:"supportsFast,omitempty"`
	IsDefault    bool   `json:"isDefault,omitempty"`
	DefaultSpeed string `json:"defaultSpeed,omitempty"`
	Model        string `json:"model"`
	Name         string `json:"displayName"`
	Efforts      []struct {
		Effort string `json:"reasoningEffort"`
	} `json:"supportedReasoningEfforts"`
	Hidden bool `json:"hidden"`
}

// Workspace owns a single event reader. Even a previously opened thread must
// belong to this root or be the exact ID selected at startup.
type Workspace struct {
	// Projectless is an owner-only ID source, never a filesystem root.
	Projectless               func() []string
	Client                    *Client
	Root, Only, Host, Initial string
	Control, Lab, Shared      bool
	Notify                    func(string, string)
	Native                    func(string, string)
	Usage                     *UsageMonitor
	Activity                  func(int)
	RecoverOnTimeout          bool
	mu                        sync.Mutex
	sessions                  map[string]*Session
	operations                nonceLog
	gate                      sync.Mutex
	groupMu                   sync.RWMutex
	group                     []*Workspace
	groupVersion              uint64
	rescan                    chan struct{}
	unfiledHistory            projectlessHistory
}

func (w *Workspace) Start() {
	w.StartGroup(nil)
}

// Publish immutable snapshots so changing the local project list does not
// disconnect running sessions or add a second App Server event reader.
func (w *Workspace) SetGroup(others []*Workspace) {
	group := append([]*Workspace{w}, others...)
	for _, project := range group {
		project.mu.Lock()
		if project.sessions == nil {
			project.sessions = map[string]*Session{}
		}
		project.mu.Unlock()
	}
	w.groupMu.Lock()
	w.group = group
	w.groupVersion++
	w.groupMu.Unlock()
}

func (w *Workspace) projects() []*Workspace {
	w.groupMu.RLock()
	defer w.groupMu.RUnlock()
	return w.group
}

// Only the leader consumes App Server events. Every exact project root
// retains its own sessions, approval keys and task creation nonces.
func (w *Workspace) StartGroup(others []*Workspace) {
	w.SetGroup(others)
	w.rescan = make(chan struct{}, 1)
	go func() {
		for ev := range w.Client.Events() {
			// A workspace switch may unload threads and then repopulate the
			// same IDs. Wake discovery without blocking the event reader.
			switch ev.Method {
			case "account/updated", "thread/started", "thread/closed", "turn/started", "turn/completed":
				select {
				case w.rescan <- struct{}{}:
				default:
				}
			}
			if w.Usage != nil && (ev.Method == "account/rateLimits/updated" || ev.Method == "account/updated") {
				w.Usage.Changed()
				continue
			}
			var p struct {
				ThreadID string
				Turn     struct{ Status string }
			}
			if json.Unmarshal(ev.Params, &p) != nil {
				continue
			}
			var s *Session
			notify := w.Notify
			var native func(string, string)
			for _, project := range w.projects() {
				project.mu.Lock()
				s = project.sessions[p.ThreadID]
				project.mu.Unlock()
				if s != nil {
					native = project.Native
					if project.Notify != nil {
						notify = project.Notify
					}
					break
				}
			}
			if s == nil {
				continue
			}
			hadQuestion := false
			hadApproval := false
			if ev.Method == "turn/started" || ev.Method == "turn/completed" || ev.Method == "serverRequest/resolved" || ev.Method == "item/started" || ev.Method == "item/completed" {
				s.mu.Lock()
				hadQuestion = len(s.async.pending) > 0
				hadApproval = len(s.approvals)+len(s.desktop) > 0
				s.mu.Unlock()
			}
			event := s.observe(ev)
			if native != nil && hadQuestion && !s.hasQuestion() && event != "clear" {
				if ev.Method == "turn/started" {
					native("clear", s.id)
				} else if hadApproval && wPendingApproval(s) {
					native("remainingApproval", s.id)
				}
			}
			if native != nil && hadApproval && s.hasQuestion() && (ev.Method == "turn/completed" || ev.Method == "serverRequest/resolved") && !wPendingApproval(s) {
				native("remainingQuestion", s.id)
			}
			if event != "" {
				if native != nil {
					native(event, s.id)
				}
				if event == "question" && notify != nil {
					notify("question", s.id)
				}
			}
			if ev.Method == "turn/completed" {
				kind := "done"
				if p.Turn.Status == "failed" {
					kind = "failed"
				} else if s.hasQuestion() {
					// A completed turn can still accept async replies. Preserve
					// its question and external deadline independently.
					kind = "finished"
				}
				if native != nil {
					native(kind, s.id)
				}
				if notify != nil {
					notify(kind, s.id)
				}
				continue
			}
			if native != nil {
				switch ev.Method {
				case "item/commandExecution/requestApproval", "item/fileChange/requestApproval", "item/permissions/requestApproval", "execCommandApproval", "applyPatchApproval":
					native("approval", s.id)
				case "item/tool/requestUserInput", "mcpServer/elicitation/request":
					native("question", s.id)
				case "serverRequest/resolved", "thread/closed":
					s.mu.Lock()
					pending := len(s.approvals) + len(s.desktop) + len(s.async.pending)
					s.mu.Unlock()
					if pending == 0 || ev.Method == "thread/closed" {
						native("clear", s.id)
					}
				}
			}
			if notify != nil {
				switch ev.Method {
				case "item/tool/requestUserInput", "mcpServer/elicitation/request":
					notify("question", s.id)
				case "item/commandExecution/requestApproval", "item/fileChange/requestApproval", "item/permissions/requestApproval", "execCommandApproval", "applyPatchApproval":
					notify("approval", s.id)
				}
			}
		}
	}()
}
func Root(path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		return ""
	}
	return filepath.Clean(p)
}
func (w *Workspace) Includes(id string) bool {
	return w.Projectless != nil && threadUUID.MatchString(id) && slices.Contains(w.Projectless(), id)
}

func (w *Workspace) allowed(id, cwd string) bool {
	if w.Projectless != nil {
		return w.Includes(id)
	}
	if id == "" {
		return false
	}
	if w.Only != "" {
		return id == w.Only
	}
	return w.Root != "" && Root(cwd) == w.Root
}
func (w *Workspace) List(ctx context.Context) ([]Summary, error) {
	return w.list(ctx, nil)
}

// CatalogStatus uses the same exact project checks as Overview, before
// limiting recent results. This call never attaches to an inactive thread.
func (w *Workspace) CatalogStatus(ctx context.Context, catalog map[*Workspace]string) ([]Summary, error) {
	if len(catalog) == 0 {
		return nil, ErrStale
	}
	return w.list(ctx, catalog)
}

// A nil catalog means the current workspace only. A non-nil catalog must
// intersect the server's registered group, even when a parent is authorized.
func (w *Workspace) list(ctx context.Context, catalog map[*Workspace]string) ([]Summary, error) {
	args := M{"limit": 100, "sortKey": "updated_at", "modelProviders": []string{}, "sourceKinds": []string{"cli", "vscode", "appServer", "unknown", "exec"}}
	byRoot := map[string]*Workspace{}
	var loose *Workspace
	projectless := catalog == nil && w.Projectless != nil
	if catalog != nil {
		var roots []string
		for _, project := range w.projects() {
			if catalog[project] == "" {
				continue
			}
			if project.Projectless != nil {
				loose = project
				continue
			}
			if project.Only != "" || project.Root == "" || Root(project.Root) != project.Root {
				continue
			}
			byRoot[project.Root] = project
			roots = append(roots, project.Root)
		}
		if len(roots) == 0 {
			return nil, ErrStale
		}
		// A db-only lookup can omit older rollouts, including pinned ones.
		args["cwd"] = roots
	} else if !projectless {
		if w.Only != "" {
			args["includedThreadIds"] = []string{w.Only}
		} else {
			args["cwd"] = w.Root
		}
	}
	projectFor := func(t threadRow) *Workspace {
		project := w
		if projectless {
			// Membership was rechecked after the metadata reads.
			return w
		}
		if catalog != nil {
			project = byRoot[Root(t.Cwd)]
		}
		if project == nil || !project.allowed(t.ID, t.Cwd) {
			return nil
		}
		return project
	}
	var rows []threadRow
	var err error
	if projectless {
		if w.Client == nil {
			return nil, ErrStale
		}
		rows, err = w.projectlessRows(ctx, w.Client.Call, args)
	} else {
		rows, err = threadRows(ctx, w.Client.Call, args, projectFor)
	}
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	for _, t := range rows {
		project := projectFor(t)
		if project == nil {
			continue
		}
		t.ProjectID = catalog[project]
		t.Outcome = ""
		t.Pending, t.Questions, t.Joined = 0, 0, false
		if project.Lab && t.ID == project.Initial {
			t.Name = "验证会话接续"
		}
		t.Name = t.title()
		project.mu.Lock()
		s := project.sessions[t.ID]
		project.mu.Unlock()
		if s != nil {
			s.mu.Lock()
			t.Joined = s.writable
			t.Outcome = s.lastOutcome
			if t.Joined {
				t.Pending = len(s.approvals) + len(s.desktop)
				if len(s.async.pending) > 0 {
					t.Pending++
					t.Questions = len(s.async.pending)
				}
			}
			s.mu.Unlock()
		}
		out = append(out, t.Summary)
	}
	w.Client.externalStatus(ctx, out)
	if loose != nil {
		extra, err := loose.List(ctx)
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, row := range out {
			seen[row.ID] = true
		}
		for _, row := range extra {
			if !seen[row.ID] {
				row.ProjectID = catalog[loose]
				out = append(out, row)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Updated == out[j].Updated {
			return out[i].ID > out[j].ID
		}
		return out[i].Updated > out[j].Updated
	})
	return out, nil
}

type threadRow struct {
	Summary
	Cwd, Preview string
}

func (t threadRow) title() string {
	name := t.Name
	if name == "" {
		preview := []rune(t.Preview)
		name = string(preview[:min(len(preview), 60)])
	}
	if name = attachmentTitle(name); name == "" {
		return "新会话"
	}
	return name
}

type threadCall func(context.Context, string, M) (json.RawMessage, error)

func readThreadRow(ctx context.Context, call threadCall, id string) (threadRow, bool) {
	raw, err := call(ctx, "thread/read", M{"threadId": id, "includeTurns": false})
	var current struct{ Thread threadRow }
	if err != nil || json.Unmarshal(raw, &current) != nil || current.Thread.ID != id {
		return threadRow{}, false
	}
	return current.Thread, true
}

// A moved conversation can still appear under its original rollout cwd.
// Prefer the current index, then recover unindexed history only when a
// metadata read confirms that the device can still open it.
func threadRows(ctx context.Context, call threadCall, args M, projectFor func(threadRow) *Workspace) ([]threadRow, error) {
	var rows []threadRow
	seen := make(map[string]bool)
	_, single := args["includedThreadIds"]
	for _, indexed := range []bool{true, false} {
		delete(args, "cursor")
		args["useStateDbOnly"] = indexed
		for {
			raw, err := call(ctx, "thread/list", args)
			if err != nil {
				return nil, err
			}
			var res struct {
				NextCursor string
				Data       []threadRow
			}
			if err = json.Unmarshal(raw, &res); err != nil {
				return nil, err
			}
			for _, t := range res.Data {
				if seen[t.ID] || projectFor(t) == nil {
					continue
				}
				seen[t.ID] = true
				if !indexed {
					current, ok := readThreadRow(ctx, call, t.ID)
					if !ok || projectFor(current) == nil {
						continue
					}
					t = current
				}
				rows = append(rows, t)
			}
			if res.NextCursor == "" {
				break
			}
			if args["cursor"] == res.NextCursor {
				return nil, ErrStale
			}
			args["cursor"] = res.NextCursor
		}
		if single {
			break
		}
	}
	return rows, ctx.Err()
}

func (w *Workspace) Models(ctx context.Context, thread string) ([]Model, error) {
	args := M{}
	// Existing threads may retain a different provider after switching
	// between account login and a configured relay. Never trust a client ID.
	if thread != "" {
		if w.Only != "" && thread != w.Only {
			return nil, ErrStale
		}
		raw, err := w.Client.Call(ctx, "thread/read", M{"threadId": thread, "includeTurns": false})
		var v struct {
			Thread struct{ ID, Cwd, ModelProvider string }
		}
		if err != nil || json.Unmarshal(raw, &v) != nil || v.Thread.ID != thread || !w.allowed(thread, v.Thread.Cwd) {
			return nil, ErrStale
		}
		if v.Thread.ModelProvider != "" {
			args["modelProvider"] = v.Thread.ModelProvider
		}
	}
	out := []Model{}
	seen := map[string]bool{}
	for page := 0; page < 16; page++ {
		raw, err := w.Client.Call(ctx, "model/list", args)
		if err != nil {
			return nil, err
		}
		var res struct {
			Data []struct {
				Model
				ServiceTiers         []struct{ ID string }
				AdditionalSpeedTiers []string
				DefaultServiceTier   json.RawMessage
			}
			NextCursor string
		}
		if err = json.Unmarshal(raw, &res); err != nil {
			return nil, err
		}
		for _, entry := range res.Data {
			m := entry.Model
			m.Fast, m.DefaultSpeed = nil, ""
			if entry.ServiceTiers != nil || entry.AdditionalSpeedTiers != nil {
				fast := false
				for _, tier := range entry.ServiceTiers {
					if tier.ID == "priority" || tier.ID == "fast" {
						fast = true
					}
				}
				for _, tier := range entry.AdditionalSpeedTiers {
					if tier == "fast" || tier == "priority" {
						fast = true
					}
				}
				m.Fast = &fast
			}
			if string(entry.DefaultServiceTier) != "null" {
				m.DefaultSpeed = speedOf(entry.DefaultServiceTier)
			}
			if !m.Hidden && m.Model != "" && !seen[m.Model] {
				out = append(out, m)
				seen[m.Model] = true
			}
		}
		if res.NextCursor == "" {
			return out, nil
		}
		if res.NextCursor == args["cursor"] {
			return nil, ErrStale
		}
		args["cursor"] = res.NextCursor
	}
	return nil, ErrStale
}

// Passive snapshots must never attach a reader to an App Server thread.
func (w *Workspace) Read(ctx context.Context, id string, after uint64) (State, error) {
	if id == "" || w.Only != "" && id != w.Only {
		return State{}, ErrStale
	}
	w.mu.Lock()
	s := w.sessions[id]
	w.mu.Unlock()
	if s == nil {
		s = &Session{client: w.Client, id: id, host: w.Host, lab: w.Lab, allowed: w.allowed, revision: 1, changed: make(chan struct{})}
	}
	s.Wait(ctx, after)
	st, e := s.Snapshot(ctx)
	st.Writable = false
	st.AsyncInput = nil
	st.Desktop = 0
	st.Approvals = []Approval{}
	return st, e
}
func (w *Workspace) Open(ctx context.Context, id string) (*Session, error) {
	return w.open(ctx, id, accessCached)
}

// Only a deliberate retry may re-check a prior read-only fallback.
func (w *Workspace) Retry(ctx context.Context, id string) error {
	if !w.Control {
		return ErrStale
	}
	s, e := w.open(ctx, id, accessRetry)
	if e != nil {
		return e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.writable {
		return ErrStale
	}
	return nil
}

type accessMode uint8

const (
	accessCached accessMode = iota
	accessLoaded
	accessRetry
	accessRestore
)

func (w *Workspace) open(ctx context.Context, id string, mode accessMode) (*Session, error) {
	w.gate.Lock()
	defer w.gate.Unlock()
	if w.Projectless != nil && !w.Includes(id) {
		return nil, ErrStale
	}
	w.mu.Lock()
	old := w.sessions[id]
	w.mu.Unlock()
	if old != nil {
		old.mu.Lock()
		if mode != accessLoaded {
			old.touched = time.Now()
		}
		writable, awaiting := old.writable, old.awaitLoad
		old.mu.Unlock()
		// Background discovery may promote an unloaded history item once. A
		// failed or ambiguous resume always requires a deliberate retry.
		if writable || mode == accessCached || (mode == accessLoaded && !awaiting) {
			return old, nil
		}
	}
	if id == "" || w.Only != "" && id != w.Only {
		return nil, ErrStale
	}
	raw, err := w.Client.Call(ctx, "thread/read", M{"threadId": id, "includeTurns": false})
	if err != nil {
		return nil, err
	}
	var res struct {
		Thread struct {
			ID, Cwd, Preview string
			Status           struct{ Type string }
		}
	}
	if json.Unmarshal(raw, &res) != nil || res.Thread.ID != id || !w.allowed(id, res.Thread.Cwd) {
		return nil, ErrStale
	}
	// Desktop pre-creates empty threads. Resuming one before the first turn
	// can fail even though it is loaded. Wait using only reads until the
	// thread has content. Never retry a resume whose result was ambiguous.
	if w.Control && res.Thread.Preview == "" {
		turns, readErr := w.Client.lastTurn(ctx, id)
		if readErr != nil {
			return nil, readErr
		}
		if len(turns) == 0 {
			if old == nil {
				old = w.register(id)
			}
			old.mu.Lock()
			old.joining = false
			old.awaitLoad = true
			old.mu.Unlock()
			return old, nil
		}
	}
	s := w.register(id)
	s.mu.Lock()
	if !s.activitySeen {
		s.running = res.Thread.Status.Type == "active"
	}
	s.mu.Unlock()
	if old != nil {
		// A long poll can still be waiting on the previous read-only
		// session. Wake it as soon as the replacement has finished joining.
		defer func() {
			old.mu.Lock()
			old.invalidate()
			old.mu.Unlock()
		}()
	}
	if w.Control {
		defer func() { s.mu.Lock(); s.joining = false; s.mu.Unlock() }()
		loaded, e := s.loaded(ctx)
		if !loaded && e == nil {
			s.mu.Lock()
			s.awaitLoad = true
			s.mu.Unlock()
		}
		restore := mode == accessRestore && !loaded && res.Thread.Status.Type == "notLoaded" && w.Client.writer(id) == writerFree
		if (loaded || restore) && e == nil {
			s.mu.Lock()
			s.awaitLoad = false
			s.mu.Unlock()
			raw, e = w.Client.Call(ctx, "thread/resume", M{"threadId": id, "excludeTurns": true})
			var joined struct {
				ApprovalPolicy json.RawMessage
				ServiceTier    json.RawMessage
				Thread         struct {
					ID, Cwd string
					Status  struct{ Type string }
				}
			}
			if e == nil && json.Unmarshal(raw, &joined) == nil && joined.Thread.ID == id && w.allowed(id, joined.Thread.Cwd) {
				s.mu.Lock()
				if s.joining {
					s.seedSpeed(joined.ServiceTier)
					s.approvalPolicy = reportedPolicy(joined.ApprovalPolicy)
					s.writable = true
					if !s.activitySeen && joined.Thread.Status.Type != "" {
						s.running = joined.Thread.Status.Type == "active"
					}
				}
				s.mu.Unlock()
			}
		}
	}
	return s, nil
}
func (w *Workspace) register(id string) *Session {
	s := &Session{client: w.Client, allowed: w.allowed, id: id, host: w.Host, lab: w.Lab, joining: w.Control, approvals: map[string]Approval{}, touched: time.Now(), operations: &w.operations, changed: make(chan struct{}), revision: 1}
	w.mu.Lock()
	w.sessions[id] = s
	w.mu.Unlock()
	return s
}
func (w *Workspace) New(ctx context.Context, a Action) (string, error) {
	if !w.Control || w.Root == "" || w.Only != "" || (a.Text == "" && a.Image == "") || len(a.Text) > 32000 {
		return "", ErrStale
	}
	w.gate.Lock()
	defer w.gate.Unlock()
	args := M{"input": Text(a.Text)}
	if err := a.attach(args); err != nil {
		return "", err
	}
	if err := a.options(args); err != nil {
		return "", err
	}
	if !w.operations.take("", a.Nonce) {
		return "", ErrStale
	}
	start := M{"cwd": w.Root}
	if a.Speed != "" {
		tier, err := serviceTier(a.Speed)
		if err != nil || w.Lab {
			return "", ErrStale
		}
		start["serviceTier"] = tier
		if a.Model != "" {
			start["model"] = a.Model
		}
	}
	if a.ApprovalPolicy != "" {
		start["approvalPolicy"] = a.ApprovalPolicy
	}
	b, err := w.Client.Call(ctx, "thread/start", start)
	if err != nil {
		return "", err
	}
	var r struct {
		ServiceTier    json.RawMessage
		ApprovalPolicy json.RawMessage
		Thread         struct {
			ID, Cwd        string
			ApprovalPolicy json.RawMessage
		}
	}
	if json.Unmarshal(b, &r) != nil || !w.allowed(r.Thread.ID, r.Thread.Cwd) {
		return "", errors.New("invalid workspace")
	}
	if a.Speed != "" && speedOf(r.ServiceTier) != a.Speed {
		return "", requestRejection("Codex 未确认所选速度，消息未发送。请检查模型和账号支持情况。")
	}
	id := r.Thread.ID
	s := w.register(id)
	policy := a.ApprovalPolicy
	if current := reportedPolicy(r.Thread.ApprovalPolicy, r.ApprovalPolicy); current != "" {
		policy = current
	}
	s.mu.Lock()
	s.seedSpeed(r.ServiceTier)
	s.writable = true
	s.joining = false
	s.approvalPolicy = policy
	s.mu.Unlock()
	args["threadId"] = id
	_, err = w.Client.Call(ctx, "turn/start", args)
	return id, err
}

// Custom policies can be objects. Preserve the thread and expose only a
// display label, never the policy contents or a writeable custom option.
func reportedPolicy(values ...json.RawMessage) string {
	for _, raw := range values {
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var v string
		if json.Unmarshal(raw, &v) != nil {
			return "custom"
		}
		switch v {
		case "":
			continue
		case "untrusted", "on-request", "on-failure", "never":
			return v
		default:
			return "custom"
		}
	}
	return ""
}

func (a Action) options(args M) error {
	if len(a.Model) > 160 {
		return ErrStale
	}
	if a.Model != "" {
		args["model"] = a.Model
	}
	switch a.Effort {
	case "":
	case "none", "minimal", "low", "medium", "high", "xhigh":
		args["effort"] = a.Effort
	default:
		return ErrStale
	}
	switch a.ApprovalPolicy {
	case "":
	case "untrusted", "on-request", "on-failure", "never":
		args["approvalPolicy"] = a.ApprovalPolicy
	default:
		return ErrStale
	}
	return nil
}

// Wait coalesces high-frequency deltas. A missed revision always falls back to
// a complete snapshot. No write is repeated on reconnect.
func (s *Session) Wait(ctx context.Context, after uint64) {
	s.mu.Lock()
	v, ch := s.revision, s.changed
	waiting := s.awaitLoad && !s.writable
	s.mu.Unlock()
	if after == 0 || v != after {
		return
	}
	interval := 7 * time.Second
	// Independent processes don't emit events on our socket. Poll their
	// persisted progress only while a device is actually reading the thread.
	if waiting && s.client.writer(s.id) == writerHeld {
		interval = 2 * time.Second
	}
	select {
	case <-ctx.Done():
	case <-s.client.Done():
	case <-ch:
		time.Sleep(55 * time.Millisecond)
	case <-time.After(interval):
	}
}

func wPendingApproval(s *Session) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.approvals {
		if a.Type != "input" && a.Type != "mcp" {
			return true
		}
	}
	return len(s.desktop) > 0
}

func (s *Session) hasQuestion() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.async.pending) > 0
}

// NoticeReady distinguishes a workspace still joining from a completed request.
func (w *Workspace) NoticeReady(thread string) bool {
	w.mu.Lock()
	s := w.sessions[thread]
	w.mu.Unlock()
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writable && !s.joining
}

// Only replay an aged request if its kind is still pending in the live workspace.
// Do not infer a type from an opaque desktop-only prompt.
func (w *Workspace) PendingNotice(thread, kind string) bool {
	w.mu.Lock()
	s := w.sessions[thread]
	w.mu.Unlock()
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if kind == "question" && len(s.async.pending) > 0 {
		return true
	}
	for _, a := range s.approvals {
		if (kind == "question") == (a.Type == "input" || a.Type == "mcp") {
			return true
		}
	}
	return false
}

// Only count joined sessions. Keep locks short and avoid querying the
// application server for each phone heartbeat.
func (w *Workspace) NoticeCounts() (running, pending int) {
	w.mu.Lock()
	sessions := make([]*Session, 0, len(w.sessions))
	for _, s := range w.sessions {
		sessions = append(sessions, s)
	}
	w.mu.Unlock()
	var indexed map[string]bool
	if len(sessions) > 0 && w.Projectless != nil {
		indexed = w.ProjectlessSet()
	}
	for _, s := range sessions {
		if w.Projectless != nil && !indexed[s.id] {
			continue
		}
		s.mu.Lock()
		if s.writable {
			if s.running {
				running++
			}
			pending += len(s.approvals) + len(s.desktop) + len(s.async.pending)
		}
		s.mu.Unlock()
	}
	return
}
