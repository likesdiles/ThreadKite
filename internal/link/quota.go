package link

import (
	"context"
	"strings"
	"time"
)

const quotaDevices = ` FROM quota_alerts q JOIN devices d ON q.device=d.id
 WHERE d.scope=? AND d.invite=0 AND d.role='owner'`

func (s *Store) AnyQuotaAlerts() bool {
	var n int
	return s.db.QueryRow("SELECT 1"+quotaDevices+" LIMIT 1", s.scope).Scan(&n) == nil
}

func (s *Store) QuotaAlerts(id string) bool {
	var n int
	return s.db.QueryRow("SELECT 1"+quotaDevices+" AND d.id=?", s.scope, id).Scan(&n) == nil
}

func (s *Store) SetQuotaAlerts(id string, enabled bool) error {
	if !enabled {
		_, err := s.db.Exec(`DELETE FROM quota_alerts WHERE device IN (SELECT id FROM devices WHERE scope=? AND id=? AND role='owner')`, s.scope, id)
		return err
	}
	_, err := s.db.Exec(`INSERT OR IGNORE INTO quota_alerts(device) SELECT id FROM devices WHERE scope=? AND id=? AND role='owner' AND invite=0`, s.scope, id)
	if err != nil {
		return err
	}
	if !s.QuotaAlerts(id) {
		return Denied
	}
	return nil
}

func (f *Feed) ClearQuota(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, e := range f.events {
		if (id == "" || e.device == id) && strings.HasPrefix(e.Kind, "quota") {
			f.events[i].Kind = ""
		}
	}
}

// Discard pending alerts and late delivery failures from the previous account.
func (n *Notifier) ClearQuotas() {
	n.quotaMu.Lock()
	defer n.quotaMu.Unlock()
	n.quotaVersion++
	n.Native.ClearQuota("")
}

func (n *Notifier) WantsQuota() bool {
	if n.Store.AnyQuotaAlerts() {
		return true
	}
	n.channels.mu.Lock()
	defer n.channels.mu.Unlock()
	for _, w := range n.channels.workers {
		for _, event := range w.events {
			if event == "quota" {
				return true
			}
		}
	}
	return false
}

// Only explicitly subscribed channels receive a generic low quota alert.
func (n *Notifier) NotifyQuota(kind string) {
	switch kind {
	case "quota5h20", "quota5h10", "quotaWeek20", "quotaWeek10", "quotaRestored":
	default:
		return
	}
	if kind != "quotaRestored" {
		n.enqueue("quota", "")
	}
	n.quotaMu.Lock()
	defer n.quotaMu.Unlock()
	version := n.quotaVersion
	rows, err := n.Store.db.Query("SELECT d.id,d.push"+quotaDevices, n.Store.scope)
	if err != nil {
		return
	}
	targets := map[string]string{}
	for rows.Next() {
		var id, push string
		if rows.Scan(&id, &push) == nil {
			targets[id] = push
		}
	}
	rows.Close()
	for id, value := range targets {
		if !n.Store.QuotaAlerts(id) {
			continue
		}
		if _, ok := n.parse([]byte(value)); !ok {
			n.Native.publish(Event{Kind: kind, device: id})
			continue
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if !n.Store.QuotaAlerts(id) || n.deliver(ctx, id, value, pushMessage{Event: kind}) == "accepted" {
				return
			}
			n.quotaMu.Lock()
			defer n.quotaMu.Unlock()
			if version == n.quotaVersion && n.Store.QuotaAlerts(id) {
				n.Native.publish(Event{Kind: kind, device: id})
			}
		}()
	}
}
