package workspace

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"threadline/internal/platform"
	"time"
	"unicode"
)

const (
	ChunkSize   = 512 << 10
	MaxUpload   = 512 << 20
	MaxDownload = 2 << 30
	MaxBatch    = 1 << 30
	MaxFiles    = 8
)

// Only references issued by this agent may turn into local image inputs.
// Never interpret a device-provided path as an upload destination.
type TransferScope struct {
	Device, Thread string
	Project        *Tools
}
type LocalFile struct {
	Path  string
	Image bool
}
type upload struct {
	scope         TransferScope
	dir, path     string
	file          *os.File
	expected      os.FileInfo
	written, size int64
	timer         *time.Timer
	touched       time.Time
}
type Uploads struct {
	mu       sync.Mutex
	pending  map[string]*upload
	base     string
	reserved int64
	count    int
}

func (u *Uploads) prepare() error {
	if u.base != "" {
		return nil
	}
	base, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(base) {
		return invalid
	}
	base = filepath.Join(base, "ThreadlineAttachments")
	if err = os.MkdirAll(base, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(base)
	if err != nil || !info.IsDir() || !platform.Private(base, info) {
		return ErrRestricted
	}
	u.base = base
	u.pending = make(map[string]*upload)
	return nil
}

// Recover committed files after restart. Pending entries reserve the whole
// declared size even before their first byte reaches disk. Never recurse
// through links or remove an unexpected directory tree.
func (u *Uploads) reconcile(now time.Time) error {
	if err := u.prepare(); err != nil {
		return err
	}
	entries, err := os.ReadDir(u.base)
	if err != nil {
		return err
	}
	active := map[string]bool{}
	var total int64
	count := 0
	for _, e := range u.pending {
		active[e.dir] = true
		total += e.size
		count++
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "file-") {
			continue
		}
		dir := filepath.Join(u.base, e.Name())
		if active[dir] {
			continue
		}
		st, err := e.Info()
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !platform.Private(dir, st) {
			return ErrRestricted
		}
		parts, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		last := st.ModTime()
		var size int64
		regular := true
		for _, part := range parts {
			f, err := part.Info()
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if !f.Mode().IsRegular() {
				regular = false
				continue
			}
			if f.ModTime().After(last) {
				last = f.ModTime()
			}
			size += f.Size()
		}
		if regular && len(parts) <= 1 && now.Sub(last) >= 24*time.Hour {
			if len(parts) == 1 {
				_ = os.Remove(filepath.Join(dir, parts[0].Name()))
			}
			if err := os.Remove(dir); err == nil || os.IsNotExist(err) {
				continue
			}
		}
		total += size
		count++
	}
	u.count = count
	u.reserved = total
	return nil
}

