package bridge

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"threadline/internal/codex"
	"threadline/internal/link"
	"threadline/internal/workspace"
	"time"
)

// File chunks are opened and checked again on every request. Only Codex
// outputs that exist entirely as embedded data need a short-lived snapshot.
type imageScope struct {
	device, role, thread, turn, item, project string
	space                                     *codex.Workspace
	tool, input                               int
}

type imageSnapshot struct {
	scope   imageScope
	image   workspace.Image
	timer   *time.Timer
	expires time.Time
}
type imageTransfers struct {
	mu        sync.Mutex
	snapshots map[string]*imageSnapshot
	bytes     int
}

func (s *imageTransfers) removeLocked(token string) {
	if v := s.snapshots[token]; v != nil {
		v.timer.Stop()
		s.bytes -= len(v.image.Data)
		delete(s.snapshots, token)
	}
}

func (s *imageTransfers) start(scope imageScope, im workspace.Image) (workspace.Image, error) {
	im.Size = int64(len(im.Data))
	if im.Size <= workspace.ChunkSize {
		im.Stamp = "single"
		return im, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snapshots == nil {
		s.snapshots = make(map[string]*imageSnapshot)
	}
	// No unbounded pinning on a lost response, even with several paired clients.
	if len(s.snapshots) >= 8 || s.bytes+len(im.Data) > 24<<20 {
		return workspace.Image{}, errBusy
	}
	im.Stamp = "m-" + link.Random(16)
	token := im.Stamp
	v := &imageSnapshot{scope: scope, image: im, expires: time.Now().Add(30 * time.Second)}
	s.snapshots[token] = v
	s.bytes += len(im.Data)
	v.timer = time.AfterFunc(30*time.Second, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if curr := s.snapshots[token]; curr != nil && !time.Now().Before(curr.expires) {
			s.removeLocked(token)
		}
	})
	im.Data = im.Data[:workspace.ChunkSize]
	return im, nil
}

var errBusy = errors.New("image transfers busy")

func (s *imageTransfers) next(scope imageScope, token string, offset int64, release bool) (workspace.Image, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.snapshots[token]
	if v == nil || v.scope != scope || !time.Now().Before(v.expires) {
		return workspace.Image{}, workspace.ErrImageChanged
	}
	if release {
		s.removeLocked(token)
		return workspace.Image{}, nil
	}
	im := v.image
	if offset < 0 || offset >= im.Size || offset%workspace.ChunkSize != 0 {
		return workspace.Image{}, workspace.ErrImageChanged
	}
	v.expires = time.Now().Add(30 * time.Second)
	v.timer.Reset(30 * time.Second)
	im.Offset = offset
	im.Data = im.Data[offset:min(offset+workspace.ChunkSize, im.Size)]
	return im, nil
}

