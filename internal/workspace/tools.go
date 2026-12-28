// Package workspace provides owner-only tools. A PTY is an explicit grant of
// the local account's full shell, never a project-directory sandbox.
package workspace

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type Tools struct {
	Root     string
	Terminal bool
	mu       sync.Mutex
	shells   map[string]*shell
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
