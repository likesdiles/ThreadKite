// Package bridge authorizes every operation against an enrolled device and
// the exact local project set (or pinned thread) selected by the operator.
package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"threadline/internal/antigravity"
	"threadline/internal/buildinfo"
	"threadline/internal/codex"
	"threadline/internal/link"
	"threadline/internal/preview"
	"threadline/internal/relay"
	"threadline/internal/workspace"
	"time"
)

type inventoryKey struct{}
type Project struct {
	Terminal    bool             `json:"terminal"`
	Projectless bool             `json:"projectless,omitempty"`
	OwnerOnly   bool             `json:"ownerOnly,omitempty"`
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Space       *codex.Workspace `json:"-"`
	Tools       *workspace.Tools `json:"-"`
}
type App struct {
	Unfiled      *Project
	Gravity      antigravity.Local
	desktopQueue promptQueues
	Peers        *link.Peers
	Energy       func() string
	uploads      workspace.Uploads
	images       imageTransfers
	previews     previewCache
	packages     sync.Map
	APK          []byte
	APKHash      string
	Remote       bool
	owners       sync.Map
	Origin       string
	Store        *link.Store
	Push         *link.Notifier
	Space        *codex.Workspace
	Preview      *preview.Hub
	Tools        *workspace.Tools
	Projects     []Project
	SyncProjects bool
	projectMu    sync.RWMutex
	withOwners   []Project
}

func (a *App) MaintainUploads(ctx context.Context) { a.uploads.Maintain(ctx) }

func (a *App) Handler(static http.Handler) http.Handler {
	control := a.Store.Handler(a.Origin, static, a.Process)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if name, _, e := net.SplitHostPort(host); e == nil {
			host = name
		}
		if a.Preview.Domain != "" && strings.HasSuffix(host, "."+a.Preview.Domain) {
			a.Preview.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/.threadline/tls" {
			if a.Preview.Allowed(r.URL.Query().Get("domain")) {
				w.WriteHeader(200)
			} else {
				w.WriteHeader(403)
			}
			return
		}
		if a.Remote {
			var peers []relay.Peer
			if raw := r.Header.Get(relay.InventoryHeader); raw != "" && len(raw) < 32768 && json.Unmarshal([]byte(raw), &peers) == nil {
				r = r.WithContext(context.WithValue(r.Context(), inventoryKey{}, peers))
			}
		}
		control.ServeHTTP(w, r)
	})
}

type request struct {
	Files                               []string
	Offset, Size                        int64
	Data                                []byte
	ToolIndex, InputIndex               *int
	Thumbnail                           bool
	Pinned                              []string
	Cursor, Turn, Tag, Stamp            string
	ProjectID                           string
	Thread, Name, ID, Path, Input, Mode string
	Revision                            uint64
	Action                              codex.Action
	Routes                              preview.Routes
	Subscription                        json.RawMessage
	TestID                              string
	Nonce                               string
	Enabled                             *bool
}

// Serialize thumbnail reads across devices to bound peak decode memory.
var thumbnailSlot = make(chan struct{}, 1)

// Only fixed, path-free labels cross the encrypted link on image failures.
func imageResult(image workspace.Image, err error) (any, error) {
	if err == nil {
		return image, nil
	}
	issue := "unreadable"
	switch err {
	case errBusy:
		issue = "busy"
	case workspace.ErrRestricted:
		issue = "restricted"
	case workspace.ErrImageType:
		issue = "format"
	case workspace.ErrImageSize:
		issue = "size"
	case workspace.ErrImageChanged:
		issue = "changed"
	}
	return codex.M{"issue": issue}, nil
}

