package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectList(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir)
	child := filepath.Join(dir, "demo")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "projects.json")
	write := func(roots ...string) {
		entries := []projectEntry{}
		for _, root := range roots {
			entries = append(entries, projectEntry{Name: filepath.Base(root), Path: root})
		}
		b, _ := json.Marshal(entries)
		if err := os.WriteFile(file, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, roots := range [][]string{{}, {"/"}, {"relative"}, {dir, dir}, {file}, {child + "/missing"}} {
		write(roots...)
		if _, err := readProjects(file); err == nil {
			t.Fatal("unsafe entry")
		}
	}
	write(dir, child)
	projects, err := readProjects(file)
	if err != nil || len(projects) != 2 || projects[0].ID == projects[1].ID {
		t.Fatal("project identities", err)
	}
	if err := os.Chmod(file, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readProjects(file); err == nil {
		t.Fatal("public project list accepted")
	}
}
