package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Press is one press of a press device, as received.
type Press struct {
	ID         int64           `json:"id"`
	DeviceID   int64           `json:"device_id"`
	At         string          `json:"at"`
	Seq        int64           `json:"seq"`
	Long       bool            `json:"long"`
	HeldMS     int64           `json:"held_ms"`
	Lost       int64           `json:"lost"`
	Restarted  bool            `json:"restarted"`
	BatteryMV  *int64          `json:"battery_mv"`
	BatteryPct *int64          `json:"battery_pct"`
	Charging   *bool           `json:"charging"`
	RSSI       *int64          `json:"rssi"`
	FW         string          `json:"fw"`
	Action     string          `json:"action"`
	OK         bool            `json:"ok"`
	Msg        string          `json:"msg"`
	TookMS     int64           `json:"took_ms"`
	Result     json.RawMessage `json:"result"`
}

const pressCols = `id, device_id, at, seq, long, held_ms, lost, restarted, battery_mv, battery_pct, charging, rssi, fw, action, ok, msg, took_ms, result`

func scanPress(r scanner) (*Press, error) {
	var p Press
	var long, restarted, ok int
	var charging sql.NullInt64
	var mv, pct, rssi sql.NullInt64
	var result string
	if err := r.Scan(&p.ID, &p.DeviceID, &p.At, &p.Seq, &long, &p.HeldMS, &p.Lost, &restarted, &mv, &pct, &charging, &rssi, &p.FW, &p.Action, &ok, &p.Msg, &p.TookMS, &result); err != nil {
		return nil, notFound(err)
	}
	p.Long, p.Restarted, p.OK = long == 1, restarted == 1, ok == 1
	if mv.Valid {
		p.BatteryMV = &mv.Int64
	}
	if pct.Valid {
		p.BatteryPct = &pct.Int64
	}
	if rssi.Valid {
		p.RSSI = &rssi.Int64
	}
	if charging.Valid {
		b := charging.Int64 == 1
		p.Charging = &b
	}
	p.Result = json.RawMessage(result)
	if !json.Valid(p.Result) {
		p.Result = json.RawMessage("{}")
	}
	return &p, nil
}

// LastPress is the newest press of a device (ErrNotFound when none).
func (s *Store) LastPress(ctx context.Context, deviceID int64) (*Press, error) {
	return scanPress(s.DB.QueryRowContext(ctx, `SELECT `+pressCols+` FROM device_presses WHERE device_id = ? ORDER BY id DESC LIMIT 1`, deviceID))
}

// AddPress stores a press; Lost / Restarted are worked out from the last one.
func (s *Store) AddPress(ctx context.Context, uid int64, p *Press) error {
	nullInt := func(v *int64) any {
		if v == nil {
			return nil
		}
		return *v
	}
	var charging any
	if p.Charging != nil {
		charging = boolInt(*p.Charging)
	}
	if len(p.Result) == 0 {
		p.Result = json.RawMessage("{}")
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO device_presses (device_id, user_id, at, seq, long, held_ms, lost, restarted, battery_mv, battery_pct, charging, rssi, fw, action, ok, msg, took_ms, result)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.DeviceID, uid, p.At, p.Seq, boolInt(p.Long), p.HeldMS, p.Lost, boolInt(p.Restarted), nullInt(p.BatteryMV), nullInt(p.BatteryPct), charging, nullInt(p.RSSI),
		p.FW, p.Action, boolInt(p.OK), p.Msg, p.TookMS, string(p.Result))
	if err != nil {
		return err
	}
	p.ID, _ = res.LastInsertId()
	return nil
}

// ListPresses lists a person's device's presses, newest first (before = an id to page back).
func (s *Store) ListPresses(ctx context.Context, uid, deviceID, before int64, limit int) ([]Press, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	q := `SELECT ` + pressCols + ` FROM device_presses WHERE user_id = ? AND device_id = ?`
	args := []any{uid, deviceID}
	if before > 0 {
		q += ` AND id < ?`
		args = append(args, before)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Press{}
	for rows.Next() {
		p, err := scanPress(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// PressStats sums a device's presses since a time: how many, how many lost.
type PressStats struct {
	Presses int64  `json:"presses"`
	Long    int64  `json:"long"`
	Lost    int64  `json:"lost"`
	Failed  int64  `json:"failed"`
	Since   string `json:"since"`
}

func (s *Store) PressStatsSince(ctx context.Context, deviceID int64, since string) PressStats {
	st := PressStats{Since: since}
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(1), COALESCE(SUM(long), 0), COALESCE(SUM(lost), 0), COALESCE(SUM(1 - ok), 0) FROM device_presses WHERE device_id = ? AND at >= ?`,
		deviceID, since).Scan(&st.Presses, &st.Long, &st.Lost, &st.Failed)
	return st
}

// BatteryPoint is one battery value of a press, for the trend.
type BatteryPoint struct {
	At  string `json:"at"`
	MV  *int64 `json:"mv"`
	Pct *int64 `json:"pct"`
}

// BatteryTrend lists the battery of every press since a time, oldest first (at most 2000).
func (s *Store) BatteryTrend(ctx context.Context, uid, deviceID int64, since string) ([]BatteryPoint, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT at, battery_mv, battery_pct FROM device_presses WHERE user_id = ? AND device_id = ? AND at >= ?
		AND (battery_mv IS NOT NULL OR battery_pct IS NOT NULL) ORDER BY id DESC LIMIT 2000`, uid, deviceID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BatteryPoint{}
	for rows.Next() {
		var b BatteryPoint
		var mv, pct sql.NullInt64
		if err := rows.Scan(&b.At, &mv, &pct); err != nil {
			return nil, err
		}
		if mv.Valid {
			b.MV = &mv.Int64
		}
		if pct.Valid {
			b.Pct = &pct.Int64
		}
		out = append(out, b)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

// GetPressAction / SetPressAction read and write a device's press action (JSON).
func (s *Store) GetPressAction(ctx context.Context, deviceID int64) json.RawMessage {
	var v string
	_ = s.DB.QueryRowContext(ctx, `SELECT press_action FROM devices WHERE id = ?`, deviceID).Scan(&v)
	if !json.Valid([]byte(v)) {
		v = "{}"
	}
	return json.RawMessage(v)
}

func (s *Store) SetPressAction(ctx context.Context, uid, deviceID int64, v json.RawMessage) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE devices SET press_action = ?, updated_at = ? WHERE user_id = ? AND id = ?`, string(v), Now(), uid, deviceID)
	return affected(res, err)
}
