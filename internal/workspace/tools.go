// Package workspace provides owner-only tools. A PTY is an explicit grant of
// the local account's full shell, never a project-directory sandbox.
package workspace

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxIndexedFiles = 5000
	maxSearchLimit  = 20
	fileCacheTTL    = 10 * time.Second
	fileWalkTimeout = 2 * time.Second
)

var errWalkStop = errors.New("walk stop")

type Tools struct {
	Root          string
	Terminal      bool
	mu            sync.Mutex
	shells        map[string]*shell
	fileCache     []string
	fileCacheAt   time.Time
	fileCacheRoot string
}

var invalid = errors.New("unavailable")

type Entry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
}

func safe(name string) bool {
	name = strings.ToLower(name)
	return !strings.HasPrefix(name, ".") && name != "node_modules" && !strings.HasSuffix(name, ".pem") && !strings.HasSuffix(name, ".key") && name != "dist"
}
func (t *Tools) openFile(path string, allowLocal bool) (*os.File, error) {
	if path == "" {
		path = "."
	}
	path = filepath.ToSlash(path)
	if !filepath.IsLocal(path) || strings.Contains(path, "\\") || strings.Contains(path, ":") && filepath.Separator != '/' {
		return nil, ErrRestricted
	}
	if path != "." {
		for _, s := range strings.Split(path, "/") {
			// Only a verified imageView or dated package link can cross one .local
			// directory. File browsing and ordinary links never opt in.
			if allowLocal && s == ".local" {
				allowLocal = false
				continue
			}
			if !safe(s) {
				return nil, ErrRestricted
			}
		}
	}
	root, e := os.OpenRoot(t.Root)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	if path != "." {
		part := ""
		for _, segment := range strings.Split(path, "/") {
			part = filepath.Join(part, segment)
			info, err := root.Lstat(part)
			if err != nil {
				return nil, invalid
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, ErrRestricted
			}
		}
	}
	info, e := root.Stat(path)
	if e != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
		return nil, invalid
	}
	return root.Open(path)
}
func (t *Tools) Files(path string) (any, error) {
	f, e := t.openFile(path, false)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if info.IsDir() {
		entries, _ := f.ReadDir(1000)
		out := []Entry{}
		for _, d := range entries {
			if safe(d.Name()) && d.Type()&os.ModeSymlink == 0 {
				out = append(out, Entry{d.Name(), d.IsDir()})
			}
		}
		return out, nil
	}
	data, e := io.ReadAll(io.LimitReader(f, 256<<10))
	if e != nil || !utf8.Valid(data) {
		return nil, invalid
	}
	return string(data), nil
}

func (t *Tools) indexFiles(ctx context.Context) ([]string, error) {
	if t.Root == "" {
		return nil, invalid
	}
	t.mu.Lock()
	if t.fileCacheRoot == t.Root && !t.fileCacheAt.IsZero() && time.Since(t.fileCacheAt) < fileCacheTTL {
		cached := t.fileCache
		t.mu.Unlock()
		return cached, nil
	}
	t.mu.Unlock()

	rootDir := t.Root
	if eval, err := filepath.EvalSymlinks(t.Root); err == nil {
		rootDir = eval
	}
	walkCtx, cancel := context.WithTimeout(ctx, fileWalkTimeout)
	defer cancel()

	files := make([]string, 0, 256)
	err := filepath.WalkDir(rootDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if p == rootDir {
				return walkErr
			}
			return nil
		}
		if p == rootDir {
			return nil
		}
		if walkCtx.Err() != nil {
			return errWalkStop
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		name := d.Name()
		if !safe(name) || (d.IsDir() && strings.EqualFold(name, "__pycache__")) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, relErr := filepath.Rel(rootDir, p)
		if relErr != nil {
			return nil
		}
		files = append(files, filepath.ToSlash(rel))
		if len(files) >= maxIndexedFiles {
			return errWalkStop
		}
		return nil
	})
	if err != nil && !errors.Is(err, errWalkStop) {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	t.mu.Lock()
	t.fileCache = files
	t.fileCacheAt = time.Now()
	t.fileCacheRoot = t.Root
	t.mu.Unlock()
	return files, nil
}

func isSubsequence(needle, haystack string) bool {
	if needle == "" {
		return true
	}
	ni := 0
	for i := 0; i < len(haystack) && ni < len(needle); i++ {
		if haystack[i] == needle[ni] {
			ni++
		}
	}
	return ni == len(needle)
}

func fileMatchRank(p, query string) (int, bool) {
	lower := strings.ToLower(p)
	base := path.Base(lower)
	switch {
	case lower == query:
		return 0, true
	case base == query:
		return 1, true
	case strings.HasPrefix(base, query):
		return 2, true
	case strings.HasPrefix(lower, query):
		return 3, true
	case strings.Contains(base, query):
		return 4, true
	case strings.Contains(lower, query):
		return 5, true
	case isSubsequence(query, lower):
		return 6, true
	default:
		return 0, false
	}
}

