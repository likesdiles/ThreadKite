package link

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"
)

// Only the device that submitted this nonce may query it. No prompt,
// attachment, approval details or provider error is retained.
type Receipt struct {
	Status string `json:"status"`
	Thread string `json:"thread,omitempty"`
}

var ErrUnconfirmed = errors.New("operation outcome not confirmed")

func (s *Store) Receipt(device, project, nonce string) (Receipt, error) {
	var r Receipt
	if len(nonce) < 12 || len(nonce) > 96 {
		return r, Denied
	}
	err := s.db.QueryRow(`SELECT status,thread FROM operations WHERE scope=? AND device=? AND project=? AND nonce=? AND at>=unixepoch()-86400`, s.scope, device, project, nonce).Scan(&r.Status, &r.Thread)
	if errors.Is(err, sql.ErrNoRows) {
		return Receipt{Status: "missing"}, nil
	}
	return r, err
}

// Claim the nonce before consuming attachments or contacting Codex. A crash
// between dispatch and acknowledgement must never trigger another dispatch.
func (s *Store) TrackOperation(device, project, nonce, op string, raw []byte, dispatch func() (any, error)) (any, error) {
	if len(nonce) < 12 || len(nonce) > 96 || !s.alive(device) {
		return nil, Denied
	}
	h := sha256.New()
	h.Write([]byte(op))
	h.Write(raw)
	digest := h.Sum(nil)
	result, err := s.db.Exec(`INSERT OR IGNORE INTO operations(scope,device,nonce,project,digest,status,thread,at)
 SELECT ?,?,?,?,?,'pending','',unixepoch() FROM devices WHERE scope=? AND id=? AND invite=0 AND role IN ('owner','operator')`, s.scope, device, nonce, project, digest, s.scope, device)
	if err != nil {
		return nil, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if rows == 0 {
		var saved []byte
		var r Receipt
		err = s.db.QueryRow("SELECT digest,status,thread FROM operations WHERE scope=? AND device=? AND nonce=? AND project=?", s.scope, device, nonce, project).Scan(&saved, &r.Status, &r.Thread)
		if err != nil || !bytes.Equal(saved, digest) || r.Status != "accepted" {
			return nil, ErrUnconfirmed
		}
		if op == "start" || op == "antigravity.start" {
			return r.Thread, nil
		}
		return true, nil
	}
	value, err := dispatch()
	status := "accepted"
	thread := ""
	if err != nil {
		status = "unknown"
		var refused interface{ RejectionReason() string }
		if errors.As(err, &refused) {
			status = "rejected"
		}
	} else if op == "start" || op == "antigravity.start" {
		thread, _ = value.(string)
	}
	// If this commit fails, keep the original response. Subsequent lookups
	// will conservatively show an unresolved operation instead of resending.
	s.db.Exec("UPDATE operations SET status=?,thread=? WHERE scope=? AND device=? AND nonce=?", status, thread, s.scope, device, nonce)
	s.db.Exec("DELETE FROM operations WHERE at<?", time.Now().Add(-24*time.Hour).Unix())
	return value, err
}
