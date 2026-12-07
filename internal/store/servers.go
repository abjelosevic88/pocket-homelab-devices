package store

import "context"

// Server is a computer a person's Smart button runs commands on, over SSH.
// PassEnc and KeyEnc are sealed by the server package and never sent out.
type Server struct {
	ID        int64  `json:"id"`
	UserID    int64  `json:"-"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Username  string `json:"username"`
	PassEnc   string `json:"-"`
	KeyEnc    string `json:"-"`
	PublicKey string `json:"public_key"`
	HostKey   string `json:"host_key"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

const serverCols = `id, user_id, name, host, port, username, pass_enc, key_enc, public_key, host_key, created_at, updated_at`

func scanServer(sc interface{ Scan(...any) error }) (Server, error) {
	var v Server
	err := sc.Scan(&v.ID, &v.UserID, &v.Name, &v.Host, &v.Port, &v.Username, &v.PassEnc, &v.KeyEnc, &v.PublicKey, &v.HostKey, &v.CreatedAt, &v.UpdatedAt)
	return v, err
}

// ListServers returns one person's servers by name.
func (s *Store) ListServers(ctx context.Context, uid int64) ([]Server, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+serverCols+` FROM servers WHERE user_id = ? ORDER BY name COLLATE NOCASE`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Server{}
	for rows.Next() {
		v, err := scanServer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// GetServer returns one of a person's servers (someone else's = ErrNotFound).
func (s *Store) GetServer(ctx context.Context, uid, id int64) (Server, error) {
	v, err := scanServer(s.DB.QueryRowContext(ctx, `SELECT `+serverCols+` FROM servers WHERE user_id = ? AND id = ?`, uid, id))
	return v, notFound(err)
}

// CreateServer adds a server (its secrets are sealed afterwards, bound to its id).
func (s *Store) CreateServer(ctx context.Context, uid int64, v *Server) error {
	now := Now()
	res, err := s.DB.ExecContext(ctx, `INSERT INTO servers (user_id, name, host, port, username, pass_enc, key_enc, public_key, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, uid, v.Name, v.Host, v.Port, v.Username, v.PassEnc, v.KeyEnc, v.PublicKey, now, now)
	if err != nil {
		return err
	}
	v.ID, _ = res.LastInsertId()
	v.UserID, v.CreatedAt, v.UpdatedAt = uid, now, now
	return nil
}

// UpdateServer saves every field of a server (host_key included).
func (s *Store) UpdateServer(ctx context.Context, uid int64, v *Server) error {
	v.UpdatedAt = Now()
	res, err := s.DB.ExecContext(ctx, `UPDATE servers SET name = ?, host = ?, port = ?, username = ?, pass_enc = ?, key_enc = ?, public_key = ?, host_key = ?, updated_at = ?
		WHERE user_id = ? AND id = ?`, v.Name, v.Host, v.Port, v.Username, v.PassEnc, v.KeyEnc, v.PublicKey, v.HostKey, v.UpdatedAt, uid, v.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetServerHostKey remembers the SSH host key seen on first contact.
func (s *Store) SetServerHostKey(ctx context.Context, uid, id int64, key string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE servers SET host_key = ? WHERE user_id = ? AND id = ?`, key, uid, id)
	return err
}

// DeleteServer removes a server.
func (s *Store) DeleteServer(ctx context.Context, uid, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM servers WHERE user_id = ? AND id = ?`, uid, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
