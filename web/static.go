package web

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"net/http"
	"strings"
	"sync"
)

// Cache only fingerprinted bundles. HTML, the service worker and all data
// requests keep the control endpoint's no-store policy.
func Static(assets fs.FS) http.Handler {
	fallback := http.FileServerFS(assets)
	type bundle struct {
		compressed func() []byte
		mime       string
	}
	scripts := map[string]bundle{}
	entries, _ := fs.ReadDir(assets, "assets")
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || (!strings.HasPrefix(name, "index-") && !strings.HasPrefix(name, "diagram.worker-")) {
			continue
		}
		mime := "application/javascript"
		if strings.HasSuffix(name, ".css") {
			mime = "text/css"
		} else if !strings.HasSuffix(name, ".js") {
			continue
		}
		// Avoid loading the diagram engine on startup. Keep only the compressed
		// copy in the agent, and only after a browser asks for it.
		scripts["/assets/"+name] = bundle{sync.OnceValue(func() []byte {
			raw, err := fs.ReadFile(assets, "assets/"+name)
			if err != nil {
				return nil
			}
			var buf bytes.Buffer
			writer := gzip.NewWriter(&buf)
			if _, err = writer.Write(raw); err != nil || writer.Close() != nil {
				return nil
			}
			return buf.Bytes()
		}), mime}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/manifest.webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		b, ok := scripts[r.URL.Path]
		if !ok || r.Method != "GET" {
			fallback.ServeHTTP(w, r)
			return
		}
		hdr := w.Header()
		hdr.Set("Cache-Control", "private, max-age=31536000, immutable")
		hdr.Set("Content-Type", b.mime+"; charset=utf-8")
		hdr.Set("Vary", "Accept-Encoding")
		for _, encoding := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
			if strings.EqualFold(strings.TrimSpace(encoding), "gzip") {
				if data := b.compressed(); data != nil {
					hdr.Set("Content-Encoding", "gzip")
					w.Write(data)
					return
				}
			}
		}
		fallback.ServeHTTP(w, r)
	})
}
