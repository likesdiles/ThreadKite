// Package link terminates control messages at the local agent, never at the
// forwarding host. The page delivering the browser client must still be trusted.
package link

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var Denied = errors.New("access denied")

type Device struct {
	Member string `json:"member"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	User   string `json:"user"`
	Role   string `json:"role"`
	Issued int64  `json:"issued"`
}
type Store struct {
	db           *sql.DB
	scope        string
	channelScope string
	paired       chan struct{}
}

func Random(n int) string {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func Open(path, scope string) (*Store, error) {
	if path != ":memory:" {
		if info, e := os.Lstat(path); e == nil && !info.Mode().IsRegular() {
			return nil, Denied
		}
		f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if e != nil {
			return nil, e
		}
		e = f.Chmod(0600)
		f.Close()
		if e != nil {
			return nil, e
		}
	}
	db, e := sql.Open("sqlite", path)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	if path != ":memory:" {
		// The same database stores revocations and consumed requests. Keep
		// committed writes durable even across power loss.
		if _, e = db.Exec(`PRAGMA busy_timeout=4000; PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL;`); e != nil {
			db.Close()
			return nil, e
		}
	}
	_, e = db.Exec(`PRAGMA busy_timeout=4000;
 CREATE TABLE IF NOT EXISTS devices(id TEXT PRIMARY KEY,scope TEXT,user TEXT,role TEXT,name TEXT,secret TEXT,issued INTEGER,invite INTEGER,push TEXT DEFAULT '');
 CREATE TABLE IF NOT EXISTS membership(device TEXT PRIMARY KEY,member TEXT NOT NULL);
 CREATE TRIGGER IF NOT EXISTS drop_membership AFTER DELETE ON devices BEGIN DELETE FROM membership WHERE device=old.id; END;
 CREATE TABLE IF NOT EXISTS seen(id TEXT,nonce TEXT,at INTEGER,PRIMARY KEY(id,nonce));
 CREATE INDEX IF NOT EXISTS seen_by_time ON seen(at);
 CREATE TABLE IF NOT EXISTS audit(scope TEXT,device TEXT,op TEXT,at INTEGER,ok INTEGER);
 CREATE INDEX IF NOT EXISTS audit_by_time ON audit(at);
 DELETE FROM audit WHERE at<unixepoch()-2592000;
 CREATE TABLE IF NOT EXISTS config(k TEXT PRIMARY KEY,v TEXT);
 CREATE TABLE IF NOT EXISTS feed_head(scope TEXT PRIMARY KEY,epoch TEXT NOT NULL,seq INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS feed_event(scope TEXT,seq INTEGER,kind TEXT,thread TEXT,at INTEGER,project TEXT,restricted INTEGER,redundant INTEGER,PRIMARY KEY(scope,seq));
 CREATE INDEX IF NOT EXISTS feed_expire ON feed_event(at);
 DELETE FROM feed_event WHERE at<(unixepoch()-86400)*1000;
 CREATE TABLE IF NOT EXISTS operations(scope TEXT,device TEXT,nonce TEXT,project TEXT,digest BLOB,status TEXT,thread TEXT,at INTEGER,PRIMARY KEY(scope,device,nonce));
 CREATE INDEX IF NOT EXISTS operation_expire ON operations(at);
 CREATE TRIGGER IF NOT EXISTS drop_operations AFTER DELETE ON devices BEGIN DELETE FROM operations WHERE device=old.id; END;
 DELETE FROM operations WHERE at<unixepoch()-86400;
 CREATE TABLE IF NOT EXISTS quota_alerts(device TEXT PRIMARY KEY);
 CREATE TRIGGER IF NOT EXISTS drop_quota_alerts AFTER DELETE ON devices BEGIN DELETE FROM quota_alerts WHERE device=old.id; END;
 CREATE TABLE IF NOT EXISTS channels(id TEXT PRIMARY KEY, scope TEXT NOT NULL, device TEXT NOT NULL, version TEXT NOT NULL, settings TEXT NOT NULL, event TEXT DEFAULT '', result TEXT DEFAULT '', at INTEGER DEFAULT 0);
 CREATE TRIGGER IF NOT EXISTS drop_channels AFTER DELETE ON devices BEGIN DELETE FROM channels WHERE device=old.id; END;
 CREATE TABLE IF NOT EXISTS channel_pending(channel TEXT,version TEXT,epoch TEXT,seq INTEGER,created INTEGER,due INTEGER,PRIMARY KEY(channel,seq));
 CREATE TRIGGER IF NOT EXISTS drop_channel_pending AFTER DELETE ON channels BEGIN DELETE FROM channel_pending WHERE channel=old.id; END;
 CREATE TRIGGER IF NOT EXISTS reset_channel_pending AFTER UPDATE OF settings ON channels BEGIN DELETE FROM channel_pending WHERE channel=old.id; END;
 DELETE FROM channel_pending WHERE due<unixepoch()*1000-120000;
 CREATE TABLE IF NOT EXISTS channel_receipts(
   seq INTEGER PRIMARY KEY, channel TEXT NOT NULL, event TEXT NOT NULL, result TEXT NOT NULL,
   first_result TEXT NOT NULL DEFAULT '', elapsed INTEGER NOT NULL, skipped INTEGER NOT NULL DEFAULT 0, at INTEGER NOT NULL);
 CREATE INDEX IF NOT EXISTS receipts_by_channel ON channel_receipts(channel,seq);
 CREATE TRIGGER IF NOT EXISTS save_receipt AFTER INSERT ON channel_receipts BEGIN
   UPDATE channels SET result=new.result,event=new.event,at=new.at WHERE id=new.channel;
   DELETE FROM channel_receipts WHERE channel=new.channel AND seq<=(
     SELECT seq FROM channel_receipts WHERE channel=new.channel ORDER BY seq DESC LIMIT 1 OFFSET 20);
 END;
 CREATE TRIGGER IF NOT EXISTS drop_receipts AFTER DELETE ON channels BEGIN
   DELETE FROM channel_receipts WHERE channel=old.id;
 END;
 CREATE TRIGGER IF NOT EXISTS reset_receipts AFTER UPDATE OF settings ON channels WHEN new.at=0 BEGIN
   DELETE FROM channel_receipts WHERE channel=old.id;
 END;
 DELETE FROM devices WHERE invite=1 AND issued<unixepoch()-300;
 DELETE FROM seen WHERE at<unixepoch()-360;`)
	if e != nil {
		db.Close()
		return nil, e
	}
	return &Store{db: db, scope: scope, channelScope: scope, paired: make(chan struct{}, 1)}, nil
}

// UseHostChannels binds a desktop's private database to one site for notifications.
// Call before starting any workers. Only the current pairing scope is evidence
// of legacy ownership. Other scopes can belong to unrelated sites.
func (s *Store) UseHostChannels(site string) error {
	if site == "" {
		return Denied
	}
	digest := sha256.Sum256([]byte(site))
	key := "host:" + hex.EncodeToString(digest[:])
	_, err := s.db.Exec(`UPDATE channels SET scope=?,device=''
 WHERE scope=? AND EXISTS (SELECT 1 FROM devices d WHERE d.id=channels.device
 AND d.scope=channels.scope AND d.role='owner' AND d.invite=0)`, key, s.scope)
	if err == nil {
		s.channelScope = key
	}
	return err
}

func (s *Store) Close() {
	if s == nil || s.db == nil {
		return
	}
	_, _ = s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	s.db.Close()
}

// A browser origin must not be handed to a different preview after restart,
// even when the operator changes the authorized project or resets pairings.
func (s *Store) ReservePreviewHost(host string) (bool, error) {
	r, err := s.db.Exec("INSERT OR IGNORE INTO config(k,v) VALUES(?, 'used')", "preview:"+strings.ToLower(host))
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n == 1, err
}

func (s *Store) Invite(user, role string) (string, error) {
	user = strings.TrimSpace(user)
	if (role != "owner" && role != "reader" && role != "operator") || len(user) == 0 || len(user) > 60 {
		return "", Denied
	}
	id, secret := Random(16), Random(32)
	_, e := s.db.Exec("INSERT INTO devices(id,scope,user,role,name,secret,issued,invite) VALUES(?,?,?,?,?,?,unixepoch(),1)", id, s.scope, user, role, "", secret)
	return id + "." + secret, e
}

// PendingOwnerInvite returns only an unclaimed, unexpired invitation in this scope.
// The desktop uses it locally to copy the same invitation shown in the QR code.
func (s *Store) PendingOwnerInvite(id string) (string, error) {
	var secret string
	if err := s.db.QueryRow(`SELECT secret FROM devices WHERE id=? AND scope=? AND role='owner'
 AND invite=1 AND issued>=unixepoch()-300`, id, s.scope).Scan(&secret); err != nil {
		return "", Denied
	}
	return id + "." + secret, nil
}

// CancelInvite is idempotent. A claim that wins the race with closing a
// pairing window must never be turned into a device revocation.
func (s *Store) CancelInvite(id string) error {
	_, err := s.db.Exec("DELETE FROM devices WHERE id=? AND scope=? AND invite=1", id, s.scope)
	return err
}

// Paired coalesces local claims. Consumers refresh the scoped device list.
func (s *Store) Paired() <-chan struct{} { return s.paired }

func (s *Store) claim(d Device, name string) (any, error) {
	if name == "" || len(name) > 128 {
		return nil, Denied
	}
	// Rotate the enrollment secret atomically. No link can register twice.
	key := Random(32)
	r, e := s.db.Exec("UPDATE devices SET name=?,secret=?,invite=0,issued=unixepoch() WHERE id=? AND scope=? AND invite=1 AND issued>=unixepoch()-300", name, key, d.ID, s.scope)
	if e != nil {
		return nil, e
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return nil, Denied
	}
	select {
	case s.paired <- struct{}{}:
	default:
	}
	return map[string]string{"token": d.ID + "." + key, "role": d.Role}, nil
}
func (s *Store) Devices() ([]Device, error) {
	rows, e := s.db.Query("SELECT id,name,user,role,issued,coalesce(member,id) FROM devices LEFT JOIN membership ON device=id WHERE scope=? AND invite=0 ORDER BY issued DESC", s.scope)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Device{}
	for rows.Next() {
		var d Device
		if e = rows.Scan(&d.ID, &d.Name, &d.User, &d.Role, &d.Issued, &d.Member); e != nil {
			return nil, e
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
func (s *Store) Revoke(id string) error {
	r, e := s.db.Exec("DELETE FROM devices WHERE id=? AND scope=?", id, s.scope)
	if e != nil {
		return e
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return Denied
	}
	return nil
}
func (s *Store) alive(id string) bool {
	var ok int
	return s.db.QueryRow("SELECT 1 FROM devices WHERE id=? AND scope=? AND invite=0", id, s.scope).Scan(&ok) == nil
}

type Request struct {
	Op   string          `json:"op"`
	At   int64           `json:"at"`
	Body json.RawMessage `json:"body"`
}
type Process func(context.Context, Device, string, json.RawMessage) (any, error)

func box(key string) (cipher.AEAD, error) {
	b, e := hex.DecodeString(key)
	if e != nil || len(b) != 32 {
		return nil, Denied
	}
	c, e := aes.NewCipher(b)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCMWithRandomNonce(c)
}
func (s *Store) serve(ctx context.Context, id string, wire []byte, fn Process) ([]byte, error) {
	var d Device
	var secret string
	var invite int
	if len(id) != 32 || len(wire) < 28 {
		return nil, Denied
	}
	e := s.db.QueryRow("SELECT id,user,role,name,secret,invite,issued,coalesce(member,id) FROM devices LEFT JOIN membership ON device=id WHERE id=? AND scope=?", id, s.scope).Scan(&d.ID, &d.User, &d.Role, &d.Name, &secret, &invite, &d.Issued, &d.Member)
	if e != nil {
		return nil, Denied
	}
	c, e := box(secret)
	if e != nil {
		return nil, e
	}
	raw, e := c.Open(nil, nil, wire, []byte("tl1:request:"+id))
	if e != nil {
		return nil, Denied
	}
	var q Request
	now := time.Now().Unix()
	if json.Unmarshal(raw, &q) != nil || q.At < now-120 || q.At > now+120 {
		return nil, Denied
	}
	nonce := hex.EncodeToString(wire[:12])
	if _, e = s.db.Exec("INSERT INTO seen(id,nonce,at) VALUES(?,?,?)", id, nonce, now); e != nil {
		return nil, Denied
	}
	if wire[0] < 2 {
		s.db.Exec("DELETE FROM seen WHERE at<?", now-360)
		s.db.Exec("DELETE FROM audit WHERE at<?", now-2592000)
	}
	var value any
	if invite == 1 {
		var p struct{ Name string }
		if q.Op != "claim" || json.Unmarshal(q.Body, &p) != nil {
			return nil, Denied
		}
		value, e = s.claim(d, p.Name)
	} else {
		if q.Op == "claim" || invite != 0 || !s.alive(d.ID) {
			return nil, Denied
		}
		value, e = fn(ctx, d, q.Op, q.Body)
	}
	s.record(id, q, e == nil)
	if errors.Is(e, Denied) || !s.alive(id) {
		return nil, Denied
	}
	result := map[string]any{"value": value}
	if e != nil {
		result = map[string]any{"error": "unavailable"}
		if rejection, ok := e.(interface{ RejectionReason() string }); ok &&
			(q.Op == "start" || q.Op == "action") && d.Role == "owner" && rejection.RejectionReason() != "" {
			result = map[string]any{"error": "codex_rejected", "detail": rejection.RejectionReason()}
		}
	}
	payload, e := json.Marshal(result)
	if e != nil {
		return nil, e
	}
	return c.Seal(nil, nil, payload, []byte("tl1:response:"+id+":"+nonce)), nil
}
func (s *Store) Handler(origin string, static http.Handler, fn Process) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; connect-src 'self'; img-src 'self' blob: data:; media-src blob:; frame-src https: http://127.0.0.1:*; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'none'")
		if "http://"+r.Host != origin && "https://"+r.Host != origin {
			http.Error(w, "host", 403)
			return
		}
		if id, ok := strings.CutPrefix(r.URL.Path, "/api/native/"); ok && r.Method == "GET" && r.Header.Get("Origin") == origin {
			s.nativeSocket(w, r, id, fn)
			return
		}
		if r.Method == "GET" && !strings.HasPrefix(r.URL.Path, "/api/") {
			static.ServeHTTP(w, r)
			return
		}
		if r.Method != "POST" || r.Header.Get("Origin") != origin || r.Header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(r.URL.Path, "/api/link/") {
			http.Error(w, "denied", 403)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 16*time.Second)
		defer cancel()
		wire, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 3<<20))
		if e != nil {
			http.Error(w, "size", 413)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/link/")
		b, e := s.serve(ctx, id, wire, fn)
		if e != nil {
			// Only an authoritative absence invalidates a local pairing. A clock
			// error, temporary DB error or unrelated intermediary 403 must not.
			var present int
			if len(id) == 32 && s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM devices WHERE id=? AND scope=?)", id, s.scope).Scan(&present) == nil && present == 0 {
				h.Set("X-ThreadKite-Pairing", "revoked")
			}
			http.Error(w, "denied", 403)
			return
		}
		h.Set("Content-Type", "application/octet-stream")
		w.Write(b)
	})
}

func (s *Store) Reset() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Reset can run in a separate menu process. Keep just the sequence
	// and epoch so the running notifier can continue its next transaction.
	for _, table := range []string{"devices", "feed_event", "operations"} {
		if _, err = tx.Exec("DELETE FROM "+table+" WHERE scope=?", s.scope); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// The local command can find its own running server without listing other
// accounts' processes or exposing the socket through the browser API.
func (s *Store) RegisterSocket(path string) (func(), error) {
	key := "socket:" + s.scope
	_, err := s.db.Exec("INSERT OR REPLACE INTO config(k,v) VALUES(?,?)", key, path)
	return func() { s.db.Exec("DELETE FROM config WHERE k=? AND v=?", key, path) }, err
}
func (s *Store) Socket() (string, error) {
	var path string
	if e := s.db.QueryRow("SELECT v FROM config WHERE k=?", "socket:"+s.scope).Scan(&path); e != nil {
		return "", Denied
	}
	info, e := os.Stat(path)
	if e != nil || info.Mode()&os.ModeSocket == 0 {
		return "", Denied
	}
	return path, nil
}

func (s *Store) Active(id string) bool { return s.alive(id) }