func (a *App) image(ctx context.Context, d link.Device, space *codex.Workspace, tools *workspace.Tools, p request, op string) (any, error) {
	defer a.afterImage()
	owner := d.Role == "owner"
	scope := imageScope{device: d.ID, role: d.Role, thread: p.Thread, turn: p.Turn, item: p.ID, project: p.ProjectID, space: space, tool: -1, input: -1}
	if p.ToolIndex != nil {
		if *p.ToolIndex < 0 || !owner || p.Path != "" || p.InputIndex != nil {
			return nil, link.Denied
		}
		scope.tool = *p.ToolIndex
	}
	if p.InputIndex != nil {
		if *p.InputIndex < 0 || !owner || p.Path != "" {
			return nil, link.Denied
		}
		scope.input = *p.InputIndex
	}
	if p.Path != "" && !owner {
		return nil, link.Denied
	}
	var part *workspace.ImageRange
	if op != "image" {
		if p.Thumbnail || p.Offset < 0 || p.Offset%workspace.ChunkSize != 0 || len(p.Stamp) > 128 || (p.Offset != 0 && p.Stamp == "") {
			return nil, link.Denied
		}
		if strings.HasPrefix(p.Stamp, "m-") {
			if p.Path != "" {
				return nil, link.Denied
			}
			if op == "image.release" {
				_, _ = a.images.next(scope, p.Stamp, 0, true)
				return true, nil
			}
			// Reject expired or unrelated transfers before querying Codex.
			im, err := a.images.next(scope, p.Stamp, p.Offset, false)
			if err != nil {
				return imageResult(workspace.Image{}, err)
			}
			if space.CheckImageThread(ctx, p.Thread) != nil {
				return codex.M{"issue": "record"}, nil
			}
			return imageResult(im, nil)
		}
		if op == "image.release" {
			return nil, link.Denied
		}
		part = &workspace.ImageRange{Offset: p.Offset, Stamp: p.Stamp}
	}
	resultForDevice := imageResult
	if p.Thumbnail {
		select {
		case thumbnailSlot <- struct{}{}:
			defer func() { <-thumbnailSlot }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		resultForDevice = func(im workspace.Image, err error) (any, error) {
			if err == nil {
				im, err = a.previews.thumbnail(im)
			}
			return imageResult(im, err)
		}
	}
	embedded := func(raw string) (any, error) {
		if part != nil && (part.Offset != 0 || part.Stamp != "") {
			return imageResult(workspace.Image{}, workspace.ErrImageChanged)
		}
		im, err := workspace.GeneratedImage(raw)
		if err == nil && part != nil {
			im, err = a.images.start(scope, im)
		}
		return resultForDevice(im, err)
	}
	if p.InputIndex != nil {
		data, path, at, err := space.InputPicture(ctx, p.Thread, p.Turn, p.ID, *p.InputIndex)
		if err != nil {
			return codex.M{"issue": "record"}, nil
		}
		if data != "" {
			return embedded(data)
		}
		return resultForDevice(tools.InputImagePart(path, at, part))
	}
	if p.ToolIndex != nil {
		result, err := space.ToolImage(ctx, p.Thread, p.Turn, p.ID, *p.ToolIndex)
		if err != nil {
			return nil, err
		}
		return embedded(result)
	}
	path := p.Path
	if path == "" {
		result, saved, err := space.GeneratedImage(ctx, p.Thread, p.Turn, p.ID)
		if err != nil {
			return nil, err
		}
		if result != "" {
			return embedded(result)
		}
		path = saved
	}
	if path == "" {
		return nil, codex.ErrStale
	}
	if !owner {
		return nil, link.Denied
	}
	image, err := tools.ImagePart(path, part)
	if !errors.Is(err, workspace.ErrRestricted) {
		return resultForDevice(image, err)
	}
	if p.Path != "" && strings.Contains(filepath.ToSlash(path), "/.local/") && p.ID != "" && p.Turn != "" && tools.Root == space.Root {
		at, err := space.ViewedAt(ctx, p.Thread, p.Turn, p.ID, path)
		if err != nil {
			return codex.M{"issue": "record"}, nil
		}
		return resultForDevice(tools.ViewedImagePart(path, at, part))
	}
	// Prefer the normal project thumbnail path. A projectless or exported
	// image can also be an exact, dated link in an authorized assistant reply.
	if p.Path != "" && p.ID != "" && p.Turn != "" && tools.Root == space.Root && (tools.Root != "" || space.Projectless != nil || space.Only != "") {
		if root, at, e := space.LinkedFile(ctx, p.Thread, p.Turn, p.ID, path); e == nil {
			return resultForDevice((&workspace.Tools{Root: root}).LinkedImagePart(path, at, part))
		}
	}
	root, err := space.ImageDirectory(ctx, p.Thread, path)
	if err != nil {
		return resultForDevice(image, workspace.ErrRestricted)
	}
	return resultForDevice((&workspace.Tools{Root: root}).ImagePart(filepath.Base(path), part))
}
