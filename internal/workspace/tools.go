// Package workspace provides owner-only tools. A PTY is an explicit grant of
// the local account's full shell, never a project-directory sandbox.
package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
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

const maxGitDiffBytes = 256 << 10

type GitFileSummary struct {
	Path      string `json:"path"`
	OldPath   string `json:"oldPath,omitempty"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary"`
}

type GitSummary struct {
	RepoPrefix string           `json:"repoPrefix"`
	Files      []GitFileSummary `json:"files"`
}

type GitFileDiff struct {
	RepoPrefix string `json:"repoPrefix"`
	Path       string `json:"path"`
	Diff       string `json:"diff"`
	Truncated  bool   `json:"truncated"`
	Binary     bool   `json:"binary"`
}

func (t *Tools) gitDir() (string, string, error) {
	if t.Root == "" {
		return "", "", invalid
	}
	dir := t.Root
	if _, e := os.Lstat(filepath.Join(dir, ".git")); e != nil {
		// A desktop workspace can be a container with one visible repository.
		// Don't guess between repositories or traverse links to another tree.
		if !os.IsNotExist(e) {
			return "", "", invalid
		}
		children, err := os.ReadDir(t.Root)
		if err != nil {
			return "", "", invalid
		}
		dir = ""
		for _, c := range children {
			if !c.IsDir() || !safe(c.Name()) {
				continue
			}
			sub := filepath.Join(t.Root, c.Name())
			if info, err := os.Lstat(filepath.Join(sub, ".git")); err == nil && info.IsDir() {
				if dir != "" {
					return "", "", invalid
				}
				dir = sub
			}
		}
		if dir == "" {
			return "", "", invalid
		}
		return dir, filepath.Base(dir), nil
	}
	return dir, "", nil
}

func safeGitPath(path string) (string, error) {
	path = filepath.ToSlash(path)
	if path == "" || path == "." || strings.HasSuffix(path, "/") || strings.ContainsAny(path, "\r\n\x00") {
		return "", ErrRestricted
	}
	if !filepath.IsLocal(path) || strings.Contains(path, "\\") || (strings.Contains(path, ":") && filepath.Separator != '/') {
		return "", ErrRestricted
	}
	for _, s := range strings.Split(path, "/") {
		if s == "" || !safe(s) {
			return "", ErrRestricted
		}
	}
	return path, nil
}

func checkNoSymlink(root *os.Root, path string) error {
	part := ""
	for _, segment := range strings.Split(path, "/") {
		part = filepath.Join(part, segment)
		info, err := root.Lstat(part)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return invalid
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return ErrRestricted
		}
	}
	return nil
}

func trimUTF8Prefix(b []byte, limit int) []byte {
	if len(b) <= limit {
		return b
	}
	b = b[:limit]
	// Only the last rune can straddle the limit. Do not repeatedly
	// rescan a large binary blob containing invalid UTF-8.
	start := len(b) - 1
	for start > 0 && len(b)-start < utf8.UTFMax && !utf8.RuneStart(b[start]) {
		start--
	}
	if start >= 0 && !utf8.FullRune(b[start:]) {
		b = b[:start]
	}
	return b
}

func runGitLimited(ctx context.Context, dir string, limit int64, args ...string) ([]byte, bool, error) {
	c := exec.CommandContext(ctx, "git", append([]string{"--no-pager", "--literal-pathspecs", "-c", "core.fsmonitor=false"}, args...)...)
	c.Dir = dir
	p, e := c.StdoutPipe()
	if e != nil {
		return nil, false, e
	}
	if e = c.Start(); e != nil {
		return nil, false, e
	}
	b, _ := io.ReadAll(io.LimitReader(p, limit+1))
	p.Close()
	err := c.Wait()
	truncated := int64(len(b)) > limit
	if truncated {
		b = trimUTF8Prefix(b, int(limit))
	}
	return b, truncated, err
}

func normalizeGitStatus(xy string) string {
	if xy == "??" {
		return "U"
	}
	if xy == "!!" {
		return ""
	}
	x, y := xy[0], xy[1]
	switch {
	case x == 'R' || y == 'R':
		return "R"
	case x == 'C' || y == 'C':
		return "A"
	case x == 'A' || y == 'A':
		return "A"
	case x == 'D' || y == 'D':
		return "D"
	case x == 'M' || y == 'M' || x == 'T' || y == 'T' || x == 'U' || y == 'U':
		return "M"
	default:
		return "M"
	}
}