func (a *App) Process(ctx context.Context, d link.Device, op string, raw json.RawMessage) (any, error) {
	var p request
	if json.Unmarshal(raw, &p) != nil {
		return nil, errors.New("invalid body")
	}
	owner := d.Role == "owner"
	operator := owner || d.Role == "operator"
	actor := codex.QueueAccess{}
	if operator {
		actor = codex.QueueAccess{Device: d.ID, Owner: owner}
	}
	space := a.Space
	if op == "peer.offer" {
		if !owner || a.Peers == nil || a.Store == nil {
			return nil, link.Denied
		}
		return a.Peers.Answer(ctx, a.Store, d, p.Input, a.Process)
	}
	if strings.HasPrefix(op, "channels.") {
		if !owner || space == nil || space.Lab || a.Push == nil {
			return nil, link.Denied
		}
		return a.Push.Channels(ctx, d, op, raw)
	}
	tools := a.Tools
	previewOwner := d.ID
	selected := ""
	projects := a.catalog(owner)
	if op == "release.check" || op == "release.android" {
		if !owner || space == nil || space.Lab {
			return nil, link.Denied
		}
		if op == "release.android" {
			return buildinfo.LatestAndroid(ctx)
		}
		return buildinfo.Latest(ctx)
	}
	if op == "codex.compatibility" {
		if !owner || space == nil || space.Client == nil {
			return nil, link.Denied
		}
		return space.Client.Compatibility(ctx), nil
	}
	if op == "connection.health" {
		if !owner || space == nil || space.Client == nil {
			return nil, link.Denied
		}
		health := codex.M{"agent": buildinfo.Version, "releases": buildinfo.ReleasePage(), "shared": space.Shared, "control": space.Control, "relay": a.Remote,
			"journal": a.Push != nil && a.Push.Native.Persistent()}
		if len(a.APK) != 0 && a.APKHash != "" {
			health["android"] = buildinfo.Android
			if buildinfo.AndroidSigner != "" {
				health["androidSigner"] = buildinfo.AndroidSigner
				health["androidSHA256"] = a.APKHash
				health["androidBytes"] = len(a.APK)
				if notes := buildinfo.AndroidChanges(buildinfo.Android); notes != "" {
					health["androidChanges"] = notes
				}
			}
		}
		if a.Energy != nil {
			health["energy"] = a.Energy()
		}
		check, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var rows []codex.Summary
		var err error
		if len(projects) == 0 {
			rows, err = space.List(check)
		} else {
			catalog := map[*codex.Workspace]string{}
			for _, entry := range projects {
				catalog[entry.Space] = entry.ID
			}
			rows, err = space.CatalogStatus(check, catalog)
		}
		health["reachable"] = err == nil
		if err == nil {
			joined, external, active := 0, 0, 0
			for _, r := range rows {
				if r.Joined {
					joined++
				}
				if r.External {
					external++
				}
				if r.Status.Type == "active" {
					active++
				}
			}
			health["joined"], health["external"], health["active"] = joined, external, active
		}
		return health, nil
	}
	if op == "android.chunk" {
		var q struct {
			Offset int
			Hash   string
		}
		if !owner || a.APKHash == "" || json.Unmarshal(raw, &q) != nil || q.Hash != a.APKHash || q.Offset < 0 || q.Offset >= len(a.APK) {
			return nil, link.Denied
		}
		return a.APK[q.Offset:min(len(a.APK), q.Offset+192*1024)], nil
	}
	if op == "android.download" {
		if !owner || len(a.APK) == 0 {
			return nil, link.Denied
		}
		return a.APK, nil
	}
	if op == "native.wait" || op == "native.test" {
		if a.Push == nil {
			return nil, link.Denied
		}
		if op == "native.wait" && owner {
			a.Push.ReceiveNotices(d, raw)
		}
		result, err := a.Push.Native.Wait(ctx, d, op, raw, func() link.NoticeAccess {
			return a.noticeAccess(d)
		}, func(project, thread, kind string) bool {
			if kind == "agApproval" {
				for _, g := range a.Gravity.Grants() {
					if g.Device == d.ID && g.Reference() == thread {
						return a.canReview(g) && a.Gravity.ReviewPending(g)
					}
				}
				return false
			}
			if project == "" {
				return space != nil && space.PendingNotice(thread, kind)
			}
			for _, p := range projects {
				if p.ID == project && (!p.OwnerOnly || owner) {
					return p.Space.PendingNotice(thread, kind)
				}
			}
			return false
		}, func(project, thread string) bool {
			if project == "" {
				return space != nil && space.NoticeReady(thread)
			}
			for _, p := range projects {
				if p.ID == project && (!p.OwnerOnly || owner) && p.Space != nil {
					return p.Space.NoticeReady(thread)
				}
			}
			return false
		})
		if err == nil && op == "native.wait" {
			var req struct{ Counts bool }
			if json.Unmarshal(raw, &req) == nil && req.Counts {
				b := result.(link.Batch)
				if len(projects) == 0 && space != nil {
					b.Running, b.Pending = space.NoticeCounts()
				}
				for _, project := range a.catalog(owner) {
					if project.Space == nil || project.OwnerOnly && !owner {
						continue
					}
					active, pending := project.Space.NoticeCounts()
					b.Running += active
					b.Pending += pending
				}
				result = b
			}
		}
		return result, err
	}
	if op == "antigravity.usage" && owner && a.Store != nil && a.Store.Active(d.ID) && len(a.desktopThreads(d, projects)) > 0 {
		return a.Gravity.Usage(d.ID), nil
	}
	if op == "antigravity.list" && owner && a.Store != nil && a.Store.Active(d.ID) {
		return a.desktopThreads(d, projects), nil
	}
	if op == "catalog" && owner && a.SyncProjects {
		return projectInfoList(projects, owner), nil
	}
	if len(projects) > 0 {
		if op == "overview" && p.ProjectID == "" {
			catalog := make(map[*codex.Workspace]string, len(projects))
			for _, entry := range projects {
				catalog[entry.Space] = entry.ID
			}
			return a.Space.Overview(ctx, catalog, p.Pinned, operator, p.Stamp)
		}
		var target *codex.Workspace
		if op == "home" && p.Thread != "" {
			var err error
			if owner && a.Unfiled != nil && a.Unfiled.Space.Includes(p.Thread) {
				target = a.Unfiled.Space
			} else {
				target, err = a.Space.ProjectForThread(ctx, p.Thread)
			}
			if err != nil {
				return nil, err
			}
		}
		for _, entry := range projects {
			if target != nil && entry.Space != target {
				continue
			}
			if target == nil && p.ProjectID != entry.ID {
				if op != "home" || p.ProjectID != "" || codex.Root(entry.Space.Root) != entry.Space.Root {
					continue
				}
			}
			space, tools, selected = entry.Space, entry.Tools, entry.ID
			previewOwner += ":" + selected
			break
		}
		if selected == "" || codex.Root(space.Root) != space.Root {
			return nil, codex.ErrStale
		}
	} else if p.ProjectID != "" {
		return nil, codex.ErrStale
	}
	if space != nil && space.Projectless != nil {
		// No project tools or task creation. Check membership even for a
		// cached session, before passing a command to the official service.
		if !owner {
			return nil, link.Denied
		}
		switch op {
		case "home", "list", "operation.receipt", "codex.account", "codex.usage", "codex.usage.alerts",
			"push.status", "push.active", "push.test", "subscribe", "machines", "devices", "audit",
			"invite", "member.add", "member.revoke", "revoke":
		case "models":
			if p.Thread != "" && !space.Includes(p.Thread) {
				return nil, link.Denied
			}
		case "snapshot", "timeline", "history", "retry", "thread.restore", "action", "file.download", "tool.output", "image", "image.chunk", "image.release":
			if !space.Includes(p.Thread) {
				return nil, link.Denied
			}
		default:
			return nil, link.Denied
		}
	}
	if strings.HasPrefix(op, "antigravity.") {
		return a.desktop(ctx, d, op, p, raw, space, tools, selected)
	}
	if op == "operation.receipt" {
		if !operator || space == nil || !space.Control || a.Store == nil {
			return nil, link.Denied
		}
		return a.Store.Receipt(d.ID, selected, p.Nonce)
	}
	if (op == "start" || op == "action") && (p.Action.Kind == "send" || p.Action.Kind == "queue") {
		if !operator || space == nil || !space.Control || a.Store == nil {
			return nil, link.Denied
		}
		return a.Store.TrackOperation(d.ID, selected, p.Action.Nonce, op, raw, func() (any, error) {
			// A lost HTTP response must not cancel the bounded RPC after it
			// was accepted locally. The caller will only look up the nonce.
			opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer cancel()
			return a.dispatch(opCtx, d, op, raw, p, space, tools, selected, previewOwner, actor, projects)
		})
	}
	return a.dispatch(ctx, d, op, raw, p, space, tools, selected, previewOwner, actor, projects)
}

