package bridge

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"os"
	"sync"
	"threadline/internal/workspace"
	"time"
)

// Cache only encoded thumbnails, never originals, paths, permissions or
// tokens. Callers must first authorize and read the current source bytes.
// The file has no directory entry while in use. Its ephemeral key and the
// index disappear on exit. A platform without unlink-on-open skips caching.
const thumbBudget = 32 << 20
const thumbEntries = 128

type thumbnailEntry struct {
	at   int64
	size int
	mime string
}
type previewCache struct {
	mu      sync.Mutex
	file    *os.File
	box     cipher.AEAD
	entries map[[32]byte]thumbnailEntry
	end     int64
	idle    *time.Timer
	until   time.Time
}

func (c *previewCache) open() bool {
	if c.file != nil {
		return true
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return false
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return false
	}
	box, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return false
	}
	f, err := os.CreateTemp("", "threadkite-thumb-*")
	if err != nil {
		return false
	}
	if err = os.Remove(f.Name()); err != nil {
		f.Close()
		os.Remove(f.Name())
		return false
	}
	c.file, c.box, c.entries = f, box, make(map[[32]byte]thumbnailEntry)
	c.idle = time.AfterFunc(5*time.Minute, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.file == f && !time.Now().Before(c.until) {
			c.closeLocked()
		}
	})
	return true
}
func (c *previewCache) closeLocked() {
	if c.file == nil {
		return
	}
	c.idle.Stop()
	c.file.Close()
	c.file, c.box, c.entries, c.idle, c.end = nil, nil, nil, nil, 0
}
func (c *previewCache) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeLocked()
}
func (c *previewCache) touch() {
	c.until = time.Now().Add(5 * time.Minute)
	c.idle.Reset(5 * time.Minute)
}
func (c *previewCache) get(key [32]byte) (workspace.Image, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return workspace.Image{}, false
	}
	data := make([]byte, entry.size)
	if _, err := c.file.ReadAt(data, entry.at); err == nil {
		if b, e := c.box.Open(data[:0], nil, data, key[:]); e == nil {
			c.touch()
			return workspace.Image{Data: b, MIME: entry.mime}, true
		}
	}
	delete(c.entries, key)
	return workspace.Image{}, false
}
func (c *previewCache) put(key [32]byte, im workspace.Image) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.open() {
		return
	}
	data := c.box.Seal(nil, nil, im.Data, key[:])
	if c.end+int64(len(data)) > thumbBudget || len(c.entries) >= thumbEntries {
		clear(c.entries)
		c.end = 0
	}
	if _, err := c.file.WriteAt(data, c.end); err != nil {
		c.closeLocked()
		return
	}
	c.entries[key] = thumbnailEntry{at: c.end, size: len(data), mime: im.MIME}
	c.end += int64(len(data))
	c.touch()
}

func (c *previewCache) thumbnail(im workspace.Image) (workspace.Image, error) {
	key := sha256.Sum256(im.Data)
	if hit, ok := c.get(key); ok {
		return hit, nil
	}
	out, err := im.Thumbnail()
	// Small images pass through unchanged. Do not duplicate originals.
	if err == nil && len(out.Data) > 0 && &out.Data[0] != &im.Data[0] {
		c.put(key, out)
	}
	return out, err
}
