package codex

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type Item struct {
	OutputTurn   string          `json:"outputTurn,omitempty"`
	Attachments  []string        `json:"attachments,omitempty"`
	ArtifactTurn string          `json:"artifactTurn,omitempty"`
	Questions    []Question      `json:"questions,omitempty"`
	Replies      []QuestionReply `json:"replies,omitempty"`
	InputImages  int             `json:"inputImages,omitempty"`
	ToolImages   int             `json:"toolImages,omitempty"`
	ImageTurn    string          `json:"imageTurn,omitempty"`
	ViewTurn     string          `json:"viewTurn,omitempty"`
	Detail       *ItemDetail     `json:"detail,omitempty"`
	Label        string          `json:"label,omitempty"`
	Type         string          `json:"type"`
	ID           string          `json:"id"`
	Text         string          `json:"text,omitempty"`
	Command      string          `json:"command,omitempty"`
	Output       string          `json:"aggregatedOutput,omitempty"`
	Status       string          `json:"status,omitempty"`
	Content      []struct {
		Text string `json:"text"`
	} `json:"content,omitempty"`
	Changes []Change `json:"changes,omitempty"`
}
type Turn struct {
	StartedAt   int64      `json:"startedAt,omitempty"`
	CompletedAt *int64     `json:"completedAt,omitempty"`
	Error       *TurnError `json:"error,omitempty"`
	ID          string     `json:"id"`
	Status      string     `json:"status"`
	Items       []Item     `json:"items"`
}
type Approval struct {
	permissions        json.RawMessage
	Target             string     `json:"target,omitempty"`
	Type               string     `json:"type"`
	Questions          []Question `json:"questions,omitempty"`
	item               string
	Alternative        string   `json:"alternative"`
	AvailableDecisions []string `json:"availableDecisions,omitempty"`
	Key                string   `json:"key"`
	Command            string   `json:"command"`
	Reason             string   `json:"reason"`
	Cwd                string   `json:"cwd"`
	request            json.RawMessage
	turn               string
}

func (q Approval) supportsDecision(decision string) bool {
	if len(q.AvailableDecisions) == 0 {
		return decision == "accept" || decision == q.Alternative
	}
	return slices.Contains(q.AvailableDecisions, decision)
}

func parseAvailableDecisions(raw []any, defaults []string) ([]string, string, bool) {
	if len(raw) == 0 {
		alt := "decline"
		if !slices.Contains(defaults, "decline") && slices.Contains(defaults, "cancel") {
			alt = "cancel"
		}
		return slices.Clone(defaults), alt, true
	}
	accept, session, decline, cancel := false, false, false, false
	for _, v := range raw {
		switch v {
		case "accept":
			accept = true
		case "acceptForSession":
			session = true
		case "decline":
			decline = true
		case "cancel":
			cancel = true
		}
	}
	if (!accept && !session) || (!decline && !cancel) {
		return nil, "", false
	}
	alt := "decline"
	if !decline && cancel {
		alt = "cancel"
	}
	var decisions []string
	if accept {
		decisions = append(decisions, "accept")
	}
	if session {
		decisions = append(decisions, "acceptForSession")
	}
	if decline {
		decisions = append(decisions, "decline")
	}
	if cancel {
		decisions = append(decisions, "cancel")
	}
	return decisions, alt, true
}

