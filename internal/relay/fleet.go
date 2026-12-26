package relay

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Route files contain only an address, a dedicated preview suffix, an
// operator-chosen visibility group, and a digest of a high-entropy key.
type route struct {
	desk, domain, group string
	hub                 *Hub
}

type Fleet struct {
	desks    map[string]*route
	previews map[string]*route
}

type Peer struct {
	Host   string `json:"host"`
	Online bool   `json:"online"`
}

const InventoryHeader = "X-Threadline-Peers"

var label = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func validHost(s string) bool {
	if len(s) > 253 || !strings.Contains(s, ".") || net.ParseIP(s) != nil {
		return false
	}
	for _, v := range strings.Split(s, ".") {
		if !label.MatchString(v) {
			return false
		}
	}
	return true
}

func ReadRoutes(dir, primary, key string) (http.Handler, error) {
	single := &Hub{Key: key}
	if dir == "" {
		return single, nil
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	f := &Fleet{desks: map[string]*route{}, previews: map[string]*route{}}
	used := map[string]bool{}
	fail := errors.New("invalid or conflicting relay routes")
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".route") {
			continue
		}
		if !file.Type().IsRegular() || len(f.desks) >= 64 {
			return nil, fail
		}
		raw, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil {
			return nil, err
		}
		fields := strings.Fields(string(raw))
		if len(fields) != 4 {
			return nil, fail
		}
		host, suffix, group, digest := fields[0], fields[1], fields[2], fields[3]
		decoded, e := hex.DecodeString(digest)
		if !validHost(host) || !validHost(suffix) || len(suffix) > 220 || !label.MatchString(group) || len(decoded) != sha256.Size || e != nil || used[string(decoded)] {
			return nil, fail
		}
		if f.desks[host] != nil || f.previews[suffix] != nil {
			return nil, fail
		}
		used[string(decoded)] = true
		r := &route{desk: host, domain: suffix, group: group, hub: &Hub{digest: decoded}}
		f.desks[host] = r
		f.previews[suffix] = r
	}
	if len(f.desks) == 0 {
		return single, nil
	}
	if f.desks[primary] == nil || !f.desks[primary].hub.authorized("Bearer "+key) {
		return nil, errors.New("primary host and key must match a relay route")
	}
	for host := range f.desks {
		for suffix := range f.previews {
			if host == suffix || strings.HasSuffix(host, "."+suffix) || strings.HasSuffix(suffix, "."+host) {
				return nil, fail
			}
		}
	}
	return f, nil
}

func (f *Fleet) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(r.Host)
	if name, _, e := net.SplitHostPort(host); e == nil {
		host = name
	}
	ask := r.URL.Path == "/.threadline/tls"
	if ask {
		host = r.URL.Query().Get("domain")
	}
	desk := f.desks[host]
	if ask && desk != nil {
		w.WriteHeader(http.StatusOK)
		return
	}
	target := desk
	if target == nil {
		id, suffix, _ := strings.Cut(host, ".")
		_, err := hex.DecodeString(id)
		if len(id) == 32 && err == nil {
			target = f.previews[suffix]
		}
	}
	if target == nil || r.URL.Path == path && desk == nil {
		http.Error(w, "unknown route", 403)
		return
	}
	r.Header.Del(InventoryHeader)
	if desk != nil && strings.HasPrefix(r.URL.Path, "/api/link/") {
		peers := []Peer{}
		for name, other := range f.desks {
			if name == host || other.group != desk.group {
				continue
			}
			other.hub.mu.RLock()
			online := other.hub.active != nil
			other.hub.mu.RUnlock()
			peers = append(peers, Peer{Host: name, Online: online})
		}
		sort.Slice(peers, func(i, j int) bool { return peers[i].Host < peers[j].Host })
		data, _ := json.Marshal(peers)
		r.Header.Set(InventoryHeader, string(data))
	}
	target.hub.ServeHTTP(w, r)
}
