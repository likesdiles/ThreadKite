package bridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"threadline/internal/codex"
	"threadline/internal/link"
	"threadline/internal/workspace"
)

func TestChunkedImageBoundaries(t *testing.T) {
	root := t.TempDir()
	app := App{Tools: &workspace.Tools{Root: root}, Space: &codex.Workspace{Root: root}}
	data, e := os.ReadFile("../../web/public/icon-512.png")
	if e != nil {
		t.Fatal(e)
	}
	data = append(data, make([]byte, workspace.ChunkSize*2)...)
	file := filepath.Join(root, "pic.png")
	if e = os.WriteFile(file, data, 0600); e != nil {
		t.Fatal(e)
	}
	get := func(role string, offset int, stamp string) (any, error) {
		b, _ := json.Marshal(codex.M{"path": "pic.png", "offset": offset, "stamp": stamp})
		return app.Process(context.Background(), link.Device{Role: role, ID: "d"}, "image.chunk", b)
	}
	var contents []byte
	var stamp string
	for off := 0; off < len(data); off += workspace.ChunkSize {
		v, err := get("owner", off, stamp)
		if err != nil {
			t.Fatal(err)
		}
		im, ok := v.(workspace.Image)
		if !ok || im.MIME != "image/png" || im.Offset != int64(off) || im.Size != int64(len(data)) || len(im.Data) > workspace.ChunkSize || im.Stamp == "" || off > 0 && im.Stamp != stamp {
			t.Fatalf("bad chunk at %d", off)
		}
		stamp = im.Stamp
		contents = append(contents, im.Data...)
	}
	if !bytes.Equal(contents, data) {
		t.Fatal("mismatched file")
	}
	for _, role := range []string{"operator", "reader"} {
		if _, e := get(role, workspace.ChunkSize, stamp); !errors.Is(e, link.Denied) {
			t.Fatal(role, e)
		}
	}
	for _, offset := range []int{-1, 1, workspace.ChunkSize} {
		if _, e := get("owner", offset, ""); e == nil {
			t.Fatalf("unbound range %d", offset)
		}
	}
	if err := os.Rename(file, file+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	if v, e := get("owner", workspace.ChunkSize, stamp); e != nil || v.(codex.M)["issue"] != "changed" {
		t.Fatal("changed image accepted", e)
	}
}

func TestUnknownImageTransferDoesNotConsultCodex(t *testing.T) {
	root := t.TempDir()
	app := App{Tools: &workspace.Tools{Root: root}, Space: &codex.Workspace{Root: root}}
	b, _ := json.Marshal(codex.M{"thread": "topic", "offset": workspace.ChunkSize, "stamp": "m-expired"})
	v, err := app.Process(context.Background(), link.Device{Role: "owner", ID: "d"}, "image.chunk", b)
	if issue, ok := v.(codex.M); err != nil || !ok || issue["issue"] != "changed" {
		t.Fatalf("unknown transfer: %v, %v", v, err)
	}
}

func TestEmbeddedImageIsolation(t *testing.T) {
	var s imageTransfers
	scope := imageScope{role: "owner", project: "a", thread: "topic", item: "first", device: "one"}
	data := make([]byte, workspace.ChunkSize+21)
	data[workspace.ChunkSize] = 42
	im, e := s.start(scope, workspace.Image{MIME: "image/png", Data: data})
	if e != nil || len(im.Data) != workspace.ChunkSize {
		t.Fatal("snapshot", e)
	}
	for _, key := range []string{"device", "role", "project", "thread", "item", "tool", "input", "space"} {
		other := scope
		switch key {
		case "device":
			other.device = "two"
		case "role":
			other.role = "reader"
		case "project":
			other.project = "b"
		case "thread":
			other.thread = "x"
		case "item":
			other.item = "x"
		case "tool":
			other.tool++
		case "input":
			other.input++
		case "space":
			other.space = &codex.Workspace{}
		}
		for _, release := range []bool{false, true} {
			if _, err := s.next(other, im.Stamp, workspace.ChunkSize, release); err == nil {
				t.Fatal("foreign snapshot", key)
			}
		}
	}
	tail, err := s.next(scope, im.Stamp, workspace.ChunkSize, false)
	if err != nil || len(tail.Data) != 21 || tail.Data[0] != 42 {
		t.Fatal(err)
	}
	if _, err := s.next(scope, im.Stamp, 0, true); err != nil || s.bytes != 0 || len(s.snapshots) != 0 {
		t.Fatal("release")
	}
	if _, err := s.next(scope, im.Stamp, 0, false); err == nil {
		t.Fatal("released snapshot accepted")
	}
	im, _ = s.start(scope, workspace.Image{Data: data})
	s.mu.Lock()
	s.snapshots[im.Stamp].expires = time.Now().Add(-time.Second)
	s.mu.Unlock()
	if _, err := s.next(scope, im.Stamp, 0, false); err == nil {
		t.Fatal("stale snapshot")
	}
	s.mu.Lock()
	s.removeLocked(im.Stamp)
	s.mu.Unlock()
}

func TestPrivatePreviewCache(t *testing.T) {
	var c previewCache
	defer c.close()
	data, err := os.ReadFile("../../web/public/icon-512.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.thumbnail(workspace.Image{Data: data, MIME: "image/png"}); err != nil || c.file != nil {
		t.Fatal("unexpected small image cache", err)
	}
	data = append(data, make([]byte, 180<<10)...)
	im, err := c.thumbnail(workspace.Image{Data: data, MIME: "image/png"})
	if err != nil {
		t.Fatal(err)
	}
	if c.file == nil && runtime.GOOS == "windows" {
		return
	}
	if c.file == nil {
		t.Fatal("no anonymous cache")
	}
	if _, e := os.Stat(c.file.Name()); !os.IsNotExist(e) {
		t.Fatal("file still named")
	}
	key := sha256.Sum256(data)
	hit, ok := c.get(key)
	if !ok || !bytes.Equal(hit.Data, im.Data) || hit.MIME != im.MIME {
		t.Fatal("miss")
	}
	buf := make([]byte, c.end)
	if _, err := c.file.ReadAt(buf, 0); err != nil || bytes.Contains(buf, im.Data) {
		t.Fatal("plaintext stored")
	}
	buf[0] ^= 1
	if _, e := c.file.WriteAt(buf, 0); e != nil {
		t.Fatal(e)
	}
	if _, ok := c.get(key); ok {
		t.Fatal("bad cache served")
	}
	c.end = thumbBudget - 1
	c.put(key, im)
	if c.end >= thumbBudget || len(c.entries) != 1 {
		t.Fatal("cache bound")
	}
	c.close()
	if c.file != nil || c.entries != nil || c.box != nil {
		t.Fatal("cache retained")
	}
}