type State struct {
	Speed          string      `json:"speed,omitempty"`
	Provider       string      `json:"provider,omitempty"`
	ProviderLoaded bool        `json:"providerLoaded,omitempty"`
	External       bool        `json:"external,omitempty"`
	Resumable      bool        `json:"resumable,omitempty"`
	ApprovalPolicy string      `json:"approvalPolicy,omitempty"`
	AsyncInput     *AsyncInput `json:"asyncInput,omitempty"`
	QueueMode      string      `json:"queueMode,omitempty"`
	QueueMore      bool        `json:"queueMore,omitempty"`
	QueueFull      bool        `json:"queueFull,omitempty"`
	Queue          []Prompt    `json:"queue,omitempty"`
	Before         string      `json:"before,omitempty"`
	Stamp          string      `json:"stamp,omitempty"`
	Plan           []PlanStep  `json:"plan,omitempty"`
	Desktop        int         `json:"desktop,omitempty"`
	Revision       uint64      `json:"revision"`
	ID             string      `json:"id"`
	Name           string      `json:"name"`
	Model          string      `json:"model"`
	Project        string      `json:"project"`
	Turns          []Turn      `json:"turns"`
	Approvals      []Approval  `json:"approvals"`
	Writable       bool        `json:"writable"`
	Lab            bool        `json:"lab"`
	Host           string      `json:"host"`
}
type BatchApproval struct {
	Key   string `json:"key"`
	Patch string `json:"patch,omitempty"`
}
type Action struct {
	Speed string `json:"speed,omitempty"`
	// Supplied only by the local bridge after claiming device-bound uploads.
	LocalImages    []string        `json:"-"`
	SteerOnly      bool            `json:"steerOnly"`
	Answers        []string        `json:"answers"`
	Patch          string          `json:"patch"`
	Image          string          `json:"image"`
	Model          string          `json:"model"`
	Effort         string          `json:"effort"`
	ApprovalPolicy string          `json:"approvalPolicy,omitempty"`
	Batch          []BatchApproval `json:"batch,omitempty"`
	Kind           string          `json:"kind"`
	Key            string          `json:"key"`
	Text           string          `json:"text"`
	Turn           string          `json:"turn"`
	Nonce          string          `json:"nonce"`
}
type Session struct {
	speed          string
	speedObserved  bool
	lastOutcome    string
	approvalPolicy string
	issueTurn      string
	issue          *TurnError
	async          asyncQuestions
	queueMode      string
	nativeSenders  map[string]bool
	queue          []Prompt
	finished       string
	desktop        map[string]string
	plan           []PlanStep
	planTurn       string
	allowed        func(string, string) bool
	joining        bool
	awaitLoad      bool
	changed        chan struct{}
	revision       uint64
	partial        map[string]string
	client         *Client
	id, host       string
	writable, lab  bool
	running        bool
	activitySeen   bool
	mu             sync.Mutex
	approvals      map[string]Approval
	write          sync.Mutex
	operations     *nonceLog
	touched        time.Time
}

func RandomKey() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func (s *Session) loaded(ctx context.Context) (bool, error) {
	ids, e := s.client.loadedIDs(ctx)
	return ids[s.id], e
}

// Caller holds s.mu. Drop per-login actions and transient output together.
func (s *Session) detach() {
	s.speed, s.speedObserved = "", false
	s.approvalPolicy = ""
	s.running = false
	s.activitySeen = true
	s.async = asyncQuestions{}
	s.queue = nil
	s.writable = false
	s.joining = false
	s.awaitLoad = true
	clear(s.approvals)
	clear(s.desktop)
	s.plan = nil
	s.partial = nil
	s.issueTurn, s.issue = "", nil
}