func (t *Tools) SearchFiles(ctx context.Context, query string, limit int) ([]string, error) {
	if limit <= 0 || limit > maxSearchLimit {
		limit = maxSearchLimit
	}
	files, err := t.indexFiles(ctx)
	if err != nil {
		return nil, err
	}
	q := strings.TrimSpace(strings.ToLower(query))
	if len(q) > 256 {
		q = q[:256]
	}
	if q == "" {
		if len(files) > limit {
			out := make([]string, limit)
			copy(out, files[:limit])
			return out, nil
		}
		out := make([]string, len(files))
		copy(out, files)
		return out, nil
	}
	type scored struct {
		path string
		rank int
	}
	matches := make([]scored, 0, min(len(files), limit*2))
	for _, f := range files {
		if rank, ok := fileMatchRank(f, q); ok {
			matches = append(matches, scored{path: f, rank: rank})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].rank != matches[j].rank {
			return matches[i].rank < matches[j].rank
		}
		if len(matches[i].path) != len(matches[j].path) {
			return len(matches[i].path) < len(matches[j].path)
		}
		return matches[i].path < matches[j].path
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	out := make([]string, len(matches))
	for i, m := range matches {
		out[i] = m.path
	}
	return out, nil
}
func (t *Tools) Git(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	dir := t.Root
	var result string
	if _, e := os.Lstat(filepath.Join(dir, ".git")); e != nil {
		// A desktop workspace can be a container with one visible repository.
		// Don't guess between repositories or traverse links to another tree.
		if !os.IsNotExist(e) {
			return "", invalid
		}
		children, err := os.ReadDir(t.Root)
		if err != nil {
			return "", invalid
		}
		dir = ""
		for _, c := range children {
			if !c.IsDir() || !safe(c.Name()) {
				continue
			}
			sub := filepath.Join(t.Root, c.Name())
			if info, err := os.Lstat(filepath.Join(sub, ".git")); err == nil && info.IsDir() {
				if dir != "" {
					return "", invalid
				}
				dir = sub
			}
		}
		if dir == "" {
			return "", invalid
		}
	}
	for _, args := range [][]string{{"status", "--short"}, {"diff", "--no-ext-diff", "--no-textconv", "HEAD", "--", "."}} {
		c := exec.CommandContext(ctx, "git", append([]string{"--no-pager", "-c", "core.fsmonitor=false"}, args...)...)
		c.Dir = dir
		p, e := c.StdoutPipe()
		if e != nil {
			return "", e
		}
		if e = c.Start(); e != nil {
			return "", e
		}
		b, _ := io.ReadAll(io.LimitReader(p, 256<<10))
		p.Close()
		if e = c.Wait(); e != nil && len(b) == 0 && result == "" {
			return "", e
		}
		result += string(b)
	}
	if dir != t.Root && result != "" {
		result = filepath.Base(dir) + "/\n" + result
	}
	return result, nil
}

type shell struct {
	f      io.ReadWriteCloser
	buf    string
	mu     sync.Mutex
	last   time.Time
	closed bool
}

var ansi = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]")

func (s *shell) read() {
	defer func() { s.mu.Lock(); s.closed = true; s.mu.Unlock(); s.f.Close() }()
	b := make([]byte, 8192)
	for {
		n, e := s.f.Read(b)
		if n > 0 {
			s.mu.Lock()
			s.buf += string(b[:n])
			if len(s.buf) > 65536 {
				s.buf = s.buf[len(s.buf)-65536:]
			}
			s.mu.Unlock()
		}
		if e != nil {
			return
		}
	}
}
func (t *Tools) Shell(id, op, input string) (string, error) {
	if !t.Terminal || id == "" || len(input) > 4096 || (op != "start" && op != "write" && op != "read") {
		return "", invalid
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.shells == nil {
		t.shells = map[string]*shell{}
	}
	s := t.shells[id]
	if s == nil {
		if op != "start" {
			return "", invalid
		}
		f, e := startTerminal(t.Root)
		if e != nil {
			return "", e
		}
		s = &shell{f: f}
		t.shells[id] = s
		go s.read()
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for range ticker.C {
				t.mu.Lock()
				end := t.shells[id] != s
				if !end && time.Since(s.last) > 10*time.Minute {
					delete(t.shells, id)
					s.f.Close()
					end = true
				}
				t.mu.Unlock()
				if end {
					return
				}
			}
		}()
	}
	if op == "start" || op == "write" {
		s.last = time.Now()
	}
	if op == "write" {
		// A full stdin buffer must not block revocation or the idle timer.
		t.mu.Unlock()
		_, e := io.WriteString(s.f, input)
		t.mu.Lock()
		if t.shells[id] != s {
			return "", invalid
		}
		if e != nil {
			return "", e
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		delete(t.shells, id)
		return "", invalid
	}
	return ansi.ReplaceAllString(s.buf, ""), nil
}
func (t *Tools) Close(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for key, s := range t.shells {
		if id == "" || key == id {
			s.f.Close()
			delete(t.shells, key)
		}
	}
}
