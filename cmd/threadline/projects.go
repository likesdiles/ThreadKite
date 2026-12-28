package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"threadline/internal/platform"
	"time"

	"threadline/internal/bridge"
	"threadline/internal/codex"
)

type projectEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	ID   string `json:"-"`
}

func projectID(root string) string {
	sum := sha256.Sum256([]byte(root))
	return fmt.Sprintf("%x", sum[:16])
}

// Projects are selected on the Mac. Requests from phones carry only an ID.
func readProjects(path string) ([]projectEntry, error) {
	return readProjectList(path, false)
}
func readProjectList(path string, allowEmpty bool) ([]projectEntry, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 || !platform.Private(path, info) {
		return nil, errors.New("use a private project list with permissions 0600")
	}
	if !platform.Owned(path, info) {
		return nil, errors.New("project list must belong to the current user")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []projectEntry
	if json.Unmarshal(data, &entries) != nil || entries == nil || (!allowEmpty && len(entries) < 1) || len(entries) > 256 {
		return nil, errors.New("expected 1 to 256 local projects")
	}
	seen := map[string]bool{}
	for i := range entries {
		p := &entries[i]
		p.Name = strings.TrimSpace(p.Name)
		root := codex.Root(p.Path)
		stat, err := os.Stat(root)
		if err != nil || !stat.IsDir() || filepath.Dir(root) == root || root != filepath.Clean(p.Path) || seen[root] || p.Name == "" || len(p.Name) > 512 {
			return nil, fmt.Errorf("project %d must have a name and unique canonical local directory", i+1)
		}
		seen[root] = true
		p.Path = root
		p.ID = projectID(root)
	}
	return entries, nil
}

// The menu publishes this file atomically. A missing or untrusted snapshot
// revokes the extra folders, while the original project set stays online.
func watchOwnerFolders(ctx context.Context, app *bridge.App, path string) {
	var last os.FileInfo
	update := func() {
		stat, err := os.Lstat(path)
		if err == nil && last != nil && os.SameFile(last, stat) && stat.ModTime() == last.ModTime() && stat.Mode() == last.Mode() {
			return
		}
		if err != nil && last == nil {
			return
		}
		last = stat
		var extra []bridge.LocalFolder
		if entries, e := readProjectList(path, true); e == nil {
			home, _ := os.UserHomeDir()
			for _, p := range entries {
				if p.Path != home {
					extra = append(extra, bridge.LocalFolder{ID: p.ID, Name: p.Name, Path: p.Path})
				}
			}
		}
		app.SetOwnerFolders(extra)
	}
	update()
	go func() {
		changes := projectChanges(ctx, path)
		ticker := time.NewTicker(2 * time.Second)
		if changes != nil {
			ticker.Reset(12 * time.Second)
		}
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				app.SetOwnerFolders(nil)
				return
			case _, ok := <-changes:
				if !ok {
					changes = nil
					ticker.Reset(2 * time.Second)
				}
				update()
			case <-ticker.C:
				update()
			}
		}
	}()
}
