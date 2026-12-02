package store

import (
	"context"
	"errors"
	"strconv"
)

// WiFiChange moves one device to another WiFi network, once. The password is
// kept encrypted (PassEnc) only until it was sent, cancelled or expired.
type WiFiChange struct {
	ID       int64  `json:"id"`
	DeviceID int64  `json:"device_id"`
	SSID     string `json:"ssid"`
	OldSSID  string `json:"old_ssid"`
	PassEnc  string `json:"-"`
	Open     bool   `json:"open"`
	Rev      int64  `json:"rev"`
	State    string `json:"state"` // waiting | sent | done | failed | cancelled | expired | replaced
	Reason   string `json:"reason"`
	Insecure bool   `json:"insecure"`
	Actor    string `json:"actor"`
	Created  string `json:"created_at"`
	SentAt   string `json:"sent_at"`
	EndedAt  string `json:"ended_at"`
	HasPass  bool   `json:"-"` // the password is still stored (only while waiting)
}

const wifiCols = `id, device_id, ssid, old_ssid, pass_enc, open, rev, state, reason, insecure, actor, created_at, sent_at, ended_at`

func scanWiFi(r scanner) (*WiFiChange, error) {
	var c WiFiChange
	var open, insecure int
	if err := r.Scan(&c.ID, &c.DeviceID, &c.SSID, &c.OldSSID, &c.PassEnc, &open, &c.Rev, &c.State, &c.Reason, &insecure, &c.Actor, &c.Created, &c.SentAt, &c.EndedAt); err != nil {
		return nil, notFound(err)
	}
	c.Open, c.Insecure, c.HasPass = open == 1, insecure == 1, c.PassEnc != ""
	return &c, nil
}

// LastWiFiChange is the newest change of a device (ErrNotFound when none).
func (s *Store) LastWiFiChange(ctx context.Context, deviceID int64) (*WiFiChange, error) {
	return scanWiFi(s.DB.QueryRowContext(ctx, `SELECT `+wifiCols+` FROM wifi_changes WHERE device_id = ? ORDER BY id DESC LIMIT 1`, deviceID))
}

// OpenWiFiChange is the change still in play: waiting to be sent, or sent and
// not yet confirmed (ErrNotFound when none).
func (s *Store) OpenWiFiChange(ctx context.Context, deviceID int64) (*WiFiChange, error) {
	return scanWiFi(s.DB.QueryRowContext(ctx, `SELECT `+wifiCols+` FROM wifi_changes WHERE device_id = ? AND state IN ('waiting', 'sent') ORDER BY id DESC LIMIT 1`, deviceID))
}

