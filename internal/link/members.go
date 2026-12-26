package link

// Each independent invitation creates a new principal. Existing devices
// use their original ID until an owner explicitly pairs a sibling device.
// Display names are never used to establish identity or grant permissions.
func (s *Store) AddDevice(member string) (string, error) {
	tx, e := s.db.Begin()
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	id, secret := Random(16), Random(32)
	r, e := tx.Exec(`INSERT INTO devices(id,scope,user,role,name,secret,issued,invite)
 SELECT ?,scope,user,role,'',?,unixepoch(),1 FROM devices LEFT JOIN membership ON device=id
 WHERE scope=? AND invite=0 AND coalesce(member,id)=? LIMIT 1`, id, secret, s.scope, member)
	if e != nil {
		return "", e
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return "", Denied
	}
	if _, e = tx.Exec("INSERT INTO membership(device,member) VALUES(?,?)", id, member); e != nil {
		return "", e
	}
	if e = tx.Commit(); e != nil {
		return "", e
	}
	return id + "." + secret, nil
}

// Delete every device including outstanding invitations in a single statement.
func (s *Store) RevokeMember(caller Device, member string) ([]string, error) {
	if caller.Role != "owner" || member == "" || caller.Member == member || caller.ID == member {
		return nil, Denied
	}
	tx, e := s.db.Begin()
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	rows, e := tx.Query(`DELETE FROM devices WHERE scope=? AND id IN
 (SELECT id FROM devices LEFT JOIN membership ON device=id WHERE scope=? AND coalesce(member,id)=?)
 RETURNING id`, s.scope, s.scope, member)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		if id == caller.ID {
			return nil, Denied
		}
		ids = append(ids, id)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	if len(ids) == 0 {
		return nil, Denied
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return ids, nil
}