func (u *Uploads) Maintain(ctx context.Context) {
	tick := time.NewTicker(15 * time.Minute)
	defer tick.Stop()
	for {
		u.mu.Lock()
		_ = u.reconcile(time.Now())
		u.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (u *Uploads) Begin(scope TransferScope, name string, size int64) (string, error) {
	if name == "" || len(name) > 220 || filepath.Base(name) != name || strings.HasPrefix(name, ".") ||
		strings.ContainsAny(name, "\\/:") || strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 ||
		size < 0 || size > MaxUpload || scope.Device == "" || scope.Project == nil || len(scope.Thread) > 512 {
		return "", ErrRestricted
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if err := u.reconcile(time.Now()); err != nil {
		return "", err
	}
	if len(u.pending) >= 32 || u.count >= 512 || u.reserved+size > 2<<30 {
		return "", invalid
	}
	dir, err := os.MkdirTemp(u.base, "file-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		os.Remove(dir)
		return "", err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		os.RemoveAll(dir)
		return "", err
	}
	id := rand.Text()
	entry := &upload{scope: scope, path: path, dir: dir, file: f, expected: info, size: size}
	u.pending[id] = entry
	u.reserved += size
	u.count++
	entry.touched = time.Now()
	entry.timer = time.AfterFunc(15*time.Minute, func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		if u.pending[id] != entry {
			return
		}
		if left := 15*time.Minute - time.Since(entry.touched); left > 0 {
			entry.timer.Reset(left)
		} else {
			u.remove(id)
		}
	})
	return id, nil
}

// Status only describes a live, unconsumed upload owned by this exact scope.
func (u *Uploads) Status(scope TransferScope, id, name string, size int64) (int64, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	e := u.pending[id]
	if e == nil || e.scope != scope || e.size != size || filepath.Base(e.path) != name {
		return 0, ErrRestricted
	}
	info, err := os.Lstat(e.path)
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(e.expected, info) || info.Size() != e.written {
		return 0, ErrRestricted
	}
	return e.written, nil
}

func (u *Uploads) Append(scope TransferScope, id string, offset int64, data []byte, completed ...string) (int64, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	e := u.pending[id]
	if e == nil || e.scope != scope || offset != e.written || len(data) == 0 || len(data) > ChunkSize || offset+int64(len(data)) > e.size {
		return 0, ErrRestricted
	}
	// The last file of a slow batch must not expire earlier attachments.
	if len(completed) >= MaxFiles {
		return 0, ErrRestricted
	}
	for _, previous := range completed {
		if item := u.pending[previous]; item == nil || item.scope != scope || item.written != item.size {
			return 0, ErrRestricted
		}
	}
	n, err := e.file.Write(data)
	e.written += int64(n)
	e.touched = time.Now()
	if err != nil {
		u.remove(id)
		return 0, err
	}
	for _, previous := range completed {
		u.pending[previous].touched = e.touched
	}
	return e.written, nil
}

func (u *Uploads) remove(id string) {
	e := u.pending[id]
	delete(u.pending, id)
	e.timer.Stop()
	e.file.Close()
	u.reserved -= e.size
	u.count--
	os.RemoveAll(e.dir)
}
func (u *Uploads) Cancel(scope TransferScope, id string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if e := u.pending[id]; e != nil && e.scope == scope {
		u.remove(id)
	}
}
func (u *Uploads) Revoke(device string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for id, e := range u.pending {
		if e.scope.Device == device {
			u.remove(id)
		}
	}
}

// Consume the batch as a unit. Files remain available to Codex after the
// browser disconnects. A failed action is never resubmitted automatically.
func (u *Uploads) Take(scope TransferScope, ids []string) ([]LocalFile, error) {
	if len(ids) == 0 || len(ids) > MaxFiles {
		return nil, ErrRestricted
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	seen := make(map[string]bool)
	var total int64
	out := make([]LocalFile, 0, len(ids))
	for _, id := range ids {
		e := u.pending[id]
		if seen[id] || e == nil || e.scope != scope || e.written != e.size {
			return nil, ErrRestricted
		}
		seen[id] = true
		total += e.size
		info, err := os.Lstat(e.path)
		if total > MaxBatch || err != nil || !info.Mode().IsRegular() || !os.SameFile(e.expected, info) || info.Size() != e.size {
			return nil, ErrRestricted
		}
		img := false
		switch strings.ToLower(filepath.Ext(e.path)) {
		case ".jpg", ".jpeg", ".png", ".gif", ".webp":
			f, err := os.Open(e.path)
			if err != nil {
				return nil, err
			}
			var header [512]byte
			n, _ := f.Read(header[:])
			f.Close()
			switch http.DetectContentType(header[:n]) {
			case "image/png", "image/jpeg", "image/gif", "image/webp":
				img = true
			}
		}
		out = append(out, LocalFile{e.path, img})
	}
	for _, id := range ids {
		e := u.pending[id]
		delete(u.pending, id)
		e.timer.Stop()
		e.file.Close()
		now := time.Now()
		_ = os.Chtimes(e.dir, now, now)

	}
	return out, nil
}

type Part struct {
	Data  []byte `json:"data"`
	Size  int64  `json:"size"`
	Stamp string `json:"stamp"`
}

func (t *Tools) Download(path string, offset int64, stamp string, publishedAt int64) (Part, error) {
	if t.Root == "" || path == "" || offset < 0 || strings.Contains(path, "\\") && filepath.Separator == '/' || filepath.Clean(path) != filepath.FromSlash(path) {
		return Part{}, ErrRestricted
	}
	if filepath.IsAbs(path) {
		var err error
		path, err = filepath.Rel(t.Root, path)
		if err != nil {
			return Part{}, ErrRestricted
		}
	}
	// A workspace can contain a nested repository. Only the last two
	// directories may be the package exception. openFile checks its parents.
	if publishedAt > 0 && !strings.HasSuffix("/"+filepath.ToSlash(filepath.Dir(path)), "/.local/packages") {
		return Part{}, ErrRestricted
	}
	f, err := t.openFile(path, publishedAt > 0)
	if err != nil {
		return Part{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || offset > info.Size() || (publishedAt > 0 && info.ModTime().UnixMilli() > publishedAt) {
		return Part{}, ErrRestricted
	}
	if info.Size() > MaxDownload {
		return Part{Size: info.Size()}, nil
	}
	sig := func(s os.FileInfo) string {
		id := platform.FileID(f, s)
		if id == "" {
			return ""
		}
		return fmt.Sprintf("%s-%x-%x", id, s.ModTime().UnixNano(), s.Size())
	}
	version := sig(info)
	if version == "" || (offset != 0 || stamp != "") && stamp != version {
		return Part{}, invalid
	}
	b := make([]byte, min(ChunkSize, info.Size()-offset))
	if _, err = io.ReadFull(io.NewSectionReader(f, offset, int64(len(b))), b); err != nil {
		return Part{}, err
	}
	after, err := f.Stat()
	if err != nil || sig(after) != version {
		return Part{}, invalid
	}
	return Part{b, info.Size(), version}, nil
}