func isBinaryBytes(b []byte) bool {
	if bytes.IndexByte(b, 0) >= 0 {
		return true
	}
	if !utf8.Valid(b) {
		return true
	}
	return false
}

func countLines(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	n := bytes.Count(b, []byte{'\n'})
	if b[len(b)-1] != '\n' {
		n++
	}
	return n
}

func (t *Tools) GitSummary(ctx context.Context) (GitSummary, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	dir, prefix, err := t.gitDir()
	if err != nil {
		return GitSummary{}, err
	}
	statusOut, _, err := runGitLimited(ctx, dir, 4<<20, "status", "--porcelain=v1", "-z", "-uall")
	if err != nil {
		return GitSummary{}, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return GitSummary{}, err
	}
	defer root.Close()

	byPath := map[string]*GitFileSummary{}
	tokens := bytes.Split(statusOut, []byte{0})
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if len(tok) < 4 || tok[2] != ' ' {
			continue
		}
		xy := string(tok[:2])
		rawPath := string(tok[3:])
		var oldPath string
		if xy[0] == 'R' || xy[0] == 'C' || xy[1] == 'R' || xy[1] == 'C' {
			if i+1 < len(tokens) {
				i++
				oldPath = string(tokens[i])
			}
		}
		status := normalizeGitStatus(xy)
		if status == "" {
			continue
		}
		cleanPath, err := safeGitPath(rawPath)
		if err != nil {
			continue
		}
		if err := checkNoSymlink(root, cleanPath); err != nil {
			continue
		}
		entry := &GitFileSummary{
			Path:   cleanPath,
			Status: status,
		}
		if oldPath != "" {
			if cleanOld, err := safeGitPath(oldPath); err == nil {
				entry.OldPath = cleanOld
			}
		}
		if status == "U" {
			if info, e := root.Lstat(cleanPath); e != nil || !info.Mode().IsRegular() {
				continue
			}
			if f, err := root.Open(cleanPath); err == nil {
				info, stErr := f.Stat()
				if stErr == nil && info.Mode().IsRegular() {
					data, _ := io.ReadAll(io.LimitReader(f, maxGitDiffBytes+1))
					trunc := len(data) > maxGitDiffBytes
					if trunc {
						data = trimUTF8Prefix(data, maxGitDiffBytes)
					}
					if isBinaryBytes(data) {
						entry.Binary = true
					} else {
						entry.Additions = countLines(data)
					}
				}
				f.Close()
			}
		}
		byPath[cleanPath] = entry
	}

	numstatOut, _, numErr := runGitLimited(ctx, dir, 4<<20, "diff", "--no-ext-diff", "--no-textconv", "--numstat", "-z", "-M", "HEAD", "--", ".")
	if numErr != nil && len(numstatOut) == 0 {
		numstatOut, _, _ = runGitLimited(ctx, dir, 4<<20, "diff", "--no-ext-diff", "--no-textconv", "--numstat", "-z", "-M", "--cached", "--", ".")
	}
	numTokens := bytes.Split(numstatOut, []byte{0})
	for i := 0; i < len(numTokens); i++ {
		tok := numTokens[i]
		if len(tok) == 0 {
			continue
		}
		parts := bytes.SplitN(tok, []byte{'\t'}, 3)
		if len(parts) != 3 {
			continue
		}
		addStr, delStr, pathPart := string(parts[0]), string(parts[1]), string(parts[2])
		var rawPath string
		if pathPart == "" {
			// Rename entry in -z format: <add>\t<del>\t\0<old>\0<new>\0
			if i+2 < len(numTokens) {
				rawPath = string(numTokens[i+2])
				i += 2
			} else {
				continue
			}
		} else {
			rawPath = pathPart
		}
		cleanPath, err := safeGitPath(rawPath)
		if err != nil {
			continue
		}
		entry, ok := byPath[cleanPath]
		if !ok {
			if err := checkNoSymlink(root, cleanPath); err != nil {
				continue
			}
			entry = &GitFileSummary{Path: cleanPath, Status: "M"}
			byPath[cleanPath] = entry
		}
		if addStr == "-" && delStr == "-" {
			entry.Binary = true
		} else {
			if n, err := strconv.Atoi(addStr); err == nil {
				entry.Additions = n
			}
			if n, err := strconv.Atoi(delStr); err == nil {
				entry.Deletions = n
			}
		}
	}

	files := make([]GitFileSummary, 0, len(byPath))
	for _, entry := range byPath {
		files = append(files, *entry)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return GitSummary{RepoPrefix: prefix, Files: files}, nil
}