// CreateWiFiChange stores a new change with its own config revision (the
// device's desired_rev goes up by one). An earlier change still in play is
// replaced and its password dropped.
func (s *Store) CreateWiFiChange(ctx context.Context, uid, deviceID int64, c *WiFiChange) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var rev int64
	if err := tx.QueryRowContext(ctx, `SELECT desired_rev FROM devices WHERE user_id = ? AND id = ?`, uid, deviceID).Scan(&rev); err != nil {
		return notFound(err)
	}
	now := Now()
	if _, err := tx.ExecContext(ctx, `UPDATE wifi_changes SET state = 'replaced', pass_enc = '', ended_at = ? WHERE device_id = ? AND state IN ('waiting', 'sent')`, now, deviceID); err != nil {
		return err
	}
	rev++
	if _, err := tx.ExecContext(ctx, `UPDATE devices SET desired_rev = ?, updated_at = ? WHERE id = ?`, rev, now, deviceID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO wifi_changes (device_id, user_id, ssid, old_ssid, pass_enc, open, rev, actor, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		deviceID, uid, c.SSID, c.OldSSID, c.PassEnc, boolInt(c.Open), rev, c.Actor, now)
	if err != nil {
		return err
	}
	c.ID, _ = res.LastInsertId()
	detail := "waiting for the device"
	if c.SSID == c.OldSSID {
		detail = "new password, " + detail
	}
	if err := addLog(ctx, tx, uid, deviceID, LogEntry{Actor: c.Actor, Action: "wifi", Key: "ssid", Old: c.OldSSID, New: c.SSID, Detail: detail}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	got, err := s.LastWiFiChange(ctx, deviceID)
	if err == nil {
		*c = *got
	}
	return err
}

// MarkWiFiSent records that the change went out and drops the password.
func (s *Store) MarkWiFiSent(ctx context.Context, uid int64, c *WiFiChange, insecure bool) error {
	now := Now()
	res, err := s.DB.ExecContext(ctx, `UPDATE wifi_changes SET state = 'sent', pass_enc = '', sent_at = ?, insecure = ? WHERE id = ? AND state = 'waiting'`, now, boolInt(insecure), c.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("wifi change: no longer waiting")
	}
	detail := "sent with config_rev " + strconv.FormatInt(c.Rev, 10)
	if insecure {
		detail += " over plain http"
	}
	return addLog(ctx, s.DB, uid, c.DeviceID, LogEntry{Actor: "server", Action: "wifi", Key: "ssid", New: c.SSID, Detail: detail})
}

// EndWiFiChange closes a change (done, failed, cancelled, expired) and drops the password.
func (s *Store) EndWiFiChange(ctx context.Context, uid int64, c *WiFiChange, state, reason, actor string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE wifi_changes SET state = ?, reason = ?, pass_enc = '', ended_at = ? WHERE id = ? AND state IN ('waiting', 'sent')`,
		state, reason, Now(), c.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	detail := state
	if reason != "" {
		detail += ": " + reason
	}
	return addLog(ctx, s.DB, uid, c.DeviceID, LogEntry{Actor: actor, Action: "wifi", Key: "ssid", New: c.SSID, Detail: detail})
}

// ExpireWiFiChanges ends every change still waiting since before a time.
func (s *Store) ExpireWiFiChanges(ctx context.Context, before string) (int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+wifiCols+`, user_id FROM wifi_changes WHERE state = 'waiting' AND created_at < ?`, before)
	if err != nil {
		return 0, err
	}
	type item struct {
		c   *WiFiChange
		uid int64
	}
	var list []item
	for rows.Next() {
		var c WiFiChange
		var open, insecure int
		var uid int64
		if err := rows.Scan(&c.ID, &c.DeviceID, &c.SSID, &c.OldSSID, &c.PassEnc, &open, &c.Rev, &c.State, &c.Reason, &insecure, &c.Actor, &c.Created, &c.SentAt, &c.EndedAt, &uid); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, item{&c, uid})
	}
	rows.Close()
	for _, it := range list {
		if err := s.EndWiFiChange(ctx, it.uid, it.c, "expired", "not sent within 7 days", "server"); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}

// StoredWiFiPasswords counts passwords still kept (tests, the about page).
func (s *Store) StoredWiFiPasswords(ctx context.Context) int {
	var n int
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM wifi_changes WHERE pass_enc != ''`).Scan(&n)
	return n
}

// SetWiFiRev records the config revision a change goes out with.
func (s *Store) SetWiFiRev(ctx context.Context, id, rev int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE wifi_changes SET rev = ? WHERE id = ?`, rev, id)
	return err
}

// BumpDesiredRev raises a device's desired revision to at least min and returns it.
func (s *Store) BumpDesiredRev(ctx context.Context, deviceID, min int64) (int64, error) {
	if _, err := s.DB.ExecContext(ctx, `UPDATE devices SET desired_rev = MAX(desired_rev, ?) WHERE id = ?`, min, deviceID); err != nil {
		return 0, err
	}
	var rev int64
	err := s.DB.QueryRowContext(ctx, `SELECT desired_rev FROM devices WHERE id = ?`, deviceID).Scan(&rev)
	return rev, err
}
