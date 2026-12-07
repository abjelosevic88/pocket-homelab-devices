-- Servers a Smart button press can run a command on, over SSH (Settings →
-- Servers). One person's own sign-ins: the password and the private key are
-- AES-256-GCM sealed (base64), bound to their server; the host key is learned
-- on first contact and checked every time after.
CREATE TABLE servers (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name        TEXT NOT NULL,
  host        TEXT NOT NULL,
  port        INTEGER NOT NULL DEFAULT 22,
  username    TEXT NOT NULL,
  pass_enc    TEXT NOT NULL DEFAULT '',
  key_enc     TEXT NOT NULL DEFAULT '',
  public_key  TEXT NOT NULL DEFAULT '',
  host_key    TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX servers_user ON servers (user_id);
