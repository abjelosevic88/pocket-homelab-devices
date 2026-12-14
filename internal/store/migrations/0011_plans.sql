-- Visual space plans: sketch a home, garden or yard, place real and planned
-- devices with their coverage, and draw visual links between them.
CREATE TABLE plans (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name        TEXT NOT NULL,
  kind        TEXT NOT NULL DEFAULT 'home',
  notes       TEXT NOT NULL DEFAULT '',
  unit        TEXT NOT NULL DEFAULT 'm',
  data        TEXT NOT NULL DEFAULT '{}',
  revision    INTEGER NOT NULL DEFAULT 1,
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX plans_user ON plans (user_id);