func (t *Tools) GitFile(ctx context.Context, path string) (GitFileDiff, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	cleanPath, err := safeGitPath(path)
	if err != nil {
		return GitFileDiff{}, err
	}
	dir, prefix, err := t.gitDir()
	if err != nil {
		return GitFileDiff{}, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return GitFileDiff{}, err
	}
	defer root.Close()
	if err := checkNoSymlink(root, cleanPath); err != nil {
		return GitFileDiff{}, err
	}

	// A literal directory pathspec can still recursively select a whole
	// tree. Require a single file, including for deleted directories.
	if info, statErr := root.Lstat(cleanPath); statErr == nil {
		if !info.Mode().IsRegular() {
			return GitFileDiff{}, ErrRestricted
		}
	} else if !os.IsNotExist(statErr) {
		return GitFileDiff{}, invalid
	} else if kind, _, _ := runGitLimited(ctx, dir, 32, "cat-file", "-t", "HEAD:"+cleanPath); string(kind) == "tree\n" {
		return GitFileDiff{}, ErrRestricted
	}

	out, truncated, diffErr := runGitLimited(ctx, dir, maxGitDiffBytes, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "HEAD", "--", cleanPath)
	if diffErr != nil && len(out) == 0 {
		out, truncated, _ = runGitLimited(ctx, dir, maxGitDiffBytes, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--cached", "--", cleanPath)
	}
	if len(out) > 0 {
		diffText := string(out)
		binary := strings.Contains(diffText, "Binary files ") && !strings.Contains(diffText, "\n@@ ")
		return GitFileDiff{
			RepoPrefix: prefix,
			Path:       cleanPath,
			Diff:       diffText,
			Truncated:  truncated,
			Binary:     binary,
		}, nil
	}

	// Only synthesize an untracked preview if the path is not tracked in git.
	if _, _, lsErr := runGitLimited(ctx, dir, 4096, "ls-files", "--error-unmatch", "--", cleanPath); lsErr == nil {
		return GitFileDiff{RepoPrefix: prefix, Path: cleanPath}, nil
	}

	// Untracked file preview for new files not yet in git index/HEAD.
	f, err := root.Open(cleanPath)
	if err != nil {
		if os.IsNotExist(err) {
			return GitFileDiff{RepoPrefix: prefix, Path: cleanPath}, nil
		}
		return GitFileDiff{}, invalid
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return GitFileDiff{}, invalid
	}
	data, err := io.ReadAll(io.LimitReader(f, maxGitDiffBytes+1))
	if err != nil {
		return GitFileDiff{}, err
	}
	fileTruncated := len(data) > maxGitDiffBytes
	if fileTruncated {
		data = trimUTF8Prefix(data, maxGitDiffBytes)
	}
	if isBinaryBytes(data) {
		return GitFileDiff{RepoPrefix: prefix, Path: cleanPath, Binary: true}, nil
	}

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n", cleanPath, cleanPath, cleanPath)
	text := string(data)
	if text != "" {
		lines := strings.Split(text, "\n")
		hasTrailingNewline := strings.HasSuffix(text, "\n")
		if hasTrailingNewline {
			lines = lines[:len(lines)-1]
		}
		fmt.Fprintf(&buf, "@@ -0,0 +1,%d @@\n", len(lines))
		for _, line := range lines {
			buf.WriteByte('+')
			buf.WriteString(line)
			buf.WriteByte('\n')
		}
		if !hasTrailingNewline && !fileTruncated {
			buf.WriteString("\\ No newline at end of file\n")
		}
	}
	diffBytes := buf.Bytes()
	if len(diffBytes) > maxGitDiffBytes {
		diffBytes = trimUTF8Prefix(diffBytes, maxGitDiffBytes)
		fileTruncated = true
	}
	return GitFileDiff{
		RepoPrefix: prefix,
		Path:       cleanPath,
		Diff:       string(diffBytes),
		Truncated:  fileTruncated,
	}, nil
}

func (t *Tools) Git(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	dir, _, err := t.gitDir()
	if err != nil {
		return "", err
	}
	var result string
	for _, args := range [][]string{{"status", "--short"}, {"diff", "--no-ext-diff", "--no-textconv", "HEAD", "--", "."}} {
		c := exec.CommandContext(ctx, "git", append([]string{"--no-pager", "--literal-pathspecs", "-c", "core.fsmonitor=false"}, args...)...)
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
