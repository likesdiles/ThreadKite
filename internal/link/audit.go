package link

import (
	"encoding/json"
	"strings"
)

type Entry struct {
	Device string `json:"device"`
	Op     string `json:"op"`
	At     int64  `json:"at"`
	OK     bool   `json:"ok"`
}

// Only persist an allowlisted operation label. Never store a request body,
// transcript, path, terminal line, endpoint, token or exception in the log.
func (s *Store) record(device string, q Request, ok bool) {
	op := q.Op
	switch op {
	case "antigravity.steer", "antigravity.queue", "antigravity.approve", "antigravity.deny", "antigravity.stop", "antigravity.start", "antigravity.send", "upload.begin", "upload.cancel", "channels.save", "channels.delete", "channels.test":
	case "file.download":
		var part struct{ Offset int64 }
		if json.Unmarshal(q.Body, &part) != nil || part.Offset != 0 {
			return
		}
	case "tool.output", "retry", "claim", "invite", "revoke", "member.add", "member.revoke", "subscribe", "push.test", "start", "open", "close", "reopen", "git", "files":
	case "shell", "action":
		var p struct {
			Mode   string
			Action struct{ Kind string }
		}
		if json.Unmarshal(q.Body, &p) != nil {
			return
		}
		if op == "shell" {
			if p.Mode != "start" && p.Mode != "stop" && p.Mode != "write" {
				return
			}
			op += "." + p.Mode
		} else {
			switch p.Action.Kind {
			case "accept", "decline", "cancel", "interrupt", "send", "answer", "asyncAnswer", "rename", "speed", "queue", "remove", "first", "edit", "queueStart":
				op += "." + p.Action.Kind
			default:
				return
			}
		}
	default:
		return
	}
	s.db.Exec("INSERT INTO audit(scope,device,op,at,ok) VALUES(?,?,?,unixepoch(),?)", s.scope, device, op, ok)
}
func (s *Store) Audit() ([]Entry, error) {
	rows, e := s.db.Query("SELECT device,op,at,ok FROM audit WHERE scope=? AND at>=unixepoch()-2592000 ORDER BY rowid DESC LIMIT 60", s.scope)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	entries := []Entry{}
	for rows.Next() {
		var v Entry
		if e = rows.Scan(&v.Device, &v.Op, &v.At, &v.OK); e != nil {
			return nil, e
		}
		v.Device = strings.TrimSpace(v.Device)
		if len(v.Device) > 6 {
			v.Device = v.Device[len(v.Device)-6:]
		}
		entries = append(entries, v)
	}
	return entries, rows.Err()
}
