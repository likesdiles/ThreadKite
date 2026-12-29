package relay

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

//go:embed admin/*
var adminAssets embed.FS

type site struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Enabled  bool   `json:"enabled"`
	Created  int64  `json:"created"`
	Revision uint64 `json:"revision"`
	Digest   string `json:"digest,omitempty"`
	Online   bool   `json:"online,omitempty"`
}

// A deleted origin must never serve another user: browsers retain pairing
// data and local files for the origin even after its relay has gone away.
type siteRegistry struct {
	Sites   []site   `json:"sites"`
	Retired []string `json:"retired"`
}

type Managed struct {
	mu          sync.RWMutex
	dir, domain string
	auth        [32]byte
	sites       map[string]site
	hubs        map[string]*Hub
	hosts       []string
	retired     map[string]bool
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func digest(s string) string {
	d := sha256.Sum256([]byte(s))
	return hex.EncodeToString(d[:])
}

func validName(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && utf8.RuneCountInString(s) <= 40 && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0
}

func privateFile(name string) ([]byte, error) {
	st, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 1<<20 {
		return nil, os.ErrPermission
	}
	return os.ReadFile(name)
}

func validManagedHost(host, domain string) bool {
	sub, suffix, _ := strings.Cut(host, ".")
	id, err := hex.DecodeString(strings.TrimPrefix(sub, "u-"))
	return validHost(host) && suffix == domain && strings.HasPrefix(sub, "u-") && err == nil && len(id) == 12
}

// Limit allocations to names covered by a multi-name certificate. The file
// is operator controlled, never derived from the admin request or relay data.
func (m *Managed) loadHosts(file string) error {
	if file == "" {
		return nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	hosts := strings.Fields(string(data))
	if len(hosts) == 0 || len(hosts) > 256 {
		return errors.New("invalid managed site capacity")
	}
	seen := make(map[string]bool, len(hosts))
	for _, host := range hosts {
		if !validManagedHost(host, m.domain) || seen[host] {
			return errors.New("invalid or duplicate managed hostname")
		}
		seen[host] = true
	}
	for host := range m.sites {
		if !seen[host] {
			return errors.New("configured hosts must cover all previously issued sites")
		}
	}
	m.hosts = hosts
	return nil
}

func (m *Managed) capacity() int {
	if m.hosts == nil {
		return 256
	}
	available := 0
	for _, host := range m.hosts {
		if !m.retired[digest(host)] {
			available++
		}
	}
	return available
}

func (m *Managed) nextHost() string {
	if m.hosts == nil {
		return "u-" + randomHex(12) + "." + m.domain
	}
	for _, host := range m.hosts {
		if _, used := m.sites[host]; !used && !m.retired[digest(host)] {
			return host
		}
	}
	return ""
}

// One process manages one private directory. Neither the directory nor the
// management handler is reachable through the host-based data listener.
func OpenManaged(dir, domain, hostFile string) (*Managed, error) {
	if !validHost(domain) || len(domain) > 209 || !filepath.IsAbs(dir) {
		return nil, errors.New("invalid managed relay directory or domain")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if st, e := os.Lstat(dir); e != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return nil, errors.New("use a private 0700 management directory")
	}
	tokenPath := filepath.Join(dir, "admin.key")
	token, err := privateFile(tokenPath)
	if os.IsNotExist(err) {
		f, e := os.OpenFile(tokenPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return nil, e
		}
		token = []byte(randomHex(32) + "\n")
		_, e = f.Write(token)
		err = errors.Join(e, f.Sync(), f.Close())
	}
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(string(token))
	if b, e := hex.DecodeString(key); e != nil || len(b) != 32 {
		return nil, errors.New("invalid admin.key")
	}
	m := &Managed{dir: dir, domain: domain, auth: sha256.Sum256([]byte("Bearer " + key)), sites: map[string]site{}, hubs: map[string]*Hub{}, retired: map[string]bool{}}
	raw, err := privateFile(filepath.Join(dir, "sites.json"))
	if os.IsNotExist(err) {
		return m, m.loadHosts(hostFile)
	}
	if err != nil {
		return nil, err
	}
	var rows []site
	// The original format was an array. Keep reading existing deployments.
	if json.Unmarshal(raw, &rows) != nil {
		var reg siteRegistry
		if json.Unmarshal(raw, &reg) != nil || reg.Retired == nil {
			return nil, errors.New("invalid site registry")
		}
		for _, id := range reg.Retired {
			b, e := hex.DecodeString(id)
			if e != nil || len(b) != sha256.Size || strings.ToLower(id) != id || m.retired[id] {
				return nil, errors.New("invalid retired origin")
			}
			m.retired[id] = true
		}
		rows = reg.Sites
	}
	if rows == nil || len(rows) > 256 {
		return nil, errors.New("invalid site registry")
	}
	seen := map[string]bool{}
	for _, s := range rows {
		d, de := hex.DecodeString(s.Digest)
		if m.retired[digest(s.Host)] || seen[string(d)] || !validManagedHost(s.Host, domain) || de != nil || len(d) != 32 || !validName(s.Name) || s.Revision == 0 || m.sites[s.Host].Host != "" || s.Online {
			return nil, errors.New("invalid site or mismatched base domain")
		}
		seen[string(d)] = true
		m.sites[s.Host] = s
		if s.Enabled {
			m.hubs[s.Host] = newManagedHub(d)
		}
	}
	return m, m.loadHosts(hostFile)
}

func newManagedHub(d []byte) *Hub {
	return &Hub{digest: d, slots: make(chan struct{}, 64)}
}

// Persist before changing live routes. A failed write leaves the old tunnel intact.
func (m *Managed) save(s site, remove bool) (func() error, error) {
	rows := make([]site, 0, len(m.sites)+1)
	if !remove {
		rows = append(rows, s)
	}
	for k, v := range m.sites {
		if k != s.Host {
			rows = append(rows, v)
		}
	}
	var data any = rows
	retire := remove && m.hosts != nil
	if retire || len(m.retired) > 0 {
		ids := make([]string, 0, len(m.retired)+1)
		for id := range m.retired {
			ids = append(ids, id)
		}
		if retire {
			ids = append(ids, digest(s.Host))
		}
		sort.Strings(ids)
		data = siteRegistry{Sites: rows, Retired: ids}
	}
	f, err := os.CreateTemp(m.dir, ".registry-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	err = errors.Join(json.NewEncoder(f).Encode(data), f.Sync(), f.Close())
	if err != nil {
		return nil, err
	}
	if err = os.Rename(f.Name(), filepath.Join(m.dir, "sites.json")); err != nil {
		return nil, err
	}
	if dir, e := os.Open(m.dir); e == nil {
		dir.Sync()
		dir.Close()
	}
	if remove {
		delete(m.sites, s.Host)
		if retire {
			m.retired[digest(s.Host)] = true
		}
	} else {
		m.sites[s.Host] = s
	}
	var closeOld func() error
	if old := m.hubs[s.Host]; old != nil {
		closeOld = old.retire()
		delete(m.hubs, s.Host)
	}
	if !remove && s.Enabled {
		d, _ := hex.DecodeString(s.Digest)
		m.hubs[s.Host] = newManagedHub(d)
	}
	return closeOld, nil
}

func (m *Managed) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/sites" || len(r.Header.Values("Origin")) > 1 {
		http.NotFound(w, r)
		return
	}
	host := strings.ToLower(r.Host)
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	ask := r.URL.Path == "/.threadline/tls"
	if ask {
		host = r.URL.Query().Get("domain")
	}
	m.mu.RLock()
	h := m.hubs[host]
	m.mu.RUnlock()
	if h == nil {
		http.Error(w, "unknown site", 403)
		return
	}
	if ask {
		w.WriteHeader(http.StatusOK)
		return
	}
	r.Header.Del(InventoryHeader)
	if r.URL.Path != path {
		if origin := r.Header.Get("Origin"); origin != "" && origin != "https://"+r.Host {
			http.Error(w, "forbidden", 403)
			return
		}
		for _, k := range []string{"Authorization", "Cookie", "Proxy-Authorization", "Referer"} {
			r.Header.Del(k)
		}
		select {
		case h.slots <- struct{}{}:
			defer func() { <-h.slots }()
		default:
			http.Error(w, "site busy", 429)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 3<<20)
	}
	h.ServeHTTP(w, r)
}

func (m *Managed) Admin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; form-action 'none'; base-uri 'none'")
	host, _, err := net.SplitHostPort(r.Host)
	origin := r.Header.Get("Origin")
	if err != nil || len(r.Header.Values("Origin")) > 1 || host != "127.0.0.1" && host != "localhost" || origin != "" && origin != "http://"+r.Host || r.URL.RawQuery != "" {
		http.Error(w, "forbidden", 403)
		return
	}
	if r.Method == "GET" {
		file := r.URL.Path
		if file == "/" {
			file = "/index.html"
		}
		mime := map[string]string{"/index.html": "text/html; charset=utf-8", "/ui.css": "text/css", "/ui.js": "text/javascript"}[file]
		if mime != "" {
			b, _ := adminAssets.ReadFile("admin" + file)
			w.Header().Set("Content-Type", mime)
			w.Write(b)
			return
		}
	}
	sum := sha256.Sum256([]byte(r.Header.Get("Authorization")))
	if len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare(m.auth[:], sum[:]) != 1 {
		http.Error(w, "管理密钥无效", 401)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/api/sites" {
		m.mu.RLock()
		rows := make([]site, 0, len(m.sites))
		for _, s := range m.sites {
			s.Digest = ""
			if h := m.hubs[s.Host]; h != nil {
				h.mu.RLock()
				s.Online = h.active != nil
				h.mu.RUnlock()
			}
			rows = append(rows, s)
		}
		capacity := m.capacity()
		m.mu.RUnlock()
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].Created == rows[j].Created {
				return rows[i].Host < rows[j].Host
			}
			return rows[i].Created > rows[j].Created
		})
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"domain": m.domain, "sites": rows, "capacity": capacity, "fixedHosts": m.hosts != nil})
		return
	}
	if r.Method != "POST" || r.URL.Path != "/api/sites" || r.Header.Get("Content-Type") != "application/json" {
		http.NotFound(w, r)
		return
	}
	var q struct {
		Action, Name, Host string
		Revision           uint64
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF {
		http.Error(w, "请求格式有误", 400)
		return
	}
	m.mu.Lock()
	reject := func(msg string, code int) {
		m.mu.Unlock()
		http.Error(w, msg, code)
	}
	s, exists := m.sites[q.Host]
	var key string
	if q.Action == "create" {
		name := strings.TrimSpace(q.Name)
		if !validName(name) || q.Host != "" {
			reject("请输入 1 到 40 个字符的用户名称", 400)
			return
		}
		if len(m.sites) >= m.capacity() {
			reject("站点名额已用完，请先扩充证书覆盖的域名", 409)
			return
		}
		for _, v := range m.sites {
			if strings.EqualFold(v.Name, name) {
				reject("该用户已存在", 409)
				return
			}
		}
		s = site{Name: name, Host: m.nextHost(), Created: time.Now().UnixMilli(), Enabled: true}
	} else {
		if !exists || q.Revision != s.Revision {
			reject("用户状态已变化，请刷新后重试", 409)
			return
		}
		switch q.Action {
		case "delete":
			if s.Enabled {
				reject("请先停用用户，再删除", 409)
				return
			}
		case "disable":
			s.Enabled = false
		case "enable":
			s.Enabled = true
		case "rotate":
			// Keep a disabled site offline throughout credential replacement.
		default:
			reject("操作无效", 400)
			return
		}
	}
	if q.Action == "create" || q.Action == "rotate" {
		key = randomHex(32)
		s.Digest = digest(key)
	}
	s.Revision++
	closeOld, err := m.save(s, q.Action == "delete")
	if err != nil {
		reject("保存失败，请检查磁盘和目录权限", 500)
		return
	}
	m.mu.Unlock()
	if closeOld != nil {
		closeOld()
	}
	if key == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+s.Host+`.threadline"`)
	fmt.Fprintf(w, "DESK_HOST=%s\nTHREADLINE_RELAY_KEY=%s\nTHREADLINE_MANAGED_SITE=1\n", s.Host, key)
}

// Listen binds both sockets before accepting traffic. Only the data socket is
// intended to sit behind the operator's public TLS proxy.
func (m *Managed) Listen(ctx context.Context, port, adminPort int) error {
	data, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	defer data.Close()
	control, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", adminPort))
	if err != nil {
		return err
	}
	defer control.Close()
	edge := &http.Server{Handler: m, ReadHeaderTimeout: 7 * time.Second, IdleTimeout: 60 * time.Second}
	admin := &http.Server{Handler: http.HandlerFunc(m.Admin), ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	defer edge.Close()
	defer admin.Close()
	done := make(chan error, 2)
	go func() { done <- edge.Serve(data) }()
	go func() { done <- admin.Serve(control) }()
	select {
	case <-ctx.Done():
		return nil
	case e := <-done:
		return e
	}
}
