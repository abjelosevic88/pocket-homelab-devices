package store

import (
	"context"
	"encoding/json"
)

// Plan is one visual device-network canvas (a home floor, a garden, a yard).
type Plan struct {
	ID        int64           `json:"id"`
	UserID    int64           `json:"-"`
	Name      string          `json:"name"`
	Kind      string          `json:"kind"` // home | garden | mixed
	Notes     string          `json:"notes"`
	Unit      string          `json:"unit"` // m | ft
	Data      json.RawMessage `json:"data"`
	Revision  int64           `json:"revision"`
	CreatedAt string          `json:"created_at"`
	UpdatedAt string          `json:"updated_at"`
}

const planCols = `id, user_id, name, kind, notes, unit, data, revision, created_at, updated_at`

func scanPlan(sc interface{ Scan(...any) error }) (Plan, error) {
	var p Plan
	var raw string
	err := sc.Scan(&p.ID, &p.UserID, &p.Name, &p.Kind, &p.Notes, &p.Unit, &raw, &p.Revision, &p.CreatedAt, &p.UpdatedAt)
	if raw == "" {
		raw = "{}"
	}
	p.Data = json.RawMessage(raw)
	return p, err
}

// ListPlans returns one person's plans, most recently updated first.
func (s *Store) ListPlans(ctx context.Context, uid int64) ([]Plan, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+planCols+` FROM plans WHERE user_id = ? ORDER BY updated_at DESC, name COLLATE NOCASE`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Plan{}
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetPlan returns one of a person's plans (someone else's = ErrNotFound).
func (s *Store) GetPlan(ctx context.Context, uid, id int64) (Plan, error) {
	p, err := scanPlan(s.DB.QueryRowContext(ctx, `SELECT `+planCols+` FROM plans WHERE user_id = ? AND id = ?`, uid, id))
	return p, notFound(err)
}

// CreatePlan inserts a new plan for a person.
func (s *Store) CreatePlan(ctx context.Context, uid int64, p *Plan) error {
	now := Now()
	raw := string(p.Data)
	if raw == "" {
		raw = "{}"
	}
	if p.Kind == "" {
		p.Kind = "home"
	}
	if p.Unit == "" {
		p.Unit = "m"
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO plans (user_id, name, kind, notes, unit, data, revision, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?)`, uid, p.Name, p.Kind, p.Notes, p.Unit, raw, now, now)
	if err != nil {
		return err
	}
	p.ID, _ = res.LastInsertId()
	p.UserID, p.Revision, p.CreatedAt, p.UpdatedAt = uid, 1, now, now
	p.Data = json.RawMessage(raw)
	return nil
}

// UpdatePlan saves a plan and bumps its revision. When expectedRev > 0, it
// checks that the stored revision still matches and returns ErrConflict if
// another tab saved first.
func (s *Store) UpdatePlan(ctx context.Context, uid int64, p *Plan, expectedRev int64) error {
	now := Now()
	raw := string(p.Data)
	if raw == "" {
		raw = "{}"
	}
	var res interface{ RowsAffected() (int64, error) }
	var err error
	if expectedRev > 0 {
		res, err = s.DB.ExecContext(ctx, `UPDATE plans SET name = ?, kind = ?, notes = ?, unit = ?, data = ?, revision = revision + 1, updated_at = ?
			WHERE user_id = ? AND id = ? AND revision = ?`, p.Name, p.Kind, p.Notes, p.Unit, raw, now, uid, p.ID, expectedRev)
	} else {
		res, err = s.DB.ExecContext(ctx, `UPDATE plans SET name = ?, kind = ?, notes = ?, unit = ?, data = ?, revision = revision + 1, updated_at = ?
			WHERE user_id = ? AND id = ?`, p.Name, p.Kind, p.Notes, p.Unit, raw, now, uid, p.ID)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if expectedRev > 0 {
			var cur int64
			if qerr := s.DB.QueryRowContext(ctx, `SELECT revision FROM plans WHERE user_id = ? AND id = ?`, uid, p.ID).Scan(&cur); qerr == nil {
				return ErrConflict
			}
		}
		return ErrNotFound
	}
	got, err := s.GetPlan(ctx, uid, p.ID)
	if err != nil {
		return err
	}
	*p = got
	return nil
}

// DeletePlan removes one of a person's plans.
func (s *Store) DeletePlan(ctx context.Context, uid, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM plans WHERE user_id = ? AND id = ?`, uid, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