func (a *App) dispatch(ctx context.Context, d link.Device, op string, raw json.RawMessage, p request, space *codex.Workspace, tools *workspace.Tools, selected, previewOwner string, actor codex.QueueAccess, projects []Project) (any, error) {
	owner := d.Role == "owner"
	operator := owner || d.Role == "operator"
	scope := workspace.TransferScope{Device: d.ID, Project: tools, Thread: p.Thread}
	if op == "tool.output" {
		if !owner || space == nil || space.Lab {
			return nil, link.Denied
		}
		return space.ToolOutput(ctx, p.Thread, p.Turn, p.ID)
	}
	if op == "file.download" {
		if !owner || tools == nil || space == nil || space.Lab || tools.Root != space.Root ||
			(tools.Root == "" && space.Projectless == nil && space.Only == "") ||
			(len(projects) == 0 && codex.Root(tools.Root) != tools.Root) {
			return nil, link.Denied
		}
		if ref, desktop := strings.CutPrefix(p.Thread, "desktop:"); desktop {
			if tools.Root == "" || a.Store == nil || !a.Store.Active(d.ID) || !a.Gravity.CanReadFiles(d.ID, tools.Root, ref) {
				return nil, link.Denied
			}
			return tools.Download(p.Path, p.Offset, p.Stamp, 0)
		}
		local := true
		if filepath.IsAbs(p.Path) {
			rel, err := filepath.Rel(tools.Root, p.Path)
			local = err == nil && filepath.IsLocal(rel)
		}
		if tools.Root != "" && local && !strings.Contains("/"+filepath.ToSlash(p.Path), "/.local/packages/") {
			return tools.Download(p.Path, p.Offset, p.Stamp, 0)
		}
		// Only reuse the original message check for subsequent chunks of
		// the same transfer. Group membership is checked on every request.
		type grant struct {
			Scope            workspace.TransferScope
			Path, Turn, Item string
			Root             string
			At               int64
			Until            time.Time
		}
		v, _ := a.packages.Load(d.ID)
		g, _ := v.(grant)
		if p.Offset == 0 || g.Scope != scope || g.Path != p.Path || g.Turn != p.Turn || g.Item != p.ID || time.Now().After(g.Until) {
			root, at, err := space.LinkedFile(ctx, p.Thread, p.Turn, p.ID, p.Path)
			if err != nil {
				return nil, link.Denied
			}
			g = grant{scope, p.Path, p.Turn, p.ID, root, at, time.Now().Add(5 * time.Minute)}
			a.packages.Store(d.ID, g)
		}
		if codex.Root(g.Root) != g.Root {
			return nil, link.Denied
		}
		return (&workspace.Tools{Root: g.Root}).Download(p.Path, p.Offset, p.Stamp, g.At)
	}
	if strings.HasPrefix(op, "upload.") || len(p.Files) > 0 {
		if !owner || !space.Control || tools == nil || tools.Root == "" || tools.Root != space.Root {
			return nil, link.Denied
		}
		if id, ok := strings.CutPrefix(p.Thread, "desktop:"); ok && (!strings.HasPrefix(op, "upload.") || space.Lab || space.Only != "" || !a.Gravity.CanAttach(d.ID, space.Root, id)) {
			return nil, link.Denied
		}
		switch op {
		case "upload.begin":
			return a.uploads.Begin(scope, p.Name, p.Size)
		case "upload.status":
			return a.uploads.Status(scope, p.ID, p.Name, p.Size)
		case "upload.chunk":
			return a.uploads.Append(scope, p.ID, p.Offset, p.Data, p.Files...)
		case "upload.cancel":
			a.uploads.Cancel(scope, p.ID)
			return true, nil
		case "start", "action":
			if p.Action.Kind != "send" || (op == "start") != (p.Thread == "") {
				return nil, link.Denied
			}
			files, err := a.uploads.Take(scope, p.Files)
			if err != nil {
				return nil, err
			}
			var paths []string
			for _, f := range files {
				paths = append(paths, f.Path)
				if f.Image {
					p.Action.LocalImages = append(p.Action.LocalImages, f.Path)
				}
			}
			b, _ := json.Marshal(paths)
			p.Action.Text = strings.TrimSpace(p.Action.Text + "\n\n" + codex.AttachmentMarker + "\n" + string(b))
		default:
			return nil, link.Denied
		}
	}
	switch op {
	case "home":
		apk := ""
		if owner {
			apk = a.APKHash
		}
		folder := filepath.Base(space.Root)
		for _, entry := range projects {
			if entry.ID == selected {
				folder = entry.Name
			}
		}
		if space.Lab || (space.Root == "" && space.Projectless == nil) {
			folder = "ThreadKite"
		}
		var peer any
		if owner && a.Peers != nil {
			peer = codex.M{"stun": a.Peers.STUN}
		}
		home := codex.M{"imageChunks": true, "peer": peer, "android": apk, "shared": space.Shared, "folder": folder, "device": d, "host": space.Host, "thread": space.Initial, "lab": space.Lab, "project": space.Root != "", "control": operator && space.Control, "push": a.Push.Public, "public": owner && a.Preview.Domain != "", "terminal": owner && tools.Terminal, "projects": projectInfoList(projects, owner), "projectId": selected, "syncProjects": owner && a.SyncProjects}
		if threads := a.desktopThreads(d, projects); len(threads) > 0 {
			home["antigravity"] = threads
		}
		return home, nil
	case "list":
		list, e := space.List(ctx)
		if !operator {
			for i := range list {
				list[i].Pending = 0
				list[i].Questions = 0
				list[i].Joined = false
			}
		}
		return list, e
	case "snapshot", "timeline":
		// Existing tabs also get a bounded latest page during an agent update.
		return space.Timeline(ctx, p.Thread, p.Revision, p.Stamp, actor)
	case "history":
		if p.Mode == "page" && p.ID == "" {
			return space.PreviousPage(ctx, p.Thread, p.Cursor)
		}
		return space.History(ctx, p.Thread, p.Cursor, p.ID, p.Turn, p.Tag)
	case "image", "image.chunk", "image.release":
		return a.image(ctx, d, space, tools, p, op)
	}
	if !owner {
		if !operator {
			return nil, link.Denied
		}
		switch op {
		case "push.active", "push.status", "push.test", "subscribe", "models", "retry", "start", "action":
		default:
			return nil, link.Denied
		}
	}
	switch op {
	case "machines":
		peers, _ := ctx.Value(inventoryKey{}).([]relay.Peer)
		return peers, nil
	case "audit":
		return a.Store.Audit()
	case "devices":
		return a.Store.Devices()
	case "invite":
		if p.Mode != "owner" && p.Mode != "reader" && p.Mode != "operator" {
			return nil, link.Denied
		}
		t, e := a.Store.Invite(p.Name, p.Mode)
		return a.Origin + "/#" + t, e
	case "member.add":
		t, e := a.Store.AddDevice(p.ID)
		return a.Origin + "/#" + t, e
	case "member.revoke":
		ids, e := a.Store.RevokeMember(d, p.ID)
		if e != nil {
			return nil, e
		}
		for _, id := range ids {
			a.release(id)
		}
		return len(ids), nil
	case "revoke":
		if p.ID == "" || p.ID == d.ID {
			return nil, link.Denied
		}
		if e := a.Store.Revoke(p.ID); e != nil {
			return nil, e
		}
		a.release(p.ID)
		return true, nil
	case "push.active":
		return a.Push.HasSubscription(d.ID), nil
	case "push.status":
		return a.Push.Matches(d.ID, p.Subscription), nil
	case "push.test":
		return a.Push.Test(ctx, d.ID, p.Subscription, p.TestID), nil
	case "subscribe":
		return true, a.Push.Subscribe(d.ID, p.Subscription)
	case "codex.account":
		return space.Client.AccountMode(ctx), nil
	case "codex.usage", "codex.usage.alerts":
		if !owner || a.Space == nil || a.Space.Lab || a.Space.Usage == nil || a.Store == nil {
			return nil, link.Denied
		}
		if op == "codex.usage.alerts" {
			if p.Enabled == nil || (*p.Enabled && a.Space.Client.AccountMode(ctx) != codex.AccountChatGPT) {
				return nil, codex.ErrStale
			}
			if err := a.Store.SetQuotaAlerts(d.ID, *p.Enabled); err != nil {
				return nil, err
			}
			if !*p.Enabled && a.Push != nil {
				a.Push.Native.ClearQuota(d.ID)
			}
			a.Space.Usage.Changed()
			return *p.Enabled, nil
		}
		return codex.M{"usage": a.Space.Usage.Read(ctx), "alerts": a.Store.QuotaAlerts(d.ID)}, nil
	case "models":
		models, err := space.Models(ctx, p.Thread)
		if err == nil && p.Thread == "" && p.Mode == "speed" {
			return codex.M{"models": models, "speed": space.NewThreadSpeed(ctx)}, nil
		}
		return models, err
	case "retry":
		return true, space.Retry(ctx, p.Thread)
	case "thread.restore":
		return true, space.Restore(ctx, p.Thread)
	case "start":
		if !owner && p.Action.ApprovalPolicy != "" {
			return nil, link.Denied
		}
		return space.New(ctx, p.Action)
	case "action":
		if !owner && (p.Action.Kind == "acceptForSession" || p.Action.Kind == "acceptAll" || p.Action.Kind == "declineAll" || p.Action.ApprovalPolicy != "") {
			return nil, link.Denied
		}
		s, e := space.Open(ctx, p.Thread)
		if e != nil {
			return nil, e
		}
		if p.Action.Kind == "queue" {
			defer a.checkOwner(d.ID)
		}
		active := a.Store.Active
		if space.Projectless != nil {
			// Deferred prompts must stop when the desktop removes the conversation.
			id := p.Thread
			active = func(device string) bool { return a.Store.Active(device) && space.Includes(id) }
		}
		return true, s.ActFor(ctx, p.Action, actor, active)
	case "preview.asset":
		if !owner || a.Preview == nil {
			return nil, link.Denied
		}
		return a.Preview.Asset(ctx, previewOwner, p.ID, p.Path)
	case "ports":
		ports, views := a.Preview.ListFor(ctx, previewOwner, tools.Root)
		return codex.M{"ports": ports, "views": views}, nil
	case "open":
		defer a.checkOwner(d.ID)
		return a.Preview.OpenFor(ctx, previewOwner, tools.Root, p.Routes)
	case "reopen":
		return a.Preview.Relaunch(previewOwner, p.ID)
	case "close":
		return a.Preview.Revoke(previewOwner, p.ID), nil
	}
	if tools.Root == "" {
		return nil, link.Denied
	}
	switch op {
	case "files":
		return tools.Files(p.Path)
	case "files.search":
		return tools.SearchFiles(ctx, p.Input, 20)
	case "git":
		return tools.Git(ctx)
	case "git.summary":
		return tools.GitSummary(ctx)
	case "git.file":
		return tools.GitFile(ctx, p.Path)
	case "shell":
		if p.Mode == "stop" {
			tools.Close(d.ID)
			return "", nil
		}
		if p.Mode == "start" {
			defer a.checkOwner(d.ID)
		}
		return tools.Shell(d.ID, p.Mode, p.Input)
	}
	return nil, link.Denied
}
