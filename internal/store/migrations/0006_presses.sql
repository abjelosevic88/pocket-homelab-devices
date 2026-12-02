-- Press devices (the Generic Button): one row per press call, and the
-- device's press action (what a press does: log only, a webhook, … for short
-- and long presses). seq is the device's own counter; a gap = presses lost.
CREATE TABLE device_presses (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id   INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  at          TEXT NOT NULL,                  -- received, UTC
  seq         INTEGER NOT NULL,
  long        INTEGER NOT NULL DEFAULT 0,
  held_ms     INTEGER NOT NULL DEFAULT 0,
  lost        INTEGER NOT NULL DEFAULT 0,     -- presses missing before this one (seq gap)
  restarted   INTEGER NOT NULL DEFAULT 0,     -- seq went back (the counter was erased)
  battery_mv  INTEGER,                        -- NULL = unknown (the device sends 0)
  battery_pct INTEGER,
  charging    INTEGER,
  rssi        INTEGER,
  fw          TEXT NOT NULL DEFAULT '',
  action      TEXT NOT NULL DEFAULT 'none',   -- the action that ran
  ok          INTEGER NOT NULL DEFAULT 1,
  msg         TEXT NOT NULL DEFAULT '',
  took_ms     INTEGER NOT NULL DEFAULT 0,     -- how long the action took
  result      TEXT NOT NULL DEFAULT '{}'      -- the result sent to the LED
);
CREATE INDEX device_presses_device ON device_presses(device_id, id);

ALTER TABLE devices ADD COLUMN press_action TEXT NOT NULL DEFAULT '{}';
