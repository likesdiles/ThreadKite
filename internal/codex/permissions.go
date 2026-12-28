package codex

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"unicode"
)

type networkTarget struct{ Host, Protocol string }

func safeText(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
}
func (n networkTarget) display() string {
	if n.Host == "" || len(n.Host) > 300 || strings.ContainsAny(n.Host, "/ @?#\\") || !safeText(n.Host) {
		return ""
	}
	switch n.Protocol {
	case "https", "http", "socks5Tcp", "socks5Udp":
		return n.Protocol + " · " + n.Host
	}
	return ""
}

// Turn-only grants. Reject globs, hidden fields, special paths, ambiguous
// permissions and broader paths. Never accept a grant supplied by the browser.
func permissionDetails(raw json.RawMessage, cwd string) string {
	var p struct {
		Network    *struct{ Enabled bool }
		FileSystem *struct {
			Read, Write []string
			Entries     []struct {
				Access string
				Path   struct{ Type, Path string }
			}
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || !filepath.IsAbs(cwd) || !safeText(cwd) {
		return ""
	}
	lines := []string{}
	if p.Network != nil {
		if !p.Network.Enabled {
			return ""
		}
		lines = append(lines, "允许本轮访问网络（不限域名）")
	}
	if fs := p.FileSystem; fs != nil {
		base := Root(cwd)
		if base == "" || base == "/" {
			return ""
		}
		add := func(access, path string) bool {
			if !safeText(path) || !filepath.IsAbs(path) || filepath.Clean(path) != path {
				return false
			}
			// Resolve existing symlinks before comparing; new paths require desktop review.
			target := Root(path)
			if target == "" || target != path || (target != base && !strings.HasPrefix(target, base+"/")) {
				return false
			}
			label := map[string]string{"read": "读取", "write": "写入"}[access]
			if label == "" {
				return false
			}
			lines = append(lines, label+" · "+path)
			return true
		}
		for _, v := range fs.Read {
			if !add("read", v) {
				return ""
			}
		}
		for _, v := range fs.Write {
			if !add("write", v) {
				return ""
			}
		}
		for _, v := range fs.Entries {
			if v.Path.Type != "path" || !add(v.Access, v.Path.Path) {
				return ""
			}
		}
	}
	if len(lines) > 32 {
		return ""
	}
	return strings.Join(lines, "\n")
}

func (q Approval) permissionReply(a Action) (M, error) {
	result := M{"scope": "turn", "permissions": M{}}
	switch a.Kind {
	case "decline":
		return result, nil
	case "accept", "acceptForSession":
		if q.Command == "" || a.Patch != q.Command || permissionDetails(q.permissions, q.Cwd) != q.Command {
			return nil, ErrStale
		}
		if a.Kind == "acceptForSession" {
			result["scope"] = "session"
		}
		result["permissions"] = q.permissions
		return result, nil
	}
	return nil, ErrStale
}