func (s *Session) observe(ev Message) (notification string) {
	var p struct {
		ThreadId, TurnId, Command, Reason, Cwd, Kind, ItemId, Delta string
		ThreadSettings                                              struct{ ServiceTier, ApprovalPolicy json.RawMessage }
		Item                                                        struct{ ID, Type, Delivery string }
		RequestId                                                   json.RawMessage
		Turn                                                        struct {
			ID, Status string
			Error      *TurnError
		}
		Error                              *TurnError
		WillRetry                          bool
		AvailableDecisions                 []any
		GrantRoot                          string
		NetworkApprovalContext             *networkTarget
		Permissions, AdditionalPermissions json.RawMessage
		EnvironmentId                      string
		Plan                               []PlanStep
		Questions                          []Question
	}
	if json.Unmarshal(ev.Params, &p) != nil || p.ThreadId != s.id {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.touched = time.Now()
	key := string(ev.ID)
	if key == "null" {
		return
	}
	if key != "" && (s.writable || s.joining) && p.ThreadId != "" {
		// Correlate requests that require the original device without sending
		// their fields (including secret prompts) to any browser.
		switch ev.Method {
		case "item/fileChange/requestApproval", "item/tool/requestUserInput", "item/commandExecution/requestApproval", "item/permissions/requestApproval", "mcpServer/elicitation/request", "execCommandApproval", "applyPatchApproval":
			// A join can replay a pending request without replaying turn/started.
			if p.TurnId != "" && p.TurnId != s.finished {
				s.running, s.activitySeen = true, true
			}
			if s.desktop == nil {
				s.desktop = map[string]string{}
			}
			s.desktop[key] = p.TurnId
			delete(s.approvals, key)
			defer func() {
				if _, ok := s.approvals[key]; ok {
					delete(s.desktop, key)
				}
			}()
		}
	}
	s.invalidate()
	if s.issue != nil && s.issue.Retrying && p.TurnId == s.issueTurn {
		switch ev.Method {
		case "item/agentMessage/delta", "item/started", "item/completed":
			s.issueTurn, s.issue = "", nil
		}
	}
	switch ev.Method {
	case "error":
		if p.TurnId != "" && p.Error != nil && p.TurnId != s.finished {
			p.Error.Retrying = p.WillRetry
			s.issueTurn, s.issue = p.TurnId, p.Error
		}
	case "thread/settings/updated":
		if (s.writable || s.joining) && len(p.ThreadSettings.ApprovalPolicy) > 0 {
			s.approvalPolicy = reportedPolicy(p.ThreadSettings.ApprovalPolicy)
		}
		if (s.writable || s.joining) && len(p.ThreadSettings.ServiceTier) > 0 {
			s.speed, s.speedObserved = speedOf(p.ThreadSettings.ServiceTier), true
		}
	case "thread/status/changed":
		var state struct{ Status struct{ Type string } }
		if json.Unmarshal(ev.Params, &state) == nil && state.Status.Type != "" {
			s.running, s.activitySeen = state.Status.Type == "active", true
		}
	case "turn/started":
		s.lastOutcome = ""
		s.running, s.activitySeen = true, true
		s.issueTurn, s.issue = "", nil
		s.async.reset(p.Turn.ID)
		s.async.scanned = true
	case "turn/plan/updated":
		s.plan = p.Plan
		s.planTurn = p.TurnId
	case "thread/closed":
		s.detach()
	case "item/agentMessage/delta":
		if s.partial == nil {
			s.partial = map[string]string{}
		}
		if len(s.partial[p.ItemId]) < 1<<20 {
			s.partial[p.ItemId] += p.Delta
		}
	case "item/started", "item/completed":
		if ev.Method == "item/completed" {
			delete(s.partial, p.Item.ID)
		}
		if (s.writable || s.joining) && p.TurnId != "" && (p.Item.Delivery == "async" || p.Item.Type == "userMessage") {
			var msg struct{ Item Item }
			if json.Unmarshal(ev.Params, &msg) == nil {
				s.async.reset(p.TurnId)
				n := len(s.async.pending)
				s.async.add(msg.Item)
				if len(s.async.pending) > n {
					return "question"
				}
				if n > 0 && len(s.async.pending)+len(s.approvals)+len(s.desktop) == 0 {
					return "clear"
				}
			}
		}

	case "item/fileChange/requestApproval":
		if (!s.writable && !s.joining) || len(ev.ID) == 0 || p.TurnId == "" || p.ItemId == "" || p.GrantRoot != "" {
			return
		}
		decisions, alternative, ok := parseAvailableDecisions(p.AvailableDecisions, []string{"accept", "acceptForSession", "decline"})
		if !ok {
			return
		}
		s.approvals[string(ev.ID)] = Approval{Type: "file", Alternative: alternative, AvailableDecisions: decisions, Key: RandomKey(), Reason: p.Reason, request: ev.ID, turn: p.TurnId, item: p.ItemId}
	case "mcpServer/elicitation/request":
		if (!s.writable && !s.joining) || key == "" || key == "null" || p.TurnId == "" {
			return
		}
		if q, ok := mcpForm(ev, p.TurnId); ok {
			s.approvals[key] = q
		}
	case "item/tool/requestUserInput":
		s.requestInput(ev, p.TurnId, p.Questions)
	case "item/permissions/requestApproval":
		if (!s.writable && !s.joining) || key == "" || key == "null" || p.TurnId == "" || p.ItemId == "" || p.EnvironmentId != "" || s.allowed == nil || !s.allowed(s.id, p.Cwd) {
			return
		}
		detail := permissionDetails(p.Permissions, p.Cwd)
		if detail == "" {
			return
		}
		s.approvals[key] = Approval{Type: "permission", Alternative: "decline", AvailableDecisions: []string{"accept", "acceptForSession", "decline"}, Key: RandomKey(), Command: detail, Reason: p.Reason, Cwd: p.Cwd, request: ev.ID, turn: p.TurnId, permissions: p.Permissions}
	case "item/commandExecution/requestApproval":
		kind, target := "command", ""
		switch p.Kind {
		case "", "command":
		case "humanCommand":
			kind = "checkpoint"
		case "writeStdin":
			kind = "stdin"
		default:
			return
		}
		if p.EnvironmentId != "" && p.EnvironmentId != "local" || (len(p.AdditionalPermissions) > 0 && string(p.AdditionalPermissions) != "null") {
			return
		}
		if p.NetworkApprovalContext != nil {
			target = p.NetworkApprovalContext.display()
			if kind != "command" || target == "" {
				return
			}
			kind = "network"
			if p.Command == "" {
				p.Command = target
			}
		}
		if key == "null" || strings.TrimSpace(p.Command) == "" || !safeText(strings.NewReplacer("\n", "", "\t", "").Replace(p.Command)) {
			return
		}
		if (!s.writable && !s.joining) || len(ev.ID) == 0 || p.Command == "" || p.TurnId == "" {
			return
		}
		decisions, alternative, ok := parseAvailableDecisions(p.AvailableDecisions, []string{"accept", "decline"})
		if !ok {
			return
		}
		s.approvals[string(ev.ID)] = Approval{Type: kind, Target: target, Alternative: alternative, AvailableDecisions: decisions, Key: RandomKey(), Command: p.Command, Reason: p.Reason, Cwd: p.Cwd, request: ev.ID, turn: p.TurnId}
	case "serverRequest/resolved":
		delete(s.approvals, string(p.RequestId))
		delete(s.desktop, string(p.RequestId))
	case "turn/completed":
		s.lastOutcome = p.Turn.Status
		s.running, s.activitySeen = false, true
		s.finished = p.Turn.ID
		if p.Turn.Status == "failed" {
			if p.Turn.Error != nil {
				s.issueTurn, s.issue = p.Turn.ID, p.Turn.Error
			} else if s.issueTurn == p.Turn.ID && s.issue != nil && s.issue.Retrying {
				s.issue = nil
			}
		} else if s.issueTurn == p.Turn.ID {
			s.issueTurn, s.issue = "", nil
		}
		if p.Turn.Status == "interrupted" || p.Turn.Status == "failed" {
			s.async = asyncQuestions{}
		}
		if len(s.queue) > 0 {
			go s.advanceQueue(p.Turn.ID)
		}
		s.partial = nil
		for k, turn := range s.desktop {
			if turn == p.Turn.ID {
				delete(s.desktop, k)
			}
		}
		for k, a := range s.approvals {
			if a.turn == p.Turn.ID {
				delete(s.approvals, k)
			}
		}
	}
	return
}
func (s *Session) Snapshot(ctx context.Context) (State, error) {
	s.mu.Lock()
	rev := s.revision
	s.mu.Unlock()
	b, err := s.client.Call(ctx, "thread/read", M{"threadId": s.id, "includeTurns": true})
	if err != nil {
		return State{}, err
	}
	var reply struct {
		Thread struct {
			ID, Name, Model, Cwd, ModelProvider string
			ApprovalPolicy                      json.RawMessage
			Status                              struct{ Type string }
			Turns                               []Turn
		}
	}
	if err = json.Unmarshal(b, &reply); err != nil {
		return State{}, err
	}
	t := reply.Thread
	if s.id != t.ID || (s.allowed != nil && !s.allowed(t.ID, t.Cwd)) {
		return State{}, errors.New("unexpected thread")
	}
	for i := range t.Turns {
		items := []Item{}
		for _, it := range t.Turns[i].Items {
			if it.Label != "" {
				items = append(items, it)
				continue
			}
			switch it.Type {
			case "userMessage", "agentMessage", "commandExecution", "fileChange", "plan":
				items = append(items, it)
			}
		}
		t.Turns[i].Items = items
	}
	d := State{Revision: rev, ID: t.ID, Name: t.Name, Model: t.Model, ApprovalPolicy: reportedPolicy(t.ApprovalPolicy), Project: filepath.Base(t.Cwd), Turns: t.Turns, Host: s.host, Lab: s.lab, Approvals: []Approval{}}
	d.source(t.ModelProvider, t.Status.Type)
	return s.decorate(d)
}

func (s *Session) decorate(d State) (State, error) {
	d.Name = attachmentTitle(d.Name)
	for _, turn := range d.Turns {
		for i := range turn.Items {
			turn.Items[i].markImage(turn.ID)
		}
	}
	if s.lab {
		d.Project = "ThreadKite"
		d.Name = "验证会话接续"
		d.Model = "模拟中转"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d.Writable = s.writable
	d.Speed = s.speed
	if d.ApprovalPolicy == "" && s.approvalPolicy != "" {
		d.ApprovalPolicy = s.approvalPolicy
	}
	if len(d.Turns) > 0 {
		last := &d.Turns[len(d.Turns)-1]
		if last.ID == s.issueTurn && (last.Status == "inProgress" || last.Status == "failed" && last.Error == nil) {
			last.Error = s.issue
		}
		if last.ID == s.planTurn {
			d.Plan = s.plan
		}
		if last.Status == "inProgress" {
			for key, txt := range s.partial {
				seen := false
				for i := range last.Items {
					if last.Items[i].ID == key {
						seen = true
						if len(last.Items[i].Text) < len(txt) {
							last.Items[i].Text = txt
						}
					}
				}
				if !seen {
					last.Items = append(last.Items, Item{Type: "agentMessage", ID: key, Text: txt})
				}
			}
		}
	}
	if !s.writable {
		return d, nil
	}
	if len(d.Turns) > 0 {
		last := d.Turns[len(d.Turns)-1]
		if last.ID != "" && (last.Status == "inProgress" || last.Status == "completed") {
			if d.Revision == s.revision || s.async.turn == "" {
				s.async.reset(last.ID)
			}
			if s.async.turn == last.ID {
				for _, it := range last.Items {
					s.async.add(it)
				}
				if !s.async.scanned && last.Status == "inProgress" {
					s.async.scanned = true
					if len(d.Turns) == 1 && d.Before != "" && s.client != nil {
						go s.recoverQuestions(last.ID, d.Before)
					}
				}
				d.AsyncInput = s.async.form()
			}
		}
	}
	d.Desktop = len(s.desktop)
	for _, a := range s.approvals {
		if a.Type == "file" {
			a.Command = a.patch(d)
		}
		d.Approvals = append(d.Approvals, a)
	}
	slices.SortFunc(d.Approvals, func(a, b Approval) int { return strings.Compare(a.Key, b.Key) })
	return d, nil
}

var ErrStale = errors.New("state has changed")

func (s *Session) Act(ctx context.Context, a Action) error {
	return s.ActFor(ctx, a, QueueAccess{}, nil)
}

func (s *Session) ActFor(ctx context.Context, a Action, actor QueueAccess, active func(string) bool) error {
	s.write.Lock()
	defer s.write.Unlock()
	s.mu.Lock()
	writable := s.writable
	s.touched = time.Now()
	s.mu.Unlock()
	if s.operations == nil {
		s.operations = &nonceLog{}
	}
	if !writable || !s.operations.take(s.id, a.Nonce) {
		return ErrStale
	}
	if a.Speed != "" && a.Kind != "speed" {
		return ErrStale
	}
	if !actor.Owner && (a.Kind == "acceptForSession" || a.Kind == "acceptAll" || a.Kind == "declineAll" || a.ApprovalPolicy != "") {
		return ErrStale
	}
	switch a.Kind {
	case "speed":
		return s.setSpeed(ctx, a.Speed)
	case "asyncAnswer":
		return s.answerAsync(ctx, a)
	case "queue", "remove", "first", "edit", "queueStart":
		return s.changeQueue(ctx, a, actor, active)
	case "acceptAll", "declineAll":
		if len(a.Batch) == 0 {
			return ErrStale
		}
		seen := make(map[string]struct{}, len(a.Batch))
		for _, entry := range a.Batch {
			if entry.Key == "" {
				return ErrStale
			}
			if _, dup := seen[entry.Key]; dup {
				return ErrStale
			}
			seen[entry.Key] = struct{}{}
		}
		var view State
		if a.Kind == "acceptAll" {
			s.mu.Lock()
			matched := 0
			for _, q := range s.approvals {
				if _, ok := seen[q.Key]; ok && q.Type != "input" && q.Type != "mcp" {
					matched++
				}
			}
			s.mu.Unlock()
			if matched != len(a.Batch) {
				return ErrStale
			}
			var e error
			view, e = s.Mobile(ctx)
			if e != nil {
				return e
			}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if a.Kind == "acceptAll" && (!s.writable || !view.Writable || len(view.Turns) == 0) {
			return ErrStale
		}
		lastTurn := ""
		if len(view.Turns) > 0 {
			lastTurn = view.Turns[len(view.Turns)-1].ID
		}
		byKey := make(map[string]struct {
			id string
			q  Approval
		}, len(s.approvals))
		for k, q := range s.approvals {
			byKey[q.Key] = struct {
				id string
				q  Approval
			}{id: k, q: q}
		}
		type planned struct {
			id       string
			q        Approval
			reply    M
			decision string
		}
		plan := make([]planned, 0, len(a.Batch))
		for _, entry := range a.Batch {
			found, ok := byKey[entry.Key]
			if !ok {
				return ErrStale
			}
			q := found.q
			if q.Type == "input" || q.Type == "mcp" {
				return ErrStale
			}
			if a.Kind == "acceptAll" {
				if q.turn != lastTurn || !q.supportsDecision("accept") {
					return ErrStale
				}
				if q.Type == "permission" {
					reply, e := q.permissionReply(Action{Kind: "accept", Patch: entry.Patch})
					if e != nil {
						return e
					}
					plan = append(plan, planned{id: found.id, q: q, reply: reply})
					continue
				}
				if q.Type == "file" && (entry.Patch == "" || entry.Patch != q.patch(view)) {
					return ErrStale
				}
				plan = append(plan, planned{id: found.id, q: q, decision: "accept"})
			} else {
				if q.Type == "permission" {
					reply, e := q.permissionReply(Action{Kind: "decline"})
					if e != nil {
						return e
					}
					plan = append(plan, planned{id: found.id, q: q, reply: reply})
					continue
				}
				if q.Alternative != "decline" && q.Alternative != "cancel" {
					return ErrStale
				}
				plan = append(plan, planned{id: found.id, q: q, decision: q.Alternative})
			}
		}
		for _, item := range plan {
			delete(s.approvals, item.id)
			var err error
			if item.reply != nil {
				err = s.client.reply(item.q.request, item.reply)
			} else {
				err = s.client.Decide(item.q.request, item.decision)
			}
			if err != nil {
				return err
			}
		}
		return nil
	case "accept", "acceptForSession", "decline", "cancel", "answer":
		var view State
		if a.Kind == "accept" || a.Kind == "acceptForSession" {
			s.mu.Lock()
			pending := false
			for _, q := range s.approvals {
				if q.Key == a.Key && q.Type != "input" && q.Type != "mcp" {
					pending = true
				}
			}
			s.mu.Unlock()
			if !pending {
				return ErrStale
			}
			var e error
			view, e = s.Mobile(ctx)
			if e != nil {
				return e
			}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		for k, q := range s.approvals {
			if q.Key != a.Key {
				continue
			}
			if q.Type == "mcp" {
				result, e := q.mcpReply(a)
				if e != nil {
					return e
				}
				delete(s.approvals, k)
				return s.client.reply(q.request, result)
			}
			if q.Type == "input" {
				if a.Kind != "answer" {
					return ErrStale
				}
				result, e := answers(q.Questions, a.Answers)
				if e != nil {
					return e
				}
				delete(s.approvals, k)
				return s.client.reply(q.request, result)
			}
			approving := a.Kind == "accept" || a.Kind == "acceptForSession"
			if approving && (!s.writable || len(view.Turns) == 0 || view.Turns[len(view.Turns)-1].ID != q.turn || !view.Writable) {
				return ErrStale
			}
			if approving && !q.supportsDecision(a.Kind) {
				return ErrStale
			}
			if q.Type == "permission" {
				result, e := q.permissionReply(a)
				if e != nil {
					return e
				}
				delete(s.approvals, k)
				return s.client.reply(q.request, result)
			}
			if approving && q.Type == "file" && (a.Patch == "" || a.Patch != q.patch(view)) {
				return ErrStale
			}
			if approving || a.Kind == q.Alternative {
				delete(s.approvals, k)
				return s.client.Decide(q.request, a.Kind)
			}
		}
		return ErrStale
	case "send", "interrupt", "rename":
		d, err := s.Mobile(ctx)
		if err != nil {
			return err
		}
		if !d.Writable || len(d.Turns) == 0 {
			return ErrStale
		}
		last := d.Turns[len(d.Turns)-1]
		if a.Turn != last.ID || (a.SteerOnly && last.Status != "inProgress") {
			return ErrStale
		}
		if a.Kind == "rename" {
			name := strings.TrimSpace(a.Text)
			if name == "" || len([]rune(name)) > 100 || !safeText(name) || s.lab {
				return ErrStale
			}
			_, err = s.client.Call(ctx, "thread/name/set", M{"threadId": s.id, "name": name})
			return err
		}
		if len(d.Approvals) > 0 || d.Desktop > 0 {
			return ErrStale
		}
		args := M{"threadId": s.id}
		method := "turn/start"
		if a.Kind == "interrupt" {
			if last.Status != "inProgress" {
				return ErrStale
			}
			method = "turn/interrupt"
			args["turnId"] = last.ID
		} else {
			if (a.Text == "" && a.Image == "") || len(a.Text) > 32000 {
				return fmt.Errorf("invalid input")
			}
			args["input"] = Text(a.Text)
			if err := a.attach(args); err != nil {
				return err
			}
			if last.Status != "inProgress" {
				if err := a.options(args); err != nil {
					return err
				}
			}
			if last.Status == "inProgress" {
				method = "turn/steer"
				args["expectedTurnId"] = last.ID
			}
		}
		_, err = s.client.Call(ctx, method, args)
		if err == nil && method == "turn/start" && a.ApprovalPolicy != "" {
			s.mu.Lock()
			s.approvalPolicy = a.ApprovalPolicy
			s.mu.Unlock()
		}
		return err
	}
	return errors.New("unknown operation")
}

func (a Action) attach(args M) error {
	input := Text(a.Text)
	if a.Text == "" {
		input = nil
	}
	for _, path := range a.LocalImages {
		input = append(input, M{"type": "localImage", "path": path})
	}
	if a.Image != "" {
		if len(a.Image) > 2400000 || (!strings.HasPrefix(a.Image, "data:image/png;base64,") && !strings.HasPrefix(a.Image, "data:image/jpeg;base64,")) {
			return ErrStale
		}
		input = append(input, M{"type": "image", "url": a.Image})
	}
	args["input"] = input
	return nil
}
