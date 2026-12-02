-- Moving a device to another WiFi network is a one-time operation, not an
-- ordinary setting: ssid and pass are sent once together, the password is
-- kept encrypted only until then. Old desired ssid / pass rows are dropped so
-- the server can never push an old network (or an old password) back.
CREATE TABLE wifi_changes (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id   INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  ssid        TEXT NOT NULL,
  old_ssid    TEXT NOT NULL DEFAULT '',      -- what the device reported when it was asked
  pass_enc    TEXT NOT NULL DEFAULT '',      -- AES-256-GCM, base64; '' once sent, cancelled or expired
  open        INTEGER NOT NULL DEFAULT 0,    -- an open network: pass is ""
  rev         INTEGER NOT NULL DEFAULT 0,    -- the config_rev it goes out with
  state       TEXT NOT NULL DEFAULT 'waiting', -- waiting | sent | done | failed | cancelled | expired | replaced
  reason      TEXT NOT NULL DEFAULT '',
  insecure    INTEGER NOT NULL DEFAULT 0,    -- sent over plain http
  actor       TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  sent_at     TEXT NOT NULL DEFAULT '',
  ended_at    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX wifi_changes_device ON wifi_changes(device_id, id);

DELETE FROM device_settings WHERE key IN ('ssid', 'pass');
