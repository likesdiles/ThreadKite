package link

import "time"

// Restore a contiguous tail, including empty slots for device-local test and
// quota events. Neither of those payloads is stored. A missing tail is a gap,
// never a reason to rewind a valid client cursor to a different session.
func (f *Feed) restore(s *Store) error {
	if _, err := s.db.Exec("INSERT OR IGNORE INTO feed_head VALUES(?,?,0)", s.scope, Random(12)); err != nil {
		return err
	}
	if err := s.db.QueryRow("SELECT epoch,seq FROM feed_head WHERE scope=?", s.scope).Scan(&f.epoch, &f.seq); err != nil {
		return err
	}
	f.wake = make(chan struct{})
	f.store = s
	f.restored = time.Now()
	rows, err := s.db.Query("SELECT seq,kind,thread,at,project,restricted,redundant FROM feed_event WHERE scope=? AND seq>? AND seq<=? ORDER BY seq", s.scope, f.seq-depth, f.seq)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e Event
		if err = rows.Scan(&e.Seq, &e.Kind, &e.Thread, &e.At, &e.project, &e.ownerOnly, &e.redundant); err != nil {
			return err
		}
		e.recovered = true
		if len(f.events) == 0 {
			f.events = make([]Event, f.seq-e.Seq+1)
		}
		f.events[len(f.events)-1-int(f.seq-e.Seq)] = e
	}
	for i := range f.events {
		f.events[i].Seq = f.seq - int64(len(f.events)-1-i)
	}
	return rows.Err()
}

// Called under the feed lock. Keep the memory feed usable even if storage
// becomes unavailable. Don't write a later sequence over a missing record.
func (f *Feed) persist(e Event) {
	s := f.store
	if s == nil || f.degraded {
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		f.degraded = true
		return
	}
	defer tx.Rollback()
	ok := false
	defer func() {
		if !ok {
			f.degraded = true
		}
	}()
	r, err := tx.Exec("UPDATE feed_head SET seq=? WHERE scope=? AND epoch=? AND seq=?", e.Seq, s.scope, f.epoch, e.Seq-1)
	if err != nil {
		return
	}
	if n, err := r.RowsAffected(); err != nil || n != 1 {
		return
	}
	switch e.Kind {
	case "approval", "question", "clear", "done", "finished", "failed":
		if _, err = tx.Exec("INSERT INTO feed_event VALUES(?,?,?,?,?,?,?,?)", s.scope, e.Seq, e.Kind, e.Thread, e.At, e.project, e.ownerOnly, e.redundant); err != nil {
			return
		}
	}
	if _, err = tx.Exec("DELETE FROM feed_event WHERE scope=? AND seq<=?", s.scope, e.Seq-depth); err != nil {
		return
	}
	if e.Seq%64 == 1 {
		if _, err = tx.Exec("DELETE FROM feed_event WHERE at<?", time.Now().Add(-24*time.Hour).UnixMilli()); err != nil {
			return
		}
	}
	ok = tx.Commit() == nil
}

func (f *Feed) Persistent() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.store != nil && !f.degraded
}
